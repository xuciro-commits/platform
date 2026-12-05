package host

import (
	"context"
	"encoding/json"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimekernel "platformserver/kernel"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	controlowner "platformserver/services/security/control"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func (t *Tenant) Input(m platform.Member, name string, body []byte, now time.Time) (out any, err *platform.Error) {
	if t.businessStopped() {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	accepted, refusal := recordRead(t, context.Background(), func(t *Tenant) (bool, *platform.Error) {
		owner := t.App(t.owner["input:"+name])
		if owner == nil {
			return false, unknown()
		}
		return owner.Manifest().Inputs[name], nil
	})
	if refusal != nil {
		return nil, refusal
	}
	if accepted {
		return decideOnImage(t, context.Background(), "input", func(t *Tenant) (any, *platform.Error) {
			return t.input(m, name, body, now)
		}, func(t *Tenant, decision preparedAccepted, answer any, refusal *platform.Error) (any, *platform.Error) {
			return t.finishPreparedInput(m, name, decision, answer, refusal)
		})
	}
	return recordRead(t, context.Background(), func(t *Tenant) (any, *platform.Error) { return t.input(m, name, body, now) })
}

func (t *Tenant) input(m platform.Member, name string, body []byte, now time.Time) (out any, err *platform.Error) {
	a := t.App(t.owner["input:"+name])
	if a == nil {
		return nil, unknown()
	}
	if refusal := authorizationRefusal(t.authorizeEntry(m, a.Manifest().ID, "input:"+name, "action", now)); refusal != nil {
		t.ConnectorRoster.Refused(m.ID, name, refusal, now)
		return nil, refusal
	}
	end := t.begin("input "+name, trace.SpanContext{}, attribute.String("platform.app", a.Manifest().ID), attribute.String("platform.member", m.ID))
	defer func() { end(runtimekernel.OutcomeOf(err)) }()
	if a.Manifest().Inputs[name] {
		accepted := t.inputs[a.Manifest().ID]
		if accepted == nil || !slices.Contains(accepted.AcceptedInputs(), name) {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT,
				"This connector input has no accepted-result boundary")
		}
		return t.inputAccepted(accepted, m, name, body, now)
	}
	out, err = t.inputApp(a, t.caller(m, a, false), name, body, now)
	if err != nil {
		t.ConnectorRoster.Refused(m.ID, name, err, now)
	}
	return out, err
}

func (t *Tenant) Read(ctx context.Context, m platform.Member, name string, inputs ...json.RawMessage) (any, *platform.Error) {
	if name == "health" && t.quarantined() {
		t.Lane.Lock()
		defer t.Lane.Unlock()
		return t.read(m, name, inputs...)
	}
	return coordinatedRecordRead(t, ctx, func(t *Tenant) (any, *platform.Error) { return t.read(m, name, inputs...) })
}
func (t *Tenant) read(m platform.Member, name string, inputs ...json.RawMessage) (any, *platform.Error) {
	return t.readFrom(m, t.App(t.owner["read:"+name]), name, inputs...)
}

func (t *Tenant) ReadFrom(ctx context.Context, m platform.Member, app, name string, inputs ...json.RawMessage) (any, *platform.Error) {
	return coordinatedRecordRead(t, ctx, func(t *Tenant) (any, *platform.Error) { return t.readFromApp(m, app, name, inputs...) })
}
func (t *Tenant) readFromApp(m platform.Member, app, name string, inputs ...json.RawMessage) (any, *platform.Error) {
	a := t.App(app)
	if a == nil || !slices.Contains(a.Manifest().Reads, name) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	return t.readFrom(m, a, name, inputs...)
}

func (t *Tenant) authorizeReadFrom(m platform.Member, a platform.Service, name string) (platform.Member, *platform.Error) {
	m = t.authorizationMember(m)
	if err := t.Admits(m); err != nil {
		return m, err
	}
	if a == nil {
		return m, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	entry := t.authorizeEntry(m, a.Manifest().ID, name, "read", Now())
	if name == "packages" && !m.Holds(controlowner.PlatformApp, controlowner.Admin) && !m.Holds(controlowner.PlatformApp, protocol.Auditor) {
		entry = t.caller(m, a, false).May("build", "build.app.create", []string{"builder"})
		if !m.InScope("build.app.create") {
			return m, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
	}
	return m, authorizationRefusal(entry)
}
func (t *Tenant) readFrom(m platform.Member, a platform.Service, name string, inputs ...json.RawMessage) (any, *platform.Error) {
	var refusal *platform.Error
	if m, refusal = t.authorizeReadFrom(m, a, name); refusal != nil {
		return nil, refusal
	}
	out, err := platform.CallRead(a, t.caller(m, a, false), name, inputs...)
	if err != nil {
		return nil, err
	}
	return t.objectOwner(t.Projection).NarrowedSource(m, out, Now(), false, a.Manifest().ReadSources[name]), nil
}

func (t *Tenant) inputApp(app platform.Service, c platform.Caller, name string, body []byte, at time.Time) (any, *platform.Error) {
	if receiver := t.InputReceivers[app.Manifest().ID]; receiver != nil {
		return receiver.Input(c, name, body, at)
	}
	return nil, unknown()
}

func (d *stagedDecision) inputApp(app platform.Service, c platform.Caller, name string, body []byte, at time.Time) (any, *platform.Error) {
	fork := d.stateApp(app)
	if receiver := d.privateRoles.InputReceivers[fork.Manifest().ID]; receiver != nil {
		return receiver.Input(c, name, body, at)
	}
	return nil, unknown()
}
