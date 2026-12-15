package host

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"platformserver/kernel/protocol"
	"platformserver/platform"
	fileowner "platformserver/services/data/blobs"
	"platformserver/services/devops/packages"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
)

func TestInvariantK89SandboxedCustomViewArtifactCSPAndAuthorizedRuntimeBridge(t *testing.T) {
	litExpr := func(kind string, val any) platform.Expr {
		return platform.Expr{Kind: kind, Lit: &platform.ExprLiteral{Value: platform.Raw(val)}}
	}
	moduleSource := `
const root = document.getElementById("xirang-view-root");
window.XirangView.onContext((ctx) => {
  root.textContent = ctx.surface + ":" + ctx.object + ":" + (ctx.records ? ctx.records.length : 0);
});
`
	moduleDigest := protocol.CustomViewModuleDigest(moduleSource)

	buildIndustrialPkg := func(tamperDigest bool) platform.PackageDescriptor {
		t.Helper()
		src := newInvariantTenant(t, "k89-src")
		typ := "invariantproject.workorder"
		scheduledLit := litExpr("choice", "scheduled")
		obj := invariantObject("workorder", "Work order")
		obj["access"] = []map[string]any{
			{"role": "planner", "read": "all", "create": true, "edit": true},
		}
		obj["fields"] = []ontology.Field{
			{Name: "operationcode", Title: "Operation code", Type: "text", Required: true},
			{Name: "scraprate", Title: "Scrap rate", Type: "decimal", Required: true},
		}
		obj["states"] = []ontology.State{
			{Name: "draft", Title: "Draft"},
			{Name: "scheduled", Title: "Scheduled"},
		}
		src.accept(t, "build.object.create", build.ObjectType, "OBJ1", obj)
		actDef := ontology.Action{
			Name: "schedule", Title: "Schedule", From: []string{"draft"},
			Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
				Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
				Changes: []platform.TxnSet{{Field: "state", Expr: &scheduledLit}},
			}}},
		}
		src.accept(t, "build.actiontype.create", build.ActionTypeType, "ACT1", map[string]any{
			"name": typ + ".schedule", "object": typ, "definition": actDef,
		})
		src.accept(t, "build.actiontype.publish", build.ActionTypeType, "ACT1", map[string]any{})
		src.accept(t, build.SchemaPublish, build.ObjectType, "OBJ1", map[string]any{})
		src.accept(t, "build.app.create", protocol.AppType, "APP1", map[string]any{
			"name":  "routingapp",
			"title": "Routing control",
			"pages": []string{typ},
			"resources": []platform.AssetRef{
				{App: build.ID, Kind: platform.AssetObject, Name: typ},
				{App: build.ID, Kind: platform.AssetAction, Name: typ + ".schedule"},
			},
			"groups": []protocol.Group{{
				ID:    "operations",
				Title: "Operations",
				Pages: []string{typ},
				Entries: []protocol.AppMenuEntry{{
					Kind:   "canvas",
					ID:     "routing-board",
					Title:  "Routing board",
					View:   "routing-canvas",
					Object: typ,
				}},
			}},
			"languages": map[string]map[string]string{
				"zh-CN": {
					"Routing canvas":                      "工艺排程画布",
					"Interactive routing schedule canvas": "交互式工艺路线与排程画布",
					"Routing board":                       "工艺排程看板",
				},
			},
		})
		cid := invariantPublishData(t, src, src.member(t), []build.JointDraftRef{
			{Kind: platform.AssetObject, ID: "OBJ1"},
			{Kind: platform.AssetAction, ID: "ACT1"},
			{Kind: platform.AssetApp, ID: "APP1"},
		}, "k89-mfg-0.1.0")
		cand, err := PublicationResolver().ReadCandidate(cid, src.releases.Raw(cid))
		if err != nil {
			t.Fatal(err)
		}
		digestVal := moduleDigest
		if tamperDigest {
			digestVal = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
		}
		customView := protocol.PackageCustomView{
			Name:        "routing-canvas",
			Title:       "Routing canvas",
			Description: "Interactive routing schedule canvas",
			Surfaces:    []string{"list", "record", "canvas"},
			Object:      typ,
			Reads:       []string{typ},
			Actions:     []string{typ + ".schedule", typ + ".edit"},
			Digest:      digestVal,
			Module:      moduleSource,
		}
		return platform.PackageDescriptor{
			ID: "mfgview", Version: "0.1.0", Namespace: "mfgview", Title: "Routing Suite",
			Languages: platform.Languages{
				"zh-CN": {
					"Routing canvas":                      "工艺排程画布",
					"Interactive routing schedule canvas": "交互式工艺路线与排程画布",
					"Routing board":                       "工艺排程看板",
				},
			},
			Blueprint: &platform.PackageBlueprint{
				Roots:  []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: "routingapp"}},
				Assets: cand.Assets,
				Views:  []json.RawMessage{platform.Raw(customView)},
			},
		}
	}

	tamperedPkg := buildIndustrialPkg(true)
	validPkg := buildIndustrialPkg(false)

	runScenario := func(t *testing.T, usePostgres bool) {
		t.Helper()
		tenantID := "k89-mem"
		if usePostgres {
			tenantID = "k89-pg"
		}
		// Install under custom rebound namespace "plant" to verify module digest immutability + metadata rebind!
		seats := []protocol.Seat{
			{Subjects: []string{"admin-1"}, Member: platform.Member{ID: "admin-1", Roles: map[string]string{"platform": "admin"}}},
			{Subjects: []string{"planner-1"}, Member: platform.Member{ID: "planner-1", Roles: map[string]string{"plant": "planner"}}},
			{Subjects: []string{"outsider-1"}, Member: platform.Member{ID: "outsider-1", Roles: map[string]string{}}},
		}
		target := newInvariantTenantWithApps(t, tenantID, nil, seats...)
		var err error
		target.Files, err = fileowner.NewLocalFiles(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		var loadPGEntries func() ([]Entry, error)
		if usePostgres {
			dbURL := os.Getenv("PLATFORM_BENCH_DATABASE")
			if dbURL == "" {
				t.Skip("requires isolated PostgreSQL")
			}
			ctx := t.Context()
			journal, jErr := OpenJournal(ctx, dbURL)
			if jErr != nil {
				t.Fatal(jErr)
			}
			defer journal.Close()
			loadPGEntries = func() ([]Entry, error) { return journal.Entries(t.Context(), target.ID, 0) }
			if _, jErr = journal.Entries(ctx, target.ID, 0); jErr != nil {
				t.Fatal(jErr)
			}
			for _, entry := range target.entries {
				id, idErr := acceptedIdentity(entry.Body)
				if idErr != nil {
					t.Fatal(idErr)
				}
				if _, jErr = journal.AppendAccepted(ctx, target.ID, entry, id.Key, id.Hash); jErr != nil {
					t.Fatal(jErr)
				}
			}
			if jErr = target.MigrateRuntimeState(ctx, journal.Journals, nil, target.runtimeOwners()); jErr != nil {
				t.Fatal(jErr)
			}
			target.AttachJournal(ctx, journal.Journals)
		}

		// 1. Tampered digest package must be rejected at inspection/validation!
		if _, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(tamperedPkg)}); err == nil {
			t.Fatalf("expected tampered custom view digest package to be rejected")
		}

		admin, _ := target.Member("admin-1")
		seq := 0
		submitAs := func(actor platform.Member, app, schema, typ, id string, payload any) *platform.Error {
			t.Helper()
			seq++
			sub := target.submission(schema, typ, id, payload)
			sub.Authority, sub.PrincipalId = app, actor.ID
			sub.IdempotencyKey = actor.ID + ":" + schema + ":" + id + ":" + time.Duration(seq).String()
			_, refusal := target.Submit(actor, sub, invariantClock.Add(time.Duration(seq)*time.Second))
			return refusal
		}

		prev, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(validPkg)})
		if err != nil {
			t.Fatalf("inspect valid custom view package: %v", err)
		}
		if refusal := submitAs(admin, "platform", packages.SchemaPackageImport, protocol.PackageType, validPkg.ID, map[string]any{"id": validPkg.ID, "digest": prev.Digest}); refusal != nil {
			t.Fatalf("import valid package: %#v", refusal)
		}
		if refusal := submitAs(admin, "platform", packages.SchemaPackageInstall, protocol.PackageType, validPkg.ID, map[string]any{"id": validPkg.ID, "version": validPkg.Version, "namespace": "plant"}); refusal != nil {
			t.Fatalf("install under rebound namespace plant: %#v", refusal)
		}

		handler := NewHost(Tokens(map[string]string{
			"admin-1":    "admin-1",
			"planner-1":  "planner-1",
			"outsider-1": "outsider-1",
		}), target.Tenant).Handler()

		callHTTP := func(token, lang, path string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			req.Header.Set(TenantHeader, target.ID)
			if lang != "" {
				req.Header.Set("Accept-Language", lang)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			return rec
		}

		// 2. Authorized planner sees rebound & localized custom view descriptor AND canvas application menu entry.
		listRec := callHTTP("planner-1", "zh-CN", "/v1/custom-views")
		if listRec.Code != http.StatusOK {
			t.Fatalf("GET /v1/custom-views HTTP %d: %s", listRec.Code, listRec.Body.String())
		}
		var views []protocol.CustomViewDescriptor
		if err := json.Unmarshal(listRec.Body.Bytes(), &views); err != nil {
			t.Fatal(err)
		}
		if len(views) != 1 {
			t.Fatalf("expected 1 authorized custom view for planner-1, got %+v", views)
		}
		cv := views[0]
		if cv.Package != "mfgview" || cv.Namespace != "plant" || cv.Name != "routing-canvas" ||
			cv.Digest != moduleDigest || cv.Object != "plant.workorder" ||
			cv.Title != "工艺排程画布" ||
			!slices.Equal(cv.Reads, []string{"plant.workorder"}) ||
			!slices.Equal(cv.Actions, []string{"plant.workorder.schedule", "plant.workorder.edit"}) {
			t.Fatalf("unexpected rebound/localized CustomViewDescriptor: %+v", cv)
		}
		if strings.Contains(listRec.Body.String(), "xirang-view-root") {
			t.Fatalf("discovery endpoint must not inline raw module code")
		}

		appsRec := callHTTP("planner-1", "zh-CN", "/v1/applications")
		if appsRec.Code != http.StatusOK {
			t.Fatalf("GET /v1/applications HTTP %d: %s", appsRec.Code, appsRec.Body.String())
		}
		var appViews []protocol.ApplicationView
		if err := json.Unmarshal(appsRec.Body.Bytes(), &appViews); err != nil {
			t.Fatal(err)
		}
		sawCanvasEntry := false
		for _, av := range appViews {
			for _, grp := range av.Menu {
				for _, entry := range grp.Entries {
					if entry.Kind == "canvas" && entry.Name == "routing-board" && entry.View == "routing-canvas" && entry.Object == "plant.workorder" {
						sawCanvasEntry = true
					}
				}
			}
		}
		if !sawCanvasEntry {
			t.Fatalf("expected canvas menu entry projected in /v1/applications, got %+v", appViews)
		}

		// 3. Unprivileged outsider sees zero custom views and cannot fetch the artifact!
		outsiderList := callHTTP("outsider-1", "en", "/v1/custom-views")
		var outsiderViews []protocol.CustomViewDescriptor
		_ = json.Unmarshal(outsiderList.Body.Bytes(), &outsiderViews)
		if len(outsiderViews) != 0 {
			t.Fatalf("outsider-1 must not discover unauthorized custom views: %+v", outsiderViews)
		}
		if unauthArt := callHTTP("", "en", "/v1/custom-views/mfgview/routing-canvas/"+moduleDigest); unauthArt.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated artifact fetch expected 401, got %d", unauthArt.Code)
		}
		if outsiderArt := callHTTP("outsider-1", "en", "/v1/custom-views/mfgview/routing-canvas/"+moduleDigest); outsiderArt.Code != http.StatusForbidden {
			t.Fatalf("outsider-1 artifact fetch expected 403, got %d: %s", outsiderArt.Code, outsiderArt.Body.String())
		}

		// 4. Digest mismatch on artifact fetch must be rejected!
		wrongDigest := "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		if badArt := callHTTP("planner-1", "en", "/v1/custom-views/mfgview/routing-canvas/"+wrongDigest); badArt.Code != http.StatusNotFound && badArt.Code != http.StatusConflict {
			t.Fatalf("mismatched digest fetch expected 404/409, got %d", badArt.Code)
		}

		// 5. Authorized artifact fetch returns strict CSP headers + exact SHA-256 script hash lock!
		artRec := callHTTP("planner-1", "zh-CN", "/v1/custom-views/mfgview/routing-canvas/"+moduleDigest)
		if artRec.Code != http.StatusOK {
			t.Fatalf("authorized artifact fetch HTTP %d: %s", artRec.Code, artRec.Body.String())
		}
		if got := artRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("expected X-Content-Type-Options=nosniff, got %q", got)
		}
		if got := artRec.Header().Get("X-Platform-View-Digest"); got != moduleDigest {
			t.Fatalf("expected X-Platform-View-Digest=%q, got %q", moduleDigest, got)
		}
		csp := artRec.Header().Get("Content-Security-Policy")
		for _, requiredDirective := range []string{
			"default-src 'none'",
			"connect-src 'none'",
			"form-action 'none'",
			"frame-ancestors 'none'",
			"base-uri 'none'",
			"object-src 'none'",
			"sandbox allow-scripts",
		} {
			if !strings.Contains(csp, requiredDirective) {
				t.Fatalf("CSP header missing %q: %s", requiredDirective, csp)
			}
		}
		if strings.Contains(csp, "allow-same-origin") || strings.Contains(csp, "unsafe-eval") {
			t.Fatalf("CSP header must never grant allow-same-origin or unsafe-eval: %s", csp)
		}
		bodyHTML := artRec.Body.String()
		scriptRe := regexp.MustCompile(`(?s)<script type="module">(.*?)</script>`)
		matches := scriptRe.FindAllStringSubmatch(bodyHTML, -1)
		if len(matches) != 1 {
			t.Fatalf("expected exactly 1 digest-locked module script tag, got %d", len(matches))
		}
		sum := sha256.Sum256([]byte(matches[0][1]))
		wantScriptToken := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !strings.Contains(csp, "script-src "+wantScriptToken) {
			t.Fatalf("CSP script-src does not lock exact inline script SHA-256 %s: %s", wantScriptToken, csp)
		}
		if !strings.Contains(bodyHTML, wantScriptToken) {
			t.Fatalf("embedded meta CSP missing exact inline script SHA-256 %s", wantScriptToken)
		}

		// 6. Drain + retire package -> custom view disappears immediately from discovery and artifact serving!
		if refusal := submitAs(admin, "platform", packages.SchemaPackageDrain, protocol.PackageType, validPkg.ID, map[string]any{"id": validPkg.ID}); refusal != nil {
			t.Fatalf("drain package: %#v", refusal)
		}
		if refusal := submitAs(admin, "platform", packages.SchemaPackageRetire, protocol.PackageType, validPkg.ID, map[string]any{"id": validPkg.ID}); refusal != nil {
			t.Fatalf("retire package: %#v", refusal)
		}
		retiredList := callHTTP("planner-1", "en", "/v1/custom-views")
		var afterRetire []protocol.CustomViewDescriptor
		_ = json.Unmarshal(retiredList.Body.Bytes(), &afterRetire)
		if len(afterRetire) != 0 {
			t.Fatalf("retired package custom views must be withdrawn, got %+v", afterRetire)
		}
		if retiredArt := callHTTP("planner-1", "en", "/v1/custom-views/mfgview/routing-canvas/"+moduleDigest); retiredArt.Code != http.StatusNotFound {
			t.Fatalf("retired package artifact fetch expected 404, got %d", retiredArt.Code)
		}

		// 7. Reinstall and verify PostgreSQL / memory journal replay parity!
		if refusal := submitAs(admin, "platform", packages.SchemaPackageInstall, protocol.PackageType, validPkg.ID, map[string]any{"id": validPkg.ID, "version": validPkg.Version, "namespace": "plant"}); refusal != nil {
			t.Fatalf("reinstall package: %#v", refusal)
		}
		entriesToReplay := target.entries
		if usePostgres && loadPGEntries != nil {
			var pErr error
			entriesToReplay, pErr = loadPGEntries()
			if pErr != nil {
				t.Fatal(pErr)
			}
		}
		replayed := newInvariantTenantReplayWithApps(t, target.ID, nil, seats...)
		replayed.Files = target.Files
		if err := replayed.Replay(entriesToReplay); err != nil {
			t.Fatalf("replay: %v", err)
		}
		replayHandler := NewHost(Tokens(map[string]string{"planner-1": "planner-1"}), replayed.Tenant).Handler()
		repReq := httptest.NewRequest(http.MethodGet, "/v1/custom-views/mfgview/routing-canvas/"+moduleDigest, nil)
		repReq.Header.Set("Authorization", "Bearer planner-1")
		repReq.Header.Set(TenantHeader, replayed.ID)
		repRec := httptest.NewRecorder()
		replayHandler.ServeHTTP(repRec, repReq)
		if repRec.Code != http.StatusOK || repRec.Header().Get("X-Platform-View-Digest") != moduleDigest {
			t.Fatalf("replayed tenant failed to serve sealed custom view artifact: HTTP %d", repRec.Code)
		}
	}

	t.Run("memory", func(t *testing.T) {
		runScenario(t, false)
	})
	t.Run("postgres", func(t *testing.T) {
		runScenario(t, true)
	})
}
