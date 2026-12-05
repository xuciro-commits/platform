package store

import (
	"context"
	"encoding/json"
	"fmt"
)

type StateValueSelection interface {
	StateValuesWithField(context.Context, string, string, string, int64) (map[string]json.RawMessage, error)
}

var valueSelectionSchema = []string{
	`create index if not exists runtime_values_business on runtime_values(tenant,owner,key) where query ? 'business'`,
	`create index if not exists runtime_snapshot_values_business on runtime_snapshot_values(tenant,snapshot_seq,owner,key) where query ? 'business'`,
	`create index if not exists runtime_values_active on runtime_values(tenant,owner,key) where query ? 'active'`,
	`create index if not exists runtime_snapshot_values_active on runtime_snapshot_values(tenant,snapshot_seq,owner,key) where query ? 'active'`,
}

func (j *Postgres) StateValuesWithField(ctx context.Context, tenant, owner, field string, through int64) (map[string]json.RawMessage, error) {
	return stateValuesWithField(ctx, j.pool, tenant, owner, field, through, nil)
}

func (v *postgresStateRead) StateValuesWithField(ctx context.Context, tenant, owner, field string, through int64) (map[string]json.RawMessage, error) {
	return readState(v, ctx, tenant, func(db stateQueries) (map[string]json.RawMessage, error) {
		if through >= 0 && through != v.position {
			return nil, fmt.Errorf("selected owner-values position differs from read view")
		}
		return stateValuesWithField(ctx, db, tenant, owner, field, through, nil)
	})
}

func (v *postgresSnapshotRead) StateValuesWithField(ctx context.Context, tenant, owner, field string, through int64) (map[string]json.RawMessage, error) {
	return readState(v.postgresStateRead, ctx, tenant, func(db stateQueries) (map[string]json.RawMessage, error) {
		if through >= 0 && through != v.snapshot {
			return nil, fmt.Errorf("selected checkpoint-values position differs")
		}
		return stateValuesWithField(ctx, db, tenant, owner, field, through, &v.snapshot)
	})
}

func stateValuesWithField(ctx context.Context, db stateQueries, tenant, owner, field string, through int64, snapshot *int64) (map[string]json.RawMessage, error) {
	table, suffix := "runtime_values", ""
	args := []any{tenant, owner, through, field}
	if snapshot != nil {
		table, suffix = "runtime_snapshot_values", " and snapshot_seq=$5"
		args = append(args, *snapshot)
	}
	rows, err := db.Query(ctx, `select key,image from `+table+` where tenant=$1 and owner=$2 and ($3::bigint<0 or seq<=$3) and query ? $4`+suffix+` order by key`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var key string
		var raw []byte
		if err = rows.Scan(&key, &raw); err != nil {
			return nil, err
		}
		out[key] = raw
	}
	return out, rows.Err()
}

const inlineValueQueryLimit = 4096

// stateValueQueryJSON keeps small runtime_values query projections verbatim and
// projects large payloads (> 4 KiB, such as multi-thousand-member console state
// or sealed batch answers) down to the exact top-level keys indexed by
// valueSelectionSchema ("active" and "business"). StateValue, StateValues and
// StateValuesWithField all return the complete image bytea column.
func stateValueQueryJSON(image []byte) string {
	if len(image) <= inlineValueQueryLimit {
		return string(image)
	}
	pos := skipJSONBWS(image, 0)
	if pos >= len(image) || image[pos] != '{' {
		return "{}"
	}
	pos = skipJSONBWS(image, pos+1)
	if pos < len(image) && image[pos] == '}' {
		return "{}"
	}
	hasActive, hasBusiness := false, false
	for {
		kEnd, clean, ok := scanJSONBString(image, pos)
		if !ok {
			return string(image)
		}
		key, ok := decodeJSONBString(image[pos:kEnd], clean)
		if !ok {
			return string(image)
		}
		switch key {
		case "active":
			hasActive = true
		case "business":
			hasBusiness = true
		}
		p := skipJSONBWS(image, kEnd)
		if p >= len(image) || image[p] != ':' {
			return string(image)
		}
		vEnd, ok := skipJSONBValue(image, p+1)
		if !ok {
			return string(image)
		}
		pos = skipJSONBWS(image, vEnd)
		if pos >= len(image) {
			return string(image)
		}
		if image[pos] == '}' {
			break
		}
		if image[pos] != ',' {
			return string(image)
		}
		pos = skipJSONBWS(image, pos+1)
	}
	switch {
	case hasActive && hasBusiness:
		return `{"active":true,"business":true}`
	case hasActive:
		return `{"active":true}`
	case hasBusiness:
		return `{"business":true}`
	default:
		return "{}"
	}
}
