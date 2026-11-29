package transport

import (
	"net/http"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
)

type IdentityEntrance struct {
	Entry       func(string) (protocol.IdentityEntry, bool)
	Accept      func(*http.Request, string, string) (MeTenant, *platform.Error)
	PreviewLink func(string) (protocol.InviteLinkPreview, bool)
	AcceptLink  func(*http.Request, string, string) (MeTenant, *platform.Error)
	Create      func(protocol.WorkspaceCreate, string) (MeTenant, int)
	Restore     func(*http.Request, string, string) (MeTenant, int, string)
}

func (e IdentityEntrance) Routes(register func(Route, http.HandlerFunc)) {
	route := func(spec Route, handler func(http.ResponseWriter, *http.Request, protocol.IdentityEntry)) {
		register(spec, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			identity, ok := e.Entry(r.Header.Get("Authorization"))
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			handler(w, r, identity)
		})
	}
	register(Route{Pattern: "GET /v1/auth/invite-links/{token}", Summary: "Preview an active workspace invite link before or after signing in", Answer: protocol.InviteLinkPreview{}}, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if e.PreviewLink == nil {
			WriteJSON(w, http.StatusNotFound, map[string]string{"error": "The invitation is not available."})
			return
		}
		preview, ok := e.PreviewLink(r.PathValue("token"))
		if !ok {
			WriteJSON(w, http.StatusNotFound, map[string]string{"error": "The invitation is not available."})
			return
		}
		WriteJSON(w, http.StatusOK, preview)
	})
	route(Route{Pattern: "GET /v1/auth/me", Summary: "Authenticated identity and available workspaces before choosing a tenant", Answer: protocol.IdentityEntry{}}, func(w http.ResponseWriter, r *http.Request, identity protocol.IdentityEntry) {
		WriteJSON(w, 200, identity)
	})
	route(Route{Pattern: "POST /v1/auth/invitations/{tenant}/accept", Summary: "Accept your verified identity's pending workspace invitation", Answer: MeTenant{}}, func(w http.ResponseWriter, r *http.Request, identity protocol.IdentityEntry) {
		id := r.PathValue("tenant")
		if !slices.ContainsFunc(identity.Invitations, func(inv protocol.PendingWorkspace) bool { return inv.ID == id }) {
			w.WriteHeader(403)
			return
		}
		answer, refusal := e.Accept(r, id, identity.Subject)
		Answer(w, answer, refusal)
	})
	route(Route{Pattern: "POST /v1/auth/invite-links/{token}/accept", Summary: "Join a workspace through an active invite link as the authenticated email identity", Answer: MeTenant{}}, func(w http.ResponseWriter, r *http.Request, identity protocol.IdentityEntry) {
		if e.AcceptLink == nil {
			WriteJSON(w, http.StatusNotFound, map[string]string{"error": "The invitation is not available."})
			return
		}
		answer, refusal := e.AcceptLink(r, r.PathValue("token"), identity.Subject)
		Answer(w, answer, refusal)
	})
	route(Route{Pattern: "POST /v1/auth/workspaces", Summary: "Create a workspace with the authenticated identity as its first administrator", Body: protocol.WorkspaceCreate{}, Answer: MeTenant{}}, func(w http.ResponseWriter, r *http.Request, identity protocol.IdentityEntry) {
		if !identity.CanCreate {
			w.WriteHeader(403)
			return
		}
		var body protocol.WorkspaceCreate
		if DecodeBodyLimit(r, &body, 16384) != nil {
			WriteJSON(w, 400, map[string]string{"error": "Invalid workspace request"})
			return
		}
		answer, status := e.Create(body, identity.Subject)
		if status != 201 {
			WriteJSON(w, status, map[string]string{"error": "Workspace could not be created"})
			return
		}
		WriteJSON(w, status, answer)
	})
	route(Route{Pattern: "POST /v1/auth/workspaces/{tenant}/restore", Summary: "Restore a deleted workspace during its 30-day grace period as a workspace administrator or host operator", Answer: MeTenant{}}, func(w http.ResponseWriter, r *http.Request, identity protocol.IdentityEntry) {
		if e.Restore == nil {
			WriteJSON(w, http.StatusNotImplemented, map[string]string{"error": "This host does not restore workspaces"})
			return
		}
		answer, status, problem := e.Restore(r, r.PathValue("tenant"), identity.Subject)
		if status != http.StatusOK {
			WriteJSON(w, status, map[string]string{"error": problem})
			return
		}
		WriteJSON(w, status, answer)
	})
}
