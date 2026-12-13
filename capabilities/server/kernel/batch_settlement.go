package kernel

import (
	"context"
	"fmt"
	persistence "platformserver/kernel/store"
	"platformserver/platform"

	"time"
)

func retainChanges(apps []platform.Service, retain bool) {
	for _, app := range apps {
		app.Authority().RetainAcceptedChanges(retain)
	}
}
func StageImport(apps []platform.Service, enqueue func(time.Time), fault *error) Settlement {
	retainChanges(apps, true)
	return Settlement{Quarantine: func(err error) { *fault = err }, Applied: func() {}, Enqueue: enqueue, ChangedOwner: func(string) {}, OperationsChanged: func(...string) {}}
}

func (s *Sequence) SettleAcceptedBatch(ctx context.Context, apps []platform.Service, member platform.Member, batch []persistence.AcceptedAppend, at time.Time, h CommittedResult, quarantined func() bool, info platform.RecordTypeInfo, ids, keys []string) (failure *platform.Error) {
	if len(batch) == 0 {
		return nil
	}
	if err := s.Projection.Current().PrefetchSubmissions(info.App, info.Type, ids, keys); err != nil {
		return CommitRefusal(err)
	}
	settlement := h.Settlement
	durable := false
	defer func() {
		if p := recover(); p != nil {
			err := fmt.Errorf("import batch: %v", p)
			if durable {
				settlement.Quarantine(err)
			}
			failure = CommitRefusal(err)
		}
	}()

	raw, err := s.AcceptBatch(batch, settlement.Quarantine)
	if err != nil {
		return CommitRefusal(err)
	}
	durable = true
	retainChanges(apps, true)
	defer retainChanges(apps, false)
	changed := map[string]bool{}
	h.Settlement = Settlement{
		Quarantine:        settlement.Quarantine,
		Applied:           func() {},
		Enqueue:           func(time.Time) {},
		ChangedOwner:      func(app string) { changed[app] = true },
		OperationsChanged: func(...string) {},
	}
	for i, item := range batch {
		if !item.Matches(raw[i]) {
			err = fmt.Errorf("committed import answer differs from its prepared result")
			settlement.Quarantine(err)
			return CommitRefusal(err)
		}
		s.auditSaved = item.AuditSaved()
		s.FinishCommitted(ctx, h.App(item.Entry.App), member, item.Hash, raw[i], h)
		s.auditSaved = false
		if quarantined() {
			return CommitRefusal(fmt.Errorf("apply import result"))
		}
	}
	s.Commits.Stage(CommitDelta{Barrier: "import"})
	settlement.Applied()
	if quarantined() {
		return CommitRefusal(fmt.Errorf("apply import position"))
	}
	settlement.Enqueue(at)
	for owner := range changed {
		settlement.ChangedOwner(owner)
	}
	return nil
}
