package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	pgx "github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"slices"
	"sync"
	"time"
)

type stateQueries interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

const (
	pointReadMemory = 4096
	firstPageMemory = 512
)

type postgresStateRead struct {
	mu              sync.Mutex
	journal         *Postgres
	conn            *pgxpool.Conn
	ctx             context.Context
	tenant          string
	position        int64
	stop            func() bool
	closed          bool
	records         map[[2]string]StateCurrent
	values          map[[2]string]json.RawMessage
	changes         map[[4]string][][]byte
	firstCandidates map[string][]string
	absent          map[string]bool
	empty           map[string]bool
	totals          *windowTotals
}

func (j *Postgres) BeginStateRead(ctx context.Context, tenant string, expected int64) (StateReadView, error) {
	return j.beginStateRead(ctx, tenant, expected, false)
}

func (j *Postgres) BeginStateReadAtLeast(ctx context.Context, tenant string, minExpected int64) (StateReadView, error) {
	return j.beginStateRead(ctx, tenant, minExpected, true)
}

func (j *Postgres) beginStateRead(ctx context.Context, tenant string, expected int64, atLeast bool) (StateReadView, error) {
	conn, err := j.readPool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	v := &postgresStateRead{journal: j, conn: conn, ctx: ctx, tenant: tenant, totals: &j.totals}
	var batch pgx.Batch
	batch.Queue(`begin isolation level repeatable read read only`)
	batch.Queue(`select seq from runtime_tenants where tenant=$1`, tenant)
	br := conn.SendBatch(ctx, &batch)
	_, err = br.Exec()
	if err == nil {
		err = br.QueryRow().Scan(&v.position)
	}
	if closeErr := br.Close(); err == nil {
		err = closeErr
	}
	if err == nil && ((!atLeast && v.position != expected) || (atLeast && v.position < expected)) {
		err = &StatePositionError{Tenant: tenant, Position: v.position, Applied: expected}
	}
	if err != nil {
		_ = v.Close()
		return nil, err
	}
	v.mu.Lock()
	v.stop = context.AfterFunc(ctx, func() { _ = v.Close() })
	v.mu.Unlock()
	return v, nil
}
func (v *postgresStateRead) Position() int64 { return v.position }
func (v *postgresStateRead) Close() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.closeLocked()
}
func (v *postgresStateRead) closeLocked() error {
	if v.closed {
		return nil
	}
	v.closed = true
	if v.stop != nil {
		v.stop()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := v.conn.Exec(ctx, `rollback`)
	v.conn.Release()
	if errors.Is(err, pgx.ErrTxClosed) {
		return nil
	}
	return err
}
func readState[T any](v *postgresStateRead, ctx context.Context, tenant string, read func(stateQueries) (T, error)) (T, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var zero T
	if v.closed {
		return zero, pgx.ErrTxClosed
	}
	if err := ctx.Err(); err != nil {
		_ = v.closeLocked()
		return zero, err
	}
	if tenant != v.tenant {
		_ = v.closeLocked()
		return zero, fmt.Errorf("state read belongs to tenant %s", v.tenant)
	}
	value, err := read(stateReadQueries{tx: v.conn, operation: v.ctx})
	if err != nil {
		_ = v.closeLocked()
	}
	return value, err
}
func (v *postgresStateRead) current(ctx context.Context, db stateQueries, typ, id string) (StateCurrent, error) {
	key := [2]string{typ, id}
	if current, ok := v.records[key]; ok {
		return current, nil
	}
	current, err := stateCurrent(ctx, db, v.tenant, typ, id)
	if err == nil && len(v.records) < pointReadMemory {
		if v.records == nil {
			v.records = map[[2]string]StateCurrent{}
		}
		v.records[key] = current
	}
	return current, err
}
func (v *postgresStateRead) StateCurrent(ctx context.Context, tenant, typ, id string) (StateCurrent, error) {
	return readState(v, ctx, tenant, func(db stateQueries) (StateCurrent, error) { return v.current(ctx, db, typ, id) })
}
func (v *postgresStateRead) StateCurrents(ctx context.Context, tenant, typ string, ids []string) (map[string]StateCurrent, error) {
	return readState(v, ctx, tenant, func(db stateQueries) (map[string]StateCurrent, error) {
		out := make(map[string]StateCurrent, len(ids))
		missing := make([]string, 0, len(ids))
		for _, id := range ids {
			if current, ok := v.records[[2]string{typ, id}]; ok {
				if len(current.Image) != 0 {
					out[id] = current
				}
			} else {
				missing = append(missing, id)
			}
		}
		if len(missing) == 0 {
			return out, nil
		}
		found, err := stateCurrents(ctx, db, tenant, typ, missing, nil)
		if err != nil {
			return nil, err
		}
		for _, id := range missing {
			current := found[id]
			if len(current.Image) != 0 {
				out[id] = current
			}
			if len(v.records) < pointReadMemory {
				if v.records == nil {
					v.records = map[[2]string]StateCurrent{}
				}
				v.records[[2]string{typ, id}] = current
			}
		}
		return out, nil
	})
}
func (v *postgresStateRead) StateCount(ctx context.Context, tenant, typ string) (int, error) {
	result, err := v.StateWindow(ctx, tenant, typ, StateWindow{Archived: true})
	return result.Total, err
}
func (v *postgresStateRead) cacheWindowRecords(typ string, result *StateWindowResult) {
	if len(result.Records) == 0 {
		return
	}
	for id, cur := range result.Records {
		if len(v.records) >= pointReadMemory {
			break
		}
		if v.records == nil {
			v.records = map[[2]string]StateCurrent{}
		}
		v.records[[2]string{typ, id}] = cur
	}
	result.Records = nil
}

func (v *postgresStateRead) StateWindow(ctx context.Context, tenant, typ string, window StateWindow) (StateWindowResult, error) {
	return readState(v, ctx, tenant, func(db stateQueries) (StateWindowResult, error) {
		if v.empty[typ] {
			return StateWindowResult{}, nil
		}
		include := window.Limit > 0 && window.Limit <= pointReadMemory
		unfiltered := window.Filter == nil && window.Visibility == nil
		key := windowTotalKey{tenant: tenant, typ: typ, archived: window.Archived}
		total := -1
		if unfiltered {
			if known, ok := v.totals.at(key, v.position); ok {
				total = known
			}
		}
		var result StateWindowResult
		var err error
		if window.UnfilteredIDOrder() {
			result, err = stateWindow(ctx, db, tenant, typ, window, nil, total, include)
		} else {
			result, err = stateWindowPushed(ctx, db, tenant, typ, window, nil, include, total)
		}
		if err == nil {
			if unfiltered && total < 0 {
				v.totals.remember(key, v.position, result.Total)
			}
			if result.Total == 0 && len(v.empty) < firstPageMemory {
				if _, known := v.empty[typ]; !known {
					var empty bool
					if err := db.QueryRow(ctx, "select (select id from runtime_records where tenant=$1 and type=$2 order by id limit 1) is null", tenant, typ).Scan(&empty); err != nil {
						return StateWindowResult{}, err
					}
					if v.empty == nil {
						v.empty = map[string]bool{}
					}
					v.empty[typ] = empty
				}
			}
			v.cacheWindowRecords(typ, &result)
		}
		return result, err
	})
}
func (v *postgresStateRead) StateRecord(ctx context.Context, tenant, typ, id string) (json.RawMessage, error) {
	return readState(v, ctx, tenant, func(db stateQueries) (json.RawMessage, error) {
		current, err := v.current(ctx, db, typ, id)
		return current.Image, err
	})
}
func (v *postgresStateRead) StateHistory(ctx context.Context, tenant, typ, id string, after, through int) ([]json.RawMessage, error) {
	return readState(v, ctx, tenant, func(db stateQueries) ([]json.RawMessage, error) {
		return stateHistory(ctx, db, tenant, typ, id, after, through)
	})
}
func (v *postgresStateRead) StateChanges(ctx context.Context, tenant, app, key, id string, through int) ([][]byte, error) {
	return readState(v, ctx, tenant, func(db stateQueries) ([][]byte, error) {
		if key != "" && v.absent[app+"/"+key] {
			return nil, nil
		}
		if key != "" || id != "" {
			ck := [4]string{app, key, id, fmt.Sprint(through)}
			if cached, ok := v.changes[ck]; ok {
				return cached, nil
			}
			rows, err := stateChanges(ctx, db, tenant, app, key, id, through)
			if err == nil && len(v.changes) < pointReadMemory {
				if v.changes == nil {
					v.changes = map[[4]string][][]byte{}
				}
				v.changes[ck] = rows
			}
			return rows, err
		}
		return stateChanges(ctx, db, tenant, app, key, id, through)
	})
}
func (v *postgresStateRead) StateValue(ctx context.Context, tenant, owner, key string, through int64) (json.RawMessage, error) {
	return readState(v, ctx, tenant, func(db stateQueries) (json.RawMessage, error) {
		if through >= 0 && through != v.position {
			return nil, fmt.Errorf("owner-value position %d differs from read view %d", through, v.position)
		}
		if (owner == "answer" || owner == "refusal") && v.absent[key] {
			return nil, nil
		}
		vk := [2]string{owner, key}
		if cached, ok := v.values[vk]; ok {
			return slices.Clone(cached), nil
		}
		raw, err := stateValue(ctx, db, tenant, owner, key, through)
		if err == nil && len(v.values) < pointReadMemory {
			if v.values == nil {
				v.values = map[[2]string]json.RawMessage{}
			}
			v.values[vk] = slices.Clone(raw)
		}
		return raw, err
	})
}
func (v *postgresStateRead) StateValues(ctx context.Context, tenant, owner string, through int64) (map[string]json.RawMessage, error) {
	return readState(v, ctx, tenant, func(db stateQueries) (map[string]json.RawMessage, error) {
		if through >= 0 && through != v.position {
			return nil, fmt.Errorf("owner-values position %d differs from read view %d", through, v.position)
		}
		return stateValues(ctx, db, tenant, owner, through)
	})
}
func (v *postgresStateRead) StateCandidates(ctx context.Context, tenant, typ string, filters []StateFilter, after string, limit int, applied int64) ([]string, error) {
	return readState(v, ctx, tenant, func(db stateQueries) ([]string, error) {
		if applied != v.position {
			return nil, fmt.Errorf("candidate position %d differs from read view %d", applied, v.position)
		}
		cacheable := after == "" && limit == 256
		cacheKey := typ
		if cacheable && len(filters) != 0 {
			b, _ := json.Marshal(filters)
			cacheKey += "\x00" + string(b)
		}
		if cacheable {
			if cached, ok := v.firstCandidates[cacheKey]; ok {
				return slices.Clone(cached), nil
			}
		}
		ids, err := stateCandidates(ctx, db, tenant, typ, filters, after, limit, -1)
		if err == nil && cacheable && len(v.firstCandidates) < firstPageMemory {
			if v.firstCandidates == nil {
				v.firstCandidates = map[string][]string{}
			}
			v.firstCandidates[cacheKey] = slices.Clone(ids)
		}
		return ids, err
	})
}
func (v *postgresStateRead) StateUnique(ctx context.Context, tenant, typ, rule, key string, applied int64) ([]string, error) {
	return readState(v, ctx, tenant, func(db stateQueries) ([]string, error) {
		if applied != v.position {
			return nil, fmt.Errorf("unique position %d differs from read view %d", applied, v.position)
		}
		return stateUnique(ctx, db, tenant, typ, rule, key, applied)
	})
}
