package host

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/ai/conversation"
	"platformserver/services/objects"
	build "platformserver/services/resources/authoring"
	filesowner "platformserver/services/resources/files"
	controlowner "platformserver/services/security/control"
	enterprisemodel "platformserver/services/security/organization"
	"platformserver/services/work"
)

func utf16BEHexSubstring(s string) string {
	codes := utf16.Encode([]rune(s))
	raw := make([]byte, len(codes)*2)
	for i, c := range codes {
		raw[i*2] = byte(c >> 8)
		raw[i*2+1] = byte(c)
	}
	return strings.ToUpper(hex.EncodeToString(raw))
}

func pdfContainsText(pdfBytes []byte, needle string) bool {
	if bytes.Contains(pdfBytes, []byte(needle)) {
		return true
	}
	hexUpper := utf16BEHexSubstring(needle)
	return bytes.Contains(bytes.ToUpper(pdfBytes), []byte(hexUpper))
}

func TestInvariantK77DocumentRenderManagedPDFRedactionArchiveAndChannelSend(t *testing.T) {
	tenantID := "invariant-k77-doc-render"
	t.Cleanup(func() { conversation.EvictInMemoryCache(tenantID) })

	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Tenant: tenantID, Roles: map[string]string{"platform": "admin", build.ID: build.Builder, "invariantproject": "manager"}}},
		{Subjects: []string{"fin-1"}, Member: platform.Member{ID: "fin-1", Tenant: tenantID, Roles: map[string]string{"invariantproject": "viewer"}}},
		{Subjects: []string{"sales-1"}, Member: platform.Member{ID: "sales-1", Tenant: tenantID, Roles: map[string]string{}}},
	}
	svc := []platform.Service{
		filesowner.New(tenantID, actions.NewAuthority),
		work.New(tenantID, actions.NewAuthority),
		enterprisemodel.New(tenantID, actions.NewAuthority, platform.OrgSeed{}),
	}
	live := newInvariantTenantWithApps(t, tenantID, svc, seats...)
	h := NewHost(Tokens(map[string]string{"admin": "admin", "fin-1": "fin-1", "sales-1": "sales-1"}), live.Tenant)
	handler := h.Handler()

	protoCall := func(who, fileID, key string, payload map[string]any, at time.Time) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/v1/protocols/document.render/1/render/"+fileID, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+who)
		req.Header.Set(TenantHeader, tenantID)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	bindProtocol := func(provider string, at time.Time) {
		t.Helper()
		adminMember, _ := live.Member("admin")
		sub := &pb.Submission{
			TenantId:       tenantID,
			PrincipalId:    "admin",
			Authority:      controlowner.PlatformApp,
			IdempotencyKey: "bind-doc-render:" + provider + ":" + at.Format(time.RFC3339Nano),
			Target:         &pb.EntityRef{Type: controlowner.ProtocolType, Id: protocol.DocumentRenderProtocol},
			Schema:         &pb.SchemaRef{Name: controlowner.SchemaProtocolBind, Version: 1},
			Payload:        platform.Raw(map[string]any{"provider": provider}),
		}
		if _, refusal := live.Submit(adminMember, sub, at); refusal != nil {
			t.Fatalf("bind %q failed: %v", provider, refusal)
		}
	}

	// 1. Verify document.render/1 is declared and bound to built-in "files" by default.
	protoRes := msgHTTP(t, handler, tenantID, "admin", http.MethodGet, "/v1/protocols", nil)
	if protoRes.Code != http.StatusOK {
		t.Fatalf("GET /v1/protocols failed: %d %s", protoRes.Code, protoRes.Body.String())
	}
	var listed []actions.ProtocolInfo
	if err := json.Unmarshal(protoRes.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	docIdx := slices.IndexFunc(listed, func(p actions.ProtocolInfo) bool { return p.ID == protocol.DocumentRenderProtocol })
	if docIdx < 0 || !listed[docIdx].Declared || listed[docIdx].Bound != "files" || !slices.Contains(listed[docIdx].Providers, "files") {
		t.Fatalf("expected document.render/1 declared and bound to files, got: %+v", listed)
	}

	// Publish parent quotation object with view.print + D5 field-level RBAC + inverse child lines.
	live.accept(t, "build.object.create", build.ObjectType, "QUOTELINE-OBJ", map[string]any{
		"name": "quoteline", "title": "报价明细", "plural": "报价明细清单", "display": "itemname",
		"fields": []map[string]any{
			{"name": "quote", "title": "所属报价单", "type": "reference", "ref": "invariantproject.quote", "inverse": "lines", "required": true},
			{"name": "itemname", "title": "物料规格", "type": "text", "required": true},
			{"name": "qty", "title": "数量", "type": "integer", "required": true},
			{"name": "unitcost", "title": "内部采购成本", "type": "text", "read": []string{"manager"}},
			{"name": "lineamount", "title": "含税金额", "type": "money"},
		},
		"access": []map[string]any{
			{"role": "viewer", "read": "all"},
			{"role": "manager", "read": "all", "create": true, "edit": true, "archive": true},
		},
	})
	live.accept(t, "build.object.create", build.ObjectType, "QUOTE-OBJ", map[string]any{
		"name": "quote", "title": "Quotation", "plural": "Quotations", "display": "title",
		"sets": []map[string]any{{
			"name": "lines", "object": "invariantproject.quoteline", "direction": "inverse", "from": "lines", "limit": 200,
			"order": []map[string]any{{"expr": map[string]any{"op": "", "kind": "text", "ref": "id"}}},
		}},
		"fields": []map[string]any{
			{"name": "title", "title": "标题", "type": "text", "required": true, "group": "基本信息"},
			{"name": "customer", "title": "客户名称", "type": "text", "group": "基本信息"},
			{"name": "secretmargin", "title": "内部底价毛利", "type": "text", "group": "财务机密", "read": []string{"manager"}},
			{"name": "hiddennote", "title": "非打印备注", "type": "text", "group": "内部"},
		},
		"states": []map[string]any{{"name": "approved", "title": "已核准"}},
		"view": map[string]any{
			"version": 1,
			"print": map[string]any{
				"title":  "多轴伺服系统商务报价单",
				"fields": []string{"title", "customer", "secretmargin"},
				"footer": "本单据由受管渲染引擎确定性签发，涂改无效。",
			},
		},
		"access": []map[string]any{
			{"role": "viewer", "read": "all"},
			{"role": "manager", "read": "all", "create": true, "edit": true, "archive": true},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "QUOTELINE-OBJ", map[string]any{})
	live.accept(t, "build.object.publish", build.ObjectType, "QUOTE-OBJ", map[string]any{})

	live.accept(t, "invariantproject.quote.create", "invariantproject.quote", "QT-2026-01", map[string]any{
		"title":        "北风工具多轴伺服升级项目",
		"customer":     "北风精密工具有限公司",
		"secretmargin": "SECRET-MARGIN-42PCT",
		"hiddennote":   "NEVER-IN-VIEW-PRINT",
	})
	for i := 1; i <= 42; i++ {
		live.accept(t, "invariantproject.quoteline.create", "invariantproject.quoteline", fmt.Sprintf("QL-%02d", i), map[string]any{
			"quote":      "QT-2026-01",
			"itemname":   fmt.Sprintf("高精密伺服驱动模组 XH-%02d", i),
			"qty":        2,
			"unitcost":   "SECRET-COST-550",
			"lineamount": map[string]any{"currency": "CNY", "amount": 100000},
		})
	}

	// 2. Unbind document.render/1 -> verify graceful degradation on both protocol route and direct submission.
	clock := invariantClock.Add(time.Minute)
	bindProtocol("", clock)
	unboundRes := protoCall("admin", "PDF-UNBOUND", "k77-unbound", map[string]any{
		"target": "invariantproject.quote/QT-2026-01",
	}, clock.Add(time.Second))
	if unboundRes.Code != http.StatusNotFound || !strings.Contains(unboundRes.Body.String(), "no bound implementation") {
		t.Fatalf("expected unbound document.render/1 call to degrade cleanly with 404 reason, got %d: %s", unboundRes.Code, unboundRes.Body.String())
	}
	adminMember, _ := live.Member("admin")
	directUnbound := &pb.Submission{
		TenantId:       tenantID,
		PrincipalId:    "admin",
		Authority:      platform.FileApp,
		IdempotencyKey: "k77-direct-unbound",
		Target:         &pb.EntityRef{Type: platform.FileType, Id: "PDF-UNBOUND-DIRECT"},
		Schema:         &pb.SchemaRef{Name: protocol.SchemaFileRender, Version: 1},
		Payload:        platform.Raw(map[string]any{"target": "invariantproject.quote/QT-2026-01"}),
	}
	if _, refusal := live.Submit(adminMember, directUnbound, clock.Add(2*time.Second)); refusal == nil || !strings.Contains(refusal.Message, "no bound implementation") {
		t.Fatalf("direct files.file.render submission must also refuse when document.render/1 is unbound: %+v", refusal)
	}

	// Re-bind document.render/1 -> built-in "files".
	bindProtocol("files", clock.Add(3*time.Second))

	// 3. Unauthorized caller (sales-1) without object verb access must be refused at D5 verb layer (403).
	outsiderRes := protoCall("sales-1", "PDF-OUTSIDER", "k77-outsider", map[string]any{
		"target": "invariantproject.quote/QT-2026-01",
	}, clock.Add(4*time.Second))
	if outsiderRes.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized caller rendering record PDF, got %d: %s", outsiderRes.Code, outsiderRes.Body.String())
	}

	// 4. Manager renders full PDF; Viewer renders redacted PDF -> distinct SHA-256 hashes, multi-page table, zero secret leakage!
	mgrRes := protoCall("admin", "PDF-MGR-01", "k77-mgr-01", map[string]any{
		"target": "invariantproject.quote/QT-2026-01",
	}, clock.Add(5*time.Second))
	if mgrRes.Code != http.StatusOK {
		t.Fatalf("manager PDF render failed: %d %s", mgrRes.Code, mgrRes.Body.String())
	}
	viewerRes := protoCall("fin-1", "PDF-VIEW-01", "k77-view-01", map[string]any{
		"target": "invariantproject.quote/QT-2026-01",
	}, clock.Add(6*time.Second))
	if viewerRes.Code != http.StatusOK {
		t.Fatalf("viewer PDF render failed: %d %s", viewerRes.Code, viewerRes.Body.String())
	}

	downloadPDF := func(who, fileID string) []byte {
		t.Helper()
		dl := msgHTTP(t, handler, tenantID, who, http.MethodGet, "/v1/files/"+fileID, nil)
		if dl.Code != http.StatusOK {
			t.Fatalf("GET /v1/files/%s as %s failed: %d %s", fileID, who, dl.Code, dl.Body.String())
		}
		if ct := dl.Header().Get("Content-Type"); ct != "application/pdf" {
			t.Fatalf("expected Content-Type application/pdf, got %q", ct)
		}
		if dl.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(dl.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("expected nosniff + sandbox CSP headers on PDF download: %+v", dl.Header())
		}
		raw := dl.Body.Bytes()
		if !bytes.HasPrefix(raw, []byte("%PDF-1.4")) {
			t.Fatalf("expected valid %%PDF-1.4 header, got prefix %q", raw[:min(16, len(raw))])
		}
		return raw
	}

	mgrPDF := downloadPDF("admin", "PDF-MGR-01")
	viewerPDF := downloadPDF("fin-1", "PDF-VIEW-01")
	if bytes.Equal(mgrPDF, viewerPDF) {
		t.Fatal("manager and restricted viewer must produce distinct PDFs when restricted fields are redacted")
	}
	if !bytes.Contains(mgrPDF, []byte("/Count 2")) && !bytes.Contains(mgrPDF, []byte("/Count 3")) {
		t.Fatalf("expected 42 child rows to paginate across >= 2 A4 pages")
	}
	for _, mustHave := range []string{"多轴伺服系统商务报价单", "北风工具多轴伺服升级项目", "SECRET-MARGIN-42PCT", "SECRET-COST-550", "CNY 42,000.00", "QT-2026-01"} {
		if !pdfContainsText(mgrPDF, mustHave) {
			t.Fatalf("manager PDF missing expected content %q", mustHave)
		}
	}
	if pdfContainsText(mgrPDF, "NEVER-IN-VIEW-PRINT") {
		t.Fatal("PDF leaked field excluded by view.print.fields")
	}
	for _, mustHave := range []string{"多轴伺服系统商务报价单", "北风工具多轴伺服升级项目", "CNY 42,000.00", "QT-2026-01"} {
		if !pdfContainsText(viewerPDF, mustHave) {
			t.Fatalf("viewer PDF missing visible content %q", mustHave)
		}
	}
	for _, forbidden := range []string{"SECRET-MARGIN-42PCT", "内部底价毛利", "SECRET-COST-550", "内部采购成本", "NEVER-IN-VIEW-PRINT"} {
		if pdfContainsText(viewerPDF, forbidden) {
			t.Fatalf("restricted viewer PDF leaked forbidden label or value %q!", forbidden)
		}
	}
	headerHex := utf16BEHexSubstring("物料规格")
	if count := bytes.Count(bytes.ToUpper(viewerPDF), []byte(headerHex)); count < 2 {
		t.Fatalf("expected multi-page child table header '物料规格' to repeat across page breaks, got count=%d", count)
	}

	// Verify both archived PDFs appear on the record's Files section!
	filesSec := msgHTTP(t, handler, tenantID, "fin-1", http.MethodGet, "/v1/records/invariantproject.quote/QT-2026-01/sections/files", nil)
	if filesSec.Code != http.StatusOK {
		t.Fatalf("read record files section failed: %d %s", filesSec.Code, filesSec.Body.String())
	}
	var secView objects.RecordSectionView
	if err := json.Unmarshal(filesSec.Body.Bytes(), &secView); err != nil {
		t.Fatal(err)
	}
	if len(secView.Files) != 2 {
		t.Fatalf("expected 2 archived PDF files on QT-2026-01, got %d", len(secView.Files))
	}

	// 5. Omnichannel One-Click Direct Send: Internal Channel + Public WebChat + External Enterprise IM (WeCom)!
	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-QUOTES", map[string]any{
		"name": "quote-review", "kind": "open",
	}, clock.Add(7*time.Second)); err != nil {
		t.Fatal(err)
	}
	chSendRes := protoCall("fin-1", "PDF-SEND-IM", "k77-send-im", map[string]any{
		"target":  "invariantproject.quote/QT-2026-01",
		"channel": "CH-QUOTES",
		"body":    "请查收脱敏正式报价单 PDF",
	}, clock.Add(8*time.Second))
	if chSendRes.Code != http.StatusOK {
		t.Fatalf("render and send to internal channel failed: %d %s", chSendRes.Code, chSendRes.Body.String())
	}
	imStreamRes := msgHTTP(t, handler, tenantID, "fin-1", http.MethodGet, "/v1/messages/stream?channel=CH-QUOTES", nil)
	var imStream protocol.MessageStreamView
	_ = json.Unmarshal(imStreamRes.Body.Bytes(), &imStream)
	if len(imStream.Messages) == 0 || len(imStream.Messages[len(imStream.Messages)-1].Attachments) != 1 || imStream.Messages[len(imStream.Messages)-1].Attachments[0].Mime != "application/pdf" {
		t.Fatalf("expected rendered PDF attachment in internal channel stream, got %+v", imStream.Messages)
	}

	// Public WebChat session direct send & visitor token-scoped download
	wcBody, _ := json.Marshal(map[string]any{"tenant": tenantID, "visitorName": "林志远", "organization": "北风精密工具"})
	wcReq := httptest.NewRequest(http.MethodPost, "/v1/webchat/sessions", bytes.NewReader(wcBody))
	wcReq.Header.Set("Content-Type", "application/json")
	wcRec := httptest.NewRecorder()
	handler.ServeHTTP(wcRec, wcReq)
	if wcRec.Code != http.StatusOK {
		t.Fatalf("start webchat failed: %d %s", wcRec.Code, wcRec.Body.String())
	}
	var wcStarted conversation.WebChatSessionView
	_ = json.Unmarshal(wcRec.Body.Bytes(), &wcStarted)

	wcSendRes := protoCall("fin-1", "PDF-SEND-WC", "k77-send-wc", map[string]any{
		"target":  "invariantproject.quote/QT-2026-01",
		"channel": wcStarted.SessionID,
		"body":    "林总您好，正式报价单已生成请查收",
	}, clock.Add(9*time.Second))
	if wcSendRes.Code != http.StatusOK {
		t.Fatalf("render and send to webchat session failed: %d %s", wcSendRes.Code, wcSendRes.Body.String())
	}

	wcReadReq := httptest.NewRequest(http.MethodGet, "/v1/webchat/sessions/"+wcStarted.SessionID+"?tenant="+tenantID, nil)
	wcReadReq.Header.Set("X-Webchat-Token", wcStarted.VisitorToken)
	wcReadRec := httptest.NewRecorder()
	handler.ServeHTTP(wcReadRec, wcReadReq)
	var wcAfter conversation.WebChatSessionView
	_ = json.Unmarshal(wcReadRec.Body.Bytes(), &wcAfter)
	lastWCMsg := wcAfter.Messages[len(wcAfter.Messages)-1]
	if len(lastWCMsg.Attachments) != 1 || lastWCMsg.Attachments[0].Mime != "application/pdf" {
		t.Fatalf("expected PDF attachment synced to visitor webchat transcript, got %+v", wcAfter.Messages)
	}
	wcAttHash := lastWCMsg.Attachments[0].Hash

	wcDlReq := httptest.NewRequest(http.MethodGet, "/v1/webchat/sessions/"+wcStarted.SessionID+"/attachments/"+wcAttHash+"?tenant="+tenantID, nil)
	wcDlReq.Header.Set("X-Webchat-Token", wcStarted.VisitorToken)
	wcDlRec := httptest.NewRecorder()
	handler.ServeHTTP(wcDlRec, wcDlReq)
	if wcDlRec.Code != http.StatusOK || !bytes.HasPrefix(wcDlRec.Body.Bytes(), []byte("%PDF-1.4")) || pdfContainsText(wcDlRec.Body.Bytes(), "SECRET-MARGIN-42PCT") {
		t.Fatalf("expected visitor authorized redacted PDF download, got status=%d len=%d", wcDlRec.Code, wcDlRec.Body.Len())
	}

	forgedDlReq := httptest.NewRequest(http.MethodGet, "/v1/webchat/sessions/"+wcStarted.SessionID+"/attachments/"+wcAttHash+"?tenant="+tenantID, nil)
	forgedDlReq.Header.Set("X-Webchat-Token", "wc_forged")
	forgedDlRec := httptest.NewRecorder()
	handler.ServeHTTP(forgedDlRec, forgedDlReq)
	if forgedDlRec.Code != http.StatusNotFound {
		t.Fatalf("forged webchat token must not download attachment, got %d", forgedDlRec.Code)
	}

	// External Enterprise IM (WeCom) direct send
	simRes := msgHTTP(t, handler, tenantID, "admin", http.MethodPost, "/v1/ai/im-bridges/wecom/simulate", map[string]any{
		"externalRoomId": "wx-room-bf-01",
		"senderName":     "林志远",
		"body":           "请发一下正式 PDF 报价单",
	})
	if simRes.Code != http.StatusOK {
		t.Fatalf("simulate wecom inbound failed: %d %s", simRes.Code, simRes.Body.String())
	}
	var simAns conversation.ExternalBridgeWebhookAnswer
	_ = json.Unmarshal(simRes.Body.Bytes(), &simAns)

	extSendRes := protoCall("fin-1", "PDF-SEND-WECOM", "k77-send-wecom", map[string]any{
		"target":  "invariantproject.quote/QT-2026-01",
		"channel": simAns.ChannelID,
		"body":    "企微直发正式脱敏报价单",
	}, clock.Add(10*time.Second))
	if extSendRes.Code != http.StatusOK {
		t.Fatalf("render and send to WeCom channel failed: %d %s", extSendRes.Code, extSendRes.Body.String())
	}
	bridgesRes := msgHTTP(t, handler, tenantID, "admin", http.MethodGet, "/v1/ai/im-bridges", nil)
	var bridgeView conversation.ExternalBridgeOverview
	_ = json.Unmarshal(bridgesRes.Body.Bytes(), &bridgeView)
	if len(bridgeView.Deliveries) == 0 || len(bridgeView.Deliveries[0].Attachments) != 1 || bridgeView.Deliveries[0].Attachments[0].Hash != wcAttHash {
		t.Fatalf("expected WeCom outbound delivery to carry deterministic redacted PDF hash %s, got %+v", wcAttHash, bridgeView.Deliveries)
	}

	// 6. Deterministic Replay Parity (K1)
	beforeImage := live.recordImage(t)
	beforeProtocols := live.router().Protocols()
	fresh := newInvariantTenantSetup(t, tenantID, []platform.Service{
		filesowner.New(tenantID, actions.NewAuthority),
		work.New(tenantID, actions.NewAuthority),
		enterprisemodel.New(tenantID, actions.NewAuthority, platform.OrgSeed{}),
	}, seats...)
	fresh.project = invariantProject
	if err := fresh.recoverEntries(live.entries); err != nil {
		t.Fatalf("replay entries failed: %v", err)
	}
	if diff := differingTypes(beforeImage, fresh.recordImage(t)); len(diff) > 0 {
		t.Fatalf("replay diverged on record types: %v", diff)
	}
	if len(fresh.router().Protocols()) != len(beforeProtocols) {
		t.Fatalf("replay protocol count mismatch")
	}
}
