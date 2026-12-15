package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	pgx "github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"platformserver/platform"
	"strings"
	"time"
)

var stateSchema = []string{

	`create table if not exists runtime_tenants (tenant text primary key, seq bigint not null)`,
	`create table if not exists runtime_records (tenant text not null, type text not null, id text not null, image bytea not null, query jsonb not null, history_count integer not null, seq bigint not null default 0, primary key(tenant,type,id))`,
	`alter table runtime_records add column if not exists seq bigint not null default 0`,
	`alter table runtime_records add column if not exists history_head text not null default ''`,
	`create index if not exists runtime_records_query on runtime_records using gin (query)`,
	`create index if not exists runtime_records_position on runtime_records (tenant,type,seq,id)`,
	`create table if not exists runtime_history (tenant text not null, type text not null, id text not null, pos integer not null, image bytea not null, query jsonb not null, primary key(tenant,type,id,pos))`,
	`create table if not exists runtime_changes (tenant text not null, app text not null, id text not null, key text not null, num integer not null, image bytea not null, primary key(tenant,app,id), unique(tenant,app,key), unique(tenant,app,num))`,
	`create table if not exists runtime_values (tenant text not null, owner text not null, key text not null, image bytea not null, query jsonb not null, primary key(tenant,owner,key))`,
	`alter table runtime_values add column if not exists seq bigint not null default 0`,
	`create table if not exists runtime_results (tenant text not null, app text not null, scope text not null, key text not null, hash text not null, seq bigint not null, body bytea not null, primary key(tenant,app,scope,key))`,
}

func init() {
	stateSchema = append(stateSchema, uniqueStateSchema...)
	stateSchema = append(stateSchema, stateSnapshotSchema...)
	stateSchema = append(stateSchema, valueSelectionSchema...)
	stateSchema = append(stateSchema, workMessagesSchema...)
	stateSchema = append(stateSchema, sqlProjectionSchema...)
	stateSchema = append(stateSchema, `alter table runtime_tenants add column if not exists format integer not null default 1`)
	stateSchema = append(stateSchema, `alter table runtime_tenants add column if not exists epoch integer not null default 1`)
}

func purgeDerivedRuntimeState(ctx context.Context, tx pgx.Tx, tenant string) error {
	for _, table := range []string{
		"runtime_sql_projections",
		"runtime_snapshot_records",
		"runtime_snapshot_unique",
		"runtime_snapshot_values",
		"runtime_snapshot_changes",
		"runtime_snapshot_meta",
		"runtime_work_messages",
		"runtime_unique",
		"runtime_unique_formats",
		"runtime_results",
		"runtime_values",
		"runtime_changes",
		"runtime_history",
		"runtime_records",
		"runtime_tenants",
	} {
		if _, err := tx.Exec(ctx, `delete from `+table+` where tenant=$1`, tenant); err != nil {
			return err
		}
	}
	return nil
}

func (j *Postgres) InitializeState(ctx context.Context, tenant string, position int64, delta StateDelta) error {
	tx, err := j.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1), 63)`, tenant); err != nil {
		return err
	}
	var latest int64
	if err = tx.QueryRow(ctx, `select coalesce(max(seq),0) from journal where tenant=$1`, tenant).Scan(&latest); err != nil {
		return err
	}
	if latest != position {
		return fmt.Errorf("tenant %s changed during state migration: %d/%d", tenant, latest, position)
	}
	var saved int64
	var savedEpoch int
	inserted := false
	err = tx.QueryRow(ctx, `select seq, epoch from runtime_tenants where tenant=$1 for update`, tenant).Scan(&saved, &savedEpoch)
	if err == nil && savedEpoch != FormatEpoch {
		if err = purgeDerivedRuntimeState(ctx, tx, tenant); err != nil {
			return err
		}
		err = pgx.ErrNoRows
	}
	if errors.Is(err, pgx.ErrNoRows) {
		inserted = true
		if err = j.writeState(ctx, tx, tenant, position, delta); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `insert into runtime_results (tenant,app,scope,key,hash,seq,body)
   select tenant,app,`+acceptedScopeSQL+`,coalesce(body->>'key',body#>>'{submission,idempotencyKey}',body#>>'{receipt,submission,idempotencyKey}'),body->>'requestHash',seq,convert_to(body::text,'UTF8') from journal where tenant=$1 and kind='accepted-result'`, tenant); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `insert into runtime_tenants (tenant,seq,format,epoch) values ($1,$2,3,$3)`, tenant, position, FormatEpoch); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if saved != position {
		return fmt.Errorf("tenant %s SQL state is at %d, journal at %d", tenant, saved, position)
	}
	if err = requireStateFormat(ctx, tx, tenant); err != nil {
		return err
	}
	if err = j.compareState(ctx, tx, tenant, position, delta); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	if inserted && len(delta.Records) >= 256 {
		now := time.Now().UnixNano()
		prev := j.lastAnalyzeNano.Load()
		if now-prev >= int64(5*time.Second) && j.lastAnalyzeNano.CompareAndSwap(prev, now) {
			_, _ = j.pool.Exec(ctx, `vacuum analyze runtime_records, runtime_history, runtime_results, runtime_changes, journal`)
		} else {
			_, _ = j.pool.Exec(ctx, `vacuum runtime_records`)
		}
	}
	return nil
}

func requireStateFormat(ctx context.Context, tx pgx.Tx, tenant string) error {
	var format, epoch int
	if err := tx.QueryRow(ctx, `select format, epoch from runtime_tenants where tenant=$1`, tenant).Scan(&format, &epoch); err != nil {
		return err
	}
	if format != 3 || epoch != FormatEpoch {
		return fmt.Errorf("tenant %s has SQL state format %d/epoch %d; this host reads format 3/epoch %d", tenant, format, epoch, FormatEpoch)
	}
	return nil
}

func (j *Postgres) StatePosition(ctx context.Context, tenant string) (int64, bool, error) {
	var position int64
	var epoch int
	err := j.pool.QueryRow(ctx, `select seq, epoch from runtime_tenants where tenant=$1`, tenant).Scan(&position, &epoch)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && epoch != FormatEpoch) {
		return 0, false, nil
	}
	return position, err == nil, err
}

func (j *Postgres) RestoreState(ctx context.Context, tenant string, position int64, prefix StateCheckpoint, full StateDelta) error {
	tx, err := j.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1),63)`, tenant); err != nil {
		return err
	}
	var latest, saved int64
	if err = tx.QueryRow(ctx, `select coalesce(max(seq),0) from journal where tenant=$1`, tenant).Scan(&latest); err != nil {
		return err
	}
	if latest != position {
		return fmt.Errorf("tenant %s changed during state recovery: %d/%d", tenant, latest, position)
	}
	if err = tx.QueryRow(ctx, `select seq from runtime_tenants where tenant=$1 for update`, tenant).Scan(&saved); err != nil {
		return err
	}
	if saved == position {
		if err = requireStateFormat(ctx, tx, tenant); err != nil {
			return err
		}
		if err = j.compareState(ctx, tx, tenant, position, full); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if saved != prefix.Position || saved < 0 || saved >= position {
		return fmt.Errorf("tenant %s SQL recovery predecessor differs: %d/%d/%d", tenant, saved, prefix.Position, position)
	}
	if err = requireStateFormat(ctx, tx, tenant); err != nil {
		return err
	}
	if err = j.compareState(ctx, tx, tenant, prefix.Position, prefix.Delta); err != nil {
		return fmt.Errorf("SQL recovery prefix: %w", err)
	}
	if j.Delta == nil {
		return fmt.Errorf("tenant %s has no state delta owner", tenant)
	}
	type retainedResult struct {
		position  int64
		app, kind string
		raw       []byte
	}
	rows, err := tx.Query(ctx, `select seq,app,kind,body from journal where tenant=$1 and seq>$2 and seq<=$3 order by seq`, tenant, saved, position)
	if err != nil {
		return err
	}
	var suffix []retainedResult
	for rows.Next() {
		var result retainedResult
		if err = rows.Scan(&result.position, &result.app, &result.kind, &result.raw); err != nil {
			rows.Close()
			return err
		}
		suffix = append(suffix, result)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	next := saved + 1
	for _, result := range suffix {
		if result.position != next || result.kind != "accepted-result" {
			return fmt.Errorf("tenant %s recovery requires a contiguous accepted-result at %d", tenant, next)
		}
		identity, err := j.identify(result.raw)
		if err != nil || identity.Tenant != tenant || identity.App != result.app || identity.Key == "" || identity.Hash == "" {
			return fmt.Errorf("tenant %s invalid retained result at %d: %v", tenant, next, err)
		}
		delta, err := j.Delta(result.raw)
		if err != nil {
			return fmt.Errorf("tenant %s retained state delta at %d: %w", tenant, next, err)
		}
		if err = j.writeState(ctx, tx, tenant, next, delta); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `insert into runtime_results (tenant,app,scope,key,hash,seq,body) values ($1,$2,$3,$4,$5,$6,$7)`, tenant, identity.App, identity.Scope, identity.Key, identity.Hash, next, result.raw); err != nil {
			return err
		}
		next++
	}
	if next != position+1 {
		return fmt.Errorf("tenant %s recovery suffix is incomplete", tenant)
	}
	if err = j.compareState(ctx, tx, tenant, position, full); err != nil {
		return fmt.Errorf("SQL recovered state: %w", err)
	}
	if err = tx.QueryRow(ctx, `select coalesce(max(seq),0) from journal where tenant=$1`, tenant).Scan(&latest); err != nil {
		return err
	}
	if latest != position {
		return fmt.Errorf("tenant %s changed during state recovery: %d/%d", tenant, latest, position)
	}
	if _, err = tx.Exec(ctx, `update runtime_tenants set seq=$2 where tenant=$1`, tenant, position); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (j *Postgres) compareState(ctx context.Context, tx pgx.Tx, tenant string, position int64, d StateDelta) error {
	var count int
	if err := tx.QueryRow(ctx, `select count(*) from runtime_records where tenant=$1`, tenant).Scan(&count); err != nil {
		return err
	}
	if count != len(d.Records) {
		return fmt.Errorf("tenant %s current record count differs: %d/%d", tenant, count, len(d.Records))
	}
	for _, r := range d.Records {
		var equal bool
		var n int
		var storedHead string
		var original []byte
		if err := tx.QueryRow(ctx, `select query=$4::jsonb,history_count,history_head,image from runtime_records where tenant=$1 and type=$2 and id=$3`, tenant, r.Type, r.ID, []byte(r.Image)).Scan(&equal, &n, &storedHead, &original); err != nil {
			return err
		}
		if !equal || !sameJSON(original, r.Image) || n != len(r.History) {
			return fmt.Errorf("tenant %s state differs for %s/%s", tenant, r.Type, r.ID)
		}
		rows, err := tx.Query(ctx, `select pos, query from runtime_history where tenant=$1 and type=$2 and id=$3 order by pos`, tenant, r.Type, r.ID)
		if err != nil {
			return err
		}
		at := 0
		head := platform.EmptyRecordHistory
		for rows.Next() {
			var pos int
			var raw []byte
			if err = rows.Scan(&pos, &raw); err != nil {
				rows.Close()
				return err
			}
			if pos != at || at >= len(r.History) || !sameJSON(raw, r.History[at]) {
				rows.Close()
				return fmt.Errorf("tenant %s history differs for %s/%s at %d", tenant, r.Type, r.ID, at)
			}
			head, err = platform.AppendRecordHistory(head, at, raw)
			if err != nil {
				rows.Close()
				return err
			}
			at++
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if at != n {
			return fmt.Errorf("tenant %s history is incomplete", tenant)
		}
		if storedHead != "" && storedHead != head || r.HistoryHead != "" && r.HistoryHead != head {
			return fmt.Errorf("tenant %s history chain differs for %s/%s", tenant, r.Type, r.ID)
		}
		if storedHead == "" {
			if _, err = tx.Exec(ctx, `update runtime_records set history_head=$4 where tenant=$1 and type=$2 and id=$3`, tenant, r.Type, r.ID, head); err != nil {
				return err
			}
		}
	}
	for _, c := range d.Changes {
		var raw []byte
		if err := tx.QueryRow(ctx, `select image from runtime_changes where tenant=$1 and app=$2 and id=$3 and key=$4 and num=$5`, tenant, c.App, c.ID, c.Key, c.Index).Scan(&raw); err != nil {
			return err
		}
		if !bytes.Equal(raw, c.Image) {
			return fmt.Errorf("tenant %s receipt differs: %s/%s", tenant, c.App, c.ID)
		}
	}
	legacyProjected := map[string]bool{}
	for _, v := range d.Values {
		if rest, ok := strings.CutPrefix(v.Owner, "app-state:"); ok {
			if idx := strings.IndexByte(rest, ':'); idx > 0 && legacyProjected[rest[:idx]] {
				continue
			}
		}
		var saved []byte
		var queryEqual bool
		wantQuery := stateValueQueryJSON(v.Image)
		if err := tx.QueryRow(ctx, `select image, (query=$4::jsonb or query=convert_from($5::bytea,'UTF8')::jsonb) from runtime_values where tenant=$1 and owner=$2 and key=$3`, tenant, v.Owner, v.Key, wantQuery, []byte(v.Image)).Scan(&saved, &queryEqual); err != nil {
			return err
		}
		if !queryEqual || !sameJSON(saved, v.Image) {
			if v.Owner == "app-state" && matchesLegacyProjectedState(saved, v.Image) {
				legacyProjected[v.Key] = true
				continue
			}
			return fmt.Errorf("tenant %s owner state differs: %s/%s", tenant, v.Owner, v.Key)
		}
	}
	return j.compareUnique(ctx, tx, tenant, position, d.Unique)
}

func matchesLegacyProjectedState(saved, expected []byte) bool {
	if !bytes.Contains(expected, []byte(`"projection"`)) {
		return false
	}
	var hdr struct {
		Projection int    `json:"projection"`
		Digest     string `json:"digest"`
	}
	if json.Unmarshal(expected, &hdr) != nil || hdr.Projection != 1 || hdr.Digest == "" {
		return false
	}
	sum := sha256.Sum256(saved)
	return hex.EncodeToString(sum[:]) == hdr.Digest
}

func sameJSON(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return json.Valid(a)
	}
	var x, y any
	dx := json.NewDecoder(bytes.NewReader(a))
	dx.UseNumber()
	dy := json.NewDecoder(bytes.NewReader(b))
	dy.UseNumber()
	if dx.Decode(&x) != nil || dy.Decode(&y) != nil {
		return false
	}
	ax, _ := json.Marshal(x)
	by, _ := json.Marshal(y)
	return bytes.Equal(ax, by)
}

type stateTx interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
}

func (j *Postgres) writeState(ctx context.Context, tx stateTx, tenant string, position int64, d StateDelta) error {
	j.forgetTips(tenant)
	j.totals.forget(tenant)
	_, _, err := j.writeStateInternal(ctx, tx, tenant, position, d, nil, nil)
	return err
}

// writeStateInternal reads the prior rows unless the caller fetched them already,
// and queues after's statements behind the state writes in the last batch.
func (j *Postgres) writeStateInternal(ctx context.Context, tx stateTx, tenant string, position int64, d StateDelta, fetched map[[2]string]StateCurrent, after func(func(string, ...any) error) error, valuesOut ...*map[[2]string]valueTip) (priors, written map[[2]string]StateCurrent, err error) {
	type historyTip struct {
		count int
		head  string
	}
	for _, r := range d.Records {
		if _, ok := fetched[[2]string{r.Type, r.ID}]; !ok {
			fetched = nil
			break
		}
	}
	tips := make(map[[2]string]historyTip, len(d.Records))
	priors = fetched
	for key, cur := range fetched {
		tips[key] = historyTip{count: cur.HistoryCount, head: cur.HistoryHead}
	}
	if fetched == nil && len(d.Records) != 0 {
		priors = make(map[[2]string]StateCurrent, len(d.Records))
		types, ids := make([]string, len(d.Records)), make([]string, len(d.Records))
		for i, record := range d.Records {
			types[i], ids[i] = record.Type, record.ID
			priors[[2]string{record.Type, record.ID}] = StateCurrent{}
		}
		rows, err := tx.Query(ctx, `select r.type,r.id,r.image,r.history_count,r.history_head,r.seq from runtime_records r
			join unnest($2::text[],$3::text[]) as wanted(type,id) using(type,id) where r.tenant=$1`, tenant, types, ids)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var typ, id string
			var cur StateCurrent
			if err := rows.Scan(&typ, &id, &cur.Image, &cur.HistoryCount, &cur.HistoryHead, &cur.Position); err != nil {
				rows.Close()
				return nil, nil, err
			}
			key := [2]string{typ, id}
			tips[key] = historyTip{count: cur.HistoryCount, head: cur.HistoryHead}
			priors[key] = cur
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	}
	var batch pgx.Batch
	flush := func() error {
		if batch.Len() == 0 {
			return nil
		}
		err := tx.SendBatch(ctx, &batch).Close()
		batch = pgx.Batch{}
		return err
	}
	queue := func(sql string, args ...any) error {
		batch.Queue(sql, args...)
		if batch.Len() == 256 {
			return flush()
		}
		return nil
	}
	for _, r := range d.Records {
		key := [2]string{r.Type, r.ID}
		tip := tips[key]
		n, head := tip.count, tip.head
		var err error
		base, h := r.HistoryBase, r.History
		if base < 0 {
			base = n
			if len(h) < n {
				return nil, nil, fmt.Errorf("record history shrank: %s/%s", r.Type, r.ID)
			}
			h = h[n:]
		} else if base != n {
			return nil, nil, fmt.Errorf("record history predecessor differs: %s/%s (%d/%d)", r.Type, r.ID, base, n)
		}
		if n == 0 && head == "" {
			head = platform.EmptyRecordHistory
		}
		if head == "" {
			if r.HistoryPrior != "" {
				return nil, nil, fmt.Errorf("record history head was not initialized")
			}
			head = platform.EmptyRecordHistory
			prefix, err := tx.Query(ctx, `select image from runtime_history where tenant=$1 and type=$2 and id=$3 order by pos`, tenant, r.Type, r.ID)
			if err != nil {
				return nil, nil, err
			}
			at := 0
			for prefix.Next() {
				var raw []byte
				if err = prefix.Scan(&raw); err != nil {
					prefix.Close()
					return nil, nil, err
				}
				head, err = platform.AppendRecordHistory(head, at, raw)
				if err != nil {
					prefix.Close()
					return nil, nil, err
				}
				at++
			}
			err = prefix.Err()
			prefix.Close()
			if err != nil {
				return nil, nil, err
			}
			if at != n {
				return nil, nil, fmt.Errorf("record history prefix is incomplete")
			}
		}
		if r.HistoryPrior != "" && head != r.HistoryPrior {
			return nil, nil, fmt.Errorf("record history chain predecessor differs")
		}
		for i, image := range h {
			head, err = platform.AppendRecordHistory(head, base+i, image)
			if err != nil {
				return nil, nil, err
			}
		}
		if r.HistoryHead != "" && head != r.HistoryHead {
			return nil, nil, fmt.Errorf("record history appended chain differs")
		}
		for i, image := range h {
			if err := queue(`insert into runtime_history (tenant,type,id,pos,image,query) values ($1,$2,$3,$4,$5,$6::jsonb)`, tenant, r.Type, r.ID, base+i, []byte(image), string(image)); err != nil {
				return nil, nil, err
			}
		}
		if err := queue(`insert into runtime_records (tenant,type,id,image,query,history_count,seq,history_head) values ($1,$2,$3,$4,$5::jsonb,$6,$7,$8) on conflict(tenant,type,id) do update set image=excluded.image,query=excluded.query,history_count=excluded.history_count,seq=excluded.seq,history_head=excluded.history_head`, tenant, r.Type, r.ID, []byte(r.Image), string(r.Image), base+len(h), position, head); err != nil {
			return nil, nil, err
		}
		tips[key] = historyTip{base + len(h), head}
		if written == nil {
			written = make(map[[2]string]StateCurrent, len(d.Records))
		}
		written[key] = StateCurrent{Image: r.Image, HistoryCount: base + len(h), HistoryHead: head, Position: position}
	}
	if len(d.Replacements) > 0 {
		if err := flush(); err != nil {
			return nil, nil, err
		}
	}
	for _, replacement := range d.Replacements {
		var image []byte
		if err := tx.QueryRow(ctx, `select image from runtime_records where tenant=$1 and type=$2 and id=$3`, tenant, replacement.Type, replacement.ID).Scan(&image); err != nil {
			return nil, nil, err
		}
		replaced, err := ReplaceStateRecordValue(image, replacement)
		if err != nil {
			return nil, nil, err
		}
		if _, err = tx.Exec(ctx, `update runtime_records set image=$4,query=$5::jsonb,seq=$6 where tenant=$1 and type=$2 and id=$3`, tenant, replacement.Type, replacement.ID, []byte(replaced), string(replaced), position); err != nil {
			return nil, nil, err
		}
	}
	for _, c := range d.Changes {
		if err := queue(`insert into runtime_changes (tenant,app,id,key,num,image) values ($1,$2,$3,$4,
			coalesce(nullif($5::int,0),(select coalesce(max(num),0)+1 from runtime_changes where tenant=$1 and app=$2)), $6)`, tenant, c.App, c.ID, c.Key, c.Index, c.Image); err != nil {
			return nil, nil, err
		}
	}
	recordValueTip := func(owner, key string, img []byte, owned bool) {
		if len(valuesOut) > 0 && valuesOut[0] != nil {
			if *valuesOut[0] == nil {
				*valuesOut[0] = make(map[[2]string]valueTip, len(d.Values)+len(d.ValueUpdates))
			}
			if _, already := (*valuesOut[0])[[2]string{owner, key}]; already && !owned {
				return
			}
			(*valuesOut[0])[[2]string{owner, key}] = newValueTip(img, position, owned)
		}
	}
	for _, v := range d.Values {
		if err := queue(`insert into runtime_values (tenant,owner,key,image,query,seq) values ($1,$2,$3,$4,$5::jsonb,$6) on conflict(tenant,owner,key) do update set image=excluded.image,query=excluded.query,seq=excluded.seq`, tenant, v.Owner, v.Key, []byte(v.Image), stateValueQueryJSON(v.Image), position); err != nil {
			return nil, nil, err
		}
		if !strings.HasPrefix(v.Owner, "app-state:") {
			recordValueTip(v.Owner, v.Key, v.Image, false)
		}
	}
	if len(d.ValueUpdates) > 0 {
		if err := flush(); err != nil {
			return nil, nil, err
		}
	}
	for _, update := range d.ValueUpdates {
		var image []byte
		if err := tx.QueryRow(ctx, `select image from runtime_values where tenant=$1 and owner=$2 and key=$3`, tenant, update.Owner, update.Key).Scan(&image); err != nil {
			return nil, nil, err
		}
		updated, err := update.Apply(image)
		if err != nil {
			return nil, nil, err
		}
		if _, err = tx.Exec(ctx, `update runtime_values set image=$4,query=$5::jsonb,seq=$6 where tenant=$1 and owner=$2 and key=$3`, tenant, update.Owner, update.Key, []byte(updated), stateValueQueryJSON(updated), position); err != nil {
			return nil, nil, err
		}
		recordValueTip(update.Owner, update.Key, updated, true)
	}
	if err := j.queueUnique(queue, tenant, position, d.Unique); err != nil {
		return nil, nil, err
	}
	if err := j.queueWorkMessages(queue, tenant, d.Records); err != nil {
		return nil, nil, err
	}
	if after != nil {
		if err := after(queue); err != nil {
			return nil, nil, err
		}
	}
	return priors, written, flush()
}

func (j *Postgres) StateRecord(ctx context.Context, tenant, typ, id string) (json.RawMessage, error) {
	return stateRecord(ctx, j.pool, tenant, typ, id)
}

func stateRecord(ctx context.Context, db stateQueries, tenant, typ, id string) (json.RawMessage, error) {
	current, err := stateCurrent(ctx, db, tenant, typ, id)
	return current.Image, err
}

func stateCurrent(ctx context.Context, db stateQueries, tenant, typ, id string) (StateCurrent, error) {
	var current StateCurrent
	err := db.QueryRow(ctx, `select image,history_count,history_head,seq from runtime_records where tenant=$1 and type=$2 and id=$3`, tenant, typ, id).Scan(&current.Image, &current.HistoryCount, &current.HistoryHead, &current.Position)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return current, err
}

func stateCurrents(ctx context.Context, db stateQueries, tenant, typ string, ids []string, snapshot *int64) (map[string]StateCurrent, error) {
	table, where := "runtime_records", "tenant=$1 and type=$2 and id=wanted.key"
	args := []any{tenant, typ, ids}
	if snapshot != nil {
		table = "runtime_snapshot_records"
		where += " and snapshot_seq=$4"
		args = append(args, *snapshot)
	}
	rows, err := db.Query(ctx, `select r.* from unnest($3::text[]) as wanted(key) cross join lateral (select id,image,history_count,history_head,seq from `+table+` where `+where+` limit 1) r`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]StateCurrent, len(ids))
	for rows.Next() {
		var id string
		var current StateCurrent
		if err := rows.Scan(&id, &current.Image, &current.HistoryCount, &current.HistoryHead, &current.Position); err != nil {
			return nil, err
		}
		out[id] = current
	}
	return out, rows.Err()
}

func stateWindow(ctx context.Context, db stateQueries, tenant, typ string, window StateWindow, snapshot *int64, total int, includeRecords bool) (StateWindowResult, error) {
	if !window.UnfilteredIDOrder() {
		return stateWindowPushed(ctx, db, tenant, typ, window, snapshot, includeRecords, total)
	}
	table, where := "runtime_records", "tenant=$1 and type=$2 and ($3::boolean or not query @> '{\"value\":{\"archived\":true}}'::jsonb)"
	args := []any{tenant, typ, window.Archived}
	if snapshot != nil {
		table = "runtime_snapshot_records"
		where += " and snapshot_seq=$4"
		args = append(args, *snapshot)
	}
	out := StateWindowResult{Total: total}
	if total < 0 {
		if err := db.QueryRow(ctx, `select count(*) from `+table+` where `+where, args...).Scan(&out.Total); err != nil {
			return out, err
		}
	}
	if window.Limit == 0 {
		return out, nil
	}
	order := "asc"
	if window.Descending {
		order = "desc"
	}
	cols := "id"
	if includeRecords {
		cols = "id,image,history_count,history_head,seq"
	}
	query := fmt.Sprintf(`select %s from %s where %s order by id %s offset $%d limit $%d`, cols, table, where, order, len(args)+1, len(args)+2)
	rows, err := db.Query(ctx, query, append(args, window.Offset, window.Limit)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if includeRecords {
			var cur StateCurrent
			if err := rows.Scan(&id, &cur.Image, &cur.HistoryCount, &cur.HistoryHead, &cur.Position); err != nil {
				return out, err
			}
			if out.Records == nil {
				out.Records = make(map[string]StateCurrent, min(window.Limit, 64))
			}
			out.Records[id] = cur
		} else if err := rows.Scan(&id); err != nil {
			return out, err
		}
		out.IDs = append(out.IDs, id)
	}
	return out, rows.Err()
}
func (j *Postgres) StateHistory(ctx context.Context, tenant, typ, id string, after, through int) ([]json.RawMessage, error) {
	return stateHistory(ctx, j.pool, tenant, typ, id, after, through)
}

func stateHistory(ctx context.Context, db stateQueries, tenant, typ, id string, after, through int) ([]json.RawMessage, error) {
	rows, err := db.Query(ctx, `select pos,image from runtime_history where tenant=$1 and type=$2 and id=$3 and pos>=$4 and pos<$5 order by pos`, tenant, typ, id, after, through)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var pos int
		var raw []byte
		if err = rows.Scan(&pos, &raw); err != nil {
			return nil, err
		}
		if pos != after+len(out) {
			return nil, fmt.Errorf("record history has a missing entry")
		}
		out = append(out, json.RawMessage(raw))
	}
	if err = rows.Err(); err == nil && len(out) != through-after {
		err = fmt.Errorf("record history is incomplete: %d/%d", len(out), through-after)
	}
	return out, err
}
func (j *Postgres) StateChanges(ctx context.Context, tenant, app, key, id string, through int) ([][]byte, error) {
	return stateChanges(ctx, j.pool, tenant, app, key, id, through)
}

func stateChanges(ctx context.Context, db stateQueries, tenant, app, key, id string, through int) ([][]byte, error) {
	if key != "" || id != "" {
		column, value := "key", key
		if key == "" {
			column, value = "id", id
		}
		query := `select num,image from
			(select id,key,num,image from runtime_changes where tenant=$1 and app=$2 and ` + column + ` >= $3
			order by ` + column + ` limit 1) point where ` + column + ` = $3`
		args := []any{tenant, app, value}
		if key != "" && id != "" {
			query, args = query+` and id=$4`, append(args, id)
		}
		var number int
		var raw []byte
		err := db.QueryRow(ctx, query, args...).Scan(&number, &raw)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && number > through {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return [][]byte{raw}, nil
	}
	rows, err := db.Query(ctx, `select image from runtime_changes where tenant=$1 and app=$2 and num<=$3 order by num`, tenant, app, through)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, rows.Err()
}
func (j *Postgres) StateValue(ctx context.Context, tenant, owner, key string, through int64) (json.RawMessage, error) {
	return stateValue(ctx, j.pool, tenant, owner, key, through)
}

func stateValue(ctx context.Context, db stateQueries, tenant, owner, key string, through int64) (json.RawMessage, error) {
	var raw []byte
	err := db.QueryRow(ctx, `select image from runtime_values where tenant=$1 and owner=$2 and key=$3 and ($4<0 or seq<=$4)`, tenant, owner, key, through).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return raw, err
}
func (j *Postgres) StateValues(ctx context.Context, tenant, owner string, through int64) (map[string]json.RawMessage, error) {
	return stateValues(ctx, j.pool, tenant, owner, through)
}

func stateValues(ctx context.Context, db stateQueries, tenant, owner string, through int64) (map[string]json.RawMessage, error) {
	rows, err := db.Query(ctx, `select key,image from runtime_values where tenant=$1 and owner=$2 and ($3<0 or seq<=$3)`, tenant, owner, through)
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

func (j *Postgres) StateCandidates(ctx context.Context, tenant, typ string, filters []StateFilter, after string, limit int, applied int64) ([]string, error) {
	return stateCandidates(ctx, j.pool, tenant, typ, filters, after, limit, applied)
}

func stateCandidates(ctx context.Context, db stateQueries, tenant, typ string, filters []StateFilter, after string, limit int, applied int64) ([]string, error) {
	args := []any{tenant, typ, after, limit, applied}
	conditions := []string{}
	for _, f := range filters {
		choices := []string{}
		for _, value := range f.Values {
			var contains any = value
			if f.List {
				contains = []string{value}
			}
			for i := len(f.Path) - 1; i >= 0; i-- {
				contains = map[string]any{f.Path[i]: contains}
			}
			raw, _ := json.Marshal(contains)
			args = append(args, raw)
			choices = append(choices, fmt.Sprintf(`query @> $%d::jsonb`, len(args)))
		}
		if !f.List {
			for _, value := range f.Values {
				if value == "" {
					args = append(args, f.Path)
					choices = append(choices, fmt.Sprintf(`query #> $%d::text[] is null`, len(args)))
					break
				}
			}
		}
		if len(choices) == 0 {
			conditions = append(conditions, "false")
		} else {
			conditions = append(conditions, "("+strings.Join(choices, " or ")+")")
		}
	}
	where := "true"
	if len(conditions) > 0 {
		where = strings.Join(conditions, " and ")
	}
	rows, err := db.Query(ctx, `select id from runtime_records where tenant=$1 and type=$2 and id>$3 and (`+where+` or ($5::bigint >= 0 and seq>$5) or query ? 'projection') order by id limit $4`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
