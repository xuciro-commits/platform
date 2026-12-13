package store

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	tenantTipsLimit         = 1024
	tenantValueTipsLimit    = 16
	tenantValueTipsMaxBytes = 4 << 20
	tipsTenantLimit         = 64
	valueTipGuardPrefixLen  = 64
)

type valueTip struct {
	image    []byte
	head     []byte
	tail     []byte
	position int64
	oversize bool
}

func newValueTip(raw []byte, position int64, owned bool) valueTip {
	if len(raw) > tenantValueTipsMaxBytes {
		return valueTip{oversize: true}
	}
	img := raw
	if !owned {
		img = bytes.Clone(raw)
	}
	span := min(len(img), valueTipGuardPrefixLen)
	return valueTip{
		image:    img,
		head:     img[:span],
		tail:     img[len(img)-span:],
		position: position,
	}
}

// tenantTips are the runtime_records and runtime_values rows this journal last wrote
// for a tenant, as they stood at position. They let an append know its prior rows and
// owner values without reading them; the append checks them against SQL inside its own
// transaction.
type tenantTips struct {
	position int64
	rows     map[[2]string]StateCurrent
	values   map[[2]string]valueTip
}

func (j *Postgres) forgetTips(tenant string) {
	j.mu.Lock()
	delete(j.tips, tenant)
	j.mu.Unlock()
}

func (j *Postgres) rememberTips(tenant string, position int64, d StateDelta, written map[[2]string]StateCurrent, writtenValues ...map[[2]string]valueTip) {
	var vals map[[2]string]valueTip
	if len(writtenValues) > 0 {
		vals = writtenValues[0]
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(d.Replacements) > 0 || len(written) > tenantTipsLimit || len(vals) > tenantValueTipsLimit {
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
	for key, val := range vals {
		if val.oversize {
			delete(current.values, key)
			continue
		}
		if current.values == nil {
			current.values = make(map[[2]string]valueTip, len(vals))
		}
		if _, exists := current.values[key]; !exists && len(current.values) >= tenantValueTipsLimit {
			for other := range current.values {
				delete(current.values, other)
				break
			}
		}
		current.values[key] = val
	}
}

func (j *Postgres) priorTips(tenant string, position int64, d StateDelta) (map[[2]string]StateCurrent, map[[2]string]valueTip, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	current := j.tips[tenant]
	if current == nil || current.position != position {
		return nil, nil, false
	}
	priors := make(map[[2]string]StateCurrent, len(d.Records))
	for _, r := range d.Records {
		row, ok := current.rows[[2]string{r.Type, r.ID}]
		if !ok {
			return nil, nil, false
		}
		priors[[2]string{r.Type, r.ID}] = row
	}
	var priorValues map[[2]string]valueTip
	if len(d.ValueUpdates) > 0 {
		priorValues = make(map[[2]string]valueTip, len(d.ValueUpdates))
		for _, u := range d.ValueUpdates {
			if slices.ContainsFunc(d.Values, func(v StateValue) bool { return v.Owner == u.Owner && v.Key == u.Key }) {
				return nil, nil, false
			}
			k := [2]string{u.Owner, u.Key}
			val, ok := current.values[k]
			if !ok || val.oversize {
				return nil, nil, false
			}
			priorValues[k] = val
		}
	}
	return priors, priorValues, true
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
// when the stored body and the prior rows/values are known in advance: the body is sent
// in jsonb's own text and the prior rows/values come from the tips this journal wrote.
// Guards in the same transaction fail it unless SQL holds exactly those, and a failed
// guard rolls back and leaves the append to the two-round-trip path.
func (j *Postgres) appendInOneTrip(ctx context.Context, tenant string, seq int64, e Entry, scope, key, hash string, read func() (*AcceptedWrite, error)) (*AcceptedWrite, *StateDelta, bool, error) {
	if j.Delta == nil {
		return nil, nil, false, nil
	}
	var err error
	if e.plan == nil {
		if !j.prepareAppend(&e) {
			return nil, nil, false, nil
		}
	}
	body, delta := e.plan.body, e.plan.delta
	if len(delta.Replacements) > 0 {
		return nil, &delta, false, nil
	}
	priors, priorValues, ok := j.priorTips(tenant, seq-1, delta)
	if !ok {
		return nil, &delta, false, nil
	}
	pipelinedDelta := delta
	var ownedValueKeys map[[2]string]bool
	if len(delta.ValueUpdates) > 0 {
		working := make(map[[2]string][]byte, len(priorValues))
		for k, tip := range priorValues {
			working[k] = tip.image
		}
		order := make([][2]string, 0, len(delta.ValueUpdates))
		ownedValueKeys = make(map[[2]string]bool, len(delta.ValueUpdates))
		for _, u := range delta.ValueUpdates {
			k := [2]string{u.Owner, u.Key}
			updated, applyErr := u.Apply(working[k])
			if applyErr != nil {
				return nil, &delta, false, nil
			}
			working[k] = updated
			if !ownedValueKeys[k] {
				ownedValueKeys[k] = true
				order = append(order, k)
			}
		}
		merged := make([]StateValue, 0, len(delta.Values)+len(order))
		merged = append(merged, delta.Values...)
		for _, k := range order {
			merged = append(merged, StateValue{Owner: k[0], Key: k[1], Image: working[k]})
		}
		pipelinedDelta.Values = merged
		pipelinedDelta.ValueUpdates = nil
	}
	var batch pgx.Batch
	batch.Queue(`begin`)
	batch.Queue(`select pg_advisory_xact_lock(hashtext($1),63)`, tenant)
	if len(priors) > 0 {
		types, ids, heads := make([]string, 0, len(priors)), make([]string, 0, len(priors)), make([]string, 0, len(priors))
		counts, positions, images := make([]int64, 0, len(priors)), make([]int64, 0, len(priors)), make([][]byte, 0, len(priors))
		for k, row := range priors {
			types, ids, heads = append(types, k[0]), append(ids, k[1]), append(heads, row.HistoryHead)
			counts, positions, images = append(counts, int64(row.HistoryCount)), append(positions, row.Position), append(images, row.Image)
		}
		batch.Queue(`select 1/(count(*)=$8)::int from runtime_records r
			join unnest($2::text[],$3::text[],$4::bigint[],$5::text[],$6::bigint[],$7::bytea[]) as p(type,id,history_count,history_head,seq,image) using(type,id)
			where r.tenant=$1 and r.history_count=p.history_count and r.history_head=p.history_head and r.seq=p.seq and r.image=p.image`,
			tenant, types, ids, counts, heads, positions, images, int64(len(priors)))
	}
	if len(priorValues) > 0 {
		owners, keys := make([]string, 0, len(priorValues)), make([]string, 0, len(priorValues))
		positions, lengths := make([]int64, 0, len(priorValues)), make([]int64, 0, len(priorValues))
		heads, tails := make([][]byte, 0, len(priorValues)), make([][]byte, 0, len(priorValues))
		for k, val := range priorValues {
			owners, keys = append(owners, k[0]), append(keys, k[1])
			positions, lengths = append(positions, val.position), append(lengths, int64(len(val.image)))
			heads, tails = append(heads, val.head), append(tails, val.tail)
		}
		batch.Queue(`select 1/(count(*)=$6)::int from runtime_values v
			join unnest($2::text[],$3::text[],$4::bigint[],$5::bigint[],$7::bytea[],$8::bytea[]) as p(owner,key,seq,len,head,tail) using(owner,key)
			where v.tenant=$1 and v.seq=p.seq and octet_length(v.image)=p.len and substring(v.image from 1 for 64)=p.head and substring(v.image from greatest(octet_length(v.image)-63,1) for 64)=p.tail`,
			tenant, owners, keys, positions, lengths, int64(len(priorValues)), heads, tails)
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
	var writtenValues map[[2]string]valueTip
	if len(ownedValueKeys) > 0 {
		writtenValues = make(map[[2]string]valueTip, len(pipelinedDelta.Values))
		for _, sv := range pipelinedDelta.Values {
			k := [2]string{sv.Owner, sv.Key}
			if ownedValueKeys[k] {
				writtenValues[k] = newValueTip(sv.Image, seq, true)
			}
		}
	}
	_, written, err := j.writeStateInternal(ctx, pipelineTx{&batch}, tenant, seq, pipelinedDelta, priors, func(queue func(string, ...any) error) error {
		var err error
		if auditSaved, err = j.queueAcceptedTail(queue, tenant, e, scope, key, hash, seq, body); err != nil {
			return err
		}
		return queue(`commit`)
	}, &writtenValues)
	if err != nil {
		return nil, &delta, false, nil
	}
	conn, err := j.pool.Acquire(ctx)
	if err != nil {
		return nil, nil, true, err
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
			return nil, &delta, false, nil
		}
		return nil, nil, true, failed
	default:
		j.forgetTips(tenant)
		write, err := postCommitFailure(j, tenant, seq, failed, read)
		return write, nil, true, err
	}
	j.mu.Lock()
	j.next[tenant] = seq + 1
	j.mu.Unlock()
	j.rememberTips(tenant, seq, delta, written, writtenValues)
	j.totals.advance(tenant, seq, len(delta.Replacements), priors, written)
	j.committedInOneTrip.Add(1)
	return &AcceptedWrite{Body: body, Delta: &delta, Fresh: true, AuditSaved: auditSaved, Scope: scope, PriorRecords: priors}, nil, true, nil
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
	return queueAudit(queue, tenant, e)
}

func queueAudit(queue func(string, ...any) error, tenant string, e Entry) (bool, error) {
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
