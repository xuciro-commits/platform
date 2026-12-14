package host

import (
	"context"
	"go.opentelemetry.io/otel/trace"
	"log"
	"maps"
	runtimekernel "platformserver/kernel"
	"platformserver/kernel/transport"
	"platformserver/platform"
	releaseowner "platformserver/services/devops/releases"
	compute "platformserver/services/functions/runtime"
	build "platformserver/services/resources/authoring"
	"platformserver/services/resources/monitoring"
	"slices"
)

type tenantReadImage struct {
	state      *Tenant
	version    runtimekernel.ImageVersion
	resources  uint64
	operations int64
	next       chan struct{}
}

func (t *Tenant) viewCache() *transport.ViewCache {
	if t.readViews != nil {
		return t.readViews
	}
	return &t.views
}
func (t *Tenant) invalidateReadImage() {
	if image := t.readImage.Swap(nil); image != nil {
		close(image.next)
	}
}

func (t *Tenant) endLane() {
	defer func() {
		t.closeRecordRead()
		trace.SpanFromContext(t.readContext()).AddEvent("lane.release")
		t.readScope = nil
	}()
	if !t.publishReadImage() {
		return
	}
	if t.change.Flush() {
		wakeWork()
	}
}

func (t *Tenant) publishReadImage() bool {
	if t.readError() != nil || t.quarantined() {
		return false
	}
	operations := t.change.Operations()
	t.Projection.Lock()
	version := t.ImageVersionLocked(t.bindings.Epoch())
	resources := t.Projection.LiveVersion(build.ResourceType)
	t.Projection.Unlock()
	if prev := t.readImage.Load(); prev != nil && prev.version == version && prev.operations == operations {
		return false
	}
	trace.SpanFromContext(t.readContext()).AddEvent("image.publish")
	state, err := t.forkReadState(context.Background())
	if err != nil {
		monitoring.CountReadImage(context.Background(), t.ID, "unpublished")
		log.Printf("tenant %s: publish read image: %v", t.ID, err)
		return false
	}
	state.readScope.definitions = releaseowner.NewDefinitionPlanCache(version.Definitions, resources)
	if previous := t.readImage.Load(); previous != nil && previous.version.Definitions == version.Definitions && previous.resources == resources && maps.Equal(previous.state.disabledOwners, state.disabledOwners) {
		state.readScope.definitions, state.readViews = previous.state.readScope.definitions, previous.state.readViews
	}
	image := &tenantReadImage{state: state, version: version, resources: resources, operations: operations, next: make(chan struct{})}
	if previous := t.readImage.Swap(image); previous != nil {
		close(previous.next)
	}
	return true
}

func readImageState[T any](t *Tenant, state *Tenant, ctx context.Context, read func(*Tenant) (T, *platform.Error), decision bool) (value T, refusal *platform.Error, failure error) {
	defer runtimekernel.RecoverImageRead(t.quarantine, &value, &refusal, &failure)
	return readInView(state, ctx, read, decision)
}

func readInView[T any](state *Tenant, ctx context.Context, read func(*Tenant) (T, *platform.Error), decision bool) (T, *platform.Error, error) {
	view := runtimekernel.ReadView[*Tenant]{Fork: func(t *Tenant, ctx context.Context) (*Tenant, error) {
		return t.forkReadOwners(ctx, decision || t.readOrigin == nil)
	},
		Open: func(t *Tenant, ctx context.Context) { t.openRecordRead(ctx, decision) }, Close: (*Tenant).closeRecordRead, Failure: (*Tenant).readError, Refusal: (*Tenant).recordReadRefusal}
	return runtimekernel.ReadInView(view, state, ctx, read)
}

func readFromImage[T any](t *Tenant, ctx context.Context, read func(*Tenant) (T, *platform.Error)) (T, *platform.Error) {
	return runtimekernel.ImageRead[T]{
		Quarantined: t.quarantined,
		Load: func() (func() (T, *platform.Error, error), <-chan struct{}) {
			image := t.readImage.Load()
			if image == nil {
				return nil, nil
			}
			return func() (T, *platform.Error, error) { return readImageState(t, image.state, ctx, read, false) }, image.next
		},
		Count:    func(outcome string) { monitoring.CountReadImage(ctx, t.ID, outcome) },
		Fallback: func() (T, *platform.Error) { return readFromLane(t, ctx, read) },
	}.Run(ctx)
}

func (t *Tenant) forkReadState(ctx context.Context) (*Tenant, error) {
	return t.forkReadOwners(ctx, true)
}

func (t *Tenant) forkReadOwners(ctx context.Context, cloneOwners bool) (*Tenant, error) {
	view := &Tenant{services: t.services, disabledOwners: t.disabledOwners, ID: t.ID, Store: t.Log(), definitions: t.definitions, releases: t.releases, bindings: t.bindings, ConnectorRoster: t.ConnectorRoster, Committed: t.Committed, Works: t.Works}
	if cloneOwners {
		view = t.newControlFork()
	}
	view.settings.Mirror(&t.settings)
	view.readScope = &recordReadScope{ctx: ctx}
	view.readOrigin, view.currentReadScopes, view.readViews = t, t.currentReadScopes, &view.views
	if t.readOrigin != nil {
		view.readScope.definitions, view.readOrigin, view.readViews = t.readScope.definitions, t.readOrigin, t.viewCache()
	}
	apps, err := runtimekernel.ForkApps(t.apps)
	if err != nil {
		return nil, err
	}
	view.ownerSet = t.withOwners(apps, cloneOwners)
	if view.ownerRoles, err = ownerRolesOf(view.ownerSet, view.OwnerActive); err != nil {
		return nil, err
	}
	view.words.Restore(t.words.Clone())
	view.endpoints.Restore(t.endpoints.Saved())
	view.console.Restore(t.console.SnapshotState())
	view.Notices.Restore(t.Notices.State())
	view.breakers, view.Claims = t.breakers.Fork(), t.Claims.Fork()
	view.Sequences.Restore(t.Sequences.Clone())
	view.staged = compute.NewChannel(t.ID, view.files)
	view.staged.Restore(t.staged.Snapshot())
	t.outbound.CopyTo(&view.outbound)
	t.work.ForkInto(&view.work)
	if cloneOwners {
		view.ConnectorRoster, view.Committed = t.ConnectorRoster.Fork(), t.Committed.Fork()
		view.Projection = t.Projection.ForkRecords()
		view.definitions, view.disabledOwners = slices.Clone(t.definitions), maps.Clone(t.disabledOwners)
		view.releases.Restore(t.releases.SnapshotState())
	} else {
		view.Projection = t.Projection.ForkReadOnly()
	}
	view.Projection.Current().Detach()
	view.tenantPorts, view.Files, view.index = view.readOrigin.tenantPorts, view.readOrigin.files(), view.readOrigin.index
	view.DefinitionEpoch.Store(t.DefinitionEpoch.Load())
	if t.RuntimePosition != nil {
		view.SnapshotPosition = t.RuntimePosition()
	}
	view.runIndex.CopyGeneration(&t.runIndex)
	view.includeArchivedDefinitions, view.i18n = t.includeArchivedDefinitions, view.translator()
	view.i18n.CopyApplications(&t.i18n)
	view.AuditLog = t.AuditLog.Fork()
	view.AuditLog.SetSink(view.readOrigin.AuditLog.Remember, view.readOrigin.AuditLog.ReadPersonal)
	view.ObservationBuffer.CopyCounts(&t.ObservationBuffer)
	view.LastSlowHold.Store(t.LastSlowHold.Load())
	for _, app := range view.apps {
		(hostView{t: view, app: app}).bindOwner(app)
	}
	if view.StateReader != nil && !view.currentReadScopes {
		view.installRuntimeHistory(view.StateReader, func() int64 { return view.Projection.Current().Applied() })
	}
	return view, nil
}
