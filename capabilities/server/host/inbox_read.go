package host

import (
	"context"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/objects"
	"platformserver/services/work"
	"slices"
	"time"
)

func (t *Tenant) messageSources(store *records.Store, m platform.Member, now time.Time) work.MessagesSources {
	m = t.authorizationMember(m)
	return work.MessagesSources{
		Tenant: t.ID, Member: m.ID, Now: now, Store: store,
		People: func(ids []string) map[string]string {
			return work.BuildPeopleMap(ids, t.IdentityProfile.MemberDisplayName)
		},
		Directory: func() []protocol.MessageMemberEntry { return t.IdentityProfile.MessageDirectory(now) },
		InOrgUnit: func(id, unit string) bool {
			return t.Directory != nil && unit != "" && slices.Contains(t.Directory.Units("member:"+id, "", now.UTC().Format(time.DateOnly)), unit)
		},
		InspectCard: func(ref string) protocol.ObjectCardItem {
			return t.objectOwner(store).InspectObjectCard(m, ref, now, func(typ, id string) []objects.RecordAction {
				if info, ok := t.Entity(typ); ok {
					return actions.RecordActions(t.App(info.App), t.objectCaller(m, info.App), typ, id, now, t.Entity, func(s string) string { return s }, t.DataOwner().Matched)
				}
				return nil
			})
		},
		SearchSQL: func(ch []string, q string, f bool, lim int) ([]string, bool) {
			if t.SearchWorkMessages == nil {
				return nil, false
			}
			return t.SearchWorkMessages(context.Background(), ch, q, f, lim)
		},
		WakeScope: func(scopes ...string) {
			o := t
			if o.readOrigin != nil {
				o = o.readOrigin
			}
			for _, sc := range scopes {
				o.markChanged(false, sc)
			}
		},
	}
}

func (t *Tenant) authedMessages(m platform.Member, now time.Time) work.AuthedMessages {
	m = t.authorizationMember(m)
	src, err := t.messageSources(t.Projection, m, now).Guarded(func() *platform.Error { return t.Admits(m) }, t.mayCallRead(m, "messages"))
	return work.AuthedMessages{Src: src, Err: err}
}

func (h *Host) routesInbox(rt *routes) {
	rt.recordRead(transport.Route{Pattern: "GET /v1/inbox/summary", Summary: "Unread notification count for the caller", Answer: work.InboxSummary{}}, transport.Answering(func(_ *http.Request, m platform.Member, t *Tenant) (work.InboxSummary, *platform.Error) {
		m = t.authorizationMember(m)
		if err := t.Admits(m); err != nil {
			return work.InboxSummary{}, err
		}
		if !t.mayCallRead(m, "notifications") {
			return work.InboxSummary{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
		return work.SummaryFor(t.Projection, m.ID, t.Notices.ForMember(m.ID), h.Now()), nil
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/inbox/items", Summary: "Unified authorized inbox, newest first; read operational notices grouped", Answer: work.InboxListPage{}, Query: []transport.Param{{Name: "tab", Description: "all, todo, mentions, notifications, alerts or closed"}, {Name: "limit", Description: "1-100, default 40"}, {Name: "cursor", Description: "opaque cursor from the previous page"}, {Name: "unread", Description: "1 to filter unread items"}, {Name: "q", Description: "case-insensitive search query"}, {Name: "item", Description: "exact authorized kind:id; independent of page and tab"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (work.InboxListPage, *platform.Error) {
		m, now, lang := t.authorizationMember(m), h.Now(), t.Language(m, r)
		return (work.InboxSources{Member: m.ID, Today: now.In(t.IdentityProfile.Location(m.ID)).Format(time.DateOnly), Now: now, Store: t.Projection, Read: func(name string) (any, *platform.Error) { return t.read(m, name) }, Entities: func() []platform.RecordTypeInfo { return t.Entities(m) }, Say: func(s string) string { return t.i18n.Say(lang, s) }, Records: func(typ string, q platform.Query) (work.InboxRecords, *platform.Error) {
			page, err := t.objectOwner(t.Projection).RecordsFrom(t.Projection, m, typ, q, now)
			return work.InboxRecords{Records: page.Records, Total: page.Total}, err
		}}).Page(r.URL.Query())
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/messages/summary", Summary: "Unread channel, direct and mention counts", Answer: protocol.MessagesSummaryView{}}, transport.Answering(func(_ *http.Request, m platform.Member, t *Tenant) (protocol.MessagesSummaryView, *platform.Error) {
		return t.authedMessages(m, h.Now()).SummaryRead()
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/messages/sidebar", Summary: "Authorized channels, direct conversations and self notes", Answer: protocol.MessagesSidebarView{}}, transport.Answering(func(_ *http.Request, m platform.Member, t *Tenant) (protocol.MessagesSidebarView, *platform.Error) {
		return t.authedMessages(m, h.Now()).SidebarRead()
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/messages/stream", Summary: "Paginated messages, polls and typing indicators", Answer: protocol.MessageStreamView{}, Query: []transport.Param{{Name: "channel", Description: "Channel ID"}, {Name: "thread", Description: "Thread root ID"}, {Name: "before", Description: "Cursor seq"}, {Name: "after", Description: "Cursor seq"}, {Name: "limit", Description: "1-200"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (protocol.MessageStreamView, *platform.Error) {
		return t.authedMessages(m, h.Now()).StreamRead(r.URL.Query())
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/messages/feed", Summary: "Aggregated unreads or active threads", Answer: protocol.MessageFeedPage{}, Query: []transport.Param{{Name: "tab", Description: "unreads or threads"}, {Name: "cursor", Description: "Opaque cursor"}, {Name: "limit", Description: "1-100"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (protocol.MessageFeedPage, *platform.Error) {
		return t.authedMessages(m, h.Now()).FeedRead(r.URL.Query())
	}))
	rt.recordRead(transport.Route{Pattern: "POST /v1/messages/object-cards", Summary: "Resolve live business object cards per viewer authorization", Body: work.ObjectCardsRequest{}, Answer: protocol.ObjectCardsAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		req, ok := transport.DecodeOne[work.ObjectCardsRequest](w, r, 64<<10)
		ans, err := t.authedMessages(m, h.Now()).ObjectCardsRead(req, ok)
		transport.Answer(w, ans, err)
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/messages/search", Summary: "Search messages across readable channels", Answer: []protocol.MessageSearchHit{}, Query: []transport.Param{{Name: "q", Description: "Query"}, {Name: "channel", Description: "Channel ID"}, {Name: "files", Description: "1 for files"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) ([]protocol.MessageSearchHit, *platform.Error) {
		return t.authedMessages(m, h.Now()).SearchRead(r.URL.Query())
	}))
	rt.recordRead(transport.Route{Pattern: "POST /v1/messages/ephemeral", Summary: "Publish non-journaled typing or viewing signal", Body: work.EphemeralRequest{}, Answer: map[string]bool{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		req, ok := transport.DecodeOne[work.EphemeralRequest](w, r, 4<<10)
		ans, err := t.authedMessages(m, h.Now()).EphemeralWrite(req, ok)
		transport.Answer(w, ans, err)
	})
}
