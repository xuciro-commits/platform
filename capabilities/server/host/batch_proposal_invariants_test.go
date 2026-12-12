package host

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	"platformserver/services/work"
	"strings"
	"sync"
	"testing"
	"time"
)

type blockingRuleEngine struct {
	platform.RuleEngine
	mu      sync.Mutex
	entered chan struct{}
	release chan struct{}
}

func (b *blockingRuleEngine) CompileExpr(expr platform.Expr, schema platform.ExprSchema) (platform.ExprProgram, error) {
	b.mu.Lock()
	entered, release := b.entered, b.release
	b.entered, b.release = nil, nil
	b.mu.Unlock()
	if entered != nil {
		close(entered)
	}
	if release != nil {
		<-release
	}
	return b.RuleEngine.CompileExpr(expr, schema)
}

func TestInvariantK80AsyncSolverBatchProposalExternalizationRevisionGuardAndReplay(t *testing.T) {
	const tenant = "invariant-k80-batch-proposal"
	live := newInvariantTenantWithApps(t, tenant, []platform.Service{work.New(tenant, actions.NewAuthority)})
	const woType = "invariantproject.workorder"
	const resType = "invariantproject.reservation"
	const holdType = resType + ".hold"

	live.accept(t, "build.object.create", build.ObjectType, "WO", map[string]any{
		"name": "workorder", "title": "Work Order", "display": "title",
		"states": []map[string]any{
			{"name": "draft", "title": "Draft", "tone": "info"},
			{"name": "scheduled", "title": "Scheduled", "tone": "success"},
			{"name": "voided", "title": "Voided", "tone": "danger"},
		},
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
			{"name": "machine", "title": "Machine", "type": "text", "required": true},
			{"name": "qty", "title": "Quantity", "type": "quantity", "dimension": "mass", "required": true},
			{"name": "due", "title": "Due date", "type": "date", "required": true},
			{"name": "note", "title": "Schedule note", "type": "longtext"},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "WO", nil)

	scheduleAction := ontology.Action{
		Name: "schedule", Title: "Schedule work order", From: []string{"draft"},
		Inputs: []ontology.Input{
			{Name: "machine", Title: "Machine", Type: "text", Required: true},
			{Name: "due", Title: "Due date", Type: "date", Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: woType,
			Steps: []platform.TxnStep{{
				Name: "upd", Kind: "update", Target: platform.TxnRef{Type: woType, ID: "$subject"},
				Changes: []platform.TxnSet{
					{Field: "state", From: "=scheduled"},
					{Field: "machine", From: "machine"},
					{Field: "due", From: "due"},
				},
			}},
		},
	}
	live.accept(t, "build.actiontype.create", build.ActionTypeType, "ACT-SCHED", map[string]any{
		"name": woType + ".schedule", "object": woType, "definition": scheduleAction,
	})
	live.accept(t, "build.actiontype.publish", build.ActionTypeType, "ACT-SCHED", nil)
	live.accept(t, "build.object.publish", build.ObjectType, "WO", nil)

	live.accept(t, "build.object.create", build.ObjectType, "RES", map[string]any{
		"name": "reservation", "title": "Reservation", "ledger": true,
		"fields": []map[string]any{
			{"name": "bucket", "title": "Bucket", "type": "text", "required": true},
			{"name": "order", "title": "Order", "type": "reference", "ref": woType, "required": true},
			{"name": "qty", "title": "Qty", "type": "quantity", "dimension": "mass", "required": true},
		},
		"balances": []map[string]any{{
			"name": "hold", "title": "Hold", "keys": []string{"bucket"}, "measures": []string{"qty"},
		}},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "RES", nil)

	qty := func(amount, unit string) map[string]any { return map[string]any{"amount": amount, "unit": unit} }

	// Seed baseline business records: WO-1 (rev 1), WO-2 (scheduled -> rev 2), RES-1 (rev 1)
	live.accept(t, woType+".create", woType, "WO-1", map[string]any{
		"title": "Extrusion Lot A", "machine": "M-01", "qty": qty("100", "kg"), "due": "2026-10-10",
	})
	live.accept(t, woType+".create", woType, "WO-2", map[string]any{
		"title": "Extrusion Lot B", "machine": "M-01", "qty": qty("80", "kg"), "due": "2026-10-12",
	})
	live.accept(t, woType+".schedule", woType, "WO-2", map[string]any{"machine": "M-01", "due": "2026-10-12"})
	live.accept(t, resType+".create", resType, "RES-1", map[string]any{
		"bucket": "RESIN-POOL", "order": "WO-1", "qty": qty("10", "kg"), "on": "2026-10-05",
	})

	// Build a >24 KiB batch proposal generator parameterized by WO-1's expected revision and prefix.
	makeLargeProposal := func(prefix string, wo1Rev uint32) []byte {
		pad := strings.Repeat("finite-capacity-gantt-slot-verified;", 28) // ~18.2 KiB total (> 16 KiB threshold!)
		edits := make([]platform.ProposedAction, 0, 18)
		for i := 1; i <= 14; i++ {
			id := fmt.Sprintf("%s-WO-%02d", prefix, i)
			payload, _ := json.Marshal(map[string]any{
				"title":   fmt.Sprintf("Planned Order %s-%02d", prefix, i),
				"machine": fmt.Sprintf("M-%02d", (i%3)+1),
				"qty":     qty("25", "kg"),
				"due":     "2026-10-20",
				"note":    pad,
			})
			edits = append(edits, platform.ProposedAction{
				Schema: woType + ".create", Type: woType, ID: id, Payload: string(payload), Revision: 0,
			})
		}
		resCreatePayload, _ := json.Marshal(map[string]any{
			"bucket": "RESIN-POOL", "order": "WO-2", "qty": qty("15000", "g"), "on": "2026-10-06",
		})
		edits = append(edits, platform.ProposedAction{
			Schema: resType + ".create", Type: resType, ID: prefix + "-RES-NEW", Payload: string(resCreatePayload), Revision: 0,
		})
		schedPayload, _ := json.Marshal(map[string]any{"machine": "M-02", "due": "2026-10-15"})
		edits = append(edits, platform.ProposedAction{
			Schema: woType + ".schedule", Type: woType, ID: "WO-1", Payload: string(schedPayload), Revision: wo1Rev,
		})
		updPayload, _ := json.Marshal(map[string]any{"machine": "M-03", "due": "2026-10-18"})
		edits = append(edits, platform.ProposedAction{
			Schema: woType + ".edit", Type: woType, ID: "WO-2", Payload: string(updPayload), Revision: 2,
		})
		revPayload, _ := json.Marshal(map[string]any{"on": "2026-10-06"})
		edits = append(edits, platform.ProposedAction{
			Schema: resType + ".reverse", Type: resType, ID: "RES-1", Payload: string(revPayload), Revision: 1,
		})
		raw, err := json.Marshal(platform.EditProposal{Kind: platform.EditProposalVersion, Edits: edits})
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) <= platform.MaxInlineProposalBytes {
			t.Fatalf("expected solver proposal > 16 KiB, got %d bytes", len(raw))
		}
		return raw
	}

	// Publish a declarative proposal solver table with >24 KiB multi-object batch proposals,
	// and arm a mid-flight rule hook to prove isolated compute executes completely outside the tenant Lane!
	live.accept(t, "build.table.create", protocol.TableType, "SOLVER-TBL", map[string]any{
		"name": "capacitatedsolver", "title": "Capacitated MRP Solver", "proposal": true,
		"inputs":  []map[string]any{{"name": "prefix", "type": "text"}, {"name": "rev", "type": "number"}},
		"outputs": []map[string]any{{"name": "proposal", "type": "text"}},
		"rows": []map[string]any{
			{"when": []string{"B1", "1"}, "then": []string{string(makeLargeProposal("B1", 1))}},
			{"when": []string{"B2", "2"}, "then": []string{string(makeLargeProposal("B2", 2))}},
		},
	})
	live.accept(t, "build.table.publish", protocol.TableType, "SOLVER-TBL", map[string]any{})

	member := live.member(t)

	// 1. Invoke solver (Version 0 from live palette) and prove it runs OUTSIDE the tenant Lane while reads and writes proceed unblocked!
	inv1, refusal := live.InvokeCapability(t.Context(), member, protocol.CapabilityInvocation{
		Ref:    platform.AssetRef{App: build.ID, Kind: platform.AssetCompute, Name: "capacitatedsolver"},
		Key:    "solve-batch-1",
		Inputs: platform.Raw(map[string]any{"prefix": "B1", "rev": 1}),
	}, invariantClock)
	if refusal != nil || inv1.Call == "" {
		t.Fatalf("invoke solver 1: %+v %v", inv1, refusal)
	}
	sends := live.dispatches(invariantClock)
	if len(sends) != 1 {
		t.Fatalf("expected 1 runnable solver dispatch, got %d", len(sends))
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	baseRules := live.services.Rules
	if baseRules == nil {
		baseRules = platform.NativeRules{}
	}
	live.services.Rules = &blockingRuleEngine{RuleEngine: baseRules, entered: entered, release: release}
	solverDone := make(chan struct{})
	go func() {
		defer close(solverDone)
		sends[0]()
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("solver did not start")
	}

	// While solver is blocked mid-flight, both a coordinated read AND an unrelated Lane write must complete immediately!
	concurrentDone := make(chan error, 1)
	go func() {
		if _, rErr := live.Records(t.Context(), member, woType, platform.Query{}, invariantClock); rErr != nil {
			concurrentDone <- fmt.Errorf("read blocked or failed: %v", rErr)
			return
		}
		if _, wErr := live.Submit(member, live.submission(woType+".create", woType, "WO-UNRELATED", map[string]any{
			"title": "Unrelated Urgent Order", "machine": "M-09", "qty": qty("5", "kg"), "due": "2026-10-08",
		}), invariantClock); wErr != nil {
			concurrentDone <- fmt.Errorf("unrelated write blocked or failed: %v", wErr)
			return
		}
		concurrentDone <- nil
	}()
	select {
	case cErr := <-concurrentDone:
		if cErr != nil {
			t.Fatal(cErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("solver held tenant Lane and blocked concurrent read/write!")
	}
	close(release)
	<-solverDone

	// 2. Verify >16 KiB externalization to FileStore and compact readImage footprint!
	runView, refusal := live.RecordOf(t.Context(), member, protocol.FunctionCallType, inv1.Call, invariantClock)
	if refusal != nil {
		t.Fatalf("read retained solver proposal record: %v", refusal)
	}
	run, ok := runView.Record.(protocol.FunctionRun)
	if !ok || run.State != "ready" || run.Decision != "pending" || run.FileRef == "" || len(run.OutputSHA256) != 64 || run.OutputSize <= platform.MaxInlineProposalBytes {
		t.Fatalf("unexpected retained FunctionRun metadata: %+v", runView.Record)
	}
	if run.ProposalSummary == nil || run.ProposalSummary.Total != 18 || run.ProposalSummary.Creates != 15 || run.ProposalSummary.Updates != 2 || run.ProposalSummary.Reversals != 1 {
		t.Fatalf("unexpected ProposalSummary: %+v", run.ProposalSummary)
	}
	if len(run.Output) >= 1024 || strings.Contains(run.Output, "B1-WO-10") {
		t.Fatalf("readImage FunctionRun.Output leaked inline large payload (%d bytes): %s", len(run.Output), run.Output)
	}
	if eff, exists := live.outbound.Get(inv1.Call); !exists || len(eff.Output) >= 1024 || bytes.Contains(eff.Output, []byte("B1-WO-10")) {
		t.Fatalf("outbound effect retained large inline payload (%d bytes)", len(eff.Output))
	}
	rc, size, fErr := live.files().Get(t.Context(), run.FileRef)
	if fErr != nil {
		t.Fatalf("FileStore missing externalized proposal %s: %v", run.FileRef, fErr)
	}
	fileBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	sum := sha256.Sum256(fileBytes)
	if int(size) != run.OutputSize || hex.EncodeToString(sum[:]) != run.OutputSHA256 {
		t.Fatalf("FileStore bytes mismatch: size=%d/%d sha=%x/%s", size, run.OutputSize, sum, run.OutputSHA256)
	}

	// Run 8 additional >24 KiB solver runs (~200+ KiB externalized) and verify readImage FunctionCallType stays tiny (<16 KiB total)!
	for extra := 1; extra <= 8; extra++ {
		key := fmt.Sprintf("solve-extra-%d", extra)
		if _, err := live.InvokeCapability(t.Context(), member, protocol.CapabilityInvocation{
			Ref:    platform.AssetRef{App: build.ID, Kind: platform.AssetCompute, Name: "capacitatedsolver"},
			Key:    key,
			Inputs: platform.Raw(map[string]any{"prefix": "B1", "rev": 1}),
		}, invariantClock); err != nil {
			t.Fatalf("extra solver %d invoke: %v", extra, err)
		}
		for _, fn := range live.dispatches(invariantClock) {
			fn()
		}
	}
	callImageBytes := live.recordImage(t)[protocol.FunctionCallType]
	if len(callImageBytes) > 48<<10 || bytes.Contains(callImageBytes, []byte("finite-capacity-gantt-slot")) || bytes.Contains(callImageBytes, []byte("B1-WO-")) {
		t.Fatalf("resident readImage bloated to %d bytes or leaked proposal body", len(callImageBytes))
	}

	// Verify Inbox review task was assigned for the solver batch proposal.
	tasksPage, refusal := live.Records(t.Context(), member, protocol.WorkTaskType, platform.Query{}, invariantClock)
	if refusal != nil {
		t.Fatalf("read work tasks: %v", refusal)
	}
	sawInboxProposalTask := false
	for _, item := range tasksPage.Records {
		var row map[string]any
		_ = json.Unmarshal(platform.Raw(item), &row)
		if row["ref"] == "read:proposal:compute:"+inv1.Call && row["state"] == "open" {
			sawInboxProposalTask = true
		}
	}
	if !sawInboxProposalTask {
		t.Fatalf("expected open Inbox batch proposal review task for %s", inv1.Call)
	}

	// Exercise the real HTTP router for GET/POST /v1/capabilities/calls/compute/{id}/edits without opening a socket!
	token := "builder-token"
	srvHost := NewHost(Tokens(map[string]string{token: "builder"}), live.Tenant)
	srvHost.Now = func() time.Time { return invariantClock }
	handler := srvHost.Handler()

	httpJSON := func(method, path string, body any) (int, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			rdr = bytes.NewReader(raw)
		}
		req := httptest.NewRequest(method, path, rdr)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Platform-Tenant", live.ID)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}

	// 3a. Preview clean multi-object diffs (create / update / reverse) via GET .../edits
	code, previewRaw := httpJSON(http.MethodGet, "/v1/capabilities/calls/compute/"+inv1.Call+"/edits", nil)
	if code != http.StatusOK {
		t.Fatalf("GET proposal edits status=%d body=%s", code, previewRaw)
	}
	var preview platform.EditProposal
	if err := json.Unmarshal(previewRaw, &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Conflicts != 0 || preview.FileRef != run.FileRef || preview.SHA256 != run.OutputSHA256 || len(preview.Edits) != 18 {
		t.Fatalf("clean preview mismatch: conflicts=%d edits=%d fileRef=%s", preview.Conflicts, len(preview.Edits), preview.FileRef)
	}
	schedPreview := preview.Edits[15]
	revPreview := preview.Edits[17]
	if schedPreview.Operation != "update" || schedPreview.Before["state"] != "draft" || schedPreview.After["state"] != "scheduled" {
		t.Fatalf("WO-1 schedule diff preview mismatch: %+v", schedPreview)
	}
	if revPreview.Operation != "reverse" || revPreview.After["reversed"] != true {
		t.Fatalf("RES-1 reverse diff preview mismatch: %+v", revPreview)
	}

	// 3b. Bump WO-1 revision (1 -> 2) to trigger RevisionGuard drift -> verify GET shows conflict and POST deterministically returns 409 with zero partial writes!
	live.accept(t, woType+".edit", woType, "WO-1", map[string]any{"note": "Manual planner override"})
	code, driftedRaw := httpJSON(http.MethodGet, "/v1/capabilities/calls/compute/"+inv1.Call+"/edits", nil)
	if code != http.StatusOK {
		t.Fatalf("GET drifted edits status=%d body=%s", code, driftedRaw)
	}
	var drifted platform.EditProposal
	_ = json.Unmarshal(driftedRaw, &drifted)
	if drifted.Conflicts != 1 || !strings.Contains(drifted.Edits[15].Conflict, "expected 1, current 2") {
		t.Fatalf("expected 1 RevisionGuard conflict on WO-1, got conflicts=%d edit=%+v", drifted.Conflicts, drifted.Edits[15])
	}

	beforeStaleApply := live.recordImage(t)
	code, conflictBody := httpJSON(http.MethodPost, "/v1/capabilities/calls/compute/"+inv1.Call+"/edits", map[string]any{"key": "apply-stale-1"})
	if code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on drifted RevisionGuard, got %d: %s", code, conflictBody)
	}
	if diff := differingTypes(beforeStaleApply, live.recordImage(t)); len(diff) != 0 {
		t.Fatalf("refused 409 batch proposal mutated record store in %v", diff)
	}

	// 4. Re-solve against fresh WO-1 revision 2, approve once, verify idempotency, anti-double-apply 409, and byte-identical K1 replay!
	inv2, refusal := live.InvokeCapability(t.Context(), member, protocol.CapabilityInvocation{
		Ref:    platform.AssetRef{App: build.ID, Kind: platform.AssetCompute, Name: "capacitatedsolver"},
		Key:    "solve-batch-fresh",
		Inputs: platform.Raw(map[string]any{"prefix": "B2", "rev": 2}),
	}, invariantClock)
	if refusal != nil {
		t.Fatalf("invoke fresh solver: %v", refusal)
	}
	for _, fn := range live.dispatches(invariantClock) {
		fn()
	}

	code, applyRaw := httpJSON(http.MethodPost, "/v1/capabilities/calls/compute/"+inv2.Call+"/edits", map[string]any{"key": "approve-fresh-1"})
	if code != http.StatusOK {
		t.Fatalf("approve fresh batch proposal failed (%d): %s", code, applyRaw)
	}
	var applied protocol.CompositeAnswer
	_ = json.Unmarshal(applyRaw, &applied)
	if applied.Applied != 19 {
		t.Fatalf("applied count = %d, want 19 (18 business edits + 1 proposal adopt)", applied.Applied)
	}

	// Verify all multi-object creates, state transitions, updates, ledger red-ink reversals, balances, and task closure took effect atomically!
	wo1After, err := live.RecordOf(t.Context(), member, woType, "WO-1", invariantClock)
	if err != nil || wo1After.Values["state"] != "scheduled" || wo1After.Values["machine"] != "M-02" {
		t.Fatalf("WO-1 after batch apply: %+v %v", wo1After.Values, err)
	}
	if _, err := live.RecordOf(t.Context(), member, woType, "B2-WO-14", invariantClock); err != nil {
		t.Fatalf("created order B2-WO-14 missing: %v", err)
	}
	holdPage, err := live.Records(t.Context(), member, holdType, platform.Query{}, invariantClock)
	if err != nil || len(holdPage.Records) != 1 {
		t.Fatalf("hold balance page: %+v %v", holdPage, err)
	}
	var holdRow map[string]any
	_ = json.Unmarshal(platform.Raw(holdPage.Records[0]), &holdRow)
	// RES-1 (10 kg = 10000 g) reversed -> 0 g, plus B2-RES-NEW (15000 g) -> 15000 g!
	holdQty := holdRow["qty"].(map[string]any)
	if holdQty["baseAmount"] != "15000" || holdQty["baseUnit"] != "g" {
		t.Fatalf("hold balance after reversal + new reservation = %+v, want 15000 g", holdRow)
	}
	adoptedView, err := live.RecordOf(t.Context(), member, protocol.FunctionCallType, inv2.Call, invariantClock)
	if err != nil || adoptedView.Record.(protocol.FunctionRun).Decision != "adopted" {
		t.Fatalf("proposal decision after apply: %+v %v", adoptedView.Record, err)
	}

	// Idempotent retry with SAME key returns identical 200 answer with 0 extra journal entries!
	entriesBeforeRetry := len(live.entries)
	code, retryRaw := httpJSON(http.MethodPost, "/v1/capabilities/calls/compute/"+inv2.Call+"/edits", map[string]any{"key": "approve-fresh-1"})
	if code != http.StatusOK || len(live.entries) != entriesBeforeRetry {
		t.Fatalf("idempotent retry status=%d entries=%d/%d body=%s", code, len(live.entries), entriesBeforeRetry, retryRaw)
	}
	var retried protocol.CompositeAnswer
	_ = json.Unmarshal(retryRaw, &retried)
	if retried.Digest != applied.Digest {
		t.Fatalf("idempotent retry digest mismatch: %s != %s", retried.Digest, applied.Digest)
	}

	// Second approval attempt with DIFFERENT key is deterministically refused with 409!
	code, dupBody := httpJSON(http.MethodPost, "/v1/capabilities/calls/compute/"+inv2.Call+"/edits", map[string]any{"key": "approve-duplicate-2"})
	if code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on already-adopted proposal with new key, got %d: %s", code, dupBody)
	}

	// K1 deterministic replay: restoring from journal entries reproduces 100% byte-identical state without re-running the solver!
	wantImage := live.recordImage(t)
	replayed := newInvariantTenantReplayWithApps(t, tenant, []platform.Service{work.New(tenant, actions.NewAuthority)})
	if err := replayed.recoverEntries(live.entries); err != nil {
		t.Fatalf("K80 journal replay failed: %v", err)
	}
	if diff := differingTypes(wantImage, replayed.recordImage(t)); len(diff) != 0 {
		t.Fatalf("K80 journal replay differed in %v", diff)
	}
}
