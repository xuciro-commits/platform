package values

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

const (
	MaxQuantityFactorDigits = 38
	MaxQuantityFactorBits   = 128
	MaxQuantityRatBits      = 256
)

var (
	UnitCode      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,63}$`)
	posIntPattern = regexp.MustCompile(`^[0-9]+$`)
	decPattern    = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)
	ratPattern    = regexp.MustCompile(`^[+-]?[0-9]+/[0-9]+$`)
)

type Quantity struct {
	Amount     string `json:"amount"`
	Unit       string `json:"unit"`
	Dimension  string `json:"dimension,omitempty"`
	BaseAmount string `json:"baseAmount,omitempty"`
	BaseUnit   string `json:"baseUnit,omitempty"`
	FactorNum  string `json:"factorNum,omitempty"`
	FactorDen  string `json:"factorDen,omitempty"`
}

func (q Quantity) IsZero() bool { return q == (Quantity{}) }

type UnitSpec struct {
	Unit      string `json:"unit"`
	Dimension string `json:"dimension"`
	BaseUnit  string `json:"baseUnit"`
	FactorNum string `json:"factorNum"`
	FactorDen string `json:"factorDen"`
}

func ValidDimension(dim string) bool {
	return Identifier.MatchString(dim)
}

func ValidUnitCode(code string) bool {
	return UnitCode.MatchString(code) && !strings.Contains(code, "//")
}

var standardUnits = []UnitSpec{
	{Unit: "mg", Dimension: "mass", BaseUnit: "g", FactorNum: "1", FactorDen: "1000"},
	{Unit: "g", Dimension: "mass", BaseUnit: "g", FactorNum: "1", FactorDen: "1"},
	{Unit: "kg", Dimension: "mass", BaseUnit: "g", FactorNum: "1000", FactorDen: "1"},
	{Unit: "t", Dimension: "mass", BaseUnit: "g", FactorNum: "1000000", FactorDen: "1"},
	{Unit: "lb", Dimension: "mass", BaseUnit: "g", FactorNum: "45359237", FactorDen: "100000"},
	{Unit: "oz", Dimension: "mass", BaseUnit: "g", FactorNum: "45359237", FactorDen: "1600000"},

	{Unit: "um", Dimension: "length", BaseUnit: "mm", FactorNum: "1", FactorDen: "1000"},
	{Unit: "mm", Dimension: "length", BaseUnit: "mm", FactorNum: "1", FactorDen: "1"},
	{Unit: "cm", Dimension: "length", BaseUnit: "mm", FactorNum: "10", FactorDen: "1"},
	{Unit: "m", Dimension: "length", BaseUnit: "mm", FactorNum: "1000", FactorDen: "1"},
	{Unit: "km", Dimension: "length", BaseUnit: "mm", FactorNum: "1000000", FactorDen: "1"},
	{Unit: "in", Dimension: "length", BaseUnit: "mm", FactorNum: "127", FactorDen: "5"},
	{Unit: "ft", Dimension: "length", BaseUnit: "mm", FactorNum: "1524", FactorDen: "5"},

	{Unit: "mm2", Dimension: "area", BaseUnit: "mm2", FactorNum: "1", FactorDen: "1"},
	{Unit: "cm2", Dimension: "area", BaseUnit: "mm2", FactorNum: "100", FactorDen: "1"},
	{Unit: "m2", Dimension: "area", BaseUnit: "mm2", FactorNum: "1000000", FactorDen: "1"},

	{Unit: "ml", Dimension: "volume", BaseUnit: "ml", FactorNum: "1", FactorDen: "1"},
	{Unit: "l", Dimension: "volume", BaseUnit: "ml", FactorNum: "1000", FactorDen: "1"},
	{Unit: "m3", Dimension: "volume", BaseUnit: "ml", FactorNum: "1000000", FactorDen: "1"},

	{Unit: "ms", Dimension: "time", BaseUnit: "s", FactorNum: "1", FactorDen: "1000"},
	{Unit: "s", Dimension: "time", BaseUnit: "s", FactorNum: "1", FactorDen: "1"},
	{Unit: "min", Dimension: "time", BaseUnit: "s", FactorNum: "60", FactorDen: "1"},
	{Unit: "h", Dimension: "time", BaseUnit: "s", FactorNum: "3600", FactorDen: "1"},
	{Unit: "d", Dimension: "time", BaseUnit: "s", FactorNum: "86400", FactorDen: "1"},

	{Unit: "mK", Dimension: "temperature_delta", BaseUnit: "K", FactorNum: "1", FactorDen: "1000"},
	{Unit: "K", Dimension: "temperature_delta", BaseUnit: "K", FactorNum: "1", FactorDen: "1"},

	{Unit: "uA", Dimension: "electric_current", BaseUnit: "mA", FactorNum: "1", FactorDen: "1000"},
	{Unit: "mA", Dimension: "electric_current", BaseUnit: "mA", FactorNum: "1", FactorDen: "1"},
	{Unit: "A", Dimension: "electric_current", BaseUnit: "mA", FactorNum: "1000", FactorDen: "1"},

	{Unit: "B", Dimension: "data", BaseUnit: "B", FactorNum: "1", FactorDen: "1"},
	{Unit: "KB", Dimension: "data", BaseUnit: "B", FactorNum: "1000", FactorDen: "1"},
	{Unit: "KiB", Dimension: "data", BaseUnit: "B", FactorNum: "1024", FactorDen: "1"},
	{Unit: "MB", Dimension: "data", BaseUnit: "B", FactorNum: "1000000", FactorDen: "1"},
	{Unit: "MiB", Dimension: "data", BaseUnit: "B", FactorNum: "1048576", FactorDen: "1"},
	{Unit: "GB", Dimension: "data", BaseUnit: "B", FactorNum: "1000000000", FactorDen: "1"},
	{Unit: "GiB", Dimension: "data", BaseUnit: "B", FactorNum: "1073741824", FactorDen: "1"},

	{Unit: "pcs", Dimension: "count", BaseUnit: "pcs", FactorNum: "1", FactorDen: "1"},
	{Unit: "pair", Dimension: "count", BaseUnit: "pcs", FactorNum: "2", FactorDen: "1"},
	{Unit: "dozen", Dimension: "count", BaseUnit: "pcs", FactorNum: "12", FactorDen: "1"},
	{Unit: "hundred", Dimension: "count", BaseUnit: "pcs", FactorNum: "100", FactorDen: "1"},
	{Unit: "thousand", Dimension: "count", BaseUnit: "pcs", FactorNum: "1000", FactorDen: "1"},
}

var standardUnitsByCode = func() map[string]UnitSpec {
	m := make(map[string]UnitSpec, len(standardUnits))
	for _, u := range standardUnits {
		m[u.Unit] = u
	}
	return m
}()

func StandardUnit(code string) (UnitSpec, bool) {
	u, ok := standardUnitsByCode[strings.TrimSpace(code)]
	return u, ok
}

func StandardUnitsForDimension(dim string) []UnitSpec {
	var out []UnitSpec
	for _, u := range standardUnits {
		if dim == "" || u.Dimension == dim {
			out = append(out, u)
		}
	}
	return out
}

func countSignificantDigits(s string) int {
	s = strings.TrimLeft(s, "+-0")
	return len(s)
}

func ParseBoundedRat(text string, maxDigits, maxBits int) (*big.Rat, error) {
	s := strings.TrimSpace(text)
	if s == "" || len(s) > maxDigits*2+4 {
		return nil, fmt.Errorf("quantity amount exceeds digit budget")
	}
	switch {
	case decPattern.MatchString(s):
		unsigned := strings.TrimLeft(s, "+-")
		whole, frac, _ := strings.Cut(unsigned, ".")
		if countSignificantDigits(whole)+len(strings.TrimRight(frac, "0")) > maxDigits || len(frac) > maxDigits {
			return nil, fmt.Errorf("quantity decimal exceeds %d digits", maxDigits)
		}
	case ratPattern.MatchString(s):
		unsigned := strings.TrimLeft(s, "+-")
		numStr, denStr, _ := strings.Cut(unsigned, "/")
		if countSignificantDigits(numStr) > maxDigits || countSignificantDigits(denStr) > maxDigits {
			return nil, fmt.Errorf("quantity rational exceeds %d digits", maxDigits)
		}
		if strings.TrimLeft(denStr, "0") == "" {
			return nil, fmt.Errorf("quantity rational denominator must be positive")
		}
	default:
		return nil, fmt.Errorf("quantity amount must be a finite decimal or rational")
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Num().BitLen() > maxBits || r.Denom().BitLen() > maxBits {
		return nil, fmt.Errorf("quantity rational exceeds %d-bit bound", maxBits)
	}
	return r, nil
}

func ParsePositiveFactor(numText, denText string) (*big.Rat, string, string, error) {
	numStr := strings.TrimSpace(numText)
	denStr := strings.TrimSpace(denText)
	if numStr == "" || denStr == "" || !posIntPattern.MatchString(numStr) || !posIntPattern.MatchString(denStr) {
		return nil, "", "", fmt.Errorf("unit conversion factor requires positive integer numerator and denominator")
	}
	if countSignificantDigits(numStr) > MaxQuantityFactorDigits || countSignificantDigits(denStr) > MaxQuantityFactorDigits {
		return nil, "", "", fmt.Errorf("unit conversion factor exceeds %d digits", MaxQuantityFactorDigits)
	}
	num, ok1 := new(big.Int).SetString(numStr, 10)
	den, ok2 := new(big.Int).SetString(denStr, 10)
	if !ok1 || !ok2 || num.Sign() <= 0 || den.Sign() <= 0 || num.BitLen() > MaxQuantityFactorBits || den.BitLen() > MaxQuantityFactorBits {
		return nil, "", "", fmt.Errorf("unit conversion factor must be positive and within %d bits", MaxQuantityFactorBits)
	}
	f := new(big.Rat).SetFrac(num, den)
	if f.Num().BitLen() > MaxQuantityFactorBits || f.Denom().BitLen() > MaxQuantityFactorBits {
		return nil, "", "", fmt.Errorf("unit conversion factor exceeds %d bits", MaxQuantityFactorBits)
	}
	return f, f.Num().String(), f.Denom().String(), nil
}

func FormatExactRat(r *big.Rat) (string, error) {
	if r == nil {
		return "0", nil
	}
	if r.Num().BitLen() > MaxQuantityRatBits || r.Denom().BitLen() > MaxQuantityRatBits {
		return "", fmt.Errorf("quantity result exceeds %d-bit rational budget", MaxQuantityRatBits)
	}
	if r.Sign() == 0 {
		return "0", nil
	}
	den := new(big.Int).Set(r.Denom())
	two, five, one := big.NewInt(2), big.NewInt(5), big.NewInt(1)
	a, b := 0, 0
	for new(big.Int).Mod(den, two).Sign() == 0 {
		den.Quo(den, two)
		a++
		if a > MaxQuantityFactorDigits {
			break
		}
	}
	for a <= MaxQuantityFactorDigits && new(big.Int).Mod(den, five).Sign() == 0 {
		den.Quo(den, five)
		b++
		if b > MaxQuantityFactorDigits {
			break
		}
	}
	places := max(a, b)
	if den.Cmp(one) == 0 && places <= MaxQuantityFactorDigits {
		text := r.FloatString(places)
		if strings.Contains(text, ".") {
			text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
		}
		if text == "" || text == "-0" {
			return "0", nil
		}
		return text, nil
	}
	return r.RatString(), nil
}

func SealQuantity(q Quantity, expectedDim string, resolve func(string) (UnitSpec, bool)) (Quantity, error) {
	unit := strings.TrimSpace(q.Unit)
	if !ValidUnitCode(unit) {
		return Quantity{}, fmt.Errorf("quantity unit %q is invalid", q.Unit)
	}
	amt, err := ParseBoundedRat(q.Amount, MaxQuantityFactorDigits, MaxQuantityRatBits)
	if err != nil {
		return Quantity{}, err
	}
	var spec UnitSpec
	var ok bool
	if resolve != nil {
		spec, ok = resolve(unit)
	} else {
		spec, ok = StandardUnit(unit)
	}
	if !ok {
		return Quantity{}, fmt.Errorf("quantity unit %q is undeclared", unit)
	}
	dim := strings.TrimSpace(spec.Dimension)
	if !ValidDimension(dim) {
		return Quantity{}, fmt.Errorf("quantity unit %q has invalid dimension %q", unit, spec.Dimension)
	}
	if expectedDim != "" && dim != expectedDim {
		return Quantity{}, fmt.Errorf("quantity dimension %q differs from declared dimension %q", dim, expectedDim)
	}
	baseUnit := strings.TrimSpace(spec.BaseUnit)
	if !ValidUnitCode(baseUnit) {
		return Quantity{}, fmt.Errorf("quantity unit %q has invalid base unit %q", unit, spec.BaseUnit)
	}
	factor, numStr, denStr, err := ParsePositiveFactor(spec.FactorNum, spec.FactorDen)
	if err != nil {
		return Quantity{}, err
	}
	base := new(big.Rat).Mul(amt, factor)
	amtStr, err := FormatExactRat(amt)
	if err != nil {
		return Quantity{}, err
	}
	baseStr, err := FormatExactRat(base)
	if err != nil {
		return Quantity{}, err
	}
	return Quantity{
		Amount:     amtStr,
		Unit:       unit,
		Dimension:  dim,
		BaseAmount: baseStr,
		BaseUnit:   baseUnit,
		FactorNum:  numStr,
		FactorDen:  denStr,
	}, nil
}

func ValidateSealedQuantity(q Quantity, expectedDim string) error {
	if q.IsZero() {
		return nil
	}
	if !ValidUnitCode(q.Unit) || !ValidDimension(q.Dimension) || !ValidUnitCode(q.BaseUnit) {
		return fmt.Errorf("quantity requires sealed unit, dimension and base unit")
	}
	if expectedDim != "" && q.Dimension != expectedDim {
		return fmt.Errorf("quantity dimension %q differs from declared dimension %q", q.Dimension, expectedDim)
	}
	amt, err := ParseBoundedRat(q.Amount, MaxQuantityFactorDigits, MaxQuantityRatBits)
	if err != nil {
		return err
	}
	factor, _, _, err := ParsePositiveFactor(q.FactorNum, q.FactorDen)
	if err != nil {
		return err
	}
	base, err := ParseBoundedRat(q.BaseAmount, MaxQuantityFactorDigits, MaxQuantityRatBits)
	if err != nil {
		return err
	}
	expectedBase := new(big.Rat).Mul(amt, factor)
	if expectedBase.Num().BitLen() > MaxQuantityRatBits || expectedBase.Denom().BitLen() > MaxQuantityRatBits || expectedBase.Cmp(base) != 0 {
		return fmt.Errorf("sealed quantity base amount does not match factor")
	}
	return nil
}

func ConvertQuantity(q Quantity, target UnitSpec) (Quantity, error) {
	if err := ValidateSealedQuantity(q, ""); err != nil {
		return Quantity{}, err
	}
	if q.Dimension != strings.TrimSpace(target.Dimension) || q.BaseUnit != strings.TrimSpace(target.BaseUnit) {
		return Quantity{}, fmt.Errorf("cannot convert quantity across dimensions (%s -> %s)", q.Dimension, target.Dimension)
	}
	if !ValidUnitCode(strings.TrimSpace(target.Unit)) {
		return Quantity{}, fmt.Errorf("target unit %q is invalid", target.Unit)
	}
	base, err := ParseBoundedRat(q.BaseAmount, MaxQuantityFactorDigits, MaxQuantityRatBits)
	if err != nil {
		return Quantity{}, err
	}
	targetFactor, numStr, denStr, err := ParsePositiveFactor(target.FactorNum, target.FactorDen)
	if err != nil {
		return Quantity{}, err
	}
	converted := new(big.Rat).Quo(base, targetFactor)
	amtStr, err := FormatExactRat(converted)
	if err != nil {
		return Quantity{}, err
	}
	baseStr, err := FormatExactRat(base)
	if err != nil {
		return Quantity{}, err
	}
	return Quantity{
		Amount:     amtStr,
		Unit:       strings.TrimSpace(target.Unit),
		Dimension:  q.Dimension,
		BaseAmount: baseStr,
		BaseUnit:   q.BaseUnit,
		FactorNum:  numStr,
		FactorDen:  denStr,
	}, nil
}
