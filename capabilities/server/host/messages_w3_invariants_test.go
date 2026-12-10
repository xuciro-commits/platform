package host

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/ai/conversation"
	agentowner "platformserver/services/ai/delegation"
	"platformserver/services/ai/gateway"
	"platformserver/services/ai/sources"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
	"platformserver/services/work"
	"platformserver/services/work/activity"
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

func TestInvariantK74DurableWebChatRecoveryKnowledgeSearchAndCRMTimelineArchive(t *testing.T) {
	id := "invariant-k74-persist-knowledge-archive"
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Tenant: id, Roles: map[string]string{
			"platform":         "admin",
			build.ID:           build.Builder,
			sources.ID:         sources.Editor,
			"invariantproject": "manager",
		}}},
		{Subjects: []string{"agent1"}, Member: platform.Member{ID: "agent1", Tenant: id, Roles: map[string]string{
			"invariantproject": "manager",
		}}},
	}
	live := newInvariantTenantWithApps(t, id, []platform.Service{
		work.New(id, actions.NewAuthority),
		activity.New(id, actions.NewAuthority),
		sources.New(id, actions.NewAuthority),
	}, seats...)
	h := NewHost(Tokens(map[string]string{"admin": "admin", "agent1": "agent1"}), live.Tenant)
	handler := h.Handler()

	live.accept(t, "build.object.create", build.ObjectType, "CUST-OBJ", map[string]any{
		"name": "customer", "title": "Customer", "plural": "Customers", "display": "name",
		"fields": []map[string]any{
			{"name": "name", "title": "Name", "type": "text", "required": true, "search": true},
			{"name": "company", "title": "Company", "type": "text", "search": true},
			{"name": "phone", "title": "Phone", "type": "text", "search": true},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "CUST-OBJ", map[string]any{})
	live.accept(t, "invariantproject.customer.create", "invariantproject.customer", "CUST-01", map[string]any{
		"name":    "林志远",
		"company": "苏州汇川智能装备有限公司",
		"phone":   "13800138001",
	})

	adminMember, _ := live.Member("admin")
	agentMember, _ := live.Member("agent1")
	createDoc := func(docID, title, text string, apps []string) {
		sub := &pb.Submission{
			TenantId:       id,
			PrincipalId:    "admin",
			Authority:      sources.ID,
			IdempotencyKey: "k74-doc-" + docID,
			Target:         &pb.EntityRef{Type: sources.DocumentType, Id: docID},
			Schema:         &pb.SchemaRef{Name: sources.DocumentType + ".create", Version: 1},
			Payload: platform.Raw(map[string]any{
				"title": title,
				"text":  text,
				"apps":  apps,
			}),
		}
		if _, err := live.Submit(adminMember, sub, invariantClock.Add(time.Second)); err != nil {
			t.Fatalf("create knowledge doc %s: %v", docID, err)
		}
	}
	createDoc("DOC-SERVO-WARRANTY", "多轴伺服系统质保手册", "多轴伺服系统标准整机质保期为 36 个月，伺服电机编码器支持 48 小时备件先行替换。", []string{"invariantproject"})
	createDoc("DOC-HR-CONFIDENTIAL", "多轴伺服研发绩效薪酬保密规范", "内部高管薪酬系数与多轴伺服团队奖金方案。", []string{"hrsecret"})

	tools := gateway.Tools{Host: live.Tenant, Now: func() time.Time { return invariantClock.Add(2 * time.Second) }}
	kres := tools.Call(t.Context(), "https://erp.local", agentMember, "search_knowledge", map[string]any{
		"query": "多轴伺服 质保期",
		"limit": 6,
	})
	if isErr, _ := kres["isError"].(bool); isErr {
		t.Fatalf("expected search_knowledge to succeed, got %+v", kres)
	}
	structured, _ := kres["structuredContent"].(map[string]any)
	refs, _ := structured["refs"].([]string)
	if !slices.Contains(refs, "knowledge.document/DOC-SERVO-WARRANTY") {
		t.Fatalf("expected DOC-SERVO-WARRANTY in search_knowledge refs, got %+v", structured)
	}
	if slices.Contains(refs, "knowledge.document/DOC-HR-CONFIDENTIAL") {
		t.Fatalf("expected restricted app knowledge doc DOC-HR-CONFIDENTIAL to be excluded for agent1, got %+v", refs)
	}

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
		"organization":   "苏州汇川智能装备有限公司",
		"contact":        "13800138001",
		"initialMessage": "你好，请问多轴伺服系统标准质保期是多久？",
	}, "")
	if startRes.Code != http.StatusOK {
		t.Fatalf("expected 200 starting webchat, got %d: %s", startRes.Code, startRes.Body.String())
	}
	var wcSnap conversation.WebChatSessionView
	_ = json.Unmarshal(startRes.Body.Bytes(), &wcSnap)
	sid := wcSnap.SessionID
	tok := wcSnap.VisitorToken

	var convSnap conversation.ConversationView
	matchedCustomer := false
	for range 40 {
		cres := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/conversations/"+sid, nil)
		_ = json.Unmarshal(cres.Body.Bytes(), &convSnap)
		for _, tk := range convSnap.Tasks {
			if tk.Status == "done" && slices.Contains(tk.Refs, "invariantproject.customer/CUST-01") {
				matchedCustomer = true
			}
		}
		if matchedCustomer && len(wcSnap.Messages) >= 2 {
			break
		}
		wres := publicReq(http.MethodGet, "/v1/webchat/sessions/"+sid, nil, tok)
		_ = json.Unmarshal(wres.Body.Bytes(), &wcSnap)
		time.Sleep(20 * time.Millisecond)
	}
	if !matchedCustomer {
		t.Fatalf("expected zero-second hydration to match invariantproject.customer/CUST-01, got tasks=%+v", convSnap.Tasks)
	}

	conversation.EvictInMemoryCache(id)

	afterRestartWC := publicReq(http.MethodGet, "/v1/webchat/sessions/"+sid, nil, tok)
	if afterRestartWC.Code != http.StatusOK {
		t.Fatalf("expected 200 reading webchat session after cold restart, got %d: %s", afterRestartWC.Code, afterRestartWC.Body.String())
	}
	var recoveredWC conversation.WebChatSessionView
	_ = json.Unmarshal(afterRestartWC.Body.Bytes(), &recoveredWC)
	if recoveredWC.SessionID != sid || len(recoveredWC.Messages) < 2 {
		t.Fatalf("expected webchat messages recovered across restart, got %+v", recoveredWC)
	}

	afterRestartConv := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/conversations/"+sid, nil)
	var recoveredConv conversation.ConversationView
	_ = json.Unmarshal(afterRestartConv.Body.Bytes(), &recoveredConv)
	if !recoveredConv.Hydrated || len(recoveredConv.Tasks) == 0 {
		t.Fatalf("expected conversation runtime state recovered across restart, got %+v", recoveredConv)
	}

	closeRes := publicReq(http.MethodPost, "/v1/webchat/sessions/"+sid+"/close", map[string]any{}, tok)
	if closeRes.Code != http.StatusOK {
		t.Fatalf("expected 200 closing webchat session, got %d: %s", closeRes.Code, closeRes.Body.String())
	}
	var closedWC conversation.WebChatSessionView
	_ = json.Unmarshal(closeRes.Body.Bytes(), &closedWC)
	if !closedWC.Closed || strings.TrimSpace(closedWC.Summary) == "" {
		t.Fatalf("expected webchat closed=true with non-empty summary, got %+v", closedWC)
	}

	postAfterClose := publicReq(http.MethodPost, "/v1/webchat/sessions/"+sid+"/messages", map[string]any{"body": "还能发消息吗"}, tok)
	if postAfterClose.Code != http.StatusConflict {
		t.Fatalf("expected 409 posting to closed webchat session, got %d", postAfterClose.Code)
	}

	cmtRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/records/invariantproject.customer/CUST-01/sections/comments", nil)
	if cmtRes.Code != http.StatusOK {
		t.Fatalf("expected 200 reading customer comments section, got %d: %s", cmtRes.Code, cmtRes.Body.String())
	}
	var section struct {
		Comments []struct {
			Text string `json:"text"`
		} `json:"comments"`
	}
	_ = json.Unmarshal(cmtRes.Body.Bytes(), &section)
	foundSummaryComment := false
	for _, c := range section.Comments {
		if strings.Contains(c.Text, "### AI 会话纪要") && strings.Contains(c.Text, "### 会话对话记录") {
			foundSummaryComment = true
		}
	}
	if !foundSummaryComment {
		t.Fatalf("expected archived L3 conversation summary comment on CRM customer timeline, got %+v", section.Comments)
	}
}

func TestInvariantK75ExternalIMBridgesWeComFeishuDingTalkUnifiedRuntimeAndArchive(t *testing.T) {
	actions.SetAllowPrivateOutbound(true)
	defer actions.SetAllowPrivateOutbound(false)

	id := "invariant-k75-external-im-bridges"
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Tenant: id, Roles: map[string]string{
			"platform":         "admin",
			build.ID:           build.Builder,
			sources.ID:         sources.Editor,
			"invariantproject": "manager",
		}}},
		{Subjects: []string{"peer"}, Member: platform.Member{ID: "peer", Tenant: id, Roles: map[string]string{
			"invariantproject": "manager",
		}}},
	}
	live := newInvariantTenantWithApps(t, id, []platform.Service{
		work.New(id, actions.NewAuthority),
		activity.New(id, actions.NewAuthority),
		sources.New(id, actions.NewAuthority),
	}, seats...)
	h := NewHost(Tokens(map[string]string{"admin": "admin", "peer": "peer"}), live.Tenant)
	handler := h.Handler()

	live.accept(t, "build.object.create", build.ObjectType, "CUST-K75", map[string]any{
		"name": "customer", "title": "Customer", "plural": "Customers", "display": "name",
		"fields": []map[string]any{
			{"name": "name", "title": "Name", "type": "text", "required": true, "search": true},
			{"name": "company", "title": "Company", "type": "text", "search": true},
			{"name": "phone", "title": "Phone", "type": "text", "search": true},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "CUST-K75", map[string]any{})
	live.accept(t, "invariantproject.customer.create", "invariantproject.customer", "CUST-EXT-01", map[string]any{
		"name":    "林志远",
		"company": "苏州汇川智能装备有限公司",
		"phone":   "13800138001",
	})

	if denied := msgHTTP(t, handler, id, "peer", http.MethodGet, "/v1/ai/im-bridges", nil); denied.Code != http.StatusForbidden {
		t.Fatalf("expected non-admin peer denied from reading bridge tokens with 403, got %d", denied.Code)
	}

	ovRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/im-bridges", nil)
	if ovRes.Code != http.StatusOK {
		t.Fatalf("expected 200 reading im-bridges overview, got %d: %s", ovRes.Code, ovRes.Body.String())
	}
	var overview conversation.ExternalBridgeOverview
	_ = json.Unmarshal(ovRes.Body.Bytes(), &overview)
	tokensByProvider := map[string]string{}
	for _, b := range overview.Bridges {
		tokensByProvider[b.Provider] = b.VerifyToken
	}
	for _, p := range []string{"wecom", "feishu", "dingtalk", "webhook"} {
		if !strings.HasPrefix(tokensByProvider[p], "eb_") {
			t.Fatalf("expected auto-generated eb_* token for %s, got %+v", p, overview.Bridges)
		}
	}

	var outboundPayloads []map[string]any
	outboundSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		outboundPayloads = append(outboundPayloads, body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"errcode":0}`))
	}))
	defer outboundSrv.Close()

	updRes := msgHTTP(t, handler, id, "admin", http.MethodPost, "/v1/ai/im-bridges/wecom", map[string]any{
		"outboundUrl": outboundSrv.URL,
	})
	if updRes.Code != http.StatusOK {
		t.Fatalf("expected 200 updating wecom outboundUrl, got %d: %s", updRes.Code, updRes.Body.String())
	}

	rawWebhook := func(method, target string, raw []byte, ctype, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewReader(raw))
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		if token != "" {
			req.Header.Set("X-Bridge-Token", token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if bad := rawWebhook(http.MethodGet, "/v1/im/webhooks/wecom?tenant="+id+"&echostr=wx_echo_ok&token=eb_forged", nil, "", ""); bad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on forged wecom token, got %d", bad.Code)
	}
	wxVerify := rawWebhook(http.MethodGet, "/v1/im/webhooks/wecom?tenant="+id+"&echostr=wx_echo_ok&token="+tokensByProvider["wecom"], nil, "", "")
	if wxVerify.Code != http.StatusOK || wxVerify.Body.String() != "wx_echo_ok" {
		t.Fatalf("expected wecom echostr handshake 200 'wx_echo_ok', got %d %q", wxVerify.Code, wxVerify.Body.String())
	}

	fsChalBody, _ := json.Marshal(map[string]any{
		"type":      "url_verification",
		"token":     tokensByProvider["feishu"],
		"challenge": "feishu_challenge_ok",
	})
	fsVerify := rawWebhook(http.MethodPost, "/v1/im/webhooks/feishu?tenant="+id, fsChalBody, "application/json", "")
	if fsVerify.Code != http.StatusOK || !strings.Contains(fsVerify.Body.String(), "feishu_challenge_ok") {
		t.Fatalf("expected feishu url_verification 200 challenge response, got %d %s", fsVerify.Code, fsVerify.Body.String())
	}

	wxXML := []byte(`<xml><FromUserName><![CDATA[wx_lin_01]]></FromUserName><SenderName><![CDATA[林志远]]></SenderName><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[你好，我想确认下多轴伺服系统的报价与质保期]]></Content><MsgId>wx-evt-1001</MsgId><ChatId>wx_room_suzhou</ChatId></xml>`)
	wxRes1 := rawWebhook(http.MethodPost, "/v1/im/webhooks/wecom?tenant="+id, wxXML, "application/xml", tokensByProvider["wecom"])
	if wxRes1.Code != http.StatusOK {
		t.Fatalf("expected 200 on wecom XML inbound message, got %d: %s", wxRes1.Code, wxRes1.Body.String())
	}
	var wxAns1 conversation.ExternalBridgeWebhookAnswer
	_ = json.Unmarshal(wxRes1.Body.Bytes(), &wxAns1)
	if !strings.HasPrefix(wxAns1.ChannelID, "EXT-WECOM-") || wxAns1.Deduplicated {
		t.Fatalf("unexpected first wecom webhook answer: %+v", wxAns1)
	}

	wxResDup := rawWebhook(http.MethodPost, "/v1/im/webhooks/wecom?tenant="+id, wxXML, "application/xml", tokensByProvider["wecom"])
	var wxAnsDup conversation.ExternalBridgeWebhookAnswer
	_ = json.Unmarshal(wxResDup.Body.Bytes(), &wxAnsDup)
	if !wxAnsDup.Deduplicated {
		t.Fatalf("expected duplicate wecom MsgId replay to report deduplicated=true, got %+v", wxAnsDup)
	}

	dtPayload, _ := json.Marshal(map[string]any{
		"msgId":             "dt-evt-2001",
		"conversationId":    "dt_room_suzhou",
		"conversationTitle": "苏州汇川采购对接群",
		"senderId":          "dt_lin",
		"senderNick":        "林志远",
		"sessionWebhook":    outboundSrv.URL,
		"text":              map[string]any{"content": "请转人工专员核对交期"},
	})
	dtRes := rawWebhook(http.MethodPost, "/v1/im/webhooks/dingtalk?tenant="+id, dtPayload, "application/json", tokensByProvider["dingtalk"])
	if dtRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on dingtalk inbound webhook, got %d: %s", dtRes.Code, dtRes.Body.String())
	}
	var dtAns conversation.ExternalBridgeWebhookAnswer
	_ = json.Unmarshal(dtRes.Body.Bytes(), &dtAns)
	if !strings.HasPrefix(dtAns.ChannelID, "EXT-DINGTALK-") {
		t.Fatalf("unexpected dingtalk channel ID: %+v", dtAns)
	}

	var wxConv conversation.ConversationView
	matchedCRM := false
	for range 40 {
		cres := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/conversations/"+wxAns1.ChannelID, nil)
		_ = json.Unmarshal(cres.Body.Bytes(), &wxConv)
		for _, tk := range wxConv.Tasks {
			if tk.Status == "done" && slices.Contains(tk.Refs, "invariantproject.customer/CUST-EXT-01") {
				matchedCRM = true
			}
		}
		if matchedCRM {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !matchedCRM {
		t.Fatalf("expected WeCom zero-second hydration to match invariantproject.customer/CUST-EXT-01, got %+v", wxConv.Tasks)
	}

	sbRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/messages/sidebar", nil)
	var sidebar protocol.MessagesSidebarView
	_ = json.Unmarshal(sbRes.Body.Bytes(), &sidebar)
	foundWeComGroup, foundDingTalkGroup := false, false
	for _, ch := range sidebar.Channels {
		if ch.ID == wxAns1.ChannelID && ch.Group == "企业微信" {
			foundWeComGroup = true
		}
		if ch.ID == dtAns.ChannelID && ch.Group == "钉钉" {
			foundDingTalkGroup = true
		}
	}
	if !foundWeComGroup || !foundDingTalkGroup {
		t.Fatalf("expected WeCom and DingTalk channels grouped in sidebar, got %+v", sidebar.Channels)
	}

	adminMember, _ := live.Member("admin")
	prevOutboundCount := len(outboundPayloads)
	humanReplySub := &pb.Submission{
		TenantId:       id,
		PrincipalId:    "admin",
		Authority:      protocol.WorkApp,
		IdempotencyKey: "k75-human-dingtalk-reply",
		Target:         &pb.EntityRef{Type: protocol.WorkMessageType, Id: "MSG-K75-HUMAN-DT"},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaMessagePost, Version: 1},
		Payload: platform.Raw(map[string]any{
			"channel": dtAns.ChannelID,
			"body":    "林总您好，已为您锁定本周五华东专车发货。",
		}),
	}
	if _, err := live.Submit(adminMember, humanReplySub, invariantClock.Add(5*time.Second)); err != nil {
		t.Fatalf("human reply to DingTalk channel failed: %v", err)
	}
	if len(outboundPayloads) <= prevOutboundCount {
		t.Fatalf("expected specialist reply in Messages to push outbound webhook to DingTalk sessionWebhook")
	}

	conversation.EvictInMemoryCache(id)

	ovAfter := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/im-bridges", nil)
	var overviewAfter conversation.ExternalBridgeOverview
	_ = json.Unmarshal(ovAfter.Body.Bytes(), &overviewAfter)
	if len(overviewAfter.Rooms) < 2 || len(overviewAfter.Deliveries) == 0 {
		t.Fatalf("expected external IM bridge rooms and deliveries recovered across cold restart: %+v", overviewAfter)
	}

	closeSimRes := msgHTTP(t, handler, id, "admin", http.MethodPost, "/v1/ai/im-bridges/wecom/simulate", map[string]any{
		"externalRoomId": "wx_room_suzhou",
		"senderName":     "林志远",
		"body":           "#结束会话",
	})
	if closeSimRes.Code != http.StatusOK {
		t.Fatalf("expected 200 closing wecom session, got %d: %s", closeSimRes.Code, closeSimRes.Body.String())
	}
	var closeAns conversation.ExternalBridgeWebhookAnswer
	_ = json.Unmarshal(closeSimRes.Body.Bytes(), &closeAns)
	if !closeAns.Closed || strings.TrimSpace(closeAns.Summary) == "" {
		t.Fatalf("expected WeCom session closed with L3/fallback summary, got %+v", closeAns)
	}

	cmtRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/records/invariantproject.customer/CUST-EXT-01/sections/comments", nil)
	var section struct {
		Comments []struct {
			Text string `json:"text"`
		} `json:"comments"`
	}
	_ = json.Unmarshal(cmtRes.Body.Bytes(), &section)
	foundTimelineArchive := false
	for _, c := range section.Comments {
		if strings.Contains(c.Text, "### AI 会话纪要") && strings.Contains(c.Text, "### 会话对话记录") {
			foundTimelineArchive = true
		}
	}
	if !foundTimelineArchive {
		t.Fatalf("expected WeCom session summary archived onto CRM customer timeline, got %+v", section.Comments)
	}

	reopenSimRes := msgHTTP(t, handler, id, "admin", http.MethodPost, "/v1/ai/im-bridges/wecom/simulate", map[string]any{
		"externalRoomId": "wx_room_suzhou",
		"senderName":     "林志远",
		"body":           "补充问一下备件先行替换需要提供什么序列号？",
	})
	var reopenAns conversation.ExternalBridgeWebhookAnswer
	_ = json.Unmarshal(reopenSimRes.Body.Bytes(), &reopenAns)
	if reopenAns.Closed || reopenAns.ChannelID != wxAns1.ChannelID {
		t.Fatalf("expected subsequent customer message on same WeCom room to reopen session seamlessly, got %+v", reopenAns)
	}
}

func TestInvariantK76OmnichannelConversationOperationsMetricsAndRBACScope(t *testing.T) {
	id := "invariant-k76-omnichannel-operations"
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Tenant: id, Roles: map[string]string{
			"platform":         "admin",
			build.ID:           build.Builder,
			sources.ID:         sources.Editor,
			"invariantproject": "manager",
		}}},
		{Subjects: []string{"member1"}, Member: platform.Member{ID: "member1", Tenant: id, Roles: map[string]string{}}},
		{Subjects: []string{"bot1"}, Member: platform.Member{ID: "bot1", Tenant: id, Agent: true, Roles: map[string]string{}}},
	}
	live := newInvariantTenantWithApps(t, id, []platform.Service{
		work.New(id, actions.NewAuthority),
		activity.New(id, actions.NewAuthority),
		sources.New(id, actions.NewAuthority),
	}, seats...)
	h := NewHost(Tokens(map[string]string{"admin": "admin", "member1": "member1", "bot1": "bot1"}), live.Tenant)
	handler := h.Handler()

	live.accept(t, "build.object.create", build.ObjectType, "CUST-K76", map[string]any{
		"name": "customer", "title": "Customer", "plural": "Customers", "display": "name",
		"fields": []map[string]any{
			{"name": "name", "title": "Name", "type": "text", "required": true, "search": true},
			{"name": "company", "title": "Company", "type": "text", "search": true},
			{"name": "phone", "title": "Phone", "type": "text", "search": true},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "CUST-K76", map[string]any{})
	live.accept(t, "invariantproject.customer.create", "invariantproject.customer", "CUST-OPS-01", map[string]any{
		"name":    "林志远",
		"company": "苏州汇川智能装备有限公司",
		"phone":   "13800138001",
	})

	if deniedBot := msgHTTP(t, handler, id, "bot1", http.MethodGet, "/v1/ai/conversation-operations?window=7d", nil); deniedBot.Code != http.StatusForbidden {
		t.Fatalf("expected programmatic agent caller rejected from /v1/ai/conversation-operations with 403, got %d", deniedBot.Code)
	}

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

	wcStart := publicReq(http.MethodPost, "/v1/webchat/sessions", map[string]any{
		"tenant":         id,
		"visitorName":    "林志远",
		"organization":   "苏州汇川智能装备有限公司",
		"contact":        "13800138001",
		"initialMessage": "你好，查询多轴伺服标准质保周期",
	}, "")
	if wcStart.Code != http.StatusOK {
		t.Fatalf("expected 200 starting webchat, got %d: %s", wcStart.Code, wcStart.Body.String())
	}
	var wcView conversation.WebChatSessionView
	_ = json.Unmarshal(wcStart.Body.Bytes(), &wcView)

	for range 30 {
		cres := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/conversations/"+wcView.SessionID, nil)
		var snap conversation.ConversationView
		_ = json.Unmarshal(cres.Body.Bytes(), &snap)
		hasCust := slices.Contains(snap.SummaryRefs, "invariantproject.customer/CUST-OPS-01")
		for _, tk := range snap.Tasks {
			if slices.Contains(tk.Refs, "invariantproject.customer/CUST-OPS-01") {
				hasCust = true
			}
		}
		if hasCust {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	wcClose := publicReq(http.MethodPost, "/v1/webchat/sessions/"+wcView.SessionID+"/close", map[string]any{}, wcView.VisitorToken)
	if wcClose.Code != http.StatusOK {
		t.Fatalf("expected 200 closing webchat, got %d: %s", wcClose.Code, wcClose.Body.String())
	}

	wxSim := msgHTTP(t, handler, id, "admin", http.MethodPost, "/v1/ai/im-bridges/wecom/simulate", map[string]any{
		"externalRoomId": "wx_ops_room_01",
		"senderName":     "林志远",
		"body":           "请转人工专员复核年度框架协议",
	})
	if wxSim.Code != http.StatusOK {
		t.Fatalf("expected 200 simulating wecom inbound, got %d: %s", wxSim.Code, wxSim.Body.String())
	}
	var wxAns conversation.ExternalBridgeWebhookAnswer
	_ = json.Unmarshal(wxSim.Body.Bytes(), &wxAns)
	_ = msgHTTP(t, handler, id, "admin", http.MethodPost, "/v1/ai/conversations/"+wxAns.ChannelID+"/events", map[string]any{
		"type":             "control.transfer",
		"targetController": "handoff",
		"handoffBrief":     "企业微信大客户年度框架协议人工复核",
	})

	_ = msgHTTP(t, handler, id, "admin", http.MethodPost, "/v1/ai/conversations/call-k76-voice-1/events", map[string]any{
		"type":         "session.hydrate",
		"channelKind":  "voice",
		"counterparty": "13800138001",
		"humanMember":  "admin",
	})
	_ = msgHTTP(t, handler, id, "admin", http.MethodPost, "/v1/ai/conversations/call-k76-voice-1/events", map[string]any{
		"type":             "control.transfer",
		"targetController": "ai",
	})
	for range 30 {
		cres := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/conversations/call-k76-voice-1", nil)
		var snap conversation.ConversationView
		_ = json.Unmarshal(cres.Body.Bytes(), &snap)
		doneHydrate := false
		for _, tk := range snap.Tasks {
			if tk.Kind == "hydrate" && tk.Status == "done" {
				doneHydrate = true
			}
		}
		if doneHydrate {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	_ = msgHTTP(t, handler, id, "admin", http.MethodPost, "/v1/ai/conversations/call-k76-voice-1/events", map[string]any{
		"type": "session.close",
	})

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-PRIVATE-EXEC", map[string]any{
		"name":         "exec-board",
		"kind":         "private",
		"participants": []string{"admin"},
	}, invariantClock.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	_ = msgHTTP(t, handler, id, "admin", http.MethodPost, "/v1/ai/conversations/CH-PRIVATE-EXEC/events", map[string]any{
		"type":        "utterance.final",
		"channelKind": "messages",
		"channelId":   "CH-PRIVATE-EXEC",
		"role":        "human",
		"speaker":     "admin",
		"text":        "内部高管闭门纪要核对",
	})

	conversation.EvictInMemoryCache(id)

	opsRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/conversation-operations?window=7d", nil)
	if opsRes.Code != http.StatusOK {
		t.Fatalf("expected 200 reading conversation-operations after cold restart, got %d: %s", opsRes.Code, opsRes.Body.String())
	}
	var adminView conversation.ConversationOperationsView
	_ = json.Unmarshal(opsRes.Body.Bytes(), &adminView)
	if adminView.TotalSessions != 4 || adminView.ClosedSessions != 2 || adminView.ActiveSessions != 2 || adminView.PendingHandoffCount != 1 {
		t.Fatalf("unexpected omnichannel aggregate counts after cold restart: %+v", adminView)
	}
	if adminView.AIResolvedCount != 2 || adminView.AIResolutionRate != 100.0 {
		t.Fatalf("expected both closed sessions AI-resolved (100%%), got count=%d rate=%v", adminView.AIResolvedCount, adminView.AIResolutionRate)
	}
	if adminView.HumanTakeoverCount != 1 || adminView.HumanTakeoverRate != 25.0 {
		t.Fatalf("expected 1/4 sessions in handoff/takeover (25%%), got count=%d rate=%v", adminView.HumanTakeoverCount, adminView.HumanTakeoverRate)
	}
	if len(adminView.Channels) != 7 {
		t.Fatalf("expected 7 canonical channels in matrix, got %d", len(adminView.Channels))
	}
	if len(adminView.AttentionQueue) == 0 || adminView.AttentionQueue[0].SessionID != wxAns.ChannelID || adminView.AttentionQueue[0].Controller != "handoff" {
		t.Fatalf("expected pending handoff WeCom session prioritized first in attentionQueue, got %+v", adminView.AttentionQueue)
	}
	adminSawCustomerRef := false
	for _, sum := range adminView.RecentSummaries {
		if slices.Contains(sum.SummaryRefs, "invariantproject.customer/CUST-OPS-01") {
			adminSawCustomerRef = true
		}
	}
	if !adminSawCustomerRef {
		t.Fatalf("expected admin recentSummaries to preserve CRM ref invariantproject.customer/CUST-OPS-01, got %+v", adminView.RecentSummaries)
	}

	voiceFilterRes := msgHTTP(t, handler, id, "admin", http.MethodGet, "/v1/ai/conversation-operations?window=7d&channel=voice", nil)
	var voiceOnly conversation.ConversationOperationsView
	_ = json.Unmarshal(voiceFilterRes.Body.Bytes(), &voiceOnly)
	if voiceOnly.ChannelFilter != "voice" || voiceOnly.TotalSessions != 1 || voiceOnly.ClosedSessions != 1 || len(voiceOnly.Channels) != 7 {
		t.Fatalf("unexpected voice-filtered operations view: %+v", voiceOnly)
	}

	memberRes := msgHTTP(t, handler, id, "member1", http.MethodGet, "/v1/ai/conversation-operations?window=7d", nil)
	if memberRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for regular workspace member reading scoped operations, got %d: %s", memberRes.Code, memberRes.Body.String())
	}
	var memberView conversation.ConversationOperationsView
	_ = json.Unmarshal(memberRes.Body.Bytes(), &memberView)
	for _, act := range memberView.AttentionQueue {
		if act.SessionID == "CH-PRIVATE-EXEC" || act.SessionID == "call-k76-voice-1" {
			t.Fatalf("expected private channel and admin-owned voice call excluded from member1 attentionQueue, got %+v", memberView.AttentionQueue)
		}
	}
	for _, sum := range memberView.RecentSummaries {
		if sum.SessionID == "call-k76-voice-1" {
			t.Fatalf("expected admin-owned voice call excluded from member1 recentSummaries, got %+v", memberView.RecentSummaries)
		}
		if slices.Contains(sum.SummaryRefs, "invariantproject.customer/CUST-OPS-01") {
			t.Fatalf("expected unauthorized invariantproject.customer ref redacted for member1, got %+v", sum.SummaryRefs)
		}
	}
}
