package kernel

import (
	"encoding/json"
	"fmt"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/acceptedformat"
	"platformserver/kernel/protocol"
	persistence "platformserver/kernel/store"
	"platformserver/platform"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func ForkWorks(works *protocol.Works) *protocol.Works {
	items := works.All()
	for i, item := range items {
		items[i] = proto.Clone(item).(*pb.Work)
	}
	draft := protocol.NewWorks()
	draft.Restore(items)
	return draft
}

func InstallWork(works *protocol.Works, finished *pb.Work) {
	all := works.All()
	found := false
	for i, work := range all {
		if work.GetWorkId() == finished.GetWorkId() {
			all[i], found = finished, true
			break
		}
	}
	if !found {
		all = append(all, finished)
	}
	works.Restore(all)
}

type WorkApply struct {
	Changes ChangeApply
	Works   *protocol.Works
	App     func(string) platform.Service
	Task    func(acceptedformat.Work) (protocol.ScheduledTaskState, string, func(*pb.Work), error)
	Publish func(platform.Event, protocol.AcceptedEventPlan)
}

func (s *Sequence) ApplyWorkResult(raw []byte, h WorkApply) (bool, error) {
	result, err := acceptedformat.DecodeWork(raw)
	if err != nil || result.Tenant != s.ID || h.App(result.App) == nil {
		return false, fmt.Errorf("work result cannot be applied: %v", err)
	}
	finished := new(pb.Work)
	_ = protojson.Unmarshal(result.Work, finished)
	previous, previousErr := h.Works.Get(result.Input.ID)
	if previousErr == nil && previous.GetGeneration() >= finished.GetGeneration() {
		if previous.GetGeneration() == finished.GetGeneration() && !proto.Equal(previous, finished) {
			return false, fmt.Errorf("work result generation differs")
		}
		return false, nil
	}
	before, taskID, settle, err := h.Task(result)
	if err != nil {
		return false, err
	}
	var prior json.RawMessage
	if previousErr == nil {
		prior, _ = protojson.Marshal(previous)
	}
	hash, hashErr := acceptedformat.WorkInputHash(before, prior)
	if hashErr != nil || hash != result.RequestHash {
		return false, fmt.Errorf("work result predecessor differs")
	}
	works := ForkWorks(h.Works)
	generation, _, refusal := works.Start(taskID, "host")
	if refusal != nil || int(generation) != result.After.Attempts ||
		works.Finish(taskID, generation, result.Outcome != "ok") != nil {
		return false, fmt.Errorf("work result K9 generation differs")
	}
	expected, _ := works.Get(taskID)
	if !proto.Equal(expected, finished) {
		return false, fmt.Errorf("work result K9 state differs")
	}
	prepared, err := s.PrepareChanges(result.ChangePlan(), h.Changes)
	if err != nil {
		return false, err
	}
	if err := s.PromoteChanges(prepared, h.Changes); err != nil {
		return false, err
	}
	InstallWork(h.Works, finished)
	settle(finished)
	prepared.PublishChild(h.Publish)
	return true, nil
}

func (d *Decision) WorkDecision(src ResultSources, result *acceptedformat.Work, at time.Time) error {
	if len(d.Events) > 0 {
		last := d.Events[len(d.Events)-1]
		changes, err := d.BatchResult(src, last.App, last.Record.GetSubmission(), last.Record, at)
		if err != nil {
			return err
		}
		result.Changes = changes
		// The sealed child batch already carries the decision authorization evidence.
		// Keep only evidence absent from it; refusals and old results remain unchanged.
		var child struct {
			Authorizations []acceptedformat.AuthorizationEvidence `json:"authorizations"`
		}
		if err := json.Unmarshal(changes, &child); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, item := range child.Authorizations {
			raw, err := json.Marshal(item)
			if err != nil {
				return err
			}
			seen[string(raw)] = true
		}
		var extra []acceptedformat.AuthorizationEvidence
		for _, item := range result.Authorizations {
			raw, err := json.Marshal(item)
			if err != nil {
				return err
			}
			if !seen[string(raw)] {
				extra = append(extra, item)
				seen[string(raw)] = true
			}
		}
		result.Authorizations = extra
	} else if d.Records.WriteCount() > 0 || d.Failure != nil || src.Pending ||
		len(d.Observations) > 0 || len(d.Allocated) > 0 || d.hasUnpublishedDecision(src.Tenant) || len(d.OperationCancels) > 0 {
		return fmt.Errorf("work has effects without a decision")
	} else {
		plan, err := d.ChangePlan(src.Control)
		if err != nil {
			return err
		}
		result.Notices, result.Intents = plan.Notices, plan.Intents
		result.States, result.Control = plan.States, plan.Control
	}
	result.Unique = d.SavedUniqueChanges()
	return nil
}

type WorkCommit struct {
	Changes  ChangeApply
	Versions func() map[string]int
	Stage    func(entry persistence.Entry, key, hash string) bool
	Commit   func(entry persistence.Entry, key, hash string) ([]byte, error)
	Finish   func(app, key, hash string, committed []byte) string
}

func (s *Sequence) CommitWork(app string, member platform.Member, result acceptedformat.Work, at time.Time, h WorkCommit) string {
	conflict := pb.ErrorCode_ERROR_CODE_CONFLICT.String()
	raw, err := SealWork(result)
	if err != nil {
		return conflict
	}
	if _, err := s.PrepareChanges(result.ChangePlan(), h.Changes); err != nil {
		return conflict
	}
	entry := AcceptedEntry(app, member, raw, at, h.Versions())
	if h.Stage(entry, result.Key, result.RequestHash) {
		return result.Outcome
	}
	committed, err := h.Commit(entry, result.Key, result.RequestHash)
	if err != nil {
		return conflict
	}
	return h.Finish(app, result.Key, result.RequestHash, committed)
}

func SealWork(result acceptedformat.Work) ([]byte, error) {
	var err error
	result.Digest, err = acceptedformat.DigestWork(result)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	if _, err := acceptedformat.DecodeWork(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (d *Decision) hasUnpublishedDecision(tenant string) bool {
	for ledger, staged := range d.Logs {
		if ledger == nil || staged == nil || !proto.Equal(ledger.LastAccepted(tenant), staged.Last(tenant)) {
			return true
		}
	}
	return false
}
