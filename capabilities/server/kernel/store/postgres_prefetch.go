package store

import (
	"context"
	"time"
)

// Cache misses only. Existing values still go through the normal versioned
// readers, including the change sequence and the history predecessor checks.
func PrefetchSubmissions(ctx context.Context, view StateReadView, tenant, app, typ string, ids, keys []string) error {
	var v *postgresStateRead
	switch db := view.(type) {
	case *postgresStateRead:
		v = db
	}
	if v == nil || len(keys) == 0 {
		return nil
	}
	// Before autovacuum's first sample a new database may scan a tenant's
	// entire change log for each lookup. Seed planner statistics once, including
	// databases already populated when this server started.
	if j := v.journal; v.position >= 512 && j.lastAnalyzeNano.Load() == 0 {
		var missing bool
		if err := j.pool.QueryRow(ctx, `select exists(select from pg_class where oid in ('runtime_changes'::regclass,'runtime_records'::regclass,'runtime_values'::regclass) and reltuples<0)`).Scan(&missing); err != nil {
			return err
		}
		if missing {
			if _, err := j.pool.Exec(ctx, `analyze runtime_changes(tenant,app,key),runtime_records(tenant,type,id),runtime_values(tenant,owner,key)`); err != nil {
				return err
			}
		}
		j.lastAnalyzeNano.Store(time.Now().UnixNano())
	}
	_, err := readState(v, ctx, tenant, func(db stateQueries) (struct{}, error) {
		full := make([]string, len(keys))
		for i, k := range keys {
			full[i] = app + "/" + k
		}
		rows, err := db.Query(ctx, `select $2||'/'||key from runtime_changes where tenant=$1 and app=$2 and key=any($3::text[])
 union all select key from runtime_values where tenant=$1 and owner in ('answer','refusal') and key=any($4::text[])`, tenant, app, keys, full)
		if err != nil {
			return struct{}{}, err
		}
		defer rows.Close()
		if v.absent == nil {
			v.absent = make(map[string]bool, len(keys))
		}
		found := map[string]bool{}
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				return struct{}{}, err
			}
			found[key] = true
		}
		if err := rows.Err(); err != nil {
			return struct{}{}, err
		}
		for i := range keys {
			if found[full[i]] {
				continue
			}
			if len(v.absent) >= pointReadMemory {
				continue
			}
			v.absent[full[i]] = true
		}
		return struct{}{}, nil
	})
	if err == nil && len(ids) > 0 {
		_, err = v.StateCurrents(ctx, tenant, typ, ids)
	}
	return err
}
