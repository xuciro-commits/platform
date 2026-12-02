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
	persistence "platformserver/kernel/store"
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

func (h *Host) EnableLocalOnboarding(accounts *idp.Accounts) {
	h.Accounts, h.SelfService = accounts, true
	h.authenticate = accounts.Authenticate(h.Development, func() time.Time { return h.Now() })
	controlowner.UseTokenKey(accounts.Key())
	agentowner.UseTokenKey(accounts.Key())
	h.Mint = func(subject string) string { return accounts.Mint(subject, h.Now()) }
}

func (h *Host) authWorkspaces(subject string) []runtimeprotocol.AuthWorkspace {
	return idp.MemberWorkspaces(h.workspaceIdentities(), subject)
}

func applyWorkspaceOnboardingChain(ctx context.Context, t *Tenant, spec runtimeprotocol.TenantSpec, idemKey, lang, tz string, steps []packages.OnboardingStep, now time.Time, onStep func(string) error) (runtimeprotocol.CreateWorkspaceAnswer, error) {
	adminID := spec.Seats[0].ID
	if _, ok := t.member(adminID); !ok {
		return runtimeprotocol.CreateWorkspaceAnswer{}, fmt.Errorf("Workspace administrator seat %s is unavailable", adminID)
	}
	return packages.ApplyWorkspaceOnboardingChain(ctx, spec, idemKey, lang, tz, steps, packages.OnboardingChainHooks{
		Resolver: PublicationResolver(),
		Submit: func(key, schema, typ, id string, payload any) error {
			admin, _ := t.member(adminID)
			raw, _ := json.Marshal(payload)
			_, refusal := t.Submit(admin, &pb.Submission{TenantId: t.ID, PrincipalId: admin.ID, Authority: controlowner.PlatformApp, IdempotencyKey: key, Target: &pb.EntityRef{Type: typ, Id: id}, Schema: &pb.SchemaRef{Name: schema, Version: 1}, Payload: raw}, now)
			if refusal != nil {
				return fmt.Errorf("%s", cmp.Or(refusal.Message, refusal.Error()))
			}
			return nil
		},
		Views: func() []runtimeprotocol.PackageView {
			return readOnly(t, func(s *Tenant) []runtimeprotocol.PackageView { return s.IdentityOwner.PackageViews() })
		},
		Inspect: t.InspectPackage,
		ReviewCheck: func(views []runtimeprotocol.PackageView, chosen *runtimeprotocol.PackageView) error {
			admin, _ := t.member(adminID)
			return readOnly(t, func(s *Tenant) error {
				r, err := packages.Review{Resolver: PublicationResolver(), Blueprint: s.builders[build.ID].CompleteBlueprintAssets, Impact: func(id string, after []platform.ReleaseAsset) (platform.PackageLifecycleImpact, error) {
					return s.IdentityOwner.LifecycleImpact(s.caller(admin, s.App(controlowner.PlatformApp), false), id, after)
				}}.Of(views, chosen, false)
				if err == nil && len(r.Problems) > 0 {
					err = fmt.Errorf("%s", strings.Join(r.Problems, "; "))
				}
				return err
			})
		},
		WaitReady: func(id, version string) bool {
			for range 64 {
				if readOnly(t, func(s *Tenant) bool {
					st, refusal := packages.ReferenceReadiness(s.PackageOwner, id, version, s.Projection)
					return refusal == nil && st.Ready
				}) {
					return true
				}
				t.step(now)
				t.Dispatch(now)
			}
			return false
		},
		AppRoles: func() []runtimeprotocol.AppRoleGrant {
			return readOnly(t, func(s *Tenant) []runtimeprotocol.AppRoleGrant { return security.AppRoleGrants(s.Permissions()) })
		},
		PickRole: controlowner.BestAppRole,
		OnStep:   onStep,
	})
}

func (d *Deployment) attachWorkspaceOnboarding(host *Host, registry *controlowner.Registry[*Tenant], files platform.FileStore, open func(*Tenant) error, importEntries func(context.Context, string, []Entry) error, seed func(*Tenant) error, watch func(*Tenant)) {
	stateDir, receiptPath := cmp.Or(d.Data, filepath.Dir(d.TenantsFile)), ""
	if stateDir != "" && stateDir != "." {
		receiptPath = filepath.Join(stateDir, "workspaces-idempotency.json")
	}
	provisioner := controlowner.NewWorkspaceProvisioner(receiptPath)
	host.PackageIndex, host.OnboardingFiles = d.packageIndex, files
	host.ExportWorkspace = func(ctx context.Context, t *Tenant, m platform.Member) ([]byte, error) {
		if t.JournalEntries == nil {
			return nil, fmt.Errorf("workspace %s journal is unavailable", t.ID)
		}
		var snapErr error
		var listings []packages.ListingApplication
		snap, refusal := readFromLane(t, ctx, func(view *Tenant) (persistence.WorkspaceExportSnapshot, *platform.Error) {
			var out persistence.WorkspaceExportSnapshot
			refusal := view.authorizer().WorkspaceExportClearance(view.Projection, m)
			if refusal == nil {
				out.Entries, snapErr = t.JournalEntries(ctx, 0)
			}
			if refusal == nil && snapErr == nil {
				out.RecordsDigest, out.BalancesDigest, snapErr = packages.ComputeProjectionDigests(view.Projection)
				out.PackageState, out.Manifest = view.IdentityOwner.PackageState(), controlowner.WorkspaceManifest(view.IdentityOwner, d.specs, t.ID, host.Now())
				listings, _, refusal = platform.Find[packages.ListingApplication](view.automation(controlowner.PlatformApp, false), platform.Query{})
			}
			return out, refusal
		})
		if refusal != nil {
			return nil, t.i18n.Said(refusal, t.Language(m, nil))
		}
		if snapErr != nil {
			return nil, snapErr
		}
		return persistence.RunWorkspaceExport(ctx, acceptedIdentity, t.ID, snap, func(ctx context.Context, st runtimeprotocol.PackageState) ([]runtimeprotocol.WorkspaceArtifactRef, map[string][]byte, error) {
			return packages.CollectWorkspaceArtifacts(ctx, t.ID, st, listings, cmp.Or(t.Files, files))
		})
	}
	if d.Rebuild == nil && d.RebuildWithCapabilities == nil {
		return
	}
	var createMu sync.Mutex
	ensureSpecs := func() {
		if d.specs == nil {
			d.specs = controlowner.NewSpecs(d.TenantsFile)
		}
	}
	finishLive := func(t *Tenant) {
		registry.Add(t)
		if watch != nil {
			watch(t)
		}
	}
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
				ensureSpecs()
				overlay := packages.NewOverlayFiles(files)
				steps, err := packages.ResolveOnboardingPlan(ctx, PublicationResolver(), id, d.packageIndex, runtimeprotocol.OnboardingPackageReviewRequest{ID: req.PackageID, Version: req.PackageVersion, URL: req.PackageURL, Sha256: req.PackageSha256, LibraryURL: req.LibraryURL}, guarded, overlay)
				if err != nil || d.specs.Stage(spec) != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, cmp.Or(err, fmt.Errorf("Workspace %s already exists", id))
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
				for _, step := range []func() error{func() error { return open(t) }, func() error { return seed(t) }, func() error { return t.initializeResources(now) }, func() error { return firstDecisions(t, spec, tpl, now) }} {
					if err := step(); err != nil {
						return runtimeprotocol.CreateWorkspaceAnswer{}, err
					}
				}
				ans, err := applyWorkspaceOnboardingChain(ctx, t, spec, req.IdempotencyKey, lang, tz, steps, now, host.OnWorkspaceStep)
				if err != nil || d.specs.CommitStage(spec.ID) != nil {
					return runtimeprotocol.CreateWorkspaceAnswer{}, cmp.Or(err, fmt.Errorf("commit workspace %s failed", id))
				}
				finishLive(t)
				committed = true
				return ans, nil
			})
	}
	replay := func(ctx context.Context, id string, fs platform.FileStore, blobs map[string][]byte, load func(*Tenant) error) (*Tenant, string, string, error) {
		if err := packages.WriteWorkspaceArtifacts(ctx, fs, blobs); err != nil {
			return nil, "", "", err
		}
		t, err := d.rebuildTenant(id)
		if err == nil {
			t.Files = fs
			err = load(t)
		}
		if err != nil {
			return nil, "", "", err
		}
		rec, bal, err := packages.ComputeProjectionDigests(t.Projection)
		return t, rec, bal, err
	}
	host.ImportWorkspace = func(ctx context.Context, raw []byte, subject string) (runtimeprotocol.ImportWorkspaceAnswer, error) {
		createMu.Lock()
		defer createMu.Unlock()
		ensureSpecs()
		var live *Tenant
		ans, err := persistence.RunWorkspaceImport(ctx, raw, acceptedIdentity, controlowner.ErrWorkspaceForbidden, persistence.WorkspaceImportHooks{
			ValidID: controlowner.ValidTenantID, AlreadyHosted: func(id string) bool { return registry.Current(id) != nil },
			StageSpec: d.specs.Stage, UnstageSpec: d.specs.Unstage, CommitSpec: d.specs.CommitStage,
			TrialReplay: func(ctx context.Context, spec runtimeprotocol.TenantSpec, entries []Entry, blobs map[string][]byte) (string, string, bool, error) {
				trial, rec, bal, err := replay(ctx, spec.ID, packages.NewOverlayFiles(files), blobs, func(t *Tenant) error {
					if err := t.recoverEntries(entries); err != nil || t.quarantined() {
						return fmt.Errorf("workspace archive replay failed: %w", err)
					}
					return nil
				})
				if err != nil {
					return "", "", false, err
				}
				return rec, bal, controlowner.MayImportWorkspace(host.HostAdmins[subject], host.SelfService, trial.IdentityOwner, subject), nil
			},
			PersistAndOpen: func(ctx context.Context, spec runtimeprotocol.TenantSpec, entries []Entry, blobs map[string][]byte) (name, rec, bal string, err error) {
				live, rec, bal, err = replay(ctx, spec.ID, files, blobs, func(t *Tenant) error {
					if err := importEntries(ctx, spec.ID, entries); err != nil {
						return err
					}
					if err := open(t); err != nil {
						return err
					}
					return t.recoveryComplete(host.Now())
				})
				if err != nil {
					return "", "", "", err
				}
				return live.IdentityOwner.TenantRecord().Name, rec, bal, nil
			},
		})
		if err == nil && live != nil {
			finishLive(live)
		}
		return ans, err
	}
}

func (h *Host) routesOnboarding(rt *routes) {
	rt.authorized(transport.Route{Pattern: "GET /v1/workspace/export", Summary: "Export this workspace's accepted journal, referenced package artifacts and SHA-256 manifest without credentials"}, controlowner.PlatformApp, []string{controlowner.Admin}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		controlowner.ServeWorkspaceExport(w, r, t.ID, t, m, h.ExportWorkspace)
	})
	rt.authorized(transport.Route{Pattern: "POST /v1/workspace/delete", Summary: "Delete this workspace into a 30-day grace period; sign-in and writes stop while data is kept", Body: runtimeprotocol.WorkspaceDeleteRequest{}, Answer: runtimeprotocol.WorkspaceLifecycleAnswer{}}, controlowner.PlatformApp, []string{controlowner.Admin}, func(w http.ResponseWriter, r *http.Request, m platform.Member, t *Tenant) {
		controlowner.ServeWorkspaceDelete(w, r, t.ID, m, h.Now(), t.applyLifecycle, t.console.GraceWindow)
	})
	var devMail http.HandlerFunc
	if h.Development && h.Accounts != nil && h.Accounts.Captured() != nil {
		devMail = h.Accounts.ServeDevMailbox
	}
	transport.OnboardingTransport{
		Authenticate: func(r *http.Request) (string, bool) {
			return idp.AuthenticateUser(r.Header.Get("Authorization"), h.authenticate)
		},
		EmailCode: func(w http.ResponseWriter, r *http.Request) {
			now := h.Now()
			h.Accounts.ServeCodeRequest(w, r, h.Accounts != nil && h.Issuer == "", now, func(to, sub, txt, id string) error {
				return actions.SendOnboardingMail(h.MailEndpoint, guarded, to, sub, txt, id, now)
			}, nil)
		},
		EmailVerify: func(w http.ResponseWriter, r *http.Request) {
			h.Accounts.ServeCodeVerify(w, r, h.Accounts != nil && h.Issuer == "", h.Now(), h.authWorkspaces, nil)
		},
		AuthSession: func(w http.ResponseWriter, r *http.Request) {
			idp.ServeAuthSession(w, r, h.Accounts, h.authenticate, h.authWorkspaces)
		},
		Catalog: func(w http.ResponseWriter, r *http.Request) {
			packages.ServeOnboardingCatalog(w, r, h.PackageIndex, guarded, h.OnboardingFiles)
		},
		PackageReview: func(w http.ResponseWriter, r *http.Request) {
			packages.ServeOnboardingReview(w, r, PublicationResolver(), h.PackageIndex, guarded, h.OnboardingFiles)
		},
		Create: func(w http.ResponseWriter, r *http.Request, subject string) {
			controlowner.ServeCreateWorkspace(w, r, subject, h.CreateWorkspace)
		},
		Import: func(w http.ResponseWriter, r *http.Request, subject string) {
			controlowner.ServeWorkspaceImport(w, r, subject, h.ImportWorkspace)
		},
		DevMailbox: devMail,
	}.Register(rt.public, func(route transport.Route, fn http.HandlerFunc) {
		h.routes = append(h.routes, route)
		rt.mux.HandleFunc(route.Pattern, fn)
	}, rt.mux)
}
