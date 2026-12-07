package security

import (
	"encoding/json"
	"hash/fnv"
	"maps"
	"platformserver/kernel/protocol"
	"platformserver/platform"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"slices"
	"strings"
	"sync"
	"time"
)

type Policies struct {
	mu             sync.Mutex
	host           platform.AppCatalog
	roles          map[string]*platform.CustomRole
	policies       map[string]*platform.PolicyRecord
	teams          map[string]*platform.Team
	projects       map[string]*platform.BuildProject
	markings       map[string]*platform.Marking
	fingerprint    uint64
	fingerprintDay string
	dirty          bool
}

func NewPolicies() *Policies {
	return &Policies{roles: map[string]*platform.CustomRole{}, policies: map[string]*platform.PolicyRecord{}, teams: map[string]*platform.Team{}, projects: map[string]*platform.BuildProject{}, markings: map[string]*platform.Marking{}}
}
func (d *Policies) Attach(host platform.AppCatalog) { d.host = host }
func (d *Policies) ForkPolicies() protocol.ConsolePolicies {
	d.mu.Lock()
	defer d.mu.Unlock()
	return &Policies{
		host:           d.host,
		roles:          maps.Clone(d.roles),
		policies:       maps.Clone(d.policies),
		teams:          maps.Clone(d.teams),
		projects:       maps.Clone(d.projects),
		markings:       maps.Clone(d.markings),
		fingerprint:    d.fingerprint,
		fingerprintDay: d.fingerprintDay,
		dirty:          d.dirty,
	}
}
func (d *Policies) SnapshotState() platform.AuthorizationState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return platform.AuthorizationState{Roles: maps.Clone(d.roles), Policies: maps.Clone(d.policies), Teams: maps.Clone(d.teams), Projects: maps.Clone(d.projects), Markings: maps.Clone(d.markings)}
}
func (d *Policies) resolveActionsOwner(pApp string) (platform.Service, bool) {
	if d.host == nil || pApp == "" {
		return nil, false
	}
	if app := d.host.App(pApp); app != nil {
		return app, false
	}
	owner := d.host.App(platform.OwnerOfType(pApp + "."))
	if owner != nil && owner.Manifest().ID != pApp {
		return owner, true
	}
	return nil, false
}

func (d *Policies) Restore(state platform.AuthorizationState) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.host != nil {
		for id, role := range d.roles {
			next := state.Roles[id]
			if next == nil || next.App != role.App {
				if app, _ := d.resolveActionsOwner(role.App); app != nil {
					app.Manifest().Actions.DefineRole(id, nil)
				}
			}
		}
	}
	d.roles, d.policies, d.teams, d.projects, d.markings = state.Roles, state.Policies, state.Teams, state.Projects, state.Markings
	if d.roles == nil {
		d.roles = map[string]*platform.CustomRole{}
	}
	if d.policies == nil {
		d.policies = map[string]*platform.PolicyRecord{}
	}
	if d.teams == nil {
		d.teams = map[string]*platform.Team{}
	}
	if d.projects == nil {
		d.projects = map[string]*platform.BuildProject{}
	}
	if d.markings == nil {
		d.markings = map[string]*platform.Marking{}
	}
	d.dirty = true
	d.applyAccess()
}
func (d *Policies) PrepareAccess(c platform.Caller, s *pb.Submission, members []string) (func(*pb.ChangeRecord), *platform.Error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	apply, err := d.decideAccess(c, s, members)
	return d.accepted(apply), err
}
func (d *Policies) PrepareProject(c platform.Caller, s *pb.Submission, members []string) (func(*pb.ChangeRecord), *platform.Error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	apply, err := d.decideProject(c, s, members)
	return d.accepted(apply), err
}
func (d *Policies) accepted(apply func(*pb.ChangeRecord)) func(*pb.ChangeRecord) {
	if apply == nil {
		return nil
	}
	return func(r *pb.ChangeRecord) { d.mu.Lock(); defer d.mu.Unlock(); d.dirty = true; apply(r) }
}

func (d *Policies) decideAccess(c platform.Caller, s *pb.Submission, members []string) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	id := s.GetTarget().GetId()
	if id == "" || d.host == nil {
		return nil, invalid
	}
	day := func(v string) bool { _, err := time.Parse(time.DateOnly, v); return v == "" || err == nil }
	switch s.GetSchema().GetName() {
	case platform.SchemaMarkingSave, platform.SchemaMarkingArchive:
		return d.decideMarking(c, s, members)
	case protocol.SchemaRoleSave:
		var p platform.CustomRole
		if json.Unmarshal(s.GetPayload(), &p) != nil || len(p.Actions) == 0 {
			return nil, invalid
		}
		app, spaceScoped := d.resolveActionsOwner(p.App)
		if app == nil || !c.Replaying && slices.Contains(protocol.ApplicationRoles(d.host.App, p.App), id) && !app.Manifest().Actions.Custom(id) {
			return nil, invalid
		}
		for _, schema := range p.Actions {
			act, own := app.Manifest().Actions.Action(schema)
			if !own || spaceScoped && !strings.HasPrefix(act.Target, p.App+".") {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "No action {action}", schema)
			}
		}
		p.ID = id
		return func(*pb.ChangeRecord) {
			d.roles[id] = &p
			if !c.Staging() {
				app.Manifest().Actions.DefineRole(id, p.Actions)
			}
		}, nil
	case protocol.SchemaRoleRemove:
		r := d.roles[id]
		if r == nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		return func(*pb.ChangeRecord) {
			delete(d.roles, id)
			if app, _ := d.resolveActionsOwner(r.App); app != nil && !c.Staging() {
				app.Manifest().Actions.DefineRole(id, nil)
			}
		}, nil
	case protocol.SchemaPolicySave:
		var p platform.PolicyRecord
		if json.Unmarshal(s.GetPayload(), &p) != nil || p.Effect != "deny" && p.Effect != "allow" || p.Permission == "" || !day(p.From) || !day(p.Until) {
			return nil, invalid
		}
		for k := range p.Where {
			if !slices.Contains([]string{"member", "app", "agent", "target"}, k) {
				return nil, invalid
			}
		}
		p.ID = id
		return func(*pb.ChangeRecord) { d.policies[id] = &p }, nil
	case protocol.SchemaPolicyDrop:
		if d.policies[id] == nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		return func(*pb.ChangeRecord) { delete(d.policies, id) }, nil
	case protocol.SchemaTeamSave:
		var p platform.Team
		if json.Unmarshal(s.GetPayload(), &p) != nil || p.Name == "" {
			return nil, invalid
		}
		for _, m := range p.Members {
			if !slices.Contains(members, m) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "No member {member}", m)
			}
		}
		for i, g := range p.Grants {
			if !slices.Contains(protocol.ApplicationRoles(d.host.App, g.App), g.Role) || !day(g.From) || !day(g.Until) {
				return nil, invalid
			}
			p.Grants[i].By, p.Grants[i].Reason = "team:"+id, p.Name
		}
		p.ID = id
		if p.Members == nil {
			p.Members = []string{}
		}
		if p.Grants == nil {
			p.Grants = []platform.Grant{}
		}
		return func(*pb.ChangeRecord) { d.teams[id] = &p }, nil
	case protocol.SchemaTeamRemove:
		if d.teams[id] == nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		return func(*pb.ChangeRecord) { delete(d.teams, id) }, nil
	}
	return nil, invalid
}

func (d *Policies) TeamGrants(member string) []platform.Grant {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []platform.Grant
	for _, id := range slices.Sorted(maps.Keys(d.teams)) {
		if t := d.teams[id]; slices.Contains(t.Members, member) {
			out = append(out, t.Grants...)
		}
	}
	return out
}

func (d *Policies) activePolicies() []platform.AuthorizationPolicy {
	d.mu.Lock()
	defer d.mu.Unlock()
	today := time.Now().UTC().Format(time.DateOnly)
	var out []platform.AuthorizationPolicy
	for _, id := range slices.Sorted(maps.Keys(d.policies)) {
		p := d.policies[id]
		if (p.From != "" && today < p.From) || (p.Until != "" && today >= p.Until) {
			continue
		}
		where := maps.Clone(p.Where)
		out = append(out, platform.AuthorizationPolicy{ID: p.ID, Effect: p.Effect, Permission: p.Permission, When: func(r platform.AuthorizationInput) bool {
			for k, v := range where {
				if r.Attributes[k] != v {
					return false
				}
			}
			return true
		}})
	}
	return out
}

func (d *Policies) applyAccess() {
	if d.host == nil {
		return
	}
	for _, a := range d.host.Apps() {
		a.Manifest().Actions.UsePolicies(d.activePolicies)
	}
	for _, r := range d.roles {
		if app, _ := d.resolveActionsOwner(r.App); app != nil {
			app.Manifest().Actions.DefineRole(r.ID, r.Actions)
		}
	}
}

func (d *Policies) Access() platform.AccessConfig {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := platform.AccessConfig{Roles: []platform.CustomRole{}, Policies: []platform.PolicyRecord{}, Teams: []platform.Team{}}
	for _, id := range slices.Sorted(maps.Keys(d.roles)) {
		out.Roles = append(out.Roles, *d.roles[id])
	}
	for _, id := range slices.Sorted(maps.Keys(d.markings)) {
		out.Markings = append(out.Markings, *d.markings[id])
	}
	for _, id := range slices.Sorted(maps.Keys(d.policies)) {
		out.Policies = append(out.Policies, *d.policies[id])
	}
	for _, id := range slices.Sorted(maps.Keys(d.teams)) {
		out.Teams = append(out.Teams, *d.teams[id])
	}
	return out
}

var projectRoles = []string{protocol.ProjectOwnerRole, protocol.ProjectEditorRole, protocol.ProjectViewerRole, protocol.ProjectDiscovererRole}

func (d *Policies) decideProject(c platform.Caller, s *pb.Submission, members []string) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	id := s.GetTarget().GetId()
	var p struct {
		Title     string                   `json:"title"`
		Approvals int                      `json:"approvals"`
		Members   []platform.ProjectMember `json:"members"`
	}
	if id == "" || json.Unmarshal(s.GetPayload(), &p) != nil || p.Title == "" || d.host == nil || p.Approvals < 0 || p.Approvals > 16 {
		return nil, invalid
	}
	seen := map[string]bool{}
	owners := 0
	for _, e := range p.Members {
		if e.Member == "" || seen[e.Member] || !slices.Contains(projectRoles, e.Role) || !slices.Contains(members, e.Member) {
			return nil, invalid
		}
		if _, err := time.Parse(time.DateOnly, e.Until); e.Until != "" && err != nil {
			return nil, invalid
		}
		seen[e.Member] = true
		if e.Role == protocol.ProjectOwnerRole {
			owners++
		}
	}
	if !protocol.ProjectManager(c.Member, d.projectRole(c.ID, id)) {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Only the project's owners, builders and administrators manage its access")
	}
	if owners == 0 {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A project keeps at least one owner")
	}
	return func(*pb.ChangeRecord) {
		next := &platform.BuildProject{Title: p.Title, Members: p.Members, Approvals: max(1, p.Approvals)}
		next.ID, next.Changed = id, platform.Stamp{At: time.Now().UTC()}
		if prior := d.projects[id]; prior != nil {
			next.Created, next.Revision = prior.Created, prior.Revision+1
		}
		d.projects[id] = next
	}, nil
}

func (d *Policies) ProjectViews() []platform.BuildProject {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []platform.BuildProject{}
	for _, p := range d.projects {
		out = append(out, *p)
	}
	return out
}

func (d *Policies) ProjectRole(member, project string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.projectRole(member, project)
}

func (d *Policies) projectRole(member, project string) string {
	p := d.projects[project]
	if p == nil || p.Archived {
		return ""
	}
	today := time.Now().UTC().Format(time.DateOnly)
	for _, e := range p.Members {
		if e.Member == member && (e.Until == "" || today < e.Until) {
			return e.Role
		}
	}
	return ""
}

func (d *Policies) ProjectGrants(member string, agent bool) []platform.Grant {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []platform.Grant
	today := time.Now().UTC().Format(time.DateOnly)
	if agent {
		return out
	}
	for _, id := range slices.Sorted(maps.Keys(d.projects)) {
		p := d.projects[id]
		if p.Archived {
			continue
		}
		for _, e := range p.Members {
			if e.Member == member && slices.Contains(projectRoles, e.Role) && (e.Until == "" || today < e.Until) {
				role := e.Role
				if role == protocol.ProjectOwnerRole || role == protocol.ProjectEditorRole {
					role = "builder"
				}
				out = append(out, platform.Grant{App: "build", Role: role, By: "project:" + id, Reason: p.Title})
				break
			}
		}
	}
	return out
}

func (d *Policies) ApplyAccess() { d.mu.Lock(); defer d.mu.Unlock(); d.applyAccess() }

func (d *Policies) AccessFingerprint() uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	today := time.Now().UTC().Format(time.DateOnly)
	if !d.dirty && d.fingerprint != 0 && d.fingerprintDay == today {
		return d.fingerprint
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(today))
	_, _ = h.Write([]byte{0})
	put := func(tag string, v any) {
		_, _ = h.Write([]byte(tag))
		raw, _ := json.Marshal(v)
		_, _ = h.Write(raw)
		_, _ = h.Write([]byte{0})
	}
	for _, id := range slices.Sorted(maps.Keys(d.roles)) {
		put("r:"+id, d.roles[id])
	}
	for _, id := range slices.Sorted(maps.Keys(d.policies)) {
		put("p:"+id, d.policies[id])
	}
	for _, id := range slices.Sorted(maps.Keys(d.teams)) {
		put("t:"+id, d.teams[id])
	}
	for _, id := range slices.Sorted(maps.Keys(d.projects)) {
		put("j:"+id, d.projects[id])
	}
	for _, id := range slices.Sorted(maps.Keys(d.markings)) {
		put("m:"+id, d.markings[id])
	}
	d.fingerprint = h.Sum64() | 1
	d.fingerprintDay = today
	d.dirty = false
	return d.fingerprint
}

func (d *Policies) HasMemberPolicies() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.policies {
		if p != nil && p.Where["member"] != "" {
			return true
		}
	}
	return false
}
