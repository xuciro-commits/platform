package kernel

import (
	"context"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	persistence "platformserver/kernel/store"
)

type Sequence struct {
	ID                 string
	Store              persistence.Store
	memory             persistence.Memory
	Lane               Lane
	LastSlowHold       atomic.Pointer[LaneHold]
	Committed          Committed
	Projection         *records.Store
	Claims             SourceClaims
	Notices            NoticeBoard
	Sequences          Sequences
	ConnectorRoster    *ConnectorRoster
	Works              *protocol.Works
	AuditLog           AuditLog
	ObservationBuffer  ObservationBuffer
	Fault              atomic.Pointer[Fault]
	StateEpoch         atomic.Uint64
	Commits            CommitHistory
	freshKeys          atomic.Pointer[map[[2]string]bool]
	auditSaved         bool
	WorkEpoch          atomic.Uint64
	DefinitionEpoch    atomic.Uint64
	StateReader        AcceptedStateReader
	SnapshotPosition   int64
	RuntimePosition    func() int64
	JournalEntries     func(context.Context, int64) ([]persistence.Entry, error)
	SearchWorkMessages func(context.Context, []string, string, bool, int) ([]string, bool)
	Record             func(persistence.Entry)
	AcceptResult       func(context.Context, persistence.Entry, string, string) (*persistence.AcceptedWrite, error)
	AcceptResults      func([]persistence.AcceptedAppend) ([][]byte, error)
}

type LaneHold struct {
	Holder  string    `json:"holder"`
	Seconds float64   `json:"seconds"`
	At      time.Time `json:"at"`
}

// Raise quarantines the tenant with err unless it already is, and logs why.
func (s *Sequence) Raise(err error) bool {
	if !s.Fault.CompareAndSwap(nil, &Fault{Reason: fmt.Sprintf("%v", err)}) {
		return false
	}
	log.Printf("tenant %s quarantined: %v", s.ID, err)
	return true
}

type Fault struct {
	Reason string
}

func (s *Sequence) Log() persistence.Store {
	if s.Store != nil {
		return s.Store
	}
	return &s.memory
}
