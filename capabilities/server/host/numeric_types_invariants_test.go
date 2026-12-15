package host

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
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

func TestDecimalAndFloatSplitWithLargeIntegersAndCanonicalJSON(t *testing.T) {
	live := newInvariantTenant(t, "invariant-numeric-split")

	// 1. Float fields are forbidden as ledger balance measures.
	live.accept(t, "build.object.create", build.ObjectType, "BAD-LEDGER-FLOAT", map[string]any{
		"name":   "floatledger",
		"title":  "Float Ledger",
		"ledger": true,
		"fields": []ontology.Field{
			{Name: "bucket", Title: "Bucket", Type: "text", Required: true},
			{Name: "reading", Title: "Reading", Type: "float", Required: true},
		},
		"balances": []map[string]any{{
			"name":     "total",
			"title":    "Total",
			"keys":     []string{"bucket"},
			"measures": []string{"reading"},
		}},
	})
	if _, refusal := live.Submit(live.member(t), live.submission("build.object.publish", build.ObjectType, "BAD-LEDGER-FLOAT", map[string]any{}), invariantClock); refusal == nil {
		t.Fatal("expected ledger balance measure of type float to be refused at publish")
	}

	// 2. Float operands cannot implicitly pollute an exact decimal formula.
	live.accept(t, "build.object.create", build.ObjectType, "BAD-MIX-FLOAT", map[string]any{
		"name":  "badmix",
		"title": "Bad Mix",
		"fields": []ontology.Field{
			{Name: "exactval", Title: "Exact", Type: "decimal"},
			{Name: "approxval", Title: "Approx", Type: "float"},
			{
				Name: "polluted", Title: "Polluted", Type: "decimal",
				FormulaExpr: &platform.Expr{
					Op: "+", Kind: "decimal",
					Args: []platform.Expr{
						platform.ExprReference("decimal", "exactval"),
						platform.ExprReference("float", "approxval"),
					},
				},
			},
		},
	})
	if _, refusal := live.Submit(live.member(t), live.submission("build.object.publish", build.ObjectType, "BAD-MIX-FLOAT", map[string]any{}), invariantClock); refusal == nil {
		t.Fatal("expected mixing float into exact decimal formula to be refused at publish")
	}

	// 3. ValueType supports both exact decimal and approximate float bases,
	//    and InputIssues compares exact 0.1 / 0.3 bounds without IEEE-754 SetFloat64 drift.
	minZero, minTenth, maxThreeTenths := 0.0, 0.1, 0.3
	if issues := protocol.InputIssues([]platform.Field{
		{Name: "d", Type: "decimal", Required: true, Constraints: &platform.InputConstraints{Min: &minTenth, Max: &maxThreeTenths}},
		{Name: "q", Type: "quantity", Dimension: "mass", Required: true, Constraints: &platform.InputConstraints{Min: &minTenth, Max: &maxThreeTenths}},
	}, map[string]any{
		"d": json.Number("0.1"),
		"q": map[string]any{"amount": "0.3", "unit": "kg"},
	}); len(issues) != 0 {
		t.Fatalf("InputIssues falsely rejected exact 0.1/0.3 decimal/quantity bounds: %+v", issues)
	}
	if issues := protocol.InputIssues([]platform.Field{
		{Name: "d", Type: "decimal", Required: true, Constraints: &platform.InputConstraints{Min: &maxThreeTenths, ExclusiveMin: true}},
	}, map[string]any{"d": json.Number("0.3")}); len(issues) == 0 {
		t.Fatal("InputIssues falsely accepted exact 0.3 against ExclusiveMin=0.3")
	}
	live.accept(t, "build.valuetype.create", "build.valuetype", "VT-FLOAT", map[string]any{
		"name":        "sensorangle",
		"title":       "Sensor Angle",
		"description": "Approximate angular measurement in radians",
		"base":        "float",
		"constraints": platform.InputConstraints{Min: &minZero},
	})
	live.accept(t, "build.valuetype.publish", "build.valuetype", "VT-FLOAT", map[string]any{})

	// 4. Publish an object with exact integer (> 2^53), exact high-digit decimal, 0.1+0.2,
	//    chained tax multiplication, and explicit float fields + transaction action.
	const calcType = "invariantproject.numericprobe"
	decLit := func(s string) platform.Expr {
		return platform.Expr{Kind: "decimal", Lit: &platform.ExprLiteral{Value: json.RawMessage(s)}}
	}
	fltLit := func(s string) platform.Expr {
		return platform.Expr{Kind: "float", Lit: &platform.ExprLiteral{Value: json.RawMessage(s)}}
	}
	sumAB := &platform.Expr{
		Op: "+", Kind: "decimal",
		Args: []platform.Expr{
			platform.ExprReference("decimal", "terma"),
			platform.ExprReference("decimal", "termb"),
		},
	}
	// Chained tax multiplication: baseprice * factorqty * (1 + taxone) * (1 + taxtwo) * (1 - discount)
	taxChain := &platform.Expr{
		Op: "*", Kind: "decimal",
		Args: []platform.Expr{
			{Op: "*", Kind: "decimal", Args: []platform.Expr{
				{Op: "*", Kind: "decimal", Args: []platform.Expr{
					{Op: "*", Kind: "decimal", Args: []platform.Expr{
						platform.ExprReference("decimal", "baseprice"),
						platform.ExprReference("decimal", "factorqty"),
					}},
					{Op: "+", Kind: "decimal", Args: []platform.Expr{decLit("1"), platform.ExprReference("decimal", "taxone")}},
				}},
				{Op: "+", Kind: "decimal", Args: []platform.Expr{decLit("1"), platform.ExprReference("decimal", "taxtwo")}},
			}},
			{Op: "-", Kind: "decimal", Args: []platform.Expr{decLit("1"), platform.ExprReference("decimal", "discount")}},
		},
	}
	scaledSensor := &platform.Expr{
		Op: "*", Kind: "float",
		Args: []platform.Expr{
			platform.ExprReference("float", "sensor"),
			fltLit("2.5"),
		},
	}

	live.accept(t, "build.object.create", build.ObjectType, "NUMERIC-PROBE", map[string]any{
		"name":  "numericprobe",
		"title": "Numeric Probe",
		"fields": []ontology.Field{
			{Name: "title", Title: "Title", Type: "text", Required: true, Search: true},
			{Name: "bigseq", Title: "Big Sequence", Type: "integer", Required: true},
			{Name: "terma", Title: "Term A", Type: "decimal", Required: true},
			{Name: "termb", Title: "Term B", Type: "decimal", Required: true},
			{Name: "exactsum", Title: "Exact Sum", Type: "decimal", FormulaExpr: sumAB},
			{Name: "highprec", Title: "High Precision", Type: "decimal", Required: true},
			{Name: "baseprice", Title: "Base Price", Type: "decimal", Required: true},
			{Name: "factorqty", Title: "Factor Qty", Type: "decimal", Required: true},
			{Name: "taxone", Title: "Tax One", Type: "decimal", Required: true},
			{Name: "taxtwo", Title: "Tax Two", Type: "decimal", Required: true},
			{Name: "discount", Title: "Discount", Type: "decimal", Required: true},
			{Name: "taxedtotal", Title: "Taxed Total", Type: "decimal", FormulaExpr: taxChain},
			{Name: "sensor", Title: "Sensor Reading", Type: "float"},
			{Name: "sensorspan", Title: "Sensor Span", Type: "float", FormulaExpr: scaledSensor},
		},
		"states": []ontology.State{
			{Name: "open", Title: "Open"},
			{Name: "calibrated", Title: "Calibrated"},
		},
	})
	calibrateAction := ontology.Action{
		Name:  "calibrate",
		Title: "Calibrate",
		From:  []string{"open"},
		Inputs: []ontology.Input{
			{Name: "nextseq", Title: "Next Sequence", Type: "integer", Required: true},
			{Name: "nextsensor", Title: "Next Sensor", Type: "float", Required: true},
			{Name: "nexthigh", Title: "Next High", Type: "decimal", Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: calcType,
			Steps: []platform.TxnStep{{
				Name:   "apply",
				Kind:   "update",
				Target: platform.TxnRef{Type: calcType, ID: "$subject"},
				Changes: []platform.TxnSet{
					{Field: "state", From: "=calibrated"},
					{Field: "bigseq", From: "nextseq"},
					{Field: "sensor", From: "nextsensor"},
					{Field: "highprec", From: "nexthigh"},
				},
			}},
		},
	}
	live.accept(t, "build.actiontype.create", build.ActionTypeType, "CALIBRATE-ACT", map[string]any{
		"name": calcType + ".calibrate", "object": calcType, "definition": calibrateAction,
	})
	live.accept(t, "build.actiontype.publish", build.ActionTypeType, "CALIBRATE-ACT", map[string]any{})
	live.accept(t, "build.object.publish", build.ObjectType, "NUMERIC-PROBE", map[string]any{})

	// Verify entity metadata reports distinct "integer", "decimal", and "float" field types.
	entities := live.Entities(live.member(t))
	var foundInfo *platform.RecordTypeInfo
	for i := range entities {
		if entities[i].Type == calcType {
			foundInfo = &entities[i]
			break
		}
	}
	if foundInfo == nil {
		t.Fatalf("entity %s not published", calcType)
	}
	for fieldName, wantType := range map[string]string{
		"bigseq":     "integer",
		"highprec":   "decimal",
		"exactsum":   "decimal",
		"taxedtotal": "decimal",
		"sensor":     "float",
		"sensorspan": "float",
	} {
		fi, ok := foundInfo.Field(fieldName)
		if !ok || fi.Type != wantType {
			t.Fatalf("field %s type = %q (ok=%v), want %q", fieldName, fi.Type, ok, wantType)
		}
	}

	// Submit raw JSON with > 2^53 integer (9007199254740993 = 2^53 + 1) and 38-digit decimal!
	rawCreate := []byte(`{
		"title": "Row-1",
		"bigseq": 9007199254740993,
		"terma": 0.1,
		"termb": 0.2,
		"highprec": 12345678901234567890.123456789012345678,
		"baseprice": 1234.5678,
		"factorqty": 3,
		"taxone": 0.1325,
		"taxtwo": 0.0475,
		"discount": 0.075,
		"sensor": 1.25
	}`)
	createSub := &pb.Submission{
		TenantId:       live.ID,
		PrincipalId:    live.member(t).ID,
		Authority:      build.ID,
		IdempotencyKey: "numeric-create-1",
		Target:         &pb.EntityRef{Type: calcType, Id: "N1"},
		Schema:         &pb.SchemaRef{Name: calcType + ".create", Version: 1},
		Payload:        rawCreate,
	}
	if _, refusal := live.Submit(live.member(t), createSub, invariantClock); refusal != nil {
		t.Fatalf("create numericprobe N1 failed: %+v", refusal)
	}

	decodeTokens := func(raw []byte) map[string]any {
		t.Helper()
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var out map[string]any
		if err := dec.Decode(&out); err != nil {
			t.Fatalf("decode record JSON: %v", err)
		}
		return out
	}

	view, refusal := live.RecordOf(t.Context(), live.member(t), calcType, "N1", invariantClock)
	if refusal != nil {
		t.Fatalf("RecordOf N1: %+v", refusal)
	}
	recBytes := platform.Raw(view.Record)
	tokens := decodeTokens(recBytes)

	checkNum := func(m map[string]any, key, want string) {
		t.Helper()
		num, ok := m[key].(json.Number)
		if !ok || num.String() != want {
			t.Fatalf("field %s = (%T %v), want exact JSON number %s", key, m[key], m[key], want)
		}
	}
	checkNum(tokens, "bigseq", "9007199254740993")
	checkNum(tokens, "exactsum", "0.3")
	checkNum(tokens, "highprec", "12345678901234567890.123456789012345678")
	checkNum(tokens, "taxedtotal", "4064.15418062821875")
	checkNum(tokens, "sensor", "1.25")
	checkNum(tokens, "sensorspan", "3.125")

	// AppendCanonicalJSON preserves every digit of > 2^53 integers and 38-digit decimals.
	canon, err := protocol.AppendCanonicalJSON(nil, recBytes)
	if err != nil {
		t.Fatalf("AppendCanonicalJSON: %v", err)
	}
	if !strings.Contains(string(canon), `"bigseq":9007199254740993`) ||
		!strings.Contains(string(canon), `"highprec":12345678901234567890.123456789012345678`) ||
		!strings.Contains(string(canon), `"taxedtotal":4064.15418062821875`) ||
		!strings.Contains(string(canon), `"exactsum":0.3`) {
		t.Fatalf("AppendCanonicalJSON lost precision: %s", canon)
	}

	// Execute action transition carrying > 2^53 negative integer, float, and high-digit decimal.
	calSub := &pb.Submission{
		TenantId:       live.ID,
		PrincipalId:    live.member(t).ID,
		Authority:      build.ID,
		IdempotencyKey: "numeric-calibrate-1",
		Target:         &pb.EntityRef{Type: calcType, Id: "N1"},
		Schema:         &pb.SchemaRef{Name: calcType + ".calibrate", Version: 1},
		Payload:        []byte(`{"nextseq": -9007199254740995, "nextsensor": 0.125, "nexthigh": 98765432109876543210.000000000000000009}`),
	}
	if _, refusal := live.Submit(live.member(t), calSub, invariantClock); refusal != nil {
		t.Fatalf("calibrate N1 failed: %+v", refusal)
	}

	afterView, refusal := live.RecordOf(t.Context(), live.member(t), calcType, "N1", invariantClock)
	if refusal != nil {
		t.Fatalf("RecordOf N1 after calibrate: %+v", refusal)
	}
	afterTokens := decodeTokens(platform.Raw(afterView.Record))
	checkNum(afterTokens, "bigseq", "-9007199254740995")
	checkNum(afterTokens, "highprec", "98765432109876543210.000000000000000009")
	checkNum(afterTokens, "sensor", "0.125")
	checkNum(afterTokens, "sensorspan", "0.3125")

	// Deterministic replay preserves exact bytes.
	beforeImage := live.recordImage(t)
	replayed := live.restore(t, live.entries)
	if afterImage := replayed.recordImage(t); !reflect.DeepEqual(beforeImage, afterImage) {
		t.Fatal("replay diverged on exact decimal / large integer / float record state")
	}
}

func TestInvariantK87NumericSemanticsExactnessAcrossEvalComparePushdownAndProjection(t *testing.T) {
	// 1. Unit assertions on de-floated records.Comparable & records.CompareValues.
	mustDec := func(s string) platform.Decimal {
		t.Helper()
		d, err := platform.ParseDecimal(s)
		if err != nil {
			t.Fatalf("ParseDecimal(%q): %v", s, err)
		}
		return d
	}
	// > 2^53 int64 ordering (9007199254740992 < 9007199254740993; float64 collapses both to 9007199254740992).
	if got := records.CompareValues(records.Comparable(int64(9007199254740992)), records.Comparable(int64(9007199254740993))); got >= 0 {
		t.Fatalf("CompareValues(>2^53 int64) = %d, want < 0", got)
	}
	// 38-digit platform.Decimal ordering differing only at 18th fractional place.
	dLow := mustDec("12345678901234567890.123456789012345678")
	dHigh := mustDec("12345678901234567890.123456789012345679")
	if got := records.CompareValues(records.Comparable(dLow), records.Comparable(dHigh)); got >= 0 {
		t.Fatalf("CompareValues(38-digit Decimal) = %d, want < 0", got)
	}
	// platform.Money minor-unit int64 ordering > 2^53.
	mLow := platform.Money{Amount: 9007199254740992, Currency: "CNY"}
	mHigh := platform.Money{Amount: 9007199254740993, Currency: "CNY"}
	if got := records.CompareValues(records.Comparable(mLow), records.Comparable(mHigh)); got >= 0 {
		t.Fatalf("CompareValues(>2^53 Money) = %d, want < 0", got)
	}
	// Rational platform.Quantity exact cross-multiplication (1/3 == 2/6, and 0.3333333333333333 < 1/3).
	qThird := platform.Quantity{Amount: "1/3", Unit: "kg", BaseAmount: "1/3", BaseUnit: "kg"}
	qTwoSixths := platform.Quantity{Amount: "2/6", Unit: "kg", BaseAmount: "2/6", BaseUnit: "kg"}
	qApprox := platform.Quantity{Amount: "0.3333333333333333", Unit: "kg", BaseAmount: "0.3333333333333333", BaseUnit: "kg"}
	if got := records.CompareValues(records.Comparable(qThird), records.Comparable(qTwoSixths)); got != 0 {
		t.Fatalf("CompareValues(1/3 vs 2/6 Quantity) = %d, want 0", got)
	}
	if got := records.CompareValues(records.Comparable(qApprox), records.Comparable(qThird)); got >= 0 {
		t.Fatalf("CompareValues(0.3333333333333333 vs 1/3 Quantity) = %d, want < 0", got)
	}

	// 2. End-to-end memory + PostgreSQL pushdown, CSV money round-trip, and SQLProjection exactness.
	tenantID := fmt.Sprintf("k87-numeric-%d", time.Now().UnixNano())
	live := newInvariantTenant(t, tenantID)
	const objType = "invariantproject.k87ledger"
	sumExpr := &platform.Expr{
		Op: "+", Kind: "decimal",
		Args: []platform.Expr{
			platform.ExprReference("decimal", "parta"),
			platform.ExprReference("decimal", "partb"),
		},
	}
	live.accept(t, "build.object.create", build.ObjectType, "K87-OBJ", map[string]any{
		"name":  "k87ledger",
		"title": "K87 Ledger",
		"fields": []ontology.Field{
			{Name: "title", Title: "Title", Type: "text", Required: true, Search: true},
			{Name: "bigseq", Title: "Big Seq", Type: "integer", Required: true},
			{Name: "parta", Title: "Part A", Type: "decimal", Required: true},
			{Name: "partb", Title: "Part B", Type: "decimal", Required: true},
			{Name: "exactsum", Title: "Exact Sum", Type: "decimal", FormulaExpr: sumExpr},
			{Name: "highprec", Title: "High Prec", Type: "decimal", Required: true},
			{Name: "wallet", Title: "Wallet", Type: "money", Required: true},
			{Name: "sensor", Title: "Sensor", Type: "float", Required: true},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "K87-OBJ", nil)

	submitRaw := func(id, rawJSON string) {
		t.Helper()
		sub := &pb.Submission{
			TenantId:       live.ID,
			PrincipalId:    live.member(t).ID,
			Authority:      build.ID,
			IdempotencyKey: "k87-" + id,
			Target:         &pb.EntityRef{Type: objType, Id: id},
			Schema:         &pb.SchemaRef{Name: objType + ".create", Version: 1},
			Payload:        []byte(rawJSON),
		}
		if _, refusal := live.Submit(live.member(t), sub, invariantClock); refusal != nil {
			t.Fatalf("submit %s failed: %+v", id, refusal)
		}
	}
	submitRaw("R1", `{"title":"Row1","bigseq":9007199254740992,"parta":0.1,"partb":0.2,"highprec":12345678901234567890.123456789012345678,"wallet":{"amount":9007199254740992,"currency":"CNY"},"sensor":-1.5}`)
	submitRaw("R2", `{"title":"Row2","bigseq":9007199254740993,"parta":0.15,"partb":0.15,"highprec":12345678901234567890.123456789012345679,"wallet":{"amount":9007199254740993,"currency":"CNY"},"sensor":0.25}`)
	submitRaw("R3", `{"title":"Row3","bigseq":-9007199254740995,"parta":1.005,"partb":2.005,"highprec":98765432109876543210.000000000000000001,"wallet":{"amount":-9007199254740995,"currency":"CNY"},"sensor":3.75}`)

	idsOf := func(q platform.Query) []string {
		t.Helper()
		page, refusal := live.Records(t.Context(), live.member(t), objType, q, invariantClock)
		if refusal != nil {
			t.Fatalf("Records(%+v): %+v", q, refusal)
		}
		return pageIDs(page)
	}

	checkQueries := func(mode string) {
		t.Helper()
		if got := idsOf(platform.Query{Sort: []string{"bigseq"}, Limit: 10}); !slices.Equal(got, []string{"R3", "R1", "R2"}) {
			t.Fatalf("%s sort bigseq asc = %v, want [R3 R1 R2]", mode, got)
		}
		if got := idsOf(platform.Query{Sort: []string{"-bigseq"}, Limit: 10}); !slices.Equal(got, []string{"R2", "R1", "R3"}) {
			t.Fatalf("%s sort bigseq desc = %v, want [R2 R1 R3]", mode, got)
		}
		if got := idsOf(platform.Query{Domain: json.RawMessage(`[["bigseq","=",9007199254740993]]`), Limit: 10}); !slices.Equal(got, []string{"R2"}) {
			t.Fatalf("%s filter bigseq = 2^53+1 got %v, want [R2]", mode, got)
		}
		if got := idsOf(platform.Query{Sort: []string{"highprec"}, Limit: 10}); !slices.Equal(got, []string{"R1", "R2", "R3"}) {
			t.Fatalf("%s sort 38-digit highprec asc = %v, want [R1 R2 R3]", mode, got)
		}
		if got := idsOf(platform.Query{Domain: json.RawMessage(`[["highprec",">",12345678901234567890.123456789012345678]]`), Sort: []string{"highprec"}, Limit: 10}); !slices.Equal(got, []string{"R2", "R3"}) {
			t.Fatalf("%s filter 38-digit highprec > R1 got %v, want [R2 R3]", mode, got)
		}
		if got := idsOf(platform.Query{Domain: json.RawMessage(`[["exactsum","=",0.3]]`), Sort: []string{"id"}, Limit: 10}); !slices.Equal(got, []string{"R1", "R2"}) {
			t.Fatalf("%s filter exactsum = 0.3 got %v, want [R1 R2]", mode, got)
		}
		if got := idsOf(platform.Query{Sort: []string{"wallet"}, Limit: 10}); !slices.Equal(got, []string{"R3", "R1", "R2"}) {
			t.Fatalf("%s sort money wallet asc = %v, want [R3 R1 R2]", mode, got)
		}
		if got := idsOf(platform.Query{Sort: []string{"-sensor"}, Limit: 10}); !slices.Equal(got, []string{"R3", "R2", "R1"}) {
			t.Fatalf("%s sort float sensor desc = %v, want [R3 R2 R1]", mode, got)
		}
		if got := idsOf(platform.Query{Domain: json.RawMessage(`[["sensor",">",0.0],["sensor","<",1.0]]`), Limit: 10}); !slices.Equal(got, []string{"R2"}) {
			t.Fatalf("%s filter float sensor (0,1) got %v, want [R2]", mode, got)
		}
	}

	// Verify in-memory execution.
	checkQueries("memory")

	// Verify CSV export preserves > 2^53 minor-unit money amounts without float64 drift.
	csvBytes, refusal := live.Export(t.Context(), live.member(t), objType, platform.Query{Sort: []string{"id"}}, invariantClock)
	if refusal != nil {
		t.Fatalf("Export CSV: %+v", refusal)
	}
	csvText := string(csvBytes)
	for _, wantSub := range []string{"90071992547409.92 CNY", "90071992547409.93 CNY", "-90071992547409.95 CNY"} {
		if !strings.Contains(csvText, wantSub) {
			t.Fatalf("CSV export lost exact >2^53 money digits (missing %q):\n%s", wantSub, csvText)
		}
	}

	// Verify cross-epoch host replay (Epoch 1 entries -> FormatEpoch 2 host) and Stage 13 float sensor intervals.
	epoch1Entries := slices.Clone(live.entries)
	for i := range epoch1Entries {
		epoch1Entries[i].Epoch = 1
	}
	replayedFromEpoch1 := live.restore(t, epoch1Entries)
	if !reflect.DeepEqual(live.recordImage(t), replayedFromEpoch1.recordImage(t)) {
		t.Fatal("cross-epoch replay from Epoch 1 entries diverged on Epoch 2 host")
	}
	floatPolicy := platform.ObservationIntervals{
		ValueKind:     "float",
		When:          platform.Expr{Op: ">", Kind: "boolean", Args: []platform.Expr{platform.ExprReference("float", "sample.value"), {Kind: "float", Lit: &platform.ExprLiteral{Value: json.RawMessage("0.2")}}}},
		MaxGapSeconds: 30,
		LatePolicy:    "reject",
		MaxIntervals:  16,
	}
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	floatRes, err := protocol.AnalyzeObservationIntervals(floatPolicy, platform.ObservationIntervalInput{
		Since:    t0,
		Until:    t0.Add(20 * time.Second),
		Revision: "ring-1",
		Points: []platform.ObservationStatePoint{
			{At: t0, ReceivedAt: t0, Quality: "good", Value: "1.25e-1"},
			{At: t0.Add(10 * time.Second), ReceivedAt: t0.Add(10 * time.Second), Quality: "good", Value: "3.75e-1"},
		},
		Coverage: &platform.ObservationCoverage{AvailableSince: t0, CompleteUntil: t0.Add(20 * time.Second), Good: 2},
	}, t0.Add(30*time.Second))
	if err != nil || !floatRes.Ready || len(floatRes.Intervals) != 1 || !floatRes.Intervals[0].Since.Equal(t0.Add(10*time.Second)) {
		t.Fatalf("AnalyzeObservationIntervals(float) = %+v, err=%v", floatRes, err)
	}

	// 3. When PostgreSQL is configured, verify SQL StateWindow pushdown AND SQLProjection column types & legacy column upgrade.
	dbURL := os.Getenv("PLATFORM_BENCH_DATABASE")
	if dbURL == "" {
		dbURL = os.Getenv("PLATFORM_TEST_DATABASE")
	}
	if dbURL == "" {
		return
	}
	ctx := t.Context()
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
	live.invalidateReadImage()
	checkQueries("postgres-pushdown")
	if counter.last == nil || counter.last.windows == 0 {
		t.Fatal("expected PostgreSQL StateWindow pushdown to execute during K87 queries")
	}

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	schema := records.ProjectionSchema(live.ID)
	const tableName = "invariantproject_k87ledger"
	// Pre-seed a legacy double-precision table to prove SQLProjection upgrades legacy columns cleanly to bigint/numeric.
	if _, err := pool.Exec(ctx, fmt.Sprintf(`create schema if not exists %q; create table %q.%q (id text primary key, revision bigint, bigseq double precision, highprec double precision, wallet_amount double precision, wallet_currency text, sensor double precision)`, schema, schema, tableName)); err != nil {
		t.Fatalf("seed legacy projection table: %v", err)
	}
	proj, err := records.ProjectSQL(ctx, pool, live.ID, live.Projection, live.readRecords)
	if err != nil {
		t.Fatalf("ProjectSQL: %v", err)
	}
	if err := proj.Flush(ctx); err != nil {
		t.Fatalf("proj.Flush: %v", err)
	}

	colTypes := map[string]string{}
	rows, err := pool.Query(ctx, `select attname, format_type(atttypid, atttypmod) from pg_attribute where attrelid = $1::regclass and attnum > 0 and not attisdropped`, schema+"."+tableName)
	if err != nil {
		t.Fatalf("inspect pg_attribute: %v", err)
	}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		colTypes[name] = typ
	}
	rows.Close()
	for col, wantType := range map[string]string{
		"bigseq":        "bigint",
		"highprec":      "numeric",
		"exactsum":      "numeric",
		"wallet_amount": "numeric",
		"sensor":        "double precision",
	} {
		if colTypes[col] != wantType {
			t.Fatalf("SQLProjection column %s type = %q, want %q (all=%v)", col, colTypes[col], wantType, colTypes)
		}
	}

	var gotBigSeq, gotHighPrec, gotExactSum, gotWallet string
	var gotSensor float64
	if err := pool.QueryRow(ctx, fmt.Sprintf(`select bigseq::text, highprec::text, exactsum::text, wallet_amount::text, sensor from %q.%q where id = 'R2'`, schema, tableName)).Scan(&gotBigSeq, &gotHighPrec, &gotExactSum, &gotWallet, &gotSensor); err != nil {
		t.Fatalf("query projected R2: %v", err)
	}
	if gotBigSeq != "9007199254740993" || gotHighPrec != "12345678901234567890.123456789012345679" || gotExactSum != "0.30" && gotExactSum != "0.3" || gotWallet != "9007199254740993" || gotSensor != 0.25 {
		t.Fatalf("projected R2 values mismatch: bigseq=%s highprec=%s exactsum=%s wallet=%s sensor=%v", gotBigSeq, gotHighPrec, gotExactSum, gotWallet, gotSensor)
	}
}
