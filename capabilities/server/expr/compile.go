package expr

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	modeStandard = iota
	modeFrozen
	modeRecord
)

type programCacheKey struct {
	mode   int
	expr   string
	schema string
}

const maxProgramCache = 8192

var (
	programCache      sync.Map
	programCacheCount atomic.Int64
)

func Compile(e Expr, s Schema) (*Program, error) { return compile(e, s, modeStandard) }

func CompileFrozenFormula(e Expr, s Schema) (*Program, error) { return compile(e, s, modeFrozen) }
func compile(e Expr, s Schema, mode int) (*Program, error) {
	limit := MaxBytes
	switch mode {
	case modeFrozen:
		limit = 1 << 20
	case modeRecord:
		limit = MaxContextBytes
	}
	raw, rawErr := json.Marshal(e)
	schemaRaw, schemaErr := json.Marshal(s)
	cacheable := rawErr == nil && len(raw) <= limit && schemaErr == nil && len(schemaRaw) <= MaxBytes
	var cacheKey programCacheKey
	if cacheable {
		cacheKey = programCacheKey{mode: mode, expr: string(raw), schema: string(schemaRaw)}
		if hit, ok := programCache.Load(cacheKey); ok {
			return hit.(*Program), nil
		}
	}
	nodes := 0
	if _, err := check(e, s, "$", 0, &nodes, mode); err != nil {
		return nil, err
	}
	if rawErr != nil || len(raw) > limit {
		return nil, fail("budget", "$", "expression byte budget exceeded")
	}
	if schemaErr != nil || len(schemaRaw) > MaxBytes {
		return nil, fail("budget", "$", "schema budget exceeded or cyclic declaration")
	}
	var schema Schema
	json.Unmarshal(schemaRaw, &schema)
	program := &Program{expr: cloneExpr(e, "$"), schema: schema, patterns: map[string]*regexp.Regexp{}, row: mode == modeRecord}
	if mode != modeFrozen {
		cacheLiterals(&program.expr)
	}
	var patterns func(Expr)
	patterns = func(expr Expr) {
		if expr.Op == "matches" {
			var pattern string
			_ = json.Unmarshal(expr.Args[1].Lit.Value, &pattern)
			program.patterns[pattern], _ = regexp.Compile("\\A(?:" + pattern + ")\\z")
		}
		for _, child := range expr.Args {
			patterns(child)
		}
		if expr.In != nil {
			patterns(*expr.In)
		}
	}
	patterns(e)
	if cacheable {
		if programCacheCount.Add(1) > maxProgramCache {
			programCache.Clear()
			programCacheCount.Store(1)
		}
		programCache.Store(cacheKey, program)
	}
	return program, nil
}
func cloneExpr(e Expr, location string) Expr {
	e.location = location
	e.Args = append([]Expr(nil), e.Args...)
	for i := range e.Args {
		path := ""
		if location != "" {
			path = fmt.Sprintf("%s.args[%d]", location, i)
		}
		e.Args[i] = cloneExpr(e.Args[i], path)
	}
	e.Path = append([]string(nil), e.Path...)
	if e.Lit != nil {
		literal := *e.Lit
		literal.Value = append(json.RawMessage(nil), literal.Value...)
		e.Lit = &literal
	}
	if e.Agg != nil {
		aggregate := *e.Agg
		aggregate.Field = append([]string(nil), aggregate.Field...)
		e.Agg = &aggregate
	}
	if e.Window != nil {
		value := *e.Window
		e.Window = &value
	}
	if e.In != nil {
		child := cloneExpr(*e.In, "")
		e.In = &child
	}
	return e
}
func check(e Expr, s Schema, at string, depth int, nodes *int, mode int) (Type, error) {
	frozen := mode == modeFrozen
	*nodes++
	maxNodes, maxDepth := MaxNodes, MaxDepth
	if mode != modeStandard {
		maxNodes, maxDepth = 8192, 4096
	}
	if *nodes > maxNodes || depth > maxDepth {
		return Type{}, fail("budget", at, "expression tree budget exceeded")
	}
	if frozen && e.Lit == nil && e.Ref == "" && !strings.Contains(" + - * / negate round ", " "+e.Op+" ") {
		return Type{}, fail("operator", at, "frozen formula is limited to old arithmetic")
	}
	valid := map[string]bool{"text": true, "string": true, "integer": true, "number": true, "decimal": true, "float": true, "money": true, "quantity": true, "boolean": true, "date": true, "datetime": true, "choice": true, "reference": true, "set": true, "json": true}
	if !valid[e.Kind] {
		return Type{}, fail("type", at+".kind", "explicit supported result type required")
	}
	if e.Window != nil {
		return checkWindow(e, s, at)
	}
	if e.Lit != nil || e.Ref != "" {
		if e.Op != "" || len(e.Args) > 0 || e.Agg != nil || e.In != nil || len(e.Path) > 0 || (e.Lit != nil) == (e.Ref != "") {
			return Type{}, fail("shape", at, "a leaf is exactly one literal or declared reference")
		}
		if e.Lit != nil {
			var value any
			var err error
			if frozen && numeric(e.Kind) && e.Kind != "money" && e.Kind != "quantity" {
				_, err = frozenNumeric(PresentRaw(e.Kind, e.Lit.Value), at)
			} else {
				value, err = validateValue(PresentRaw(e.Kind, e.Lit.Value), at)
			}
			if err != nil {
				return Type{}, err
			}
			t := Type{Kind: e.Kind}
			if e.Kind == "set" {
				if !valid[e.Lit.Element] || e.Lit.Element == "set" {
					return Type{}, fail("type", at, "set literal needs an explicit scalar element type")
				}
				t.Element = &Type{Kind: e.Lit.Element}
				items, ok := value.([]any)
				if !ok {
					return Type{}, fail("set", at, "set literal must be an array")
				}
				for _, item := range items {
					if _, err := validateValue(Present(e.Lit.Element, item), at); err != nil {
						return Type{}, err
					}
				}
			}
			switch m := value.(type) {
			case money:
				t.Currency = m.currency
			case quantityVal:
				t.Dimension = m.dimension
			}
			return t, nil
		}
		t, ok := s.Refs[e.Ref]
		if !ok || !same(t.Kind, e.Kind) {
			return Type{}, fail("reference", at+".ref", "reference is undeclared or has a different type")
		}
		return t, nil
	}
	if e.Op == "path" {
		if len(e.Args) != 1 || e.Args[0].Ref == "" || len(e.Path) == 0 || len(e.Path) > 16 || e.In != nil || e.Agg != nil {
			return Type{}, fail("path", at, "path needs one declared source and 1-16 literal segments")
		}
		t, err := check(e.Args[0], s, at+".args[0]", depth+1, nodes, mode)
		if err != nil {
			return Type{}, err
		}
		for i, part := range e.Path {
			var ok bool
			t, ok = t.Fields[part]
			if !ok || part == "" || strings.Contains(part, ".") {
				return Type{}, fail("path", fmt.Sprintf("%s.path[%d]", at, i), "path segment is not declared")
			}
		}
		if !same(t.Kind, e.Kind) {
			return Type{}, fail("type", at, "path result type differs")
		}
		return t, nil
	}
	if e.Agg != nil {
		if len(e.Args) > 0 || len(e.Path) > 0 || e.In != nil && len(e.Agg.Field) > 0 {
			return Type{}, fail("shape", at, "aggregate cannot carry scalar arguments or a dynamic path")
		}
		decl, ok := s.Sets[e.Agg.Source]
		if !ok || decl.Policy != "visible" && decl.Policy != "complete" {
			return Type{}, fail("set", at+".agg.source", "a declared set and scope policy are required")
		}
		child := s
		child.Refs = map[string]Type{}
		for k, v := range s.Refs {
			child.Refs[k] = v
		}
		for k, v := range decl.Element.Fields {
			child.Refs["item."+k] = v
		}
		for _, part := range e.Agg.Field {
			if part == "" || strings.Contains(part, ".") {
				return Type{}, fail("path", at, "aggregate field must be a literal path")
			}
		}
		if len(e.Agg.Field) > 16 {
			return Type{}, fail("path", at, "aggregate path exceeds 16 segments")
		}
		value := decl.Element
		for _, part := range e.Agg.Field {
			var ok bool
			value, ok = value.Fields[part]
			if !ok {
				return Type{}, fail("path", at, "aggregate field is undeclared")
			}
		}
		if e.In != nil {
			var err error
			value, err = check(*e.In, child, at+".in", depth+1, nodes, mode)
			if err != nil {
				return Type{}, err
			}
		}
		switch e.Op {
		case "values":
			if e.Kind != "set" || value.Kind == "set" || e.In == nil && len(e.Agg.Field) == 0 {
				return Type{}, fail("type", at, "values needs one declared scalar field and returns a set")
			}
			return Type{Kind: "set", Element: &value}, nil
		case "any", "all", "none":
			if e.In == nil || value.Kind != "boolean" || e.Kind != "boolean" {
				return Type{}, fail("type", at, "quantifier needs a boolean predicate and result")
			}
		case "count":
			if e.In != nil || len(e.Agg.Field) > 0 || e.Kind != "integer" {
				return Type{}, fail("type", at, "count returns integer and needs only a set")
			}
		case "sum", "min", "max", "avg":
			if !numeric(value.Kind) || !numeric(e.Kind) || (value.Kind == "money") != (e.Kind == "money") || (value.Kind == "quantity") != (e.Kind == "quantity") || (value.Kind == "float") != (e.Kind == "float") || e.Op == "avg" && e.Kind == "integer" {
				return Type{}, fail("type", at, "aggregate needs a compatible numeric field or expression")
			}
		default:
			return Type{}, fail("operator", at+".op", "unknown aggregate operator")
		}
		if e.Op != "count" && e.Kind == "integer" && value.Kind != "integer" {
			return Type{}, fail("type", at, "aggregate cannot narrow a decimal to integer")
		}
		return Type{Kind: e.Kind, Currency: value.Currency, Dimension: value.Dimension}, nil
	}
	if e.In != nil || len(e.Path) > 0 {
		return Type{}, fail("shape", at, "scope and paths require their declared owner")
	}
	args := make([]Type, len(e.Args))
	for i, a := range e.Args {
		var err error
		args[i], err = check(a, s, fmt.Sprintf("%s.args[%d]", at, i), depth+1, nodes, mode)
		if err != nil {
			return Type{}, err
		}
	}
	arity := func(lo, hi int) bool { return len(args) >= lo && len(args) <= hi }
	all := func(k string) bool {
		for _, a := range args {
			if !same(a.Kind, k) {
				return false
			}
		}
		return true
	}
	currency := ""
	moneyUnknown := false
	hasQuantity := e.Kind == "quantity"
	for _, a := range args {
		if a.Kind == "quantity" {
			hasQuantity = true
		}
		if a.Kind == "money" {
			if a.Currency == "" {
				moneyUnknown = true
			} else if currency != "" && currency != a.Currency {
				return Type{}, fail("currency", at, "declared currencies differ")
			} else {
				currency = a.Currency
			}
		}
	}
	good := false
	switch e.Op {
	case "$me":
		good = arity(0, 0) && e.Kind == "reference"
	case "$now":
		good = arity(0, 0) && e.Kind == "datetime"
	case "$today":
		good = arity(0, 0) && e.Kind == "date"
	case "and", "or":
		good = arity(2, 32) && all("boolean") && e.Kind == "boolean"
	case "not":
		good = arity(1, 1) && all("boolean") && e.Kind == "boolean"
	case "if":
		good = arity(3, 3) && args[0].Kind == "boolean" && same(args[1].Kind, e.Kind) && same(args[2].Kind, e.Kind) && e.Kind != "set"
		if good {
			if args[1].Object != "" && args[2].Object != "" && args[1].Object != args[2].Object {
				return Type{}, fail("reference", at, "conditional reference objects differ")
			}
			dim, err := mergeDeclaredDimensions(args[1:], at)
			if err != nil {
				return Type{}, err
			}
			object := args[1].Object
			if object == "" {
				object = args[2].Object
			}
			return Type{Kind: e.Kind, Object: object, Currency: currency, Dimension: dim}, nil
		}
	case "coalesce":
		good = arity(2, 32) && all(e.Kind) && e.Kind != "set"
		object := ""
		for _, arg := range args {
			if arg.Object != "" {
				if object != "" && object != arg.Object {
					return Type{}, fail("reference", at, "declared reference objects differ")
				}
				object = arg.Object
			}
		}
		if good {
			dim, err := mergeDeclaredDimensions(args, at)
			if err != nil {
				return Type{}, err
			}
			return Type{Kind: e.Kind, Object: object, Currency: currency, Dimension: dim}, nil
		}
	case "empty", "not-empty", "is-null", "is-not-null":
		good = arity(1, 1) && e.Kind == "boolean"
	case "=", "!=", "<", "<=", ">", ">=":
		good = arity(2, 2) && e.Kind == "boolean"
		if good {
			if args[0].Kind == "quantity" || args[1].Kind == "quantity" {
				if args[0].Kind != "quantity" || args[1].Kind != "quantity" {
					return Type{}, fail("dimension", at, "cannot compare quantity with bare number or money")
				}
				if _, err := mergeDeclaredDimensions(args, at); err != nil {
					return Type{}, err
				}
				good = true
			} else if args[0].Kind == "float" || args[1].Kind == "float" {
				good = (args[0].Kind == "float" || args[0].Kind == "integer") && (args[1].Kind == "float" || args[1].Kind == "integer")
			} else {
				good = same(args[0].Kind, args[1].Kind) || numeric(args[0].Kind) && numeric(args[1].Kind) && (args[0].Kind != "money" && args[1].Kind != "money" || currency != "" && !moneyUnknown)
			}
		}
		if good && args[0].Kind == "reference" && args[1].Kind == "reference" && args[0].Object != "" && args[1].Object != "" && args[0].Object != args[1].Object {
			return Type{}, fail("reference", at, "declared reference objects differ")
		}
		if good && args[0].Kind == "money" && args[0].Currency != "" && args[1].Currency != "" && args[0].Currency != args[1].Currency {
			return Type{}, fail("currency", at, "declared comparison currencies differ")
		}
		if good && e.Op != "=" && e.Op != "!=" {
			good = numeric(args[0].Kind) || args[0].Kind == "date" || args[0].Kind == "datetime" || args[0].Kind == "text" || args[0].Kind == "json"
		}
	case "+", "-", "*", "/", "min", "max", "negate", "abs", "round":
		lo, hi := 2, 2
		if e.Op == "min" || e.Op == "max" {
			hi = 32
		}
		if e.Op == "negate" || e.Op == "abs" {
			lo, hi = 1, 1
		}
		if e.Op == "round" {
			lo, hi = 1, 2
		}
		if hasQuantity {
			return checkQuantityMath(e, args, lo, hi, at)
		}
		if e.Kind == "float" {
			good = arity(lo, hi)
			for i, a := range args {
				if e.Op == "round" && i == 1 {
					good = good && a.Kind == "integer"
					continue
				}
				good = good && (a.Kind == "float" || a.Kind == "integer")
			}
			break
		}
		good = arity(lo, hi) && numeric(e.Kind)
		scale := e.Kind == "money" && len(args) == 2 && (args[0].Kind == "money") != (args[1].Kind == "money") && (e.Op == "*" || e.Op == "/" && args[0].Kind == "money")
		for i, a := range args {
			if e.Op == "round" && i == 1 {
				good = good && a.Kind == "integer"
				continue
			}
			good = good && numeric(a.Kind) && a.Kind != "float" && (a.Kind == "money" && e.Kind == "money" || a.Kind != "money" && (e.Kind != "money" || scale || currency != "" && !moneyUnknown))
		}
		if good && e.Kind == "integer" && e.Op != "round" {
			good = all("integer")
		}
	case "convert-unit":
		if !frozen && arity(2, 2) && args[0].Kind == "quantity" && textual(args[1].Kind) && e.Kind == "quantity" {
			if e.Args[1].Lit != nil {
				var target string
				if json.Unmarshal(e.Args[1].Lit.Value, &target) != nil || !qtyUnitPattern.MatchString(strings.TrimSpace(target)) || strings.Contains(target, "//") {
					return Type{}, fail("unit", at, "convert-unit target needs a valid unit code")
				}
				if std, ok := stdUnits[strings.TrimSpace(target)]; ok && args[0].Dimension != "" && std.Dimension != args[0].Dimension {
					return Type{}, fail("dimension", at, fmt.Sprintf("cannot convert %s quantity to %s unit %q", args[0].Dimension, std.Dimension, target))
				}
			}
			return Type{Kind: "quantity", Dimension: args[0].Dimension}, nil
		}
	case "concat":
		good = arity(2, 32) && all("text") && same(e.Kind, "text")
	case "lower", "upper", "trim":
		good = arity(1, 1) && all("text") && same(e.Kind, "text")
	case "contains", "starts-with", "ends-with", "icontains":
		good = arity(2, 2) && (all("text") || e.Op == "contains" && all("json")) && e.Kind == "boolean"
	case "matches":
		good = arity(2, 2) && all("text") && e.Kind == "boolean" && e.Args[1].Lit != nil
		if good {
			var pattern string
			if json.Unmarshal(e.Args[1].Lit.Value, &pattern) != nil || len(pattern) > 256 {
				return Type{}, fail("pattern", at, "pattern needs a literal of at most 256 bytes")
			}
			if _, err := regexp.Compile("\\A(?:" + pattern + ")\\z"); err != nil {
				return Type{}, fail("pattern", at, "pattern is not a supported RE2 expression")
			}
		}
	case "length":
		good = arity(1, 1) && all("text") && e.Kind == "integer"
	case "replace":
		good = arity(3, 3) && all("text") && same(e.Kind, "text")
	case "parse-decimal", "parse-number":
		good = arity(1, 1) && all("text") && (e.Op == "parse-decimal" && e.Kind == "decimal" || e.Op == "parse-number" && e.Kind == "number")
	case "start-of-day":
		good = arity(1, 1) && (args[0].Kind == "date" || args[0].Kind == "datetime") && e.Kind == "datetime"
	case "start-of-hour":
		good = arity(1, 1) && args[0].Kind == "datetime" && e.Kind == "datetime"
	case "add-days", "add-months", "add-hours":
		good = arity(2, 2) && (args[0].Kind == "date" || args[0].Kind == "datetime") && args[1].Kind == "integer" && same(e.Kind, args[0].Kind)
		good = good && (e.Op != "add-hours" || args[0].Kind == "datetime")
	case "workdays":
		good = arity(2, 2) && args[0].Kind == "date" && args[1].Kind == "date" && e.Kind == "integer"
	case "diff-days", "diff-hours", "diff-millis":
		good = arity(2, 2) && same(args[0].Kind, args[1].Kind) && (args[0].Kind == "date" || args[0].Kind == "datetime") && e.Kind == "integer"
		good = good && (e.Op == "diff-days" || args[0].Kind == "datetime")
	case "before", "after":
		good = arity(2, 2) && same(args[0].Kind, args[1].Kind) && (args[0].Kind == "date" || args[0].Kind == "datetime") && e.Kind == "boolean"
	case "within-period":
		good = arity(3, 3) && same(args[0].Kind, args[1].Kind) && same(args[0].Kind, args[2].Kind) && (args[0].Kind == "date" || args[0].Kind == "datetime") && e.Kind == "boolean"
	case "date-part":
		good = arity(2, 2) && (args[0].Kind == "date" || args[0].Kind == "datetime") && args[1].Kind == "text" && e.Args[1].Lit != nil && e.Kind == "integer"
		if good {
			var part string
			_ = json.Unmarshal(e.Args[1].Lit.Value, &part)
			good = part == "year" || part == "month" || part == "day" || part == "weekday"
		}
	case "in":
		good = arity(2, 2) && args[1].Kind == "set" && args[1].Element != nil && same(args[0].Kind, args[1].Element.Kind) && e.Kind == "boolean"
	case "overlaps":
		good = arity(2, 2) && args[0].Kind == "set" && args[1].Kind == "set" && args[0].Element != nil && args[1].Element != nil && textual(args[0].Element.Kind) && textual(args[1].Element.Kind) && e.Kind == "boolean"
	case "range":
		good = arity(3, 3) && same(args[0].Kind, args[1].Kind) && same(args[0].Kind, args[2].Kind) && numeric(args[0].Kind) && e.Kind == "boolean"
		if good && args[0].Kind == "quantity" {
			if _, err := mergeDeclaredDimensions(args, at); err != nil {
				return Type{}, err
			}
		}
	case "prior-balance":
		if !frozen && arity(2, 2) && all("text") && e.Args[0].Lit != nil && e.Args[1].Lit != nil {
			var bal, meas string
			_ = json.Unmarshal(e.Args[0].Lit.Value, &bal)
			_ = json.Unmarshal(e.Args[1].Lit.Value, &meas)
			measures, ok := s.PriorBalances[bal]
			if !ok {
				return Type{}, fail("operator", at, "prior-balance is only allowed in a ledger fact from rule")
			}
			m, ok := measures[meas]
			if !ok || !same(m.Kind, e.Kind) {
				return Type{}, fail("type", at, "prior-balance needs a declared balance measure of matching type")
			}
			return m, nil
		}
	default:
		return Type{}, fail("operator", at+".op", "unknown operator")
	}
	if !good {
		return Type{}, fail("type", at, "operator arity or explicit operand/result types differ")
	}
	return Type{Kind: e.Kind, Currency: currency}, nil
}
func textual(kind string) bool { return kind == "text" || kind == "choice" || kind == "reference" }
func PresentRaw(kind string, raw json.RawMessage) Value {
	return Value{Kind: kind, Status: "value", Data: raw}
}
