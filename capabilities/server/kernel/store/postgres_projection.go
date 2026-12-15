// SPDX-FileCopyrightText: 2026 许强 (Xu Qiang)
// SPDX-License-Identifier: LicenseRef-Xirang-Free-Use-1.0

package store

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"time"

	pgx "github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var sqlProjectionSchema = []string{
	`create table if not exists runtime_sql_projections (
		tenant text primary key,
		applied_seq bigint not null default 0,
		generation bigint not null default 1,
		epoch integer not null default 2,
		table_shapes jsonb not null default '{}'::jsonb,
		updated_at timestamptz not null default now()
	)`,
}

type SQLProjectionCheckpoint struct {
	Tenant      string            `json:"tenant"`
	AppliedSeq  int64             `json:"appliedSeq"`
	Generation  int64             `json:"generation"`
	Epoch       int               `json:"epoch"`
	TableShapes map[string]string `json:"tableShapes"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

type StreamedStateRecord struct {
	ID      string
	Current StateCurrent
}

// ProjectionDB is satisfied by *pgxpool.Pool and pgx.Tx without type-assertion capability probes.
type ProjectionDB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func LoadSQLProjectionCheckpoint(ctx context.Context, db ProjectionDB, tenant string) (SQLProjectionCheckpoint, bool, error) {
	var cp SQLProjectionCheckpoint
	var rawShapes []byte
	err := db.QueryRow(ctx, `select tenant, applied_seq, generation, epoch, table_shapes, updated_at from runtime_sql_projections where tenant = $1`, tenant).
		Scan(&cp.Tenant, &cp.AppliedSeq, &cp.Generation, &cp.Epoch, &rawShapes, &cp.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return SQLProjectionCheckpoint{}, false, nil
	}
	if err != nil {
		// In standalone pool tests where initializeJournal has not created runtime_sql_projections yet,
		// surface missing relation as no checkpoint so ProjectSQL initializes it cleanly.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
			return SQLProjectionCheckpoint{}, false, nil
		}
		return SQLProjectionCheckpoint{}, false, err
	}
	cp.TableShapes = map[string]string{}
	if len(rawShapes) > 0 {
		_ = json.Unmarshal(rawShapes, &cp.TableShapes)
	}
	cp.UpdatedAt = cp.UpdatedAt.UTC()
	return cp, true, nil
}

func EnsureSQLProjectionMetaTable(ctx context.Context, db ProjectionDB) error {
	for _, stmt := range sqlProjectionSchema {
		if _, err := db.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func SaveSQLProjectionCheckpoint(ctx context.Context, db ProjectionDB, cp SQLProjectionCheckpoint) error {
	if err := EnsureSQLProjectionMetaTable(ctx, db); err != nil {
		return err
	}
	shapes := cp.TableShapes
	if shapes == nil {
		shapes = map[string]string{}
	} else {
		shapes = maps.Clone(shapes)
	}
	rawShapes, err := json.Marshal(shapes)
	if err != nil {
		return err
	}
	epoch := cp.Epoch
	if epoch <= 0 {
		epoch = FormatEpoch
	}
	gen := cp.Generation
	if gen <= 0 {
		gen = 1
	}
	_, err = db.Exec(ctx, `insert into runtime_sql_projections (tenant, applied_seq, generation, epoch, table_shapes, updated_at)
		values ($1, $2, $3, $4, $5::jsonb, now())
		on conflict (tenant) do update set
			applied_seq = excluded.applied_seq,
			generation = excluded.generation,
			epoch = excluded.epoch,
			table_shapes = excluded.table_shapes,
			updated_at = excluded.updated_at`,
		cp.Tenant, cp.AppliedSeq, gen, epoch, string(rawShapes))
	return err
}

func StateChangedAfter(ctx context.Context, db ProjectionDB, tenant string, afterSeq, throughSeq int64) (map[string][]string, error) {
	rows, err := db.Query(ctx, `select type, id from runtime_records
		where tenant = $1 and seq > $2 and ($3::bigint <= 0 or seq <= $3)
		order by type, id`, tenant, afterSeq, throughSeq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var typ, id string
		if err := rows.Scan(&typ, &id); err != nil {
			return nil, err
		}
		out[typ] = append(out[typ], id)
	}
	return out, rows.Err()
}

func StreamStateRecords(ctx context.Context, db ProjectionDB, tenant, typ, afterID string, limit int) ([]StreamedStateRecord, error) {
	if limit <= 0 {
		limit = 4096
	}
	rows, err := db.Query(ctx, `select id, image, history_count, history_head, seq
		from runtime_records
		where tenant = $1 and type = $2 and id > $3
		order by id
		limit $4`, tenant, typ, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StreamedStateRecord, 0, min(limit, 4096))
	for rows.Next() {
		var item StreamedStateRecord
		if err := rows.Scan(&item.ID, &item.Current.Image, &item.Current.HistoryCount, &item.Current.HistoryHead, &item.Current.Position); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func BatchStateHistory(ctx context.Context, db ProjectionDB, tenant, typ string, ids []string, afterPos []int) (map[string][]json.RawMessage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `select h.id, h.pos, h.image
		from runtime_history h
		join unnest($3::text[], $4::int[]) as w(id, after_pos)
			on h.id = w.id and h.pos >= w.after_pos
		where h.tenant = $1 and h.type = $2
		order by h.id, h.pos`, tenant, typ, ids, afterPos)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string][]json.RawMessage, len(ids))
	for rows.Next() {
		var id string
		var pos int
		var raw []byte
		if err := rows.Scan(&id, &pos, &raw); err != nil {
			return nil, err
		}
		out[id] = append(out[id], json.RawMessage(raw))
	}
	return out, rows.Err()
}
