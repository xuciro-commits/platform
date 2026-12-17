package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
)

type stubAssistantHost struct {
	submitted int
}

func (h *stubAssistantHost) TenantID() string { return "t1" }

func (h *stubAssistantHost) ModelToolCatalog(platform.Member) runtimeprotocol.ModelToolCatalog {
	return runtimeprotocol.ModelToolCatalog{
		Entities: []platform.RecordTypeInfo{{
			Type:   "sales.deal",
			Title:  "Deal",
			Plural: "Deals",
			Fields: []platform.FieldInfo{{Name: "title", Title: "Title", Type: "text"}, {Name: "amount", Title: "Amount", Type: "money"}},
		}},
		Actions: []platform.Action{{
			Schema:  "sales.deal.edit",
			Target:  "sales.deal",
			Title:   "Edit deal",
			Payload: []platform.Field{{Name: "amount", Label: "Amount", Type: "money"}},
		}},
	}
}

func (h *stubAssistantHost) QueryModelObjects(_ platform.Member, _ runtimeprotocol.ModelObjectQuery, _ time.Time) (json.RawMessage, *platform.Error) {
	return platform.Raw(map[string]any{
		"records": []map[string]any{{"id": "D-1", "title": "Big Deal", "amount": map[string]any{"amount": 10000, "currency": "USD"}}},
	}), nil
}

func (h *stubAssistantHost) QueryModelWork(platform.Member, int, string, time.Time) (json.RawMessage, *platform.Error) {
	return json.RawMessage(`{"items":[]}`), nil
}

func (h *stubAssistantHost) SearchModelKnowledge(platform.Member, string, int, time.Time) []runtimeprotocol.Passage {
	return nil
}

func (h *stubAssistantHost) SubmitModelAction(_ context.Context, _ platform.Member, sub *pb.Submission, _ time.Time) (*pb.ChangeRecord, *platform.Error, []platform.FieldIssue) {
	h.submitted++
	return &pb.ChangeRecord{ChangeId: "chg-1", Submission: sub}, nil, nil
}

type stubModels struct{ Models }

func (stubModels) Callable(platform.Member, string) (platform.AIModel, platform.AIProvider, *platform.Error) {
	return platform.AIModel{Provider: "local", Model: "chat", Access: "everyone"}, platform.AIProvider{ID: "local", Kind: "local", BaseURL: "http://127.0.0.1:1/v1", Wire: "openai"}, nil
}

func (stubModels) Model(string) (platform.AIModel, platform.AIProvider, *platform.Error) {
	return platform.AIModel{Provider: "local", Model: "chat", Access: "everyone"}, platform.AIProvider{ID: "local", Kind: "local", BaseURL: "http://127.0.0.1:1/v1", Wire: "openai"}, nil
}

func TestAssistantConfirmedWriteSurvivesModelFailure(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	host := &stubAssistantHost{}
	step := 0
	var seenOnFollowUp []platform.Message
	settings := func(_, name string) string {
		return map[string]string{runtimeprotocol.AISettingAppModel: "local/chat", runtimeprotocol.AISettingMaxTokens: "4096"}[name]
	}
	resolver := ResolverFor(settings, &runtimeprotocol.AIInferencePolicy{Runtime: []runtimeprotocol.AIInferenceSite{{Provider: "local", Origin: "http://127.0.0.1:1", Location: "local"}}}, stubModels{})
	rt := Runtime{
		Tenant:       "t1",
		Models:       stubModels{},
		Settings:     settings,
		Resolver:     resolver,
		Suspended:    func(string) bool { return false },
		ModelAllowed: func(platform.Member, string) *platform.Error { return nil },
		Read: func(fn func(Runtime) *platform.Error) *platform.Error {
			return fn(Runtime{Models: stubModels{}, Resolver: resolver, Suspended: func(string) bool { return false }, ModelAllowed: func(platform.Member, string) *platform.Error { return nil }})
		},
		Meter: func(platform.Member, platform.AIUsage) *platform.Error { return nil },
		Call: func(_ platform.AIProvider, _ platform.AIModel, _ platform.Member, req platform.ChatRequest, _ time.Time) (platform.ChatAnswer, *platform.AIError) {
			step++
			switch step {
			case 1:
				return platform.ChatAnswer{ToolCalls: []platform.ToolCall{{ID: "q-1", Name: "query_sales_deal", Arguments: json.RawMessage(`{"limit":1}`)}}}, nil
			case 2:
				return platform.ChatAnswer{ToolCalls: []platform.ToolCall{{ID: "w-1", Name: "sales_deal_edit", Arguments: json.RawMessage(`{"target":"D-1","payload":{"amount":{"amount":12000000,"currency":"USD"}}}`)}}}, nil
			case 3:
				return platform.ChatAnswer{}, &platform.AIError{Status: 502, Detail: "upstream gateway timeout"}
			default:
				seenOnFollowUp = req.Messages
				return platform.ChatAnswer{Content: "Already updated to $120,000.00."}, nil
			}
		},
	}
	assistant := Assistant{
		Runtime: rt,
		Tools:   Tools{Host: host, Now: func() time.Time { return now }},
		Said:    func(e *platform.Error) string { return "localized: " + e.Message },
	}
	member := platform.Member{ID: "m-1", Tenant: "t1"}

	first, err := assistant.Turn(context.Background(), member, AssistantTurn{
		Messages: []platform.Message{{Role: "user", Content: "Update the deal to 120000"}},
	})
	if err != nil || first.Pending == nil || host.submitted != 0 {
		t.Fatalf("expected pending write confirmation, got reply=%+v err=%v submitted=%d", first, err, host.submitted)
	}

	confirmed, err := assistant.Turn(context.Background(), member, AssistantTurn{
		Messages: first.Messages,
		Confirm:  first.Pending.Call,
	})
	if err != nil {
		t.Fatalf("post-confirm model failure must return committed turn state, got err=%v", err)
	}
	if host.submitted != 1 || confirmed.Pending != nil || confirmed.Confirmation == nil || confirmed.Confirmation.Status != "accepted" {
		t.Fatalf("expected committed write and confirmation metadata, submitted=%d reply=%+v", host.submitted, confirmed)
	}
	if !strings.HasPrefix(confirmed.Problem, "localized: ") || !strings.Contains(confirmed.Problem, "upstream gateway timeout") {
		t.Fatalf("expected localized model failure in reply.Problem, got %q", confirmed.Problem)
	}

	followUp, err := assistant.Turn(context.Background(), member, AssistantTurn{
		Messages: append(confirmed.Messages, platform.Message{Role: "user", Content: "Did it go through?"}),
	})
	if err != nil || !strings.Contains(followUp.Messages[len(followUp.Messages)-1].Content, "120,000") {
		t.Fatalf("follow-up turn failed: reply=%+v err=%v", followUp, err)
	}
	for _, msg := range seenOnFollowUp {
		if msg.Role == "tool" && msg.ToolCallID == "w-1" && strings.Contains(msg.Content, "declined") {
			t.Fatalf("committed write was falsely reported as declined on next turn: %+v", seenOnFollowUp)
		}
	}
}
