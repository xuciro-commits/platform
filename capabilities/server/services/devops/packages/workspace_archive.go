package packages

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"platformserver/services/resources/publication"
)

type canonicalRecordDigestItem struct {
	Type        string              `json:"type"`
	ID          string              `json:"id"`
	Value       json.RawMessage     `json:"value"`
	Format      string              `json:"format,omitempty"`
	HistoryHead string              `json:"historyHead,omitempty"`
	Projection  *records.Projection `json:"projection,omitempty"`
	Extraction  *records.Extraction `json:"extraction,omitempty"`
}

type canonicalBalanceDigestItem struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Value json.RawMessage `json:"value"`
}

func ComputeProjectionDigests(store *records.Store) (string, string, error) {
	if store == nil {
		emptyDigest, err := runtimeprotocol.CanonicalDigest([]any{})
		return emptyDigest, emptyDigest, err
	}
	var recItems []canonicalRecordDigestItem
	var balItems []canonicalBalanceDigestItem
	store.Lock()
	types := slices.SortedFunc(maps.Values(maps.Collect(store.Types())), func(a, b *records.Type) int { return cmp.Compare(a.Info().Type, b.Info().Type) })
	store.Unlock()
	type snapshotRow struct {
		typ     string
		balance bool
		ro      bool
		id      string
		row     *records.Row
	}
	var collected []snapshotRow
	for _, et := range types {
		info := et.Info()
		isBal := info.BalanceOf != ""
		isRO := info.ReadOnlyProjection()
		if !isBal && isRO {
			continue
		}
		var ids []string
		rowMap := map[string]*records.Row{}
		for id, r := range et.Rows().All() {
			if r == nil {
				continue
			}
			ids = append(ids, id)
			rowMap[id] = r
		}
		slices.Sort(ids)
		for _, id := range ids {
			collected = append(collected, snapshotRow{typ: info.Type, balance: isBal, ro: isRO, id: id, row: rowMap[id]})
		}
	}

	for _, item := range collected {
		val, err := item.row.Image()
		if err != nil {
			return "", "", err
		}
		if item.balance {
			balItems = append(balItems, canonicalBalanceDigestItem{Type: item.typ, ID: item.id, Value: val})
			continue
		}
		if item.ro {
			continue
		}
		head, err := item.row.HistoryDigest()
		if err != nil {
			return "", "", err
		}
		recItems = append(recItems, canonicalRecordDigestItem{
			Type:        item.typ,
			ID:          item.id,
			Value:       val,
			Format:      item.row.Format,
			HistoryHead: head,
			Projection:  records.CloneProjection(item.row.Projection),
			Extraction:  item.row.Extraction,
		})
	}
	if recItems == nil {
		recItems = []canonicalRecordDigestItem{}
	}
	if balItems == nil {
		balItems = []canonicalBalanceDigestItem{}
	}
	recDigest, err := runtimeprotocol.CanonicalDigest(recItems)
	if err != nil {
		return "", "", err
	}
	balDigest, err := runtimeprotocol.CanonicalDigest(balItems)
	if err != nil {
		return "", "", err
	}
	return recDigest, balDigest, nil
}

type packageArtifactRef struct{ key, digest string }

func packageArtifactRefs(tenant string, state runtimeprotocol.PackageState) []packageArtifactRef {
	refs := []packageArtifactRef{}
	for _, id := range slices.Sorted(maps.Keys(state.Packages)) {
		held := state.Packages[id]
		if held == nil {
			continue
		}
		if held.Artifact != "" {
			refs = append(refs, packageArtifactRef{ArtifactKey(tenant, held.ID, held.Version), held.Artifact})
		}
		for _, ret := range held.Retained {
			if ret.Digest != "" {
				refs = append(refs, packageArtifactRef{ArtifactKey(tenant, held.ID, ret.Version), ret.Digest})
			}
		}
	}
	for _, digest := range slices.Sorted(maps.Keys(state.Sources)) {
		refs = append(refs, packageArtifactRef{OfferKey(tenant, digest), digest})
	}
	return refs
}

func readVerifiedPackageArtifact(ctx context.Context, files platform.FileStore, key, wantDigest string) ([]byte, error) {
	if files == nil {
		return nil, fmt.Errorf("package file store is unavailable for %s", key)
	}
	rc, _, err := files.Get(ctx, key)
	if err != nil || rc == nil {
		return nil, fmt.Errorf("referenced package artifact %s is missing or unreadable", key)
	}
	defer rc.Close()
	raw, readErr := io.ReadAll(io.LimitReader(rc, MaxPackageImportBytes+1))
	if readErr != nil || len(raw) == 0 || len(raw) > MaxPackageImportBytes {
		return nil, fmt.Errorf("referenced package artifact %s is unreadable", key)
	}
	sum := sha256.Sum256(raw)
	if wantDigest != "" && "sha256:"+hex.EncodeToString(sum[:]) != strings.ToLower(strings.TrimSpace(wantDigest)) {
		return nil, fmt.Errorf("referenced package artifact %s digest changed", key)
	}
	return raw, nil
}

// Audit all accepted package references without modifying the tenant or its artifacts.
func CheckPackageArtifacts(ctx context.Context, tenant string, state runtimeprotocol.PackageState, files platform.FileStore) error {
	var problems []error
	for _, ref := range packageArtifactRefs(tenant, state) {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(problems, err)...)
		}
		if _, err := readVerifiedPackageArtifact(ctx, files, ref.key, ref.digest); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

func CollectWorkspaceArtifacts(ctx context.Context, tenant string, state runtimeprotocol.PackageState, listings []ListingApplication, files platform.FileStore) ([]runtimeprotocol.WorkspaceArtifactRef, map[string][]byte, error) {
	refs := []runtimeprotocol.WorkspaceArtifactRef{}
	blobs := map[string][]byte{}
	readRequired := func(key, wantDigest string) error {
		if raw, dup := blobs[key]; dup {
			sum := sha256.Sum256(raw)
			if wantDigest != "" && "sha256:"+hex.EncodeToString(sum[:]) != strings.ToLower(strings.TrimSpace(wantDigest)) {
				return fmt.Errorf("referenced package artifact %s has conflicting digests", key)
			}
			return nil
		}
		raw, err := readVerifiedPackageArtifact(ctx, files, key, wantDigest)
		if err != nil {
			return err
		}
		blobs[key] = raw
		return nil
	}
	for _, ref := range packageArtifactRefs(tenant, state) {
		if err := readRequired(ref.key, ref.digest); err != nil {
			return nil, nil, err
		}
	}
	for _, listing := range listings {
		if err := readRequired(listingArtifactKey(tenant, listing.Applicant, listing.Sha256), listing.Sha256); err != nil {
			return nil, nil, err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(state.Libraries)) {
		if files == nil {
			continue
		}
		key := LibraryCacheKey(tenant, id)
		if _, dup := blobs[key]; dup {
			continue
		}
		rc, _, err := files.Get(ctx, key)
		if err != nil || rc == nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(rc, MaxCatalogBytes+1))
		_ = rc.Close()
		if readErr == nil && len(raw) > 0 && len(raw) <= MaxCatalogBytes {
			blobs[key] = raw
		}
	}
	for _, key := range slices.Sorted(maps.Keys(blobs)) {
		raw := blobs[key]
		sum := sha256.Sum256(raw)
		refs = append(refs, runtimeprotocol.WorkspaceArtifactRef{
			Key:    key,
			SHA256: hex.EncodeToString(sum[:]),
			Size:   len(raw),
		})
	}
	return refs, blobs, nil
}

func WriteWorkspaceArtifacts(ctx context.Context, files platform.FileStore, blobs map[string][]byte) error {
	if len(blobs) == 0 {
		return nil
	}
	if files == nil {
		return fmt.Errorf("target host has no file store for package artifacts")
	}
	for _, key := range slices.Sorted(maps.Keys(blobs)) {
		if err := files.Put(ctx, key, blobs[key], "application/json"); err != nil {
			return fmt.Errorf("store artifact %s: %w", key, err)
		}
	}
	return nil
}

type OnboardingChainHooks struct {
	Resolver    publication.Resolver
	Submit      func(idemKey, schema, typ, id string, payload any) error
	Views       func() []runtimeprotocol.PackageView
	Inspect     func(ctx context.Context, req runtimeprotocol.PackageInspectRequest) (runtimeprotocol.PackagePreview, error)
	ReviewCheck func(views []runtimeprotocol.PackageView, chosen *runtimeprotocol.PackageView) error
	WaitReady   func(id, version string) bool
	AppRoles    func() []runtimeprotocol.AppRoleGrant
	PickRole    func(roles []string, sizes []int) string
	OnStep      func(string) error
}

func ApplyWorkspaceOnboardingChain(ctx context.Context, spec runtimeprotocol.TenantSpec, idemKey, lang, tz string, steps []OnboardingStep, h OnboardingChainHooks) (runtimeprotocol.CreateWorkspaceAnswer, error) {
	adminID := spec.Seats[0].ID
	if err := h.Submit("ws:"+idemKey+":profile", "platform.profile.update", "platform.profile", adminID, map[string]string{"language": lang, "timezone": tz}); err != nil {
		return runtimeprotocol.CreateWorkspaceAnswer{}, err
	}
	installedPkgs, installedSpaces := make([]string, 0, len(steps)), map[string]bool{}
	for _, step := range steps {
		views := h.Views()
		existing := FindView(views, step.ID, step.Version)
		if existing == nil || existing.Installed == nil || existing.Installed.State != "active" || existing.Installed.Version != step.Version {
			if step.Source == "remote" {
				preview, err := h.Inspect(ctx, runtimeprotocol.PackageInspectRequest{URL: step.URL, ExpectedSha256: step.Sha256})
				if err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				if err := h.Submit("ws:"+idemKey+":import:"+step.ID, SchemaPackageImport, runtimeprotocol.PackageType, step.ID, map[string]string{"id": step.ID, "digest": preview.Digest}); err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
			}
			views = h.Views()
			chosen := FindView(views, step.ID, step.Version)
			if chosen == nil {
				return runtimeprotocol.CreateWorkspaceAnswer{}, fmt.Errorf("The exact product version %s@%s is unavailable", step.ID, step.Version)
			}
			if err := h.ReviewCheck(views, chosen); err != nil {
				return runtimeprotocol.CreateWorkspaceAnswer{}, err
			}
			if err := h.Submit("ws:"+idemKey+":install:"+step.ID, SchemaPackageInstall, runtimeprotocol.PackageType, step.ID, map[string]string{"id": step.ID, "version": step.Version}); err != nil {
				return runtimeprotocol.CreateWorkspaceAnswer{}, err
			}
		}
		if !h.WaitReady(step.ID, step.Version) {
			return runtimeprotocol.CreateWorkspaceAnswer{}, fmt.Errorf("Package reference records for %s@%s did not finish preparing", step.ID, step.Version)
		}
		installedPkgs = append(installedPkgs, step.ID)
		for _, v := range h.Views() {
			if v.Descriptor.ID == step.ID && v.Installed != nil {
				if sp := cmp.Or(v.Installed.Space, v.Installed.Namespace, v.Descriptor.Namespace); sp != "" {
					installedSpaces[sp] = true
				}
			}
		}
	}
	if h.OnStep != nil {
		if err := h.OnStep("after-install"); err != nil {
			return runtimeprotocol.CreateWorkspaceAnswer{}, err
		}
	}
	installedApps := []string{}
	for _, perm := range h.AppRoles() {
		if !installedSpaces[perm.App] {
			continue
		}
		if best := h.PickRole(perm.Roles, perm.Sizes); best != "" {
			if err := h.Submit("ws:"+idemKey+":grant:"+perm.App, "platform.member.grant", "platform.member", adminID, map[string]string{"app": perm.App, "role": best}); err != nil {
				return runtimeprotocol.CreateWorkspaceAnswer{}, err
			}
			installedApps = append(installedApps, perm.App)
		}
	}
	slices.Sort(installedApps)
	return runtimeprotocol.CreateWorkspaceAnswer{ID: spec.ID, Name: spec.Name, MemberID: adminID, Language: lang, Timezone: tz, InstalledApps: installedApps, InstalledPkgs: installedPkgs}, nil
}
