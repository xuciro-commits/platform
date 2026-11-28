package host

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	transport "platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/actions"
	agentowner "platformserver/services/ai/delegation"
	"platformserver/services/devops/packages"
	build "platformserver/services/resources/authoring"
	"platformserver/services/security"
	controlowner "platformserver/services/security/control"
	"platformserver/services/security/idp"
)

type hostMailCredentials struct{}

func (hostMailCredentials) CredentialValue(name, _, _ string) ([]byte, bool) {
	return controlowner.LookupSecret(nil, name)
}
func (hostMailCredentials) CredentialHeader(name, _, _ string) ([]byte, bool) {
	return controlowner.LookupSecret(nil, name)
}

func (h *Host) EnableLocalOnboarding(accounts *idp.Accounts) {
	h.Accounts = accounts
	h.SelfService = true
	h.authenticate = accounts.Authenticate(h.Development, func() time.Time { return h.Now() })
	controlowner.UseTokenKey(accounts.Key())
	agentowner.UseTokenKey(accounts.Key())
	h.Mint = func(subject string) string { return accounts.Mint(subject, h.Now()) }
}

func (h *Host) authWorkspaces(subject string) []runtimeprotocol.AuthWorkspace {
	return idp.MemberWorkspaces(h.workspaceIdentities(), subject)
}

func (h *Host) sendOnboardingMail(to, subject, text, id string, now time.Time) error {
	if h.MailEndpoint.URL == "" {
		return nil
	}
	raw, _ := json.Marshal(actions.Letter{To: to, Subject: subject, Text: text})
	ep := actions.Endpoint{ID: "idp-mail", Kind: "email", URL: h.MailEndpoint.URL, From: cmp.Or(h.MailEndpoint.From, "noreply@platform.local"), Secret: h.MailEndpoint.Secret, AllowPrivate: h.MailEndpoint.AllowPrivate, OperatorOwned: true}
	out := (actions.Transport{Credentials: hostMailCredentials{}, Send: guarded}).Mail(ep, platform.Effect{ID: id, Body: string(raw), At: now}, now)
	if out.Result != "delivered" {
		return fmt.Errorf("%s", cmp.Or(out.Detail, out.Result))
	}
	return nil
}

func (h *Host) authenticateCaller(w http.ResponseWriter, r *http.Request) (string, bool) {
	tok, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	if !ok || strings.TrimSpace(tok) == "" || h.authenticate == nil {
		WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "Sign in to continue"})
		return "", false
	}
	subject, valid := h.authenticate(strings.TrimSpace(tok))
	if !valid || !strings.HasPrefix(subject, "user:") {
		WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "Sign in to continue"})
		return "", false
	}
	return subject, true
}

func submitOnboardingAction(t *Tenant, admin platform.Member, idemKey, schema, typ, id string, payload any, now time.Time) error {
	raw, _ := json.Marshal(payload)
	_, refusal := t.Submit(admin, &pb.Submission{
		TenantId: t.ID, PrincipalId: admin.ID, Authority: controlowner.PlatformApp, IdempotencyKey: idemKey,
		Target: &pb.EntityRef{Type: typ, Id: id}, Schema: &pb.SchemaRef{Name: schema, Version: 1}, Payload: raw,
	}, now)
	if refusal != nil {
		return fmt.Errorf("%s", cmp.Or(refusal.Message, refusal.Error()))
	}
	return nil
}

func applyWorkspaceOnboardingChain(ctx context.Context, t *Tenant, spec runtimeprotocol.TenantSpec, idemKey, lang, tz string, steps []packages.OnboardingStep, now time.Time, onStep func(string) error) (runtimeprotocol.CreateWorkspaceAnswer, error) {
	adminID := spec.Seats[0].ID
	admin, ok := t.member(adminID)
	if !ok {
		return runtimeprotocol.CreateWorkspaceAnswer{}, fmt.Errorf("Workspace administrator seat %s is unavailable", adminID)
	}
	if err := submitOnboardingAction(t, admin, "ws:"+idemKey+":profile", controlowner.SchemaProfileUpdate, controlowner.ProfileType, adminID, map[string]string{"language": lang, "timezone": tz}, now); err != nil {
		return runtimeprotocol.CreateWorkspaceAnswer{}, err
	}
	installedPkgs, installedSpaces := make([]string, 0, len(steps)), map[string]bool{}
	readViews := func() []runtimeprotocol.PackageView {
		return readOnly(t, func(scope *Tenant) []runtimeprotocol.PackageView {
			return scope.App(controlowner.PlatformApp).(interface {
				PackageViews() []runtimeprotocol.PackageView
			}).PackageViews()
		})
	}
	for _, step := range steps {
		views := readViews()
		existing := packages.FindView(views, step.ID, step.Version)
		if existing == nil || existing.Installed == nil || existing.Installed.State != "active" || existing.Installed.Version != step.Version {
			if step.Source == "remote" {
				preview, err := t.InspectPackage(ctx, runtimeprotocol.PackageInspectRequest{URL: step.URL, ExpectedSha256: step.Sha256})
				if err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				admin, _ = t.member(adminID)
				if err := submitOnboardingAction(t, admin, "ws:"+idemKey+":import:"+step.ID, packages.SchemaPackageImport, runtimeprotocol.PackageType, step.ID, map[string]string{"id": step.ID, "digest": preview.Digest}, now); err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
			}
			views = readViews()
			chosen := packages.FindView(views, step.ID, step.Version)
			if chosen == nil {
				return runtimeprotocol.CreateWorkspaceAnswer{}, fmt.Errorf("The exact product version %s@%s is unavailable", step.ID, step.Version)
			}
			admin, _ = t.member(adminID)
			revRes := readOnly(t, func(scope *Tenant) struct {
				r packages.PackageReview
				e error
			} {
				cat := scope.App(controlowner.PlatformApp).(interface {
					LifecycleImpact(platform.Caller, string, []platform.ReleaseAsset) (platform.PackageLifecycleImpact, error)
				})
				caller := scope.caller(admin, scope.App(controlowner.PlatformApp), false)
				r, e := packages.Review{
					Resolver: PublicationResolver(), Blueprint: scope.builders[build.ID].CompleteBlueprintAssets,
					Impact: func(id string, after []platform.ReleaseAsset) (platform.PackageLifecycleImpact, error) {
						return cat.LifecycleImpact(caller, id, after)
					},
				}.Of(views, chosen, false)
				return struct {
					r packages.PackageReview
					e error
				}{r, e}
			})
			if revRes.e != nil {
				return runtimeprotocol.CreateWorkspaceAnswer{}, revRes.e
			}
			if len(revRes.r.Problems) > 0 {
				return runtimeprotocol.CreateWorkspaceAnswer{}, fmt.Errorf("%s", strings.Join(revRes.r.Problems, "; "))
			}
			if err := submitOnboardingAction(t, admin, "ws:"+idemKey+":install:"+step.ID, packages.SchemaPackageInstall, runtimeprotocol.PackageType, step.ID, map[string]string{"id": step.ID, "version": step.Version}, now); err != nil {
				return runtimeprotocol.CreateWorkspaceAnswer{}, err
			}
		}
		ready := false
		for range 64 {
			if readOnly(t, func(scope *Tenant) bool {
				st, refusal := packages.ReferenceReadiness(scope.PackageOwner, step.ID, step.Version, scope.Projection)
				return refusal == nil && st.Ready
			}) {
				ready = true
				break
			}
			t.step(now)
			t.Dispatch(now)
		}
		if !ready {
			return runtimeprotocol.CreateWorkspaceAnswer{}, fmt.Errorf("Package reference records for %s@%s did not finish preparing", step.ID, step.Version)
		}
		installedPkgs = append(installedPkgs, step.ID)
		for _, v := range readViews() {
			if v.Descriptor.ID == step.ID && v.Installed != nil {
				if sp := cmp.Or(v.Installed.Space, v.Installed.Namespace, v.Descriptor.Namespace); sp != "" {
					installedSpaces[sp] = true
				}
			}
		}
	}
	if onStep != nil {
		if err := onStep("after-install"); err != nil {
			return runtimeprotocol.CreateWorkspaceAnswer{}, err
		}
	}
	installedApps := []string{}
	for _, perm := range readOnly(t, func(scope *Tenant) []security.AppPermissions { return scope.Permissions() }) {
		if !installedSpaces[perm.App] {
			continue
		}
		cands := make([]controlowner.AppRoleCandidate, 0, len(perm.Roles))
		for _, r := range perm.Roles {
			cands = append(cands, controlowner.AppRoleCandidate{Role: r.Role, Actions: len(r.Actions)})
		}
		if best := controlowner.BestAppRole(cands); best != "" {
			admin, _ = t.member(adminID)
			if err := submitOnboardingAction(t, admin, "ws:"+idemKey+":grant:"+perm.App, controlowner.SchemaGrant, controlowner.MemberType, adminID, map[string]string{"app": perm.App, "role": best}, now); err != nil {
				return runtimeprotocol.CreateWorkspaceAnswer{}, err
			}
			installedApps = append(installedApps, perm.App)
		}
	}
	slices.Sort(installedApps)
	return runtimeprotocol.CreateWorkspaceAnswer{ID: t.ID, Name: spec.Name, MemberID: adminID, Language: lang, Timezone: tz, InstalledApps: installedApps, InstalledPkgs: installedPkgs}, nil
}

func (d *Deployment) attachWorkspaceOnboarding(host *Host, registry *controlowner.Registry[*Tenant], files platform.FileStore, open, seed func(*Tenant) error, watch func(*Tenant)) {
	stateDir := d.Data
	if stateDir == "" && d.TenantsFile != "" {
		stateDir = filepath.Dir(d.TenantsFile)
	}
	receiptPath := ""
	if stateDir != "" {
		receiptPath = filepath.Join(stateDir, "workspaces-idempotency.json")
	}
	provisioner := controlowner.NewWorkspaceProvisioner(receiptPath)
	host.PackageIndex, host.OnboardingFiles = d.packageIndex, files
	if d.Rebuild == nil && d.RebuildWithCapabilities == nil {
		return
	}
	var createMu sync.Mutex
	host.CreateWorkspace = func(ctx context.Context, req runtimeprotocol.CreateWorkspaceRequest, subject string) (runtimeprotocol.CreateWorkspaceAnswer, bool, error) {
		createMu.Lock()
		defer createMu.Unlock()
		return provisioner.Execute(subject, req, host.Now(),
			func(id string) bool {
				return slices.ContainsFunc(registry.List(), func(t *Tenant) bool { return t.ID == id })
			},
			func(id, name, lang, tz string) (runtimeprotocol.CreateWorkspaceAnswer, error) {
				now := host.Now()
				spec, tpl, err := controlowner.NewTenantSpec(d.Templates, runtimeprotocol.CreateTenantRequest{ID: id, Name: name, Admin: subject, Settings: map[string]string{"name": name, "language": lang, "timezone": tz}}, subject, now)
				if err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				if d.specs == nil {
					d.specs = controlowner.NewSpecs(d.TenantsFile)
				}
				overlay := packages.NewOverlayFiles(files)
				steps, err := packages.ResolveOnboardingPlan(ctx, PublicationResolver(), id, d.packageIndex, runtimeprotocol.OnboardingPackageReviewRequest{ID: req.PackageID, Version: req.PackageVersion, URL: req.PackageURL, Sha256: req.PackageSha256, LibraryURL: req.LibraryURL}, guarded, overlay)
				if err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				if err := d.specs.Stage(spec); err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				committed := false
				defer func() {
					if !committed {
						d.specs.Unstage(spec.ID)
					}
				}()
				t, err := d.rebuildTenant(spec.ID)
				if err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				t.Files = cmp.Or[platform.FileStore](files, overlay)
				if err := open(t); err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				if err := seed(t); err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				if err := t.initializeResources(now); err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				if err := firstDecisions(t, spec, tpl, now); err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				ans, err := applyWorkspaceOnboardingChain(ctx, t, spec, req.IdempotencyKey, lang, tz, steps, now, host.OnWorkspaceStep)
				if err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				if err := d.specs.CommitStage(spec.ID); err != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, err
				}
				registry.Add(t)
				if watch != nil {
					watch(t)
				}
				committed = true
				return ans, nil
			})
	}
}

func (h *Host) routesOnboarding(rt *routes) {
	rt.public(transport.Route{Pattern: "POST /v1/auth/email/code", Summary: "Send a one-time email verification code for sign-up or sign-in", Body: runtimeprotocol.EmailCodeRequest{}, Answer: runtimeprotocol.EmailCodeAnswer{}}, func(w http.ResponseWriter, r *http.Request) {
		now := h.Now()
		h.Accounts.ServeCodeRequest(w, r, h.Accounts != nil && h.Issuer == "", now, func(to, sub, txt, id string) error { return h.sendOnboardingMail(to, sub, txt, id, now) }, nil)
	})
	rt.public(transport.Route{Pattern: "POST /v1/auth/email/verify", Summary: "Verify a one-time email code and issue a local identity session token", Body: runtimeprotocol.EmailVerifyRequest{}, Answer: runtimeprotocol.AuthSession{}}, func(w http.ResponseWriter, r *http.Request) {
		h.Accounts.ServeCodeVerify(w, r, h.Accounts != nil && h.Issuer == "", h.Now(), h.authWorkspaces, nil)
	})
	addAuthRoute := func(route transport.Route, fn http.HandlerFunc) {
		h.routes = append(h.routes, route)
		rt.mux.HandleFunc(route.Pattern, fn)
	}
	addAuthRoute(transport.Route{Pattern: "GET /v1/auth/session", Summary: "The caller's authenticated account and active workspaces before or after joining a tenant", Answer: runtimeprotocol.AuthSession{}}, func(w http.ResponseWriter, r *http.Request) {
		idp.ServeAuthSession(w, r, h.Accounts, h.authenticate, h.authWorkspaces)
	})
	addAuthRoute(transport.Route{Pattern: "GET /v1/onboarding/packages", Summary: "Available marketplace starter application packages before creating a workspace", Answer: runtimeprotocol.OnboardingCatalogAnswer{}}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := h.authenticateCaller(w, r); ok {
			packages.ServeOnboardingCatalog(w, r, h.PackageIndex, guarded, h.OnboardingFiles)
		}
	})
	addAuthRoute(transport.Route{Pattern: "POST /v1/onboarding/packages/review", Summary: "Inspect and review a marketplace starter package and its prerequisites before creating a workspace", Body: runtimeprotocol.OnboardingPackageReviewRequest{}, Answer: runtimeprotocol.OnboardingPackageReviewAnswer{}}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := h.authenticateCaller(w, r); ok {
			packages.ServeOnboardingReview(w, r, PublicationResolver(), h.PackageIndex, guarded, h.OnboardingFiles)
		}
	})
	addAuthRoute(transport.Route{Pattern: "POST /v1/onboarding/workspaces", Summary: "Idempotently create a workspace, install its starter package and grant administrator access", Body: runtimeprotocol.CreateWorkspaceRequest{}, Answer: runtimeprotocol.CreateWorkspaceAnswer{}}, func(w http.ResponseWriter, r *http.Request) {
		if subject, ok := h.authenticateCaller(w, r); ok {
			var fn func(runtimeprotocol.CreateWorkspaceRequest) (runtimeprotocol.CreateWorkspaceAnswer, bool, error)
			if h.CreateWorkspace != nil {
				fn = func(req runtimeprotocol.CreateWorkspaceRequest) (runtimeprotocol.CreateWorkspaceAnswer, bool, error) {
					return h.CreateWorkspace(r.Context(), req, subject)
				}
			}
			controlowner.ServeCreateWorkspace(w, r, subject, fn)
		}
	})
	if h.Development && h.Accounts != nil && h.Accounts.Captured() != nil {
		rt.mux.HandleFunc("GET /v1/dev/mailbox", h.Accounts.ServeDevMailbox)
	}
}
