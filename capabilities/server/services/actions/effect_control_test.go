package actions

import (
	"encoding/json"
	"go.opentelemetry.io/otel/trace"
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

type emitTestService struct{ platform.Service }

func (emitTestService) Manifest() platform.Manifest {
	return platform.Manifest{
		ID:    "crm",
		Emits: []platform.EffectKind{{Name: "invoice.sent", Title: "Send invoice", Irreversible: true}},
	}
}

func TestProgrammaticCallerHoldsAndCannotApproveEffects(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	aiMember := protocol.WithAICaller(platform.Member{ID: "admin-1"}, &protocol.AICaller{Kind: "token", Name: "script"})
	aiCaller := platform.NewCaller(nil, aiMember, "crm", false, false)
	humanCaller := platform.NewCaller(nil, platform.Member{ID: "admin-1"}, "platform", false, false)

	planned, err := (AppEffectPlan{
		Tenant:    "t1",
		App:       emitTestService{},
		Endpoints: []Endpoint{{ID: "ep-1", Kind: "webhook", Effects: []string{"crm/invoice.sent"}}},
		Run:       "dlg-1",
		Bind:      func(platform.AssetRef) ([]platform.AssetBinding, error) { return nil, nil },
		Exists:    func(string) bool { return false },
	}).Plan(aiCaller, "invoice.sent", "k1", "crm.invoice/INV-1", map[string]any{"id": "INV-1"}, now, nil)
	if err != nil || len(planned) != 1 || planned[0].State != "held" || planned[0].Agent != "admin-1" {
		t.Fatalf("expected programmatic caller irreversible effect to be held, got planned=%+v err=%+v", planned, err)
	}

	outbox := &Outbox{}
	outbox.Add(trace.SpanContext{}, planned[0])
	ctrl := EffectControl{
		Outbox:    outbox,
		Endpoints: &Endpoints{},
		Told:      func(platform.Effect, platform.Outcome, time.Time, bool) {},
		Valid:     func(Endpoint) bool { return true },
		Reviewed:  func(Queued) bool { return false },
	}

	if _, refusal := ctrl.Approve(aiCaller, planned[0].ID, now); refusal == nil || refusal.Code != pb.ErrorCode_ERROR_CODE_POLICY_DENIED {
		t.Fatalf("expected programmatic caller Approve to be refused with POLICY_DENIED, got %+v", refusal)
	}
	apply, refusal := ctrl.Approve(humanCaller, planned[0].ID, now)
	if refusal != nil || apply == nil {
		t.Fatalf("expected human caller Approve to succeed, got %+v", refusal)
	}
	apply(&pb.ChangeRecord{})
	if q, ok := outbox.Get(planned[0].ID); !ok || q.State != "pending" {
		t.Fatalf("expected approved effect state pending, got %+v", q)
	}

	outbox.Update(planned[0].ID, func(q *Queued) { q.State, q.Event = "unknown", protocol.CapabilityCallEvent })
	resolvePayload, _ := json.Marshal(map[string]any{"outcome": "delivered", "reason": "Verified upstream"})
	if _, refusal := ctrl.Resolve(aiCaller, planned[0].ID, resolvePayload, now); refusal == nil {
		t.Fatal("expected programmatic caller Resolve to be refused")
	}
	if _, refusal := ctrl.Retry(aiCaller, planned[0].ID, now); refusal == nil {
		t.Fatal("expected programmatic caller Retry on unknown capability call to be refused")
	}
}
