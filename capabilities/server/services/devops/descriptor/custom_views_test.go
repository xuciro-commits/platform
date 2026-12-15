package descriptor

import (
	"encoding/json"
	"strings"
	"testing"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

func TestCustomViewDescriptorValidationAndDigestLock(t *testing.T) {
	code := `window.XirangView.onContext((ctx) => { console.log(ctx.surface); });`
	validDigest := protocol.CustomViewModuleDigest(code)

	makePkg := func(cv protocol.PackageCustomView, appEntries []protocol.AppMenuEntry) platform.PackageDescriptor {
		appBody := map[string]any{
			"name":  "routing",
			"title": "Routing",
			"pages": []string{"mfg.workorder"},
		}
		if len(appEntries) > 0 {
			appBody["groups"] = []map[string]any{{
				"id":      "ops",
				"title":   "Operations",
				"entries": appEntries,
			}}
		}
		return platform.PackageDescriptor{
			ID: "mfg", Version: "0.1.0", Namespace: "mfg", Title: "Mfg",
			Blueprint: &platform.PackageBlueprint{
				Roots: []platform.AssetRef{{App: "build", Kind: platform.AssetApp, Name: "routing"}},
				Assets: []platform.ReleaseAsset{
					{
						Ref:             platform.AssetRef{App: "build", Kind: platform.AssetObject, Name: "mfg.workorder"},
						ContractVersion: 1, SourceVersion: "1",
						Body: platform.Raw(map[string]any{
							"name":      "workorder",
							"namespace": "mfg",
							"title":     "Work order",
							"actions":   []map[string]any{{"name": "dispatch"}},
						}),
					},
					{
						Ref:             platform.AssetRef{App: "build", Kind: platform.AssetApp, Name: "routing"},
						ContractVersion: 1, SourceVersion: "1",
						Body: platform.Raw(appBody),
					},
				},
				Views: []json.RawMessage{platform.Raw(cv)},
			},
		}
	}

	validCV := protocol.PackageCustomView{
		Name:     "routing-canvas",
		Title:    "Routing canvas",
		Surfaces: []string{"list", "record", "canvas"},
		Object:   "mfg.workorder",
		Reads:    []string{"mfg.workorder"},
		Actions:  []string{"mfg.workorder.dispatch", "mfg.workorder.edit"},
		Digest:   validDigest,
		Module:   code,
	}
	if err := CheckCustomViews(makePkg(validCV, []protocol.AppMenuEntry{{
		Kind: "canvas", ID: "board", Title: "Board", View: "routing-canvas", Object: "mfg.workorder",
	}})); err != nil {
		t.Fatalf("expected valid custom view package, got error: %v", err)
	}

	badDigest := validCV
	badDigest.Digest = "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if err := CheckCustomViews(makePkg(badDigest, nil)); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("expected digest mismatch error, got %v", err)
	}

	badRead := validCV
	badRead.Reads = []string{"secret.vault"}
	if err := CheckCustomViews(makePkg(badRead, nil)); err == nil || !strings.Contains(err.Error(), "unknown read object") {
		t.Fatalf("expected unknown read object error, got %v", err)
	}

	badAction := validCV
	badAction.Actions = []string{"platform.member.grant"}
	if err := CheckCustomViews(makePkg(badAction, nil)); err == nil || !strings.Contains(err.Error(), "unknown action") {
		t.Fatalf("expected unknown action error, got %v", err)
	}

	if err := CheckCustomViews(makePkg(validCV, []protocol.AppMenuEntry{{
		Kind: "canvas", ID: "board", Title: "Board", View: "missing-view",
	}})); err == nil || !strings.Contains(err.Error(), "undeclared custom view") {
		t.Fatalf("expected undeclared canvas view error, got %v", err)
	}
}
