package packages

import (
	"encoding/json"
	"testing"

	"platformserver/platform"
)

func TestRebindPreservesUnderscoreOwnedObjectReferences(t *testing.T) {
	desc := platform.PackageDescriptor{
		ID:      "sales",
		Version: "0.3.3",
		Blueprint: &platform.PackageBlueprint{
			Assets: []platform.ReleaseAsset{
				{
					Ref:  platform.AssetRef{App: "build", Kind: platform.AssetObject, Name: "sales.price_list"},
					Body: json.RawMessage(`{"name":"price_list","namespace":"sales","title":"Price list","plural":"Price lists"}`),
				},
				{
					Ref:  platform.AssetRef{App: "build", Kind: platform.AssetPage, Name: "sales.price_list"},
					Body: json.RawMessage(`{"name":"sales.price_list","object":{"app":"build","kind":"object","name":"sales.price_list"}}`),
				},
			},
		},
	}
	rebound, err := Rebind(desc, "selling")
	if err != nil {
		t.Fatalf("Rebind returned unexpected error: %v", err)
	}
	if got := rebound.Blueprint.Assets[0].Ref.Name; got != "selling.price_list" {
		t.Fatalf("expected object ref selling.price_list, got %q", got)
	}
	if got := rebound.Blueprint.Assets[1].Ref.Name; got != "selling.price_list" {
		t.Fatalf("expected page ref selling.price_list, got %q", got)
	}
}
