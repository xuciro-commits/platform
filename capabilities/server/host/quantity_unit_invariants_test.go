package host

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/platform"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
)

func TestInvariantK78QuantityDimensionAlgebraBoundedConversionAndReplay(t *testing.T) {
	live := newInvariantTenant(t, "invariant-k78-quantity-unit")

	// 1. Publish a same-authority unit reference object ("invariantproject.uom") with rational factors.
	const uomType = "invariantproject.uom"
	live.accept(t, "build.object.create", build.ObjectType, "UOM-OBJ", map[string]any{
		"name": "uom", "title": "Unit", "plural": "Units", "display": "title",
		"fields": []ontology.Field{
			{Name: "title", Title: "Title", Type: "text", Required: true, Search: true},
			{Name: "dimension", Title: "Dimension", Type: "text", Required: true},
			{Name: "baseunit", Title: "Base unit", Type: "text", Required: true},
			{Name: "factornum", Title: "Factor numerator", Type: "text", Required: true},
			{Name: "factorden", Title: "Factor denominator", Type: "text", Required: true},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "UOM-OBJ", map[string]any{})

	live.accept(t, uomType+".create", uomType, "pcs", map[string]any{
		"title": "Piece", "dimension": "count", "baseunit": "pcs", "factornum": "1", "factorden": "1",
	})
	live.accept(t, uomType+".create", uomType, "box", map[string]any{
		"title": "Box", "dimension": "count", "baseunit": "pcs", "factornum": "12", "factorden": "1",
	})
	live.accept(t, uomType+".create", uomType, "spool", map[string]any{
		"title": "Spool", "dimension": "length", "baseunit": "mm", "factornum": "10000", "factorden": "3",
	})
	live.accept(t, uomType+".create", uomType, "mm", map[string]any{
		"title": "Millimeter", "dimension": "length", "baseunit": "mm", "factornum": "1", "factorden": "1",
	})

	// 2. Compile-time cross-dimension refusal: adding mass + length in an object formula must fail at publish time naming dimension.
	live.accept(t, "build.object.create", build.ObjectType, "BAD-DIM-OBJ", map[string]any{
		"name": "baddim", "title": "Bad Dimension",
		"fields": []ontology.Field{
			{Name: "weight", Title: "Weight", Type: "quantity", Dimension: "mass"},
			{Name: "span", Title: "Span", Type: "quantity", Dimension: "length"},
			{
				Name: "mixed", Title: "Mixed", Type: "quantity", Dimension: "mass",
				FormulaExpr: &platform.Expr{
					Op: "if", Kind: "quantity",
					Args: []platform.Expr{
						{Op: ">", Kind: "boolean", Args: []platform.Expr{
							{Ref: "weight", Kind: "quantity"},
							{Ref: "span", Kind: "quantity"},
						}},
						{Ref: "weight", Kind: "quantity"},
						{Op: "+", Kind: "quantity", Args: []platform.Expr{
							{Ref: "weight", Kind: "quantity"},
							{Ref: "span", Kind: "quantity"},
						}},
					},
				},
			},
		},
	})
	if _, refusal := live.Submit(live.member(t), live.submission("build.object.publish", build.ObjectType, "BAD-DIM-OBJ", map[string]any{}), invariantClock); refusal == nil || !strings.Contains(strings.ToLower(refusal.Message), "dimension") {
		t.Fatalf("cross-dimension quantity formula/comparison must be refused at publish time naming dimension, got %+v", refusal)
	}

	// 3. Publish valid physical measurement & custom unit-referenced objects with exact formulas & action transactions.
	const lotType = "invariantproject.lot"
	const addLotAction = "invariantproject.lot.supplement"
	openLit := platform.Expr{Kind: "choice", Lit: &platform.ExprLiteral{Value: platform.Raw("open")}}
	closedLit := platform.Expr{Kind: "choice", Lit: &platform.ExprLiteral{Value: platform.Raw("closed")}}

	live.accept(t, "build.object.create", build.ObjectType, "LOT-OBJ", map[string]any{
		"name": "lot", "title": "Lot", "plural": "Lots", "display": "note",
		"fields": []ontology.Field{
			{Name: "note", Title: "Note", Type: "text", Search: true},
			{Name: "gross", Title: "Gross mass", Type: "quantity", Dimension: "mass"},
			{Name: "tare", Title: "Tare mass", Type: "quantity", Dimension: "mass"},
			{
				Name: "net", Title: "Net mass", Type: "quantity", Dimension: "mass",
				FormulaExpr: &platform.Expr{
					Op: "-", Kind: "quantity",
					Args: []platform.Expr{
						{Ref: "gross", Kind: "quantity"},
						{Ref: "tare", Kind: "quantity"},
					},
				},
			},
			{
				Name: "netkg", Title: "Net in kg", Type: "quantity", Dimension: "mass",
				FormulaExpr: &platform.Expr{
					Op: "convert-unit", Kind: "quantity",
					Args: []platform.Expr{
						{Op: "-", Kind: "quantity", Args: []platform.Expr{
							{Ref: "gross", Kind: "quantity"},
							{Ref: "tare", Kind: "quantity"},
						}},
						{Kind: "text", Lit: &platform.ExprLiteral{Value: platform.Raw("kg")}},
					},
				},
			},
			{
				Name: "tareratio", Title: "Tare ratio", Type: "decimal",
				FormulaExpr: &platform.Expr{
					Op: "/", Kind: "decimal",
					Args: []platform.Expr{
						{Ref: "tare", Kind: "quantity"},
						{Ref: "gross", Kind: "quantity"},
					},
				},
			},
			{Name: "packqty", Title: "Pack quantity", Type: "quantity", Dimension: "count", UnitRef: uomType},
			{Name: "wirelen", Title: "Wire length", Type: "quantity", Dimension: "length", UnitRef: uomType},
			{
				Name: "wiretotal", Title: "Scaled wire length", Type: "quantity", Dimension: "length", UnitRef: uomType,
				FormulaExpr: &platform.Expr{
					Op: "convert-unit", Kind: "quantity",
					Args: []platform.Expr{
						{Op: "*", Kind: "quantity", Args: []platform.Expr{
							{Ref: "wirelen", Kind: "quantity"},
							{Kind: "integer", Lit: &platform.ExprLiteral{Value: platform.Raw(3)}},
						}},
						{Kind: "text", Lit: &platform.ExprLiteral{Value: platform.Raw("mm")}},
					},
				},
			},
			{Name: "openqty", Title: "Open dimension quantity", Type: "quantity"},
		},
		"states": []ontology.State{{Name: "open", Title: "Open"}, {Name: "closed", Title: "Closed"}},
	})

	supplementAction := ontology.Action{
		Name: "supplement", Title: "Supplement", From: []string{"open"},
		Inputs: []ontology.Input{
			{Name: "added", Title: "Added packs", Type: "quantity", Dimension: "count", UnitRef: uomType, Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: lotType,
			Steps: []platform.TxnStep{{
				Name: "apply", Kind: "update", Target: platform.TxnRef{Type: lotType, ID: "$subject"},
				Changes: []platform.TxnSet{
					{
						Field: "packqty",
						Expr: &platform.Expr{
							Op: "+", Kind: "quantity",
							Args: []platform.Expr{
								{Ref: "packqty", Kind: "quantity"},
								{Ref: "input.added", Kind: "quantity"},
							},
						},
					},
					{Field: "state", Expr: &closedLit},
				},
			}},
		},
	}
	checkOpenAction := ontology.Action{
		Name: "checkopen", Title: "Check Open", From: []string{"open", "closed"},
		Inputs: []ontology.Input{
			{Name: "probe", Title: "Probe", Type: "quantity", Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: lotType,
			Guard: &platform.Expr{
				Op: ">=", Kind: "boolean",
				Args: []platform.Expr{
					{Ref: "openqty", Kind: "quantity"},
					{Ref: "input.probe", Kind: "quantity"},
				},
			},
			Message: "Open quantity is below probe.",
			Steps: []platform.TxnStep{{
				Name: "keep", Kind: "update", Target: platform.TxnRef{Type: lotType, ID: "$subject"},
				Changes: []platform.TxnSet{{Field: "state", Expr: &openLit}},
			}},
		},
	}
	live.accept(t, "build.actiontype.create", build.ActionTypeType, "SUPP-ACT", map[string]any{
		"name": addLotAction, "object": lotType, "definition": supplementAction,
	})
	live.accept(t, "build.actiontype.publish", build.ActionTypeType, "SUPP-ACT", map[string]any{})
	live.accept(t, "build.actiontype.create", build.ActionTypeType, "CHK-ACT", map[string]any{
		"name": lotType + ".checkopen", "object": lotType, "definition": checkOpenAction,
	})
	live.accept(t, "build.actiontype.publish", build.ActionTypeType, "CHK-ACT", map[string]any{})

	// Also verify compile-time cross-dimension action input refusal on an action transaction.
	const badLotType = "invariantproject.badlot"
	live.accept(t, "build.object.create", build.ObjectType, "BAD-LOT-OBJ", map[string]any{
		"name": "badlot", "title": "Bad Lot",
		"fields": []ontology.Field{
			{Name: "gross", Title: "Gross mass", Type: "quantity", Dimension: "mass"},
		},
		"states": []ontology.State{{Name: "open", Title: "Open"}},
	})
	badAction := ontology.Action{
		Name: "badadd", Title: "Bad Add", From: []string{"open"},
		Inputs: []ontology.Input{
			{Name: "wrong", Title: "Wrong length", Type: "quantity", Dimension: "length", Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: badLotType,
			Steps: []platform.TxnStep{{
				Name: "apply", Kind: "update", Target: platform.TxnRef{Type: badLotType, ID: "$subject"},
				Changes: []platform.TxnSet{{
					Field: "gross",
					Expr: &platform.Expr{
						Op: "+", Kind: "quantity",
						Args: []platform.Expr{
							{Ref: "gross", Kind: "quantity"},
							{Ref: "input.wrong", Kind: "quantity"},
						},
					},
				}},
			}},
		},
	}
	live.accept(t, "build.actiontype.create", build.ActionTypeType, "BAD-ACT", map[string]any{
		"name": badLotType + ".badadd", "object": badLotType, "definition": badAction,
	})
	if _, refusal := live.Submit(live.member(t), live.submission("build.actiontype.publish", build.ActionTypeType, "BAD-ACT", map[string]any{}), invariantClock); refusal == nil || !strings.Contains(strings.ToLower(refusal.Message), "dimension") {
		t.Fatalf("cross-dimension action input arithmetic must be refused at publish time naming dimension, got %+v", refusal)
	}

	live.accept(t, "build.object.publish", build.ObjectType, "LOT-OBJ", map[string]any{})

	// 4. Exact bounded rational conversion (standard SI + non-terminating rational 10000/3 * 3 = 10000 exact, 1/3 box = 4 pcs exact).
	live.accept(t, lotType+".create", lotType, "LOT-1", map[string]any{
		"note":    "Batch T1",
		"gross":   map[string]any{"amount": "2.5", "unit": "t"},
		"tare":    map[string]any{"amount": "250000", "unit": "g"},
		"packqty": map[string]any{"amount": "2", "unit": "box"},
		"wirelen": map[string]any{"amount": "1", "unit": "spool"},
		"openqty": map[string]any{"amount": "5", "unit": "kg"},
	})

	// Supplement LOT-1 with 1/3 box (= 4 pcs when 1 box = 12 pcs) -> total packqty = 7/3 box, baseAmount = 28 pcs!
	live.accept(t, addLotAction, lotType, "LOT-1", map[string]any{
		"added": map[string]any{"amount": "1/3", "unit": "box"},
	})

	readLot := func(id string) struct {
		Note      string            `json:"note"`
		Gross     platform.Quantity `json:"gross"`
		Tare      platform.Quantity `json:"tare"`
		Net       platform.Quantity `json:"net"`
		Netkg     platform.Quantity `json:"netkg"`
		Tareratio float64           `json:"tareratio"`
		Packqty   platform.Quantity `json:"packqty"`
		Wirelen   platform.Quantity `json:"wirelen"`
		Wiretotal platform.Quantity `json:"wiretotal"`
		Openqty   platform.Quantity `json:"openqty"`
		State     string            `json:"state"`
	} {
		t.Helper()
		view, refusal := live.RecordOf(t.Context(), live.member(t), lotType, id, invariantClock)
		if refusal != nil {
			t.Fatalf("read %s: %v", id, refusal)
		}
		var out struct {
			Note      string            `json:"note"`
			Gross     platform.Quantity `json:"gross"`
			Tare      platform.Quantity `json:"tare"`
			Net       platform.Quantity `json:"net"`
			Netkg     platform.Quantity `json:"netkg"`
			Tareratio float64           `json:"tareratio"`
			Packqty   platform.Quantity `json:"packqty"`
			Wirelen   platform.Quantity `json:"wirelen"`
			Wiretotal platform.Quantity `json:"wiretotal"`
			Openqty   platform.Quantity `json:"openqty"`
			State     string            `json:"state"`
		}
		if err := json.Unmarshal(platform.Raw(view.Record), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	lot1 := readLot("LOT-1")
	// 2.5 t - 250000 g = 2.25 t = 2250 kg = 2250000 g; tareRatio = 250000 / 2500000 = 0.1
	if lot1.Net.Amount != "2.25" || lot1.Net.Unit != "t" || lot1.Net.BaseAmount != "2250000" || lot1.Net.BaseUnit != "g" {
		t.Fatalf("expected exact net 2.25 t (2250000 g), got %+v", lot1.Net)
	}
	if lot1.Netkg.Amount != "2250" || lot1.Netkg.Unit != "kg" || lot1.Netkg.BaseAmount != "2250000" {
		t.Fatalf("expected exact converted netkg 2250 kg, got %+v", lot1.Netkg)
	}
	if lot1.Tareratio != 0.1 {
		t.Fatalf("expected exact same-dimension ratio 0.1, got %v", lot1.Tareratio)
	}
	// Non-terminating rational unit: 1 spool (10000/3 mm) * 3 converted to mm = exact 10000 mm!
	if lot1.Wiretotal.Amount != "10000" || lot1.Wiretotal.Unit != "mm" || lot1.Wiretotal.BaseAmount != "10000" {
		t.Fatalf("expected exact non-terminating rational cancellation 10000 mm, got %+v", lot1.Wiretotal)
	}
	// 2 box + 1/3 box = 7/3 box, sealed factor 12/1 -> baseAmount = 28 pcs!
	if lot1.Packqty.Amount != "7/3" || lot1.Packqty.Unit != "box" || lot1.Packqty.BaseAmount != "28" || lot1.Packqty.BaseUnit != "pcs" || lot1.Packqty.FactorNum != "12" || lot1.Packqty.FactorDen != "1" {
		t.Fatalf("expected sealed packqty 7/3 box (= 28 pcs, factor 12/1), got %+v", lot1.Packqty)
	}

	// Verify the sealed factor ("factorNum":"12") is physically recorded inside the accepted journal bytes!
	foundSealedInJournal := false
	for _, entry := range live.entries {
		if bytes.Contains(entry.Body, []byte(`"LOT-1"`)) && bytes.Contains(entry.Body, []byte(`"factorNum":"12"`)) && bytes.Contains(entry.Body, []byte(`"baseAmount":"28"`)) {
			foundSealedInJournal = true
			break
		}
	}
	if !foundSealedInJournal {
		t.Fatal("expected accepted journal bytes for LOT-1 to seal factorNum=12 and baseAmount=28")
	}

	// 5. Dynamic cross-dimension refusal & invalid unit / extreme overflow refusal.
	// 5a. Runtime cross-dimension comparison on open-dimension quantity field (5 kg vs 5 m):
	if _, refusal := live.Submit(live.member(t), live.submission(lotType+".checkopen", lotType, "LOT-1", map[string]any{
		"probe": map[string]any{"amount": "5", "unit": "m"},
	}), invariantClock); refusal == nil || refusal.Code != pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT || !strings.Contains(strings.ToLower(refusal.Message), "dimension") {
		t.Fatalf("runtime cross-dimension comparison (kg vs m) must be refused naming dimension, got %+v", refusal)
	}
	// Same-dimension runtime comparison (5 kg >= 4500 g) succeeds!
	live.accept(t, lotType+".checkopen", lotType, "LOT-1", map[string]any{
		"probe": map[string]any{"amount": "4500", "unit": "g"},
	})

	// 5b. Submitting a length unit ("m" or "spool") into a mass-constrained or count-constrained field must be refused!
	for _, badPayload := range []map[string]any{
		{"note": "wrong-std-dim", "gross": map[string]any{"amount": "10", "unit": "m"}},
		{"note": "wrong-ref-dim", "packqty": map[string]any{"amount": "1", "unit": "spool"}},
		// Extreme >38-digit numerator / denominator overflow guard:
		{"note": "overflow-num", "gross": map[string]any{"amount": "100000000000000000000000000000000000000000000", "unit": "kg"}},
		{"note": "overflow-den", "gross": map[string]any{"amount": "1/100000000000000000000000000000000000000000000", "unit": "kg"}},
		{"note": "zero-den", "gross": map[string]any{"amount": "1/0", "unit": "kg"}},
	} {
		_, refusal := live.Submit(live.member(t), live.submission(lotType+".create", lotType, "LOT-BAD", badPayload), invariantClock)
		if refusal == nil || refusal.Code != pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
			t.Fatalf("expected INVALID_ARGUMENT refusal for %+v, got %+v", badPayload, refusal)
		}
	}

	// Extreme conversion factor on UnitRef record (e.g. >38 digits or 0 denominator) must also be refused when used or saved!
	live.accept(t, uomType+".create", uomType, "hugebox", map[string]any{
		"title": "Huge Box", "dimension": "count", "baseunit": "pcs",
		"factornum": "999999999999999999999999999999999999999999999", "factorden": "1",
	})
	if _, refusal := live.Submit(live.member(t), live.submission(lotType+".create", lotType, "LOT-HUGE", map[string]any{
		"note":    "Huge",
		"packqty": map[string]any{"amount": "1", "unit": "hugebox"},
	}), invariantClock); refusal == nil || refusal.Code != pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT {
		t.Fatalf("expected extreme UnitRef conversion factor to be refused cleanly, got %+v", refusal)
	}

	// 6. Submission-time conversion factor sealing across historical rate edits + K1 byte-identical replay!
	// Change "box" conversion factor from 12 -> 24 pcs!
	live.accept(t, uomType+".edit", uomType, "box", map[string]any{
		"factornum": "24",
	})

	// Create LOT-2 at T2 -> must seal the new 24/1 factor (2 box = 48 pcs).
	live.accept(t, lotType+".create", lotType, "LOT-2", map[string]any{
		"note":    "Batch T2",
		"gross":   map[string]any{"amount": "1", "unit": "kg"},
		"tare":    map[string]any{"amount": "0", "unit": "kg"},
		"wirelen": map[string]any{"amount": "0", "unit": "mm"},
		"packqty": map[string]any{"amount": "2", "unit": "box"},
	})
	// Edit unrelated field `note` on historical LOT-1 -> LOT-1's packqty MUST keep its T1 sealed 12/1 factor (28 pcs, NOT 56 pcs!).
	live.accept(t, lotType+".edit", lotType, "LOT-1", map[string]any{
		"note": "Batch T1 audited after UOM rate update",
	})

	lot1After := readLot("LOT-1")
	lot2After := readLot("LOT-2")
	if lot1After.Packqty.FactorNum != "12" || lot1After.Packqty.BaseAmount != "28" {
		t.Fatalf("historical LOT-1 sealed conversion factor must not drift when UOM rate changes later: %+v", lot1After.Packqty)
	}
	if lot2After.Packqty.FactorNum != "24" || lot2After.Packqty.BaseAmount != "48" {
		t.Fatalf("new LOT-2 submission must seal updated UOM factor 24 (baseAmount 48): %+v", lot2After.Packqty)
	}

	before := live.recordImage(t)
	after := live.restore(t, live.entries).recordImage(t)
	if diff := differingTypes(before, after); len(diff) > 0 {
		t.Fatalf("K1 replay diverged after historical unit conversion factor edit on types: %v", diff)
	}
}
