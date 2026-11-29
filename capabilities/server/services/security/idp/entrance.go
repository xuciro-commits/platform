package idp

import (
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/security/control"
	"slices"
	"strings"
	"time"
)

type WorkspaceIdentity struct {
	ID         string
	Owner      control.IdentityOwner
	Stopped    bool
	Deleted    bool
	DeletedAt  *time.Time
	GraceUntil *time.Time
}

type Entrance struct {
	Authenticate           Authenticate
	SecondFactor           Attest
	Now                    func() time.Time
	HostAdmins             map[string]bool
	SelfService, CanCreate bool
	Issuer                 string
	Workspaces             func() []WorkspaceIdentity
}

func (h Entrance) MatchInviteLink(token string) (string, string, protocol.InviteLinkPreview, bool) {
	now := h.Now()
	for _, ws := range h.Workspaces() {
		if ws.Stopped || ws.Owner == nil {
			continue
		}
		if linkID, preview, ok := ws.Owner.MatchInviteLink(token, now); ok {
			return ws.ID, linkID, preview, true
		}
	}
	return "", "", protocol.InviteLinkPreview{}, false
}

func (h Entrance) PreviewInviteLink(token string) (protocol.InviteLinkPreview, bool) {
	_, _, preview, ok := h.MatchInviteLink(token)
	return preview, ok
}

func (h Entrance) Entry(authorization string) (protocol.IdentityEntry, bool) {
	token, ok := strings.CutPrefix(authorization, "Bearer ")
	if !ok || token == "" || strings.HasPrefix(token, "pat_") || strings.HasPrefix(token, "dmcp_") || h.Authenticate == nil {
		return protocol.IdentityEntry{}, false
	}
	subject, ok := h.Authenticate(token)
	if !ok || subject == "" {
		return protocol.IdentityEntry{}, false
	}
	result := protocol.IdentityEntry{Subject: subject, Workspaces: []protocol.MeTenant{}, Invitations: []protocol.PendingWorkspace{}, CanCreate: h.CanCreate && (h.HostAdmins[subject] || h.SelfService && strings.HasPrefix(subject, "user:"))}
	for _, tenant := range h.Workspaces() {
		if tenant.Stopped {
			if tenant.Deleted && tenant.Owner != nil && tenant.GraceUntil != nil && h.Now().Before(*tenant.GraceUntil) && (!tenant.Owner.SecondFactorRequired() || h.SecondFactor != nil && h.SecondFactor(token)) && control.MayRestoreWorkspace(h.HostAdmins[subject], tenant.Owner, subject) {
				deletedAt := tenant.GraceUntil.Add(-control.WorkspaceGracePeriod)
				if tenant.DeletedAt != nil {
					deletedAt = *tenant.DeletedAt
				}
				result.Recoverable = append(result.Recoverable, protocol.RecoverableWorkspace{MeTenant: protocol.MeTenant{ID: tenant.ID, Name: tenant.Owner.TenantRecord().Name}, DeletedAt: deletedAt, GraceUntil: *tenant.GraceUntil})
			}
			continue
		}
		d := tenant.Owner
		if d == nil || d.SecondFactorRequired() && (h.SecondFactor == nil || !h.SecondFactor(token)) {
			continue
		}
		member, known := d.MemberBySubject(subject)
		if known && !member.Active() {
			if member.Status == platform.MemberInvited && member.Invitation != nil && member.Invitation.State == "pending" && h.Now().Before(member.Invitation.Expires) {
				result.Invitations = append(result.Invitations, protocol.PendingWorkspace{MeTenant: protocol.MeTenant{ID: tenant.ID, Name: d.TenantRecord().Name}, Expires: member.Invitation.Expires})
			}
			continue
		}
		if !known && (!d.JoinableSubject(subject) || !d.JoinsSubject(subject)) {
			continue
		}
		result.Workspaces = append(result.Workspaces, protocol.MeTenant{ID: tenant.ID, Name: d.TenantRecord().Name})
	}
	slices.SortFunc(result.Workspaces, func(a, b protocol.MeTenant) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(result.Invitations, func(a, b protocol.PendingWorkspace) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(result.Recoverable, func(a, b protocol.RecoverableWorkspace) int { return strings.Compare(a.ID, b.ID) })
	return result, true
}

func WorkspaceSpec(b protocol.WorkspaceCreate, subject string) (protocol.CreateTenantRequest, bool) {
	if !control.ValidTenantID(b.ID) || strings.TrimSpace(b.Name) == "" || len(b.Name) > 160 {
		return protocol.CreateTenantRequest{}, false
	}
	if b.Timezone != "" {
		if _, err := time.LoadLocation(b.Timezone); err != nil {
			return protocol.CreateTenantRequest{}, false
		}
	}
	settings := map[string]string{}
	if b.Language != "" {
		settings[control.SettingLanguage] = b.Language
	}
	if b.Timezone != "" {
		settings[control.SettingTimezone] = b.Timezone
	}
	return protocol.CreateTenantRequest{ID: b.ID, Name: strings.TrimSpace(b.Name), Admin: subject, Settings: settings}, true
}

func WorkspaceIdentities[T any](tenants []T, scope func(T) WorkspaceIdentity) []WorkspaceIdentity {
	out := make([]WorkspaceIdentity, 0, len(tenants))
	for _, t := range tenants {
		out = append(out, scope(t))
	}
	return out
}
func MemberWorkspaces(scopes []WorkspaceIdentity, subject string) []protocol.MeTenant {
	out := []protocol.MeTenant{}
	for _, s := range scopes {
		if s.Owner != nil && !s.Stopped {
			if m, ok := s.Owner.MemberBySubject(subject); ok && m.Active() {
				out = append(out, protocol.MeTenant{ID: s.ID, Name: s.Owner.TenantRecord().Name})
			}
		}
	}
	return out
}
func LoginIdentities(scopes []WorkspaceIdentity) []protocol.LoginIdentity {
	var out []protocol.LoginIdentity
	for _, s := range scopes {
		if s.Owner != nil && !s.Deleted {
			out = append(out, s.Owner.Identities()...)
		}
	}
	return out
}

func AuthenticateUser(authorization string, auth Authenticate) (string, bool) {
	tok, ok := strings.CutPrefix(strings.TrimSpace(authorization), "Bearer ")
	if !ok || strings.TrimSpace(tok) == "" || auth == nil {
		return "", false
	}
	subject, valid := auth(strings.TrimSpace(tok))
	return subject, valid && strings.HasPrefix(subject, "user:")
}

func CreateWorkspaceEntry[T any](body protocol.WorkspaceCreate, subject string, exists func(string) bool, create func(protocol.CreateTenantRequest, string) (T, error), created func(T) (string, string)) (protocol.MeTenant, int) {
	spec, ok := WorkspaceSpec(body, subject)
	if !ok {
		return protocol.MeTenant{}, 400
	}
	if exists(body.ID) {
		return protocol.MeTenant{}, 409
	}
	t, err := create(spec, subject)
	if err != nil {
		return protocol.MeTenant{}, 409
	}
	id, name := created(t)
	return protocol.MeTenant{ID: id, Name: name}, 201
}
