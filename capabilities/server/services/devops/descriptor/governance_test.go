package descriptor

import (
	"encoding/json"
	"strings"
	"testing"

	"platformserver/platform"
)

func testDescriptor(id, ns, surface string, requires []string, contracts bool, objs []map[string]any) platform.PackageDescriptor {
	var roots []platform.AssetRef
	var assets []platform.ReleaseAsset
	if contracts {
		ref := platform.AssetRef{App: "build", Kind: "contract", Name: ns + ".sync"}
		roots = append(roots, ref)
		raw, _ := json.Marshal(map[string]any{"name": ns + ".sync", "major": 1})
		assets = append(assets, platform.ReleaseAsset{Ref: ref, ContractVersion: 1, SourceVersion: "1", Body: raw})
	} else {
		appRef := platform.AssetRef{App: "build", Kind: platform.AssetApp, Name: ns}
		roots = append(roots, appRef)
		appBody := map[string]any{"name": ns, "title": id, "pages": []string{ns + ".anchor", ns + ".contact"}}
		if surface != "" {
			appBody["surface"] = surface
		}
		raw, _ := json.Marshal(appBody)
		assets = append(assets, platform.ReleaseAsset{Ref: appRef, ContractVersion: 1, SourceVersion: "1", Body: raw})
	}
	for _, obj := range objs {
		name, _ := obj["name"].(string)
		ref := platform.AssetRef{App: "build", Kind: platform.AssetObject, Name: ns + "." + name}
		raw, _ := json.Marshal(obj)
		assets = append(assets, platform.ReleaseAsset{Ref: ref, ContractVersion: 1, SourceVersion: "1", Body: raw})
	}
	return platform.PackageDescriptor{
		ID:        id,
		Version:   "1.0.0",
		Namespace: ns,
		Requires:  requires,
		Blueprint: &platform.PackageBlueprint{Roots: roots, Assets: assets},
	}
}

func TestDescriptorGovernanceExportAndIsolation(t *testing.T) {
	md := testDescriptor("mdcore", "mdcore", KindMasterData, nil, false, []map[string]any{
		{
			"name":   "anchor",
			"export": true,
			"sets": []map[string]any{
				{"name": "lines", "direction": "inverse", "object": "mdcore.line"},
				{"name": "contacts", "direction": "inverse", "object": "mdcore.contact"},
			},
		},
		{
			"name":   "contact",
			"export": true,
		},
		{
			"name":   "line",
			"export": false,
		},
	})
	capPkg := testDescriptor("capsync", "capsync", "", nil, true, []map[string]any{
		{"name": "cursor", "export": false},
	})
	app := testDescriptor("appalpha", "appalpha", "", []string{"mdcore@^1.0.0", "capsync@^1.0.0"}, false, []map[string]any{
		{
			"name":   "ticket",
			"fields": []map[string]any{{"name": "anchor", "type": "reference", "ref": "mdcore.anchor"}},
		},
	})

	pkgs := []platform.PackageDescriptor{md, capPkg, app}
	kinds := PackageKinds(pkgs)
	if err := CheckGovernance(pkgs, kinds, nil); err != nil {
		t.Fatalf("valid package graph rejected: %v", err)
	}

	// 1. Referencing unexported detail object must be rejected.
	badUnexported := testDescriptor("appalpha", "appalpha", "", []string{"mdcore@^1.0.0"}, false, []map[string]any{
		{
			"name":   "ticket",
			"fields": []map[string]any{{"name": "line", "type": "reference", "ref": "mdcore.line"}},
		},
	})
	if err := CheckGovernance([]platform.PackageDescriptor{md, badUnexported}, PackageKinds([]platform.PackageDescriptor{md, badUnexported}), nil); err == nil || !strings.Contains(err.Error(), "unexported object mdcore.line") {
		t.Fatalf("expected unexported object rejection, got: %v", err)
	}

	// 2. Exporting a child detail object, capability internal object, or app extends facet must be rejected.
	mdExportDetail := testDescriptor("mdcore", "mdcore", KindMasterData, nil, false, []map[string]any{
		{"name": "anchor", "export": true, "sets": []map[string]any{{"name": "lines", "direction": "inverse", "object": "mdcore.line"}}},
		{"name": "line", "export": true},
	})
	if err := CheckGovernance([]platform.PackageDescriptor{mdExportDetail}, PackageKinds([]platform.PackageDescriptor{mdExportDetail}), nil); err == nil || !strings.Contains(err.Error(), "child detail object") {
		t.Fatalf("expected child detail export rejection, got: %v", err)
	}

	capExportObj := testDescriptor("capsync", "capsync", "", nil, true, []map[string]any{
		{"name": "cursor", "export": true},
	})
	if err := CheckGovernance([]platform.PackageDescriptor{capExportObj}, PackageKinds([]platform.PackageDescriptor{capExportObj}), nil); err == nil || !strings.Contains(err.Error(), "capability package capsync cannot export") {
		t.Fatalf("expected capability export rejection, got: %v", err)
	}

	appExportFacet := testDescriptor("appalpha", "appalpha", "", []string{"mdcore@^1.0.0"}, false, []map[string]any{
		{"name": "profile", "extends": "mdcore.anchor", "export": true},
	})
	if err := CheckGovernance([]platform.PackageDescriptor{md, appExportFacet}, PackageKinds([]platform.PackageDescriptor{md, appExportFacet}), nil); err == nil || !strings.Contains(err.Error(), "side-attachment object") {
		t.Fatalf("expected extends facet export rejection, got: %v", err)
	}
}

func TestDescriptorGovernanceIdentitySovereignty(t *testing.T) {
	md := testDescriptor("mdcore", "mdcore", KindMasterData, nil, false, []map[string]any{
		{"name": "anchor", "export": true},
	})

	// 1. Shadowing a required master-data noun without extends must be rejected.
	shadowNoun := testDescriptor("appalpha", "appalpha", "", []string{"mdcore@^1.0.0"}, false, []map[string]any{
		{"name": "anchor"},
	})
	if err := CheckGovernance([]platform.PackageDescriptor{md, shadowNoun}, PackageKinds([]platform.PackageDescriptor{md, shadowNoun}), nil); err == nil || !strings.Contains(err.Error(), "shadows required master-data object mdcore.anchor") {
		t.Fatalf("expected master-data noun shadow rejection, got: %v", err)
	}

	// 2. Unmanaged 1:1 unique reference to enterprise.element without extends must be rejected.
	shadowPerson := testDescriptor("appalpha", "appalpha", "", nil, false, []map[string]any{
		{
			"name":        "roster",
			"fields":      []map[string]any{{"name": "person", "type": "reference", "ref": "enterprise.element"}},
			"constraints": []map[string]any{{"name": "oneperson", "kind": "unique", "fields": []string{"person"}}},
		},
	})
	if err := CheckGovernance([]platform.PackageDescriptor{shadowPerson}, PackageKinds([]platform.PackageDescriptor{shadowPerson}), nil); err == nil || !strings.Contains(err.Error(), "1:1 unique reference") {
		t.Fatalf("expected 1:1 unique shadow identity rejection, got: %v", err)
	}
}
