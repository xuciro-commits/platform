package publication

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"slices"
	"sync"

	"platformserver/platform"
)

const describeCacheLimit = 8192

type describeKey [sha256.Size]byte

type describeAnswer struct {
	dependencies platform.Dependencies
	err          error
}

type DescribeCache struct {
	mu      sync.Mutex
	answers map[describeKey]describeAnswer
	frozen  map[describeKey]platform.ReleaseAsset
	bundles map[describeKey][]platform.ReleaseAsset
}

func NewDescribeCache() *DescribeCache {
	return &DescribeCache{
		answers: map[describeKey]describeAnswer{},
		frozen:  map[describeKey]platform.ReleaseAsset{},
		bundles: map[describeKey][]platform.ReleaseAsset{},
	}
}

func hashFields(parts ...[]byte) describeKey {
	h := sha256.New()
	for _, b := range parts {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(b)))
		h.Write(n[:])
		h.Write(b)
	}
	var gen [8]byte
	binary.BigEndian.PutUint64(gen[:], platform.HostedGeneration())
	h.Write(gen[:])
	var key describeKey
	h.Sum(key[:0])
	return key
}

func describeKeyOf(asset platform.ReleaseAsset, historical bool) describeKey {
	requires, _ := json.Marshal(asset.Requires)
	var flag [1]byte
	if historical {
		flag[0] = 1
	}
	return hashFields([]byte("describe"), []byte(asset.Ref.App), []byte(asset.Ref.Kind), []byte(asset.Ref.Name), []byte(asset.SourceVersion), requires, asset.Body, flag[:])
}

func freezeKeyOf(asset platform.ReleaseAsset) describeKey {
	requires, _ := json.Marshal(asset.Requires)
	provides, _ := json.Marshal(asset.Provides)
	var cv [8]byte
	binary.BigEndian.PutUint64(cv[:], uint64(asset.ContractVersion))
	return hashFields([]byte("freeze"), []byte(asset.Ref.App), []byte(asset.Ref.Kind), []byte(asset.Ref.Name), []byte(asset.SourceVersion), cv[:], requires, provides, asset.Body)
}

func cloneDependencies(d platform.Dependencies) platform.Dependencies {
	d.Requires = slices.Clone(d.Requires)
	d.Provides = slices.Clone(d.Provides)
	for i := range d.Provides {
		d.Provides[i].Roles = slices.Clone(d.Provides[i].Roles)
		d.Provides[i].Parameters = slices.Clone(d.Provides[i].Parameters)
	}
	return d
}

func CloneReleaseAsset(a platform.ReleaseAsset) platform.ReleaseAsset {
	a.Body = bytes.Clone(a.Body)
	deps := cloneDependencies(platform.Dependencies{Requires: a.Requires, Provides: a.Provides})
	a.Requires, a.Provides = deps.Requires, deps.Provides
	return a
}

func CloneReleaseAssets(in []platform.ReleaseAsset) []platform.ReleaseAsset {
	if in == nil {
		return nil
	}
	out := make([]platform.ReleaseAsset, len(in))
	for i := range in {
		out[i] = CloneReleaseAsset(in[i])
	}
	return out
}

func (c *DescribeCache) describe(asset platform.ReleaseAsset, historical bool, fresh func() (platform.Dependencies, error)) (platform.Dependencies, error) {
	key := describeKeyOf(asset, historical)
	c.mu.Lock()
	answer, hit := c.answers[key]
	c.mu.Unlock()
	if hit {
		return cloneDependencies(answer.dependencies), answer.err
	}
	dependencies, err := fresh()
	c.mu.Lock()
	if len(c.answers) >= describeCacheLimit {
		clear(c.answers)
	}
	c.answers[key] = describeAnswer{dependencies: cloneDependencies(dependencies), err: err}
	c.mu.Unlock()
	return dependencies, err
}

func (c *DescribeCache) freeze(asset platform.ReleaseAsset, fresh func() (platform.ReleaseAsset, error)) (platform.ReleaseAsset, error) {
	key := freezeKeyOf(asset)
	c.mu.Lock()
	if c.frozen != nil {
		if saved, hit := c.frozen[key]; hit {
			c.mu.Unlock()
			return CloneReleaseAsset(saved), nil
		}
	}
	c.mu.Unlock()
	out, err := fresh()
	if err != nil {
		return out, err
	}
	c.mu.Lock()
	if c.frozen == nil {
		c.frozen = map[describeKey]platform.ReleaseAsset{}
	} else if len(c.frozen) >= describeCacheLimit {
		clear(c.frozen)
	}
	c.frozen[key] = CloneReleaseAsset(out)
	c.mu.Unlock()
	return CloneReleaseAsset(out), nil
}

func (c *DescribeCache) publishedBundle(kind, sourceVersion, id, published string, fresh func() ([]platform.ReleaseAsset, error)) ([]platform.ReleaseAsset, error) {
	key := hashFields([]byte("bundle"), []byte(kind), []byte(sourceVersion), []byte(id), []byte(published))
	c.mu.Lock()
	if c.bundles != nil {
		if saved, hit := c.bundles[key]; hit {
			c.mu.Unlock()
			return CloneReleaseAssets(saved), nil
		}
	}
	c.mu.Unlock()
	out, err := fresh()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.bundles == nil {
		c.bundles = map[describeKey][]platform.ReleaseAsset{}
	} else if len(c.bundles) >= describeCacheLimit {
		clear(c.bundles)
	}
	c.bundles[key] = CloneReleaseAssets(out)
	c.mu.Unlock()
	return CloneReleaseAssets(out), nil
}

func (resolver Resolver) describeAsset(asset platform.ReleaseAsset, historical bool) (platform.Dependencies, error) {
	if resolver.Describes == nil {
		return resolver.describeAssetFresh(asset, historical)
	}
	return resolver.Describes.describe(asset, historical, func() (platform.Dependencies, error) {
		return resolver.describeAssetFresh(asset, historical)
	})
}

func (resolver Resolver) FreezeAsset(asset platform.ReleaseAsset, fresh func() (platform.ReleaseAsset, error)) (platform.ReleaseAsset, error) {
	if resolver.Describes == nil {
		return fresh()
	}
	return resolver.Describes.freeze(asset, fresh)
}

func (resolver Resolver) PublishedBundle(kind, sourceVersion, id, published string, fresh func() ([]platform.ReleaseAsset, error)) ([]platform.ReleaseAsset, error) {
	if resolver.Describes == nil {
		return fresh()
	}
	return resolver.Describes.publishedBundle(kind, sourceVersion, id, published, fresh)
}
