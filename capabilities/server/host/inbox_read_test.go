package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/work"
)

func TestInboxHTTPMemberScopeAndSummary(t *testing.T) {
	const tenant = "inbox-pages"
	live := newInvariantTenantReplayWithApps(t, tenant, []platform.Service{work.New(tenant, actions.NewAuthority)},
		protocol.Seat{Subjects: []string{"other"}, Member: platform.Member{ID: "other"}})
	for i := 0; i < 101; i++ {
		live.Notices.Post(platform.Notification{App: "platform", Title: fmt.Sprint(i), At: invariantClock.Add(time.Duration(i) * time.Second)}, "builder")
	}
	live.Notices.Post(platform.Notification{App: "platform", Title: "other-private", At: invariantClock}, "other")
	seedInvariantProject(t, live)
	_, handler := observationHost(live.Tenant)
	get := func(path string) []byte {
		t.Helper()
		r := observationRequest(t, handler, tenant, observationToken(tenant, "builder"), path, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, r.Code, r.Body.String())
		}
		return r.Body.Bytes()
	}
	var summary work.InboxSummary
	if err := json.Unmarshal(get("/v1/inbox/summary"), &summary); err != nil || summary.Unread != 101 {
		t.Fatalf("summary: %+v %v", summary, err)
	}
	var page work.InboxListPage
	if err := json.Unmarshal(get("/v1/inbox/items?tab=notifications&limit=40"), &page); err != nil || len(page.Items) != 40 || page.NextCursor == "" {
		t.Fatalf("first page: %+v %v", page, err)
	}
	seen := map[string]bool{}
	for {
		for _, item := range page.Items {
			if item.Note == nil || item.Note.Member != "builder" || seen[item.ID] {
				t.Fatalf("scope/duplicate: %+v", item)
			}
			seen[item.ID] = true
		}
		if page.NextCursor == "" {
			break
		}
		cursor := page.NextCursor
		page = work.InboxListPage{}
		if err := json.Unmarshal(get("/v1/inbox/items?tab=notifications&limit=40&cursor="+cursor), &page); err != nil {
			t.Fatal(err)
		}
	}
	var single work.InboxListPage
	if err := json.Unmarshal(get("/v1/inbox/items?item=notification:n-1"), &single); err != nil || len(single.Items) != 1 || single.Items[0].ID != "n-1" {
		t.Fatalf("direct read: %+v %v", single, err)
	}
	denied := observationRequest(t, handler, tenant, observationToken(tenant, "builder"), "/v1/inbox/items?item=notification:n-102", nil)
	if denied.Code != http.StatusNotFound {
		t.Fatalf("foreign direct item: %d", denied.Code)
	}
	if len(seen) != 101 {
		t.Fatalf("got %d notices", len(seen))
	}
}
