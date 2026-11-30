package owner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"

	"platformserver/platform"
	actioncatalog "platformserver/services/actions/catalog"
	"platformserver/services/resources/publication"
)

type Environment interface {
	AppID() string
	Member(string) (platform.Member, bool)
	ProjectApprovals(string) int
	Resources(platform.Caller) ([]ResourceInfo, error)
	DraftType(string) bool
	CanEdit(platform.Caller, platform.Member, string) bool
}

type ResourceInfo struct {
	Type    string
	Draft   string
	Project string
}

type Owner struct {
	env Environment
}

func New(env Environment) *Owner {
	return &Owner{env: env}
}

func (o *Owner) Fork(env Environment) *Owner {
	return &Owner{env: env}
}

func (o *Owner) Actions() []platform.Action {
	return actioncatalog.EntityActions(o.Entity())
}

const BranchType = "build.branch"

const (
	BranchOpen     = "open"
	BranchProposed = "proposed"
	BranchMerged   = "merged"
	BranchClosed   = "closed"

	BranchMaxChanges  = 512
	BranchMaxSpec     = 512 << 10
	BranchMaxBytes    = 8 << 20
	BranchMaxReviews  = 64
	BranchMaxChecks   = 256 << 10
	BranchMaxReviewer = 16
)

type Branch struct {
	platform.Record
	Name        string          `json:"name" field:"required" title:"API name" help:"Lower-case letters and digits" example:"q4pricing"`
	Title       string          `json:"title" field:"required" title:"Name" help:"What people call it" example:"Q4 pricing rework"`
	Description string          `json:"description,omitempty" type:"longtext" help:"What this branch changes and why"`
	State       string          `json:"state" field:"readonly"`
	Changes     []BranchChange  `json:"changes" type:"json" field:"readonly" title:"Change set"`
	Proposal    *BranchProposal `json:"proposal,omitempty" type:"json" field:"readonly"`
	Check       json.RawMessage `json:"check,omitempty" type:"json" field:"readonly" title:"Staged check" help:"Last staged check"`
	Merge       *BranchMerge    `json:"merge,omitempty" type:"json" field:"readonly"`
}

type BranchCheckHeader struct {
	Base    string `json:"base"`
	Content string `json:"content"`
	Passed  bool   `json:"passed"`
}

func (b Branch) Checked() (BranchCheckHeader, bool) {
	var header BranchCheckHeader
	if len(b.Check) == 0 || json.Unmarshal(b.Check, &header) != nil {
		return header, false
	}
	return header, true
}

type BranchChange struct {
	Seq     int             `json:"seq"`
	At      time.Time       `json:"at"`
	By      string          `json:"by"`
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Project string          `json:"project,omitempty"`
	Op      string          `json:"op" enum:"create,update,delete"`
	HasBase bool            `json:"hasBase,omitempty"`
	Base    json.RawMessage `json:"base,omitempty"`
	Spec    json.RawMessage `json:"spec,omitempty"`
	Rebased bool            `json:"rebased,omitempty"`
}

type BranchReview struct {
	By       string    `json:"by"`
	At       time.Time `json:"at"`
	Decision string    `json:"decision" enum:"approve,changes"`
	Note     string    `json:"note,omitempty"`
}

type BranchProposal struct {
	RequiredApprovals int             `json:"requiredApprovals"`
	Projects          []string        `json:"projects,omitempty"`
	By                string          `json:"by"`
	At                time.Time       `json:"at"`
	Note              string          `json:"note,omitempty"`
	Reviewers         []string        `json:"reviewers"`
	Reviews           []BranchReview  `json:"reviews"`
	Checks            json.RawMessage `json:"checks,omitempty"`
}

type BranchMerge struct {
	By        string          `json:"by"`
	At        time.Time       `json:"at"`
	Candidate string          `json:"candidate,omitempty"`
	Applied   json.RawMessage `json:"applied,omitempty"`
	Base      string          `json:"base,omitempty"`
}

func (b Branch) Resources() []string {
	var out []string
	for _, change := range b.Changes {
		key := change.Type + "/" + change.ID
		if !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	return out
}

func (b Branch) Latest(typ, id string) (BranchChange, bool) {
	for i := len(b.Changes) - 1; i >= 0; i-- {
		if b.Changes[i].Type == typ && b.Changes[i].ID == id {
			return b.Changes[i], true
		}
	}
	return BranchChange{}, false
}

func (b Branch) Base(typ, id string) (json.RawMessage, bool) {
	for i := len(b.Changes) - 1; i >= 0; i-- {
		if c := b.Changes[i]; c.Type == typ && c.ID == id && c.HasBase {
			return c.Base, true
		}
	}
	return nil, false
}

func (o *Owner) Entity() platform.RecordType {
	builder := []string{"builder"}
	return platform.RecordType{Type: BranchType, Title: "Branch", Plural: "Branches", Model: Branch{}, Display: "title",
		Description: "A named overlay of resource drafts: saves append to its change set, instance data is never part of it, and a reviewed proposal merges it into the drafts as one release.",
		Scope:       platform.Scope{Default: platform.ScopeNone, Levels: map[string]string{"builder": platform.ScopeTenant}},
		Standard:    platform.Standard{Create: true, Edit: true, Archive: true, Roles: builder, Capability: "branches"},
		Validate: func(c platform.Caller, record any) *platform.Error {
			branch := record.(*Branch)
			if !publication.ValidName(branch.Name) || len(branch.Name) > 64 || len(branch.Title) > 200 || len(branch.Description) > 4096 {
				return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A branch name is lower-case letters and digits, 64 at most")
			}
			return nil
		},
		Lifecycle: &platform.Lifecycle{Field: "state", Initial: BranchOpen,
			States: []platform.State{{Name: BranchOpen, Title: "Open", Tone: "info"}, {Name: BranchProposed, Title: "Proposed", Tone: "warning"}, {Name: BranchMerged, Title: "Merged", Tone: "success"}, {Name: BranchClosed, Title: "Closed", Tone: "neutral"}},
			Actions: []platform.ActionType{
				{
					Name:        "save",
					Title:       "Save into branch",
					Description: "Append a resource's saved spec to the change set.",
					Roles:       builder,
					Capability:  "branches",
					Parameters:  []platform.Field{{Name: "type", Type: "string", Required: true, Description: "The resource draft type"}, {Name: "id", Type: "string", Required: true, Description: "The resource draft id"}, {Name: "op", Type: "string", Required: true, Choices: []string{"create", "update", "delete"}, Description: "What the branch does to the resource"}, {Name: "base", Type: "json", Description: "The main spec this change builds on; null when the resource is new"}, {Name: "spec", Type: "json", Description: "The full saved spec"}, {Name: "rebased", Type: "boolean", Description: "The base moved forward to a newer main"}},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{BranchOpen}}},
					Rules:       []platform.ActionRule{{Function: o.saveChange}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{BranchOpen}}}},
				},
				{
					Name:        "check",
					Title:       "Record check",
					Description: "Record the result of checking the merged definition graph in a staged world.",
					Roles:       builder,
					Capability:  "branches",
					Parameters:  []platform.Field{{Name: "check", Type: "json", Required: true, Description: "The staged check result"}},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{BranchOpen}}},
					Rules:       []platform.ActionRule{{Function: o.recordCheck}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{BranchOpen}}}},
				},
				{
					Name:        "recheck",
					Title:       "Record proposal re-check",
					Description: "Record a fresh staged check of a proposed branch.",
					Roles:       builder,
					Capability:  "branches",
					Parameters:  []platform.Field{{Name: "check", Type: "json", Required: true, Description: "The staged check result"}},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{BranchProposed}}},
					Rules:       []platform.ActionRule{{Function: o.recordCheck}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{BranchProposed}}}},
				},
				{
					Name:        "propose",
					Title:       "Propose",
					Description: "Ask reviewers to approve merging the branch.",
					Roles:       builder,
					Capability:  "branches",
					Parameters:  []platform.Field{{Name: "reviewers", Type: "json", Description: "Builders who review"}, {Name: "note", Type: "string", Description: "What the reviewers should know"}, {Name: "checks", Type: "json", Description: "The merge checks at proposal time"}},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{BranchOpen}}},
					Rules:       []platform.ActionRule{{Function: o.propose}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{BranchProposed}}}},
				},
				{
					Name:        "review",
					Title:       "Review",
					Description: "A named reviewer approves or asks for changes.",
					Roles:       builder,
					Capability:  "branches",
					Parameters:  []platform.Field{{Name: "decision", Type: "string", Required: true, Choices: []string{"approve", "changes"}, Description: "The decision"}, {Name: "note", Type: "string", Description: "Why"}},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{BranchProposed}}},
					Rules:       []platform.ActionRule{{Function: o.review}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{BranchProposed}}}},
				},
				{
					Name:        "withdraw",
					Title:       "Withdraw proposal",
					Description: "Return a proposed branch to editing.",
					Roles:       builder,
					Capability:  "branches",
					Parameters:  []platform.Field{},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{BranchProposed}}},
					Rules: []platform.ActionRule{{Function: func(_ platform.Caller, record any, _ json.RawMessage, _ time.Time) *platform.Error {
						record.(*Branch).Proposal = nil
						return nil
					}}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{BranchOpen}}}},
				},
				{
					Name:        "merge",
					Title:       "Merge",
					Description: "Record that the reviewed branch was merged into the drafts as one release.",
					Roles:       builder,
					Capability:  "branches",
					Parameters:  []platform.Field{{Name: "candidate", Type: "string", Description: "The release candidate the merge produces"}, {Name: "applied", Type: "json", Description: "The resources the merge changed"}, {Name: "base", Type: "string", Description: "The main base the merged graph was checked against"}},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{BranchProposed}}},
					Rules:       []platform.ActionRule{{Function: o.merge}, {Edit: &platform.PropertyRule{Field: "state", Allowed: []string{BranchMerged}}}},
				},
				{
					Name:        "close",
					Title:       "Close",
					Description: "Abandon the branch.",
					Roles:       builder,
					Capability:  "branches",
					Parameters:  []platform.Field{},
					Criteria:    platform.ActionCriteria{State: &platform.FieldCondition{Field: "state", In: []string{BranchOpen, BranchProposed}}},
					Rules:       []platform.ActionRule{{Edit: &platform.PropertyRule{Field: "state", Allowed: []string{BranchClosed}}}},
				}}}}
}

func branchInvalid(message string) *platform.Error {
	return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, message)
}

func (o *Owner) saveChange(c platform.Caller, record any, payload json.RawMessage, at time.Time) *platform.Error {
	branch := record.(*Branch)
	var raw map[string]json.RawMessage
	var change BranchChange
	if json.Unmarshal(payload, &raw) != nil || json.Unmarshal(payload, &change) != nil {
		return branchInvalid("A branch change is one JSON object")
	}
	if change.Op == "create" && change.Project == "" {
		return branchInvalid("A new resource names the project that owns it")
	}
	_, change.HasBase = raw["base"]
	if !o.env.DraftType(change.Type) || change.ID == "" || len(change.ID) > 256 || !slices.Contains([]string{"create", "update", "delete"}, change.Op) {
		return branchInvalid("A branch change names a resource draft type, its id and create, update or delete")
	}
	if change.Op != "delete" {
		var object map[string]json.RawMessage
		if json.Unmarshal(change.Spec, &object) != nil || object == nil || len(change.Spec) > BranchMaxSpec {
			return branchInvalid("A saved spec is one JSON object within the size limit")
		}
	} else {
		change.Spec = nil
	}
	_, known := branch.Base(change.Type, change.ID)
	if !known && !change.HasBase || change.Rebased && !change.HasBase || change.Op == "create" && change.HasBase && !bytes.Equal(bytes.TrimSpace(change.Base), []byte("null")) {
		return branchInvalid("The first change to a resource names the main spec it builds on")
	}
	if change.HasBase && len(change.Base) > BranchMaxSpec {
		return branchInvalid("A base spec is within the size limit")
	}
	if len(branch.Changes) >= BranchMaxChanges {
		return branchInvalid("A branch keeps at most 512 changes; merge or close it")
	}
	total := len(change.Spec) + len(change.Base)
	for _, existing := range branch.Changes {
		total += len(existing.Spec) + len(existing.Base)
	}
	if total > BranchMaxBytes {
		return branchInvalid("The branch change set exceeds its size limit")
	}
	if !change.HasBase {
		change.Base = nil
	}
	change.Seq, change.At, change.By = len(branch.Changes)+1, at.UTC(), c.ID
	branch.Changes = append(branch.Changes, change)
	branch.Check = nil
	return nil
}

func (o *Owner) recordCheck(_ platform.Caller, record any, payload json.RawMessage, _ time.Time) *platform.Error {
	branch := record.(*Branch)
	var p struct {
		Check json.RawMessage `json:"check"`
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(payload, &p) != nil || json.Unmarshal(p.Check, &object) != nil || object == nil || len(p.Check) > BranchMaxChecks || len(branch.Changes) == 0 {
		return branchInvalid("A check is one bounded JSON object on a branch with changes")
	}
	branch.Check = p.Check
	return nil
}

func (o *Owner) propose(c platform.Caller, record any, payload json.RawMessage, at time.Time) *platform.Error {
	branch := record.(*Branch)
	var p struct {
		Reviewers []string        `json:"reviewers"`
		Note      string          `json:"note"`
		Checks    json.RawMessage `json:"checks"`
	}
	if json.Unmarshal(payload, &p) != nil || len(branch.Changes) == 0 || len(p.Reviewers) > BranchMaxReviewer || len(p.Note) > 4096 || len(p.Checks) > BranchMaxChecks {
		return branchInvalid("A proposal needs a branch with changes, at most 16 reviewers and bounded notes")
	}
	projects, required, err := o.ReviewRequirement(c, *branch)
	if err != nil {
		return branchInvalid(err.Error())
	}
	if len(p.Reviewers) < required {
		return branchInvalid("Choose enough reviewers other than the branch author")
	}
	seen := map[string]bool{}
	for _, reviewer := range p.Reviewers {
		if reviewer == "" || seen[reviewer] || reviewer == branch.Created.By || reviewer == c.ID || slices.ContainsFunc(branch.Changes, func(change BranchChange) bool { return change.By == reviewer }) {
			return branchInvalid("Reviewers are distinct builders other than the branch author")
		}
		member, found := o.env.Member(reviewer)
		if !found || !member.Active() || !member.Holds(o.env.AppID(), "builder") {
			return branchInvalid("Reviewers must be active editors or owners")
		}
		for _, project := range projects {
			if !o.env.CanEdit(c, member, project) {
				return branchInvalid("Reviewers must be editors or owners of every changed project")
			}
		}
		seen[reviewer] = true
	}
	reviewers := p.Reviewers
	if reviewers == nil {
		reviewers = []string{}
	}
	branch.Proposal = &BranchProposal{RequiredApprovals: required, Projects: projects, By: c.ID, At: at.UTC(), Note: p.Note, Reviewers: reviewers, Reviews: []BranchReview{}, Checks: p.Checks}
	branch.Check = p.Checks
	if header, ok := branch.Checked(); !ok || !header.Passed {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "A proposal needs a passed staged check")
	}
	return nil
}

func (o *Owner) review(c platform.Caller, record any, payload json.RawMessage, at time.Time) *platform.Error {
	branch := record.(*Branch)
	var p struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if json.Unmarshal(payload, &p) != nil || branch.Proposal == nil || !slices.Contains([]string{"approve", "changes"}, p.Decision) || len(p.Note) > 4096 {
		return branchInvalid("A review approves or asks for changes")
	}
	if c.IsAI() {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "A person reviews proposals")
	}
	if !slices.Contains(branch.Proposal.Reviewers, c.ID) {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Only a named reviewer may review this proposal")
	}
	if len(branch.Proposal.Reviews) >= BranchMaxReviews {
		return branchInvalid("The proposal holds at most 64 reviews")
	}
	branch.Proposal.Reviews = append(branch.Proposal.Reviews, BranchReview{By: c.ID, At: at.UTC(), Decision: p.Decision, Note: p.Note})
	return nil
}

func (b Branch) Approved() error {
	if b.Proposal == nil {
		return fmt.Errorf("the branch has no proposal")
	}

	latest := map[string]string{}
	for _, review := range b.Proposal.Reviews {
		latest[review.By] = review.Decision
	}
	approved := 0
	for _, reviewer := range b.Proposal.Reviewers {
		switch latest[reviewer] {
		case "changes":
			return fmt.Errorf("reviewer %s asked for changes", reviewer)
		case "approve":
			approved++
		}
	}
	if approved < max(1, b.Proposal.RequiredApprovals) {
		return fmt.Errorf("the proposal needs %d non-author approvals", max(1, b.Proposal.RequiredApprovals))
	}
	return nil
}

func (o *Owner) merge(c platform.Caller, record any, payload json.RawMessage, at time.Time) *platform.Error {
	branch := record.(*Branch)
	var p struct {
		Candidate string          `json:"candidate"`
		Applied   json.RawMessage `json:"applied"`
		Base      string          `json:"base"`
	}
	if json.Unmarshal(payload, &p) != nil || len(p.Applied) > BranchMaxChecks {
		return branchInvalid("A merge records its candidate and the resources it changed")
	}
	if err := branch.Approved(); err != nil {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, err.Error())
	}
	if header, ok := branch.Checked(); !ok || !header.Passed || header.Base == "" || header.Base != p.Base {
		return platform.Refuse(pb.ErrorCode_ERROR_CODE_CONFLICT, "The merge needs a passed check against the main base it applies to")
	}
	branch.Merge = &BranchMerge{By: c.ID, At: at.UTC(), Candidate: p.Candidate, Applied: p.Applied, Base: p.Base}
	return nil
}

func (o *Owner) ReviewRequirement(c platform.Caller, branch Branch) ([]string, int, error) {
	required := 1
	projects := []string{}
	resources, err := o.env.Resources(c)
	if err != nil {
		return nil, 0, err
	}
	for _, key := range branch.Resources() {
		typ, id, _ := strings.Cut(key, "/")
		project := ""
		if index := slices.IndexFunc(resources, func(resource ResourceInfo) bool { return resource.Type == typ && resource.Draft == id }); index >= 0 {
			project = resources[index].Project
		} else if change, found := branch.Latest(typ, id); found {
			project = change.Project
		}
		if project != "" && !slices.Contains(projects, project) {
			projects = append(projects, project)
			required = max(required, o.env.ProjectApprovals(project))
		}
	}
	return projects, required, nil
}
