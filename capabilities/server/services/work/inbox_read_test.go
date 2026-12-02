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

func TestInboxActorProjection(t *testing.T) {
	items := []InboxListItem{
		{ID: "mention", Ref: "x/1", Kind: "notification", Note: &platform.Notification{Category: protocol.NotificationMention, Key: "mention:c1"}},
		{ID: "private", Ref: "x/2", Kind: "notification", Note: &platform.Notification{Category: protocol.NotificationMention, Key: "mention:c2", Withheld: true}},
		{ID: "question:q", Ref: QuestionType + "/q", Intent: "question", Task: &InboxItemTask{}},
		{ID: "approval", Ref: ApprovalType + "/a", Intent: "approval", Task: &InboxItemTask{}},
		{ID: "legacy", Ref: "x/3", Kind: "notification", Note: &platform.Notification{Title: "alice mentioned you"}},
	}
	calls := map[string]int{}
	source := InboxSources{Records: func(typ string, q platform.Query) (InboxRecords, *platform.Error) {
		calls[typ]++
		switch typ {
		case protocol.CommentType:
			return InboxRecords{Records: []any{protocol.RecordComment{Record: platform.Record{ID: "c1"}, Target: "x/1", By: "member-a"}, protocol.RecordComment{Record: platform.Record{ID: "c2"}, Target: "x/2", By: "private"}}}, nil
		case QuestionType:
			return InboxRecords{Records: []any{protocol.AgentQuestion{Record: platform.Record{ID: "q"}, Caller: &protocol.AICaller{Kind: "mcp", Name: "Agent"}}}}, nil
		case ApprovalType:
			return InboxRecords{Records: []any{protocol.ApprovalRequest{Record: platform.Record{ID: "a"}, Requester: "member-b"}}}, nil
		}
		return InboxRecords{}, nil
	}}
	source.enrichActors(items)
	if items[0].ActorMember != "member-a" || items[1].ActorMember != "" || items[2].ActorKind != "ai" || items[2].ActorName != "Agent" || items[3].ActorMember != "member-b" || items[4].ActorMember != "" {
		t.Fatalf("invalid actor projection: %+v", items)
	}
	if calls[protocol.CommentType] != 1 || calls[QuestionType] != 1 || calls[ApprovalType] != 1 {
		t.Fatalf("unbounded source reads: %v", calls)
	}
}
