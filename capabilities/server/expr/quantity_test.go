package expr

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestQuantityCompileAndEvalDimensionAlgebra(t *testing.T) {
	schema := Schema{
		Refs: map[string]Type{
			"m1":   {Kind: "quantity", Dimension: "mass"},
			"m2":   {Kind: "quantity", Dimension: "mass"},
			"len":  {Kind: "quantity", Dimension: "length"},
			"open": {Kind: "quantity"},
		},
		Sets: map[string]SetType{
			"lines": {
				Policy: "complete",
				Element: Type{
					Kind: "reference",
					Fields: map[string]Type{
						"qty": {Kind: "quantity"},
					},
				},
			},
		},
	}

	// 1. Static cross-dimension rejection (+, -, >, convert-unit, ratio /)
	for _, bad := range []Expr{
		{Op: "+", Kind: "quantity", Args: []Expr{RefOf("quantity", "m1"), RefOf("quantity", "len")}},
		{Op: "<", Kind: "boolean", Args: []Expr{RefOf("quantity", "m1"), RefOf("quantity", "len")}},
		{Op: "/", Kind: "decimal", Args: []Expr{RefOf("quantity", "m1"), RefOf("quantity", "len")}},
		{Op: "convert-unit", Kind: "quantity", Args: []Expr{RefOf("quantity", "m1"), LiteralOf("text", "mm")}},
		{Op: "+", Kind: "quantity", Args: []Expr{RefOf("quantity", "m1"), LiteralOf("decimal", 5)}},
		{Op: "*", Kind: "quantity", Args: []Expr{RefOf("quantity", "m1"), RefOf("quantity", "m2")}},
	} {
		if _, err := Compile(bad, schema); err == nil || !strings.Contains(err.Error(), "dimension") {
			t.Fatalf("expected compile-time dimension refusal for %+v, got %v", bad, err)
		}
	}

	// 2. Exact same-dimension arithmetic & unit conversion (2.5 t - 350 kg - 500 g -> 2149.5 kg)
	convExpr := Expr{
		Op: "convert-unit", Kind: "quantity",
		Args: []Expr{
			{Op: "-", Kind: "quantity", Args: []Expr{RefOf("quantity", "m1"), RefOf("quantity", "m2")}},
			LiteralOf("text", "kg"),
		},
	}
	prog, err := Compile(convExpr, schema)
	if err != nil {
		t.Fatal(err)
	}
	ctx := Context{
		Now:   time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
		Today: "2026-12-11",
		Refs: map[string]Value{
			"m1":   Present("quantity", map[string]any{"amount": "2.5", "unit": "t"}),
			"m2":   Present("quantity", map[string]any{"amount": "350500", "unit": "g"}),
			"len":  Present("quantity", map[string]any{"amount": "1", "unit": "spool", "dimension": "length", "baseUnit": "mm", "factorNum": "10000", "factorDen": "3"}),
			"open": Present("quantity", map[string]any{"amount": "10", "unit": "m"}),
		},
		Units: map[string]UnitDef{
			"spool": {Dimension: "length", BaseUnit: "mm", FactorNum: "10000", FactorDen: "3"},
		},
	}
	res, err := prog.Eval(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	_ = json.Unmarshal(res.Value.Data, &got)
	if got["amount"] != "2149.5" || got["unit"] != "kg" || got["baseAmount"] != "2149500" || got["baseUnit"] != "g" {
		t.Fatalf("expected exact 2149.5 kg, got %+v", got)
	}

	// 3. Non-terminating rational unit (10000/3 mm * 3 -> 10000 mm exact)
	spoolProg, err := Compile(Expr{
		Op: "convert-unit", Kind: "quantity",
		Args: []Expr{
			{Op: "*", Kind: "quantity", Args: []Expr{RefOf("quantity", "len"), LiteralOf("integer", 3)}},
			LiteralOf("text", "m"),
		},
	}, schema)
	if err != nil {
		t.Fatal(err)
	}
	spoolRes, err := spoolProg.Eval(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var spoolGot map[string]string
	_ = json.Unmarshal(spoolRes.Value.Data, &spoolGot)
	if spoolGot["amount"] != "10" || spoolGot["unit"] != "m" || spoolGot["baseAmount"] != "10000" {
		t.Fatalf("expected exact 10 m (10000 mm), got %+v", spoolGot)
	}

	// 4. Dynamic cross-dimension refusal at runtime (open="10 m" vs m1="2.5 t")
	dynCmp, err := Compile(Expr{
		Op: ">", Kind: "boolean",
		Args: []Expr{RefOf("quantity", "m1"), RefOf("quantity", "open")},
	}, schema)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dynCmp.Eval(ctx); err == nil || !strings.Contains(err.Error(), "dimension") {
		t.Fatalf("expected runtime dimension refusal comparing mass and length, got %v", err)
	}

	// 5. Aggregate sum over compatible mixed units (2 kg + 500 g = 2.5 kg) vs cross-dimension aggregate
	aggProg, err := Compile(Expr{
		Op: "sum", Kind: "quantity",
		Agg: &Aggregate{Source: "lines", Field: []string{"qty"}},
	}, schema)
	if err != nil {
		t.Fatal(err)
	}
	ctx.Sets = map[string]Collection{
		"lines": {
			Complete: true,
			Items: []Item{
				{ID: "1", Fields: map[string]Value{"qty": Present("quantity", map[string]any{"amount": "2", "unit": "kg"})}},
				{ID: "2", Fields: map[string]Value{"qty": Present("quantity", map[string]any{"amount": "500", "unit": "g"})}},
			},
		},
	}
	aggRes, err := aggProg.Eval(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var aggGot map[string]string
	_ = json.Unmarshal(aggRes.Value.Data, &aggGot)
	if aggGot["amount"] != "2.5" || aggGot["unit"] != "kg" || aggGot["baseAmount"] != "2500" {
		t.Fatalf("expected sum 2.5 kg (2500 g), got %+v", aggGot)
	}

	// Cross-dimension items in NumericAggregate return Status == "null" (matching mixed-currency money contract)
	ctx.Sets["lines"] = Collection{
		Complete: true,
		Items: []Item{
			{ID: "1", Fields: map[string]Value{"qty": Present("quantity", map[string]any{"amount": "2", "unit": "kg"})}},
			{ID: "2", Fields: map[string]Value{"qty": Present("quantity", map[string]any{"amount": "5", "unit": "m"})}},
		},
	}
	mixedRes, err := aggProg.Eval(ctx)
	if err != nil || mixedRes.Value.Status != "null" {
		t.Fatalf("expected cross-dimension aggregate to return null status, got %+v (%v)", mixedRes, err)
	}
}
