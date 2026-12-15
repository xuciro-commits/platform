package host

import (
	"context"
	"encoding/json"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	transport "platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/actions"
	appviews "platformserver/services/apps"
	dataowner "platformserver/services/data"
	releaseowner "platformserver/services/devops/releases"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
	"strings"
	"time"
)

func (h *Host) routesDiscovery(rt *routes) {
	rt.metadata(transport.Route{Pattern: "GET /v1/me", Summary: "Who the caller is on this host: tenant, member, the apps they may open, their language", Answer: transport.MeView{}}, translating(func(r *http.Request, m platform.Member, t *Tenant) (transport.MeView, *platform.Error) {
		view := transport.MeView{TenantID: m.Tenant, PrincipalID: m.ID, Profile: m, Apps: t.AppsOf(m), Tenants: h.tenantsOf(r),
			Language: t.Language(m, r), Languages: t.i18n.Languages(), Preferred: m.Language, Currency: t.setting(t.automation(controlowner.PlatformApp, false), controlowner.SettingCurrency)}
		if subject, ok := h.authenticate(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")); ok {
			view.HostAdmin = h.HostAdmins[subject]
		}
		if t.IdentityOwner != nil {
			view.Account, view.Tenant = t.IdentityOwner.Account(m.ID), t.IdentityOwner.TenantRecord()
		}
		return view, nil
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/declarations", Summary: "The data classes and their authorities the tenant's apps declare (K5)", Answer: []*pb.AuthorityDeclaration{}}, transport.Answering(func(_ *http.Request, _ platform.Member, t *Tenant) ([]json.RawMessage, *platform.Error) {
		return transport.MarshalProtoJSONSlice(t.Declarations()), nil
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/actions", Summary: "The caller's catalog: the actions their roles permit, in their language", Answer: []platform.Action{}}, viewRoute("catalog", "Catalog is unavailable"))
	rt.metadata(transport.Route{Pattern: "GET /v1/apps", Summary: "The tenant's apps from their manifests", Answer: []transport.AppInfo{}}, translating(func(_ *http.Request, _ platform.Member, t *Tenant) ([]transport.AppInfo, *platform.Error) {
		return t.Apps(), nil
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/words", Summary: "Every declaration text of every app and project, with what each language says for it and where that comes from: the platform, the app or package, or this workspace (administrators)", Answer: transport.WordsView{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (transport.WordsView, *platform.Error) {
		if !m.Holds(controlowner.PlatformApp, controlowner.Admin) {
			return transport.WordsView{}, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_POLICY_DENIED}
		}
		return t.Words(t.Language(m, r)), nil
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/protocols", Summary: "The protocols apps provide and consume, and the provider bound to each", Answer: []actions.ProtocolInfo{}}, translating(func(_ *http.Request, m platform.Member, t *Tenant) ([]actions.ProtocolInfo, *platform.Error) {
		protocols := t.router().Protocols()
		if !m.Holds(controlowner.BuildApp, "builder") && !m.Holds(controlowner.PlatformApp, controlowner.Admin) {
			for i := range protocols {
				protocols[i].Contract = nil
			}
		}
		return protocols, nil
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/entities", Summary: "The entity types of the apps the caller holds a role in, with their meaning, in their language", Answer: []platform.RecordTypeInfo{}}, viewRoute("entities", "Entity declarations are unavailable"))
	rt.handle(transport.Route{Pattern: "GET /v1/dispatches/{id}/targets", Summary: "Ready external target identities available to the dispatch's current human reviewer; no environment addresses or credentials", Answer: []dataowner.DispatchTarget{}}, saying(func(r *http.Request, m platform.Member, t *Tenant) ([]dataowner.DispatchTarget, *platform.Error) {
		return t.DispatchTargets(m, r.PathValue("id"), h.Now())
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/applications/{app}/{name}/runs", Summary: "Authorized runs related to current or retained application resources; shared use does not imply exclusive application origin", Answer: runtimeprotocol.ApplicationRunPage{}, Query: []transport.Param{{Name: "offset", Description: "Nonnegative run offset"}, {Name: "limit", Description: "1–100, default 50"}, {Name: "kind", Description: "Run kind"}, {Name: "state", Description: "Original owner state"}, {Name: "subject", Description: "Exact type/id"}, {Name: "since", Description: "Inclusive RFC3339 startup time"}, {Name: "until", Description: "Inclusive RFC3339 startup time"}}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (runtimeprotocol.ApplicationRunPage, *platform.Error) {
		offset, limit := transport.PageBounds(r, 0, 50)
		if filter, refusal := transport.ApplicationRunFilterOf(r.URL.Query()); refusal != nil {
			return runtimeprotocol.ApplicationRunPage{}, refusal
		} else {
			return t.ApplicationRuns(m, applicationRef(r), offset, limit, h.Now(), filter)
		}
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/applications/{app}/{name}/runtime", Summary: "Installed application artifact, retained versions, authorized capacity and original-owner recovery projection", Answer: runtimeprotocol.ApplicationRuntime{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (runtimeprotocol.ApplicationRuntime, *platform.Error) {
		return t.ApplicationRuntimeOf(m, applicationRef(r), h.Now())
	}))
	rt.handle(transport.Route{Pattern: "GET /v1/applications/{app}/{name}/records/{type}/{id}/diagnostic", Summary: "Original authorized record decisions and application runs without time-based execution attribution", Answer: runtimeprotocol.ApplicationDiagnostic{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) (runtimeprotocol.ApplicationDiagnostic, *platform.Error) {
		return t.ApplicationRecordDiagnostic(m, applicationRef(r), r.PathValue("type"), r.PathValue("id"), h.Now())
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/definitions", Summary: "Installed object, action and page definitions the caller may discover, with qualified references and dependencies", Answer: []platform.Definition{}, Query: []transport.Param{{Name: "kind", Description: "Optional asset kind"}}}, viewRoute("definitions", "Asset discovery is unavailable because accepted owner metadata could not be read"))
	rt.metadata(transport.Route{Pattern: "GET /v1/dependencies", Summary: "Authorized declarations with forward dependencies and reverse impact from the same frozen description", Query: []transport.Param{{Name: "app", Description: "Asset owner; used alone to select an application"}, {Name: "kind", Description: "Focused asset kind"}, {Name: "name", Description: "Focused asset name"}}, Answer: releaseowner.DependencyView{}}, translating(func(r *http.Request, m platform.Member, t *Tenant) (releaseowner.DependencyView, *platform.Error) {
		q := r.URL.Query()
		var focus platform.AssetRef
		if q.Get("kind") != "" || q.Get("name") != "" {
			focus = platform.AssetRef{App: q.Get("app"), Kind: platform.AssetKind(q.Get("kind")), Name: q.Get("name")}
		}
		return t.describer().DependencyView(m, focus, q.Get("app"))
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/provides", Summary: "Capabilities offered by the same authorized asset descriptions, optionally selected by kind and side", Query: []transport.Param{{Name: "kind", Description: "action, query, function, operation, protocol or interface"}, {Name: "side", Description: "pure, effect or authoritative"}}, Answer: []releaseowner.ProvidedCapability{}}, translating(func(r *http.Request, m platform.Member, t *Tenant) ([]releaseowner.ProvidedCapability, *platform.Error) {
		return t.describer().ProvidedCapabilities(m, r.URL.Query().Get("kind"), r.URL.Query().Get("side"))
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/pages/{app}/{name}/{contentVersion}", Summary: "Read exact published page content through current member discovery permissions", Answer: platform.Definition{}}, translating(func(r *http.Request, m platform.Member, t *Tenant) (platform.Definition, *platform.Error) {
		return t.PageContentDefinition(m, platform.AssetRef{App: r.PathValue("app"), Kind: platform.AssetPage, Name: r.PathValue("name")}, r.PathValue("contentVersion"))
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/capabilities", Summary: "Typed Block projections of the caller's installed owner capabilities", Answer: []runtimeprotocol.CapabilityDescriptor{}}, translating(func(_ *http.Request, m platform.Member, t *Tenant) ([]runtimeprotocol.CapabilityDescriptor, *platform.Error) {
		return t.capabilities(m), nil
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/capabilities/{app}/{kind}/{name}", Summary: "Read a callable owner's exact retained input/output schema", Query: []transport.Param{{Name: "version", Description: "Retained query/compute/AI ordinal; zero selects code declarations or the installed compute/AI version"}}, Answer: runtimeprotocol.CapabilityDescriptor{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		if version, ok := transport.OptionalNonNegativeQueryInt(r, "version"); !ok {
			w.WriteHeader(http.StatusBadRequest)
		} else {
			ans, ref := t.describeCapability(m, platform.AssetRef{App: r.PathValue("app"), Kind: platform.AssetKind(r.PathValue("kind")), Name: r.PathValue("name")}, version)
			t.answerIn(w, r, m, ans, ref)
		}
	})
}
func applicationRef(r *http.Request) platform.AssetRef {
	return platform.AssetRef{App: r.PathValue("app"), Kind: platform.AssetApp, Name: r.PathValue("name")}
}
func viewRoute(kind, failure string) func(http.ResponseWriter, *http.Request, platform.Member, *Tenant) {
	return func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		if t.WriteView(kind, m, t.Language(m, r), w, r) != nil {
			http.Error(w, failure, http.StatusInternalServerError)
		}
	}
}
func translating[R any](f func(*http.Request, platform.Member, *Tenant) (R, *platform.Error)) func(http.ResponseWriter, *http.Request, platform.Member, *Tenant) {
	return func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		out, err := f(r, m, t)
		t.answerIn(w, r, m, out, err)
	}
}
func (t *Tenant) answerIn(w http.ResponseWriter, r *http.Request, m platform.Member, answer any, refusal *platform.Error) {
	if refusal == nil {
		answer = t.i18n.Translate(answer, t.Language(m, r))
	}
	transport.Answer(w, answer, refusal)
}
func saying[R any](f func(*http.Request, platform.Member, *Tenant) (R, *platform.Error)) func(http.ResponseWriter, *http.Request, platform.Member, *Tenant) {
	return func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		out, err := f(r, m, t)
		transport.Answer(w, out, t.i18n.Said(err, t.Language(m, r)))
	}
}
func (t *Tenant) DispatchTargets(member platform.Member, id string, at time.Time) ([]dataowner.DispatchTarget, *platform.Error) {
	return recordRead(t, context.Background(), func(t *Tenant) ([]dataowner.DispatchTarget, *platform.Error) {
		return t.DataOwner().DispatchTargets(platform.NewCaller(runtime{t: t}, member, build.ID, false, false), member, id, at, t.Admits, hostView{t: t}.Readable)
	})
}
func (t *Tenant) WriteView(kind string, m platform.Member, lang string, w http.ResponseWriter, r *http.Request) error {
	m = t.authorizationMember(m)
	return t.viewCache().WriteNamedView(t.viewEpoch(), t.surfaceRights(m, kind == "definitions"), kind, lang, w, r,
		func() any { return t.Entities(m) }, func() any { return t.Catalog(m) }, func() ([]platform.Definition, error) { return t.DefinitionsFor(m) }, t.i18n.Translate)
}
func (h *Host) routesApplications(rt *routes) {
	rt.metadata(transport.Route{Pattern: "GET /v1/applications", Summary: "Every application this member may open, with the pages each offers", Answer: []runtimeprotocol.ApplicationView{}}, translating(func(_ *http.Request, m platform.Member, t *Tenant) ([]runtimeprotocol.ApplicationView, *platform.Error) {
		return t.Applications(m), nil
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/custom-views", Summary: "Authorized digest-locked custom views available to the caller across active packages", Answer: []runtimeprotocol.CustomViewDescriptor{}}, transport.Answering(func(r *http.Request, m platform.Member, t *Tenant) ([]runtimeprotocol.CustomViewDescriptor, *platform.Error) {
		return appviews.AuthorizedCustomViews(m, t.PackageOwner, t.Entities(m), t.Language(m, r), t.i18n.Say), nil
	}))
	rt.metadata(transport.Route{Pattern: "GET /v1/custom-views/{pkg}/{view}/{digest}", Summary: "Serve a sealed content-addressed custom view module inside strict CSP and sandbox headers"}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		lang := t.Language(m, r)
		if refusal := appviews.ServeCustomViewArtifact(w, r, m, t.PackageOwner, t.Entities(m), lang, t.i18n.Say); refusal != nil {
			Reply(w, nil, t.i18n.Said(refusal, lang))
		}
	})
	rt.metadata(transport.Route{Pattern: "POST /v1/page-view", Summary: "One page of an application resolved for the caller: its object, fields and the actions they may take", Body: runtimeprotocol.PageRequest{}, Answer: runtimeprotocol.PageView{}}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		if body, ok := transport.DecodeOne[runtimeprotocol.PageRequest](w, r, 1<<16); !ok || body.App == "" || body.Page == "" {
			Reply(w, nil, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "A page view names one application and one page"))
		} else {
			view, refusal := t.PageView(m, body.App, body.Owner, body.Page)
			t.answerIn(w, r, m, view, refusal)
		}
	})
	rt.metadata(transport.Route{Pattern: "GET /v1/applications/{app}/{page}/records/{id}", Summary: "Resolve an old record link from a retired application for a member who can read the record", Answer: runtimeprotocol.RetainedRecordLink{}}, translating(func(r *http.Request, m platform.Member, t *Tenant) (runtimeprotocol.RetainedRecordLink, *platform.Error) {
		return build.StoreRetainedRecordLink(t.Projection, t.ID, r.PathValue("app"), r.PathValue("page"), r.PathValue("id"), func(ref string) bool { return t.readable(m, ref, h.Now()) })
	}))
}
