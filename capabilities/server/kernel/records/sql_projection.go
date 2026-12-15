package records

import (
	"context"
	"encoding/json"
	"fmt"
	pgx "github.com/jackc/pgx/v5"
	"log"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"platformserver/platform"
)

type ReadRecords func(context.Context, func(*Store)) error

type SQLProjection struct {
	pool    *pgxpool.Pool
	tenant  string
	live    *Store
	read    ReadRecords
	schema  string
	mu      sync.Mutex
	dirty   map[string]map[string]bool
	history map[string]int
	shapes  map[string]reflect.Type
}

var unsafe = regexp.MustCompile(`[^a-z0-9_]+`)

func ident(parts ...string) string {
	return unsafe.ReplaceAllString(strings.ToLower(strings.Join(parts, "_")), "_")
}

func ProjectionSchema(tenant string) string { return ident("tenant", tenant) }
func ReaderRole(tenant string) string       { return ident("tenant", tenant, "reader") }

type column struct {
	name, sqlType string
	value         func(reflect.Value) any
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

func projectDecimalText(v reflect.Value) any {
	if v.Type() == decimalType {
		return v.Interface().(platform.Decimal).String()
	}
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		return strconv.FormatFloat(f, 'g', -1, 64)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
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

func columns(info platform.RecordTypeInfo) []column {
	stamp := func(created bool) func(reflect.Value) platform.Stamp {
		return func(v reflect.Value) platform.Stamp {
			if created {
				return Header(v).Created
			}
			return Header(v).Changed
		}
	}
	at := func(s func(reflect.Value) platform.Stamp) func(reflect.Value) any {
		return func(v reflect.Value) any {
			if t := s(v).At; !t.IsZero() {
				return t
			}
			return nil
		}
	}
	out := []column{
		{"id", "text primary key", func(v reflect.Value) any { return Header(v).ID }},
		{"revision", "bigint", func(v reflect.Value) any { return Header(v).Revision }},
		{"created_at", "timestamptz", at(stamp(true))},
		{"created_by", "text", func(v reflect.Value) any { return Header(v).Created.By }},
		{"changed_at", "timestamptz", at(stamp(false))},
		{"changed_by", "text", func(v reflect.Value) any { return Header(v).Changed.By }},
		{"archived", "boolean", func(v reflect.Value) any { return Header(v).Archived }},
	}
	out = slices.DeleteFunc(out, func(c column) bool {
		return slices.ContainsFunc(info.Fields, func(f platform.FieldInfo) bool { return ident(f.Name) == c.name })
	})
	for _, f := range info.Fields {
		if len(f.Read) > 0 || f.Markings != nil {
			continue
		}
		read := func(project func(reflect.Value) any) func(reflect.Value) any {
			return func(row reflect.Value) any {
				value := FieldValue(row, f.Index)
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
				column{name + "_amount", "numeric", read(func(v reflect.Value) any { return strconv.FormatInt(v.Interface().(platform.Money).Amount, 10) })},
				column{name + "_currency", "text", read(func(v reflect.Value) any { return v.Interface().(platform.Money).Currency })})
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
			out = append(out, column{name, "numeric", read(projectDecimalText)})
		case "float":
			out = append(out, column{name, "double precision", read(projectFloat64)})
		case "boolean":
			out = append(out, column{name, "boolean", read(func(v reflect.Value) any { return v.Bool() })})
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
				list := []string{}
				for i := range v.Len() {
					list = append(list, v.Index(i).String())
				}
				return list
			})})
		case "lines":
			out = append(out, column{name, "jsonb", read(func(v reflect.Value) any { raw, _ := json.Marshal(v.Interface()); return raw })})
		default:
			out = append(out, column{name, "text", read(func(v reflect.Value) any { return fmt.Sprint(v.Interface()) })})
		}
	}
	return out
}

func tableOf(typ string) string { return ident(typ) }

func q(parts ...string) string { return pgx.Identifier(parts).Sanitize() }

func ProjectSQL(ctx context.Context, pool *pgxpool.Pool, tenant string, live *Store, read ReadRecords) (*SQLProjection, error) {
	p := &SQLProjection{pool: pool, tenant: tenant, live: live, read: read, schema: ProjectionSchema(tenant), dirty: map[string]map[string]bool{}, history: map[string]int{}}
	if err := p.refresh(ctx); err != nil {
		return nil, err
	}
	live.Lock()
	live.SetTouched(p.touch)
	live.Unlock()
	return p, nil
}

func (p *SQLProjection) refresh(ctx context.Context) error {
	s := p.live
	s.Lock()
	infos := []platform.RecordTypeInfo{}
	for _, et := range s.Types() {
		infos = append(infos, et.Info())
	}
	s.Unlock()
	slices.SortFunc(infos, func(a, b platform.RecordTypeInfo) int { return strings.Compare(a.Type, b.Type) })
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, fmt.Sprintf(`create schema if not exists %s`, p.schema)); err != nil {
		return err
	}
	history := map[string]int{}
	for _, info := range infos {
		cols := columns(info)
		defs := make([]string, len(cols))
		for i, c := range cols {
			defs[i] = q(c.name) + " " + c.sqlType
		}
		table := tableOf(info.Type)
		if _, err := tx.Exec(ctx, fmt.Sprintf(`create table if not exists %s (%s);
			create table if not exists %s (record_id text not null, seq integer not null, change text not null, schema text not null, "by" text not null,
				at timestamptz not null, fields jsonb not null, primary key (record_id, seq))`,
			q(p.schema, table), strings.Join(defs, ", "), q(p.schema, table+"_changes"))); err != nil {
			return err
		}
		for _, c := range cols {
			if c.name == "id" {
				continue
			}
			if _, err := tx.Exec(ctx, fmt.Sprintf(`alter table %s add column if not exists %s %s`, q(p.schema, table), q(c.name), c.sqlType)); err != nil {
				return err
			}
		}
		retained := map[string]column{}
		for _, c := range cols {
			retained[c.name] = c
		}
		attributes, err := tx.Query(ctx, `select attname, format_type(atttypid, atttypmod) from pg_attribute where attrelid=$1::regclass and attnum>0 and not attisdropped`, q(p.schema, table))
		if err != nil {
			return err
		}
		var removed []string
		type alteredCol struct{ name, sqlType string }
		var altered []alteredCol
		for attributes.Next() {
			var name, currentType string
			if err = attributes.Scan(&name, &currentType); err != nil {
				attributes.Close()
				return err
			}
			c, keep := retained[name]
			if !keep {
				removed = append(removed, name)
			} else if name != "id" && !sameProjectedSQLType(currentType, c.sqlType) {
				altered = append(altered, alteredCol{name: name, sqlType: c.sqlType})
			}
		}
		err = attributes.Err()
		attributes.Close()
		if err != nil {
			return err
		}
		for _, name := range removed {
			if _, err := tx.Exec(ctx, fmt.Sprintf(`alter table %s drop column %s`, q(p.schema, table), q(name))); err != nil {
				return err
			}
		}
		for _, ac := range altered {
			if _, err := tx.Exec(ctx, fmt.Sprintf(`alter table %s drop column %s, add column %s %s`, q(p.schema, table), q(ac.name), q(ac.name), ac.sqlType)); err != nil {
				return err
			}
		}
		var marked []string
		for _, field := range info.Fields {
			if field.Markings != nil {
				marked = append(marked, field.Name)
			}
		}
		if len(marked) > 0 {
			if _, err := tx.Exec(ctx, fmt.Sprintf(`update %s set fields = coalesce((
				select jsonb_agg(delta order by ord) from jsonb_array_elements(fields) with ordinality as entries(delta, ord)
				where delta->>'field' <> all($1::text[])), '[]'::jsonb)
				where exists (select from jsonb_array_elements(case when jsonb_typeof(fields) = 'array' then fields else '[]'::jsonb end)
				as entries(delta) where delta->>'field' = any($1::text[]))`,
				q(p.schema, table+"_changes")), marked); err != nil {
				return err
			}
		}
		existing, err := tx.Query(ctx, fmt.Sprintf(`select record_id, max(seq)+1 from %s group by record_id`, q(p.schema, table+"_changes")))
		if err != nil {
			return err
		}
		for existing.Next() {
			var id string
			var end int
			if err = existing.Scan(&id, &end); err != nil {
				existing.Close()
				return err
			}
			p.history[info.Type+"/"+id] = end
		}
		err = existing.Err()
		existing.Close()
		if err != nil {
			return err
		}
		rows, changes, ends, err := p.rows(ctx, info.Type, nil)
		if err != nil {
			return err
		}
		for ref, end := range ends {
			history[ref] = end
		}
		upsert, change := p.writeSQL(info)
		batch := &pgx.Batch{}
		for _, r := range rows {
			batch.Queue(upsert, r...)
		}
		for _, r := range changes {
			batch.Queue(change, r...)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}

	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	p.recordHistory(history)
	p.grant(ctx)
	p.shapes = make(map[string]reflect.Type, len(infos))
	for _, info := range infos {
		p.shapes[info.Type] = info.Go
	}
	return nil
}

func (p *SQLProjection) grant(ctx context.Context) {
	role := ReaderRole(p.tenant)
	if _, err := p.pool.Exec(ctx, fmt.Sprintf(`do $$ begin
			if not exists (select from pg_roles where rolname = '%s') then create role %s nologin; end if;
		end $$; grant usage on schema %s to %s; grant select on all tables in schema %s to %s`, role, role, p.schema, role, p.schema, role)); err != nil {
		log.Printf("projection %s: reader role: %v", p.tenant, err)
	}
}

func (p *SQLProjection) touch(typ, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dirty[typ] == nil {
		p.dirty[typ] = map[string]bool{}
	}
	p.dirty[typ][id] = true
}

type projectionRows struct {
	rows, changes [][]any
	ends          map[string]int
}

func (p *SQLProjection) rows(ctx context.Context, typ string, ids map[string]bool) ([][]any, [][]any, map[string]int, error) {
	var out projectionRows
	if err := p.read(ctx, func(s *Store) {
		out.rows, out.changes, out.ends = p.readRows(s, typ, ids)
	}); err != nil {
		return nil, nil, nil, err
	}
	return out.rows, out.changes, out.ends, nil
}

func (p *SQLProjection) readRows(s *Store, typ string, ids map[string]bool) (rows [][]any, changes [][]any, ends map[string]int) {
	p.mu.Lock()
	written := make(map[string]int, len(ids))
	if ids == nil {
		for ref, end := range p.history {
			prefix := typ + "/"
			if strings.HasPrefix(ref, prefix) {
				written[strings.TrimPrefix(ref, prefix)] = end
			}
		}
	}
	if ids != nil {
		for id := range ids {
			written[id] = p.history[typ+"/"+id]
		}
	}
	p.mu.Unlock()
	s.Lock()
	defer s.Unlock()
	et := s.Type(typ)
	info := et.Info()
	cols := columns(info)
	marked := slices.DeleteFunc(slices.Clone(info.Fields), func(field platform.FieldInfo) bool { return field.Markings == nil })
	ends = map[string]int{}
	take := func(id string, r *Row) {
		if r == nil {
			return
		}
		row := make([]any, len(cols))
		for i, c := range cols {
			row[i] = c.value(r.Value)
		}
		rows = append(rows, row)
		for offset, h := range MaskHistory(r.HistoryAfter(written[id]), marked) {
			seq := written[id] + offset
			fields, _ := json.Marshal(h.Fields)
			changes = append(changes, []any{id, seq, h.Change, h.Schema, h.By, h.At, fields})
		}
		ends[typ+"/"+id] = r.HistoryLength()
	}
	if ids == nil {
		for id, row := range et.Rows().All() {
			take(id, row)
		}
	} else {
		for id, row := range et.Rows().GetBatch(slices.Collect(maps.Keys(ids))) {
			take(id, row)
		}
	}
	return rows, changes, ends
}

func (p *SQLProjection) recordHistory(ends map[string]int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.history == nil {
		p.history = map[string]int{}
	}
	for ref, end := range ends {
		p.history[ref] = max(p.history[ref], end)
	}
}

func (p *SQLProjection) Flush(ctx context.Context) (err error) {
	s := p.live
	s.Lock()
	changed := s.TypeCount() != len(p.shapes)
	for typ, et := range s.Types() {
		if p.shapes[typ] != et.Info().Go {
			changed = true
			break
		}
	}
	s.Unlock()
	if changed {
		if err := p.refresh(ctx); err != nil {
			return err
		}
	}
	p.mu.Lock()
	dirty := p.dirty
	p.dirty = map[string]map[string]bool{}
	p.mu.Unlock()
	if len(dirty) == 0 {
		return nil
	}
	defer func() {
		if err == nil {
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		for typ, ids := range dirty {
			if p.dirty[typ] == nil {
				p.dirty[typ] = map[string]bool{}
			}
			for id := range ids {
				p.dirty[typ][id] = true
			}
		}
	}()
	batch := &pgx.Batch{}
	history := map[string]int{}
	for typ, ids := range dirty {
		s := p.live
		s.Lock()
		info := s.Type(typ).Info()
		s.Unlock()
		upsert, change := p.writeSQL(info)
		rows, changes, ends, readErr := p.rows(ctx, typ, ids)
		if readErr != nil {
			return readErr
		}
		for ref, end := range ends {
			history[ref] = end
		}
		for _, r := range rows {
			batch.Queue(upsert, r...)
		}
		for _, c := range changes {
			batch.Queue(change, c...)
		}
	}
	if err := p.pool.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	p.recordHistory(history)
	return nil
}

func (p *SQLProjection) writeSQL(info platform.RecordTypeInfo) (string, string) {
	cols := columns(info)
	names, params, updates := make([]string, len(cols)), make([]string, len(cols)), []string{}
	for i, c := range cols {
		names[i], params[i] = q(c.name), fmt.Sprintf("$%d", i+1)
		if c.name != "id" {
			updates = append(updates, q(c.name)+" = excluded."+q(c.name))
		}
	}
	table := tableOf(info.Type)
	upsert := fmt.Sprintf(`insert into %s (%s) values (%s) on conflict (id) do update set %s`, q(p.schema, table), strings.Join(names, ", "), strings.Join(params, ", "), strings.Join(updates, ", "))
	change := fmt.Sprintf(`insert into %s (record_id, seq, change, schema, "by", at, fields) values ($1,$2,$3,$4,$5,$6,$7) on conflict do nothing`, q(p.schema, table+"_changes"))
	return upsert, change
}

func sameProjectedSQLType(actual, desired string) bool {
	canon := func(s string) string {
		s = strings.TrimSpace(strings.ToLower(s))
		if s == "timestamptz" {
			return "timestamp with time zone"
		}
		return s
	}
	return canon(actual) == canon(desired)
}
