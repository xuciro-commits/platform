package work

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

const SchemaInboxTake = "work.inbox.take"

const (
	directQueue = "direct"
	brokenQueue = "unrouted"
)

type DispatchedTask struct {
	platform.Record
	Title    string                 `json:"title" source:"generated" from:"Ref"`
	Body     string                 `json:"body,omitempty" source:"generated" from:"Ref"`
	Withheld bool                   `json:"withheld,omitempty"`
	Ref      string                 `json:"ref,omitempty" source:"record"`
	App      string                 `json:"app"`
	Key      string                 `json:"key"`
	Assignee string                 `json:"assignee,omitempty"`
	Due      time.Time              `json:"due,omitzero"`
	State    string                 `json:"state"`
	Dispatch *protocol.WorkDispatch `json:"dispatch,omitempty"`
	Queue    string                 `json:"queue,omitempty"`
}

func dispatchedView(t WorkTask) DispatchedTask {
	return DispatchedTask{
		Record: t.Record, Title: t.Title, Body: t.Body, Withheld: t.Withheld,
		Ref: t.Ref, App: t.App, Key: t.Key, Assignee: t.Assignee,
		Due: t.Due, State: t.State, Dispatch: t.Dispatch, Queue: t.Queue,
	}
}

func (t DispatchedTask) workTask() WorkTask {
	return WorkTask{
		Record: t.Record, Title: t.Title, Body: t.Body, Withheld: t.Withheld,
		Ref: t.Ref, App: t.App, Key: t.Key, Assignee: t.Assignee,
		Due: t.Due, State: t.State, Dispatch: t.Dispatch, Queue: t.Queue,
	}
}

func MergeTasks(inbox, routed any) []WorkTask {
	out, _ := inbox.([]WorkTask)
	if more, ok := routed.([]DispatchedTask); ok && len(more) > 0 {
		out = slices.Clone(out)
		for _, item := range more {
			out = append(out, item.workTask())
		}
	}
	return out
}

type RoutingRow struct {
	Task    DispatchedTask `json:"task"`
	Outcome string         `json:"outcome"`
	Reason  string         `json:"reason,omitempty"`
}

func takeAction() platform.Action {
	return platform.Action{Schema: SchemaInboxTake, Target: InboxStateType, New: true, Capability: "tasks",
		Title: "Take available work", Description: "Take authorized work from your team queue. Does not execute a business action.", Roles: []string{platform.AnyMember},
		Payload: []platform.Field{{Name: "task", Type: "string"}, {Name: "observed", Type: "string"}}}
}

func appQueue(app, role string) string { return "role:" + app + "/" + role }
func unitQueue(unit string) string     { return "unit:" + unit }

func destination(to platform.Recipient, app string) (protocol.WorkDispatch, string) {
	d := protocol.WorkDispatch{Member: strings.TrimSpace(to.Member), Role: cmp.Or(to.Role, to.AppRole), Structure: to.Structure, Unit: to.Unit}
	switch {
	case d.Member != "" && d.Role == "" && d.Structure == "" && d.Unit == "":
		return d, directQueue
	case d.Member != "" || d.Role == platform.AnyMember || strings.TrimSpace(d.Role) == "" || strings.TrimSpace(d.Role) != d.Role:
		return d, brokenQueue
	case to.Role != "" && to.AppRole == "" && d.Structure != "" && d.Unit != "":
		return d, unitQueue(d.Unit)
	case to.AppRole != "" && to.Role == "" && d.Structure == "" && d.Unit == "":
		return d, appQueue(app, d.Role)
	default:
		return d, brokenQueue
	}
}

func (w *Work) dispatch(c platform.Caller, r *pb.ChangeRecord, a platform.Assignment) *platform.Error {
	key := strings.TrimSpace(a.Key)
	if key == "" || key != a.Key || len(a.To) != 1 {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Dispatched work needs one destination and a stable key")
	}
	id := c.App + ":" + key
	owner := w.host.Automation(c, ID)
	if existing, ok := platform.Get[WorkTask](owner, id); ok {
		if existing.Ref != a.Ref || existing.Dispatch == nil {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This work key already belongs to another duty")
		}
		// A repeated event must not fan out, overwrite a claim, or reopen completed work.
		return nil
	}
	app, _, _ := strings.Cut(a.Ref, ".")
	d, queue := destination(a.To[0], app)
	d.Cause, d.Actions = r.GetSubmission().GetSchema().GetName(), a.Actions
	t := WorkTask{Record: platform.Record{ID: id}, App: app, Key: key, Ref: a.Ref, Title: a.Title, Body: a.Body,
		Dispatch: &d, Queue: queue, State: "open", Due: a.Due}
	if queue == directQueue {
		t.Assignee = d.Member
	}
	// The row is the durable delivery. No cohort recipient list and no per-person
	// NoticeBoard snapshot. Work and its source enter the same accepted result.
	return owner.Put(r, t)
}

func (w *Work) finishDispatch(c platform.Caller, r *pb.ChangeRecord, id, ref string) *platform.Error {
	owner := w.host.Automation(c, ID)
	t, known := platform.Get[WorkTask](owner, id)
	if !known || t.State != "open" {
		return nil
	}
	if t.Dispatch == nil || t.Ref != ref {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This work key already belongs to another duty")
	}
	t.State = "done"
	return owner.Put(r, t)
}

func dutyOrder(a, b WorkTask) int {
	if a.Due.IsZero() != b.Due.IsZero() {
		if a.Due.IsZero() {
			return 1
		}
		return -1
	}
	if n := a.Due.Compare(b.Due); n != 0 {
		return n
	}
	if n := a.Created.At.Compare(b.Created.At); n != 0 {
		return n
	}
	return cmp.Compare(a.ID, b.ID)
}

func human(m platform.Member) bool { return m.ID != "" && m.Active() && !m.IsAI() }

func exactRole(m platform.Member, app, role, day string) bool {
	return role != "" && (m.Roles[app] == role || slices.ContainsFunc(m.Grants, func(g platform.Grant) bool {
		return g.App == app && g.Role == role && g.Unit == "" && g.Structure == "" && g.Active(day)
	}))
}

func (w *Work) person(c platform.Caller, id string) (platform.Member, bool) {
	m, ok := w.host.Member(id)
	return m, ok && m.Tenant == c.Tenant && human(m)
}

func dispatchReadable(c platform.Caller, t WorkTask, now time.Time) bool {
	typ, id, ok := strings.Cut(t.Ref, "/")
	return ok && typ != "" && id != "" && c.Authorize(platform.AuthzRequest{Principal: c.ID, Tenant: c.Tenant, Kind: "read", Type: typ, Record: id}, now).Allow
}

func dispatchActionable(c platform.Caller, t WorkTask, now time.Time) bool {
	if !dispatchReadable(c, t, now) {
		return false
	}
	if len(t.Dispatch.Actions) == 0 {
		return false
	}
	typ, id, _ := strings.Cut(t.Ref, "/")
	return slices.ContainsFunc(t.Dispatch.Actions, func(action string) bool {
		return c.Authorize(platform.AuthzRequest{Principal: c.ID, Tenant: c.Tenant, Kind: "action", Type: typ, Record: id, Action: action}, now).Allow
	})
}

type teamAccess struct {
	member platform.Member
	day    string
	units  []string
	roles  map[[3]string]bool
}

func (w *Work) hasRoute(a *teamAccess, t WorkTask) bool {
	d := t.Dispatch
	if d == nil || t.Queue == directQueue || t.Queue == brokenQueue {
		return false
	}
	if d.Unit == "" {
		return exactRole(a.member, t.App, d.Role, a.day)
	}
	if !slices.Contains(a.units, d.Unit) {
		return false
	}
	key := [3]string{d.Structure, d.Unit, d.Role}
	if held, ok := a.roles[key]; ok {
		return held
	}
	held := slices.Contains(w.host.Holders(d.Structure, d.Unit, d.Role, a.day), a.member.ID)
	a.roles[key] = held
	return held
}

func (w *Work) teams(m platform.Member, now time.Time) teamAccess {
	day := now.UTC().Format(time.DateOnly)
	return teamAccess{member: m, day: day, units: w.host.Units("member:"+m.ID, "", day), roles: map[[3]string]bool{}}
}

func teamKeys(a teamAccess) []string {
	keys := []string{}
	for app, role := range a.member.Roles {
		if role != "" {
			keys = append(keys, appQueue(app, role))
		}
	}
	for _, g := range a.member.Grants {
		if g.Unit == "" && g.Structure == "" && g.Active(a.day) {
			keys = append(keys, appQueue(g.App, g.Role))
		}
	}
	for _, unit := range a.units {
		keys = append(keys, unitQueue(unit))
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

// Index by assignee, candidacy or queue, not by pulling the tenant's open work
// into each member's home page. Legacy approvals keep their own task behavior.
func workRows(c platform.Caller, clauses ...[]any) ([]WorkTask, *platform.Error) {
	domain := [][]any{{"state", "=", "open"}}
	domain = append(domain, clauses...)
	tasks, _, err := platform.Find[WorkTask](c, platform.Query{Domain: platform.Raw(domain)})
	return tasks, err
}

func (w *Work) legacyPersonalWork(c platform.Caller, now time.Time) ([]WorkTask, *platform.Error) {
	out, err := workRows(c, []any{"assignee", "=", c.ID})
	if err != nil {
		return nil, err
	}
	offered, refusal := workRows(c, []any{"candidates", "=", c.ID}, []any{"assignee", "=", ""})
	if refusal != nil {
		return nil, refusal
	}
	out = append(out, offered...)
	out = slices.DeleteFunc(out, func(t WorkTask) bool { return t.Dispatch != nil })
	slices.SortFunc(out, dutyOrder)
	return out, nil
}

func (w *Work) dispatchedPersonalWork(c platform.Caller, now time.Time) ([]DispatchedTask, *platform.Error) {
	rows, err := workRows(c, []any{"assignee", "=", c.ID})
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(t WorkTask) bool {
		return t.Dispatch == nil || !dispatchActionable(c, t, now)
	})
	slices.SortFunc(rows, dutyOrder)
	out := make([]DispatchedTask, len(rows))
	for i, t := range rows {
		out[i] = dispatchedView(t)
	}
	return out, nil
}

func (w *Work) available(c platform.Caller, now time.Time) ([]DispatchedTask, *platform.Error) {
	if c.Automation || c.AIContext || c.IsAI() {
		return []DispatchedTask{}, nil
	}
	m, ok := w.person(c, c.ID)
	if !ok {
		return []DispatchedTask{}, nil
	}
	a := w.teams(m, now)
	keys := teamKeys(a)
	if len(keys) == 0 {
		return []DispatchedTask{}, nil
	}
	pool, err := workRows(c, []any{"queue", "in", keys}, []any{"assignee", "=", ""})
	if err != nil {
		return nil, err
	}
	pool = slices.DeleteFunc(pool, func(t WorkTask) bool { return !w.hasRoute(&a, t) || !dispatchActionable(c, t, now) })
	slices.SortFunc(pool, dutyOrder)
	out := make([]DispatchedTask, len(pool))
	for i, t := range pool {
		out[i] = dispatchedView(t)
	}
	return out, nil
}

func (w *Work) readyPool(c platform.Caller, now time.Time) ([]WorkTask, *platform.Error) {
	m, ok := w.person(c, c.ID)
	if !ok {
		return nil, nil
	}
	a := w.teams(m, now)
	keys := teamKeys(a)
	if len(keys) == 0 {
		return nil, nil
	}
	pool, err := workRows(c, []any{"queue", "in", keys}, []any{"assignee", "=", ""})
	if err != nil {
		return nil, err
	}
	pool = slices.DeleteFunc(pool, func(t WorkTask) bool { return !w.hasRoute(&a, t) || !dispatchActionable(c, t, now) })
	slices.SortFunc(pool, dutyOrder)
	return pool, nil
}

func (w *Work) take(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	deny := platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "This work is not available to you")
	conflict := platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "This work is no longer available. Refresh the queue.")
	if s.GetTarget().GetId() != c.ID || c.Automation || c.AIContext || c.IsAI() {
		return nil, deny
	}
	var input struct{ Task, Observed string }
	if json.Unmarshal(s.GetPayload(), &input) != nil || (input.Task == "") != (input.Observed == "") {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose the work and its observed version, or take the next item")
	}
	var task WorkTask
	if input.Task == "" {
		ready, err := w.readyPool(c, now)
		if err != nil {
			return nil, err
		}
		if len(ready) == 0 {
			return nil, conflict
		}
		task = ready[0]
	} else {
		m, signed := w.person(c, c.ID)
		t, found := platform.Get[WorkTask](c, input.Task)
		a := w.teams(m, now)
		if !signed || !found || !w.hasRoute(&a, t) || !dispatchActionable(c, t, now) {
			return nil, deny
		}
		if t.Assignee != "" || t.State != "open" || t.Archived || t.Changed.Change != input.Observed {
			return nil, conflict
		}
		task = t
	}
	task.Assignee = c.ID
	return func(r *pb.ChangeRecord) {
		if err := c.Put(r, task); err != nil {
			c.FailDecision(err)
		}
	}, nil
}

func (w *Work) routing(c platform.Caller, now time.Time) ([]RoutingRow, *platform.Error) {
	if c.IsAI() || c.AIContext || !c.Holds("platform", "admin") && !c.Holds(ID, "admin") {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	tasks, err := workRows(c, []any{"queue", "!=", ""})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(tasks, dutyOrder)
	out := []RoutingRow{}
	type route struct{ app, queue, role, structure string }
	rosters := map[route][]platform.Member{}
	teams := map[string]*teamAccess{}
	day := now.UTC().Format(time.DateOnly)
	for _, t := range tasks {
		if t.Dispatch == nil || !dispatchReadable(c, t, now) {
			continue
		}
		row := RoutingRow{Task: dispatchedView(t), Outcome: "blocked"}
		d := t.Dispatch
		switch {
		case t.Queue == brokenQueue:
			row.Reason = "Missing or invalid destination"
		case t.Assignee != "":
			if m, ok := w.person(c, t.Assignee); !ok {
				row.Reason = "The assignee is not active"
			} else if !dispatchActionable(w.host.Caller(c, m, ID), t, now) {
				row.Reason = "The assignee cannot perform the declared work"
			} else if t.Queue == directQueue {
				row.Outcome = "direct"
			} else {
				row.Outcome = "claimed"
			}
		default:
			key := route{t.App, t.Queue, d.Role, d.Structure}
			people, cached := rosters[key]
			if !cached {
				var ids []string
				if d.Unit == "" {
					ids = w.host.Holding(t.App, d.Role)
				} else {
					ids = w.host.Holders(d.Structure, d.Unit, d.Role, day)
				}
				for _, id := range ids {
					m, ok := w.person(c, id)
					if !ok {
						continue
					}
					a := teams[id]
					if a == nil {
						v := w.teams(m, now)
						a = &v
						teams[id] = a
					}
					if w.hasRoute(a, t) {
						people = append(people, m)
					}
				}
				rosters[key] = people
			}
			row.Reason = "No active member can perform the declared work"
			for _, m := range people {
				if dispatchActionable(w.host.Caller(c, m, ID), t, now) {
					row.Outcome, row.Reason = "pool", ""
					break
				}
			}
		}
		out = append(out, row)
	}
	return out, nil
}
