package work

import (
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"

	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
)

func buildMessagesTestStore(t *testing.T) *records.Store {
	t.Helper()
	store := records.NewStore()
	allEntities := append(append((&Work{}).channelEntities(), messageEntities()...), pollEntities()...)
	for _, entity := range allEntities {
		info, err := records.Describe(ID, entity, func(reflect.Type) string { return "" })
		if err != nil {
			t.Fatalf("describe %s: %v", entity.Type, err)
		}
		if err := store.Install(info); err != nil {
			t.Fatalf("install %s: %v", entity.Type, err)
		}
	}
	return store
}

func putTestRow(store *records.Store, typ, id string, value any) {
	store.Lock()
	defer store.Unlock()
	et := store.Type(typ)
	if err := et.SetRow(id, &records.Row{Value: reflect.ValueOf(value)}); err != nil {
		panic(err)
	}
}

func TestMessagesReadViewsSecurityAndEphemeralTTL(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	store := buildMessagesTestStore(t)

	putTestRow(store, ChannelType, "ch-public", WorkChannel{
		Record:        platform.Record{ID: "ch-public"},
		Name:          "procurement-room",
		Kind:          "public",
		Creator:       "alice",
		Participants:  []string{"alice", "bob"},
		LastMainSeq:   2,
		LastMessageAt: now,
		LastPreview:   "Check #order/PO-1",
	})
	putTestRow(store, ChannelType, "ch-secret", WorkChannel{
		Record:        platform.Record{ID: "ch-secret"},
		Name:          "board-audit",
		Kind:          "private",
		Creator:       "alice",
		Participants:  []string{"alice"},
		LastMainSeq:   1,
		LastMessageAt: now,
	})
	putTestRow(store, ChannelMemberType, channelMemberID("ch-public", "bob"), WorkChannelMember{
		Record:      platform.Record{ID: channelMemberID("ch-public", "bob")},
		Channel:     "ch-public",
		Member:      "bob",
		Role:        "member",
		LastReadSeq: 1,
		Pinned:      true,
	})

	putTestRow(store, MessageType, "msg-1", WorkMessage{
		Record:     platform.Record{ID: "msg-1"},
		Channel:    "ch-public",
		Seq:        1,
		By:         "alice",
		At:         now.Add(-2 * time.Minute),
		Kind:       "text",
		Body:       "Initial vendor quote uploaded",
		ReplyCount: 1,
		Repliers:   []string{"bob"},
	})
	putTestRow(store, MessageType, "msg-thread-1", WorkMessage{
		Record:     platform.Record{ID: "msg-thread-1"},
		Channel:    "ch-public",
		Seq:        1,
		By:         "bob",
		At:         now.Add(-90 * time.Second),
		Kind:       "text",
		Body:       "Looks good in thread",
		ThreadRoot: "msg-1",
	})
	putTestRow(store, MessageType, "msg-2", WorkMessage{
		Record:   platform.Record{ID: "msg-2"},
		Channel:  "ch-public",
		Seq:      2,
		By:       "alice",
		At:       now.Add(-1 * time.Minute),
		Kind:     "poll",
		Body:     "@bob Approve supplier?",
		Refs:     []string{"order/PO-1", "secret/S-9"},
		Mentions: []string{"bob"},
		PollID:   "poll-1",
	})
	putTestRow(store, MessageType, "msg-secret-1", WorkMessage{
		Record:  platform.Record{ID: "msg-secret-1"},
		Channel: "ch-secret",
		Seq:     1,
		By:      "alice",
		At:      now,
		Kind:    "text",
		Body:    "Confidential margin note on PO-1",
		Refs:    []string{"order/PO-1"},
	})

	putTestRow(store, PollType, "poll-1", WorkPoll{
		Record:     platform.Record{ID: "poll-1"},
		Channel:    "ch-public",
		MessageID:  "msg-2",
		By:         "alice",
		Question:   "Approve supplier?",
		Options:    []protocol.WorkPollOption{{ID: "opt-1", Label: "Yes"}, {ID: "opt-2", Label: "No"}},
		MaxChoices: 1,
		Anonymous:  true,
		Votes:      map[string][]string{"alice": {"opt-1"}, "bob": {"opt-2"}},
	})

	hub := &EphemeralHub{buckets: map[string]map[string]ephemeralEntry{}}
	woken := []string{}
	bobSrc := MessagesSources{
		Tenant:    "t-1",
		Member:    "bob",
		Now:       now,
		Store:     store,
		Ephemeral: hub,
		People: func(ids []string) map[string]string {
			out := map[string]string{}
			for _, id := range ids {
				out[id] = "Name:" + id
			}
			return out
		},
		InspectCard: func(ref string) protocol.ObjectCardItem {
			if ref == "order/PO-1" {
				return protocol.ObjectCardItem{
					Readable: true,
					Revision: 3,
					Values:   map[string]any{"title": "PO-1", "amount": 5000},
				}
			}
			return protocol.ObjectCardItem{
				Readable: false,
				Reason:   "restricted",
				Values:   map[string]any{"leaked": "must-be-stripped"},
			}
		},
		WakeScope: func(scopes ...string) { woken = append(woken, scopes...) },
	}

	summary := bobSrc.Summary()
	if summary.UnreadChannels != 1 || summary.UnreadMentions != 1 {
		t.Fatalf("unexpected summary for bob: %+v", summary)
	}

	sidebar := bobSrc.Sidebar()
	if sidebar.SelfChannelID != "SELF-bob" || len(sidebar.Channels) != 1 || sidebar.Channels[0].ID != "ch-public" || !sidebar.Channels[0].Pinned {
		t.Fatalf("private channel leaked or sidebar malformed: %+v", sidebar)
	}

	aliceSrc := bobSrc
	aliceSrc.Member = "alice"
	if err := aliceSrc.PostEphemeral("ch-public", "typing"); err != nil {
		t.Fatalf("ephemeral typing failed: %v", err)
	}
	if !slices.Contains(woken, "channel:ch-public") {
		t.Fatalf("expected channel scope wake, got %v", woken)
	}

	stream, err := bobSrc.Stream(url.Values{"channel": {"ch-public"}})
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if len(stream.Messages) != 2 || !slices.Equal(stream.Typing, []string{"alice"}) {
		t.Fatalf("expected 2 main messages (excluding thread reply) and alice typing, got %+v", stream)
	}
	pollView := stream.Polls["poll-1"]
	if len(pollView.Options[0].Voters) != 0 || pollView.TotalVotes != 2 || !slices.Equal(pollView.MyVotes, []string{"opt-2"}) {
		t.Fatalf("anonymous poll leaked voters or miscounted: %+v", pollView)
	}

	expiredSrc := bobSrc
	expiredSrc.Now = now.Add(11 * time.Second)
	streamAfterTTL, _ := expiredSrc.Stream(url.Values{"channel": {"ch-public"}})
	if len(streamAfterTTL.Typing) != 0 {
		t.Fatalf("expected typing TTL expiry after 10s, got %v", streamAfterTTL.Typing)
	}

	threadStream, err := bobSrc.Stream(url.Values{"channel": {"ch-public"}, "thread": {"msg-1"}})
	if err != nil || len(threadStream.Messages) != 2 {
		t.Fatalf("expected root + 1 thread reply, got err=%v len=%d", err, len(threadStream.Messages))
	}

	if _, secretErr := bobSrc.Stream(url.Values{"channel": {"ch-secret"}}); secretErr == nil {
		t.Fatal("expected non-member stream read on private channel to be refused")
	}

	cards, err := bobSrc.ObjectCards([]string{"order/PO-1", "secret/S-9"})
	if err != nil {
		t.Fatalf("object cards failed: %v", err)
	}
	if !cards.Cards["order/PO-1"].Readable || cards.Cards["secret/S-9"].Readable || cards.Cards["secret/S-9"].Values != nil {
		t.Fatalf("object card redaction failed: %+v", cards.Cards)
	}

	hits, _ := bobSrc.Search(url.Values{"q": {"po-1"}})
	if len(hits) != 1 || hits[0].Channel != "ch-public" {
		t.Fatalf("search leaked private channel message or missed public hit: %+v", hits)
	}

	mentions, _ := bobSrc.RecordMentions("order/PO-1")
	if len(mentions) != 1 || mentions[0].ID != "msg-2" {
		t.Fatalf("record mentions leaked private channel citation: %+v", mentions)
	}
	aliceMentions, _ := aliceSrc.RecordMentions("order/PO-1")
	if len(aliceMentions) != 2 {
		t.Fatalf("expected alice (in both channels) to see 2 mentions, got %+v", aliceMentions)
	}

	unreadsFeed, _ := bobSrc.Feed(url.Values{"tab": {"unreads"}})
	if len(unreadsFeed.Items) != 1 || unreadsFeed.Items[0].ID != "msg-2" {
		t.Fatalf("unexpected unreads feed: %+v", unreadsFeed.Items)
	}
	threadsFeed, _ := bobSrc.Feed(url.Values{"tab": {"threads"}})
	if len(threadsFeed.Items) != 1 || threadsFeed.Items[0].ID != "msg-1" {
		t.Fatalf("unexpected threads feed: %+v", threadsFeed.Items)
	}

	putTestRow(store, ChannelType, "ch-archived", WorkChannel{
		Record:       platform.Record{ID: "ch-archived", Archived: true},
		Name:         "legacy-release",
		Kind:         "public",
		Creator:      "alice",
		Participants: []string{"alice", "bob"},
		LastMainSeq:  1,
	})
	putTestRow(store, MessageType, "msg-arch-1", WorkMessage{
		Record:  platform.Record{ID: "msg-arch-1"},
		Channel: "ch-archived",
		Seq:     1,
		By:      "alice",
		At:      now,
		Kind:    "text",
		Body:    "Archived historical specification",
	})
	if archSidebar := bobSrc.Sidebar(); slices.ContainsFunc(archSidebar.Channels, func(c protocol.ChannelNavItem) bool { return c.ID == "ch-archived" }) {
		t.Fatalf("archived channel must not appear in active sidebar: %+v", archSidebar.Channels)
	}
	archStream, archErr := bobSrc.Stream(url.Values{"channel": {"ch-archived"}})
	if archErr != nil || !archStream.Channel.Archived || len(archStream.Messages) != 1 {
		t.Fatalf("archived channel history must remain readable, got err=%v stream=%+v", archErr, archStream)
	}
	archHits, _ := bobSrc.Search(url.Values{"q": {"historical"}})
	if len(archHits) != 1 || archHits[0].Channel != "ch-archived" {
		t.Fatalf("archived channel messages must remain searchable, got %+v", archHits)
	}
	putTestRow(store, MessageType, "msg-thread-mention", WorkMessage{
		Record:     platform.Record{ID: "msg-thread-mention"},
		Channel:    "ch-public",
		Seq:        3,
		By:         "alice",
		At:         now,
		Kind:       "text",
		Body:       "@bob please verify thread item",
		ThreadRoot: "msg-1",
		Mentions:   []string{"bob"},
	})
	putTestRow(store, ChannelType, "ch-public", WorkChannel{
		Record:        platform.Record{ID: "ch-public"},
		Name:          "procurement-room",
		Kind:          "public",
		Creator:       "alice",
		Participants:  []string{"alice", "bob"},
		LastMainSeq:   3,
		LastMessageAt: now,
	})
	beforeClear := bobSrc.Summary()
	if beforeClear.UnreadMentions != 2 {
		t.Fatalf("expected main + thread @mention to count 2 unread mentions, got %+v", beforeClear)
	}
	putTestRow(store, ChannelMemberType, channelMemberID("ch-public", "bob"), WorkChannelMember{
		Record:      platform.Record{ID: channelMemberID("ch-public", "bob")},
		Channel:     "ch-public",
		Member:      "bob",
		Role:        "member",
		LastReadSeq: 3,
		Pinned:      true,
	})
	afterClear := bobSrc.Summary()
	if afterClear.UnreadChannels != 0 || afterClear.UnreadMentions != 0 {
		t.Fatalf("marking channel read at monotonic LastMainSeq must clear thread @mention unreads, got %+v", afterClear)
	}
}
