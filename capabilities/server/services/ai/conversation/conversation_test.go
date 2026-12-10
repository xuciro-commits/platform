package conversation

import (
	"strings"
	"testing"
	"time"
)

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
