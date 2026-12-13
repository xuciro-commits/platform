package host

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimekernel "platformserver/kernel"
	"platformserver/kernel/acceptedformat"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	automation "platformserver/services/automate/runtime"
	"platformserver/services/resources/monitoring"
	controlowner "platformserver/services/security/control"
)

const (
	workBurst = 100
)

func (t *Tenant) retryOf(app string) platform.Retry { return automation.RetryOf(t.App(app)) }

func (t *Tenant) enqueue(now time.Time) {
	for len(t.events) > 0 {
		e := t.events[0]
		t.events = t.events[1:]
		automation.EventRoute{MaxHops: acceptedformat.MaxHops, Apps: t.apps, Listeners: t.Listeners, Delivered: t.delivered, Emit: func(e platform.Event, names []string) {
			planned, _ := t.eventEffects(e, names, false)
			t.outbound.Add(t.current(), planned...)
		},
			Names: func(e platform.Event) []string { return t.router().Events(e) },
			Observe: func(e platform.Event, names []string) {
				for _, o := range t.Observers {
					o.Observe(e, names)
				}
			},
			Add:    func(effects ...platform.Effect) { t.outbound.Add(t.current(), effects...) },
			Exists: func(id string) bool { return t.App(id) != nil },
			Interested: func(id string, names []string, e platform.Event) bool {
				return t.App(id).(platform.Listener).Interested(names, e)
			},
			Deliver: func(id string, e automation.QueuedEvent) { t.work.Deliver(id, e, now) }}.Route(e, now)
	}
}

func (t *Tenant) delivered(d protocol.Delivery) { t.AuditLog.Delivered(d) }

func (t *Tenant) automation(app string, replaying bool) platform.Caller {
	return platform.NewCaller(runtime{t: t, scoped: true}, platform.Member{ID: "app:" + app, Tenant: t.ID, Roles: map[string]string{}}, app, replaying, true)
}

func (t *Tenant) automated(parent platform.Caller, app string) platform.Caller {
	if parent.Staging() {
		return platform.ActingCaller(parent, platform.Member{ID: "app:" + app, Tenant: t.ID}, app, true)
	}
	return t.automation(app, parent.Replaying)
}

func (t *Tenant) Work(now time.Time) {
	for range workBurst {
		if !t.Round(now, len(t.apps)) {
			return
		}
	}
}

func (t *Tenant) Round(now time.Time, budget int) (more bool) {
	for range max(budget, 1) {
		if more = t.step(now); !more {
			return false
		}
	}
	return more
}

func (t *Tenant) step(now time.Time) (more bool) {
	defer func() {
		if failure := recover(); failure != nil {
			log.Printf("tenant %s: owned work panicked: %v", t.ID, failure)
			more = false
		}
	}()
	if t.work.Paused() || !t.workLoop().Pending(now) {
		return false
	}
	type progress struct {
		more  bool
		took  int
		scope *Tenant
	}
	result, refusal := decideOnImage(t, context.Background(), "work", func(scope *Tenant) (progress, *platform.Error) {
		if t.work.Paused() {
			return progress{}, nil
		}
		more, took := scope.workLoop().Round(now, 1)
		if scope.readOrigin == nil && took > 0 {
			scope.WorkEpoch.Add(1)
		}
		return progress{more: more, took: took, scope: scope}, nil
	}, func(t *Tenant, decision preparedAccepted, value progress, refusal *platform.Error) (progress, *platform.Error) {
		if value.took == 0 || t.work.Paused() {
			return progress{}, refusal
		}
		if len(decision.entry.Body) > 0 {
			committed, err := t.acceptResult(decision.entry, decision.key, decision.hash)
			if err != nil {
				return progress{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
			t.finishCommittedWork(decision.entry.App, decision.key, decision.hash, committed)
			if t.quarantined() {
				return progress{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
			}
		}
		t.work.Adopt(&value.scope.work)
		t.WorkEpoch.Add(1)
		value.more = t.workLoop().Pending(now)
		return value, refusal
	})
	return refusal == nil && result.more
}

func (t *Tenant) replay(now time.Time, replaying bool) automation.Replay {
	return automation.Replay{Board: &t.work, App: t.App, Delivered: t.delivered, Enqueue: func() { t.enqueue(now) },
		Caller:  func(app string) platform.Caller { return t.automation(app, replaying) },
		Names:   func(e platform.Event) []string { return t.router().Events(e) },
		Listens: func(app string) bool { return slices.Contains(t.Listeners, app) },
		Retry:   t.retryOf,
		Start:   func(id string) uint32 { generation, _, _ := t.Works.Start(id, "host"); return generation },
		Finish:  func(id string, generation uint32, failed bool) { t.Works.Finish(id, generation, failed) },
		SetHops: func(n int) { t.hops = n },
		Failed: func(title, why, id string) {
			t.failedWork(func() platform.Caller { return t.automation(controlowner.PlatformApp, replaying) }, title, why, id, now)
		},
		Observe: func(source, runID, app, resource, status, title, detail string) {
			t.observeOwnerRun(now, source, runID, app, resource, status, title, detail)
		}}
}

func (t *Tenant) failedWork(caller func() platform.Caller, title, why, id string, now time.Time) {
	if t.App(controlowner.PlatformApp) == nil {
		return
	}
	caller().Notify(platform.Notification{Category: protocol.NotificationSystem, Title: title, Body: why + ". Retry it in Settings → Automation once the cause is fixed.",
		Key: "failed:" + id}, now, platform.Recipient{AppRole: controlowner.Admin})
}

func (t *Tenant) notify(c platform.Caller, n platform.Notification, now time.Time, to []platform.Recipient) []string {
	book := t.recipientBook()
	members := book.Members(c.App, to, now.UTC().Format(time.DateOnly))
	delivery := book.Reach(members)
	t.opsMu.Lock()
	defer t.opsMu.Unlock()
	out := t.Notices.Deliver(c.App, n, now, members, delivery, func(x platform.Notification, to protocol.Reach) {
		to = actions.IdentityMailReach(x, to, t.IdentityOwner)
		t.outbound.Add(trace.SpanContext{}, actions.PlanMailNotice(t.ID, x, to, t.endpoints.All, t.i18n.Say, t.outbound.Get)...)
	})
	t.acted += len(out)
	return out
}

func (t *Tenant) recipients(c platform.Caller, now time.Time, to []platform.Recipient) []string {
	return t.recipientBook().Members(c.App, to, now.UTC().Format(time.DateOnly))
}

func (t *Tenant) recipientBook() controlowner.RecipientBook {
	return controlowner.RecipientBook{Identity: t.IdentityOwner, Directory: t.Directory}
}

func (t *Tenant) setting(c platform.Caller, name string) string {
	return t.settings.ValueFor(c.App, name, t.apps)
}

func (t *Tenant) Settings() []controlowner.AppSettings {
	t.opsMu.Lock()
	defer t.opsMu.Unlock()
	return t.settings.AppsOf(t.apps)
}

func (t *Tenant) settingDecision() controlowner.Decider {
	return controlowner.SettingDecision{
		Checks: controlowner.SettingChecks{App: t.App, Logging: t.logging().CheckSetting,
			Values: []func(string, string) *platform.Error{func(id, value string) *platform.Error { return t.knowledgeRuntime().CheckSetting(id, value) }, t.modelResolver().CheckSetting}},
		Settings:       &t.settings,
		EmbeddingModel: protocol.KnowledgeApp + "/" + protocol.SettingKnowledgeEmbeddingModel,
		EmbeddingNext:  protocol.KnowledgeApp + "/" + protocol.SettingKnowledgeEmbeddingNext,
		ActiveSpace:    embeddingActiveSpace,
		VectorSpace:    func(name string) string { return t.knowledgeRuntime().VectorSpace(name) },
	}.Decide
}

func (t *Tenant) workLoop() automation.WorkLoop {
	return automation.Worker{Board: &t.work, Apps: t.apps, Active: t.OwnerActive, Accept: t.acceptWork,
		Replay: func(now time.Time) automation.Replay { return t.replay(now, true) }}.Loop()
}

func (t *Tenant) validateAcceptedIntents(intents []platform.Effect) error {
	return runtimekernel.CheckIntents(t.ID, intents, func(app string) bool { return t.App(app) != nil }, t.outbound.Has)
}

func (t *Tenant) installAcceptedIntents(intents []platform.Effect) {
	t.outbound.Add(t.current(), intents...)
}

func (d *stagedDecision) recipients(c platform.Caller, now time.Time, to []platform.Recipient) []string {
	return (controlowner.RecipientBook{Directory: d.directoryView()}).Members(c.App, to, now.UTC().Format(time.DateOnly))
}

func (d *stagedDecision) Notify(c platform.Caller, n platform.Notification, now time.Time, to []platform.Recipient) []string {
	console := d.tenant.IdentityProfile
	if private := d.privateRoles.IdentityProfiles[controlowner.PlatformApp]; private != nil {
		console = private
	}
	return d.Notices.Deliver(c.App, n, now, d.recipients(c, now, to), console, func(x platform.Notification, reach protocol.Reach) []platform.Effect {
		router := d.routingTenant()
		router.opsMu.Lock()
		defer router.opsMu.Unlock()
		reach = actions.IdentityMailReach(x, reach, console)
		return actions.PlanMailNotice(router.ID, x, reach, router.endpoints.All, router.i18n.Say, router.outbound.Get)
	})
}

func (t *Tenant) applyAcceptedNotices(n *acceptedformat.Notices) {
	delta, effects := t.Notices.Apply(n)
	t.opsMu.Lock()
	t.acted += delta
	t.opsMu.Unlock()
	t.outbound.Add(t.current(), effects...)
}

func (t *Tenant) acceptWork(task *automation.Task, now time.Time) (outcome string) {
	if task.Event != nil {
		end := t.begin("deliver "+task.Event.Record.GetSubmission().GetSchema().GetName()+" to "+task.App, task.Event.Span,
			attribute.String("platform.app", task.App), attribute.String("platform.target", runtimekernel.Target(task.Event.Record.GetSubmission())))
		defer func() { end(outcome); monitoring.Counted(t.ID, "delivery", task.App, outcome) }()
	}
	defer func() {
		if p := recover(); p != nil {
			t.hops = 0
			t.observeOwnerRun(Now(), "work", "", task.App, "", "failed", "Accepted work", fmt.Sprint(p))
			outcome = pb.ErrorCode_ERROR_CODE_CONFLICT.String()
		}
	}()
	return automation.WorkAcceptance{Tenant: t.ID, Fork: t.forkWorkState, Retry: t.retryOf,
		Bind: func(app string) ([]platform.AssetBinding, error) {
			return t.bindApplications(platform.AssetRef{App: app, Kind: platform.AssetApp, Name: app}, "", "", app)
		},
		Draft: func(task *automation.Task, now time.Time) automation.WorkDraft {
			draft := t.newStagedDecision()
			draft.At = now
			if task.Event != nil {
				draft.Hops = task.Event.Hops + 1
			}
			c := draft.appCaller(task.App)
			return automation.WorkDraft{
				Decide: func() (*platform.Error, []acceptedformat.AuthorizationEvidence) {
					refusal := decideWork(t, draft, c, task, now)
					return refusal, slices.Clone(draft.Authorizations)
				},
				Reset: func() { draft = t.newStagedDecision(); draft.At = now },
				Failed: func(title, why, id string) {
					t.failedWork(func() platform.Caller { return draft.appCaller(controlowner.PlatformApp) }, title, why, id, now)
				},
				Decision: func(result *acceptedformat.Work) error { return draft.WorkDecision(draft.sources(), result, now) },
				Commit: func(result acceptedformat.Work) string {
					return t.CommitWork(task.App, c.Member, result, now, runtimekernel.WorkCommit{Changes: t.changeApply(), Versions: draft.FlowVersions,
						Stage: t.stageEntry, Commit: t.acceptResult, Finish: t.finishCommittedWork})
				}}
		}}.Accept(task, now)
}

func (t *Tenant) finishCommittedWork(app, key, hash string, committed []byte) string {
	return t.FinishWork(app, key, hash, committed, runtimekernel.CommittedWork{Settlement: t.settlement(), Apply: t.applyAcceptedWork})
}

func decideWork(t *Tenant, d *stagedDecision, c platform.Caller, task *automation.Task, now time.Time) (refusal *platform.Error) {
	defer func() {
		t.hops = 0
		if p := recover(); p != nil {
			refusal = platform.RefuseOutsideAcceptedBoundary()
			if p != errStagedEffect {
				refusal = platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The owner failed while handling this work: {reason}", fmt.Sprint(p))
			}
		}
	}()
	return automation.WorkDecision{Owner: t.App, Listens: func(app string) bool { return slices.Contains(t.Listeners, app) },
		Authorize: func(permission string, roles []string, declared bool) *platform.Error {
			return d.authorizeNative(c, permission, "action", roles, declared)
		},
		State:  func() platform.Service { return d.stateApp(t.App(task.App)) },
		Routed: func(e platform.Event) []string { return t.router().Events(e) },
		Hops:   func(n int) { t.hops = n },
		Finish: func() *platform.Error { return d.finishStaged(now) }}.Decide(c, task, now)
}

func (t *Tenant) applyAcceptedWork(raw []byte) (bool, error) {
	return t.ApplyWorkResult(raw, runtimekernel.WorkApply{Changes: t.changeApply(), Works: t.Works, App: t.App, Publish: t.publishAccepted,
		Task: t.work.Restorer(t.delivered)})
}

func (t *Tenant) forkWorkState() *protocol.Works { return runtimekernel.ForkWorks(t.Works) }
