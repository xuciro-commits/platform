package expr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (p *Program) EvalFrozenFormula(c Context) (Result, error) {
	var check func(Expr) error
	check = func(e Expr) error {
		if e.Lit != nil || e.Ref != "" {
			if !numeric(e.Kind) || e.Kind == "money" || e.Kind == "quantity" {
				return fail("type", "$", "frozen formula needs numeric leaves")
			}
			return nil
		}
		if !slices.Contains([]string{"+", "-", "*", "/", "negate", "round"}, e.Op) {
			return fail("operator", "$", "frozen compatibility is limited to old arithmetic")
		}
		for _, a := range e.Args {
			if err := check(a); err != nil {
				return err
			}
		}
		return nil
	}
	if err := check(p.expr); err != nil {
		return Result{}, err
	}
	copy := *p
	copy.frozenFormula = true
	return copy.Eval(c)
}

var trueData, falseData = json.RawMessage("true"), json.RawMessage("false")

func (p *Program) arg(e Expr, at string, i int) string {
	if p.row {
		return at
	}
	if path := e.Args[i].location; path != "" {
		return path
	}
	return fmt.Sprintf("%s.args[%d]", at, i)
}
func (p *Program) Eval(c Context) (Result, error) {
	if !c.fitsBudget() {
		raw, err := json.Marshal(c)
		if err != nil || len(raw) > MaxContextBytes {
			return Result{}, fail("budget", "$", fmt.Sprintf("captured rule context is %d bytes; limit is %d", len(raw), MaxContextBytes))
		}
	}
	reasons := []Issue{}
	v, err := p.eval(p.expr, c, "$", &reasons)
	if err == nil && p.frozenFormula {
		n := 0.0
		if v.frozenNumber != nil {
			n = *v.frozenNumber
		}
		if math.IsNaN(n) || math.IsInf(n, 0) {
			n = 0
		}
		text := strconv.FormatFloat(n, 'f', -1, 64)
		if p.expr.Kind == "integer" {
			text = strconv.FormatInt(int64(n), 10)
		}
		v = Present(p.expr.Kind, text)
	}
	return Result{Value: v, Reasons: reasons}, err
}
func (p *Program) eval(e Expr, c Context, at string, reasons *[]Issue) (Value, error) {
	if e.Window != nil {
		return p.window(e, c, at)
	}
	if e.Lit != nil {
		if p.frozenFormula {
			return frozenNumeric(PresentRaw(e.Kind, e.Lit.Value), at)
		}
		return Value{Kind: e.Kind, Status: "value", Data: e.Lit.Value, native: e.Lit.native}, nil
	}
	if e.Ref != "" {
		v, ok := c.ref(e.Ref)
		if !ok {
			if p.frozenFormula {
				n := 0.0
				return Value{Kind: e.Kind, Status: "value", frozenNumber: &n}, nil
			}
			return Missing(e.Kind), nil
		}
		if !same(v.Kind, e.Kind) {
			return Value{}, fail("type", at, "reference runtime type differs")
		}
		if p.frozenFormula {
			return frozenNumeric(v, at)
		}
		if _, err := validateValue(v, at); err != nil {
			return Value{}, err
		}
		return v, nil
	}
	if e.Agg != nil {
		return p.aggregate(e, c, at, reasons)
	}
	if e.Op == "$me" {
		if c.Me == "" {
			return Value{}, fail("identity", at, "captured member required")
		}
		return Present("reference", c.Me), nil
	}
	if e.Op == "$now" {
		if c.Now.IsZero() {
			return Value{}, fail("clock", at, "captured input time required")
		}
		return temporalValue("datetime", c.Now.UTC()), nil
	}
	if e.Op == "$today" {
		v := Present("date", c.Today)
		_, err := validateValue(v, at)
		return v, err
	}
	if e.Op == "path" {
		key := e.Args[0].Ref + "." + strings.Join(e.Path, ".")
		if v, ok := c.field(key); ok {
			if !same(v.Kind, e.Kind) {
				return Value{}, fail("type", at, "path runtime type differs")
			}
			_, err := validateValue(v, at)
			return v, err
		}
		return Missing(e.Kind), nil
	}
	if e.Op == "if" {
		condition, err := p.eval(e.Args[0], c, p.arg(e, at, 0), reasons)
		if err != nil {
			return Value{}, err
		}
		value, err := validateValue(condition, p.arg(e, at, 0))
		if err != nil {
			return Value{}, err
		}
		if value == nil {
			return Value{}, fail("missing", p.arg(e, at, 0), "conditional test is missing or null")
		}
		branch := 2
		if value.(bool) {
			branch = 1
		}
		return p.eval(e.Args[branch], c, p.arg(e, at, branch), reasons)
	}
	if e.Op == "coalesce" {
		for i, arg := range e.Args {
			v, err := p.eval(arg, c, p.arg(e, at, i), reasons)
			if err != nil {
				return Value{}, err
			}
			x, err := validateValue(v, at)
			if err != nil {
				return Value{}, err
			}
			if v.Status != "missing" && x != nil {
				v.Kind = e.Kind
				return v, nil
			}
		}
		return Value{Kind: e.Kind, Status: "null"}, nil
	}
	var localValues [2]any
	var localStates [2]Value
	values, states := localValues[:0], localStates[:0]
	if len(e.Args) > len(localValues) {
		values = make([]any, 0, len(e.Args))
		states = make([]Value, 0, len(e.Args))
	}
	for i, arg := range e.Args {
		v, err := p.eval(arg, c, p.arg(e, at, i), reasons)
		if err != nil {
			return Value{}, err
		}
		states = append(states, v)
		x, err := validateValue(v, at)
		if err != nil {
			return Value{}, err
		}
		if v.Status == "missing" || x == nil {
			if e.Args[i].Kind == "json" && v.Status == "value" && slices.Contains([]string{"=", "!=", "<", "<=", ">", ">=", "contains"}, e.Op) {
				values = append(values, nil)
				continue
			}
			switch e.Op {
			case "=", "!=", "<", "<=", ">", ">=", "before", "after", "within-period", "in", "range":
				*reasons = append(*reasons, Issue{"missing", at, "comparison operand is missing or null"})
				return Present("boolean", false), nil
			case "empty", "not-empty", "is-null", "is-not-null":
				if v.Status == "missing" {
					return Value{}, fail("missing", at, "emptiness operand is missing")
				}
			default:
				return Value{}, fail("missing", p.arg(e, at, i), "required operand is missing or null")
			}
		}
		values = append(values, x)
		if e.Op == "and" && x == false {
			return Present("boolean", false), nil
		}
		if e.Op == "or" && x == true {
			return Present("boolean", true), nil
		}
	}
	out := func(v any) (Value, error) {
		if b, ok := v.(bool); ok && e.Kind == "boolean" {
			if b {
				return Value{Kind: "boolean", Status: "value", Data: trueData, native: true}, nil
			}
			return Value{Kind: "boolean", Status: "value", Data: falseData, native: false}, nil
		}
		r := Present(e.Kind, v)
		_, err := validateValue(r, at)
		return r, err
	}
	if len(e.Args) > 0 && e.Args[0].Kind == "json" && slices.Contains([]string{"=", "!=", "<", "<=", ">", ">=", "contains"}, e.Op) {
		left, right := values[0], values[1]
		if e.Op == "=" || e.Op == "!=" {
			equal := jsonEqual(left, right)
			return out(equal == (e.Op == "="))
		}
		if e.Op == "contains" {
			switch x := left.(type) {
			case string:
				y, ok := right.(string)
				if !ok {
					return Value{}, fail("predicate", at, "contains needs two strings or an array")
				}
				return out(strings.Contains(x, y))
			case []any:
				for _, item := range x {
					if jsonEqual(item, right) {
						return out(true)
					}
				}
				return out(false)
			}
			return Value{}, fail("predicate", at, "contains needs a string or array")
		}
		comparison := 0
		switch x := left.(type) {
		case json.Number:
			switch y := right.(type) {
			case json.Number:
				a, aok := new(big.Rat).SetString(string(x))
				b, bok := new(big.Rat).SetString(string(y))
				if !aok || !bok {
					return Value{}, fail("predicate", at, "invalid decimal comparison")
				}
				comparison = a.Cmp(b)
			default:
				return Value{}, fail("predicate", at, "numeric comparison needs two numbers")
			}
		case string:
			y, ok := right.(string)
			if !ok {
				return Value{}, fail("predicate", at, "text comparison needs two strings")
			}
			comparison = strings.Compare(x, y)
		default:
			return Value{}, fail("predicate", at, "ordered comparison needs numbers or strings")
		}
		switch e.Op {
		case ">":
			return out(comparison > 0)
		case ">=":
			return out(comparison >= 0)
		case "<":
			return out(comparison < 0)
		default:
			return out(comparison <= 0)
		}
	}
	switch e.Op {
	case "and":
		return out(true)
	case "or":
		return out(false)
	case "not":
		return out(!values[0].(bool))
	case "matches":
		return out(p.patterns[values[1].(string)].MatchString(values[0].(string)))
	case "empty", "not-empty", "is-null", "is-not-null":
		empty := values[0] == nil
		switch x := values[0].(type) {
		case string:
			empty = x == ""
		case []any:
			empty = len(x) == 0
		}
		if e.Op == "is-null" {
			empty = values[0] == nil
		}
		if e.Op == "is-not-null" {
			return out(values[0] != nil)
		}
		if e.Op == "not-empty" {
			empty = !empty
		}
		return out(empty)
	case "=", "!=", "<", "<=", ">", ">=", "before", "after":
		left, right := values[0], values[1]
		switch l := left.(type) {
		case money:
			switch r := right.(type) {
			case *big.Rat:
				right = money{r, l.currency}
			}
		case *big.Rat:
			switch r := right.(type) {
			case money:
				left = money{l, r.currency}
			}
		}
		cmp, err := compare(left, right, at)
		if err != nil {
			return Value{}, err
		}
		yes := false
		switch e.Op {
		case "=":
			yes = cmp == 0
		case "!=":
			yes = cmp != 0
		case "<", "before":
			yes = cmp < 0
		case "<=":
			yes = cmp <= 0
		case ">", "after":
			yes = cmp > 0
		case ">=":
			yes = cmp >= 0
		}
		return out(yes)
	case "convert-unit":
		return evalQuantityOp(e.Op, e.Kind, values, c.Units, at)
	case "+", "-", "*", "/", "negate", "abs", "round", "min", "max":
		if p.frozenFormula {
			n := values[0].(float64)
			switch e.Op {
			case "negate":
				n = -n
			case "round":
				n = math.Round(n)
			case "+":
				n += values[1].(float64)
			case "-":
				n -= values[1].(float64)
			case "*":
				n *= values[1].(float64)
			case "/":
				if values[1].(float64) == 0 {
					n = 0
				} else {
					n /= values[1].(float64)
				}
			}
			return Value{Kind: e.Kind, Status: "value", frozenNumber: &n}, nil
		}
		hasQty := e.Kind == "quantity"
		if !hasQty {
			for _, x := range values {
				switch x.(type) {
				case quantityVal:
					hasQty = true
				}
			}
		}
		if hasQty {
			return evalQuantityOp(e.Op, e.Kind, values, c.Units, at)
		}
		if e.Kind == "float" {
			asFloat := func(x any) float64 {
				switch v := x.(type) {
				case approxFloat:
					return float64(v)
				case *big.Rat:
					f, _ := v.Float64()
					return f
				default:
					panic("float expression value has an unexpected type")
				}
			}
			f := asFloat(values[0])
			switch e.Op {
			case "negate":
				f = -f
			case "abs":
				f = math.Abs(f)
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
				p := math.Pow10(digits)
				f = math.Round(f*p) / p
			default:
				for _, x := range values[1:] {
					next := asFloat(x)
					switch e.Op {
					case "+":
						f += next
					case "-":
						f -= next
					case "*":
						f *= next
					case "/":
						if next == 0 {
							return Value{}, fail("division-zero", at, "division by zero is refused")
						}
						f /= next
					case "min":
						if next < f {
							f = next
						}
					case "max":
						if next > f {
							f = next
						}
					}
				}
			}
			return floatResultValue(f, at)
		}
		n, currency := numericParts(values[0])
		if e.Kind == "money" && currency == "" {
			for _, x := range values {
				switch m := x.(type) {
				case money:
					currency = m.currency
				}
				if currency != "" {
					break
				}
			}
		}
		n = new(big.Rat).Set(n)
		if e.Op == "negate" {
			n.Neg(n)
		}
		if e.Op == "abs" {
			n.Abs(n)
		}
		if e.Op == "round" {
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
			n = round(n, digits)
		} else {
			for _, x := range values[1:] {
				next, other := numericParts(x)
				if currency != other && !(e.Kind == "money" && other == "") {
					return Value{}, fail("currency", at, "arithmetic currencies differ")
				}
				switch e.Op {
				case "+":
					n.Add(n, next)
				case "-":
					n.Sub(n, next)
				case "*":
					n.Mul(n, next)
				case "/":
					if next.Sign() == 0 {
						return Value{}, fail("division-zero", at, "division by zero is refused")
					}
					n.Quo(n, next)
				case "min":
					if n.Cmp(next) > 0 {
						n.Set(next)
					}
				case "max":
					if n.Cmp(next) < 0 {
						n.Set(next)
					}
				}
			}
		}
		return numericValue(e.Kind, n, currency, at)
	case "parse-decimal", "parse-number":
		s, err := ParseDecimalText(values[0].(string))
		if err != nil {
			return Value{}, fail("number", at, err.Error())
		}
		return out(s)
	case "concat":
		var b strings.Builder
		for _, x := range values {
			b.WriteString(x.(string))
			if b.Len() > MaxText {
				return Value{}, fail("budget", at, "text result budget exceeded")
			}
		}
		return out(b.String())
	case "lower":
		return out(strings.ToLower(values[0].(string)))
	case "upper":
		return out(strings.ToUpper(values[0].(string)))
	case "trim":
		return out(strings.TrimSpace(values[0].(string)))
	case "contains":
		return out(strings.Contains(values[0].(string), values[1].(string)))
	case "icontains":
		return out(strings.Contains(strings.ToLower(values[0].(string)), strings.ToLower(values[1].(string))))
	case "starts-with":
		return out(strings.HasPrefix(values[0].(string), values[1].(string)))
	case "ends-with":
		return out(strings.HasSuffix(values[0].(string), values[1].(string)))
	case "length":
		return out(utf8.RuneCountInString(values[0].(string)))
	case "replace":
		return out(strings.ReplaceAll(values[0].(string), values[1].(string), values[2].(string)))
	case "start-of-day":
		t := values[0].(time.Time).UTC()
		return temporalValue("datetime", time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)), nil
	case "start-of-hour":
		t := values[0].(time.Time).UTC()
		return temporalValue("datetime", time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, time.UTC)), nil
	case "add-days", "add-months", "add-hours":
		n, err := integerArg(values[1], at)
		if err != nil {
			return Value{}, err
		}
		t := values[0].(time.Time)
		if e.Op == "add-hours" {
			if n < -24*366*9999 || n > 24*366*9999 {
				return Value{}, fail("time", at, "result date is outside supported years")
			}
			t = t.AddDate(0, 0, n/24).Add(time.Duration(n%24) * time.Hour)
		} else if e.Op == "add-days" {
			t = t.AddDate(0, 0, n)
		} else {
			first := time.Date(t.Year(), t.Month()+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
			end := first.AddDate(0, 1, -1).Day()
			day := min(t.Day(), end)
			t = first.AddDate(0, 0, day-1)
		}
		if t.Year() < 1 || t.Year() > 9999 {
			return Value{}, fail("time", at, "result date is outside supported years")
		}
		return temporalValue(e.Kind, t), nil
	case "workdays":
		from, to := values[0].(time.Time), values[1].(time.Time)
		if to.Sub(from) > 3660*24*time.Hour {
			return Value{}, fail("budget", at, "workdays spans more than ten years")
		}
		workdays := c.Workdays
		if len(workdays) == 0 {
			workdays = []int{1, 2, 3, 4, 5}
		}
		n := 0
		for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
			weekday := int(day.Weekday())
			if weekday == 0 {
				weekday = 7
			}
			if slices.Contains(workdays, weekday) && !slices.Contains(c.Holidays, day.Format(time.DateOnly)) {
				n++
			}
		}
		return out(n)
	case "diff-days":
		return out((values[0].(time.Time).Unix() - values[1].(time.Time).Unix()) / 86400)
	case "diff-millis":
		end, start := values[0].(time.Time), values[1].(time.Time)
		// Sub saturates beyond about 292 years. Split seconds from the
		// fractional part and truncate only after taking the difference.
		seconds := end.Unix() - start.Unix()
		ns := int64(end.Nanosecond() - start.Nanosecond())
		if seconds > 0 && ns < 0 {
			seconds--
			ns += 1e9
		} else if seconds < 0 && ns > 0 {
			seconds++
			ns -= 1e9
		}
		return out(seconds*1000 + ns/1e6)
	case "diff-hours":
		return out((values[0].(time.Time).Unix() - values[1].(time.Time).Unix()) / 3600)
	case "date-part":
		t := values[0].(time.Time)
		var n int
		switch values[1].(string) {
		case "year":
			n = t.Year()
		case "month":
			n = int(t.Month())
		case "day":
			n = t.Day()
		case "weekday":
			n = int(t.Weekday())
		}
		return out(n)
	case "within-period", "range":
		a, err := compare(values[0], values[1], at)
		if err != nil {
			return Value{}, err
		}
		b, err := compare(values[0], values[2], at)
		if err != nil {
			return Value{}, err
		}
		return out(a >= 0 && b <= 0)
	case "prior-balance":
		v, ok := c.PriorBalances[values[0].(string)][values[1].(string)]
		if !ok {
			return Value{}, fail("missing", at, "prior balance is unavailable")
		}
		_, err := validateValue(v, at)
		return v, err
	case "overlaps":
		right := map[string]bool{}
		for _, item := range values[1].([]any) {
			text, ok := item.(string)
			if !ok {
				return Value{}, fail("type", at, "set items must be text")
			}
			right[text] = true
		}
		for _, item := range values[0].([]any) {
			text, ok := item.(string)
			if !ok {
				return Value{}, fail("type", at, "set items must be text")
			}
			if right[text] {
				return out(true)
			}
		}
		return out(false)
	case "in":
		if e.Args[1].Lit != nil && e.Args[1].Lit.index != nil {
			if key, ok := valueKey(values[0]); ok {
				_, found := e.Args[1].Lit.index[key]
				return out(found)
			}
		}
		for _, candidate := range values[1].([]any) {
			v := Present(states[0].Kind, candidate)
			x, err := validateValue(v, at)
			if err != nil {
				return Value{}, err
			}
			cmp, err := compare(values[0], x, at)
			if err != nil {
				return Value{}, err
			}
			if cmp == 0 {
				return out(true)
			}
		}
		return out(false)
	}
	return Value{}, fail("operator", at, "operator is not executable")
}

func jsonEqual(a, b any) bool {
	switch x := a.(type) {
	case nil:
		if b == nil {
			return true
		}
	case bool:
		if y, ok := b.(bool); ok {
			return x == y
		}
	case string:
		if y, ok := b.(string); ok && x == y {
			return true
		}
	case json.Number:
		switch y := b.(type) {
		case json.Number:
			an, ao := new(big.Rat).SetString(string(x))
			bn, bo := new(big.Rat).SetString(string(y))
			return ao && bo && an.Cmp(bn) == 0
		default:
			return false
		}
	}
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
func (p *Program) aggregate(e Expr, c Context, at string, reasons *[]Issue) (Value, error) {
	decl := p.schema.Sets[e.Agg.Source]
	set, ok := c.Sets[e.Agg.Source]
	if !ok {
		return Value{}, fail("missing", at, "declared collection is unavailable")
	}
	if set.Status != "" && set.Status != "value" {
		return Value{}, fail(set.Status, at, "declared collection is "+set.Status)
	}
	if !set.Complete {
		return Value{}, fail("incomplete", at, "collection is incomplete")
	}
	if len(set.Items) > MaxSet {
		return Value{}, fail("budget", at, fmt.Sprintf("collection has %d items; limit is %d", len(set.Items), MaxSet))
	}
	if decl.Policy == "complete" && set.Withheld || set.Withheld && (e.Op == "all" || e.Op == "none") {
		return Value{}, fail("withheld", at, "quantifier or complete policy needs the full collection")
	}
	if decl.Policy == "visible" {
		*reasons = append(*reasons, Issue{"scope", at, "evaluated caller-visible collection"})
	}
	items := append([]Item(nil), set.Items...)
	slices.SortFunc(items, func(a, b Item) int { return strings.Compare(a.ID, b.ID) })
	for i, item := range items {
		if item.ID == "" || i > 0 && items[i-1].ID == item.ID {
			return Value{}, fail("identity", at, "collection keys must be distinct and stable")
		}
	}
	quantifier := e.Op == "all" || e.Op == "any" || e.Op == "none"
	var projected []json.RawMessage
	var fold *NumericAggregate
	if !quantifier && e.Op != "values" {
		currency := ""
		typ := decl.Element
		for _, part := range e.Agg.Field {
			typ = typ.Fields[part]
		}
		if e.In != nil && e.In.Ref != "" {
			typ = decl.Element.Fields[strings.TrimPrefix(e.In.Ref, "item.")]
		}
		currency = typ.Currency
		if e.In != nil && e.In.Lit != nil {
			if value, err := validateValue(PresentRaw(e.In.Kind, e.In.Lit.Value), at); err == nil {
				switch amount := value.(type) {
				case money:
					currency = amount.currency
				}
			}
		}
		var err error
		fold, err = NewNumericAggregate(e.Op, e.Kind, currency)
		if err != nil {
			return Value{}, err
		}
	}
	field := strings.Join(e.Agg.Field, ".")
	for i, item := range items {
		if e.Op == "count" {
			_ = fold.Add(Value{})
			continue
		}
		var value Value
		var err error
		if e.In != nil {
			child := c
			child.item = &itemScope{item.Fields, c.item}
			value, err = p.eval(*e.In, child, fmt.Sprintf("%s.items[%d]", at, i), reasons)
		} else {
			value = item.Fields[field]
			if value.Kind == "" {
				value = Missing(e.Kind)
			}
		}
		if err != nil {
			return Value{}, err
		}
		if e.Op == "values" {
			if value.Status != "value" || string(value.Data) == "null" {
				return Value{}, fail("missing", at, "collection projection needs a present value for every row")
			}
			if _, err := validateValue(value, at); err != nil {
				return Value{}, err
			}
			projected = append(projected, value.Data)
			continue
		}
		if !quantifier {
			if err := fold.Add(value); err != nil {
				return Value{}, err
			}
			continue
		}
		x, err := validateValue(value, at)
		if err != nil {
			return Value{}, err
		}
		if x == nil {
			return Value{}, fail("missing", at, "aggregate operand is missing")
		}
		switch e.Op {
		case "all":
			if !x.(bool) {
				return Present("boolean", false), nil
			}
		case "any":
			if x.(bool) {
				return Present("boolean", true), nil
			}
		case "none":
			if x.(bool) {
				return Present("boolean", false), nil
			}
		}
	}
	if quantifier {
		return Present("boolean", e.Op != "any"), nil
	}
	if e.Op == "values" {
		if projected == nil {
			projected = []json.RawMessage{}
		}
		return Present("set", projected), nil
	}
	return fold.Result()
}

func frozenNumeric(v Value, at string) (Value, error) {
	n := 0.0
	if v.Status != "missing" && v.Status != "null" {
		if v.Status != "value" {
			return Value{}, fail(v.Status, at, "value is "+v.Status)
		}
		raw, err := decode(v.Data)
		if err != nil {
			return Value{}, err
		}
		var text string
		switch x := raw.(type) {
		case nil:
		case string:
			text = x
		case json.Number:
			text = x.String()
		default:
			return Value{}, fail("type", at, "frozen formula needs a numeric operand")
		}
		if text != "" {
			n, err = strconv.ParseFloat(text, 64)
			if err != nil && !math.IsInf(n, 0) {
				return Value{}, err
			}
		}
	}
	return Value{Kind: v.Kind, Status: "value", frozenNumber: &n}, nil
}
