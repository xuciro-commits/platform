package packages

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	packagedesc "platformserver/services/devops/descriptor"
	"platformserver/services/ontology"
	"platformserver/services/resources/publication"
)

const onboardingCacheTenant = "_onboarding"

type OverlayFiles struct {
	mu      sync.Mutex
	base    platform.FileStore
	items   map[string]overlayBlob
	deleted map[string]bool
}

type overlayBlob struct {
	data        []byte
	contentType string
}

func NewOverlayFiles(base platform.FileStore) *OverlayFiles {
	return &OverlayFiles{base: base, items: map[string]overlayBlob{}, deleted: map[string]bool{}}
}

func (o *OverlayFiles) Put(_ context.Context, key string, data []byte, contentType string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.deleted, key)
	o.items[key] = overlayBlob{data: slices.Clone(data), contentType: contentType}
	return nil
}

func (o *OverlayFiles) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	o.mu.Lock()
	if o.deleted[key] {
		o.mu.Unlock()
		return nil, 0, os.ErrNotExist
	}
	if item, ok := o.items[key]; ok {
		o.mu.Unlock()
		return io.NopCloser(bytes.NewReader(item.data)), int64(len(item.data)), nil
	}
	o.mu.Unlock()
	if o.base == nil {
		return nil, 0, os.ErrNotExist
	}
	return o.base.Get(ctx, key)
}

func (o *OverlayFiles) Exists(ctx context.Context, key string) bool {
	o.mu.Lock()
	if o.deleted[key] {
		o.mu.Unlock()
		return false
	}
	if _, ok := o.items[key]; ok {
		o.mu.Unlock()
		return true
	}
	o.mu.Unlock()
	return o.base != nil && o.base.Exists(ctx, key)
}

func (o *OverlayFiles) Delete(_ context.Context, key string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.items, key)
	o.deleted[key] = true
	return nil
}

func (o *OverlayFiles) Inventory(ctx context.Context, prefix, cursor string, limit int) (platform.FileInventoryPage, error) {
	if o.base != nil {
		return o.base.Inventory(ctx, prefix, cursor, limit)
	}
	return platform.FileInventoryPage{}, nil
}

type OnboardingStep struct {
	ID      string
	Version string
	Title   string
	Source  string
	URL     string
	Sha256  string
	Preview *runtimeprotocol.PackagePreview
}

func OnboardingLibraries(libraryURL string) []runtimeprotocol.PackageLibrary {
	extra := strings.TrimSpace(os.Getenv("PLATFORM_ONBOARDING_LIBRARY_URL"))
	if extra == "" && AllowLoopback() {
		extra = strings.TrimSpace(libraryURL)
	}
	if extra != "" {
		return []runtimeprotocol.PackageLibrary{{ID: LibraryID(extra), URL: extra, Title: "Catalog"}}
	}
	return EffectiveLibraries(nil)
}

func loadOnboardingCatalogEntries(ctx context.Context, libs []runtimeprotocol.PackageLibrary, send func(*http.Request, bool) (*http.Response, error), files platform.FileStore) []runtimeprotocol.PackageCatalogEntry {
	views := ReadLibraries(ctx, onboardingCacheTenant, libs, files)
	needRefresh := slices.ContainsFunc(views, func(v runtimeprotocol.PackageLibraryView) bool { return v.Status != "ready" || len(v.Entries) == 0 })
	if needRefresh {
		if refreshed, err := RefreshLibraries(ctx, onboardingCacheTenant, libs, "", send, files); err == nil {
			views = refreshed
		}
	}
	var out []runtimeprotocol.PackageCatalogEntry
	seen := map[string]bool{}
	for _, view := range views {
		for _, entry := range view.Entries {
			key := entry.ID + "@" + entry.Version
			if !seen[key] {
				seen[key] = true
				out = append(out, entry)
			}
		}
	}
	return out
}

func OnboardingCatalog(ctx context.Context, index *runtimeprotocol.PackageIndex, libraryURL string, send func(*http.Request, bool) (*http.Response, error), files platform.FileStore) runtimeprotocol.OnboardingCatalogAnswer {
	byID := map[string]runtimeprotocol.OnboardingPackageOption{}
	if index != nil && len(index.Packages) > 0 {
		kinds := packagedesc.PackageKinds(index.Packages)
		for _, desc := range index.Packages {
			if desc.Blueprint == nil {
				continue
			}
			kind := packagedesc.Kind(desc, kinds)
			if kind != "application" {
				continue
			}
			cur, exists := byID[desc.ID]
			if !exists || packagedesc.ComparePackageVersions(desc.Version, cur.Version) > 0 {
				byID[desc.ID] = runtimeprotocol.OnboardingPackageOption{
					ID:          desc.ID,
					Version:     desc.Version,
					Title:       cmp.Or(desc.Title, desc.ID),
					Description: desc.Description,
					Kind:        kind,
					Source:      "index",
				}
			}
		}
	}
	libs := OnboardingLibraries(libraryURL)
	for _, entry := range loadOnboardingCatalogEntries(ctx, libs, send, files) {
		if entry.Kind != "application" {
			continue
		}
		if entry.Listing != nil && entry.Listing.Stage == "test" {
			continue
		}
		cur, exists := byID[entry.ID]
		if !exists || packagedesc.ComparePackageVersions(entry.Version, cur.Version) > 0 {
			byID[entry.ID] = runtimeprotocol.OnboardingPackageOption{
				ID:          entry.ID,
				Version:     entry.Version,
				Title:       cmp.Or(entry.Title, entry.ID),
				Description: entry.Description,
				Kind:        entry.Kind,
				Source:      "remote",
				URL:         entry.URL,
				Sha256:      entry.Sha256,
				Listing:     entry.Listing,
				Locales:     entry.Locales,
			}
		}
	}
	options := make([]runtimeprotocol.OnboardingPackageOption, 0, len(byID))
	for _, opt := range byID {
		options = append(options, opt)
	}
	slices.SortFunc(options, func(a, b runtimeprotocol.OnboardingPackageOption) int {
		return strings.Compare(a.ID, b.ID)
	})
	preselected := ""
	if len(options) > 0 {
		preselected = options[0].ID
	}
	return runtimeprotocol.OnboardingCatalogAnswer{
		PreselectedID: preselected,
		Packages:      options,
	}
}

func ResolveOnboardingPlan(ctx context.Context, resolver publication.Resolver, tenant string, index *runtimeprotocol.PackageIndex, req runtimeprotocol.OnboardingPackageReviewRequest, send func(*http.Request, bool) (*http.Response, error), files platform.FileStore) ([]OnboardingStep, error) {
	if strings.TrimSpace(req.ID) == "" && strings.TrimSpace(req.URL) == "" {
		return nil, nil
	}
	libs := OnboardingLibraries(req.LibraryURL)
	remoteEntries := loadOnboardingCatalogEntries(ctx, libs, send, files)
	store := files
	if store == nil {
		store = NewOverlayFiles(nil)
	}
	noopCheck := func(_ context.Context, d platform.PackageDescriptor) (runtimeprotocol.Precheck, error) {
		return runtimeprotocol.Precheck{ID: d.ID, Version: d.Version, OK: true}, nil
	}

	var steps []OnboardingStep
	resolved := map[string]string{}
	visiting := map[string]bool{}

	findLocal := func(id, version, constraint string) (platform.PackageDescriptor, bool) {
		if index == nil {
			return platform.PackageDescriptor{}, false
		}
		var best platform.PackageDescriptor
		found := false
		for _, d := range index.Packages {
			if d.ID != id || d.Blueprint == nil {
				continue
			}
			if version != "" && d.Version != version {
				continue
			}
			if constraint != "" && !packagedesc.PackageVersionMatches(d.Version, constraint) {
				continue
			}
			if !found || packagedesc.ComparePackageVersions(d.Version, best.Version) > 0 {
				best, found = d, true
			}
		}
		return best, found
	}

	findRemote := func(id, version, constraint string) (runtimeprotocol.PackageCatalogEntry, bool) {
		var best runtimeprotocol.PackageCatalogEntry
		found := false
		for _, e := range remoteEntries {
			if e.ID != id {
				continue
			}
			if version != "" && e.Version != version {
				continue
			}
			if constraint != "" && !packagedesc.PackageVersionMatches(e.Version, constraint) {
				continue
			}
			if !found || packagedesc.ComparePackageVersions(e.Version, best.Version) > 0 {
				best, found = e, true
			}
		}
		return best, found
	}

	var resolveOne func(id, version, constraint, explicitURL, explicitSha string) error
	resolveOne = func(id, version, constraint, explicitURL, explicitSha string) error {
		if selected, found := resolved[id]; id != "" && found {
			if version != "" && version != selected || constraint != "" && !packagedesc.PackageVersionMatches(selected, constraint) {
				return fmt.Errorf("Required package %s@%s conflicts with selected version %s", id, constraint, selected)
			}
			return nil
		}
		if id != "" && visiting[id] {
			return fmt.Errorf("Circular package dependency involving %s", id)
		}
		if id != "" {
			visiting[id] = true
			defer delete(visiting, id)
		}
		if explicitURL == "" {
			if local, ok := findLocal(id, version, constraint); ok {
				for _, r := range local.Requires {
					depID, depConstraint := packagedesc.PackageDependency(r)
					if err := resolveOne(depID, "", depConstraint, "", ""); err != nil {
						return err
					}
				}
				resolved[local.ID] = local.Version
				steps = append(steps, OnboardingStep{
					ID:      local.ID,
					Version: local.Version,
					Title:   cmp.Or(local.Title, local.ID),
					Source:  "index",
				})
				return nil
			}
			remote, ok := findRemote(id, version, constraint)
			if !ok {
				return fmt.Errorf("Required package %s is unavailable in the marketplace catalog", cmp.Or(id, version))
			}
			explicitURL, explicitSha = remote.URL, remote.Sha256
			version = remote.Version
		}
		preview, err := Inspect(ctx, resolver, tenant, runtimeprotocol.PackageInspectRequest{
			URL:            explicitURL,
			ExpectedSha256: explicitSha,
		}, send, store, noopCheck)
		if err != nil {
			return err
		}
		desc := preview.Descriptor
		if id != "" && desc.ID != id {
			return fmt.Errorf("Inspected package %s does not match requested %s", desc.ID, id)
		}
		if version != "" && desc.Version != version || constraint != "" && !packagedesc.PackageVersionMatches(desc.Version, constraint) {
			return fmt.Errorf("Inspected package %s@%s does not satisfy requested version", desc.ID, desc.Version)
		}
		if selected, found := resolved[desc.ID]; found {
			if selected != desc.Version {
				return fmt.Errorf("Required package %s conflicts with selected version %s", desc.ID, selected)
			}
			return nil
		}
		visiting[desc.ID] = true
		defer delete(visiting, desc.ID)
		for _, r := range desc.Requires {
			depID, depConstraint := packagedesc.PackageDependency(r)
			if err := resolveOne(depID, "", depConstraint, "", ""); err != nil {
				return err
			}
		}
		resolved[desc.ID] = desc.Version
		steps = append(steps, OnboardingStep{
			ID:      desc.ID,
			Version: desc.Version,
			Title:   cmp.Or(desc.Title, desc.ID),
			Source:  "remote",
			URL:     explicitURL,
			Sha256:  cmp.Or(preview.ArtifactSha256, explicitSha),
			Preview: &preview,
		})
		return nil
	}

	if err := resolveOne(strings.TrimSpace(req.ID), strings.TrimSpace(req.Version), "", strings.TrimSpace(req.URL), strings.TrimSpace(req.Sha256)); err != nil {
		return nil, err
	}
	return steps, nil
}

func DescribeBlueprintSurface(resolver publication.Resolver, desc platform.PackageDescriptor) (apps []string, roles []string) {
	_ = resolver
	if desc.Blueprint == nil {
		return []string{}, []string{}
	}
	appSet := map[string]bool{}
	roleSet := map[string]bool{}
	addRole := func(r string) {
		if r != "" && r != platform.AnyMember && r != "builder" {
			roleSet[r] = true
		}
	}
	for _, asset := range desc.Blueprint.Assets {
		switch asset.Ref.Kind {
		case platform.AssetApp:
			var app platform.Application
			_ = json.Unmarshal(asset.Body, &app)
			appSet[cmp.Or(app.Title, asset.Ref.Name)] = true
		case platform.AssetObject:
			var obj ontology.Object
			_ = json.Unmarshal(asset.Body, &obj)
			for _, acc := range obj.Access {
				addRole(acc.Role)
			}
			for _, act := range obj.Actions {
				for _, r := range act.Roles {
					addRole(r)
				}
			}
		case platform.AssetAction:
			var act ontology.ActionType
			_ = json.Unmarshal(asset.Body, &act)
			for _, r := range act.Definition.Roles {
				addRole(r)
			}
		}
	}
	if desc.Blueprint.Setup != nil {
		for _, r := range desc.Blueprint.Setup.Roles {
			addRole(r.Role)
		}
	}
	apps = make([]string, 0, len(appSet))
	for k := range appSet {
		apps = append(apps, k)
	}
	slices.Sort(apps)
	roles = make([]string, 0, len(roleSet))
	for k := range roleSet {
		roles = append(roles, k)
	}
	slices.Sort(roles)
	return apps, roles
}

func ReviewOnboardingPackage(ctx context.Context, resolver publication.Resolver, index *runtimeprotocol.PackageIndex, req runtimeprotocol.OnboardingPackageReviewRequest, send func(*http.Request, bool) (*http.Response, error), files platform.FileStore) (runtimeprotocol.OnboardingPackageReviewAnswer, error) {
	steps, err := ResolveOnboardingPlan(ctx, resolver, onboardingCacheTenant, index, req, send, files)
	if err != nil {
		return runtimeprotocol.OnboardingPackageReviewAnswer{}, err
	}
	if len(steps) == 0 {
		return runtimeprotocol.OnboardingPackageReviewAnswer{}, fmt.Errorf("Select a starter package to review")
	}
	target := steps[len(steps)-1]
	var desc platform.PackageDescriptor
	origin := "index"
	sha := target.Sha256
	if target.Preview != nil {
		desc = target.Preview.Descriptor
		origin = target.Preview.Origin
		sha = cmp.Or(target.Preview.ArtifactSha256, target.Preview.Digest)
	} else if found, ok := packagedesc.Find(index, target.ID, target.Version); ok {
		desc = found
	}
	deps := make([]runtimeprotocol.OnboardingDependencyStep, 0, len(steps)-1)
	for _, dep := range steps[:len(steps)-1] {
		deps = append(deps, runtimeprotocol.OnboardingDependencyStep{
			ID:      dep.ID,
			Version: dep.Version,
			Title:   dep.Title,
			Source:  dep.Source,
			URL:     dep.URL,
			Sha256:  dep.Sha256,
		})
	}
	apps, roles := DescribeBlueprintSurface(resolver, desc)
	return runtimeprotocol.OnboardingPackageReviewAnswer{
		Descriptor:   desc,
		Origin:       origin,
		Sha256:       sha,
		Dependencies: deps,
		Applications: apps,
		Roles:        roles,
	}, nil
}

func ServeOnboardingCatalog(w http.ResponseWriter, r *http.Request, index *runtimeprotocol.PackageIndex, send func(*http.Request, bool) (*http.Response, error), files platform.FileStore) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(OnboardingCatalog(r.Context(), index, r.URL.Query().Get("libraryUrl"), send, files))
}

func ServeOnboardingReview(w http.ResponseWriter, r *http.Request, resolver publication.Resolver, index *runtimeprotocol.PackageIndex, send func(*http.Request, bool) (*http.Response, error), files platform.FileStore) {
	var req runtimeprotocol.OnboardingPackageReviewRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	ans, err := ReviewOnboardingPackage(r.Context(), resolver, index, req, send, files)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(ans)
}
