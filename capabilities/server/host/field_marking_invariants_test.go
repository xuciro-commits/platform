package host

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	"platformserver/platform"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
)

func TestInvariantK65FieldMarkingsAcrossRecordSurfaces(t *testing.T) {
	const typ = "invariantproject.marked"
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Roles: map[string]string{"platform": "admin", build.ID: ontology.BuilderRole}}},
		{Subjects: []string{"cleared"}, Member: platform.Member{ID: "cleared", Roles: map[string]string{"platform": "restricted", build.ID: ontology.BuilderRole}}},
	}
	live := newInvariantTenant(t, "invariant-k65-fields", seats...)
	admin, _ := live.Member("admin")
	grant := func(id, member string) {
		t.Helper()
		sub := live.submission(platform.SchemaMarkingSave, platform.MarkingType, id, map[string]any{"title": id, "members": []string{member}})
		sub.Authority, sub.PrincipalId = "platform", admin.ID
		if _, refusal := live.Submit(admin, sub, invariantClock); refusal != nil {
			t.Fatalf("grant marking %s to %s: %v", id, member, refusal)
		}
	}
	fields := []map[string]any{
		{"name": "title", "title": "Title", "type": "text", "search": true},
		{"name": "sealed", "title": "Sealed", "type": "text", "search": true},
		{"name": "amount", "title": "Amount", "type": "integer"},
		{"name": "total", "title": "Total", "type": "integer", "formulaExpr": platform.Expr{Op: "+", Kind: "integer", Args: []platform.Expr{platform.ExprReference("integer", "amount"), platform.ExprLiteralValue("integer", 1)}}},
	}
	live.accept(t, "build.object.create", build.ObjectType, "MARKED", map[string]any{"name": "marked", "title": "Marked record", "fields": fields})
	live.accept(t, "build.object.publish", build.ObjectType, "MARKED", nil)
	live.accept(t, typ+".create", typ, "M1", map[string]any{"title": "Visible label", "sealed": "sealed-col-value", "amount": 8713})
	var projection *records.SQLProjection
	var pool *pgxpool.Pool
	if database := os.Getenv("PLATFORM_BENCH_DATABASE"); database != "" {
		var err error
		pool, err = pgxpool.New(t.Context(), database)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		projection, err = records.ProjectSQL(t.Context(), pool, live.ID, live.Projection, live.readRecords)
		if err != nil {
			t.Fatal(err)
		}
	}
	copyType := "invariantproject.copy"
	source := platform.Expr{Op: "path", Kind: "text", Args: []platform.Expr{platform.ExprReference("reference", "original")}, Path: []string{"sealed"}}
	copyFields := []map[string]any{
		{"name": "title", "title": "Title", "type": "text"},
		{"name": "original", "title": "Original", "type": "reference", "ref": typ},
		{"name": "copied", "title": "Copied", "type": "text", "from": source},
		{"name": "current", "title": "Current", "type": "text", "live": source},
	}
	live.accept(t, "build.object.create", build.ObjectType, "COPY", map[string]any{"name": "copy", "title": "Copied record", "fields": copyFields})
	live.accept(t, "build.object.publish", build.ObjectType, "COPY", nil)
	live.accept(t, copyType+".create", copyType, "C1", map[string]any{"title": "A copied record", "original": "M1"})
	grant("casework", "cleared")
	fields[1]["markings"] = map[string]any{"level": "restricted", "compartments": []string{"casework"}}
	fields[2]["markings"] = map[string]any{"level": "confidential"}
	live.accept(t, "build.object.edit", build.ObjectType, "MARKED", map[string]any{"fields": fields})
	if _, refusal := live.Submit(live.member(t), live.submission("build.object.publish", build.ObjectType, "MARKED", nil), invariantClock); refusal == nil || !strings.Contains(refusal.Message, "invariantproject.copy.copied needs its source markings") {
		t.Fatalf("publication left an existing copy exposed: %v", refusal)
	}
	copyFields[2]["markings"] = fields[1]["markings"]
	live.accept(t, "build.object.edit", build.ObjectType, "COPY", map[string]any{"fields": copyFields})
	live.accept(t, "build.object.publish", build.ObjectType, "COPY", nil)
	if _, refusal := live.Submit(live.member(t), live.submission("build.object.publish", build.ObjectType, "MARKED", nil), invariantClock); refusal == nil || !strings.Contains(refusal.Message, "invariantproject.copy.current needs its source markings") {
		t.Fatalf("publication left a live field with weaker markings: %v", refusal)
	}
	copyFields[3]["markings"] = fields[1]["markings"]
	live.accept(t, "build.object.edit", build.ObjectType, "COPY", map[string]any{"fields": copyFields})
	live.accept(t, "build.object.publish", build.ObjectType, "COPY", nil)
	live.accept(t, "build.object.publish", build.ObjectType, "MARKED", nil)
	if projection != nil {
		if err := projection.Flush(t.Context()); err != nil {
			t.Fatal(err)
		}
		query := "select to_jsonb(r)::text, (select jsonb_agg(fields)::text from " + records.ProjectionSchema(live.ID) + ".invariantproject_marked_changes) from " + records.ProjectionSchema(live.ID) + ".invariantproject_marked r where id = 'M1'"
		var current, history string
		if err := pool.QueryRow(t.Context(), query).Scan(&current, &history); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(current+history, "sealed-col-value") || strings.Contains(current+history, "8714") || !strings.Contains(current, "Visible label") || !strings.Contains(history, "Visible label") {
			t.Fatalf("SQL projection exposed protected values: %s %s", current, history)
		}
	}

	cleared, _ := live.Member("cleared")
	for _, member := range []platform.Member{admin, cleared} {
		view, refusal := live.RecordOf(t.Context(), member, copyType, "C1", invariantClock)
		want := 0
		if member.ID == "cleared" {
			want = 2
		}
		if refusal != nil || strings.Count(string(platform.Raw(view.Record)), "sealed-col-value") != want {
			t.Fatalf("visibility of the stored copy for %s: %s %v", member.ID, platform.Raw(view.Record), refusal)
		}
	}
	if csv, refusal := live.Export(t.Context(), cleared, copyType, platform.Query{}, invariantClock); refusal != nil || bytes.Contains(csv, []byte("sealed-col-value")) || bytes.Contains(csv, []byte(",current")) {
		t.Fatalf("a restricted live value was exported: %s %v", csv, refusal)
	}
	newCopy := live.submission(copyType+".create", copyType, "C2", map[string]any{"title": "Copy after publication", "original": "M1"})
	newCopy.PrincipalId = cleared.ID
	if _, refusal := live.Submit(cleared, newCopy, invariantClock); refusal != nil {
		t.Fatalf("a cleared member could not create a marked copy: %v", refusal)
	}
	if view, refusal := live.RecordOf(t.Context(), cleared, copyType, "C2", invariantClock); refusal != nil || strings.Count(string(platform.Raw(view.Record)), "sealed-col-value") != 2 {
		t.Fatalf("the accepted copy lost its protected source: %s %v", platform.Raw(view.Record), refusal)
	}
	hidden := []string{"sealed", "amount", "total"}
	checkVisible := func(tenant *invariantTenant) {
		t.Helper()
		view, refusal := tenant.RecordOf(t.Context(), admin, typ, "M1", invariantClock)
		raw := string(platform.Raw(view.Record))
		if refusal != nil || !strings.Contains(raw, "Visible label") || strings.Contains(raw, "sealed-col-value") || strings.Contains(raw, "8713") || strings.Contains(raw, "8714") {
			t.Fatalf("record visible without protected values, got %s, %v", raw, refusal)
		}
		for _, name := range hidden {
			if !slices.Contains(view.Restricted, name) {
				t.Fatalf("missing restricted field %s in %v", name, view.Restricted)
			}
		}
		allowed, refusal := tenant.RecordOf(t.Context(), cleared, typ, "M1", invariantClock)
		raw = string(platform.Raw(allowed.Record))
		if refusal != nil || !strings.Contains(raw, "sealed-col-value") || !strings.Contains(raw, "8714") {
			t.Fatalf("cleared principal lost protected values: %s, %v", raw, refusal)
		}
	}
	checkVisible(live)
	live.accept(t, typ+".edit", typ, "M1", map[string]any{"title": "Visible label updated"})
	checkVisible(live)
	protectedWrite := live.submission(typ+".edit", typ, "M1", map[string]any{"sealed": "unauthorized write"})
	if _, refusal := live.Submit(live.member(t), protectedWrite, invariantClock); refusal == nil || !strings.Contains(refusal.Message, "field permissions") {
		t.Fatal("an uncleared administrator edited a protected field")
	}
	for _, query := range []platform.Query{
		{Domain: platform.Raw([][]any{{"amount", "=", 8713}})},
		{Domain: platform.Raw([][]any{{"total", "=", 8714}})},
		{Sort: []string{"sealed"}},
	} {
		if page, refusal := live.Records(t.Context(), admin, typ, query, invariantClock); refusal == nil || len(page.Records) != 0 {
			t.Fatalf("a protected field may not be used as a query predicate or sort: %+v %+v", query, page)
		}
	}
	if page, refusal := live.Records(t.Context(), admin, typ, platform.Query{Search: "sealed-col-value"}, invariantClock); refusal != nil || page.Total != 0 {
		t.Fatalf("search exposed the protected text: %+v, %v", page, refusal)
	}
	csv, refusal := live.Export(t.Context(), admin, typ, platform.Query{}, invariantClock)
	if refusal != nil || !bytes.Contains(csv, []byte("Visible label")) || bytes.Contains(csv, []byte("sealed-col-value")) || bytes.Contains(csv, []byte("8714")) {
		t.Fatalf("csv exposed protected data or lost the ordinary field: %s, %v", csv, refusal)
	}

	server := httptest.NewServer(NewHost(Tokens(map[string]string{"admin-token": "admin", "cleared-token": "cleared"}), live.Tenant).Handler())
	defer server.Close()
	for _, user := range []string{"admin", "cleared"} {
		for _, call := range []struct{ method, path, body string }{
			{http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"query_invariantproject_marked","arguments":{"id":"M1"}}}`},
			{http.MethodGet, "/v1/records/" + typ + "/M1/sections/history", ""},
		} {
			request, err := http.NewRequestWithContext(t.Context(), call.method, server.URL+call.path, strings.NewReader(call.body))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Authorization", "Bearer "+user+"-token")
			request.Header.Set("Platform-Tenant", live.ID)
			response, err := server.Client().Do(request)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			raw := string(body)
			if response.StatusCode != http.StatusOK || !strings.Contains(raw, "Visible label") || strings.Contains(raw, "sealed-col-value") != (user == "cleared") || strings.Contains(raw, "8714") != (user == "cleared") {
				t.Fatalf("%s visibility for %s: %d %s", call.path, user, response.StatusCode, raw)
			}
		}
	}
	delete(fields[1], "markings")
	live.accept(t, "build.object.edit", build.ObjectType, "MARKED", map[string]any{"fields": fields})
	if _, refusal := live.Submit(live.member(t), live.submission("build.object.publish", build.ObjectType, "MARKED", nil), invariantClock); refusal == nil || !strings.Contains(refusal.Message, "Published field markings cannot be weakened") {
		t.Fatalf("a published field must keep its markings: %v", refusal)
	}
	checkVisible(live.restore(t, live.entries, seats...))
	grant("restricted", "admin")
	admin, _ = live.Member("admin")
	view, refusal := live.RecordOf(t.Context(), admin, typ, "M1", invariantClock)
	if refusal != nil || !slices.Contains(view.Restricted, "sealed") || slices.Contains(view.Restricted, "amount") {
		t.Fatalf("classification clearance must not bypass the compartment: %+v %v", view.Restricted, refusal)
	}
}
