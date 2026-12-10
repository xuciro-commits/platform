package host

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	agentowner "platformserver/services/ai/delegation"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
	"platformserver/services/work"
)

func TestInvariantK70PushQuietHoursAndExternalBridgeIdempotency(t *testing.T) {
	id := "invariant-k70-contracts"
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Tenant: id, Roles: map[string]string{"platform": "admin", build.ID: build.Builder}}},
		{Subjects: []string{"peer"}, Member: platform.Member{ID: "peer", Tenant: id, Timezone: "UTC", Roles: map[string]string{}}},
	}
	live := newInvariantTenantWithApps(t, id, []platform.Service{work.New(id, actions.NewAuthority)}, seats...)
	peerMember, _ := live.Member("peer")
	profileSub := &pb.Submission{
		TenantId: id, PrincipalId: "peer", Authority: controlowner.PlatformApp,
		IdempotencyKey: "peer-quiet", Target: &pb.EntityRef{Type: "platform.profile", Id: "peer"},
		Schema:  &pb.SchemaRef{Name: "platform.profile.update", Version: 1},
		Payload: platform.Raw(map[string]any{"quietFrom": "22:00", "quietTo": "07:00", "statusText": "Deep work", "statusTone": "warning"}),
	}
	if _, err := live.Submit(peerMember, profileSub, invariantClock); err != nil {
		t.Fatalf("profile update: %v", err)
	}
	reach := live.IdentityProfile.Reach("peer")
	night := time.Date(2026, 12, 6, 23, 30, 0, 0, time.UTC)
	day := time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC)
	if !reach.InQuietHours(night) || reach.InQuietHours(day) {
		t.Fatalf("quiet hours mismatch: night=%v day=%v reach=%+v", reach.InQuietHours(night), reach.InQuietHours(day), reach)
	}

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-BRIDGE", map[string]any{
		"name": "bridge-room", "kind": "open",
	}, day); err != nil {
		t.Fatal(err)
	}
	extPayload := map[string]any{
		"externalSystem": "wecom", "externalEventId": "evt-9001", "channel": "CH-BRIDGE", "body": "Inbound vendor confirmation",
	}
	if err := submitWorkAs(t, live, "admin", protocol.SchemaMessageIngestExternal, protocol.WorkMessageType, "MSG-EXT-1", extPayload, day.Add(time.Second)); err != nil {
		t.Fatalf("first ingestExternal: %v", err)
	}
	if err := submitWorkAs(t, live, "admin", protocol.SchemaMessageIngestExternal, protocol.WorkMessageType, "MSG-EXT-2", extPayload, day.Add(2*time.Second)); err != nil {
		t.Fatalf("duplicate ingestExternal must succeed idempotently: %v", err)
	}
	h := NewHost(Tokens(map[string]string{"admin": "admin", "peer": "peer"}), live.Tenant)
	handler := h.Handler()
	res := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/messages/stream?channel=CH-BRIDGE", nil)
	var stream protocol.MessageStreamView
	_ = json.Unmarshal(res.Body.Bytes(), &stream)
	if len(stream.Messages) != 1 || stream.Messages[0].ID != "MSG-EXT-1" {
		t.Fatalf("expected exactly 1 deduplicated external message, got %+v", stream.Messages)
	}
}

func TestInvariantK71ChannelAgentDataEnvelopeD5RedactionHopsAndSingleQuestionLock(t *testing.T) {
	agentowner.UseTokenKey([]byte("k71-channel-agent-signing-key"))
	defer agentowner.UseTokenKey(nil)
	id := "invariant-k71-agent"
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Tenant: id, Roles: map[string]string{"platform": "admin", build.ID: build.Builder, protocol.AgentApp: protocol.AgentAdmin, "invariantproject": "manager"}}},
	}
	live := newInvariantTenantWithApps(t, id, []platform.Service{work.New(id, actions.NewAuthority), agentowner.New(id, actions.NewAuthority)}, seats...)
	h := NewHost(Tokens(map[string]string{"admin": "admin", "peer": "peer"}), live.Tenant)
	handler := h.Handler()

	live.accept(t, "build.object.create", build.ObjectType, "QUOTE-OBJ", map[string]any{
		"name": "quote", "title": "Quote", "plural": "Quotes", "display": "title",
		"ask": map[string]any{"edit": true},
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true},
			{"name": "costsecret", "title": "Cost Secret", "type": "text", "aiInput": false},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "QUOTE-OBJ", map[string]any{})
	live.accept(t, "invariantproject.quote.create", "invariantproject.quote", "Q-1", map[string]any{
		"title": "Enterprise Renewal", "costsecret": "INTERNAL-FLOOR-99",
	})

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-OPS", map[string]any{
		"name": "ops", "kind": "open",
	}, invariantClock); err != nil {
		t.Fatal(err)
	}
	adminMember, _ := live.Member("admin")
	ch := protocol.WorkChannel{Record: platform.Record{ID: "CH-OPS"}, Name: "ops", Kind: "open"}
	msgs := []protocol.WorkMessage{{
		Record: platform.Record{ID: "M-1"}, Channel: "CH-OPS", Seq: 1, By: "admin", At: invariantClock,
		Body: "@triagebot check quote", Refs: []string{"invariantproject.quote/Q-1"},
	}}
	ctxBlock := agentowner.FormatChannelAgentContext(hostView{t: live.Tenant}, adminMember, ch, msgs, invariantClock)
	if !strings.HasPrefix(ctxBlock, "资料:\n") || strings.Contains(ctxBlock, "INTERNAL-FLOOR-99") || !strings.Contains(ctxBlock, "Enterprise Renewal") {
		t.Fatalf("channel agent context violated data wrapper or leaked NoAI field: %s", ctxBlock)
	}

	aiMember := protocol.WithAICaller(adminMember, &protocol.AICaller{Kind: "assistant", Name: "assistant", Channel: "CH-OPS"})
	aiMember.AIContext = true
	heldSub := &pb.Submission{
		TenantId: id, PrincipalId: "admin", Authority: build.ID, IdempotencyKey: "ask-inline-q1",
		Target:  &pb.EntityRef{Type: "invariantproject.quote", Id: "Q-1"},
		Schema:  &pb.SchemaRef{Name: "invariantproject.quote.edit", Version: 1},
		Payload: platform.Raw(map[string]any{"title": "Enterprise Renewal Approved"}),
	}
	if _, refusal := live.Submit(aiMember, heldSub, invariantClock.Add(time.Second)); refusal != nil {
		t.Fatalf("expected ask-first hold to record question without error, got %+v", refusal)
	}
	streamRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/messages/stream?channel=CH-OPS", nil)
	var stream protocol.MessageStreamView
	_ = json.Unmarshal(streamRes.Body.Bytes(), &stream)
	qID := ""
	for _, m := range stream.Messages {
		if m.Kind == "question" && m.QuestionID != "" {
			qID = m.QuestionID
		}
	}
	if qID == "" {
		t.Fatalf("expected inline question message in CH-OPS stream: %s", streamRes.Body.String())
	}
	if err := submitWorkAs(t, live, "admin", protocol.WorkQuestionType+".answer", protocol.WorkQuestionType, qID, map[string]any{"choice": "approve"}, invariantClock.Add(2*time.Second)); err != nil {
		t.Fatalf("first question approval failed: %v", err)
	}
	if err := submitWorkAs(t, live, "admin", protocol.WorkQuestionType+".answer", protocol.WorkQuestionType, qID, map[string]any{"choice": "approve"}, invariantClock.Add(3*time.Second)); err == nil || err.Code != pb.ErrorCode_ERROR_CODE_CONFLICT {
		t.Fatalf("second question approval must fail with CONFLICT, got %+v", err)
	}
}

func TestInvariantK73UnifiedConversationRuntimeMessagesAndWebChatHandoff(t *testing.T) {
	id := "invariant-k73-webchat-im"
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Tenant: id, Roles: map[string]string{"platform": "admin", build.ID: build.Builder}}},
	}
	live := newInvariantTenantWithApps(t, id, []platform.Service{work.New(id, actions.NewAuthority)}, seats...)
	h := NewHost(Tokens(map[string]string{"admin": "admin"}), live.Tenant)
	handler := h.Handler()

	publicReq := func(method, path string, body any, token string) *httptest.ResponseRecorder {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("X-Webchat-Token", token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	startRes := publicReq(http.MethodPost, "/v1/webchat/sessions", map[string]any{
		"tenant":         id,
		"visitorName":    "林志远",
		"organization":   "苏州汇川",
		"contact":        "13800138001",
		"initialMessage": "你好，我想了解报价进度",
	}, "")
	if startRes.Code != http.StatusOK {
		t.Fatalf("expected 200 starting webchat session, got %d: %s", startRes.Code, startRes.Body.String())
	}
	var started struct {
		SessionID    string `json:"sessionId"`
		VisitorToken string `json:"visitorToken"`
		Controller   string `json:"controller"`
		Messages     []struct {
			Role    string `json:"role"`
			Speaker string `json:"speaker"`
			Body    string `json:"body"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(startRes.Body.Bytes(), &started)
	if !strings.HasPrefix(started.SessionID, "WEB-") || started.VisitorToken == "" || len(started.Messages) < 2 {
		t.Fatalf("unexpected started webchat session: %+v", started)
	}

	if unauth := publicReq(http.MethodGet, "/v1/webchat/sessions/"+started.SessionID, nil, "wc_forged"); unauth.Code != http.StatusNotFound {
		t.Fatalf("expected forged token to return 404, got %d", unauth.Code)
	}

	sbRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/messages/sidebar", nil)
	var sidebar protocol.MessagesSidebarView
	_ = json.Unmarshal(sbRes.Body.Bytes(), &sidebar)
	foundWebChannel := false
	for _, ch := range sidebar.Channels {
		if ch.ID == started.SessionID && ch.Group == "在线客服" {
			foundWebChannel = true
		}
	}
	if !foundWebChannel {
		t.Fatalf("expected webchat channel %s grouped under 在线客服 in sidebar: %+v", started.SessionID, sidebar.Channels)
	}

	stRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/messages/stream?channel="+started.SessionID, nil)
	var stream protocol.MessageStreamView
	_ = json.Unmarshal(stRes.Body.Bytes(), &stream)
	if stream.People["visitor:林志远"] != "林志远" {
		t.Fatalf("expected visitor display name resolved in stream people map: %+v", stream.People)
	}

	handoffRes := publicReq(http.MethodPost, "/v1/webchat/sessions/"+started.SessionID+"/messages", map[string]any{
		"requestHuman": true,
	}, started.VisitorToken)
	if handoffRes.Code != http.StatusOK {
		t.Fatalf("expected 200 requesting human specialist, got %d: %s", handoffRes.Code, handoffRes.Body.String())
	}
	_ = json.Unmarshal(handoffRes.Body.Bytes(), &started)
	if started.Controller != "handoff" {
		t.Fatalf("expected webchat view controller=handoff, got %+v", started)
	}
	convRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/conversations/"+started.SessionID, nil)
	var convSnap struct {
		Controller string `json:"controller"`
	}
	_ = json.Unmarshal(convRes.Body.Bytes(), &convSnap)
	if convSnap.Controller != "handoff" {
		t.Fatalf("expected conversation controller=handoff, got %+v", convSnap)
	}

	adminMember, _ := live.Member("admin")
	replySub := &pb.Submission{
		TenantId:       id,
		PrincipalId:    "admin",
		Authority:      protocol.WorkApp,
		IdempotencyKey: "k73-human-reply",
		Target:         &pb.EntityRef{Type: protocol.WorkMessageType, Id: "MSG-HUMAN-TAKEOVER"},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaMessagePost, Version: 1},
		Payload: platform.Raw(map[string]any{
			"channel": started.SessionID,
			"body":    "林总您好，我是人工客服专员，马上为您核实报价明细。",
		}),
	}
	if _, err := live.Submit(adminMember, replySub, invariantClock.Add(5*time.Second)); err != nil {
		t.Fatalf("human reply submit failed: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	afterRead := publicReq(http.MethodGet, "/v1/webchat/sessions/"+started.SessionID, nil, started.VisitorToken)
	_ = json.Unmarshal(afterRead.Body.Bytes(), &started)
	hasHumanReply := false
	for _, m := range started.Messages {
		if m.Role == "human" && strings.Contains(m.Body, "人工客服专员") {
			hasHumanReply = true
		}
	}
	afterConvRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/conversations/"+started.SessionID, nil)
	_ = json.Unmarshal(afterConvRes.Body.Bytes(), &convSnap)
	if started.Controller != "human" || convSnap.Controller != "human" || !hasHumanReply {
		t.Fatalf("expected human post in Messages to auto-takeover control and remain human, got webchat=%+v conv=%+v", started, convSnap)
	}

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-INTERNAL-IM", map[string]any{
		"name": "sales-desk", "kind": "open",
	}, invariantClock.Add(6*time.Second)); err != nil {
		t.Fatal(err)
	}
	askSub := &pb.Submission{
		TenantId:       id,
		PrincipalId:    "admin",
		Authority:      protocol.WorkApp,
		IdempotencyKey: "k73-im-mention-assistant",
		Target:         &pb.EntityRef{Type: protocol.WorkMessageType, Id: "MSG-IM-ASK-1"},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaMessagePost, Version: 1},
		Payload: platform.Raw(map[string]any{
			"channel":  "CH-INTERNAL-IM",
			"body":     "@assistant 帮我查一下报价单状态",
			"mentions": []string{"assistant"},
		}),
	}
	if _, err := live.Submit(adminMember, askSub, invariantClock.Add(7*time.Second)); err != nil {
		t.Fatalf("internal @assistant post failed: %v", err)
	}
	var imStream protocol.MessageStreamView
	for range 25 {
		imRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/messages/stream?channel=CH-INTERNAL-IM", nil)
		_ = json.Unmarshal(imRes.Body.Bytes(), &imStream)
		if len(imStream.Messages) >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(imStream.Messages) < 2 {
		t.Fatalf("expected Conversation Runtime to post assistant reply into CH-INTERNAL-IM, got %+v", imStream.Messages)
	}
}
