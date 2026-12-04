package releases

import (
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/resources/publication"
	"slices"
	"sync"
)

type DefinitionPlanKey struct {
	App, Action, Release string
	Family               uint32
}

type FlowPlanKey struct {
	App, Name, Active, PriorRelease, PriorDependencies string
	Version                                            int
	PriorExisting                                      bool
}

type appCandidateKey struct {
	release string
	app     platform.AssetRef
}

type appCandidateEntry struct {
	candidate protocol.ReleaseCandidate
	ok        bool
}

type DefinitionPlanCache struct {
	mu                    sync.Mutex
	assetsMu              sync.Mutex
	codeMu                sync.Mutex
	appsMu                sync.Mutex
	flowMu                sync.Mutex
	generation, resources uint64
	plans                 map[DefinitionPlanKey]platform.DecisionDefinition
	assetsReady           bool
	assets                []platform.ReleaseAsset
	codeAssets            map[string][]platform.ReleaseAsset
	appCandidates         map[appCandidateKey]appCandidateEntry
	flows                 map[FlowPlanKey]protocol.FlowBinding
	hitsFrom              *DefinitionPlanCache
}

func NewDefinitionPlanCache(generation, resources uint64) *DefinitionPlanCache {
	return &DefinitionPlanCache{generation: generation, resources: resources}
}

func (c *DefinitionPlanCache) HitsOnly() *DefinitionPlanCache {
	return &DefinitionPlanCache{generation: c.generation, resources: c.resources, hitsFrom: c}
}

func (c *DefinitionPlanCache) valid(generation, resources uint64) bool {
	return c != nil && c.generation == generation && c.resources == resources
}

func cloneReleaseCandidate(c protocol.ReleaseCandidate) protocol.ReleaseCandidate {
	c.Bytes = slices.Clone(c.Bytes)
	c.Assets = publication.CloneReleaseAssets(c.Assets)
	return c
}

func cloneFlowBinding(b protocol.FlowBinding) protocol.FlowBinding {
	b.Applications = slices.Clone(b.Applications)
	b.Assets = slices.Clone(b.Assets)
	return b
}

func (c *DefinitionPlanCache) Lookup(generation, resources uint64, key DefinitionPlanKey, build func() (*platform.DecisionDefinition, error)) (*platform.DecisionDefinition, error) {
	if !c.valid(generation, resources) {
		return build()
	}
	if source := c.hitsFrom; source != nil {
		if source.mu.TryLock() {
			saved, ok := source.plans[key]
			source.mu.Unlock()
			if ok {
				return &saved, nil
			}
		}
		return build()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if saved, ok := c.plans[key]; ok {
		return &saved, nil
	}
	definition, err := build()
	if err == nil && definition != nil && definition.DependenciesState == "closed" {
		if c.plans == nil {
			c.plans = map[DefinitionPlanKey]platform.DecisionDefinition{}
		}
		c.plans[key] = *definition
	}
	return definition, err
}

func (c *DefinitionPlanCache) CodeAssets(generation, resources uint64, app string, build func() ([]platform.ReleaseAsset, error)) ([]platform.ReleaseAsset, error) {
	if !c.valid(generation, resources) {
		return build()
	}
	if source := c.hitsFrom; source != nil {
		if source.codeMu.TryLock() {
			saved, ok := source.codeAssets[app]
			source.codeMu.Unlock()
			if ok {
				return publication.CloneReleaseAssets(saved), nil
			}
		}
		return build()
	}
	c.codeMu.Lock()
	if saved, ok := c.codeAssets[app]; ok {
		c.codeMu.Unlock()
		return publication.CloneReleaseAssets(saved), nil
	}
	c.codeMu.Unlock()
	assets, err := build()
	if err == nil {
		c.codeMu.Lock()
		if c.codeAssets == nil {
			c.codeAssets = map[string][]platform.ReleaseAsset{}
		}
		c.codeAssets[app] = publication.CloneReleaseAssets(assets)
		c.codeMu.Unlock()
	}
	return publication.CloneReleaseAssets(assets), err
}

func (c *DefinitionPlanCache) ReleaseAssets(generation, resources uint64, build func() ([]platform.ReleaseAsset, error)) ([]platform.ReleaseAsset, error) {
	if !c.valid(generation, resources) {
		return build()
	}
	if source := c.hitsFrom; source != nil {
		if source.assetsMu.TryLock() {
			ready, saved := source.assetsReady, source.assets
			source.assetsMu.Unlock()
			if ready {
				return publication.CloneReleaseAssets(saved), nil
			}
		}
		return build()
	}
	c.assetsMu.Lock()
	if c.assetsReady {
		saved := c.assets
		c.assetsMu.Unlock()
		return publication.CloneReleaseAssets(saved), nil
	}
	c.assetsMu.Unlock()
	assets, err := build()
	if err == nil {
		c.assetsMu.Lock()
		c.assets = publication.CloneReleaseAssets(assets)
		c.assetsReady = true
		c.assetsMu.Unlock()
	}
	return publication.CloneReleaseAssets(assets), err
}

func (c *DefinitionPlanCache) AppCandidate(generation, resources uint64, release string, app platform.AssetRef, build func() (protocol.ReleaseCandidate, error)) (protocol.ReleaseCandidate, bool) {
	if !c.valid(generation, resources) {
		cand, err := build()
		return cand, err == nil
	}
	key := appCandidateKey{release: release, app: app}
	if source := c.hitsFrom; source != nil {
		if source.appsMu.TryLock() {
			saved, found := source.appCandidates[key]
			source.appsMu.Unlock()
			if found {
				return cloneReleaseCandidate(saved.candidate), saved.ok
			}
		}
		cand, err := build()
		return cand, err == nil
	}
	c.appsMu.Lock()
	if saved, found := c.appCandidates[key]; found {
		c.appsMu.Unlock()
		return cloneReleaseCandidate(saved.candidate), saved.ok
	}
	c.appsMu.Unlock()
	cand, err := build()
	entry := appCandidateEntry{candidate: cloneReleaseCandidate(cand), ok: err == nil}
	c.appsMu.Lock()
	if c.appCandidates == nil {
		c.appCandidates = map[appCandidateKey]appCandidateEntry{}
	}
	c.appCandidates[key] = entry
	c.appsMu.Unlock()
	return cloneReleaseCandidate(entry.candidate), entry.ok
}

func (c *DefinitionPlanCache) LookupFlow(generation, resources uint64, key FlowPlanKey, build func() (protocol.FlowBinding, error)) (protocol.FlowBinding, error) {
	if !c.valid(generation, resources) {
		return build()
	}
	if source := c.hitsFrom; source != nil {
		if source.flowMu.TryLock() {
			saved, ok := source.flows[key]
			source.flowMu.Unlock()
			if ok {
				return cloneFlowBinding(saved), nil
			}
		}
		return build()
	}
	c.flowMu.Lock()
	if saved, ok := c.flows[key]; ok {
		c.flowMu.Unlock()
		return cloneFlowBinding(saved), nil
	}
	c.flowMu.Unlock()
	bound, err := build()
	if err == nil {
		c.flowMu.Lock()
		if c.flows == nil {
			c.flows = map[FlowPlanKey]protocol.FlowBinding{}
		}
		c.flows[key] = cloneFlowBinding(bound)
		c.flowMu.Unlock()
	}
	return cloneFlowBinding(bound), err
}

func BuildDecisionDefinition(owner platform.Service, schema string, family uint32, release string, versionOf func(platform.Service, platform.Action) (platform.SchemaVersion, error), resolver publication.Resolver, registry func() (*publication.AssetRegistry, error), store Store, cache *DefinitionPlanCache, generation, resources uint64, retained ...[]platform.ReleaseAsset) (*platform.DecisionDefinition, error) {
	if owner == nil {
		return nil, nil
	}
	manifest := owner.Manifest()
	action, exists := manifest.Actions.Action(schema)
	if !exists {
		return nil, nil
	}
	contract, err := versionOf(owner, action)
	if err != nil {
		return nil, err
	}
	if action.SchemaVersion == nil {
		contract.Family = family
	}
	return DecisionDefinition(manifest.ID, manifest.Version, action, release, contract, resolver, registry, store, cache, generation, resources, retained...)
}

func DecisionDefinition(app, appVersion string, action platform.Action, release string, contract platform.SchemaVersion, resolver publication.Resolver, registry func() (*publication.AssetRegistry, error), store Store, cache *DefinitionPlanCache, generation, resources uint64, retained ...[]platform.ReleaseAsset) (*platform.DecisionDefinition, error) {
	root := platform.AssetRef{App: app, Kind: platform.AssetAction, Name: action.Schema}
	out := &platform.DecisionDefinition{
		Definition:        platform.AssetBinding{Ref: root, SourceVersion: appVersion},
		Contract:          contract,
		Release:           release,
		DependenciesState: "unavailable",
		Dependencies:      []platform.AssetBinding{},
		Applications:      []platform.AssetBinding{},
	}
	if registry == nil {
		return out, nil
	}
	var reg *publication.AssetRegistry
	resolvePinned := func(ref platform.AssetRef, version string, content ...string) (platform.ReleaseAsset, error) {
		if reg == nil {
			var err error
			if reg, err = registry(); err != nil {
				return platform.ReleaseAsset{}, err
			}
			if reg == nil {
				return platform.ReleaseAsset{}, nil
			}
		}
		return reg.ResolvePinned(ref, version, content...)
	}
	var available []platform.ReleaseAsset
	var err error
	if len(retained) > 0 {
		available = slices.Clone(retained[0])
	} else {
		available, err = cache.ReleaseAssets(generation, resources, func() ([]platform.ReleaseAsset, error) {
			if reg == nil {
				var regErr error
				if reg, regErr = registry(); regErr != nil || reg == nil {
					return nil, regErr
				}
			}
			return reg.ReleaseAssets()
		})
		if err != nil || available == nil {
			return out, err
		}
	}
	closeCandidate := func(roots []platform.AssetRef, pool []platform.ReleaseAsset, fixed []platform.AssetRef) (protocol.ReleaseCandidate, error) {
		return CandidateWithBindings(resolver, roots, pool, fixed, resolvePinned)
	}
	if i := slices.IndexFunc(available, func(asset platform.ReleaseAsset) bool { return asset.Ref == root }); i >= 0 {
		out.Definition.SourceVersion = available[i].SourceVersion
		closed, candidateErr := closeCandidate([]platform.AssetRef{root}, available, []platform.AssetRef{root})
		if candidateErr == nil {
			out.Closure = closed.ID
			out.DependenciesState = "closed"
			for _, asset := range closed.Assets {
				if asset.Ref != root {
					out.Dependencies = append(out.Dependencies, platform.AssetBinding{Ref: asset.Ref, SourceVersion: asset.SourceVersion})
				}
			}
		}
	}
	membershipAssets := available
	cacheRelease := ""
	useAppCache := len(retained) == 0
	if len(retained) > 0 && release != "" {
		selected, selectedErr := store.Candidate(release)
		if selectedErr != nil {
			return nil, selectedErr
		}
		membershipAssets = selected.Assets
		cacheRelease = release
		useAppCache = true
	}
	lookup := map[platform.AssetRef]platform.ReleaseAsset{}
	for _, asset := range membershipAssets {
		lookup[asset.Ref] = asset
	}
	target := platform.AssetRef{App: root.App, Kind: platform.AssetObject, Name: action.Target}
	for _, asset := range membershipAssets {
		if asset.Ref.Kind != platform.AssetApp {
			continue
		}
		graph := resolver.RunGraph(asset.Ref, lookup)
		if !graph[root] && !graph[target] {
			continue
		}
		buildApp := func() (protocol.ReleaseCandidate, error) {
			return closeCandidate([]platform.AssetRef{asset.Ref}, membershipAssets, []platform.AssetRef{asset.Ref})
		}
		var candidate protocol.ReleaseCandidate
		var ok bool
		if useAppCache {
			candidate, ok = cache.AppCandidate(generation, resources, cacheRelease, asset.Ref, buildApp)
		} else {
			cand, candErr := buildApp()
			candidate, ok = cand, candErr == nil
		}
		if !ok {
			continue
		}
		execution, executionErr := closeCandidate([]platform.AssetRef{root}, candidate.Assets, []platform.AssetRef{root})
		if executionErr == nil && execution.ID == out.Closure {
			out.Applications = append(out.Applications, platform.AssetBinding{Ref: asset.Ref, SourceVersion: candidate.ID})
		}
	}
	return out, nil
}
