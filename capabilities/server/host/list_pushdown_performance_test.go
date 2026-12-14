package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	stdruntime "runtime"
	"slices"
	"testing"
	"time"

	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/objects"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
	enterprisemodel "platformserver/services/security/organization"
)

func listPushdownOrgSeed() platform.OrgSeed {
	return platform.OrgSeed{
		Structures: []platform.Structure{{ID: "reporting", Name: "Reporting", Kind: "reporting"}},
		Units: []platform.Unit{
			{ID: "HQ", Name: "HQ", Kind: "division"},
			{ID: "NORTH", Name: "North", Kind: "region"},
			{ID: "NORTH-A", Name: "North A", Kind: "branch"},
			{ID: "NORTH-B", Name: "North B", Kind: "branch"},
			{ID: "SOUTH", Name: "South", Kind: "region"},
		},
		Edges: []platform.Edge{
			{Structure: "reporting", Unit: "HQ"},
			{Structure: "reporting", Unit: "NORTH", Parent: "HQ"},
			{Structure: "reporting", Unit: "NORTH-A", Parent: "NORTH"},
			{Structure: "reporting", Unit: "NORTH-B", Parent: "NORTH"},
			{Structure: "reporting", Unit: "SOUTH", Parent: "HQ"},
		},
		Memberships: []platform.Membership{
			{Party: "member:rep-1", Unit: "NORTH-A", Role: "member"},
			{Party: "member:rep-2", Unit: "NORTH-A", Role: "member"},
			{Party: "member:lead-na", Unit: "NORTH-A", Role: "lead"},
			{Party: "member:dir-north", Unit: "NORTH", Role: "director"},
			{Party: "member:mgr-south", Unit: "SOUTH", Role: "manager"},
		},
	}
}

func setupListPushdownTenant(t *testing.T, tenantID string, rowCount int) (*invariantTenant, *records.Store, map[string]platform.Member, map[string]string) {
	t.Helper()
	const appID = "sales"
	mkMember := func(id string, roles map[string]string, grants ...platform.Grant) platform.Member {
		return platform.Member{ID: id, Tenant: tenantID, Roles: roles, Grants: grants}
	}
	admin := mkMember("admin-1", map[string]string{
		controlowner.PlatformApp: controlowner.Admin,
		build.ID:                 build.Builder,
		appID:                    "exec",
	},
		platform.Grant{App: controlowner.PlatformApp, Role: controlowner.Admin},
		platform.Grant{App: build.ID, Role: build.Builder},
		platform.Grant{App: appID, Role: "exec"},
	)
	rep1 := mkMember("rep-1", map[string]string{appID: "salesrep"}, platform.Grant{App: appID, Role: "salesrep"})
	rep2 := mkMember("rep-2", map[string]string{appID: "salesrep"}, platform.Grant{App: appID, Role: "salesrep"})
	leadNA := mkMember("lead-na", map[string]string{appID: "teamlead"}, platform.Grant{App: appID, Role: "teamlead"})
	mgrSouth := mkMember("mgr-south", map[string]string{appID: "unitmgr"}, platform.Grant{App: appID, Role: "unitmgr", Unit: "SOUTH"})
	dirNorth := mkMember("dir-north", map[string]string{appID: "director"}, platform.Grant{App: appID, Role: "director", Unit: "NORTH", Structure: "reporting"})
	multiRole := mkMember("multi-1", map[string]string{appID: "salesrep"},
		platform.Grant{App: appID, Role: "salesrep"},
		platform.Grant{App: appID, Role: "unitmgr", Unit: "SOUTH"},
	)
	noRows := mkMember("auditor-none", map[string]string{appID: "blocked"}, platform.Grant{App: appID, Role: "blocked"})

	members := map[string]platform.Member{
		"admin":     admin,
		"rep1":      rep1,
		"rep2":      rep2,
		"leadNA":    leadNA,
		"mgrSouth":  mgrSouth,
		"dirNorth":  dirNorth,
		"multiRole": multiRole,
		"noRows":    noRows,
	}
	var seats []protocol.Seat
	tokens := map[string]string{}
	for _, m := range []platform.Member{admin, rep1, rep2, leadNA, mgrSouth, dirNorth, multiRole, noRows} {
		seats = append(seats, protocol.Seat{Subjects: []string{"tok:" + m.ID}, Member: m})
		tokens["tok:"+m.ID] = "tok:" + m.ID
	}
	for i := 3; i <= 20; i++ {
		id := fmt.Sprintf("rep-%d", i)
		m := mkMember(id, map[string]string{appID: "salesrep"}, platform.Grant{App: appID, Role: "salesrep"})
		seats = append(seats, protocol.Seat{Subjects: []string{"tok:" + id}, Member: m})
		tokens["tok:"+id] = "tok:" + id
	}

	live := newInvariantTenantSetup(t, tenantID, []platform.Service{
		enterprisemodel.New(tenantID, actions.NewAuthority, listPushdownOrgSeed()),
	}, seats...)

	acceptAs := func(m platform.Member, schema, typ, id string, payload map[string]any, at time.Time) {
		t.Helper()
		sub := live.submission(schema, typ, id, payload)
		sub.PrincipalId = m.ID
		if _, refusal := live.Submit(m, sub, at); refusal != nil {
			t.Fatalf("%s %s/%s refused: %v", schema, typ, id, refusal)
		}
	}

	acceptAs(admin, protocol.AppType+".create", protocol.AppType, "SALES-APP", map[string]any{"name": appID, "title": "Sales"}, invariantClock)
	acceptAs(admin, "build.object.create", build.ObjectType, "ORDER-OBJ", map[string]any{
		"project": "SALES-APP",
		"name":    "order",
		"title":   "Order",
		"plural":  "Orders",
		"display": "title",
		"scope":   map[string]any{"owner": "owner", "unit": "unit", "structure": "reporting"},
		"fields": []ontology.Field{
			{Name: "title", Title: "Title", Type: "text", Required: true, Search: true},
			{Name: "docdate", Title: "Document Date", Type: "date"},
			{Name: "status", Title: "Status", Type: "choice", Choices: "draft,posted,closed"},
			{Name: "qty", Title: "Quantity", Type: "integer", Required: true},
			{Name: "amount", Title: "Amount", Type: "decimal"},
			{Name: "urgent", Title: "Urgent", Type: "boolean"},
			{Name: "occurred", Title: "Occurred", Type: "datetime"},
			{Name: "total", Title: "Total", Type: "money"},
			{Name: "owner", Title: "Owner", Type: "member"},
			{Name: "unit", Title: "Unit", Type: "reference", Ref: enterprisemodel.ElementType},
		},
		"access": []ontology.Access{
			{Role: "salesrep", Read: "own", Create: true, Edit: true},
			{Role: "teamlead", Read: "team", Create: true, Edit: true},
			{Role: "unitmgr", Read: "unit", Create: true, Edit: true},
			{Role: "director", Read: "below", Create: true, Edit: true, Archive: true},
			{Role: "blocked", Read: "none"},
			{Role: "exec", Read: "all", Create: true, Edit: true, Archive: true},
		},
	}, invariantClock)
	acceptAs(admin, "build.object.publish", build.ObjectType, "ORDER-OBJ", nil, invariantClock)

	units := []string{"NORTH-A", "NORTH-B", "NORTH", "SOUTH", "HQ"}
	statuses := []string{"draft", "posted", "closed"}
	baseDay := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < rowCount; i++ {
		id := fmt.Sprintf("ORD-%05d", i)
		owner := fmt.Sprintf("rep-%d", (i%20)+1)
		if i%37 == 0 {
			owner = "multi-1"
		}
		unit := units[i%len(units)]
		status := statuses[i%len(statuses)]
		qty := (i % 97) - 20
		sep := "-"
		if i%2 == 1 {
			sep = "_"
		}
		payload := map[string]any{
			"title":  fmt.Sprintf("item%s%04d", sep, (i*31)%500),
			"status": status,
			"qty":    qty,
			"owner":  owner,
			"unit":   unit,
		}
		if i%19 != 0 {
			day := baseDay.AddDate(0, 0, (i*7)%1095)
			payload["docdate"] = day.Format(time.DateOnly)
		}
		if i%11 != 0 {
			payload["amount"] = float64((i%400)-50) + float64(i%100)/100.0
		}
		if i%7 != 0 {
			payload["urgent"] = i%3 == 0
		}
		if i%13 != 0 {
			payload["occurred"] = baseDay.Add(time.Duration(i*37) * time.Hour).Format(time.RFC3339)
		}
		if i%17 != 0 {
			payload["total"] = map[string]any{"amount": int64((i%500)-100) * 100, "currency": "USD"}
		}
		stampAt := baseDay.Add(time.Duration(i) * time.Minute)
		acceptAs(admin, "sales.order.create", "sales.order", id, payload, stampAt)
		if i%41 == 0 {
			acceptAs(admin, "sales.order.archive", "sales.order", id, map[string]any{}, stampAt.Add(time.Second))
		}
	}
	memoryOracle := live.Projection.ForkRecords()
	return live, memoryOracle, members, tokens
}

type countingStateReadView struct {
	persistence.StateReadView
	rejectWindow bool
	windows      int
	currents     int
	cands        int
}

func (v *countingStateReadView) StateWindow(ctx context.Context, tenant, typ string, w persistence.StateWindow) (persistence.StateWindowResult, error) {
	v.windows++
	if v.rejectWindow {
		return persistence.StateWindowResult{}, persistence.ErrStateWindowUnsupported
	}
	return v.StateReadView.StateWindow(ctx, tenant, typ, w)
}

func (v *countingStateReadView) StateCurrents(ctx context.Context, tenant, typ string, ids []string) (map[string]persistence.StateCurrent, error) {
	v.currents += len(ids)
	return v.StateReadView.StateCurrents(ctx, tenant, typ, ids)
}

func (v *countingStateReadView) StateCandidates(ctx context.Context, tenant, typ string, filters []persistence.StateFilter, after string, limit int, applied int64) ([]string, error) {
	v.cands++
	return v.StateReadView.StateCandidates(ctx, tenant, typ, filters, after, limit, applied)
}

type countingRuntimeState struct {
	persistence.RuntimeState
	views        persistence.StateReadViews
	rejectWindow bool
	last         *countingStateReadView
}

func (c *countingRuntimeState) BeginStateRead(ctx context.Context, tenant string, expected int64) (persistence.StateReadView, error) {
	inner, err := c.views.BeginStateRead(ctx, tenant, expected)
	if err != nil {
		return nil, err
	}
	wrapped := &countingStateReadView{StateReadView: inner, rejectWindow: c.rejectWindow}
	c.last = wrapped
	return wrapped, nil
}

func pageIDs(page objects.RecordPage) []string {
	out := make([]string, 0, len(page.Records))
	for _, r := range page.Records {
		raw, _ := json.Marshal(r)
		var hdr struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &hdr)
		out = append(out, hdr.ID)
	}
	return out
}

func TestPostgresListPushdownParityAndMaterialization(t *testing.T) {
	dbURL := os.Getenv("PLATFORM_BENCH_DATABASE")
	if dbURL == "" {
		dbURL = os.Getenv("PLATFORM_TEST_DATABASE")
	}
	if dbURL == "" {
		t.Skip("requires PLATFORM_BENCH_DATABASE or PLATFORM_TEST_DATABASE")
	}
	ctx := t.Context()
	tenantID := fmt.Sprintf("pushdown-parity-%d", time.Now().UnixNano())
	live, oracle, members, _ := setupListPushdownTenant(t, tenantID, 150)

	journal, err := OpenJournal(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	if _, err := journal.Entries(ctx, live.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := live.MigrateRuntimeState(ctx, journal.Journals, nil, live.runtimeOwners()); err != nil {
		t.Fatal(err)
	}

	backend := live.Projection.Current().Backend()
	counter := &countingRuntimeState{RuntimeState: backend, views: backend.(persistence.StateReadViews)}
	live.Projection.Current().Configure(counter, live.ID, live.Projection.Current().Applied(), live.Projection.Current().Position())

	cases := []struct {
		name       string
		sort       []string
		domain     string
		offset     int
		limit      int
		archived   bool
		wantWindow bool
	}{
		{name: "date_desc_default", sort: []string{"-docdate"}, limit: 20, wantWindow: true},
		{name: "date_asc_offset", sort: []string{"docdate"}, offset: 10, limit: 15, wantWindow: true},
		{name: "date_range_and_eq", sort: []string{"-docdate"}, domain: `[["docdate",">=","2025-01-01"],["docdate","<=","2026-06-30"],["status","=","posted"]]`, limit: 25, wantWindow: true},
		{name: "choice_in_and_qty_range", sort: []string{"qty"}, domain: `[["status","in",["posted","closed"]],["qty",">=",0],["qty","<",50]]`, limit: 20, wantWindow: true},
		{name: "decimal_desc_and_range", sort: []string{"-amount"}, domain: `[["amount",">=",-10.5],["amount","<=",250.75]]`, limit: 20, wantWindow: true},
		{name: "text_c_collation_sort", sort: []string{"title"}, limit: 30, wantWindow: true},
		{name: "text_range_and_neq", sort: []string{"-title"}, domain: `[["title",">=","item-0100"],["status","!=","draft"]]`, limit: 20, wantWindow: true},
		{name: "boolean_eq_and_created_sort", sort: []string{"-created"}, domain: `[["urgent","=",true]]`, limit: 15, wantWindow: true},
		{name: "null_and_empty_checks", sort: []string{"id"}, domain: `["|",["amount","=",null],["docdate","=",""]]`, limit: 25, wantWindow: true},
		{name: "datetime_sort_and_range", sort: []string{"-occurred"}, domain: `[["occurred",">=","2024-02-01T00:00:00Z"]]`, limit: 15, wantWindow: true},
		{name: "money_sort", sort: []string{"-total"}, limit: 20, wantWindow: true},
		{name: "archived_included", sort: []string{"-docdate"}, archived: true, limit: 25, wantWindow: true},
		{name: "double_negation_and_large_int", sort: []string{"-docdate"}, domain: `["!","!",["status","=","posted"],["qty","!=",9007199254740993]]`, limit: 20, wantWindow: true},
	}

	callerKeys := []string{"admin", "rep1", "leadNA", "mgrSouth", "dirNorth", "multiRole", "noRows"}
	for _, callerKey := range callerKeys {
		m := members[callerKey]
		caller := live.objectCaller(m, "")
		for _, tc := range cases {
			var dom json.RawMessage
			if tc.domain != "" {
				dom = json.RawMessage(tc.domain)
			}
			set := platform.ObjectSet{Object: "sales.order", Domain: dom, Archived: tc.archived}
			win := objects.Window{Sort: tc.sort, Offset: tc.offset, Limit: tc.limit, Bounded: true, SkipLive: true}

			wantPage, _, wantErr := live.objectOwner(oracle).LoadObjectSet(oracle, caller, set, win, invariantClock)
			if wantErr != nil {
				t.Fatalf("%s/%s oracle LoadObjectSet failed: %v", callerKey, tc.name, wantErr)
			}
			wantCount, wantCountErr := live.objectOwner(oracle).CountObjectSet(oracle, caller, set, invariantClock)
			if wantCountErr != nil {
				t.Fatalf("%s/%s oracle CountObjectSet failed: %v", callerKey, tc.name, wantCountErr)
			}

			view, openErr := live.Projection.Current().Open(ctx)
			if openErr != nil {
				t.Fatal(openErr)
			}
			gotPage, _, gotErr := live.objectOwner(live.Projection).LoadObjectSet(live.Projection, caller, set, win, invariantClock)
			gotCount, gotCountErr := live.objectOwner(live.Projection).CountObjectSet(live.Projection, caller, set, invariantClock)
			live.Projection.Current().Detach()
			_ = view.Close()

			if gotErr != nil || gotCountErr != nil {
				t.Fatalf("%s/%s SQL failed: load=%v count=%v", callerKey, tc.name, gotErr, gotCountErr)
			}
			gotIDs, wantIDs := pageIDs(gotPage), pageIDs(wantPage)
			if !slices.Equal(gotIDs, wantIDs) || gotPage.Total != wantPage.Total || gotPage.Partial != wantPage.Partial {
				t.Fatalf("%s/%s SQL parity mismatch:\n got  ids=%v total=%d partial=%v\n want ids=%v total=%d partial=%v",
					callerKey, tc.name, gotIDs, gotPage.Total, gotPage.Partial, wantIDs, wantPage.Total, wantPage.Partial)
			}
			if gotCount != wantCount {
				t.Fatalf("%s/%s CountObjectSet mismatch: got %+v want %+v", callerKey, tc.name, gotCount, wantCount)
			}
			if tc.wantWindow && callerKey != "noRows" {
				v2, err := live.Projection.Current().Open(ctx)
				if err != nil {
					t.Fatal(err)
				}
				_, _, _ = live.objectOwner(live.Projection).LoadObjectSet(live.Projection, caller, set, win, invariantClock)
				live.Projection.Current().Detach()
				_ = v2.Close()
				if counter.last.windows == 0 || counter.last.cands != 0 || counter.last.currents > tc.limit {
					t.Fatalf("%s/%s did not push down to SQL StateWindow: windows=%d cands=%d materialized=%d (limit=%d)",
						callerKey, tc.name, counter.last.windows, counter.last.cands, counter.last.currents, tc.limit)
				}
				counter.rejectWindow = true
				fallbackStore := live.Projection.ForkRecords()
				fv, ferr := fallbackStore.Current().Open(ctx)
				if ferr != nil {
					t.Fatal(ferr)
				}
				fbPage, _, fbErr := live.objectOwner(fallbackStore).LoadObjectSet(fallbackStore, caller, set, win, invariantClock)
				fbCount, fbCountErr := live.objectOwner(fallbackStore).CountObjectSet(fallbackStore, caller, set, invariantClock)
				fallbackStore.Current().Detach()
				_ = fv.Close()
				counter.rejectWindow = false
				if fbErr != nil || fbCountErr != nil || !slices.Equal(pageIDs(fbPage), wantIDs) || fbPage.Total != wantPage.Total || fbCount != wantCount {
					t.Fatalf("%s/%s unsupported window fallback mismatch: page=%v/%d count=%+v err=%v/%v",
						callerKey, tc.name, pageIDs(fbPage), fbPage.Total, fbCount, fbErr, fbCountErr)
				}
			}
		}
	}
}

func TestPostgresListPushdown10kDateSortWithRowACL(t *testing.T) {
	dbURL := os.Getenv("PLATFORM_BENCH_DATABASE")
	if dbURL == "" {
		t.Skip("requires PLATFORM_BENCH_DATABASE")
	}
	if persistence.FormatEpoch < persistence.FrozenEpoch {
		t.Fatalf("format epoch %d below frozen floor %d", persistence.FormatEpoch, persistence.FrozenEpoch)
	}
	ctx := t.Context()
	tenantID := fmt.Sprintf("pushdown10k-%d", time.Now().UnixNano())
	live, oracle, members, tokens := setupListPushdownTenant(t, tenantID, 10000)

	journal, err := OpenJournal(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	if _, err := journal.Entries(ctx, live.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := live.MigrateRuntimeState(ctx, journal.Journals, nil, live.runtimeOwners()); err != nil {
		t.Fatal(err)
	}
	live.AttachJournal(context.Background(), journal.Journals)
	h := NewHost(Tokens(tokens), live.Tenant)
	handler := h.Handler()

	benchCase := func(label, token string, m platform.Member, rawQuery string, domainJSON string) float64 {
		t.Helper()
		var dom json.RawMessage
		if domainJSON != "" {
			dom = json.RawMessage(domainJSON)
		}
		wantPage, _, wantErr := live.objectOwner(oracle).LoadObjectSet(
			oracle,
			live.objectCaller(m, ""),
			platform.ObjectSet{Object: "sales.order", Domain: dom},
			objects.Window{Sort: []string{"-docdate"}, Limit: 50, Bounded: true, Format: true},
			Now(),
		)
		if wantErr != nil {
			t.Fatalf("%s oracle failed: %v", label, wantErr)
		}
		wantIDs := pageIDs(wantPage)

		callHTTP := func() (time.Duration, objects.RecordPage) {
			started := time.Now()
			req := httptest.NewRequest(http.MethodGet, "/v1/records/sales.order?"+rawQuery, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set(TenantHeader, tenantID)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			elapsed := time.Since(started)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s GET status=%d body=%s", label, rec.Code, rec.Body.String())
			}
			var page objects.RecordPage
			if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
				t.Fatalf("%s unmarshal: %v", label, err)
			}
			return elapsed, page
		}

		for range 5 {
			_, page := callHTTP()
			if gotIDs := pageIDs(page); !slices.Equal(gotIDs, wantIDs) || page.Total != wantPage.Total || page.Partial != wantPage.Partial {
				t.Fatalf("%s HTTP parity mismatch: got total=%d partial=%v first=%v | want total=%d partial=%v first=%v",
					label, page.Total, page.Partial, gotIDs[:min(5, len(gotIDs))], wantPage.Total, wantPage.Partial, wantIDs[:min(5, len(wantIDs))])
			}
		}

		stdruntime.GC()
		var mBefore, mAfter stdruntime.MemStats
		stdruntime.ReadMemStats(&mBefore)
		const runs = 30
		durs := make([]float64, 0, runs)
		for range runs {
			d, _ := callHTTP()
			durs = append(durs, float64(d.Microseconds())/1000.0)
		}
		stdruntime.ReadMemStats(&mAfter)
		slices.Sort(durs)
		at := func(q float64) float64 { return durs[min(len(durs)-1, int(float64(len(durs))*q))] }
		p50, p95, p99 := at(0.5), at(0.95), at(0.99)
		kbPerOp := float64(mAfter.TotalAlloc-mBefore.TotalAlloc) / float64(runs) / 1024.0
		allocsPerOp := float64(mAfter.Mallocs-mBefore.Mallocs) / float64(runs)
		t.Logf("10k rows [%s] (visible=%d/10000): P50=%.2fms P95=%.2fms P99=%.2fms | alloc=%.1fKB/op (%.0f allocs/op)",
			label, wantPage.Total, p50, p95, p99, kbPerOp, allocsPerOp)
		return p50
	}

	dom := `[["status","in",["posted","closed"]],["docdate",">=","2025-01-01"]]`
	p50Director := benchCase("director ScopeBelow date-sort", "tok:dir-north", members["dirNorth"], "sort=-docdate&limit=50", "")
	p50Rep := benchCase("salesrep ScopeOwn date-sort", "tok:rep-1", members["rep1"], "sort=-docdate&limit=50", "")
	p50Filtered := benchCase("director ScopeBelow + eq/range + date-sort", "tok:dir-north", members["dirNorth"], "sort=-docdate&limit=50&domain="+url.QueryEscape(dom), dom)

	actReq := httptest.NewRequest(http.MethodGet, "/v1/actions", nil)
	actReq.Header.Set("Authorization", "Bearer tok:rep-1")
	actReq.Header.Set(TenantHeader, tenantID)
	actRec := httptest.NewRecorder()
	handler.ServeHTTP(actRec, actReq)
	var actList []struct {
		Schema        string `json:"schema"`
		App           string `json:"app"`
		SchemaVersion struct {
			Version string `json:"version"`
		} `json:"schemaVersion"`
	}
	if err := json.Unmarshal(actRec.Body.Bytes(), &actList); err != nil {
		t.Fatalf("decode actions: %v", err)
	}
	var orderCreateSchemaVer string
	for _, a := range actList {
		if a.Schema == "sales.order.create" {
			orderCreateSchemaVer = a.SchemaVersion.Version
			break
		}
	}
	if orderCreateSchemaVer == "" {
		t.Fatal("missing schemaVersion for sales.order.create")
	}
	writeHTTP := func(i int) time.Duration {
		id := fmt.Sprintf("ORD-W-%04d", i)
		body := map[string]any{
			"tenantId":         tenantID,
			"principalId":      "rep-1",
			"authority":        build.ID,
			"target":           map[string]any{"type": "sales.order", "id": id},
			"schema":           map[string]any{"name": "sales.order.create", "version": 1},
			"expectedRevision": 0,
			"idempotencyKey":   fmt.Sprintf("pushdown-write-%d", i),
			"payload": platform.Raw(map[string]any{
				"title":   fmt.Sprintf("live-order-%04d", i),
				"docdate": "2026-11-15",
				"status":  "posted",
				"qty":     i + 1,
				"amount":  199.95,
				"owner":   "rep-1",
				"unit":    "NORTH-A",
			}),
		}
		raw, _ := json.Marshal(body)
		started := time.Now()
		req := httptest.NewRequest(http.MethodPost, "/v1/submissions", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer tok:rep-1")
		req.Header.Set(TenantHeader, tenantID)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(SchemaVersionHeader, orderCreateSchemaVer)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		elapsed := time.Since(started)
		if rec.Code != http.StatusOK {
			t.Fatalf("write #%d status=%d body=%s", i, rec.Code, rec.Body.String())
		}
		return elapsed
	}
	for i := range 5 {
		writeHTTP(i)
	}
	stdruntime.GC()
	stdruntime.GC()
	var heapBefore, heapAfter stdruntime.MemStats
	stdruntime.ReadMemStats(&heapBefore)
	writeDurs := make([]float64, 0, 30)
	for i := 5; i < 35; i++ {
		writeDurs = append(writeDurs, float64(writeHTTP(i).Microseconds())/1000.0)
		req := httptest.NewRequest(http.MethodGet, "/v1/records/sales.order?sort=-docdate&limit=50", nil)
		req.Header.Set("Authorization", "Bearer tok:rep-1")
		req.Header.Set(TenantHeader, tenantID)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("interleaved read #%d status=%d", i, rec.Code)
		}
	}
	for range 100 {
		_ = live.Projection.ForkRecords()
	}
	stdruntime.GC()
	stdruntime.GC()
	stdruntime.ReadMemStats(&heapAfter)
	slices.Sort(writeDurs)
	wAt := func(q float64) float64 { return writeDurs[min(len(writeDurs)-1, int(float64(len(writeDurs))*q))] }
	wP50, wP95, wP99 := wAt(0.5), wAt(0.95), wAt(0.99)
	heapDeltaMB := float64(int64(heapAfter.HeapAlloc)-int64(heapBefore.HeapAlloc)) / (1024.0 * 1024.0)
	t.Logf("10k rows write [sales.order.create]: P50=%.2fms P95=%.2fms P99=%.2fms | HeapAlloc before=%.2fMB after=%.2fMB (delta=%+.2fMB)",
		wP50, wP95, wP99, float64(heapBefore.HeapAlloc)/(1024*1024), float64(heapAfter.HeapAlloc)/(1024*1024), heapDeltaMB)
	if wP50 > 25.0 {
		t.Fatalf("business write regressed on 10k indexed table: P50=%.2fms (want <= 25ms)", wP50)
	}
	if heapDeltaMB > 8.0 {
		t.Fatalf("unexpected retained heap growth after interleaved writes/reads/forks: %+.2fMB", heapDeltaMB)
	}
	if p50Director > 12.0 || p50Rep > 12.0 || p50Filtered > 12.0 {
		t.Fatalf("10k date-sorted list with row ACL missed P2 target (want P50 <= 12ms): director=%.2fms rep=%.2fms filtered=%.2fms",
			p50Director, p50Rep, p50Filtered)
	}
}
