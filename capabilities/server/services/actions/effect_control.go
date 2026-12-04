package actions

import (
	"encoding/json"
	"platformserver/kernel/acceptedformat"
	"platformserver/kernel/protocol"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
)

type EffectControl struct {
	Outbox    *Outbox
	Endpoints *Endpoints
	Told      func(platform.Effect, platform.Outcome, time.Time, bool)
	Valid     func(Endpoint) bool
	Reviewed  func(Queued) bool
}

func (e EffectControl) EndpointDecider(remove string) func(platform.Caller, *pb.Submission, time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	return func(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
		return e.DecideEndpoint(c, s, now, remove)
	}
}

func (e EffectControl) EffectDecider(approve, discard, resolve, send string) func(platform.Caller, *pb.Submission, time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	return func(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
		return e.DecideEffect(c, s, now, approve, discard, resolve, send)
	}
}

func (e EffectControl) DecideEndpoint(c platform.Caller, s *pb.Submission, now time.Time, remove string) (func(*pb.ChangeRecord), *platform.Error) {
	if s.GetSchema().GetName() == remove {
		return e.RemoveEndpoint(c, s.GetTarget().GetId(), now)
	}
	return e.AddEndpoint(s.GetTarget().GetId(), s.GetPayload())
}

func (e EffectControl) DecideEffect(c platform.Caller, s *pb.Submission, now time.Time, approve, discard, resolve, send string) (func(*pb.ChangeRecord), *platform.Error) {
	id := s.GetTarget().GetId()
	switch s.GetSchema().GetName() {
	case approve:
		return e.Approve(c, id, now)
	case discard:
		return e.Discard(c, id, now)
	case resolve:
		return e.Resolve(c, id, s.GetPayload(), now)
	case send:
		return e.Send(c, id, now)
	}
	return e.Retry(c, id, now)
}

func (e EffectControl) RemoveEndpoint(c platform.Caller, id string, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	if !e.Endpoints.Has(id) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	if e.Outbox.Any(func(x Queued) bool { return x.Endpoint == id && x.State == "unknown" }) {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Resolve unknown deliveries before removing their endpoint")
	}
	return func(*pb.ChangeRecord) {
		e.Endpoints.Remove(id)
		var dropped []platform.Effect
		e.Outbox.UpdateAll(func(x *Queued) {
			if x.Endpoint == id && !protocol.EffectSettled(x.State) {
				x.State = "discarded"
				dropped = append(dropped, x.Effect)
			}
		})
		for _, x := range dropped {
			e.Told(x, platform.Outcome{Effect: x.ID, Result: "discarded", Detail: "its endpoint was removed by " + c.ID}, now, c.Replaying)
		}
	}, nil
}

func (e EffectControl) AddEndpoint(id string, payload []byte) (func(*pb.ChangeRecord), *platform.Error) {
	var ep Endpoint
	if json.Unmarshal(payload, &ep) != nil || id == "" || id == DeferredRequestEndpoint || !e.Valid(ep) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if e.Endpoints.Has(id) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	ep.ID = id
	return func(*pb.ChangeRecord) { e.Endpoints.Add(ep) }, nil
}

func (e EffectControl) find(id string) (Queued, bool, *platform.Error) {
	x, found := e.Outbox.Get(id)
	if found && e.Reviewed(x) {
		return x, found, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Manage this command through its dispatch review and declared reviewer role")
	}
	return x, found, nil
}

func (e EffectControl) Approve(c platform.Caller, id string, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	x, found, refusal := e.find(id)
	if refusal != nil {
		return nil, refusal
	}
	if !found || x.State != "held" {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	if !c.Replaying && c.IsAI() {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "A person approves held deliveries")
	}
	return func(r *pb.ChangeRecord) {
		e.Outbox.Update(id, func(q *Queued) { q.State, q.Due = "pending", now })
	}, nil
}

func (e EffectControl) Discard(c platform.Caller, id string, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	x, found, refusal := e.find(id)
	if refusal != nil {
		return nil, refusal
	}
	if found && x.State == "unknown" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "An unknown delivery needs reconciliation or a recorded human decision")
	}
	if !found || protocol.EffectSettled(x.State) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	return func(r *pb.ChangeRecord) {
		e.Outbox.Update(id, func(q *Queued) {
			q.State = "discarded"
			x = *q
		})
		e.Told(x.Effect, platform.Outcome{Effect: x.ID, Result: "discarded", Detail: "discarded by " + c.ID}, now, c.Replaying)
	}, nil
}

func (e EffectControl) Resolve(c platform.Caller, id string, payload []byte, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	x, found, refusal := e.find(id)
	if refusal != nil {
		return nil, refusal
	}
	var input struct {
		Outcome, Reason string
		Answer          json.RawMessage
	}
	if !found || x.State != "unknown" || x.Sending || (!c.Replaying && c.IsAI()) || json.Unmarshal(payload, &input) != nil || !slices.Contains([]string{"delivered", "rejected"}, input.Outcome) || strings.TrimSpace(input.Reason) == "" || len(input.Reason) > 4096 || len(input.Answer) > 64<<10 {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "An unknown delivery needs a human result and bounded evidence")
	}
	return func(*pb.ChangeRecord) {
		e.Outbox.Update(id, func(q *Queued) {
			q.State, q.Error, q.Last = input.Outcome, "Resolved by "+c.ID+": "+input.Reason, now
			x = *q
		})
		e.Told(x.Effect, platform.Outcome{Effect: x.ID, Result: input.Outcome, Detail: x.Error, Answer: input.Answer}, now, c.Replaying)
	}, nil
}

func (e EffectControl) Retry(c platform.Caller, id string, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	x, found, refusal := e.find(id)
	if refusal != nil {
		return nil, refusal
	}
	unknownConnector := found && x.Event == protocol.CapabilityCallEvent && x.State == "unknown" && (c.Replaying || !c.IsAI())
	if !found || x.Sending || (x.State != "failed" && x.State != "rejected" && !unknownConnector) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	return func(*pb.ChangeRecord) {
		e.Outbox.Update(id, func(q *Queued) {
			q.State, q.Due, q.Since = "pending", now, q.Attempts
			q.CallbackError = ""
			x = *q
		})
		if x.Event == protocol.CapabilityCallEvent {
			e.Told(x.Effect, platform.Outcome{Effect: x.ID, Result: "retrying", Detail: "Retry requested by " + c.ID}, now, c.Replaying)
		}
	}, nil
}

func (e EffectControl) Send(c platform.Caller, id string, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	x, found, refusal := e.find(id)
	if refusal != nil {
		return nil, refusal
	}
	if !found || x.Sending || x.State != "pending" || x.Endpoint == acceptedformat.OperationEndpoint {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	return func(*pb.ChangeRecord) {
		e.Outbox.Update(id, func(q *Queued) {
			if q.State == "pending" && !q.Sending {
				q.Due = now
			}
		})
	}, nil
}
