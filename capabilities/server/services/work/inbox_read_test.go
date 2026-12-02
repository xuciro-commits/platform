package work

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"testing"
	"time"
)

func TestInboxCursorAndGrouping(t *testing.T) {
	now := time.Now().UTC()
	for _, n := range []int{1000, 10000, 100000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			items := make([]InboxListItem, n)
			for i := range items {
				items[i] = InboxListItem{ID: fmt.Sprintf("n-%08d", i), Kind: "notification", At: now.Add(time.Duration(i/4) * time.Second), Open: true, Unread: i%2 == 0}
			}
			first := inboxPage(items, "all", inboxCursor{}, 40)
			if len(first.Items) != 40 || first.Unread["all"] != n/2 || first.NextCursor == "" {
				t.Fatalf("bad first page: %d %v", len(first.Items), first.Unread)
			}
			raw, _ := base64.RawURLEncoding.DecodeString(first.NextCursor)
			var cursor inboxCursor
			if err := json.Unmarshal(raw, &cursor); err != nil {
				t.Fatal(err)
			}
			items = append(items, InboxListItem{ID: "new", Kind: "notification", At: now.Add(24 * time.Hour), Open: true})
			next := inboxPage(items, "all", cursor, 40)
			if len(next.Items) != 40 || next.Items[0].ID != fmt.Sprintf("n-%08d", n-41) {
				t.Fatalf("cursor skipped or repeated item: %+v", next.Items[0])
			}
		})
	}
	notes := []platform.Notification{
		{ID: "old", App: "monitoring", Ref: "monitoring.alert/lane-hold", At: now, Read: true},
		{ID: "latest", App: "monitoring", Ref: "monitoring.alert/lane-hold", At: now.Add(time.Second), Read: true},
		{ID: "unread", App: "monitoring", Ref: "monitoring.alert/lane-hold", At: now.Add(2 * time.Second)},
		{ID: "mention", App: "work", Category: protocol.NotificationMention, At: now},
	}
	grouped := inboxNotices(notes, nil)
	if len(grouped) != 3 || grouped[0].ID != "latest" || grouped[0].Occurrences != 2 || !grouped[1].Unread {
		t.Fatalf("unexpected groups: %+v", grouped)
	}
}
