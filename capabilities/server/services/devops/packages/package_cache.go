package packages

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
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
		if p.Migration != nil {
			write(fmt.Sprintf("mig:%s:%s:%d:%s:%d:%s", p.Migration.From, p.Migration.To, p.Migration.ObjectIndex, p.Migration.Cursor, p.Migration.Migrated, p.Migration.Status))
		}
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

type memoRing[K comparable, V any] struct {
	items map[K]V
	ring  []K
	next  int
}

func (m *memoRing[K, V]) load(k K) (V, bool) {
	v, ok := m.items[k]
	return v, ok
}

func (m *memoRing[K, V]) store(k K, v V, cap int) {
	if cap <= 0 {
		return
	}
	if m.items == nil {
		m.items = make(map[K]V, min(cap, 16))
	}
	if _, ok := m.items[k]; !ok {
		if len(m.ring) < cap {
			m.ring = append(m.ring, k)
		} else {
			delete(m.items, m.ring[m.next])
			m.ring[m.next] = k
			m.next = (m.next + 1) % cap
		}
	}
	m.items[k] = v
}

type ownerCache struct {
	index      *protocol.PackageIndex
	mu         sync.Mutex
	viewsKey   string
	views      []protocol.PackageView
	sealed     memoRing[[3]string, platform.PackageDescriptor]
	completed  memoRing[[32]byte, []platform.ReleaseAsset]
	candidates memoRing[[32]byte, protocol.ReleaseCandidate]
	contracts  memoRing[string, []string]
}

func newOwnerCache() *ownerCache { return &ownerCache{index: &protocol.PackageIndex{}} }

func cloneReleaseAssets(in []platform.ReleaseAsset) []platform.ReleaseAsset {
	out := make([]platform.ReleaseAsset, len(in))
	for i, a := range in {
		a.Body, a.Requires = slices.Clone(a.Body), slices.Clone(a.Requires)
		out[i] = a
	}
	return out
}

func cloneCandidate(c protocol.ReleaseCandidate) protocol.ReleaseCandidate {
	c.Bytes = slices.Clone(c.Bytes)
	c.Assets = cloneReleaseAssets(c.Assets)
	return c
}

func clonePackageView(v protocol.PackageView) protocol.PackageView {
	if v.Installed != nil {
		cp := *v.Installed
		cp.Contributions, cp.DemoRecords, cp.Retained = slices.Clone(cp.Contributions), slices.Clone(cp.DemoRecords), slices.Clone(cp.Retained)
		v.Installed = &cp
	}
	v.Precheck.Problems, v.Precheck.Missing, v.Precheck.Bindings = slices.Clone(v.Precheck.Problems), slices.Clone(v.Precheck.Missing), slices.Clone(v.Precheck.Bindings)
	v.Plan.Steps, v.Plan.Problems = slices.Clone(v.Plan.Steps), slices.Clone(v.Plan.Problems)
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
	c.viewsKey, c.views = key, clonePackageViews(views)
}

func (c *ownerCache) invalidateViews() {
	if c != nil {
		c.mu.Lock()
		c.viewsKey, c.views = "", nil
		c.mu.Unlock()
	}
}

func (c *ownerCache) loadSealed(key [3]string) (platform.PackageDescriptor, bool) {
	if c == nil {
		return platform.PackageDescriptor{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sealed.load(key)
}

func (c *ownerCache) storeSealed(key [3]string, v platform.PackageDescriptor) {
	if c != nil {
		c.mu.Lock()
		c.sealed.store(key, v, maxPackageMemoEntries)
		c.mu.Unlock()
	}
}

func writeHashStr(h io.Writer, s string) {
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(len(s)))
	_, _ = h.Write(n[:])
	_, _ = io.WriteString(h, s)
}

func hashReleaseAssets(prefix string, assets []platform.ReleaseAsset) [32]byte {
	h := sha256.New()
	writeHashStr(h, prefix)
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(len(assets)))
	_, _ = h.Write(n[:])
	for _, a := range assets {
		writeHashStr(h, a.Ref.String())
		writeHashStr(h, a.SourceVersion)
		binary.BigEndian.PutUint64(n[:], uint64(len(a.Body)))
		_, _ = h.Write(n[:])
		_, _ = h.Write(a.Body)
	}
	var sum [32]byte
	h.Sum(sum[:0])
	return sum
}

func descriptorMemoKey(p platform.PackageDescriptor) string {
	if p.ArtifactDigest != "" {
		return p.ID + "@" + p.Version + "@" + p.ArtifactDigest
	}
	sum := sha256.Sum256(platform.Raw(p))
	return p.ID + "@" + p.Version + "@sha256:" + hex.EncodeToString(sum[:])
}

func (c *ownerCache) loadContracts(key string) ([]string, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.contracts.load(key)
	return slices.Clone(v), ok
}

func (c *ownerCache) storeContracts(key string, v []string) {
	if c != nil && key != "" {
		c.mu.Lock()
		c.contracts.store(key, slices.Clone(v), maxPackageMemoEntries*2)
		c.mu.Unlock()
	}
}

func completeBlueprintCached(cache *ownerCache, resolver publication.Resolver, complete func([]platform.ReleaseAsset) ([]platform.ReleaseAsset, error), raw []platform.ReleaseAsset) ([]platform.ReleaseAsset, error) {
	key := hashReleaseAssets("complete", raw)
	if cache != nil {
		cache.mu.Lock()
		hit, ok := cache.completed.load(key)
		cache.mu.Unlock()
		if ok {
			return cloneReleaseAssets(hit), nil
		}
	}
	assets, err := complete(raw)
	if err != nil {
		return nil, err
	}
	for i, asset := range assets {
		if asset.Ref.App != "build" {
			return nil, fmt.Errorf("a package blueprint contains only Build-owned definitions")
		}
		if assets[i], err = resolver.WithDependencies(asset); err != nil {
			return nil, err
		}
	}
	if cache != nil {
		cache.mu.Lock()
		cache.completed.store(key, cloneReleaseAssets(assets), maxPackageMemoEntries)
		cache.mu.Unlock()
	}
	return assets, nil
}

func candidateCached(cache *ownerCache, resolver publication.Resolver, b platform.PackageBlueprint, complete func([]platform.ReleaseAsset) ([]platform.ReleaseAsset, error), code []platform.ReleaseAsset) (protocol.ReleaseCandidate, error) {
	assets, err := completeBlueprintCached(cache, resolver, complete, b.Assets)
	if err != nil {
		return protocol.ReleaseCandidate{}, err
	}
	h := sha256.New()
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(len(b.Roots)))
	_, _ = h.Write(n[:])
	for _, r := range b.Roots {
		writeHashStr(h, r.String())
	}
	bundleSum := hashReleaseAssets("bundle", assets)
	codeSum := hashReleaseAssets("code", code)
	_, _ = h.Write(bundleSum[:])
	_, _ = h.Write(codeSum[:])
	var candKey [32]byte
	h.Sum(candKey[:0])
	if cache != nil {
		cache.mu.Lock()
		hit, ok := cache.candidates.load(candKey)
		cache.mu.Unlock()
		if ok {
			return cloneCandidate(hit), nil
		}
	}
	cand, err := resolver.Candidate(b.Roots, slices.Concat(assets, code))
	if err != nil {
		return protocol.ReleaseCandidate{}, err
	}
	if cache != nil {
		cache.mu.Lock()
		cache.candidates.store(candKey, cloneCandidate(cand), maxPackageMemoEntries)
		cache.mu.Unlock()
	}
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
