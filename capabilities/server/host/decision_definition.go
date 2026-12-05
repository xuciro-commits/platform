package host

import (
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
	releaseowner "platformserver/services/devops/releases"
	build "platformserver/services/resources/authoring"
)

func (t *Tenant) planCache() (*releaseowner.DefinitionPlanCache, uint64, uint64) {
	if t.readScope != nil && t.readScope.definitions != nil {
		return t.readScope.definitions, t.definitionsFingerprint(), t.Projection.LiveVersion(build.ResourceType)
	}
	if img := t.readImage.Load(); img != nil && img.state.readScope != nil && img.state.readScope.definitions != nil {
		return img.state.readScope.definitions, t.definitionsFingerprint(), t.Projection.LiveVersion(build.ResourceType)
	}
	return nil, 0, 0
}
func (t *Tenant) decisionDefinition(app string, request *pb.Submission, release string, retained ...[]platform.ReleaseAsset) (*platform.DecisionDefinition, error) {
	if cache, gen, res := t.planCache(); len(retained) == 0 && cache != nil {
		key := releaseowner.DefinitionPlanKey{App: app, Action: request.GetSchema().GetName(), Family: request.GetSchema().GetVersion(), Release: release}
		return cache.Lookup(gen, res, key, func() (*platform.DecisionDefinition, error) { return t.buildDecisionDefinition(app, request, release) })
	}
	return t.buildDecisionDefinition(app, request, release, retained...)
}
func (t *Tenant) buildDecisionDefinition(app string, request *pb.Submission, release string, retained ...[]platform.ReleaseAsset) (*platform.DecisionDefinition, error) {
	cache, gen, res := t.planCache()
	return releaseowner.BuildDecisionDefinition(t.App(app), request.GetSchema().GetName(), request.GetSchema().GetVersion(), release, t.actionSchemaVersion, PublicationResolver(), t.assetRegistryLocked, t.releases, cache, gen, res, retained...)
}
