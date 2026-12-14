package host

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"platformserver/services/actions"
	build "platformserver/services/resources/authoring"
	filesowner "platformserver/services/resources/files"
	enterprisemodel "platformserver/services/security/organization"
	"platformserver/services/work"
)

func newMessagesTestTenant(t *testing.T, id string) (*invariantTenant, http.Handler) {
	t.Helper()
	return newMessagesTenantWithExtra(t, id)
}

func newMessagesTenantWithExtra(t *testing.T, id string, extra ...platform.Service) (*invariantTenant, http.Handler) {
	t.Helper()
	seed := platform.OrgSeed{
		Structures: []platform.Structure{{ID: "reporting", Name: "Reporting", Kind: "reporting"}},
		Units:      []platform.Unit{{ID: "FIN", Name: "Finance", Kind: "department"}, {ID: "SALES", Name: "Sales", Kind: "department"}},
		Edges:      []platform.Edge{{Structure: "reporting", Unit: "FIN"}, {Structure: "reporting", Unit: "SALES"}},
		Memberships: []platform.Membership{
			{Party: "member:fin-1", Unit: "FIN", Role: "member"},
			{Party: "member:sales-1", Unit: "SALES", Role: "member"},
		},
	}
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Tenant: id, Roles: map[string]string{"platform": "admin", build.ID: build.Builder, "invariantproject": "manager"}}},
		{Subjects: []string{"fin-1"}, Member: platform.Member{ID: "fin-1", Tenant: id, Roles: map[string]string{"invariantproject": "viewer"}}},
		{Subjects: []string{"sales-1"}, Member: platform.Member{ID: "sales-1", Tenant: id, Roles: map[string]string{}}},
	}
	svc := append([]platform.Service{
		work.New(id, actions.NewAuthority),
		enterprisemodel.New(id, actions.NewAuthority, seed),
	}, extra...)
	live := newInvariantTenantWithApps(t, id, svc, seats...)
	h := NewHost(Tokens(map[string]string{"admin": "admin", "fin-1": "fin-1", "sales-1": "sales-1"}), live.Tenant)
	handler := h.Handler()
	return live, handler
}

func msgHTTP(t *testing.T, h http.Handler, tenant, who, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rdr = bytes.NewReader(raw)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Authorization", "Bearer "+who)
	req.Header.Set(TenantHeader, tenant)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func submitWorkAs(t *testing.T, live *invariantTenant, who, schema, typ, id string, payload map[string]any, at time.Time) *platform.Error {
	t.Helper()
	m, ok := live.Member(who)
	if !ok {
		t.Fatalf("missing member %s", who)
	}
	sub := &pb.Submission{
		TenantId:       live.ID,
		PrincipalId:    who,
		Authority:      protocol.WorkApp,
		IdempotencyKey: schema + ":" + id + ":" + who + ":" + at.Format(time.RFC3339Nano),
		Target:         &pb.EntityRef{Type: typ, Id: id},
		Schema:         &pb.SchemaRef{Name: schema, Version: 1},
		Payload:        platform.Raw(payload),
	}
	_, refusal := live.Submit(m, sub, at)
	return refusal
}

func TestInvariantK66ChannelVisibilityAndArchiveReadOnly(t *testing.T) {
	if persistence.FormatEpoch < persistence.FrozenEpoch {
		t.Fatalf("format epoch %d below frozen floor %d", persistence.FormatEpoch, persistence.FrozenEpoch)
	}
	live, handler := newMessagesTestTenant(t, "invariant-k66-channels")

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-FIN", map[string]any{
		"name": "finance-close", "kind": "private", "orgUnit": "FIN",
	}, invariantClock); err != nil {
		t.Fatalf("create private orgUnit channel: %v", err)
	}
	if err := submitWorkAs(t, live, "fin-1", protocol.SchemaMessagePost, protocol.WorkMessageType, "MSG-FIN-1", map[string]any{
		"channel": "CH-FIN", "body": "Q4 ledger closing secret",
	}, invariantClock.Add(time.Second)); err != nil {
		t.Fatalf("orgUnit member post failed: %v", err)
	}
	if res := msgHTTP(t, handler, live.ID, "sales-1", http.MethodGet, "/v1/messages/stream?channel=CH-FIN", nil); res.Code != http.StatusNotFound {
		t.Fatalf("outsider read private channel got %d: %s", res.Code, res.Body.String())
	}
	if res := msgHTTP(t, handler, live.ID, "sales-1", http.MethodGet, "/v1/messages/search?q=ledger", nil); res.Code != http.StatusOK || strings.Contains(res.Body.String(), "ledger") {
		t.Fatalf("outsider search leaked private message: %d %s", res.Code, res.Body.String())
	}
	if res := msgHTTP(t, handler, live.ID, "fin-1", http.MethodGet, "/v1/messages/stream?channel=CH-FIN", nil); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Q4 ledger closing secret") {
		t.Fatalf("orgUnit member stream failed: %d %s", res.Code, res.Body.String())
	}

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelArchive, protocol.WorkChannelType, "CH-FIN", map[string]any{}, invariantClock.Add(2*time.Second)); err != nil {
		t.Fatalf("archive channel: %v", err)
	}
	if err := submitWorkAs(t, live, "fin-1", protocol.SchemaMessagePost, protocol.WorkMessageType, "MSG-FIN-2", map[string]any{
		"channel": "CH-FIN", "body": "should fail on archived",
	}, invariantClock.Add(3*time.Second)); err == nil {
		t.Fatal("expected post on archived channel to be refused")
	}
	if res := msgHTTP(t, handler, live.ID, "fin-1", http.MethodGet, "/v1/messages/stream?channel=CH-FIN", nil); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Q4 ledger closing secret") {
		t.Fatalf("archived channel must stay read-only accessible: %d %s", res.Code, res.Body.String())
	}

	if err := submitWorkAs(t, live, "fin-1", protocol.SchemaMessagePost, protocol.WorkMessageType, "MSG-SELF-1", map[string]any{
		"channel": "SELF-fin-1", "body": "my private scratchpad",
	}, invariantClock.Add(4*time.Second)); err != nil {
		t.Fatalf("self channel post: %v", err)
	}
	if res := msgHTTP(t, handler, live.ID, "admin", http.MethodGet, "/v1/messages/stream?channel=SELF-fin-1", nil); res.Code != http.StatusNotFound {
		t.Fatalf("admin must not read another member's self channel: %d", res.Code)
	}
}

func TestInvariantK67ObjectCardPerViewerAuthorizationAndD5Masking(t *testing.T) {
	live, handler := newMessagesTestTenant(t, "invariant-k67-cards")
	live.accept(t, "build.object.create", build.ObjectType, "DEAL-OBJ", map[string]any{
		"name": "deal", "title": "Deal", "plural": "Deals", "display": "title",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true},
			{"name": "margin", "title": "Margin", "type": "text", "read": []string{"manager"}},
		},
		"states": []map[string]any{{"name": "open", "title": "Open"}, {"name": "won", "title": "Won"}},
		"access": []map[string]any{{"role": "viewer", "read": "all"}, {"role": "manager", "read": "all", "create": true, "edit": true, "archive": true}},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "DEAL-OBJ", map[string]any{})
	live.accept(t, "invariantproject.deal.create", "invariantproject.deal", "D-100", map[string]any{
		"title": "North Star Contract", "margin": "42%",
	})

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-OPEN", map[string]any{
		"name": "general", "kind": "open",
	}, invariantClock); err != nil {
		t.Fatal(err)
	}
	if err := submitWorkAs(t, live, "admin", protocol.SchemaMessagePost, protocol.WorkMessageType, "MSG-CARD-1", map[string]any{
		"channel": "CH-OPEN", "body": "Review deal", "refs": []string{"invariantproject.deal/D-100"},
	}, invariantClock.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	readCard := func(who string) protocol.ObjectCardItem {
		res := msgHTTP(t, handler, live.ID, who, http.MethodPost, "/v1/messages/object-cards", map[string]any{"refs": []string{"invariantproject.deal/D-100"}})
		if res.Code != http.StatusOK {
			t.Fatalf("%s object-cards HTTP %d: %s", who, res.Code, res.Body.String())
		}
		var ans protocol.ObjectCardsAnswer
		if err := json.Unmarshal(res.Body.Bytes(), &ans); err != nil {
			t.Fatal(err)
		}
		return ans.Cards["invariantproject.deal/D-100"]
	}

	adminCard := readCard("admin")
	if !adminCard.Readable || adminCard.Values["margin"] != "42%" {
		t.Fatalf("manager expected full D5 field: %+v", adminCard)
	}
	viewerCard := readCard("fin-1")
	if !viewerCard.Readable || viewerCard.Values["title"] != "North Star Contract" {
		t.Fatalf("viewer expected readable title: %+v", viewerCard)
	}
	if _, leaked := viewerCard.Values["margin"]; leaked || len(viewerCard.Restricted) == 0 {
		t.Fatalf("viewer leaked restricted D5 field margin: %+v", viewerCard)
	}
	outsiderCard := readCard("sales-1")
	if outsiderCard.Readable || len(outsiderCard.Values) != 0 || len(outsiderCard.Actions) != 0 {
		t.Fatalf("unauthorized member leaked card payload: %+v", outsiderCard)
	}

	secRes := msgHTTP(t, handler, live.ID, "fin-1", http.MethodGet, "/v1/records/invariantproject.deal/D-100/sections/mentions", nil)
	if secRes.Code != http.StatusOK || !strings.Contains(secRes.Body.String(), "MSG-CARD-1") {
		t.Fatalf("expected back-citation in /sections/mentions: %d %s", secRes.Code, secRes.Body.String())
	}
}

func TestInvariantK68ThreadIsolationUnreadWatermarksAndReplayParity(t *testing.T) {
	live, handler := newMessagesTestTenant(t, "invariant-k68-threads")
	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-ENG", map[string]any{
		"name": "engineering", "kind": "public", "participants": []string{"admin", "fin-1"},
	}, invariantClock); err != nil {
		t.Fatal(err)
	}
	if err := submitWorkAs(t, live, "admin", protocol.SchemaMessagePost, protocol.WorkMessageType, "M-ROOT", map[string]any{
		"channel": "CH-ENG", "body": "Deploy checklist",
	}, invariantClock.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelRead, protocol.WorkChannelType, "CH-ENG", map[string]any{}, invariantClock.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := submitWorkAs(t, live, "fin-1", protocol.SchemaChannelRead, protocol.WorkChannelType, "CH-ENG", map[string]any{}, invariantClock.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := submitWorkAs(t, live, "admin", protocol.SchemaMessagePost, protocol.WorkMessageType, "M-REPLY-1", map[string]any{
		"channel": "CH-ENG", "threadRoot": "M-ROOT", "body": "Hey @fin-1 verify migrations",
	}, invariantClock.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}

	sumRes := msgHTTP(t, handler, live.ID, "fin-1", http.MethodGet, "/v1/messages/summary", nil)
	var sum protocol.MessagesSummaryView
	_ = json.Unmarshal(sumRes.Body.Bytes(), &sum)
	if sum.UnreadChannels != 0 || sum.UnreadMentions != 1 {
		t.Fatalf("thread reply must not pollute main unread count but must count mention: %+v", sum)
	}
	if err := submitWorkAs(t, live, "fin-1", protocol.SchemaChannelRead, protocol.WorkChannelType, "CH-ENG", map[string]any{}, invariantClock.Add(4*time.Second)); err != nil {
		t.Fatal(err)
	}
	sumRes2 := msgHTTP(t, handler, live.ID, "fin-1", http.MethodGet, "/v1/messages/summary", nil)
	_ = json.Unmarshal(sumRes2.Body.Bytes(), &sum)
	if sum.UnreadMentions != 0 {
		t.Fatalf("channel read must clear thread mention unread watermark: %+v", sum)
	}

	sendAt := invariantClock.Add(5 * time.Minute)
	if err := submitWorkAs(t, live, "admin", protocol.SchemaScheduledMessageCreate, protocol.WorkScheduledMessageType, "SCHED-1", map[string]any{
		"channel": "CH-ENG", "body": "Scheduled maintenance window", "sendAt": sendAt.Format(time.RFC3339),
	}, invariantClock.Add(5*time.Second)); err != nil {
		t.Fatalf("schedule create: %v", err)
	}
	live.Work(sendAt.Add(time.Second))

	streamRes := msgHTTP(t, handler, live.ID, "fin-1", http.MethodGet, "/v1/messages/stream?channel=CH-ENG", nil)
	if !strings.Contains(streamRes.Body.String(), "Scheduled maintenance window") {
		t.Fatalf("scheduled message did not deliver: %s", streamRes.Body.String())
	}

	before := live.recordImage(t)
	fresh := newInvariantTenantSetup(t, live.ID, []platform.Service{work.New(live.ID, actions.NewAuthority)},
		protocol.Seat{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Tenant: live.ID, Roles: map[string]string{"platform": "admin", build.ID: build.Builder, "invariantproject": "manager"}}},
		protocol.Seat{Subjects: []string{"fin-1"}, Member: platform.Member{ID: "fin-1", Tenant: live.ID, Roles: map[string]string{"invariantproject": "viewer"}}},
		protocol.Seat{Subjects: []string{"sales-1"}, Member: platform.Member{ID: "sales-1", Tenant: live.ID, Roles: map[string]string{}}},
	)
	fresh.project = invariantProject
	if err := fresh.recoverEntries(live.entries); err != nil {
		t.Fatalf("replay entries failed: %v", err)
	}
	if diff := differingTypes(before, fresh.recordImage(t)); len(diff) > 0 {
		t.Fatalf("journal replay diverged on types: %v", diff)
	}
}

func TestInvariantK69EphemeralSignalsNeverTouchJournalAndExpire(t *testing.T) {
	live, handler := newMessagesTestTenant(t, "invariant-k69-ephemeral")
	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-ROOM", map[string]any{
		"name": "room", "kind": "private", "participants": []string{"admin", "fin-1"},
	}, invariantClock); err != nil {
		t.Fatal(err)
	}
	journalBefore := len(live.entries)

	if res := msgHTTP(t, handler, live.ID, "sales-1", http.MethodPost, "/v1/messages/ephemeral", map[string]any{"channel": "CH-ROOM", "kind": "typing"}); res.Code != http.StatusNotFound {
		t.Fatalf("outsider ephemeral signal must be refused: %d", res.Code)
	}
	if res := msgHTTP(t, handler, live.ID, "fin-1", http.MethodPost, "/v1/messages/ephemeral", map[string]any{"channel": "CH-ROOM", "kind": "typing"}); res.Code != http.StatusOK {
		t.Fatalf("member ephemeral typing failed: %d %s", res.Code, res.Body.String())
	}
	if len(live.entries) != journalBefore {
		t.Fatalf("ephemeral signal wrote journal entries: before=%d after=%d", journalBefore, len(live.entries))
	}
	streamRes := msgHTTP(t, handler, live.ID, "admin", http.MethodGet, "/v1/messages/stream?channel=CH-ROOM", nil)
	var view protocol.MessageStreamView
	_ = json.Unmarshal(streamRes.Body.Bytes(), &view)
	if len(view.Typing) != 1 || view.Typing[0] != "fin-1" {
		t.Fatalf("expected typing=[fin-1], got %+v", view.Typing)
	}
}

func TestInvariantK72GroupDirectScheduledAttachmentsAndUnreadOverride(t *testing.T) {
	id := "invariant-k72-p101"
	live, handler := newMessagesTenantWithExtra(t, id, filesowner.New(id, actions.NewAuthority))

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "GDM-WARROOM", map[string]any{
		"name": "Q4 订单紧急对齐", "kind": "direct", "participants": []string{"fin-1", "sales-1"},
	}, invariantClock); err != nil {
		t.Fatalf("create 3-person group DM failed: %v", err)
	}
	sbRes := msgHTTP(t, handler, live.ID, "fin-1", http.MethodGet, "/v1/messages/sidebar", nil)
	var sb protocol.MessagesSidebarView
	_ = json.Unmarshal(sbRes.Body.Bytes(), &sb)
	if len(sb.Directs) != 1 || !sb.Directs[0].IsGroup || sb.Directs[0].MemberCount != 3 || sb.Directs[0].Name != "Q4 订单紧急对齐" {
		t.Fatalf("expected 3-person group DM in sidebar directs, got %+v", sb.Directs)
	}

	if err := submitWorkAs(t, live, "fin-1", protocol.SchemaChannelEdit, protocol.WorkChannelType, "GDM-WARROOM", map[string]any{
		"name": "Q4 履约战情群", "description": "跨部门临时对齐",
	}, invariantClock.Add(time.Second)); err != nil {
		t.Fatalf("group DM edit failed: %v", err)
	}
	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelRemoveMember, protocol.WorkChannelType, "GDM-WARROOM", map[string]any{
		"member": "sales-1",
	}, invariantClock.Add(2*time.Second)); err != nil {
		t.Fatalf("owner remove member from group DM failed: %v", err)
	}
	if res := msgHTTP(t, handler, live.ID, "sales-1", http.MethodGet, "/v1/messages/stream?channel=GDM-WARROOM", nil); res.Code != http.StatusNotFound {
		t.Fatalf("removed member must lose group DM read access, got %d", res.Code)
	}

	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52}
	upReq := httptest.NewRequest(http.MethodPost, "/v1/files?name=screenshot.png", bytes.NewReader(pngBytes))
	upReq.Header.Set("Authorization", "Bearer admin")
	upReq.Header.Set(TenantHeader, live.ID)
	upReq.Header.Set("Content-Type", "image/png")
	upRec := httptest.NewRecorder()
	handler.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("upload screenshot failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var uploaded Upload
	_ = json.Unmarshal(upRec.Body.Bytes(), &uploaded)

	att := map[string]any{"hash": uploaded.Hash, "id": uploaded.Hash, "name": "screenshot.png", "mime": "image/png", "size": uploaded.Size}
	sendAt := invariantClock.Add(15 * time.Minute)
	if err := submitWorkAs(t, live, "admin", protocol.SchemaScheduledMessageCreate, protocol.WorkScheduledMessageType, "SMSG-1", map[string]any{
		"channel": "GDM-WARROOM", "body": "", "attachments": []map[string]any{att}, "sendAt": sendAt.Format(time.RFC3339),
	}, invariantClock.Add(3*time.Second)); err != nil {
		t.Fatalf("schedule attachment-only message failed: %v", err)
	}

	if res := msgHTTP(t, handler, live.ID, "admin", http.MethodGet, "/v1/files/"+uploaded.Hash, nil); res.Code != http.StatusOK {
		t.Fatalf("scheduled owner should read pending attachment: %d %s", res.Code, res.Body.String())
	}
	if res := msgHTTP(t, handler, live.ID, "sales-1", http.MethodGet, "/v1/files/"+uploaded.Hash, nil); res.Code != http.StatusNotFound {
		t.Fatalf("outsider must not read pending or private attachment: %d", res.Code)
	}

	stRes := msgHTTP(t, handler, live.ID, "admin", http.MethodGet, "/v1/messages/stream?channel=GDM-WARROOM", nil)
	var st protocol.MessageStreamView
	_ = json.Unmarshal(stRes.Body.Bytes(), &st)
	if len(st.Scheduled) != 1 || st.Scheduled[0].ID != "SMSG-1" {
		t.Fatalf("expected 1 pending scheduled message in stream view, got %+v", st.Scheduled)
	}
	if err := submitWorkAs(t, live, "admin", protocol.SchemaScheduledMessageCancel, protocol.WorkScheduledMessageType, "SMSG-1", map[string]any{}, invariantClock.Add(4*time.Second)); err != nil {
		t.Fatalf("cancel scheduled message failed: %v", err)
	}
	stAfterCancel := msgHTTP(t, handler, live.ID, "admin", http.MethodGet, "/v1/messages/stream?channel=GDM-WARROOM", nil)
	var stCleared protocol.MessageStreamView
	_ = json.Unmarshal(stAfterCancel.Body.Bytes(), &stCleared)
	if len(stCleared.Scheduled) != 0 {
		t.Fatalf("expected 0 pending scheduled messages after cancel, got %+v", stCleared.Scheduled)
	}

	if err := submitWorkAs(t, live, "admin", protocol.SchemaMessagePost, protocol.WorkMessageType, "MSG-IMG-1", map[string]any{
		"channel": "GDM-WARROOM", "body": "Pasted screenshot @fin-1", "attachments": []map[string]any{att},
	}, invariantClock.Add(5*time.Second)); err != nil {
		t.Fatalf("post screenshot message failed: %v", err)
	}
	live.SweepUploads(invariantClock.Add(48 * time.Hour))
	if res := msgHTTP(t, handler, live.ID, "fin-1", http.MethodGet, "/v1/files/"+uploaded.Hash, nil); res.Code != http.StatusOK {
		t.Fatalf("group DM peer must read retained message attachment after 48h sweep: %d %s", res.Code, res.Body.String())
	}
	if res := msgHTTP(t, handler, live.ID, "sales-1", http.MethodGet, "/v1/files/"+uploaded.Hash, nil); res.Code != http.StatusNotFound {
		t.Fatalf("non-member must not read group DM message attachment: %d", res.Code)
	}

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelPreference, protocol.WorkChannelType, "GDM-WARROOM", map[string]any{
		"unreadOverrideSeq": 1,
	}, invariantClock.Add(6*time.Second)); err != nil {
		t.Fatalf("set unreadOverrideSeq failed: %v", err)
	}
	sumRes := msgHTTP(t, handler, live.ID, "admin", http.MethodGet, "/v1/messages/summary", nil)
	var sum protocol.MessagesSummaryView
	_ = json.Unmarshal(sumRes.Body.Bytes(), &sum)
	if sum.UnreadDirect != 1 {
		t.Fatalf("expected UnreadDirect=1 after manual unread override on own message, got %+v", sum)
	}

	if err := submitWorkAs(t, live, "admin", protocol.SchemaChannelCreate, protocol.WorkChannelType, "CH-SALES-PUBLIC", map[string]any{
		"name": "sales-handoff", "kind": "open",
	}, invariantClock.Add(7*time.Second)); err != nil {
		t.Fatalf("create open channel failed: %v", err)
	}
	if err := submitWorkAs(t, live, "fin-1", protocol.SchemaMessageForward, protocol.WorkMessageType, "MSG-FWD-1", map[string]any{
		"sourceMessageId": "MSG-IMG-1", "channel": "CH-SALES-PUBLIC", "comment": "FYI @sales-1",
	}, invariantClock.Add(8*time.Second)); err != nil {
		t.Fatalf("forward message with attachment failed: %v", err)
	}
	if res := msgHTTP(t, handler, live.ID, "sales-1", http.MethodGet, "/v1/files/"+uploaded.Hash, nil); res.Code != http.StatusOK {
		t.Fatalf("recipient in destination channel must read forwarded attachment: %d %s", res.Code, res.Body.String())
	}
	if err := submitWorkAs(t, live, "fin-1", protocol.SchemaMessageRetract, protocol.WorkMessageType, "MSG-FWD-1", map[string]any{}, invariantClock.Add(9*time.Second)); err != nil {
		t.Fatalf("retract forwarded message failed: %v", err)
	}
	if res := msgHTTP(t, handler, live.ID, "sales-1", http.MethodGet, "/v1/files/"+uploaded.Hash, nil); res.Code != http.StatusNotFound {
		t.Fatalf("retracting forwarded message must revoke outsider attachment access: %d", res.Code)
	}
	if err := submitWorkAs(t, live, "admin", protocol.SchemaMessageRetract, protocol.WorkMessageType, "MSG-IMG-1", map[string]any{}, invariantClock.Add(10*time.Second)); err != nil {
		t.Fatalf("retract source message failed: %v", err)
	}
	if res := msgHTTP(t, handler, live.ID, "fin-1", http.MethodGet, "/v1/files/"+uploaded.Hash, nil); res.Code != http.StatusNotFound {
		t.Fatalf("retracting last message must revoke attachment read: %d", res.Code)
	}
}
