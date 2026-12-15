package descriptor

import (
	"encoding/json"
	"strings"
	"testing"

	"platformserver/kernel/protocol"
	"platformserver/platform"
)

func buildMigrationTestPackage(version string, objects []map[string]any, extraAssets []platform.ReleaseAsset, migrations []protocol.PackageMigration) platform.PackageDescriptor {
	appRef := platform.AssetRef{App: "build", Kind: platform.AssetApp, Name: "mfg"}
	appRaw, _ := json.Marshal(map[string]any{"name": "mfg", "title": "Manufacturing"})
	assets := []platform.ReleaseAsset{{Ref: appRef, ContractVersion: 1, SourceVersion: "1", Body: appRaw}}
	for _, obj := range objects {
		name, _ := obj["name"].(string)
		ref := platform.AssetRef{App: "build", Kind: platform.AssetObject, Name: "mfg." + name}
		raw, _ := json.Marshal(obj)
		assets = append(assets, platform.ReleaseAsset{Ref: ref, ContractVersion: 1, SourceVersion: "1", Body: raw})
	}
	assets = append(assets, extraAssets...)
	var rawMigs []json.RawMessage
	for _, m := range migrations {
		raw, _ := json.Marshal(m)
		rawMigs = append(rawMigs, raw)
	}
	return platform.PackageDescriptor{
		ID:        "mfg",
		Version:   version,
		Namespace: "mfg",
		Blueprint: &platform.PackageBlueprint{
			Roots:      []platform.AssetRef{appRef},
			Assets:     assets,
			Migrations: rawMigs,
		},
	}
}

func TestPackageMigrationsValidateDeterminismTypeClosureAndOrphanStates(t *testing.T) {
	v1Flow := platform.ReleaseAsset{
		Ref:             platform.AssetRef{App: "build", Kind: platform.AssetFlow, Name: "mfg.legacy_watcher"},
		ContractVersion: 1,
		SourceVersion:   "1.flow-1",
		Body:            json.RawMessage(`{"name":"mfg.legacy_watcher","title":"Legacy Watcher"}`),
	}
	v1Obj := map[string]any{
		"namespace": "mfg",
		"name":      "workorder",
		"title":     "Work Order",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true},
			{"name": "legacy_note", "title": "Legacy Note", "type": "text"},
			{"name": "old_scrap_pct", "title": "Old Scrap %", "type": "decimal"},
			{"name": "urgent", "title": "Urgent", "type": "boolean"},
			{"name": "channel", "title": "Channel", "type": "choice", "choices": "direct:Direct,partner:Partner,legacy_fax:Fax"},
		},
		"states": []map[string]any{
			{"name": "draft", "title": "Draft"},
			{"name": "queued", "title": "Queued"},
			{"name": "halted", "title": "Halted"},
			{"name": "pending_release", "title": "Pending Release"},
			{"name": "completed", "title": "Completed"},
		},
		"actions": []map[string]any{
			{
				"name":     "legacy_release",
				"title":    "Legacy Release",
				"from":     []string{"draft"},
				"approval": map[string]any{"pending": "pending_release", "levels": []map[string]any{{"title": "Supervisor", "manager": true}}},
			},
		},
	}

	v2Obj := map[string]any{
		"namespace": "mfg",
		"name":      "workorder",
		"title":     "Work Order",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true},
			{"name": "operator_note", "title": "Operator Note", "type": "text"},
			{"name": "scrap_rate", "title": "Scrap Rate", "type": "decimal", "required": true},
			{"name": "priority_tier", "title": "Priority Tier", "type": "choice", "choices": "standard:Standard,expedite:Expedite", "required": true},
			{"name": "channel", "title": "Channel", "type": "choice", "choices": "direct:Direct,partner:Partner"},
		},
		"states": []map[string]any{
			{"name": "draft", "title": "Draft"},
			{"name": "scheduled", "title": "Scheduled"},
			{"name": "paused", "title": "Paused"},
			{"name": "awaiting_dispatch", "title": "Awaiting Dispatch"},
			{"name": "completed", "title": "Completed"},
		},
		"actions": []map[string]any{
			{
				"name":     "dispatch",
				"title":    "Dispatch",
				"from":     []string{"draft"},
				"approval": map[string]any{"pending": "awaiting_dispatch", "levels": []map[string]any{{"title": "Supervisor", "manager": true}}},
			},
		},
	}

	prev := buildMigrationTestPackage("0.1.0", []map[string]any{v1Obj}, []platform.ReleaseAsset{v1Flow}, nil)

	validScrapExpr := platform.Expr{
		Op:   "/",
		Kind: "decimal",
		Args: []platform.Expr{
			{
				Op:   "coalesce",
				Kind: "decimal",
				Args: []platform.Expr{
					platform.ExprReference("decimal", "old_scrap_pct"),
					{Kind: "decimal", Lit: &platform.ExprLiteral{Value: json.RawMessage("0")}},
				},
			},
			{Kind: "decimal", Lit: &platform.ExprLiteral{Value: json.RawMessage("100")}},
		},
	}
	validTierExpr := platform.Expr{
		Op:   "if",
		Kind: "choice",
		Args: []platform.Expr{
			{
				Op:   "coalesce",
				Kind: "boolean",
				Args: []platform.Expr{
					platform.ExprReference("boolean", "urgent"),
					{Kind: "boolean", Lit: &platform.ExprLiteral{Value: json.RawMessage("false")}},
				},
			},
			{Kind: "choice", Lit: &platform.ExprLiteral{Value: json.RawMessage(`"expedite"`)}},
			{Kind: "choice", Lit: &platform.ExprLiteral{Value: json.RawMessage(`"standard"`)}},
		},
	}

	makeValidMig := func() protocol.PackageMigration {
		return protocol.PackageMigration{
			From:  "0.1.0",
			To:    "0.2.0",
			Title: "Upgrade work orders to v2 dispatch model",
			Objects: []protocol.PackageObjectMigration{{
				Object:       "mfg.workorder",
				RenameFields: map[string]string{"legacy_note": "operator_note"},
				Fields: []protocol.PackageFieldMigration{
					{Field: "scrap_rate", Expr: validScrapExpr},
					{Field: "priority_tier", Expr: validTierExpr},
				},
				DropFields: []string{"old_scrap_pct", "urgent"},
				States: map[string]string{
					"queued":          "scheduled",
					"halted":          "paused",
					"pending_release": "awaiting_dispatch",
				},
				Choices: map[string]map[string]string{
					"channel": {"legacy_fax": "direct"},
				},
			}},
			Work: []protocol.PackageWorkMigration{
				{
					Kind:   "approval",
					From:   "mfg.workorder.legacy_release",
					Policy: "rebind",
					To:     "mfg.workorder.dispatch",
					Reason: "Rebind pending release approvals to v2 dispatch approval",
				},
				{
					Kind:   "flow",
					From:   "mfg.legacy_watcher",
					Policy: "suspend",
					Reason: "Suspend retired legacy watcher flow",
				},
			},
		}
	}

	validV2 := buildMigrationTestPackage("0.2.0", []map[string]any{v2Obj}, nil, []protocol.PackageMigration{makeValidMig()})
	if err := CheckMigrations(validV2); err != nil {
		t.Fatalf("CheckMigrations rejected valid migration: %v", err)
	}
	if err := CheckMigrationsAgainstBaseline(&prev, validV2); err != nil {
		t.Fatalf("CheckMigrationsAgainstBaseline rejected valid migration: %v", err)
	}

	// 1. Non-deterministic expressions ($now, $today, $me, workdays, caller.id, path, aggregate) must be rejected.
	for _, tc := range []struct {
		name string
		expr platform.Expr
		want string
	}{
		{"now", platform.Expr{Op: "$now", Kind: "datetime"}, "non-deterministic"},
		{"today", platform.Expr{Op: "$today", Kind: "date"}, "non-deterministic"},
		{"me", platform.Expr{Op: "$me", Kind: "reference"}, "non-deterministic"},
		{"caller", platform.ExprReference("text", "caller.id"), "non-deterministic"},
		{"path", platform.Expr{Op: "path", Kind: "text", Path: []string{"title"}, Args: []platform.Expr{platform.ExprReference("reference", "customer")}}, "cross-record"},
		{"agg", func() platform.Expr {
			var e platform.Expr
			_ = json.Unmarshal([]byte(`{"op":"count","kind":"integer","agg":{"source":"lines"}}`), &e)
			return e
		}(), "cross-record"},
	} {
		bad := makeValidMig()
		bad.Objects[0].Fields[0].Expr = tc.expr
		pkg := buildMigrationTestPackage("0.2.0", []map[string]any{v2Obj}, nil, []protocol.PackageMigration{bad})
		if err := CheckMigrations(pkg); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("case %s: expected %q rejection, got: %v", tc.name, tc.want, err)
		}
	}

	// 2. Type closure failure (returning text for decimal field, or unknown choice literal) must be rejected.
	badType := makeValidMig()
	badType.Objects[0].Fields[0].Expr = platform.ExprReference("text", "title")
	pkgBadType := buildMigrationTestPackage("0.2.0", []map[string]any{v2Obj}, nil, []protocol.PackageMigration{badType})
	if err := CheckMigrationsAgainstBaseline(&prev, pkgBadType); err == nil || !strings.Contains(err.Error(), "scrap_rate") {
		t.Fatalf("expected type closure rejection on scrap_rate, got: %v", err)
	}

	badChoiceLit := makeValidMig()
	badChoiceLit.Objects[0].Fields[1].Expr = platform.Expr{Kind: "choice", Lit: &platform.ExprLiteral{Value: json.RawMessage(`"nonexistent_tier"`)}}
	pkgBadChoiceLit := buildMigrationTestPackage("0.2.0", []map[string]any{v2Obj}, nil, []protocol.PackageMigration{badChoiceLit})
	if err := CheckMigrationsAgainstBaseline(&prev, pkgBadChoiceLit); err == nil || !strings.Contains(err.Error(), "nonexistent_tier") {
		t.Fatalf("expected invalid choice literal rejection, got: %v", err)
	}

	// 3. Unhandled orphan state (halted removed in v2 without states mapping, or no migration declared at all) must be rejected.
	orphanState := makeValidMig()
	delete(orphanState.Objects[0].States, "halted")
	pkgOrphanState := buildMigrationTestPackage("0.2.0", []map[string]any{v2Obj}, nil, []protocol.PackageMigration{orphanState})
	if err := CheckMigrationsAgainstBaseline(&prev, pkgOrphanState); err == nil || !strings.Contains(err.Error(), "halted") {
		t.Fatalf("expected orphan state halted rejection, got: %v", err)
	}

	pkgNoMigAtAll := buildMigrationTestPackage("0.2.0", []map[string]any{v2Obj}, nil, nil)
	if err := CheckMigrationsAgainstBaseline(&prev, pkgNoMigAtAll); err == nil || !strings.Contains(err.Error(), "state") {
		t.Fatalf("expected missing state migration rejection when states were removed without migrations, got: %v", err)
	}

	// 4. Unhandled narrowed choice value (legacy_fax removed without choices mapping) must be rejected.
	orphanChoice := makeValidMig()
	orphanChoice.Objects[0].Choices = nil
	pkgOrphanChoice := buildMigrationTestPackage("0.2.0", []map[string]any{v2Obj}, nil, []protocol.PackageMigration{orphanChoice})
	if err := CheckMigrationsAgainstBaseline(&prev, pkgOrphanChoice); err == nil || !strings.Contains(err.Error(), "legacy_fax") {
		t.Fatalf("expected orphan choice legacy_fax rejection, got: %v", err)
	}

	// 5. Unhandled removed approval action or flow must be rejected; invalid rebind target must be rejected.
	orphanWork := makeValidMig()
	orphanWork.Work = orphanWork.Work[:1] // drops mfg.legacy_watcher flow policy
	pkgOrphanWork := buildMigrationTestPackage("0.2.0", []map[string]any{v2Obj}, nil, []protocol.PackageMigration{orphanWork})
	if err := CheckMigrationsAgainstBaseline(&prev, pkgOrphanWork); err == nil || !strings.Contains(err.Error(), "mfg.legacy_watcher") {
		t.Fatalf("expected orphan removed flow rejection, got: %v", err)
	}

	badRebind := makeValidMig()
	badRebind.Work[0].To = "mfg.workorder.does_not_exist"
	pkgBadRebind := buildMigrationTestPackage("0.2.0", []map[string]any{v2Obj}, nil, []protocol.PackageMigration{badRebind})
	if err := CheckMigrations(pkgBadRebind); err == nil || !strings.Contains(err.Error(), "mfg.workorder.does_not_exist") {
		t.Fatalf("expected invalid rebind target rejection, got: %v", err)
	}

	// 6. Immutable ledger objects cannot declare record mutations.
	ledgerObj := map[string]any{
		"namespace": "mfg",
		"name":      "ledgerentry",
		"title":     "Ledger Entry",
		"ledger":    true,
		"fields":    []map[string]any{{"name": "note", "title": "Note", "type": "text"}},
	}
	badLedgerMig := protocol.PackageMigration{
		From:    "0.1.0",
		To:      "0.2.0",
		Objects: []protocol.PackageObjectMigration{{Object: "mfg.ledgerentry", DropFields: []string{"old"}}},
	}
	pkgLedger := buildMigrationTestPackage("0.2.0", []map[string]any{ledgerObj}, nil, []protocol.PackageMigration{badLedgerMig})
	if err := CheckMigrations(pkgLedger); err == nil || !strings.Contains(err.Error(), "ledger") {
		t.Fatalf("expected ledger immutability rejection, got: %v", err)
	}
}
