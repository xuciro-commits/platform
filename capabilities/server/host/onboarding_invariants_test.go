package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	runtimeprotocol "platformserver/kernel/protocol"
	persistence "platformserver/kernel/store"
	"platformserver/kernel/transport"
	"platformserver/platform"
	"platformserver/services/actions"
	automation "platformserver/services/automate/runtime"
	fileowner "platformserver/services/data/blobs"
	"platformserver/services/devops/packages"
	controlowner "platformserver/services/security/control"
	"platformserver/services/security/idp"
	enterprise "platformserver/services/security/organization"
	"platformserver/services/work"
)

func TestInvariantOnboardingEmailVerificationAndRateLimits(t *testing.T) {
	now := invariantClock
	key, err := idp.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := idp.NewLocal(key)
	if err != nil {
		t.Fatal(err)
	}
	mailbox, err := idp.StartLoopbackMailbox(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mailbox.Close() })

	live := newInvariantTenant(t, "onboarding-51a", runtimeprotocol.Seat{
		Subjects: []string{"user:alice@example.test"},
		Member:   platform.Member{ID: "alice", Roles: map[string]string{"platform": "admin"}},
	})
	live.settings.Defaults(map[string]string{"name": "晨星制造"})

	accounts := idp.NewAccounts(signer, idp.AccountOptions{
		Path:          t.TempDir() + "/idp-accounts.json",
		TokenTTL:      12 * time.Hour,
		CodeTTL:       10 * time.Minute,
		MaxCodesEmail: 3,
		MaxCodesIP:    6,
		MaxVerifyIP:   10,
		RateWindow:    10 * time.Minute,
		Captured:      mailbox,
	})
	h := NewHost(nil, live.Tenant)
	h.Now = func() time.Time { return now }
	h.Development = true
	h.MailEndpoint = mailbox.Endpoint()
	h.EnableLocalOnboarding(accounts)
	handler := h.Handler()

	callJSON := func(method, path, ip, bearer string, body any) (*httptest.ResponseRecorder, []byte) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.RemoteAddr = ip + ":54321"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec, rec.Body.Bytes()
	}

	rec, raw := callJSON(http.MethodGet, "/v1/sign-in", "127.0.0.1", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/sign-in status = %d: %s", rec.Code, raw)
	}
	var signIn transport.SignIn
	if err := json.Unmarshal(raw, &signIn); err != nil || !signIn.LocalAuth {
		t.Fatalf("expected localAuth=true in /v1/sign-in, got %+v (err=%v)", signIn, err)
	}

	rec, raw = callJSON(http.MethodPost, "/v1/auth/email/code", "198.51.100.10", "", runtimeprotocol.EmailCodeRequest{Email: "  Alice@Example.TEST "})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/auth/email/code status = %d: %s", rec.Code, raw)
	}
	var codeAns runtimeprotocol.EmailCodeAnswer
	if err := json.Unmarshal(raw, &codeAns); err != nil || codeAns.ExpiresInSeconds != 600 {
		t.Fatalf("unexpected code answer: %+v (err=%v)", codeAns, err)
	}

	rec, raw = callJSON(http.MethodGet, "/v1/dev/mailbox?to=alice@example.test", "127.0.0.1", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/dev/mailbox status = %d: %s", rec.Code, raw)
	}
	var letters []runtimeprotocol.CapturedMail
	if err := json.Unmarshal(raw, &letters); err != nil || len(letters) != 1 {
		t.Fatalf("expected 1 captured letter via SMTP, got %d (err=%v): %s", len(letters), err, raw)
	}
	digits := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(letters[0].Text)
	if len(digits) < 2 {
		t.Fatalf("letter body lacks 6-digit code: %q", letters[0].Text)
	}
	firstCode := digits[1]

	now = now.Add(10 * time.Minute)
	rec, raw = callJSON(http.MethodPost, "/v1/auth/email/verify", "198.51.100.10", "", runtimeprotocol.EmailVerifyRequest{
		Email: "alice@example.test",
		Code:  firstCode,
	})
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusBadRequest {
		t.Fatalf("expected expired code to fail after 10m, got %d: %s", rec.Code, raw)
	}

	now = now.Add(time.Minute)
	rec, raw = callJSON(http.MethodPost, "/v1/auth/email/code", "198.51.100.10", "", runtimeprotocol.EmailCodeRequest{Email: "alice@example.test"})
	if rec.Code != http.StatusOK {
		t.Fatalf("second code request failed: %d %s", rec.Code, raw)
	}
	_, raw = callJSON(http.MethodGet, "/v1/dev/mailbox?to=alice@example.test", "127.0.0.1", "", nil)
	_ = json.Unmarshal(raw, &letters)
	if len(letters) != 2 {
		t.Fatalf("expected 2 captured letters, got %d", len(letters))
	}
	secondCode := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(letters[len(letters)-1].Text)[1]

	now = now.Add(2 * time.Minute)
	rec, raw = callJSON(http.MethodPost, "/v1/auth/email/verify", "198.51.100.10", "", runtimeprotocol.EmailVerifyRequest{
		Email: "ALICE@EXAMPLE.TEST",
		Code:  secondCode,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("verify fresh code failed: %d %s", rec.Code, raw)
	}
	var firstSession runtimeprotocol.AuthSession
	if err := json.Unmarshal(raw, &firstSession); err != nil {
		t.Fatal(err)
	}
	if firstSession.Token == "" || firstSession.AccountID == "" || firstSession.Email != "alice@example.test" || firstSession.Subject != "user:alice@example.test" {
		t.Fatalf("unexpected verified session: %+v", firstSession)
	}
	if len(firstSession.Tenants) != 1 || firstSession.Tenants[0].ID != "onboarding-51a" || firstSession.Tenants[0].Name != "晨星制造" {
		t.Fatalf("expected tenant membership in verified session, got %+v", firstSession.Tenants)
	}

	rec, raw = callJSON(http.MethodPost, "/v1/auth/email/verify", "198.51.100.10", "", runtimeprotocol.EmailVerifyRequest{
		Email: "alice@example.test",
		Code:  secondCode,
	})
	if rec.Code == http.StatusOK {
		t.Fatalf("reused one-time code was accepted a second time: %s", raw)
	}

	rec, _ = callJSON(http.MethodGet, "/v1/auth/session", "198.51.100.10", "user:alice@example.test", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned user subject bearer token must be rejected, got %d", rec.Code)
	}

	rec, raw = callJSON(http.MethodGet, "/v1/auth/session", "198.51.100.10", firstSession.Token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/auth/session failed: %d %s", rec.Code, raw)
	}

	rec, raw = callJSON(http.MethodPost, "/v1/auth/email/code", "198.51.100.11", "", runtimeprotocol.EmailCodeRequest{Email: "alice@example.test"})
	if rec.Code != http.StatusOK {
		t.Fatalf("re-signup code request failed: %d %s", rec.Code, raw)
	}
	_, raw = callJSON(http.MethodGet, "/v1/dev/mailbox?to=alice@example.test", "127.0.0.1", "", nil)
	_ = json.Unmarshal(raw, &letters)
	thirdCode := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(letters[len(letters)-1].Text)[1]
	rec, raw = callJSON(http.MethodPost, "/v1/auth/email/verify", "198.51.100.11", "", runtimeprotocol.EmailVerifyRequest{
		Email: "alice@example.test",
		Code:  thirdCode,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("re-signup verify failed: %d %s", rec.Code, raw)
	}
	var secondSession runtimeprotocol.AuthSession
	_ = json.Unmarshal(raw, &secondSession)
	if secondSession.AccountID != firstSession.AccountID || secondSession.Subject != firstSession.Subject || accounts.Count() != 1 {
		t.Fatalf("same email created a second account: first=%+v second=%+v count=%d", firstSession, secondSession, accounts.Count())
	}

	for i := 0; i < 2; i++ {
		rec, _ = callJSON(http.MethodPost, "/v1/auth/email/code", "198.51.100.20", "", runtimeprotocol.EmailCodeRequest{Email: "alice@example.test"})
	}
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected per-email rate limit 429 with Retry-After, got %d (Retry-After=%q)", rec.Code, rec.Header().Get("Retry-After"))
	}

	for i := 0; i < 7; i++ {
		email := "stranger-" + string(rune('a'+i)) + "@example.test"
		rec, _ = callJSON(http.MethodPost, "/v1/auth/email/code", "203.0.113.77", "", runtimeprotocol.EmailCodeRequest{Email: email})
	}
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected per-IP rate limit 429 with Retry-After, got %d (Retry-After=%q)", rec.Code, rec.Header().Get("Retry-After"))
	}

	prod := NewHost(nil, live.Tenant)
	prod.Development = false
	prod.MailEndpoint = mailbox.Endpoint()
	prod.EnableLocalOnboarding(accounts)
	prodRec := httptest.NewRecorder()
	prodReq := httptest.NewRequest(http.MethodGet, "/v1/dev/mailbox?to=alice@example.test", nil)
	prodReq.RemoteAddr = "127.0.0.1:54321"
	prod.Handler().ServeHTTP(prodRec, prodReq)
	if prodRec.Code != http.StatusNotFound {
		t.Fatalf("non-development host exposed /v1/dev/mailbox: got %d", prodRec.Code)
	}
	if strings.Contains(firstSession.Token, ".") == false {
		t.Fatalf("expected signed JWT from local IDP, got %q", firstSession.Token)
	}
}

func newOnboardingTestHost(t testing.TB, d *Deployment, accounts *idp.Accounts, mail runtimeprotocol.MailChannel) (*Host, error) {
	t.Helper()
	var files platform.FileStore
	if d.Files != "" {
		store, err := fileowner.NewFiles(t.Context(), d.Files)
		if err != nil {
			return nil, err
		}
		files = store
	}
	entriesByTenant := map[string][]Entry{}
	registry := controlowner.NewRegistry([]*Tenant{}, func(tn *Tenant) string { return tn.ID }, func(tn *Tenant) bool { return tn.quarantined() })
	h := NewHost(nil)
	h.Development = true
	h.tenantsFrom = registry.List
	h.Templates = d.Templates
	h.MailEndpoint = mail
	h.EnableLocalOnboarding(accounts)
	d.attachWorkspaceOnboarding(h, registry, files, func(tn *Tenant) error {
		existing := slices.Clone(entriesByTenant[tn.ID])
		if len(existing) > 0 {
			if err := tn.recoverEntries(existing); err != nil {
				return err
			}
		}
		tn.RuntimePosition = func() int64 { return int64(len(entriesByTenant[tn.ID])) }
		tn.JournalEntries = func(_ context.Context, after int64) ([]persistence.Entry, error) {
			list := entriesByTenant[tn.ID]
			if after >= int64(len(list)) {
				return nil, nil
			}
			return slices.Clone(list[after:]), nil
		}
		tn.AcceptResult = func(_ context.Context, e Entry, _, _ string) (*persistence.AcceptedWrite, error) {
			entriesByTenant[tn.ID] = append(entriesByTenant[tn.ID], e)
			return &persistence.AcceptedWrite{Body: e.Body}, nil
		}
		tn.AcceptResults = func(batch []persistence.AcceptedAppend) ([][]byte, error) {
			raw := make([][]byte, len(batch))
			for i, item := range batch {
				entriesByTenant[tn.ID] = append(entriesByTenant[tn.ID], item.Entry)
				raw[i] = item.Entry.Body
			}
			return raw, nil
		}
		return nil
	}, func(_ context.Context, tenant string, entries []Entry) error {
		if len(entriesByTenant[tenant]) > 0 {
			return fmt.Errorf("tenant %s already exists", tenant)
		}
		entriesByTenant[tenant] = slices.Clone(entries)
		return nil
	}, func(*Tenant) error { return nil }, nil)
	return h, nil
}

func TestInvariantOnboardingCreateWorkspaceIdempotentChain(t *testing.T) {
	packages.SetAllowLoopback(true)
	t.Cleanup(func() { packages.SetAllowLoopback(false) })

	readPkg := func(name string) ([]byte, string, string) {
		raw, err := os.ReadFile(fixturePath(t, name))
		if err != nil {
			t.Fatal(err)
		}
		var desc platform.PackageDescriptor
		if err := json.Unmarshal(raw, &desc); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		return raw, desc.Version, fmt.Sprintf("sha256:%x", sum)
	}
	crmRaw, crmVer, crmSha := readPkg("crm")
	projRaw, projVer, projSha := readPkg("projects")
	assetsRaw, assetsVer, assetsSha := readPkg("assets")
	partyRaw, partyVer, partySha := readPkg("party")
	geoRaw, geoVer, geoSha := readPkg("geo")

	var failTargetPkg atomic.Bool
	catalogSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": 1,
				"title":   "Official fixture catalog",
				"packages": []map[string]any{
					{"id": "assets", "version": assetsVer, "title": "Assets", "kind": "application", "url": "./assets.json", "sha256": assetsSha, "listing": map[string]any{"stage": "test", "industries": []string{"general"}, "capabilities": []string{"accounting"}}},
					{"id": "crm", "version": crmVer, "title": "CRM", "kind": "application", "url": "./crm.json", "sha256": crmSha, "listing": map[string]any{"stage": "preview", "industries": []string{"general"}, "capabilities": []string{"sales"}}},
					{"id": "geo", "version": geoVer, "title": "Places", "kind": "master-data", "url": "./geo.json", "sha256": geoSha, "listing": map[string]any{"stage": "preview", "industries": []string{"general"}, "capabilities": []string{"operations"}}},
					{"id": "party", "version": partyVer, "title": "Business partners", "kind": "master-data", "url": "./party.json", "sha256": partySha, "listing": map[string]any{"stage": "preview", "industries": []string{"general"}, "capabilities": []string{"sales"}}},
					{"id": "projects", "version": projVer, "title": "Projects", "kind": "application", "url": "./projects.json", "sha256": projSha, "listing": map[string]any{"stage": "preview", "industries": []string{"professional-services"}, "capabilities": []string{"projects"}}},
				},
			})
		case "/crm.json":
			if failTargetPkg.Load() {
				http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(crmRaw)
		case "/projects.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(projRaw)
		case "/assets.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(assetsRaw)
		case "/party.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(partyRaw)
		case "/geo.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(geoRaw)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(catalogSrv.Close)

	workDir := t.TempDir()
	tenantsPath := filepath.Join(workDir, "tenants.json")
	if err := os.WriteFile(tenantsPath, []byte("[]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mailbox, err := idp.StartLoopbackMailbox(workDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mailbox.Close() })
	key, err := idp.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := idp.NewLocal(key)
	if err != nil {
		t.Fatal(err)
	}
	accounts := idp.NewAccounts(signer, idp.AccountOptions{
		Path:     filepath.Join(workDir, "idp-accounts.json"),
		TokenTTL: 12 * time.Hour,
		Captured: mailbox,
	})

	deploy := &Deployment{}
	deploy.TenantsFile = tenantsPath
	deploy.Files = "file://" + filepath.Join(workDir, "files")
	deploy.Rebuild = func(id string) (*Tenant, error) {
		return func() *Tenant {
			seats := deploy.SeatsFor(id)
			svc := []platform.Service{
				enterprise.New(id, actions.NewAuthority, platform.OrgSeed{Memberships: controlowner.Memberships(seats)}),
				work.New(id, actions.NewAuthority),
				automation.New(id, actions.NewAuthority, PublicationResolver()),
			}
			return newInvariantTenantSetup(t, id, svc, seats...).Tenant
		}(), nil
	}
	_ = deploy.Tenants(runtimeprotocol.TenantSpec{})
	h, err := newOnboardingTestHost(t, deploy, accounts, mailbox.Endpoint())
	if err != nil {
		t.Fatal(err)
	}
	handler := h.Handler()

	call := func(method, path, bearer, tenantHdr string, body any) (*httptest.ResponseRecorder, []byte) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.RemoteAddr = "127.0.0.1:54321"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if tenantHdr != "" {
			req.Header.Set(TenantHeader, tenantHdr)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec, rec.Body.Bytes()
	}

	rec, raw := call(http.MethodPost, "/v1/auth/email/code", "", "", runtimeprotocol.EmailCodeRequest{Email: "founder@example.test"})
	if rec.Code != http.StatusOK {
		t.Fatalf("code request failed: %d %s", rec.Code, raw)
	}
	_, raw = call(http.MethodGet, "/v1/dev/mailbox?to=founder@example.test", "", "", nil)
	var letters []runtimeprotocol.CapturedMail
	_ = json.Unmarshal(raw, &letters)
	code := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(letters[len(letters)-1].Text)[1]
	rec, raw = call(http.MethodPost, "/v1/auth/email/verify", "", "", runtimeprotocol.EmailVerifyRequest{Email: "founder@example.test", Code: code})
	if rec.Code != http.StatusOK {
		t.Fatalf("verify failed: %d %s", rec.Code, raw)
	}
	var session runtimeprotocol.AuthSession
	_ = json.Unmarshal(raw, &session)

	catalogURL := catalogSrv.URL + "/catalog.json"
	rec, raw = call(http.MethodGet, "/v1/onboarding/packages?libraryUrl="+catalogURL, session.Token, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/onboarding/packages failed: %d %s", rec.Code, raw)
	}
	var catalogAns runtimeprotocol.OnboardingCatalogAnswer
	if err := json.Unmarshal(raw, &catalogAns); err != nil {
		t.Fatal(err)
	}
	if catalogAns.PreselectedID != "crm" || len(catalogAns.Packages) != 2 {
		t.Fatalf("expected preselectedId=crm and 2 released application packages, got %+v", catalogAns)
	}

	rec, raw = call(http.MethodPost, "/v1/onboarding/packages/review", session.Token, "", runtimeprotocol.OnboardingPackageReviewRequest{
		ID:         catalogAns.PreselectedID,
		Version:    catalogAns.Packages[0].Version,
		URL:        catalogAns.Packages[0].URL,
		Sha256:     catalogAns.Packages[0].Sha256,
		LibraryURL: catalogURL,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/onboarding/packages/review failed: %d %s", rec.Code, raw)
	}
	var reviewAns runtimeprotocol.OnboardingPackageReviewAnswer
	if err := json.Unmarshal(raw, &reviewAns); err != nil {
		t.Fatal(err)
	}
	if len(reviewAns.Problems) != 0 || len(reviewAns.Dependencies) != 2 || len(reviewAns.Roles) == 0 {
		t.Fatalf("unexpected starter package review: %+v", reviewAns)
	}

	wsReq := runtimeprotocol.CreateWorkspaceRequest{
		IdempotencyKey: "idem-ws-1",
		ID:             "chenxing",
		Name:           "晨星科技",
		Language:       "zh-CN",
		Timezone:       "Asia/Shanghai",
		PackageID:      catalogAns.PreselectedID,
		PackageVersion: catalogAns.Packages[0].Version,
		PackageURL:     catalogAns.Packages[0].URL,
		PackageSha256:  catalogAns.Packages[0].Sha256,
		LibraryURL:     catalogURL,
	}

	failTargetPkg.Store(true)
	rec, raw = call(http.MethodPost, "/v1/onboarding/workspaces", session.Token, "", wsReq)
	if rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
		t.Fatalf("expected failed package fetch to abort workspace creation, got %d: %s", rec.Code, raw)
	}
	if len(h.currentTenants()) != 0 {
		t.Fatalf("half-created tenant leaked into active registry: %d", len(h.currentTenants()))
	}
	savedTenants, _ := os.ReadFile(tenantsPath)
	if strings.TrimSpace(string(savedTenants)) != "[]" {
		t.Fatalf("half-created tenant leaked into tenants.json: %s", savedTenants)
	}

	failTargetPkg.Store(false)
	var failAfterInstall atomic.Bool
	failAfterInstall.Store(true)
	h.OnWorkspaceStep = func(step string) error {
		if step == "after-install" && failAfterInstall.Swap(false) {
			return fmt.Errorf("simulated mid-chain interruption")
		}
		return nil
	}
	rec, raw = call(http.MethodPost, "/v1/onboarding/workspaces", session.Token, "", wsReq)
	if rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
		t.Fatalf("expected mid-chain interruption to fail cleanly, got %d: %s", rec.Code, raw)
	}
	if len(h.currentTenants()) != 0 {
		t.Fatalf("mid-chain failure left half-created tenant visible: %d", len(h.currentTenants()))
	}
	rec, raw = call(http.MethodGet, "/v1/auth/session", session.Token, "", nil)
	_ = json.Unmarshal(raw, &session)
	if len(session.Tenants) != 0 {
		t.Fatalf("expected 0 visible workspaces after aborted attempt, got %+v", session.Tenants)
	}

	rec, raw = call(http.MethodPost, "/v1/onboarding/workspaces", session.Token, "", wsReq)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("retry with same idempotency key failed: %d %s", rec.Code, raw)
	}
	var created runtimeprotocol.CreateWorkspaceAnswer
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	if created.ID != "chenxing" || created.Name != "晨星科技" || created.Language != "zh-CN" || created.Timezone != "Asia/Shanghai" {
		t.Fatalf("unexpected workspace answer: %+v", created)
	}
	if len(created.InstalledPkgs) != 3 {
		t.Fatalf("expected 3 installed packages (geo, party, crm), got %+v", created.InstalledPkgs)
	}

	rec, raw = call(http.MethodPost, "/v1/onboarding/workspaces", session.Token, "", wsReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("idempotent replay expected 200 OK, got %d: %s", rec.Code, raw)
	}
	var replayed runtimeprotocol.CreateWorkspaceAnswer
	_ = json.Unmarshal(raw, &replayed)
	if replayed.ID != created.ID || len(h.currentTenants()) != 1 {
		t.Fatalf("idempotent replay duplicated or altered workspace: replayed=%+v tenants=%d", replayed, len(h.currentTenants()))
	}

	conflictReq := wsReq
	conflictReq.Name = "另一家公司"
	rec, _ = call(http.MethodPost, "/v1/onboarding/workspaces", session.Token, "", conflictReq)
	if rec.Code != http.StatusConflict {
		t.Fatalf("reusing idempotency key with different payload must return 409, got %d", rec.Code)
	}

	rec, raw = call(http.MethodGet, "/v1/applications", session.Token, "chenxing", nil)
	if rec.Code != http.StatusOK || !strings.Contains(string(raw), `"crm"`) {
		t.Fatalf("founder should immediately see installed CRM app, got %d: %s", rec.Code, raw)
	}
	rec, raw = call(http.MethodGet, "/v1/me", session.Token, "chenxing", nil)
	if rec.Code != http.StatusOK || !strings.Contains(string(raw), `"zh-CN"`) || !strings.Contains(string(raw), `"Asia/Shanghai"`) {
		t.Fatalf("founder /v1/me missing language/timezone settings: %d %s", rec.Code, raw)
	}
}

func TestInvariantOnboardingInviteByEmailAndLinkRevokeExpiry(t *testing.T) {
	if persistence.FormatEpoch < persistence.FrozenEpoch {
		t.Fatalf("format epoch %d below frozen floor %d", persistence.FormatEpoch, persistence.FrozenEpoch)
	}
	now := invariantClock
	workDir := t.TempDir()
	mailbox, err := idp.StartLoopbackMailbox(workDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mailbox.Close() })
	t.Setenv("PLATFORM_PUBLIC_URL", "http://127.0.0.1:19400")

	key, err := idp.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := idp.NewLocal(key)
	if err != nil {
		t.Fatal(err)
	}
	accounts := idp.NewAccounts(signer, idp.AccountOptions{
		Path:     filepath.Join(workDir, "idp-accounts.json"),
		TokenTTL: 12 * time.Hour,
		Captured: mailbox,
	})

	adminSeat := runtimeprotocol.Seat{
		Subjects: []string{"user:founder@chenxing.test"},
		Member:   platform.Member{ID: "founder", Roles: map[string]string{"platform": "admin"}},
	}
	live := newInvariantTenant(t, "chenxing", adminSeat)
	live.settings.Defaults(map[string]string{"name": "晨星科技"})

	actions.SetDefaultIdentityMail(mailbox.Endpoint())
	t.Cleanup(func() { actions.SetDefaultIdentityMail(runtimeprotocol.MailChannel{}) })

	h := NewHost(nil, live.Tenant)
	h.Now = func() time.Time { return now }
	h.Development = true
	h.MailEndpoint = mailbox.Endpoint()
	h.EnableLocalOnboarding(accounts)
	handler := h.Handler()

	call := func(method, path, bearer, tenantHdr string, body any) (*httptest.ResponseRecorder, []byte) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.RemoteAddr = "127.0.0.1:54321"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if tenantHdr != "" {
			req.Header.Set(TenantHeader, tenantHdr)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec, rec.Body.Bytes()
	}

	signUp := func(email string) runtimeprotocol.AuthSession {
		t.Helper()
		rec, raw := call(http.MethodPost, "/v1/auth/email/code", "", "", runtimeprotocol.EmailCodeRequest{Email: email})
		if rec.Code != http.StatusOK {
			t.Fatalf("code request for %s failed: %d %s", email, rec.Code, raw)
		}
		_, raw = call(http.MethodGet, "/v1/dev/mailbox?to="+email, "", "", nil)
		var letters []runtimeprotocol.CapturedMail
		_ = json.Unmarshal(raw, &letters)
		if len(letters) == 0 {
			t.Fatalf("no verification email for %s", email)
		}
		code := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(letters[len(letters)-1].Text)[1]
		rec, raw = call(http.MethodPost, "/v1/auth/email/verify", "", "", runtimeprotocol.EmailVerifyRequest{Email: email, Code: code})
		if rec.Code != http.StatusOK {
			t.Fatalf("verify for %s failed: %d %s", email, rec.Code, raw)
		}
		var sess runtimeprotocol.AuthSession
		if err := json.Unmarshal(raw, &sess); err != nil {
			t.Fatal(err)
		}
		return sess
	}

	founderSess := signUp("founder@chenxing.test")
	admin, _ := live.Member("founder")
	submitAs := func(schema, typ, id string, payload any) {
		t.Helper()
		sub := live.submission(schema, typ, id, payload)
		sub.Authority, sub.PrincipalId = "platform", "founder"
		if _, refusal := live.Submit(admin, sub, now); refusal != nil {
			t.Fatalf("%s(%s): %v", schema, id, refusal)
		}
	}

	submitAs(controlowner.SchemaInvite, controlowner.MemberType, "colleague-email", map[string]any{"subject": "user:colleague1@chenxing.test"})
	submitAs(controlowner.SchemaGrant, controlowner.MemberType, "colleague-email", map[string]any{"app": "build", "role": "builder"})
	submitAs(controlowner.SchemaInviteSend, controlowner.MemberType, "colleague-email", map[string]any{"expiresInDays": 3})
	live.Dispatch(now)

	_, raw := call(http.MethodGet, "/v1/dev/mailbox?to=colleague1@chenxing.test", "", "", nil)
	var inviteLetters []runtimeprotocol.CapturedMail
	_ = json.Unmarshal(raw, &inviteLetters)
	if len(inviteLetters) != 1 || !strings.Contains(inviteLetters[0].Text, "/signup") {
		t.Fatalf("expected invitation email pointing to /signup, got %+v", inviteLetters)
	}

	submitAs(controlowner.SchemaInvite, controlowner.MemberType, "colleague-revoked", map[string]any{"subject": "user:revoked@chenxing.test"})
	submitAs(controlowner.SchemaInviteSend, controlowner.MemberType, "colleague-revoked", map[string]any{"expiresInDays": 7})
	submitAs(controlowner.SchemaInviteRevoke, controlowner.MemberType, "colleague-revoked", map[string]any{})
	revokedSess := signUp("revoked@chenxing.test")
	rec, _ := call(http.MethodPost, "/v1/auth/invitations/chenxing/accept", revokedSess.Token, "", map[string]any{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("revoked email invitation must fail with 403, got %d", rec.Code)
	}

	submitAs(controlowner.SchemaInvite, controlowner.MemberType, "colleague-short", map[string]any{"subject": "user:short@chenxing.test"})
	submitAs(controlowner.SchemaInviteSend, controlowner.MemberType, "colleague-short", map[string]any{"expiresInDays": 1})

	colleague1Sess := signUp("colleague1@chenxing.test")
	rec, raw = call(http.MethodPost, "/v1/auth/invitations/chenxing/accept", colleague1Sess.Token, "", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("colleague1 accept failed: %d %s", rec.Code, raw)
	}
	if m1, ok := live.Member("colleague-email"); !ok || !m1.Active() || !m1.Holds("build", "builder") {
		t.Fatalf("colleague1 should hold build:builder after accepting email invite, got %+v", m1)
	}

	rec, _ = call(http.MethodGet, "/v1/invite-links", colleague1Sess.Token, "chenxing", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin must not read invite links, got %d", rec.Code)
	}

	submitAs(controlowner.SchemaInviteLinkCreate, controlowner.InviteLinkType, "link-active", map[string]any{
		"label":         "Engineering link",
		"grants":        []map[string]string{{"app": "build", "role": "builder"}},
		"expiresInDays": 7,
	})
	submitAs(controlowner.SchemaInviteLinkCreate, controlowner.InviteLinkType, "link-revoked", map[string]any{
		"label":         "Revoked link",
		"grants":        []map[string]string{{"app": "build", "role": "user"}},
		"expiresInDays": 7,
	})
	submitAs(controlowner.SchemaInviteLinkCreate, controlowner.InviteLinkType, "link-short", map[string]any{
		"label":         "1-day link",
		"grants":        []map[string]string{{"app": "build", "role": "user"}},
		"expiresInDays": 1,
	})

	rec, raw = call(http.MethodGet, "/v1/invite-links", founderSess.Token, "chenxing", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("founder GET /v1/invite-links failed: %d %s", rec.Code, raw)
	}
	var links []runtimeprotocol.InviteLinkView
	if err := json.Unmarshal(raw, &links); err != nil || len(links) != 3 {
		t.Fatalf("expected 3 invite links, got %d (err=%v): %s", len(links), err, raw)
	}
	tokenByID := map[string]string{}
	for _, item := range links {
		if !strings.HasPrefix(item.Token, "inv_") {
			t.Fatalf("expected inv_ token on active link %s, got %+v", item.ID, item)
		}
		tokenByID[item.ID] = item.Token
	}

	submitAs(controlowner.SchemaInviteLinkRevoke, controlowner.InviteLinkType, "link-revoked", map[string]any{})
	rec, _ = call(http.MethodGet, "/v1/auth/invite-links/"+tokenByID["link-revoked"], "", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("revoked invite link preview must return 404, got %d", rec.Code)
	}

	colleague2Sess := signUp("colleague2@chenxing.test")
	rec, _ = call(http.MethodPost, "/v1/auth/invite-links/"+tokenByID["link-revoked"]+"/accept", colleague2Sess.Token, "", map[string]any{})
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Fatalf("revoked invite link accept must fail, got %d", rec.Code)
	}

	now = now.Add(36 * time.Hour)
	shortSess := signUp("short@chenxing.test")
	rec, _ = call(http.MethodPost, "/v1/auth/invitations/chenxing/accept", shortSess.Token, "", map[string]any{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expired 1-day email invite must fail with 403, got %d", rec.Code)
	}
	rec, _ = call(http.MethodGet, "/v1/auth/invite-links/"+tokenByID["link-short"], "", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expired 1-day invite link preview must return 404, got %d", rec.Code)
	}
	rec, _ = call(http.MethodPost, "/v1/auth/invite-links/"+tokenByID["link-short"]+"/accept", shortSess.Token, "", map[string]any{})
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Fatalf("expired 1-day invite link accept must fail, got %d", rec.Code)
	}

	rec, raw = call(http.MethodGet, "/v1/auth/invite-links/"+tokenByID["link-active"], "", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("active link preview failed: %d %s", rec.Code, raw)
	}
	var preview runtimeprotocol.InviteLinkPreview
	if err := json.Unmarshal(raw, &preview); err != nil || preview.Workspace.ID != "chenxing" || preview.Workspace.Name != "晨星科技" || len(preview.Grants) != 1 {
		t.Fatalf("unexpected link preview: %+v (err=%v)", preview, err)
	}

	colleague2Sess = signUp("colleague2@chenxing.test")
	rec, raw = call(http.MethodPost, "/v1/auth/invite-links/"+tokenByID["link-active"]+"/accept", colleague2Sess.Token, "", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("colleague2 accept invite link failed: %d %s", rec.Code, raw)
	}
	m2, ok := live.IdentityOwner.MemberBySubject("user:colleague2@chenxing.test")
	if !ok || !m2.Active() || !m2.Holds("build", "builder") {
		t.Fatalf("colleague2 should become active member holding build:builder, got %+v (ok=%v)", m2, ok)
	}

	for i, e := range live.entries {
		if e.Epoch != persistence.FormatEpoch {
			t.Fatalf("entry %d epoch = %d, want %d", i, e.Epoch, persistence.FormatEpoch)
		}
		if strings.Contains(string(e.Body), tokenByID["link-active"]) {
			t.Fatalf("journal entry %d leaked raw invite link token", i)
		}
	}

	restored := live.restore(t, live.entries, adminSeat)
	rm2, rok := restored.IdentityOwner.MemberBySubject("user:colleague2@chenxing.test")
	if !rok || !rm2.Active() || !rm2.Holds("build", "builder") {
		t.Fatalf("replayed link-accepted member mismatch: %+v (ok=%v)", rm2, rok)
	}
}

func TestInvariantWorkspaceSelfManageMembersAndLastAdmin(t *testing.T) {
	now := invariantClock
	adminSeat := runtimeprotocol.Seat{
		Subjects: []string{"user:founder@selfmanage.test"},
		Member:   platform.Member{ID: "founder", Roles: map[string]string{"platform": "admin"}},
	}
	live := newInvariantTenant(t, "selfmanage", adminSeat)
	founder, _ := live.Member("founder")

	submit := func(as platform.Member, schema, typ, id string, payload any) *platform.Error {
		t.Helper()
		sub := live.submission(schema, typ, id, payload)
		sub.Authority, sub.PrincipalId = "platform", as.ID
		_, refusal := live.Submit(as, sub, now)
		return refusal
	}

	mustRefuseLastAdmin := func(label string, refusal *platform.Error) {
		t.Helper()
		if refusal == nil || !strings.Contains(refusal.Message, "retain an administrator") {
			t.Fatalf("%s: expected retain-administrator refusal, got %v", label, refusal)
		}
	}

	mustRefuseLastAdmin("self revoke admin", submit(founder, controlowner.SchemaRevoke, controlowner.MemberType, "founder", map[string]any{"app": "platform", "role": "admin"}))
	mustRefuseLastAdmin("self revoke all platform roles", submit(founder, controlowner.SchemaRevoke, controlowner.MemberType, "founder", map[string]any{"app": "platform"}))
	mustRefuseLastAdmin("self downgrade via future grant", submit(founder, controlowner.SchemaGrant, controlowner.MemberType, "founder", map[string]any{"app": "platform", "role": "admin", "from": "2099-01-01"}))
	mustRefuseLastAdmin("self downgrade via expired grant", submit(founder, controlowner.SchemaGrant, controlowner.MemberType, "founder", map[string]any{"app": "platform", "role": "admin", "until": "2020-01-01"}))
	mustRefuseLastAdmin("self downgrade to expiring admin", submit(founder, controlowner.SchemaGrant, controlowner.MemberType, "founder", map[string]any{"app": "platform", "role": "admin", "until": "2026-12-01"}))
	mustRefuseLastAdmin("self suspend", submit(founder, controlowner.SchemaMemberSuspend, controlowner.MemberType, "founder", map[string]any{"reason": "break"}))
	mustRefuseLastAdmin("self offboard", submit(founder, controlowner.SchemaOffboard, controlowner.MemberType, "founder", map[string]any{"reason": "leave"}))

	if refusal := submit(founder, controlowner.SchemaAdd, controlowner.MemberType, "coadmin", map[string]any{"subject": "user:coadmin@selfmanage.test"}); refusal != nil {
		t.Fatalf("add coadmin: %v", refusal)
	}
	if refusal := submit(founder, runtimeprotocol.SchemaTeamSave, runtimeprotocol.TeamType, "admins-team", map[string]any{
		"name":    "Admins",
		"members": []string{"coadmin"},
		"grants":  []map[string]any{{"app": "platform", "role": "admin"}},
	}); refusal != nil {
		t.Fatalf("create admins-team: %v", refusal)
	}

	coadmin, ok := live.Member("coadmin")
	if !ok || !coadmin.Holds("platform", "admin") {
		t.Fatalf("expected coadmin to hold platform:admin via team, got %+v", coadmin)
	}

	if refusal := submit(coadmin, controlowner.SchemaRevoke, controlowner.MemberType, "founder", map[string]any{"app": "platform", "role": "admin"}); refusal != nil {
		t.Fatalf("revoking founder direct admin while coadmin holds team admin should succeed: %v", refusal)
	}

	coadmin, _ = live.Member("coadmin")
	mustRefuseLastAdmin("remove sole team-backed admin team", submit(coadmin, runtimeprotocol.SchemaTeamRemove, runtimeprotocol.TeamType, "admins-team", map[string]any{}))
	mustRefuseLastAdmin("empty sole team-backed admin team", submit(coadmin, runtimeprotocol.SchemaTeamSave, runtimeprotocol.TeamType, "admins-team", map[string]any{
		"name":    "Admins",
		"members": []string{},
		"grants":  []map[string]any{{"app": "platform", "role": "admin"}},
	}))
	mustRefuseLastAdmin("self offboard sole team-backed admin", submit(coadmin, controlowner.SchemaOffboard, controlowner.MemberType, "coadmin", map[string]any{}))

	if refusal := submit(coadmin, controlowner.SchemaGrant, controlowner.MemberType, "founder", map[string]any{"app": "platform", "role": "admin"}); refusal != nil {
		t.Fatalf("re-grant founder admin: %v", refusal)
	}
	coadmin, _ = live.Member("coadmin")
	if refusal := submit(coadmin, controlowner.SchemaOffboard, controlowner.MemberType, "coadmin", map[string]any{"reason": "handover", "successor": "founder"}); refusal != nil {
		t.Fatalf("non-last admin self-offboard should succeed: %v", refusal)
	}
	founder, _ = live.Member("founder")
	mustRefuseLastAdmin("founder is last admin again", submit(founder, controlowner.SchemaOffboard, controlowner.MemberType, "founder", map[string]any{}))
}
