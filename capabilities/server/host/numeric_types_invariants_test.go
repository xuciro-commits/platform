package host

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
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
