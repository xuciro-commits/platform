package host

import (
	"encoding/json"
	"platformserver/platform"
	"platformserver/services/objects"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	"strings"
	"testing"
)

func TestInvariantK79DoubleEntryConservationDualUnitPeriodCloseAndReversal(t *testing.T) {
	live := newInvariantTenant(t, "invariant-k79-double-entry")
	lit := func(kind string, v any) platform.Expr {
		return platform.Expr{Kind: kind, Lit: &platform.ExprLiteral{Value: platform.Raw(v)}}
	}

	const unitType = "invariantproject.unit"
	const periodType = "invariantproject.period"
	const movType = "invariantproject.movement"
	const poolType = movType + ".pool"
	const sliceType = "invariantproject.slice"
	const remType = sliceType + ".remaining"
	const voucherType = "invariantproject.voucher"

	live.accept(t, "build.object.create", build.ObjectType, "UNIT", map[string]any{
		"name": "unit", "title": "Unit", "display": "title",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
			{"name": "dimension", "title": "Dimension", "type": "text", "required": true},
			{"name": "baseunit", "title": "Base unit", "type": "text", "required": true},
			{"name": "factornum", "title": "Factor num", "type": "text", "required": true},
			{"name": "factorden", "title": "Factor den", "type": "text", "required": true},
		},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "UNIT", nil)

	live.accept(t, "build.object.create", build.ObjectType, "PERIOD", map[string]any{
		"name": "period", "title": "Period",
		"fields": []map[string]any{{"name": "cutoff", "title": "Cutoff", "type": "date", "required": true}},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "PERIOD", nil)

	live.accept(t, "build.object.create", build.ObjectType, "SLICE", map[string]any{
		"name": "slice", "title": "Slice", "ledger": true,
		"fields": []map[string]any{
			{"name": "node", "title": "Node", "type": "text", "required": true},
			{"name": "item", "title": "Item", "type": "text", "required": true},
			{"name": "origin", "title": "Origin", "type": "reference", "ref": movType, "required": true},
			{"name": "consumer", "title": "Consumer", "type": "reference", "ref": movType, "inverse": "consumptions", "required": true},
			{"name": "qty", "title": "Qty", "type": "quantity", "dimension": "mass", "unitRef": unitType, "required": true},
			{"name": "amt", "title": "Amt", "type": "money", "required": true},
		},
		"balances": []map[string]any{
			{
				"name": "remaining", "title": "Remaining",
				"keys":     []string{"node", "item", "origin"},
				"measures": []string{"qty", "amt"},
				"constraints": []platform.Constraint{{
					Name: "nonneg", Kind: "expression", Fields: []string{"qty"},
					Expr: &platform.Expr{
						Op: ">=", Kind: "boolean",
						Args: []platform.Expr{
							platform.ExprReference("quantity", "qty"),
							lit("quantity", map[string]any{"amount": "0", "unit": "kg", "dimension": "mass", "baseAmount": "0", "baseUnit": "kg", "factorNum": "1", "factorDen": "1"}),
						},
					},
					Message: "Slice quantity cannot go negative",
				}},
			},
			{
				"name": "allocation", "title": "Allocation",
				"keys":     []string{"consumer", "origin"},
				"measures": []string{"qty", "amt"},
			},
		},
	})

	isPhysicalNode := platform.Expr{
		Op: "!=", Kind: "boolean",
		Args: []platform.Expr{platform.ExprReference("text", "node"), lit("text", "CLEARING")},
	}

	live.accept(t, "build.object.create", build.ObjectType, "MOVEMENT", map[string]any{
		"name": "movement", "title": "Movement", "ledger": true,
		"closedBefore":       "2026-10-01",
		"closedBeforeRecord": map[string]any{"type": periodType, "id": "CURRENT", "field": "cutoff"},
		"fields": []map[string]any{
			{"name": "voucher", "title": "Voucher", "type": "reference", "ref": voucherType, "inverse": "entries", "required": true},
			{"name": "node", "title": "Node", "type": "text", "required": true},
			{"name": "item", "title": "Item", "type": "text", "required": true},
			{"name": "qty", "title": "Quantity", "type": "quantity", "dimension": "mass", "unitRef": unitType, "required": true},
			{"name": "amt", "title": "Amount", "type": "money", "required": true},
		},
		"sets": []platform.RecordSet{{
			Name: "consumptions", Object: sliceType + ".allocation", Direction: "inverse", From: "consumptions", Limit: 50,
			Order: []platform.RecordSetSort{{Expr: platform.ExprReference("text", "id")}},
		}},
		"balances": []map[string]any{{
			"name": "pool", "title": "Pool",
			"keys":     []string{"node", "item"},
			"measures": []string{"qty", "amt"},
			"constraints": []platform.Constraint{{
				Name: "nonnegphysical", Kind: "expression", Fields: []string{"node", "qty"},
				Expr: &platform.Expr{
					Op: "or", Kind: "boolean",
					Args: []platform.Expr{
						{Op: "=", Kind: "boolean", Args: []platform.Expr{platform.ExprReference("text", "node"), lit("text", "CLEARING")}},
						{Op: ">=", Kind: "boolean", Args: []platform.Expr{
							platform.ExprReference("quantity", "qty"),
							lit("quantity", map[string]any{"amount": "0", "unit": "kg", "dimension": "mass", "baseAmount": "0", "baseUnit": "kg", "factorNum": "1", "factorDen": "1"}),
						}},
					},
				},
				Message: "Physical node quantity cannot fall below zero",
			}},
		}},
		"depletion": map[string]any{
			"ledger":   sliceType,
			"balance":  "remaining",
			"when":     isPhysicalNode,
			"origin":   "origin",
			"consumer": "consumer",
			"quantity": "qty",
			"amount":   "amt",
		},
	})

	live.accept(t, "build.object.create", build.ObjectType, "VOUCHER", map[string]any{
		"name": "voucher", "title": "Voucher",
		"states": []map[string]any{
			{"name": "draft", "title": "Draft"},
			{"name": "posted", "title": "Posted"},
			{"name": "voided", "title": "Voided"},
		},
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true},
			{"name": "item", "title": "Item", "type": "text", "required": true},
		},
	})

	live.accept(t, "build.object.publish", build.ObjectType, "SLICE", nil)
	live.accept(t, "build.object.publish", build.ObjectType, "VOUCHER", nil)
	live.accept(t, "build.object.publish", build.ObjectType, "MOVEMENT", nil)

	const badVoucherType = "invariantproject.badvoucher"
	live.accept(t, "build.object.create", build.ObjectType, "BADVOUCHER", map[string]any{
		"name": "badvoucher", "title": "Bad Voucher",
		"states": []map[string]any{{"name": "draft", "title": "Draft"}, {"name": "posted", "title": "Posted"}},
		"fields": []map[string]any{{"name": "title", "title": "Title", "type": "text", "required": true}},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "BADVOUCHER", nil)

	rejectActionPublish := func(id string, action ontology.Action) {
		t.Helper()
		action.Transaction.Subject = badVoucherType
		live.accept(t, "build.actiontype.create", build.ActionTypeType, id, map[string]any{
			"name": badVoucherType + "." + action.Name, "object": badVoucherType, "definition": action,
		})
		if _, err := live.Submit(live.member(t), live.submission("build.actiontype.publish", build.ActionTypeType, id, nil), invariantClock); err == nil {
			t.Fatalf("expected action %s publish to be refused", id)
		}
	}

	// Static compile-time refusals: < 2 legs, non-ledger target, and cross-dimension conservation mismatch.
	rejectActionPublish("BAD-ONE-LEG", ontology.Action{
		Name: "badoneleg", Title: "Bad one leg", From: []string{"draft"},
		Inputs: []ontology.Input{
			{Name: "qty", Title: "Qty", Type: "quantity", Dimension: "mass", UnitRef: unitType, Required: true},
			{Name: "amt", Title: "Amt", Type: "money", Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: voucherType,
			Steps: []platform.TxnStep{{
				Name: "p1", Kind: "post", Target: platform.TxnRef{Type: movType},
				Post: &platform.TxnPost{
					Conserve: []string{"qty", "amt"},
					Legs: []platform.TxnPostLeg{{
						Name: "only", Direction: "debit",
						Changes: []platform.TxnSet{
							{Field: "voucher", From: "$subject"},
							{Field: "node", From: "=WH-MAIN"},
							{Field: "item", From: "=RESIN"},
							{Field: "qty", From: "qty"},
							{Field: "amt", From: "amt"},
						},
					}},
				},
			}},
		},
	})

	rejectActionPublish("BAD-NON-LEDGER", ontology.Action{
		Name: "badnonledger", Title: "Bad non-ledger", From: []string{"draft"},
		Transaction: &platform.BusinessTxn{
			Subject: voucherType,
			Steps: []platform.TxnStep{{
				Name: "p1", Kind: "post", Target: platform.TxnRef{Type: periodType},
				Post: &platform.TxnPost{
					Conserve: []string{"cutoff"},
					Legs: []platform.TxnPostLeg{
						{Name: "l1", Changes: []platform.TxnSet{{Field: "cutoff", From: "=2026-10-01"}}},
						{Name: "l2", Changes: []platform.TxnSet{{Field: "cutoff", From: "=2026-10-01"}}},
					},
				},
			}},
		},
	})

	// Cross-dimension ledger ("length" vs "mass") conservation compile-time refusal.
	const lenMovType = "invariantproject.lenmovement"
	live.accept(t, "build.object.create", build.ObjectType, "LENMOV", map[string]any{
		"name": "lenmovement", "title": "Length Movement", "ledger": true,
		"fields": []map[string]any{
			{"name": "node", "title": "Node", "type": "text", "required": true},
			{"name": "qty", "title": "Quantity", "type": "quantity", "dimension": "length", "required": true},
		},
		"balances": []map[string]any{{
			"name": "pool", "title": "Pool", "keys": []string{"node"}, "measures": []string{"qty"},
		}},
	})
	live.accept(t, "build.object.publish", build.ObjectType, "LENMOV", nil)
	rejectActionPublish("BAD-CROSS-DIM-POST", ontology.Action{
		Name: "badcrossdim", Title: "Bad cross-dim", From: []string{"draft"},
		Inputs: []ontology.Input{
			{Name: "mqty", Title: "Mass qty", Type: "quantity", Dimension: "mass", UnitRef: unitType, Required: true},
			{Name: "lqty", Title: "Len qty", Type: "quantity", Dimension: "length", Required: true},
			{Name: "amt", Title: "Amt", Type: "money", Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: voucherType,
			Steps: []platform.TxnStep{{
				Name: "p1", Kind: "post", Target: platform.TxnRef{Type: movType},
				Post: &platform.TxnPost{
					Conserve: []string{"qty"},
					Legs: []platform.TxnPostLeg{
						{
							Name: "massleg", Target: movType, Direction: "credit",
							Changes: []platform.TxnSet{
								{Field: "voucher", From: "=V-DUMMY"},
								{Field: "node", From: "=WH-MAIN"},
								{Field: "item", From: "=RESIN"},
								{Field: "qty", From: "mqty"},
								{Field: "amt", From: "amt"},
							},
						},
						{
							Name: "lenleg", Target: lenMovType, Direction: "debit",
							Changes: []platform.TxnSet{
								{Field: "node", From: "=WH-MAIN"},
								{Field: "qty", From: "lqty"},
							},
						},
					},
				},
			}},
		},
	})

	onIn := platform.ExprReference("date", "input.on")
	itemRef := platform.ExprReference("text", "item")

	postTwoAction := ontology.Action{
		Name: "posttwo", Title: "Post two-leg", From: []string{"draft"},
		Inputs: []ontology.Input{
			{Name: "on", Title: "On", Type: "date", Required: true},
			{Name: "srcnode", Title: "Source node", Type: "text", Required: true},
			{Name: "srcqty", Title: "Source qty", Type: "quantity", Dimension: "mass", UnitRef: unitType, Required: true},
			{Name: "srcamt", Title: "Source amt", Type: "money", Required: true},
			{Name: "dstnode", Title: "Dest node", Type: "text", Required: true},
			{Name: "dstqty", Title: "Dest qty", Type: "quantity", Dimension: "mass", UnitRef: unitType, Required: true},
			{Name: "dstamt", Title: "Dest amt", Type: "money", Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: voucherType,
			Steps: []platform.TxnStep{
				{
					Name: "journal", Kind: "post", Target: platform.TxnRef{Type: movType},
					Post: &platform.TxnPost{
						On:       &onIn,
						Conserve: []string{"qty", "amt"},
						Legs: []platform.TxnPostLeg{
							{
								Name: "credit", Direction: "credit",
								Changes: []platform.TxnSet{
									{Field: "voucher", From: "$subject"},
									{Field: "node", From: "srcnode"},
									{Field: "item", Expr: &itemRef},
									{Field: "qty", From: "srcqty"},
									{Field: "amt", From: "srcamt"},
								},
							},
							{
								Name: "debit", Direction: "debit",
								Changes: []platform.TxnSet{
									{Field: "voucher", From: "$subject"},
									{Field: "node", From: "dstnode"},
									{Field: "item", Expr: &itemRef},
									{Field: "qty", From: "dstqty"},
									{Field: "amt", From: "dstamt"},
								},
							},
						},
					},
				},
				{
					Name: "markposted", Kind: "update", Target: platform.TxnRef{Type: voucherType, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", From: "=posted"}},
				},
			},
		},
	}

	postSplitAction := ontology.Action{
		Name: "postsplit", Title: "Post three-leg split", From: []string{"draft"},
		Inputs: []ontology.Input{
			{Name: "on", Title: "On", Type: "date", Required: true},
			{Name: "srcnode", Title: "Source node", Type: "text", Required: true},
			{Name: "srcqty", Title: "Source qty", Type: "quantity", Dimension: "mass", UnitRef: unitType, Required: true},
			{Name: "srcamt", Title: "Source amt", Type: "money", Required: true},
			{Name: "dstnodea", Title: "Dest node A", Type: "text", Required: true},
			{Name: "dstqtya", Title: "Dest qty A", Type: "quantity", Dimension: "mass", UnitRef: unitType, Required: true},
			{Name: "dstamta", Title: "Dest amt A", Type: "money", Required: true},
			{Name: "dstnodeb", Title: "Dest node B", Type: "text", Required: true},
			{Name: "dstqtyb", Title: "Dest qty B", Type: "quantity", Dimension: "mass", UnitRef: unitType, Required: true},
			{Name: "dstamtb", Title: "Dest amt B", Type: "money", Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: voucherType,
			Steps: []platform.TxnStep{
				{
					Name: "splitjournal", Kind: "post", Target: platform.TxnRef{Type: movType},
					Post: &platform.TxnPost{
						On:       &onIn,
						Conserve: []string{"qty", "amt"},
						Legs: []platform.TxnPostLeg{
							{
								Name: "src", Direction: "credit",
								Changes: []platform.TxnSet{
									{Field: "voucher", From: "$subject"},
									{Field: "node", From: "srcnode"},
									{Field: "item", Expr: &itemRef},
									{Field: "qty", From: "srcqty"},
									{Field: "amt", From: "srcamt"},
								},
							},
							{
								Name: "dsta", Direction: "debit",
								Changes: []platform.TxnSet{
									{Field: "voucher", From: "$subject"},
									{Field: "node", From: "dstnodea"},
									{Field: "item", Expr: &itemRef},
									{Field: "qty", From: "dstqtya"},
									{Field: "amt", From: "dstamta"},
								},
							},
							{
								Name: "dstb", Direction: "debit",
								Changes: []platform.TxnSet{
									{Field: "voucher", From: "$subject"},
									{Field: "node", From: "dstnodeb"},
									{Field: "item", Expr: &itemRef},
									{Field: "qty", From: "dstqtyb"},
									{Field: "amt", From: "dstamtb"},
								},
							},
						},
					},
				},
				{
					Name: "markposted", Kind: "update", Target: platform.TxnRef{Type: voucherType, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", From: "=posted"}},
				},
			},
		},
	}

	voidPostAction := ontology.Action{
		Name: "voidpost", Title: "Void posting", From: []string{"posted"},
		Inputs: []ontology.Input{
			{Name: "on", Title: "Reversal date", Type: "date", Required: true},
		},
		Transaction: &platform.BusinessTxn{
			Subject: voucherType,
			Steps: []platform.TxnStep{
				{
					Name: "revjournal", Kind: "post", Target: platform.TxnRef{Type: movType},
					Post: &platform.TxnPost{
						On:        &onIn,
						ReverseBy: "voucher",
					},
				},
				{
					Name: "markvoided", Kind: "update", Target: platform.TxnRef{Type: voucherType, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", From: "=voided"}},
				},
			},
		},
	}

	for id, act := range map[string]ontology.Action{"ACT-POSTTWO": postTwoAction, "ACT-POSTSPLIT": postSplitAction, "ACT-VOID": voidPostAction} {
		live.accept(t, "build.actiontype.create", build.ActionTypeType, id, map[string]any{
			"name": voucherType + "." + act.Name, "object": voucherType, "definition": act,
		})
		live.accept(t, "build.actiontype.publish", build.ActionTypeType, id, nil)
	}
	live.accept(t, "build.object.publish", build.ObjectType, "VOUCHER", nil)

	// Seed units: kg (1/1), box (10/1 kg), bag (5/2 kg = 2.5 kg), g (1/1000 kg)
	live.accept(t, unitType+".create", unitType, "kg", map[string]any{"title": "Kilogram", "dimension": "mass", "baseunit": "kg", "factornum": "1", "factorden": "1"})
	live.accept(t, unitType+".create", unitType, "box", map[string]any{"title": "Box (10kg)", "dimension": "mass", "baseunit": "kg", "factornum": "10", "factorden": "1"})
	live.accept(t, unitType+".create", unitType, "bag", map[string]any{"title": "Bag (2.5kg)", "dimension": "mass", "baseunit": "kg", "factornum": "5", "factorden": "2"})
	live.accept(t, unitType+".create", unitType, "g", map[string]any{"title": "Gram", "dimension": "mass", "baseunit": "kg", "factornum": "1", "factorden": "1000"})

	live.accept(t, periodType+".create", periodType, "CURRENT", map[string]any{"cutoff": "2026-10-01"})

	live.accept(t, voucherType+".create", voucherType, "V-IN-1", map[string]any{"title": "Inbound Batch 1", "item": "RESIN"})
	live.accept(t, voucherType+".create", voucherType, "V-IN-2", map[string]any{"title": "Inbound Batch 2", "item": "RESIN"})
	live.accept(t, voucherType+".create", voucherType, "V-SPLIT", map[string]any{"title": "Split Issue", "item": "RESIN"})

	qty := func(amount, unit string) map[string]any { return map[string]any{"amount": amount, "unit": unit} }
	usd := func(cents int64) map[string]any { return map[string]any{"amount": cents, "currency": "USD"} }

	// 1. Decision-phase refusal on unbalanced quantity across different units (2 box = 20 kg vs 19000 g = 19 kg)
	imgBefore := live.recordImage(t)
	if _, err := live.Submit(live.member(t), live.submission(voucherType+".posttwo", voucherType, "V-IN-1", map[string]any{
		"on": "2026-10-02", "srcnode": "CLEARING", "srcqty": qty("2", "box"), "srcamt": usd(20000),
		"dstnode": "WH-MAIN", "dstqty": qty("19000", "g"), "dstamt": usd(20000),
	}), invariantClock); err == nil || !strings.Contains(err.Message, "unbalanced") {
		t.Fatalf("unbalanced quantity refusal: %#v", err)
	}
	if diff := differingTypes(imgBefore, live.recordImage(t)); len(diff) != 0 {
		t.Fatalf("unbalanced quantity mutated record store: %v", diff)
	}

	// 2. Decision-phase refusal on unbalanced money (2 box == 8 bag == 20 kg, but $200.00 != $195.00)
	if _, err := live.Submit(live.member(t), live.submission(voucherType+".posttwo", voucherType, "V-IN-1", map[string]any{
		"on": "2026-10-02", "srcnode": "CLEARING", "srcqty": qty("2", "box"), "srcamt": usd(20000),
		"dstnode": "WH-MAIN", "dstqty": qty("8", "bag"), "dstamt": usd(19500),
	}), invariantClock); err == nil || !strings.Contains(err.Message, "unbalanced") {
		t.Fatalf("unbalanced money refusal: %+v", err)
	}

	// 3. Decision-phase refusal on mixed currencies ($200 USD vs $200 CAD)
	if _, err := live.Submit(live.member(t), live.submission(voucherType+".posttwo", voucherType, "V-IN-1", map[string]any{
		"on": "2026-10-02", "srcnode": "CLEARING", "srcqty": qty("2", "box"), "srcamt": usd(20000),
		"dstnode": "WH-MAIN", "dstqty": qty("20", "kg"), "dstamt": map[string]any{"amount": 20000, "currency": "CAD"},
	}), invariantClock); err == nil {
		t.Fatal("expected mixed currency double-entry posting to be refused")
	}

	// 4. Balanced dual-unit inbound Batch 1: credit CLEARING 20000 g (20 kg), debit WH-MAIN 2 box (20 kg) @ $200.00
	live.accept(t, voucherType+".posttwo", voucherType, "V-IN-1", map[string]any{
		"on": "2026-10-02", "srcnode": "CLEARING", "srcqty": qty("20000", "g"), "srcamt": usd(20000),
		"dstnode": "WH-MAIN", "dstqty": qty("2", "box"), "dstamt": usd(20000),
	})

	// 5. Balanced dual-unit inbound Batch 2: credit CLEARING 10 kg, debit WH-MAIN 4 bag (10 kg) @ $120.00
	live.accept(t, voucherType+".posttwo", voucherType, "V-IN-2", map[string]any{
		"on": "2026-10-03", "srcnode": "CLEARING", "srcqty": qty("10", "kg"), "srcamt": usd(12000),
		"dstnode": "WH-MAIN", "dstqty": qty("4", "bag"), "dstamt": usd(12000),
	})

	readPool := func(l *invariantTenant, node string) map[string]any {
		t.Helper()
		domain, _ := json.Marshal([][]any{{"node", "=", node}})
		page, err := l.Records(t.Context(), l.member(t), poolType, platform.Query{Domain: domain}, invariantClock)
		if err != nil || len(page.Records) != 1 {
			t.Fatalf("pool %s: %+v %v", node, page, err)
		}
		var out map[string]any
		_ = json.Unmarshal(platform.Raw(page.Records[0]), &out)
		return out
	}

	whPool := readPool(live, "WH-MAIN")
	whQty, _ := whPool["qty"].(map[string]any)
	whAmt, _ := whPool["amt"].(map[string]any)
	if whQty["baseAmount"] != "30" || whQty["baseUnit"] != "kg" || whAmt["amount"] != float64(32000) {
		t.Fatalf("WH-MAIN pool after 2 inbounds = %+v", whPool)
	}

	// Verify posted movement facts preserve original transaction units ("2 box", "-20000 g") alongside sealed base units ("20 kg", "-20 kg").
	movPage, err := live.Records(t.Context(), live.member(t), movType, platform.Query{Domain: platform.Raw([][]any{{"voucher", "=", "V-IN-1"}})}, invariantClock)
	if err != nil || len(movPage.Records) != 2 {
		t.Fatalf("V-IN-1 movement legs: %+v %v", movPage, err)
	}
	sawBoxDebit, sawGramCredit := false, false
	for _, raw := range movPage.Records {
		var row map[string]any
		_ = json.Unmarshal(platform.Raw(raw), &row)
		q, _ := row["qty"].(map[string]any)
		if row["node"] == "WH-MAIN" && q["amount"] == "2" && q["unit"] == "box" && q["baseAmount"] == "20" && q["baseUnit"] == "kg" {
			sawBoxDebit = true
		}
		if row["node"] == "CLEARING" && q["amount"] == "-20000" && q["unit"] == "g" && q["baseAmount"] == "-20" && q["baseUnit"] == "kg" {
			sawGramCredit = true
		}
	}
	if !sawBoxDebit || !sawGramCredit {
		t.Fatalf("dual-unit transaction+base preservation failed: %s", platform.Raw(movPage.Records))
	}

	// 6a. If FIFO outbound layer cost ($260.00 for 25 kg) disagrees with contra legs ($250.00), post-valuation conservation refuses in decision phase!
	if _, err := live.Submit(live.member(t), live.submission(voucherType+".postsplit", voucherType, "V-SPLIT", map[string]any{
		"on":      "2026-10-05",
		"srcnode": "WH-MAIN", "srcqty": qty("10", "bag"), "srcamt": usd(25000),
		"dstnodea": "LINE-A", "dstqtya": qty("3/2", "box"), "dstamta": usd(15000),
		"dstnodeb": "LINE-B", "dstqtyb": qty("10000", "g"), "dstamtb": usd(10000),
	}), invariantClock); err == nil || !strings.Contains(err.Message, "unbalanced") {
		t.Fatalf("post-depletion FIFO valuation imbalance refusal: %+v", err)
	}

	// 6b. Three-leg conserved split across 3 distinct units (10 bag = 25 kg outbound from WH-MAIN -> 3/2 box = 15 kg to LINE-A + 10000 g = 10 kg to LINE-B).
	// FIFO depletion on WH-MAIN consumes 20 kg ($200.00) from V-IN-1 + 5 kg ($60.00) from V-IN-2 = -$260.00!
	live.accept(t, voucherType+".postsplit", voucherType, "V-SPLIT", map[string]any{
		"on":      "2026-10-05",
		"srcnode": "WH-MAIN", "srcqty": qty("10", "bag"), "srcamt": usd(26000),
		"dstnodea": "LINE-A", "dstqtya": qty("3/2", "box"), "dstamta": usd(15600),
		"dstnodeb": "LINE-B", "dstqtyb": qty("10000", "g"), "dstamtb": usd(10400),
	})

	whAfterSplit := readPool(live, "WH-MAIN")
	if whAfterSplit["qty"].(map[string]any)["baseAmount"] != "5" || whAfterSplit["amt"].(map[string]any)["amount"] != float64(6000) {
		t.Fatalf("WH-MAIN after split = %+v, want 5 kg / $60.00", whAfterSplit)
	}
	if readPool(live, "LINE-A")["qty"].(map[string]any)["baseAmount"] != "15" || readPool(live, "LINE-B")["qty"].(map[string]any)["baseAmount"] != "10" {
		t.Fatalf("LINE-A / LINE-B pools mismatch")
	}

	// Verify period projection on quantity + money measures.
	period, refusal := live.AggregateObjectSet(live.member(t), objects.ObjectSetRequest{
		Set:      platform.ObjectSet{Object: poolType, Domain: platform.Raw([][]any{{"node", "=", "WH-MAIN"}})},
		Groups:   []string{"node"},
		Measures: []string{"sum:qty", "sum:amt"},
		From:     "2026-10-01",
		To:       "2026-10-31",
	}, invariantClock)
	if refusal != nil || len(period.Rows) != 1 {
		t.Fatalf("WH-MAIN period report: %+v %v", period, refusal)
	}
	for col, wantBase := range map[string]string{"opening:qty": "0", "debit:qty": "30", "credit:qty": "25", "closing:qty": "5"} {
		qMap, _ := period.Rows[0][col].(map[string]any)
		if qMap == nil {
			var decoded map[string]any
			_ = json.Unmarshal(platform.Raw(period.Rows[0][col]), &decoded)
			qMap = decoded
		}
		if qMap["baseAmount"] != wantBase {
			t.Fatalf("period %s = %+v, want baseAmount %s", col, period.Rows[0][col], wantBase)
		}
	}

	// 7. Period close cutoff guard: advance cutoff to 2026-10-04 and verify both backdated post and backdated reversal are refused in decision phase.
	live.accept(t, periodType+".edit", periodType, "CURRENT", map[string]any{"cutoff": "2026-10-04"})
	live.accept(t, voucherType+".create", voucherType, "V-BACKDATED", map[string]any{"title": "Backdated", "item": "RESIN"})
	if _, err := live.Submit(live.member(t), live.submission(voucherType+".posttwo", voucherType, "V-BACKDATED", map[string]any{
		"on": "2026-10-03", "srcnode": "CLEARING", "srcqty": qty("1", "kg"), "srcamt": usd(1000),
		"dstnode": "WH-MAIN", "dstqty": qty("1", "kg"), "dstamt": usd(1000),
	}), invariantClock); err == nil || !strings.Contains(err.Message, "closed before 2026-10-04") {
		t.Fatalf("backdated post close refusal: %+v", err)
	}
	if _, err := live.Submit(live.member(t), live.submission(voucherType+".voidpost", voucherType, "V-SPLIT", map[string]any{
		"on": "2026-10-03",
	}), invariantClock); err == nil || !strings.Contains(err.Message, "closed before 2026-10-04") {
		t.Fatalf("backdated void close refusal: %+v", err)
	}

	// 8. Consumed-layer immutable red-ink reversal refusal: V-IN-1 and V-IN-2 cannot be reversed while consumed by V-SPLIT!
	for _, vid := range []string{"V-IN-1", "V-IN-2"} {
		beforeImg := live.recordImage(t)
		_, err := live.Submit(live.member(t), live.submission(voucherType+".voidpost", voucherType, vid, map[string]any{
			"on": "2026-10-06",
		}), invariantClock)
		if err == nil || !strings.Contains(err.Message, "consumed by") {
			t.Fatalf("consumed slice reversal %s refusal: %+v", vid, err)
		}
		if diff := differingTypes(beforeImg, live.recordImage(t)); len(diff) != 0 {
			t.Fatalf("refused reversal of %s mutated record store: %v", vid, diff)
		}
	}

	// 9. Valid red-ink reversal: reverse consumer V-SPLIT first, then reverse origin V-IN-1.
	live.accept(t, voucherType+".voidpost", voucherType, "V-SPLIT", map[string]any{"on": "2026-10-06"})
	whRestored := readPool(live, "WH-MAIN")
	if whRestored["qty"].(map[string]any)["baseAmount"] != "30" || whRestored["amt"].(map[string]any)["amount"] != float64(32000) {
		t.Fatalf("WH-MAIN after V-SPLIT void = %+v, want 30 kg / $320.00", whRestored)
	}
	if readPool(live, "LINE-A")["qty"].(map[string]any)["baseAmount"] != "0" || readPool(live, "LINE-B")["qty"].(map[string]any)["baseAmount"] != "0" {
		t.Fatal("LINE-A / LINE-B not zeroed after V-SPLIT void")
	}

	live.accept(t, voucherType+".voidpost", voucherType, "V-IN-1", map[string]any{"on": "2026-10-07"})
	whFinal := readPool(live, "WH-MAIN")
	if whFinal["qty"].(map[string]any)["baseAmount"] != "10" || whFinal["amt"].(map[string]any)["amount"] != float64(12000) {
		t.Fatalf("WH-MAIN after V-IN-1 void = %+v, want 10 kg / $120.00", whFinal)
	}

	// Check that V-IN-1's reversal fact preserved the negated original transaction unit ("-2 box") and base unit ("-20 kg").
	allVin1, err := live.Records(t.Context(), live.member(t), movType, platform.Query{Domain: platform.Raw([][]any{{"voucher", "=", "V-IN-1"}})}, invariantClock)
	if err != nil || len(allVin1.Records) != 4 {
		t.Fatalf("V-IN-1 total movement rows (2 original + 2 red-ink reversals): %+v %v", allVin1, err)
	}
	sawNegBoxReversal := false
	for _, raw := range allVin1.Records {
		var row map[string]any
		_ = json.Unmarshal(platform.Raw(raw), &row)
		q, _ := row["qty"].(map[string]any)
		if row["node"] == "WH-MAIN" && row["reverses"] != nil && row["reverses"] != "" && q["amount"] == "-2" && q["unit"] == "box" && q["baseAmount"] == "-20" {
			sawNegBoxReversal = true
		}
	}
	if !sawNegBoxReversal {
		t.Fatalf("expected red-ink reversal to preserve -2 box (-20 kg): %s", platform.Raw(allVin1.Records))
	}

	// Verify independent reconciliation on both movement and slice ledgers.
	for _, ldg := range []string{movType, sliceType} {
		if diff, err := live.Projection.ReconcileLedger(ldg); err != nil || len(diff) > 0 {
			t.Fatalf("reconcile %s: %v %v", ldg, diff, err)
		}
	}
	remPage, err := live.Records(t.Context(), live.member(t), remType, platform.Query{}, invariantClock)
	if err != nil {
		t.Fatal(err)
	}
	nonZeroRem := 0
	for _, raw := range remPage.Records {
		var r map[string]any
		_ = json.Unmarshal(platform.Raw(raw), &r)
		q, _ := r["qty"].(map[string]any)
		if q["baseAmount"] != "0" {
			nonZeroRem++
			if q["baseAmount"] != "10" || r["amt"].(map[string]any)["amount"] != float64(12000) {
				t.Fatalf("unexpected remaining slice: %+v", r)
			}
		}
	}
	if nonZeroRem != 1 {
		t.Fatalf("expected 1 active remaining slice (V-IN-2: 10 kg / $120), got %d", nonZeroRem)
	}

	// 10. Mutate box conversion factor (10/1 -> 12/1) and verify deterministic K1 replay is byte-identical!
	live.accept(t, unitType+".edit", unitType, "box", map[string]any{"factornum": "12", "factorden": "1"})
	beforeImg := live.recordImage(t)
	fresh := live.restore(t, live.entries)
	afterImg := fresh.recordImage(t)
	for _, typ := range []string{movType, sliceType, voucherType} {
		if string(beforeImg[typ]) != string(afterImg[typ]) {
			t.Fatalf("replay byte mismatch for %s:\nbefore=%s\nafter=%s", typ, beforeImg[typ], afterImg[typ])
		}
	}
	for _, node := range []string{"WH-MAIN", "LINE-A", "LINE-B", "CLEARING"} {
		if string(platform.Raw(readPool(fresh, node))) != string(platform.Raw(readPool(live, node))) {
			t.Fatalf("replay pool balance mismatch on %s", node)
		}
	}
}
