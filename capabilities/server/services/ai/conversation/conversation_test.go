package conversation

import (
	"bytes"
	"context"
	"io"
	"os"
	"platformserver/platform"
	"strings"
	"sync"
	"testing"
	"time"
)

type memFileStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newMemFileStore() *memFileStore {
	return &memFileStore{data: map[string][]byte{}}
}

func (m *memFileStore) Put(_ context.Context, key string, raw []byte, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(raw))
	copy(cp, raw)
	m.data[key] = cp
	return nil
}

func (m *memFileStore) Get(_ context.Context, key string) (io.ReadCloser, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, ok := m.data[key]
	if !ok {
		return nil, 0, os.ErrNotExist
	}
	cp := make([]byte, len(raw))
	copy(cp, raw)
	return io.NopCloser(bytes.NewReader(cp)), int64(len(cp)), nil
}

func (m *memFileStore) Exists(_ context.Context, key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.data[key]
	return ok
}

func (m *memFileStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *memFileStore) Inventory(_ context.Context, prefix, _ string, _ int) (platform.FileInventoryPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var page platform.FileInventoryPage
	for k, v := range m.data {
		if strings.HasPrefix(k, prefix) {
			page.Files = append(page.Files, platform.StoredFile{Key: k, Size: int64(len(v))})
		}
	}
	return page, nil
}

func TestSessionEpochCancellationAndStaleGuard(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	hub := HubFor("test-tenant-epoch")
	sess := hub.GetOrCreate("conv-1", now)

	_, events, unsub := sess.Subscribe()
	defer unsub()

	t1, ctx1 := sess.startTask("查昨天的订单", "", "query", now)
	if t1.Epoch != 1 {
		t.Fatalf("expected epoch 1, got %d", t1.Epoch)
	}

	t2, _ := sess.startTask("查昨天上海仓发出的订单", t1.ID, "query", now.Add(time.Second))
	if t2.Epoch != 2 || t2.Supersedes != t1.ID {
		t.Fatalf("unexpected superseding task: %+v", t2)
	}
	if ctx1.Err() == nil {
		t.Fatal("expected superseded task context to be cancelled immediately")
	}

	if _, _, ok := sess.completeTask(t1.ID, t1.Epoch, "旧的晚到结果", nil, []string{"order/OLD-1"}, now.Add(2*time.Second)); ok {
		t.Fatal("expected stale late result from t1 to be rejected")
	}

	done, ctrl, ok := sess.completeTask(t2.ID, t2.Epoch, "上海仓订单 SO-032 已发货", map[string]any{"status": "shipped"}, []string{"order/SO-032"}, now.Add(3*time.Second))
	if !ok || ctrl != "human" || len(done.Refs) != 1 || done.Refs[0] != "order/SO-032" {
		t.Fatalf("unexpected t2 completion: ok=%v ctrl=%s task=%+v", ok, ctrl, done)
	}

	snap := sess.Snapshot()
	if snap.Tasks[0].Status != "cancelled" || snap.Tasks[1].Status != "done" {
		t.Fatalf("unexpected task states: %+v", snap.Tasks)
	}

	prev, next := sess.TransferControl("ai", "上海仓订单 SO-032 已发货", now.Add(4*time.Second))
	if prev != "human" || next != "ai" {
		t.Fatalf("unexpected control transfer: %s -> %s", prev, next)
	}

	sess.AppendUtterance(ConversationInput{Role: "ai", Speaker: "AI", Text: "您好，我已经帮您查到上海仓订单明天下午送达，请问还需要核对收货人吗？"}, true, now.Add(5*time.Second))
	interrupted := sess.InterruptUtterance(0, 12, now.Add(6*time.Second))
	if interrupted == nil || !interrupted.Interrupted || interrupted.SpokenChars != 12 {
		t.Fatalf("unexpected interrupted utterance: %+v", interrupted)
	}
	if len([]rune(interrupted.Text)) != 13 {
		t.Fatalf("expected truncated 12 chars + ellipsis, got %q", interrupted.Text)
	}

	received := 0
	for len(events) > 0 {
		<-events
		received++
	}
	if received < 5 {
		t.Fatalf("expected live events streamed to subscriber, got %d", received)
	}
}

func TestTrivialBackchannelFilter(t *testing.T) {
	for _, s := range []string{"嗯", "你好。", "谢谢！", "OK", "喂"} {
		if !isTrivialBackchannel(s) {
			t.Errorf("expected %q to be filtered as trivial backchannel", s)
		}
	}
	for _, s := range []string{"帮我查一下昨天的订单", "不对，是另外一单", "单号 2026"} {
		if isTrivialBackchannel(s) {
			t.Errorf("expected %q NOT to be filtered as trivial backchannel", s)
		}
	}
}

func TestSessionHydrateIdempotentAndAIGreeting(t *testing.T) {
	now := time.Date(2026, 12, 10, 1, 0, 0, 0, time.UTC)
	hub := HubFor("test-tenant-hydrate")
	sess := hub.GetOrCreate("call-hydrate-1", now)

	cp, first := sess.MarkHydrated(ConversationInput{
		Type:         "session.hydrate",
		Counterparty: "13893985312",
		HumanMember:  "admin-1",
	}, now)
	if !first || cp != "13893985312" {
		t.Fatalf("expected first MarkHydrated to return true, got first=%v cp=%q", first, cp)
	}
	if _, second := sess.MarkHydrated(ConversationInput{
		Type:         "session.hydrate",
		Counterparty: "13893985312",
	}, now.Add(time.Second)); second {
		t.Fatal("expected duplicate MarkHydrated on same session to be idempotent false")
	}

	eng := Engine{Now: func() time.Time { return now.Add(2 * time.Second) }}
	view := eng.HandleInput(t.Context(), sess.proposals["none"].member, sess, ConversationInput{
		Type:             "control.transfer",
		TargetController: "ai",
	})
	if view.Controller != "ai" || len(view.Utterances) != 1 || view.Utterances[0].Role != "ai" {
		t.Fatalf("expected switching fresh session to AI controller to emit spoken greeting, got %+v", view)
	}
}

func TestWebChatTokenIsolationAndHumanAutoTakeover(t *testing.T) {
	now := time.Date(2026, 12, 10, 2, 0, 0, 0, time.UTC)
	tenant := "test-tenant-webchat"
	wcHub := WebChatHubFor(tenant)
	room, created := wcHub.startOrResume(WebChatStartRequest{
		VisitorName:  "林志远",
		Organization: "苏州汇川智能装备有限公司",
		Contact:      "13800138001",
	}, now)
	if !created {
		t.Fatal("expected fresh webchat room to be created")
	}
	snapWithTok := room.snapshot(true)
	if !strings.HasPrefix(snapWithTok.SessionID, "WEB-") || snapWithTok.VisitorToken == "" {
		t.Fatalf("unexpected webchat room snapshot: %+v", snapWithTok)
	}
	if wcHub.getAuthorized(snapWithTok.SessionID, "wc_wrong_token") != nil || wcHub.getAuthorized(snapWithTok.SessionID, "") != nil {
		t.Fatal("expected invalid or empty visitor token to be rejected")
	}
	if wcHub.getAuthorized(snapWithTok.SessionID, snapWithTok.VisitorToken) == nil {
		t.Fatal("expected valid visitor token to authorize session access")
	}

	sess := HubFor(tenant).GetOrCreate(snapWithTok.SessionID, now)
	if kind, chID, _ := sess.ChannelBinding(); kind != "webchat" || chID != snapWithTok.SessionID || sess.Controller() != "ai" {
		t.Fatalf("expected WEB-* session to bind webchat channel with AI default controller, got kind=%s ch=%s ctrl=%s", kind, chID, sess.Controller())
	}
	imSess := HubFor(tenant).GetOrCreate("GDM-TEAM-1", now)
	if kind, chID, _ := imSess.ChannelBinding(); kind != "messages" || chID != "GDM-TEAM-1" || imSess.Controller() != "human" {
		t.Fatalf("expected GDM-* session to bind messages channel with human default controller, got kind=%s ch=%s ctrl=%s", kind, chID, imSess.Controller())
	}

	sess.TransferControl("handoff", "客户咨询多轴伺服报价单并请求转人工", now.Add(time.Second))
	if room.snapshot(false).Controller != "handoff" {
		t.Fatalf("expected webchat room controller to sync to handoff, got %+v", room.snapshot(false))
	}

	if !sess.AutoTakeoverFromHandoff("admin", "许强", now.Add(2*time.Second)) {
		t.Fatal("expected human reply during handoff to auto-takeover control")
	}
	after := room.snapshot(false)
	if sess.Controller() != "human" || after.Controller != "human" || after.AgentName != "许强" {
		t.Fatalf("expected seamless human takeover synced to webchat room, got sess=%s room=%+v", sess.Controller(), after)
	}
}

func TestSessionAndWebChatPersistenceAcrossHubReload(t *testing.T) {
	now := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	tenant := "test-tenant-persist-reload"
	store := newMemFileStore()
	BindTenantFiles(tenant, store)

	room, created := WebChatHubFor(tenant).startOrResume(WebChatStartRequest{
		VisitorName:  "林志远",
		Organization: "苏州汇川智能装备有限公司",
		Contact:      "13800138001",
	}, now)
	if !created {
		t.Fatal("expected webchat room to be created")
	}
	initial := room.snapshot(true)
	WebChatHubFor(tenant).AppendMessage(initial.SessionID, WebChatMessage{
		ID:      "wcm-1",
		Role:    "customer",
		Speaker: "林志远",
		Body:    "帮我查一下多轴伺服质保期",
		At:      now.Add(time.Second),
	})

	sess := HubFor(tenant).GetOrCreate(initial.SessionID, now)
	sess.MarkHydrated(ConversationInput{
		ChannelKind:  "webchat",
		ChannelID:    initial.SessionID,
		Counterparty: "林志远 苏州汇川智能装备有限公司",
	}, now)
	doneTask, _ := sess.startTask("查询多轴伺服质保手册", "", "query", now.Add(2*time.Second))
	sess.completeTask(doneTask.ID, doneTask.Epoch, "多轴伺服系统标准整机质保期 36 个月", nil, []string{"knowledge.document/DOC-01", "party.contact/CON-01"}, now.Add(3*time.Second))
	inFlight, _ := sess.startTask("长耗时未完成查询", "", "query", now.Add(4*time.Second))
	if inFlight.Status != "running" {
		t.Fatalf("expected running task before crash, got %+v", inFlight)
	}
	sess.RememberIngested("MSG-EXT-01")
	sess.TransferControl("human", "专员接管跟进", now.Add(5*time.Second))
	WebChatHubFor(tenant).SyncControl(initial.SessionID, "human", "许强", now.Add(5*time.Second))

	EvictInMemoryCache(tenant)
	BindTenantFiles(tenant, store)

	if WebChatHubFor(tenant).getAuthorized(initial.SessionID, "wc_bad_token") != nil {
		t.Fatal("expected wrong token after reload to still be rejected")
	}
	reloadedRoom := WebChatHubFor(tenant).getAuthorized(initial.SessionID, initial.VisitorToken)
	if reloadedRoom == nil {
		t.Fatal("expected webchat room to hydrate lazily from FileStore after restart")
	}
	rsnap := reloadedRoom.snapshot(false)
	if rsnap.Controller != "human" || rsnap.AgentName != "许强" || len(rsnap.Messages) != 1 || rsnap.Messages[0].Body != "帮我查一下多轴伺服质保期" {
		t.Fatalf("unexpected reloaded webchat snapshot: %+v", rsnap)
	}

	reloadedSess := HubFor(tenant).Get(initial.SessionID)
	if reloadedSess == nil {
		t.Fatal("expected conversation session to hydrate lazily from FileStore after restart")
	}
	if reloadedSess.RememberIngested("MSG-EXT-01") {
		t.Fatal("expected ingested message watermark to survive restart without duplicate trigger")
	}
	ssnap := reloadedSess.Snapshot()
	if !ssnap.Hydrated || ssnap.Controller != "human" || len(ssnap.Tasks) != 2 {
		t.Fatalf("unexpected reloaded session snapshot: %+v", ssnap)
	}
	if ssnap.Tasks[0].Status != "done" || len(ssnap.Tasks[0].Refs) != 2 || ssnap.Tasks[1].Status != "cancelled" {
		t.Fatalf("expected pre-crash running task sanitized to cancelled while done task refs preserved: %+v", ssnap.Tasks)
	}
}

func TestExternalIMBridgeProtocolsAndReopenLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 10, 4, 0, 0, 0, time.UTC)
	tenant := "test-tenant-ext-bridges"
	store := newMemFileStore()
	BindTenantFiles(tenant, store)

	wxXML := []byte(`<xml><ToUserName><![CDATA[corp_1]]></ToUserName><FromUserName><![CDATA[wx_lin]]></FromUserName><SenderName><![CDATA[林志远]]></SenderName><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[帮我查一下多轴伺服质保期]]></Content><MsgId>wx-9001</MsgId><ChatId>wx_room_01</ChatId><Token>tok_wx</Token></xml>`)
	parsedWX, err := parseInboundBridgePayload(BridgeWeCom, wxXML)
	if err != nil || parsedWX.BodyToken != "tok_wx" || parsedWX.Input.EventID != "wx-9001" || parsedWX.Input.SenderName != "林志远" || parsedWX.Input.ExternalRoomID != "wx_room_01" {
		t.Fatalf("unexpected wecom XML parse result: err=%v parsed=%+v", err, parsedWX)
	}

	fsChallenge := []byte(`{"type":"url_verification","token":"fs_tok","challenge":"chal_12345"}`)
	parsedChal, err := parseInboundBridgePayload(BridgeFeishu, fsChallenge)
	if err != nil || parsedChal.Challenge != "chal_12345" || parsedChal.BodyToken != "fs_tok" {
		t.Fatalf("unexpected feishu challenge parse: err=%v parsed=%+v", err, parsedChal)
	}

	fsEvent := []byte(`{"schema":"2.0","header":{"event_id":"ev_fs_1","token":"fs_tok"},"event":{"sender":{"sender_id":{"open_id":"ou_888"},"sender_name":"林志远"},"message":{"message_id":"om_1","chat_id":"oc_suzhou","content":"{\"text\":\"@_user_1 请问报价单状态\"}"}}}`)
	parsedFS, err := parseInboundBridgePayload(BridgeFeishu, fsEvent)
	if err != nil || parsedFS.Input.EventID != "ev_fs_1" || parsedFS.Input.ExternalRoomID != "oc_suzhou" || parsedFS.Input.Body != "请问报价单状态" {
		t.Fatalf("unexpected feishu v2 event parse: err=%v parsed=%+v", err, parsedFS)
	}

	dtEvent := []byte(`{"msgId":"dt_msg_1","conversationId":"cid_01","conversationTitle":"汇川采购协同群","senderId":"dt_u1","senderNick":"林志远","sessionWebhook":"https://oapi.dingtalk.com/robot/sendBySession?session=abc","text":{"content":"  #结束会话  "}}`)
	parsedDT, err := parseInboundBridgePayload(BridgeDingTalk, dtEvent)
	if err != nil || !parsedDT.Input.CloseSession || parsedDT.Input.SessionWebhook == "" || parsedDT.Input.RoomTitle != "汇川采购协同群" {
		t.Fatalf("unexpected dingtalk event parse: err=%v parsed=%+v", err, parsedDT)
	}

	hub := ExternalBridgeHubFor(tenant)
	origCfg, ok := hub.Config(BridgeWeCom)
	if !ok || !origCfg.Enabled || !strings.HasPrefix(origCfg.VerifyToken, "eb_") {
		t.Fatalf("unexpected default wecom config: %+v", origCfg)
	}
	ctrlHuman := "human"
	updatedCfg, uerr := hub.UpdateConfig(BridgeWeCom, ExternalBridgeUpdateRequest{
		DefaultController: &ctrlHuman,
		RotateToken:       true,
	})
	if uerr != nil || updatedCfg.VerifyToken == origCfg.VerifyToken || updatedCfg.DefaultController != "human" {
		t.Fatalf("unexpected updated wecom config: err=%v cfg=%+v", uerr, updatedCfg)
	}
	rm := hub.upsertRoom(BridgeWeCom, parsedWX.Input, now)
	hub.DeliverOutbound(t.Context(), rm.ChannelID, "ai", "AI", "整机质保期 36 个月", []string{"knowledge.document/DOC-1"}, now.Add(time.Second))

	sess := HubFor(tenant).GetOrCreate(rm.ChannelID, now)
	if kind, _, _ := sess.ChannelBinding(); kind != BridgeWeCom || sess.Controller() != "human" {
		t.Fatalf("expected EXT-WECOM-* channel to inherit bridge defaultController=human, got kind=%s ctrl=%s", kind, sess.Controller())
	}
	sess.MarkClosed("已完结归档", []string{"knowledge.document/DOC-1"}, now.Add(2*time.Second))
	if !sess.Snapshot().Closed {
		t.Fatal("expected session to be marked closed")
	}
	if !sess.Reopen("ai", now.Add(3*time.Second)) || sess.Snapshot().Closed || sess.Controller() != "ai" {
		t.Fatalf("expected external IM session to reopen cleanly on new customer message, got %+v", sess.Snapshot())
	}

	EvictInMemoryCache(tenant)
	BindTenantFiles(tenant, store)

	reloadedCfg, _ := ExternalBridgeHubFor(tenant).Config(BridgeWeCom)
	ov := ExternalBridgeHubFor(tenant).Overview()
	if reloadedCfg.VerifyToken != updatedCfg.VerifyToken || reloadedCfg.ActiveRooms != 1 || len(ov.Deliveries) != 1 {
		t.Fatalf("expected external bridge token, rooms and deliveries persisted across reload: cfg=%+v ov=%+v", reloadedCfg, ov)
	}
}

func TestOmnichannelOperationsMetricsAndColdRestartInventory(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	tenant := "test-tenant-ops-metrics"
	store := newMemFileStore()
	BindTenantFiles(tenant, store)

	voiceSess := HubFor(tenant).GetOrCreate("call-ops-voice-1", now)
	voiceSess.MarkHydrated(ConversationInput{
		ChannelKind:  "voice",
		Counterparty: "13800138001",
		HumanMember:  "admin-1",
	}, now)
	voiceSess.AppendUtterance(ConversationInput{
		Role:    "customer",
		Speaker: "林志远",
		Text:    "你好，查一下多轴伺服系统质保期",
	}, true, now.Add(400*time.Millisecond))
	voiceTask, _ := voiceSess.startTask("检索多轴伺服质保手册", "", "query", now.Add(450*time.Millisecond))
	voiceSess.completeTask(voiceTask.ID, voiceTask.Epoch, "整机质保期 36 个月", nil, []string{"knowledge.document/DOC-01", "party.contact/CON-01"}, now.Add(750*time.Millisecond))
	voiceSess.AppendUtterance(ConversationInput{
		Role:    "ai",
		Speaker: "AI",
		Text:    "多轴伺服系统标准整机质保期为 36 个月。",
	}, true, now.Add(800*time.Millisecond))
	voiceSess.MarkClosed("AI 独立解答多轴伺服 36 个月质保政策。", []string{"knowledge.document/DOC-01", "party.contact/CON-01"}, now.Add(20*time.Second))

	webSess := HubFor(tenant).GetOrCreate("WEB-OPS-1", now)
	webSess.AppendUtterance(ConversationInput{
		ChannelKind:  "webchat",
		ChannelID:    "WEB-OPS-1",
		Counterparty: "林志远 苏州汇川",
		Role:         "ai",
		Speaker:      "AI",
		Text:         greetingForChannel("webchat"),
	}, true, now)
	webSess.AppendUtterance(ConversationInput{
		Role:    "customer",
		Speaker: "林志远",
		Text:    "请问大宗采购折扣怎么算？",
	}, true, now.Add(2*time.Second))
	webSess.AppendUtterance(ConversationInput{
		Role:    "ai",
		Speaker: "AI",
		Text:    "正在为您核对阶梯折扣政策。",
	}, true, now.Add(3200*time.Millisecond))
	webSess.TransferControl("handoff", "客户申请大客户专员核价", now.Add(4*time.Second))
	webSess.AutoTakeoverFromHandoff("admin-1", "许强", now.Add(5*time.Second))
	webSess.AppendUtterance(ConversationInput{
		Role:    "human",
		Speaker: "许强",
		Text:    "林总您好，年度框架协议可享 88 折。",
	}, true, now.Add(6*time.Second))
	webSess.MarkClosed("人工专员完成年度框架 88 折核价。", []string{"party.contact/CON-01"}, now.Add(30*time.Second))

	wxSess := HubFor(tenant).GetOrCreate("EXT-WECOM-OPS1", now.Add(10*time.Second))
	wxSess.AppendUtterance(ConversationInput{
		ChannelKind:  BridgeWeCom,
		ChannelID:    "EXT-WECOM-OPS1",
		Counterparty: "王采购",
		Role:         "customer",
		Speaker:      "王采购",
		Text:         "请转人工确认合同盖章件",
	}, true, now.Add(10*time.Second))
	wxSess.TransferControl("handoff", "企业微信客户请求人工复核合同", now.Add(11*time.Second))

	oldTime := now.Add(-15 * 24 * time.Hour)
	oldSess := HubFor(tenant).GetOrCreate("EXT-FEISHU-OLD1", oldTime)
	oldSess.AppendUtterance(ConversationInput{
		ChannelKind:  BridgeFeishu,
		ChannelID:    "EXT-FEISHU-OLD1",
		Counterparty: "历史访客",
		Role:         "customer",
		Speaker:      "历史访客",
		Text:         "两周前的历史咨询",
	}, true, oldTime)
	oldSess.MarkClosed("历史归档会话", nil, oldTime.Add(time.Minute))

	EvictInMemoryCache(tenant)
	BindTenantFiles(tenant, store)

	snaps := HubFor(tenant).AllSnapshots()
	if len(snaps) != 4 {
		t.Fatalf("expected cold-restart AllSnapshots to discover all 4 persisted sessions from FileStore, got %d", len(snaps))
	}

	bridgeOv := ExternalBridgeHubFor(tenant).Overview()
	ov7d := BuildOperationsOverview(tenant, "7d", "", snaps, bridgeOv, nil, nil, now.Add(time.Minute))
	if ov7d.TotalSessions != 3 || ov7d.ClosedSessions != 2 || ov7d.ActiveSessions != 1 || ov7d.PendingHandoffCount != 1 {
		t.Fatalf("unexpected 7d session counts: %+v", ov7d)
	}
	if ov7d.RespondedSessions != 2 || ov7d.AvgPickupMs != 1000 || ov7d.P95PickupMs != 1200 {
		t.Fatalf("expected true pickup latencies 800ms and 1200ms (avg=1000, p95=1200) ignoring pre-customer greeting, got responded=%d avg=%d p95=%d", ov7d.RespondedSessions, ov7d.AvgPickupMs, ov7d.P95PickupMs)
	}
	if ov7d.AIResolvedCount != 1 || ov7d.AIResolutionRate != 50.0 {
		t.Fatalf("expected AI resolved 1/2 (50.0%%), got count=%d rate=%v", ov7d.AIResolvedCount, ov7d.AIResolutionRate)
	}
	if ov7d.HumanTakeoverCount != 2 || ov7d.HumanTakeoverRate != 66.7 {
		t.Fatalf("expected human takeover 2/3 (66.7%%), got count=%d rate=%v", ov7d.HumanTakeoverCount, ov7d.HumanTakeoverRate)
	}
	if ov7d.HydratedCount != 1 || ov7d.KnowledgeAssistedCount != 1 {
		t.Fatalf("expected hydrated=1 and knowledgeAssisted=1, got hydrated=%d knowledge=%d", ov7d.HydratedCount, ov7d.KnowledgeAssistedCount)
	}
	if len(ov7d.AttentionQueue) != 1 || ov7d.AttentionQueue[0].SessionID != "EXT-WECOM-OPS1" || ov7d.AttentionQueue[0].Controller != "handoff" {
		t.Fatalf("expected pending handoff WeCom session at top of attentionQueue, got %+v", ov7d.AttentionQueue)
	}
	if len(ov7d.RecentSummaries) != 2 || ov7d.RecentSummaries[0].SessionID != "WEB-OPS-1" || ov7d.RecentSummaries[1].SessionID != "call-ops-voice-1" {
		t.Fatalf("expected recentSummaries ordered newest closedAt first, got %+v", ov7d.RecentSummaries)
	}

	ov30d := BuildOperationsOverview(tenant, "30d", "", snaps, bridgeOv, nil, nil, now.Add(time.Minute))
	if ov30d.TotalSessions != 4 {
		t.Fatalf("expected 30d window to include 15-day-old Feishu session (total 4), got %d", ov30d.TotalSessions)
	}

	scoped := BuildOperationsOverview(
		tenant,
		"7d",
		"",
		snaps,
		bridgeOv,
		map[string]bool{"WEB-OPS-1": true},
		map[string]bool{"knowledge.document": true},
		now.Add(time.Minute),
	)
	for _, s := range scoped.RecentSummaries {
		for _, ref := range s.SummaryRefs {
			if strings.HasPrefix(ref, "party.contact/") {
				t.Fatalf("expected unauthorized party.contact ref to be redacted from member-scoped summaryRefs, got %+v", s.SummaryRefs)
			}
		}
	}
}
