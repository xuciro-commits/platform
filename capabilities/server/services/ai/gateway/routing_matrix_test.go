package gateway

import (
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"testing"
	"time"
)

type matrixStubRegistry struct {
	models    map[string]platform.AIModel
	providers map[string]platform.AIProvider
}

func (s matrixStubRegistry) Model(name string) (platform.AIModel, platform.AIProvider, *platform.Error) {
	m, ok := s.models[name]
	if !ok {
		return platform.AIModel{}, platform.AIProvider{}, &platform.Error{Message: "not found"}
	}
	return m, s.providers[m.Provider], nil
}

func TestL1RouterZeroThinkingAndInheritance(t *testing.T) {
	reg := matrixStubRegistry{
		models: map[string]platform.AIModel{
			"magpie/deepseek-v4.1-flash": {
				Provider: "magpie",
				Model:    "deepseek-v4.1-flash",
				Access:   "everyone",
				Capabilities: &platform.ModelCapabilities{
					Adapter:          "deepseek",
					ThinkingModes:    []string{"enabled", "disabled"},
					OutputModalities: []string{"text"},
					Purposes:         []string{"generation", "agent"},
				},
			},
		},
		providers: map[string]platform.AIProvider{
			"magpie": {ID: "magpie", Kind: "local", BaseURL: "http://127.0.0.1:3425/v1", Wire: "openai"},
		},
	}
	settings := map[string]string{
		"ai/app-model":  "magpie/deepseek-v4.1-flash",
		"ai/max-tokens": "8192",
	}
	res := ResolverFor(func(app, key string) string { return settings[app+"/"+key] }, &protocol.AIInferencePolicy{
		Runtime: []protocol.AIInferenceSite{{Provider: "magpie", Origin: "http://127.0.0.1:3425", Location: "local"}},
	}, reg)

	binding, _, err := res.Resolve("@conversation-router", "@conversation-router", platform.ModelOptions{})
	if err != nil {
		t.Fatalf("Resolve @conversation-router failed: %v", err)
	}
	if binding.Model != "magpie/deepseek-v4.1-flash" {
		t.Fatalf("expected inherited app-model, got %q", binding.Model)
	}
	if binding.Options.Thinking != "disabled" {
		t.Fatalf("expected L1 router to enforce thinking=disabled, got %q", binding.Options.Thinking)
	}
	if binding.Options.MaxTokens != 384 {
		t.Fatalf("expected L1 router to cap MaxTokens at 384, got %d", binding.Options.MaxTokens)
	}
}

func TestRuntimeAutomaticFailover(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	models := map[string]platform.AIModel{
		"primary/m1": {Provider: "primary", Model: "m1", Access: "everyone"},
		"backup/m2":  {Provider: "backup", Model: "m2", Access: "everyone"},
	}
	providers := map[string]platform.AIProvider{
		"primary": {ID: "primary", Kind: "local", BaseURL: "http://127.0.0.1:9001/v1", Wire: "openai"},
		"backup":  {ID: "backup", Kind: "local", BaseURL: "http://127.0.0.1:9002/v1", Wire: "openai"},
	}
	reg := matrixStubRegistry{models: models, providers: providers}
	policy := protocol.AIInferencePolicy{
		Runtime: []protocol.AIInferenceSite{
			{Provider: "primary", Origin: "http://127.0.0.1:9001", Location: "local"},
			{Provider: "backup", Origin: "http://127.0.0.1:9002", Location: "local"},
		},
	}
	settings := map[string]string{
		"ai/app-model":      "primary/m1",
		"ai/fallback-model": "backup/m2",
		"ai/max-tokens":     "4096",
	}
	called := []string{}
	var rt Runtime
	rt = Runtime{
		Tenant:    "t1",
		Models:    matrixStubModels{reg: reg},
		Inference: policy,
		Settings:  func(app, name string) string { return settings[app+"/"+name] },
		Resolver:  ResolverFor(func(app, key string) string { return settings[app+"/"+key] }, &policy, reg),
		Suspended: func(string) bool { return false },
		ModelAllowed: func(platform.Member, string) *platform.Error {
			return nil
		},
		Meter: func(platform.Member, platform.AIUsage) *platform.Error { return nil },
		Call: func(pv platform.AIProvider, model platform.AIModel, _ platform.Member, _ platform.ChatRequest, _ time.Time) (platform.ChatAnswer, *platform.AIError) {
			called = append(called, model.Name())
			if pv.ID == "primary" {
				return platform.ChatAnswer{}, &platform.AIError{Status: 503, Detail: "primary overloaded"}
			}
			return platform.ChatAnswer{Content: "answered by backup", Usage: platform.AIUsage{Model: model.Name()}}, nil
		},
		Read: func(fn func(Runtime) *platform.Error) *platform.Error { return fn(rt) },
	}

	ans, refusal, failure := rt.Chat(platform.Member{ID: "u1", Tenant: "t1"}, platform.ChatRequest{
		Messages: []platform.Message{{Role: "user", Content: "ping"}},
	}, protocol.AIStageRuntime, now)
	if refusal != nil || failure != nil {
		t.Fatalf("expected automatic failover to succeed, got refusal=%v failure=%v", refusal, failure)
	}
	if ans.Content != "answered by backup" || len(called) != 2 || called[0] != "primary/m1" || called[1] != "backup/m2" {
		t.Fatalf("unexpected failover trace: called=%v content=%q", called, ans.Content)
	}
}

type matrixStubModels struct {
	Models
	reg matrixStubRegistry
}

func (s matrixStubModels) Callable(_ platform.Member, name string) (platform.AIModel, platform.AIProvider, *platform.Error) {
	return s.reg.Model(name)
}
func (s matrixStubModels) Model(name string) (platform.AIModel, platform.AIProvider, *platform.Error) {
	return s.reg.Model(name)
}
func (s matrixStubModels) AllModels() []platform.AIModel {
	out := []platform.AIModel{}
	for _, m := range s.reg.models {
		out = append(out, m)
	}
	return out
}
