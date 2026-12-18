package work

import (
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
	AppPolicyType           = "work.app.policy"
	SchemaAppPolicySave     = AppPolicyType + ".save"
	SchemaAppPolicyRemove   = AppPolicyType + ".remove"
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

type AppPolicy struct {
	platform.Record
	App       string `json:"app" field:"required,search" title:"App"`
	HubMode   string `json:"hubMode" field:"required" title:"Primary hub mode"`
	HubObject string `json:"hubObject,omitempty" title:"Primary hub object"`
	HubLimit  int    `json:"hubLimit,omitempty" title:"Sidebar limit"`
}

func policyEntity() platform.RecordType {
	return platform.RecordType{Type: PolicyType, Title: "Approval policy", Plural: "Approval policies", Model: ApprovalPolicy{}, Display: "schema",
		Description: "How many distinct approvals an action needs in this tenant, on top of the action's own levels."}
}

func inboxPolicyEntity() platform.RecordType {
	return platform.RecordType{Type: InboxPolicyType, Title: "Inbox routing policy", Plural: "Inbox routing policies", Model: InboxPolicy{}, Display: "object",
		Description: "Configure whose to-do queue receives open records of an object in this workspace."}
}

func appPolicyEntity() platform.RecordType {
	return platform.RecordType{Type: AppPolicyType, Title: "Application navigation policy", Plural: "Application navigation policies", Model: AppPolicy{}, Display: "app",
		Description: "Configure primary workspace hubs and sidebar navigation structure for an application in this workspace."}
}

func (w *Work) policyActions() []platform.Action {
	administrators := []string{Admin}
	const ask = "Changing this rule affects work for other people."
	return []platform.Action{
		{Schema: SchemaPolicySave, Target: PolicyType, New: true, Capability: "approvals", Title: "Require approvals",
			Description: "Require several distinct approvals for one action.",
			Payload: []platform.Field{{Name: "app", Type: "string", Required: true, Description: "The app whose action it is"},
				{Name: "schema", Type: "string", Required: true, Description: "The action's schema"},
				{Name: "approvals", Type: "number", Required: true, Description: "Distinct members who must approve"},
				{Name: "title", Type: "string", Description: "Why the rule is there"}},
			Roles: administrators, Ask: true, AskReason: ask},
		{Schema: SchemaPolicyRemove, Target: PolicyType, Capability: "approvals", Title: "Drop approvals rule",
			Description: "Remove a required-approvals rule; the action's own levels stay.",
			Payload:     []platform.Field{}, Roles: administrators, Ask: true, AskReason: ask},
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
			Roles: administrators, Ask: true, AskReason: ask},
		{Schema: SchemaInboxPolicyRemove, Target: InboxPolicyType, Capability: "views", Title: "Reset inbox routing",
			Description: "Remove custom inbox routing for an object and return to its default rule.",
			Payload:     []platform.Field{}, Roles: administrators, Ask: true, AskReason: ask},
		{Schema: SchemaAppPolicySave, Target: AppPolicyType, New: true, Capability: "views", Title: "Save application navigation policy",
			Description: "Configure the primary workspace hub shown in an application's sidebar.",
			Payload: []platform.Field{
				{Name: "app", Type: "string", Required: true, Description: "Application ID"},
				{Name: "hubMode", Type: "string", Required: true, Choices: []string{"auto", "object", "off"}, Description: "Primary hub selection mode"},
				{Name: "hubObject", Type: "string", Description: "Object type when hubMode is object"},
				{Name: "hubLimit", Type: "number", Description: "Maximum hub records shown in sidebar (1..24)"},
			},
			Roles: administrators, Ask: true, AskReason: ask},
		{Schema: SchemaAppPolicyRemove, Target: AppPolicyType, Capability: "views", Title: "Reset application navigation policy",
			Description: "Remove custom application navigation policy and return to default hub resolution.",
			Payload:     []platform.Field{}, Roles: administrators, Ask: true, AskReason: ask},
	}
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
	if p.Enabled && ((member == "") == (len(roles) == 0) || (due == "" && len(openStates) == 0)) {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose one assignee source and when work enters the to-do queue.")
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

func (w *Work) appPolicy(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	id := s.GetTarget().GetId()
	existing, known := platform.Get[AppPolicy](c, id)
	if s.GetSchema().GetName() == SchemaAppPolicyRemove {
		if !known || existing.Archived {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		existing.Archived = true
		return func(r *pb.ChangeRecord) { c.Put(r, existing) }, nil
	}
	var p struct {
		App       string `json:"app"`
		HubMode   string `json:"hubMode"`
		HubObject string `json:"hubObject"`
		HubLimit  int    `json:"hubLimit"`
	}
	if json.Unmarshal(s.GetPayload(), &p) != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	app := strings.TrimSpace(p.App)
	mode := strings.TrimSpace(p.HubMode)
	obj := strings.TrimSpace(p.HubObject)
	if app == "" || !slices.Contains([]string{"auto", "object", "off"}, mode) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	if mode == "object" && obj == "" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose an object when setting an explicit primary hub.")
	}
	if mode != "object" {
		obj = ""
	}
	limit := p.HubLimit
	if limit != 0 && (limit < 1 || limit > 24) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	pol := AppPolicy{
		App:       app,
		HubMode:   mode,
		HubObject: obj,
		HubLimit:  limit,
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

func ApplyInboxPolicies(store *records.Store, entities []platform.RecordTypeInfo) []platform.RecordTypeInfo {
	policies := map[string]InboxPolicy{}
	for _, pol := range storeRows[InboxPolicy](store, InboxPolicyType) {
		if pol.Object == "" {
			continue
		}
		prev, exists := policies[pol.Object]
		if !exists || pol.Changed.At.After(prev.Changed.At) || (pol.Changed.At.Equal(prev.Changed.At) && pol.ID > prev.ID) {
			policies[pol.Object] = pol
		}
	}
	appPolicies := map[string]AppPolicy{}
	for _, pol := range storeRows[AppPolicy](store, AppPolicyType) {
		if pol.App == "" {
			continue
		}
		prev, exists := appPolicies[pol.App]
		if !exists || pol.Changed.At.After(prev.Changed.At) || (pol.Changed.At.Equal(prev.Changed.At) && pol.ID > prev.ID) {
			appPolicies[pol.App] = pol
		}
	}
	for i := range entities {
		if policy, ok := policies[entities[i].Type]; ok {
			entities[i] = ApplyInboxPolicy(entities[i], policy)
		}
		owner := entities[i].App
		if _, ok := appPolicies[owner]; !ok {
			owner = platform.OwnerOfType(entities[i].Type)
		}
		if _, ok := appPolicies[owner]; !ok {
			if prefix, _, hasDot := strings.Cut(entities[i].Type, "."); hasDot {
				owner = prefix
			}
		}
		if appPol, ok := appPolicies[owner]; ok {
			entities[i] = ApplyAppPolicy(entities[i], appPol)
		}
	}
	return entities
}

func ApplyAppPolicy(info platform.RecordTypeInfo, policy AppPolicy) platform.RecordTypeInfo {
	var view map[string]json.RawMessage
	if json.Unmarshal(info.View, &view) != nil || view == nil {
		view = map[string]json.RawMessage{"version": json.RawMessage("1"), "layout": json.RawMessage(`"table"`)}
	}
	view["primaryHubSource"] = platform.Raw("policy")
	view["primaryHubMode"] = platform.Raw(policy.HubMode)
	if policy.HubLimit > 0 {
		view["primaryHubLimit"] = platform.Raw(policy.HubLimit)
	}
	switch policy.HubMode {
	case "off":
		view["primaryHub"] = platform.Raw(false)
	case "object":
		view["primaryHub"] = platform.Raw(info.Type == policy.HubObject)
	}
	info.View = platform.Raw(view)
	return info
}

type inboxRule struct {
	Member    string              `json:"member,omitempty"`
	Roles     []string            `json:"roles,omitempty"`
	Due       string              `json:"due,omitempty"`
	Open      map[string][]string `json:"open,omitempty"`
	Reason    string              `json:"reason,omitempty"`
	Next      []string            `json:"next,omitempty"`
	Immediate bool                `json:"immediate,omitempty"`
	Disabled  bool                `json:"disabled,omitempty"`
	Source    string              `json:"source,omitempty"`
}

func declaredInbox(view json.RawMessage) inboxRule {
	var declaration struct {
		Inbox inboxRule `json:"inbox"`
	}
	if json.Unmarshal(view, &declaration) != nil {
		return inboxRule{}
	}
	return declaration.Inbox
}

// The package declares duties. Only an accepted workspace policy may override routing.
// A field's position, state color and action eligibility never create an assignment.
func ApplyInboxPolicy(info platform.RecordTypeInfo, policy InboxPolicy) platform.RecordTypeInfo {
	var view map[string]json.RawMessage
	if json.Unmarshal(info.View, &view) != nil || view == nil {
		view = map[string]json.RawMessage{"version": json.RawMessage("1"), "layout": json.RawMessage(`"table"`)}
	}
	rule := inboxRule{Disabled: !policy.Enabled, Source: "policy"}
	if policy.Enabled {
		declared := declaredInbox(info.View)
		rule.Member, rule.Roles, rule.Due = policy.Member, policy.Roles, policy.Due
		rule.Reason, rule.Immediate, rule.Next = declared.Reason, declared.Immediate, declared.Next
		if len(policy.OpenStates) > 0 {
			stateField := "state"
			if info.Lifecycle != nil && info.Lifecycle.Field != "" {
				stateField = info.Lifecycle.Field
			}
			rule.Open = map[string][]string{stateField: policy.OpenStates}
		}
	}
	view["inbox"] = platform.Raw(rule)
	info.View = platform.Raw(view)
	return info
}
