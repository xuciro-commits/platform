package host

import (
	"context"
	"encoding/json"
	"net/http"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/work"
	"slices"
	"time"
)

func (t *Tenant) messageSources(store *records.Store, m platform.Member, now time.Time) work.MessagesSources {
	origin := t
	if t.readOrigin != nil {
		origin = t.readOrigin
	}
	return work.MessagesSources{
		Tenant: t.ID, Member: m.ID, Now: now, Store: store,
		MemberName: t.IdentityProfile.MemberDisplayName,
		Directory:  func() []protocol.MessageMemberEntry { return t.IdentityProfile.MessageDirectory(now) },
		InOrgUnit: func(id, unit string) bool {
			return t.Directory != nil && unit != "" && slices.Contains(t.Directory.Units("member:"+id, "", now.UTC().Format(time.DateOnly)), unit)
		},
		InspectCard: func(ref string) protocol.ObjectCardItem {
			return t.objectOwner(store).InspectObjectCard(m, ref, now, t.recordVerdicts(m, now, nil))
		},
		SearchSQL: t.SearchWorkMessages,
		WakeScope: origin.operationsChanged,
	}
}

func (t *Tenant) authedMessages(m platform.Member, now time.Time) work.AuthedMessages {
	m = t.authorizationMember(m)
	return t.messageSources(t.Projection, m, now).Guarded(t.Admits(m), t.mayCallRead(m, "messages"))
}

func (t *Tenant) inboxSources(m platform.Member, now time.Time, lang string) work.InboxSources {
	m = t.authorizationMember(m)
	return work.InboxSources{
		Member: m.ID, Now: now, Location: t.IdentityProfile.Location(m.ID), Store: t.Projection, ForModel: m.AIContext,
		Read:     func(name string) (any, *platform.Error) { return t.read(m, name) },
		Entities: func() []platform.RecordTypeInfo { return t.Entities(m) },
		Readable: func(ref string) bool { return t.readableIn(t.Projection, m, ref, now) },
		Roles:    m.RolesIn,
		Say:      func(s string) string { return t.i18n.Say(lang, s) },
		Records: func(typ string, q platform.Query) (work.InboxRecords, *platform.Error) {
			page, err := t.objectOwner(t.Projection).RecordsFrom(t.Projection, m, typ, q, now)
			return work.InboxRecords{Records: page.Records, Total: page.Total}, err
		},
	}
}

func (t *Tenant) QueryModelWork(m platform.Member, limit int, cursor string, now time.Time) (json.RawMessage, *platform.Error) {
	m.AIContext = true
	return recordRead(t, context.Background(), func(t *Tenant) (json.RawMessage, *platform.Error) {
		return t.inboxSources(m, now, t.Language(m, nil)).ModelPage(m.InScope("inbox") && t.mayCallRead(m, "inbox"), limit, cursor)
	})
}

func (h *Host) routesInbox(rt *routes) {
	rt.recordRead(transport.Route{Pattern: "GET /v1/inbox/summary", Summary: "Unread notification count for the caller", Answer: work.InboxSummary{}}, transport.Answering(func(_ *http.Request, m platform.Member, t *Tenant) (work.InboxSummary, *platform.Error) {
		m = t.authorizationMember(m)
		return t.inboxSources(m, h.Now(), "").Summary(t.Admits(m), t.mayCallRead(m, "notifications"), t.Notices.ForMember(m.ID))
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/inbox/items", Summary: "Unified authorized inbox. To-dos are sorted by deadline; other tabs newest first.", Answer: work.InboxListPage{}, Query: []transport.Param{{Name: "tab", Description: "all, todo, available, mentions, notifications, alerts, closed or routing"}, {Name: "app", Description: "To-do scope: tasks sourced from this application and duties owned by it"}, {Name: "object", Description: "To-do scope: repeat exact object type to also include related work before pagination"}, {Name: "limit", Description: "1-100, default 40"}, {Name: "cursor", Description: "opaque cursor from the previous page"}, {Name: "unread", Description: "1 to filter unread items"}, {Name: "q", Description: "case-insensitive search query"}, {Name: "item", Description: "exact authorized kind:id; independent of page and tab"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (work.InboxListPage, *platform.Error) {
		return t.inboxSources(m, h.Now(), t.Language(m, r)).Page(r.URL.Query())
	}))
	work.RegisterMessageRoutes(func(p, s string, b, a any, q [][2]string, fn func(*http.Request, work.AuthedMessages) (any, *platform.Error)) {
		rt.recordRead(transport.Route{Pattern: p, Summary: s, Body: b, Answer: a, Query: transport.Params(q)}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (any, *platform.Error) {
			return fn(r, t.authedMessages(m, h.Now()))
		}))
	})
	rt.handle(transport.Route{Pattern: "/v1/voice/", Summary: "My phone lines, pairing and device credentials"}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		work.VoiceHTTP(w, r, t.ID, m.ID, m.Roles["platform"] == "admin")
	})
}
