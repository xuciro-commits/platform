package control

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/mail"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
	"strings"
	"time"
)

const (
	InviteLinkType         = "platform.invite_link"
	SchemaInviteLinkCreate = "platform.invite.link.create"
	SchemaInviteLinkRevoke = "platform.invite.link.revoke"
	SchemaInviteLinkAccept = "platform.invite.link.accept"
	InviteLinkPrefix       = "inv_"
)

type InviteLink struct {
	ID            string                            `json:"id"`
	Label         string                            `json:"label,omitempty"`
	Grants        []runtimeprotocol.InviteLinkGrant `json:"grants,omitempty"`
	CreatedBy     string                            `json:"createdBy"`
	Change        string                            `json:"change"`
	Created       time.Time                         `json:"created"`
	Expires       time.Time                         `json:"expires"`
	State         string                            `json:"state"`
	AcceptedCount int                               `json:"acceptedCount,omitempty"`
}

func inviteLinkActions() []platform.Action {
	admin := []string{Admin}
	return []platform.Action{
		{
			Schema:      SchemaInviteLinkCreate,
			Target:      InviteLinkType,
			Capability:  "members",
			Title:       "Create invite link",
			Description: "Create a revocable, expiring link that lets invited strangers join this workspace with preselected roles.",
			Roles:       admin,
			Payload: []platform.Field{
				{Name: "label", Type: "string", Description: "Optional note describing who this link is for"},
				{Name: "grants", Type: "json", Description: "Application roles granted upon acceptance"},
				{Name: "expiresInDays", Type: "integer", Description: "Days before expiration (1-30, default 7)"},
			},
		},
		{
			Schema:      SchemaInviteLinkRevoke,
			Target:      InviteLinkType,
			Capability:  "members",
			Title:       "Revoke invite link",
			Description: "Cancel an invite link immediately so it can no longer be accepted.",
			Roles:       admin,
			Payload:     []platform.Field{},
		},
		{
			Schema:      SchemaInviteLinkAccept,
			Target:      MemberType,
			Capability:  "members",
			Title:       "Accept invite link",
			Description: "Join this workspace through an active invite link as an authenticated email identity.",
			Automation:  true,
			Payload: []platform.Field{
				{Name: "subject", Type: "string", Required: true},
				{Name: "link", Type: "string", Required: true},
			},
		},
	}
}

func inviteLinkToken(tenant, id, change string) string {
	tokenKeyMu.RLock()
	defer tokenKeyMu.RUnlock()
	if len(tokenKey) == 0 || id == "" || change == "" {
		return ""
	}
	mac := hmac.New(sha256.New, tokenKey)
	mac.Write([]byte("invite-link|" + tenant + "/" + id + "/" + change))
	return InviteLinkPrefix + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:24])
}

func (d *Console) decideInviteLink(c platform.Caller, s *pb.Submission) (func(*pb.ChangeRecord), *platform.Error) {
	invalid := &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	id := strings.TrimSpace(s.GetTarget().GetId())
	if id == "" || len(id) > 64 {
		return nil, invalid
	}
	if s.GetSchema().GetName() == SchemaInviteLinkRevoke {
		link := d.inviteLinks[id]
		if link == nil {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		if link.State != "active" {
			return nil, invalid
		}
		return func(*pb.ChangeRecord) {
			cp := *link
			cp.Grants = slices.Clone(link.Grants)
			cp.State = "revoked"
			d.inviteLinks[id] = &cp
		}, nil
	}
	var p struct {
		Label         string                            `json:"label"`
		Grants        []runtimeprotocol.InviteLinkGrant `json:"grants"`
		ExpiresInDays int                               `json:"expiresInDays"`
	}
	if json.Unmarshal(s.GetPayload(), &p) != nil || len(p.Label) > 160 {
		return nil, invalid
	}
	if d.inviteLinks[id] != nil {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	days := p.ExpiresInDays
	if days == 0 {
		days = 7
	}
	if days < 1 || days > 30 {
		return nil, invalid
	}
	if !c.Replaying && !HasTokenKey() {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "Invite links require a host token signing key")
	}
	grants := make([]runtimeprotocol.InviteLinkGrant, 0, len(p.Grants))
	seen := map[string]bool{}
	for _, g := range p.Grants {
		app := strings.TrimSpace(g.App)
		role := strings.TrimSpace(g.Role)
		if app == "" || role == "" {
			return nil, invalid
		}
		if !c.Replaying && d.host != nil {
			roles := runtimeprotocol.ApplicationRoles(d.host.App, app)
			if roles == nil {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Application {app} is not active in this tenant.", app)
			}
			if !slices.Contains(roles, role) {
				return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Role {role} is not declared by application {app}. Publish its definitions before granting business roles.", role, app)
			}
		}
		key := app + ":" + role
		if !seen[key] {
			seen[key] = true
			grants = append(grants, runtimeprotocol.InviteLinkGrant{App: app, Role: role})
		}
	}
	label := strings.TrimSpace(p.Label)
	return func(r *pb.ChangeRecord) {
		at := r.GetRecordedTime().AsTime()
		d.inviteLinks[id] = &InviteLink{
			ID:        id,
			Label:     label,
			Grants:    grants,
			CreatedBy: c.ID,
			Change:    r.GetChangeId(),
			Created:   at,
			Expires:   at.Add(time.Duration(days) * 24 * time.Hour),
			State:     "active",
		}
	}, nil
}

func (d *Console) decideInviteLinkAccept(c platform.Caller, id string, rawPayload []byte, now time.Time) (func(*pb.ChangeRecord), *platform.Error) {
	var p struct {
		Subject string `json:"subject"`
		Link    string `json:"link"`
	}
	if json.Unmarshal(rawPayload, &p) != nil || !c.Automation || id == "" {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The invitation is not available.")
	}
	email, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(p.Subject)), "user:")
	addr, addrErr := mail.ParseAddress(email)
	if !ok || addrErr != nil || strings.ToLower(addr.Address) != email {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT}
	}
	p.Subject = "user:" + email
	link := d.inviteLinks[p.Link]
	if link == nil || link.State != "active" || (!c.Replaying && !now.Before(link.Expires)) {
		return nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The invitation is not available.")
	}
	boundID := d.subjects.Get(p.Subject)
	bound := d.members.Get(boundID)
	if bound != nil && bound.Status != platform.MemberLeft {
		if bound.Active() || boundID != id {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
		}
	} else if cur := d.members.Get(id); cur != nil && cur.Status != platform.MemberLeft {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_CONFLICT}
	}
	return func(r *pb.ChangeRecord) {
		at := r.GetRecordedTime().AsTime()
		d.detachInviteLinks()
		cp := *link
		cp.Grants = slices.Clone(link.Grants)
		cp.AcceptedCount++
		d.inviteLinks[p.Link] = &cp

		d.detachMember(id)
		m := d.members.Get(id)
		if m == nil || m.Status == platform.MemberLeft {
			m = &platform.Member{ID: id, Tenant: d.tenant, Roles: map[string]string{}}
			d.setMember(id, m)
		} else {
			m.Status = ""
			if m.Invitation != nil {
				inv := *m.Invitation
				inv.State = "accepted"
				inv.Accepted = at
				m.Invitation = &inv
			}
		}
		d.setSubject(p.Subject, id)
		if d.profiles.Get(id) == nil {
			d.setProfile(id, &runtimeprotocol.Profile{Email: email})
		} else if d.profiles.Get(id).Email == "" {
			prof := d.detachProfile(id)
			prof.Email = email
		}
		d.migrateGrants(m)
		for _, g := range link.Grants {
			m.Grants = slices.DeleteFunc(m.Grants, func(cur platform.Grant) bool {
				return cur.App == g.App && cur.Role == g.Role && cur.Unit == ""
			})
			m.Grants = append(m.Grants, platform.Grant{
				App:    g.App,
				Role:   g.Role,
				By:     link.CreatedBy,
				Reason: "invite-link:" + link.ID,
				At:     at,
			})
		}
		d.deriveRoles(m, d.currentMember(m).Today(at))
	}, nil
}

func (d *Console) InviteLinks(m platform.Member, now time.Time) ([]runtimeprotocol.InviteLinkView, *platform.Error) {
	if !m.Holds(PlatformApp, Admin) {
		return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]runtimeprotocol.InviteLinkView, 0, len(d.inviteLinks))
	for _, id := range slices.Sorted(maps.Keys(d.inviteLinks)) {
		link := d.inviteLinks[id]
		if link == nil {
			continue
		}
		expired := !now.Before(link.Expires)
		tok := ""
		if link.State == "active" && !expired {
			tok = inviteLinkToken(d.tenant, link.ID, link.Change)
		}
		out = append(out, runtimeprotocol.InviteLinkView{
			ID:            link.ID,
			Label:         link.Label,
			Token:         tok,
			Grants:        slices.Clone(link.Grants),
			CreatedBy:     link.CreatedBy,
			Created:       link.Created,
			Expires:       link.Expires,
			State:         link.State,
			Expired:       expired,
			AcceptedCount: link.AcceptedCount,
		})
	}
	slices.SortFunc(out, func(a, b runtimeprotocol.InviteLinkView) int {
		if c := b.Created.Compare(a.Created); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (d *Console) MatchInviteLink(token string, now time.Time) (string, runtimeprotocol.InviteLinkPreview, bool) {
	if !strings.HasPrefix(token, InviteLinkPrefix) || !HasTokenKey() {
		return "", runtimeprotocol.InviteLinkPreview{}, false
	}
	org := cmp.Or(d.tenantDefault(SettingName), d.tenant)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, link := range d.inviteLinks {
		if link == nil || link.State != "active" || !now.Before(link.Expires) {
			continue
		}
		expected := inviteLinkToken(d.tenant, link.ID, link.Change)
		if expected != "" && hmac.Equal([]byte(expected), []byte(token)) {
			return link.ID, runtimeprotocol.InviteLinkPreview{
				Workspace: runtimeprotocol.MeTenant{ID: d.tenant, Name: org},
				Label:     link.Label,
				Grants:    slices.Clone(link.Grants),
				Expires:   link.Expires,
			}, true
		}
	}
	return "", runtimeprotocol.InviteLinkPreview{}, false
}

func InviteLinkSubmission(linkID string) func(runtimeprotocol.IdentitySessions, string, string, func() string) (*pb.Submission, *platform.Error) {
	return func(d runtimeprotocol.IdentitySessions, tenant, subject string, principal func() string) (*pb.Submission, *platform.Error) {
		if email, ok := strings.CutPrefix(subject, "user:"); ok {
			subject = "user:" + strings.ToLower(strings.TrimSpace(email))
		}
		targetID := ""
		if member, ok := d.MemberBySubject(subject); ok {
			if member.Active() {
				return nil, nil
			}
			targetID = member.ID
		} else {
			targetID = d.JoinID(subject)
		}
		payload, _ := json.Marshal(map[string]string{"subject": subject, "link": linkID})
		return &pb.Submission{
			TenantId:       tenant,
			PrincipalId:    principal(),
			Authority:      PlatformApp,
			IdempotencyKey: "invite-link-accept:" + linkID + ":" + subject,
			Target:         &pb.EntityRef{Type: MemberType, Id: targetID},
			Schema:         &pb.SchemaRef{Name: SchemaInviteLinkAccept, Version: 1},
			Payload:        payload,
		}, nil
	}
}
