package host

import (
	"context"
	"time"

	"platformserver/platform"
	dataowner "platformserver/services/data"
	build "platformserver/services/resources/authoring"
)

func (t *Tenant) PreviewPipeline(member platform.Member, request dataowner.PipelinePreviewRequest, at time.Time) (dataowner.PipelinePreview, *platform.Error) {
	return recordRead(t, context.Background(), func(t *Tenant) (dataowner.PipelinePreview, *platform.Error) {
		caller := platform.NewCaller(runtime{t: t, scoped: true}, member, build.ID, false, false)
		return t.DataOwner().PreviewPipeline(caller, request, at, t.services.Rules, func(sources []string) *platform.Error {
			return authorizationRefusal(t.authorizeCapability(caller, build.ID, "build.pipeline.preview", []string{build.Builder, build.Integrator}, true, authorizationDetails{At: at, Sources: sources}))
		})
	})
}

func (t *Tenant) previewSource(ctx context.Context, member platform.Member, id string, at time.Time) (dataowner.SourcePreview, *platform.Error) {
	plan, refusal := recordRead(t, ctx, func(t *Tenant) (dataowner.SourcePreviewPlan, *platform.Error) {
		caller := platform.NewCaller(runtime{t: t, scoped: true}, member, build.ID, false, false)
		return t.DataOwner().PrepareSourcePreview(caller, id, func(sources []string) *platform.Error {
			return authorizationRefusal(t.authorizeNative(caller, "build.source.preview", "read", []string{build.Builder, build.Integrator}, true, authorizationDetails{At: at, Sources: sources}))
		})
	})
	if refusal != nil {
		return dataowner.SourcePreview{}, refusal
	}
	return t.dataClient().PreviewSource(ctx, plan)
}
