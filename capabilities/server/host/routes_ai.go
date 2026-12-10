package host

import (
	"cmp"
	"context"
	"net/http"
	"platformserver/kernel/protocol"
	transport "platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/ai/conversation"
	"platformserver/services/ai/gateway"
	"strings"
	"time"
)

func (t *Tenant) conversationEngine(now func() time.Time, m platform.Member, r *http.Request) conversation.Engine {
	return conversation.Engine{Runtime: t.gatewayRuntime(), Tools: gateway.Tools{Host: t, Now: now}, Now: now,
		Say: func(k string) string {
			l, _ := recordRead(t, context.Background(), func(t *Tenant) (string, *platform.Error) { return t.Language(m, r), nil })
			return t.i18n.Say(l, k)
		},
		DisplayName: func(id string) string {
			n, _ := recordRead(t, context.Background(), func(t *Tenant) (string, *platform.Error) { return t.IdentityProfile.MemberDisplayName(id), nil })
			return n
		}}
}

func (h *Host) routesAI(rt *routes) {
	say := func(t *Tenant, m platform.Member, r *http.Request) func(string) string {
		return func(s string) string { return t.i18n.Say(t.Language(m, r), s) }
	}
	said := func(t *Tenant, m platform.Member, r *http.Request) func(*platform.Error) *platform.Error {
		return func(e *platform.Error) *platform.Error { return t.i18n.Said(e, t.Language(m, r)) }
	}
	rt.handle(transport.Route{Pattern: "GET /v1/ai/training/export", Summary: "Export a fixed currently qualified SFT or DPO dataset without external calls", Answer: protocol.AITrainingExport{}, Query: []transport.Param{{Name: "format", Description: "sft or dpo"}}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		gateway.ServeTrainingExport(w, r, func() (protocol.AITrainingExport, *platform.Error) {
			return recordRead(t, r.Context(), func(t *Tenant) (protocol.AITrainingExport, *platform.Error) {
				return gateway.ExportTraining(t.Training, platform.NewCaller(runtime{t: t}, m, protocol.AIApp, false, false), r.URL.Query().Get("format"), h.Now())
			})
		}, func(id string, b []byte) error {
			return t.files().Put(r.Context(), "training/"+t.ID+"/"+id+".json", b, "application/json")
		}, say(t, m, r), func(w http.ResponseWriter, e *platform.Error) { Reply(w, nil, e) }, WriteJSON)
	})
	rt.handle(transport.Route{Pattern: "GET /v1/ai/knowledge-index", Summary: "Original knowledge vector index preparation and current retrieval mode", Answer: protocol.KnowledgeIndexStatus{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (protocol.KnowledgeIndexStatus, *platform.Error) {
		status, err := t.KnowledgeIndexStatus(r.Context(), m)
		status.Problem = say(t, m, r)(status.Problem)
		return status, err
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/ai/model-selection", Summary: "Purpose-compatible models and effective configuration from the original AI and settings owners", Answer: gateway.ModelSelection{}, Query: []transport.Param{{Name: "purpose", Description: "generation, agent or embedding"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (gateway.ModelSelection, *platform.Error) {
		selection, err := t.ModelSelection(r.Context(), m, r.URL.Query().Get("purpose"))
		selection.Localize(say(t, m, r))
		return selection, err
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/ai/assistant", Summary: "One assistant turn: the model answers with the caller's tools; reads run, a write comes back to confirm", Body: gateway.AssistantTurn{}, Answer: gateway.AssistantReply{}}, transport.Bounded(chatMaxBytes, "The conversation could not be read", func(r *http.Request, m platform.Member, t *Tenant, turn gateway.AssistantTurn) (gateway.AssistantReply, *platform.Error) {
		return (gateway.Assistant{Runtime: t.gatewayRuntime(), Tools: gateway.Tools{Host: t, Now: h.Now}, Say: say(t, m, r), Said: func(e *platform.Error) string { return said(t, m, r)(e).Message }}).Turn(r.Context(), m, turn)
	}))
	conversation.RegisterRuntimeRoutes(func(p, s string, b, a any, q [][2]string, fn func(http.ResponseWriter, *http.Request, platform.Member, conversation.TenantRuntime)) {
		rt.handle(transport.Route{Pattern: p, Summary: s, Body: b, Answer: a, Query: transport.Params(q)}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
			fn(w, r, m, conversation.TenantRuntime{
				TenantID: t.ID, Gateway: t.gatewayRuntime(), Tools: gateway.Tools{Host: t, Now: h.Now}, Engine: t.conversationEngine(h.Now, m, r), Say: say(t, m, r), Said: said(t, m, r),
				Chat: func(req platform.ChatRequest, d ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError) {
					return t.Chat(m, req, h.Now(), d...)
				},
				DesignChat: func(req platform.ChatRequest, d ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError) {
					return t.DesignChat(m, req, h.Now(), d...)
				},
				ProviderModels: func(id string, ref bool) ([]protocol.CatalogModel, *platform.Error, *platform.AIError) {
					return t.ProviderModels(m, id, ref)
				},
			})
		})
	}, func(p, s string, b, a any, fn http.HandlerFunc) {
		rt.public(transport.Route{Pattern: p, Summary: s, Body: b, Answer: a}, fn)
	}, conversation.RuntimeRouteDeps{MaxBytes: chatMaxBytes, Now: h.Now, ReplyErr: func(w http.ResponseWriter, e *platform.Error) { Reply(w, nil, e) }, WriteJSON: WriteJSON, WebChat: func(w http.ResponseWriter, r *http.Request, hint string) (string, platform.Member, conversation.Engine, bool) {
		tid := cmp.Or(strings.TrimSpace(hint), strings.TrimSpace(r.Header.Get(TenantHeader)), strings.TrimSpace(r.URL.Query().Get("tenant")))
		t := h.tenantByID(tid)
		if t == nil && tid == "" && len(h.currentTenants()) > 0 {
			t = h.currentTenants()[0]
		}
		if t == nil || transport.Unavailable(w, r, t.quarantined(), t.console.State()) {
			if t == nil {
				http.NotFound(w, r)
			}
			return "", platform.Member{}, conversation.Engine{}, false
		}
		op, _ := recordRead(t, r.Context(), func(t *Tenant) (platform.Member, *platform.Error) {
			return conversation.ResolveOperator(t.IdentityProfile.MessageDirectory(h.Now()), t.Member, t.ID), nil
		})
		return t.ID, op, t.conversationEngine(h.Now, op, r), true
	}})
	rt.handle(transport.Route{Pattern: "GET /v1/capabilities/calls/ai/{id}", Summary: "Read the original typed AI call result after member and source checks", Answer: platform.OperationResult{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (platform.OperationResult, *platform.Error) {
		return t.ReadCapabilityAI(r.Context(), m, r.PathValue("id"), h.Now())
	}))
}
