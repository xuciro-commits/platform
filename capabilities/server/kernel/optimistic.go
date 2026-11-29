package kernel

import (
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/records"
	persistence "platformserver/kernel/store"
)

// Optimistic is what a decision prepared on a read image keeps so that it can still
// commit after other commits landed: the rows, scans and unique keys it read, the SQL
// position its reads came from, and how to restamp it onto the live state.
type Optimistic struct {
	Reads       *records.ReadSet
	SQLPosition int64
	Rebase      func() (persistence.Entry, *pb.ChangeRecord, string)
	entry       persistence.Entry
	record      *pb.ChangeRecord
}

func NewOptimistic(store *records.Store) *Optimistic {
	return &Optimistic{Reads: store.EnableReadTracking(), SQLPosition: store.Current().Applied()}
}

// Settle answers why a decision prepared on image must be prepared again, or "" when it
// may commit now. When only records moved through recorded commits, those commits
// decide: a refusal or replay whose reads did not change stands, and a result is
// rebased. A change no commit recorded keeps its reason.
func (o *Optimistic) Settle(image, current ImageVersion, work, resourcesMoved bool, app, key string, commits *CommitHistory, produced bool) string {
	reason := image.Conflict(current, work)
	if reason == "" || o == nil || work || resourcesMoved || key == "" || image.Definitions != current.Definitions || o.SQLPosition > current.Position {
		return reason
	}
	if image.Epoch == current.Epoch {
		return reason
	}
	if conflict := commits.Conflict(image.Epoch, current.Epoch, o.Reads.Snapshot(), app+"/"+key); conflict != "" {
		return conflict
	}
	if o.Rebase != nil {
		entry, record, why := o.Rebase()
		if why == "" {
			o.entry, o.record = entry, record
		}
		return why
	}
	if produced {
		return reason
	}
	return ""
}

// Committed is the entry and receipt to commit: the rebased ones when Settle rebased.
func (o *Optimistic) Committed(entry persistence.Entry, record *pb.ChangeRecord) (persistence.Entry, *pb.ChangeRecord) {
	if o == nil || o.record == nil {
		return entry, record
	}
	return o.entry, o.record
}
