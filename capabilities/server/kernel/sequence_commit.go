package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/acceptedformat"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
)

func (s *Sequence) Recording() bool { return s.AcceptResult != nil || s.Record != nil }

func (s *Sequence) Accept(ctx context.Context, entry persistence.Entry, key, hash string, delta func([]byte) (persistence.StateDelta, error), quarantine func(error)) ([]byte, error) {
	entry.Epoch = persistence.FormatEpoch
	s.Commits.Discard()
	if s.AcceptResult == nil {
		if s.Record != nil {
			s.Record(entry)
		}
		return entry.Body, nil
	}
	before := int64(0)
	if s.RuntimePosition != nil {
		before = s.RuntimePosition()
		s.Committed.ReleasePending()
		s.freshKeys.Store(nil)
		s.auditSaved = false
		s.Projection.Current().SeedPriors(nil)
	}
	if !s.canApplyFromPriors(entry.Body, entry.App, key) {
		if err := s.Projection.Current().EnsureOpen(); err != nil {
			return nil, err
		}
	}
	saved, err := s.AcceptResult(ctx, entry, key, hash)
	if err != nil && (errors.Is(err, persistence.ErrCommitUnknown) || s.RuntimePosition != nil && s.RuntimePosition() > before) {
		quarantine(fmt.Errorf("accepted result commit could not be resolved: %w", err))
	}
	if err != nil {
		return nil, err
	}
	if s.Committed.storage != nil && s.RuntimePosition != nil && s.RuntimePosition() > before {
		state := saved.Delta
		if state == nil {
			recovered, err := delta(saved.Body)
			if err != nil {
				quarantine(fmt.Errorf("committed state delta: %w", err))
				return nil, err
			}
			state = &recovered
		}
		s.Committed.HoldPending(*state)
		if saved.Fresh {
			if saved.Scope == "submission" {
				s.Committed.HoldFreshSubmission(entry.App, key)
			}
			fresh := make(map[[2]string]bool, len(state.Changes)+1)
			if saved.Scope == "submission" && entry.App != "" && key != "" {
				fresh[[2]string{entry.App, key}] = true
			}
			for _, chg := range state.Changes {
				if chg.App != "" && chg.Key != "" {
					fresh[[2]string{chg.App, chg.Key}] = true
				}
			}
			s.freshKeys.Store(&fresh)
			if len(saved.PriorRecords) > 0 {
				s.Projection.Current().SeedPriors(saved.PriorRecords)
			}
		}
	}
	s.auditSaved = saved.AuditSaved
	return saved.Body, nil
}

func (s *Sequence) AcceptBatch(batch []persistence.AcceptedAppend, quarantine func(error)) ([][]byte, error) {
	if len(batch) == 0 {
		return nil, nil
	}
	for i := range batch {
		batch[i].Entry.Epoch = persistence.FormatEpoch
	}
	s.Commits.Discard()
	before := int64(0)
	if s.RuntimePosition != nil {
		before = s.RuntimePosition()
		s.Committed.ReleasePending()
		s.freshKeys.Store(nil)
		s.auditSaved = false
		s.Projection.Current().SeedPriors(nil)
	}
	if s.Projection != nil {
		if err := s.Projection.Current().EnsureOpen(); err != nil {
			return nil, err
		}
	}
	if s.AcceptResults == nil {
		if s.AcceptResult != nil {
			return nil, fmt.Errorf("storage does not support atomic accepted batches")
		}
		raw := make([][]byte, len(batch))
		for i, item := range batch {
			if s.Record != nil {
				s.Record(item.Entry)
			}
			raw[i] = item.Entry.Body
		}
		return raw, nil
	}
	raw, err := s.AcceptResults(batch)
	if err != nil && (errors.Is(err, persistence.ErrCommitUnknown) || s.RuntimePosition != nil && s.RuntimePosition() > before) {
		quarantine(fmt.Errorf("accepted batch commit could not be resolved: %w", err))
	}
	if err == nil && len(raw) != len(batch) {
		err = fmt.Errorf("accepted batch returned incomplete results")
		quarantine(err)
	}
	return raw, err
}

func CommitRefusal(err error) *platform.Error {
	if err == persistence.ErrAcceptedConflict {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_IDEMPOTENCY_CONFLICT}
	}
	return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The accepted result could not be committed")
}

// isFreshChangeKey is read by decisions on read images outside the lane, so the lane
// replaces the set instead of changing it in place.
func (s *Sequence) isFreshChangeKey(app, key string) bool {
	fresh := s.freshKeys.Load()
	return fresh != nil && (*fresh)[[2]string{app, key}]
}

func (s *Sequence) setFreshKey(app, key string, on bool) {
	if app == "" || key == "" {
		return
	}
	next := map[[2]string]bool{}
	if fresh := s.freshKeys.Load(); fresh != nil {
		maps.Copy(next, *fresh)
	}
	if on {
		next[[2]string{app, key}] = true
	} else {
		delete(next, [2]string{app, key})
	}
	s.freshKeys.Store(&next)
}

func (s *Sequence) takeAuditSaved() bool {
	v := s.auditSaved
	s.auditSaved = false
	return v
}

func (s *Sequence) ResultApplied(useCurrentRows bool) {
	s.freshKeys.Store(nil)
	epoch := s.StateEpoch.Add(1)
	delta := s.Commits.RecordApplied(epoch)
	s.Projection.Lock()
	if s.Projection.Current().Position() != nil {
		s.Projection.Current().MarkApplied(s.Projection.Current().Position()())
	}
	if useCurrentRows {
		s.Projection.UseCurrentRows(delta.Touches)
	}
	s.Projection.Unlock()
}

func ConflictRefusal(err error) *platform.Error {
	if err == nil {
		return nil
	}
	var refusal *platform.Error
	if errors.As(err, &refusal) {
		return refusal
	}
	return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, err.Error())
}

func OutcomeOf(err *platform.Error) string {
	if err != nil {
		return err.Code.String()
	}
	return "ok"
}

// canApplyFromPriors reports whether applying the entry after its append reads
// only rows seeded as priors and keys held fresh for the submission; anything
// else must be read from a view opened before the append moves SQL ahead.
func (s *Sequence) canApplyFromPriors(raw []byte, app, submissionKey string) bool {
	if submissionKey == "" || s.Projection == nil || s.Projection.NeedsCrossRowValidation() {
		return false
	}
	var env struct {
		Kind        string                    `json:"kind"`
		Origin      string                    `json:"origin"`
		Claims      []json.RawMessage         `json:"claims"`
		Definitions []json.RawMessage         `json:"definitions"`
		DirectRows  []json.RawMessage         `json:"directRows"`
		Control     json.RawMessage           `json:"control"`
		States      []json.RawMessage         `json:"states"`
		Operations  []json.RawMessage         `json:"operations"`
		Decisions   []acceptedformat.Decision `json:"decisions"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return false
	}
	if env.Origin != "" || len(env.Claims) > 0 {
		return false
	}
	switch env.Kind {
	case "record", "pure-transition":
		return true
	case "record-batch":
		if len(env.Definitions) > 0 || len(env.DirectRows) > 0 || len(env.Control) > 0 || len(env.States) > 0 || len(env.Operations) > 0 || len(env.Decisions) != 1 {
			return false
		}
		decision := env.Decisions[0]
		if decision.Publication != nil || decision.Event.App != app {
			return false
		}
		var child struct {
			Submission struct {
				IdempotencyKey string `json:"idempotencyKey"`
			} `json:"submission"`
		}
		return json.Unmarshal(decision.Receipt, &child) == nil && child.Submission.IdempotencyKey == submissionKey
	default:
		return false
	}
}
