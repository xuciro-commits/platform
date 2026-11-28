package host

import (
	"encoding/json"
	"go.opentelemetry.io/otel/trace"
	"io"
	"net/http"
	"os"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	transport "platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/security"
	controlowner "platformserver/services/security/control"
	"platformserver/services/security/idp"
	"strconv"
	"strings"
)

func (h *Host) routesCore(rt *routes) {
	mux := rt.mux
	rt.handle(transport.Route{Pattern: "GET /v1/business-refusals", Summary: "Read the original record's durable refusal and correction evidence", Answer: protocol.BusinessRefusalPage{}, Query: []transport.Param{{Name: "type", Description: "original record type"}, {Name: "id", Description: "original record ID"}, {Name: "key", Description: "optional original request key"}, {Name: "offset", Description: "first result"}, {Name: "limit", Description: "at most 200 results"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (protocol.BusinessRefusalPage, *platform.Error) {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		return t.BusinessRefusals(m, q.Get("type"), q.Get("id"), offset, limit, h.Now(), q.Get("key"))
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/changes", Summary: "Server-sent events: changed for data changes, operations for queue-only progress (F-32)", Answer: transport.LiveQueryFrame{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		if r.URL.Query().Has("watch") {
			t.liveFollow(m, mux).Serve(w, r)
			return
		}
		transport.FollowChanges(w, r, transport.ChangeFeedSources{State: t.change.State, Types: t.Projection.LiveVersions, Owners: t.change.Versions, Notices: t.Notices.Version})
	})
	rt.authorized(transport.Route{Pattern: "POST /v1/recovery/retry", Summary: "Retry recovery of this quarantined tenant from the durable journal after an operator repairs its cause", Answer: TenantHealth{}}, controlowner.PlatformApp, []string{controlowner.Admin}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		if h.Recover == nil {
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		if err := h.Recover(r.Context(), t.ID); err != nil {
			WriteJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "health": t.Health(h.Now())})
			return
		}
		current := h.tenantByID(t.ID)
		if current == nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		WriteJSON(w, http.StatusOK, current.Health(h.Now()))
	})
	rt.handle(transport.Route{Pattern: "POST /v1/submissions", Summary: "Submit a decision: an action on a target, received in the kernel's order (K6) and journaled once accepted", Body: pb.Submission{}, Answer: SubmissionAnswer{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var sub *pb.Submission
		var record *pb.ChangeRecord
		var refusal *platform.Error
		defer func() {
			t.observeSubmission(r, m, sub, record, refusal, h.Now())
		}()
		span := trace.SpanFromContext(r.Context())
		span.AddEvent("submission.decode")
		body, _ := io.ReadAll(r.Body)
		if sub, refusal = transport.DecodeSubmission(body, r.Header.Get("Platform-Correction-Of")); refusal != nil {
			Reply(w, nil, refusal)
			return
		}
		var issues []platform.FieldIssue
		record, refusal, issues = t.submit(r.Context(), m, sub, h.Now(), submitOptions{versioned: true, contentVersion: strings.TrimSpace(r.Header.Get(SchemaVersionHeader))})
		span.AddEvent("response.encode")
		localized := t.localizedFieldIssues(m, issues, t.Language(m, r))
		refusal = t.i18n.Said(refusal, t.Language(m, r))
		Reply(w, record, refusal, localized...)
	})
	rt.authorized(transport.Route{Pattern: "GET /v1/authz/explain", Summary: "Why a member may or may not exercise a permission: their roles, the roles it names, the engine's verdict (administrators, auditors)", Answer: security.Explanation{}, Query: []transport.Param{{Name: "member", Description: "the member to ask about"}, {Name: "permission", Description: "an action's schema, or <app>:read:<name>"}}}, controlowner.PlatformApp, []string{controlowner.Admin, protocol.Auditor}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (security.Explanation, *platform.Error) {
		exp, err := t.Explain(r.URL.Query().Get("member"), r.URL.Query().Get("permission"))
		exp.Verdict, err = t.i18n.TranslateDecision(exp.Verdict, t.Language(m, r), err)
		return exp, err
	}))
	rt.authorized(transport.Route{Pattern: "POST /v1/authz/explain", Summary: "Explain the ordered owner authorization decision for a record, fields and source", Body: platform.AuthzRequest{}, Answer: platform.AuthzDecision{}}, controlowner.PlatformApp, []string{controlowner.Admin, protocol.Auditor}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		var request platform.AuthzRequest
		if !readCapabilityBody(w, r, &request) {
			return
		}
		decision, err := recordRead(t, r.Context(), func(t *Tenant) (platform.AuthzDecision, *platform.Error) { return t.ExplainOperation(request, h.Now()) })
		decision, err = t.i18n.TranslateDecision(decision, t.Language(m, r), err)
		transport.Answer(w, decision, err)
	})
	rt.handle(transport.Route{Pattern: "GET /v1/sessions", Summary: "The caller's sessions: the credentials the host has seen act as them, the current one marked", Answer: []protocol.Session{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		WriteJSON(w, http.StatusOK, consoleOf(t).Sessions(m.ID, bearer(r), h.Now()))
	})
	rt.handle(transport.Route{Pattern: "POST /v1/sessions/{id}/end", Summary: "Revoke one session of the caller immediately", Answer: map[string]bool{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		transport.Answer(w, map[string]bool{"ended": true}, controlowner.RequireEndedSession(consoleOf(t).EndSession(m.ID, r.PathValue("id"), bearer(r), h.Now())))
	})
	rt.handle(transport.Route{Pattern: "POST /v1/sessions/end-others", Summary: "End every session of the caller but this one: the host refuses those credentials from now on", Answer: map[string]int{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		WriteJSON(w, http.StatusOK, map[string]int{"ended": consoleOf(t).EndOtherSessions(m.ID, bearer(r), h.Now())})
	})
	rt.handle(transport.Route{Pattern: "POST /v1/sessions/end-all", Summary: "End every session of the caller across all devices including this one", Answer: map[string]int{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		WriteJSON(w, http.StatusOK, map[string]int{"ended": consoleOf(t).EndAllSessions(m.ID, bearer(r), h.Now())})
	})
	rt.handle(transport.Route{Pattern: "GET /v1/tokens", Summary: "The caller's personal tokens, never their secrets", Answer: []protocol.TokenView{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		WriteJSON(w, http.StatusOK, consoleOf(t).Tokens(m.ID, h.Now()))
	})
	rt.handle(transport.Route{Pattern: "GET /v1/invite-links", Summary: "The workspace's shareable invite links and their expiration status", Answer: []protocol.InviteLinkView{}}, transport.Answering(func(_ *http.Request, m platform.Member, t *Tenant) ([]protocol.InviteLinkView, *platform.Error) {
		return consoleOf(t).InviteLinks(m, h.Now())
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/tokens/{id}/secret", Summary: "The secret of a token the caller just issued, once", Answer: map[string]string{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (map[string]string, *platform.Error) {
		secret, ok := consoleOf(t).Minted(r.PathValue("id"), m.ID, h.Now())
		if !ok {
			return nil, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		return map[string]string{"secret": secret}, nil
	}))
	rt.recordRead(transport.Route{Pattern: "GET /v1/{read}", Summary: "A named read of an app, such as inbox, requests, notifications, views, settings, members or audit; the app decides who may read it"}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		t.namedRead(w, r, m, t.owner["read:"+r.PathValue("read")], func(app string, inputs json.RawMessage) (any, *platform.Error) {
			return t.read(m, r.PathValue("read"), inputs)
		})
	})
	rt.recordRead(transport.Route{Pattern: "GET /v1/apps/{app}/reads/{read}", Summary: "A named read selected by its original app; the same owner authorization and field filtering apply"}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		t.namedRead(w, r, m, r.PathValue("app"), func(app string, inputs json.RawMessage) (any, *platform.Error) {
			return t.readFromApp(m, app, r.PathValue("read"), inputs)
		})
	})
	rt.public(transport.Route{Pattern: "GET /v1/sign-in", Summary: "How the workspace signs in: the OpenID issuer and client, or development identities", Answer: transport.SignIn{}}, func(w http.ResponseWriter, _ *http.Request) {
		sign := transport.SignInOf(h.Issuer, h.Client, h.Development, h.loginIdentities, h.Mint, h.Accounts != nil && h.Issuer == "")
		if h.Issuer != "" && os.Getenv("PLATFORM_IDENTITY_OPEN_REGISTRATION") == "true" {
			sign.RegistrationURL = strings.TrimRight(h.Issuer, "/") + "/users/register"
		}
		WriteJSON(w, http.StatusOK, sign)
	})
}
func (h *Host) loginIdentities() []protocol.LoginIdentity {
	return idp.LoginIdentities(h.workspaceIdentities())
}
func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}
func (t *Tenant) namedRead(w http.ResponseWriter, r *http.Request, m platform.Member, app string, read func(app string, inputs json.RawMessage) (any, *platform.Error)) {
	name := r.PathValue("read")
	inputs, refusal := transport.NamedReadInputs(t.App(app), name, r.URL.Query())
	if refusal != nil {
		Reply(w, nil, refusal)
		return
	}
	out, refusal := read(app, inputs)
	if refusal == nil {
		out = t.i18n.ForRead(name, out, t.Language(m, r))
	}
	transport.Answer(w, out, refusal)
}
