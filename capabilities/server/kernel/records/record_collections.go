package records

import (
	"fmt"
	"iter"
	"math"
	"math/big"
	"platformserver/platform"
	"reflect"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

type SortOrder struct {
	keys     []sortKey
	collator *collate.Collator
}

func (order SortOrder) Collate(lang string) SortOrder {
	if tag, err := language.Parse(lang); lang != "" && err == nil {
		order.collator = collate.New(tag)
	}
	return order
}

func CompileOrder(info platform.RecordTypeInfo, names []string) (SortOrder, error) {
	var order SortOrder
	for _, name := range names {
		bare := strings.TrimPrefix(name, "-")
		field, ok := info.Field(bare)
		if field.Provenance == "live" {
			return SortOrder{}, fmt.Errorf("live field %s cannot be sorted", bare)
		}
		if !ok && bare != "id" && bare != "created" && bare != "changed" {
			return SortOrder{}, fmt.Errorf("query sort field %s is unavailable", bare)
		}
		key := sortKey{field: field, desc: strings.HasPrefix(name, "-")}
		if !ok {
			key.stamp = bare
		}
		order.keys = append(order.keys, key)
	}
	return order, nil
}

func (order SortOrder) Keys(value reflect.Value) []any {
	return order.appendKeys(make([]any, 0, len(order.keys)+1), value)
}

func (order SortOrder) appendKeys(keys []any, value reflect.Value) []any {
	for _, key := range order.keys {
		of := key.Of(value)
		if text, ok := of.(string); ok && order.collator != nil && key.stamp == "" && (key.field.Type == "text" || key.field.Type == "longtext") {
			of = string(order.collator.KeyFromString(&collate.Buffer{}, text))
		}
		keys = append(keys, of)
	}
	return append(keys, Header(value).ID)
}

func (order SortOrder) Compare(a, b []any) int {
	for i := range a {
		c := CompareValues(a[i], b[i])
		if i < len(order.keys) && order.keys[i].desc {
			c = -c
		}
		if c != 0 {
			return c
		}
	}
	return 0
}

type SortedPage struct {
	order                      SortOrder
	offset, limit, keep, total int
	rows                       []sortedRow
	scratch                    []any
}

type sortedRow struct {
	value reflect.Value
	keys  []any
}

func (order SortOrder) Page(offset, limit int) *SortedPage {
	page := &SortedPage{order: order, offset: max(offset, 0), limit: limit}
	if limit > 0 {
		page.keep = int(^uint(0) >> 1)
		if page.offset <= page.keep-limit {
			page.keep = page.offset + limit
		}
	}
	return page
}

func (p *SortedPage) Add(value reflect.Value) {
	p.total++
	if p.keep == 0 {
		row := sortedRow{value: value, keys: p.order.Keys(value)}
		p.rows = append(p.rows, row)
		return
	}
	if len(p.rows) < p.keep {
		row := sortedRow{value: value, keys: p.order.Keys(value)}
		p.rows = append(p.rows, row)
		for i := len(p.rows) - 1; i > 0; {
			parent := (i - 1) / 2
			if p.order.Compare(p.rows[i].keys, p.rows[parent].keys) <= 0 {
				break
			}
			p.rows[i], p.rows[parent] = p.rows[parent], p.rows[i]
			i = parent
		}
		return
	}
	p.scratch = p.order.appendKeys(p.scratch[:0], value)
	if p.order.Compare(p.scratch, p.rows[0].keys) >= 0 {
		return
	}
	p.rows[0], p.scratch = sortedRow{value: value, keys: p.scratch}, p.rows[0].keys
	for i := 0; ; {
		child := i*2 + 1
		if child >= len(p.rows) {
			break
		}
		if right := child + 1; right < len(p.rows) && p.order.Compare(p.rows[right].keys, p.rows[child].keys) > 0 {
			child = right
		}
		if p.order.Compare(p.rows[child].keys, p.rows[i].keys) <= 0 {
			break
		}
		p.rows[i], p.rows[child] = p.rows[child], p.rows[i]
		i = child
	}
}

func (p *SortedPage) Result() ([]reflect.Value, int) {
	slices.SortFunc(p.rows, func(a, b sortedRow) int { return p.order.Compare(a.keys, b.keys) })
	start := min(p.offset, len(p.rows))
	end := len(p.rows)
	if p.limit > 0 {
		end = start + min(p.limit, end-start)
	}
	out := make([]reflect.Value, 0, end-start)
	for _, row := range p.rows[start:end] {
		out = append(out, row.value)
	}
	p.rows, p.scratch = nil, nil
	return out, p.total
}

func CompileSet(info platform.RecordTypeInfo, p platform.RecordSetPredicate, engines ...platform.RuleEngine) (Plan, error) {
	expr, err := DomainToExpr(info, p.Domain)
	if err != nil {
		return Plan{}, err
	}
	base, err := CompilePlan(info, expr, p.Search, engines...)
	if err != nil {
		return Plan{}, err
	}
	if p.Set == nil {
		return base, nil
	}
	left, err := CompileSet(info, *p.Set.Inputs[0], engines...)
	if err != nil {
		return Plan{}, err
	}
	right, err := CompileSet(info, *p.Set.Inputs[1], engines...)
	if err != nil {
		return Plan{}, err
	}
	switch p.Set.Op {
	case "union":
		return Intersect(base, Union(left, right)), nil
	case "intersect":
		return Intersect(base, left, right), nil
	case "subtract":
		return Intersect(base, Subtract(left, right)), nil
	}
	return Plan{}, fmt.Errorf("unsupported record set operation")
}

type sortKey struct {
	field platform.FieldInfo
	stamp string
	desc  bool
}

func (k sortKey) Of(v reflect.Value) any {
	switch k.stamp {
	case "id":
		return Header(v).ID
	case "created":
		return Header(v).Created.At
	case "changed":
		return Header(v).Changed.At
	}
	return Comparable(v.FieldByIndex(k.field.Index).Interface())
}

type comparableQuantity struct {
	dimension string
	num       *big.Int
	den       *big.Int
	raw       string
}

func (q comparableQuantity) String() string { return q.raw }

func Comparable(v any) any {
	if v != nil {
		rv := reflect.ValueOf(v)
		for rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				return nil
			}
			rv = rv.Elem()
		}
		v = rv.Interface()
	}
	switch x := v.(type) {
	case platform.Decimal:
		return x
	case platform.Money:
		return x.Amount
	case platform.Quantity:
		if x.IsZero() {
			return nil
		}
		base := strings.TrimSpace(x.BaseAmount)
		if base == "" {
			base = strings.TrimSpace(x.Amount)
		}
		raw := strings.TrimSpace(x.Amount + " " + x.Unit)
		if len(base) <= 128 {
			if r, ok := new(big.Rat).SetString(base); ok {
				return comparableQuantity{
					dimension: x.Dimension,
					num:       new(big.Int).Set(r.Num()),
					den:       new(big.Int).Set(r.Denom()),
					raw:       raw,
				}
			}
		}
		return comparableQuantity{dimension: x.Dimension, raw: raw}
	case time.Time:
		return x
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	}
	if v == nil {
		return nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint()
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	case reflect.String:
		return rv.String()
	}
	return fmt.Sprint(v)
}

func exactComparableRat(v any) (*big.Rat, bool) {
	switch x := v.(type) {
	case int64:
		return new(big.Rat).SetInt64(x), true
	case uint64:
		return new(big.Rat).SetUint64(x), true
	case platform.Decimal:
		return x.Rat(), true
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) {
			return new(big.Rat).SetFloat64(x), true
		}
	}
	return nil, false
}

func Searchable(v any) string {
	if v != nil {
		rv := reflect.ValueOf(v)
		for rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				return ""
			}
			rv = rv.Elem()
		}
		switch q := rv.Interface().(type) {
		case platform.Quantity:
			if q.IsZero() {
				return ""
			}
			return strings.TrimSpace(q.Amount + " " + q.Unit)
		}
	}
	x := Comparable(v)
	if x == nil {
		return ""
	}
	return fmt.Sprint(x)
}

func CompareValues(a, b any) int {
	if a == nil {
		if b == nil {
			return 0
		}
		return -1
	}
	if b == nil {
		return 1
	}
	switch x := a.(type) {
	case int64:
		if y, ok := b.(int64); ok {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			default:
				return 0
			}
		}
		if rb, ok := exactComparableRat(b); ok {
			return new(big.Rat).SetInt64(x).Cmp(rb)
		}
	case uint64:
		switch y := b.(type) {
		case uint64:
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			default:
				return 0
			}
		}
		if rb, ok := exactComparableRat(b); ok {
			return new(big.Rat).SetUint64(x).Cmp(rb)
		}
	case platform.Decimal:
		switch y := b.(type) {
		case platform.Decimal:
			return x.Cmp(y)
		}
		if rb, ok := exactComparableRat(b); ok {
			return x.Rat().Cmp(rb)
		}
	case comparableQuantity:
		switch y := b.(type) {
		case comparableQuantity:
			if x.dimension != y.dimension {
				return strings.Compare(x.dimension, y.dimension)
			}
			if x.num != nil && y.num != nil {
				lhs := new(big.Int).Mul(x.num, y.den)
				rhs := new(big.Int).Mul(y.num, x.den)
				return lhs.Cmp(rhs)
			}
			return strings.Compare(x.raw, y.raw)
		}
	case float64:
		y, ok := b.(float64)
		if ok {
			xNaN, yNaN := math.IsNaN(x), math.IsNaN(y)
			if xNaN || yNaN {
				if xNaN && yNaN {
					return 0
				}
				if xNaN {
					return -1
				}
				return 1
			}
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			default:
				return 0
			}
		}
		if !math.IsNaN(x) && !math.IsInf(x, 0) {
			if rb, ok := exactComparableRat(b); ok {
				return new(big.Rat).SetFloat64(x).Cmp(rb)
			}
		}
	case time.Time:
		switch y := b.(type) {
		case time.Time:
			return x.Compare(y)
		}
	case string:
		if y, ok := b.(string); ok {
			return strings.Compare(x, y)
		}
	}
	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}

type RowSource interface {
	Get(string) *Row
	GetBatch([]string) map[string]*Row
	IDs(after string, limit int) []string
	Count(overlay Index[*Row]) (int, bool)
}

type Rows struct {
	index  Index[*Row]
	source RowSource
	typ    string
	reads  *ReadSet
	store  *Store
}

func MemoryRows(index Index[*Row]) Rows { return Rows{index: index} }

func SourceRows(source RowSource) Rows { return Rows{source: source} }

func (r Rows) WithReads(typ string, reads *ReadSet) Rows {
	r.typ = typ
	r.reads = reads
	return r
}

func (r Rows) WithStore(store *Store) Rows {
	r.store = store
	return r
}

func (r Rows) Stored() int { return r.index.Len() }

func (r Rows) Sourced() bool { return r.source != nil }

func (r Rows) Rebind(source RowSource) Rows { r.source = source; return r }

func (r Rows) Get(id string) *Row {
	r.reads.ReadRow(r.typ, id)
	if row := r.index.Get(id); row != nil || r.index.Has(id) {
		return row
	}
	if r.source != nil {
		return r.source.Get(id)
	}
	return nil
}

func (r Rows) GetBatch(ids []string) map[string]*Row {
	r.reads.ReadRows(r.typ, ids)
	out := make(map[string]*Row, len(ids))
	var missing []string
	for _, id := range ids {
		if row := r.index.Get(id); row != nil || r.index.Has(id) {
			out[id] = row
		} else if r.source != nil {
			missing = append(missing, id)
		}
	}
	for batch := range slices.Chunk(missing, 256) {
		for id, row := range r.source.GetBatch(batch) {
			out[id] = row
		}
	}
	return out
}

func (r *Rows) Set(id string, row *Row) { r.index.Set(id, row) }

func (r *Rows) Remove(id string) {
	if r.source == nil {
		r.index.Remove(id)
	} else {
		r.index.Set(id, nil)
	}
}

func (r Rows) Has(id string) bool { return r.Get(id) != nil }

func (r Rows) All() iter.Seq2[string, *Row] {
	r.reads.ScanType(r.typ)
	if r.source == nil {
		return r.index.All()
	}
	return func(yield func(string, *Row) bool) {
		next, stop := iter.Pull2(r.index.All())
		defer stop()
		overlayID, overlayRow, hasOverlay := next()
		emitOverlay := func() bool {
			if overlayRow != nil && !yield(overlayID, overlayRow) {
				return false
			}
			overlayID, overlayRow, hasOverlay = next()
			return true
		}
		after := ""
		for {
			ids := r.source.IDs(after, 256)
			rows := r.GetBatch(ids)
			for _, id := range ids {
				for hasOverlay && overlayID < id {
					if !emitOverlay() {
						return
					}
				}
				if hasOverlay && overlayID == id {
					if !emitOverlay() {
						return
					}
					continue
				}
				if row := rows[id]; row != nil && !yield(id, row) {
					return
				}
			}
			if len(ids) < 256 {
				break
			}
			after = ids[len(ids)-1]
		}
		for hasOverlay {
			if !emitOverlay() {
				return
			}
		}
	}
}

func (r Rows) Len() int {
	r.reads.ScanType(r.typ)
	if r.source == nil {
		return r.index.Len()
	}
	var countRoot *Store
	var countKey cachedRowCount
	var canCache bool
	if r.index.Len() == 0 && r.store != nil {
		var hit int
		var found bool
		countRoot, countKey, hit, found, canCache = r.store.lookupRowCount(r.typ)
		if found {
			return hit
		}
	}
	if n, counted := r.source.Count(r.index); counted {
		if canCache {
			countRoot.storeRowCount(r.typ, countKey, n)
		}
		return n
	}
	n := 0
	after := ""
	for {
		ids := r.source.IDs(after, 256)
		for _, id := range ids {
			if !r.index.Has(id) {
				n++
			}
		}
		if len(ids) < 256 {
			break
		}
		after = ids[len(ids)-1]
	}
	for _, row := range r.index.All() {
		if row != nil {
			n++
		}
	}
	return n
}

func (r Rows) Overlay() Index[*Row] { return r.index }

func (r Rows) IDs(after string, limit int) []string {
	if limit <= 0 {
		return nil
	}
	r.reads.ScanType(r.typ)
	if r.source == nil {
		var ids []string
		for id, row := range r.index.After(after) {
			if row != nil {
				ids = append(ids, id)
				if len(ids) == limit {
					break
				}
			}
		}
		return ids
	}
	ids := r.source.IDs(after, limit+r.index.Len())
	for id, row := range r.index.After(after) {
		if row != nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	out := ids[:0]
	for _, id := range ids {
		if r.index.Has(id) && r.index.Get(id) == nil {
			continue
		}
		out = append(out, id)
		if len(out) == limit {
			break
		}
	}
	return out
}
