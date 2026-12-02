package actions

import (
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"
	"platformserver/kernel/acceptedformat"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

func TestPlanMailNoticeCoalescesWindowAndPreservesInstantAndInvitations(t *testing.T) {
	base := time.Date(2026, 12, 2, 10, 15, 0, 0, time.UTC)
	endpoints := func() []Endpoint {
		return []Endpoint{{ID: "ep-mail", Kind: "email", URL: "smtp://mail.example.test:2525", From: "noreply@example.test", Notifications: []string{"work", "activity"}}}
	}
	say := func(lang, s string) string {
		if lang == "zh-CN" && s == "Unread notifications digest" {
			return "未读通知摘要"
		}
		if lang == "zh-CN" && s == "About" {
			return "关于"
		}
		return s
	}

	var outbox Outbox
	reach := protocol.Reach{InApp: true, Mail: true, Address: "alice@example.test", Language: "zh-CN", Digest: "daily", Location: time.UTC}
	n1 := platform.Notification{ID: "n-1", App: "work", Member: "alice", Category: protocol.NotificationAssignment, Key: "task:T1", Title: "Review order", Body: "Urgent", Ref: "work.task/T1", At: base}
	n2 := platform.Notification{ID: "n-2", App: "activity", Member: "alice", Category: protocol.NotificationMention, Key: "mention:C1", Title: "Mentioned you", Body: "@alice check", Ref: "crm.deal/D1", At: base.Add(10 * time.Minute)}

	first := PlanMailNotice("acme", n1, reach, endpoints, say, outbox.Get)
	if len(first) != 1 || first[0].Event != "platform/notification-digest" {
		t.Fatalf("expected 1 digest effect on first notice, got %+v", first)
	}
	outbox.Add(trace.SpanContext{}, first...)

	second := PlanMailNotice("acme", n2, reach, endpoints, say, outbox.Get)
	if len(second) != 0 {
		t.Fatalf("expected second notice in active window to reuse pending digest, got %+v", second)
	}

	settled := first[0]
	settled.State = "delivered"
	outbox.Settled(first[0].ID, acceptedformat.EffectState{Effect: settled})
	requeued := PlanMailNotice("acme", n2, reach, endpoints, say, outbox.Get)
	if len(requeued) != 1 || requeued[0].ID != first[0].ID+"#2" {
		t.Fatalf("expected settled digest slot to disambiguate to #2, got %+v", requeued)
	}

	instantReach := reach
	instantReach.Digest = "instant"
	instant := PlanMailNotice("acme", n1, instantReach, endpoints, say, outbox.Get)
	if len(instant) != 1 || instant[0].ID != "acme:notice:n-1:ep-mail" {
		t.Fatalf("expected instant notice letter, got %+v", instant)
	}

	t.Setenv("PLATFORM_IDENTITY_SMTP_URL", "smtp://idp.example.test:2525")
	t.Setenv("PLATFORM_IDENTITY_SMTP_FROM", "id@example.test")
	inv := platform.Notification{ID: "n-3", App: "platform", Member: "alice", Key: "invite:INV-1", Title: "Workspace invitation", Body: "Join", At: base}
	invEffects := PlanMailNotice("acme", inv, reach, endpoints, say, outbox.Get)
	if len(invEffects) != 1 || invEffects[0].Endpoint != IdentityMailID || !invEffects[0].Due.Equal(base) {
		t.Fatalf("expected invitation mail to bypass digest immediately, got %+v", invEffects)
	}

	ep := endpoints()[0]
	due := first[0].Due
	letter, skip, err := resolveMailLetter(ep, first[0].Body, say, func(member string, apps []string, since, d, now time.Time, ignoreBoardRead bool) []platform.Notification {
		return nil
	}, due)
	if err != nil || !skip || letter.Subject != "" {
		t.Fatalf("expected empty unread set to skip SMTP send, got skip=%v err=%v letter=%+v", skip, err, letter)
	}

	letter, skip, err = resolveMailLetter(ep, first[0].Body, say, func(member string, apps []string, since, d, now time.Time, ignoreBoardRead bool) []platform.Notification {
		if member != "alice" || ignoreBoardRead || !since.Equal(base) || !d.Equal(due) {
			t.Fatalf("unexpected unread query args: member=%s ignore=%v since=%v due=%v", member, ignoreBoardRead, since, d)
		}
		return []platform.Notification{n1, inv, n2}
	}, due)
	if err != nil || skip {
		t.Fatalf("expected consolidated digest letter, got skip=%v err=%v", skip, err)
	}
	if letter.Subject != "未读通知摘要 (2) — acme" {
		t.Fatalf("unexpected digest subject: %q", letter.Subject)
	}
	if !strings.Contains(letter.Text, "1. [work] Review order") || !strings.Contains(letter.Text, "2. [activity] Mentioned you") || !strings.Contains(letter.Text, "关于: crm.deal/D1") || strings.Contains(letter.Text, "Workspace invitation") {
		t.Fatalf("unexpected digest body:\n%s", letter.Text)
	}
}
