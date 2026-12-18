package work

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	pb "platformkernel/gen/platform/kernel/v1alpha1"

	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	actioncatalog "platformserver/services/actions/catalog"
)

const (
	ID                   = runtimeprotocol.WorkApp
	ApprovalType         = runtimeprotocol.WorkApprovalType
	TaskType             = runtimeprotocol.WorkTaskType
	Admin                = "admin"
	SchemaRequest        = runtimeprotocol.WorkApprovalRequestSchema
	DelegationType       = "work.delegation"
	SchemaDelegate       = "work.delegation.add"
	SchemaUndelegate     = "work.delegation.end"
	ViewType             = runtimeprotocol.WorkViewType
	SchemaViewSave       = "work.view.save"
	SchemaViewRemove     = "work.view.remove"
	SchemaViewShare      = "work.view.share"
	ViewPreferenceType   = "work.viewpreference"
	SchemaViewPreference = "work.viewpreference.set"
	NavPreferenceType    = "work.navpreference"
	SchemaNavPreference  = "work.navpreference.set"
)

type ApprovalRequest = runtimeprotocol.ApprovalRequest

type ApprovalStep = runtimeprotocol.ApprovalStep

func approvalRequired(s ApprovalStep) int {
	if s.All {
		return len(s.Approvers)
	}
	if s.Count > 0 {
		return s.Count
	}
	return 1
}

type Delegation = runtimeprotocol.WorkDelegation

type WorkTask = runtimeprotocol.WorkTask

type SavedView = runtimeprotocol.SavedView

type Work struct {
	mu           sync.Mutex
	host         runtimeprotocol.WorkHost
	authority    platform.Authority
	authorities  platform.Authorities
	entitiesOnce sync.Once
	entityList   []platform.RecordType
}

var _ runtimeprotocol.ApprovalOwner = (*Work)(nil)
var _ runtimeprotocol.OwnerAttacher = (*Work)(nil)

func (w *Work) AttachWork(h runtimeprotocol.WorkHost) { w.host = h }

func (w *Work) AttachOwner(bindings runtimeprotocol.OwnerBindings) { w.AttachWork(bindings.Work) }

func (w *Work) RequestApproval(c platform.Caller, held *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	if c.Automation || c.Tenant == "" || held.GetTenantId() != c.Tenant || held.GetPrincipalId() != c.ID || held.GetAuthority() != c.App {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The approval needs its original authorised member")
	}
	raw, err := protojson.Marshal(held)
	if err != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	payload, err := json.Marshal(map[string]any{"requester": c.ID, "submission": json.RawMessage(raw)})
	if err != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	id := c.App + "." + held.GetIdempotencyKey()
	automation := w.host.Automation(c, ID)
	request := &pb.Submission{TenantId: c.Tenant, PrincipalId: automation.ID, Authority: ID,
		IdempotencyKey: "approval:" + id, Target: &pb.EntityRef{Type: ApprovalType, Id: id},
		Schema: &pb.SchemaRef{Name: SchemaRequest, Version: 1}, Payload: payload}
	return platform.Decide(automation, w, request, now)
}

func New(tenant string, authorities platform.Authorities) *Work {
	w := &Work{}
	var actions []platform.Action
	actions = append(actions, refusalEscalationAction())
	actions = append(actions, taskActions()...)
	actions = append(actions, takeAction())
	for _, e := range w.entities() {
		actions = append(actions, actioncatalog.EntityActions(e)...)
	}
	actions = append(actions, platform.Action{Schema: SchemaRequest, Target: ApprovalType, Capability: "approvals", Title: "Request approval",
		Description: "Hold a submission until its approvers agree (made by the host when an action needs approval).", Payload: []platform.Field{}, Automation: true},
		platform.Action{Schema: runtimeprotocol.SchemaWorkApprovalMigrate, Target: ApprovalType, Capability: "approvals", Title: "Migrate approvals",
			Description: "Apply governed package upgrade policies to pending approvals.", Payload: []platform.Field{}, Automation: true},
		platform.Action{Schema: SchemaQuestionRequest, Target: QuestionType, Capability: "approvals", Title: "Ask before acting",
			Description: "Hold an AI submission as a question in the requester's inbox until answered.", Payload: []platform.Field{}, Automation: true},
		platform.Action{Schema: SchemaViewSave, Target: ViewType, Capability: "views", Title: "Save view", Description: "Save a view of a list under a name, or change your own.",
			Payload: []platform.Field{{Name: "title", Type: "string", Required: true, Description: "Its name"}, {Name: "entity", Type: "string", Required: true, Description: "The entity type listed"},
				{Name: "state", Type: "string", Description: "The list's state: search, grouping, pivot or chart"}}, Roles: []string{platform.AnyMember}},
		platform.Action{Schema: SchemaViewRemove, Target: ViewType, Capability: "views", Title: "Remove view", Description: "Remove one of your saved views.",
			Payload: []platform.Field{}, Roles: []string{platform.AnyMember}})
	actions = append(actions,
		platform.Action{Schema: SchemaDelegate, Target: DelegationType, New: true, Capability: "delegation", Title: "Delegate approvals",
			Description: "Hand your approvals and tasks to another member from a first to a last day: they decide for you, and the request says so.",
			Payload: []platform.Field{{Name: "to", Type: "string", Required: true, Description: "The delegate's member ID"},
				{Name: "start", Type: "date", Required: true, Description: "First day"}, {Name: "end", Type: "date", Required: true, Description: "Last day"}},
			Roles: []string{platform.AnyMember}},
		platform.Action{Schema: SchemaUndelegate, Target: DelegationType, Capability: "delegation", Title: "End delegation",
			Description: "End one of your delegations.", Payload: []platform.Field{}, Roles: []string{platform.AnyMember}})
	actions = append(actions, viewActions()...)
	actions = append(actions, inboxTriageActions()...)
	actions = append(actions, channelActions()...)
	actions = append(actions, messageActions()...)
	actions = append(actions, messageIngestExternalAction())
	actions = append(actions, pollActions()...)
	actions = append(actions, w.policyActions()...)
	w.authorities = authorities
	w.authority = authorities(
		tenant,
		ID,
		platform.NewCatalog(actions...),
		ApprovalType,
		QuestionType,
		TaskType,
		ViewType,
		ViewPreferenceType,
		NavPreferenceType,
		InboxStateType,
		ChannelType,
		ChannelMemberType,
		MessageType,
		PollType,
		ScheduledMessageType,
		DelegationType,
		PolicyType,
		InboxPolicyType,
		AppPolicyType,
	)
	return w
}

func (w *Work) entities() []platform.RecordType {
	everyone := []string{platform.AnyMember}
	out := []platform.RecordType{
		{Type: ApprovalType, Title: "Approval request", Model: ApprovalRequest{},
			Scope: platform.Scope{Participants: func(record any) []string {
				a := record.(ApprovalRequest)
				out := []string{a.Requester}
				for _, l := range a.Levels {
					out = append(out, approvalCandidates(l)...)
				}
				return out
			}},
			Lifecycle: &platform.Lifecycle{Field: "state", Initial: "pending",
				States: []platform.State{{Name: "pending", Title: "Pending", Tone: "warning"}, {Name: "suspended", Title: "Suspended", Tone: "warning"},
					{Name: "approved", Title: "Approved", Tone: "success"},
					{Name: "rejected", Title: "Rejected", Tone: "danger"}, {Name: "refused", Title: "Refused when run", Tone: "danger"},
					{Name: "withdrawn", Title: "Withdrawn", Tone: "neutral"}},
				Actions: []platform.ActionType{
					{Name: "approve", Title: "Approve", Roles: everyone, Capability: "approvals",
						Description: "Approve at the level you are an approver of; the last approval runs the held action with the rules of that moment.",
						Parameters:  []platform.Field{{Name: "note", Label: "Approval note", Type: "string", Description: "Why"}},
						Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"pending"}}},
						Rules:       []platform.ActionRule{{Function: w.approve}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"pending", "approved", "refused"}}}, {Receipt: w.opened}}},
					{Name: "reject", Title: "Reject", Roles: everyone, Capability: "approvals",
						Description: "Reject the request at the level you are an approver of.", Parameters: []platform.Field{{Name: "note", Type: "string", Description: "Why"}},
						Criteria: platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"pending"}}},
						Rules:    []platform.ActionRule{{Function: w.reject}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"rejected"}}}, {Receipt: w.ended}}},
					{Name: "withdraw", Title: "Withdraw", Roles: everyone, Capability: "approvals", Description: "Withdraw your own request.",
						Criteria: platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"pending", "suspended"}}},
						Rules:    []platform.ActionRule{{Function: w.requester}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"withdrawn"}}}, {Receipt: w.ended}}},
					{Name: "resume", Title: "Resume", Roles: everyone, Capability: "approvals", Description: "Resume an approval suspended during a package upgrade.",
						Criteria: platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"suspended"}}},
						Rules:    []platform.ActionRule{{Function: w.resumeApproval}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"pending"}}}, {Receipt: w.resumedApproval}}},
				}}},
		{Type: TaskType, Title: "Task", Model: WorkTask{}, Derived: []platform.Derivation{{From: "ref", Fields: []string{"title", "body"}}}, Withheld: "withheld",
			Scope: platform.Scope{Participants: func(record any) []string {
				task := record.(WorkTask)
				if task.Dispatch != nil {
					return nil // Routed work is exposed only by the checked work reads.
				}
				return append([]string{task.Assignee, task.Created.By}, task.Candidates...)
			}},
			Lifecycle: &platform.Lifecycle{Field: "state", Initial: "open",
				States: []platform.State{{Name: "open", Title: "Open", Tone: "info"}, {Name: "done", Title: "Done", Tone: "success"}, {Name: "canceled", Title: "Canceled", Tone: "neutral"}},
				Actions: []platform.ActionType{
					{Name: "cancel", Title: "Cancel", Description: "Cancel a work item you created or were assigned.", Roles: everyone, Capability: "tasks", Parameters: []platform.Field{},
						Criteria: platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"open"}}},
						Rules:    []platform.ActionRule{{Function: w.cancelTask}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"canceled"}}}},
						Effects: []func(platform.Caller, *pb.ChangeRecord, any, time.Time){func(c platform.Caller, _ *pb.ChangeRecord, record any, _ time.Time) {
							w.closed(c, record.(*WorkTask).ID)
						}}},
					{Name: "claim", Title: "Take", Roles: everyone, Capability: "tasks",
						Description: "Take a task offered to you, so others see it is yours.",
						Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"open"}}},
						Rules:       []platform.ActionRule{{Function: w.claim}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"open"}}}}},
					{Name: "complete", Title: "Done", Roles: everyone, Capability: "tasks",
						Parameters:  []platform.Field{{Name: "answer", Type: "string", Description: "One of the task's answers, when it has any"}},
						Description: "Mark a task of yours done.",
						Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"open"}}},
						Rules:       []platform.ActionRule{{Function: w.completer}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"done"}}}},
						Effects: []func(platform.Caller, *pb.ChangeRecord, any, time.Time){func(c platform.Caller, _ *pb.ChangeRecord, record any, _ time.Time) {
							w.closed(c, record.(*WorkTask).ID)
						}}},
					{Name: "reopen", Title: "Reopen", Roles: everyone, Capability: "tasks",
						Description: "Reopen a completed or canceled work item.",
						Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{"done", "canceled"}}},
						Rules:       []platform.ActionRule{{Function: w.reopenTask}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{"open"}}}}},
				}}},
		w.questionEntity(),
	}
	out = append(out, staticWorkEntities...)
	out = append(out, w.channelEntities()...)
	return out
}

var (
	staticWorkEntities = func() []platform.RecordType {
		out := []platform.RecordType{
			policyEntity(),
			inboxPolicyEntity(),
			appPolicyEntity(),
			savedViewEntity(),
			inboxStateEntity(),
			{Type: ViewPreferenceType, Title: "Saved view preference", Model: runtimeprotocol.SavedViewPreference{},
				Scope: platform.Scope{Default: platform.ScopeOwn, Owner: "member", Participants: func(record any) []string { return []string{record.(runtimeprotocol.SavedViewPreference).Member} }}},
			{Type: NavPreferenceType, Title: "Navigation preference", Model: runtimeprotocol.NavPreference{},
				Scope: platform.Scope{Default: platform.ScopeOwn, Owner: "member", Participants: func(record any) []string { return []string{record.(runtimeprotocol.NavPreference).Member} }}},
			{Type: DelegationType, Title: "Delegation", Model: Delegation{}, Description: "A member's approvals and tasks handed to another for some days; the delegate decides for them, and the request says so.",
				Scope: platform.Scope{Participants: func(record any) []string { d := record.(Delegation); return []string{d.From, d.To} }}},
		}
		out = append(out, messageEntities()...)
		out = append(out, pollEntities()...)
		return out
	}()
	workConsumptions = messageBridgeConsumptions()
	workReads        = []string{"inbox", "work-available", "work-routing", "work-direct", "requests", "views", "messages"}
	workReadSources  = map[string]string{"work-available": "record", "work-routing": "record", "work-direct": "record"}
	workJobs         = []platform.Job{
		{Name: "overdue", Title: "Tell people about overdue tasks", Every: time.Minute},
		{Name: "refusals", Title: "Escalate repeated business refusals", Every: time.Second},
	}
)

func (w *Work) SnapshotFormat() string { return "platform.ledger.v1" }

func (w *Work) Snapshot() (json.RawMessage, error) { return w.authority.Snapshot() }

func (w *Work) Restore(raw json.RawMessage) error { return w.authority.Restore(raw) }

func (w *Work) cachedEntities() []platform.RecordType {
	w.entitiesOnce.Do(func() { w.entityList = w.entities() })
	return w.entityList
}

func (w *Work) Manifest() platform.Manifest {
	return platform.Manifest{ID: ID, Title: platform.BuiltinManifestTitle(ID), Version: "1", Actions: w.authority.Catalog(), Entities: w.cachedEntities(),
		Consumes:    workConsumptions,
		Reads:       workReads,
		ReadSources: workReadSources,
		Everyone:    workReads,
		Jobs:        workJobs}
}

func (w *Work) Declarations() []*pb.AuthorityDeclaration { return w.authority.Declarations() }

func (w *Work) Authority() platform.Authority { return w.authority }

func (w *Work) Submit(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if record, err, ok := w.authority.Generated(c, s, now, nil, w.cachedEntities()...); ok {
		return record, err
	}
	return w.authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		schema := s.GetSchema().GetName()
		switch {
		case schema == SchemaTaskCreate:
			return w.createTask(c, s, now)
		case schema == schemaRefusalEscalation:
			return w.escalateRefusal(c, s, now)
		case schema == SchemaDelegate || schema == SchemaUndelegate:
			return w.delegate(c, s)
		case schema == SchemaViewSave || schema == SchemaViewRemove || schema == SchemaViewShare:
			return w.view(c, s, now)
		case schema == SchemaViewPreference:
			return w.viewPreference(c, s, now)
		case schema == SchemaNavPreference:
			return w.navPreference(c, s)
		case schema == SchemaInboxTake:
			return w.take(c, s, now)
		case schema == SchemaInboxTriage:
			return w.triageInbox(c, s, now)
		case strings.HasPrefix(schema, "work.channel."):
			return w.submitChannel(c, s, now)
		case strings.HasPrefix(schema, "work.message.") || strings.HasPrefix(schema, "work.scheduledmessage."):
			return w.submitMessage(c, s, now)
		case strings.HasPrefix(schema, "work.poll."):
			return w.submitPoll(c, s, now)
		case schema == SchemaPolicySave || schema == SchemaPolicyRemove:
			return w.policy(c, s)
		case schema == SchemaInboxPolicySave || schema == SchemaInboxPolicyRemove:
			return w.inboxPolicy(c, s)
		case schema == SchemaAppPolicySave || schema == SchemaAppPolicyRemove:
			return w.appPolicy(c, s)
		case schema == SchemaQuestionRequest:
			if w.host == nil {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
			}
			return w.questionRequest(c, s, now)
		case schema == runtimeprotocol.SchemaWorkApprovalMigrate:
			if w.host == nil {
				return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
			}
			return w.migrateApprovals(c, s, now)
		}
		if w.host == nil || schema != SchemaRequest {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
		}
		return w.request(c, s, now)
	})
}

func (w *Work) request(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	if !c.Automation && !c.Replaying {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	var p struct {
		Requester  string          `json:"requester"`
		Submission json.RawMessage `json:"submission"`
	}
	held := &pb.Submission{}
	if json.Unmarshal(s.GetPayload(), &p) != nil || protojson.Unmarshal(p.Submission, held) != nil {
		return nil, invalid
	}
	app, declared, known := w.host.Action(held.GetSchema().GetName())
	requester, ok := w.host.Member(p.Requester)
	if !known || declared.Approval == nil || !ok {
		return nil, invalid
	}
	asker := w.host.Caller(c, requester, app)
	roleScope := app
	if typ := held.GetTarget().GetType(); strings.Contains(typ, ".") && platform.OwnerOfType(typ) == app {
		roleScope = typ
	}
	var steps []ApprovalStep
	for _, level := range declared.Approval.Levels {
		if level.When != nil && !level.When(asker, held) {
			continue
		}
		approvers := slices.DeleteFunc(w.approvers(level, requester, roleScope, now), func(m string) bool { return m == requester.ID })
		if len(approvers) == 0 {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
		step := ApprovalStep{Title: level.Title, Approvers: approvers, All: level.All, Approved: []string{}, Delegates: w.delegates(c, approvers, now)}
		step.Count = CountFor(step, level.All, w.PolicyCount(c, app, declared.Schema), len(approvers))
		if level.Due > 0 {
			step.Due = now.Add(level.Due)
		}
		if level.WorkingDays > 0 {
			cal := w.host.Calendar("member:"+requester.ID, now.UTC().Format(time.DateOnly))
			step.Due = cal.After(now, level.WorkingDays)
		}
		steps = append(steps, step)
	}
	raw, _ := protojson.Marshal(held)
	release, refusal := w.host.ApprovalRelease(app, declared.Schema, held.GetTarget().GetType())
	if refusal != nil {
		return nil, refusal
	}
	request := ApprovalRequest{Record: platform.Record{ID: s.GetTarget().GetId()}, Action: declared.Schema, Title: declared.Title, App: app,
		Target: held.GetTarget().GetType() + "/" + held.GetTarget().GetId(), Requester: requester.ID, Submission: string(raw), Levels: steps, State: "pending", Release: release}
	if _, known := platform.Get[ApprovalRequest](c, request.ID); known {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	return func(r *pb.ChangeRecord) {
		if len(steps) == 0 {
			w.run(c, r, request, now)
			return
		}
		c.Put(r, request)
		w.offer(c, r, request, now)
		w.move(c, request, platform.ApprovalHeld, now)
	}, nil
}

func (w *Work) approvers(level platform.ApprovalLevel, requester platform.Member, app string, now time.Time) []string {
	var out []string
	add := func(ms ...string) {
		for _, m := range ms {
			if !slices.Contains(out, m) {
				out = append(out, m)
			}
		}
	}
	if level.Member != "" {
		add(level.Member)
	}
	if level.AppRole != "" {
		add(w.host.Holding(app, level.AppRole)...)
	}
	if level.Role != "" {
		day := now.UTC().Format(time.DateOnly)
		units := w.host.Units("member:"+requester.ID, "", day)
		for _, u := range units {
			add(w.host.Holders(level.Structure, u, level.Role, day)...)
		}
	}
	slices.Sort(out)
	return out
}

func (w *Work) offer(c platform.Caller, r *pb.ChangeRecord, a ApprovalRequest, now time.Time) {
	step := a.Levels[a.Level]
	task := WorkTask{Record: platform.Record{ID: fmt.Sprintf("%s#%d", a.ID, a.Level+1)}, Title: "Approve: " + a.Title + " " + a.Target,
		Body: fmt.Sprintf("%s asks, level %d of %d: %s.", a.Requester, a.Level+1, len(a.Levels), step.Title), Ref: ApprovalType + "/" + a.ID,
		App: a.App, Candidates: approvalCandidates(step), Due: step.Due, State: "open"}
	c.Put(r, task)
	var to []platform.Recipient
	for _, m := range task.Candidates {
		to = append(to, platform.Recipient{Member: m})
	}
	c.Notify(platform.Notification{Category: runtimeprotocol.NotificationAssignment, Title: task.Title, Body: task.Body, Ref: task.Ref, Key: "task:" + task.ID}, now, to...)
}

func (w *Work) close(c platform.Caller, r *pb.ChangeRecord, a ApprovalRequest, level int, state string) {
	if t, ok := platform.Get[WorkTask](c, fmt.Sprintf("%s#%d", a.ID, level+1)); ok && t.State == "open" {
		t.State = state
		c.Put(r, t)
		w.closed(c, t.ID)
	}
}

func (w *Work) decider(c platform.Caller, record any, _ json.RawMessage, _ time.Time) *platform.Error {
	a := record.(*ApprovalRequest)
	step := a.Levels[a.Level]
	who := approvalActingFor(step, c.ID)
	if c.IsAI() || c.ID == a.Requester || who == "" || slices.Contains(step.Approved, who) {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	return nil
}

func (w *Work) approve(c platform.Caller, record any, payload json.RawMessage, now time.Time) *platform.Error {
	if err := w.decider(c, record, payload, now); err != nil {
		return err
	}
	a := record.(*ApprovalRequest)
	step := &a.Levels[a.Level]
	who := approvalActingFor(*step, c.ID)
	step.Approved = append(step.Approved, who)
	if who != c.ID {
		if step.DecidedBy == nil {
			step.DecidedBy = map[string]string{}
		}
		step.DecidedBy[who] = c.ID
	}
	if len(step.Approved) < approvalRequired(*step) {
		return nil
	}
	if a.Level+1 < len(a.Levels) {
		a.Level++
		return nil
	}
	a.State = "approved"
	return nil
}

func (w *Work) opened(c platform.Caller, r *pb.ChangeRecord, record any, now time.Time) {
	a := *record.(*ApprovalRequest)
	previous := a.Level
	if a.State == "approved" {
		w.close(c, r, a, a.Level, "done")
		w.run(c, r, a, now)
		return
	}
	if len(a.Levels[a.Level].Approved) == 0 {
		w.close(c, r, a, previous-1, "done")
		w.offer(c, r, a, now)
	}
}

func (w *Work) run(c platform.Caller, r *pb.ChangeRecord, a ApprovalRequest, now time.Time) {
	held := &pb.Submission{}
	protojson.Unmarshal([]byte(a.Submission), held)
	held.ExpectedRevision = nil
	execution, err := w.host.ApprovalExecution(c, a)
	if err == nil {
		requester, _ := execution.Member(a.Requester)
		_, err = execution.Attempt(execution.Caller(c, requester, a.App), held, now)
	}
	if err == nil {
		a.State = "approved"
	} else {
		a.State, a.Outcome = "refused", err.Error()
		if err.Message != "" {
			a.Outcome += ": " + err.Message
		}
		w.move(c, a, platform.ApprovalReturned, now)
	}
	c.Put(r, a)
	c.Notify(platform.Notification{Category: runtimeprotocol.NotificationSystem, Title: fmt.Sprintf("%s %s: %s", a.Title, a.Target, a.State), Body: a.Outcome, Ref: ApprovalType + "/" + a.ID,
		Key: "request:" + a.ID}, now, platform.Recipient{Member: a.Requester})
}

func (w *Work) ended(c platform.Caller, r *pb.ChangeRecord, record any, now time.Time) {
	a := *record.(*ApprovalRequest)
	w.close(c, r, a, a.Level, "canceled")
	if a.State != "rejected" {
		w.move(c, a, platform.ApprovalReturned, now)
		return
	}
	w.move(c, a, platform.ApprovalRejected, now)
	to := []platform.Recipient{{Member: a.Requester}}
	for _, l := range a.Levels[:a.Level+1] {
		for _, m := range l.Approved {
			to = append(to, platform.Recipient{Member: m})
		}
	}
	c.Notify(platform.Notification{Category: runtimeprotocol.NotificationSystem, Title: fmt.Sprintf("%s %s: rejected by %s", a.Title, a.Target, a.RejectedBy), Body: a.Outcome, Ref: ApprovalType + "/" + a.ID,
		Key: "request:" + a.ID}, now, to...)
}

func (w *Work) reject(c platform.Caller, record any, payload json.RawMessage, now time.Time) *platform.Error {
	if err := w.decider(c, record, payload, now); err != nil {
		return err
	}
	var p struct{ Note string }
	json.Unmarshal(payload, &p)
	a := record.(*ApprovalRequest)
	a.RejectedBy, a.Outcome = c.ID, strings.TrimSpace(p.Note)
	return nil
}

func (w *Work) move(c platform.Caller, a ApprovalRequest, suffix string, now time.Time) {
	held := &pb.Submission{}
	protojson.Unmarshal([]byte(a.Submission), held)
	schema := a.Action + suffix
	execution, err := w.host.ApprovalExecution(c, a)
	if err != nil {
		c.FailDecision(err)
		return
	}
	if _, _, known := execution.Action(schema); !known {
		return
	}
	automation := execution.Automation(c, a.App)
	execution.Submit(automation, &pb.Submission{TenantId: held.GetTenantId(), PrincipalId: automation.ID, Authority: a.App, IdempotencyKey: "approval:" + a.ID + suffix,
		Target: held.GetTarget(), Schema: &pb.SchemaRef{Name: schema, Version: 1}, Payload: []byte("{}")}, now)
}

func (w *Work) requester(c platform.Caller, record any, _ json.RawMessage, _ time.Time) *platform.Error {
	if record.(*ApprovalRequest).Requester != c.ID {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	return nil
}

func (w *Work) claim(c platform.Caller, record any, _ json.RawMessage, _ time.Time) *platform.Error {
	t := record.(*WorkTask)
	if t.Dispatch != nil || !slices.Contains(t.Candidates, c.ID) || t.Assignee != "" && t.Assignee != c.ID {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	t.Assignee = c.ID
	return nil
}

func (w *Work) completer(c platform.Caller, record any, payload json.RawMessage, _ time.Time) *platform.Error {
	t := record.(*WorkTask)
	if t.Dispatch != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Finish dispatched work through its source record")
	}
	var p struct{ Answer string }
	json.Unmarshal(payload, &p)
	if len(t.Answers) > 0 && !slices.Contains(t.Answers, p.Answer) || len(t.Answers) == 0 && p.Answer != "" {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	t.Answer = p.Answer
	if strings.HasPrefix(t.Ref, ApprovalType+"/") || strings.HasPrefix(t.Ref, QuestionType+"/") || strings.HasPrefix(t.Ref, "read:proposal:") {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	if !slices.Contains(t.Candidates, c.ID) || t.Assignee != "" && t.Assignee != c.ID {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	t.Assignee = c.ID
	return nil
}

func (w *Work) reopenTask(c platform.Caller, record any, _ json.RawMessage, _ time.Time) *platform.Error {
	t := record.(*WorkTask)
	if t.Dispatch != nil || strings.HasPrefix(t.Ref, ApprovalType+"/") || strings.HasPrefix(t.Ref, QuestionType+"/") || t.Ref == "read:access-requests" || strings.HasPrefix(t.Ref, "read:proposal:") {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "Approval work items close with their approval request")
	}
	if t.Assignee != c.ID && t.Created.By != c.ID && !slices.Contains(t.Candidates, c.ID) {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	return nil
}

func (w *Work) view(c platform.Caller, s *pb.Submission, at time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	id := s.GetTarget().GetId()
	v, exists := platform.Get[SavedView](c, id)
	if exists && v.Owner != c.ID {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	if s.GetSchema().GetName() == SchemaViewShare {
		return shareView(c, s, v, exists, at)
	}
	if s.GetSchema().GetName() == SchemaViewRemove {
		if !exists || v.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		v.Archived = true
		return func(r *pb.ChangeRecord) { c.Put(r, v) }, nil
	}
	var p struct{ Title, Entity, State string }
	if json.Unmarshal(s.GetPayload(), &p) != nil || exists && p.Entity != v.Entity {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if err := runtimeprotocol.CheckWorkViewState(p.State); err != nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, err.Error())
	}
	v.ID, v.Title, v.Entity, v.State, v.Owner, v.Archived = id, p.Title, p.Entity, p.State, c.ID, false
	if err := c.Check(v); err != nil {
		return nil, err
	}
	return func(r *pb.ChangeRecord) { c.Put(r, v) }, nil
}

func (w *Work) Read(c platform.Caller, name string) (any, *platform.Error) {
	now := time.Now()
	switch name {
	case "inbox":
		return w.legacyPersonalWork(c, now)
	case "work-direct":
		return w.dispatchedPersonalWork(c, now)
	case "work-available":
		return w.available(c, now)
	case "work-routing":
		return w.routing(c, now)
	}
	if name == "views" {
		out, _, err := platform.Find[SavedView](c, platform.Query{Sort: []string{"title"}})
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	if name == "messages" {
		out, _, err := platform.Find[WorkChannel](c, platform.Query{Sort: []string{"name"}})
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	mine, _ := json.Marshal([]any{[]any{"requester", "=", c.ID}})
	out, _, _ := platform.Find[ApprovalRequest](c, platform.Query{Domain: mine, Sort: []string{"-id"}})
	return out, nil
}

func (w *Work) Run(c platform.Caller, name string, now time.Time) *platform.Error {
	if name == "refusals" {
		return w.runRefusalEscalations(c, now)
	}
	w.expireQuestions(c, now)
	w.deliverScheduledMessages(c, now)
	tasks, err := workRows(c, []any{"queue", "=", ""})
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if t.Dispatch != nil || t.Due.IsZero() || !t.Due.Before(now) {
			continue
		}
		to := []platform.Recipient{}
		for _, m := range t.Candidates {
			to = append(to, platform.Recipient{Member: m})
		}
		c.Notify(platform.Notification{Category: runtimeprotocol.NotificationSystem, Title: "Overdue: " + t.Title, Body: t.Body, Ref: t.Ref, Key: "overdue:" + t.ID}, now, to...)
	}
	return nil
}

func (w *Work) Assign(c platform.Caller, r *pb.ChangeRecord, a platform.Assignment) *platform.Error {
	if a.Close {
		if a.Key == "" {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Closing an assignment needs its original owner key")
		}
		if a.Dispatch {
			return w.finishDispatch(c, r, c.App+":"+a.Key, a.Ref)
		}
		w.Close(c, r, c.App+":"+a.Key)
		return nil
	}
	if a.Dispatch {
		return w.dispatch(c, r, a)
	}
	candidates := w.host.Recipients(c, r.GetRecordedTime().AsTime(), a.To)
	work := w.host.Automation(c, ID)
	id := fmt.Sprintf("%s:%s", c.App, a.Key)
	if a.Key == "" {
		id = fmt.Sprintf("%s:%s", c.App, r.GetChangeId())
	}
	if existing, ok := platform.Get[WorkTask](work, id); ok && existing.State == "open" {
		return nil
	}
	task := WorkTask{Record: platform.Record{ID: id}, Title: a.Title, Body: a.Body, Ref: a.Ref, App: c.App, Key: a.Key, Candidates: candidates, Due: a.Due, State: "open", Answers: a.Answers}
	if err := work.Put(r, task); err != nil {
		return err
	}
	to := []platform.Recipient{}
	for _, m := range candidates {
		to = append(to, platform.Recipient{Member: m})
	}
	work.Notify(platform.Notification{Category: runtimeprotocol.NotificationAssignment, Title: task.Title, Body: task.Body, Ref: task.Ref, Key: "task:" + task.ID}, r.GetRecordedTime().AsTime(), to...)
	return nil
}

func (w *Work) Close(c platform.Caller, r *pb.ChangeRecord, id string) {
	work := w.host.Automation(c, ID)
	if task, ok := platform.Get[WorkTask](work, id); ok && task.State == "open" {
		task.State = "canceled"
		work.Put(r, task)
		w.closed(c, id)
	}
}

func (w *Work) closed(c platform.Caller, id string) {
	w.host.Seen(c, "task:"+id, "overdue:"+id)
	if task, exists := platform.Get[WorkTask](c, id); exists && task.Created.By != "" && !strings.HasPrefix(task.Created.By, "app:") {
		c.Notify(platform.Notification{Category: runtimeprotocol.NotificationSystem, Title: task.Title, Body: task.State, Ref: TaskType + "/" + task.ID, Key: "task-closed:" + task.ID}, task.Changed.At, platform.Recipient{Member: task.Created.By})
	}
}

func approvalCandidates(s ApprovalStep) []string {
	out := slices.Clone(s.Approvers)
	for d := range s.Delegates {
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	return out
}

func approvalActingFor(s ApprovalStep, member string) string {
	if slices.Contains(s.Approvers, member) {
		return member
	}
	return s.Delegates[member]
}

func (w *Work) delegates(c platform.Caller, approvers []string, now time.Time) map[string]string {
	day := now.UTC().Format(time.DateOnly)
	all, _, _ := platform.Find[Delegation](w.host.Automation(c, ID), platform.Query{Limit: 1000})
	out := map[string]string{}
	for _, d := range all {
		if !d.Archived && slices.Contains(approvers, d.From) && d.Start <= day && day <= d.End && !slices.Contains(approvers, d.To) {
			out[d.To] = d.From
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (w *Work) delegate(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	id := s.GetTarget().GetId()
	existing, known := platform.Get[Delegation](c, id)
	if s.GetSchema().GetName() == SchemaUndelegate {
		if !known || existing.Archived || existing.From != c.ID && !c.Replaying {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		existing.Archived = true
		return func(r *pb.ChangeRecord) { c.Put(r, existing) }, nil
	}
	var p struct{ To, Start, End string }
	if json.Unmarshal(s.GetPayload(), &p) != nil || p.To == "" || p.To == c.ID || p.End < p.Start {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if known {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	if _, ok := w.host.Member(p.To); !ok && !c.Replaying {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	d := Delegation{Record: platform.Record{ID: id}, From: c.ID, To: p.To, Start: p.Start, End: p.End}
	if err := c.Check(d); err != nil {
		return nil, err
	}
	return func(r *pb.ChangeRecord) { c.Put(r, d) }, nil
}

func (w *Work) Fork(authority platform.Authority) (platform.Service, error) {
	return &Work{host: w.host, authority: authority, authorities: w.authorities}, nil
}

func (a *Work) NewSimulationApp(tenant string) platform.Service { return New(tenant, a.authorities) }
