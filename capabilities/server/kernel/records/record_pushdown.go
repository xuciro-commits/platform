package records

import (
	"bytes"
	"encoding"
	"encoding/json"
	"math"
	"math/big"
	ruleexpr "platformserver/expr"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Visibility struct {
	Policy *RowFilter
	Check  func(reflect.Value) bool
}

func VisibilityOf(visible func(reflect.Value) bool) Visibility {
	return Visibility{Check: visible}
}

func PolicyVisibility(policy *RowFilter) Visibility {
	return Visibility{Policy: policy}
}

func (v Visibility) Unrestricted() bool {
	return v.Policy == nil && v.Check == nil
}

func (v Visibility) Match(row reflect.Value) bool {
	if v.Unrestricted() {
		return true
	}
	if v.Check != nil {
		return v.Check(row)
	}
	return v.Policy.Match(row)
}

func (v Visibility) Func() func(reflect.Value) bool {
	if v.Unrestricted() {
		return nil
	}
	if v.Check != nil {
		return v.Check
	}
	return v.Policy.Match
}

func (v Visibility) ExactSQL() (*persistence.StatePredicate, bool) {
	if v.Check != nil {
		return nil, false
	}
	if v.Policy == nil {
		return nil, true
	}
	if v.Policy.exact == nil {
		return nil, false
	}
	return v.Policy.exact, true
}

func (v Visibility) CandidateFilters() []persistence.StateFilter {
	if v.Check != nil || v.Policy == nil {
		return nil
	}
	return slices.Clone(v.Policy.Pushdown())
}

var (
	jsonMarshalerType = reflect.TypeFor[json.Marshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

func hasCustomCodec(t reflect.Type) bool {
	if t == timeType || t == decimalType || t == moneyType || t == quantityType {
		return false
	}
	pt := reflect.PointerTo(t)
	return t.Implements(jsonMarshalerType) || pt.Implements(jsonMarshalerType) ||
		t.Implements(textMarshalerType) || pt.Implements(textMarshalerType)
}

type pushdownRef struct {
	path         []string
	kind         string
	nullable     bool
	emptyIsNull  bool
	boolAsNumber bool
}

func jsonFieldKey(sf reflect.StructField) (string, bool) {
	tag := sf.Tag.Get("json")
	if tag == "-" {
		return "", false
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" {
		name = sf.Name
	}
	return name, name != ""
}

func resolvePushdownRef(info platform.RecordTypeInfo, ref string) (pushdownRef, bool) {
	if ref == "" {
		return pushdownRef{}, false
	}
	if ref == "$created.by" {
		return pushdownRef{path: []string{"value", "created", "by"}, kind: "text"}, true
	}
	if strings.HasPrefix(ref, "$") {
		return pushdownRef{}, false
	}
	name, view, _ := strings.Cut(ref, "#")
	if view != "" && view != "text" && view != "number" && view != "decimal" {
		return pushdownRef{}, false
	}
	if name == "id" && (view == "" || view == "text") {
		return pushdownRef{path: []string{"id"}, kind: "text"}, true
	}
	if (name == "created" || name == "changed") && view == "" {
		return pushdownRef{path: []string{"value", name, "at"}, kind: "time"}, true
	}
	f, ok := info.Field(name)
	if !ok || len(f.Index) != 1 || f.Index[0] <= 0 || f.AliasOf != "" || f.Provenance == "live" || f.Property != nil || info.Go == nil {
		return pushdownRef{}, false
	}
	sf := info.Go.FieldByIndex(f.Index)
	jsonName, ok := jsonFieldKey(sf)
	if !ok {
		return pushdownRef{}, false
	}
	nullable := false
	elem := sf.Type
	if elem.Kind() == reflect.Pointer {
		nullable = true
		elem = elem.Elem()
		if elem.Kind() == reflect.Pointer {
			return pushdownRef{}, false
		}
	}
	if hasCustomCodec(elem) {
		return pushdownRef{}, false
	}
	path := []string{"value", jsonName}
	switch f.Type {
	case "text", "longtext", "choice", "reference", "member":
		if elem.Kind() != reflect.String || (view != "" && view != "text") {
			return pushdownRef{}, false
		}
		return pushdownRef{path: path, kind: "text", nullable: nullable}, true
	case "date":
		if elem.Kind() != reflect.String {
			return pushdownRef{}, false
		}
		if view == "text" {
			return pushdownRef{path: path, kind: "text", nullable: nullable}, true
		}
		if view == "" {
			return pushdownRef{path: path, kind: "text", nullable: true, emptyIsNull: true}, true
		}
		return pushdownRef{}, false
	case "integer":
		switch elem.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		default:
			return pushdownRef{}, false
		}
		if view == "" || view == "number" || view == "decimal" {
			return pushdownRef{path: path, kind: "decimal", nullable: nullable}, true
		}
	case "decimal":
		if (elem != decimalType && elem.Kind() != reflect.Float64 && elem.Kind() != reflect.Float32) || (view != "" && view != "number" && view != "decimal") {
			return pushdownRef{}, false
		}
		return pushdownRef{path: path, kind: "decimal", nullable: nullable}, true
	case "float":
		if (elem.Kind() != reflect.Float64 && elem.Kind() != reflect.Float32) || (view != "" && view != "number") {
			return pushdownRef{}, false
		}
		return pushdownRef{path: path, kind: "number", nullable: nullable}, true
	case "boolean":
		if elem.Kind() != reflect.Bool {
			return pushdownRef{}, false
		}
		if view == "" {
			return pushdownRef{path: path, kind: "boolean", nullable: nullable}, true
		}
		if view == "number" {
			return pushdownRef{path: path, kind: "boolean", nullable: nullable, boolAsNumber: true}, true
		}
	case "datetime":
		if elem != timeType || view != "" {
			return pushdownRef{}, false
		}
		return pushdownRef{path: path, kind: "time", nullable: nullable}, true
	case "references", "tags":
		if view != "" || nullable || elem.Kind() != reflect.Slice || elem.Elem().Kind() != reflect.String {
			return pushdownRef{}, false
		}
		return pushdownRef{path: path, kind: "list"}, true
	}
	return pushdownRef{}, false
}

func isStrictDecimalSyntax(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expDigits := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			expDigits++
		}
		if expDigits == 0 {
			return false
		}
	}
	return i == len(s)
}

func decodeDecimalToken(raw json.RawMessage) (string, bool) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		trimmed := strings.TrimSpace(text)
		if !isStrictDecimalSyntax(trimmed) {
			return "", false
		}
		if _, ok := new(big.Rat).SetString(trimmed); !ok {
			return "", false
		}
		return trimmed, true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var num json.Number
	if dec.Decode(&num) != nil || dec.More() {
		return "", false
	}
	token := strings.TrimSpace(num.String())
	if !isStrictDecimalSyntax(token) {
		return "", false
	}
	if _, ok := new(big.Rat).SetString(token); !ok {
		return "", false
	}
	return token, true
}

func decodeFloatToken(raw json.RawMessage) (string, bool) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		trimmed := strings.TrimSpace(text)
		f, err := strconv.ParseFloat(trimmed, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "", false
		}
		return strconv.FormatFloat(f, 'g', -1, 64), true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var num json.Number
	if dec.Decode(&num) != nil || dec.More() {
		return "", false
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(num.String()), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return "", false
	}
	return strconv.FormatFloat(f, 'g', -1, 64), true
}

func decodeScalarToken(ref pushdownRef, raw json.RawMessage) (string, bool) {
	if ref.boolAsNumber {
		var num float64
		if json.Unmarshal(raw, &num) != nil {
			return "", false
		}
		if num == 1 {
			return "true", true
		}
		if num == 0 {
			return "false", true
		}
		return "", false
	}
	switch ref.kind {
	case "text":
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return "", false
		}
		return s, true
	case "boolean":
		var b bool
		if json.Unmarshal(raw, &b) != nil {
			return "", false
		}
		return strconv.FormatBool(b), true
	case "decimal":
		return decodeDecimalToken(raw)
	case "number":
		return decodeFloatToken(raw)
	case "time":
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return "", false
		}
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return "", false
		}
		if t.Year() < 1 || t.Year() > 9999 || t.Nanosecond()%1000 != 0 {
			return "", false
		}
		return t.UTC().Format(time.RFC3339Nano), true
	}
	return "", false
}

func compileStatePredicate(info platform.RecordTypeInfo, e ruleexpr.Expr) (*persistence.StatePredicate, bool) {
	if e.Op == "" && e.Lit != nil && e.Kind == "boolean" {
		var b bool
		if json.Unmarshal(e.Lit.Value, &b) != nil {
			return nil, false
		}
		if b {
			return &persistence.StatePredicate{Op: "true"}, true
		}
		return &persistence.StatePredicate{Op: "false"}, true
	}
	switch e.Op {
	case "and", "or":
		args := make([]persistence.StatePredicate, 0, len(e.Args))
		for _, child := range e.Args {
			compiled, ok := compileStatePredicate(info, child)
			if !ok {
				return nil, false
			}
			args = append(args, *compiled)
		}
		return &persistence.StatePredicate{Op: e.Op, Args: args}, true
	case "not":
		if len(e.Args) != 1 {
			return nil, false
		}
		child, ok := compileStatePredicate(info, e.Args[0])
		if !ok {
			return nil, false
		}
		return &persistence.StatePredicate{Op: "not", Args: []persistence.StatePredicate{*child}}, true
	case "is-null", "is-not-null":
		if len(e.Args) != 1 || e.Args[0].Ref == "" {
			return nil, false
		}
		ref, ok := resolvePushdownRef(info, e.Args[0].Ref)
		if !ok || ref.kind == "list" {
			return nil, false
		}
		return &persistence.StatePredicate{
			Op:          e.Op,
			Path:        ref.path,
			Kind:        ref.kind,
			Nullable:    ref.nullable,
			EmptyIsNull: ref.emptyIsNull,
		}, true
	case "=", "!=", "<", "<=", ">", ">=":
		if len(e.Args) != 2 || e.Args[0].Ref == "" || e.Args[1].Lit == nil {
			return nil, false
		}
		ref, ok := resolvePushdownRef(info, e.Args[0].Ref)
		if !ok || ref.kind == "list" {
			return nil, false
		}
		if ref.boolAsNumber && e.Op != "=" && e.Op != "!=" {
			return nil, false
		}
		token, ok := decodeScalarToken(ref, e.Args[1].Lit.Value)
		if !ok {
			return nil, false
		}
		return &persistence.StatePredicate{
			Op:          e.Op,
			Path:        ref.path,
			Kind:        ref.kind,
			Nullable:    ref.nullable,
			EmptyIsNull: ref.emptyIsNull,
			Values:      []string{token},
		}, true
	case "in":
		if len(e.Args) != 2 {
			return nil, false
		}
		if e.Args[0].Lit != nil && e.Args[1].Ref != "" {
			ref, ok := resolvePushdownRef(info, e.Args[1].Ref)
			if !ok || ref.kind != "list" || e.Args[0].Kind != "text" {
				return nil, false
			}
			var s string
			if json.Unmarshal(e.Args[0].Lit.Value, &s) != nil {
				return nil, false
			}
			return &persistence.StatePredicate{Op: "in", Path: ref.path, Kind: "list", Values: []string{s}}, true
		}
		if e.Args[0].Ref == "" || e.Args[1].Lit == nil || e.Args[1].Kind != "set" {
			return nil, false
		}
		ref, ok := resolvePushdownRef(info, e.Args[0].Ref)
		if !ok || ref.kind == "list" {
			return nil, false
		}
		var rawItems []json.RawMessage
		if json.Unmarshal(e.Args[1].Lit.Value, &rawItems) != nil {
			return nil, false
		}
		tokens := make([]string, 0, len(rawItems))
		for _, item := range rawItems {
			token, ok := decodeScalarToken(ref, item)
			if !ok {
				return nil, false
			}
			tokens = append(tokens, token)
		}
		return &persistence.StatePredicate{
			Op:          "in",
			Path:        ref.path,
			Kind:        ref.kind,
			Nullable:    ref.nullable,
			EmptyIsNull: ref.emptyIsNull,
			Values:      tokens,
		}, true
	case "overlaps":
		if len(e.Args) != 2 || e.Args[0].Ref == "" || e.Args[1].Lit == nil || e.Args[1].Lit.Element != "text" {
			return nil, false
		}
		ref, ok := resolvePushdownRef(info, e.Args[0].Ref)
		if !ok || ref.kind != "list" {
			return nil, false
		}
		var items []string
		if json.Unmarshal(e.Args[1].Lit.Value, &items) != nil {
			return nil, false
		}
		return &persistence.StatePredicate{Op: "overlaps", Path: ref.path, Kind: "list", Values: items}, true
	}
	return nil, false
}

func (order SortOrder) StateSort(info platform.RecordTypeInfo) (persistence.StateSort, bool, bool) {
	if order.collator != nil || len(order.keys) > 1 {
		return persistence.StateSort{}, false, false
	}
	if len(order.keys) == 0 {
		return persistence.StateSort{}, false, true
	}
	key := order.keys[0]
	switch key.stamp {
	case "id":
		return persistence.StateSort{}, key.desc, true
	case "created", "changed":
		return persistence.StateSort{Path: []string{"value", key.stamp, "at"}, Kind: "time"}, key.desc, true
	}
	f := key.field
	if len(f.Index) != 1 || f.Index[0] <= 0 || f.AliasOf != "" || f.Provenance == "live" || f.Property != nil || info.Go == nil {
		return persistence.StateSort{}, false, false
	}
	sf := info.Go.FieldByIndex(f.Index)
	jsonName, ok := jsonFieldKey(sf)
	if !ok {
		return persistence.StateSort{}, false, false
	}
	nullable := false
	elem := sf.Type
	if elem.Kind() == reflect.Pointer {
		nullable = true
		elem = elem.Elem()
		if elem.Kind() == reflect.Pointer {
			return persistence.StateSort{}, false, false
		}
	}
	if hasCustomCodec(elem) {
		return persistence.StateSort{}, false, false
	}
	path := []string{"value", jsonName}
	switch f.Type {
	case "text", "longtext", "choice", "reference", "member", "date":
		if elem.Kind() != reflect.String {
			return persistence.StateSort{}, false, false
		}
		return persistence.StateSort{Path: path, Kind: "text", Nullable: nullable}, key.desc, true
	case "integer":
		switch elem.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return persistence.StateSort{Path: path, Kind: "decimal", Nullable: nullable}, key.desc, true
		}
	case "decimal":
		if elem == decimalType || elem.Kind() == reflect.Float64 || elem.Kind() == reflect.Float32 {
			return persistence.StateSort{Path: path, Kind: "decimal", Nullable: nullable}, key.desc, true
		}
	case "float":
		if elem.Kind() == reflect.Float64 || elem.Kind() == reflect.Float32 {
			return persistence.StateSort{Path: path, Kind: "number", Nullable: nullable}, key.desc, true
		}
	case "money":
		if elem == moneyType {
			return persistence.StateSort{Path: []string{"value", jsonName, "amount"}, Kind: "decimal", Nullable: nullable}, key.desc, true
		}
	case "boolean":
		if elem.Kind() == reflect.Bool {
			return persistence.StateSort{Path: path, Kind: "boolean", Nullable: nullable}, key.desc, true
		}
	case "datetime":
		if elem == timeType {
			return persistence.StateSort{Path: path, Kind: "time", Nullable: nullable}, key.desc, true
		}
	}
	return persistence.StateSort{}, false, false
}

func combineExactPredicates(op string, parts ...*persistence.StatePredicate) *persistence.StatePredicate {
	args := make([]persistence.StatePredicate, 0, len(parts))
	for _, p := range parts {
		if p == nil {
			return nil
		}
		if op == "and" {
			if p.Op == "false" {
				return &persistence.StatePredicate{Op: "false"}
			}
			if p.Op == "" || p.Op == "true" {
				continue
			}
		}
		if op == "or" {
			if p.Op == "" || p.Op == "true" {
				return &persistence.StatePredicate{Op: "true"}
			}
			if p.Op == "false" {
				continue
			}
		}
		args = append(args, *p)
	}
	if len(args) == 0 {
		if op == "and" {
			return &persistence.StatePredicate{Op: "true"}
		}
		return &persistence.StatePredicate{Op: "false"}
	}
	if len(args) == 1 {
		out := args[0]
		return &out
	}
	return &persistence.StatePredicate{Op: op, Args: args}
}

func policyCandidateFilters(info platform.RecordTypeInfo, e ruleexpr.Expr) []persistence.StateFilter {
	if e.Op == "or" && len(e.Args) > 0 {
		var commonPath []string
		var values []string
		for _, arg := range e.Args {
			f, ok := stateFilter(info, arg)
			if !ok || f.List || len(f.Path) == 0 {
				commonPath = nil
				break
			}
			if commonPath == nil {
				commonPath = slices.Clone(f.Path)
			} else if !slices.Equal(commonPath, f.Path) {
				commonPath = nil
				break
			}
			values = append(values, f.Values...)
		}
		if len(commonPath) > 0 {
			return []persistence.StateFilter{{Path: commonPath, Values: values}}
		}
	}
	return pushdown(info, e)
}

type TypeAuthMeta struct {
	Digest            string
	HasDerivedOrAlias bool
}

func (et *Type) AuthMeta(compute func(platform.RecordTypeInfo) TypeAuthMeta) TypeAuthMeta {
	if et.authMeta != nil {
		if m := et.authMeta.Load(); m != nil {
			return *m
		}
	}
	m := compute(et.Info())
	if et.authMeta != nil {
		et.authMeta.Store(&m)
	}
	return m
}
