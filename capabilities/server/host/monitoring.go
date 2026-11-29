package host

import (
	"cmp"
	"context"
	"encoding/json"
	runtimekernel "platformserver/kernel"
	"platformserver/kernel/protocol"
	"platformserver/kernel/records"
	persistence "platformserver/kernel/store"
	automation "platformserver/services/automate/runtime"
	dataowner "platformserver/services/data"
	compute "platformserver/services/functions/runtime"
	"platformserver/services/resources/monitoring"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/acceptedformat"
	"platformserver/platform"
	"platformserver/services/actions"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
)

func (t *Tenant) monitoringRuns(m platform.Member, filter monitoring.MonitoringRunFilter, now time.Time) (monitoring.MonitoringRunPage, *platform.Error) {
	m = t.authorizationMember(m)
	return monitoring.RunIndex{
		Tenant: t.ID, Scope: m.ID,
		Query:   func(q protocol.RunIndexQuery) (protocol.RunIndexPage, error) { return t.Log().QueryRunIndex(q) },
		Replace: func(entries []protocol.RunIndexEntry) error { return t.Log().ReplaceRunIndex(t.ID, m.ID, entries) },
		Refresh: func(rebuild func() ([]monitoring.MonitoringCoverage, bool)) []monitoring.MonitoringCoverage {
			return t.runIndex.Refresh(m.ID, now, rebuild)
		},
		FromOwners: func(filter monitoring.MonitoringRunFilter) (monitoring.MonitoringRunPage, *platform.Error) {
			return t.monitoringRunsFromOwners(m, filter, now)
		},
		Observe: func(run monitoring.MonitoringRun) {
			t.observeOwnerRun(now, "run", run.ID, monitoring.RunResourceApp(run), run.RecordRef, run.Status, run.Title, run.OwnerStatus)
		},
	}.Runs(filter)
}

func monitoringRecords[T any](t *Tenant, m platform.Member, typ string, coverage *monitoring.MonitoringCoverage, now time.Time) ([]T, *platform.Error) {
	return monitoring.Records[T](func() ([]any, bool, *platform.Error) {
		page, refusal := t.objectOwner(t.Projection).SelectionFrom(t.Projection, m, typ, platform.Query{Sort: []string{"id"}, Archived: true}, now)
		return page.Records, page.Partial, refusal
	}, coverage)
}

func (t *Tenant) monitoringRunsFromOwners(m platform.Member, filter monitoring.MonitoringRunFilter, now time.Time) (monitoring.MonitoringRunPage, *platform.Error) {
	m = t.authorizationMember(m)
	return build.OwnerRuns{Filter: filter, Now: now, Data: t.DataOwner(),
		Admits:      func() *platform.Error { return t.Admits(m) },
		Definitions: func() ([]platform.Definition, error) { return t.DefinitionsFor(m) },
		Catalog:     func() []platform.Action { return t.Catalog(m) },
		Readable:    func(ref string) bool { return t.readable(m, ref, now) },
		CanRetry: func(schema, typ, id string) bool {
			c := platform.NewCaller(runtime{t: t, scoped: true}, m, "", false, false)
			decision := t.authorizeFrom(t.Projection, c, platform.AuthzRequest{Principal: m.ID, Tenant: m.Tenant, Kind: "action", Action: schema, Type: typ, Record: id}, now, false)
			return decision.Allow && t.delegatedBound(m, &pb.Submission{Schema: &pb.SchemaRef{Name: schema}, Target: &pb.EntityRef{Type: typ, Id: id}}) == nil
		},
		Select: func(typ string) ([]any, bool, *platform.Error) {
			page, refusal := t.objectOwner(t.Projection).SelectionFrom(t.Projection, m, typ, platform.Query{Sort: []string{"id"}, Archived: true}, now)
			return page.Records, page.Partial, refusal
		},
		Operations: func() []build.OperationRun {
			var operations []build.OperationRun
			for _, queued := range t.outbound.Select(func(x actions.Queued) bool { return x.Endpoint == acceptedformat.OperationEndpoint }) {
				result, refused := t.operationResult(platform.NewCaller(runtime{t: t, scoped: true}, m, controlowner.PlatformApp, false, false), queued.Effect.ID)
				operation := build.OperationRun{Effect: queued.Effect, Result: result, Refusal: refused}
				var binding compute.OperationBinding
				if json.Unmarshal([]byte(queued.Effect.Body), &binding) != nil {
					operation.Invalid = true
				}
				operation.Build, operation.Title = binding.Build != nil, cmp.Or(binding.Definition.Title, binding.Definition.Name)
				operations = append(operations, operation)
			}
			return operations
		},
		Work: func() ([]build.WorkRun, *platform.Error) {
			value, refusal := t.read(m, "work")
			if refusal != nil {
				return nil, refusal
			}
			var tasks []build.WorkRun
			for _, task := range value.([]automation.Task) {
				run := build.WorkRun{ID: task.ID, Title: task.Title, App: task.App, Kind: task.Kind, Status: task.Status, State: task.State, Last: task.Last, Due: task.Due}
				if task.Kind == "delivery" && task.Event != nil {
					run.RecordRef = runtimekernel.Target(task.Event.Record.GetSubmission())
				}
				tasks = append(tasks, run)
			}
			return tasks, nil
		},
		Effects: func() ([]platform.Effect, *platform.Error) {
			value, refusal := t.read(m, "effects")
			if refusal != nil {
				return nil, refusal
			}
			return value.([]platform.Effect), nil
		},
		Schemas:      build.OwnerRunSchemas{FlowRetry: automation.SchemaFlowRetry, WorkRetry: controlowner.SchemaWorkRetry, WorkType: controlowner.WorkType, EffectRetry: controlowner.SchemaEffectRetry, EffectType: controlowner.EffectType},
		Integrations: func() ([]dataowner.IntegrationEffect, *platform.Error) { return t.integrationEffects(m, now) },
	}.Page()
}

func (t *Tenant) usagePosition() int64 {
	origin := cmp.Or(t.readOrigin, t)
	var rtPos int64
	if origin.RuntimePosition != nil {
		rtPos = origin.RuntimePosition()
	}
	return cmp.Or(t.Projection.Current().Applied(), rtPos, t.SnapshotPosition)
}

func (t *Tenant) usageInput(now time.Time) (*monitoring.Monitoring, monitoring.UsageInput) {
	origin := cmp.Or(t.readOrigin, t)
	var entries func(int64) ([]monitoring.JournalSlice, error)
	if origin.JournalEntries != nil {
		entries = func(after int64) ([]monitoring.JournalSlice, error) {
			raw, err := origin.JournalEntries(t.readContext(), after)
			return monitoring.SliceJournalEntries(raw, func(e persistence.Entry) monitoring.JournalSlice {
				return monitoring.JournalSlice{At: e.At, App: e.App, Body: e.Body}
			}), err
		}
	}
	in := monitoring.UsageInput{Tenant: t.ID, Now: now, Records: t.Projection, Position: t.usagePosition(), Entries: entries}
	if t.Models != nil {
		in.AIUsage = t.Models.Usage()
	}
	if t.PackageOwner != nil {
		in.Packages = t.PackageOwner.InstalledPackages()
	}
	return origin.Monitoring, in
}

func (t *Tenant) tenantUsage(now time.Time) protocol.TenantUsage {
	mon, in := t.usageInput(now)
	return monitoring.ProjectUsage(mon, in)
}

func (t *Tenant) quotaUsage(now time.Time, delta monitoring.StagedQuotaDelta) protocol.TenantUsage {
	mon, in := t.usageInput(now)
	return monitoring.ProjectQuotaUsage(mon, in, delta)
}

func (t *Tenant) checkInputHardQuota(a platform.AcceptedInputApp, name string, body []byte, now time.Time) *platform.Error {
	var auth string
	if a != nil {
		auth = a.Manifest().ID
	}
	return t.checkHardQuota(monitoring.InputQuotaSubmission(auth, name, body), now, monitoring.StagedQuotaDelta{})
}

func (t *Tenant) checkHardQuota(s *pb.Submission, now time.Time, delta monitoring.StagedQuotaDelta) *platform.Error {
	var pkgs map[string]*protocol.InstalledPackage
	if t.PackageOwner != nil {
		pkgs = t.PackageOwner.InstalledPackages()
	}
	return monitoring.CheckSubmissionHardQuota(cmp.Or(t.readOrigin, t).Monitoring, t.usagePosition(), t.Projection, s, pkgs, func() protocol.TenantUsage { return t.quotaUsage(now, delta) })
}

func (t *Tenant) notifySoftQuota(now time.Time) {
	if t.readOrigin != nil || t.App(protocol.WorkApp) == nil {
		return
	}
	monitoring.NotifySoftQuota(t.Monitoring, monitoring.SoftQuotaDispatch{
		Tenant: t.ID, Now: now,
		FastIn: func() monitoring.UsageInput { _, in := t.usageInput(now); return in },
		InView: func(fn func(*records.Store, int64, protocol.TenantUsage)) {
			_, _ = recordRead(t, context.Background(), func(v *Tenant) (struct{}, *platform.Error) {
				fn(v.Projection, v.usagePosition(), v.quotaUsage(now, monitoring.StagedQuotaDelta{}))
				return struct{}{}, nil
			})
		},
		Admins: func() []string { return (hostView{t: t}).Holding(controlowner.PlatformApp, controlowner.Admin) },
		Submit: func(c platform.Member, s *pb.Submission) bool {
			r, e := t.submitBackground(c, s, now)
			return e == nil && r != nil
		},
	})
}

func (t *Tenant) setHostQuota(req protocol.QuotaRequest, subject string, now time.Time) error {
	caller, sub, audit, err := monitoring.PrepareHostQuota(t.ID, subject, req, cmp.Or(now, Now()))
	if err != nil {
		return err
	}
	if _, refusal := t.submitBackground(caller, sub, cmp.Or(now, Now())); refusal != nil {
		return refusal
	}
	t.AuditLog.Remember(audit)
	return nil
}

func (t *Tenant) runHostBackup(req protocol.BackupRequest, subject string, now time.Time) error {
	now = cmp.Or(now, Now())
	status := monitoring.ResolveBackupRequest(req, now, func() (int64, int64, error) {
		var entries []persistence.Entry
		if t.JournalEntries != nil {
			raw, err := t.JournalEntries(context.Background(), 0)
			if err != nil {
				return 0, 0, err
			}
			entries = raw
		}
		archive, err := persistence.EncodeTenantBackup(t.ID, acceptedIdentity, entries, nil)
		return int64(len(entries)), int64(len(archive)), err
	})
	caller, sub, audit := monitoring.PrepareHostBackup(t.ID, subject, status, req.Reason, now)
	if _, refusal := t.submitBackground(caller, sub, now); refusal != nil {
		return refusal
	}
	t.AuditLog.Remember(audit)
	return nil
}

func (t *Tenant) SyncAlertsTick(now time.Time) {
	if t.Monitoring != nil && t.Monitoring.LaneTracker().AllowBackgroundTick(now, 15*time.Second) {
		t.SyncAlerts(now)
	}
}

func (t *Tenant) SyncAlerts(now time.Time) {
	if t.readOrigin != nil || t.businessStopped() || t.quarantined() || t.Monitoring == nil {
		return
	}
	now = cmp.Or(now, Now())
	t.FlushObservations()
	lane := t.laneHealth(now, true)
	freeBytes, _, freePct := monitoring.DiskUsage(".")
	var summarize func(time.Time, time.Time) (protocol.ObservationSummary, error)
	if t.Log() != nil {
		summarize = func(from, to time.Time) (protocol.ObservationSummary, error) {
			return t.Log().SummarizeObservations(t.ID, "", from, to)
		}
	}
	var caller platform.Member
	subs, _ := recordRead(t, context.Background(), func(view *Tenant) ([]*pb.Submission, *platform.Error) {
		sig := monitoring.AlertSignals{
			Tenant: t.ID, Now: now, CurrentHeldMillis: lane.HeldSeconds * 1000, CurrentHolder: lane.Holder,
			Tracker: t.Monitoring.LaneTracker(), Summarize: summarize, Backup: monitoring.CurrentBackup(view.Projection),
			DiskFreePercent: freePct, DiskFreeBytes: freeBytes,
		}
		var out []*pb.Submission
		caller, out = monitoring.ReconcileAlertSubmissions(t.ID, view.Projection, sig, func() []string {
			return (hostView{t: t}).Holding(controlowner.PlatformApp, controlowner.Admin)
		})
		return out, nil
	})
	for _, sub := range subs {
		_, _ = t.submitBackground(caller, sub, now)
	}
}

func (t *Tenant) setHostAlertRule(req protocol.AlertRuleRequest, subject string, now time.Time) ([]protocol.AlertRule, error) {
	now = cmp.Or(now, Now())
	var caller platform.Member
	var sub *pb.Submission
	var audit protocol.AuditEntry
	var err error
	_, _ = recordRead(t, context.Background(), func(v *Tenant) (struct{}, *platform.Error) {
		caller, sub, audit, err = monitoring.PrepareHostAlertRule(t.ID, subject, v.Projection, req, now)
		return struct{}{}, nil
	})
	if err != nil {
		return nil, err
	}
	if _, refusal := t.submitBackground(caller, sub, now); refusal != nil {
		return nil, refusal
	}
	t.AuditLog.Remember(audit)
	t.SyncAlerts(now)
	rules, _ := recordRead(t, context.Background(), func(v *Tenant) ([]protocol.AlertRule, *platform.Error) {
		return monitoring.CurrentAlertRules(v.Projection), nil
	})
	return rules, nil
}
