package records

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	ruleprotocol "platformserver/kernel/protocol"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (s *Store) Find(et *Type, q platform.Query, visible func(reflect.Value) bool) ([]reflect.Value, int, *platform.Error) {
	if err := q.CheckSet(); err != nil {
		return nil, 0, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	order, err := CompileOrder(et.Info(), q.Sort)
	if err != nil {
		return nil, 0, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	plan, err := CompileSet(et.Info(), platform.RecordSetPredicate{Domain: q.Domain, Search: q.Search, Set: q.Set}, s.rules)
	if err != nil {
		return nil, 0, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	effective, refusal := s.EffectivePredicate(et, q)
	if refusal != nil {
		return nil, 0, refusal
	}
	page, total, _ := s.FindPlan(et, plan.Scoped(q.Archived, effective), visible, order, q.Offset, q.Limit)
	return page, total, nil
}

func (s *Store) canUseStateWindow(et *Type, plan Plan, vis Visibility) (*persistence.StatePredicate, bool) {
	if !plan.Pushable || !et.rows.Sourced() || et.rows.Overlay().Len() > 0 || et.fullImage || et.retainedProjection || len(et.info.RecordImages) > 0 || s.current.View() == nil {
		return nil, false
	}
	prefix := et.info.Type + "/"
	for draft := s; draft != nil; draft = draft.parent {
		if dt := draft.types[et.info.Type]; dt != nil && dt.rows.Overlay().Len() > 0 {
			return nil, false
		}
		for ref := range draft.writes {
			if strings.HasPrefix(ref, prefix) {
				return nil, false
			}
		}
	}
	return vis.ExactSQL()
}

func (s *Store) smallIndexedCandidate(et *Type, plan Plan) bool {
	if plan.AllRows {
		return false
	}
	image := et.IndexImage()
	image.Current = func() *CurrentScope { return s.current }
	ids, indexed := plan.candidates(image, s.IndexImage)
	return indexed && len(ids) <= 1
}

func (s *Store) FindPlan(et *Type, plan Plan, visible func(reflect.Value) bool, order SortOrder, offset, limit int) ([]reflect.Value, int, int) {
	return s.FindWindow(et, plan, VisibilityOf(visible), order, offset, limit)
}

func (s *Store) FindWindow(et *Type, plan Plan, vis Visibility, order SortOrder, offset, limit int) ([]reflect.Value, int, int) {
	if limit > 0 {
		if sortSpec, desc, sortOK := order.StateSort(et.Info()); sortOK {
			if visPred, winOK := s.canUseStateWindow(et, plan, vis); winOK && !s.smallIndexedCandidate(et, plan) {
				s.reads.ScanType(et.info.Type)
				result, err := s.current.View().StateWindow(s.current.Context(), s.current.Tenant(), et.info.Type, persistence.StateWindow{
					Archived:   plan.Archived,
					Descending: desc,
					Offset:     max(offset, 0),
					Limit:      limit,
					Sort:       sortSpec,
					Filter:     plan.Exact,
					Visibility: visPred,
				})
				if err == nil {
					var out []reflect.Value
					if len(result.IDs) > 0 {
						rows := et.rows.GetBatch(result.IDs)
						out = make([]reflect.Value, 0, len(result.IDs))
						for _, id := range result.IDs {
							if row, found := rows[id]; found && row.Value.IsValid() {
								out = append(out, row.Value)
							}
						}
					}
					matched := result.Total
					if result.Hidden {
						matched = result.Total + 1
					}
					return out, result.Total, matched
				}
				if !errors.Is(err, persistence.ErrStateWindowUnsupported) {
					panic(fmt.Errorf("record window: %w", err))
				}
			}
		}
	}
	collector := order.Page(offset, limit)
	matched := s.VisitPlanWithVisibility(et, plan, vis, collector.Add)
	page, total := collector.Result()
	return page, total, matched
}

func (s *Store) CountPlan(et *Type, plan Plan, vis Visibility) (int, int) {
	if visPred, winOK := s.canUseStateWindow(et, plan, vis); winOK && !s.smallIndexedCandidate(et, plan) {
		s.reads.ScanType(et.info.Type)
		result, err := s.current.View().StateWindow(s.current.Context(), s.current.Tenant(), et.info.Type, persistence.StateWindow{
			Archived:   plan.Archived,
			Filter:     plan.Exact,
			Visibility: visPred,
		})
		if err == nil {
			matched := result.Total
			if result.Hidden {
				matched = result.Total + 1
			}
			return result.Total, matched
		}
		if !errors.Is(err, persistence.ErrStateWindowUnsupported) {
			panic(fmt.Errorf("record count window: %w", err))
		}
	}
	count := 0
	matched := s.VisitPlanWithVisibility(et, plan, vis, func(reflect.Value) { count++ })
	return count, matched
}

func (s *Store) MatchingQuery(et *Type, q platform.Query, visible func(reflect.Value) bool) ([]reflect.Value, *platform.Error) {
	var out []reflect.Value
	refusal := s.VisitMatching(et, q, visible, func(value reflect.Value) { out = append(out, value) })
	return out, refusal
}

func (s *Store) VisitMatching(et *Type, q platform.Query, visible func(reflect.Value) bool, accept func(reflect.Value)) *platform.Error {
	if err := q.CheckSet(); err != nil {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	plan, err := CompileSet(et.Info(), platform.RecordSetPredicate{Domain: q.Domain, Search: q.Search, Set: q.Set}, s.rules)
	if err != nil {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	effective, refusal := s.EffectivePredicate(et, q)
	if refusal != nil {
		return refusal
	}
	s.VisitPlan(et, plan.Scoped(q.Archived, effective), visible, accept)
	return nil
}

func (s *Store) VisitPlan(et *Type, plan Plan, visible func(reflect.Value) bool, accept func(reflect.Value)) int {
	return s.VisitPlanWithVisibility(et, plan, VisibilityOf(visible), accept)
}

func (s *Store) VisitPlanWithVisibility(et *Type, plan Plan, vis Visibility, accept func(reflect.Value)) int {
	image := et.IndexImage()
	image.Current = func() *CurrentScope { return s.current }
	writes := func(yield func(string) bool) {
		for overlay := s; overlay != nil; overlay = overlay.parent {
			for ref := range overlay.writes {
				typ, id, ok := strings.Cut(ref, "/")
				if ok && typ == et.info.Type && !yield(id) {
					return
				}
			}
		}
	}
	return VisitPlanWithVisibility(image, s.IndexImage, plan, vis, writes, accept)
}

type AggregateQuery struct {
	Window    *AggregateWindowQuery `json:"window,omitempty"`
	Histogram *HistogramQuery       `json:"histogram,omitempty"`
	MaxRows   int                   `json:"maxRows,omitempty"`
	Groups    []string              `json:"groups,omitempty"`
	Measures  []string              `json:"measures,omitempty"`
}

const AggregateSetMaxGroups = 4

const AggregateSetMaxMeasures = 8

const AggregateSetMaxRows = 4096

type Aggregate struct {
	Partial   bool                   `json:"partial,omitempty"`
	Window    *AggregateWindowResult `json:"window,omitempty"`
	Histogram *HistogramResult       `json:"histogram,omitempty"`
	Columns   []Column               `json:"columns"`
	Rows      []map[string]any       `json:"rows"`
}

type Column struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
	Type  string `json:"type"`
	Field string `json:"field,omitempty"`
	Money bool   `json:"money,omitempty"`
}

type grouping struct {
	column Column
	key    func(reflect.Value) any
}

type measure struct {
	column Column
	op     string
	field  platform.FieldInfo
	kind   string
}

var buckets = map[string]func(time.Time) string{
	"day":   func(t time.Time) string { return t.Format(time.DateOnly) },
	"week":  func(t time.Time) string { y, w := t.ISOWeek(); return fmt.Sprintf("%04d-W%02d", y, w) },
	"month": func(t time.Time) string { return t.Format("2006-01") },
	"year":  func(t time.Time) string { return t.Format("2006") },
}

func aggregateGroupValue(v reflect.Value) any {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	return v.Interface()
}

func (et *Type) Grouping(name string) (grouping, bool) {
	field, bucket, bucketed := strings.Cut(name, ":")
	date := func(v reflect.Value) (time.Time, bool) { return time.Time{}, false }
	col := Column{Name: name, Kind: "group", Type: "nominal", Field: field}
	switch field {
	case "created", "changed":
		col.Title = map[string]string{"created": "Created", "changed": "Changed"}[field]
		date = func(v reflect.Value) (time.Time, bool) {
			s := Header(v).Created
			if field == "changed" {
				s = Header(v).Changed
			}
			return s.At, !s.At.IsZero()
		}
		if !bucketed {
			bucket, bucketed = "day", true
		}
	default:
		f, ok := et.info.Field(field)
		if !ok || f.Provenance == "live" {
			return grouping{}, false
		}
		col.Title = f.Title
		switch f.Type {
		case "date", "datetime", "text":
			if f.Type == "text" && !bucketed {
				return grouping{column: col, key: func(v reflect.Value) any { return aggregateGroupValue(v.FieldByIndex(f.Index)) }}, true
			}
			date = func(v reflect.Value) (time.Time, bool) {
				switch x := aggregateGroupValue(v.FieldByIndex(f.Index)).(type) {
				case time.Time:
					return x, !x.IsZero()
				case string:
					t, err := time.Parse(time.DateOnly, x[:min(len(x), len(time.DateOnly))])
					return t, err == nil
				}
				return time.Time{}, false
			}
			if !bucketed {
				bucket, bucketed = "day", true
			}
		case "choice", "reference", "member", "boolean", "integer":
			if bucketed {
				return grouping{}, false
			}
			return grouping{column: col, key: func(v reflect.Value) any { return aggregateGroupValue(v.FieldByIndex(f.Index)) }}, true
		default:
			return grouping{}, false
		}
	}
	format, ok := buckets[bucket]
	if !ok {
		return grouping{}, false
	}
	col.Type = "temporal"
	if col.Title != "" {
		col.Title += " (" + bucket + ")"
	}
	return grouping{column: col, key: func(v reflect.Value) any {
		if t, ok := date(v); ok {
			return format(t)
		}
		return ""
	}}, true
}

func (et *Type) Measure(name string) (measure, bool) {
	if name == "count" {
		return measure{column: Column{Name: name, Title: "Count", Kind: "measure", Type: "quantitative"}, op: "count"}, true
	}
	op, field, _ := strings.Cut(name, ":")
	f, ok := et.info.Field(field)
	if !ok || f.Provenance == "live" || !slices.Contains([]string{"sum", "avg", "min", "max"}, op) || !slices.Contains([]string{"integer", "decimal", "float", "number", "money", "quantity"}, f.Type) {
		return measure{}, false
	}
	col := Column{Name: name, Title: fmt.Sprintf("%s (%s)", f.Title, op), Kind: "measure", Type: "quantitative", Field: field, Money: f.Type == "money"}
	kind := platform.RuleFieldKind(f.Type)
	if f.Type == "money" {
		kind = "integer"
	}
	if op == "avg" && f.Type != "quantity" && f.Type != "float" {
		kind = "decimal"
	}
	return measure{column: col, op: op, field: f, kind: kind}, true
}

func (s *Store) Aggregate(et *Type, q AggregateQuery, rows []reflect.Value, composed bool) (Aggregate, *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	if q.MaxRows < 0 || q.MaxRows > AggregateSetMaxRows {
		return Aggregate{}, invalid
	}
	if q.Window != nil {
		return s.AggregateWindow(et, q, rows)
	}
	if q.Histogram != nil {
		return s.Histogram(et, q, rows)
	}
	maxRows := q.MaxRows
	if composed && (maxRows == 0 || maxRows > AggregateSetMaxRows) {
		maxRows = AggregateSetMaxRows
	}
	if composed && (len(q.Groups) > AggregateSetMaxGroups || len(q.Measures) > AggregateSetMaxMeasures) {
		return Aggregate{}, invalid
	}
	if len(q.Measures) == 0 {
		q.Measures = []string{"count"}
	}
	var groups []grouping
	for _, name := range q.Groups {
		g, ok := et.Grouping(name)
		if !ok {
			return Aggregate{}, invalid
		}
		groups = append(groups, g)
	}
	var measures []measure
	currencies := map[string]bool{}
	dimensions := map[string]bool{}
	for _, name := range q.Measures {
		m, ok := et.Measure(name)
		if !ok {
			return Aggregate{}, invalid
		}
		measures = append(measures, m)
		if m.column.Money && !currencies[m.column.Field] {
			currencies[m.column.Field] = true
			f, _ := et.info.Field(m.column.Field)
			groups = append(groups, grouping{column: Column{Name: f.Name + ".currency", Title: f.Title + " currency", Kind: "group", Type: "nominal", Field: f.Name},
				key: func(v reflect.Value) any {
					switch money := aggregateGroupValue(v.FieldByIndex(f.Index)).(type) {
					case platform.Money:
						return money.Currency
					}
					return ""
				}})
		}
		if m.field.Type == "quantity" && m.field.Dimension == "" && !dimensions[m.column.Field] {
			dimensions[m.column.Field] = true
			f, _ := et.info.Field(m.column.Field)
			groups = append(groups, grouping{column: Column{Name: f.Name + ".dimension", Title: f.Title + " dimension", Kind: "group", Type: "nominal", Field: f.Name},
				key: func(v reflect.Value) any {
					switch qty := aggregateGroupValue(v.FieldByIndex(f.Index)).(type) {
					case platform.Quantity:
						return qty.Dimension
					}
					return ""
				}})
		}
	}
	if composed && len(groups) > AggregateSetMaxGroups {
		return Aggregate{}, invalid
	}
	type acc struct {
		keys  []any
		count int
		folds []platform.ExprNumericAggregate
		added []bool
	}
	byKey := map[string]*acc{}
	var order []*acc
	slices.SortFunc(rows, func(a, b reflect.Value) int { return strings.Compare(Header(a).ID, Header(b).ID) })
	keys := make([]any, len(groups))
	stringKeys := map[string]string{}
	groupKey := func(keys []any) (string, error) {
		if len(keys) == 0 {
			return "[]", nil
		}
		var label string
		var cacheable bool
		if len(keys) == 1 {
			label, cacheable = keys[0].(string)
			if cacheable {
				if key, found := stringKeys[label]; found {
					return key, nil
				}
			}
		}
		raw, err := json.Marshal(keys)
		key := string(raw)
		if cacheable {
			stringKeys[label] = key
		}
		return key, err
	}
	for _, value := range rows {
		for i, field := range groups {
			keys[i] = field.key(value)
		}
		key, err := groupKey(keys)
		if err != nil {
			return Aggregate{}, invalid
		}
		group := byKey[key]
		if group == nil {
			if maxRows > 0 && len(order) >= maxRows {
				return Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Aggregate has {count} groups; limit is {limit}", len(order)+1, maxRows)
			}
			group = &acc{keys: slices.Clone(keys), folds: make([]platform.ExprNumericAggregate, len(measures)), added: make([]bool, len(measures))}
			for i, m := range measures {
				if m.op == "count" {
					continue
				}
				group.folds[i], err = s.rules.NewExprNumericAggregate(m.op, m.kind, "")
				if err != nil {
					return Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
				}
			}
			byKey[key] = group
			order = append(order, group)
		}
		group.count++
		for i, measure := range measures {
			if measure.op == "count" {
				continue
			}
			operand := aggregateGroupValue(value.FieldByIndex(measure.field.Index))
			if operand == nil {
				continue
			}
			kind := platform.RuleFieldKind(measure.field.Type)
			if measure.field.Type == "money" {
				switch money := operand.(type) {
				case platform.Money:
					operand = money.Amount
				}
				kind = "integer"
			}
			if measure.field.Type == "quantity" {
				switch qty := operand.(type) {
				case platform.Quantity:
					if qty.IsZero() {
						continue
					}
				}
			}
			input := platform.ExprPresent(kind, operand)
			group.added[i] = true
			if err := group.folds[i].Add(input); err != nil {
				return Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Aggregate {measure}: {reason}", measure.column.Name, err.Error())
			}
		}
	}
	slices.SortFunc(order, func(a, b *acc) int {
		for i := range a.keys {
			if c := CompareValues(Comparable(a.keys[i]), Comparable(b.keys[i])); c != 0 {
				return c
			}
		}
		return 0
	})
	out := Aggregate{Rows: make([]map[string]any, 0, len(order))}
	for _, g := range groups {
		out.Columns = append(out.Columns, g.column)
	}
	for _, m := range measures {
		out.Columns = append(out.Columns, m.column)
	}
	for _, a := range order {
		row := map[string]any{}
		for i, g := range groups {
			row[g.column.Name] = a.keys[i]
		}
		for i, measure := range measures {
			if measure.op == "count" {
				row[measure.column.Name] = a.count
				continue
			}
			if !a.added[i] && measure.op != "sum" {
				row[measure.column.Name] = nil
				continue
			}
			result, err := a.folds[i].Result()
			if err != nil {
				return Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Aggregate {measure}: {reason}", measure.column.Name, err.Error())
			}
			value, err := ruleprotocol.ExprGoValue(result)
			if err != nil {
				return Aggregate{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
			}
			row[measure.column.Name] = value
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

const HistogramMaxBins = 64

type HistogramQuery struct {
	Field string `json:"field"`
	Bins  int    `json:"bins"`
}

type HistogramBucket struct {
	Lower          string `json:"lower"`
	Upper          string `json:"upper"`
	UpperInclusive bool   `json:"upperInclusive"`
	Count          int    `json:"count"`
}

type HistogramResult struct {
	Field         string            `json:"field"`
	RequestedBins int               `json:"requestedBins"`
	Valid         int               `json:"valid"`
	Missing       int               `json:"missing"`
	Minimum       string            `json:"minimum"`
	Maximum       string            `json:"maximum"`
	Buckets       []HistogramBucket `json:"buckets"`
}

func histogramNumber(v reflect.Value) (*big.Rat, bool) {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil, true
		}
		v = v.Elem()
	}
	if v.IsValid() && v.Type() == decimalType {
		return v.Interface().(platform.Decimal).Rat(), true
	}
	var text string
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return new(big.Rat).SetInt64(v.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return new(big.Rat).SetUint64(v.Uint()), true
	case reflect.Float32, reflect.Float64:
		x := v.Float()
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, false
		}
		text = strconv.FormatFloat(x, 'g', -1, v.Type().Bits())
	default:
		return nil, false
	}
	value, ok := new(big.Rat).SetString(text)
	return value, ok
}

func histogramBound(value *big.Rat) string {
	denominator := new(big.Int).Set(value.Denom())
	two, five := big.NewInt(2), big.NewInt(5)
	a, b := 0, 0
	for new(big.Int).Mod(denominator, two).Sign() == 0 {
		denominator.Div(denominator, two)
		a++
	}
	for new(big.Int).Mod(denominator, five).Sign() == 0 {
		denominator.Div(denominator, five)
		b++
	}
	if denominator.Cmp(big.NewInt(1)) != 0 {
		return value.RatString()
	}
	text := value.FloatString(max(a, b))
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text
}

func (s *Store) Histogram(et *Type, q AggregateQuery, rows []reflect.Value) (Aggregate, *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	h := q.Histogram
	field, ok := et.info.Field(h.Field)
	if !ok || !slices.Contains([]string{"integer", "decimal", "float"}, field.Type) || h.Bins < 1 || h.Bins > HistogramMaxBins || len(q.Groups) > 0 || len(q.Measures) > 0 && !slices.Equal(q.Measures, []string{"count"}) || q.MaxRows > 0 && q.MaxRows < h.Bins {
		return Aggregate{}, invalid
	}
	result := &HistogramResult{Field: h.Field, RequestedBins: h.Bins, Buckets: []HistogramBucket{}}
	values := make([]*big.Rat, 0, len(rows))
	var minimum, maximum *big.Rat
	for _, row := range rows {
		value, ok := histogramNumber(row.FieldByIndex(field.Index))
		if !ok {
			return Aggregate{}, invalid
		}
		if value == nil {
			result.Missing++
			continue
		}
		values = append(values, value)
		if minimum == nil || value.Cmp(minimum) < 0 {
			minimum = value
		}
		if maximum == nil || value.Cmp(maximum) > 0 {
			maximum = value
		}
	}
	result.Valid = len(values)
	out := Aggregate{Columns: []Column{}, Rows: []map[string]any{}, Histogram: result}
	if minimum == nil {
		return out, nil
	}
	result.Minimum = histogramBound(minimum)
	result.Maximum = histogramBound(maximum)
	if minimum.Cmp(maximum) == 0 {
		result.Buckets = []HistogramBucket{{Lower: result.Minimum, Upper: result.Maximum, UpperInclusive: true, Count: len(values)}}
		return out, nil
	}
	span := new(big.Rat).Sub(maximum, minimum)
	step := new(big.Rat).Quo(span, new(big.Rat).SetInt64(int64(h.Bins)))
	edges := make([]*big.Rat, h.Bins+1)
	for i := range edges {
		edges[i] = new(big.Rat).Add(minimum, new(big.Rat).Mul(step, new(big.Rat).SetInt64(int64(i))))
	}
	result.Buckets = make([]HistogramBucket, h.Bins)
	for i := range result.Buckets {
		result.Buckets[i] = HistogramBucket{Lower: histogramBound(edges[i]), Upper: histogramBound(edges[i+1]), UpperInclusive: i == h.Bins-1}
	}
	var left, right big.Int
	compare := func(a, b *big.Rat) int {
		left.Mul(a.Num(), b.Denom())
		right.Mul(b.Num(), a.Denom())
		return left.Cmp(&right)
	}
	for _, value := range values {
		index, exact := slices.BinarySearchFunc(edges, value, compare)
		if !exact {
			index--
		}
		if index == h.Bins {
			index--
		}
		if index < 0 || index >= h.Bins {
			return Aggregate{}, invalid
		}
		result.Buckets[index].Count++
	}
	return out, nil
}

const AggregateWindowMaxRows = 100000

type AggregateWindowQuery struct {
	TimeField string `json:"timeField"`
	Field     string `json:"field"`
	Rows      int    `json:"rows"`
	Threshold string `json:"threshold"`
}

type AggregateWindowEdge struct {
	ID       string    `json:"id"`
	Revision uint32    `json:"revision"`
	Time     time.Time `json:"time"`
}

type AggregateWindowResult struct {
	TimeField     string               `json:"timeField"`
	Field         string               `json:"field"`
	RequestedRows int                  `json:"requestedRows"`
	Threshold     string               `json:"threshold"`
	Generation    string               `json:"generation"`
	Total         int                  `json:"total"`
	Timed         int                  `json:"timed"`
	MissingTime   int                  `json:"missingTime"`
	Count         int                  `json:"count"`
	Valid         int                  `json:"valid"`
	Missing       int                  `json:"missing"`
	Above         int                  `json:"above"`
	Min           *float64             `json:"min,omitempty"`
	Mean          *float64             `json:"mean,omitempty"`
	Max           *float64             `json:"max,omitempty"`
	First         *AggregateWindowEdge `json:"first,omitempty"`
	Last          *AggregateWindowEdge `json:"last,omitempty"`
}

var windowDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func windowThreshold(text string) (*big.Rat, bool) {
	if len(text) < 1 || len(text) > 80 || !windowDecimal.MatchString(text) {
		return nil, false
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(number, 0) || math.IsNaN(number) {
		return nil, false
	}
	if _, exponent, ok := strings.Cut(strings.ToLower(text), "e"); ok {
		n, err := strconv.Atoi(exponent)
		if err != nil || n < -324 || n > 308 {
			return nil, false
		}
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok || number == 0 && value.Sign() != 0 {
		return nil, false
	}
	return value, true
}

func windowTime(value reflect.Value) (time.Time, bool, bool) {
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return time.Time{}, false, true
		}
		value = value.Elem()
	}
	switch instant := value.Interface().(type) {
	case time.Time:
		return instant, true, true
	default:
		return time.Time{}, false, false
	}
}

func (s *Store) AggregateWindow(et *Type, q AggregateQuery, rows []reflect.Value) (Aggregate, *platform.Error) {
	invalid := func(message string) (Aggregate, *platform.Error) {
		return Aggregate{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, Message: message}
	}
	w := q.Window
	when, hasTime := et.info.Field(w.TimeField)
	field, hasField := et.info.Field(w.Field)
	threshold, valid := windowThreshold(w.Threshold)
	if !hasTime || when.Type != "datetime" || !hasField || !slices.Contains([]string{"integer", "decimal", "float"}, field.Type) || w.Rows < 1 || w.Rows > AggregateWindowMaxRows || !valid || len(q.Groups) > 0 || len(q.Measures) > 0 || q.Histogram != nil || q.MaxRows != 0 {
		return invalid("Window statistics need readable event time and numeric fields, a bounded row count and decimal threshold; other aggregate modes cannot be mixed.")
	}
	type timedRow struct {
		value reflect.Value
		at    time.Time
		id    string
	}
	timed := make([]timedRow, 0, len(rows))
	out := &AggregateWindowResult{TimeField: w.TimeField, Field: w.Field, RequestedRows: w.Rows, Threshold: w.Threshold, Generation: strconv.FormatUint(s.generation, 10), Total: len(rows)}
	for _, row := range rows {
		at, hasTime, valid := windowTime(row.FieldByIndex(when.Index))
		if !valid {
			return invalid("The original event time has an incompatible runtime type.")
		}
		if !hasTime {
			out.MissingTime++
			continue
		}
		timed = append(timed, timedRow{row, at, Header(row).ID})
	}
	slices.SortFunc(timed, func(a, b timedRow) int {
		if a.at.Before(b.at) {
			return 1
		}
		if a.at.After(b.at) {
			return -1
		}
		return strings.Compare(a.id, b.id)
	})
	out.Timed = len(timed)
	timed = timed[:min(len(timed), w.Rows)]
	out.Count = len(timed)
	edge := func(row timedRow) *AggregateWindowEdge {
		record := Header(row.value)
		return &AggregateWindowEdge{ID: record.ID, Revision: record.Revision, Time: row.at}
	}
	if len(timed) > 0 {
		out.First = edge(timed[0])
		out.Last = edge(timed[len(timed)-1])
	}
	sum := new(big.Rat)
	var minimum, maximum *big.Rat
	safe := new(big.Rat).SetInt64(9007199254740991)
	for _, row := range timed {
		value, valid := histogramNumber(row.value.FieldByIndex(field.Index))
		if !valid {
			return invalid("The original numeric window has an incompatible or non-finite value.")
		}
		if value == nil {
			out.Missing++
			continue
		}
		if field.Type == "integer" && (!value.IsInt() || new(big.Rat).Abs(value).Cmp(safe) > 0) {
			return invalid("Window integer values exceed the exact JSON number range.")
		}
		out.Valid++
		if value.Cmp(threshold) > 0 {
			out.Above++
		}
		sum.Add(sum, value)
		if minimum == nil || value.Cmp(minimum) < 0 {
			minimum = value
		}
		if maximum == nil || value.Cmp(maximum) > 0 {
			maximum = value
		}
	}
	if out.Valid > 0 {
		mean := new(big.Rat).Quo(sum, new(big.Rat).SetInt64(int64(out.Valid)))
		low, _ := minimum.Float64()
		avg, _ := mean.Float64()
		high, _ := maximum.Float64()
		if math.IsInf(low, 0) || math.IsInf(avg, 0) || math.IsInf(high, 0) || math.IsNaN(avg) {
			return invalid("Window statistics cannot be represented as finite JSON numbers.")
		}
		out.Min = &low
		out.Mean = &avg
		out.Max = &high
	}
	return Aggregate{Window: out, Columns: []Column{}, Rows: []map[string]any{}}, nil
}

func BusinessField(info platform.RecordTypeInfo, value reflect.Value, name string) string {
	field, ok := info.Field(name)
	if !ok {
		return ""
	}
	v := value.FieldByIndex(field.Index)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	if v.Type() == reflect.TypeFor[time.Time]() {
		return v.Interface().(time.Time).Format(time.RFC3339Nano)
	}
	return fmt.Sprint(v.Interface())
}

func (s *Store) EffectivePredicate(et *Type, q platform.Query) (func(reflect.Value) bool, *platform.Error) {
	v := et.info.Versioning
	if q.BusinessTime != nil && q.BusinessTime.All && q.BusinessTime.At != "" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Business time selects either an instant or all versions")
	}
	if v == nil || q.BusinessTime != nil && q.BusinessTime.All {
		return nil, nil
	}
	if q.BusinessTime == nil || q.BusinessTime.At == "" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Business time must be captured before reading versioned data")
	}
	info := s.types[et.info.Type].Info()
	field, _ := info.Field(v.ValidFrom)
	if _, err := ruleprotocol.EffectiveAt(field.Type, q.BusinessTime.At, "", q.BusinessTime.At); err != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	return func(value reflect.Value) bool {
		active, err := ruleprotocol.EffectiveAt(field.Type, BusinessField(info, value, v.ValidFrom), BusinessField(info, value, v.ValidUntil), q.BusinessTime.At)
		return err == nil && active
	}, nil
}
