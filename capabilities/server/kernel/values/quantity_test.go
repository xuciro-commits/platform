package values

import (
	"strings"
	"testing"
)

func TestQuantityAlgebraSealingAndBounds(t *testing.T) {
	sealed, err := SealQuantity(Quantity{Amount: "2.500", Unit: "t"}, "mass", nil)
	if err != nil {
		t.Fatal(err)
	}
	if sealed.Amount != "2.5" || sealed.BaseAmount != "2500000" || sealed.BaseUnit != "g" || sealed.FactorNum != "1000000" || sealed.FactorDen != "1" {
		t.Fatalf("unexpected sealed quantity: %+v", sealed)
	}
	if err := ValidateSealedQuantity(sealed, "mass"); err != nil {
		t.Fatal(err)
	}

	kgSpec, _ := StandardUnit("kg")
	asKg, err := ConvertQuantity(sealed, kgSpec)
	if err != nil || asKg.Amount != "2500" || asKg.Unit != "kg" || asKg.BaseAmount != "2500000" {
		t.Fatalf("expected 2500 kg, got %+v (%v)", asKg, err)
	}

	// Non-terminating rational conversion: 1/3 box * 12 = 4 pcs exact
	customResolve := func(u string) (UnitSpec, bool) {
		switch u {
		case "box":
			return UnitSpec{Unit: "box", Dimension: "count", BaseUnit: "pcs", FactorNum: "12", FactorDen: "1"}, true
		case "pcs":
			return UnitSpec{Unit: "pcs", Dimension: "count", BaseUnit: "pcs", FactorNum: "1", FactorDen: "1"}, true
		}
		return UnitSpec{}, false
	}
	thirdBox, err := SealQuantity(Quantity{Amount: "1/3", Unit: "box"}, "count", customResolve)
	if err != nil || thirdBox.Amount != "1/3" || thirdBox.BaseAmount != "4" || thirdBox.BaseUnit != "pcs" {
		t.Fatalf("expected 1/3 box = 4 pcs, got %+v (%v)", thirdBox, err)
	}
	pcsSpec, _ := customResolve("pcs")
	asPcs, err := ConvertQuantity(thirdBox, pcsSpec)
	if err != nil || asPcs.Amount != "4" || asPcs.Unit != "pcs" {
		t.Fatalf("expected exact 4 pcs, got %+v (%v)", asPcs, err)
	}

	// Cross-dimension refusal
	if _, err := SealQuantity(Quantity{Amount: "10", Unit: "m"}, "mass", nil); err == nil || !strings.Contains(err.Error(), "dimension") {
		t.Fatalf("expected cross-dimension SealQuantity refusal, got %v", err)
	}
	mSpec, _ := StandardUnit("m")
	if _, err := ConvertQuantity(sealed, mSpec); err == nil || !strings.Contains(err.Error(), "dimension") {
		t.Fatalf("expected cross-dimension ConvertQuantity refusal, got %v", err)
	}

	// Extreme digit/bit budget refusal
	huge := strings.Repeat("9", 40)
	if _, err := SealQuantity(Quantity{Amount: huge, Unit: "kg"}, "mass", nil); err == nil {
		t.Fatal("expected >38-digit amount to be refused")
	}
	if _, _, _, err := ParsePositiveFactor(huge, "1"); err == nil {
		t.Fatal("expected >38-digit conversion factor to be refused")
	}
	if _, _, _, err := ParsePositiveFactor("12", "0"); err == nil {
		t.Fatal("expected zero denominator factor to be refused")
	}

	// Tampered sealed baseAmount refusal
	tampered := sealed
	tampered.BaseAmount = "9999999"
	if err := ValidateSealedQuantity(tampered, "mass"); err == nil {
		t.Fatal("expected tampered BaseAmount to be refused")
	}
}
