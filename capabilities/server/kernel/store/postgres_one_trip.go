package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	tenantTipsLimit = 1024
	tipsTenantLimit = 64
)

// tenantTips are the runtime_records rows this journal last wrote for a tenant, as
// they stood at position. They let an append know its prior rows without reading
// them; the append checks them against SQL inside its own transaction.
type tenantTips struct {
	position int64
	rows     map[[2]string]StateCurrent
}

func (j *Postgres) forgetTips(tenant string) {
	j.mu.Lock()
	delete(j.tips, tenant)
	j.mu.Unlock()
}

func (j *Postgres) rememberTips(tenant string, position int64, d StateDelta, written map[[2]string]StateCurrent) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(d.Replacements) > 0 || len(written) > tenantTipsLimit {
		delete(j.tips, tenant)
		return
	}
	if j.tips == nil {
		j.tips = map[string]*tenantTips{}
	}
	if j.tips[tenant] == nil && len(j.tips) >= tipsTenantLimit {
		for other := range j.tips {
			delete(j.tips, other)
			break
		}
	}
	current := j.tips[tenant]
	if current == nil || current.position != position-1 || len(current.rows)+len(written) > tenantTipsLimit {
		current = &tenantTips{rows: make(map[[2]string]StateCurrent, len(written))}
		j.tips[tenant] = current
	}
	current.position = position
	for key, row := range written {
		current.rows[key] = row
	}
}

func (j *Postgres) priorTips(tenant string, position int64, d StateDelta) (map[[2]string]StateCurrent, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	current := j.tips[tenant]
	if current == nil || current.position != position {
		return nil, false
	}
	priors := make(map[[2]string]StateCurrent, len(d.Records))
	for _, r := range d.Records {
		row, ok := current.rows[[2]string{r.Type, r.ID}]
		if !ok {
			return nil, false
		}
		priors[[2]string{r.Type, r.ID}] = row
	}
	return priors, true
}

// errPipelineRead stops an append whose state write must read SQL midway, which one
// round trip cannot do.
var errPipelineRead = errors.New("state write reads inside the transaction")

type pipelineTx struct{ batch *pgx.Batch }

func (p pipelineTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errPipelineRead
}

func (p pipelineTx) QueryRow(context.Context, string, ...any) pgx.Row {
	return pipelineRow{}
}

func (p pipelineTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errPipelineRead
}

func (p pipelineTx) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	p.batch.QueuedQueries = append(p.batch.QueuedQueries, b.QueuedQueries...)
	return pipelineResults{}
}

type pipelineRow struct{}

func (pipelineRow) Scan(...any) error { return errPipelineRead }

type pipelineResults struct{}

func (pipelineResults) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, nil }
func (pipelineResults) Query() (pgx.Rows, error)         { return nil, errPipelineRead }
func (pipelineResults) QueryRow() pgx.Row                { return pipelineRow{} }
func (pipelineResults) Close() error                     { return nil }

// appendInOneTrip commits an accepted result for an active tenant in one round trip
// when the stored body and the prior rows are known in advance: the body is sent in
// jsonb's own text and the prior rows come from the tips this journal wrote. Guards in
// the same transaction fail it unless SQL holds exactly those, and a failed guard
// rolls back and leaves the append to the two-round-trip path.
func (j *Postgres) appendInOneTrip(ctx context.Context, tenant string, seq int64, e Entry, scope, key, hash string, read func() (*AcceptedWrite, error)) (*AcceptedWrite, bool, error) {
	if j.Delta == nil {
		return nil, false, nil
	}
	body, ok := jsonbText(e.Body)
	if !ok {
		return nil, false, nil
	}
	delta, err := j.Delta(body)
	if err != nil || len(delta.Replacements) > 0 || len(delta.ValueUpdates) > 0 {
		return nil, false, nil
	}
	priors, ok := j.priorTips(tenant, seq-1, delta)
	if !ok {
		return nil, false, nil
	}
	var batch pgx.Batch
	batch.Queue(`begin`)
	batch.Queue(`select pg_advisory_xact_lock(hashtext($1),63)`, tenant)
	if len(priors) > 0 {
		types, ids, heads := make([]string, 0, len(priors)), make([]string, 0, len(priors)), make([]string, 0, len(priors))
		counts, positions, images := make([]int64, 0, len(priors)), make([]int64, 0, len(priors)), make([][]byte, 0, len(priors))
		for key, row := range priors {
			types, ids, heads = append(types, key[0]), append(ids, key[1]), append(heads, row.HistoryHead)
			counts, positions, images = append(counts, int64(row.HistoryCount)), append(positions, row.Position), append(images, row.Image)
		}
		batch.Queue(`select 1/(count(*)=$8)::int from runtime_records r
			join unnest($2::text[],$3::text[],$4::bigint[],$5::text[],$6::bigint[],$7::bytea[]) as p(type,id,history_count,history_head,seq,image) using(type,id)
			where r.tenant=$1 and r.history_count=p.history_count and r.history_head=p.history_head and r.seq=p.seq and r.image=p.image`,
			tenant, types, ids, counts, heads, positions, images, int64(len(priors)))
	}
	batch.Queue(`with ins as (
		insert into journal (tenant, seq, app, kind, principal, body, at, versions, epoch)
		select $1,$2,$3,$4,$5,convert_from($6::bytea,'UTF8')::jsonb,$7,$8,$9 where not exists
		(select 1 from runtime_results where tenant=$1 and app=$3 and scope=$10 and key=$11)
		and exists (select 1 from runtime_tenants where tenant=$1 and seq=$12)
		on conflict do nothing
		returning body::text = convert_from($6::bytea,'UTF8') as exact
	) select 1/(count(*)=1 and bool_and(exact))::int from ins`, tenant, seq, e.App, e.Kind, e.Principal, []byte(body), e.At, e.Versions, e.Epoch, scope, key, seq-1)
	auditSaved := false
	_, written, err := j.writeStateInternal(ctx, pipelineTx{&batch}, tenant, seq, delta, priors, func(queue func(string, ...any) error) error {
		var err error
		if auditSaved, err = j.queueAcceptedTail(queue, tenant, e, scope, key, hash, seq, body); err != nil {
			return err
		}
		return queue(`commit`)
	})
	if err != nil {
		return nil, false, nil
	}
	conn, err := j.pool.Acquire(ctx)
	if err != nil {
		return nil, true, err
	}
	defer conn.Release()
	results := conn.SendBatch(ctx, &batch)
	var failed error
	var tag pgconn.CommandTag
	for range batch.Len() {
		if tag, err = results.Exec(); err != nil {
			failed = err
			break
		}
	}
	if err := results.Close(); failed == nil {
		failed = err
	}
	var pgErr *pgconn.PgError
	switch {
	case failed == nil && tag.String() == "COMMIT":
	case failed == nil || notCommitted(failed):
		_, _ = conn.Exec(context.Background(), `rollback`)
		j.forgetTips(tenant)
		if !errors.As(failed, &pgErr) || pgErr.Code == "22012" {
			return nil, false, nil
		}
		return nil, true, failed
	default:
		j.forgetTips(tenant)
		write, err := postCommitFailure(j, tenant, seq, failed, read)
		return write, true, err
	}
	j.mu.Lock()
	j.next[tenant] = seq + 1
	j.mu.Unlock()
	j.rememberTips(tenant, seq, delta, written)
	j.totals.advance(tenant, seq, len(delta.Replacements), priors, written)
	j.committedInOneTrip.Add(1)
	return &AcceptedWrite{Body: body, Delta: &delta, Fresh: true, AuditSaved: auditSaved, Scope: scope, PriorRecords: priors}, true, nil
}

// notCommitted reports an error after which the transaction certainly did not commit:
// the server refused a statement, or pgx failed while preparing or encoding the batch.
// Statements encoded before the failure may still reach the server, but pgx then
// terminates the connection, and commit is always the batch's last statement.
func notCommitted(err error) bool {
	var pgErr *pgconn.PgError
	var preprocessing pgx.ErrPreprocessingBatch
	return errors.As(err, &pgErr) || errors.As(err, &preprocessing) || pgconn.SafeToRetry(err)
}

// queueAcceptedTail queues what every accepted append writes after its state: the
// stored answer, the tenant position and the audit entry.
func (j *Postgres) queueAcceptedTail(queue func(string, ...any) error, tenant string, e Entry, scope, key, hash string, seq int64, saved []byte) (bool, error) {
	if err := queue(`insert into runtime_results (tenant,app,scope,key,hash,seq,body) values ($1,$2,$3,$4,$5,$6,$7)`, tenant, e.App, scope, key, hash, seq, saved); err != nil {
		return false, err
	}
	if err := queue(`update runtime_tenants set seq=$2 where tenant=$1`, tenant, seq); err != nil {
		return false, err
	}
	if e.Audit == nil {
		return false, nil
	}
	audit := normalizeAuditEntry(*e.Audit)
	if audit.ID == "" {
		return false, nil
	}
	return true, queue(`insert into audit_entries (tenant, id, at, member, app, action, target)
		values ($1,$2,$3,$4,$5,$6,$7) on conflict (tenant, id) do nothing`,
		tenant, audit.ID, audit.At, audit.Member, audit.App, audit.Action, audit.Target)
}
