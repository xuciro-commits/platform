// SPDX-FileCopyrightText: 2026 许强 (Xu Qiang)
// SPDX-License-Identifier: LicenseRef-Xirang-Free-Use-1.0

package records

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	pgx "github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	persistence "platformserver/kernel/store"
	"platformserver/platform"
)

const projectionChunkSize = 4096

var changeColumnNames = []string{"record_id", "seq", "change", "schema", "by", "at", "fields"}

type ReadRecords func(context.Context, func(*Store)) error

type SQLProjection struct {
	pool        *pgxpool.Pool
	tenant      string
	live        *Store
	read        ReadRecords
	schema      string
	mu          sync.Mutex
	dirty       map[string]map[string]bool
	tableShapes map[string]string
	appliedSeq  int64
	generation  int64
}

func ProjectSQL(ctx context.Context, pool *pgxpool.Pool, tenant string, live *Store, read ReadRecords) (*SQLProjection, error) {
	p := &SQLProjection{
		pool:        pool,
		tenant:      tenant,
		live:        live,
		read:        read,
		schema:      ProjectionSchema(tenant),
		dirty:       map[string]map[string]bool{},
		tableShapes: map[string]string{},
		generation:  1,
	}
	live.Lock()
	live.SetTouched(p.touch)
	live.Unlock()
	if err := p.startup(ctx); err != nil {
		live.Lock()
		live.SetTouched(nil)
		live.Unlock()
		return nil, err
	}
	return p, nil
}

// Checkpoint returns the durable analytical projection consumption checkpoint from PostgreSQL.
func (p *SQLProjection) Checkpoint(ctx context.Context) (persistence.SQLProjectionCheckpoint, bool, error) {
	return persistence.LoadSQLProjectionCheckpoint(ctx, p.pool, p.tenant)
}

// Rebuild executes a one-step transactional full rebuild of the tenant's governed SQL projection schema,
// atomically recreating all typed analytical tables, stripping protected columns & historical sensitive values,
// streaming exact numeric/bigint columns via binary COPY, and incrementing the checkpoint generation.
func (p *SQLProjection) Rebuild(ctx context.Context) error {
	p.mu.Lock()
	curGen := max(p.generation, int64(1))
	p.mu.Unlock()
	cp, hasCP, err := persistence.LoadSQLProjectionCheckpoint(ctx, p.pool, p.tenant)
	if err != nil {
		return err
	}
	nextGen := curGen + 1
	if hasCP && cp.Generation >= nextGen {
		nextGen = cp.Generation + 1
	}
	return p.fullRebuild(ctx, nextGen)
}

type storeSnapshotMeta struct {
	infos      []platform.RecordTypeInfo
	byType     map[string]platform.RecordTypeInfo
	shapes     map[string]string
	appliedSeq int64
	sqlBacked  bool
	release    string
}

func snapshotStoreMeta(s *Store) storeSnapshotMeta {
	s.Lock()
	defer s.Unlock()
	infos := make([]platform.RecordTypeInfo, 0, s.TypeCount())
	for _, et := range s.Types() {
		infos = append(infos, et.Info())
	}
	slices.SortFunc(infos, func(a, b platform.RecordTypeInfo) int { return strings.Compare(a.Type, b.Type) })
	byType := make(map[string]platform.RecordTypeInfo, len(infos))
	shapes := make(map[string]string, len(infos))
	for _, info := range infos {
		byType[info.Type] = info
		shapes[info.Type] = projectedShapeDigest(info)
	}
	var applied int64
	sqlBacked := false
	release := ""
	if cur := s.Current(); cur != nil {
		sqlBacked = cur.Backend() != nil
		release = cur.Release()
		applied = cur.Applied()
		if v := cur.View(); v != nil {
			if pos := v.Position(); pos > 0 {
				applied = pos
			}
		}
	}
	return storeSnapshotMeta{
		infos:      infos,
		byType:     byType,
		shapes:     shapes,
		appliedSeq: applied,
		sqlBacked:  sqlBacked,
		release:    release,
	}
}

func (p *SQLProjection) startup(ctx context.Context) error {
	cp, hasCP, err := persistence.LoadSQLProjectionCheckpoint(ctx, p.pool, p.tenant)
	if err != nil {
		return err
	}
	var schemaExists bool
	if err := p.pool.QueryRow(ctx, `select to_regnamespace($1) is not null`, p.schema).Scan(&schemaExists); err != nil {
		return err
	}
	if !hasCP || !schemaExists || cp.Epoch != persistence.FormatEpoch {
		gen := int64(1)
		if hasCP && cp.Generation > 0 {
			gen = cp.Generation
		}
		return p.fullRebuild(ctx, gen)
	}
	var needsFullRebuild bool
	if err := p.read(ctx, func(s *Store) {
		meta := snapshotStoreMeta(s)
		if !meta.sqlBacked || (meta.appliedSeq > 0 && cp.AppliedSeq > meta.appliedSeq) {
			needsFullRebuild = true
		}
	}); err != nil {
		return err
	}
	if needsFullRebuild {
		return p.fullRebuild(ctx, cp.Generation+1)
	}
	p.mu.Lock()
	p.appliedSeq = cp.AppliedSeq
	p.generation = max(cp.Generation, 1)
	p.tableShapes = maps.Clone(cp.TableShapes)
	if p.tableShapes == nil {
		p.tableShapes = map[string]string{}
	}
	p.mu.Unlock()
	return p.syncIncremental(ctx, true)
}

func (p *SQLProjection) streamSQLTable(ctx context.Context, readDB persistence.ProjectionDB, tx pgx.Tx, release string, info platform.RecordTypeInfo, isReversed func(string) bool) error {
	cols := columns(info, isReversed)
	colNames := make([]string, len(cols))
	for i, c := range cols {
		colNames[i] = c.name
	}
	allowed, _, _ := allowedHistoryFields(info)
	table := tableOf(info.Type)

	afterID := ""
	for {
		chunk, err := persistence.StreamStateRecords(ctx, readDB, p.tenant, info.Type, afterID, projectionChunkSize)
		if err != nil {
			return err
		}
		if len(chunk) == 0 {
			break
		}
		rowBatch := make([][]any, 0, len(chunk))
		var histIDs []string
		var histAfter []int
		for _, item := range chunk {
			val, ok, err := decodeStateCurrentValue(info, release, item.ID, item.Current)
			if err != nil {
				return fmt.Errorf("decode %s/%s: %w", info.Type, item.ID, err)
			}
			if !ok {
				continue
			}
			projected := make([]any, len(cols))
			for i, c := range cols {
				projected[i] = c.value(val, item.ID)
			}
			rowBatch = append(rowBatch, projected)
			if item.Current.HistoryCount > 0 {
				histIDs = append(histIDs, item.ID)
				histAfter = append(histAfter, 0)
			}
		}
		if len(rowBatch) > 0 {
			if _, err := tx.CopyFrom(ctx, pgx.Identifier{p.schema, table}, colNames, pgx.CopyFromRows(rowBatch)); err != nil {
				return err
			}
		}
		if len(histIDs) > 0 {
			histByID, err := persistence.BatchStateHistory(ctx, readDB, p.tenant, info.Type, histIDs, histAfter)
			if err != nil {
				return err
			}
			var changeBatch [][]any
			for _, id := range histIDs {
				rawList := histByID[id]
				if len(rawList) == 0 {
					continue
				}
				decodedHist := make([]RecordChange, 0, len(rawList))
				for _, raw := range rawList {
					var rc RecordChange
					if json.Unmarshal(raw, &rc) == nil {
						decodedHist = append(decodedHist, rc)
					}
				}
				for seq, h := range scrubHistoryChanges(decodedHist, allowed) {
					fields, _ := json.Marshal(h.Fields)
					changeBatch = append(changeBatch, []any{id, seq, h.Change, h.Schema, h.By, h.At, fields})
				}
			}
			if len(changeBatch) > 0 {
				if _, err := tx.CopyFrom(ctx, pgx.Identifier{p.schema, table + "_changes"}, changeColumnNames, pgx.CopyFromRows(changeBatch)); err != nil {
					return err
				}
			}
		}
		if len(chunk) < projectionChunkSize {
			break
		}
		afterID = chunk[len(chunk)-1].ID
	}
	return nil
}

func (p *SQLProjection) populateFreshTable(ctx context.Context, readDB persistence.ProjectionDB, tx pgx.Tx, s *Store, meta storeSnapshotMeta, info platform.RecordTypeInfo) error {
	if info.BalanceOf != "" {
		if err := refreshDerivedBalanceStore(s, info.Type); err != nil {
			return err
		}
	}
	isReversed := ledgerReversedLookup(s, info)
	s.Lock()
	et := s.Type(info.Type)
	overlayEmpty := et != nil && et.Rows().Overlay().Len() == 0
	s.Unlock()
	if et == nil {
		return nil
	}
	if meta.sqlBacked && !info.ReadOnlyProjection() && overlayEmpty {
		return p.streamSQLTable(ctx, readDB, tx, meta.release, info, isReversed)
	}
	snap := snapshotMemoryTable(s, info, isReversed)
	return copyMemoryTableSnapshot(ctx, tx, p.schema, tableOf(info.Type), snap)
}

func (p *SQLProjection) fullRebuild(ctx context.Context, generation int64) error {
	p.mu.Lock()
	p.dirty = map[string]map[string]bool{}
	p.mu.Unlock()

	var (
		meta           storeSnapshotMeta
		memSnapshots   = map[string]memoryTableSnapshot{}
		reversedByType = map[string]func(string) bool{}
		readTx         pgx.Tx
		prepErr        error
	)
	// Acquire brief read view (<2ms) to snapshot schema metadata, in-memory projections, and freeze an MVCC REPEATABLE READ SQL cursor.
	readErr := p.read(ctx, func(s *Store) {
		meta = snapshotStoreMeta(s)
		for _, info := range meta.infos {
			if info.BalanceOf != "" {
				if err := refreshDerivedBalanceStore(s, info.Type); err != nil {
					prepErr = err
					return
				}
			}
			isRev := ledgerReversedLookup(s, info)
			reversedByType[info.Type] = isRev
			s.Lock()
			et := s.Type(info.Type)
			overlayEmpty := et != nil && et.Rows().Overlay().Len() == 0
			s.Unlock()
			if et == nil {
				continue
			}
			if !meta.sqlBacked || info.ReadOnlyProjection() || !overlayEmpty {
				memSnapshots[info.Type] = snapshotMemoryTable(s, info, isRev)
			}
		}
		if meta.sqlBacked {
			tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
			if err != nil {
				prepErr = err
				return
			}
			var anchor int
			if err := tx.QueryRow(ctx, `select 1`).Scan(&anchor); err != nil {
				_ = tx.Rollback(ctx)
				prepErr = err
				return
			}
			readTx = tx
		}
	})
	if readTx != nil {
		defer readTx.Rollback(ctx)
	}
	if readErr != nil {
		return readErr
	}
	if prepErr != nil {
		return prepErr
	}

	// Stream 1M+ rows completely off-Lane from the frozen REPEATABLE READ snapshot into the atomic projection transaction.
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1), 90)`, p.tenant); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`drop schema if exists %s cascade; create schema %s`, q(p.schema), q(p.schema))); err != nil {
		return err
	}
	for _, info := range meta.infos {
		ddl, _ := createProjectedTablesSQL(p.schema, info)
		if _, err := tx.Exec(ctx, ddl); err != nil {
			return err
		}
		if snap, ok := memSnapshots[info.Type]; ok {
			if err := copyMemoryTableSnapshot(ctx, tx, p.schema, tableOf(info.Type), snap); err != nil {
				return err
			}
			continue
		}
		if readTx != nil {
			if err := p.streamSQLTable(ctx, readTx, tx, meta.release, info, reversedByType[info.Type]); err != nil {
				return err
			}
		}
	}
	cp := persistence.SQLProjectionCheckpoint{
		Tenant:      p.tenant,
		AppliedSeq:  meta.appliedSeq,
		Generation:  max(generation, 1),
		Epoch:       persistence.FormatEpoch,
		TableShapes: meta.shapes,
	}
	if err := persistence.SaveSQLProjectionCheckpoint(ctx, tx, cp); err != nil {
		return err
	}
	p.grantInTx(ctx, tx)
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	p.appliedSeq = meta.appliedSeq
	p.generation = cp.Generation
	p.tableShapes = maps.Clone(meta.shapes)
	p.mu.Unlock()
	return nil
}

func (p *SQLProjection) reconcileTableDDLAndRebuildType(ctx context.Context, tx pgx.Tx, s *Store, meta storeSnapshotMeta, info platform.RecordTypeInfo) error {
	ddl, cols := createProjectedTablesSQL(p.schema, info)
	if _, err := tx.Exec(ctx, ddl); err != nil {
		return err
	}
	table := tableOf(info.Type)
	for _, c := range cols {
		if c.name == "id" {
			continue
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`alter table %s add column if not exists %s %s`, q(p.schema, table), q(c.name), c.sqlType)); err != nil {
			return err
		}
	}
	retained := make(map[string]column, len(cols))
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
	// Truncate and re-stream this changed type cleanly so both current columns and _changes history
	// reflect the exact current allowlist & nested line subfield redaction rules.
	if _, err := tx.Exec(ctx, fmt.Sprintf(`truncate table %s, %s`, q(p.schema, table), q(p.schema, table+"_changes"))); err != nil {
		return err
	}
	return p.populateFreshTable(ctx, tx, tx, s, meta, info)
}

func (p *SQLProjection) upsertDeltaRows(ctx context.Context, tx pgx.Tx, s *Store, meta storeSnapshotMeta, info platform.RecordTypeInfo, idSet map[string]bool) error {
	if len(idSet) == 0 {
		return nil
	}
	ids := slices.Collect(maps.Keys(idSet))
	slices.Sort(ids)

	isReversed := ledgerReversedLookup(s, info)
	table := tableOf(info.Type)
	allowed, _, _ := allowedHistoryFields(info)

	// If ledger reversal facts were added, also refresh the reversed original facts so their `reversed` column becomes true.
	if info.Ledger != nil {
		s.Lock()
		et := s.Type(info.Type)
		var fetched map[string]*Row
		if et != nil {
			fetched = et.Rows().GetBatch(ids)
		}
		if revsField, ok := info.Field("reverses"); ok {
			for _, id := range ids {
				if r := fetched[id]; r != nil {
					if fv := FieldValue(r.Value, revsField.Index); fv.IsValid() && fv.Kind() == reflect.String {
						if orig := strings.TrimSpace(fv.String()); orig != "" && !idSet[orig] {
							idSet[orig] = true
						}
					}
				}
			}
		}
		s.Unlock()
		if len(idSet) > len(ids) {
			ids = slices.Collect(maps.Keys(idSet))
			slices.Sort(ids)
		}
	}

	cols := columns(info, isReversed)
	upsertSQL, changeSQL := p.writeSQL(info)

	for batchIDs := range slices.Chunk(ids, 512) {
		writtenSeq := make(map[string]int, len(batchIDs))
		seqRows, err := tx.Query(ctx, fmt.Sprintf(`select record_id, coalesce(max(seq) + 1, 0) from %s where record_id = any($1::text[]) group by record_id`, q(p.schema, table+"_changes")), batchIDs)
		if err != nil {
			return err
		}
		for seqRows.Next() {
			var recID string
			var nextSeq int
			if err := seqRows.Scan(&recID, &nextSeq); err != nil {
				seqRows.Close()
				return err
			}
			writtenSeq[recID] = nextSeq
		}
		err = seqRows.Err()
		seqRows.Close()
		if err != nil {
			return err
		}

		s.Lock()
		et := s.Type(info.Type)
		var fetched map[string]*Row
		if et != nil {
			fetched = et.Rows().GetBatch(batchIDs)
		}
		batch := &pgx.Batch{}
		var deletedIDs []string
		for _, id := range batchIDs {
			r := fetched[id]
			if r == nil {
				deletedIDs = append(deletedIDs, id)
				continue
			}
			row := make([]any, len(cols))
			for i, c := range cols {
				row[i] = c.value(r.Value, id)
			}
			batch.Queue(upsertSQL, row...)
			start := writtenSeq[id]
			for offset, h := range scrubHistoryChanges(r.HistoryAfter(start), allowed) {
				fields, _ := json.Marshal(h.Fields)
				batch.Queue(changeSQL, id, start+offset, h.Change, h.Schema, h.By, h.At, fields)
			}
		}
		s.Unlock()

		if len(deletedIDs) > 0 {
			batch.Queue(fmt.Sprintf(`delete from %s where id = any($1::text[])`, q(p.schema, table)), deletedIDs)
		}
		if batch.Len() > 0 {
			if err := tx.SendBatch(ctx, batch).Close(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *SQLProjection) syncIncremental(ctx context.Context, isStartup bool) (retErr error) {
	p.mu.Lock()
	dirty := p.dirty
	p.dirty = map[string]map[string]bool{}
	priorSeq := p.appliedSeq
	priorShapes := maps.Clone(p.tableShapes)
	generation := max(p.generation, 1)
	p.mu.Unlock()

	restoreDirty := func() {
		if len(dirty) == 0 {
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
	}
	defer func() {
		if retErr != nil {
			restoreDirty()
		}
	}()

	var runErr error
	readErr := p.read(ctx, func(s *Store) {
		meta := snapshotStoreMeta(s)
		// Determine schema additions, alterations, or removals.
		changedShapes := map[string]bool{}
		var droppedTypes []string
		for oldType := range priorShapes {
			if _, stillExists := meta.shapes[oldType]; !stillExists {
				droppedTypes = append(droppedTypes, oldType)
			}
		}
		for typ, digest := range meta.shapes {
			if priorShapes[typ] != digest {
				changedShapes[typ] = true
			}
		}
		seqAdvanced := meta.sqlBacked && meta.appliedSeq > priorSeq
		if !isStartup && len(dirty) == 0 && len(changedShapes) == 0 && len(droppedTypes) == 0 && !seqAdvanced {
			return
		}

		tx, err := p.pool.Begin(ctx)
		if err != nil {
			runErr = err
			return
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1), 90)`, p.tenant); err != nil {
			runErr = err
			return
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`create schema if not exists %s`, q(p.schema))); err != nil {
			runErr = err
			return
		}

		// On startup, verify expected tables physically exist in schema; any missing table triggers per-type rebuild.
		if isStartup {
			existingTables := map[string]bool{}
			tRows, err := tx.Query(ctx, `select tablename from pg_tables where schemaname = $1`, p.schema)
			if err != nil {
				runErr = err
				return
			}
			for tRows.Next() {
				var tn string
				if err := tRows.Scan(&tn); err != nil {
					tRows.Close()
					runErr = err
					return
				}
				existingTables[tn] = true
			}
			tRows.Close()
			for _, info := range meta.infos {
				tbl := tableOf(info.Type)
				if !existingTables[tbl] || !existingTables[tbl+"_changes"] {
					changedShapes[info.Type] = true
				}
			}
		}

		for _, dropType := range droppedTypes {
			tbl := tableOf(dropType)
			if _, err := tx.Exec(ctx, fmt.Sprintf(`drop table if exists %s, %s cascade`, q(p.schema, tbl), q(p.schema, tbl+"_changes"))); err != nil {
				runErr = err
				return
			}
		}

		// Merge in-memory dirty IDs with durable SQL sequence delta (crash-resume & missed touch safety).
		mergedDirty := map[string]map[string]bool{}
		addDirty := func(typ, id string) {
			if mergedDirty[typ] == nil {
				mergedDirty[typ] = map[string]bool{}
			}
			mergedDirty[typ][id] = true
		}
		for typ, ids := range dirty {
			for id := range ids {
				addDirty(typ, id)
			}
		}
		if seqAdvanced {
			sqlDelta, err := persistence.StateChangedAfter(ctx, tx, p.tenant, priorSeq, meta.appliedSeq)
			if err != nil {
				runErr = err
				return
			}
			for typ, ids := range sqlDelta {
				for _, id := range ids {
					addDirty(typ, id)
				}
			}
		}

		// Cascade dirty source ledgers to their derived BalanceOf tables.
		refreshBalances := map[string]bool{}
		for _, info := range meta.infos {
			if info.BalanceOf != "" && (len(mergedDirty[info.BalanceOf]) > 0 || changedShapes[info.BalanceOf]) {
				refreshBalances[info.Type] = true
			}
		}

		for _, info := range meta.infos {
			if changedShapes[info.Type] || refreshBalances[info.Type] {
				if err := p.reconcileTableDDLAndRebuildType(ctx, tx, s, meta, info); err != nil {
					runErr = err
					return
				}
				continue
			}
			if ids := mergedDirty[info.Type]; len(ids) > 0 {
				if err := p.upsertDeltaRows(ctx, tx, s, meta, info, ids); err != nil {
					runErr = err
					return
				}
			}
		}

		nextSeq := max(priorSeq, meta.appliedSeq)
		cp := persistence.SQLProjectionCheckpoint{
			Tenant:      p.tenant,
			AppliedSeq:  nextSeq,
			Generation:  generation,
			Epoch:       persistence.FormatEpoch,
			TableShapes: meta.shapes,
		}
		if err := persistence.SaveSQLProjectionCheckpoint(ctx, tx, cp); err != nil {
			runErr = err
			return
		}
		if len(changedShapes) > 0 || len(refreshBalances) > 0 || isStartup {
			p.grantInTx(ctx, tx)
		}
		if err := tx.Commit(ctx); err != nil {
			runErr = err
			return
		}
		p.mu.Lock()
		p.appliedSeq = nextSeq
		p.tableShapes = maps.Clone(meta.shapes)
		p.mu.Unlock()
	})
	if readErr != nil {
		return readErr
	}
	return runErr
}

func (p *SQLProjection) Flush(ctx context.Context) error {
	return p.syncIncremental(ctx, false)
}

func (p *SQLProjection) grantInTx(ctx context.Context, tx pgx.Tx) {
	role := ReaderRole(p.tenant)
	if _, err := tx.Exec(ctx, `savepoint sp_projection_grant`); err != nil {
		return
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`do $$ begin
			if not exists (select from pg_roles where rolname = '%s') then create role %s nologin; end if;
		end $$; grant usage on schema %s to %s; grant select on all tables in schema %s to %s`,
		role, role, q(p.schema), q(role), q(p.schema), q(role))); err != nil {
		_, _ = tx.Exec(ctx, `rollback to savepoint sp_projection_grant`)
		log.Printf("projection %s: reader role: %v", p.tenant, err)
		return
	}
	_, _ = tx.Exec(ctx, `release savepoint sp_projection_grant`)
}

func (p *SQLProjection) touch(typ, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dirty[typ] == nil {
		p.dirty[typ] = map[string]bool{}
	}
	p.dirty[typ][id] = true
}

func (p *SQLProjection) writeSQL(info platform.RecordTypeInfo) (string, string) {
	cols := columns(info, nil)
	names, params, updates := make([]string, len(cols)), make([]string, len(cols)), make([]string, 0, len(cols))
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
