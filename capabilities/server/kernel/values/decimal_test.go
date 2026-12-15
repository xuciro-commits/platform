package values

import (
	"encoding/json"
	"math/big"
	"math/rand"
	"strings"
	"testing"
)

func TestDecimalExactAdditionAndTaxChain(t *testing.T) {
	a, err := ParseDecimal("0.1")
	if err != nil {
		t.Fatalf("ParseDecimal(0.1): %v", err)
	}
	b, err := ParseDecimal("0.2")
	if err != nil {
		t.Fatalf("ParseDecimal(0.2): %v", err)
	}
	sum, err := a.Add(b)
	if err != nil || sum.String() != "0.3" {
		t.Fatalf("0.1 + 0.2 = (%q, %v), want 0.3", sum.String(), err)
	}

	// Chained tax & discount multiplication without intermediate float64 rounding:
	// 1234.5678 * 3 * 1.1325 * 1.0475 * 0.925 = 4064.15418062821875
	factors := []string{"1234.5678", "3", "1.1325", "1.0475", "0.925"}
	prod, _ := ParseDecimal("1")
	expectedRat := big.NewRat(1, 1)
	for _, f := range factors {
		d, err := ParseDecimal(f)
		if err != nil {
			t.Fatalf("ParseDecimal(%s): %v", f, err)
		}
		prod, err = prod.Mul(d)
		if err != nil {
			t.Fatalf("Mul(%s): %v", f, err)
		}
		r, _ := new(big.Rat).SetString(f)
		expectedRat.Mul(expectedRat, r)
	}
	if prod.String() != "4064.15418062821875" || prod.Rat().Cmp(expectedRat) != 0 {
		t.Fatalf("chained tax product = %q, want 4064.15418062821875", prod.String())
	}
	rounded, err := prod.Round(2)
	if err != nil || rounded.String() != "4064.15" {
		t.Fatalf("Round(2) = (%q, %v), want 4064.15", rounded.String(), err)
	}

	// High-precision 38-digit decimal roundtrip through JSON without float64 loss.
	const high = "12345678901234567890.123456789012345678"
	hd, err := ParseDecimal(high)
	if err != nil || hd.String() != high {
		t.Fatalf("high-precision ParseDecimal = (%q, %v), want %q", hd.String(), err, high)
	}
	type holder struct {
		Amount Decimal  `json:"amount,omitzero"`
		Opt    *Decimal `json:"opt,omitempty"`
	}
	zero := Decimal{}
	raw, err := json.Marshal(holder{Amount: hd, Opt: &zero})
	if err != nil {
		t.Fatalf("Marshal holder: %v", err)
	}
	const wantJSON = `{"amount":12345678901234567890.123456789012345678,"opt":0}`
	if string(raw) != wantJSON {
		t.Fatalf("Marshal holder = %s, want %s", raw, wantJSON)
	}
	var decoded holder
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("Unmarshal holder: %v", err)
	}
	if decoded.Amount != hd || decoded.Opt == nil || !decoded.Opt.IsZero() || *decoded.Opt != (Decimal{}) {
		t.Fatalf("roundtrip holder mismatch: %+v", decoded)
	}

	// Canonical zero & scientific notation normalization.
	for _, z := range []string{"0", "-0", "+0.000", "0.00e-5", "-00.0"} {
		dz, err := ParseDecimal(z)
		if err != nil || !dz.IsZero() || dz != (Decimal{}) || dz.String() != "0" {
			t.Fatalf("zero %q -> (%q, isZero=%v, err=%v)", z, dz.String(), dz.IsZero(), err)
		}
	}
	sci, err := ParseDecimal("-1.500e-7")
	if err != nil || sci.String() != "-0.00000015" {
		t.Fatalf("scientific canonicalization = (%q, %v), want -0.00000015", sci.String(), err)
	}

	// JSON unmarshal must reject quoted text and malformed/oversized numbers.
	for _, badJSON := range []string{`"1000"`, `true`, `{}`, `[]`, `""`, `1e100000`, `NaN`, `Infinity`} {
		var target Decimal
		if err := json.Unmarshal([]byte(badJSON), &target); err == nil {
			t.Fatalf("expected JSON %s to be rejected, got %q", badJSON, target.String())
		}
	}
	for _, badText := range []string{"", ".", "+", "-", "1.2.3", "1e999", strings.Repeat("9", 130)} {
		if _, err := ParseDecimal(badText); err == nil {
			t.Fatalf("expected ParseDecimal(%q) to fail", badText)
		}
	}

	// Exact terminating product whose scale >= 78 digits (e.g. 2^-39 * 2^-39 = 2^-78)
	// must fail scale budget instead of silently underflowing to 0.
	p39 := new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Lsh(big.NewInt(1), 39))
	d39, err := DecimalFromRat(p39)
	if err != nil {
		t.Fatalf("DecimalFromRat(2^-39): %v", err)
	}
	if over, err := d39.Mul(d39); err == nil {
		t.Fatalf("expected 2^-39 * 2^-39 scale overflow to fail, got %s", over.String())
	}

	// Schema Minimum/Maximum at 0.1 and 0.3 must compare against exact base-10 bounds.
	minBound, maxBound := 0.1, 0.3
	sch := ValueSchema{Type: "number", Minimum: &minBound, Maximum: &maxBound}
	if err := sch.Validate([]byte("0.1"), 64); err != nil {
		t.Fatalf("ValueSchema rejected exact 0.1 at Minimum=0.1: %v", err)
	}
	if err := sch.Validate([]byte("0.3"), 64); err != nil {
		t.Fatalf("ValueSchema rejected exact 0.3 at Maximum=0.3: %v", err)
	}
}

func TestDecimalTotalOrderAndPropertyAlgebra(t *testing.T) {
	rng := rand.New(rand.NewSource(1401))
	sample := func() Decimal {
		sign := ""
		if rng.Intn(3) == 0 {
			sign = "-"
		}
		whole := rng.Int63n(1_000_000_000_000)
		fracLen := rng.Intn(9)
		var b strings.Builder
		b.WriteString(sign)
		b.WriteString(big.NewInt(whole).String())
		if fracLen > 0 {
			b.WriteByte('.')
			for range fracLen {
				b.WriteByte(byte('0' + rng.Intn(10)))
			}
		}
		d, err := ParseDecimal(b.String())
		if err != nil {
			t.Fatalf("sample ParseDecimal(%q): %v", b.String(), err)
		}
		return d
	}

	for i := range 300 {
		x, y, z := sample(), sample(), sample()
		// Total order matches big.Rat.Cmp identically.
		if got, want := x.Cmp(y), x.Rat().Cmp(y.Rat()); got != want {
			t.Fatalf("iter %d: Cmp(%s, %s) = %d, want %d", i, x, y, got, want)
		}
		if (x == y) != (x.Cmp(y) == 0) {
			t.Fatalf("iter %d: Go == disagrees with Cmp for %s and %s", i, x, y)
		}
		// Commutativity: x + y == y + x, x * y == y * x
		xy, err1 := x.Add(y)
		yx, err2 := y.Add(x)
		if err1 != nil || err2 != nil || xy != yx {
			t.Fatalf("iter %d: Add commutativity failed: %s + %s", i, x, y)
		}
		mxy, err1 := x.Mul(y)
		myx, err2 := y.Mul(x)
		if err1 != nil || err2 != nil || mxy != myx {
			t.Fatalf("iter %d: Mul commutativity failed: %s * %s", i, x, y)
		}
		// Distributivity: x * (y + z) == x*y + x*z
		yz, err := y.Add(z)
		if err != nil {
			t.Fatal(err)
		}
		lhs, err := x.Mul(yz)
		if err != nil {
			t.Fatal(err)
		}
		xz, err := x.Mul(z)
		if err != nil {
			t.Fatal(err)
		}
		rhs, err := mxy.Add(xz)
		if err != nil {
			t.Fatal(err)
		}
		if lhs != rhs {
			t.Fatalf("iter %d: distributivity failed for x=%s y=%s z=%s: %s != %s", i, x, y, z, lhs, rhs)
		}
		// Inverse: (x + y) - y == x
		back, err := xy.Sub(y)
		if err != nil || back != x {
			t.Fatalf("iter %d: (x + y) - y = %s, want %s", i, back, x)
		}
	}
}
