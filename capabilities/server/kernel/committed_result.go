package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go.opentelemetry.io/otel/trace"
	"platformserver/kernel/protocol"
	"time"

	"google.golang.org/protobuf/proto"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/acceptedformat"
	"platformserver/platform"
)

type CommittedResult struct {
	Prepared *PreparedBatch
	Settlement
	App     func(string) platform.Service
	Batch   BatchApply
	Record  RecordApply
	Publish func(platform.Event, protocol.AcceptedEventPlan)
}

func (s *Sequence) FinishCommitted(ctx context.Context, a platform.Service, m platform.Member, hash string, committed []byte, h CommittedResult) (*pb.ChangeRecord, *platform.Error) {
	span := trace.SpanFromContext(ctx)
	conflict := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	var envelope struct{ Kind string }
	if err := json.Unmarshal(committed, &envelope); err != nil {
		h.Quarantine(fmt.Errorf("committed result is not an envelope: %w", err))
		return nil, conflict
	}
	if envelope.Kind == "refusal" {
		saved, sub, err := acceptedformat.DecodeRefusal(committed)
		if err != nil || saved.App != protocol.ServiceID(a) || saved.Tenant != s.ID ||
			saved.RequestHash != hash || sub.GetPrincipalId() != m.ID {
			h.Quarantine(fmt.Errorf("committed refusal differs from the accepted request: %v", err))
			return nil, conflict
		}
		refusalKey := saved.App + "/" + sub.GetIdempotencyKey()
		s.Committed.SaveRefusal(refusalKey, saved)
		s.Commits.Stage(CommitDelta{Keys: []string{refusalKey}})
		h.Applied()
		h.ChangedOwner(saved.App)
		answer := saved.Error
		return nil, &answer
	}
	if envelope.Kind == "record-batch" {
		saved, receipt, err := acceptedformat.DecodeBatch(committed)
		sub, subErr := acceptedformat.BatchSubmission(saved, receipt)
		if err != nil || saved.App != protocol.ServiceID(a) || saved.Tenant != s.ID ||
			saved.RequestHash != hash || subErr != nil || sub.GetPrincipalId() != m.ID {
			h.Quarantine(fmt.Errorf("committed batch differs from the accepted request: %v", err))
			return nil, conflict
		}
		var applied bool
		if prepared := h.Prepared; prepared != nil && bytes.Equal(committed, prepared.raw) {
			if err = prepared.Records.Anchor(s.Projection); err == nil {
				for app := range prepared.ledgers {
					prepared.ledgers[app] = h.App(app).Authority()
				}
				applied, err = s.PromoteBatch(prepared, h.Batch)
			}
		} else {
			applied, err = s.applyDecodedBatch(a.Authority(), committed, saved, receipt, h.Batch)
		}
		if err != nil {
			h.Quarantine(fmt.Errorf("committed record batch could not be applied: %w", err))
			return nil, conflict
		}
		h.Applied()
		if applied {
			span.AddEvent("audit.persist")
			if s.takeAuditSaved() {
				s.AuditLog.RememberMemory(Submitted(m.ID, a, sub, saved.At))
			} else {
				s.AuditLog.Remember(Submitted(m.ID, a, sub, saved.At))
			}
			span.AddEvent("events.publish")
			PublishBatch(saved, h.Publish)
			h.ChangedOwner(saved.App)
		}
		h.Enqueue(saved.At)
		return receipt, nil
	}
	saved, receipt, err := acceptedformat.DecodeRecord(committed)
	if err != nil || saved.App != protocol.ServiceID(a) || saved.Tenant != s.ID ||
		saved.RequestHash != hash || receipt.GetSubmission().GetPrincipalId() != m.ID {
		h.Quarantine(fmt.Errorf("committed result differs from the accepted request: %v", err))
		return nil, conflict
	}
	for _, subscriber := range saved.Event.Subscribers {
		if h.App(subscriber) == nil {
			h.Quarantine(fmt.Errorf("committed result requires missing subscriber %s", subscriber))
			return nil, conflict
		}
	}
	applied, err := s.ApplyRecordResult(a.Authority(), saved, receipt, h.Record)
	if err != nil {
		h.Quarantine(fmt.Errorf("committed accepted result could not be applied: %w", err))
		return nil, conflict
	}
	h.Applied()
	if saved.At.IsZero() {
		saved.At = receipt.GetRecordedTime().AsTime()
	}
	if applied {
		span.AddEvent("audit.persist")
		if s.takeAuditSaved() {
			s.AuditLog.RememberMemory(Submitted(m.ID, a, receipt.GetSubmission(), saved.At))
		} else {
			s.AuditLog.Remember(Submitted(m.ID, a, receipt.GetSubmission(), saved.At))
		}
		span.AddEvent("events.publish")
		h.Publish(platform.Event{App: protocol.ServiceID(a), Record: receipt, Changed: saved.Event.Changed}, saved.Event)
		h.ChangedOwner(saved.App)
	}
	h.Enqueue(saved.At)
	return receipt, nil
}

func (s *Sequence) ReplayPrior(a platform.Service, sub *pb.Submission, binding *platform.SchemaVersion, prior Prior) (record *pb.ChangeRecord, hash string, refusal *platform.Error, done bool) {
	if len(prior.Answer) > 0 {
		result, receipt, err := acceptedformat.DecodeBatch(prior.Answer)
		hash, hashErr := acceptedformat.SubmissionHash(sub, binding)
		if err != nil || hashErr != nil || result.RequestHash != hash {
			return nil, "", &platform.Error{Code: pb.ErrorCode_ERROR_CODE_IDEMPOTENCY_CONFLICT}, true
		}
		return receipt, "", nil, true
	}
	if prior.Record != nil {
		same := proto.Equal(prior.Record.GetSubmission(), sub)
		if !same && sub.GetTarget().GetId() == "" && sub.GetSchema().GetName() == sub.GetTarget().GetType()+".create" {
			clone := proto.Clone(sub).(*pb.Submission)
			clone.Target.Id = prior.Record.GetSubmission().GetTarget().GetId()
			same = proto.Equal(prior.Record.GetSubmission(), clone)
		}
		if !same {
			return nil, "", &platform.Error{Code: pb.ErrorCode_ERROR_CODE_IDEMPOTENCY_CONFLICT}, true
		}
		saved, bound := s.Committed.SchemaVersion(protocol.ServiceID(a) + "/" + sub.GetIdempotencyKey())
		if bound != (binding != nil) || binding != nil && saved != *binding {
			return nil, "", &platform.Error{Code: pb.ErrorCode_ERROR_CODE_IDEMPOTENCY_CONFLICT}, true
		}
		return prior.Record, "", nil, true
	}
	hash, err := acceptedformat.SubmissionHash(sub, binding)
	if err != nil {
		return nil, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The submission cannot be encoded"), true
	}
	if prior.Refusal != nil {
		if prior.Refusal.RequestHash != hash {
			return nil, "", &platform.Error{Code: pb.ErrorCode_ERROR_CODE_IDEMPOTENCY_CONFLICT}, true
		}
		saved := prior.Refusal.Error
		return nil, "", &saved, true
	}
	return nil, hash, nil, false
}

func (p Prior) SourceReplay(principal string, sub *pb.Submission, deleted bool) (*pb.ChangeRecord, *platform.Error, bool) {
	if p.Record != nil {
		previous := p.Record.GetSubmission()
		if previous.GetPrincipalId() != principal || !proto.Equal(previous.GetTarget(), sub.GetTarget()) || !proto.Equal(previous.GetSchema(), sub.GetSchema()) && !deleted {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_IDEMPOTENCY_CONFLICT}, true
		}
		return p.Record, nil, true
	}
	if p.Refusal != nil {
		saved := p.Refusal.Error
		return nil, &saved, true
	}
	return nil, nil, false
}

func (s *Sequence) ApplyBatch(l platform.Authority, raw []byte, h BatchApply) (bool, error) {
	result, receipt, err := acceptedformat.DecodeBatch(raw)
	if err != nil {
		return false, err
	}
	return s.applyDecodedBatch(l, raw, result, receipt, h)
}

func (s *Sequence) applyDecodedBatch(l platform.Authority, raw []byte, result acceptedformat.Batch, receipt *pb.ChangeRecord, h BatchApply) (bool, error) {
	prepared, err := s.prepareDecodedBatch(l, raw, result, receipt, h)
	if err != nil || prepared == nil {
		return false, err
	}
	return s.PromoteBatch(prepared, h)
}

func (s *Sequence) CheckSubmission(m platform.Member, sub *pb.Submission) *platform.Error {
	if sub.GetTenantId() != s.ID || sub.GetPrincipalId() != m.ID {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	if sub.GetIdempotencyKey() == "" || sub.GetTarget() == nil || sub.GetSchema() == nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The submission has an invalid identity")
	}
	s.Projection.RecordRowRead(sub.GetTarget().GetType(), sub.GetTarget().GetId())
	return nil
}

// SubmittedAudit is the audit entry an accepted submission commits with its result.
func SubmittedAudit(member string, a platform.Service, record *pb.ChangeRecord, refusal *platform.Error, at time.Time) *protocol.AuditEntry {
	if refusal != nil || record == nil || a == nil {
		return nil
	}
	audit := Submitted(member, a, record.GetSubmission(), at.UTC())
	return &audit
}

func Submitted(member string, a platform.Service, s *pb.Submission, at time.Time) protocol.AuditEntry {
	return protocol.AuditEntry{ID: "submit:" + protocol.ServiceID(a) + ":" + s.GetIdempotencyKey(), At: at, Member: member, App: protocol.ServiceID(a), Action: s.GetSchema().GetName(),
		Target: s.GetTarget().GetType() + "/" + s.GetTarget().GetId()}
}
