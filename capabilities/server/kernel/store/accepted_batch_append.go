package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"platformserver/kernel/protocol"
	"runtime"
	"sync"
	"time"

	pgx "github.com/jackc/pgx/v5"
)

type AcceptedAppend struct {
	Entry      Entry
	Key, Hash  string
	auditSaved bool
	verified   []byte
	source     [32]byte
}

type BatchJournal interface {
	AppendAcceptedBatch(context.Context, string, []AcceptedAppend) ([][]byte, error)
}

func batchIdentities(identify Identify, tenant string, batch []AcceptedAppend) ([]Identity, error) {
	ids := make([]Identity, len(batch))
	seen := make(map[[3]string]bool, len(batch))
	for i, item := range batch {
		id, err := identify(item.Entry.Body)
		if err != nil || item.Entry.Kind != "accepted-result" || id.Tenant != tenant || id.App != item.Entry.App || id.Key != item.Key || id.Key == "" {
			return nil, fmt.Errorf("journal: invalid batch result identity at %d", i)
		}
		if id.Hash != item.Hash {
			return nil, ErrAcceptedConflict
		}
		index := [3]string{id.App, id.Scope, id.Key}
		if seen[index] {
			return nil, fmt.Errorf("journal: duplicate identity within batch")
		}
		seen[index], ids[i] = true, id
	}
	return ids, nil
}

func (j *Postgres) AppendAcceptedBatch(ctx context.Context, tenant string, batch []AcceptedAppend) ([][]byte, error) {
	return j.appendAcceptedBatch(ctx, tenant, batch, func(ctx context.Context, tx pgx.Tx) error { return tx.Commit(ctx) })
}

func (j *Postgres) batchTenantLock(tenant string) *sync.Mutex {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.locks[tenant] == nil {
		j.locks[tenant] = &sync.Mutex{}
	}
	return j.locks[tenant]
}

func (j *Postgres) batchPriors(ctx context.Context, tx pgx.Tx, tenant string, ids []Identity) ([][]byte, error) {
	answers := make([][]byte, len(ids))
	apps, scopes, keys := make([]string, len(ids)), make([]string, len(ids)), make([]string, len(ids))
	for i, id := range ids {
		apps[i], scopes[i], keys[i] = id.App, id.Scope, id.Key
	}
	rows, err := tx.Query(ctx, `select w.ord,coalesce(current.body,convert_to(old.body::text,'UTF8')),current.hash
 from unnest($2::text[],$3::text[],$4::text[]) with ordinality w(app,scope,key,ord)
 left join lateral (select body,hash from runtime_results r where tenant=$1 and r.app=w.app and r.scope=w.scope and r.key=w.key limit 1) current on true
 left join lateral (select body from journal j where current.body is null and tenant=$1 and j.app=w.app and kind='accepted-result'
 and coalesce(body ->> 'key', body #>> '{submission,idempotencyKey}', body #>> '{receipt,submission,idempotencyKey}')=w.key
 and `+acceptedScopeSQL+`=w.scope limit 1) old on true
 where current.body is not null or old.body is not null`, tenant, apps, scopes, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ord int
		var body []byte
		var hash *string
		if err := rows.Scan(&ord, &body, &hash); err != nil {
			return nil, err
		}
		if hash == nil {
			saved, err := j.identify(body)
			if err != nil {
				return nil, err
			}
			hash = &saved.Hash
		}
		if *hash != ids[ord-1].Hash {
			return nil, ErrAcceptedConflict
		}
		answers[ord-1] = body
	}
	return answers, rows.Err()
}

func (j *Postgres) batchPosition(tenant string, position int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.next[tenant] = max(j.next[tenant], position+1)
}

func (j *Postgres) appendAcceptedBatch(ctx context.Context, tenant string, batch []AcceptedAppend, commit func(context.Context, pgx.Tx) error) ([][]byte, error) {
	ids, err := batchIdentities(j.identify, tenant, batch)
	if err != nil || len(batch) == 0 {
		return nil, err
	}
	lock := j.batchTenantLock(tenant)
	lock.Lock()
	defer lock.Unlock()
	tx, err := j.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1),63)`, tenant); err != nil {
		return nil, err
	}
	var position int64
	if err = tx.QueryRow(ctx, `select coalesce(max(seq),0) from journal where tenant=$1`, tenant).Scan(&position); err != nil {
		return nil, err
	}
	var statePosition int64
	stateErr := tx.QueryRow(ctx, `select seq from runtime_tenants where tenant=$1 for update`, tenant).Scan(&statePosition)
	active := stateErr == nil
	if !active && !errors.Is(stateErr, pgx.ErrNoRows) {
		return nil, stateErr
	}
	if active && statePosition != position {
		return nil, fmt.Errorf("tenant state position differs")
	}
	j.mu.Lock()
	next, ready := j.next[tenant]
	j.mu.Unlock()
	answers, err := j.batchPriors(ctx, tx, tenant, ids)
	if err != nil {
		return nil, err
	}
	fresh := make([]bool, len(batch))
	for i := range answers {
		fresh[i] = answers[i] == nil
		batch[i].auditSaved = false
		batch[i].verified = nil
	}
	positions := make([]int64, len(batch))
	var journalBatch pgx.Batch
	for i, item := range batch {
		if !fresh[i] {
			continue
		}
		if !ready || next != position+1 {
			return nil, fmt.Errorf("journal: tenant position changed before batch append")
		}
		e := item.Entry
		position++
		next++
		positions[i] = position
		const insert = `insert into journal (tenant,seq,app,kind,principal,body,at,versions,epoch) values ($1,$2,$3,$4,$5,$6,$7,$8,$9) returning body`
		args := []any{tenant, position, e.App, e.Kind, e.Principal, e.Body, e.At, e.Versions, e.Epoch}
		if active {
			id := ids[i]
			journalBatch.Queue(`with saved as (`+insert+`)
 insert into runtime_results (tenant,app,scope,key,hash,seq,body)
 select $1,$3,$10,$11,$12,$2,convert_to(body::text,'UTF8') from saved returning body`, append(args, id.Scope, id.Key, id.Hash)...)
		} else {
			journalBatch.Queue(insert, args...)
		}
	}
	// JSONB projection and comparison are pure. Overlap them with the INSERT
	// and reuse the result only for the exact bytes returned by PostgreSQL.
	planned := make([][]byte, len(ids))
	deltas := make([]StateDelta, len(ids))
	var projection sync.WaitGroup
	errorsByRow := make([]error, len(batch))
	if active && j.Delta != nil && j.ConcurrentDelta {
		n := min(runtime.GOMAXPROCS(0), 4, (len(ids)+7)/8)
		for start := range n {
			projection.Go(func() {
				for i := start; i < len(ids); i += n {
					if !fresh[i] {
						continue
					}
					source := batch[i].Entry.Body
					body, ok := jsonbText(source)
					if !ok {
						continue
					}
					planned[i] = body
					deltas[i], errorsByRow[i] = j.Delta(body)
					if errorsByRow[i] != nil {
						return
					}
					if StoredJSONEqual(source, body) {
						batch[i].verified = body
						batch[i].source = sha256.Sum256(source)
					}
				}
			})
		}
	}
	defer projection.Wait()
	if journalBatch.Len() > 0 {
		results := tx.SendBatch(ctx, &journalBatch)
		for i := range batch {
			if !fresh[i] {
				continue
			}
			if err := results.QueryRow().Scan(&answers[i]); err != nil {
				_ = results.Close()
				return nil, err
			}
		}
		if err := results.Close(); err != nil {
			return nil, err
		}
	}
	projection.Wait()
	if active {
		var resultBatch pgx.Batch
		targets := map[string][]string{}
		pipeline := true
		for i := range ids {
			if !fresh[i] {
				continue
			}
			if j.Delta == nil {
				return nil, fmt.Errorf("tenant has no state delta owner")
			}
			if !bytes.Equal(answers[i], planned[i]) {
				deltas[i], errorsByRow[i] = j.Delta(answers[i])
			}
			if errorsByRow[i] != nil {
				return nil, errorsByRow[i]
			}
			delta := deltas[i]
			if len(delta.Replacements) > 0 || len(delta.ValueUpdates) > 0 {
				pipeline = false
			}
			for _, r := range delta.Records {
				targets[r.Type] = append(targets[r.Type], r.ID)
			}
		}
		j.forgetTips(tenant)
		j.totals.forget(tenant)
		current := make(map[[2]string]StateCurrent)
		if pipeline {
			for typ, ids := range targets {
				rows, err := stateCurrents(ctx, tx, tenant, typ, ids, nil)
				if err != nil {
					return nil, err
				}
				for id, row := range rows {
					if row.HistoryCount > 0 && row.HistoryHead == "" {
						pipeline = false
						break
					}
					current[[2]string{typ, id}] = row
				}
			}
		}
		for i := range ids {
			if !fresh[i] {
				continue
			}
			delta := deltas[i]
			if pipeline {
				prior := make(map[[2]string]StateCurrent, len(delta.Records))
				for _, r := range delta.Records {
					k := [2]string{r.Type, r.ID}
					prior[k] = current[k]
				}
				_, written, err := j.writeStateInternal(ctx, pipelineTx{&resultBatch}, tenant, positions[i], delta, prior, nil)
				if err != nil {
					return nil, err
				}
				for k, row := range written {
					current[k] = row
				}
			} else if err := j.writeState(ctx, tx, tenant, positions[i], delta); err != nil {
				return nil, err
			}
			batch[i].auditSaved, err = queueAudit(func(sql string, args ...any) error { resultBatch.Queue(sql, args...); return nil }, tenant, batch[i].Entry)
			if err != nil {
				return nil, err
			}
		}
		if resultBatch.Len() > 0 {
			if err := tx.SendBatch(ctx, &resultBatch).Close(); err != nil {
				return nil, err
			}
		}
	}

	if active {
		if _, err := tx.Exec(ctx, `update runtime_tenants set seq=$2 where tenant=$1`, tenant, position); err != nil {
			return nil, err
		}
	}
	if err = commit(ctx, tx); err != nil {
		_ = tx.Rollback(context.Background())
		if errors.Is(err, pgx.ErrTxCommitRollback) {
			return nil, err
		}
		return j.resolveAcceptedBatch(ctx, tenant, ids, fresh, err)
	}
	j.batchPosition(tenant, position)
	return answers, nil
}

func (j *Postgres) resolveAcceptedBatch(ctx context.Context, tenant string, ids []Identity, fresh []bool, commitErr error) ([][]byte, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	unknown := func(err error) ([][]byte, error) { return nil, fmt.Errorf("%w: %v", ErrCommitUnknown, err) }
	tx, err := j.pool.Begin(ctx)
	if err != nil {
		return unknown(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1),63)`, tenant); err != nil {
		return unknown(err)
	}
	answers, err := j.batchPriors(ctx, tx, tenant, ids)
	if err != nil {
		return unknown(err)
	}
	newCount, savedCount := 0, 0
	for i := range ids {
		if fresh[i] {
			newCount++
			if answers[i] != nil {
				savedCount++
			}
		} else if answers[i] == nil {
			return unknown(fmt.Errorf("previous result disappeared"))
		}
	}
	if newCount > 0 && savedCount == 0 {
		return nil, fmt.Errorf("batch rolled back: %w", commitErr)
	}
	if savedCount != newCount {
		return unknown(fmt.Errorf("incomplete committed batch"))
	}
	var position int64
	if err = tx.QueryRow(ctx, `select coalesce(max(seq),0) from journal where tenant=$1`, tenant).Scan(&position); err != nil {
		return unknown(err)
	}
	j.batchPosition(tenant, position)
	return answers, nil
}

func (item AcceptedAppend) AuditSaved() bool { return item.auditSaved }
func (item AcceptedAppend) Matches(raw []byte) bool {
	return (len(item.verified) > 0 && item.source == sha256.Sum256(item.Entry.Body) && bytes.Equal(raw, item.verified)) || StoredJSONEqual(raw, item.Entry.Body)
}
func StoredJSONEqual(a, b json.RawMessage) bool {
	x, e := protocol.CanonicalDigest(a)
	y, f := protocol.CanonicalDigest(b)
	return e == nil && f == nil && x == y
}
