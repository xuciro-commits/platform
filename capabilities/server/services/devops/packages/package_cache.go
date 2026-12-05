package packages

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/resources/publication"
)

type cachedDirIndex struct {
	stamp string
	index *protocol.PackageIndex
}

var dirIndexCache struct {
	mu      sync.Mutex
	entries map[string]cachedDirIndex
}

func directoryStamp(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return "", err
		}
		parts = append(parts, entry.Name()+"|"+strconv.FormatInt(info.Size(), 10)+"|"+strconv.FormatInt(info.ModTime().UnixNano(), 10))
	}
	slices.Sort(parts)
	return strings.Join(parts, "\n"), nil
}

func loadCachedPackageIndex(resolver publication.Resolver, dir string) (*protocol.PackageIndex, string, error) {
	stamp, err := directoryStamp(dir)
	if err != nil {
		return nil, "", fmt.Errorf("package index %s: %w", dir, err)
	}
	dirIndexCache.mu.Lock()
	if cached, ok := dirIndexCache.entries[dir]; ok && cached.stamp == stamp {
		dirIndexCache.mu.Unlock()
		return cached.index, stamp, nil
	}
	dirIndexCache.mu.Unlock()

	loaded, err := LoadPackageIndex(resolver, dir)
	if err != nil {
		return nil, stamp, err
	}
	dirIndexCache.mu.Lock()
	if dirIndexCache.entries == nil {
		dirIndexCache.entries = map[string]cachedDirIndex{}
	}
	dirIndexCache.entries[dir] = cachedDirIndex{stamp: stamp, index: loaded}
	dirIndexCache.mu.Unlock()
	return loaded, stamp, nil
}

func (d *Owner) viewsFingerprint(dirStamp string, bound *protocol.PackageIndex) string {
	h := sha256.New()
	write := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	write(bound.Directory)
	write(dirStamp)
	if bound.Directory == "" {
		for _, p := range bound.Packages {
			write(p.ID + "@" + p.Version + "@" + p.ArtifactDigest)
		}
	}
	d.mu.Lock()
	pkgIDs := make([]string, 0, len(d.packages))
	for id := range d.packages {
		pkgIDs = append(pkgIDs, id)
	}
	slices.Sort(pkgIDs)
	for _, id := range pkgIDs {
		p := d.packages[id]
		if p == nil {
			continue
		}
		write(fmt.Sprintf("pkg:%s@%s:%s:%s:%s:%t", p.ID, p.Version, p.State, p.Artifact, p.Space, p.DemoCleared))
		for _, r := range p.Retained {
			write("ret:" + r.Version + ":" + r.Digest)
		}
	}
	digests := make([]string, 0, len(d.packageSources))
	for digest := range d.packageSources {
		digests = append(digests, digest)
	}
	slices.Sort(digests)
	for _, digest := range digests {
		s := d.packageSources[digest]
		write("src:" + digest + ":" + s.ID + "@" + s.Version + ":" + s.Origin)
	}
	d.mu.Unlock()

	if d.host != nil {
		products := d.host.ProductVersions()
		slices.SortFunc(products, func(a, b platform.ProductVersionView) int {
			if a.Product != b.Product {
				return strings.Compare(a.Product, b.Product)
			}
			return strings.Compare(a.Version, b.Version)
		})
		for _, v := range products {
			write("prod:" + v.Product + "@" + v.Version + ":" + v.Candidate)
		}
		for _, app := range d.host.Apps() {
			m := app.Manifest()
			write(fmt.Sprintf("app:%s:%s:%d:%d", m.ID, m.Version, len(m.Entities), len(m.Pages)))
		}
		for _, mod := range d.host.BaseModules() {
			write(fmt.Sprintf("mod:%s:%s:%d", mod.ID, mod.Version, len(mod.Provides)))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

const maxPackageMemoEntries = 128

type ownerCache struct {
	mu             sync.Mutex
	viewsKey       string
	views          []protocol.PackageView
	sealed         map[[3]string]platform.PackageDescriptor
	sealedOrder    [][3]string
	completed      map[string][]platform.ReleaseAsset
	completedOrder []string
	candidates     map[string]protocol.ReleaseCandidate
	candidateOrder []string
	contracts      map[string][]string
	contractOrder  []string
}

func newOwnerCache() *ownerCache { return &ownerCache{} }

func cloneReleaseAssets(in []platform.ReleaseAsset) []platform.ReleaseAsset {
	out := make([]platform.ReleaseAsset, len(in))
	for i, a := range in {
		a.Body = slices.Clone(a.Body)
		a.Requires = slices.Clone(a.Requires)
		out[i] = a
	}
	return out
}

func clonePackageView(v protocol.PackageView) protocol.PackageView {
	if v.Installed != nil {
		cp := *v.Installed
		cp.Contributions = slices.Clone(cp.Contributions)
		cp.DemoRecords = slices.Clone(cp.DemoRecords)
		cp.Retained = slices.Clone(cp.Retained)
		v.Installed = &cp
	}
	v.Precheck.Problems = slices.Clone(v.Precheck.Problems)
	v.Precheck.Missing = slices.Clone(v.Precheck.Missing)
	v.Precheck.Bindings = slices.Clone(v.Precheck.Bindings)
	v.Plan.Steps = slices.Clone(v.Plan.Steps)
	v.Plan.Problems = slices.Clone(v.Plan.Problems)
	if v.Removal != nil {
		rm := *v.Removal
		rm.Blockers = slices.Clone(rm.Blockers)
		v.Removal = &rm
	}
	return v
}

func clonePackageViews(in []protocol.PackageView) []protocol.PackageView {
	out := make([]protocol.PackageView, len(in))
	for i := range in {
		out[i] = clonePackageView(in[i])
	}
	return out
}

func (c *ownerCache) loadViews(key string) ([]protocol.PackageView, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.viewsKey != key || c.views == nil {
		return nil, false
	}
	return clonePackageViews(c.views), true
}

func (c *ownerCache) storeViews(key string, views []protocol.PackageView) {
	if c == nil || key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.viewsKey = key
	c.views = clonePackageViews(views)
}

func (c *ownerCache) invalidateViews() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.viewsKey, c.views = "", nil
	c.mu.Unlock()
}

func (c *ownerCache) loadSealed(key [3]string) (platform.PackageDescriptor, bool) {
	if c == nil {
		return platform.PackageDescriptor{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.sealed[key]
	return v, ok
}

func (c *ownerCache) storeSealed(key [3]string, v platform.PackageDescriptor) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed == nil {
		c.sealed = map[[3]string]platform.PackageDescriptor{}
	}
	if _, ok := c.sealed[key]; !ok {
		for len(c.sealedOrder) >= maxPackageMemoEntries {
			oldest := c.sealedOrder[0]
			c.sealedOrder = c.sealedOrder[1:]
			delete(c.sealed, oldest)
		}
		c.sealedOrder = append(c.sealedOrder, key)
	}
	c.sealed[key] = v
}

func hashReleaseAssets(prefix string, assets []platform.ReleaseAsset) string {
	h := sha256.New()
	_, _ = h.Write([]byte(prefix))
	_, _ = h.Write([]byte{0})
	for _, a := range assets {
		_, _ = h.Write([]byte(a.Ref.String()))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(a.SourceVersion))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(a.Body)
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (c *ownerCache) loadCompleted(key string) ([]platform.ReleaseAsset, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.completed[key]
	if !ok {
		return nil, false
	}
	return cloneReleaseAssets(v), true
}

func (c *ownerCache) storeCompleted(key string, v []platform.ReleaseAsset) {
	if c == nil || key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.completed == nil {
		c.completed = map[string][]platform.ReleaseAsset{}
	}
	if _, ok := c.completed[key]; !ok {
		for len(c.completedOrder) >= maxPackageMemoEntries {
			oldest := c.completedOrder[0]
			c.completedOrder = c.completedOrder[1:]
			delete(c.completed, oldest)
		}
		c.completedOrder = append(c.completedOrder, key)
	}
	c.completed[key] = cloneReleaseAssets(v)
}

func (c *ownerCache) loadCandidate(key string) (protocol.ReleaseCandidate, bool) {
	if c == nil || key == "" {
		return protocol.ReleaseCandidate{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.candidates[key]
	return v, ok
}

func (c *ownerCache) storeCandidate(key string, v protocol.ReleaseCandidate) {
	if c == nil || key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.candidates == nil {
		c.candidates = map[string]protocol.ReleaseCandidate{}
	}
	if _, ok := c.candidates[key]; !ok {
		for len(c.candidateOrder) >= maxPackageMemoEntries {
			oldest := c.candidateOrder[0]
			c.candidateOrder = c.candidateOrder[1:]
			delete(c.candidates, oldest)
		}
		c.candidateOrder = append(c.candidateOrder, key)
	}
	c.candidates[key] = v
}

func descriptorMemoKey(p platform.PackageDescriptor) string {
	if p.ArtifactDigest != "" {
		return p.ID + "@" + p.Version + "@" + p.ArtifactDigest
	}
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	return p.ID + "@" + p.Version + "@sha256:" + hex.EncodeToString(sum[:])
}

func (c *ownerCache) loadContracts(key string) ([]string, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.contracts[key]
	if !ok {
		return nil, false
	}
	return slices.Clone(v), true
}

func (c *ownerCache) storeContracts(key string, v []string) {
	if c == nil || key == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.contracts == nil {
		c.contracts = map[string][]string{}
	}
	if _, ok := c.contracts[key]; !ok {
		for len(c.contractOrder) >= maxPackageMemoEntries*2 {
			oldest := c.contractOrder[0]
			c.contractOrder = c.contractOrder[1:]
			delete(c.contracts, oldest)
		}
		c.contractOrder = append(c.contractOrder, key)
	}
	c.contracts[key] = slices.Clone(v)
}

func completeBlueprintCached(cache *ownerCache, resolver publication.Resolver, complete func([]platform.ReleaseAsset) ([]platform.ReleaseAsset, error), raw []platform.ReleaseAsset) ([]platform.ReleaseAsset, error) {
	key := hashReleaseAssets("complete", raw)
	if hit, ok := cache.loadCompleted(key); ok {
		return hit, nil
	}
	assets, err := complete(raw)
	if err != nil {
		return nil, err
	}
	for i, asset := range assets {
		if asset.Ref.App != "build" {
			return nil, fmt.Errorf("a package blueprint contains only Build-owned definitions")
		}
		assets[i], err = resolver.WithDependencies(asset)
		if err != nil {
			return nil, err
		}
	}
	cache.storeCompleted(key, assets)
	return assets, nil
}

func candidateCached(cache *ownerCache, resolver publication.Resolver, b platform.PackageBlueprint, complete func([]platform.ReleaseAsset) ([]platform.ReleaseAsset, error), code []platform.ReleaseAsset) (protocol.ReleaseCandidate, error) {
	assets, err := completeBlueprintCached(cache, resolver, complete, b.Assets)
	if err != nil {
		return protocol.ReleaseCandidate{}, err
	}
	h := sha256.New()
	for _, r := range b.Roots {
		_, _ = h.Write([]byte(r.String()))
		_, _ = h.Write([]byte{0})
	}
	_, _ = h.Write([]byte(hashReleaseAssets("bundle", assets)))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(hashReleaseAssets("code", code)))
	candKey := hex.EncodeToString(h.Sum(nil))
	if hit, ok := cache.loadCandidate(candKey); ok {
		return hit, nil
	}
	cand, err := resolver.Candidate(b.Roots, slices.Concat(assets, code))
	if err != nil {
		return protocol.ReleaseCandidate{}, err
	}
	cache.storeCandidate(candKey, cand)
	return cand, nil
}

func (c *ownerCache) currentViewsKey() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.viewsKey
}

func (c *ownerCache) hasViews() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.views != nil
}
