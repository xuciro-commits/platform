package control

import (
	"encoding/json"
	"maps"
	pb "platformkernel/gen/platform/kernel/v1alpha1"

	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/security/internal/avatarref"
	"slices"
	"strings"
	"time"
)

func (d *Console) currentMember(m *platform.Member) platform.Member {
	return d.currentMemberAt(m, time.Now())
}

func (d *Console) currentMemberAt(m *platform.Member, now time.Time) platform.Member {
	out := clone(m)
	if p := d.profiles.Get(m.ID); p != nil {
		out.Language, out.Timezone = p.Language, p.Timezone
	}
	if out.Timezone == "" {
		out.Timezone = d.tenantDefault(SettingTimezone)
	}
	today := out.Today(now)
	if out.Status == platform.MemberInvited && out.Invitation == nil && !d.lastSeen[out.ID].IsZero() {
		out.Status = ""
	}
	if !out.Active() {
		out.Grants, out.Roles = nil, map[string]string{}
		return out
	}
	d.migrateGrants(&out)
	out.Grants = append(slices.Clone(out.Grants), d.ConsolePolicies.TeamGrants(out.ID)...)
	out.Grants = append(out.Grants, d.ConsolePolicies.ProjectGrants(out.ID, out.Agent)...)
	out.Markings, out.Declassifications = d.ConsolePolicies.MarkingClearances(out.ID)
	for _, level := range platform.Markings[1:] {
		if platform.MarkingCleared(out, level) && !slices.Contains(out.Markings, level) {
			out.Markings = append(out.Markings, level)
		}
	}
	slices.Sort(out.Markings)
	d.deriveRoles(&out, today)
	out.Grants = slices.DeleteFunc(slices.Clone(out.Grants), func(g platform.Grant) bool { return !g.Active(today) })
	return out
}

func (d *Console) migrateGrants(m *platform.Member) {
	if len(m.Grants) > 0 {
		return
	}
	for _, app := range slices.Sorted(maps.Keys(m.Roles)) {
		m.Grants = append(m.Grants, platform.Grant{App: app, Role: m.Roles[app]})
	}
}

func (d *Console) deriveRoles(m *platform.Member, today string) {
	active := slices.DeleteFunc(slices.Clone(m.Grants), func(g platform.Grant) bool { return !g.Active(today) })
	previous := m.Roles
	m.Roles = map[string]string{}
	for _, g := range active {
		if m.Roles[g.App] == "" {
			if role := previous[g.App]; slices.ContainsFunc(active, func(held platform.Grant) bool { return held.App == g.App && held.Role == role }) {
				m.Roles[g.App] = role
			} else {
				m.Roles[g.App] = d.primaryRole(g.App, active)
			}
		}
	}
}

func (d *Console) primaryRole(app string, grants []platform.Grant) string {
	held := func(role string) bool {
		return slices.ContainsFunc(grants, func(g platform.Grant) bool { return g.App == app && g.Role == role })
	}
	if d.host != nil {
		for _, role := range runtimeprotocol.ApplicationRoles(d.host.App, app) {
			if held(role) {
				return role
			}
		}
	}
	for _, g := range grants {
		if g.App == app {
			return g.Role
		}
	}
	return ""
}

func (d *Console) MemberByID(id string) (platform.Member, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	member := d.members.Get(id)
	if member == nil {
		return platform.Member{}, false
	}
	return d.currentMember(member), true
}

func (d *Console) MemberDisplayName(id string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if profile := d.profiles.Get(id); profile != nil {
		return profile.DisplayName
	}
	return ""
}

func (d *Console) memberDirectory() []runtimeprotocol.MemberOption {
	d.mu.Lock()
	defer d.mu.Unlock()
	options := []runtimeprotocol.MemberOption{}
	for _, member := range d.members.All() {
		if profile := d.profiles.Get(member.ID); member.Active() && !member.Agent && profile != nil && profile.DisplayName != "" {
			avatar := profile.Avatar
			if avatar == "" {
				avatar = avatarref.Default(member.ID)
			}
			options = append(options, runtimeprotocol.MemberOption{ID: member.ID, Name: profile.DisplayName, Avatar: avatar})
		}
	}
	slices.SortFunc(options, func(a, b runtimeprotocol.MemberOption) int {
		if byName := strings.Compare(a.Name, b.Name); byName != 0 {
			return byName
		}
		return strings.Compare(a.ID, b.ID)
	})
	return options
}

func (d *Console) AgentMembers() []platform.Member {
	d.mu.Lock()
	defer d.mu.Unlock()
	var members []platform.Member
	for _, member := range d.members.All() {
		if member.Agent && member.Status != platform.MemberLeft {
			members = append(members, d.currentMember(member))
		}
	}
	slices.SortFunc(members, func(a, b platform.Member) int { return strings.Compare(a.ID, b.ID) })
	return members
}

func (d *Console) Ready() error {
	d.ConsolePolicies.ApplyAccess()
	return nil
}

var _ IdentityOwner = (*Console)(nil)

var _ platform.CompositionReady = (*Console)(nil)

func (d *Console) AttachConsole(h runtimeprotocol.ConsoleHost) {
	d.host = h
	d.ConsolePackages.Attach(h)
	d.ConsolePolicies.Attach(h)
}

func (d *Console) AttachOwner(bindings runtimeprotocol.OwnerBindings) {
	d.AttachConsole(bindings.Console)
}

func (d *Console) MemberCount() int { d.mu.Lock(); defer d.mu.Unlock(); return d.members.Len() }

func (d *Console) NewSimulationIdentity(tenant string, members []platform.Member) platform.Service {
	members = append(slices.Clone(members), CandidateTestMember(tenant))
	seats := make([]runtimeprotocol.Seat, 0, len(members))
	for _, member := range members {
		member.Tenant = tenant
		member.Roles = maps.Clone(member.Roles)
		seats = append(seats, runtimeprotocol.Seat{Subjects: []string{member.ID}, Member: member})
	}
	return NewConsole(tenant, d.authorities, d.newOwners, seats...)
}

func (d *Console) UnitGrantUsage(unit, until string) []platform.UnitGrantUsage {
	uses := map[string]bool{}
	d.mu.Lock()
	for _, member := range d.members.All() {
		grants := slices.Clone(member.Grants)
		if member.Active() {
			grants = append(grants, d.currentMember(member).Grants...)
		}
		for _, grant := range grants {
			if grant.Unit == unit {
				uses[member.ID] = uses[member.ID] || member.Active() && (grant.Until == "" || grant.Until > until)
			}
		}
	}
	for _, team := range d.ConsolePolicies.Access().Teams {
		for _, grant := range team.Grants {
			if grant.Unit == unit {
				uses["team:"+team.ID] = uses["team:"+team.ID] || grant.Until == "" || grant.Until > until
			}
		}
	}
	d.mu.Unlock()
	for _, record := range d.authority.RecordsFor(d.tenant) {
		submission := record.GetSubmission()
		if submission.GetSchema().GetName() == runtimeprotocol.SchemaTeamSave {
			var team platform.Team
			if json.Unmarshal(submission.GetPayload(), &team) == nil && slices.ContainsFunc(team.Grants, func(grant platform.Grant) bool { return grant.Unit == unit }) {
				id := "team:" + submission.GetTarget().GetId()
				if _, exists := uses[id]; !exists {
					uses[id] = false
				}
			}
		}
		if submission.GetSchema().GetName() != SchemaGrant {
			continue
		}
		var grant platform.Grant
		if json.Unmarshal(submission.GetPayload(), &grant) == nil && grant.Unit == unit {
			member := submission.GetTarget().GetId()
			if _, exists := uses[member]; !exists {
				uses[member] = false
			}
		}
	}
	result := make([]platform.UnitGrantUsage, 0, len(uses))
	for member, current := range uses {
		result = append(result, platform.UnitGrantUsage{Member: member, Current: current})
	}
	slices.SortFunc(result, func(a, b platform.UnitGrantUsage) int { return strings.Compare(a.Member, b.Member) })
	return result
}

const (
	ProfileType         = "platform.profile"
	SchemaProfileUpdate = "platform.profile.update"
)

func profileActions() []platform.Action {
	return []platform.Action{
		{Schema: SchemaProfileUpdate, Target: ProfileType, Capability: "account", Title: "Update profile",
			Description: "Change how the platform addresses you and behaves for you: name, contact, language, timezone, formats, notifications and where the workspace opens. Only the fields sent change; an empty value returns to the tenant's default. Administrators change anyone's.",
			Payload: []platform.Field{
				{Name: "displayName", Type: "string"}, {Name: "givenName", Type: "string"}, {Name: "familyName", Type: "string"},
				{Name: "title", Type: "string", Description: "Job title"}, {Name: "pronouns", Type: "string"},
				{Name: "email", Type: "string", Description: "Where notifications are mailed"}, {Name: "phone", Type: "string"},
				{Name: "avatar", Type: "string", Description: "Avatar reference (default/01..12 or sha256:...)"},
				{Name: "language", Type: "string", Description: "A language the tenant speaks, such as zh-CN"},
				{Name: "timezone", Type: "string", Description: "IANA timezone, such as Asia/Shanghai"},
				{Name: "dateFormat", Type: "string", Description: "ymd, dmy or mdy"}, {Name: "numberFormat", Type: "string", Description: "1,234.56 or 1.234,56 or 1 234,56"},
				{Name: "weekStart", Type: "string", Description: "monday, sunday or saturday"},
				{Name: "inApp", Type: "boolean", Description: "Notify in the workspace"}, {Name: "mail", Type: "boolean", Description: "Notify by mail"},
				{Name: "digest", Type: "string", Description: "instant, hourly or daily"},
				{Name: "quietFrom", Type: "string", Description: "HH:MM: no mail from"}, {Name: "quietTo", Type: "string", Description: "HH:MM: until"},
				{Name: "statusText", Type: "string", Description: "Personal presence status text"},
				{Name: "statusTone", Type: "string", Choices: []string{"neutral", "info", "warning"}, Description: "Status indicator tone"},
				{Name: "statusUntil", Type: "datetime", Description: "RFC 3339 status expiration timestamp"},
				{Name: "homePage", Type: "string", Description: "The app the workspace opens on"},
				{Name: "theme", Type: "string", Description: "system, light or dark"},
				{Name: "styleTheme", Type: "string", Choices: []string{"neutral", "stone", "matcha", "butter", "chocolate", "gothic", "y2k"}, Description: "Interface palette and typography preset"},
				{Name: "accentTone", Type: "string", Choices: []string{"theme", "indigo", "blue", "violet", "teal", "rose", "slate"}, Description: "Accent highlight override"},
				{Name: "density", Type: "string", Description: "comfortable or compact"},
				{Name: "railExpanded", Type: "boolean", Description: "Whether the primary app rail is expanded"},
				{Name: "sidebarCollapsed", Type: "boolean", Description: "Whether the secondary navigation sidebar is collapsed"},
				{Name: "sidebarWidth", Type: "integer", Description: "Secondary navigation sidebar width in pixels (200..440)"},
			}, Roles: []string{platform.AnyMember}},
	}
}

const (
	SettingName           = "name"
	SettingLegalName      = "legalName"
	SettingCountry        = "country"
	SettingTimezone       = "timezone"
	SettingDateFormat     = "dateFormat"
	SettingNumberFormat   = "numberFormat"
	SettingWeekStart      = "weekStart"
	SettingFiscalStart    = "fiscalYearStart"
	SettingDomains        = "signInDomains"
	SettingMFA            = "mfaRequired"
	SettingSessionHours   = "sessionHours"
	SettingDigest         = "digest"
	SettingLogLevel       = "logLevel"
	SettingLogRequests    = "logRequests"
	SettingLogRetention   = "logRetentionDays"
	SettingLogQuota       = "logQuotaMiB"
	SettingLogDebugUntil  = "logDebugUntil"
	SettingLogDebugReason = "logDebugReason"
)

func tenantSettings() []platform.Setting {
	return []platform.Setting{
		{Name: SettingName, Title: "Organisation name", Type: "text", Description: "How the tenant is shown to its members and in documents it sends."},
		{Name: "enterpriseRoot", Title: "Representative organization", Type: "text", Description: "The enterprise organization representing this tenant; no name or role is copied."},
		{Name: SettingLegalName, Title: "Legal name", Type: "text", Description: "The registered name, for documents that need it."},
		{Name: SettingCountry, Title: "Country", Type: "text", Description: "ISO 3166-1 alpha-2, such as CN or DE."},
		{Name: SettingLanguage, Title: "Default language", Type: "text", Default: "",
			Description: "The language members read until they choose their own, such as zh-CN; empty: what each browser asks for, else English."},
		{Name: SettingTimezone, Title: "Timezone", Type: "text", Default: "UTC", Description: "IANA timezone the tenant keeps its days in, such as Asia/Shanghai; members may choose their own."},
		{Name: SettingCurrency, Title: "Currency", Type: "text", Default: "EUR",
			Description: "The tenant's currency (ISO 4217): the default of every amount people enter, and the currency the books are kept in."},
		{Name: SettingDateFormat, Title: "Date format", Type: "choice", Default: "ymd", Choices: []string{"ymd", "dmy", "mdy"}, Description: "How dates are shown: 2026-10-06, 06.10.2026 or 10/06/2026."},
		{Name: SettingNumberFormat, Title: "Number format", Type: "choice", Default: "1,234.56", Choices: []string{"1,234.56", "1.234,56", "1 234,56"}},
		{Name: SettingWeekStart, Title: "Week starts on", Type: "choice", Default: "monday", Choices: []string{"monday", "sunday", "saturday"}},
		{Name: SettingFiscalStart, Title: "Fiscal year starts", Type: "text", Default: "01-01", Description: "MM-DD of the first day of the fiscal year."},
		{Name: SettingDomains, Title: "Sign-in domains", Type: "text", Description: "Comma-separated mail domains whose people become members on first sign-in, holding nothing until granted; empty: invitation only."},
		{Name: SettingMFA, Title: "Require a second factor", Type: "boolean", Default: "false", Description: "Every sign-in must carry the identity provider's word that a second factor was used (amr); a host whose provider does not say admits none."},
		{Name: SettingSessionHours, Title: "Session length (hours)", Type: "integer", Default: "12", Description: "How long a sign-in lasts on this host before the identity provider is asked again; 0: as long as the credential."},
		{Name: SettingDigest, Title: "Mail digest", Type: "choice", Default: "instant", Choices: []string{"instant", "hourly", "daily"}, Description: "How notifications are mailed until a member chooses."},
		{Name: SettingLogLevel, Title: "Log level", Type: "choice", Default: "info", Choices: []string{"info", "warn", "error"}, Description: "The lowest severity written for this tenant. Debug is available only through a temporary window."},
		{Name: SettingLogRequests, Title: "Request log sample (%)", Type: "integer", Default: "10", Description: "The percentage of successful requests written; failures and requests at or over one second are always written."},
		{Name: SettingLogRetention, Title: "Log retention (days)", Type: "integer", Default: "30", Description: "How long operational logs are retained, from 0 to 3650 days; 0 stops new logs without deleting existing logs."},
		{Name: SettingLogQuota, Title: "Daily log quota (MiB)", Type: "integer", Default: "5120", Description: "The maximum operational-log volume a tenant may write in a UTC day; lower-priority events are discarded first."},
		{Name: SettingLogDebugUntil, Title: "Temporary debug until", Type: "text", Default: "", Description: "RFC 3339 instant no more than 30 minutes ahead; empty leaves debug off."},
		{Name: SettingLogDebugReason, Title: "Temporary debug reason", Type: "text", Default: "", Description: "Why debug capture is temporarily widened; recorded for audit."},
		{Name: runtimeprotocol.SettingPackageDirectory, Title: "Package directory", Type: "boolean", Default: "false", Description: "Accept listing applications here and serve approved versions to package libraries."},
	}
}

func (d *Console) TenantRecord() runtimeprotocol.TenantRecord {
	h := d.host
	out := runtimeprotocol.TenantRecord{ID: d.tenant, Settings: map[string]string{}, Apps: []string{}, Status: "active"}
	if h == nil {
		return out
	}
	for _, s := range tenantSettings() {
		out.Settings[s.Name] = h.ConsoleSetting(s.Name)
	}
	out.Name = out.Settings[SettingName]
	if out.Name == "" {
		out.Name = d.tenant
	}
	out.Apps = append(out.Apps, h.AppIDs()...)
	for _, project := range d.ConsolePolicies.ProjectViews() {
		if !project.Archived {
			title := project.Title
			if title == "" {
				title = project.ID
			}
			out.Projects = append(out.Projects, runtimeprotocol.ProjectSummary{ID: project.ID, Title: title})
		}
	}
	slices.SortFunc(out.Projects, func(a, b runtimeprotocol.ProjectSummary) int { return strings.Compare(a.ID, b.ID) })
	d.mu.Lock()
	out.Members = d.members.Len()
	d.mu.Unlock()
	if h.TenantSuspended() {
		out.Status = "suspended"
	}
	return out
}

func (d *Console) tenantDefault(name string) string {
	if d.host == nil {
		return ""
	}
	return d.host.ConsoleSetting(name)
}

type defaults map[string]string

func (d *Console) defaults() defaults {
	out := defaults{}
	for _, name := range []string{SettingLanguage, SettingTimezone, SettingDateFormat, SettingNumberFormat, SettingWeekStart, SettingDigest} {
		out[name] = d.tenantDefault(name)
	}
	return out
}

func (d *Console) account(member string, def defaults) runtimeprotocol.Account {
	out := runtimeprotocol.Account{Profile: runtimeprotocol.Profile{Member: member}}
	if m := d.members.Get(member); m != nil {
		out.Language = m.Language
	}
	if p := d.profiles.Get(member); p != nil {
		out.Profile = *p
	}
	out.LastSeen = d.lastSeen[member]
	or := func(own, setting string) string {
		if own != "" {
			return own
		}
		return def[setting]
	}
	out.Effective.Language = or(out.Language, SettingLanguage)
	out.Effective.Timezone = or(out.Timezone, SettingTimezone)
	out.Effective.DateFormat = or(out.DateFormat, SettingDateFormat)
	out.Effective.NumberFormat = or(out.NumberFormat, SettingNumberFormat)
	out.Effective.WeekStart = or(out.WeekStart, SettingWeekStart)
	out.Effective.Digest = or(out.Digest, SettingDigest)
	for subject, id := range d.subjects.All() {
		if id == member {
			out.Subjects = append(out.Subjects, subject)
		}
	}
	slices.Sort(out.Subjects)
	if out.Subjects == nil {
		out.Subjects = []string{}
	}
	out.Effective.Email = out.Email
	if out.Effective.Email == "" {
		out.Effective.Email = d.addressLocked(member)
	}
	out.Effective.Avatar = out.Avatar
	if out.Effective.Avatar == "" {
		out.Effective.Avatar = avatarref.Default(member)
	}
	return out
}

func (d *Console) Account(member string) runtimeprotocol.Account {
	def := d.defaults()
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.account(member, def)
}

func (d *Console) Location(member string) *time.Location {
	a := d.Account(member)
	if loc, err := time.LoadLocation(a.Effective.Timezone); err == nil && a.Effective.Timezone != "" {
		return loc
	}
	return time.UTC
}

func (d *Console) decideProfile(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	id := s.GetTarget().GetId()
	if d.members.Get(id) == nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	if c.ID != id && !c.Holds(PlatformApp, Admin) && !c.Replaying {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(s.GetPayload(), &fields) != nil {
		return nil, invalid
	}
	var p runtimeprotocol.Profile
	if json.Unmarshal(s.GetPayload(), &p) != nil {
		return nil, invalid
	}
	if !c.Replaying {
		oneOf := func(v string, choices ...string) bool { return v == "" || slices.Contains(choices, v) }
		switch {
		case p.Language != "" && p.Language != "en" && (d.host == nil || !slices.Contains(d.host.Languages(), p.Language)):
			return nil, invalid
		case p.Timezone != "" && !validZone(p.Timezone):
			return nil, invalid
		case !oneOf(p.DateFormat, "ymd", "dmy", "mdy"), !oneOf(p.NumberFormat, "1,234.56", "1.234,56", "1 234,56"),
			!oneOf(p.WeekStart, "monday", "sunday", "saturday"), !oneOf(p.Digest, "instant", "hourly", "daily"),
			!oneOf(p.Theme, "system", "light", "dark"), !oneOf(p.StyleTheme, "neutral", "stone", "matcha", "butter", "chocolate", "gothic", "y2k"),
			!oneOf(p.AccentTone, "theme", "indigo", "blue", "violet", "teal", "rose", "slate"),
			!oneOf(p.Density, "comfortable", "compact"), p.SidebarWidth != 0 && (p.SidebarWidth < 200 || p.SidebarWidth > 440),
			!oneOf(p.StatusTone, "neutral", "info", "warning"), len([]rune(p.StatusText)) > 80:
			return nil, invalid
		case !validClock(p.QuietFrom) || !validClock(p.QuietTo):
			return nil, invalid
		case p.Email != "" && !strings.Contains(p.Email, "@"):
			return nil, invalid
		case !avatarref.Valid(p.Avatar):
			return nil, invalid
		}
	}
	return func(*pb.ChangeRecord) {
		cur := d.profiles.Get(id)
		if cur == nil {
			cur = &runtimeprotocol.Profile{Member: id, Language: d.members.Get(id).Language}
			d.setProfile(id, cur)
		}
		set := func(name string, dst *string, v string) {
			if _, ok := fields[name]; ok {
				*dst = v
			}
		}
		set("displayName", &cur.DisplayName, p.DisplayName)
		set("givenName", &cur.GivenName, p.GivenName)
		set("familyName", &cur.FamilyName, p.FamilyName)
		set("title", &cur.Title, p.Title)
		set("pronouns", &cur.Pronouns, p.Pronouns)
		set("email", &cur.Email, p.Email)
		set("phone", &cur.Phone, p.Phone)
		set("avatar", &cur.Avatar, p.Avatar)
		set("language", &cur.Language, p.Language)
		set("timezone", &cur.Timezone, p.Timezone)
		set("dateFormat", &cur.DateFormat, p.DateFormat)
		set("numberFormat", &cur.NumberFormat, p.NumberFormat)
		set("weekStart", &cur.WeekStart, p.WeekStart)
		set("digest", &cur.Digest, p.Digest)
		set("quietFrom", &cur.QuietFrom, p.QuietFrom)
		set("quietTo", &cur.QuietTo, p.QuietTo)
		set("statusText", &cur.StatusText, strings.TrimSpace(p.StatusText))
		set("statusTone", &cur.StatusTone, p.StatusTone)
		if rawUntil, hasUntil := fields["statusUntil"]; hasUntil {
			var strUntil string
			if json.Unmarshal(rawUntil, &strUntil) == nil && strings.TrimSpace(strUntil) == "" {
				cur.StatusUntil = time.Time{}
			} else {
				cur.StatusUntil = p.StatusUntil.UTC()
			}
		}
		set("homePage", &cur.HomePage, p.HomePage)
		set("theme", &cur.Theme, p.Theme)
		set("styleTheme", &cur.StyleTheme, p.StyleTheme)
		set("accentTone", &cur.AccentTone, p.AccentTone)
		set("density", &cur.Density, p.Density)
		if _, ok := fields["railExpanded"]; ok {
			cur.RailExpanded = p.RailExpanded
		}
		if _, ok := fields["sidebarCollapsed"]; ok {
			cur.SidebarCollapsed = p.SidebarCollapsed
		}
		if _, ok := fields["sidebarWidth"]; ok {
			cur.SidebarWidth = p.SidebarWidth
		}
		if _, ok := fields["inApp"]; ok {
			cur.InApp = p.InApp
		}
		if _, ok := fields["mail"]; ok {
			cur.Mail = p.Mail
		}
	}, nil
}

func validZone(name string) bool {
	if name == "" || name == "Local" {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

func validClock(v string) bool {
	if v == "" {
		return true
	}
	_, err := time.Parse("15:04", v)
	return err == nil
}

func (d *Console) SeenMember(member string, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.members.Get(member) == nil {
		return
	}
	if now.Sub(d.lastSeen[member]) >= time.Minute {
		d.rememberSeen(member, now)
	}
}

func (d *Console) rememberSeen(key string, now time.Time) {
	if d.lastSeenShared {
		d.lastSeen = maps.Clone(d.lastSeen)
		d.lastSeenShared = false
	}
	d.lastSeen[key] = now
}

func (d *Console) Reach(member string) runtimeprotocol.Reach {
	a := d.Account(member)
	out := runtimeprotocol.Reach{InApp: true, Mail: true, Address: a.Effective.Email, Language: d.Language(member), Digest: a.Effective.Digest,
		QuietFrom: a.QuietFrom, QuietTo: a.QuietTo, Location: d.Location(member)}
	if a.InApp != nil {
		out.InApp = *a.InApp
	}
	if a.Mail != nil {
		out.Mail = *a.Mail
	}
	return out
}

func (d *Console) decideDelegate(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	var p struct{ App, Until, Reason string }
	to := d.members.Get(s.GetTarget().GetId())
	if json.Unmarshal(s.GetPayload(), &p) != nil || to == nil || to.ID == c.ID || d.host == nil || runtimeprotocol.ApplicationRoles(d.host.App, p.App) == nil {
		return nil, invalid
	}
	if _, err := time.Parse(time.DateOnly, p.Until); err != nil || p.Until <= c.Today(time.Now()) {
		return nil, invalid
	}
	roles := c.RolesIn(p.App)
	if len(roles) == 0 {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "{member} holds no role in {app}, so may not {action}", c.ID, p.App, "delegate")
	}
	return func(r *pb.ChangeRecord) {
		d.migrateGrants(to)
		for _, role := range roles {
			to.Grants = slices.DeleteFunc(to.Grants, func(g platform.Grant) bool { return g.App == p.App && g.Role == role && g.By == c.ID })
			to.Grants = append(to.Grants, platform.Grant{App: p.App, Role: role, Until: p.Until, By: c.ID, Reason: strings.TrimSpace("delegated " + p.Reason), At: r.GetRecordedTime().AsTime()})
		}
		d.deriveRoles(to, d.currentMember(to).Today(time.Now()))
	}, nil
}

func (d *Console) decideUndelegate(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	var p struct{ App string }
	to := d.members.Get(s.GetTarget().GetId())
	if json.Unmarshal(s.GetPayload(), &p) != nil || to == nil || p.App == "" {
		return nil, invalid
	}
	admin := c.Holds(PlatformApp, Admin)
	hasOwn := slices.ContainsFunc(to.Grants, func(g platform.Grant) bool {
		return g.App == p.App && (g.By == c.ID || admin && strings.HasPrefix(g.Reason, "delegated"))
	})
	if !hasOwn {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
	}
	return func(*pb.ChangeRecord) {
		d.migrateGrants(to)
		to.Grants = slices.DeleteFunc(to.Grants, func(g platform.Grant) bool {
			return g.App == p.App && (g.By == c.ID || admin && g.By != "" && strings.HasPrefix(g.Reason, "delegated"))
		})
		d.deriveRoles(to, d.currentMember(to).Today(time.Now()))
	}, nil
}

func (d *Console) ProjectAccess(m platform.Member, project string) runtimeprotocol.ProjectAccessView {
	out := runtimeprotocol.ProjectAccessView{Members: []platform.ProjectMember{}, Manage: runtimeprotocol.ProjectManager(m, d.ConsolePolicies.ProjectRole(m.ID, project))}
	for _, p := range d.ConsolePolicies.ProjectViews() {
		if p.ID == project && !p.Archived {
			out.Members = slices.Clone(p.Members)
			out.Approvals = max(1, p.Approvals)
		}
	}
	listed := map[string]bool{}
	for _, e := range out.Members {
		listed[e.Member] = true
	}
	def := d.defaults()
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, member := range d.members.All() {
		if !listed[member.ID] && (!out.Manage || member.Agent || !member.Active()) {
			continue
		}
		profile := d.account(member.ID, def).Profile
		name := profile.DisplayName
		if name == "" {
			name = profile.Email
		}
		if name == "" {
			name = member.ID
		}
		avatar := profile.Avatar
		if avatar == "" {
			avatar = avatarref.Default(member.ID)
		}
		out.People = append(out.People, runtimeprotocol.ProjectPerson{ID: member.ID, Name: name, Avatar: avatar})
	}
	slices.SortFunc(out.People, func(a, b runtimeprotocol.ProjectPerson) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func JoinSubmission(d runtimeprotocol.IdentitySessions, tenant, subject string, principal func() string) (*pb.Submission, *platform.Error) {
	if _, known := d.MemberBySubject(subject); known {
		return nil, nil
	}
	if !d.JoinableSubject(subject) || !d.JoinsSubject(subject) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	payload, _ := json.Marshal(map[string]string{"subject": subject})
	return &pb.Submission{TenantId: tenant, PrincipalId: principal(), Authority: PlatformApp, IdempotencyKey: "join:" + subject, Target: &pb.EntityRef{Type: MemberType, Id: d.JoinID(subject)}, Schema: &pb.SchemaRef{Name: SchemaJoin, Version: 1}, Payload: payload}, nil
}

func InvitationSubmission(d runtimeprotocol.IdentitySessions, tenant, subject string, principal func() string) (*pb.Submission, *platform.Error) {
	member, ok := d.MemberBySubject(subject)
	if !ok || member.Invitation == nil || member.Invitation.State != "pending" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The invitation is not available.")
	}
	payload, _ := json.Marshal(map[string]string{"subject": subject})
	return &pb.Submission{TenantId: tenant, PrincipalId: principal(), Authority: PlatformApp, IdempotencyKey: "invite-accept:" + member.ID, Target: &pb.EntityRef{Type: MemberType, Id: member.ID}, Schema: &pb.SchemaRef{Name: SchemaInviteAccept, Version: 1}, Payload: payload}, nil
}

func (d *Console) hasActiveAdministrator(now time.Time) bool {
	for _, m := range d.members.All() {
		if d.currentMemberAt(m, now).Holds(PlatformApp, Admin) {
			return true
		}
	}
	return false
}

func (d *Console) lastAdministratorAt(member *platform.Member, now time.Time) bool {
	if member == nil || !d.currentMemberAt(member, now).Holds(PlatformApp, Admin) {
		return false
	}
	for id, other := range d.members.All() {
		if id != member.ID && d.currentMemberAt(other, now).Holds(PlatformApp, Admin) {
			return false
		}
	}
	return true
}

func (d *Console) checkTeamAdminRetention(s *pb.Submission, now time.Time) *platform.Error {
	if !d.hasActiveAdministrator(now) {
		return nil
	}
	state := d.ConsolePolicies.SnapshotState()
	teams := maps.Clone(state.Teams)
	if teams == nil {
		teams = map[string]*platform.Team{}
	}
	id := s.GetTarget().GetId()
	switch s.GetSchema().GetName() {
	case runtimeprotocol.SchemaTeamRemove:
		delete(teams, id)
	case runtimeprotocol.SchemaTeamSave:
		var team platform.Team
		if json.Unmarshal(s.GetPayload(), &team) != nil {
			return nil
		}
		team.ID = id
		teams[id] = &team
	default:
		return nil
	}
	for _, m := range d.members.All() {
		if m == nil || !m.Active() {
			continue
		}
		cp := clone(m)
		if prof := d.profiles.Get(cp.ID); prof != nil {
			cp.Timezone = prof.Timezone
		}
		if cp.Timezone == "" {
			cp.Timezone = d.tenantDefault(SettingTimezone)
		}
		today := cp.Today(now)
		d.migrateGrants(&cp)
		for _, tid := range slices.Sorted(maps.Keys(teams)) {
			if tm := teams[tid]; tm != nil && slices.Contains(tm.Members, cp.ID) {
				cp.Grants = append(cp.Grants, tm.Grants...)
			}
		}
		cp.Grants = append(cp.Grants, d.ConsolePolicies.ProjectGrants(cp.ID, cp.Agent)...)
		d.deriveRoles(&cp, today)
		if cp.Holds(PlatformApp, Admin) {
			return nil
		}
	}
	return platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "A workspace must retain an administrator.")
}

func (d *Console) MessageDirectory(now time.Time) []runtimeprotocol.MessageMemberEntry {
	def := d.defaults()
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]runtimeprotocol.MessageMemberEntry, 0, d.members.Len())
	for _, member := range d.members.All() {
		if member == nil || (!member.Active() && !(member.Agent && member.Status != platform.MemberLeft)) {
			continue
		}
		acc := d.account(member.ID, def)
		name := acc.DisplayName
		if name == "" {
			name = acc.Email
		}
		if name == "" {
			name = member.ID
		}
		statusText, statusTone, statusUntil := acc.Profile.ActiveStatus(now)
		loc := time.UTC
		if parsedLoc, err := time.LoadLocation(acc.Effective.Timezone); err == nil && acc.Effective.Timezone != "" {
			loc = parsedLoc
		}
		reach := runtimeprotocol.Reach{QuietFrom: acc.QuietFrom, QuietTo: acc.QuietTo, Location: loc}
		lastSeen := d.lastSeen[member.ID]
		out = append(out, runtimeprotocol.MessageMemberEntry{
			ID:          member.ID,
			Name:        name,
			Avatar:      acc.Effective.Avatar,
			Agent:       member.Agent,
			Online:      member.Agent || (!lastSeen.IsZero() && now.Sub(lastSeen) <= 5*time.Minute),
			StatusText:  statusText,
			StatusTone:  statusTone,
			StatusUntil: statusUntil,
			QuietActive: reach.InQuietHours(now),
		})
	}
	slices.SortFunc(out, func(a, b runtimeprotocol.MessageMemberEntry) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}
