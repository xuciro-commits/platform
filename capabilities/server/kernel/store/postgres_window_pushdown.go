package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type sqlBuilder struct {
	args  []any
	texts map[string]string
}

func (b *sqlBuilder) arg(v any) string {
	b.args = append(b.args, v)
	return fmt.Sprintf("$%d", len(b.args))
}

func (b *sqlBuilder) textArg(s string) string {
	if ref, ok := b.texts[s]; ok {
		return ref
	}
	if b.texts == nil {
		b.texts = map[string]string{}
	}
	ref := b.arg(s)
	b.texts[s] = ref
	return ref
}

func isSafeSQLKeyLiteral(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func (b *sqlBuilder) jsonbLiteralOrArg(raw []byte) string {
	s := string(raw)
	if !strings.ContainsAny(s, "'\\") {
		return "'" + s + "'::jsonb"
	}
	return b.arg(raw) + "::jsonb"
}

func (b *sqlBuilder) containsJSON(path []string, leaf any, inNot bool) string {
	if !inNot && len(path) >= 2 && path[0] == "value" {
		var obj any = leaf
		for i := len(path) - 1; i >= 1; i-- {
			obj = map[string]any{path[i]: obj}
		}
		raw, _ := json.Marshal(obj)
		return fmt.Sprintf("((query -> 'value') @> %s)", b.jsonbLiteralOrArg(raw))
	}
	var obj any = leaf
	for i := len(path) - 1; i >= 0; i-- {
		obj = map[string]any{path[i]: obj}
	}
	raw, _ := json.Marshal(obj)
	return fmt.Sprintf("coalesce(query @> %s, false)", b.jsonbLiteralOrArg(raw))
}

func impliesNonEmptyText(p StatePredicate) ([]string, bool) {
	if p.Kind != "text" || p.Nullable || p.EmptyIsNull || len(p.Path) == 0 {
		return nil, false
	}
	switch p.Op {
	case "=":
		if len(p.Values) == 1 && p.Values[0] != "" {
			return p.Path, true
		}
	case ">":
		if len(p.Values) == 1 {
			return p.Path, true
		}
	case ">=":
		if len(p.Values) == 1 && p.Values[0] != "" {
			return p.Path, true
		}
	case "in":
		if len(p.Values) > 0 && !slices.Contains(p.Values, "") {
			return p.Path, true
		}
	}
	return nil, false
}

func isNonEmptyTextCheck(p StatePredicate, path []string) bool {
	if p.Op == "!=" && p.Kind == "text" && !p.Nullable && !p.EmptyIsNull && len(p.Values) == 1 && p.Values[0] == "" {
		return slices.Equal(p.Path, path)
	}
	if p.Op == "not" && len(p.Args) == 1 {
		c := p.Args[0]
		if c.Op == "=" && c.Kind == "text" && !c.Nullable && !c.EmptyIsNull && len(c.Values) == 1 && c.Values[0] == "" {
			return slices.Equal(c.Path, path)
		}
	}
	return false
}

func simplifyPredicate(p StatePredicate) (StatePredicate, error) {
	switch p.Op {
	case "", "true":
		return StatePredicate{Op: "true"}, nil
	case "false":
		return StatePredicate{Op: "false"}, nil
	case "and", "or":
		kept := make([]StatePredicate, 0, len(p.Args))
		shortCircuit := false
		for _, child := range p.Args {
			c, err := simplifyPredicate(child)
			if err != nil {
				return StatePredicate{}, err
			}
			if p.Op == "and" {
				if c.Op == "false" {
					shortCircuit = true
					continue
				}
				if c.Op == "true" {
					continue
				}
			} else {
				if c.Op == "true" {
					shortCircuit = true
					continue
				}
				if c.Op == "false" {
					continue
				}
			}
			if c.Op == p.Op {
				kept = append(kept, c.Args...)
			} else {
				kept = append(kept, c)
			}
		}
		if shortCircuit {
			if p.Op == "and" {
				return StatePredicate{Op: "false"}, nil
			}
			return StatePredicate{Op: "true"}, nil
		}
		if p.Op == "and" && len(kept) > 1 {
			var nonEmptyPaths [][]string
			for _, item := range kept {
				if path, ok := impliesNonEmptyText(item); ok {
					nonEmptyPaths = append(nonEmptyPaths, path)
				}
			}
			if len(nonEmptyPaths) > 0 {
				kept = slices.DeleteFunc(kept, func(item StatePredicate) bool {
					for _, path := range nonEmptyPaths {
						if isNonEmptyTextCheck(item, path) {
							return true
						}
					}
					return false
				})
			}
		}
		if len(kept) == 0 {
			if p.Op == "and" {
				return StatePredicate{Op: "true"}, nil
			}
			return StatePredicate{Op: "false"}, nil
		}
		if len(kept) == 1 {
			return kept[0], nil
		}
		return StatePredicate{Op: p.Op, Args: kept}, nil
	case "not":
		if len(p.Args) != 1 {
			return StatePredicate{}, fmt.Errorf("state not predicate requires 1 argument")
		}
		c, err := simplifyPredicate(p.Args[0])
		if err != nil {
			return StatePredicate{}, err
		}
		if c.Op == "true" {
			return StatePredicate{Op: "false"}, nil
		}
		if c.Op == "false" {
			return StatePredicate{Op: "true"}, nil
		}
		if c.Op == "not" && len(c.Args) == 1 {
			return c.Args[0], nil
		}
		return StatePredicate{Op: "not", Args: []StatePredicate{c}}, nil
	case "overlaps":
		if p.Kind != "list" || len(p.Path) == 0 {
			return StatePredicate{}, fmt.Errorf("invalid state overlaps predicate")
		}
		if len(p.Values) == 0 {
			return StatePredicate{Op: "false"}, nil
		}
		return p, nil
	case "in":
		if len(p.Values) == 0 {
			return StatePredicate{Op: "false"}, nil
		}
		if p.Kind == "list" && (len(p.Values) != 1 || len(p.Path) == 0) {
			return StatePredicate{}, fmt.Errorf("invalid state list membership predicate")
		}
		return p, nil
	case "is-null", "is-not-null", "=", "!=", "<", "<=", ">", ">=":
		return p, nil
	default:
		return StatePredicate{}, fmt.Errorf("unsupported state predicate op %q", p.Op)
	}
}

func isGINIndexable(p StatePredicate, inNot bool) bool {
	if inNot {
		return false
	}
	switch p.Op {
	case "", "true":
		return true
	case "false":
		return false
	case "=":
		return p.Kind == "text" && len(p.Path) >= 2 && p.Path[0] == "value" && len(p.Values) == 1 && p.Values[0] != ""
	case "in":
		return p.Kind == "list" && len(p.Values) == 1 && len(p.Path) > 0
	case "overlaps":
		return p.Kind == "list" && len(p.Values) > 0 && len(p.Path) > 0
	case "and":
		for _, child := range p.Args {
			if isGINIndexable(child, false) {
				return true
			}
		}
		return false
	case "or":
		if len(p.Args) == 0 {
			return false
		}
		for _, child := range p.Args {
			if !isGINIndexable(child, false) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func (b *sqlBuilder) scalarExpr(path []string, kind string, nullable, emptyIsNull bool) (string, error) {
	if len(path) == 1 && path[0] == "id" {
		if kind != "text" {
			return "", fmt.Errorf("id only supports text scalar expression")
		}
		return "id", nil
	}
	if len(path) == 0 {
		return "", fmt.Errorf("empty state scalar path")
	}
	var rawText string
	if len(path) == 2 && path[0] == "value" {
		if isSafeSQLKeyLiteral(path[1]) {
			rawText = fmt.Sprintf("(_v.v ->> '%s')", path[1])
		} else {
			rawText = fmt.Sprintf("(_v.v ->> %s::text)", b.textArg(path[1]))
		}
	} else if len(path) == 3 && path[0] == "value" && isSafeSQLKeyLiteral(path[1]) && isSafeSQLKeyLiteral(path[2]) {
		rawText = fmt.Sprintf("jsonb_extract_path_text(_v.v, '%s', '%s')", path[1], path[2])
	} else if len(path) > 2 && path[0] == "value" {
		rawText = fmt.Sprintf("(_v.v #>> %s::text[])", b.arg(path[1:]))
	} else {
		rawText = fmt.Sprintf("(query #>> %s::text[])", b.arg(path))
	}
	switch kind {
	case "text":
		if emptyIsNull {
			return fmt.Sprintf("nullif(%s, '')", rawText), nil
		}
		if nullable {
			return rawText, nil
		}
		return fmt.Sprintf("coalesce(%s, '')", rawText), nil
	case "number":
		cast := fmt.Sprintf("(%s)::double precision", rawText)
		if nullable {
			return cast, nil
		}
		return fmt.Sprintf("coalesce(%s, 0::double precision)", cast), nil
	case "decimal":
		cast := fmt.Sprintf("(%s)::numeric", rawText)
		if nullable {
			return cast, nil
		}
		return fmt.Sprintf("coalesce(%s, 0::numeric)", cast), nil
	case "boolean":
		cast := fmt.Sprintf("(%s)::boolean", rawText)
		if nullable {
			return cast, nil
		}
		return fmt.Sprintf("coalesce(%s, false)", cast), nil
	case "time":
		if nullable {
			return fmt.Sprintf("(%s)::timestamptz", rawText), nil
		}
		return fmt.Sprintf("(coalesce(%s, '0001-01-01T00:00:00Z'))::timestamptz", rawText), nil
	default:
		return "", fmt.Errorf("unsupported state scalar kind %q", kind)
	}
}

func (b *sqlBuilder) literalExpr(kind, raw string) (string, error) {
	switch kind {
	case "text":
		return fmt.Sprintf("%s::text", b.textArg(raw)), nil
	case "number":
		return fmt.Sprintf("(%s::text)::double precision", b.arg(raw)), nil
	case "decimal":
		return fmt.Sprintf("(%s::text)::numeric", b.arg(raw)), nil
	case "boolean":
		return fmt.Sprintf("(%s::text)::boolean", b.arg(raw)), nil
	case "time":
		return fmt.Sprintf("(%s::text)::timestamptz", b.arg(raw)), nil
	default:
		return "", fmt.Errorf("unsupported state literal kind %q", kind)
	}
}

func wrapTwoValued(expr string, nullable bool) string {
	if !nullable {
		return "(" + expr + ")"
	}
	return "coalesce(" + expr + ", false)"
}

func (b *sqlBuilder) predicateSQL(p StatePredicate, inNot, allowGIN bool) (string, error) {
	switch p.Op {
	case "", "true":
		return "true", nil
	case "false":
		return "false", nil
	case "and", "or":
		if len(p.Args) == 0 {
			if p.Op == "and" {
				return "true", nil
			}
			return "false", nil
		}
		childAllowGIN := allowGIN
		if p.Op == "or" && allowGIN && !isGINIndexable(p, inNot) {
			childAllowGIN = false
		}
		parts := make([]string, 0, len(p.Args))
		for _, child := range p.Args {
			sql, err := b.predicateSQL(child, inNot, childAllowGIN)
			if err != nil {
				return "", err
			}
			parts = append(parts, sql)
		}
		if len(parts) == 1 {
			return parts[0], nil
		}
		return "(" + strings.Join(parts, " "+p.Op+" ") + ")", nil
	case "not":
		if len(p.Args) != 1 {
			return "", fmt.Errorf("state not predicate requires 1 argument")
		}
		child, err := b.predicateSQL(p.Args[0], !inNot, false)
		if err != nil {
			return "", err
		}
		return "(not " + child + ")", nil
	case "is-null", "is-not-null":
		lhs, err := b.scalarExpr(p.Path, p.Kind, p.Nullable, p.EmptyIsNull)
		if err != nil {
			return "", err
		}
		if p.Op == "is-null" {
			return "(" + lhs + " is null)", nil
		}
		return "(" + lhs + " is not null)", nil
	case "overlaps":
		if p.Kind != "list" || len(p.Path) == 0 {
			return "", fmt.Errorf("invalid state overlaps predicate")
		}
		if len(p.Values) == 0 {
			return "false", nil
		}
		choices := make([]string, 0, len(p.Values))
		for _, v := range p.Values {
			choices = append(choices, b.containsJSON(p.Path, []string{v}, inNot))
		}
		return "(" + strings.Join(choices, " or ") + ")", nil
	case "in":
		if len(p.Values) == 0 {
			return "false", nil
		}
		if p.Kind == "list" {
			if len(p.Values) != 1 || len(p.Path) == 0 {
				return "", fmt.Errorf("invalid state list membership predicate")
			}
			return b.containsJSON(p.Path, []string{p.Values[0]}, inNot), nil
		}
		lhs, err := b.scalarExpr(p.Path, p.Kind, p.Nullable, p.EmptyIsNull)
		if err != nil {
			return "", err
		}
		switch p.Kind {
		case "text":
			return wrapTwoValued(fmt.Sprintf("%s = any(%s::text[])", lhs, b.arg(p.Values)), p.Nullable || p.EmptyIsNull), nil
		case "number":
			return wrapTwoValued(fmt.Sprintf("%s = any((%s::text[])::double precision[])", lhs, b.arg(p.Values)), p.Nullable), nil
		case "decimal":
			return wrapTwoValued(fmt.Sprintf("%s = any((%s::text[])::numeric[])", lhs, b.arg(p.Values)), p.Nullable), nil
		case "boolean":
			return wrapTwoValued(fmt.Sprintf("%s = any((%s::text[])::boolean[])", lhs, b.arg(p.Values)), p.Nullable), nil
		case "time":
			return wrapTwoValued(fmt.Sprintf("%s = any((%s::text[])::timestamptz[])", lhs, b.arg(p.Values)), p.Nullable), nil
		default:
			return "", fmt.Errorf("unsupported state in kind %q", p.Kind)
		}
	case "=", "!=", "<", "<=", ">", ">=":
		if len(p.Values) != 1 {
			return "", fmt.Errorf("state comparison %s requires 1 value", p.Op)
		}
		if p.Op == "=" && allowGIN && !inNot && p.Kind == "text" && len(p.Path) >= 2 && p.Path[0] == "value" && p.Values[0] != "" {
			return b.containsJSON(p.Path, p.Values[0], false), nil
		}
		lhs, err := b.scalarExpr(p.Path, p.Kind, p.Nullable, p.EmptyIsNull)
		if err != nil {
			return "", err
		}
		rhs, err := b.literalExpr(p.Kind, p.Values[0])
		if err != nil {
			return "", err
		}
		sqlOp := p.Op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		if p.Kind == "text" && (p.Op == "<" || p.Op == "<=" || p.Op == ">" || p.Op == ">=") {
			lhs += ` collate "C"`
			rhs += ` collate "C"`
		}
		return wrapTwoValued(lhs+" "+sqlOp+" "+rhs, p.Nullable || p.EmptyIsNull), nil
	default:
		return "", fmt.Errorf("unsupported state predicate op %q", p.Op)
	}
}

func (b *sqlBuilder) sortExpr(s StateSort) (string, bool, error) {
	if s.Kind == "" || len(s.Path) == 0 || (len(s.Path) == 1 && s.Path[0] == "id") {
		return "id", true, nil
	}
	expr, err := b.scalarExpr(s.Path, s.Kind, s.Nullable, false)
	if err != nil {
		return "", false, err
	}
	if s.Kind == "text" {
		expr += ` collate "C"`
	}
	return expr, false, nil
}

func stateWindowPushed(ctx context.Context, db stateQueries, tenant, typ string, window StateWindow, snapshot *int64, includeRecords bool, knownTotal ...int) (StateWindowResult, error) {
	preTotal := -1
	if len(knownTotal) > 0 {
		preTotal = knownTotal[0]
	}
	if window.Limit < 0 {
		window.Limit = 0
	}
	flt := StatePredicate{Op: "true"}
	if window.Filter != nil {
		var err error
		flt, err = simplifyPredicate(*window.Filter)
		if err != nil {
			return StateWindowResult{}, err
		}
	}
	hasVis := window.Visibility != nil
	vis := StatePredicate{Op: "true"}
	if hasVis {
		var err error
		vis, err = simplifyPredicate(*window.Visibility)
		if err != nil {
			return StateWindowResult{}, err
		}
	}
	table := "runtime_records"
	b := &sqlBuilder{}
	tenantArg := b.arg(tenant)
	typeArg := b.arg(typ)
	baseWhere := fmt.Sprintf(`tenant=%s and type=%s`, tenantArg, typeArg)
	if !window.Archived {
		baseWhere += ` and not coalesce((_v.v -> 'archived') = 'true'::jsonb, false)`
	}
	snapJoin := ""
	if snapshot != nil {
		snapArg := b.arg(*snapshot)
		table = "runtime_snapshot_records"
		baseWhere += fmt.Sprintf(" and snapshot_seq=%s", snapArg)
		snapJoin = fmt.Sprintf(" and r.snapshot_seq=%s", snapArg)
	}
	fromTable := table + " cross join lateral (select query -> 'value' as v) _v"
	if hasVis && vis.Op == "false" {
		hiddenWhere := baseWhere
		if flt.Op == "false" {
			hiddenWhere += " and false"
		} else if flt.Op != "true" {
			hiddenFilterSQL, err := b.predicateSQL(flt, true, false)
			if err != nil {
				return StateWindowResult{}, err
			}
			hiddenWhere += " and " + hiddenFilterSQL
		}
		var out StateWindowResult
		query := fmt.Sprintf("select exists(select 1 from %s where %s)", fromTable, hiddenWhere)
		if err := db.QueryRow(ctx, query, b.args...).Scan(&out.Hidden); err != nil {
			return out, err
		}
		return out, nil
	}
	needHidden := hasVis && vis.Op != "true" && flt.Op != "false"
	if window.Limit == 0 && preTotal >= 0 && !needHidden {
		return StateWindowResult{Total: preTotal}, nil
	}
	hiddenBaseWhere := baseWhere
	if flt.Op == "false" {
		baseWhere += " and false"
	} else if flt.Op != "true" {
		filterSQL, err := b.predicateSQL(flt, false, true)
		if err != nil {
			return StateWindowResult{}, err
		}
		baseWhere += " and " + filterSQL
		if needHidden {
			hiddenFilterSQL, err := b.predicateSQL(flt, true, false)
			if err != nil {
				return StateWindowResult{}, err
			}
			hiddenBaseWhere += " and " + hiddenFilterSQL
		}
	}
	hiddenExpr := "false"
	fullWhere := baseWhere
	if needHidden {
		visPosSQL, err := b.predicateSQL(vis, false, true)
		if err != nil {
			return StateWindowResult{}, err
		}
		visNegSQL, err := b.predicateSQL(vis, true, false)
		if err != nil {
			return StateWindowResult{}, err
		}
		hiddenExpr = fmt.Sprintf("exists(select 1 from %s where %s and not (%s))", fromTable, hiddenBaseWhere, visNegSQL)
		fullWhere += " and " + visPosSQL
	}
	if window.Limit == 0 {
		var out StateWindowResult
		query := fmt.Sprintf("select (select count(*) from %s where %s), %s", fromTable, fullWhere, hiddenExpr)
		err := db.QueryRow(ctx, query, b.args...).Scan(&out.Total, &out.Hidden)
		return out, err
	}
	sortExpr, isIDSort, err := b.sortExpr(window.Sort)
	if err != nil {
		return StateWindowResult{}, err
	}
	var orderClause string
	if isIDSort {
		if window.Descending {
			orderClause = "id desc"
		} else {
			orderClause = "id asc"
		}
	} else {
		if window.Descending {
			orderClause = "sk desc nulls last, id asc"
		} else {
			orderClause = "sk asc nulls first, id asc"
		}
	}
	offArg := b.arg(max(window.Offset, 0))
	limArg := b.arg(window.Limit)
	totalExpr := "(select count(*) from matched)"
	if preTotal >= 0 {
		totalExpr = b.arg(preTotal) + "::int"
	}
	var selectMatched string
	if isIDSort {
		selectMatched = fmt.Sprintf("select id from %s where %s", fromTable, fullWhere)
	} else {
		selectMatched = fmt.Sprintf("select id, %s as sk from %s where %s", sortExpr, fromTable, fullWhere)
	}
	if !includeRecords {
		query := fmt.Sprintf(
			`with matched as (%s),
			paged as (
				select id, row_number() over () as ord
				from (select id from matched order by %s offset %s limit %s) s
			)
			select %s, %s, p.id
			from (select 1) as one
			left join paged p on true
			order by p.ord`,
			selectMatched, orderClause, offArg, limArg, totalExpr, hiddenExpr,
		)
		rows, err := db.Query(ctx, query, b.args...)
		if err != nil {
			return StateWindowResult{}, err
		}
		defer rows.Close()
		out := StateWindowResult{}
		for rows.Next() {
			var id *string
			if err := rows.Scan(&out.Total, &out.Hidden, &id); err != nil {
				return out, err
			}
			if id != nil {
				out.IDs = append(out.IDs, *id)
			}
		}
		return out, rows.Err()
	}
	query := fmt.Sprintf(
		`with matched as (%s),
		paged as materialized (
			select id, row_number() over () as ord
			from (select id from matched order by %s offset %s limit %s) s
		)
		select %s, %s, pr.id, pr.image, pr.history_count, pr.history_head, pr.seq
		from (select 1) as one
		left join (
			select p.id, p.ord, r.image, r.history_count, r.history_head, r.seq
			from paged p
			cross join lateral (
				select r.image, r.history_count, r.history_head, r.seq
				from %s r
				where r.tenant=%s and r.type=%s%s and r.id=p.id
			) r
		) pr on true
		order by pr.ord`,
		selectMatched, orderClause, offArg, limArg, totalExpr, hiddenExpr, table, tenantArg, typeArg, snapJoin,
	)
	rows, err := db.Query(ctx, query, b.args...)
	if err != nil {
		return StateWindowResult{}, err
	}
	defer rows.Close()
	out := StateWindowResult{}
	for rows.Next() {
		var id *string
		var image []byte
		var historyCount *int
		var historyHead *string
		var seq *int64
		if err := rows.Scan(&out.Total, &out.Hidden, &id, &image, &historyCount, &historyHead, &seq); err != nil {
			return out, err
		}
		if id != nil {
			if out.Records == nil {
				out.Records = make(map[string]StateCurrent, min(window.Limit, 64))
			}
			out.IDs = append(out.IDs, *id)
			out.Records[*id] = StateCurrent{
				Image:        image,
				HistoryCount: *historyCount,
				HistoryHead:  *historyHead,
				Position:     *seq,
			}
		}
	}
	return out, rows.Err()
}
