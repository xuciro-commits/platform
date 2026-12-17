package work

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/records"
	"platformserver/platform"
)

const (
	PolicyType              = "work.approval.policy"
	SchemaPolicySave        = PolicyType + ".save"
	SchemaPolicyRemove      = PolicyType + ".remove"
	InboxPolicyType         = "work.inbox.policy"
	SchemaInboxPolicySave   = InboxPolicyType + ".save"
	SchemaInboxPolicyRemove = InboxPolicyType + ".remove"
)

type ApprovalPolicy struct {
	platform.Record
	Title     string `json:"title,omitempty" field:"search" title:"Why" help:"What the rule is for, for the people who read audits"`
	App       string `json:"app" field:"required,readonly" title:"App"`
	Schema    string `json:"schema" field:"required" title:"Action" help:"The action's schema, e.g. build.object.publish"`
	Approvals int    `json:"approvals" field:"required" title:"Approvals needed" help:"Distinct members who must approve, at least 1"`
}

type InboxPolicy struct {
	platform.Record
	App        string   `json:"app" field:"required,readonly" title:"App"`
	Object     string   `json:"object" field:"required,search" title:"Object"`
	Enabled    bool     `json:"enabled" title:"Enabled"`
	Member     string   `json:"member,omitempty" title:"Assignee"`
	Roles      []string `json:"roles,omitempty" title:"Roles"`
	Due        string   `json:"due,omitempty" title:"Due"`
	OpenStates []string `json:"openStates,omitempty" title:"States"`
}

func policyEntity() platform.RecordType {
	return platform.RecordType{Type: PolicyType, Title: "Approval policy", Plural: "Approval policies", Model: ApprovalPolicy{}, Display: "schema",
		Description: "How many distinct approvals an action needs in this tenant, on top of the action's own levels."}
}

func inboxPolicyEntity() platform.RecordType {
	return platform.RecordType{Type: InboxPolicyType, Title: "Inbox routing policy", Plural: "Inbox routing policies", Model: InboxPolicy{}, Display: "object",
		Description: "Configure whose to-do queue receives open records of an object in this workspace."}
}

func (w *Work) policyActions() []platform.Action {
	everyone := []string{platform.AnyMember}
	return []platform.Action{
		{Schema: SchemaPolicySave, Target: PolicyType, New: true, Capability: "approvals", Title: "Require approvals",
			Description: "Require several distinct approvals for one action.",
			Payload: []platform.Field{{Name: "app", Type: "string", Required: true, Description: "The app whose action it is"},
				{Name: "schema", Type: "string", Required: true, Description: "The action's schema"},
				{Name: "approvals", Type: "number", Required: true, Description: "Distinct members who must approve"},
				{Name: "title", Type: "string", Description: "Why the rule is there"}},
			Roles: everyone},
		{Schema: SchemaPolicyRemove, Target: PolicyType, Capability: "approvals", Title: "Drop approvals rule",
			Description: "Remove a required-approvals rule; the action's own levels stay.",
			Payload:     []platform.Field{}, Roles: everyone},
		{Schema: SchemaInboxPolicySave, Target: InboxPolicyType, New: true, Capability: "views", Title: "Save inbox routing",
			Description: "Configure who receives open records of an object in their to-do queue.",
			Payload: []platform.Field{
				{Name: "app", Type: "string", Required: true, Description: "App ID"},
				{Name: "object", Type: "string", Required: true, Description: "Target object"},
				{Name: "enabled", Type: "boolean", Description: "Enabled"},
				{Name: "member", Type: "string", Description: "Assignee"},
				{Name: "roles", Type: "string[]", Description: "Roles"},
				{Name: "due", Type: "string", Description: "Due"},
				{Name: "openStates", Type: "string[]", Description: "States"},
			},
			Roles: everyone},
		{Schema: SchemaInboxPolicyRemove, Target: InboxPolicyType, Capability: "views", Title: "Reset inbox routing",
			Description: "Remove custom inbox routing for an object and return to its default rule.",
			Payload:     []platform.Field{}, Roles: everyone},
	}
}

func isFrontlineOrReadOnlyRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "", "user", "viewer", "reader", "guest", "member", "clerk", "employee", "staff", "operator":
		return true
	}
	return false
}

func (w *Work) canManageAppRules(c platform.Caller, app, objectType string) bool {
	if c.Replaying || c.Automation || c.Holds("platform", Admin) || c.Holds(ID, Admin) || c.Holds("build", "builder") {
		return true
	}
	m := c.Member
	if w.host != nil {
		if latest, ok := w.host.Member(c.ID); ok {
			m = latest
		}
	}
	if m.Holds("platform", Admin) || m.Holds(ID, Admin) || m.Holds("build", "builder") {
		return true
	}
	scopes := []string{}
	if app != "" {
		scopes = append(scopes, app)
	}
	if objectType != "" {
		if prefix, _, ok := strings.Cut(objectType, "."); ok && prefix != "" && !slices.Contains(scopes, prefix) {
			scopes = append(scopes, prefix)
		}
		if !slices.Contains(scopes, objectType) {
			scopes = append(scopes, objectType)
		}
	}
	for _, sc := range scopes {
		for _, r := range m.RolesIn(sc) {
			if !isFrontlineOrReadOnlyRole(r) {
				return true
			}
		}
	}
	return false
}

func (w *Work) PolicyCount(c platform.Caller, app, schema string) int {
	policies, _, err := platform.Find[ApprovalPolicy](c, platform.Query{})
	if err != nil {
		return 0
	}
	count := 0
	for _, p := range policies {
		if p.Archived || p.App != app || p.Schema != schema {
			continue
		}
		if p.Approvals > count {
			count = p.Approvals
		}
	}
	return count
}

func CountFor(step ApprovalStep, all bool, policy int, approvers int) int {
	if all {
		return len(step.Approvers)
	}
	if policy < 1 {
		policy = 1
	}
	if policy > approvers {
		policy = approvers
	}
	return policy
}

func (w *Work) inputPolicy(_ platform.Caller, payload json.RawMessage, _ time.Time) *platform.Error {
	var p struct {
		App, Schema, Title string
		Approvals          int `json:"approvals"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || p.App == "" || p.Schema == "" || p.Approvals < 1 {
		return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	return nil
}

func (w *Work) policy(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	id := s.GetTarget().GetId()
	existing, known := platform.Get[ApprovalPolicy](c, id)
	if s.GetSchema().GetName() == SchemaPolicyRemove {
		if !known || existing.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		if !w.canManageAppRules(c, existing.App, existing.Schema) {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
		existing.Archived = true
		return func(r *pb.ChangeRecord) { c.Put(r, existing) }, nil
	}
	if err := w.inputPolicy(c, s.GetPayload(), time.Now()); err != nil {
		return nil, err
	}
	var p struct {
		App, Schema, Title string
		Approvals          int `json:"approvals"`
	}
	if json.Unmarshal(s.GetPayload(), &p) != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if !w.canManageAppRules(c, p.App, p.Schema) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	policy := ApprovalPolicy{App: p.App, Schema: p.Schema, Approvals: p.Approvals, Title: p.Title}
	policy.ID, policy.Archived = id, false
	if known {
		policy.Revision, policy.Created, policy.Changed = existing.Revision, existing.Created, existing.Changed
	}
	if err := c.Check(policy); err != nil {
		return nil, err
	}
	return func(r *pb.ChangeRecord) { c.Put(r, policy) }, nil
}

func (w *Work) inboxPolicy(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	id := s.GetTarget().GetId()
	existing, known := platform.Get[InboxPolicy](c, id)
	if s.GetSchema().GetName() == SchemaInboxPolicyRemove {
		if !known || existing.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		if !w.canManageAppRules(c, existing.App, existing.Object) {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
		existing.Archived = true
		return func(r *pb.ChangeRecord) { c.Put(r, existing) }, nil
	}
	var p struct {
		App        string   `json:"app"`
		Object     string   `json:"object"`
		Enabled    bool     `json:"enabled"`
		Member     string   `json:"member"`
		Roles      []string `json:"roles"`
		Due        string   `json:"due"`
		OpenStates []string `json:"openStates"`
	}
	if json.Unmarshal(s.GetPayload(), &p) != nil || strings.TrimSpace(p.App) == "" || strings.TrimSpace(p.Object) == "" {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if !w.canManageAppRules(c, p.App, p.Object) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	roles := []string{}
	for _, r := range p.Roles {
		r = strings.TrimSpace(r)
		if r != "" && !slices.Contains(roles, r) {
			roles = append(roles, r)
		}
	}
	openStates := []string{}
	for _, st := range p.OpenStates {
		st = strings.TrimSpace(st)
		if st != "" && !slices.Contains(openStates, st) {
			openStates = append(openStates, st)
		}
	}
	member := strings.TrimSpace(p.Member)
	due := strings.TrimSpace(p.Due)
	if p.Enabled && member == "" && len(roles) == 0 {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	pol := InboxPolicy{
		App:        strings.TrimSpace(p.App),
		Object:     strings.TrimSpace(p.Object),
		Enabled:    p.Enabled,
		Member:     member,
		Roles:      roles,
		Due:        due,
		OpenStates: openStates,
	}
	pol.ID, pol.Archived = id, false
	if known {
		pol.Revision, pol.Created, pol.Changed = existing.Revision, existing.Created, existing.Changed
	}
	if err := c.Check(pol); err != nil {
		return nil, err
	}
	return func(r *pb.ChangeRecord) { c.Put(r, pol) }, nil
}

func ActiveInboxPolicies(store *records.Store) map[string]InboxPolicy {
	if store == nil {
		return nil
	}
	et := store.Type(InboxPolicyType)
	if et == nil {
		return nil
	}
	out := map[string]InboxPolicy{}
	for _, row := range et.Rows().All() {
		if !row.Value.IsValid() {
			continue
		}
		pol, ok := row.Value.Interface().(InboxPolicy)
		if !ok || pol.Archived || pol.Object == "" {
			continue
		}
		prev, exists := out[pol.Object]
		if !exists || pol.Changed.At.After(prev.Changed.At) || (pol.Changed.At.Equal(prev.Changed.At) && pol.ID > prev.ID) {
			out[pol.Object] = pol
		}
	}
	return out
}

func isCancelOrClosedState(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "cancel", "canceled", "cancelled", "closed", "archived", "withdrawn", "rejected", "disqualified", "retired", "voided":
		return true
	}
	return false
}

func isPassiveCreatorField(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "applicant", "reporter", "reportedby", "createdby", "requestedby", "submittedby", "resolvedby", "reviewedby", "verifiedby", "approvedby", "releasedby":
		return true
	}
	return false
}

func ApplyEffectiveInboxView(info platform.RecordTypeInfo, managedBy string, actionRoles map[string][]string, override *InboxPolicy) platform.RecordTypeInfo {
	stateField := "state"
	if info.Lifecycle != nil && info.Lifecycle.Field != "" {
		stateField = info.Lifecycle.Field
	}
	decodeViewMap := func() map[string]any {
		var m map[string]any
		if len(info.View) > 0 && json.Unmarshal(info.View, &m) == nil && m != nil {
			return m
		}
		return map[string]any{"version": 1, "layout": "table"}
	}
	if override != nil {
		m := decodeViewMap()
		if !override.Enabled {
			m["inbox"] = map[string]any{"disabled": true, "source": "policy"}
		} else {
			entry := map[string]any{"source": "policy"}
			if override.Member != "" {
				entry["member"] = override.Member
			}
			if len(override.Roles) > 0 {
				entry["roles"] = override.Roles
			}
			if override.Due != "" {
				entry["due"] = override.Due
			}
			if len(override.OpenStates) > 0 {
				entry["open"] = map[string][]string{stateField: override.OpenStates}
			}
			m["inbox"] = entry
		}
		if raw, err := json.Marshal(m); err == nil {
			info.View = raw
		}
		return info
	}
	var existing struct {
		Inbox struct {
			Member   string   `json:"member"`
			Roles    []string `json:"roles"`
			Disabled bool     `json:"disabled"`
		} `json:"inbox"`
	}
	if len(info.View) > 0 && json.Unmarshal(info.View, &existing) == nil {
		if existing.Inbox.Disabled || existing.Inbox.Member != "" || len(existing.Inbox.Roles) > 0 {
			return info
		}
	}
	if managedBy == "" || managedBy == "platform" || info.Lifecycle == nil || len(info.Lifecycle.States) <= 1 || info.ReadOnlyProjection() {
		return info
	}
	stateTone := map[string]string{}
	for _, st := range info.Lifecycle.States {
		stateTone[st.Name] = st.Tone
	}
	hasForwardOut := func(stName string) bool {
		for _, tr := range info.Lifecycle.Transitions {
			if !slices.Contains(tr.From, stName) {
				continue
			}
			for _, to := range tr.To {
				if to != stName && !isCancelOrClosedState(to) && stateTone[to] != "danger" {
					return true
				}
			}
		}
		return false
	}
	initial := cmp.Or(info.Lifecycle.Initial, info.Lifecycle.States[0].Name)
	activeStates := []string{}
	for _, st := range info.Lifecycle.States {
		if st.Tone == "success" || st.Tone == "danger" || isCancelOrClosedState(st.Name) {
			continue
		}
		if (st.Name != initial || st.Tone == "warning" || st.Tone == "info") && hasForwardOut(st.Name) {
			activeStates = append(activeStates, st.Name)
		}
	}
	openStates := activeStates
	if len(openStates) == 0 && hasForwardOut(initial) && !isCancelOrClosedState(initial) {
		openStates = []string{initial}
	}
	if len(openStates) == 0 {
		return info
	}
	assigneeField := ""
	for _, f := range info.Fields {
		if f.Type == "member" && !f.ReadOnly && !isPassiveCreatorField(f.Name) {
			assigneeField = f.Name
			break
		}
	}
	roles := []string{}
	if assigneeField == "" {
		for _, tr := range info.Lifecycle.Transitions {
			intersects := false
			for _, from := range tr.From {
				if slices.Contains(openStates, from) {
					intersects = true
					break
				}
			}
			if !intersects {
				continue
			}
			forward := false
			for _, to := range tr.To {
				if !isCancelOrClosedState(to) && stateTone[to] != "danger" {
					forward = true
					break
				}
			}
			if !forward {
				continue
			}
			for _, r := range actionRoles[tr.Schema] {
				if r != "" && r != "*" && r != "user" && r != "viewer" && r != "reader" && r != "guest" && !slices.Contains(roles, r) {
					roles = append(roles, r)
				}
			}
		}
	}
	if assigneeField == "" && len(roles) == 0 {
		return info
	}
	m := decodeViewMap()
	entry := map[string]any{
		"open":   map[string][]string{stateField: openStates},
		"source": "auto",
	}
	if assigneeField != "" {
		entry["member"] = assigneeField
	} else {
		entry["roles"] = roles
	}
	if m["lanes"] == nil || m["lanes"] == "" {
		m["lanes"] = stateField
	}
	m["inbox"] = entry
	if raw, err := json.Marshal(m); err == nil {
		info.View = raw
	}
	return info
}
