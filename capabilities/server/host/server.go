package host

import (
	"context"
	"log"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	transport "platformserver/kernel/transport"
	"platformserver/platform"
	agentowner "platformserver/services/ai/delegation"
	"platformserver/services/apps/portal"
	"platformserver/services/resources/monitoring"
	"platformserver/services/security"
	controlowner "platformserver/services/security/control"
	"platformserver/services/security/idp"
	"strings"
	"time"
)

type (
	Authenticate = idp.Authenticate
	Attest       = idp.Attest
)

func Tokens(table map[string]string) Authenticate {
	return func(token string) (string, bool) { s, ok := table[token]; return s, ok }
}
func Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

type Host struct {
	Release             int
	ReleaseDigest       string
	tenants             []*Tenant
	tenantsFrom         func() []*Tenant
	authenticate        Authenticate
	Now                 func() time.Time
	Recover             func(context.Context, string) error
	Web                 string
	Issuer, Client      string
	Development         bool
	SelfService         bool
	Mint                func(subject string) string
	HostAdmins          map[string]bool
	RuntimeProviders    runtimeprotocol.RuntimeProviders
	AuthorizationEngine platform.AuthorizationEngine
	stats               *transport.Stats
	limiter             *transport.Limiter
	web                 *transport.WebFiles
	Templates           func() []runtimeprotocol.TenantTemplate
	CreateTenant        func(runtimeprotocol.CreateTenantRequest, string) (*Tenant, error)
	CreateWorkspace     func(context.Context, runtimeprotocol.CreateWorkspaceRequest, string) (runtimeprotocol.CreateWorkspaceAnswer, bool, error)
	ExportWorkspace     func(context.Context, *Tenant, platform.Member) ([]byte, error)
	ImportWorkspace     func(context.Context, []byte, string) (runtimeprotocol.ImportWorkspaceAnswer, error)
	OnWorkspaceStep     func(string) error
	PackageIndex        *runtimeprotocol.PackageIndex
	OnboardingFiles     platform.FileStore
	Accounts            *idp.Accounts
	MailEndpoint        runtimeprotocol.MailChannel
	routes              []transport.Route
	SecondFactor        Attest
}

func (h *Host) SignWith(signer *idp.Local, ttl time.Duration) {
	h.authenticate = signer.AuthenticateAt(func() time.Time { return h.Now() })
	controlowner.UseTokenKey(signer.Key())
	agentowner.UseTokenKey(signer.Key())
	h.Mint = func(subject string) string {
		token, err := signer.Mint(subject, ttl, h.Now())
		if err != nil {
			log.Printf("mint token: %v", err)
		}
		return token
	}
}

func NewHost(authenticate Authenticate, tenants ...*Tenant) *Host {
	return &Host{tenants: tenants, authenticate: authenticate, Now: Now, RuntimeProviders: runtimeprotocol.DefaultRuntimeProviders(security.Standard{}), AuthorizationEngine: security.Standard{}}
}
func (h *Host) currentTenants() []*Tenant {
	if h.tenantsFrom == nil {
		return h.tenants
	}
	return h.tenantsFrom()
}
func consoleOf(t *Tenant) runtimeprotocol.IdentitySessions { return t.IdentityOwner }

const TenantHeader, chatMaxBytes = "Platform-Tenant", 1 << 20

func (h *Host) member(r *http.Request) (platform.Member, *Tenant, bool) {
	if r.URL.Path == "/v1/field/channel" {
		t := h.tenantByID(r.Header.Get(TenantHeader))
		if t == nil {
			return platform.Member{}, nil, false
		}
		m, ok := controlowner.FieldMember(consoleOf(t), t.ID, bearer(r), h.Now())
		return m, t, ok
	}
	if tok, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "); ok && strings.HasPrefix(tok, "dmcp_") {
		wantTenant := strings.TrimSpace(r.Header.Get(TenantHeader))
		for _, t := range h.currentTenants() {
			if (wantTenant == "" || wantTenant == t.ID) && t.Agents != nil {
				if m, valid := t.Agents.ResolveDelegationMCP(t.agentReads, tok, h.Now()); valid {
					return m, t, true
				}
			}
		}
		return platform.Member{}, nil, false
	}
	return idp.Members[*Tenant]{Authenticate: h.authenticate, SecondFactor: h.SecondFactor, Now: h.Now, Consoles: func() []idp.Console[*Tenant] {
		var consoles []idp.Console[*Tenant]
		for _, t := range h.currentTenants() {
			consoles = append(consoles, idp.Console[*Tenant]{Tenant: t, ID: t.ID, Sessions: consoleOf(t), Join: func(subject string, now time.Time) bool { return h.join(t, subject, now) }})
		}
		return consoles
	}}.Resolve(r.Header.Get("Authorization"), r.Header.Get(TenantHeader), r.UserAgent())
}

func (h *Host) join(t *Tenant, subject string, now time.Time) bool {
	if refusal := h.identitySubmission(t, subject, now, controlowner.JoinSubmission); refusal != nil {
		log.Printf("join %s to %s: %s", subject, t.ID, refusal.Error())
		return false
	}
	return true
}

func (h *Host) identitySubmission(t *Tenant, subject string, now time.Time, prepare func(runtimeprotocol.IdentitySessions, string, string, func() string) (*pb.Submission, *platform.Error)) *platform.Error {
	_, refusal := decideOnImage(t, context.Background(), "identity:submission", func(t *Tenant) (*pb.ChangeRecord, *platform.Error) {
		if t.IdentityOwner == nil {
			return nil, unknown()
		}
		var caller platform.Caller
		sub, refusal := prepare(t.IdentityOwner, t.ID, subject, func() string {
			caller = t.automation(controlowner.PlatformApp, false)
			return caller.ID
		})
		if sub == nil {
			return nil, refusal
		}
		return t.accept(t.IdentityOwner, caller.Member, sub, now, acceptOptions{automation: true})
	}, func(t *Tenant, decision preparedAccepted, record *pb.ChangeRecord, refusal *platform.Error) (*pb.ChangeRecord, *platform.Error) {
		return t.finishPreparedSubmission(platform.Member{ID: "app:" + controlowner.PlatformApp, Tenant: t.ID}, decision, record, refusal)
	})
	return refusal
}

func (h *Host) tenantsOf(r *http.Request) []transport.MeTenant {
	s, _ := h.authenticate(bearer(r))
	return idp.MemberWorkspaces(h.workspaceIdentities(), s)
}

func (h *Host) Handler() http.Handler {
	rt := &routes{h: h, mux: http.NewServeMux()}
	mux := rt.mux
	h.routes = nil
	h.routesCore(rt)
	h.routesOnboarding(rt)
	h.identityRoutes(rt)
	h.routesDiscovery(rt)
	h.routesApplications(rt)
	h.routesMonitoring(rt)
	h.routesRecords(rt)
	h.routesResources(rt)
	h.routesEditProposals(rt)
	h.routesBuild(rt)
	h.routesBranches(rt)
	h.routesAI(rt)
	h.routesCredentials(rt)
	h.routesIntegration(rt)
	injectPortal, portalMD := portal.Wire(func(p, s string, b, a any, fn http.HandlerFunc) {
		rt.public(transport.Route{Pattern: p, Summary: s, Body: b, Answer: a}, fn)
	}, TenantHeader, func() (cands []portal.TenantAccess) {
		for _, t := range h.currentTenants() {
			if img := t.readImage.Load(); img != nil && !t.quarantined() {
				tRef := t
				cands = append(cands, portal.TenantAccess{TenantID: t.ID, RecordsGen: img.version.Records, DefsGen: img.version.Definitions, Store: img.state.Projection, Files: t.files(),
					Search: func(q string, limit int, ok func(string) bool) []runtimeprotocol.Passage {
						return tRef.knowledgeRuntime().PublicKnowledge(q, limit, h.Now(), ok)
					},
					SubmitInquiry: portal.NewInquirySubmitter(tRef.ID, tRef.host, func() time.Time { return h.Now() }, func(ctx context.Context, op platform.Member, sub *pb.Submission, at time.Time) (*pb.ChangeRecord, *platform.Error) {
						rec, err, _ := tRef.SubmitModelAction(ctx, op, sub, at)
						return rec, err
					})})
			}
		}
		return cands
	}, func(w http.ResponseWriter, e *platform.Error) { Reply(w, nil, e) }, WriteJSON)
	h.routes = append(h.routes, namedReads...)
	rt.metadata(transport.Route{Pattern: "GET /v1/openapi.json", Summary: "This contract: the host's routes, and the entity types and action payloads the caller sees"}, func(w http.ResponseWriter, _ *http.Request, m platform.Member, t *Tenant) {
		WriteJSON(w, http.StatusOK, h.OpenAPI(t, &m))
	})
	transport.ProfileRoutes(mux)
	h.hostConsoleRoutes(mux)
	h.environmentRoutes(mux)
	return transport.MountEdge(mux, transport.EdgeConfig{
		WebDir: h.Web, Web: &h.web, PublicInjector: injectPortal, PublicMarkdown: portalMD, Limiter: &h.limiter, Stats: &h.stats,
		TenantHeader: TenantHeader, SchemaVersionHeader: SchemaVersionHeader, Release: h.Release, ReleaseDigest: h.ReleaseDigest,
		HealthCounts: func() (n, q int) {
			for _, t := range h.currentTenants() {
				if n++; t.quarantined() {
					q++
				}
			}
			return n, q
		},
		Submissions: monitoring.WriteSubmissionCounters,
		ScrapeAllowed: func(r *http.Request) bool {
			return transport.ScrapeAllowed(r, h.authenticate, h.HostAdmins)
		},
	})
}

func Reply(w http.ResponseWriter, record *pb.ChangeRecord, err *platform.Error, issues ...platform.FieldIssue) {
	transport.Reply(w, record, err, issues...)
}
func WriteJSON(w http.ResponseWriter, status int, v any) { transport.WriteJSON(w, status, v) }
