package protocol

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	valuechecks "platformserver/kernel/values"
	"platformserver/platform"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

func parseInputNumeric(kind string, v any) (*big.Rat, float64, bool) {
	switch kind {
	case "integer":
		switch x := v.(type) {
		case json.Number:
			n, err := strconv.ParseInt(string(x), 10, 64)
			if err != nil {
				return nil, 0, false
			}
			return new(big.Rat).SetInt64(n), 0, true
		case int64:
			return new(big.Rat).SetInt64(x), 0, true
		case int:
			return new(big.Rat).SetInt64(int64(x)), 0, true
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x || math.Abs(x) > 9007199254740991 {
				return nil, 0, false
			}
			return new(big.Rat).SetInt64(int64(x)), 0, true
		}
	case "number", "decimal":
		switch x := v.(type) {
		case json.Number:
			d, err := valuechecks.ParseDecimal(string(x))
			if err != nil {
				return nil, 0, false
			}
			return d.Rat(), 0, true
		case platform.Decimal:
			return x.Rat(), 0, true
		case int64:
			return new(big.Rat).SetInt64(x), 0, true
		case int:
			return new(big.Rat).SetInt64(int64(x)), 0, true
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return nil, 0, false
			}
			d, err := valuechecks.ParseDecimal(strconv.FormatFloat(x, 'g', -1, 64))
			if err != nil {
				return nil, 0, false
			}
			return d.Rat(), 0, true
		}
	case "float":
		switch x := v.(type) {
		case json.Number:
			f, err := strconv.ParseFloat(string(x), 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				return nil, 0, false
			}
			return nil, f, true
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return nil, 0, false
			}
			return nil, x, true
		case int64:
			return nil, float64(x), true
		case int:
			return nil, float64(x), true
		}
	}
	return nil, 0, false
}

func InputIssues(fields []platform.Field, values map[string]any) []platform.FieldIssue {
	issues := []platform.FieldIssue{}
	dependencies := map[string]bool{}
	for _, f := range fields {
		if c := f.Constraints; c != nil {
			dependencies[c.Before] = true
			dependencies[c.After] = true
		}
	}
	valid := map[string]bool{}
	parsedRats := map[string]*big.Rat{}
	parsedFloats := map[string]float64{}
	add := func(f platform.Field, code, message string, related string) {
		if len(issues) >= 64 {
			return
		}
		issue := platform.FieldIssue{Code: code, Message: message, Path: []string{f.Name}}
		if related != "" {
			issue.RelatedPaths = [][]string{{related}}
		}
		issues = append(issues, issue)
	}
	for _, f := range fields {
		v, ok := values[f.Name]
		text, isText := v.(string)
		empty := !ok || v == nil || isText && strings.TrimSpace(text) == ""
		if empty && f.Required {
			add(f, "required", "Enter a value.", "")
			continue
		}
		c := f.Constraints
		if c == nil {
			if !dependencies[f.Name] {
				continue
			}
			c = &platform.InputConstraints{}
		}
		if empty {
			continue
		}
		valid[f.Name] = true
		bad := false
		switch f.Type {
		case "string":
			bad = !isText
		case "date":
			_, err := time.Parse(time.DateOnly, text)
			bad = !isText || err != nil || strings.HasPrefix(text, "0000-")
			if bad && c.DateTime {
				_, err = time.Parse("2006-01-02T15:04", text)
				bad = !isText || err != nil || strings.HasPrefix(text, "0000-")
			}
		case "datetime":
			_, err := time.Parse(time.RFC3339Nano, text)
			bad = !isText || err != nil || !valuechecks.HasInstantFormat(text) || strings.HasPrefix(text, "0000-") || strings.HasSuffix(text, "-00:00")
		case "integer", "number", "decimal", "float":
			r, fl, yes := parseInputNumeric(f.Type, v)
			bad = !yes
			if yes {
				if r != nil {
					parsedRats[f.Name] = r
				} else {
					parsedFloats[f.Name] = fl
				}
			}
		case "boolean":
			_, yes := v.(bool)
			bad = !yes
		case "money":
			bad = !validMoney(v, f.Default != nil)
		case "quantity":
			bad = !validQuantity(v, f.Dimension)
		}
		if bad {
			valid[f.Name] = false
			add(f, "type", "Enter a valid value.", "")
			continue
		}
		if len(f.Choices) > 0 && !slices.Contains(f.Choices, text) {
			add(f, "choice", "Choose a listed value.", "")
		}
		if isText {
			n := len(utf16.Encode([]rune(text)))
			if c.MinLength != nil && n < *c.MinLength {
				add(f, "minLength", fmt.Sprintf("Use at least %d characters.", *c.MinLength), "")
			}
			if c.MaxLength != nil && n > *c.MaxLength {
				add(f, "maxLength", fmt.Sprintf("Use at most %d characters.", *c.MaxLength), "")
			}
			if c.Pattern != "" {
				if program, err := valuechecks.PatternProgram(c.Pattern); err != nil || !program.MatchString(text) {
					add(f, "pattern", "Use the expected format.", "")
				}
			}
		}
		if f.Type == "quantity" && (c.Min != nil || c.Max != nil) {
			if q, empty, err := DecodeRawQuantity(v); err == nil && !empty {
				if r, rErr := valuechecks.ParseBoundedRat(q.Amount, valuechecks.MaxQuantityFactorDigits, valuechecks.MaxQuantityRatBits); rErr == nil {
					if c.Min != nil {
						bound, ok := valuechecks.RatFromFloat64Decimal(*c.Min)
						if !ok || r.Cmp(bound) < 0 || c.ExclusiveMin && r.Cmp(bound) == 0 {
							add(f, "min", fmt.Sprintf("Value must be %s %g.", map[bool]string{false: "at least", true: "greater than"}[c.ExclusiveMin], *c.Min), "")
						}
					}
					if c.Max != nil {
						bound, ok := valuechecks.RatFromFloat64Decimal(*c.Max)
						if !ok || r.Cmp(bound) > 0 || c.ExclusiveMax && r.Cmp(bound) == 0 {
							add(f, "max", fmt.Sprintf("Value must be %s %g.", map[bool]string{false: "at most", true: "less than"}[c.ExclusiveMax], *c.Max), "")
						}
					}
				}
			}
		}
		if r, yes := parsedRats[f.Name]; yes {
			if c.Min != nil {
				bound, ok := valuechecks.RatFromFloat64Decimal(*c.Min)
				if !ok || r.Cmp(bound) < 0 || c.ExclusiveMin && r.Cmp(bound) == 0 {
					add(f, "min", fmt.Sprintf("Value must be %s %g.", map[bool]string{false: "at least", true: "greater than"}[c.ExclusiveMin], *c.Min), "")
				}
			}
			if c.Max != nil {
				bound, ok := valuechecks.RatFromFloat64Decimal(*c.Max)
				if !ok || r.Cmp(bound) > 0 || c.ExclusiveMax && r.Cmp(bound) == 0 {
					add(f, "max", fmt.Sprintf("Value must be %s %g.", map[bool]string{false: "at most", true: "less than"}[c.ExclusiveMax], *c.Max), "")
				}
			}
		} else if n, yes := parsedFloats[f.Name]; yes {
			if c.Min != nil && (n < *c.Min || c.ExclusiveMin && n == *c.Min) {
				add(f, "min", fmt.Sprintf("Value must be %s %g.", map[bool]string{false: "at least", true: "greater than"}[c.ExclusiveMin], *c.Min), "")
			}
			if c.Max != nil && (n > *c.Max || c.ExclusiveMax && n == *c.Max) {
				add(f, "max", fmt.Sprintf("Value must be %s %g.", map[bool]string{false: "at most", true: "less than"}[c.ExclusiveMax], *c.Max), "")
			}
		}
		if (f.Type == "date" || f.Type == "datetime") && (c.Earliest != "" || c.Latest != "") {
			value, _ := valuechecks.AbsoluteDate(f.Type, text)
			if c.Earliest != "" {
				earliest, _ := valuechecks.AbsoluteDate(f.Type, c.Earliest)
				if value.Before(earliest) {
					add(f, "earliest", fmt.Sprintf("Value must be on or after %s.", c.Earliest), "")
				}
			}
			if c.Latest != "" {
				latest, _ := valuechecks.AbsoluteDate(f.Type, c.Latest)
				if value.After(latest) {
					add(f, "latest", fmt.Sprintf("Value must be on or before %s.", c.Latest), "")
				}
			}
		}
	}
	for _, f := range fields {
		c := f.Constraints
		if c == nil || !valid[f.Name] {
			continue
		}
		for _, relation := range []struct {
			name   string
			before bool
		}{{c.Before, true}, {c.After, false}} {
			if relation.name == "" || !valid[relation.name] {
				continue
			}
			v, other := values[f.Name], values[relation.name]
			cmp := 0
			if ra, okA := parsedRats[f.Name]; okA {
				if rb, okB := parsedRats[relation.name]; okB {
					cmp = ra.Cmp(rb)
				}
			} else if fa, okA := parsedFloats[f.Name]; okA {
				if fb, okB := parsedFloats[relation.name]; okB {
					if fa < fb {
						cmp = -1
					} else if fa > fb {
						cmp = 1
					}
				}
			} else if x, isStr := v.(string); isStr {
				y := other.(string)
				cmp = strings.Compare(x, y)
				if f.Type == "datetime" {
					a, _ := time.Parse(time.RFC3339Nano, x)
					b, _ := time.Parse(time.RFC3339Nano, y)
					cmp = a.Compare(b)
				}
			}
			if relation.before && cmp > 0 || !relation.before && cmp < 0 || cmp == 0 && !c.Inclusive {
				word := "after"
				if relation.before {
					word = "before"
				}
				if c.Inclusive {
					word += " or equal to"
				}
				add(f, "relation", fmt.Sprintf("Value must be %s %s.", word, relation.name), relation.name)
			}
		}
	}
	return issues
}

func validMoney(v any, currencyOptional bool) bool {
	fields, ok := v.(map[string]any)
	if !ok {
		return false
	}
	if _, _, ok := parseInputNumeric("integer", fields["amount"]); !ok {
		return false
	}
	currency, ok := fields["currency"].(string)
	if !ok || currency == "" {
		return currencyOptional && fields["currency"] == nil
	}
	return len(currency) == 3 && strings.ToUpper(currency) == currency
}

func validQuantity(v any, expectedDim string) bool {
	q, empty, err := DecodeRawQuantity(v)
	if err != nil || empty {
		return false
	}
	if !valuechecks.ValidUnitCode(q.Unit) {
		return false
	}
	if _, err := valuechecks.ParseBoundedRat(q.Amount, valuechecks.MaxQuantityFactorDigits, valuechecks.MaxQuantityRatBits); err != nil {
		return false
	}
	if q.Dimension != "" && (!valuechecks.ValidDimension(q.Dimension) || expectedDim != "" && q.Dimension != expectedDim) {
		return false
	}
	return true
}
