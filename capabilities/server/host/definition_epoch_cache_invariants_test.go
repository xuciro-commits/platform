package host

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	"platformserver/services/devops/packages"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	controlowner "platformserver/services/security/control"
	"platformserver/services/work"
)

func TestInvariantK13DefinitionEpochSurfaceCachesAndPruning(t *testing.T) {
	tenantID := "invariant-k13-defcache"
	admin := platform.Member{
		ID:       "admin",
		Tenant:   tenantID,
		Language: "zh-CN",
		Roles:    map[string]string{controlowner.PlatformApp: controlowner.Admin, build.ID: build.Builder, "alpha": "manager", "pkgspace": "user"},
		Grants: []platform.Grant{
			{App: controlowner.PlatformApp, Role: controlowner.Admin},
			{App: build.ID, Role: build.Builder},
			{App: "alpha", Role: "manager"},
			{App: "pkgspace", Role: "user"},
		},
	}
	staffA := platform.Member{
		ID:       "staff-a",
		Tenant:   tenantID,
		Language: "zh-CN",
		Timezone: "Asia/Shanghai",
		Roles:    map[string]string{"alpha": "viewer", "pkgspace": "user"},
		Grants:   []platform.Grant{{App: "alpha", Role: "viewer", Unit: "U-1"}, {App: "pkgspace", Role: "user", Unit: "U-1"}},
	}
	staffB := platform.Member{
		ID:       "staff-b",
		Tenant:   tenantID,
		Language: "zh-CN",
		Timezone: "America/Edmonton",
		Roles:    map[string]string{"alpha": "viewer", "pkgspace": "user"},
		Grants:   []platform.Grant{{App: "alpha", Role: "viewer", Unit: "U-2"}, {App: "pkgspace", Role: "user", Unit: "U-2"}},
	}
	delegated := platform.Member{
		ID:     "delegated",
		Tenant: tenantID,
		Grants: []platform.Grant{{App: build.ID, Role: build.Builder, By: "project:ALPHA-PROJ"}},
	}
	seats := []protocol.Seat{
		{Subjects: []string{"tok:admin"}, Member: admin},
		{Subjects: []string{"tok:a"}, Member: staffA},
		{Subjects: []string{"tok:b"}, Member: staffB},
		{Subjects: []string{"tok:del"}, Member: delegated},
	}
	tokens := map[string]string{
		"tok:admin": "tok:admin",
		"tok:a":     "tok:a",
		"tok:b":     "tok:b",
		"tok:del":   "tok:del",
	}
	live := newInvariantTenantWithApps(t, tenantID, []platform.Service{work.New(tenantID, actions.NewAuthority)}, seats...)

	submitControl := func(key, schema, typ, id string, payload any) {
		t.Helper()
		sub := &pb.Submission{
			TenantId: tenantID, PrincipalId: admin.ID, Authority: controlowner.PlatformApp,
			IdempotencyKey: key, Target: &pb.EntityRef{Type: typ, Id: id},
			Schema:  &pb.SchemaRef{Name: schema, Version: 1},
			Payload: platform.Raw(payload),
		}
		if _, refusal := live.Submit(admin, sub, invariantClock); refusal != nil {
			t.Fatalf("%s %s/%s refused: %v (%s)", schema, typ, id, refusal, refusal.Message)
		}
	}
	acceptAdmin := func(schema, typ, id string, payload map[string]any) {
		t.Helper()
		sub := live.submission(schema, typ, id, payload)
		sub.PrincipalId = admin.ID
		if _, refusal := live.Submit(admin, sub, invariantClock); refusal != nil {
			t.Fatalf("%s %s/%s refused: %v (%s)", schema, typ, id, refusal, refusal.Message)
		}
	}

	submitControl("mk-sec", platform.SchemaMarkingSave, platform.MarkingType, "sec", map[string]any{"title": "Secret Compartment", "members": []string{"admin"}})

	falseVal := false
	acceptAdmin(protocol.AppType+".create", protocol.AppType, "ALPHA-PROJ", map[string]any{"name": "alpha", "title": "Alpha"})
	acceptAdmin(protocol.AppType+".create", protocol.AppType, "OTHER-PROJ", map[string]any{"name": "other", "title": "Other"})
	submitControl("proj-alpha-init", protocol.SchemaProjectSave, protocol.ProjectType, "ALPHA-PROJ", map[string]any{
		"title":   "Alpha",
		"members": []platform.ProjectMember{{Member: "admin", Role: protocol.ProjectOwnerRole}, {Member: "delegated", Role: protocol.ProjectEditorRole}},
	})
	submitControl("proj-other-init", protocol.SchemaProjectSave, protocol.ProjectType, "OTHER-PROJ", map[string]any{
		"title":   "Other",
		"members": []platform.ProjectMember{{Member: "admin", Role: protocol.ProjectOwnerRole}},
	})
	acceptAdmin("build.object.create", build.ObjectType, "ALPHA-DOC", map[string]any{
		"project": "ALPHA-PROJ", "name": "doc", "title": "Alpha Document", "plural": "Alpha Documents", "display": "title",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true},
			{"name": "classified", "title": "Classified", "type": "text", "markings": map[string]any{"compartments": []string{"sec"}}},
			{"name": "ainote", "title": "AI Hidden", "type": "text", "aiInput": falseVal},
		},
		"access": []ontology.Access{
			{Role: "manager", Read: "all", Create: true, Edit: true, Archive: true},
			{Role: "viewer", Read: "all"},
		},
	})
	acceptAdmin("build.object.create", build.ObjectType, "OTHER-ITEM", map[string]any{
		"project": "OTHER-PROJ", "name": "item", "title": "Other Item", "plural": "Other Items", "display": "title",
		"fields": []ontology.Field{{Name: "title", Title: "Title", Type: "text", Required: true}},
		"access": []ontology.Access{{Role: "user", Read: "all", Create: true}},
	})
	acceptAdmin("build.object.create", build.ObjectType, "ALPHA-RECIPE", map[string]any{
		"project": "ALPHA-PROJ", "name": "recipe", "title": "Recipe", "plural": "Recipes", "display": "code",
		"fields": []ontology.Field{
			{Name: "code", Title: "Code", Type: "text", Required: true},
			{Name: "ver", Title: "Version", Type: "integer", Required: true},
			{Name: "validfrom", Title: "Valid From", Type: "date", Required: true},
		},
		"versioning": &platform.Versioning{Key: "code", Version: "ver", ValidFrom: "validfrom", Pin: "on_create"},
		"access":     []ontology.Access{{Role: "manager", Read: "all", Create: true, Edit: true}},
	})
	acceptAdmin("build.object.create", build.ObjectType, "ALPHA-BATCH", map[string]any{
		"project": "ALPHA-PROJ", "name": "batch", "title": "Batch", "plural": "Batches", "display": "title",
		"fields": []ontology.Field{
			{Name: "title", Title: "Title", Type: "text", Required: true},
			{Name: "recipe", Title: "Recipe", Type: "reference", Ref: "alpha.recipe", Required: true},
			{Name: "recipever", Title: "Recipe Ver", Type: "integer", ReadOnly: true},
		},
		"versionPins": []platform.VersionPinBinding{{Reference: "recipe", Version: "recipever"}},
		"access":      []ontology.Access{{Role: "manager", Read: "all", Create: true, Edit: true}},
	})
	invariantPublishData(t, live, admin, []build.JointDraftRef{
		{Kind: platform.AssetObject, ID: "ALPHA-DOC"},
		{Kind: platform.AssetObject, ID: "OTHER-ITEM"},
		{Kind: platform.AssetObject, ID: "ALPHA-RECIPE"},
		{Kind: platform.AssetObject, ID: "ALPHA-BATCH"},
	}, "alpha-v1")

	pkgSrc := newInvariantTenant(t, tenantID+"-pkgsrc")
	pkgSrc.accept(t, protocol.AppType+".create", protocol.AppType, "PKG-PROJ", map[string]any{"name": "pkgspace", "title": "Pkg Space"})
	pkgSrc.accept(t, "build.object.create", build.ObjectType, "PKG-CARD", map[string]any{
		"project": "PKG-PROJ", "name": "card", "title": "Pkg Card", "plural": "Pkg Cards", "display": "title",
		"fields": []ontology.Field{{Name: "title", Title: "Title", Type: "text", Required: true}},
		"access": []ontology.Access{{Role: "user", Read: "all", Create: true, Edit: true}},
	})
	pkgSrc.accept(t, "build.app.create", protocol.AppType, "PKG-APP", map[string]any{
		"name": "pkgapp", "title": "Pkg App",
		"resources": []platform.AssetRef{{App: build.ID, Kind: platform.AssetObject, Name: "pkgspace.card"}},
	})
	pkgCandID := invariantPublishData(t, pkgSrc, pkgSrc.member(t), []build.JointDraftRef{
		{Kind: platform.AssetObject, ID: "PKG-CARD"},
		{Kind: platform.AssetApp, ID: "PKG-APP"},
	}, "pkg-cand")
	pkgCand, err := PublicationResolver().ReadCandidate(pkgCandID, pkgSrc.releases.Raw(pkgCandID))
	if err != nil {
		t.Fatal(err)
	}
	pkgDesc := platform.PackageDescriptor{
		ID: "pkgspace", Version: "0.1.0", Namespace: "pkgspace", Title: "Pkg Space",
		Blueprint: &platform.PackageBlueprint{
			Roots:  []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: "pkgapp"}},
			Assets: pkgCand.Assets,
		},
	}
	live.App(controlowner.PlatformApp).(packages.Catalog).BindPackageIndex(&protocol.PackageIndex{Packages: []platform.PackageDescriptor{pkgDesc}})
	submitControl("pkg-install", packages.SchemaPackageInstall, protocol.PackageType, "pkgspace", map[string]any{"id": "pkgspace", "version": "0.1.0"})

	handler := NewHost(Tokens(tokens), live.Tenant).Handler()
	callHTTP := func(method, path, token, ifNoneMatch string, body []byte) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(TenantHeader, tenantID)
		req.Header.Set("Accept-Language", "zh-CN")
		if ifNoneMatch != "" {
			req.Header.Set("If-None-Match", ifNoneMatch)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	mcpList := func(token string) map[string]bool {
		t.Helper()
		rec := callHTTP(http.MethodPost, "/mcp", token, "", []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		if rec.Code != http.StatusOK {
			t.Fatalf("mcp status=%d body=%s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, tool := range resp.Result.Tools {
			out[tool.Name] = true
		}
		return out
	}

	rEntA := callHTTP(http.MethodGet, "/v1/entities", "tok:a", "", nil)
	if rEntA.Code != http.StatusOK || strings.Contains(rEntA.Body.String(), `"classified"`) {
		t.Fatalf("uncleared staff-a should not see marked field classified: %s", rEntA.Body.String())
	}
	etagEnt := rEntA.Header().Get("ETag")
	rEntB304 := callHTTP(http.MethodGet, "/v1/entities", "tok:b", etagEnt, nil)
	if rEntB304.Code != http.StatusNotModified {
		t.Fatalf("role-sharing staff-b expected 304 ETag reuse, got %d", rEntB304.Code)
	}

	rActA := callHTTP(http.MethodGet, "/v1/actions", "tok:a", "", nil)
	etagAct := rActA.Header().Get("ETag")
	acceptAdmin("alpha.doc.create", "alpha.doc", "DOC-1", map[string]any{"title": "Doc 1"})
	acceptAdmin("alpha.doc.create", "alpha.doc", "DOC-2", map[string]any{"title": "Doc 2"})
	if live.Projection.Type("alpha.doc").Rows().Len() != 2 {
		t.Fatalf("expected Rows.Len() == 2, got %d", live.Projection.Type("alpha.doc").Rows().Len())
	}
	if callHTTP(http.MethodGet, "/v1/entities", "tok:b", etagEnt, nil).Code != http.StatusNotModified {
		t.Fatalf("business write must not invalidate /v1/entities cache")
	}
	if callHTTP(http.MethodGet, "/v1/actions", "tok:b", etagAct, nil).Code != http.StatusNotModified {
		t.Fatalf("business write must not invalidate /v1/actions cache")
	}

	submitControl("tr-1", controlowner.SchemaTranslationSet, controlowner.TranslationType, "zh-CN", map[string]any{
		"text": "Alpha Document", "translation": "阿尔法单据",
	})
	rEntTranslated := callHTTP(http.MethodGet, "/v1/entities", "tok:a", etagEnt, nil)
	if rEntTranslated.Code != http.StatusOK || !strings.Contains(rEntTranslated.Body.String(), "阿尔法单据") {
		t.Fatalf("translation update failed to invalidate /v1/entities: status=%d body=%s", rEntTranslated.Code, rEntTranslated.Body.String())
	}

	submitControl("mk-sec-grant-a", platform.SchemaMarkingSave, platform.MarkingType, "sec", map[string]any{"title": "Secret Compartment", "members": []string{"admin", "staff-a"}})
	rEntACleared := callHTTP(http.MethodGet, "/v1/entities", "tok:a", "", nil)
	rEntBUncleared := callHTTP(http.MethodGet, "/v1/entities", "tok:b", "", nil)
	if !strings.Contains(rEntACleared.Body.String(), `"classified"`) || strings.Contains(rEntBUncleared.Body.String(), `"classified"`) {
		t.Fatalf("marking clearance isolation broken between staff-a and staff-b")
	}

	toolsBefore := mcpList("tok:a")
	if !toolsBefore["query_pkgspace_card"] || !toolsBefore["pkgspace_card_create"] {
		t.Fatalf("expected pkgspace tools on /mcp before retire: %v", toolsBefore)
	}

	submitControl("pol-deny-a", protocol.SchemaPolicySave, protocol.PolicyType, "pol-deny-a", map[string]any{
		"effect": "deny", "permission": "pkgspace.card.create", "where": map[string]any{"member": "staff-a"},
	})
	if mcpList("tok:a")["pkgspace_card_create"] || !mcpList("tok:b")["pkgspace_card_create"] {
		t.Fatalf("member-scoped deny policy failed to isolate staff-a from staff-b on /mcp")
	}
	rPolActA := callHTTP(http.MethodGet, "/v1/actions", "tok:a", "", nil)
	rPolActB := callHTTP(http.MethodGet, "/v1/actions", "tok:b", "", nil)
	if strings.Contains(rPolActA.Body.String(), `"pkgspace.card.create"`) || !strings.Contains(rPolActB.Body.String(), `"pkgspace.card.create"`) {
		t.Fatalf("member-scoped deny policy failed to isolate staff-a from staff-b on /v1/actions")
	}

	submitControl("role-custom", protocol.SchemaRoleSave, protocol.RoleType, "editorplus", map[string]any{
		"app": "alpha", "title": "Editor Plus", "actions": []string{"alpha.doc.edit"},
	})
	submitControl("grant-b-custom", controlowner.SchemaGrant, controlowner.MemberType, "staff-b", map[string]any{
		"app": "alpha", "role": "editorplus",
	})
	rActB := callHTTP(http.MethodGet, "/v1/actions", "tok:b", "", nil)
	if !strings.Contains(rActB.Body.String(), `"alpha.doc.edit"`) {
		t.Fatalf("custom role + grant did not immediately appear in staff-b /v1/actions: %s", rActB.Body.String())
	}

	rDelDefs := callHTTP(http.MethodGet, "/v1/definitions", "tok:del", "", nil)
	if !strings.Contains(rDelDefs.Body.String(), `"alpha.doc"`) || strings.Contains(rDelDefs.Body.String(), `"other.item"`) {
		t.Fatalf("delegated builder project boundary violated: %s", rDelDefs.Body.String())
	}
	submitControl("proj-other-add-del", protocol.SchemaProjectSave, protocol.ProjectType, "OTHER-PROJ", map[string]any{
		"title":   "Other",
		"members": []platform.ProjectMember{{Member: "admin", Role: protocol.ProjectOwnerRole}, {Member: "delegated", Role: protocol.ProjectViewerRole}},
	})
	rDelDefsAfter := callHTTP(http.MethodGet, "/v1/definitions", "tok:del", "", nil)
	if !strings.Contains(rDelDefsAfter.Body.String(), `"other.item"`) {
		t.Fatalf("project access update did not invalidate delegated definitions: %s", rDelDefsAfter.Body.String())
	}

	for _, path := range []string{
		"/v1/packages",
		"/v1/packages/pkgspace/ownership?version=0.1.0",
		"/v1/packages/pkgspace/review?version=0.1.0",
		"/v1/packages/pkgspace/preparation?version=0.1.0",
	} {
		if rec := callHTTP(http.MethodGet, path, "tok:admin", "", nil); rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
	}

	submitControl("pkg-drain", packages.SchemaPackageDrain, protocol.PackageType, "pkgspace", map[string]any{"id": "pkgspace", "version": "0.1.0"})
	submitControl("pkg-retire", packages.SchemaPackageRetire, protocol.PackageType, "pkgspace", map[string]any{"id": "pkgspace", "version": "0.1.0"})
	toolsAfter := mcpList("tok:b")
	if toolsAfter["query_pkgspace_card"] || toolsAfter["pkgspace_card_create"] {
		t.Fatalf("retired package tools leaked on /mcp after retire: %v", toolsAfter)
	}

	acceptAdmin("alpha.recipe.create", "alpha.recipe", "R-PIN", map[string]any{"code": "C1", "ver": 1, "validfrom": "2026-01-01"})
	acceptAdmin("alpha.recipe.create", "alpha.recipe", "R-FREE", map[string]any{"code": "C2", "ver": 1, "validfrom": "2026-01-01"})
	acceptAdmin("alpha.batch.create", "alpha.batch", "B-1", map[string]any{"title": "Batch 1", "recipe": "R-PIN"})
	acceptAdmin("alpha.recipe.edit", "alpha.recipe", "R-FREE", map[string]any{"validfrom": "2026-02-01"})
	pinnedEdit := live.submission("alpha.recipe.edit", "alpha.recipe", "R-PIN", map[string]any{"code": "C1-CHANGED"})
	pinnedEdit.PrincipalId = admin.ID
	if _, refusal := live.Submit(admin, pinnedEdit, invariantClock); refusal == nil {
		t.Fatalf("expected versionPins guard to refuse key change on pinned recipe R-PIN")
	}
}
