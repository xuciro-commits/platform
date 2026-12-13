package host

import (
	"context"
	"platformserver/kernel"
	"platformserver/kernel/protocol"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	releaseowner "platformserver/services/devops/releases"
	"platformserver/services/objects"
	build "platformserver/services/resources/authoring"
	"platformserver/services/resources/monitoring"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
)

func (t *Tenant) importBatches(m platform.Member, info platform.RecordTypeInfo, groups []objects.ImportGroup, now time.Time) ([]protocol.ImportRow, *platform.Error) {
	prepare := func(scope *Tenant, g objects.ImportGroup) (kernel.ImportBatch, *platform.Error) {
		if err := scope.Projection.Current().PrefetchSubmissions(info.App, info.Type, g.IDs, g.Keys); err != nil {
			return kernel.ImportBatch{}, kernel.CommitRefusal(err)
		}
		return scope.prepareImport(m, info, g.ImportFile, now)
	}
	commit := func(g objects.ImportGroup, value kernel.ImportBatch) *platform.Error {
		return t.SettleAcceptedBatch(t.readContext(), t.apps, m, value.Items, now, t.committedResult(t.settlement()), t.quarantined, info, g.IDs, g.Keys)
	}
	return kernel.ImportStream[objects.ImportGroup]{Sequence: &t.Sequence, Commit: commit, MissingUpload: t.uploads.Unavailable, Unavailable: func() bool { return t.businessStopped() || t.recordReadRefusal() != nil },
		Bindings: t.bindings.Epoch,
		Prepare: func(part []objects.ImportGroup, send func(kernel.ImageVersion, kernel.ImportBatch) bool) {
			image := t.readImage.Load()
			if image == nil || !monitoring.KnownNoQuota(t.Monitoring) {
				return
			}
			readImageState(t, image.state, context.Background(), func(scope *Tenant) (bool, *platform.Error) {
				for _, group := range part {
					scope.preparedResult = &preparedAccepted{}
					batch, err := prepare(scope, group)
					batch.Uploads = scope.preparedResult.uploads
					if err != nil || !send(image.version, batch) {
						break
					}
				}
				return true, nil
			}, true)
		},
		Single: func(g objects.ImportGroup) (kernel.ImportBatch, *platform.Error) {
			return decideOnImage(t, context.Background(), "import", func(scope *Tenant) (kernel.ImportBatch, *platform.Error) { return prepare(scope, g) }, func(_ *Tenant, _ preparedAccepted, value kernel.ImportBatch, err *platform.Error) (kernel.ImportBatch, *platform.Error) {
				if err == nil {
					err = commit(g, value)
				}
				return value, err
			})
		}}.Run(groups)
}

func (t *Tenant) committedResult(settlement kernel.Settlement) kernel.CommittedResult {
	return kernel.CommittedResult{Settlement: settlement, App: t.App, Batch: t.batchApply(), Record: t.recordApply(), Publish: t.publishAccepted}
}

func (scope *Tenant) prepareImport(m platform.Member, info platform.RecordTypeInfo, file objects.ImportFile, now time.Time) (out kernel.ImportBatch, refusal *platform.Error) {
	if err := scope.Admits(m); err != nil {
		return out, err
	}
	if scope.readScope.definitions == nil {
		scope.readScope.definitions = releaseowner.NewDefinitionPlanCache(scope.definitionsFingerprint(), scope.Projection.LiveVersion(build.ResourceType))
	}
	scope.AuditLog.SetSink(nil, scope.readOrigin.AuditLog.ReadPersonal)

	outer := scope.preparedResult
	defer func() { scope.preparedResult = outer }()
	var fault error
	stage := kernel.StageImport(scope.apps, scope.enqueue, &fault)
	var stagedDelta monitoring.StagedQuotaDelta
	hasQuota := monitoring.CachedQuota(scope.readOrigin.Monitoring, scope.usagePosition(), scope.Projection) != nil
	out.Rows = scope.importRows(m, info, file, now, func(sub *pb.Submission) (*pb.ChangeRecord, *platform.Error, []platform.FieldIssue) {
		if fault != nil {
			return nil, kernel.CommitRefusal(fault), nil
		}
		var decision preparedAccepted
		scope.preparedResult = &decision
		answer, rejected := scope.prepareSubmission(m, sub, now, submitOptions{stagedDelta: stagedDelta})
		scope.preparedResult = outer
		if len(decision.entry.Body) == 0 {
			return answer.record, rejected, answer.issues
		}
		outer.uploads = append(outer.uploads, decision.uploads...)
		decision.entry.Audit = kernel.SubmittedAudit(m.ID, scope.App(decision.entry.App), answer.record, rejected, now)
		item := persistence.AcceptedAppend{Entry: decision.entry, Key: decision.key, Hash: decision.hash}
		if hasQuota {
			stagedDelta.ObserveEntry(item.Entry.App, item.Entry.Body, item.Entry.At, now, scope.Projection)
		}
		result, rejected := scope.FinishCommitted(scope.readContext(), scope.App(item.Entry.App), m, item.Hash, item.Entry.Body, scope.committedResult(stage))
		if fault == nil {
			out.Items = append(out.Items, item)
		}
		return result, rejected, answer.issues
	})
	if fault != nil {
		return kernel.ImportBatch{}, kernel.CommitRefusal(fault)
	}
	return out, scope.recordReadRefusal()
}
