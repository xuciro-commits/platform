package host

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	runtimeprotocol "platformserver/kernel/protocol"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"platformserver/services/actions"
	automation "platformserver/services/automate/runtime"
	"platformserver/services/devops/packages"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
	"platformserver/services/security/idp"
	enterprise "platformserver/services/security/organization"
	"platformserver/services/work"
)

func buildIsolatedOnboardingHost(t *testing.T, workDir string, secrets map[string][]byte) (*Deployment, *Host, *idp.LoopbackMailbox) {
	t.Helper()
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
	deploy.Data = workDir
	deploy.TenantsFile = tenantsPath
	deploy.Files = "file://" + filepath.Join(workDir, "files")
	deploy.Rebuild = func(id string) (*Tenant, error) {
		seats := deploy.SeatsFor(id)
		svc := []platform.Service{
			enterprise.New(id, actions.NewAuthority, platform.OrgSeed{Memberships: controlowner.Memberships(seats)}),
			work.New(id, actions.NewAuthority),
			automation.New(id, actions.NewAuthority, PublicationResolver()),
		}
		tn := newInvariantTenantSetup(t, id, svc, seats...).Tenant
		tn.Secrets = func(name string) ([]byte, bool) {
			val, ok := secrets[name]
			return val, ok
		}
		return tn, nil
	}
	_ = deploy.Tenants(runtimeprotocol.TenantSpec{})
	h, err := newOnboardingTestHost(t, deploy, accounts, mailbox.Endpoint())
	if err != nil {
		t.Fatal(err)
	}
	return deploy, h, mailbox
}

func signUpOnTestHost(t *testing.T, handler http.Handler, email string) string {
	t.Helper()
	body, _ := json.Marshal(runtimeprotocol.EmailCodeRequest{Email: email})
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/email/code", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/auth/email/code(%s) = %d: %s", email, rec.Code, rec.Body.Bytes())
	}
	mreq := httptest.NewRequest(http.MethodGet, "/v1/dev/mailbox?to="+email, nil)
	mreq.RemoteAddr = "127.0.0.1:54321"
	mrec := httptest.NewRecorder()
	handler.ServeHTTP(mrec, mreq)
	var letters []runtimeprotocol.CapturedMail
	if err := json.Unmarshal(mrec.Body.Bytes(), &letters); err != nil || len(letters) == 0 {
		t.Fatalf("mailbox(%s): %v %s", email, err, mrec.Body.Bytes())
	}
	code := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(letters[len(letters)-1].Text)[1]
	vbody, _ := json.Marshal(runtimeprotocol.EmailVerifyRequest{Email: email, Code: code})
	vreq := httptest.NewRequest(http.MethodPost, "/v1/auth/email/verify", bytes.NewReader(vbody))
	vreq.RemoteAddr = "127.0.0.1:54321"
	vreq.Header.Set("Content-Type", "application/json")
	vrec := httptest.NewRecorder()
	handler.ServeHTTP(vrec, vreq)
	if vrec.Code != http.StatusOK {
		t.Fatalf("POST /v1/auth/email/verify(%s) = %d: %s", email, vrec.Code, vrec.Body.Bytes())
	}
	var session runtimeprotocol.AuthSession
	if err := json.Unmarshal(vrec.Body.Bytes(), &session); err != nil || session.Token == "" {
		t.Fatalf("session(%s): %v", email, err)
	}
	return session.Token
}

func TestInvariantWorkspacePortableExportImportAndManifestTamper(t *testing.T) {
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
	partyRaw, partyVer, partySha := readPkg("party")
	geoRaw, geoVer, geoSha := readPkg("geo")
	crmRaw, crmVer, crmSha := readPkg("crm")

	catalogSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/catalog.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": 1,
				"title":   "Portable catalog",
				"packages": []map[string]any{
					{"id": "crm", "version": crmVer, "title": "CRM", "kind": "application", "url": "./crm.json", "sha256": crmSha, "listing": map[string]any{"stage": "preview", "industries": []string{"general"}, "capabilities": []string{"sales"}}},
					{"id": "geo", "version": geoVer, "title": "Places", "kind": "master-data", "url": "./geo.json", "sha256": geoSha, "listing": map[string]any{"stage": "preview", "industries": []string{"general"}, "capabilities": []string{"operations"}}},
					{"id": "party", "version": partyVer, "title": "Business partners", "kind": "application", "url": "./party.json", "sha256": partySha, "listing": map[string]any{"stage": "preview", "industries": []string{"general"}, "capabilities": []string{"sales"}}},
				},
			})
		case "/crm.json":
			_, _ = w.Write(crmRaw)
		case "/party.json":
			_, _ = w.Write(partyRaw)
		case "/geo.json":
			_, _ = w.Write(geoRaw)
		default:
			http.NotFound(w, r)
		}
	}))

	const keyA = "1111111111111111111111111111111111111111111111111111111111111111"
	const keyB = "2222222222222222222222222222222222222222222222222222222222222222"
	const plainManagedSecret = "ManagedTopSecretToken-52B-XYZ"
	const plainDeploySecret = "DeployEnvSecretValue-52B-ABC"

	t.Setenv("PLATFORM_CREDENTIAL_KEY", keyA)
	_, hostA, _ := buildIsolatedOnboardingHost(t, t.TempDir(), map[string][]byte{"EXT_DEPLOY_SECRET": []byte(plainDeploySecret)})
	handlerA := hostA.Handler()
	tokenFounderA := signUpOnTestHost(t, handlerA, "founder@portable.test")

	createBody, _ := json.Marshal(runtimeprotocol.CreateWorkspaceRequest{
		IdempotencyKey: "portable-create-1",
		ID:             "portable-ws",
		Name:           "可搬迁工作区",
		Language:       "zh-CN",
		Timezone:       "Asia/Shanghai",
		PackageID:      "party",
		PackageVersion: partyVer,
		LibraryURL:     catalogSrv.URL + "/catalog.json",
	})
	creq := httptest.NewRequest(http.MethodPost, "/v1/onboarding/workspaces", bytes.NewReader(createBody))
	creq.Header.Set("Authorization", "Bearer "+tokenFounderA)
	creq.Header.Set("Content-Type", "application/json")
	crec := httptest.NewRecorder()
	handlerA.ServeHTTP(crec, creq)
	if crec.Code != http.StatusCreated {
		t.Fatalf("create workspace on Host A = %d: %s", crec.Code, crec.Body.Bytes())
	}

	wsA := hostA.tenantByID("portable-ws")
	if wsA == nil {
		t.Fatal("portable-ws missing on Host A")
	}
	adminA, ok := wsA.IdentityOwner.MemberBySubject("user:founder@portable.test")
	if !ok {
		t.Fatal("founder member missing on Host A")
	}
	submitA := func(authority, schema, typ, id string, payload any) {
		t.Helper()
		adminA, _ = wsA.Member(adminA.ID)
		raw, _ := json.Marshal(payload)
		sub := (&invariantTenant{Tenant: wsA}).submission(schema, typ, id, payload)
		sub.Authority, sub.PrincipalId, sub.Payload = authority, adminA.ID, raw
		if _, refusal := wsA.Submit(adminA, sub, hostA.Now()); refusal != nil {
			t.Fatalf("submitA(%s %s): %v", schema, id, refusal)
		}
	}

	submitA("platform", controlowner.SchemaGrant, controlowner.MemberType, adminA.ID, map[string]any{"app": "build", "role": "builder"})
	submitA("build", runtimeprotocol.AppType+".create", runtimeprotocol.AppType, "BOOKS", map[string]any{"name": "books", "title": "Books"})
	fields := []map[string]any{
		{"name": "title", "title": "Title", "type": "text", "required": true},
		{"name": "internalnote", "title": "Internal note", "type": "text"},
	}
	submitA("build", "build.object.create", build.ObjectType, "CUST", map[string]any{
		"project": "BOOKS", "name": "accountnote", "title": "Account note",
		"fields": fields,
	})
	submitA("build", "build.object.publish", build.ObjectType, "CUST", map[string]any{})
	submitA("build", "books.accountnote.create", "books.accountnote", "N1", map[string]any{"title": "Initial note", "internalnote": "Confidential customer note"})
	submitA("build", "books.accountnote.edit", "books.accountnote", "N1", map[string]any{"title": "Revised note v2"})
	fields[1]["markings"] = map[string]any{"level": "confidential"}
	submitA("build", "build.object.edit", build.ObjectType, "CUST", map[string]any{"fields": fields})
	submitA("build", "build.object.publish", build.ObjectType, "CUST", nil)

	submitA("build", "build.object.create", build.ObjectType, "LEDGER", map[string]any{
		"project": "BOOKS", "name": "posting", "title": "Posting", "ledger": true,
		"fields": []map[string]any{
			{"name": "bucket", "title": "Bucket", "type": "text", "required": true},
			{"name": "qty", "title": "Quantity", "type": "integer", "required": true},
		},
		"balances": []map[string]any{{
			"name": "balance", "title": "Balance", "keys": []string{"bucket"}, "measures": []string{"qty"},
		}},
	})
	submitA("build", "build.object.publish", build.ObjectType, "LEDGER", map[string]any{})
	submitA("build", "books.posting.create", "books.posting", "L1", map[string]any{"bucket": "MAIN", "qty": 25})
	submitA("build", "books.posting.create", "books.posting", "L2", map[string]any{"bucket": "MAIN", "qty": -7})

	sealReq := runtimeprotocol.CredentialSealRequest{
		CredentialWrite: runtimeprotocol.CredentialWrite{
			CredentialDefinition: runtimeprotocol.CredentialDefinition{
				ID: "ext-api", Title: "External API", Kind: "bearer", Source: "managed",
				Bindings: []runtimeprotocol.CredentialBinding{{Consumer: "endpoint/ext", Origin: "https://api.example.com"}},
			},
		},
		Value: plainManagedSecret,
	}
	sealedWrite, sealErr := controlowner.SealCredential(wsA.ID, wsA.IdentityOwner, sealReq)
	if sealErr != nil {
		t.Fatalf("SealCredential on Host A: %v", sealErr)
	}
	submitA("platform", controlowner.SchemaCredentialSave, controlowner.CredentialType, "ext-api", sealedWrite)
	submitA("platform", controlowner.SchemaCredentialSave, controlowner.CredentialType, "erp-ref", runtimeprotocol.CredentialWrite{
		CredentialDefinition: runtimeprotocol.CredentialDefinition{
			ID: "erp-ref", Title: "Deployment Secret", Kind: "api-key", Source: "deployment", Reference: "EXT_DEPLOY_SECRET",
			Bindings: []runtimeprotocol.CredentialBinding{{Consumer: "endpoint/erp", Origin: "https://erp.example.com"}},
		},
	})
	if val, ok := wsA.CredentialValue("ext-api", "endpoint/ext", "https://api.example.com/v1"); !ok || string(val) != plainManagedSecret {
		t.Fatalf("expected Host A managed credential to resolve, ok=%v", ok)
	}
	if val, ok := wsA.CredentialValue("erp-ref", "endpoint/erp", "https://erp.example.com/v1"); !ok || string(val) != plainDeploySecret {
		t.Fatalf("expected Host A deployment credential to resolve, ok=%v", ok)
	}

	submitA("platform", controlowner.SchemaTokenIssue, controlowner.TokenType, "tok-a", map[string]any{"label": "CLI"})
	patA, ok := wsA.IdentityOwner.Minted("tok-a", adminA.ID, hostA.Now())
	if !ok || !strings.HasPrefix(patA, "pat_") {
		t.Fatalf("expected pat_ token on Host A, got %q", patA)
	}
	submitA("platform", controlowner.SchemaInviteLinkCreate, controlowner.InviteLinkType, "lnk-a", map[string]any{"label": "Link A", "expiresInDays": 7})
	linksA, linkRefusal := wsA.IdentityOwner.InviteLinks(adminA, hostA.Now())
	if linkRefusal != nil {
		t.Fatal(linkRefusal)
	}
	if len(linksA) != 1 || !strings.HasPrefix(linksA[0].Token, "inv_") {
		t.Fatalf("expected inv_ token on Host A, got %+v", linksA)
	}
	invTokenA := linksA[0].Token

	submitA("platform", controlowner.SchemaAdd, controlowner.MemberType, "viewer1", map[string]any{"subject": "user:viewer@portable.test"})
	tokenViewerA := signUpOnTestHost(t, handlerA, "viewer@portable.test")
	unauthExport := httptest.NewRequest(http.MethodGet, "/v1/workspace/export", nil)
	unauthRec := httptest.NewRecorder()
	handlerA.ServeHTTP(unauthRec, unauthExport)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated export status = %d, want 401", unauthRec.Code)
	}
	viewerExport := httptest.NewRequest(http.MethodGet, "/v1/workspace/export", nil)
	viewerExport.Header.Set("Authorization", "Bearer "+tokenViewerA)
	viewerExport.Header.Set("Platform-Tenant", "portable-ws")
	viewerRec := httptest.NewRecorder()
	handlerA.ServeHTTP(viewerRec, viewerExport)
	if viewerRec.Code != http.StatusForbidden {
		t.Fatalf("non-admin export status = %d, want 403", viewerRec.Code)
	}

	expReq := httptest.NewRequest(http.MethodGet, "/v1/workspace/export", nil)
	expReq.Header.Set("Authorization", "Bearer "+tokenFounderA)
	expReq.Header.Set("Platform-Tenant", "portable-ws")
	denied := httptest.NewRecorder()
	handlerA.ServeHTTP(denied, expReq.Clone(t.Context()))
	if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "工作区含有当前无法导出的受保护字段") {
		t.Fatalf("an administrator without clearance could export the protected history: %d %s", denied.Code, denied.Body.String())
	}
	submitA("platform", platform.SchemaMarkingSave, platform.MarkingType, "confidential", map[string]any{"title": "Confidential", "members": []string{adminA.ID}})
	expRec := httptest.NewRecorder()
	handlerA.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/workspace/export = %d: %s", expRec.Code, expRec.Body.Bytes())
	}
	if !strings.Contains(expRec.Header().Get("Content-Disposition"), "attachment") || expRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("export missing security download headers: %+v", expRec.Header())
	}
	archiveBytes := bytes.Clone(expRec.Body.Bytes())

	gz, err := gzip.NewReader(bytes.NewReader(archiveBytes))
	if err != nil {
		t.Fatalf("export archive gzip: %v", err)
	}
	unpackedBytes, err := io.ReadAll(gz)
	_ = gz.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{plainManagedSecret, plainDeploySecret, patA, invTokenA, keyA} {
		if bytes.Contains(unpackedBytes, []byte(secret)) || bytes.Contains(archiveBytes, []byte(secret)) {
			t.Fatalf("workspace export leaked secret material %q", secret)
		}
	}

	var env persistence.WorkspaceArchiveEnvelope
	if err := json.Unmarshal(unpackedBytes, &env); err != nil {
		t.Fatalf("unmarshal archive envelope: %v", err)
	}
	var manifest runtimeprotocol.WorkspaceArchiveManifest
	if err := json.Unmarshal(env.Manifest, &manifest); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if manifest.Epoch != persistence.FormatEpoch || !manifest.CredentialsExcluded || len(manifest.Artifacts) == 0 || manifest.RecordsDigest == "" || manifest.HistoryDigest == "" || manifest.BalancesDigest == "" {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}

	entriesA, err := wsA.JournalEntries(t.Context(), 0)
	if err != nil || len(entriesA) == 0 {
		t.Fatalf("entriesA: %d %v", len(entriesA), err)
	}
	imageA := (&invariantTenant{Tenant: wsA}).recordImage(t)
	if len(imageA["books.posting.balance"]) == 0 || !bytes.Contains(imageA["books.posting.balance"], []byte(`"qty":18`)) {
		t.Fatalf("expected books.posting.balance qty=18 on Host A, got %s", imageA["books.posting.balance"])
	}

	catalogSrv.Close()

	t.Setenv("PLATFORM_CREDENTIAL_KEY", keyB)
	workDirB := t.TempDir()
	_, hostB, _ := buildIsolatedOnboardingHost(t, workDirB, nil)
	handlerB := hostB.Handler()
	tokenStrangerB := signUpOnTestHost(t, handlerB, "stranger@portable.test")
	tokenFounderB := signUpOnTestHost(t, handlerB, "founder@portable.test")

	repack := func(m runtimeprotocol.WorkspaceArchiveManifest, entries []persistence.Entry, artifacts map[string][]byte, recomputeManifestSum bool) []byte {
		t.Helper()
		mBytes, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		sum := env.ManifestSHA256
		if recomputeManifestSum {
			h := sha256.Sum256(mBytes)
			sum = hex.EncodeToString(h[:])
		}
		rawEnv, err := json.Marshal(persistence.WorkspaceArchiveEnvelope{
			Format:         persistence.WorkspaceArchiveFormat,
			ManifestSHA256: sum,
			Manifest:       mBytes,
			Entries:        entries,
			Artifacts:      artifacts,
		})
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		zw := gzip.NewWriter(&out)
		_, _ = zw.Write(rawEnv)
		_ = zw.Close()
		return out.Bytes()
	}

	postImport := func(bearer string, payload []byte) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/onboarding/workspaces/import", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/octet-stream")
		rec := httptest.NewRecorder()
		handlerB.ServeHTTP(rec, req)
		return rec
	}

	tamperedNoResum := manifest
	tamperedNoResum.Name = "Tampered Name"
	if rec := postImport(tokenFounderB, repack(tamperedNoResum, env.Entries, env.Artifacts, false)); rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
		t.Fatalf("tampered manifest without updating sha256 was accepted: %d %s", rec.Code, rec.Body.Bytes())
	}

	tamperedRecDigest := manifest
	tamperedRecDigest.RecordsDigest = strings.Repeat("a", 64)
	if rec := postImport(tokenFounderB, repack(tamperedRecDigest, env.Entries, env.Artifacts, true)); rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
		t.Fatalf("forged recordsDigest was accepted: %d %s", rec.Code, rec.Body.Bytes())
	}

	tamperedBalDigest := manifest
	tamperedBalDigest.BalancesDigest = strings.Repeat("b", 64)
	if rec := postImport(tokenFounderB, repack(tamperedBalDigest, env.Entries, env.Artifacts, true)); rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
		t.Fatalf("forged balancesDigest was accepted: %d %s", rec.Code, rec.Body.Bytes())
	}

	tamperedHistDigest := manifest
	tamperedHistDigest.HistoryDigest = strings.Repeat("c", 64)
	if rec := postImport(tokenFounderB, repack(tamperedHistDigest, env.Entries, env.Artifacts, true)); rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
		t.Fatalf("forged historyDigest was accepted: %d %s", rec.Code, rec.Body.Bytes())
	}

	badEpochEntries := make([]persistence.Entry, len(env.Entries))
	copy(badEpochEntries, env.Entries)
	badEpochEntries[0].Epoch = persistence.FormatEpoch + 1
	if rec := postImport(tokenFounderB, repack(manifest, badEpochEntries, env.Artifacts, true)); rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
		t.Fatalf("tampered entry epoch was accepted: %d %s", rec.Code, rec.Body.Bytes())
	}

	badArtifacts := map[string][]byte{}
	for k, v := range env.Artifacts {
		badArtifacts[k] = bytes.Clone(v)
	}
	firstKey := manifest.Artifacts[0].Key
	badArtifacts[firstKey][0] ^= 0xff
	if rec := postImport(tokenFounderB, repack(manifest, env.Entries, badArtifacts, true)); rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
		t.Fatalf("corrupted package artifact was accepted: %d %s", rec.Code, rec.Body.Bytes())
	}

	if rec := postImport(tokenStrangerB, archiveBytes); rec.Code != http.StatusForbidden {
		t.Fatalf("stranger import status = %d, want 403: %s", rec.Code, rec.Body.Bytes())
	}

	if hostB.tenantByID("portable-ws") != nil {
		t.Fatal("rejected imports left a tenant registered on Host B")
	}

	okRec := postImport(tokenFounderB, archiveBytes)
	if okRec.Code != http.StatusCreated {
		t.Fatalf("valid import onto Host B = %d: %s", okRec.Code, okRec.Body.Bytes())
	}
	var importAns runtimeprotocol.ImportWorkspaceAnswer
	if err := json.Unmarshal(okRec.Body.Bytes(), &importAns); err != nil {
		t.Fatal(err)
	}
	if importAns.ID != "portable-ws" || importAns.RecordsDigest != manifest.RecordsDigest || importAns.HistoryDigest != manifest.HistoryDigest || importAns.BalancesDigest != manifest.BalancesDigest || !importAns.CredentialsExcluded {
		t.Fatalf("unexpected import answer: %+v vs manifest %+v", importAns, manifest)
	}

	if dupRec := postImport(tokenFounderB, archiveBytes); dupRec.Code != http.StatusConflict {
		t.Fatalf("duplicate import status = %d, want 409: %s", dupRec.Code, dupRec.Body.Bytes())
	}

	wsB := hostB.tenantByID("portable-ws")
	if wsB == nil || wsB.quarantined() {
		t.Fatalf("imported workspace missing or quarantined on Host B: %v", wsB)
	}
	entriesB, err := wsB.JournalEntries(t.Context(), 0)
	if err != nil || len(entriesB) != len(entriesA) {
		t.Fatalf("entriesB len=%d want %d (err=%v)", len(entriesB), len(entriesA), err)
	}
	for i := range entriesA {
		if entriesB[i].Epoch != persistence.FormatEpoch || !bytes.Equal(entriesA[i].Body, entriesB[i].Body) || !bytes.Equal(entriesA[i].Principal, entriesB[i].Principal) {
			t.Fatalf("entry %d differs after import", i)
		}
	}
	imageB := (&invariantTenant{Tenant: wsB}).recordImage(t)
	decodeAny := func(raw json.RawMessage) any {
		var v any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, typ := range differingTypes(imageA, imageB) {
		if !reflect.DeepEqual(decodeAny(imageA[typ]), decodeAny(imageB[typ])) {
			t.Fatalf("imported record type %s differs between Host A and Host B:\nA=%s\nB=%s", typ, imageA[typ], imageB[typ])
		}
	}

	if _, ok := wsB.CredentialValue("ext-api", "endpoint/ext", "https://api.example.com/v1"); ok {
		t.Fatal("managed credential from Host A resolved on Host B without re-authorization")
	}
	if _, ok := wsB.CredentialValue("erp-ref", "endpoint/erp", "https://erp.example.com/v1"); ok {
		t.Fatal("deployment credential from Host A resolved on Host B without host secret")
	}
	credReq := httptest.NewRequest(http.MethodGet, "/v1/credentials", nil)
	credReq.Header.Set("Authorization", "Bearer "+tokenFounderB)
	credReq.Header.Set("Platform-Tenant", "portable-ws")
	credRec := httptest.NewRecorder()
	handlerB.ServeHTTP(credRec, credReq)
	if credRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/credentials on Host B = %d: %s", credRec.Code, credRec.Body.Bytes())
	}
	var catalogB runtimeprotocol.CredentialCatalog
	if err := json.Unmarshal(credRec.Body.Bytes(), &catalogB); err != nil {
		t.Fatal(err)
	}
	foundReauth := false
	for _, item := range catalogB.Credentials {
		if item.ID == "ext-api" && item.State == "reauthorize" {
			foundReauth = true
		}
	}
	if !foundReauth {
		t.Fatalf("expected ext-api to be marked state=reauthorize on Host B, got %+v", catalogB.Credentials)
	}

	patReq := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	patReq.Header.Set("Authorization", "Bearer "+patA)
	patReq.Header.Set("Platform-Tenant", "portable-ws")
	patRec := httptest.NewRecorder()
	handlerB.ServeHTTP(patRec, patReq)
	if patRec.Code == http.StatusOK {
		t.Fatal("Host A personal token worked on Host B")
	}
	invPreviewReq := httptest.NewRequest(http.MethodGet, "/v1/auth/invite-links/"+invTokenA, nil)
	invPreviewReq.Header.Set("Authorization", "Bearer "+tokenStrangerB)
	invPreviewRec := httptest.NewRecorder()
	handlerB.ServeHTTP(invPreviewRec, invPreviewReq)
	if invPreviewRec.Code == http.StatusOK {
		t.Fatal("Host A invite link token worked on Host B")
	}
}
