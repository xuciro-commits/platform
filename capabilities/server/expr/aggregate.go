package expr

import (
	"math"
	"math/big"
	"slices"
)

type NumericAggregate struct {
	op, kind, currency string
	count              int64
	total              *big.Rat
	floatTotal         float64
	mixed              bool
	mixedDimension     bool
	qtyAnchor          *quantityVal
}

func NewNumericAggregate(op, kind, currency string) (*NumericAggregate, error) {
	if !slices.Contains([]string{"count", "sum", "avg", "min", "max"}, op) || !numeric(kind) || op == "count" && kind != "integer" {
		return nil, fail("type", "aggregate", "supported numeric aggregate required")
	}
	return &NumericAggregate{op: op, kind: kind, currency: currency}, nil
}

func (a *NumericAggregate) Add(value Value) error {
	if a.op == "count" {
		a.count++
		return nil
	}
	x, err := validateValue(value, "aggregate")
	if err != nil {
		return err
	}
	if x == nil {
		return fail("missing", "aggregate", "aggregate operand is missing")
	}
	if !numeric(value.Kind) {
		return fail("type", "aggregate", "numeric aggregate operand required")
	}
	if a.kind == "float" || value.Kind == "float" {
		if a.kind != "float" || value.Kind != "float" {
			return fail("type", "aggregate", "float aggregate requires float operands")
		}
		f := float64(x.(approxFloat))
		if a.count == 0 {
			a.floatTotal = f
		} else {
			switch a.op {
			case "sum", "avg":
				a.floatTotal += f
			case "min":
				if f < a.floatTotal {
					a.floatTotal = f
				}
			case "max":
				if f > a.floatTotal {
					a.floatTotal = f
				}
			}
		}
		if math.IsNaN(a.floatTotal) || math.IsInf(a.floatTotal, 0) {
			return fail("number", "aggregate", "finite IEEE-754 float required")
		}
		a.count++
		return nil
	}
	if a.kind == "quantity" || value.Kind == "quantity" {
		if a.kind != "quantity" || value.Kind != "quantity" {
			return fail("dimension", "aggregate", "quantity aggregate requires quantity operands")
		}
		q := x.(quantityVal)
		base := q.base()
		if a.total == nil {
			anchor := q
			a.qtyAnchor = &anchor
			a.total = base
			if a.currency != "" && a.currency != q.dimension {
				a.mixed = true
				a.mixedDimension = true
			}
		} else {
			if a.qtyAnchor.dimension != q.dimension || a.qtyAnchor.baseUnit != q.baseUnit {
				a.mixed = true
				a.mixedDimension = true
			} else {
				switch a.op {
				case "sum", "avg":
					a.total.Add(a.total, base)
				case "min":
					if a.total.Cmp(base) > 0 {
						a.total.Set(base)
					}
				case "max":
					if a.total.Cmp(base) < 0 {
						a.total.Set(base)
					}
				}
			}
		}
		if a.total.Num().BitLen() > 256 || a.total.Denom().BitLen() > 256 {
			return fail("budget", "aggregate", "aggregate numeric budget exceeded")
		}
		a.count++
		return nil
	}
	n, currency := numericParts(x)
	if a.total == nil {
		a.total = new(big.Rat).Set(n)
		a.mixed = a.currency != "" && a.currency != currency
		a.currency = currency
	} else {
		a.mixed = a.mixed || a.currency != currency
		switch a.op {
		case "sum", "avg":
			a.total.Add(a.total, n)
		case "min":
			if a.total.Cmp(n) > 0 {
				a.total.Set(n)
			}
		case "max":
			if a.total.Cmp(n) < 0 {
				a.total.Set(n)
			}
		}
	}
	if a.total.Num().BitLen() > 256 || a.total.Denom().BitLen() > 256 {
		return fail("budget", "aggregate", "aggregate numeric budget exceeded")
	}
	a.count++
	return nil
}

func (a *NumericAggregate) Result() (Value, error) {
	if a.op == "count" {
		return Present("integer", big.NewInt(a.count).String()), nil
	}
	if a.mixed {
		return Null(a.kind), nil
	}
	if a.kind == "float" {
		if a.count == 0 {
			if a.op != "sum" {
				return Value{}, fail("empty", "aggregate", "numeric aggregate has no operands")
			}
			return floatResultValue(0, "aggregate")
		}
		val := a.floatTotal
		if a.op == "avg" {
			val /= float64(a.count)
		}
		return floatResultValue(val, "aggregate")
	}
	if a.count == 0 {
		if a.op != "sum" {
			return Value{}, fail("empty", "aggregate", "numeric aggregate has no operands")
		}
		if (a.kind == "money" || a.kind == "quantity") && a.currency == "" {
			return Null(a.kind), nil
		}
		if a.kind == "quantity" {
			if std, ok := stdUnits[a.currency]; ok {
				f, _ := parseQtyFactor(std.FactorNum, std.FactorDen, "aggregate")
				return encodeQuantityValue(quantityVal{amount: new(big.Rat), unit: a.currency, dimension: std.Dimension, baseUnit: std.BaseUnit, factor: f}, "aggregate")
			}
			return Null(a.kind), nil
		}
		return numericValue(a.kind, new(big.Rat), a.currency, "aggregate")
	}
	value := new(big.Rat).Set(a.total)
	if a.op == "avg" {
		value.Quo(value, new(big.Rat).SetInt64(a.count))
	}
	if a.kind == "quantity" {
		out := *a.qtyAnchor
		out.amount = new(big.Rat).Quo(value, out.factor)
		return encodeQuantityValue(out, "aggregate")
	}
	return numericValue(a.kind, value, a.currency, "aggregate")
}
