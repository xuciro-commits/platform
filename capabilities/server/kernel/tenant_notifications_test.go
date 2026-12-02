package kernel

import (
	"fmt"
	"math/rand/v2"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"testing"
	"time"
)

func TestNoticeBoardPerMemberQuotaProtectsUnread(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	var board NoticeBoard

	for i := 0; i < 12; i++ {
		draft := board.Draft()
		draft.Add(platform.Notification{
			App:      "relations",
			Member:   "alice",
			Category: protocol.NotificationMention,
			Key:      fmt.Sprintf("mention:%d", i),
			Title:    "Mentioned",
			At:       now.Add(time.Duration(i) * time.Second),
		}, false)
		saved := draft.Saved()
		if err := board.Check(saved); err != nil {
			t.Fatalf("alice add %d check failed: %v", i, err)
		}
		board.Apply(saved)
	}

	for batch := 0; batch < 60; batch++ {
		draft := board.Draft()
		for j := 0; j < 50; j++ {
			idx := batch*50 + j
			draft.Add(platform.Notification{
				App:      "monitoring",
				Member:   "noisy-admin",
				Category: protocol.NotificationSystem,
				Key:      fmt.Sprintf("alert:%d", idx),
				Title:    "System noise",
				At:       now.Add(time.Duration(100+idx) * time.Second),
			}, idx%3 == 0)
		}
		saved := draft.Saved()
		if err := board.Check(saved); err != nil {
			t.Fatalf("noisy batch %d check failed: %v", batch, err)
		}
		board.Apply(saved)
	}

	alice := board.ForMember("alice")
	if len(alice) != 12 {
		t.Fatalf("expected all 12 unread notices of alice protected from noisy member, got %d", len(alice))
	}
	for _, n := range alice {
		if n.Read {
			t.Fatalf("expected alice notice unread, got %+v", n)
		}
	}
	all, _ := board.State()
	if len(all) != NoticesKept {
		t.Fatalf("expected total board capped at %d, got %d", NoticesKept, len(all))
	}
}

func TestNoticeDraftConfluenceAcrossRandomInterleavings(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	rng := rand.New(rand.NewPCG(42, 99))
	members := make([]string, 80)
	for i := range members {
		members[i] = fmt.Sprintf("m-%02d", i)
	}
	categories := []string{protocol.NotificationMention, protocol.NotificationAssignment, protocol.NotificationSystem}

	var board NoticeBoard
	for step := 0; step < 300; step++ {
		draft := board.Draft()
		current, _ := board.State()
		if len(current) > 0 && rng.IntN(3) == 0 {
			for r := 0; r < 5; r++ {
				pick := current[rng.IntN(len(current))]
				draft.MarkRead(pick.ID)
			}
		}
		adds := 1 + rng.IntN(40)
		for a := 0; a < adds; a++ {
			m := members[rng.IntN(len(members))]
			if rng.IntN(2) == 0 {
				m = "m-00"
			}
			draft.Add(platform.Notification{
				App:      "work",
				Member:   m,
				Category: categories[rng.IntN(len(categories))],
				Title:    "Update",
				At:       now.Add(time.Duration(step*100+a) * time.Second),
			}, rng.IntN(4) == 0)
		}
		saved := draft.Saved()
		if err := board.Check(saved); err != nil {
			t.Fatalf("step %d Check failed: %v", step, err)
		}
		board.Apply(saved)
	}
}
