package host

import (
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/security/control"
	"platformserver/services/security/idp"
)

func (h *Host) identityRoutes(rt *routes) {
	entrance := idp.Entrance{Authenticate: h.authenticate, SecondFactor: h.SecondFactor, Now: h.Now, HostAdmins: h.HostAdmins, SelfService: h.SelfService, CanCreate: h.CreateTenant != nil, Issuer: h.Issuer, Workspaces: h.workspaceIdentities}
	transport.IdentityEntrance{Entry: entrance.Entry, PreviewLink: entrance.PreviewInviteLink, Accept: func(r *http.Request, id, subject string) (transport.MeTenant, *platform.Error) {
		t := h.tenantByID(id)
		if t == nil || t.businessStopped() {
			return transport.MeTenant{}, unknown()
		}
		if refusal := h.identitySubmission(t, subject, h.Now(), control.InvitationSubmission); refusal != nil {
			return transport.MeTenant{}, refusal
		}
		return transport.MeTenant{ID: id, Name: t.IdentityOwner.TenantRecord().Name}, nil
	}, AcceptLink: func(_ *http.Request, token, subject string) (transport.MeTenant, *platform.Error) {
		tenantID, linkID, preview, ok := entrance.MatchInviteLink(token)
		if !ok {
			return transport.MeTenant{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "The invitation is not available.")
		}
		if refusal := h.identitySubmission(h.tenantByID(tenantID), subject, h.Now(), control.InviteLinkSubmission(linkID)); refusal != nil {
			return transport.MeTenant{}, refusal
		}
		return transport.MeTenant{ID: tenantID, Name: preview.Workspace.Name}, nil
	}, Create: func(body protocol.WorkspaceCreate, subject string) (transport.MeTenant, int) {
		return idp.CreateWorkspaceEntry(body, subject, func(id string) bool { return h.tenantByID(id) != nil }, h.CreateTenant, func(t *Tenant) (string, string) { return t.ID, t.IdentityOwner.TenantRecord().Name })
	}, Restore: func(r *http.Request, id, subject string) (transport.MeTenant, int, string) {
		t := h.tenantByID(id)
		if t == nil {
			return transport.MeTenant{}, http.StatusNotFound, "Workspace not found"
		}
		return control.RestoreWorkspace(t.ID, t.console.Deleted(), h.HostAdmins[subject], h.SecondFactor != nil && h.SecondFactor(bearer(r)), t.IdentityOwner, subject, h.Now(), t.applyLifecycle)
	}}.Routes(func(spec transport.Route, handler http.HandlerFunc) {
		h.routes = append(h.routes, spec)
		rt.mux.HandleFunc(spec.Pattern, handler)
	})
}

func (h *Host) workspaceIdentities() []idp.WorkspaceIdentity {
	return idp.WorkspaceIdentities(h.currentTenants(), func(t *Tenant) idp.WorkspaceIdentity {
		deletedAt, graceUntil := t.console.GraceWindow()
		return idp.WorkspaceIdentity{ID: t.ID, Owner: t.IdentityOwner, Stopped: t.businessStopped(), Deleted: t.console.Deleted(), DeletedAt: deletedAt, GraceUntil: graceUntil}
	})
}
