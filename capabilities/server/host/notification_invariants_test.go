package host

import (
	"bufio"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/textproto"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"platformserver/kernel"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
	"platformserver/services/work"
	"platformserver/services/work/activity"
)

func TestInvariantK1NotificationCategoriesSurviveReplay(t *testing.T) {
	const tenant = "invariant-notification-categories"
	const target = "invariantproject.incident/INC-1"
	const follower = "auditor"
	apps := func() []platform.Service {
		return []platform.Service{activity.New(tenant, actions.NewAuthority), work.New(tenant, actions.NewAuthority)}
	}
	seats := []protocol.Seat{
		{Subjects: []string{"other"}, Member: platform.Member{ID: "other", Roles: map[string]string{build.ID: ontology.UserRole}}},
		{Subjects: []string{follower}, Member: platform.Member{ID: follower, Roles: map[string]string{build.ID: ontology.UserRole}}},
	}
	oldNotice := platform.Notification{App: "platform", Key: "legacy", Title: "Existing notification", At: invariantClock}
	live := newInvariantTenantWithApps(t, tenant, apps(), seats...)
	live.Notices.Post(oldNotice, "other")
	live.accept(t, "build.object.create", build.ObjectType, "INCIDENT", map[string]any{
		"name": "incident", "title": "Incident", "access": []ontology.Access{{Role: ontology.UserRole, Read: "all"}},
		"fields": []ontology.Field{{Name: "note", Type: "text", Title: "Note"}},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "INCIDENT", nil)
	live.accept(t, "invariantproject.incident.create", "invariantproject.incident", "INC-1", map[string]string{"note": "Open"})
	submit := func(who, app, schema, typ, id string, payload map[string]string) {
		t.Helper()
		member, _ := live.Member(who)
		sub := live.submission(schema, typ, id, payload)
		sub.Authority, sub.PrincipalId = app, who
		if _, err := live.Submit(member, sub, invariantClock); err != nil {
			t.Fatalf("%s: %s", schema, err)
		}
	}
	submit(follower, activity.ID, activity.SchemaFollow, activity.FollowType, protocol.FollowID(follower, target), map[string]string{"target": target})
	submit("builder", activity.ID, activity.SchemaComment, activity.CommentType, "COMMENT-1", map[string]string{"target": target, "text": "Please review @other today"})
	submit("builder", work.ID, work.SchemaTaskCreate, work.TaskType, "TASK-1", map[string]string{"ref": target, "title": "Review incident", "assignee": "other"})
	edited := live.accept(t, "invariantproject.incident.edit", "invariantproject.incident", "INC-1", map[string]string{"note": "Investigating"})

	fresh := newInvariantTenantReplayWithApps(t, tenant, apps(), seats...)
	fresh.Notices.Post(oldNotice, "other")
	if err := fresh.recoverEntries(live.entries); err != nil {
		t.Fatal(err)
	}
	for _, state := range []*invariantTenant{live, fresh} {
		_, handler := observationHost(state.Tenant)
		for member, expected := range map[string]map[string]string{
			"other":  {"legacy": "system", "mention:COMMENT-1": "mention", "task:TASK-1": "assignment"},
			follower: {"comment:COMMENT-1": "mention", "change:build/" + edited.GetChangeId(): "system"},
		} {
			response := observationRequest(t, handler, tenant, observationToken(tenant, member), "/v1/notifications", nil)
			var notices []platform.Notification
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &notices) != nil || len(notices) != len(expected) {
				t.Fatalf("%s: HTTP %d: %s", member, response.Code, response.Body)
			}
			for _, n := range notices {
				if n.Category != expected[n.Key] || n.Member != member {
					t.Fatalf("%s: unexpected notification %+v", member, n)
				}
			}
		}
		saved, _ := state.Notices.State()
		if saved[0].Key != "legacy" || saved[0].Category != "" {
			t.Fatalf("reading rewrote the historical notice: %+v", saved[0])
		}
	}
}

func TestInvariantK1NotificationQuotaAndDigestSurviveReplay(t *testing.T) {
	t.Setenv("PLATFORM_ALLOW_PRIVATE_OUTBOUND", "1")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	received := make(chan string, 8)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = c.Write([]byte("220 digest.capture ESMTP\r\n"))
				r := textproto.NewReader(bufio.NewReader(c))
				for {
					line, err := r.ReadLine()
					if err != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO") || strings.HasPrefix(line, "HELO"):
						_, _ = c.Write([]byte("250 capture\r\n"))
					case strings.HasPrefix(line, "MAIL FROM:") || strings.HasPrefix(line, "RCPT TO:"):
						_, _ = c.Write([]byte("250 accepted\r\n"))
					case line == "DATA":
						_, _ = c.Write([]byte("354 send data\r\n"))
						raw, err := r.ReadDotBytes()
						if err != nil {
							return
						}
						received <- string(raw)
						_, _ = c.Write([]byte("250 queued\r\n"))
					case line == "QUIT":
						_, _ = c.Write([]byte("221 goodbye\r\n"))
						return
					default:
						_, _ = c.Write([]byte("250 OK\r\n"))
					}
				}
			}(conn)
		}
	}()

	const tenant = "invariant-notification-quota-digest"
	const target = "invariantproject.incident/INC-1"
	apps := func() []platform.Service {
		return []platform.Service{activity.New(tenant, actions.NewAuthority), work.New(tenant, actions.NewAuthority)}
	}
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Roles: map[string]string{controlowner.PlatformApp: controlowner.Admin, build.ID: build.Builder}}},
		{Subjects: []string{"alice"}, Member: platform.Member{ID: "alice", Roles: map[string]string{build.ID: ontology.UserRole}}},
		{Subjects: []string{"noisy"}, Member: platform.Member{ID: "noisy", Roles: map[string]string{build.ID: ontology.UserRole}}},
	}
	baseClock := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	seedNoisy := func(board *kernel.NoticeBoard) {
		for i := 1; i <= kernel.NoticesKept-2; i++ {
			board.Post(platform.Notification{
				App:      "platform",
				Category: protocol.NotificationSystem,
				Key:      fmt.Sprintf("noise-seed:%d", i),
				Title:    fmt.Sprintf("Noise %d", i),
				At:       baseClock.Add(-time.Hour).Add(time.Duration(i) * time.Millisecond),
			}, "noisy")
		}
	}

	live := newInvariantTenantWithApps(t, tenant, apps(), seats...)
	seedNoisy(&live.Notices)
	live.accept(t, "build.object.create", build.ObjectType, "INCIDENT", map[string]any{
		"name": "incident", "title": "Incident", "access": []ontology.Access{{Role: ontology.UserRole, Read: "all"}},
		"fields": []ontology.Field{{Name: "note", Type: "text", Title: "Note"}},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "INCIDENT", nil)
	live.accept(t, "invariantproject.incident.create", "invariantproject.incident", "INC-1", map[string]string{"note": "Open"})

	submitAt := func(who, app, schema, typ, id string, at time.Time, payload any) {
		t.Helper()
		member, ok := live.Member(who)
		if !ok {
			t.Fatalf("missing member %s", who)
		}
		sub := live.submission(schema, typ, id, payload)
		sub.Authority, sub.PrincipalId = app, who
		if _, err := live.Submit(member, sub, at); err != nil {
			t.Fatalf("%s (%s): %s: %s", schema, id, err.Code, err.Message)
		}
	}

	submitAt("admin", controlowner.PlatformApp, controlowner.SchemaEndpointAdd, controlowner.EndpointType, "mail-digest", baseClock, map[string]any{
		"kind":          "email",
		"url":           "smtp://" + listener.Addr().String(),
		"from":          "no-reply@example.test",
		"notifications": []string{activity.ID, work.ID},
		"allowPrivate":  true,
	})
	submitAt("alice", controlowner.PlatformApp, controlowner.SchemaProfileUpdate, controlowner.ProfileType, "alice", baseClock, map[string]any{
		"displayName": "Alice",
		"email":       "alice@example.test",
		"language":    "zh-CN",
		"timezone":    "UTC",
		"inApp":       true,
		"mail":        true,
		"digest":      "daily",
	})

	submitAt("builder", activity.ID, activity.SchemaComment, activity.CommentType, "COMMENT-1", baseClock.Add(1*time.Minute), map[string]string{"target": target, "text": "Check @alice first"})
	submitAt("builder", activity.ID, activity.SchemaComment, activity.CommentType, "COMMENT-2", baseClock.Add(2*time.Minute), map[string]string{"target": target, "text": "Check @alice second"})
	submitAt("builder", activity.ID, activity.SchemaComment, activity.CommentType, "COMMENT-3", baseClock.Add(3*time.Minute), map[string]string{"target": target, "text": "Check @alice third"})
	submitAt("builder", work.ID, work.SchemaTaskCreate, work.TaskType, "TASK-1", baseClock.Add(4*time.Minute), map[string]string{"ref": target, "title": "Review incident", "assignee": "alice"})

	for i := 1; i <= 10; i++ {
		submitAt("builder", activity.ID, activity.SchemaComment, activity.CommentType, fmt.Sprintf("NOISY-%d", i), baseClock.Add(time.Duration(10+i)*time.Minute), map[string]string{
			"target": target,
			"text":   fmt.Sprintf("Noise burst @noisy #%d", i),
		})
	}

	aliceNotices := live.Notices.ForMember("alice")
	if len(aliceNotices) != 4 {
		t.Fatalf("expected all 4 alice notices protected under per-member quota, got %d: %+v", len(aliceNotices), aliceNotices)
	}
	digestEffects := slices.DeleteFunc(live.Effects(baseClock.Add(30*time.Minute)), func(x platform.Effect) bool {
		return x.Event != "platform/notification-digest"
	})
	if len(digestEffects) != 1 || digestEffects[0].State != "pending" {
		t.Fatalf("expected 1 coalesced pending digest effect, got %+v", digestEffects)
	}

	findNoticeID := func(key string) string {
		for _, n := range aliceNotices {
			if n.Key == key {
				return n.ID
			}
		}
		t.Fatalf("missing notice key %s in %+v", key, aliceNotices)
		return ""
	}
	submitAt("alice", controlowner.PlatformApp, "platform.notification.read", "platform.notification", findNoticeID("mention:COMMENT-1"), baseClock.Add(40*time.Minute), map[string]any{})
	submitAt("alice", work.ID, work.SchemaInboxTriage, work.InboxStateType, "alice", baseClock.Add(45*time.Minute), map[string]any{
		"item":     "notification:" + findNoticeID("mention:COMMENT-2"),
		"archived": true,
	})

	sendAt := baseClock.Add(50 * time.Minute)
	submitAt("admin", controlowner.PlatformApp, controlowner.SchemaEffectSend, controlowner.EffectType, digestEffects[0].ID, sendAt, map[string]any{})
	live.Dispatch(sendAt)
	var rawMail string
	select {
	case rawMail = <-received:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for consolidated daily digest mail")
	}
	select {
	case extra := <-received:
		t.Fatalf("expected single consolidated digest mail, got extra mail:\n%s", extra)
	default:
	}

	decodedMail, err := new(mime.WordDecoder).DecodeHeader(rawMail)
	if err != nil {
		t.Fatal(err)
	}
	wantSubject := "Subject: 未读通知摘要 (2) — " + tenant
	if !strings.Contains(decodedMail, wantSubject) {
		t.Fatalf("missing localized digest subject %q in:\n%s", wantSubject, decodedMail)
	}
	if !strings.Contains(decodedMail, "Check @alice third") || !strings.Contains(decodedMail, "Review incident") {
		t.Fatalf("digest body omitted unread items:\n%s", decodedMail)
	}
	if strings.Contains(decodedMail, "Check @alice first") || strings.Contains(decodedMail, "Check @alice second") {
		t.Fatalf("digest body leaked already-read or archived items:\n%s", decodedMail)
	}

	day2 := time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)
	submitAt("builder", activity.ID, activity.SchemaComment, activity.CommentType, "COMMENT-4", day2, map[string]string{"target": target, "text": "Check @alice fourth"})
	submitAt("alice", work.ID, work.SchemaInboxTriage, work.InboxStateType, "alice", day2.Add(30*time.Minute), map[string]any{"markAllRead": true})

	due2 := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	live.Dispatch(due2)
	select {
	case extra := <-received:
		t.Fatalf("expected all-read digest window to skip SMTP send, got:\n%s", extra)
	default:
	}
	for _, x := range live.Effects(due2) {
		if x.Event == "platform/notification-digest" && x.State != "delivered" {
			t.Fatalf("expected digest effect settled as delivered, got %+v", x)
		}
	}

	for i, entry := range live.entries {
		if _, err := storageDelta(entry.Body); err != nil {
			t.Fatalf("entry %d storageDelta failed: %v", i+1, err)
		}
	}
	fresh := newInvariantTenantReplayWithApps(t, tenant, apps(), seats...)
	seedNoisy(&fresh.Notices)
	if err := fresh.recoverEntries(live.entries); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(live.Effects(due2), fresh.Effects(due2)) {
		t.Fatalf("replayed effects differ:\nlive=%+v\nfresh=%+v", live.Effects(due2), fresh.Effects(due2))
	}
	liveBoard, liveSeq := live.Notices.State()
	freshBoard, freshSeq := fresh.Notices.State()
	if liveSeq != freshSeq || !reflect.DeepEqual(liveBoard, freshBoard) {
		t.Fatalf("replayed notice board differs: liveSeq=%d freshSeq=%d", liveSeq, freshSeq)
	}
	if diff := differingTypes(live.recordImage(t), fresh.recordImage(t)); len(diff) > 0 {
		t.Fatalf("replayed records differ for %v", diff)
	}
}
