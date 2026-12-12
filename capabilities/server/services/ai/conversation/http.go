package conversation

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/ai/gateway"
	"strings"
	"time"
)

func ResolveTenantHint(r *http.Request, headerName, hint string) string {
	return cmp.Or(strings.TrimSpace(hint), strings.TrimSpace(r.Header.Get(headerName)), strings.TrimSpace(r.URL.Query().Get("tenant")))
}

func ResolveOperator(entries []protocol.MessageMemberEntry, lookup func(string) (platform.Member, bool), tenantID string) platform.Member {
	var fallback platform.Member
	for _, e := range entries {
		if m, ok := lookup(e.ID); ok && !e.Agent && !m.Agent {
			if m.Roles["platform"] == "admin" {
				return m
			}
			if fallback.ID == "" {
				fallback = m
			}
		}
	}
	if fallback.ID != "" {
		return fallback
	}
	if m, ok := lookup("admin"); ok {
		return m
	}
	return platform.Member{ID: "admin", Tenant: tenantID, Roles: map[string]string{"platform": "admin"}}
}

type TenantRuntimeHost interface {
	protocol.ModelToolHost
	Chat(platform.Member, platform.ChatRequest, time.Time, ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError)
	DesignChat(platform.Member, platform.ChatRequest, time.Time, ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError)
	ProviderModels(platform.Member, string, bool) ([]protocol.CatalogModel, *platform.Error, *platform.AIError)
}

type TenantRuntime struct {
	TenantID       string
	Gateway        gateway.Runtime
	Tools          gateway.Tools
	Engine         Engine
	Say            func(string) string
	Said           func(*platform.Error) *platform.Error
	Chat           func(platform.ChatRequest, ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError)
	DesignChat     func(platform.ChatRequest, ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError)
	ProviderModels func(string, bool) ([]protocol.CatalogModel, *platform.Error, *platform.AIError)
}

func NewEngine(
	tenantID string,
	files platform.FileStore,
	gw gateway.Runtime,
	host protocol.ModelToolHost,
	now func() time.Time,
	say func(string) string,
	display func(string) string,
) Engine {
	BindTenantFiles(tenantID, files)
	return Engine{
		Runtime:     gw,
		Tools:       gateway.Tools{Host: host, Now: now},
		Now:         now,
		Say:         say,
		DisplayName: display,
	}
}

func NewTenantRuntime(
	tenantID string,
	host TenantRuntimeHost,
	gw gateway.Runtime,
	eng Engine,
	m platform.Member,
	now func() time.Time,
	say func(string) string,
	said func(*platform.Error) *platform.Error,
) TenantRuntime {
	return TenantRuntime{
		TenantID: tenantID,
		Gateway:  gw,
		Tools:    gateway.Tools{Host: host, Now: now},
		Engine:   eng,
		Say:      say,
		Said:     said,
		Chat: func(req platform.ChatRequest, d ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError) {
			return host.Chat(m, req, now(), d...)
		},
		DesignChat: func(req platform.ChatRequest, d ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError) {
			return host.DesignChat(m, req, now(), d...)
		},
		ProviderModels: func(id string, ref bool) ([]protocol.CatalogModel, *platform.Error, *platform.AIError) {
			return host.ProviderModels(m, id, ref)
		},
	}
}

type RuntimeRouteDeps struct {
	MaxBytes  int64
	Now       func() time.Time
	ReplyErr  func(http.ResponseWriter, *platform.Error)
	WriteJSON func(http.ResponseWriter, int, any)
	WebChat   func(w http.ResponseWriter, r *http.Request, hint string) (tenantID string, operator platform.Member, engine Engine, ok bool)
}

func RegisterRuntimeRoutes(
	authed func(pattern, summary string, body, answer any, query [][2]string, fn func(http.ResponseWriter, *http.Request, platform.Member, TenantRuntime)),
	public func(pattern, summary string, body, answer any, fn http.HandlerFunc),
	deps RuntimeRouteDeps,
) {
	authed("POST /v1/ai/chat", "Call an authorized model in the endpoint execution stage; the call is metered", platform.ChatRequest{}, platform.ChatAnswer{}, nil, func(w http.ResponseWriter, r *http.Request, _ platform.Member, tr TenantRuntime) {
		gateway.ServeChatCall(w, r, deps.MaxBytes, tr.Say, tr.Said, deps.ReplyErr, deps.WriteJSON, tr.Chat)
	})
	authed("POST /v1/build/ai/chat", "Call an authorized model in the design execution stage; the call is metered", platform.ChatRequest{}, platform.ChatAnswer{}, nil, func(w http.ResponseWriter, r *http.Request, _ platform.Member, tr TenantRuntime) {
		gateway.ServeChatCall(w, r, deps.MaxBytes, tr.Say, tr.Said, deps.ReplyErr, deps.WriteJSON, tr.DesignChat)
	})
	authed("GET /v1/ai/providers/{id}/models", "A provider's catalog of models", nil, []protocol.CatalogModel{}, [][2]string{{"refresh", "true reads the catalog from the provider again"}}, func(w http.ResponseWriter, r *http.Request, _ platform.Member, tr TenantRuntime) {
		models, err, failure := tr.ProviderModels(r.PathValue("id"), r.URL.Query().Get("refresh") == "true")
		gateway.ServeProviderModels(w, models, err, failure, tr.Say, deps.ReplyErr, deps.WriteJSON)
	})
	authed("GET /v1/ai/routing", "Resolved L0-L3 tiered model routing matrix, enforced policies and provider health", nil, protocol.AIRoutingMatrix{}, nil, func(w http.ResponseWriter, _ *http.Request, _ platform.Member, tr TenantRuntime) {
		deps.WriteJSON(w, http.StatusOK, tr.Gateway.RoutingMatrix(deps.Now(), tr.Say))
	})
	authed("GET /v1/ai/voice-config", "Resolved voice transcription, speech synthesis and call summary model settings", nil, gateway.VoiceConfig{}, nil, func(w http.ResponseWriter, _ *http.Request, _ platform.Member, tr TenantRuntime) {
		deps.WriteJSON(w, http.StatusOK, tr.Gateway.VoiceConfig())
	})
	authed("POST /v1/ai/transcribe", "Transcribe audio through an enabled voice model; the call is metered", nil, nil, nil, func(w http.ResponseWriter, r *http.Request, m platform.Member, tr TenantRuntime) {
		tr.Gateway.ServeTranscribe(w, r, m, deps.Now(), tr.Say, tr.Said, deps.ReplyErr, deps.WriteJSON)
	})
	authed("POST /v1/ai/speak", "Synthesize spoken audio through an enabled L0 TTS model; the call is metered", gateway.SpeakRequest{}, nil, nil, func(w http.ResponseWriter, r *http.Request, m platform.Member, tr TenantRuntime) {
		tr.Gateway.ServeSpeak(w, r, m, deps.Now(), tr.Say, tr.Said, deps.ReplyErr, deps.WriteJSON)
	})
	authed("GET /v1/ai/conversations/{id}", "Read live conversation runtime snapshot", nil, ConversationView{}, nil, func(w http.ResponseWriter, r *http.Request, _ platform.Member, tr TenantRuntime) {
		ServeRead(w, tr.TenantID, r.PathValue("id"), deps.Now(), deps.WriteJSON)
	})
	authed("GET /v1/ai/conversations/{id}/events", "Subscribe to bidirectional real-time conversation events", nil, nil, nil, func(w http.ResponseWriter, r *http.Request, _ platform.Member, tr TenantRuntime) {
		ServeStream(w, r, tr.TenantID, r.PathValue("id"), deps.Now())
	})
	authed("POST /v1/ai/conversations/{id}/events", "Dispatch utterance, task command or controller handoff into a live conversation", ConversationInput{}, ConversationView{}, nil, func(w http.ResponseWriter, r *http.Request, m platform.Member, tr TenantRuntime) {
		ServeInput(w, r, tr.TenantID, r.PathValue("id"), m, tr.Engine, deps.ReplyErr, deps.WriteJSON)
	})
	authed("GET /v1/ai/vendors", "The vendors a provider may be", nil, []protocol.AIVendor{}, nil, func(w http.ResponseWriter, _ *http.Request, _ platform.Member, _ TenantRuntime) {
		deps.WriteJSON(w, http.StatusOK, protocol.AIVendors)
	})
	authed("GET /v1/ai/conversation-operations", "Omnichannel customer service and voice operations metrics, pickup latency, AI resolution rate, human takeover rate and recent closed summaries", nil, ConversationOperationsView{}, [][2]string{{"window", "24h, 7d, 30d or all"}, {"channel", "Optional channel filter: voice, webchat, wecom, feishu, dingtalk, webhook or messages"}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, tr TenantRuntime) {
		ServeOperationsOverview(w, r, tr.TenantID, m, tr.Tools, deps.Now(), tr.Say, deps.ReplyErr, deps.WriteJSON)
	})
	authed("GET /v1/ai/im-bridges", "List external enterprise IM bridge configurations, bound customer rooms and recent outbound delivery receipts", nil, ExternalBridgeOverview{}, nil, func(w http.ResponseWriter, _ *http.Request, m platform.Member, tr TenantRuntime) {
		if !canManageIMBridges(m) {
			deps.ReplyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, tr.Say("AI administration access is required")))
			return
		}
		deps.WriteJSON(w, http.StatusOK, ExternalBridgeHubFor(tr.TenantID).Overview())
	})
	authed("POST /v1/ai/im-bridges/{provider}", "Update external enterprise IM bridge mode, outbound webhook URL or rotate verification token", ExternalBridgeUpdateRequest{}, ExternalBridgeConfig{}, nil, func(w http.ResponseWriter, r *http.Request, m platform.Member, tr TenantRuntime) {
		if !canManageIMBridges(m) {
			deps.ReplyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, tr.Say("AI administration access is required")))
			return
		}
		var req ExternalBridgeUpdateRequest
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req) != nil {
			deps.ReplyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, tr.Say("Invalid bridge configuration payload")))
			return
		}
		cfg, err := ExternalBridgeHubFor(tr.TenantID).UpdateConfig(r.PathValue("provider"), req)
		if err != nil {
			deps.ReplyErr(w, tr.Said(err))
			return
		}
		deps.WriteJSON(w, http.StatusOK, cfg)
	})
	authed("POST /v1/ai/im-bridges/{provider}/simulate", "Simulate an inbound external enterprise IM customer message through the unified Conversation Runtime", ExternalBridgeInboundInput{}, ExternalBridgeWebhookAnswer{}, nil, func(w http.ResponseWriter, r *http.Request, m platform.Member, tr TenantRuntime) {
		if !canManageIMBridges(m) {
			deps.ReplyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, tr.Say("AI administration access is required")))
			return
		}
		var in ExternalBridgeInboundInput
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
			deps.ReplyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, tr.Say("Invalid webhook payload")))
			return
		}
		ans, err := tr.Engine.IngestExternalBridgeMessage(r.Context(), tr.TenantID, m, r.PathValue("provider"), in)
		if err != nil {
			deps.ReplyErr(w, tr.Said(err))
			return
		}
		deps.WriteJSON(w, http.StatusOK, ans)
	})
	public("POST /v1/webchat/sessions", "Start or resume a public customer webchat session bridged into workspace messages", WebChatStartRequest{}, WebChatSessionView{}, func(w http.ResponseWriter, r *http.Request) {
		if req, ok := DecodeWebChatStart(w, r, deps.ReplyErr); ok {
			if tid, op, eng, ok := deps.WebChat(w, r, req.Tenant); ok {
				ServeWebChatStart(w, r, req, tid, op, eng, deps.ReplyErr, deps.WriteJSON)
			}
		}
	})
	public("GET /v1/webchat/sessions/{id}", "Read current visitor webchat transcript and controller state", nil, WebChatSessionView{}, func(w http.ResponseWriter, r *http.Request) {
		if tid, _, _, ok := deps.WebChat(w, r, ""); ok {
			ServeWebChatRead(w, r, tid, r.PathValue("id"), deps.ReplyErr, deps.WriteJSON)
		}
	})
	public("GET /v1/webchat/sessions/{id}/events", "Subscribe to real-time webchat replies and human handoff updates", nil, nil, func(w http.ResponseWriter, r *http.Request) {
		if tid, _, _, ok := deps.WebChat(w, r, ""); ok {
			ServeWebChatStream(w, r, tid, r.PathValue("id"), deps.Now(), deps.ReplyErr)
		}
	})
	public("GET /v1/webchat/sessions/{id}/attachments/{hash}", "Download an attachment shared in an authorized visitor webchat session", nil, nil, func(w http.ResponseWriter, r *http.Request) {
		if tid, _, _, ok := deps.WebChat(w, r, ""); ok {
			ServeWebChatAttachment(w, r, tid, r.PathValue("id"), r.PathValue("hash"), deps.ReplyErr)
		}
	})
	public("POST /v1/webchat/sessions/{id}/messages", "Post a visitor message or human handoff request into a webchat session", WebChatMessageInput{}, WebChatSessionView{}, func(w http.ResponseWriter, r *http.Request) {
		if tid, op, eng, ok := deps.WebChat(w, r, ""); ok {
			ServeWebChatMessage(w, r, tid, r.PathValue("id"), op, eng, deps.ReplyErr, deps.WriteJSON)
		}
	})
	public("POST /v1/webchat/sessions/{id}/close", "Close a visitor webchat session and archive an L3 service summary to linked CRM records", WebChatMessageInput{}, WebChatSessionView{}, func(w http.ResponseWriter, r *http.Request) {
		if tid, op, eng, ok := deps.WebChat(w, r, ""); ok {
			ServeWebChatClose(w, r, tid, r.PathValue("id"), op, eng, deps.ReplyErr, deps.WriteJSON)
		}
	})
	public("GET /v1/im/webhooks/{provider}", "Verify external enterprise IM webhook callback URL challenge or echostr", nil, nil, func(w http.ResponseWriter, r *http.Request) {
		if tid, _, _, ok := deps.WebChat(w, r, ""); ok {
			ServeExternalBridgeVerify(w, r, tid, r.PathValue("provider"), deps.ReplyErr, deps.WriteJSON)
		}
	})
	public("POST /v1/im/webhooks/{provider}", "Receive inbound enterprise IM events from WeCom, Feishu, DingTalk or generic webhooks", nil, ExternalBridgeWebhookAnswer{}, func(w http.ResponseWriter, r *http.Request) {
		if tid, op, eng, ok := deps.WebChat(w, r, ""); ok {
			ServeExternalBridgeWebhook(w, r, tid, r.PathValue("provider"), op, eng, deps.ReplyErr, deps.WriteJSON)
		}
	})
}

func canManageIMBridges(m platform.Member) bool {
	if m.Agent || protocol.ReadAICaller(m) != nil {
		return false
	}
	return m.Roles["platform"] == "admin" || m.Roles[protocol.AIApp] != "" || m.Roles["build"] != ""
}

func ServeRead(
	w http.ResponseWriter,
	tenant, id string,
	now time.Time,
	writeOut func(http.ResponseWriter, int, any),
) {
	id = strings.TrimSpace(id)
	s := HubFor(tenant).GetOrCreate(id, now)
	writeOut(w, http.StatusOK, s.Snapshot())
}

func ServeInput(
	w http.ResponseWriter,
	r *http.Request,
	tenant, id string,
	m platform.Member,
	engine Engine,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	id = strings.TrimSpace(id)
	if id == "" {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Conversation ID is required"))
		return
	}
	var in ConversationInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
		replyErr(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Invalid conversation event payload"))
		return
	}
	if in.HumanMember == "" && !m.Agent {
		in.HumanMember = m.ID
	}
	s := HubFor(tenant).GetOrCreate(id, engine.now())
	snap := engine.HandleInput(r.Context(), m, s, in)
	writeOut(w, http.StatusOK, snap)
}

func ServeStream(
	w http.ResponseWriter,
	r *http.Request,
	tenant, id string,
	now time.Time,
) {
	id = strings.TrimSpace(id)
	s := HubFor(tenant).GetOrCreate(id, now)
	snap, ch, unsub := s.Subscribe()
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)

	initEvt := ConversationEvent{
		Type:           "session.snapshot",
		ConversationID: id,
		At:             now,
		Snapshot:       &snap,
	}
	if raw, err := json.Marshal(initEvt); err == nil {
		_, _ = fmt.Fprintf(w, "event: conversation\ndata: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}

	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		case evt := <-ch:
			raw, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: conversation\ndata: %s\n\n", raw); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}
