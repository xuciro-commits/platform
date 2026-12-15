package packages

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/services/resources/publication"

	"slices"
	"strings"
	"sync"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
	packagedesc "platformserver/services/devops/descriptor"
	build "platformserver/services/resources/authoring"
)

type Owner struct {
	mu               sync.Mutex
	tenant           string
	resolver         publication.Resolver
	packages         map[string]*protocol.InstalledPackage
	packageSources   map[string]protocol.PackageSource
	packageLibraries map[string]protocol.PackageLibrary
	flowClosures     map[string][]string
	host             protocol.PackageHost
	cache            *ownerCache
}

func New(tenant string, resolver publication.Resolver) *Owner {
	return &Owner{tenant: tenant, resolver: resolver, packages: map[string]*protocol.InstalledPackage{}, cache: newOwnerCache()}
}

func cloneInstalledPackageValue(p *protocol.InstalledPackage) protocol.InstalledPackage {
	cp := *p
	cp.Contributions = slices.Clone(p.Contributions)
	cp.DemoRecords = slices.Clone(p.DemoRecords)
	cp.Retained = slices.Clone(p.Retained)
	cp.Migration = p.Migration.Clone()
	return cp
}

func cloneInstalledPackages(src map[string]*protocol.InstalledPackage) map[string]*protocol.InstalledPackage {
	out := make(map[string]*protocol.InstalledPackage, len(src))
	for k, p := range src {
		if p == nil {
			out[k] = nil
			continue
		}
		cp := *p
		cp.Contributions = slices.Clone(cp.Contributions)
		cp.DemoRecords = slices.Clone(cp.DemoRecords)
		cp.Retained = slices.Clone(cp.Retained)
		cp.Migration = cp.Migration.Clone()
		out[k] = &cp
	}
	return out
}

func (d *Owner) ForkPackages() protocol.ConsolePackages {
	d.mu.Lock()
	defer d.mu.Unlock()
	return &Owner{
		tenant:           d.tenant,
		resolver:         d.resolver,
		packages:         cloneInstalledPackages(d.packages),
		packageSources:   maps.Clone(d.packageSources),
		packageLibraries: maps.Clone(d.packageLibraries),
		flowClosures:     protocol.CloneFlowClosures(d.flowClosures),
		host:             d.host,
		cache:            d.cache,
	}
}

func (d *Owner) Attach(host protocol.PackageHost) { d.host = host }

func (d *Owner) buildWatermark() string {
	if d.host != nil {
		for _, app := range d.host.Apps() {
			if app.Manifest().ID == build.ID && app.Authority() != nil {
				if last := app.Authority().LastAccepted(d.tenant); last != nil && last.GetChangeId() != "" {
					return last.GetChangeId()
				}
			}
		}
	}
	return "chg-0"
}

func (d *Owner) BindPackageIndex(index *protocol.PackageIndex) {
	d.cache.mu.Lock()
	d.cache.index = index
	d.cache.mu.Unlock()
	d.cache.invalidateViews()
}

// The package source is host configuration shared by all read images.
func (d *Owner) BoundIndex() *protocol.PackageIndex {
	d.cache.mu.Lock()
	defer d.cache.mu.Unlock()
	return d.cache.index
}

func (d *Owner) SnapshotState() protocol.PackageState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return protocol.PackageState{Packages: maps.Clone(d.packages), Sources: maps.Clone(d.packageSources), Libraries: maps.Clone(d.packageLibraries), FlowClosures: protocol.CloneFlowClosures(d.flowClosures)}
}

func (d *Owner) Restore(s protocol.PackageState) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.packages = s.Packages
	d.packageSources = s.Sources
	d.packageLibraries = s.Libraries
	d.flowClosures = protocol.CloneFlowClosures(s.FlowClosures)
	if d.packages == nil {
		d.packages = map[string]*protocol.InstalledPackage{}
	}

}

func (d *Owner) HasRetainedFlowClosure(ref platform.AssetRef, version int, dependencies string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return protocol.HasFlowClosure(d.flowClosures, ref, version, dependencies)
}

func (d *Owner) Prepare(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	apply, err := d.decide(c, s)
	if apply == nil {
		return nil, err
	}
	return func(r *pb.ChangeRecord) {
		d.mu.Lock()
		defer d.mu.Unlock()
		apply(r)
		d.cache.invalidateViews()
	}, err
}

var _ protocol.BlueprintCatalog = (*Owner)(nil)

const (
	SchemaPackageInstall   = "platform.package.install"
	SchemaPackageUpgrade   = "platform.package.upgrade"
	SchemaPackageDowngrade = "platform.package.downgrade"
	SchemaPackageRollback  = "platform.package.rollback"
	SchemaPackageDrain     = "platform.package.drain"
	SchemaPackageRetire    = "platform.package.retire"
	SchemaPackageClearDemo = "platform.package.clear-demo"
	SchemaPackageLoadDemo  = "platform.package.load-demo"
	platformCompatibility  = "1"
)

func Actions(entityActions func(platform.RecordType) []platform.Action) []platform.Action {
	admin := []string{"admin"}
	fields := []platform.Field{{Name: "id", Type: "string", Required: true, Description: "The package's ID"},
		{Name: "version", Type: "string", Description: "The version; empty: the newest the index offers"},
		{Name: "namespace", Type: "string", Description: "The API name of the managed project its types and actions take; empty: the package's own. An installed package keeps its name"}}
	return append(entityActions(listingRecordType()), []platform.Action{
		{Schema: SchemaListingSubmit, Target: protocol.PackageListingType, Capability: "packages", Title: "Submit package for listing",
			Description: "Submit a frozen version uploaded to this directory workspace.", Payload: []platform.Field{{Name: "sha256", Label: "SHA-256", Type: "string", Required: true}}, Roles: []string{platform.AnyMember}, New: true},
		{Schema: SchemaPackageImport, Target: protocol.PackageType, Capability: "packages", Title: "Add reviewed package", Description: "Keep exactly the reviewed package in this tenant's available library; install separately.", Payload: []platform.Field{{Name: "id", Type: "string", Required: true}, {Name: "digest", Type: "string", Required: true}}, Roles: admin},
		{Schema: SchemaPackageRemoveSource, Target: protocol.PackageType, Capability: "packages", Title: "Remove package source", Description: "Remove an uninstalled source from the library; installed artifacts and business history stay.", Payload: []platform.Field{{Name: "id", Type: "string", Required: true}, {Name: "digest", Type: "string", Required: true}}, Roles: admin},
		{Schema: SchemaPackageLibraryAdd, Target: protocol.PackageType, Capability: "packages", Title: "Add package library", Description: "Register a remote catalog address so its package versions appear in this tenant's marketplace.", Payload: []platform.Field{{Name: "url", Type: "string", Required: true}, {Name: "title", Type: "string"}}, Roles: admin},
		{Schema: SchemaPackageLibraryRemove, Target: protocol.PackageType, Capability: "packages", Title: "Remove package library", Description: "Remove a remote catalog address from this tenant's marketplace; installed packages stay.", Payload: []platform.Field{{Name: "id", Type: "string", Required: true}}, Roles: admin},
		{Schema: SchemaPackageInstall, Target: protocol.PackageType, Capability: "packages", Title: "Install package",
			Description: "Precheck a package's requirements and register the contributions it brings.", Payload: fields, Roles: admin},
		{Schema: SchemaPackageUpgrade, Target: protocol.PackageType, Capability: "packages", Title: "Upgrade package",
			Description: "Replace an installed package's version, keeping the artifact it replaced.", Payload: fields, Roles: admin},
		{Schema: SchemaPackageDowngrade, Target: protocol.PackageType, Capability: "packages", Title: "Downgrade package",
			Description: "Switch to an older exact version only when its storage and extensions remain compatible; the replaced artifact stays retained.", Payload: fields, Roles: admin},
		{Schema: SchemaPackageRollback, Target: protocol.PackageType, Capability: "packages", Title: "Roll back package",
			Description: "Restore the immediately previous retained version only when its storage and extensions remain compatible.", Payload: fields, Roles: admin},
		{Schema: SchemaPackageMigrate, Target: protocol.PackageType, Capability: "packages", Title: "Resume package migration",
			Description: "Resume or retry a checkpointed package business migration from its saved cursor.",
			Payload:     []platform.Field{{Name: "id", Type: "string", Required: true, Description: "The package's ID"}}, Roles: admin},
		{Schema: SchemaPackageMigrationState, Target: protocol.PackageType, Capability: "packages", Title: "Record package migration checkpoint",
			Description: "Record deterministic progress, checkpoint or completion of an accepted package business migration.",
			Payload:     []platform.Field{{Name: "id", Type: "string", Required: true}}, Automation: true},
		{Schema: SchemaPackageDrain, Target: protocol.PackageType, Capability: "packages", Title: "Mark package for uninstall",
			Description: "Check dependent products and mark the package for uninstall. New use is not blocked until runtime draining is enabled; finish work in flight before retiring.",
			Payload:     []platform.Field{{Name: "id", Type: "string", Required: true}}, Roles: admin},
		{Schema: SchemaPackageRetire, Target: protocol.PackageType, Capability: "packages", Title: "Retire package",
			Description: "Archive the package's managed definitions and project; business records, extensions, history and artifacts stay.",
			Payload:     []platform.Field{{Name: "id", Type: "string", Required: true}}, Roles: admin},
		{Schema: SchemaPackageClearDemo, Target: protocol.PackageType, Capability: "packages", Title: "Clear demo data",
			Description: "Archive the sample records installed with this package so you can start with your own data.",
			Payload:     []platform.Field{{Name: "id", Type: "string", Required: true, Description: "The package's ID"}}, Roles: admin},
		{Schema: SchemaPackageLoadDemo, Target: protocol.PackageType, Capability: "packages", Title: "Load demo data",
			Description: "Load the sample records shipped with this package so you can explore the app with realistic data.",
			Payload:     []platform.Field{{Name: "id", Type: "string", Required: true, Description: "The package's ID"}}, Roles: admin},
	}...)
}

func LoadPackageIndex(resolver publication.Resolver, dir string) (*protocol.PackageIndex, error) {
	index := &protocol.PackageIndex{Directory: dir}
	if dir == "" {
		return index, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("package index %s: %w", dir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("package index %s: %w", entry.Name(), err)
		}
		var list []platform.PackageDescriptor
		if err := json.Unmarshal(raw, &list); err != nil {
			var one platform.PackageDescriptor
			if err := json.Unmarshal(raw, &one); err != nil {
				return nil, fmt.Errorf("package index %s: %w", entry.Name(), err)
			}
			list = []platform.PackageDescriptor{one}
		}
		for _, p := range list {
			if err := packagedesc.Validate(p, resolver.WithDependencies); err != nil {
				return nil, fmt.Errorf("package index %s: %w", entry.Name(), err)
			}
			index.Packages = append(index.Packages, p)
		}
	}
	slices.SortFunc(index.Packages, func(a, b platform.PackageDescriptor) int {
		if a.ID != b.ID {
			return strings.Compare(a.ID, b.ID)
		}
		return packagedesc.ComparePackageVersions(a.Version, b.Version)
	})
	return index, nil
}

func BlueprintCandidate(resolver publication.Resolver, b platform.PackageBlueprint, owner build.ConstructionDrafts, code []platform.ReleaseAsset) (protocol.ReleaseCandidate, error) {
	return candidateCached(nil, resolver, b, owner.CompleteBlueprintAssets, code)
}

func (d *Owner) sealedPackageDescriptor(id, version, artifact string) (platform.PackageDescriptor, error) {
	key := [3]string{id, version, artifact}
	raw, err := d.host.GetPackageArtifact(ArtifactKey(d.tenant, id, version))
	if err != nil {
		return platform.PackageDescriptor{}, err
	}
	sealed := sha256.Sum256(raw)
	if "sha256:"+hex.EncodeToString(sealed[:]) != artifact {
		return platform.PackageDescriptor{}, fmt.Errorf("the retained package descriptor content differs")
	}
	if hit, ok := d.cache.loadSealed(key); ok {
		return hit, nil
	}
	var descriptor platform.PackageDescriptor
	if json.Unmarshal(raw, &descriptor) != nil || descriptor.ID != id || descriptor.Version != version {
		return platform.PackageDescriptor{}, fmt.Errorf("the retained package descriptor is unavailable")
	}
	if artifact != "" {
		d.cache.storeSealed(key, descriptor)
	}
	return descriptor, nil
}

func (d *Owner) BlueprintViews() []protocol.PackageView {
	d.mu.Lock()
	var installed []protocol.InstalledPackage
	for _, p := range d.packages {
		if p.State == "active" {
			installed = append(installed, *p)
		}
	}
	d.mu.Unlock()
	out := []protocol.PackageView{}
	for _, p := range installed {
		descriptor, err := d.sealedPackageDescriptor(p.ID, p.Version, p.Artifact)
		if err != nil || descriptor.Blueprint == nil {
			continue
		}
		copy := p
		out = append(out, protocol.PackageView{Descriptor: descriptor, Installed: &copy, Precheck: protocol.Precheck{ID: p.ID, Version: p.Version, OK: true}, Source: "installed"})
	}
	slices.SortFunc(out, func(a, b protocol.PackageView) int { return strings.Compare(a.Descriptor.ID, b.Descriptor.ID) })
	withKinds(out)
	return out
}

func withKinds(views []protocol.PackageView) {
	descriptors := make([]platform.PackageDescriptor, 0, len(views))
	for _, view := range views {
		if view.Descriptor.Blueprint != nil {
			descriptors = append(descriptors, view.Descriptor)
		}
	}
	kinds := packagedesc.PackageKinds(descriptors)
	for i := range views {
		if views[i].Descriptor.Blueprint != nil {
			views[i].Kind = packagedesc.Kind(views[i].Descriptor, kinds)
		}
	}
}

func (d *Owner) InstalledPackages() map[string]*protocol.InstalledPackage {
	return d.packagesOf()
}

func (d *Owner) PackageSeed(id string) ([]json.RawMessage, bool) {
	held := d.packagesOf()[id]
	if held == nil || held.Artifact == "" {
		return nil, false
	}
	descriptor, err := d.sealedPackageDescriptor(held.ID, held.Version, held.Artifact)
	if held.DemoCleared {
		seeds := make([]json.RawMessage, 0, len(held.DemoRecords))
		for _, ref := range held.DemoRecords {
			typ, id, ok := strings.Cut(ref, "/")
			if ok && typ != "" && id != "" {
				seeds = append(seeds, platform.Raw(map[string]string{"kind": "cleared", "type": typ, "id": id}))
			}
		}
		if err == nil && descriptor.Blueprint != nil {
			seeds = append(seeds, slices.DeleteFunc(slices.Clone(descriptor.Blueprint.Seed), func(raw json.RawMessage) bool {
				var seed struct{ Kind string }
				return json.Unmarshal(raw, &seed) != nil || seed.Kind != "data"
			})...)
		}
		return seeds, len(seeds) > 0
	}
	if err != nil || descriptor.Blueprint == nil || len(descriptor.Blueprint.Seed) == 0 {
		return nil, false
	}
	if space := cmp.Or(held.Space, held.Namespace); space != "" && space != Space(descriptor) {
		rebound, err := Rebind(descriptor, space)
		if err != nil {
			return nil, false
		}
		descriptor = rebound
	}
	seeds := slices.DeleteFunc(slices.Clone(descriptor.Blueprint.Seed), func(raw json.RawMessage) bool {
		var seed struct{ Kind, Type, ID string }
		return json.Unmarshal(raw, &seed) != nil || seed.Kind != "data" && !slices.Contains(held.DemoRecords, seed.Type+"/"+seed.ID)
	})
	return seeds, len(seeds) > 0
}

func (d *Owner) packageDemoRefs(held *protocol.InstalledPackage) []string {
	if held == nil || held.State == "retired" || held.Artifact == "" {
		return nil
	}
	descriptor, err := d.sealedPackageDescriptor(held.ID, held.Version, held.Artifact)
	if err != nil || descriptor.Blueprint == nil || len(descriptor.Blueprint.Seed) == 0 {
		return nil
	}
	if space := cmp.Or(held.Space, held.Namespace); space != "" && space != Space(descriptor) {
		rebound, err := Rebind(descriptor, space)
		if err != nil {
			return nil
		}
		descriptor = rebound
	}
	demo := make([]string, 0, len(descriptor.Blueprint.Seed))
	seen := make(map[string]bool, len(descriptor.Blueprint.Seed))
	for _, raw := range descriptor.Blueprint.Seed {
		var seed struct {
			Kind string `json:"kind"`
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(raw, &seed) == nil && seed.Kind == "" && seed.Type != "" && seed.ID != "" {
			ref := seed.Type + "/" + seed.ID
			if !seen[ref] {
				seen[ref] = true
				demo = append(demo, ref)
			}
		}
	}
	return demo
}

func (d *Owner) CanLoadDemo(id string) bool {
	held := d.packagesOf()[id]
	refs := d.packageDemoRefs(held)
	if len(refs) == 0 {
		return false
	}
	if held.DemoCleared {
		return true
	}
	for _, ref := range refs {
		if !slices.Contains(held.DemoRecords, ref) {
			return true
		}
	}
	return false
}

func PriorDemo(owner PreparationOwner, id string) []string {
	if owner == nil {
		return nil
	}
	if held := owner.InstalledPackages()[id]; held != nil && held.State == "retired" {
		return held.DemoRecords
	}
	return nil
}

func SeedOf(owner PreparationOwner, id string) ([]json.RawMessage, bool) {
	if owner == nil {
		return nil, false
	}
	return owner.PackageSeed(id)
}

func AttachDemo(views []protocol.ApplicationView, owner PreparationOwner, store *records.Store) []protocol.ApplicationView {
	if owner == nil || len(views) == 0 {
		return views
	}
	state := owner.InstalledPackages()
	if len(state) == 0 {
		return views
	}
	byApp := map[string]*protocol.InstalledPackage{}
	for _, pkg := range state {
		if pkg != nil && pkg.State != "retired" {
			byApp[cmp.Or(pkg.Space, pkg.Namespace)] = pkg
		}
	}
	tenant := ""
	if store != nil && store.Current() != nil {
		tenant = store.Current().Tenant()
	}
	if store != nil && tenant != "" {
		for i := range views {
			if byApp[views[i].Name] != nil {
				continue
			}
			res, ok := build.StoreResourceRow(store, tenant, platform.AssetRef{App: build.ID, Kind: platform.AssetApp, Name: views[i].Name})
			if ok && res.Type == protocol.AppType && res.ManagedBy != "" && !res.Archived {
				if pkg := state[res.ManagedBy]; pkg != nil && pkg.State != "retired" {
					byApp[views[i].Name] = pkg
				}
			}
		}
	} else if store != nil {
		for _, res := range Resources(store) {
			if res.Type == protocol.AppType && res.ManagedBy != "" && !res.Archived {
				if pkg := state[res.ManagedBy]; pkg != nil && pkg.State != "retired" {
					byApp[res.Ref.Name] = pkg
				}
			}
		}
	}
	canInspectRows := store != nil && (store.Current() == nil || store.Current().Backend() == nil || store.Current().View() != nil)
	for i := range views {
		if pkg := byApp[views[i].Name]; pkg != nil {
			hasDemo := len(pkg.DemoRecords) > 0 && !pkg.DemoCleared
			canLoad := owner.CanLoadDemo(pkg.ID)
			if hasDemo && canInspectRows {
				firstOK, lastOK, checked := storeDemoEndpointsPresent(store, pkg.DemoRecords)
				if checked {
					if !firstOK && !lastOK {
						hasDemo = false
					}
					if !firstOK || !lastOK {
						canLoad = true
					}
				}
			}
			views[i].Package = pkg.ID
			views[i].HasDemo = hasDemo
			views[i].CanLoadDemo = canLoad
		}
	}
	return views
}

func storeDemoEndpointsPresent(store *records.Store, refs []string) (firstOK, lastOK, checked bool) {
	var candidates []string
	for _, ref := range refs {
		typ, id, ok := strings.Cut(ref, "/")
		if !ok || typ == "" || id == "" || typ == "enterprise.element" {
			continue
		}
		candidates = append(candidates, ref)
	}
	if len(candidates) == 0 {
		return false, false, false
	}
	check := func(ref string) (present, knownType bool) {
		typ, id, _ := strings.Cut(ref, "/")
		store.Lock()
		defer store.Unlock()
		et := store.Type(typ)
		if et == nil {
			return false, false
		}
		return et.Rows().Get(id) != nil, true
	}
	fPresent, fKnown := check(candidates[0])
	lPresent, lKnown := check(candidates[len(candidates)-1])
	if !fKnown || !lKnown {
		return false, false, false
	}
	return fPresent, lPresent, true
}

func (d *Owner) packagesOf() map[string]*protocol.InstalledPackage {
	d.mu.Lock()
	defer d.mu.Unlock()
	return maps.Clone(d.packages)
}

func (d *Owner) packageIndex() (*protocol.PackageIndex, error) {
	bound := d.BoundIndex()
	if bound.Directory == "" {
		return d.sourceIndex(bound)
	}
	current, _, err := loadCachedPackageIndex(d.resolver, bound.Directory)
	if err != nil {
		return bound, err
	}
	return d.sourceIndex(current)
}

func (d *Owner) precheck(p platform.PackageDescriptor, index *protocol.PackageIndex, planned ...[]platform.PackageDescriptor) protocol.Precheck {
	out := protocol.Precheck{ID: p.ID, Version: p.Version, OK: true}
	var proposed []platform.PackageDescriptor
	if len(planned) > 0 {
		proposed = planned[0]
	}
	if err := packagedesc.Validate(p, d.resolver.WithDependencies); err != nil {
		out.OK, out.Problems = false, []string{err.Error()}
		return out
	}
	if p.Blueprint == nil {
		out.OK = false
		out.Problems = append(out.Problems, "Marketplace installs product versions only; create a version from a saved release candidate")
		return out
	}
	if p.Blueprint != nil {
		var owner build.ConstructionDrafts
		for _, app := range d.host.Apps() {
			if app.Manifest().ID == "build" {
				owner, _ = app.(build.ConstructionDrafts)
				break
			}
		}
		if owner == nil {
			out.Problems = append(out.Problems, "application blueprints need the Build owner")
		} else {
			code, err := d.prerequisiteAssets(p, index, proposed)
			if err == nil {
				_, err = candidateCached(d.cache, d.resolver, *p.Blueprint, owner.CompleteBlueprintAssets, code)
			}
			if err != nil {
				out.Problems = append(out.Problems, err.Error())
			}
		}
	}
	if p.Compatibility != "" && !strings.HasPrefix(platformCompatibility, p.Compatibility) {
		out.Problems = append(out.Problems, fmt.Sprintf("needs platform %s, this host is %s", p.Compatibility, platformCompatibility))
	}
	if p.MinPlatformVersion != "" && packagedesc.ComparePackageVersions(packagedesc.PlatformVersion, p.MinPlatformVersion) < 0 {
		out.Problems = append(out.Problems, fmt.Sprintf("needs platform %s or newer, this host is %s", p.MinPlatformVersion, packagedesc.PlatformVersion))
	}
	installed := d.packagesOf()
	if err := d.verifyPackageVersion(p, installed[p.ID]); err != nil {
		out.Problems = append(out.Problems, err.Error())
	}
	for _, descriptor := range proposed {
		if descriptor.ID != p.ID {
			installed[descriptor.ID] = &protocol.InstalledPackage{ID: descriptor.ID, Version: descriptor.Version, State: "active"}
		}
	}
	for _, requirement := range p.Requires {
		need, constraint := packagedesc.PackageDependency(requirement)
		held, ok := installed[need]
		if !ok || held.State == "retired" {
			if _, offered := packagedesc.Latest(index, need); offered {
				out.Missing = append(out.Missing, need)
			} else {
				out.Problems = append(out.Problems, fmt.Sprintf("requires %s, which is not installed and not in the index", need))
			}
		} else if !packagedesc.PackageVersionMatches(held.Version, constraint) {
			out.Missing = append(out.Missing, requirement)
			out.Problems = append(out.Problems, fmt.Sprintf("requires %s; installed version is %s", requirement, held.Version))
		} else if held.State != "active" {
			out.Missing = append(out.Missing, need)
			out.Problems = append(out.Problems, "A required package is preparing to uninstall")
		}
	}
	if held, ok := installed[p.ID]; ok && held.State != "retired" && held.Version == p.Version {
		out.Problems = append(out.Problems, fmt.Sprintf("version %s is already installed", p.Version))
	}
	views := d.contributionKeys()
	for _, c := range p.Contributions {
		key := p.Namespace + "." + c.View
		if owner, taken := views[key]; taken && owner != p.ID {
			out.Problems = append(out.Problems, fmt.Sprintf("view %s is already brought by %s", key, owner))
		}
	}
	if plan, err := d.packageComposition(p, index, proposed...); err != nil {
		out.Problems = append(out.Problems, err.Error())
	} else {
		out.Bindings = plan.Bindings
	}
	out.OK = len(out.Problems) == 0 && len(out.Missing) == 0
	return out
}

func (d *Owner) contributionKeys() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]string{}
	for id, p := range d.packages {
		if p.State == "retired" {
			continue
		}
		for _, c := range p.Contributions {
			out[p.Namespace+"."+c.View] = id
		}
	}
	return out
}

func ArtifactKey(tenant, id, version string) string {
	return "packages/" + tenant + "/" + id + "/" + version + ".json"
}

func (d *Owner) verifyPackageVersion(descriptor platform.PackageDescriptor, prior *protocol.InstalledPackage) error {
	if prior == nil {
		return nil
	}
	artifact := ""
	if prior.Version == descriptor.Version {
		artifact = prior.Artifact
	} else if i := slices.IndexFunc(prior.Retained, func(r protocol.RetainedArtifact) bool { return r.Version == descriptor.Version }); i >= 0 {
		artifact = prior.Retained[i].Digest
	} else {
		return nil
	}
	if artifact == "" {
		return fmt.Errorf("The original package has no sealed artifact; its contents cannot be verified")
	}
	raw, err := json.Marshal(descriptor)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	if "sha256:"+hex.EncodeToString(sum[:]) != artifact {
		return fmt.Errorf("A package version cannot be replaced; publish a new version")
	}
	_, err = d.sealedPackageDescriptor(descriptor.ID, descriptor.Version, artifact)
	return err
}

func (d *Owner) sealPackageBytes(descriptor platform.PackageDescriptor, directory string) (string, error) {
	if d.host == nil {
		return "", fmt.Errorf("the console is not composed with a tenant")
	}
	raw, err := json.Marshal(descriptor)
	if err != nil {
		return "", err
	}
	key := ArtifactKey(d.tenant, descriptor.ID, descriptor.Version)
	if err := d.host.PutPackageArtifact(key, raw); err != nil {
		return "", fmt.Errorf("seal %s@%s: %w", descriptor.ID, descriptor.Version, err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func (d *Owner) verifySealedPackage(held protocol.InstalledPackage) error {
	if held.Artifact == "" {
		return nil
	}
	key := ArtifactKey(d.tenant, held.ID, held.Version)
	raw, err := d.host.GetPackageArtifact(key)
	if err != nil {
		return fmt.Errorf("sealed artifact of %s@%s is missing: %w", held.ID, held.Version, err)
	}
	sum := sha256.Sum256(raw)
	if got := "sha256:" + hex.EncodeToString(sum[:]); got != held.Artifact {
		return fmt.Errorf("sealed artifact of %s@%s changed", held.ID, held.Version)
	}
	return nil
}

func latestRetained(retained []protocol.RetainedArtifact) (protocol.RetainedArtifact, bool) {
	if len(retained) == 0 {
		return protocol.RetainedArtifact{}, false
	}
	latest := retained[0]
	for _, item := range retained[1:] {
		if !item.At.Before(latest.At) {
			latest = item
		}
	}
	return latest, true
}

func (d *Owner) decide(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	if s.GetSchema().GetName() == SchemaListingSubmit {
		return d.decideListingSubmission(c, s)
	}
	if s.GetSchema().GetName() == SchemaPackageImport || s.GetSchema().GetName() == SchemaPackageRemoveSource {
		return d.decidePackageSource(c, s)
	}
	if s.GetSchema().GetName() == SchemaPackageLibraryAdd || s.GetSchema().GetName() == SchemaPackageLibraryRemove {
		return d.decidePackageLibrary(c, s)
	}
	if s.GetSchema().GetName() == SchemaPackageMigrationState {
		if !c.Automation && !c.Replaying {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
		var mp packageMigrationStatePayload
		if json.Unmarshal(s.GetPayload(), &mp) != nil || mp.ID == "" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		held := d.packagesOf()[mp.ID]
		if held == nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		return func(r *pb.ChangeRecord) {
			cp := cloneInstalledPackageValue(held)
			if mp.Clear {
				cp.Migration = nil
			} else {
				cp.Migration = mp.State.Clone()
			}
			if r != nil && r.GetRecordedTime() != nil {
				cp.ChangedAt = r.GetRecordedTime().AsTime().UTC()
			}
			d.packages[mp.ID] = &cp
		}, nil
	}
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	var p struct {
		ID, Version, Namespace string
	}
	if json.Unmarshal(s.GetPayload(), &p) != nil || p.ID == "" {
		return nil, invalid
	}
	schema := s.GetSchema().GetName()
	if c.IsAI() && schema != SchemaPackageClearDemo && schema != SchemaPackageLoadDemo {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "A person installs, upgrades and retires packages")
	}
	if schema == SchemaPackageMigrate {
		held := d.packagesOf()[p.ID]
		if held == nil || held.State == "retired" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		if held.Migration == nil || (held.Migration.Status != "checkpointed" && held.Migration.Status != "running") {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This package has no checkpointed migration to resume")
		}
		return func(r *pb.ChangeRecord) {
			cp := cloneInstalledPackageValue(held)
			nextMig := *held.Migration
			nextMig.Status = "running"
			nextMig.FailedRecord = ""
			nextMig.Problem = ""
			cp.Migration = &nextMig
			if r != nil && r.GetRecordedTime() != nil {
				cp.ChangedAt = r.GetRecordedTime().AsTime().UTC()
			}
			d.packages[p.ID] = &cp
		}, nil
	}
	if schema == SchemaPackageClearDemo {
		held := d.packagesOf()[p.ID]
		if held == nil || held.State == "retired" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		if len(held.DemoRecords) == 0 || held.DemoCleared {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This package has no demo data to clear")
		}
		return func(*pb.ChangeRecord) {
			copy := cloneInstalledPackageValue(held)
			copy.DemoCleared = true
			copy.ChangedAt = time.Now().UTC()
			d.packages[p.ID] = &copy
		}, nil
	}
	if schema == SchemaPackageLoadDemo {
		held := d.packagesOf()[p.ID]
		if held == nil || held.State == "retired" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		refs := d.packageDemoRefs(held)
		if len(refs) == 0 {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This package has no demo data to load")
		}
		now := time.Now().UTC()
		merged := slices.Clone(held.DemoRecords)
		added := 0
		missing := 0
		for _, ref := range refs {
			typ, id, ok := strings.Cut(ref, "/")
			if !ok || typ == "" || id == "" {
				continue
			}
			live := false
			if typ == "enterprise.element" {
				_, live = c.Element(id, now)
			} else if raw, refusal := c.ReadRecord(typ, id, now); refusal == nil {
				var rec struct {
					Archived bool `json:"archived"`
				}
				live = json.Unmarshal(raw, &rec) == nil && !rec.Archived
			}
			if slices.Contains(merged, ref) {
				if !live {
					missing++
				}
				continue
			}
			if live {
				continue
			}
			merged = append(merged, ref)
			added++
		}
		if !held.DemoCleared && added == 0 && missing == 0 {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This package's demo data is already loaded")
		}
		return func(*pb.ChangeRecord) {
			copy := cloneInstalledPackageValue(held)
			copy.DemoCleared = false
			copy.DemoRecords = merged
			copy.ChangedAt = time.Now().UTC()
			d.packages[p.ID] = &copy
		}, nil
	}
	if schema == SchemaPackageRetire || schema == SchemaPackageDrain {
		installed := d.packagesOf()
		held := installed[p.ID]
		if held == nil || held.State == "retired" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		state := "draining"
		removal := &protocol.PackageRemoval{ID: p.ID}
		impact, err := d.LifecycleImpact(c, p.ID, nil)
		if err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Package impact could not be inspected: {reason}", err.Error())
		}
		removal.Blockers = impact.Dependencies
		if schema == SchemaPackageDrain {
			removal.OK = len(impact.Dependencies) == 0
		} else {
			if held.State != "draining" {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Mark the package for uninstall before retiring it")
			}
			for _, run := range impact.Runs {
				removal.Blockers = append(removal.Blockers, "Work is still in flight: "+run.Kind+"/"+run.ID)
			}
			removal.OK = len(removal.Blockers) == 0
		}
		if !removal.OK {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{reason}", strings.Join(removal.Blockers, "; "))
		}
		if schema == SchemaPackageRetire {
			state = "retired"
		}
		var archive func(*pb.ChangeRecord)
		if schema == SchemaPackageRetire {
			var refusal *platform.Error
			archive, _, refusal = d.host.PrepareManagedPackage(c, platform.PackageDescriptor{ID: p.ID, Namespace: held.Namespace}, nil, true, false, false)
			if refusal != nil {
				return nil, refusal
			}
		}
		return func(r *pb.ChangeRecord) {
			if archive != nil {
				archive(r)
			}
			copy := cloneInstalledPackageValue(held)
			copy.State = state
			copy.ChangedAt = time.Now().UTC()
			d.packages[p.ID] = &copy
		}, nil
	}
	index, indexErr := d.packageIndexFor(p.ID, p.Version, nil)
	if indexErr != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The package index cannot be read: {reason}", indexErr.Error())
	}
	rollback := schema == SchemaPackageRollback
	prior := d.packagesOf()[p.ID]
	var descriptor platform.PackageDescriptor
	var ok bool
	if rollback {
		if prior == nil || prior.State == "retired" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		previous, found := latestRetained(prior.Retained)
		if !found || previous.Version != p.Version {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A rollback can only restore the immediately previous retained version")
		}
		sealed, err := d.sealedPackageDescriptor(p.ID, p.Version, previous.Digest)
		if err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The retained package artifact is unavailable: {reason}", err.Error())
		}
		descriptor, ok = sealed, true
		index = &protocol.PackageIndex{Directory: index.Directory, Packages: slices.Clone(index.Packages)}
		index.Packages = append(index.Packages, descriptor)
	} else {
		descriptor, ok = packagedesc.Find(index, p.ID, p.Version)
	}
	if !ok && p.Version != "" {
		if prior != nil {
			artifact := ""
			if prior.Version == p.Version {
				artifact = prior.Artifact
			} else if i := slices.IndexFunc(prior.Retained, func(r protocol.RetainedArtifact) bool { return r.Version == p.Version }); i >= 0 {
				artifact = prior.Retained[i].Digest
			}
			if artifact == "" {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
			}
			sealed, err := d.sealedPackageDescriptor(p.ID, p.Version, artifact)
			if err != nil {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The retained package artifact is unavailable: {reason}", err.Error())
			}
			descriptor, ok = sealed, true
			index = &protocol.PackageIndex{Directory: index.Directory, Packages: slices.Clone(index.Packages)}
			index.Packages = append(index.Packages, descriptor)
		}
	}
	if !ok {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	if descriptor.Blueprint != nil && p.Version == "" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A versioned package requires its exact version")
	}
	if issues, err := d.extensionUpgradeIssues(c, descriptor, prior, index); err != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Package extensions could not be inspected: {reason}", err.Error())
	} else if len(issues) != 0 {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{reason}", strings.Join(issues, "; "))
	}
	pre := d.precheck(descriptor, index)
	if len(pre.Missing) > 0 {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The package {package} needs {required} installed first", p.ID, strings.Join(pre.Missing, ", "))
	}
	if !pre.OK {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The package {package} cannot be installed: {reason}", p.ID, strings.Join(pre.Problems, "; "))
	}
	upgrade := schema == SchemaPackageUpgrade
	downgrade := schema == SchemaPackageDowngrade
	rollbackUpgrade := false
	if upgrade || downgrade {
		if prior == nil || prior.State == "retired" {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		direction := packagedesc.ComparePackageVersions(descriptor.Version, prior.Version)
		if upgrade && direction <= 0 || downgrade && direction >= 0 {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The requested version is not an {direction} from the installed version", map[bool]string{true: "upgrade", false: "downgrade"}[upgrade])
		}
	} else if rollback {
		direction := packagedesc.ComparePackageVersions(descriptor.Version, prior.Version)
		if direction == 0 {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The retained version is already installed")
		}
		rollbackUpgrade = direction > 0
	} else if prior != nil && prior.State != "retired" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The package {package} is already installed; upgrade it instead", p.ID)
	}
	if prior != nil && prior.Version != descriptor.Version {
		if err := d.verifySealedPackage(*prior); err != nil {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The package {package} cannot be installed: {reason}", p.ID, err.Error())
		}
	}
	sealed, err := d.sealPackageBytes(descriptor, index.Directory)
	if err != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The package {package} cannot be sealed: {reason}", p.ID, err.Error())
	}
	available, assetErr := d.prerequisiteAssets(descriptor, index, nil)
	if assetErr != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{reason}", assetErr.Error())
	}
	space := Space(descriptor)
	namespace := cmp.Or(p.Namespace, space)
	if prior != nil {
		namespace = cmp.Or(prior.Space, space)
	}
	if namespace != space && (space == "" || !publication.ValidName(namespace) || namespace == "build" || platform.OwnerOfType(namespace+".x") != "build") {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The name {name} cannot be used for this package", namespace)
	}
	if descriptor, err = Rebind(descriptor, namespace); err != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{reason}", err.Error())
	}
	prepared := descriptor
	if prior != nil && prior.State == "retired" && prior.Version == descriptor.Version && descriptor.Blueprint != nil {
		blueprint := *descriptor.Blueprint
		blueprint.Seed = nil
		prepared.Blueprint = &blueprint
	}
	hasMigrationChain := false
	if (upgrade || rollbackUpgrade) && prior != nil && prior.State != "retired" {
		if priorDesc, ok := d.SealedReboundDescriptor(descriptor.ID, prior.Version); ok {
			cov, migErr := packagedesc.AnalyzeUpgradeMigrations(&priorDesc, descriptor)
			if migErr != nil {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{reason}", migErr.Error())
			}
			if len(cov.Problems) > 0 {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "{reason}", strings.Join(cov.Problems, "; "))
			}
			hasMigrationChain = len(cov.Chain) > 0
		}
	}
	rollbackCheckpoint := rollback && !rollbackUpgrade && prior != nil && prior.Migration != nil &&
		(prior.Migration.Status == "checkpointed" || prior.Migration.Status == "running") &&
		prior.Migration.From == descriptor.Version
	install, closures, refusal := d.host.PrepareManagedPackage(c, prepared, available, false, upgrade || rollbackUpgrade, downgrade || rollback && !rollbackUpgrade)
	if refusal != nil {
		return nil, refusal
	}
	return func(r *pb.ChangeRecord) {
		if install != nil {
			install(r)
		}
		d.flowClosures = protocol.MergeFlowClosures(d.flowClosures, closures)
		now := time.Now().UTC()
		if r != nil && r.GetRecordedTime() != nil {
			now = r.GetRecordedTime().AsTime().UTC()
		}
		if d.packages == nil {
			d.packages = map[string]*protocol.InstalledPackage{}
		}
		prior := d.packages[descriptor.ID]
		installed := &protocol.InstalledPackage{ID: descriptor.ID, Version: descriptor.Version, Namespace: descriptor.Namespace,
			Title: descriptor.Title, State: "active", Contributions: descriptor.Contributions, Digest: descriptor.ArtifactDigest,
			Artifact: sealed, InstalledAt: now, ChangedAt: now, Space: namespace}
		if prior != nil {
			installed.DemoRecords = slices.Clone(prior.DemoRecords)
			installed.DemoCleared = prior.DemoCleared
		} else if descriptor.Blueprint != nil && len(descriptor.Blueprint.Seed) > 0 {
			demo := make([]string, 0, len(descriptor.Blueprint.Seed))
			seenDemo := make(map[string]bool, len(descriptor.Blueprint.Seed))
			for _, raw := range descriptor.Blueprint.Seed {
				var seed struct {
					Kind string `json:"kind"`
					Type string `json:"type"`
					ID   string `json:"id"`
				}
				if json.Unmarshal(raw, &seed) == nil && seed.Kind == "" && seed.Type != "" && seed.ID != "" {
					ref := seed.Type + "/" + seed.ID
					if !seenDemo[ref] {
						seenDemo[ref] = true
						demo = append(demo, ref)
					}
				}
			}
			installed.DemoRecords = demo
		}
		if prior != nil {
			installed.InstalledAt = prior.InstalledAt
			installed.Retained = slices.DeleteFunc(slices.Clone(prior.Retained), func(r protocol.RetainedArtifact) bool {
				return r.Version == descriptor.Version || r.Version == prior.Version
			})
			if prior.Version != descriptor.Version {
				retained := prior.Artifact
				if retained == "" {
					retained = prior.Digest
				}
				installed.Retained = append(installed.Retained, protocol.RetainedArtifact{Version: prior.Version, Digest: retained, At: now})
			}
		}
		if hasMigrationChain && prior != nil {
			installed.Migration = &protocol.PackageMigrationState{
				From:       prior.Version,
				To:         descriptor.Version,
				Status:     "running",
				StartedAt:  now,
				BaseChange: d.buildWatermark(),
			}
		} else if rollbackCheckpoint && prior != nil && prior.Migration != nil {
			installed.Migration = &protocol.PackageMigrationState{
				From:       prior.Migration.From,
				To:         prior.Migration.To,
				Status:     "rolling_back",
				StartedAt:  prior.Migration.StartedAt,
				BaseChange: prior.Migration.BaseChange,
			}
		}
		d.packages[descriptor.ID] = installed
	}, nil
}

// Cached metadata may only be served while all installed and retained artifacts still verify.
func (d *Owner) packageViewArtifactsHealthy() bool {
	for _, held := range d.packagesOf() {
		if held.Artifact != "" {
			if _, err := d.sealedPackageDescriptor(held.ID, held.Version, held.Artifact); err != nil {
				return false
			}
		}
		for _, ret := range held.Retained {
			if ret.Digest != "" {
				if _, err := d.sealedPackageDescriptor(held.ID, ret.Version, ret.Digest); err != nil {
					return false
				}
			}
		}
	}
	return true
}

func (d *Owner) PackageViews() []protocol.PackageView {
	bound := d.BoundIndex()
	var (
		index    *protocol.PackageIndex
		dirStamp string
		indexErr error
	)
	if bound.Directory == "" {
		index, indexErr = d.sourceIndex(bound)
	} else {
		var current *protocol.PackageIndex
		current, dirStamp, indexErr = loadCachedPackageIndex(d.resolver, bound.Directory)
		if indexErr != nil {
			index = bound
		} else {
			index, indexErr = d.sourceIndex(current)
		}
	}
	cacheKey := ""
	if indexErr == nil && d.packageViewArtifactsHealthy() {
		cacheKey = d.viewsFingerprint(dirStamp, bound)
		if cached, ok := d.cache.loadViews(cacheKey); ok {
			return cached
		}
	}
	out := []protocol.PackageView{}
	installed := d.packagesOf()
	products := map[string]platform.ProductVersionView{}
	if d.host != nil {
		for _, version := range d.host.ProductVersions() {
			products[version.Product+"@"+version.Version] = version
		}
	}
	listed := map[string]bool{}
	for _, descriptor := range index.Packages {
		if descriptor.Blueprint == nil {
			continue
		}
		pre := d.precheck(descriptor, index)
		if err := catalogueErrorFor(index, indexErr, descriptor.ID, descriptor.Version, &descriptor); err != nil {
			pre.OK = false
			pre.Problems = append(pre.Problems, err.Error())
		}
		view := protocol.PackageView{Descriptor: descriptor, Precheck: pre, Plan: d.installationPlan(descriptor, index), Source: "index", Space: Space(descriptor)}
		if product, found := products[descriptor.ID+"@"+descriptor.Version]; found {
			view.Source, view.Product, view.Candidate = "product", product.Product, product.Candidate
		}
		d.mu.Lock()
		for digest, source := range d.packageSources {
			if source.ID == descriptor.ID && source.Version == descriptor.Version {
				view.Source, view.Origin, view.SourceDigest = "imported", source.Origin, digest
				break
			}
		}
		d.mu.Unlock()
		if held := installed[descriptor.ID]; held != nil {
			copy := cloneInstalledPackageValue(held)
			view.Installed = &copy
			direction := packagedesc.ComparePackageVersions(descriptor.Version, held.Version)
			view.Update = held.State == "active" && direction > 0
			view.Downgrade = held.State == "active" && direction < 0
			previous, found := latestRetained(held.Retained)
			view.Rollback = held.State == "active" && direction != 0 && found && previous.Version == descriptor.Version
			view.Removal = d.packageRemoval(descriptor.ID)
			if err := d.verifyPackageVersion(descriptor, held); err != nil {
				view.Precheck.OK = false
				view.Plan.Problems = append(view.Plan.Problems, err.Error())
				view.Update, view.Downgrade, view.Rollback = false, false, false
			}
		}
		out = append(out, view)
		listed[descriptor.ID+"@"+descriptor.Version] = true
	}
	d.mu.Lock()
	for digest, source := range d.packageSources {
		key := source.ID + "@" + source.Version
		if listed[key] || installed[source.ID] != nil && installed[source.ID].Version == source.Version {
			continue
		}
		err := catalogueErrorFor(index, indexErr, source.ID, source.Version, nil)
		if err == nil {
			continue
		}
		out = append(out, protocol.PackageView{Descriptor: platform.PackageDescriptor{ID: source.ID, Version: source.Version, Title: source.ID}, Source: "imported", Origin: source.Origin, SourceDigest: digest, Precheck: protocol.Precheck{ID: source.ID, Version: source.Version, Problems: []string{err.Error()}}, Plan: protocol.PackageInstallPlan{Problems: []string{err.Error()}}})
		listed[key] = true
	}
	d.mu.Unlock()
	for _, held := range installed {
		if listed[held.ID+"@"+held.Version] {
			continue
		}
		descriptor := platform.PackageDescriptor{ID: held.ID, Version: held.Version, Title: held.Title, Namespace: held.Namespace, Contributions: held.Contributions}
		pre := protocol.Precheck{ID: held.ID, Version: held.Version}
		if held.Artifact != "" {
			if sealed, err := d.sealedPackageDescriptor(held.ID, held.Version, held.Artifact); err == nil {
				descriptor = sealed
			} else {
				pre.Problems = append(pre.Problems, err.Error())
			}
		}
		sealedIndex := &protocol.PackageIndex{Directory: index.Directory, Packages: slices.Clone(index.Packages)}
		sealedIndex.Packages = append(sealedIndex.Packages, descriptor)
		problems := pre.Problems
		pre = d.precheck(descriptor, sealedIndex)
		if len(problems) > 0 {
			pre.OK = false
			pre.Problems = append(pre.Problems, problems...)
		}
		copy := cloneInstalledPackageValue(held)
		out = append(out, protocol.PackageView{Descriptor: descriptor, Installed: &copy, Precheck: pre, Plan: d.installationPlan(descriptor, sealedIndex), Source: "installed", Removal: d.packageRemoval(held.ID)})
	}
	for _, held := range installed {
		if held.State != "active" {
			continue
		}
		for _, retained := range held.Retained {
			if listed[held.ID+"@"+retained.Version] {
				continue
			}
			descriptor, err := d.sealedPackageDescriptor(held.ID, retained.Version, retained.Digest)
			copy := cloneInstalledPackageValue(held)
			view := protocol.PackageView{Source: "retained", Installed: &copy, Descriptor: descriptor}
			view.Downgrade = err == nil && packagedesc.ComparePackageVersions(retained.Version, held.Version) < 0
			previous, found := latestRetained(held.Retained)
			view.Rollback = err == nil && packagedesc.ComparePackageVersions(retained.Version, held.Version) != 0 && found && previous.Version == retained.Version
			if err != nil {
				descriptor = platform.PackageDescriptor{ID: held.ID, Version: retained.Version, Namespace: held.Namespace, Title: held.Title}
				view.Descriptor = descriptor
				view.Precheck.Problems = []string{err.Error()}
			} else {
				sealedIndex := &protocol.PackageIndex{Directory: index.Directory, Packages: slices.Clone(index.Packages)}
				sealedIndex.Packages = append(sealedIndex.Packages, descriptor)
				view.Descriptor, view.Precheck, view.Plan = descriptor, d.precheck(descriptor, sealedIndex), d.installationPlan(descriptor, sealedIndex)
			}
			listed[held.ID+"@"+retained.Version] = true
			out = append(out, view)
		}
	}
	slices.SortFunc(out, func(a, b protocol.PackageView) int {
		if a.Descriptor.ID != b.Descriptor.ID {
			return strings.Compare(a.Descriptor.ID, b.Descriptor.ID)
		}
		return packagedesc.ComparePackageVersions(a.Descriptor.Version, b.Descriptor.Version)
	})
	withKinds(out)
	if cacheKey != "" {
		d.cache.storeViews(cacheKey, out)
	}
	return out
}

func (d *Owner) Contributions() []protocol.Contribution {
	out := []protocol.Contribution{}
	if d.host != nil {
		for _, app := range d.host.Apps() {
			manifest := app.Manifest()
			for _, page := range manifest.Pages {
				out = append(out, protocol.Contribution{Key: manifest.ID + "." + page.Name, View: page.Name, Title: page.Title,
					Kind: "view", App: manifest.ID, Source: manifest.ID, State: "active"})
			}
		}
	}
	d.mu.Lock()
	for _, p := range d.packages {
		if p.State == "retired" {
			continue
		}
		for _, c := range p.Contributions {
			surface := c.Surface
			if surface == "" {
				surface = "work"
			}
			kind := c.Kind
			if kind == "" {
				kind = "view"
			}
			out = append(out, protocol.Contribution{Key: p.Namespace + "." + c.View, View: c.View, Surface: surface, Title: c.Title,
				Kind: kind, App: c.App, Source: p.ID, State: p.State})
		}
	}
	d.mu.Unlock()
	slices.SortFunc(out, func(a, b protocol.Contribution) int { return strings.Compare(a.Key, b.Key) })
	return out
}

func (d *Owner) resolveIndexForLookup() (*protocol.PackageIndex, string, *protocol.PackageIndex, error) {
	bound := d.BoundIndex()
	if bound.Directory == "" {
		idx, err := d.sourceIndex(bound)
		return bound, "", idx, err
	}
	current, stamp, err := loadCachedPackageIndex(d.resolver, bound.Directory)
	if err != nil {
		return bound, stamp, bound, err
	}
	idx, err := d.sourceIndex(current)
	return bound, stamp, idx, err
}

func (d *Owner) PackageViewFor(id, version string) (*protocol.PackageView, error) {
	bound, dirStamp, index, indexErr := d.resolveIndexForLookup()
	if indexErr == nil && d.packageViewArtifactsHealthy() {
		if cached, ok := d.cache.loadViews(d.viewsFingerprint(dirStamp, bound)); ok {
			return FindView(cached, id, version), nil
		}
	}
	installed := d.packagesOf()
	held := installed[id]
	if descriptor, found := packagedesc.Find(index, id, version); found && descriptor.Blueprint != nil {
		pre := d.precheck(descriptor, index)
		if err := catalogueErrorFor(index, indexErr, descriptor.ID, descriptor.Version, &descriptor); err != nil {
			pre.OK = false
			pre.Problems = append(pre.Problems, err.Error())
		}
		view := protocol.PackageView{Descriptor: descriptor, Precheck: pre, Plan: d.installationPlan(descriptor, index), Source: "index", Space: Space(descriptor)}
		if d.host != nil {
			for _, pv := range d.host.ProductVersions() {
				if pv.Product == descriptor.ID && pv.Version == descriptor.Version {
					view.Source, view.Product, view.Candidate = "product", pv.Product, pv.Candidate
					break
				}
			}
		}
		d.mu.Lock()
		for digest, src := range d.packageSources {
			if src.ID == descriptor.ID && src.Version == descriptor.Version {
				view.Source, view.Origin, view.SourceDigest = "imported", src.Origin, digest
				break
			}
		}
		d.mu.Unlock()
		if held != nil {
			cp := cloneInstalledPackageValue(held)
			view.Installed = &cp
			direction := packagedesc.ComparePackageVersions(descriptor.Version, held.Version)
			view.Update = held.State == "active" && direction > 0
			view.Downgrade = held.State == "active" && direction < 0
			previous, ok := latestRetained(held.Retained)
			view.Rollback = held.State == "active" && direction != 0 && ok && previous.Version == descriptor.Version
			view.Removal = d.packageRemoval(descriptor.ID)
			if err := d.verifyPackageVersion(descriptor, held); err != nil {
				view.Precheck.OK = false
				view.Plan.Problems = append(view.Plan.Problems, err.Error())
				view.Update, view.Downgrade, view.Rollback = false, false, false
			}
		}
		single := []protocol.PackageView{view}
		withKinds(single)
		return &single[0], nil
	}
	if held != nil && held.Version == version {
		descriptor := platform.PackageDescriptor{ID: held.ID, Version: held.Version, Title: held.Title, Namespace: held.Namespace, Contributions: held.Contributions}
		if held.Artifact != "" {
			sealed, err := d.sealedPackageDescriptor(held.ID, held.Version, held.Artifact)
			if err != nil {
				return nil, err
			}
			descriptor = sealed
		}
		sealedIndex := &protocol.PackageIndex{Directory: index.Directory, Packages: append(slices.Clone(index.Packages), descriptor)}
		cp := cloneInstalledPackageValue(held)
		single := []protocol.PackageView{{Descriptor: descriptor, Installed: &cp, Precheck: d.precheck(descriptor, sealedIndex), Plan: d.installationPlan(descriptor, sealedIndex), Source: "installed", Removal: d.packageRemoval(held.ID)}}
		withKinds(single)
		return &single[0], nil
	}
	if held != nil && held.State == "active" {
		for _, retained := range held.Retained {
			if retained.Version != version {
				continue
			}
			descriptor, err := d.sealedPackageDescriptor(held.ID, retained.Version, retained.Digest)
			cp := cloneInstalledPackageValue(held)
			view := protocol.PackageView{Source: "retained", Installed: &cp, Descriptor: descriptor}
			view.Downgrade = err == nil && packagedesc.ComparePackageVersions(retained.Version, held.Version) < 0
			previous, ok := latestRetained(held.Retained)
			view.Rollback = err == nil && packagedesc.ComparePackageVersions(retained.Version, held.Version) != 0 && ok && previous.Version == retained.Version
			if err != nil {
				view.Descriptor = platform.PackageDescriptor{ID: held.ID, Version: retained.Version, Namespace: held.Namespace, Title: held.Title}
				view.Precheck.Problems = []string{err.Error()}
			} else {
				sealedIndex := &protocol.PackageIndex{Directory: index.Directory, Packages: append(slices.Clone(index.Packages), descriptor)}
				view.Precheck, view.Plan = d.precheck(descriptor, sealedIndex), d.installationPlan(descriptor, sealedIndex)
			}
			single := []protocol.PackageView{view}
			withKinds(single)
			return &single[0], nil
		}
	}
	return nil, nil
}

func (d *Owner) ReviewViews(id, version string) ([]protocol.PackageView, *protocol.PackageView) {
	bound, dirStamp, index, indexErr := d.resolveIndexForLookup()
	if indexErr == nil && d.packageViewArtifactsHealthy() {
		if cached, ok := d.cache.loadViews(d.viewsFingerprint(dirStamp, bound)); ok {
			return cached, FindView(cached, id, version)
		}
	}
	chosen, err := d.PackageViewFor(id, version)
	if err != nil || chosen == nil {
		return nil, nil
	}
	views := []protocol.PackageView{*chosen}
	installed := d.packagesOf()
	for pkgID, held := range installed {
		if held == nil || held.State == "retired" {
			continue
		}
		if pkgID == chosen.Descriptor.ID && held.Version == chosen.Descriptor.Version {
			continue
		}
		var desc platform.PackageDescriptor
		if held.Artifact != "" {
			if sealed, sErr := d.sealedPackageDescriptor(pkgID, held.Version, held.Artifact); sErr == nil {
				desc = sealed
			}
		}
		if desc.ID == "" && held.Artifact == "" {
			if foundDesc, ok := packagedesc.Find(index, pkgID, held.Version); ok {
				desc = foundDesc
			}
		}
		if desc.ID != "" {
			cp := cloneInstalledPackageValue(held)
			views = append(views, protocol.PackageView{Descriptor: desc, Installed: &cp, Source: "installed"})
		}
	}
	return views, &views[0]
}

func (d *Owner) PreparationCandidate(b platform.PackageBlueprint, complete func([]platform.ReleaseAsset) ([]platform.ReleaseAsset, error), code []platform.ReleaseAsset) (protocol.ReleaseCandidate, error) {
	return candidateCached(d.cache, d.resolver, b, complete, code)
}

func ChangesDefinitions(schema string) bool {
	switch schema {
	case SchemaPackageInstall, SchemaPackageUpgrade, SchemaPackageRollback, SchemaPackageDowngrade, SchemaPackageMigrate:
		return true
	}
	return false
}
