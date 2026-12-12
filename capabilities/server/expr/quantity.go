package expr

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

const (
	maxQuantityDigits     = 38
	maxQuantityFactorBits = 128
	maxQuantityRatBits    = 256
)

var (
	qtyUnitPattern   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,63}$`)
	qtyDimPattern    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	qtyPosIntPattern = regexp.MustCompile(`^[0-9]+$`)
	qtyRatPattern    = regexp.MustCompile(`^[+-]?[0-9]+/[0-9]+$`)
)

type UnitDef struct {
	Dimension string `json:"dimension"`
	BaseUnit  string `json:"baseUnit"`
	FactorNum string `json:"factorNum"`
	FactorDen string `json:"factorDen"`
}

type quantityVal struct {
	amount    *big.Rat
	unit      string
	dimension string
	baseUnit  string
	factor    *big.Rat
}

func (q quantityVal) base() *big.Rat {
	return new(big.Rat).Mul(q.amount, q.factor)
}

var stdUnits = map[string]UnitDef{
	"mg": {Dimension: "mass", BaseUnit: "g", FactorNum: "1", FactorDen: "1000"},
	"g":  {Dimension: "mass", BaseUnit: "g", FactorNum: "1", FactorDen: "1"},
	"kg": {Dimension: "mass", BaseUnit: "g", FactorNum: "1000", FactorDen: "1"},
	"t":  {Dimension: "mass", BaseUnit: "g", FactorNum: "1000000", FactorDen: "1"},
	"lb": {Dimension: "mass", BaseUnit: "g", FactorNum: "45359237", FactorDen: "100000"},
	"oz": {Dimension: "mass", BaseUnit: "g", FactorNum: "45359237", FactorDen: "1600000"},

	"um": {Dimension: "length", BaseUnit: "mm", FactorNum: "1", FactorDen: "1000"},
	"mm": {Dimension: "length", BaseUnit: "mm", FactorNum: "1", FactorDen: "1"},
	"cm": {Dimension: "length", BaseUnit: "mm", FactorNum: "10", FactorDen: "1"},
	"m":  {Dimension: "length", BaseUnit: "mm", FactorNum: "1000", FactorDen: "1"},
	"km": {Dimension: "length", BaseUnit: "mm", FactorNum: "1000000", FactorDen: "1"},
	"in": {Dimension: "length", BaseUnit: "mm", FactorNum: "127", FactorDen: "5"},
	"ft": {Dimension: "length", BaseUnit: "mm", FactorNum: "1524", FactorDen: "5"},

	"mm2": {Dimension: "area", BaseUnit: "mm2", FactorNum: "1", FactorDen: "1"},
	"cm2": {Dimension: "area", BaseUnit: "mm2", FactorNum: "100", FactorDen: "1"},
	"m2":  {Dimension: "area", BaseUnit: "mm2", FactorNum: "1000000", FactorDen: "1"},

	"ml": {Dimension: "volume", BaseUnit: "ml", FactorNum: "1", FactorDen: "1"},
	"l":  {Dimension: "volume", BaseUnit: "ml", FactorNum: "1000", FactorDen: "1"},
	"m3": {Dimension: "volume", BaseUnit: "ml", FactorNum: "1000000", FactorDen: "1"},

	"ms":  {Dimension: "time", BaseUnit: "s", FactorNum: "1", FactorDen: "1000"},
	"s":   {Dimension: "time", BaseUnit: "s", FactorNum: "1", FactorDen: "1"},
	"min": {Dimension: "time", BaseUnit: "s", FactorNum: "60", FactorDen: "1"},
	"h":   {Dimension: "time", BaseUnit: "s", FactorNum: "3600", FactorDen: "1"},
	"d":   {Dimension: "time", BaseUnit: "s", FactorNum: "86400", FactorDen: "1"},

	"mK": {Dimension: "temperature_delta", BaseUnit: "K", FactorNum: "1", FactorDen: "1000"},
	"K":  {Dimension: "temperature_delta", BaseUnit: "K", FactorNum: "1", FactorDen: "1"},

	"uA": {Dimension: "electric_current", BaseUnit: "mA", FactorNum: "1", FactorDen: "1"},
	"mA": {Dimension: "electric_current", BaseUnit: "mA", FactorNum: "1", FactorDen: "1"},
	"A":  {Dimension: "electric_current", BaseUnit: "mA", FactorNum: "1000", FactorDen: "1"},

	"B":   {Dimension: "data", BaseUnit: "B", FactorNum: "1", FactorDen: "1"},
	"KB":  {Dimension: "data", BaseUnit: "B", FactorNum: "1000", FactorDen: "1"},
	"KiB": {Dimension: "data", BaseUnit: "B", FactorNum: "1024", FactorDen: "1"},
	"MB":  {Dimension: "data", BaseUnit: "B", FactorNum: "1000000", FactorDen: "1"},
	"MiB": {Dimension: "data", BaseUnit: "B", FactorNum: "1048576", FactorDen: "1"},
	"GB":  {Dimension: "data", BaseUnit: "B", FactorNum: "1000000000", FactorDen: "1"},
	"GiB": {Dimension: "data", BaseUnit: "B", FactorNum: "1073741824", FactorDen: "1"},

	"pcs":      {Dimension: "count", BaseUnit: "pcs", FactorNum: "1", FactorDen: "1"},
	"pair":     {Dimension: "count", BaseUnit: "pcs", FactorNum: "2", FactorDen: "1"},
	"dozen":    {Dimension: "count", BaseUnit: "pcs", FactorNum: "12", FactorDen: "1"},
	"hundred":  {Dimension: "count", BaseUnit: "pcs", FactorNum: "100", FactorDen: "1"},
	"thousand": {Dimension: "count", BaseUnit: "pcs", FactorNum: "1000", FactorDen: "1"},
}

func resolveUnitDef(code string, custom map[string]UnitDef) (UnitDef, bool) {
	u := strings.TrimSpace(code)
	if custom != nil {
		if def, ok := custom[u]; ok {
			return def, true
		}
	}
	def, ok := stdUnits[u]
	return def, ok
}

func parseQtyRat(v any, at string) (*big.Rat, error) {
	var text string
	switch x := v.(type) {
	case string:
		text = strings.TrimSpace(x)
	default:
		n, err := rat(v)
		if err != nil {
			return nil, fail("quantity", at, "bounded numeric or rational amount required")
		}
		text = n.RatString()
		if decimalText.MatchString(fmt.Sprint(v)) {
			text = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	if text == "" || len(text) > maxQuantityDigits*2+4 {
		return nil, fail("budget", at, "quantity amount exceeds digit budget")
	}
	switch {
	case decimalText.MatchString(text):
		unsigned := strings.TrimLeft(text, "+-")
		whole, frac, _ := strings.Cut(unsigned, ".")
		sigWhole := len(strings.TrimLeft(whole, "0"))
		if sigWhole+len(strings.TrimRight(frac, "0")) > maxQuantityDigits || len(frac) > maxQuantityDigits {
			return nil, fail("budget", at, "quantity decimal exceeds 38 digits")
		}
	case qtyRatPattern.MatchString(text):
		unsigned := strings.TrimLeft(text, "+-")
		numStr, denStr, _ := strings.Cut(unsigned, "/")
		if len(strings.TrimLeft(numStr, "0")) > maxQuantityDigits || len(strings.TrimLeft(denStr, "0")) > maxQuantityDigits {
			return nil, fail("budget", at, "quantity rational exceeds 38 digits")
		}
		if strings.TrimLeft(denStr, "0") == "" {
			return nil, fail("division-zero", at, "quantity denominator must be positive")
		}
	default:
		return nil, fail("quantity", at, "quantity amount must be a decimal or rational")
	}
	r, ok := new(big.Rat).SetString(text)
	if !ok || r.Num().BitLen() > maxQuantityRatBits || r.Denom().BitLen() > maxQuantityRatBits {
		return nil, fail("budget", at, "quantity rational budget exceeded")
	}
	return r, nil
}

func parseQtyFactor(numText, denText, at string) (*big.Rat, error) {
	nStr := strings.TrimSpace(numText)
	dStr := strings.TrimSpace(denText)
	if !qtyPosIntPattern.MatchString(nStr) || !qtyPosIntPattern.MatchString(dStr) {
		return nil, fail("quantity", at, "positive integer conversion factor required")
	}
	if len(strings.TrimLeft(nStr, "0")) > maxQuantityDigits || len(strings.TrimLeft(dStr, "0")) > maxQuantityDigits {
		return nil, fail("budget", at, "unit conversion factor exceeds 38 digits")
	}
	num, ok1 := new(big.Int).SetString(nStr, 10)
	den, ok2 := new(big.Int).SetString(dStr, 10)
	if !ok1 || !ok2 || num.Sign() <= 0 || den.Sign() <= 0 || num.BitLen() > maxQuantityFactorBits || den.BitLen() > maxQuantityFactorBits {
		return nil, fail("budget", at, "unit conversion factor exceeds 128-bit positive integer bound")
	}
	f := new(big.Rat).SetFrac(num, den)
	if f.Num().BitLen() > maxQuantityFactorBits || f.Denom().BitLen() > maxQuantityFactorBits {
		return nil, fail("budget", at, "unit conversion factor exceeds 128-bit bound")
	}
	return f, nil
}

func formatQtyRat(r *big.Rat, at string) (string, error) {
	if r.Num().BitLen() > maxQuantityRatBits || r.Denom().BitLen() > maxQuantityRatBits {
		return "", fail("budget", at, "quantity rational budget exceeded")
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
		if a > maxQuantityDigits {
			break
		}
	}
	for a <= maxQuantityDigits && new(big.Int).Mod(den, five).Sign() == 0 {
		den.Quo(den, five)
		b++
		if b > maxQuantityDigits {
			break
		}
	}
	places := max(a, b)
	if den.Cmp(one) == 0 && places <= maxQuantityDigits {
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

func decodeQuantity(x any, at string) (quantityVal, error) {
	fields, ok := x.(map[string]any)
	if !ok {
		return quantityVal{}, fail("quantity", at, "amount and unit required")
	}
	unit, ok := fields["unit"].(string)
	unit = strings.TrimSpace(unit)
	if !ok || !qtyUnitPattern.MatchString(unit) || strings.Contains(unit, "//") {
		return quantityVal{}, fail("quantity", at, "valid quantity unit required")
	}
	amt, err := parseQtyRat(fields["amount"], at)
	if err != nil {
		return quantityVal{}, err
	}
	dim, _ := fields["dimension"].(string)
	dim = strings.TrimSpace(dim)
	baseUnit, _ := fields["baseUnit"].(string)
	baseUnit = strings.TrimSpace(baseUnit)
	fNum, hasNum := fields["factorNum"].(string)
	fDen, hasDen := fields["factorDen"].(string)

	var factor *big.Rat
	if hasNum || hasDen {
		if !hasNum || !hasDen {
			return quantityVal{}, fail("quantity", at, "sealed quantity requires both factorNum and factorDen")
		}
		factor, err = parseQtyFactor(fNum, fDen, at)
		if err != nil {
			return quantityVal{}, err
		}
		if dim == "" || !qtyDimPattern.MatchString(dim) {
			return quantityVal{}, fail("dimension", at, "sealed quantity requires a valid dimension")
		}
		if baseUnit == "" {
			baseUnit = unit
		}
		if !qtyUnitPattern.MatchString(baseUnit) {
			return quantityVal{}, fail("quantity", at, "sealed quantity requires a valid baseUnit")
		}
		if rawBase, hasBase := fields["baseAmount"]; hasBase && rawBase != nil && rawBase != "" {
			parsedBase, err := parseQtyRat(rawBase, at)
			if err != nil {
				return quantityVal{}, err
			}
			expected := new(big.Rat).Mul(amt, factor)
			if expected.Cmp(parsedBase) != 0 {
				return quantityVal{}, fail("quantity", at, "sealed quantity baseAmount does not match factor")
			}
		}
	} else if std, ok := stdUnits[unit]; ok {
		if dim != "" && dim != std.Dimension {
			return quantityVal{}, fail("dimension", at, "quantity unit dimension differs from declared dimension")
		}
		dim = std.Dimension
		baseUnit = std.BaseUnit
		factor, err = parseQtyFactor(std.FactorNum, std.FactorDen, at)
		if err != nil {
			return quantityVal{}, err
		}
	} else if dim != "" && qtyDimPattern.MatchString(dim) {
		if baseUnit == "" {
			baseUnit = unit
		}
		factor = big.NewRat(1, 1)
	} else {
		return quantityVal{}, fail("unit", at, "quantity unit requires a sealed factor or standard physical unit")
	}

	base := new(big.Rat).Mul(amt, factor)
	if base.Num().BitLen() > maxQuantityRatBits || base.Denom().BitLen() > maxQuantityRatBits {
		return quantityVal{}, fail("budget", at, "quantity base rational budget exceeded")
	}
	return quantityVal{
		amount:    amt,
		unit:      unit,
		dimension: dim,
		baseUnit:  baseUnit,
		factor:    factor,
	}, nil
}

func encodeQuantityValue(q quantityVal, at string) (Value, error) {
	if q.amount.Num().BitLen() > maxQuantityRatBits || q.amount.Denom().BitLen() > maxQuantityRatBits {
		return Value{}, fail("budget", at, "quantity rational budget exceeded")
	}
	base := q.base()
	if base.Num().BitLen() > maxQuantityRatBits || base.Denom().BitLen() > maxQuantityRatBits {
		return Value{}, fail("budget", at, "quantity base rational budget exceeded")
	}
	amtText, err := formatQtyRat(q.amount, at)
	if err != nil {
		return Value{}, err
	}
	baseText, err := formatQtyRat(base, at)
	if err != nil {
		return Value{}, err
	}
	return Present("quantity", map[string]string{
		"amount":     amtText,
		"unit":       q.unit,
		"dimension":  q.dimension,
		"baseAmount": baseText,
		"baseUnit":   q.baseUnit,
		"factorNum":  q.factor.Num().String(),
		"factorDen":  q.factor.Denom().String(),
	}), nil
}

func checkSameQuantityDim(a, b quantityVal, at string) error {
	if a.dimension == "" || b.dimension == "" || a.dimension != b.dimension || a.baseUnit != b.baseUnit {
		return fail("dimension", at, fmt.Sprintf("quantity dimensions differ (%s vs %s)", a.dimension, b.dimension))
	}
	return nil
}

func dimensionlessScalar(kind string) bool {
	return kind == "integer" || kind == "decimal" || kind == "number"
}

func mergeDeclaredDimensions(types []Type, at string) (string, error) {
	dim := ""
	for _, t := range types {
		if t.Dimension == "" {
			continue
		}
		if dim != "" && dim != t.Dimension {
			return "", fail("dimension", at, fmt.Sprintf("declared dimensions differ (%s vs %s)", dim, t.Dimension))
		}
		dim = t.Dimension
	}
	return dim, nil
}

func checkQuantityMath(e Expr, args []Type, lo, hi int, at string) (Type, error) {
	if len(args) < lo || len(args) > hi {
		return Type{}, fail("type", at, "operator arity or explicit operand/result types differ")
	}
	switch e.Op {
	case "negate", "abs":
		if args[0].Kind != "quantity" || e.Kind != "quantity" {
			return Type{}, fail("type", at, "quantity unary operator requires quantity operand and result")
		}
		return Type{Kind: "quantity", Dimension: args[0].Dimension}, nil
	case "round":
		if args[0].Kind != "quantity" || e.Kind != "quantity" || (len(args) == 2 && args[1].Kind != "integer") {
			return Type{}, fail("type", at, "quantity round requires quantity operand, optional integer precision and quantity result")
		}
		return Type{Kind: "quantity", Dimension: args[0].Dimension}, nil
	case "+", "-", "min", "max":
		if e.Kind != "quantity" {
			return Type{}, fail("dimension", at, "quantity additive or extremal result must be quantity")
		}
		for _, a := range args {
			if a.Kind != "quantity" {
				return Type{}, fail("dimension", at, "cannot combine quantity with bare number or money")
			}
		}
		dim, err := mergeDeclaredDimensions(args, at)
		if err != nil {
			return Type{}, err
		}
		return Type{Kind: "quantity", Dimension: dim}, nil
	case "*":
		if e.Kind != "quantity" || (args[0].Kind == "quantity") == (args[1].Kind == "quantity") {
			return Type{}, fail("dimension", at, "quantity multiplication requires one quantity and one dimensionless scalar")
		}
		qArg, sArg := args[0], args[1]
		if args[1].Kind == "quantity" {
			qArg, sArg = args[1], args[0]
		}
		if !dimensionlessScalar(sArg.Kind) {
			return Type{}, fail("dimension", at, "quantity multiplication requires a dimensionless scalar")
		}
		return Type{Kind: "quantity", Dimension: qArg.Dimension}, nil
	case "/":
		if args[0].Kind != "quantity" {
			return Type{}, fail("dimension", at, "scalar cannot be divided by a quantity")
		}
		if dimensionlessScalar(args[1].Kind) {
			if e.Kind != "quantity" {
				return Type{}, fail("type", at, "quantity divided by scalar must return quantity")
			}
			return Type{Kind: "quantity", Dimension: args[0].Dimension}, nil
		}
		if args[1].Kind == "quantity" {
			if _, err := mergeDeclaredDimensions(args, at); err != nil {
				return Type{}, err
			}
			if !same(e.Kind, "decimal") {
				return Type{}, fail("type", at, "ratio of two same-dimension quantities must return decimal")
			}
			return Type{Kind: e.Kind}, nil
		}
		return Type{}, fail("dimension", at, "invalid quantity division operand")
	}
	return Type{}, fail("operator", at, "unsupported quantity operator")
}

func asQuantityVal(v any) (quantityVal, bool) {
	switch x := v.(type) {
	case quantityVal:
		return x, true
	}
	return quantityVal{}, false
}

func asRatVal(v any) (*big.Rat, bool) {
	switch x := v.(type) {
	case *big.Rat:
		return x, true
	}
	return nil, false
}

func evalQuantityOp(op, kind string, values []any, customUnits map[string]UnitDef, at string) (Value, error) {
	switch op {
	case "convert-unit":
		q, ok := asQuantityVal(values[0])
		targetCode, ok2 := values[1].(string)
		if !ok || !ok2 {
			return Value{}, fail("type", at, "convert-unit requires a quantity and target unit code")
		}
		def, found := resolveUnitDef(targetCode, customUnits)
		if !found {
			return Value{}, fail("unit", at, fmt.Sprintf("target unit %q is undeclared", targetCode))
		}
		if q.dimension != def.Dimension || q.baseUnit != def.BaseUnit {
			return Value{}, fail("dimension", at, fmt.Sprintf("cannot convert quantity across dimensions (%s -> %s)", q.dimension, def.Dimension))
		}
		targetFactor, err := parseQtyFactor(def.FactorNum, def.FactorDen, at)
		if err != nil {
			return Value{}, err
		}
		base := q.base()
		nextAmt := new(big.Rat).Quo(base, targetFactor)
		return encodeQuantityValue(quantityVal{
			amount:    nextAmt,
			unit:      strings.TrimSpace(targetCode),
			dimension: q.dimension,
			baseUnit:  q.baseUnit,
			factor:    targetFactor,
		}, at)
	case "negate", "abs", "round":
		q, ok := asQuantityVal(values[0])
		if !ok {
			return Value{}, fail("type", at, "quantity operand required")
		}
		next := new(big.Rat).Set(q.amount)
		switch op {
		case "negate":
			next.Neg(next)
		case "abs":
			next.Abs(next)
		case "round":
			digits := 0
			if len(values) > 1 {
				var err error
				digits, err = integerArg(values[1], at)
				if err != nil {
					return Value{}, err
				}
				if digits < -18 || digits > 18 {
					return Value{}, fail("budget", at, "round precision exceeds 18 digits")
				}
			}
			next = round(next, digits)
		}
		q.amount = next
		return encodeQuantityValue(q, at)
	case "*":
		var q quantityVal
		var scalar *big.Rat
		switch left := values[0].(type) {
		case quantityVal:
			s, ok := asRatVal(values[1])
			if !ok {
				return Value{}, fail("dimension", at, "quantity multiplication requires a dimensionless scalar")
			}
			q, scalar = left, s
		case *big.Rat:
			right, ok := asQuantityVal(values[1])
			if !ok {
				return Value{}, fail("type", at, "quantity multiplication mismatch")
			}
			q, scalar = right, left
		default:
			return Value{}, fail("type", at, "quantity multiplication mismatch")
		}
		q.amount = new(big.Rat).Mul(q.amount, scalar)
		return encodeQuantityValue(q, at)
	case "/":
		left, ok := asQuantityVal(values[0])
		if !ok {
			return Value{}, fail("dimension", at, "scalar cannot be divided by a quantity")
		}
		switch right := values[1].(type) {
		case *big.Rat:
			if right.Sign() == 0 {
				return Value{}, fail("division-zero", at, "division by zero is refused")
			}
			left.amount = new(big.Rat).Quo(left.amount, right)
			return encodeQuantityValue(left, at)
		case quantityVal:
			if err := checkSameQuantityDim(left, right, at); err != nil {
				return Value{}, err
			}
			rBase := right.base()
			if rBase.Sign() == 0 {
				return Value{}, fail("division-zero", at, "division by zero is refused")
			}
			ratio := new(big.Rat).Quo(left.base(), rBase)
			return numericValue(canonicalKind(kind), ratio, "", at)
		default:
			return Value{}, fail("type", at, "quantity division mismatch")
		}
	case "+", "-", "min", "max":
		acc, ok := asQuantityVal(values[0])
		if !ok {
			return Value{}, fail("type", at, "quantity operand required")
		}
		baseAcc := acc.base()
		for _, item := range values[1:] {
			next, ok := asQuantityVal(item)
			if !ok {
				return Value{}, fail("dimension", at, "cannot combine quantity with bare number or money")
			}
			if err := checkSameQuantityDim(acc, next, at); err != nil {
				return Value{}, err
			}
			nextBase := next.base()
			switch op {
			case "+":
				baseAcc.Add(baseAcc, nextBase)
			case "-":
				baseAcc.Sub(baseAcc, nextBase)
			case "min":
				if baseAcc.Cmp(nextBase) > 0 {
					baseAcc.Set(nextBase)
				}
			case "max":
				if baseAcc.Cmp(nextBase) < 0 {
					baseAcc.Set(nextBase)
				}
			}
			if baseAcc.Num().BitLen() > maxQuantityRatBits || baseAcc.Denom().BitLen() > maxQuantityRatBits {
				return Value{}, fail("budget", at, "quantity rational budget exceeded")
			}
		}
		acc.amount = new(big.Rat).Quo(baseAcc, acc.factor)
		return encodeQuantityValue(acc, at)
	}
	return Value{}, fail("operator", at, "unsupported quantity operator")
}
