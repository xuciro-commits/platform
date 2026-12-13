package host

import (
	"context"
	"maps"
	runtimekernel "platformserver/kernel"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"platformserver/services/devops/packages"
	build "platformserver/services/resources/authoring"
	"platformserver/services/resources/monitoring"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"
)

type preparedAccepted struct {
	batch      *runtimekernel.PreparedBatch
	entry      Entry
	key        string
	hash       string
	issues     []platform.FieldIssue
	uploads    []string
	optimistic *runtimekernel.Optimistic
}

func decideOnImage[T any](t *Tenant, ctx context.Context, holder string, prepare func(*Tenant) (T, *platform.Error), finish func(*Tenant, preparedAccepted, T, *platform.Error) (T, *platform.Error)) (T, *platform.Error) {
	span := trace.SpanFromContext(ctx)
	attempt := func(state *Tenant) (value T, decision preparedAccepted, refusal *platform.Error, err error) {
		span.AddEvent("image.fork")
		value, refusal, err = readImageState(t, state, ctx, func(scope *Tenant) (T, *platform.Error) {
			span.AddEvent("decision.prepare")
			scope.preparedResult = &decision
			if state != t {
				decision.optimistic = runtimekernel.NewOptimistic(scope.Projection)
			} else if image := t.readImage.Load(); image != nil && maps.Equal(image.state.disabledOwners, t.disabledOwners) {
				scope.readScope.definitions = image.state.readScope.definitions.HitsOnly()
			}
			result, refusal := prepare(scope)
			if state != t && refusal == nil && len(decision.entry.Body) > 0 {
				if packages.ChangesDefinitions(strings.TrimPrefix(holder, "submit ")) {
					decision.batch = scope.PrepareInstallation(&decision.entry, scope.batchApplyTo(t))
				} else if holder == "work" {
					persistence.PrepareAppend(scope.Log(), &decision.entry)
				}
			}
			return result, refusal
		}, true)
		return
	}
	attempts := 0
	if holder == "submit build.object.publish" || holder == "submit build.release.publish" {
		attempts = 1
	}
	return runtimekernel.ImageDecision[T, preparedAccepted]{
		Attempts:    attempts,
		Stopped:     t.businessStopped,
		Quarantined: t.quarantined,
		Hold:        func() error { return t.Lane.HoldForCommit(ctx, holder) },
		Unlock:      t.Lane.Unlock,
		Contended:   func() bool { return t.Lane.State().Waiters > 0 },
		Unavailable: func() bool { return t.recordReadRefusal() != nil || t.businessStopped() },
		Load: func() (func() (T, preparedAccepted, *platform.Error, error), func(preparedAccepted) string) {
			image := t.readImage.Load()
			if image == nil {
				return nil, nil
			}
			return func() (T, preparedAccepted, *platform.Error, error) { return attempt(image.state) },
				func(decision preparedAccepted) string {
					if slices.ContainsFunc(decision.uploads, t.uploads.Unavailable) {
						return "upload"
					}
					t.Projection.Lock()
					current, resources := t.ImageVersionLocked(t.bindings.Epoch()), t.Projection.LiveVersion(build.ResourceType)
					t.Projection.Unlock()
					if decision.batch != nil {
						return image.version.Conflict(current, false)
					}
					return decision.optimistic.Settle(image.version, current, holder == "work", image.resources != resources, decision.entry.App, decision.key, &t.Commits, len(decision.entry.Body) > 0)
				}
		},
		Direct: func() (T, preparedAccepted, *platform.Error, error) { return attempt(t) },
		Finish: func(decision preparedAccepted, value T, refusal *platform.Error) (T, *platform.Error) {
			return finish(t, decision, value, refusal)
		},
		Count: func(outcome, reason string) { monitoring.DecisionConflict(ctx, t.ID, holder, outcome, reason) },
	}.Run(ctx)
}

func decideWithError[T any](t *Tenant, holder string, prepare func(*Tenant) (T, error), apply func(*Tenant, preparedAccepted) (T, error)) (T, error) {
	result, refusal := decideOnImage(t, context.Background(), holder, func(t *Tenant) (readAnswer[T], *platform.Error) {
		value, err := prepare(t)
		return readAnswer[T]{value: value, err: err}, nil
	}, func(t *Tenant, decision preparedAccepted, value readAnswer[T], refusal *platform.Error) (readAnswer[T], *platform.Error) {
		if len(decision.entry.Body) > 0 {
			value.value, value.err = apply(t, decision)
		}
		return value, refusal
	})
	if refusal != nil {
		return result.value, refusal
	}
	return result.value, result.err
}

func (t *Tenant) stageDecision(draft *stagedDecision, app string, body, principal []byte, key, hash string, at time.Time, finish func(preparedAccepted)) {
	decision := preparedAccepted{entry: Entry{App: app, Kind: "accepted-result", Principal: principal, Body: body, At: at, Versions: draft.FlowVersions()}, key: key, hash: hash}
	if !t.stage(decision) {
		finish(decision)
	}
}
