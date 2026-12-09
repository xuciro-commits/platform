package kernel

import (
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/acceptedformat"
	"platformserver/kernel/records"
	"platformserver/platform"
)

type stubChangeLog struct {
	platform.ChangeLog
	last *pb.ChangeRecord
}

func (s stubChangeLog) Last(string) *pb.ChangeRecord { return s.last }
func (s stubChangeLog) Fork() platform.ChangeLog     { return s }

type stubAuthority struct {
	platform.Authority
	last *pb.ChangeRecord
}

func (s stubAuthority) LastAccepted(string) *pb.ChangeRecord { return s.last }

func TestWorkDecisionAllowsIdempotentForkedLog(t *testing.T) {
	store := records.NewStore()
	seq := &Sequence{ID: "t1", ConnectorRoster: NewConnectorRoster("t1")}
	r1 := &pb.ChangeRecord{ChangeId: "chg-1"}
	r2 := &pb.ChangeRecord{ChangeId: "chg-2"}

	auth := stubAuthority{last: r1}
	d := NewDecision(store, seq, false)
	d.DraftChanges(auth, func() platform.ChangeLog { return stubChangeLog{last: r1} })

	var out acceptedformat.Work
	if err := d.WorkDecision(ResultSources{Tenant: "t1", Control: func() (*acceptedformat.Control, error) { return nil, nil }}, &out, time.Unix(0, 0)); err != nil {
		t.Fatalf("idempotent untouched forked log should settle without error, got %v", err)
	}

	d2 := NewDecision(store, seq, false)
	d2.DraftChanges(auth, func() platform.ChangeLog { return stubChangeLog{last: r2} })
	if err := d2.WorkDecision(ResultSources{Tenant: "t1", Control: func() (*acceptedformat.Control, error) { return nil, nil }}, &out, time.Unix(0, 0)); err == nil {
		t.Fatal("unpublished staged log change without event must be rejected")
	}
}
