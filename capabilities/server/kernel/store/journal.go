package store

import (
	"context"
	"encoding/binary"
	"math"
	runtimeprotocol "platformserver/kernel/protocol"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Store interface {
	Vectors(tenant, model string, hashes []string) map[string][]float32
	SaveVectors(tenant, model string, vectors map[string][]float32)
	SaveTranscript(x Transcript)
	Transcripts(tenant, run string, limit int) []Transcript
	PurgeTranscripts(tenant string, before time.Time)
	SaveObservations(events []runtimeprotocol.Observation) error
	QueryObservations(query runtimeprotocol.ObservationQuery) (runtimeprotocol.ObservationPage, error)
	PurgeObservations(tenant string, before time.Time) (int, error)
	ObservationUsage(tenant string, from time.Time) (int64, error)
	SummarizeObservations(tenant, member string, from, to time.Time) (runtimeprotocol.ObservationSummary, error)
	SaveAuditEntries(tenant string, entries []runtimeprotocol.AuditEntry) error
	QueryAuditEntries(query runtimeprotocol.AuditQuery) (runtimeprotocol.AuditPage, error)
	SavePersonalReads(tenant string, reads []runtimeprotocol.PersonalRead) error
	QueryPersonalReads(query runtimeprotocol.PersonalReadQuery) (runtimeprotocol.PersonalReadPage, error)
	ReplaceRunIndex(tenant, scope string, entries []runtimeprotocol.RunIndexEntry) error
	QueryRunIndex(query runtimeprotocol.RunIndexQuery) (runtimeprotocol.RunIndexPage, error)
}

type Transcript = runtimeprotocol.Transcript

type Identity struct {
	Tenant, App, Scope, Key, Hash string
}

type Identify func(raw []byte) (Identity, error)

func EncodeVector(v []float32) []byte {
	out := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(x))
	}
	return out
}

func DecodeVector(b []byte) []float32 {
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}

// AcceptedWrite is what a committed append returns. A journal with SQL state
// returns, for an active tenant, the rows the write replaced as read inside the
// commit, so the sequence applies the result without opening a read view.
type AcceptedWrite struct {
	Body         []byte
	Delta        *StateDelta
	Fresh        bool
	AuditSaved   bool
	Scope        string
	PriorRecords map[[2]string]StateCurrent
}

type Journals interface {
	Store
	BatchJournal
	Entries(ctx context.Context, tenant string, after int64) ([]Entry, error)
	Position(tenant string) int64
	SaveSnapshot(ctx context.Context, tenant string, seq int64, code string, state []byte) error
	RepairSnapshot(ctx context.Context, tenant string, seq int64, code string, state []byte) error
	Snapshot(ctx context.Context, tenant, code string) (int64, []byte, bool, error)
	AppendAccepted(ctx context.Context, tenant string, e Entry, key, hash string) (*AcceptedWrite, error)
	Close()
}

func Pool(j Journals) (*pgxpool.Pool, bool) {
	switch pg := j.(type) {
	case interface{ Pool() *pgxpool.Pool }:
		return pg.Pool(), true
	default:
		return nil, false
	}
}

func (j *Postgres) Pool() *pgxpool.Pool { return j.pool }
