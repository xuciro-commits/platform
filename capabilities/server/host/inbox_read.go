package host

import (
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/work"
	"time"
)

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
		m = t.authorizationMember(m)
		now, lang := h.Now(), t.Language(m, r)
		return (work.InboxSources{Member: m.ID, Today: now.In(t.IdentityProfile.Location(m.ID)).Format(time.DateOnly), Now: now, Store: t.Projection, Read: func(name string) (any, *platform.Error) { return t.read(m, name) }, Entities: func() []platform.RecordTypeInfo { return t.Entities(m) }, Say: func(s string) string { return t.i18n.Say(lang, s) }, Records: func(typ string, q platform.Query) (work.InboxRecords, *platform.Error) {
			page, err := t.objectOwner(t.Projection).RecordsFrom(t.Projection, m, typ, q, now)
			return work.InboxRecords{Records: page.Records, Total: page.Total}, err
		}}).Page(r.URL.Query())
	}))
}
