package control

import (
	"encoding/json"
	"fmt"
	"maps"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	PlatformApp     = "platform"
	MemberType      = "platform.member"
	SchemaAdd       = "platform.member.add"
	SchemaGrant     = "platform.member.grant"
	SchemaRevoke    = "platform.member.revoke"
	SettingLanguage = "language"
	SettingCurrency = "currency"
	Admin           = "admin"
)

func Memberships(seats []runtimeprotocol.Seat) []platform.Membership {
	var out []platform.Membership
	for _, s := range seats {
		for _, m := range s.Units {
			m.Party = "member:" + s.ID
			out = append(out, m)
		}
	}
	return out
}

type Owners struct {
	Policies runtimeprotocol.ConsolePolicies
	Packages runtimeprotocol.ConsolePackages
	Actions  []platform.Action
}

type IdentityOwner interface {
	InitialSeats() []runtimeprotocol.Seat
	PackageState() runtimeprotocol.PackageState
	AccessFingerprint() uint64
	HasMemberPolicies() bool
	PackageViews() []runtimeprotocol.PackageView
	PackageViewFor(string, string) (*runtimeprotocol.PackageView, error)
	ReviewViews(string, string) ([]runtimeprotocol.PackageView, *runtimeprotocol.PackageView)
	LifecycleImpact(platform.Caller, string, []platform.ReleaseAsset) (platform.PackageLifecycleImpact, error)
	platform.IdentityDirectory
	runtimeprotocol.IdentityProfile
	runtimeprotocol.IdentitySessions
	runtimeprotocol.HostIdentities
	runtimeprotocol.IdentityRecovery
	runtimeprotocol.IdentityCounts
	runtimeprotocol.Credentials
	runtimeprotocol.ProjectAccess
}

type Console struct {
	newOwners func(string) Owners
	mu        sync.Mutex
	*Credentials
	tenant               string
	initialSeats         []runtimeprotocol.Seat
	members              shardedMap[*platform.Member]
	subjects             shardedMap[string]
	profiles             shardedMap[*runtimeprotocol.Profile]
	membersJSON          cowJSONChunks
	subjectsJSON         cowJSONChunks
	profilesJSON         cowJSONChunks
	dirtyMembers         map[string]struct{}
	dirtySubjects        map[string]struct{}
	dirtyProfiles        map[string]struct{}
	deltaMembers         map[string]struct{}
	deltaSubjects        map[string]struct{}
	deltaProfiles        map[string]struct{}
	deltaBaseDigest      string
	nonDirectoryDirty    bool
	then                 func()
	tokens               map[string]*Token
	tokensShared         bool
	inviteLinks          map[string]*InviteLink
	inviteLinksShared    bool
	minted               map[string]bool
	accessRequests       map[string]*AccessRequest
	accessRequestsShared bool
	lastSeen             map[string]time.Time
	lastSeenShared       bool
	acceptedState        json.RawMessage
	acceptedDigest       string
	acceptedValid        bool
	prevAcceptedState    json.RawMessage
	prevAcceptedDigest   string
	lastRawState         json.RawMessage
	lastRawDigest        string
	sessions             sessionTable
	runtimeprotocol.ConsolePolicies
	runtimeprotocol.ConsolePackages
	authority   platform.Authority
	authorities platform.Authorities
	host        runtimeprotocol.ConsoleHost
}

func ConsoleActions(ownerActions []platform.Action) *platform.Catalog {
	admin := []string{Admin}
	app := platform.Field{Name: "app", Type: "string", Required: true, Description: "App ID"}
	actions := []platform.Action{
		{Schema: SchemaAdd, Target: MemberType, Capability: "members", Title: "Add member",
			Description: "Add a member who signs in as a subject: user:<email> for a person, client:<id> for a service or AI agent.",
			Payload: []platform.Field{{Name: "subject", Type: "string", Required: true, Description: "user:<email> or client:<id>"},
				{Name: "agent", Type: "boolean", Description: "An AI agent: its irreversible effects wait for a person's approval"}}, Roles: admin},
		{Schema: SchemaGrant, Target: MemberType, Capability: "members", Title: "Grant role",
			Description: "Give a member a role in an app, alongside the roles held there; optionally within a unit and until a day.",
			Payload: []platform.Field{app, {Name: "role", Type: "string", Required: true, Description: "A role the app defines"},
				{Name: "unit", Type: "string", Description: "Only within this unit of the enterprise"},
				{Name: "structure", Type: "string", Description: "The structure the unit belongs to"},
				{Name: "from", Type: "string", Description: "Holds from this day (YYYY-MM-DD)"},
				{Name: "until", Type: "string", Description: "Holds until this day, exclusive (YYYY-MM-DD)"},
				{Name: "reason", Type: "string", Description: "Why"}}, Roles: admin},
		{Schema: SchemaRevoke, Target: MemberType, Capability: "members", Title: "Revoke role",
			Description: "Remove a member's role in an app: one role, or every role held there.",
			Payload: []platform.Field{app, {Name: "role", Type: "string", Description: "Only this role; every role when empty"},
				{Name: "unit", Type: "string", Description: "Only the grant within this unit"},
				{Name: "by", Type: "string", Description: "Only the grant from this source"}}, Roles: admin},
	}
	actions = append(actions, profileActions()...)
	actions = append(actions, lifecycleActions()...)
	actions = append(actions, inviteLinkActions()...)
	actions = append(actions, operationsActions()...)
	actions = append(actions, wordsActions()...)
	actions = append(actions, effectActions()...)
	actions = append(actions, operationActions()...)
	actions = append(actions, ownerActions...)
	actions = append(actions, AccessRequestActions()...)
	actions = append(actions, CredentialActions()...)
	return platform.NewCatalog(actions...)
}

func newBlankConsole(tenant string, authorities platform.Authorities, newOwners func(string) Owners) (*Console, Owners) {
	owners := newOwners(tenant)
	return &Console{tenant: tenant, newOwners: newOwners,
		ConsolePolicies: owners.Policies,
		tokens:          map[string]*Token{}, inviteLinks: map[string]*InviteLink{}, minted: map[string]bool{}, accessRequests: map[string]*AccessRequest{}, lastSeen: map[string]time.Time{}, sessions: sessionTable{seen: map[string]map[string]*runtimeprotocol.Session{}, revoked: map[string]bool{}},
		ConsolePackages: owners.Packages,
		Credentials:     NewCredentials(tenant),
		authorities:     authorities}, owners
}

func cloneSeats(seats []runtimeprotocol.Seat) []runtimeprotocol.Seat {
	out := make([]runtimeprotocol.Seat, len(seats))
	for i, s := range seats {
		m := s.Member
		m.Roles = maps.Clone(m.Roles)
		m.Grants = slices.Clone(m.Grants)
		m.Scopes = slices.Clone(m.Scopes)
		out[i] = runtimeprotocol.Seat{Subjects: slices.Clone(s.Subjects), Member: m}
	}
	return out
}

func (d *Console) PackageState() runtimeprotocol.PackageState {
	return d.ConsolePackages.SnapshotState()
}

func (d *Console) InitialSeats() []runtimeprotocol.Seat {
	d.mu.Lock()
	defer d.mu.Unlock()
	return cloneSeats(d.initialSeats)
}

func NewConsole(tenant string, authorities platform.Authorities, newOwners func(string) Owners, seats ...runtimeprotocol.Seat) *Console {
	d, owners := newBlankConsole(tenant, authorities, newOwners)
	d.initialSeats = cloneSeats(seats)
	d.authority = authorities(tenant, PlatformApp, ConsoleActions(owners.Actions), MemberType, ProfileType, platform.MarkingType, runtimeprotocol.RoleType, runtimeprotocol.PolicyType, runtimeprotocol.TeamType, TokenType, InviteLinkType, runtimeprotocol.ProjectType, AccessRequestType, runtimeprotocol.PackageType, runtimeprotocol.PackageListingType, CredentialType, ConnectorType, SettingType, WorkType, NotificationType, ProtocolType, EndpointType, EffectType, OperationType, TranslationType)
	initMembers := make(map[string]*platform.Member, len(seats))
	initSubjects := make(map[string]string, len(seats))
	for _, s := range seats {
		m := clone(&s.Member)
		m.Tenant = tenant
		if m.Roles == nil {
			m.Roles = map[string]string{}
		}
		initMembers[m.ID] = &m
		for _, subject := range s.Subjects {
			initSubjects[subject] = m.ID
		}
	}
	_ = d.resetDirectoryLocked(initMembers, initSubjects, nil)
	return d
}

func (d *Console) Identities() []runtimeprotocol.LoginIdentity {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []runtimeprotocol.LoginIdentity{}
	for subject, id := range d.subjects.All() {
		if m := d.members.Get(id); m != nil && m.Status != platform.MemberLeft {
			out = append(out, runtimeprotocol.LoginIdentity{Token: subject, Tenant: d.tenant, Member: id, Roles: d.currentMember(m).Roles})
		}
	}
	slices.SortFunc(out, func(a, b runtimeprotocol.LoginIdentity) int { return strings.Compare(a.Token, b.Token) })
	return out
}

type consoleState struct {
	PackageSources   map[string]runtimeprotocol.PackageSource     `json:"packageSources,omitempty"`
	PackageLibraries map[string]runtimeprotocol.PackageLibrary    `json:"packageLibraries,omitempty"`
	FlowClosures     map[string][]string                          `json:"flowClosures,omitempty"`
	Credentials      map[string]runtimeprotocol.CredentialState   `json:"credentials,omitempty"`
	Members          map[string]*platform.Member                  `json:"members"`
	Subjects         map[string]string                            `json:"subjects"`
	Profiles         map[string]*runtimeprotocol.Profile          `json:"profiles,omitempty"`
	Projects         map[string]*platform.BuildProject            `json:"projects,omitempty"`
	Packages         map[string]*runtimeprotocol.InstalledPackage `json:"packages,omitempty"`
	Markings         map[string]*platform.Marking                 `json:"markings,omitempty"`
	Roles            map[string]*platform.CustomRole              `json:"roles,omitempty"`
	Policies         map[string]*platform.PolicyRecord            `json:"policies,omitempty"`
	Teams            map[string]*platform.Team                    `json:"teams,omitempty"`
	Tokens           map[string]*Token                            `json:"tokens,omitempty"`
	InviteLinks      map[string]*InviteLink                       `json:"inviteLinks,omitempty"`
	AccessRequests   map[string]*AccessRequest                    `json:"accessRequests,omitempty"`
}

func (d *Console) state() consoleState {
	policies, packages := d.ConsolePolicies.SnapshotState(), d.ConsolePackages.SnapshotState()
	var profiles map[string]*runtimeprotocol.Profile
	if d.profiles.Len() > 0 {
		profiles = d.profiles.ToMap(cloneProfilePtr)
	}
	return consoleState{Credentials: d.Credentials.SnapshotState(), Members: d.members.ToMap(cloneMemberPtr), Subjects: d.subjects.ToMap(nil), Profiles: profiles, Projects: policies.Projects, Packages: packages.Packages, PackageSources: packages.Sources, PackageLibraries: packages.Libraries, FlowClosures: packages.FlowClosures, Markings: policies.Markings, Roles: policies.Roles, Policies: policies.Policies, Teams: policies.Teams, Tokens: cloneTokensMap(d.tokens), InviteLinks: cloneInviteLinksMap(d.inviteLinks), AccessRequests: cloneAccessRequestsMap(d.accessRequests)}
}

func (d *Console) HasRetainedFlowClosure(ref platform.AssetRef, version int, dependencies string) bool {
	return d.ConsolePackages.HasRetainedFlowClosure(ref, version, dependencies)
}

func RetainedFlowClosure(private map[string]platform.Service, current platform.Service, checkObj func() bool, ref platform.AssetRef, version int, dependencies string) bool {
	if private != nil {
		if c, _ := private[PlatformApp].(*Console); c != nil {
			return c.HasRetainedFlowClosure(ref, version, dependencies) || checkObj()
		}
	}
	if c, _ := current.(*Console); c != nil && c.HasRetainedFlowClosure(ref, version, dependencies) {
		return true
	}
	return checkObj()
}

func (d *Console) SnapshotFormat() string { return "platform.console.v1" }

func (d *Console) Snapshot() (json.RawMessage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.authority.SnapshotWith(d.state())
}

func (d *Console) Restore(raw json.RawMessage) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	var s consoleState
	if err := d.authority.RestoreWith(raw, &s); err != nil {
		return err
	}
	if err := d.resetDirectoryLocked(s.Members, s.Subjects, s.Profiles); err != nil {
		return err
	}
	d.acceptedState, d.prevAcceptedState, d.lastRawState = nil, nil, nil
	d.acceptedDigest, d.prevAcceptedDigest, d.lastRawDigest = "", "", ""
	d.acceptedValid = false
	d.restoreAccess(s)
	return nil
}

func (d *Console) restoreAccess(s consoleState) {
	d.ConsolePackages.Restore(runtimeprotocol.PackageState{Packages: s.Packages, Sources: s.PackageSources, Libraries: s.PackageLibraries, FlowClosures: s.FlowClosures})
	d.Credentials.Restore(s.Credentials)
	d.ConsolePolicies.Restore(platform.AuthorizationState{Markings: s.Markings, Projects: s.Projects, Roles: s.Roles, Policies: s.Policies, Teams: s.Teams})
	d.tokens, d.inviteLinks = s.Tokens, s.InviteLinks
	if d.tokens == nil {
		d.tokens = map[string]*Token{}
	}
	if d.inviteLinks == nil {
		d.inviteLinks = map[string]*InviteLink{}
	}
	d.accessRequests = s.AccessRequests
	if d.accessRequests == nil {
		d.accessRequests = map[string]*AccessRequest{}
	}
	d.tokensShared, d.inviteLinksShared, d.accessRequestsShared = false, false, false
}

func (d *Console) MemberBySubject(subject string) (platform.Member, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	m := d.members.Get(d.subjects.Get(subject))
	if m == nil || m.Status == platform.MemberLeft {
		return platform.Member{}, false
	}
	return d.currentMember(m), true
}

func (d *Console) Holding(app, role string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for id, m := range d.members.All() {
		if d.currentMember(m).Holds(app, role) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func (d *Console) addressLocked(member string) string {
	if m := d.members.Get(member); m != nil && m.Status == platform.MemberLeft {
		return ""
	}
	var out []string
	for subject, id := range d.subjects.All() {
		if email, ok := strings.CutPrefix(subject, "user:"); ok && id == member {
			out = append(out, email)
		}
	}
	slices.Sort(out)
	if len(out) == 0 {
		return ""
	}
	return out[0]
}

func clone(m *platform.Member) platform.Member {
	out := *m
	out.Roles = maps.Clone(m.Roles)
	out.Grants = slices.Clone(m.Grants)
	out.Scopes = slices.Clone(m.Scopes)
	out.Markings = slices.Clone(m.Markings)
	out.Declassifications = slices.Clone(m.Declassifications)
	if m.Invitation != nil {
		inv := *m.Invitation
		out.Invitation = &inv
	}
	return out
}

var (
	consoleRoles       = []string{Admin, runtimeprotocol.Auditor, "confidential", "restricted"}
	consoleReads       = []string{"members", "member-directory", "tenant", "account", "audit", "deliveries", "work", "connectors", "settings", "notifications", "endpoints", "effects", "health", "personal-reads", "permissions", "access", "access-requests", "packages", "contributions", "credentials", "markings", "support-grants"}
	consoleReadSources = map[string]string{"members": "record", "member-directory": "record", "tenant": "record", "account": "record", "audit": "record", "deliveries": "record", "connectors": "record", "settings": "record", "endpoints": "record", "health": "record", "personal-reads": "record", "permissions": "record", "access": "record", "access-requests": "record", "packages": "record", "credentials": "record", "contributions": "record", "markings": "record", "support-grants": "record"}
	consoleEveryone    = []string{"notifications", "member-directory", "tenant", "account", "markings", "access-requests"}
	consoleInputs      = map[string]bool{"heartbeat": false}
	consoleSettings    = tenantSettings()
)

func (d *Console) Manifest() platform.Manifest {
	return platform.Manifest{ID: PlatformApp, Title: platform.BuiltinManifestTitle(PlatformApp), Version: "1", Actions: d.authority.Catalog(), Roles: consoleRoles,
		Entities:    []platform.RecordType{d.ConsolePackages.ListingType()},
		Reads:       consoleReads,
		ReadSources: consoleReadSources,
		Everyone:    consoleEveryone, Inputs: consoleInputs,
		Settings: consoleSettings}
}

func (d *Console) Declarations() []*pb.AuthorityDeclaration { return d.authority.Declarations() }

func (d *Console) Authority() platform.Authority { return d.authority }

func (d *Console) Fork(authority platform.Authority) (platform.Service, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.hasPendingDeltaLocked() {
		if _, err := d.computeAcceptedDigestLocked(); err != nil {
			return nil, err
		}
	} else if err := d.syncJSONChunksLocked(); err != nil {
		return nil, err
	}
	credentials := d.Credentials.SnapshotState()
	var forkedPolicies runtimeprotocol.ConsolePolicies
	if fp, ok := d.ConsolePolicies.(interface {
		ForkPolicies() runtimeprotocol.ConsolePolicies
	}); ok {
		forkedPolicies = fp.ForkPolicies()
	} else {
		policies := d.ConsolePolicies.SnapshotState()
		owners := d.newOwners(d.tenant)
		forkedPolicies = owners.Policies
		forkedPolicies.Restore(policies)
		forkedPolicies.Attach(d.host)
	}
	fork := &Console{
		tenant:          d.tenant,
		newOwners:       d.newOwners,
		initialSeats:    d.initialSeats,
		authority:       authority,
		authorities:     d.authorities,
		host:            d.host,
		ConsolePolicies: forkedPolicies,
		ConsolePackages: d.ConsolePackages.ForkPackages(),
		Credentials:     NewCredentials(d.tenant),
		sessions:        sessionTable{seen: map[string]map[string]*runtimeprotocol.Session{}, revoked: map[string]bool{}},
	}
	fork.members = d.members.Fork()
	fork.subjects = d.subjects.Fork()
	fork.profiles = d.profiles.Fork()
	fork.membersJSON = d.membersJSON
	fork.subjectsJSON = d.subjectsJSON
	fork.profilesJSON = d.profilesJSON
	if credentials != nil {
		fork.Credentials.Restore(credentials)
	}
	fork.tokens, fork.inviteLinks, fork.accessRequests = d.tokens, d.inviteLinks, d.accessRequests
	d.tokensShared, fork.tokensShared = true, true
	d.inviteLinksShared, fork.inviteLinksShared = true, true
	d.accessRequestsShared, fork.accessRequestsShared = true, true
	fork.acceptedState, fork.acceptedDigest, fork.acceptedValid = d.acceptedState, d.acceptedDigest, d.acceptedValid
	fork.prevAcceptedState, fork.prevAcceptedDigest = d.acceptedState, d.acceptedDigest
	if d.hasPendingDeltaLocked() {
		fork.deltaBaseDigest = d.deltaBaseDigest
		fork.nonDirectoryDirty = d.nonDirectoryDirty
		fork.deltaMembers = maps.Clone(d.deltaMembers)
		fork.deltaSubjects = maps.Clone(d.deltaSubjects)
		fork.deltaProfiles = maps.Clone(d.deltaProfiles)
	} else {
		fork.deltaBaseDigest = d.acceptedDigest
	}
	fork.minted, fork.lastSeen = maps.Clone(d.minted), d.lastSeen
	d.lastSeenShared, fork.lastSeenShared = true, true
	return fork, nil
}

func (d *Console) AcceptedState() (json.RawMessage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	raw, _, err := d.ensureAcceptedStateLocked()
	return raw, err
}

func (d *Console) CurrentAcceptedStateDigest() (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.computeAcceptedDigestLocked()
}

func (d *Console) AcceptedStateChange(before string) (json.RawMessage, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	afterDigest, err := d.computeAcceptedDigestLocked()
	if err != nil {
		return nil, false, err
	}
	if before == afterDigest {
		return nil, false, nil
	}
	if before == "" || d.deltaBaseDigest != before || (!d.nonDirectoryDirty && len(d.deltaMembers) == 0 && len(d.deltaSubjects) == 0 && len(d.deltaProfiles) == 0) {
		raw, _, err := d.ensureAcceptedStateLocked()
		return raw, true, err
	}
	delta := consoleStateDelta{
		After:  afterDigest,
		Before: before,
		Delta:  1,
		Tenant: d.tenant,
	}
	if d.nonDirectoryDirty {
		policies, packages := d.ConsolePolicies.SnapshotState(), d.ConsolePackages.SnapshotState()
		ac := &consoleNonDirectoryState{
			Credentials: d.Credentials.SnapshotState(), Projects: policies.Projects,
			Packages: packages.Packages, PackageSources: packages.Sources, PackageLibraries: packages.Libraries, FlowClosures: packages.FlowClosures,
			Markings: policies.Markings, Roles: policies.Roles, Policies: policies.Policies, Teams: policies.Teams,
		}
		if len(d.tokens) > 0 {
			ac.Tokens = cloneTokensMap(d.tokens)
		}
		if len(d.inviteLinks) > 0 {
			ac.InviteLinks = cloneInviteLinksMap(d.inviteLinks)
		}
		if len(d.accessRequests) > 0 {
			ac.AccessRequests = cloneAccessRequestsMap(d.accessRequests)
		}
		delta.Access = ac
	}
	if len(d.deltaMembers) > 0 {
		delta.Members = make(map[string]*platform.Member, len(d.deltaMembers))
		for id := range d.deltaMembers {
			if m := d.members.Get(id); m != nil {
				delta.Members[id] = cloneMemberPtr(m)
			}
		}
	}
	if len(d.deltaSubjects) > 0 {
		for s := range d.deltaSubjects {
			if id, ok := d.subjects.Has(s); ok {
				if delta.Subjects == nil {
					delta.Subjects = map[string]string{}
				}
				delta.Subjects[s] = id
			} else {
				delta.RemovedSubjects = append(delta.RemovedSubjects, s)
			}
		}
		slices.Sort(delta.RemovedSubjects)
	}
	if len(d.deltaProfiles) > 0 {
		delta.Profiles = make(map[string]*runtimeprotocol.Profile, len(d.deltaProfiles))
		for id := range d.deltaProfiles {
			if p := d.profiles.Get(id); p != nil {
				delta.Profiles[id] = cloneProfilePtr(p)
			}
		}
	}
	mRaw, err := json.Marshal(delta)
	if err != nil {
		return nil, false, err
	}
	canonDelta, err := runtimeprotocol.AppendCanonicalJSON(make([]byte, 0, len(mRaw)), mRaw)
	if err != nil {
		return nil, false, err
	}
	return canonDelta, true, nil
}

func (d *Console) AcceptedStateDigest(raw json.RawMessage) (string, error) {
	d.mu.Lock()
	if d.acceptedDigest != "" && bytesEqualNonEmpty(raw, d.acceptedState) {
		digest := d.acceptedDigest
		d.mu.Unlock()
		return digest, nil
	}
	if d.prevAcceptedDigest != "" && bytesEqualNonEmpty(raw, d.prevAcceptedState) {
		digest := d.prevAcceptedDigest
		d.mu.Unlock()
		return digest, nil
	}
	if d.lastRawDigest != "" && bytesEqualNonEmpty(raw, d.lastRawState) {
		digest := d.lastRawDigest
		d.mu.Unlock()
		return digest, nil
	}
	current := bytesEqualNonEmpty(raw, d.acceptedState)
	d.mu.Unlock()

	digest, err := runtimeprotocol.CanonicalDigest(raw)
	if err != nil {
		return "", err
	}
	d.mu.Lock()
	if current && bytesEqualNonEmpty(raw, d.acceptedState) {
		d.acceptedDigest = digest
	} else if len(raw) <= platform.AcceptedResultMaxBytes {
		d.lastRawState = slices.Clone(raw)
		d.lastRawDigest = digest
	}
	d.mu.Unlock()
	return digest, nil
}

func (d *Console) ValidateAcceptedState(raw json.RawMessage) error {
	d.mu.Lock()
	valid := d.acceptedValid && bytesEqualNonEmpty(raw, d.acceptedState)
	tenant := d.tenant
	d.mu.Unlock()
	if valid {
		return nil
	}
	if delta, isDelta, err := parseConsoleStateDelta(raw); err != nil {
		return err
	} else if isDelta {
		if delta.Tenant != tenant {
			return fmt.Errorf("accepted console delta tenant differs")
		}
		return nil
	}
	if digest, err := runtimeprotocol.CanonicalDigest(raw); err == nil {
		if _, hit := lookupVerifiedConsole(tenant, digest); hit {
			d.mu.Lock()
			if len(raw) <= platform.AcceptedResultMaxBytes {
				d.lastRawState = slices.Clone(raw)
				d.lastRawDigest = digest
			}
			d.mu.Unlock()
			return nil
		}
	}
	var state consoleState
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}
	if err := d.validateAcceptedState(state); err != nil {
		return err
	}
	d.mu.Lock()
	if bytesEqualNonEmpty(raw, d.acceptedState) {
		d.acceptedValid = true
	}
	d.mu.Unlock()
	return nil
}

func (d *Console) validateAcceptedState(state consoleState) error {
	if state.Members == nil || state.Subjects == nil {
		return fmt.Errorf("accepted directory is incomplete")
	}
	if err := runtimeprotocol.ValidateFlowClosures(state.FlowClosures); err != nil {
		return err
	}
	for digest, source := range state.PackageSources {
		if digest != source.Digest || !platform.ValidDigest(digest) || source.ID == "" || source.Version == "" || source.Origin == "" {
			return fmt.Errorf("accepted package source is incomplete")
		}
	}
	for id, member := range state.Members {
		if id == "" || member == nil || member.ID != id || member.Tenant != d.tenant || member.Roles == nil {
			return fmt.Errorf("accepted directory has invalid member %q", id)
		}
	}
	for subject, id := range state.Subjects {
		if subject == "" || state.Members[id] == nil {
			return fmt.Errorf("accepted directory has invalid subject %q", subject)
		}
	}
	for id, link := range state.InviteLinks {
		if id == "" || link == nil || link.ID != id || link.Change == "" || link.State == "" {
			return fmt.Errorf("accepted invite link %q is incomplete", id)
		}
	}
	for id, request := range state.AccessRequests {
		if id == "" || request == nil || request.ID != id || request.Requester == "" || request.State == "" {
			return fmt.Errorf("accepted access request %q is incomplete", id)
		}
	}
	return nil
}

func (d *Console) ApplyAcceptedState(raw json.RawMessage) error {
	if delta, isDelta, err := parseConsoleStateDelta(raw); err != nil {
		return err
	} else if isDelta {
		return d.applyAcceptedDelta(delta)
	}
	d.mu.Lock()
	tenant := d.tenant
	cachedDigest := ""
	if d.lastRawDigest != "" && bytesEqualNonEmpty(raw, d.lastRawState) {
		cachedDigest = d.lastRawDigest
	}
	d.mu.Unlock()

	digest := cachedDigest
	if digest == "" {
		digest, _ = runtimeprotocol.CanonicalDigest(raw)
	}
	if snap, hit := lookupVerifiedConsole(tenant, digest); hit {
		d.mu.Lock()
		defer d.mu.Unlock()
		now := time.Now()
		d.sessions.mu.Lock()
		sessionMembers := make([]string, 0, len(d.sessions.seen))
		for id := range d.sessions.seen {
			sessionMembers = append(sessionMembers, id)
		}
		d.sessions.mu.Unlock()
		for _, id := range sessionMembers {
			old := d.members.Get(id)
			next := snap.members.Get(id)
			if old != nil && next != nil && old.Status != next.Status && !next.Active() {
				d.endSessions(id, "", now)
			}
		}
		for id, token := range d.tokens {
			if snap.tokens[id] == nil {
				d.endSessions(token.Member, id, now)
			}
		}
		d.prevAcceptedState, d.prevAcceptedDigest = d.acceptedState, d.acceptedDigest
		d.members = snap.members.Fork()
		d.subjects = snap.subjects.Fork()
		d.profiles = snap.profiles.Fork()
		d.membersJSON = snap.membersJSON
		d.subjectsJSON = snap.subjectsJSON
		d.profilesJSON = snap.profilesJSON
		d.dirtyMembers, d.dirtySubjects, d.dirtyProfiles = nil, nil, nil
		d.deltaMembers, d.deltaSubjects, d.deltaProfiles = nil, nil, nil
		d.deltaBaseDigest = digest
		d.nonDirectoryDirty = false
		d.ConsolePackages.Restore(clonePkgState(snap.packages))
		d.Credentials.Restore(maps.Clone(snap.credentials))
		d.ConsolePolicies.Restore(cloneAuthzState(snap.policies))
		d.tokens = cloneTokensMap(snap.tokens)
		d.inviteLinks = cloneInviteLinksMap(snap.inviteLinks)
		d.accessRequests = cloneAccessRequestsMap(snap.accessReqs)
		d.tokensShared, d.inviteLinksShared, d.accessRequestsShared = false, false, false
		d.acceptedState = slices.Clone(raw)
		d.acceptedDigest = digest
		d.acceptedValid = true
		return nil
	}

	var state consoleState
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}
	if err := d.validateAcceptedState(state); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	for id, member := range state.Members {
		if old := d.members.Get(id); old != nil && old.Status != member.Status && !member.Active() {
			d.endSessions(id, "", now)
		}
	}
	for id, token := range d.tokens {
		if state.Tokens[id] == nil {
			d.endSessions(token.Member, id, now)
		}
	}
	if err := d.resetDirectoryLocked(state.Members, state.Subjects, state.Profiles); err != nil {
		return err
	}
	d.prevAcceptedState, d.prevAcceptedDigest = d.acceptedState, d.acceptedDigest
	if digest == "" {
		digest, _ = runtimeprotocol.CanonicalDigest(raw)
	}
	d.acceptedState = slices.Clone(raw)
	d.acceptedDigest = digest
	d.deltaBaseDigest = digest
	d.acceptedValid = true
	d.restoreAccess(state)
	return nil
}

func (d *Console) applyAcceptedDelta(delta consoleStateDelta) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if delta.Tenant != d.tenant {
		return fmt.Errorf("accepted console delta tenant differs")
	}
	curDigest, err := d.computeAcceptedDigestLocked()
	if err != nil {
		return err
	}
	if curDigest != delta.Before {
		return fmt.Errorf("accepted console delta predecessor differs")
	}
	for _, memberID := range delta.Subjects {
		if delta.Members[memberID] == nil && d.members.Get(memberID) == nil {
			return fmt.Errorf("accepted console delta subject references unknown member %q", memberID)
		}
	}
	now := time.Now()
	for id, next := range delta.Members {
		if old := d.members.Get(id); old != nil && old.Status != next.Status && !next.Active() {
			d.endSessions(id, "", now)
		}
	}
	if delta.Access != nil {
		for id, token := range d.tokens {
			if delta.Access.Tokens[id] == nil {
				d.endSessions(token.Member, id, now)
			}
		}
	}
	if snap, hit := lookupVerifiedConsole(d.tenant, delta.After); hit {
		d.prevAcceptedState, d.prevAcceptedDigest = d.acceptedState, d.acceptedDigest
		d.members = snap.members.Fork()
		d.subjects = snap.subjects.Fork()
		d.profiles = snap.profiles.Fork()
		d.membersJSON = snap.membersJSON
		d.subjectsJSON = snap.subjectsJSON
		d.profilesJSON = snap.profilesJSON
		d.dirtyMembers, d.dirtySubjects, d.dirtyProfiles = nil, nil, nil
		d.deltaMembers, d.deltaSubjects, d.deltaProfiles = nil, nil, nil
		d.nonDirectoryDirty = false
		if delta.Access != nil {
			d.ConsolePackages.Restore(clonePkgState(snap.packages))
			d.Credentials.Restore(maps.Clone(snap.credentials))
			d.ConsolePolicies.Restore(cloneAuthzState(snap.policies))
			d.tokens = cloneTokensMap(snap.tokens)
			d.inviteLinks = cloneInviteLinksMap(snap.inviteLinks)
			d.accessRequests = cloneAccessRequestsMap(snap.accessReqs)
			d.tokensShared, d.inviteLinksShared, d.accessRequestsShared = false, false, false
		}
		d.acceptedState = nil
		d.acceptedDigest = delta.After
		d.deltaBaseDigest = delta.After
		d.acceptedValid = true
		return nil
	}
	for id, m := range delta.Members {
		d.setMember(id, cloneMemberPtr(m))
	}
	for _, s := range delta.RemovedSubjects {
		if d.subjects.Delete(s) {
			d.invalidateStateLocked()
			if d.dirtySubjects == nil {
				d.dirtySubjects = map[string]struct{}{}
			}
			d.dirtySubjects[s] = struct{}{}
		}
	}
	for s, id := range delta.Subjects {
		d.setSubject(s, id)
	}
	for id, prof := range delta.Profiles {
		d.setProfile(id, cloneProfilePtr(prof))
	}
	if a := delta.Access; a != nil {
		d.invalidateStateLocked()
		d.restoreAccess(consoleState{
			Credentials: a.Credentials, Projects: a.Projects,
			Packages: a.Packages, PackageSources: a.PackageSources, PackageLibraries: a.PackageLibraries, FlowClosures: a.FlowClosures,
			Markings: a.Markings, Roles: a.Roles, Policies: a.Policies, Teams: a.Teams,
			Tokens: cloneTokensMap(a.Tokens), InviteLinks: cloneInviteLinksMap(a.InviteLinks), AccessRequests: cloneAccessRequestsMap(a.AccessRequests),
		})
	}
	nextDigest, err := d.computeAcceptedDigestLocked()
	if err != nil {
		return err
	}
	if nextDigest != delta.After {
		return fmt.Errorf("accepted console delta post-state digest differs: got %s want %s", nextDigest, delta.After)
	}
	d.acceptedState = nil
	d.acceptedDigest = nextDigest
	d.deltaMembers, d.deltaSubjects, d.deltaProfiles = nil, nil, nil
	d.deltaBaseDigest = nextDigest
	d.nonDirectoryDirty = false
	return nil
}

// detachMember is called under d.mu before preparing member mutations,
// including mutations nested inside access approval.
func (d *Console) detachMember(id string) {
	if member := d.members.Get(id); member != nil {
		cp := clone(member)
		d.setMember(id, &cp)
	}
}

func (d *Console) Submit(c platform.Caller, s *pb.Submission, now time.Time) (*pb.ChangeRecord, *platform.Error) {
	if s.GetTarget().GetType() == runtimeprotocol.PackageListingType {
		if record, refusal, ok := d.authority.Generated(c, s, now, nil, d.ConsolePackages.ListingType()); ok {
			return record, refusal
		}
	}
	return d.authority.Receive(c, s, now, nil, func() (func(*pb.ChangeRecord), *platform.Error) {
		declared, _ := d.authority.Catalog().Action(s.GetSchema().GetName())
		if declared.Target == OperationType {
			return d.decideOperation(c, s, now)
		}
		if declared.Target == MemberType || declared.Target == ProfileType || declared.Target == platform.MarkingType || declared.Target == runtimeprotocol.RoleType || declared.Target == runtimeprotocol.PolicyType || declared.Target == runtimeprotocol.TeamType || declared.Target == TokenType || declared.Target == InviteLinkType {
			d.mu.Lock()
			id := s.GetTarget().GetId()
			if declared.Target == MemberType {
				d.detachMember(id)
			}
			if declared.Target == ProfileType {
				d.detachProfile(id)
			}
			if declared.Target == TokenType {
				d.detachTokens()
			}
			if declared.Target == InviteLinkType {
				d.detachInviteLinks()
			}
			var apply func(*pb.ChangeRecord)
			var err *platform.Error
			switch {
			case declared.Target == ProfileType:
				apply, err = d.decideProfile(c, s)
			case declared.Target == TokenType:
				apply, err = d.decideToken(c, s)
			case declared.Target == InviteLinkType:
				apply, err = d.decideInviteLink(c, s)
			case declared.Target != MemberType:
				d.nonDirectoryDirty = true
				apply, err = d.ConsolePolicies.PrepareAccess(c, s, d.members.Keys())
				if apply != nil && !c.Replaying && declared.Target == runtimeprotocol.TeamType {
					if retainErr := d.checkTeamAdminRetention(s, now); retainErr != nil {
						apply, err = nil, retainErr
					}
				}
			case s.GetSchema().GetName() == runtimeprotocol.SchemaDelegate:
				apply, err = d.decideDelegate(c, s)
			case s.GetSchema().GetName() == runtimeprotocol.SchemaUndelegate:
				apply, err = d.decideUndelegate(c, s)
			case slices.Contains([]string{SchemaInvite, SchemaInviteSend, SchemaInviteAccept, SchemaInviteRevoke, SchemaInviteLinkAccept, SchemaJoin, SchemaMemberSuspend, SchemaMemberResume, SchemaOffboard}, s.GetSchema().GetName()):
				apply, err = d.decideLifecycle(c, s, now)
			default:
				apply, err = d.decideMember(c, s, now)
			}
			d.mu.Unlock()
			if apply == nil {
				return nil, err
			}
			return func(r *pb.ChangeRecord) {
				d.mu.Lock()
				d.invalidateStateLocked()
				apply(r)
				then := d.then
				d.then = nil
				d.mu.Unlock()
				if then != nil {
					then()
				}
			}, err
		}
		if declared.Target == CredentialType {
			apply, err := d.Credentials.Prepare(c, s, now)
			if apply == nil {
				return nil, err
			}
			return func(r *pb.ChangeRecord) {
				d.mu.Lock()
				defer d.mu.Unlock()
				d.nonDirectoryDirty = true
				d.invalidateStateLocked()
				apply(r)
			}, err
		}
		if declared.Target == runtimeprotocol.PackageListingType {
			return d.ConsolePackages.Prepare(c, s)
		}
		if declared.Target == runtimeprotocol.PackageType {
			apply, err := d.ConsolePackages.Prepare(c, s)
			if apply == nil {
				return nil, err
			}
			return func(r *pb.ChangeRecord) {
				d.mu.Lock()
				defer d.mu.Unlock()
				d.nonDirectoryDirty = true
				d.invalidateStateLocked()
				apply(r)
			}, err
		}
		if declared.Target == runtimeprotocol.ProjectType {
			d.mu.Lock()
			members := d.members.Keys()
			d.mu.Unlock()
			apply, err := d.ConsolePolicies.PrepareProject(c, s, members)
			if apply == nil {
				return nil, err
			}
			return func(r *pb.ChangeRecord) {
				d.mu.Lock()
				defer d.mu.Unlock()
				d.nonDirectoryDirty = true
				d.invalidateStateLocked()
				apply(r)
			}, err
		}
		if declared.Target == AccessRequestType {
			d.mu.Lock()
			d.detachAccessRequests()
			apply, after, err := d.decideAccessRequest(c, s, now)
			d.mu.Unlock()
			if apply == nil {
				return nil, err
			}
			return func(r *pb.ChangeRecord) {
				d.mu.Lock()
				d.invalidateStateLocked()
				apply(r)
				d.mu.Unlock()
				if after != nil {
					if failure := after(r); failure != nil {
						c.FailDecision(failure)
					}
				}
			}, err
		}
		if d.host == nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
		}
		return platform.ControlDecision(c, s, now)
	})
}

func (d *Console) decideMember(c platform.Caller, s *pb.Submission, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	var p struct {
		Subject, App, Role, Unit, Structure, From, Until, Reason, By string
		Agent                                                        bool
	}
	if json.Unmarshal(s.GetPayload(), &p) != nil {
		return nil, invalid
	}
	today := func(m *platform.Member) string { return d.currentMemberAt(m, now).Today(now) }
	id := s.GetTarget().GetId()
	m := d.members.Get(id)
	if s.GetSchema().GetName() == SchemaAdd {
		if !strings.HasPrefix(p.Subject, "user:") && !strings.HasPrefix(p.Subject, "client:") {
			return nil, invalid
		}
		bound := d.members.Get(d.subjects.Get(p.Subject))
		if m != nil || bound != nil && bound.Status != platform.MemberLeft {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
		return func(*pb.ChangeRecord) {
			d.setMember(id, &platform.Member{ID: id, Tenant: d.tenant, Roles: map[string]string{}, Agent: p.Agent})
			d.setSubject(p.Subject, id)
		}, nil
	}
	if m == nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	if s.GetSchema().GetName() == SchemaRevoke {
		if p.App == "" {
			return nil, invalid
		}
		if p.App == PlatformApp && d.lastAdministratorAt(m, now) {
			proposed := clone(m)
			d.migrateGrants(&proposed)
			proposed.Grants = slices.DeleteFunc(proposed.Grants, func(g platform.Grant) bool {
				return g.App == p.App && (p.Role == "" || g.Role == p.Role) && (p.Unit == "" || g.Unit == p.Unit) && (p.By == "" || g.By == p.By)
			})
			d.deriveRoles(&proposed, today(&proposed))
			if !d.currentMemberAt(&proposed, now).Holds(PlatformApp, Admin) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "A workspace must retain an administrator.")
			}
		}
		return func(*pb.ChangeRecord) {
			d.migrateGrants(m)
			m.Grants = slices.DeleteFunc(m.Grants, func(g platform.Grant) bool {
				return g.App == p.App && (p.Role == "" || g.Role == p.Role) && (p.Unit == "" || g.Unit == p.Unit) && (p.By == "" || g.By == p.By)
			})
			d.deriveRoles(m, today(m))
		}, nil
	}
	if d.host == nil {
		return nil, invalid
	}
	if roles := runtimeprotocol.ApplicationRoles(d.host.App, p.App); roles == nil {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Application {app} is not active in this tenant.", p.App)
	} else if !slices.Contains(roles, p.Role) {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Role {role} is not declared by application {app}. Publish its definitions before granting business roles.", p.Role, p.App)
	}
	if p.Unit != "" && p.Structure == "" {
		return nil, invalid
	}
	for _, day := range []string{p.From, p.Until} {
		if _, err := time.Parse(time.DateOnly, day); day != "" && err != nil {
			return nil, invalid
		}
	}
	if p.App == PlatformApp && p.Role == Admin && d.lastAdministratorAt(m, now) && !c.Replaying {
		proposed := clone(m)
		d.migrateGrants(&proposed)
		proposed.Grants = slices.DeleteFunc(proposed.Grants, func(g platform.Grant) bool { return g.App == p.App && g.Role == p.Role && g.Unit == p.Unit })
		proposed.Grants = append(proposed.Grants, platform.Grant{App: p.App, Role: p.Role, Unit: p.Unit, Structure: p.Structure, From: p.From, Until: p.Until, By: c.ID, Reason: p.Reason})
		d.deriveRoles(&proposed, today(&proposed))
		cur := d.currentMemberAt(&proposed, now)
		hasPerm := slices.ContainsFunc(cur.Grants, func(g platform.Grant) bool {
			return g.App == PlatformApp && g.Role == Admin && g.Unit == "" && g.Until == ""
		})
		if !cur.Holds(PlatformApp, Admin) || (p.Until != "" && !hasPerm) {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "A workspace must retain an administrator.")
		}
	}
	return func(r *pb.ChangeRecord) {
		d.migrateGrants(m)
		m.Grants = slices.DeleteFunc(m.Grants, func(g platform.Grant) bool { return g.App == p.App && g.Role == p.Role && g.Unit == p.Unit })
		m.Grants = append(m.Grants, platform.Grant{App: p.App, Role: p.Role, Unit: p.Unit, Structure: p.Structure,
			From: p.From, Until: p.Until, By: c.ID, Reason: p.Reason, At: r.GetRecordedTime().AsTime()})
		d.deriveRoles(m, today(m))
	}, nil
}

func (d *Console) Read(c platform.Caller, name string) (any, *platform.Error) {
	h := d.host
	if h != nil && name == "notifications" {
		return h.GovernanceRead(c, name)
	}
	if name == "contributions" {
		return d.Contributions(), nil
	}
	if name == "tenant" {
		return d.TenantRecord(), nil
	}
	if name == "account" {
		return d.Account(c.ID), nil
	}
	if name == "member-directory" {
		return d.memberDirectory(), nil
	}
	if name == "credentials" {
		if !c.Holds(PlatformApp, Admin) && !c.Holds("ai", "admin") {
			return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Credential metadata requires platform or AI administration")
		}
		return d.Credentials.Catalog(), nil
	}
	if name == "packages" && !c.Holds(PlatformApp, Admin) && !c.Holds(PlatformApp, runtimeprotocol.Auditor) && c.Member.InScope("build.app.create") && c.May("build", "build.app.create", []string{"builder"}).Allow {
		return d.ConsolePackages.BlueprintViews(), nil
	}
	if name == "markings" {
		markings := d.ConsolePolicies.MarkingViews()
		for i := range markings {
			markings[i].Cleared = slices.Contains(c.Member.Markings, markings[i].ID)
			if markings[i].Classification {
				markings[i].Cleared = platform.MarkingCleared(c.Member, markings[i].ID)
			}
			markings[i].CanDeclassify = c.Member.CanDeclassify([]string{markings[i].ID})
			markings[i].RID = runtimeprotocol.ResourceID(c.Tenant, platform.AssetRef{App: PlatformApp, Kind: "marking", Name: markings[i].ID})
			if !c.Holds(PlatformApp, Admin) && !c.Holds(PlatformApp, runtimeprotocol.Auditor) {
				markings[i].Members, markings[i].Teams, markings[i].Declassifiers, markings[i].DeclassifierTeams = nil, nil, nil, nil
			}
		}
		return markings, nil
	}
	if name == "access-requests" {
		return d.AccessRequests(c), nil
	}
	if h == nil || !c.Holds(PlatformApp, Admin) && (!c.Holds(PlatformApp, runtimeprotocol.Auditor) || !runtimeprotocol.AuditorMayRead(name)) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	switch name {
	case "audit", "deliveries", "work", "connectors", "settings", "endpoints", "effects", "health", "personal-reads", "permissions", "support-grants":
		return h.GovernanceRead(c, name)
	case "access":
		return d.Access(), nil
	case "packages":
		return d.PackageViews(), nil
	}
	def := d.defaults()
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []runtimeprotocol.MemberView{}
	subjectsByMember := map[string][]string{}
	for subject, id := range d.subjects.All() {
		subjectsByMember[id] = append(subjectsByMember[id], subject)
	}
	for _, m := range d.members.All() {
		current := d.currentMember(m)
		day := current.Today(time.Now())
		subs := slices.Clone(subjectsByMember[m.ID])
		slices.Sort(subs)
		if subs == nil {
			subs = []string{}
		}
		v := runtimeprotocol.MemberView{Member: current, Subjects: subs, Profile: d.account(m.ID, def).Profile}
		if m.Status == platform.MemberInvited && m.PendingInvitation() {
			v.Roles = maps.Clone(m.Roles)
			v.Grants = slices.Clone(m.Grants)
		}
		if m.Active() {
			all := append(slices.Clone(m.Grants), d.ConsolePolicies.TeamGrants(m.ID)...)
			for _, g := range all {
				if g.From > day && (g.Until == "" || g.From < g.Until) {
					v.ScheduledGrants = append(v.ScheduledGrants, g)
				} else if g.Until != "" && day >= g.Until {
					v.ExpiredGrants = append(v.ExpiredGrants, g)
				}
			}
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b runtimeprotocol.MemberView) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (d *Console) Input(c platform.Caller, name string, _ []byte, now time.Time) (any, *platform.Error) {
	if name != "heartbeat" || d.host == nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_UNKNOWN_SCHEMA}
	}
	return nil, d.host.ConnectorHeartbeat(c, now)
}

func (d *Console) Language(member string) string {
	d.mu.Lock()
	preferred := ""
	if p := d.profiles.Get(member); p != nil {
		preferred = p.Language
	} else if m := d.members.Get(member); m != nil {
		preferred = m.Language
	}
	d.mu.Unlock()
	if preferred != "" {
		return preferred
	}
	return d.tenantDefault(SettingLanguage)
}

const OperationType = "platform.operation"

const SchemaOperationCall = OperationType + ".call"

func operationActions() []platform.Action {
	return []platform.Action{{Schema: SchemaOperationCall, Target: OperationType, Capability: "compute", Title: "Call operation", Description: "Invoke a registered typed operation through its owner and accepted work.", Roles: []string{platform.AnyMember}, Payload: []platform.Field{{Name: "app", Type: "string", Required: true, Description: "The operation owner"}, {Name: "name", Type: "string", Required: true, Description: "The registered operation name"}, {Name: "version", Type: "integer", Description: "The retained owner version"}, {Name: "key", Type: "string", Required: true, Description: "The stable invocation key"}, {Name: "inputs", Type: "json", Required: true, Description: "The typed operation input"}, {Name: "sources", Type: "string[]", Description: "Protected source references"}}}}
}

func (d *Console) decideOperation(c platform.Caller, s *pb.Submission, _ time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	var q platform.OperationRequest
	if json.Unmarshal(s.GetPayload(), &q) != nil || q.Key != s.GetIdempotencyKey() || s.GetTarget().GetId() != q.Key || q.App == "" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Choose an operation and stable input key")
	}
	return func(r *pb.ChangeRecord) { _, _ = c.RequestOperation(r, q) }, nil
}

const (
	ConnectorType          = "platform.connector"
	SettingType            = "platform.setting"
	WorkType               = "platform.work"
	NotificationType       = "platform.notification"
	SchemaConnectorOn      = "platform.connector.enable"
	SchemaConnectorOff     = "platform.connector.disable"
	SchemaSettingSet       = "platform.setting.set"
	SchemaWorkRetry        = "platform.work.retry"
	SchemaNotificationRead = "platform.notification.read"
	ProtocolType           = "platform.protocol"
	SchemaProtocolBind     = "platform.protocol.bind"
)

func operationsActions() []platform.Action {
	admin := []string{Admin}
	return []platform.Action{
		{Schema: SchemaConnectorOn, Target: ConnectorType, Capability: "integrations", Title: "Enable connector",
			Description: "Accept the connector's deliveries again.", Payload: []platform.Field{}, Roles: admin},
		{Schema: SchemaConnectorOff, Target: ConnectorType, Capability: "integrations", Title: "Disable connector",
			Description: "Refuse the connector's deliveries until it is enabled; its cursor is kept.", Payload: []platform.Field{}, Roles: admin},
		{Schema: SchemaSettingSet, Target: SettingType, Capability: "settings", Title: "Change app setting",
			Description: "Set an app's setting (target <app>/<name>) to a value of its type.",
			Payload:     []platform.Field{{Name: "value", Type: "string", Description: "true/false, a whole number, one of the choices, or text; empty clears a text setting"}}, Roles: admin},
		{Schema: SchemaWorkRetry, Target: WorkType, Capability: "automation", Title: "Retry work",
			Description: "Queue a failed event delivery again, or run a scheduled job now.", Payload: []platform.Field{}, Roles: admin},
		{Schema: SchemaProtocolBind, Target: ProtocolType, Capability: "apps", Title: "Choose protocol provider",
			Description: "Send the tenant's new calls of a protocol (target <name>/<version>) to another app that provides it; what every provider holds stays readable. An empty provider unbinds it: a declared capability contract then has no implementation until one is chosen.",
			Payload:     []platform.Field{{Name: "provider", Type: "string", Description: "App ID of a provider; empty unbinds"}, {Name: "paused", Type: "boolean", Description: "Hold capability deliveries until resumed"}}, Roles: admin},
		{Schema: SchemaNotificationRead, Target: NotificationType, Capability: "notifications", Title: "Mark notification read",
			Description: "Mark one of your notifications as read.", Payload: []platform.Field{}, Roles: []string{platform.AnyMember}},
	}
}

const (
	BuildApp             = "build"
	TranslationType      = "platform.translation"
	SchemaTranslationSet = "platform.translation.set"
)

func wordsActions() []platform.Action {
	return []platform.Action{
		{Schema: SchemaTranslationSet, Target: TranslationType, Capability: "settings", Title: "Translate a text",
			Description: "Say a declaration text (an object type, field, state, action or application name the tenant defined, or any shipped one) in a language (target: the language tag, such as zh-CN). An empty translation removes the tenant's entry.",
			Payload: []platform.Field{
				{Name: "text", Type: "string", Required: true, Description: "The text as declared, in its source language"},
				{Name: "translation", Type: "string", Description: "What it reads as in the target language; empty removes"},
			}, Roles: []string{Admin}},
	}
}

const (
	EndpointType         = "platform.endpoint"
	EffectType           = "platform.effect"
	SchemaEndpointAdd    = "platform.endpoint.add"
	SchemaEndpointRemove = "platform.endpoint.remove"
	SchemaEffectRetry    = "platform.effect.retry"
	SchemaEffectDiscard  = "platform.effect.discard"
	SchemaEffectApprove  = "platform.effect.approve"
	SchemaEffectResolve  = "platform.effect.resolve"
	SchemaEffectSend     = "platform.effect.send"
)

func effectActions() []platform.Action {
	admin := []string{Admin}
	return []platform.Action{
		{Schema: SchemaEndpointAdd, Target: EndpointType, Capability: "integrations", Title: "Add endpoint",
			Description: "Send the chosen events and effects to a URL, signed with a named secret (Standard Webhooks); or mail the chosen apps' notifications to members through an SMTP server.",
			Payload: []platform.Field{{Name: "url", Type: "string", Required: true, Description: "https URL of the receiver"},
				{Name: "secret", Type: "string", Description: "Name of the signing secret in the secret store"},
				{Name: "events", Type: "string[]", Description: "Action schemas or <protocol id>#<event> to send as webhooks"},
				{Name: "effects", Type: "string[]", Description: "Effect kinds apps emit, <app>/<kind>, to send here"},
				{Name: "kind", Type: "string", Description: "webhook (default), email, or a2a (an external agent's A2A 1.0 JSON-RPC URL; the secret is its bearer token)"},
				{Name: "irreversible", Type: "boolean", Description: "What the receiver does cannot be recalled: effects agents cause wait for a person"},
				{Name: "from", Type: "string", Description: "email: the sender address"},
				{Name: "notifications", Type: "string[]", Description: "email: apps whose notifications are mailed to members"},
				{Name: "allowPrivate", Type: "boolean", Description: "Allow private addresses and plain http (inside the deployment only)"}}, Roles: admin},
		{Schema: SchemaEndpointRemove, Target: EndpointType, Capability: "integrations", Title: "Remove endpoint",
			Description: "Stop sending to the endpoint; what it has not received is discarded.", Payload: []platform.Field{}, Roles: admin},
		{Schema: SchemaEffectSend, Target: EffectType, Capability: "integrations", Title: "Send effect now",
			Description: "Send a scheduled effect without waiting for its due time.", Payload: []platform.Field{}, Roles: admin},
		{Schema: SchemaEffectRetry, Target: EffectType, Capability: "integrations", Title: "Retry effect",
			Description: "Send a failed or rejected effect again, with the same key.", Payload: []platform.Field{}, Roles: admin},
		{Schema: SchemaEffectResolve, Target: EffectType, Capability: "integrations", Title: "Resolve unknown delivery",
			Description: "Record checked external evidence before resolving an unknown outcome; the original effect is not sent again.", Roles: admin,
			Payload: []platform.Field{{Name: "outcome", Type: "string", Required: true, Choices: []string{"delivered", "rejected"}, Description: "Confirmed external result"}, {Name: "reason", Type: "string", Required: true, Description: "Evidence supporting the decision"}, {Name: "answer", Type: "json", Description: "Confirmed external answer"}}},
		{Schema: SchemaEffectDiscard, Target: EffectType, Capability: "integrations", Title: "Discard effect",
			Description: "Give up on an effect not yet delivered.", Payload: []platform.Field{}, Roles: admin},
		{Schema: SchemaEffectApprove, Target: EffectType, Capability: "integrations", Title: "Approve effect",
			Description: "Send an irreversible effect an AI agent caused; only a person may approve it.", Payload: []platform.Field{}, Roles: admin},
	}
}
