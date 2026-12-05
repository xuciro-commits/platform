package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/ai"
	agentowner "platformserver/services/ai/delegation"
	"platformserver/services/ai/sources"
	automation "platformserver/services/automate/runtime"
	"platformserver/services/devops/packages"
	releaseowner "platformserver/services/devops/releases"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	"platformserver/services/resources/files"
	"platformserver/services/resources/monitoring"
	controlowner "platformserver/services/security/control"
	enterprise "platformserver/services/security/organization"
	"platformserver/services/work"
	"platformserver/services/work/activity"
)

type packageFixtureLock struct {
	CoreSuite []string `json:"coreSuite"`
	Packages  map[string]struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Sha256  string `json:"sha256"`
	} `json:"packages"`
}

func loadCoreSuiteDescriptors(t *testing.T) ([]platform.PackageDescriptor, map[string]platform.PackageDescriptor) {
	t.Helper()
	root := filepath.Clean(filepath.Join("..", "..", ".."))
	rawLock, err := os.ReadFile(filepath.Join(root, "package-fixtures.lock.json"))
	if err != nil {
		t.Skipf("package-fixtures.lock.json unavailable: %v", err)
	}
	var lock packageFixtureLock
	if err := json.Unmarshal(rawLock, &lock); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(root, ".build", "package-cache")
	ordered := make([]platform.PackageDescriptor, 0, len(lock.CoreSuite))
	byKey := make(map[string]platform.PackageDescriptor, len(lock.Packages))
	for name, entry := range lock.Packages {
		hex := strings.TrimPrefix(entry.Sha256, "sha256:")
		raw, readErr := os.ReadFile(filepath.Join(cacheDir, hex+".json"))
		if readErr != nil {
			continue
		}
		var desc platform.PackageDescriptor
		if err := json.Unmarshal(raw, &desc); err != nil {
			t.Fatalf("decode package %s: %v", name, err)
		}
		byKey[name] = desc
	}
	for _, name := range lock.CoreSuite {
		desc, ok := byKey[name]
		if !ok {
			t.Skipf("package cache missing %s; run make check first", name)
		}
		ordered = append(ordered, desc)
	}
	return ordered, byKey
}

type surfaceMetric struct {
	P50MS    float64
	P95MS    float64
	KBOp     float64
	AllocsOp uint64
}

func measureSurfaceOp(iters int, fn func()) surfaceMetric {
	fn()
	durs := make([]float64, 0, iters)
	var m0, m1 stdruntime.MemStats
	stdruntime.ReadMemStats(&m0)
	for range iters {
		t0 := time.Now()
		fn()
		durs = append(durs, float64(time.Since(t0).Microseconds())/1000.0)
	}
	stdruntime.ReadMemStats(&m1)
	slices.Sort(durs)
	at := func(q float64) float64 {
		idx := int(float64(len(durs)) * q)
		if idx >= len(durs) {
			idx = len(durs) - 1
		}
		return durs[idx]
	}
	return surfaceMetric{
		P50MS:    at(0.50),
		P95MS:    at(0.95),
		KBOp:     float64(m1.TotalAlloc-m0.TotalAlloc) / float64(iters) / 1024.0,
		AllocsOp: (m1.Mallocs - m0.Mallocs) / uint64(iters),
	}
}

func cpuTimeMillis() float64 {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	user := float64(ru.Utime.Sec)*1000.0 + float64(ru.Utime.Usec)/1000.0
	sys := float64(ru.Stime.Sec)*1000.0 + float64(ru.Stime.Usec)/1000.0
	return user + sys
}

func peakRSSMB() float64 {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return float64(ru.Maxrss) / (1024.0 * 1024.0)
}

func TestDefinitionEpochCache80TypesSuitePerformance(t *testing.T) {
	dbURL := os.Getenv("PLATFORM_BENCH_DATABASE")
	if dbURL == "" {
		t.Skip("requires PLATFORM_BENCH_DATABASE")
	}
	suite, byKey := loadCoreSuiteDescriptors(t)
	ctx := t.Context()
	tenantID := fmt.Sprintf("defcache80-%d", time.Now().UnixNano())

	adminRoles := map[string]string{
		controlowner.PlatformApp: controlowner.Admin,
		build.ID:                 build.Builder,
	}
	adminGrants := []platform.Grant{
		{App: controlowner.PlatformApp, Role: controlowner.Admin},
		{App: build.ID, Role: build.Builder},
	}
	suiteRoles := [][2]string{
		{"crm", "salesmanager"}, {"sales", "manager"}, {"purchasing", "manager"},
		{"inventory", "keeper"}, {"quality", "manager"}, {"manufacturing", "manager"},
		{"accounting", "manager"}, {"hr", "hradmin"}, {"assets", "custodian"},
		{"projects", "manager"}, {"helpdesk", "supervisor"}, {"geo", "user"},
		{"party", "user"}, {"uom", "user"}, {"item", "steward"},
		{"spec", "user"}, {"retiredpkg", "user"},
	}
	for _, pair := range suiteRoles {
		adminRoles[pair[0]] = pair[1]
		adminGrants = append(adminGrants, platform.Grant{App: pair[0], Role: pair[1]})
	}
	admin := platform.Member{ID: "admin", Tenant: tenantID, Language: "zh-CN", Roles: adminRoles, Grants: adminGrants}

	seats := []protocol.Seat{{Subjects: []string{"tok:admin"}, Member: admin}}
	tokens := map[string]string{"tok:admin": "tok:admin"}
	const memberCount = 100
	for i := 1; i <= memberCount; i++ {
		id := fmt.Sprintf("staff-%03d", i)
		roles := map[string]string{"crm": "salesmanager", "sales": "manager", "inventory": "keeper", "helpdesk": "agent"}
		grants := []platform.Grant{
			{App: "crm", Role: "salesmanager", Unit: fmt.Sprintf("U-%d", i%5)},
			{App: "sales", Role: "manager", Unit: fmt.Sprintf("U-%d", i%5)},
			{App: "inventory", Role: "keeper"},
			{App: "helpdesk", Role: "agent"},
		}
		m := platform.Member{
			ID:       id,
			Tenant:   tenantID,
			Language: "zh-CN",
			Timezone: "Asia/Shanghai",
			Roles:    roles,
			Grants:   grants,
		}
		seats = append(seats, protocol.Seat{Subjects: []string{"tok:" + id}, Member: m})
		tokens["tok:"+id] = "tok:" + id
	}

	extraApps := []platform.Service{
		enterprise.New(tenantID, actions.NewAuthority, platform.OrgSeed{Memberships: controlowner.Memberships(seats)}),
		activity.New(tenantID, actions.NewAuthority),
		ai.New(tenantID, actions.NewAuthority),
		work.New(tenantID, actions.NewAuthority),
		monitoring.New(tenantID, actions.NewAuthority),
		automation.New(tenantID, actions.NewAuthority, PublicationResolver()),
		sources.New(tenantID, actions.NewAuthority),
		agentowner.New(tenantID, actions.NewAuthority),
		files.New(tenantID, actions.NewAuthority),
	}
	live := newInvariantTenantSetup(t, tenantID, extraApps, seats...)

	acceptAdmin := func(schema, typ, id string, payload map[string]any) {
		t.Helper()
		sub := live.submission(schema, typ, id, payload)
		sub.PrincipalId = admin.ID
		if _, refusal := live.Submit(admin, sub, invariantClock); refusal != nil {
			t.Fatalf("%s %s/%s refused: %v (%s)", schema, typ, id, refusal, refusal.Message)
		}
	}

	falseVal := false
	source := newInvariantTenant(t, tenantID+"-retire-src")
	source.accept(t, protocol.AppType+".create", protocol.AppType, "RET-PROJ", map[string]any{"name": "retiredpkg", "title": "Retired pkg"})
	source.accept(t, "build.object.create", build.ObjectType, "RET-OBJ", map[string]any{
		"project": "RET-PROJ", "name": "note", "title": "Retired note", "plural": "Retired notes", "display": "title",
		"fields": []ontology.Field{
			{Name: "title", Title: "Title", Type: "text", Required: true},
			{Name: "secret", Title: "Secret", Type: "text", AIInput: &falseVal},
		},
		"access": []ontology.Access{{Role: "user", Read: "all", Create: true, Edit: true}},
	})
	source.accept(t, "build.app.create", protocol.AppType, "RET-APP", map[string]any{
		"name": "retiredapp", "title": "Retired app",
		"resources": []platform.AssetRef{{App: build.ID, Kind: platform.AssetObject, Name: "retiredpkg.note"}},
	})
	retCandID := invariantPublishData(t, source, source.member(t), []build.JointDraftRef{
		{Kind: platform.AssetObject, ID: "RET-OBJ"},
		{Kind: platform.AssetApp, ID: "RET-APP"},
	}, "ret-cand")
	retCand, err := PublicationResolver().ReadCandidate(retCandID, source.releases.Raw(retCandID))
	if err != nil {
		t.Fatal(err)
	}
	retDesc := platform.PackageDescriptor{
		ID: "retiredpkg", Version: "0.1.0", Namespace: "retiredpkg", Title: "Retired Package",
		Blueprint: &platform.PackageBlueprint{
			Roots:  []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: "retiredapp"}},
			Assets: retCand.Assets,
		},
	}

	acceptAdmin(protocol.AppType+".create", protocol.AppType, "SPEC-PROJ", map[string]any{"name": "spec", "title": "Spec"})
	acceptAdmin("build.object.create", build.ObjectType, "SPEC-UNPINNED", map[string]any{
		"project": "SPEC-PROJ", "name": "unpinned", "title": "Unpinned", "plural": "Unpinneds", "display": "title",
		"fields": []ontology.Field{
			{Name: "title", Title: "Title", Type: "text", Required: true},
			{Name: "code", Title: "Code", Type: "text"},
		},
		"access": []ontology.Access{{Role: "user", Read: "all", Create: true, Edit: true}},
	})
	acceptAdmin("build.object.create", build.ObjectType, "SPEC-RECIPE", map[string]any{
		"project": "SPEC-PROJ", "name": "recipe", "title": "Recipe", "plural": "Recipes", "display": "code",
		"fields": []ontology.Field{
			{Name: "code", Title: "Code", Type: "text", Required: true},
			{Name: "ver", Title: "Version", Type: "integer", Required: true},
			{Name: "validfrom", Title: "Valid From", Type: "date", Required: true},
			{Name: "formula", Title: "Formula", Type: "text"},
			{Name: "internalnote", Title: "Internal Note", Type: "text", AIInput: &falseVal},
		},
		"versioning": &platform.Versioning{Key: "code", Version: "ver", ValidFrom: "validfrom", Pin: "on_create"},
		"access":     []ontology.Access{{Role: "user", Read: "all", Create: true, Edit: true}},
	})
	acceptAdmin("build.object.create", build.ObjectType, "SPEC-BATCH", map[string]any{
		"project": "SPEC-PROJ", "name": "batch", "title": "Batch", "plural": "Batches", "display": "title",
		"fields": []ontology.Field{
			{Name: "title", Title: "Title", Type: "text", Required: true},
			{Name: "recipe", Title: "Recipe", Type: "reference", Ref: "spec.recipe", Required: true},
			{Name: "recipever", Title: "Recipe Version", Type: "integer", ReadOnly: true},
		},
		"versionPins": []platform.VersionPinBinding{{Reference: "recipe", Version: "recipever"}},
		"access":      []ontology.Access{{Role: "user", Read: "all", Create: true, Edit: true}},
	})
	invariantPublishData(t, live, admin, []build.JointDraftRef{
		{Kind: platform.AssetObject, ID: "SPEC-UNPINNED"},
		{Kind: platform.AssetObject, ID: "SPEC-RECIPE"},
		{Kind: platform.AssetObject, ID: "SPEC-BATCH"},
	}, "spec-v1")

	const unpinnedRows = 10000
	for i := 1; i <= unpinnedRows; i++ {
		acceptAdmin("spec.unpinned.create", "spec.unpinned", fmt.Sprintf("UP-%05d", i), map[string]any{
			"title": fmt.Sprintf("Row %05d", i),
			"code":  fmt.Sprintf("C-%04d", i%500),
		})
	}

	acceptAdmin("spec.recipe.create", "spec.recipe", "R-PINNED", map[string]any{
		"code": "RCP-1", "ver": 1, "validfrom": "2026-01-01", "formula": "base",
	})
	acceptAdmin("spec.batch.create", "spec.batch", "B-PINNED", map[string]any{
		"title": "Batch 1", "recipe": "R-PINNED",
	})
	recipeRev := map[string]uint32{}
	for i := 1; i <= 25; i++ {
		id := fmt.Sprintf("R-FREE-%03d", i)
		acceptAdmin("spec.recipe.create", "spec.recipe", id, map[string]any{
			"code": fmt.Sprintf("RCP-FREE-%03d", i), "ver": 1, "validfrom": "2026-01-01", "formula": "v1",
		})
		recipeRev[id] = 1
	}

	indexPkgs := append(slices.Clone(suite), retDesc)
	live.App(controlowner.PlatformApp).(packages.Catalog).BindPackageIndex(&protocol.PackageIndex{Packages: indexPkgs})
	for _, step := range []struct{ schema, key string }{
		{packages.SchemaPackageInstall, "ret-install"},
		{packages.SchemaPackageDrain, "ret-drain"},
		{packages.SchemaPackageRetire, "ret-retire"},
	} {
		sub := &pb.Submission{
			TenantId: tenantID, PrincipalId: admin.ID, Authority: controlowner.PlatformApp,
			IdempotencyKey: step.key, Target: &pb.EntityRef{Type: protocol.PackageType, Id: "retiredpkg"},
			Schema:  &pb.SchemaRef{Name: step.schema, Version: 1},
			Payload: platform.Raw(map[string]any{"id": "retiredpkg", "version": "0.1.0"}),
		}
		if _, refusal := live.Submit(admin, sub, invariantClock); refusal != nil {
			t.Fatalf("%s retiredpkg refused: %v (%s)", step.schema, refusal, refusal.Message)
		}
	}

	installStart := time.Now()
	for i, desc := range suite {
		sub := &pb.Submission{
			TenantId:       tenantID,
			PrincipalId:    admin.ID,
			Authority:      controlowner.PlatformApp,
			IdempotencyKey: fmt.Sprintf("install-suite-%d-%s", i, desc.ID),
			Target:         &pb.EntityRef{Type: protocol.PackageType, Id: desc.ID},
			Schema:         &pb.SchemaRef{Name: packages.SchemaPackageInstall, Version: 1},
			Payload:        platform.Raw(map[string]any{"id": desc.ID, "version": desc.Version}),
		}
		if _, refusal := live.Submit(admin, sub, invariantClock); refusal != nil {
			t.Fatalf("install %s@%s refused: %v (%s)", desc.ID, desc.Version, refusal, refusal.Message)
		}
	}
	suiteInstallSec := time.Since(installStart).Seconds()

	typeCount := live.Projection.TypeCount()
	if typeCount < 80 {
		t.Fatalf("expected 80+ object types, got %d", typeCount)
	}

	journal, err := OpenJournal(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	if _, err := journal.Entries(ctx, live.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := live.MigrateRuntimeState(ctx, journal.Journals, nil, live.runtimeOwners()); err != nil {
		t.Fatal(err)
	}
	live.AttachJournal(context.Background(), journal.Journals)
	live.invalidateReadImage()

	hostSrv := NewHost(Tokens(tokens), live.Tenant)
	handler := hostSrv.Handler()

	doHTTP := func(method, path, token, schemaVer string, body []byte) *httptest.ResponseRecorder {
		var reader *bytes.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(TenantHeader, tenantID)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if schemaVer != "" {
			req.Header.Set(SchemaVersionHeader, schemaVer)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s status=%d body=%s", method, path, rec.Code, rec.Body.String())
		}
		return rec
	}

	actRec := doHTTP(http.MethodGet, "/v1/actions", "tok:admin", "", nil)
	var actList []struct {
		Schema        string `json:"schema"`
		SchemaVersion struct {
			Version string `json:"version"`
		} `json:"schemaVersion"`
	}
	if err := json.Unmarshal(actRec.Body.Bytes(), &actList); err != nil {
		t.Fatal(err)
	}
	schemaVers := map[string]string{}
	for _, a := range actList {
		schemaVers[a.Schema] = a.SchemaVersion.Version
	}
	if schemaVers["spec.unpinned.create"] == "" || schemaVers["spec.recipe.edit"] == "" {
		t.Fatalf("missing schemaVersion: %+v", schemaVers)
	}

	submitUnpinnedHTTP := func(seq int) {
		body := platform.Raw(map[string]any{
			"tenantId":         tenantID,
			"principalId":      admin.ID,
			"authority":        build.ID,
			"expectedRevision": 0,
			"idempotencyKey":   fmt.Sprintf("bench-unpinned-write-%d", seq),
			"target":           map[string]any{"type": "spec.unpinned", "id": fmt.Sprintf("UP-LIVE-%04d", seq)},
			"schema":           map[string]any{"name": "spec.unpinned.create", "version": 1},
			"payload":          platform.Raw(map[string]any{"title": "Live Row", "code": "LIVE"}),
		})
		doHTTP(http.MethodPost, "/v1/submissions", "tok:admin", schemaVers["spec.unpinned.create"], body)
	}

	stdruntime.GC()
	stdruntime.GC()
	var heapBefore, heapAfter stdruntime.MemStats
	stdruntime.ReadMemStats(&heapBefore)
	cpuBefore := cpuTimeMillis()

	doHTTP(http.MethodGet, "/v1/entities", "tok:staff-001", "", nil)
	doHTTP(http.MethodGet, "/v1/actions", "tok:staff-001", "", nil)
	doHTTP(http.MethodGet, "/v1/packages", "tok:admin", "", nil)

	memberIdx := 0
	mEntities := measureSurfaceOp(24, func() {
		memberIdx++
		if memberIdx%12 == 0 {
			submitUnpinnedHTTP(1000 + memberIdx)
		}
		tok := fmt.Sprintf("tok:staff-%03d", (memberIdx%memberCount)+1)
		doHTTP(http.MethodGet, "/v1/entities", tok, "", nil)
	})

	actionIdx := 0
	mActions := measureSurfaceOp(24, func() {
		actionIdx++
		if actionIdx%12 == 0 {
			submitUnpinnedHTTP(2000 + actionIdx)
		}
		tok := fmt.Sprintf("tok:staff-%03d", (actionIdx%memberCount)+1)
		doHTTP(http.MethodGet, "/v1/actions", tok, "", nil)
	})

	mPackages := measureSurfaceOp(8, func() {
		doHTTP(http.MethodGet, "/v1/packages", "tok:admin", "", nil)
	})

	salesDesc := byKey["sales"]
	mReview := measureSurfaceOp(8, func() {
		doHTTP(http.MethodGet, "/v1/packages/sales/review?version="+salesDesc.Version, "tok:admin", "", nil)
	})
	mOwnership := measureSurfaceOp(8, func() {
		doHTTP(http.MethodGet, "/v1/packages/sales/ownership?version="+salesDesc.Version, "tok:admin", "", nil)
	})
	mPreparation := measureSurfaceOp(8, func() {
		doHTTP(http.MethodGet, "/v1/packages/sales/preparation?version="+salesDesc.Version, "tok:admin", "", nil)
	})

	mcpSeq := 0
	mMCP := measureSurfaceOp(12, func() {
		mcpSeq++
		tok := fmt.Sprintf("tok:staff-%03d", (mcpSeq%memberCount)+1)
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/list","params":{"_meta":{"run":"run-%d","event":"ev-%d"}}}`, mcpSeq, mcpSeq, mcpSeq)
		doHTTP(http.MethodPost, "/mcp", tok, "", []byte(body))
	})

	submitUnpinnedHTTP(5001)
	mRowsLen := measureSurfaceOp(8, func() {
		_, refusal := recordRead(live.Tenant, ctx, func(view *Tenant) (int, *platform.Error) {
			total := 0
			for _, et := range view.Projection.SortedTypes() {
				total += et.Rows().Len()
			}
			shapes := releaseowner.StoredShapes(view.Projection, view.Projection)
			return total + len(shapes), nil
		})
		if refusal != nil {
			t.Fatalf("Rows.Len scan failed: %v", refusal)
		}
	})

	pinSeq := 0
	mVersionPins := measureSurfaceOp(12, func() {
		pinSeq++
		id := fmt.Sprintf("R-FREE-%03d", (pinSeq%25)+1)
		rev := recipeRev[id]
		recipeRev[id] = rev + 1
		body := platform.Raw(map[string]any{
			"tenantId":         tenantID,
			"principalId":      admin.ID,
			"authority":        build.ID,
			"expectedRevision": rev,
			"idempotencyKey":   fmt.Sprintf("bench-recipe-edit-%d", pinSeq),
			"target":           map[string]any{"type": "spec.recipe", "id": id},
			"schema":           map[string]any{"name": "spec.recipe.edit", "version": 1},
			"payload":          platform.Raw(map[string]any{"formula": fmt.Sprintf("v-%d", pinSeq)}),
		})
		doHTTP(http.MethodPost, "/v1/submissions", "tok:admin", schemaVers["spec.recipe.edit"], body)
	})

	cpuDeltaMS := cpuTimeMillis() - cpuBefore
	stdruntime.GC()
	stdruntime.GC()
	stdruntime.ReadMemStats(&heapAfter)
	heapBeforeMB := float64(heapBefore.HeapAlloc) / (1024.0 * 1024.0)
	heapAfterMB := float64(heapAfter.HeapAlloc) / (1024.0 * 1024.0)

	t.Logf("SUITE_TYPES=%d PACKAGES=%d ROWS=%d MEMBERS=%d SUITE_INSTALL=%.2fs", typeCount, len(suite)+1, unpinnedRows, memberCount+1, suiteInstallSec)
	t.Logf("1) GET /v1/entities (100 members + writes): P50=%.2fms P95=%.2fms | %.1f KB/op | %d allocs/op", mEntities.P50MS, mEntities.P95MS, mEntities.KBOp, mEntities.AllocsOp)
	t.Logf("2) GET /v1/actions  (100 members + writes): P50=%.2fms P95=%.2fms | %.1f KB/op | %d allocs/op", mActions.P50MS, mActions.P95MS, mActions.KBOp, mActions.AllocsOp)
	t.Logf("3) GET /v1/packages (22 pkgs):              P50=%.2fms P95=%.2fms | %.1f KB/op | %d allocs/op", mPackages.P50MS, mPackages.P95MS, mPackages.KBOp, mPackages.AllocsOp)
	t.Logf("4a) GET /v1/packages/sales/review:          P50=%.2fms P95=%.2fms | %.1f KB/op | %d allocs/op", mReview.P50MS, mReview.P95MS, mReview.KBOp, mReview.AllocsOp)
	t.Logf("4b) GET /v1/packages/sales/ownership:       P50=%.2fms P95=%.2fms | %.1f KB/op | %d allocs/op", mOwnership.P50MS, mOwnership.P95MS, mOwnership.KBOp, mOwnership.AllocsOp)
	t.Logf("4c) GET /v1/packages/sales/preparation:     P50=%.2fms P95=%.2fms | %.1f KB/op | %d allocs/op", mPreparation.P50MS, mPreparation.P95MS, mPreparation.KBOp, mPreparation.AllocsOp)
	t.Logf("5) POST /mcp tools/list (100 members):      P50=%.2fms P95=%.2fms | %.1f KB/op | %d allocs/op", mMCP.P50MS, mMCP.P95MS, mMCP.KBOp, mMCP.AllocsOp)
	t.Logf("6) Rows.Len + StoredShapes (%d types):     P50=%.2fms P95=%.2fms | %.1f KB/op | %d allocs/op", typeCount, mRowsLen.P50MS, mRowsLen.P95MS, mRowsLen.KBOp, mRowsLen.AllocsOp)
	t.Logf("7) versionPins write alongside 10k rows:    P50=%.2fms P95=%.2fms | %.1f KB/op | %d allocs/op", mVersionPins.P50MS, mVersionPins.P95MS, mVersionPins.KBOp, mVersionPins.AllocsOp)
	t.Logf("ANTI_WHACK_A_MOLE: CPU=%.1fms | HeapAlloc=%.2fMB -> %.2fMB (delta=%+.2fMB) | PeakRSS=%.2fMB",
		cpuDeltaMS, heapBeforeMB, heapAfterMB, heapAfterMB-heapBeforeMB, peakRSSMB())

	mcpCheck := doHTTP(http.MethodPost, "/mcp", "tok:admin", "", []byte(`{"jsonrpc":"2.0","id":999,"method":"tools/list","params":{}}`))
	bodyStr := mcpCheck.Body.String()
	if strings.Contains(bodyStr, "retiredpkg") {
		t.Fatalf("/mcp leaked retired package tools")
	}
	if strings.Contains(bodyStr, "internalnote") {
		t.Fatalf("/mcp leaked aiInput:false field internalnote")
	}
	if !strings.Contains(bodyStr, "query_spec_recipe") || !strings.Contains(bodyStr, "query_sales_") {
		t.Fatalf("/mcp missing expected active object query tools")
	}
	checks := []struct {
		name  string
		got   float64
		limit float64
	}{
		{"GET /v1/entities P50", mEntities.P50MS, 15.0},
		{"GET /v1/actions P50", mActions.P50MS, 20.0},
		{"GET /v1/packages P50", mPackages.P50MS, 350.0},
		{"GET /v1/packages/sales/review P50", mReview.P50MS, 350.0},
		{"GET /v1/packages/sales/ownership P50", mOwnership.P50MS, 150.0},
		{"GET /v1/packages/sales/preparation P50", mPreparation.P50MS, 800.0},
		{"POST /mcp tools/list P50", mMCP.P50MS, 25.0},
		{"Rows.Len + StoredShapes P50", mRowsLen.P50MS, 25.0},
		{"versionPins write P50", mVersionPins.P50MS, 50.0},
	}
	for _, c := range checks {
		if c.got > c.limit {
			t.Fatalf("%s = %.2fms exceeds budget %.2fms", c.name, c.got, c.limit)
		}
	}
}
