// SPDX-FileCopyrightText: 2026 许强 (Xu Qiang)
// SPDX-License-Identifier: LicenseRef-Xirang-Free-Use-1.0

package records

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	pgx "github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	persistence "platformserver/kernel/store"
	"platformserver/platform"
)

var unsafe = regexp.MustCompile(`[^a-z0-9_]+`)

func ident(parts ...string) string {
	return unsafe.ReplaceAllString(strings.ToLower(strings.Join(parts, "_")), "_")
}

func ProjectionSchema(tenant string) string { return ident("tenant", tenant) }
func ReaderRole(tenant string) string       { return ident("tenant", tenant, "reader") }
func tableOf(typ string) string             { return ident(typ) }
func q(parts ...string) string              { return pgx.Identifier(parts).Sanitize() }

type column struct {
	name, sqlType string
	value         func(reflect.Value, string) any
}

func toPGNumeric(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var n pgtype.Numeric
	if err := n.Scan(s); err != nil {
		return nil
	}
	return n
}

func projectInt64(v reflect.Value) any {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u := v.Uint()
		if u <= math.MaxInt64 {
			return int64(u)
		}
	}
	return nil
}

func projectDecimalNumeric(v reflect.Value) any {
	if v.Type() == decimalType {
		return toPGNumeric(v.Interface().(platform.Decimal).String())
	}
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return toPGNumeric(strconv.FormatFloat(f, 'g', -1, 64))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return toPGNumeric(strconv.FormatInt(v.Int(), 10))
	}
	return nil
}

func projectFloat64(v reflect.Value) any {
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return f
	}
	return nil
}

func isProtectedProjectionField(f platform.FieldInfo) bool {
	return f.Internal || len(f.Read) > 0 || f.Markings != nil
}

func protectedLineSubfields(f platform.FieldInfo) map[string]bool {
	if f.Type != "lines" || len(f.Fields) == 0 {
		return nil
	}
	var drop map[string]bool
	for _, sub := range f.Fields {
		if isProtectedProjectionField(sub) {
			if drop == nil {
				drop = map[string]bool{}
			}
			drop[sub.Name] = true
		}
	}
	return drop
}

func scrubLinesJSON(raw []byte, drop map[string]bool) []byte {
	if len(drop) == 0 || len(raw) == 0 {
		return raw
	}
	var items []map[string]json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return raw
	}
	for i := range items {
		for k := range drop {
			delete(items[i], k)
		}
	}
	out, err := json.Marshal(items)
	if err != nil {
		return raw
	}
	return out
}

func allowedHistoryFields(info platform.RecordTypeInfo) (allowed map[string]platform.FieldInfo, names []string, hasProtectedLineSubfields bool) {
	allowed = make(map[string]platform.FieldInfo, len(info.Fields))
	names = []string{"archived"}
	for _, f := range info.Fields {
		if isProtectedProjectionField(f) {
			continue
		}
		allowed[f.Name] = f
		names = append(names, f.Name)
		if len(protectedLineSubfields(f)) > 0 {
			hasProtectedLineSubfields = true
		}
	}
	slices.Sort(names)
	return allowed, names, hasProtectedLineSubfields
}

func scrubHistoryChanges(changes []RecordChange, allowed map[string]platform.FieldInfo) []RecordChange {
	out := make([]RecordChange, 0, len(changes))
	for _, c := range changes {
		filtered := make([]FieldChange, 0, len(c.Fields))
		for _, fc := range c.Fields {
			if fc.Field == "archived" {
				filtered = append(filtered, fc)
				continue
			}
			f, ok := allowed[fc.Field]
			if !ok {
				continue
			}
			if drop := protectedLineSubfields(f); len(drop) > 0 {
				if len(fc.Before) > 0 {
					fc.Before = scrubLinesJSON(fc.Before, drop)
				}
				if len(fc.After) > 0 {
					fc.After = scrubLinesJSON(fc.After, drop)
				}
				if len(fc.Before) > 0 && len(fc.After) > 0 && bytes.Equal(fc.Before, fc.After) {
					continue
				}
			}
			filtered = append(filtered, fc)
		}
		c.Fields = filtered
		out = append(out, c)
	}
	return out
}

func columns(info platform.RecordTypeInfo, isReversed func(string) bool) []column {
	stamp := func(created bool) func(reflect.Value) platform.Stamp {
		return func(v reflect.Value) platform.Stamp {
			if created {
				return Header(v).Created
			}
			return Header(v).Changed
		}
	}
	at := func(s func(reflect.Value) platform.Stamp) func(reflect.Value, string) any {
		return func(v reflect.Value, _ string) any {
			if t := s(v).At; !t.IsZero() {
				return t
			}
			return nil
		}
	}
	out := []column{
		{"id", "text primary key", func(v reflect.Value, id string) any {
			if h := Header(v).ID; h != "" {
				return h
			}
			return id
		}},
		{"revision", "bigint", func(v reflect.Value, _ string) any { return Header(v).Revision }},
		{"created_at", "timestamptz", at(stamp(true))},
		{"created_by", "text", func(v reflect.Value, _ string) any { return Header(v).Created.By }},
		{"changed_at", "timestamptz", at(stamp(false))},
		{"changed_by", "text", func(v reflect.Value, _ string) any { return Header(v).Changed.By }},
		{"archived", "boolean", func(v reflect.Value, _ string) any { return Header(v).Archived }},
	}
	out = slices.DeleteFunc(out, func(c column) bool {
		return slices.ContainsFunc(info.Fields, func(f platform.FieldInfo) bool { return ident(f.Name) == c.name })
	})
	for _, f := range info.Fields {
		if isProtectedProjectionField(f) {
			continue
		}
		fi := f
		read := func(project func(reflect.Value) any) func(reflect.Value, string) any {
			return func(row reflect.Value, _ string) any {
				value := FieldValue(row, fi.Index)
				if !value.IsValid() {
					return nil
				}
				return project(value)
			}
		}
		name := ident(f.Name)
		switch f.Type {
		case "money":
			out = append(out,
				column{name + "_amount", "numeric", read(func(v reflect.Value) any {
					return toPGNumeric(strconv.FormatInt(v.Interface().(platform.Money).Amount, 10))
				})},
				column{name + "_currency", "text", read(func(v reflect.Value) any {
					return v.Interface().(platform.Money).Currency
				})})
		case "quantity":
			out = append(out,
				column{name + "_amount", "text", read(func(v reflect.Value) any { return v.Interface().(platform.Quantity).Amount })},
				column{name + "_unit", "text", read(func(v reflect.Value) any { return v.Interface().(platform.Quantity).Unit })},
				column{name + "_dimension", "text", read(func(v reflect.Value) any { return v.Interface().(platform.Quantity).Dimension })},
				column{name + "_base_amount", "text", read(func(v reflect.Value) any { return v.Interface().(platform.Quantity).BaseAmount })},
				column{name + "_base_unit", "text", read(func(v reflect.Value) any { return v.Interface().(platform.Quantity).BaseUnit })})
		case "integer":
			out = append(out, column{name, "bigint", read(projectInt64)})
		case "decimal":
			out = append(out, column{name, "numeric", read(projectDecimalNumeric)})
		case "float":
			out = append(out, column{name, "double precision", read(projectFloat64)})
		case "boolean":
			if info.Ledger != nil && f.Name == "reversed" {
				out = append(out, column{name, "boolean", func(row reflect.Value, id string) any {
					if isReversed != nil {
						return isReversed(id)
					}
					v := FieldValue(row, fi.Index)
					return v.IsValid() && v.Bool()
				}})
			} else {
				out = append(out, column{name, "boolean", read(func(v reflect.Value) any { return v.Bool() })})
			}
		case "date":
			out = append(out, column{name, "date", read(func(v reflect.Value) any {
				if t, err := time.Parse(time.DateOnly, v.String()); err == nil {
					return t
				}
				return nil
			})})
		case "datetime":
			out = append(out, column{name, "timestamptz", read(func(v reflect.Value) any {
				if t, _ := v.Interface().(time.Time); !t.IsZero() {
					return t
				}
				return nil
			})})
		case "references", "tags":
			out = append(out, column{name, "text[]", read(func(v reflect.Value) any {
				list := make([]string, v.Len())
				for i := range v.Len() {
					list[i] = v.Index(i).String()
				}
				return list
			})})
		case "lines":
			drop := protectedLineSubfields(f)
			out = append(out, column{name, "jsonb", read(func(v reflect.Value) any {
				raw, _ := json.Marshal(v.Interface())
				return scrubLinesJSON(raw, drop)
			})})
		default:
			out = append(out, column{name, "text", read(func(v reflect.Value) any { return fmt.Sprint(v.Interface()) })})
		}
	}
	return out
}

func projectedShapeDigest(info platform.RecordTypeInfo) string {
	cols := columns(info, nil)
	type shapeSpec struct {
		Type        string              `json:"type"`
		BalanceOf   string              `json:"balanceOf,omitempty"`
		Ledger      bool                `json:"ledger,omitempty"`
		Cols        [][2]string         `json:"cols"`
		AllowedHist []string            `json:"allowedHist"`
		LineDrops   map[string][]string `json:"lineDrops,omitempty"`
	}
	spec := shapeSpec{
		Type:      info.Type,
		BalanceOf: info.BalanceOf,
		Ledger:    info.Ledger != nil,
		Cols:      make([][2]string, len(cols)),
	}
	for i, c := range cols {
		spec.Cols[i] = [2]string{c.name, c.sqlType}
	}
	_, spec.AllowedHist, _ = allowedHistoryFields(info)
	for _, f := range info.Fields {
		if isProtectedProjectionField(f) {
			continue
		}
		if drop := protectedLineSubfields(f); len(drop) > 0 {
			if spec.LineDrops == nil {
				spec.LineDrops = map[string][]string{}
			}
			keys := slices.Collect(maps.Keys(drop))
			slices.Sort(keys)
			spec.LineDrops[f.Name] = keys
		}
	}
	raw, _ := json.Marshal(spec)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func createProjectedTablesSQL(schema string, info platform.RecordTypeInfo) (string, []column) {
	cols := columns(info, nil)
	defs := make([]string, len(cols))
	for i, c := range cols {
		defs[i] = q(c.name) + " " + c.sqlType
	}
	table := tableOf(info.Type)
	sql := fmt.Sprintf(`create table if not exists %s (%s);
		create table if not exists %s (record_id text not null, seq integer not null, change text not null, schema text not null, "by" text not null,
			at timestamptz not null, fields jsonb not null, primary key (record_id, seq))`,
		q(schema, table), strings.Join(defs, ", "), q(schema, table+"_changes"))
	return sql, cols
}

func decodeStateCurrentValue(info platform.RecordTypeInfo, release, id string, current persistence.StateCurrent) (reflect.Value, bool, error) {
	if len(current.Image) == 0 {
		return reflect.Value{}, false, nil
	}
	var image Image
	if err := json.Unmarshal(current.Image, &image); err != nil {
		return reflect.Value{}, false, err
	}
	decoded, err := DecodeRowImage(info, image.Value, image.Projection, release, image.Format)
	if err != nil {
		return reflect.Value{}, false, err
	}
	value := reflect.New(info.Go).Elem()
	if err := json.Unmarshal(decoded, value.Addr().Interface()); err != nil {
		return reflect.Value{}, false, err
	}
	platform.ApplyFieldAliases(info, value)
	EmptyLists(value)
	if Header(value).ID == "" {
		Header(value).ID = id
	}
	return value, true, nil
}

func refreshDerivedBalanceStore(s *Store, balanceType string) error {
	s.Lock()
	defer s.Unlock()
	target := s.Type(balanceType)
	if target == nil || target.Info().BalanceOf == "" {
		return nil
	}
	if source := s.Type(target.Info().BalanceOf); source != nil {
		source.ledgerReady = false
	}
	return s.rebuildLedgerBalanceLocked(target)
}

func ledgerReversedLookup(s *Store, info platform.RecordTypeInfo) func(string) bool {
	if info.Ledger == nil {
		return nil
	}
	s.Lock()
	et := s.Type(info.Type)
	var reversed Index[string]
	if et != nil {
		et.ledgerReady = false
		_ = et.ensureLedger()
		reversed = et.ledgerImage.reversed
	}
	s.Unlock()
	return func(id string) bool {
		return reversed.Has(id)
	}
}

func sameProjectedSQLType(actual, desired string) bool {
	canon := func(s string) string {
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.ToLower(s)), "primary key"))
		if s == "timestamptz" {
			return "timestamp with time zone"
		}
		return s
	}
	return canon(actual) == canon(desired)
}

type memoryTableSnapshot struct {
	colNames []string
	rows     [][]any
	changes  [][]any
}

func snapshotMemoryTable(s *Store, info platform.RecordTypeInfo, isReversed func(string) bool) memoryTableSnapshot {
	cols := columns(info, isReversed)
	colNames := make([]string, len(cols))
	for i, c := range cols {
		colNames[i] = c.name
	}
	allowed, _, _ := allowedHistoryFields(info)
	var allRows [][]any
	var allChanges [][]any
	afterID := ""
	for {
		s.Lock()
		et := s.Type(info.Type)
		var ids []string
		var fetched map[string]*Row
		if et != nil {
			ids = et.Rows().IDs(afterID, projectionChunkSize)
			if len(ids) > 0 {
				fetched = et.Rows().GetBatch(ids)
			}
		}
		for _, id := range ids {
			r := fetched[id]
			if r == nil {
				continue
			}
			projected := make([]any, len(cols))
			for i, c := range cols {
				projected[i] = c.value(r.Value, id)
			}
			allRows = append(allRows, projected)
			for seq, h := range scrubHistoryChanges(r.HistoryAfter(0), allowed) {
				fields, _ := json.Marshal(h.Fields)
				allChanges = append(allChanges, []any{id, seq, h.Change, h.Schema, h.By, h.At, fields})
			}
		}
		s.Unlock()
		if len(ids) < projectionChunkSize {
			break
		}
		afterID = ids[len(ids)-1]
	}
	return memoryTableSnapshot{colNames: colNames, rows: allRows, changes: allChanges}
}

func copyMemoryTableSnapshot(ctx context.Context, tx pgx.Tx, schema, table string, snap memoryTableSnapshot) error {
	if len(snap.rows) > 0 {
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{schema, table}, snap.colNames, pgx.CopyFromRows(snap.rows)); err != nil {
			return err
		}
	}
	if len(snap.changes) > 0 {
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{schema, table + "_changes"}, changeColumnNames, pgx.CopyFromRows(snap.changes)); err != nil {
			return err
		}
	}
	return nil
}
