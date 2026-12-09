package host

import (
	"encoding/json"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	transport "platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/ai/gateway"
)

func (h *Host) routesAI(rt *routes) {
	say := func(t *Tenant, m platform.Member, r *http.Request) func(string) string {
		return func(s string) string { return t.i18n.Say(t.Language(m, r), s) }
	}
	said := func(t *Tenant, m platform.Member, r *http.Request) func(*platform.Error) *platform.Error {
		return func(e *platform.Error) *platform.Error { return t.i18n.Said(e, t.Language(m, r)) }
	}
	replyErr := func(w http.ResponseWriter, err *platform.Error) { Reply(w, nil, err) }
	rt.handle(transport.Route{Pattern: "GET /v1/ai/training/export", Summary: "Export a fixed currently qualified SFT or DPO dataset without external calls", Answer: protocol.AITrainingExport{}, Query: []transport.Param{{Name: "format", Description: "sft or dpo"}}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		answer, refusal := recordRead(t, r.Context(), func(t *Tenant) (protocol.AITrainingExport, *platform.Error) {
			if t.Training == nil {
				return protocol.AITrainingExport{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "Training data is unavailable")
			}
			return t.Training.TrainingExport(platform.NewCaller(runtime{t: t}, m, protocol.AIApp, false, false), r.URL.Query().Get("format"), h.Now())
		})
		if refusal != nil {
			Reply(w, nil, refusal)
			return
		}
		artifact, _ := json.Marshal(answer)
		if err := t.files().Put(r.Context(), "training/"+t.ID+"/"+answer.ID+".json", artifact, "application/json"); err != nil {
			http.Error(w, say(t, m, r)("Training export could not be saved"), http.StatusInternalServerError)
			return
		}
		WriteJSON(w, http.StatusOK, answer)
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
	for _, endpoint := range []struct {
		path   string
		design bool
	}{{"POST /v1/ai/chat", false}, {"POST /v1/build/ai/chat", true}} {
		rt.handle(transport.Route{Pattern: endpoint.path, Summary: "Call an authorized model in the endpoint execution stage; the call is metered", Body: platform.ChatRequest{}, Answer: platform.ChatAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
			chat := t.Chat
			if endpoint.design {
				chat = t.DesignChat
			}
			gateway.ChatEndpoint{MaxBytes: chatMaxBytes, Say: say(t, m, r), Said: said(t, m, r), Reply: replyErr, JSON: WriteJSON,
				Chat: func(req platform.ChatRequest, delta ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError) {
					return chat(m, req, h.Now(), delta...)
				}}.Serve(w, r)
		})
	}
	rt.handle(transport.Route{Pattern: "POST /v1/ai/assistant", Summary: "One assistant turn: the model answers with the caller's tools; reads run, a write comes back to confirm", Body: gateway.AssistantTurn{}, Answer: gateway.AssistantReply{}}, transport.Bounded(chatMaxBytes, "The conversation could not be read", func(r *http.Request, m platform.Member, t *Tenant, turn gateway.AssistantTurn) (gateway.AssistantReply, *platform.Error) {
		return (gateway.Assistant{Runtime: t.gatewayRuntime(), Tools: gateway.Tools{Host: t, Now: h.Now}, Say: say(t, m, r), Said: func(e *platform.Error) string { return said(t, m, r)(e).Message }}).Turn(r.Context(), m, turn)
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/ai/providers/{id}/models", Summary: "A provider's catalog of models", Answer: []protocol.CatalogModel{}, Query: []transport.Param{{Name: "refresh", Description: "true reads the catalog from the provider again"}}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		models, err, failure := t.ProviderModels(m, r.PathValue("id"), r.URL.Query().Get("refresh") == "true")
		gateway.ServeProviderModels(w, models, err, failure, say(t, m, r), replyErr, WriteJSON)
	})
	rt.handle(transport.Route{Pattern: "GET /v1/ai/voice-config", Summary: "Resolved voice transcription and call summary model settings", Answer: gateway.VoiceConfig{}}, transport.Answering(func(_ *http.Request, _ platform.Member, t *Tenant) (gateway.VoiceConfig, *platform.Error) {
		return t.gatewayRuntime().VoiceConfig(), nil
	}))
	rt.handle(transport.Route{Pattern: "POST /v1/ai/transcribe", Summary: "Transcribe audio through an enabled voice model; the call is metered"}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		t.gatewayRuntime().ServeTranscribe(w, r, m, h.Now(), say(t, m, r), said(t, m, r), replyErr, WriteJSON)
	})
	rt.handle(transport.Route{Pattern: "GET /v1/ai/vendors", Summary: "The vendors a provider may be", Answer: []protocol.AIVendor{}}, func(w http.ResponseWriter, _ *http.Request, _ platform.Member, _ *Tenant) {
		WriteJSON(w, http.StatusOK, protocol.AIVendors)
	})
	rt.handle(transport.Route{Pattern: "GET /v1/capabilities/calls/ai/{id}", Summary: "Read the original typed AI call result after member and source checks", Answer: platform.OperationResult{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (platform.OperationResult, *platform.Error) {
		return t.ReadCapabilityAI(r.Context(), m, r.PathValue("id"), h.Now())
	}))
}
