// SPDX-FileCopyrightText: 2026 许强 (Xu Qiang)
// SPDX-License-Identifier: LicenseRef-Xirang-Free-Use-1.0

package host

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
)

type k90NativeLine struct {
	SKU           string `json:"sku"`
	SupplierQuote string `json:"supplierquote" markings:"{\"level\":\"confidential\",\"compartments\":[\"audit\"]}"`
	InternalRate  string `json:"internalrate" read:"director"`
}

type k90NativeQuote struct {
	platform.Record
	Title string          `json:"title"`
	Items []k90NativeLine `json:"items"`
}

func TestInvariantK90GovernedAnalyticalProjectionCheckpointRebuildAndExactAggregation(t *testing.T) {
	tenantID := fmt.Sprintf("k90-proj-%d", time.Now().UnixNano())
	seats := []protocol.Seat{
		{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Roles: map[string]string{"platform": "admin", build.ID: ontology.BuilderRole, "invariantproject": "director"}}},
		{Subjects: []string{"analyst"}, Member: platform.Member{ID: "analyst", Roles: map[string]string{"platform": "confidential", build.ID: ontology.BuilderRole, "invariantproject": "director"}}},
	}
	live := newInvariantTenant(t, tenantID, seats...)
	admin, _ := live.Member("admin")
	analyst, _ := live.Member("analyst")

	dbURL := os.Getenv("PLATFORM_BENCH_DATABASE")
	if dbURL == "" {
		dbURL = os.Getenv("PLATFORM_TEST_DATABASE")
	}

	ctx := t.Context()
	var hostJournal Journals
	var pool *pgxpool.Pool
	if dbURL != "" {
		opened, err := OpenJournal(ctx, dbURL)
		if err != nil {
			t.Fatalf("OpenJournal: %v", err)
		}
		defer opened.Close()
		hostJournal = opened.Journals
		if _, err := hostJournal.Entries(ctx, live.ID, 0); err != nil {
			t.Fatalf("Entries init: %v", err)
		}
		for _, entry := range live.entries {
			id, idErr := acceptedIdentity(entry.Body)
			if idErr != nil {
				t.Fatalf("acceptedIdentity: %v", idErr)
			}
			if _, err := opened.AppendAccepted(ctx, live.ID, entry, id.Key, id.Hash); err != nil {
				t.Fatalf("AppendAccepted seed: %v", err)
			}
		}
		if err := live.MigrateRuntimeState(ctx, hostJournal, nil, live.runtimeOwners()); err != nil {
			t.Fatalf("MigrateRuntimeState: %v", err)
		}
		live.AttachJournal(ctx, hostJournal)
		live.enableCurrentReadScopes()

		pool, err = pgxpool.New(ctx, dbURL)
		if err != nil {
			t.Fatalf("pgxpool.New: %v", err)
		}
		defer pool.Close()
	}

	grantMarking := func(id, member string) {
		t.Helper()
		sub := live.submission(platform.SchemaMarkingSave, platform.MarkingType, id, map[string]any{"title": id, "members": []string{member}})
		sub.Authority, sub.PrincipalId = "platform", admin.ID
		if _, refusal := live.Submit(admin, sub, invariantClock); refusal != nil {
			t.Fatalf("grant marking %s: %v", id, refusal)
		}
	}
	grantMarking("confidential", analyst.ID)
	grantMarking("audit", analyst.ID)
	analyst, _ = live.Member("analyst")

	// 1. Authoritative Ledger object (exact 38-digit decimal, >2^53 money & integer, role-restricted field, and field upgraded to D5 markings).
	const ledgerType = "invariantproject.k90ledger"
	ledgerFields := []map[string]any{
		{"name": "account", "title": "Account", "type": "text", "required": true},
		{"name": "decamount", "title": "Decimal Amount", "type": "decimal", "required": true},
		{"name": "cash", "title": "Cash Amount", "type": "money", "required": true},
		{"name": "units", "title": "Units", "type": "integer", "required": true},
		{"name": "secretmemo", "title": "Secret Memo", "type": "text", "read": []string{"builder"}},
		{"name": "classifiedtag", "title": "Classified Tag", "type": "text"},
	}
	live.accept(t, "build.object.create", build.ObjectType, "K90-LEDGER", map[string]any{
		"name":   "k90ledger",
		"title":  "K90 Ledger",
		"ledger": true,
		"fields": ledgerFields,
		"balances": []map[string]any{{
			"name":     "summary",
			"title":    "Summary",
			"keys":     []string{"account"},
			"measures": []string{"decamount", "cash", "units"},
		}},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "K90-LEDGER", nil)

	// 2. Business Order object with formula decimal, D5-marked field + derived marked formula, and nested lines with protected subfield.
	const orderType = "invariantproject.k90order"
	lineTotalExpr := platform.Expr{
		Op: "*", Kind: "decimal",
		Args: []platform.Expr{
			platform.ExprReference("decimal", "unitprice"),
			platform.ExprReference("decimal", "qty"),
		},
	}
	marginExpr := platform.Expr{
		Op: "-", Kind: "decimal",
		Args: []platform.Expr{
			platform.ExprReference("decimal", "linetotal"),
			platform.ExprReference("decimal", "costsecret"),
		},
	}
	live.accept(t, "build.object.create", build.ObjectType, "K90-ORDER", map[string]any{
		"name":  "k90order",
		"title": "K90 Order",
		"fields": []map[string]any{
			{"name": "code", "title": "Code", "type": "text", "required": true, "search": true},
			{"name": "unitprice", "title": "Unit Price", "type": "decimal", "required": true},
			{"name": "qty", "title": "Qty", "type": "decimal", "required": true},
			{"name": "linetotal", "title": "Line Total", "type": "decimal", "formulaExpr": lineTotalExpr},
			{"name": "costsecret", "title": "Cost Secret", "type": "decimal", "markings": map[string]any{"level": "confidential", "compartments": []string{"audit"}}},
			{"name": "margin", "title": "Margin", "type": "decimal", "formulaExpr": marginExpr},
			{"name": "items", "title": "Items", "type": "text"},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "K90-ORDER", nil)

	submitRawAs := func(who platform.Member, key, schema, typ, id, rawJSON string, rev ...int64) *platform.Error {
		t.Helper()
		sub := &pb.Submission{
			TenantId:       live.ID,
			PrincipalId:    who.ID,
			Authority:      build.ID,
			IdempotencyKey: key,
			Target:         &pb.EntityRef{Type: typ, Id: id},
			Schema:         &pb.SchemaRef{Name: schema, Version: 1},
			Payload:        []byte(rawJSON),
		}
		if len(rev) > 0 {
			r := uint32(rev[0])
			sub.ExpectedRevision = &r
		}
		_, refusal := live.Submit(who, sub, invariantClock)
		return refusal
	}
	mustSubmitRaw := func(who platform.Member, key, schema, typ, id, rawJSON string, rev ...int64) {
		t.Helper()
		if refusal := submitRawAs(who, key, schema, typ, id, rawJSON, rev...); refusal != nil {
			t.Fatalf("submit %s (%s %s/%s) failed: %+v", key, schema, typ, id, refusal)
		}
	}

	// Post initial ledger facts (with 0.1+0.2, 38-digit decimal, >2^53 money/integer, role-restricted secretmemo, and pre-marking classifiedtag) + reversal!
	mustSubmitRaw(analyst, "k90-l1", ledgerType+".create", ledgerType, "L1", `{
		"account": "ACC-MAIN",
		"on": "2026-12-01",
		"decamount": 12345678901234567890.123456789012345678,
		"cash": {"amount": 9007199254740992, "currency": "CNY"},
		"units": 9007199254740992,
		"secretmemo": "DIRECTOR-ONLY-MEMO-771",
		"classifiedtag": "PRE-MARKING-SECRET-991"
	}`)
	mustSubmitRaw(analyst, "k90-l2", ledgerType+".create", ledgerType, "L2", `{
		"account": "ACC-MAIN",
		"on": "2026-12-02",
		"decamount": 0.300000000000000001,
		"cash": {"amount": 1, "currency": "CNY"},
		"units": 1,
		"secretmemo": "DIRECTOR-ONLY-MEMO-772",
		"classifiedtag": "PUBLIC-TAG"
	}`)
	mustSubmitRaw(analyst, "k90-l3", ledgerType+".create", ledgerType, "L3", `{
		"account": "ACC-MAIN",
		"on": "2026-12-02",
		"decamount": 50.25,
		"cash": {"amount": 5025, "currency": "CNY"},
		"units": 50,
		"secretmemo": "TO-BE-REVERSED"
	}`)
	mustSubmitRaw(analyst, "k90-l3-rev", ledgerType+".reverse", ledgerType, "L3", `{"on": "2026-12-03"}`)

	mustSubmitRaw(analyst, "k90-o1", orderType+".create", orderType, "O1", `{
		"code": "ORD-001",
		"unitprice": 19.99,
		"qty": 3,
		"costsecret": 41.23,
		"items": "GEAR-A1,SHAFT-B2"
	}`)
	mustSubmitRaw(analyst, "k90-o1-edit", orderType+".edit", orderType, "O1", `{
		"qty": 4,
		"costsecret": 52.10,
		"items": "GEAR-A1-REV2"
	}`, 1)

	// Verify authoritative in-kernel balance even in memory-only mode.
	balPage, refusal := live.Records(ctx, analyst, ledgerType+".summary", platform.Query{}, invariantClock)
	if refusal != nil || len(balPage.Records) != 1 {
		t.Fatalf("authoritative ledger summary: %+v, refusal=%v", balPage, refusal)
	}
	wantDecMain := "12345678901234567890.423456789012345679"
	wantCashMain := "9007199254740993"
	wantUnitsMain := "9007199254740993"
	rawSummary := string(platform.Raw(balPage.Records[0]))
	if !strings.Contains(rawSummary, wantDecMain) || !strings.Contains(rawSummary, wantCashMain) {
		t.Fatalf("authoritative balance lost exact precision: %s", rawSummary)
	}
	if pool == nil {
		return
	}

	// 3. Initialize governed SQLProjection and verify durable checkpoint, exact numeric parity, reversal flag, and sensitive field stripping.
	proj1, err := records.ProjectSQL(ctx, pool, live.ID, live.Projection, live.readRecords)
	if err != nil {
		t.Fatalf("ProjectSQL initial: %v", err)
	}
	cp1, hasCP1, err := proj1.Checkpoint(ctx)
	if err != nil || !hasCP1 || cp1.AppliedSeq <= 0 || cp1.Generation != 1 || cp1.Epoch != persistence.FormatEpoch {
		t.Fatalf("expected durable checkpoint after ProjectSQL, got has=%v cp=%+v err=%v", hasCP1, cp1, err)
	}

	schema := records.ProjectionSchema(live.ID)
	const ledgerTbl = "invariantproject_k90ledger"
	const summaryTbl = "invariantproject_k90ledger_summary"
	const orderTbl = "invariantproject_k90order"

	assertLedgerParity := func(stage, wantDec, wantCash, wantUnits string) {
		t.Helper()
		var sqlDec, sqlCash, sqlUnits string
		if err := pool.QueryRow(ctx, fmt.Sprintf(`select sum(decamount)::text, sum(cash_amount)::text, sum(units)::text from %q.%q where account = 'ACC-MAIN'`, schema, ledgerTbl)).
			Scan(&sqlDec, &sqlCash, &sqlUnits); err != nil {
			t.Fatalf("[%s] query ledger sum: %v", stage, err)
		}
		var balDec, balCash, balUnits string
		if err := pool.QueryRow(ctx, fmt.Sprintf(`select decamount::text, cash_amount::text, units::text from %q.%q where account = 'ACC-MAIN'`, schema, summaryTbl)).
			Scan(&balDec, &balCash, &balUnits); err != nil {
			t.Fatalf("[%s] query projected balance table: %v", stage, err)
		}
		normDec := func(s string) string {
			d, err := platform.ParseDecimal(s)
			if err != nil {
				t.Fatalf("[%s] ParseDecimal(%q): %v", stage, s, err)
			}
			return d.String()
		}
		if normDec(sqlDec) != normDec(wantDec) || normDec(balDec) != normDec(wantDec) ||
			sqlCash != wantCash || balCash != wantCash || sqlUnits != wantUnits || balUnits != wantUnits {
			t.Fatalf("[%s] zero-drift parity mismatch: factSum=(%s, %s, %s) balTbl=(%s, %s, %s) want=(%s, %s, %s)",
				stage, sqlDec, sqlCash, sqlUnits, balDec, balCash, balUnits, wantDec, wantCash, wantUnits)
		}
	}
	assertLedgerParity("initial", wantDecMain, wantCashMain, wantUnitsMain)

	// Verify L3 has reversed=true and L1 has reversed=false in SQL projection!
	var l1Rev, l3Rev bool
	if err := pool.QueryRow(ctx, fmt.Sprintf(`select (select reversed from %q.%q where id = 'L1'), (select reversed from %q.%q where id = 'L3')`, schema, ledgerTbl, schema, ledgerTbl)).
		Scan(&l1Rev, &l3Rev); err != nil {
		t.Fatalf("query reversed flags: %v", err)
	}
	if l1Rev || !l3Rev {
		t.Fatalf("expected L1.reversed=false and L3.reversed=true, got L1=%v L3=%v", l1Rev, l3Rev)
	}

	// Verify role-restricted (secretmemo), D5-marked (costsecret, margin), and protected nested lines subfield (supplierquote) are 100% stripped from main tables AND _changes!
	assertNoLeak := func(stage string, secrets ...string) {
		t.Helper()
		var dump string
		err := pool.QueryRow(ctx, fmt.Sprintf(`select
			coalesce((select jsonb_agg(to_jsonb(r))::text from %q.%q r), '') ||
			coalesce((select jsonb_agg(fields)::text from %q.%q), '') ||
			coalesce((select jsonb_agg(to_jsonb(o))::text from %q.%q o), '') ||
			coalesce((select jsonb_agg(fields)::text from %q.%q), '')`,
			schema, ledgerTbl, schema, ledgerTbl+"_changes", schema, orderTbl, schema, orderTbl+"_changes")).Scan(&dump)
		if err != nil {
			t.Fatalf("[%s] dump projected tables: %v", stage, err)
		}
		for _, secret := range secrets {
			if strings.Contains(dump, secret) {
				t.Fatalf("[%s] governed SQL projection leaked sensitive value %q in dump: %s", stage, secret, dump)
			}
		}
		if !strings.Contains(dump, "GEAR-A1-REV2") || !strings.Contains(dump, "79.96") {
			t.Fatalf("[%s] governed SQL projection lost public fields or exact formula linetotal (79.96): %s", stage, dump)
		}
	}
	assertNoLeak("initial-redaction",
		"DIRECTOR-ONLY-MEMO-771", "DIRECTOR-ONLY-MEMO-772", "TO-BE-REVERSED",
		"41.23", "52.10", "18.74", "27.86", // costsecret & derived margin values
		"costsecret", "margin", "secretmemo",
	)

	// Verify native Go `type: "lines"` subfield redaction across both live jsonb column and `_changes` history.
	{
		nativeStore := records.NewStore()
		nativeInfo, err := records.Describe("k90native", platform.RecordType{Type: "k90native.quote", Title: "Native Quote", Model: k90NativeQuote{}}, nil)
		if err != nil {
			t.Fatalf("Describe native lines model: %v", err)
		}
		if err := nativeStore.Install(nativeInfo); err != nil {
			t.Fatalf("Install native lines model: %v", err)
		}
		qVal := k90NativeQuote{
			Record: platform.Record{ID: "NQ-1", Revision: 1},
			Title:  "Industrial Rotor Quote",
			Items: []k90NativeLine{
				{SKU: "ROTOR-X1", SupplierQuote: "QUOTE-CONFIDENTIAL-881", InternalRate: "RATE-SECRET-99"},
			},
		}
		beforeLines, _ := json.Marshal([]k90NativeLine{{SKU: "ROTOR-X0", SupplierQuote: "QUOTE-CONFIDENTIAL-880", InternalRate: "RATE-SECRET-98"}})
		afterLines, _ := json.Marshal(qVal.Items)
		qElem := reflect.New(reflect.TypeFor[k90NativeQuote]()).Elem()
		qElem.Set(reflect.ValueOf(qVal))
		nativeRow := &records.Row{
			Value: qElem,
			History: []records.RecordChange{{
				Change: "edit", Schema: "k90native.quote.edit", By: "analyst", At: invariantClock,
				Fields: []records.FieldChange{{Field: "items", Before: beforeLines, After: afterLines}},
			}},
		}
		if err := nativeStore.Type("k90native.quote").SetRow("NQ-1", nativeRow); err != nil {
			t.Fatalf("SetRow native lines: %v", err)
		}
		linesTenant := live.ID + "-lines"
		_, err = records.ProjectSQL(ctx, pool, linesTenant, nativeStore, func(_ context.Context, fn func(*records.Store)) error {
			fn(nativeStore)
			return nil
		})
		if err != nil {
			t.Fatalf("ProjectSQL native lines: %v", err)
		}
		linesSchema := records.ProjectionSchema(linesTenant)
		var linesDump string
		if err := pool.QueryRow(ctx, fmt.Sprintf(`select coalesce((select jsonb_agg(to_jsonb(q))::text from %q.k90native_quote q), '') || coalesce((select jsonb_agg(fields)::text from %q.k90native_quote_changes), '')`, linesSchema, linesSchema)).Scan(&linesDump); err != nil {
			t.Fatalf("dump native lines projection: %v", err)
		}
		for _, leaked := range []string{"QUOTE-CONFIDENTIAL-880", "QUOTE-CONFIDENTIAL-881", "RATE-SECRET-98", "RATE-SECRET-99", "supplierquote", "internalrate"} {
			if strings.Contains(linesDump, leaked) {
				t.Fatalf("native lines SQL projection leaked protected subfield %q: %s", leaked, linesDump)
			}
		}
		if !strings.Contains(linesDump, "ROTOR-X1") || !strings.Contains(linesDump, "ROTOR-X0") {
			t.Fatalf("native lines SQL projection lost public line SKU fields: %s", linesDump)
		}
	}

	// Retroactively add D5 markings to `classifiedtag` and republish: must drop column AND scrub historical "PRE-MARKING-SECRET-991" from _changes!
	ledgerFields[5]["markings"] = map[string]any{"level": "confidential", "compartments": []string{"audit"}}
	live.accept(t, "build.object.edit", build.ObjectType, "K90-LEDGER", map[string]any{"fields": ledgerFields})
	live.accept(t, "build.object.publish", build.ObjectType, "K90-LEDGER", nil)
	if err := proj1.Flush(ctx); err != nil {
		t.Fatalf("Flush after retroactive marking: %v", err)
	}
	assertNoLeak("retroactive-marking-scrub",
		"PRE-MARKING-SECRET-991", "classifiedtag",
		"DIRECTOR-ONLY-MEMO-771",
	)
	cpAfterMark, _, err := proj1.Checkpoint(ctx)
	if err != nil || cpAfterMark.AppliedSeq <= cp1.AppliedSeq {
		t.Fatalf("expected checkpoint applied_seq to advance after marking publish Flush: before=%d after=%+v err=%v", cp1.AppliedSeq, cpAfterMark, err)
	}

	// 4. Simulate Crash Before Flush & Verify Incremental Durable Checkpoint Resume (`Generation` stays 1).
	live.Projection.Lock()
	live.Projection.SetTouched(nil)
	live.Projection.Unlock()
	preCrashSeq := cpAfterMark.AppliedSeq

	for i := 1; i <= 20; i++ {
		id := fmt.Sprintf("L-CRASH-%02d", i)
		mustSubmitRaw(analyst, "k90-crash-"+id, ledgerType+".create", ledgerType, id, fmt.Sprintf(`{
			"account": "ACC-MAIN",
			"on": "2026-12-05",
			"decamount": 0.1,
			"cash": {"amount": 10, "currency": "CNY"},
			"units": 2,
			"secretmemo": "CRASH-SECRET-%d",
			"classifiedtag": "CRASH-CLASSIFIED-%d"
		}`, i, i))
	}
	// Reverse L-CRASH-20 during the un-flushed crash window to verify reversal cascade on resume!
	mustSubmitRaw(analyst, "k90-crash-rev20", ledgerType+".reverse", ledgerType, "L-CRASH-20", `{"on": "2026-12-06"}`)
	// Net addition from 20 facts minus 1 reversal = 19 * 0.1 = 1.9, cash +190, units +38!
	wantDecPostCrash := "12345678901234567892.323456789012345679"
	wantCashPostCrash := "9007199254741183"
	wantUnitsPostCrash := "9007199254741031"

	// Confirm durable checkpoint in PostgreSQL is STILL at preCrashSeq prior to restart!
	cpFrozen, _, err := persistence.LoadSQLProjectionCheckpoint(ctx, pool, live.ID)
	if err != nil || cpFrozen.AppliedSeq != preCrashSeq {
		t.Fatalf("expected frozen pre-crash checkpoint %d, got %+v err=%v", preCrashSeq, cpFrozen, err)
	}

	// Restart projection (`ProjectSQL` crash resume):
	proj2, err := records.ProjectSQL(ctx, pool, live.ID, live.Projection, live.readRecords)
	if err != nil {
		t.Fatalf("ProjectSQL crash resume: %v", err)
	}
	cpResumed, _, err := proj2.Checkpoint(ctx)
	if err != nil || cpResumed.AppliedSeq <= preCrashSeq || cpResumed.Generation != 1 {
		t.Fatalf("expected incremental crash resume (Generation=1, AppliedSeq>%d), got %+v err=%v", preCrashSeq, cpResumed, err)
	}
	assertLedgerParity("crash-resumed", wantDecPostCrash, wantCashPostCrash, wantUnitsPostCrash)
	assertNoLeak("crash-resumed-redaction", "CRASH-SECRET-1", "CRASH-CLASSIFIED-1", "PRE-MARKING-SECRET-991")

	var lCrash20Rev bool
	if err := pool.QueryRow(ctx, fmt.Sprintf(`select reversed from %q.%q where id = 'L-CRASH-20'`, schema, ledgerTbl)).Scan(&lCrash20Rev); err != nil || !lCrash20Rev {
		t.Fatalf("expected L-CRASH-20.reversed=true after crash resume, got rev=%v err=%v", lCrash20Rev, err)
	}

	// 5. Corrupt analytical table & verify one-step atomic `Rebuild(ctx)` restores exact parity and ReaderRole grants!
	if _, err := pool.Exec(ctx, fmt.Sprintf(`delete from %q.%q; delete from %q.%q`, schema, ledgerTbl, schema, orderTbl)); err != nil {
		t.Fatalf("simulate analytical table corruption: %v", err)
	}
	if err := proj2.Rebuild(ctx); err != nil {
		t.Fatalf("proj2.Rebuild: %v", err)
	}
	cpRebuilt, _, err := proj2.Checkpoint(ctx)
	if err != nil || cpRebuilt.Generation != 2 || cpRebuilt.AppliedSeq < cpResumed.AppliedSeq {
		t.Fatalf("expected Generation=2 after Rebuild, got %+v err=%v", cpRebuilt, err)
	}
	assertLedgerParity("post-rebuild", wantDecPostCrash, wantCashPostCrash, wantUnitsPostCrash)
	assertNoLeak("post-rebuild-redaction", "CRASH-SECRET-1", "CRASH-CLASSIFIED-1", "PRE-MARKING-SECRET-991")

	readerRole := records.ReaderRole(live.ID)
	var hasSelectGrant bool
	if err := pool.QueryRow(ctx, `select has_table_privilege($1, $2, 'SELECT')`, readerRole, schema+"."+ledgerTbl).Scan(&hasSelectGrant); err != nil || !hasSelectGrant {
		t.Fatalf("expected ReaderRole %s to retain SELECT privilege after Rebuild: has=%v err=%v", readerRole, hasSelectGrant, err)
	}

	// 6. High-Conflict Single-Lane Contention Benchmark (32 concurrent workers, mixed hot-record ExpectedRevision conflicts + parallel ledger writes).
	const workers = 32
	const opsPerWorker = 10
	mustSubmitRaw(analyst, "k90-hot-init", orderType+".create", orderType, "HOT-ORD", `{"code":"HOT-001","unitprice":10.5,"qty":1,"costsecret":5.25}`)

	var wg sync.WaitGroup
	latencies := make([]time.Duration, workers*opsPerWorker)
	var acceptedHot, conflictHot, acceptedLedger int64
	var countMu sync.Mutex

	conflictStart := time.Now()
	for w := range workers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for step := range opsPerWorker {
				idx := workerID*opsPerWorker + step
				t0 := time.Now()
				if step%2 == 0 {
					// High-conflict hot-key write racing on ExpectedRevision=1..(step+1)
					refusal := submitRawAs(analyst, fmt.Sprintf("k90-hot-%d-%d", workerID, step), orderType+".edit", orderType, "HOT-ORD",
						fmt.Sprintf(`{"qty": %d}`, step+2), int64(step+1))
					latencies[idx] = time.Since(t0)
					countMu.Lock()
					if refusal == nil {
						acceptedHot++
					} else if refusal.Code == pb.ErrorCode_ERROR_CODE_CONFLICT {
						conflictHot++
					} else {
						countMu.Unlock()
						t.Errorf("unexpected hot-key refusal: %+v", refusal)
						return
					}
					countMu.Unlock()
				} else {
					// Concurrent ledger fact append on ACC-CONC
					lid := fmt.Sprintf("L-CONC-%02d-%02d", workerID, step)
					refusal := submitRawAs(analyst, "k90-"+lid, ledgerType+".create", ledgerType, lid,
						`{"account":"ACC-CONC","on":"2026-12-07","decamount":1.25,"cash":{"amount":125,"currency":"CNY"},"units":1}`)
					latencies[idx] = time.Since(t0)
					if refusal != nil {
						t.Errorf("concurrent ledger post %s failed: %+v", lid, refusal)
						return
					}
					countMu.Lock()
					acceptedLedger++
					countMu.Unlock()
				}
			}
		}(w)
	}
	wg.Wait()
	conflictWall := time.Since(conflictStart)
	slices.Sort(latencies)
	p50 := latencies[len(latencies)*50/100]
	p95 := latencies[len(latencies)*95/100]
	pMax := latencies[len(latencies)-1]

	if acceptedHot == 0 || conflictHot == 0 || acceptedLedger != int64(workers*(opsPerWorker/2)) {
		t.Fatalf("unexpected contention outcome: acceptedHot=%d conflictHot=%d acceptedLedger=%d", acceptedHot, conflictHot, acceptedLedger)
	}

	flushStart := time.Now()
	if err := proj2.Flush(ctx); err != nil {
		t.Fatalf("Flush after high-conflict burst: %v", err)
	}
	flushElapsed := time.Since(flushStart)

	var concDec, concCash, concUnits string
	if err := pool.QueryRow(ctx, fmt.Sprintf(`select sum(decamount)::text, sum(cash_amount)::text, sum(units)::text from %q.%q where account = 'ACC-CONC'`, schema, ledgerTbl)).
		Scan(&concDec, &concCash, &concUnits); err != nil {
		t.Fatalf("query ACC-CONC sum: %v", err)
	}
	wantConcDec, _ := platform.ParseDecimal(fmt.Sprintf("%d", acceptedLedger))
	fiveQuarters, _ := platform.ParseDecimal("1.25")
	wantConcDec, _ = wantConcDec.Mul(fiveQuarters)
	gotConcDec, _ := platform.ParseDecimal(concDec)
	if gotConcDec.Cmp(wantConcDec) != 0 || concCash != fmt.Sprintf("%d", acceptedLedger*125) || concUnits != fmt.Sprintf("%d", acceptedLedger) {
		t.Fatalf("ACC-CONC parity mismatch: got (%s, %s, %s), want (%s, %d, %d)",
			concDec, concCash, concUnits, wantConcDec.String(), acceptedLedger*125, acceptedLedger)
	}
	t.Logf("[K90 High-Conflict Single-Lane Report] submissions=%d (workers=%d) accepted_hot=%d conflict_refused=%d accepted_ledger=%d wall=%s throughput=%.1f ops/s P50=%s P95=%s Max=%s incremental_flush=%s",
		workers*opsPerWorker, workers, acceptedHot, conflictHot, acceptedLedger,
		conflictWall.Round(time.Millisecond), float64(workers*opsPerWorker)/conflictWall.Seconds(),
		p50.Round(time.Microsecond), p95.Round(time.Microsecond), pMax.Round(time.Microsecond), flushElapsed.Round(time.Microsecond))

	// Verify deterministic replay parity after high-conflict concurrent race!
	persistedEntries, err := hostJournal.Entries(ctx, live.ID, 0)
	if err != nil {
		t.Fatalf("read persisted journal entries: %v", err)
	}
	hostEntries := make([]Entry, len(persistedEntries))
	for i, pe := range persistedEntries {
		hostEntries[i] = Entry{
			App:       pe.App,
			Kind:      pe.Kind,
			Principal: pe.Principal,
			Body:      pe.Body,
			At:        pe.At,
			Versions:  pe.Versions,
			Epoch:     pe.Epoch,
		}
	}
	replayed := live.restore(t, hostEntries, seats...)
	if !reflect.DeepEqual(live.recordImage(t), replayed.recordImage(t)) {
		t.Fatal("single-Lane high-conflict replay diverged from live recordImage")
	}

	// 7. 1,000,000-Row Analytical Projection Rebuild, Exact Aggregation & O(delta) Crash-Resume Capacity Benchmark.
	const millionRows = 1_000_000
	const millionType = "invariantproject.k90million"
	live.accept(t, "build.object.create", build.ObjectType, "K90-MILLION", map[string]any{
		"name":  "k90million",
		"title": "K90 Million",
		"fields": []map[string]any{
			{"name": "decamount", "title": "Decimal Amount", "type": "decimal", "required": true},
			{"name": "wallet", "title": "Wallet", "type": "money", "required": true},
			{"name": "seqnum", "title": "Sequence Number", "type": "integer", "required": true},
			{"name": "classified", "title": "Classified", "type": "text", "markings": map[string]any{"level": "confidential", "compartments": []string{"audit"}}},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "K90-MILLION", nil)
	if err := proj2.Flush(ctx); err != nil {
		t.Fatalf("Flush million schema: %v", err)
	}
	cpBefore1M, _, err := proj2.Checkpoint(ctx)
	if err != nil {
		t.Fatalf("checkpoint before 1M: %v", err)
	}
	baseSeq := cpBefore1M.AppliedSeq

	seedStart := time.Now()
	// Populate 1,000,000 authoritative record images at current committed sequence `baseSeq`:
	//   decamount_i = i * 0.0001 + 0.1
	//   wallet_i    = 100 + (i % 100) CNY minor units
	//   seqnum_i    = 9007199254740992 + i  (> 2^53!)
	//   classified  = 'SECRET-1M-' || i     (must be 100% stripped across all 1,000,000 rows!)
	if _, err := pool.Exec(ctx, `insert into runtime_records (tenant, type, id, image, query, history_count, seq, history_head)
		select
			$1,
			$2,
			'M-' || lpad(g::text, 7, '0'),
			convert_to(
				'{"type":"invariantproject.k90million","id":"M-' || lpad(g::text, 7, '0') ||
				'","value":{"id":"M-' || lpad(g::text, 7, '0') ||
				'","revision":1,"decamount":' || ((g::numeric * 0.0001) + 0.1)::text ||
				',"wallet":{"amount":' || (100 + (g % 100))::text || ',"currency":"CNY"}' ||
				',"seqnum":' || (9007199254740992::bigint + g)::text ||
				',"classified":"SECRET-1M-' || g::text || '"},"history":[]}',
				'UTF8'
			),
			'{}'::jsonb,
			0,
			$3,
			''
		from generate_series(1, $4::bigint) as g`,
		live.ID, millionType, baseSeq, int64(millionRows)); err != nil {
		t.Fatalf("seed 1,000,000 runtime_records: %v", err)
	}
	live.invalidateReadImage()
	seedElapsed := time.Since(seedStart)

	rebuildStart := time.Now()
	if err := proj2.Rebuild(ctx); err != nil {
		t.Fatalf("1,000,000-row proj2.Rebuild failed: %v", err)
	}
	rebuildElapsed := time.Since(rebuildStart)

	const millionTbl = "invariantproject_k90million"
	aggStart := time.Now()
	var gotCount int64
	var gotSumDec, gotSumWallet, gotSumSeq string
	if err := pool.QueryRow(ctx, fmt.Sprintf(`select count(*), sum(decamount)::text, sum(wallet_amount)::text, sum(seqnum)::text from %q.%q`, schema, millionTbl)).
		Scan(&gotCount, &gotSumDec, &gotSumWallet, &gotSumSeq); err != nil {
		t.Fatalf("query 1,000,000-row aggregation: %v", err)
	}
	aggElapsed := time.Since(aggStart)

	if gotCount != millionRows {
		t.Fatalf("1M projection count = %d, want %d", gotCount, millionRows)
	}
	// Exact mathematical expectations for i = 1..1,000,000:
	// 1) sum(i * 0.0001 + 0.1) = 0.0001 * (1000000 * 1000001 / 2) + 100000 = 50000050 + 100000 = 50100050
	parsedMillionDec, err := platform.ParseDecimal(gotSumDec)
	if err != nil || parsedMillionDec.String() != "50100050" {
		t.Fatalf("1M decimal SUM = %q (parsed %v, err=%v), want exact 50100050 (zero drift)", gotSumDec, parsedMillionDec, err)
	}
	// 2) sum(100 + (i % 100)) across 10,000 full cycles of 0..99: 1,000,000 * 100 + 10,000 * (99*100/2) = 100,000,000 + 49,500,000 = 149,500,000
	if gotSumWallet != "149500000" {
		t.Fatalf("1M wallet_amount SUM = %q, want exact 149500000", gotSumWallet)
	}
	// 3) sum(9007199254740992 + i) = 1000000 * 9007199254740992 + 500000500000 = 9007199255240992500000 (22-digit exact integer!)
	wantBigSeqSum := new(big.Int).Mul(big.NewInt(millionRows), big.NewInt(9007199254740992))
	wantBigSeqSum.Add(wantBigSeqSum, big.NewInt(500000500000))
	if gotSumSeq != wantBigSeqSum.String() {
		t.Fatalf("1M >2^53 bigint SUM = %q, want exact 22-digit %s", gotSumSeq, wantBigSeqSum.String())
	}

	// Verify marked column `classified` does not exist in 1,000,000-row projected table!
	var hasClassifiedCol bool
	if err := pool.QueryRow(ctx, `select exists(select 1 from pg_attribute where attrelid = $1::regclass and attname = 'classified' and not attisdropped)`, schema+"."+millionTbl).
		Scan(&hasClassifiedCol); err != nil || hasClassifiedCol {
		t.Fatalf("1M projected table must strip marked column 'classified': exists=%v err=%v", hasClassifiedCol, err)
	}

	// Simulate crash on 1,000,000-row tenant, append 10 new authoritative rows via live.Submit, and verify O(delta) crash-resume speed & exactness!
	live.Projection.Lock()
	live.Projection.SetTouched(nil)
	live.Projection.Unlock()
	for k := 1; k <= 10; k++ {
		id := fmt.Sprintf("M-%07d", millionRows+k)
		mustSubmitRaw(analyst, "k90-1m-tail-"+id, millionType+".create", millionType, id,
			`{"decamount": 0.25, "wallet": {"amount": 250, "currency": "CNY"}, "seqnum": 10, "classified": "TAIL-SECRET"}`)
	}
	resume1MStart := time.Now()
	proj3, err := records.ProjectSQL(ctx, pool, live.ID, live.Projection, live.readRecords)
	if err != nil {
		t.Fatalf("1M crash-resume ProjectSQL failed: %v", err)
	}
	resume1MElapsed := time.Since(resume1MStart)

	var afterTailCount int64
	var afterTailDec, afterTailWallet, afterTailSeq string
	if err := pool.QueryRow(ctx, fmt.Sprintf(`select count(*), sum(decamount)::text, sum(wallet_amount)::text, sum(seqnum)::text from %q.%q`, schema, millionTbl)).
		Scan(&afterTailCount, &afterTailDec, &afterTailWallet, &afterTailSeq); err != nil {
		t.Fatalf("query post-resume 1M+10 aggregation: %v", err)
	}
	parsedAfterDec, _ := platform.ParseDecimal(afterTailDec)
	wantAfterSeq := new(big.Int).Add(wantBigSeqSum, big.NewInt(100))
	if afterTailCount != millionRows+10 || cmp.Or(parsedAfterDec.String()) != "50100052.5" || afterTailWallet != "149502500" || afterTailSeq != wantAfterSeq.String() {
		t.Fatalf("post-resume 1M+10 parity mismatch: count=%d dec=%s wallet=%s seq=%s",
			afterTailCount, parsedAfterDec.String(), afterTailWallet, afterTailSeq)
	}
	cpFinal, _, _ := proj3.Checkpoint(ctx)
	t.Logf("[K90 1,000,000-Row Capacity Report] rows=%d seed=%s full_rebuild=%s (%.0f rows/s) exact_sql_sum=%s crash_resume_10_delta_over_1M=%s checkpoint_seq=%d gen=%d",
		millionRows, seedElapsed.Round(time.Millisecond),
		rebuildElapsed.Round(time.Millisecond), float64(millionRows)/rebuildElapsed.Seconds(),
		aggElapsed.Round(time.Millisecond), resume1MElapsed.Round(time.Millisecond),
		cpFinal.AppliedSeq, cpFinal.Generation)
}
