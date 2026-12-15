package packages

import (
	"encoding/json"
	"testing"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

func TestRebindPreservesUnderscoreOwnedObjectReferences(t *testing.T) {
	mig := protocol.PackageMigration{
		From: "0.3.2",
		To:   "0.3.3",
		Objects: []protocol.PackageObjectMigration{{
			Object:       "sales.price_list",
			RenameFields: map[string]string{"old_note": "note"},
		}},
		Work: []protocol.PackageWorkMigration{
			{Kind: "approval", From: "sales.price_list.legacy_approve", Policy: "rebind", To: "sales.price_list.approve"},
			{Kind: "flow", From: "sales.retired_sync_flow", Policy: "suspend"},
		},
	}
	rawMig, _ := json.Marshal(mig)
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
			Migrations: []json.RawMessage{rawMig},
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
	decoded, err := protocol.DecodePackageMigrations(rebound.Blueprint.Migrations)
	if err != nil || len(decoded) != 1 {
		t.Fatalf("DecodePackageMigrations after Rebind: %v", err)
	}
	if got := decoded[0].Objects[0].Object; got != "selling.price_list" {
		t.Fatalf("expected rebound migration object selling.price_list, got %q", got)
	}
	if got := decoded[0].Work[0].From; got != "selling.price_list.legacy_approve" {
		t.Fatalf("expected rebound work.from selling.price_list.legacy_approve, got %q", got)
	}
	if got := decoded[0].Work[0].To; got != "selling.price_list.approve" {
		t.Fatalf("expected rebound work.to selling.price_list.approve, got %q", got)
	}
	if got := decoded[0].Work[1].From; got != "selling.retired_sync_flow" {
		t.Fatalf("expected rebound retired flow selling.retired_sync_flow, got %q", got)
	}
}
