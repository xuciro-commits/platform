package host

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	automation "platformserver/services/automate/runtime"
	fileowner "platformserver/services/data/blobs"
	"platformserver/services/devops/packages"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	"platformserver/services/work"
)

func TestInvariantK88PackageBusinessMigrationTransformsRecordsStatesAndInFlightWork(t *testing.T) {
	flowApps := func(tenant string) []platform.Service {
		return []platform.Service{
			work.New(tenant, actions.NewAuthority),
			automation.New(tenant, actions.NewAuthority, PublicationResolver()),
		}
	}
	litExpr := func(kind string, val any) platform.Expr {
		return platform.Expr{Kind: kind, Lit: &platform.ExprLiteral{Value: platform.Raw(val)}}
	}

	buildMfgV1 := func() platform.PackageDescriptor {
		t.Helper()
		src := newInvariantTenantWithApps(t, "k88-mfg-src-0.1.0", flowApps("k88-mfg-src-0.1.0"))
		typ := "invariantproject.workorder"
		queuedLit := litExpr("choice", "queued")
		haltedLit := litExpr("choice", "halted")
		completedLit := litExpr("choice", "completed")
		obj := invariantObject("workorder", "Work order")
		obj["access"] = []map[string]any{
			{"role": "operator", "read": "all", "create": true, "edit": true},
			{"role": "supervisor", "read": "all", "create": true, "edit": true},
			{"role": "director", "read": "all", "create": true, "edit": true},
		}
		obj["fields"] = []ontology.Field{
			{Name: "legacynote", Title: "Legacy note", Type: "text"},
			{Name: "oldscrappct", Title: "Old scrap pct", Type: "integer", Required: true},
			{Name: "urgent", Title: "Urgent", Type: "boolean"},
			{Name: "channel", Title: "Channel", Type: "choice", Choices: "direct,legacyfax,partner", Required: true},
			{Name: "owner", Title: "Owner", Type: "member"},
		}
		obj["states"] = []ontology.State{
			{Name: "draft", Title: "Draft"},
			{Name: "pendingrelease", Title: "Pending release"},
			{Name: "queued", Title: "Queued"},
			{Name: "halted", Title: "Halted"},
			{Name: "completed", Title: "Completed"},
		}
		src.accept(t, "build.object.create", build.ObjectType, "OBJ1", obj)
		v1Actions := []struct {
			id  string
			def ontology.Action
		}{
			{"ACT_QUEUE", ontology.Action{
				Name: "queue", Title: "Queue", From: []string{"draft"},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &queuedLit}},
				}}},
			}},
			{"ACT_HALT", ontology.Action{
				Name: "halt", Title: "Halt", From: []string{"queued"},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &haltedLit}},
				}}},
			}},
			{"ACT_FINISH", ontology.Action{
				Name: "finish", Title: "Finish", From: []string{"queued"},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &completedLit}},
				}}},
			}},
			{"ACT_LEGACYRELEASE", ontology.Action{
				Name: "legacyrelease", Title: "Legacy release", From: []string{"draft"},
				Approval: &ontology.ActionApproval{
					Pending: "pendingrelease",
					Levels:  []ontology.ApproverLevel{{Title: "Supervisor", Role: "supervisor"}},
				},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &queuedLit}},
				}}},
			}},
		}
		appResources := []platform.AssetRef{
			{App: build.ID, Kind: platform.AssetObject, Name: typ},
			{App: build.ID, Kind: platform.AssetFlow, Name: "build.legacywatcher"},
		}
		draftRefs := []build.JointDraftRef{{Kind: platform.AssetObject, ID: "OBJ1"}}
		for _, act := range v1Actions {
			src.accept(t, "build.actiontype.create", build.ActionTypeType, act.id, map[string]any{
				"name": typ + "." + act.def.Name, "object": typ, "definition": act.def,
			})
			src.accept(t, "build.actiontype.publish", build.ActionTypeType, act.id, map[string]any{})
			appResources = append(appResources, platform.AssetRef{App: build.ID, Kind: platform.AssetAction, Name: typ + "." + act.def.Name})
			draftRefs = append(draftRefs, build.JointDraftRef{Kind: platform.AssetAction, ID: act.id})
		}
		src.accept(t, build.SchemaPublish, build.ObjectType, "OBJ1", map[string]any{})
		src.accept(t, "build.process.create", protocol.ProcessType, "PROC1", map[string]any{
			"name": "legacywatcher", "title": "Legacy watcher", "object": typ, "when": "queued",
			"steps": []protocol.ProcessStep{
				{Name: "hold", Title: "Check queue", Kind: "ask", Ask: "operator", Answers: []string{"ok"}, Next: "done"},
				{Name: "done", Kind: "end"},
			},
		})
		src.accept(t, protocol.SchemaProcess, protocol.ProcessType, "PROC1", map[string]any{})
		src.accept(t, "build.app.create", protocol.AppType, "APP1", map[string]any{
			"name": "mfgapp", "title": "Manufacturing",
			"resources": appResources,
		})
		draftRefs = append(draftRefs,
			build.JointDraftRef{Kind: platform.AssetFlow, ID: "PROC1"},
			build.JointDraftRef{Kind: platform.AssetApp, ID: "APP1"},
		)
		cid := invariantPublishData(t, src, src.member(t), draftRefs, "k88-mfg-0.1.0")
		cand, err := PublicationResolver().ReadCandidate(cid, src.releases.Raw(cid))
		if err != nil {
			t.Fatal(err)
		}
		return platform.PackageDescriptor{
			ID: "mfg", Version: "0.1.0", Namespace: "mfg", Title: "Manufacturing",
			Blueprint: &platform.PackageBlueprint{
				Roots:  []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: "mfgapp"}},
				Assets: cand.Assets,
			},
		}
	}

	buildMfgV2 := func() platform.PackageDescriptor {
		t.Helper()
		src := newInvariantTenantWithApps(t, "k88-mfg-src-0.2.0", flowApps("k88-mfg-src-0.2.0"))
		typ := "invariantproject.workorder"
		scheduledLit := litExpr("choice", "scheduled")
		pausedLit := litExpr("choice", "paused")
		maxScrapExpr := platform.Expr{
			Op: "<=", Kind: "boolean",
			Args: []platform.Expr{
				platform.ExprReference("decimal", "scraprate"),
				litExpr("decimal", 0.5),
			},
		}
		obj := invariantObject("workorder", "Work order")
		obj["access"] = []map[string]any{
			{"role": "operator", "read": "all", "create": true, "edit": true},
			{"role": "supervisor", "read": "all", "create": true, "edit": true},
			{"role": "director", "read": "all", "create": true, "edit": true},
		}
		obj["fields"] = []ontology.Field{
			{Name: "operatornote", Title: "Operator note", Type: "text"},
			{Name: "scraprate", Title: "Scrap rate", Type: "decimal", Required: true},
			{Name: "prioritytier", Title: "Priority tier", Type: "choice", Choices: "standard,expedite", Required: true},
			{Name: "channel", Title: "Channel", Type: "choice", Choices: "direct,partner", Required: true},
			{Name: "owner", Title: "Owner", Type: "member"},
		}
		obj["constraints"] = []platform.Constraint{{
			Name: "maxscrap", Kind: "expression", Fields: []string{"scraprate"},
			Message: "Scrap rate cannot exceed 0.50",
			Expr:    &maxScrapExpr,
		}}
		obj["states"] = []ontology.State{
			{Name: "draft", Title: "Draft"},
			{Name: "awaitingdispatch", Title: "Awaiting dispatch"},
			{Name: "scheduled", Title: "Scheduled"},
			{Name: "paused", Title: "Paused"},
			{Name: "completed", Title: "Completed"},
		}
		src.accept(t, "build.object.create", build.ObjectType, "OBJ1", obj)
		v2Actions := []struct {
			id  string
			def ontology.Action
		}{
			{"ACT_SCHEDULE", ontology.Action{
				Name: "schedule", Title: "Schedule", From: []string{"draft"},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &scheduledLit}},
				}}},
			}},
			{"ACT_PAUSE", ontology.Action{
				Name: "pause", Title: "Pause", From: []string{"scheduled"},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &pausedLit}},
				}}},
			}},
			{"ACT_DISPATCH", ontology.Action{
				Name: "dispatch", Title: "Dispatch", From: []string{"draft"},
				Approval: &ontology.ActionApproval{
					Pending: "awaitingdispatch",
					Levels:  []ontology.ApproverLevel{{Title: "Director", Role: "director"}},
				},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &scheduledLit}},
				}}},
			}},
		}
		appResources := []platform.AssetRef{{App: build.ID, Kind: platform.AssetObject, Name: typ}}
		draftRefs := []build.JointDraftRef{{Kind: platform.AssetObject, ID: "OBJ1"}}
		for _, act := range v2Actions {
			src.accept(t, "build.actiontype.create", build.ActionTypeType, act.id, map[string]any{
				"name": typ + "." + act.def.Name, "object": typ, "definition": act.def,
			})
			src.accept(t, "build.actiontype.publish", build.ActionTypeType, act.id, map[string]any{})
			appResources = append(appResources, platform.AssetRef{App: build.ID, Kind: platform.AssetAction, Name: typ + "." + act.def.Name})
			draftRefs = append(draftRefs, build.JointDraftRef{Kind: platform.AssetAction, ID: act.id})
		}
		src.accept(t, build.SchemaPublish, build.ObjectType, "OBJ1", map[string]any{})
		src.accept(t, "build.app.create", protocol.AppType, "APP1", map[string]any{
			"name": "mfgapp", "title": "Manufacturing",
			"resources": appResources,
			"languages": map[string]map[string]string{
				"zh-CN": {
					"Rebind pending legacy release approvals to dispatch": "将待办旧下发审批改绑至新版派工动作",
					"Pause legacy watcher flow after upgrade":             "升级后挂起旧版监控流程",
				},
			},
		})
		draftRefs = append(draftRefs, build.JointDraftRef{Kind: platform.AssetApp, ID: "APP1"})
		cid := invariantPublishData(t, src, src.member(t), draftRefs, "k88-mfg-0.2.0")
		cand, err := PublicationResolver().ReadCandidate(cid, src.releases.Raw(cid))
		if err != nil {
			t.Fatal(err)
		}
		mig := protocol.PackageMigration{
			From:  "0.1.0",
			To:    "0.2.0",
			Title: "Upgrade manufacturing work orders to v0.2.0",
			Objects: []protocol.PackageObjectMigration{{
				Object:       typ,
				RenameFields: map[string]string{"legacynote": "operatornote"},
				Fields: []protocol.PackageFieldMigration{
					{
						Field: "scraprate",
						Expr: platform.Expr{
							Op: "/", Kind: "decimal",
							Args: []platform.Expr{
								platform.ExprReference("integer", "oldscrappct"),
								litExpr("decimal", 100),
							},
						},
					},
					{
						Field: "prioritytier",
						Expr: platform.Expr{
							Op: "if", Kind: "choice",
							Args: []platform.Expr{
								platform.ExprReference("boolean", "urgent"),
								litExpr("choice", "expedite"),
								litExpr("choice", "standard"),
							},
						},
					},
				},
				DropFields: []string{"oldscrappct", "urgent"},
				States: map[string]string{
					"queued":         "scheduled",
					"halted":         "paused",
					"pendingrelease": "awaitingdispatch",
				},
				Choices: map[string]map[string]string{
					"channel": {"legacyfax": "direct"},
				},
			}},
			Work: []protocol.PackageWorkMigration{
				{
					Kind:   "approval",
					From:   typ + ".legacyrelease",
					Policy: "rebind",
					To:     typ + ".dispatch",
					Reason: "Rebind pending legacy release approvals to dispatch",
				},
				{
					Kind:   "flow",
					From:   "build.legacywatcher",
					Policy: "suspend",
					Reason: "Pause legacy watcher flow after upgrade",
				},
			},
		}
		return platform.PackageDescriptor{
			ID: "mfg", Version: "0.2.0", Namespace: "mfg", Title: "Manufacturing",
			Blueprint: &platform.PackageBlueprint{
				Roots:      []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: "mfgapp"}},
				Assets:     cand.Assets,
				Migrations: []json.RawMessage{platform.Raw(mig)},
			},
		}
	}

	v1 := buildMfgV1()
	v2 := buildMfgV2()
	buildMfgV3 := func() platform.PackageDescriptor {
		t.Helper()
		src := newInvariantTenantWithApps(t, "k88-mfg-src-0.3.0", flowApps("k88-mfg-src-0.3.0"))
		typ := "invariantproject.workorder"
		scheduledLit := litExpr("choice", "scheduled")
		pausedLit := litExpr("choice", "paused")
		strictScrapExpr := platform.Expr{
			Op: "<=", Kind: "boolean",
			Args: []platform.Expr{
				platform.ExprReference("decimal", "scraprate"),
				litExpr("decimal", 0.18),
			},
		}
		obj := invariantObject("workorder", "Work order")
		obj["access"] = []map[string]any{
			{"role": "operator", "read": "all", "create": true, "edit": true},
			{"role": "director", "read": "all", "create": true, "edit": true},
		}
		obj["fields"] = []ontology.Field{
			{Name: "cellnote", Title: "Cell note", Type: "text"},
			{Name: "scraprate", Title: "Scrap rate", Type: "decimal", Required: true},
			{Name: "prioritytier", Title: "Priority tier", Type: "choice", Choices: "standard,expedite", Required: true},
			{Name: "channel", Title: "Channel", Type: "choice", Choices: "direct,partner", Required: true},
			{Name: "owner", Title: "Owner", Type: "member"},
		}
		obj["constraints"] = []platform.Constraint{{
			Name: "strictscrap", Kind: "expression", Fields: []string{"scraprate"},
			Message: "Scrap rate cannot exceed 0.18 in v0.3.0",
			Expr:    &strictScrapExpr,
		}}
		obj["states"] = []ontology.State{
			{Name: "draft", Title: "Draft"},
			{Name: "awaitingdispatch", Title: "Awaiting dispatch"},
			{Name: "scheduled", Title: "Scheduled"},
			{Name: "paused", Title: "Paused"},
			{Name: "completed", Title: "Completed"},
		}
		src.accept(t, "build.object.create", build.ObjectType, "OBJ1", obj)
		v3Actions := []struct {
			id  string
			def ontology.Action
		}{
			{"ACT_SCHEDULE", ontology.Action{
				Name: "schedule", Title: "Schedule", From: []string{"draft"},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &scheduledLit}},
				}}},
			}},
			{"ACT_PAUSE", ontology.Action{
				Name: "pause", Title: "Pause", From: []string{"scheduled"},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &pausedLit}},
				}}},
			}},
			{"ACT_DISPATCH", ontology.Action{
				Name: "dispatch", Title: "Dispatch", From: []string{"draft"},
				Approval: &ontology.ActionApproval{
					Pending: "awaitingdispatch",
					Levels:  []ontology.ApproverLevel{{Title: "Director", Role: "director"}},
				},
				Transaction: &platform.BusinessTxn{Subject: typ, Steps: []platform.TxnStep{{
					Name: "setstate", Kind: "update", Target: platform.TxnRef{Type: typ, ID: "$subject"},
					Changes: []platform.TxnSet{{Field: "state", Expr: &scheduledLit}},
				}}},
			}},
		}
		appResources := []platform.AssetRef{{App: build.ID, Kind: platform.AssetObject, Name: typ}}
		draftRefs := []build.JointDraftRef{{Kind: platform.AssetObject, ID: "OBJ1"}}
		for _, act := range v3Actions {
			src.accept(t, "build.actiontype.create", build.ActionTypeType, act.id, map[string]any{
				"name": typ + "." + act.def.Name, "object": typ, "definition": act.def,
			})
			src.accept(t, "build.actiontype.publish", build.ActionTypeType, act.id, map[string]any{})
			appResources = append(appResources, platform.AssetRef{App: build.ID, Kind: platform.AssetAction, Name: typ + "." + act.def.Name})
			draftRefs = append(draftRefs, build.JointDraftRef{Kind: platform.AssetAction, ID: act.id})
		}
		src.accept(t, build.SchemaPublish, build.ObjectType, "OBJ1", map[string]any{})
		src.accept(t, "build.app.create", protocol.AppType, "APP1", map[string]any{
			"name": "mfgapp", "title": "Manufacturing", "resources": appResources,
		})
		draftRefs = append(draftRefs, build.JointDraftRef{Kind: platform.AssetApp, ID: "APP1"})
		cid := invariantPublishData(t, src, src.member(t), draftRefs, "k88-mfg-0.3.0")
		cand, err := PublicationResolver().ReadCandidate(cid, src.releases.Raw(cid))
		if err != nil {
			t.Fatal(err)
		}
		mig23 := protocol.PackageMigration{
			From: "0.2.0", To: "0.3.0", Title: "Upgrade work orders to v0.3.0 cell model",
			Objects: []protocol.PackageObjectMigration{{
				Object:       typ,
				RenameFields: map[string]string{"operatornote": "cellnote"},
			}},
		}
		return platform.PackageDescriptor{
			ID: "mfg", Version: "0.3.0", Namespace: "mfg", Title: "Manufacturing",
			Blueprint: &platform.PackageBlueprint{
				Roots:      []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: "mfgapp"}},
				Assets:     cand.Assets,
				Migrations: []json.RawMessage{platform.Raw(mig23)},
			},
		}
	}
	v3 := buildMfgV3()

	runScenario := func(t *testing.T, usePostgres bool) {
		t.Helper()
		tenantID := "k88-target-mem"
		if usePostgres {
			tenantID = "k88-target-pg"
		}
		seats := []protocol.Seat{
			{Subjects: []string{"pkg-admin"}, Member: platform.Member{ID: "pkg-admin", Roles: map[string]string{"platform": "admin"}}},
			{Subjects: []string{"op-1"}, Member: platform.Member{ID: "op-1", Roles: map[string]string{"mfg": "operator"}}},
			{Subjects: []string{"sup-1"}, Member: platform.Member{ID: "sup-1", Roles: map[string]string{"mfg": "supervisor"}}},
			{Subjects: []string{"dir-1"}, Member: platform.Member{ID: "dir-1", Roles: map[string]string{"mfg": "director"}}},
		}
		target := newInvariantTenantWithApps(t, tenantID, flowApps(tenantID), seats...)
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

		admin, _ := target.Member("pkg-admin")
		op, _ := target.Member("op-1")
		sup, _ := target.Member("sup-1")
		dir, _ := target.Member("dir-1")
		handler := NewHost(Tokens(map[string]string{
			"pkg-admin": "pkg-admin",
			"op-1":      "op-1",
			"sup-1":     "sup-1",
		}), target.Tenant).Handler()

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

		for _, desc := range []platform.PackageDescriptor{v1, v2, v3} {
			prev, iErr := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(desc)})
			if iErr != nil {
				t.Fatal(iErr)
			}
			if refusal := submitAs(admin, "platform", packages.SchemaPackageImport, protocol.PackageType, desc.ID, map[string]any{"id": desc.ID, "digest": prev.Digest}); refusal != nil {
				t.Fatalf("import %s@%s: %#v", desc.ID, desc.Version, refusal)
			}
		}
		if refusal := submitAs(admin, "platform", packages.SchemaPackageInstall, protocol.PackageType, v1.ID, map[string]any{"id": v1.ID, "version": v1.Version, "namespace": "mfg"}); refusal != nil {
			t.Fatalf("install v1: %#v", refusal)
		}

		// Create 4 work orders across states/choices, trigger 1 in-flight approval and 1 in-flight flow instance.
		// WO-1: queued, oldscrappct=5 -> scraprate=0.05, urgent=true -> expedite, channel=legacyfax -> direct (triggers legacywatcher flow).
		if refusal := submitAs(op, build.ID, "mfg.workorder.create", "mfg.workorder", "WO-1", map[string]any{
			"legacynote": "rush spindle", "oldscrappct": 5, "urgent": true, "channel": "legacyfax", "owner": op.ID,
		}); refusal != nil {
			t.Fatalf("create WO-1: %#v", refusal)
		}
		wo1ViewBefore, refusal := target.RecordOf(t.Context(), op, "mfg.workorder", "WO-1", invariantClock)
		if refusal != nil {
			t.Fatal(refusal)
		}
		var wo1CreatedBefore map[string]any
		_ = json.Unmarshal(platform.Raw(wo1ViewBefore.Record), &wo1CreatedBefore)
		createdStampBefore := platform.Raw(wo1CreatedBefore["created"])

		if refusal := submitAs(op, build.ID, "mfg.workorder.queue", "mfg.workorder", "WO-1", map[string]any{}); refusal != nil {
			t.Fatalf("queue WO-1: %#v", refusal)
		}
		target.Work(invariantClock.Add(10 * time.Second))

		// WO-2: pendingrelease with open approval on mfg.workorder.legacyrelease.
		if refusal := submitAs(op, build.ID, "mfg.workorder.create", "mfg.workorder", "WO-2", map[string]any{
			"legacynote": "precision batch", "oldscrappct": 12, "urgent": false, "channel": "partner", "owner": op.ID,
		}); refusal != nil {
			t.Fatalf("create WO-2: %#v", refusal)
		}
		if refusal := submitAs(op, build.ID, "mfg.workorder.legacyrelease", "mfg.workorder", "WO-2", map[string]any{}); refusal != nil {
			t.Fatalf("request legacyrelease WO-2: %#v", refusal)
		}

		// WO-3: halted, oldscrappct=20.
		if refusal := submitAs(op, build.ID, "mfg.workorder.create", "mfg.workorder", "WO-3", map[string]any{
			"legacynote": "awaiting tooling", "oldscrappct": 20, "urgent": false, "channel": "direct", "owner": op.ID,
		}); refusal != nil {
			t.Fatalf("create WO-3: %#v", refusal)
		}
		if refusal := submitAs(op, build.ID, "mfg.workorder.queue", "mfg.workorder", "WO-3", map[string]any{}); refusal != nil {
			t.Fatalf("queue WO-3: %#v", refusal)
		}
		if refusal := submitAs(op, build.ID, "mfg.workorder.halt", "mfg.workorder", "WO-3", map[string]any{}); refusal != nil {
			t.Fatalf("halt WO-3: %#v", refusal)
		}

		// WO-9-BAD: completed, oldscrappct=85 (0.85 violates v0.2.0 maxscrap <= 0.50!) — sorted after WO-1, WO-2, WO-3!
		if refusal := submitAs(op, build.ID, "mfg.workorder.create", "mfg.workorder", "WO-9-BAD", map[string]any{
			"legacynote": "calibration outlier", "oldscrappct": 85, "urgent": true, "channel": "legacyfax", "owner": op.ID,
		}); refusal != nil {
			t.Fatalf("create WO-9-BAD: %#v", refusal)
		}
		if refusal := submitAs(op, build.ID, "mfg.workorder.queue", "mfg.workorder", "WO-9-BAD", map[string]any{}); refusal != nil {
			t.Fatalf("queue WO-9-BAD: %#v", refusal)
		}
		if refusal := submitAs(op, build.ID, "mfg.workorder.finish", "mfg.workorder", "WO-9-BAD", map[string]any{}); refusal != nil {
			t.Fatalf("finish WO-9-BAD: %#v", refusal)
		}
		target.Work(invariantClock.Add(20 * time.Second))

		// 1. Verify Upgrade Review Preview (zh-CN localization, affected records, state/choice mappings, in-flight work counts).
		revReq := httptest.NewRequest(http.MethodGet, "/v1/packages/mfg/review?version=0.2.0", nil)
		revReq.Header.Set("Authorization", "Bearer pkg-admin")
		revReq.Header.Set(TenantHeader, target.ID)
		revReq.Header.Set("Accept-Language", "zh-CN")
		revRec := httptest.NewRecorder()
		handler.ServeHTTP(revRec, revReq)
		if revRec.Code != http.StatusOK {
			t.Fatalf("review HTTP %d: %s", revRec.Code, revRec.Body.String())
		}
		var revBody struct {
			Problems         []string `json:"problems"`
			MigrationPreview *struct {
				FromVersion     string `json:"fromVersion"`
				ToVersion       string `json:"toVersion"`
				Steps           int    `json:"steps"`
				AffectedRecords int    `json:"affectedRecords"`
				InFlightWork    int    `json:"inFlightWork"`
				Objects         []struct {
					Object       string `json:"object"`
					TotalRecords int    `json:"totalRecords"`
					States       []struct {
						From    string `json:"from"`
						To      string `json:"to"`
						Records int    `json:"records"`
					} `json:"states"`
					Choices []struct {
						Field    string `json:"field"`
						Mappings []struct {
							From    string `json:"from"`
							To      string `json:"to"`
							Records int    `json:"records"`
						} `json:"mappings"`
					} `json:"choices"`
				} `json:"objects"`
				Work []struct {
					Kind     string `json:"kind"`
					From     string `json:"from"`
					Policy   string `json:"policy"`
					To       string `json:"to"`
					Reason   string `json:"reason"`
					InFlight int    `json:"inFlight"`
				} `json:"work"`
			} `json:"migrationPreview"`
		}
		if err := json.Unmarshal(revRec.Body.Bytes(), &revBody); err != nil {
			t.Fatal(err)
		}
		if len(revBody.Problems) != 0 {
			t.Fatalf("governed upgrade review had problems: %+v", revBody.Problems)
		}
		if revBody.MigrationPreview == nil || revBody.MigrationPreview.AffectedRecords != 4 || len(revBody.MigrationPreview.Objects) != 1 {
			t.Fatalf("unexpected migrationPreview: %s", revRec.Body.String())
		}
		objImpact := revBody.MigrationPreview.Objects[0]
		stateCounts := map[string]int{}
		for _, sm := range objImpact.States {
			stateCounts[sm.From+"->"+sm.To] = sm.Records
		}
		if stateCounts["queued->scheduled"] != 1 || stateCounts["pendingrelease->awaitingdispatch"] != 1 || stateCounts["halted->paused"] != 1 {
			t.Fatalf("unexpected state mapping counts: %+v", objImpact.States)
		}
		if len(objImpact.Choices) != 1 || objImpact.Choices[0].Field != "channel" || objImpact.Choices[0].Mappings[0].Records != 2 {
			t.Fatalf("unexpected choice mapping counts: %+v", objImpact.Choices)
		}
		var sawApproval, sawFlow bool
		for _, wm := range revBody.MigrationPreview.Work {
			if wm.Kind == "approval" && wm.From == "mfg.workorder.legacyrelease" && wm.Policy == "rebind" && wm.To == "mfg.workorder.dispatch" && wm.InFlight == 1 && wm.Reason == "将待办旧下发审批改绑至新版派工动作" {
				sawApproval = true
			}
			if wm.Kind == "flow" && wm.From == "build.legacywatcher" && wm.Policy == "suspend" && wm.InFlight >= 1 && wm.Reason == "升级后挂起旧版监控流程" {
				sawFlow = true
			}
		}
		if !sawApproval || !sawFlow {
			t.Fatalf("unexpected work disposition preview: %+v", revBody.MigrationPreview.Work)
		}

		// 2. Execute Upgrade -> Stops at deterministic checkpoint on WO-9-BAD (0.85 > 0.50).
		if refusal := submitAs(admin, "platform", packages.SchemaPackageUpgrade, protocol.PackageType, "mfg", map[string]any{"id": "mfg", "version": "0.2.0"}); refusal != nil {
			t.Fatalf("upgrade to 0.2.0 must commit definitions and checkpoint on failing record: %#v", refusal)
		}
		heldAfterCheckpoint := target.PackageOwner.InstalledPackages()["mfg"]
		if heldAfterCheckpoint == nil || heldAfterCheckpoint.Migration == nil ||
			heldAfterCheckpoint.Migration.Status != "checkpointed" ||
			heldAfterCheckpoint.Migration.FailedRecord != "mfg.workorder/WO-9-BAD" ||
			heldAfterCheckpoint.Migration.Cursor != "WO-3" {
			t.Fatalf("expected deterministic checkpoint at WO-3 failing on WO-9-BAD, got pkg=%+v mig=%+v", heldAfterCheckpoint, heldAfterCheckpoint.Migration)
		}

		// 3. Test Rollback from Checkpoint -> Restores 0.1.0 definitions AND restores WO-1, WO-2, WO-3 pre-migration v1 fields & states!
		if refusal := submitAs(admin, "platform", packages.SchemaPackageRollback, protocol.PackageType, "mfg", map[string]any{"id": "mfg", "version": "0.1.0"}); refusal != nil {
			t.Fatalf("rollback from checkpoint to 0.1.0 failed: %#v", refusal)
		}
		heldAfterRollback := target.PackageOwner.InstalledPackages()["mfg"]
		if heldAfterRollback == nil || heldAfterRollback.Version != "0.1.0" || heldAfterRollback.Migration != nil {
			t.Fatalf("rollback must restore 0.1.0 and clear migration checkpoint: %+v", heldAfterRollback)
		}
		wo1RolledBackView, refusal := target.RecordOf(t.Context(), op, "mfg.workorder", "WO-1", invariantClock.Add(60*time.Second))
		if refusal != nil {
			t.Fatalf("read WO-1 after rollback: %#v", refusal)
		}
		var wo1RolledBack map[string]any
		_ = json.Unmarshal(platform.Raw(wo1RolledBackView.Record), &wo1RolledBack)
		if wo1RolledBack["legacynote"] != "rush spindle" || wo1RolledBack["state"] != "queued" || wo1RolledBack["channel"] != "legacyfax" {
			t.Fatalf("rollback did not restore exact v0.1.0 fields/state: %#v", wo1RolledBack)
		}
		if _, leaked := wo1RolledBack["operatornote"]; leaked {
			t.Fatalf("rollback leaked v0.2.0 field operatornote: %#v", wo1RolledBack)
		}

		// 4. Upgrade again -> hits same deterministic checkpoint on WO-9-BAD -> recover via platform.package.migrate override!
		if refusal := submitAs(admin, "platform", packages.SchemaPackageUpgrade, protocol.PackageType, "mfg", map[string]any{"id": "mfg", "version": "0.2.0"}); refusal != nil {
			t.Fatalf("second upgrade to 0.2.0 failed: %#v", refusal)
		}
		if refusal := submitAs(admin, "platform", "platform.package.migrate", protocol.PackageType, "mfg", map[string]any{
			"id": "mfg",
			"overrides": map[string]any{
				"mfg.workorder/WO-9-BAD": map[string]any{"scraprate": "0.15"},
			},
		}); refusal != nil {
			t.Fatalf("resume migration from checkpoint failed: %#v", refusal)
		}
		heldCompleted := target.PackageOwner.InstalledPackages()["mfg"]
		if heldCompleted == nil || heldCompleted.Migration == nil || heldCompleted.Migration.Status != "completed" {
			t.Fatalf("expected completed migration state, got %+v", heldCompleted)
		}

		// 5. Verify migrated records, retired obsolete fields/states, preserved Created & history provenance!
		wo1ViewAfter, refusal := target.RecordOf(t.Context(), op, "mfg.workorder", "WO-1", invariantClock.Add(90*time.Second))
		if refusal != nil {
			t.Fatalf("read WO-1 after migration: %#v", refusal)
		}
		var wo1After map[string]any
		if err := json.Unmarshal(platform.Raw(wo1ViewAfter.Record), &wo1After); err != nil {
			t.Fatal(err)
		}
		if wo1After["operatornote"] != "rush spindle" ||
			wo1After["prioritytier"] != "expedite" ||
			wo1After["channel"] != "direct" ||
			wo1After["state"] != "scheduled" ||
			fmt.Sprint(wo1After["scraprate"]) != "0.05" {
			t.Fatalf("unexpected migrated WO-1 fields: %#v", wo1After)
		}
		for _, retiredField := range []string{"legacynote", "oldscrappct", "urgent"} {
			if _, present := wo1After[retiredField]; present {
				t.Fatalf("retired field %q leaked in live WO-1 JSON: %#v", retiredField, wo1After)
			}
		}
		if !bytes.Equal(platform.Raw(wo1After["created"]), createdStampBefore) {
			t.Fatalf("migration mutated original created stamp: got %s, want %s", platform.Raw(wo1After["created"]), createdStampBefore)
		}
		target.Lane.Lock()
		wo1StoredRow := target.Projection.Type("mfg.workorder").Rows().Get("WO-1")
		rawRowImg, rawImgErr := wo1StoredRow.Image()
		history := wo1StoredRow.RecordHistory()
		target.Lane.Unlock()
		if rawImgErr != nil || strings.Contains(string(rawRowImg), "legacynote") || strings.Contains(string(rawRowImg), "oldscrappct") {
			t.Fatalf("retired v1 fields lingered in underlying stored row image: %s (err=%v)", rawRowImg, rawImgErr)
		}
		if len(history) < 3 {
			t.Fatalf("expected full history provenance retained on WO-1, got %d changes", len(history))
		}

		// Verify WO-3 state halted -> paused and WO-9-BAD override scraprate=0.15.
		wo3View, refusal := target.RecordOf(t.Context(), op, "mfg.workorder", "WO-3", invariantClock.Add(90*time.Second))
		if refusal != nil {
			t.Fatal(refusal)
		}
		var wo3Map, woBadMap map[string]any
		_ = json.Unmarshal(platform.Raw(wo3View.Record), &wo3Map)
		if wo3Map["state"] != "paused" || fmt.Sprint(wo3Map["scraprate"]) != "0.2" {
			t.Fatalf("unexpected WO-3 after migration: %#v", wo3Map)
		}
		woBadView, refusal := target.RecordOf(t.Context(), op, "mfg.workorder", "WO-9-BAD", invariantClock.Add(90*time.Second))
		if refusal != nil {
			t.Fatal(refusal)
		}
		_ = json.Unmarshal(platform.Raw(woBadView.Record), &woBadMap)
		if woBadMap["state"] != "completed" || fmt.Sprint(woBadMap["scraprate"]) != "0.15" || woBadMap["channel"] != "direct" {
			t.Fatalf("unexpected WO-9-BAD after override migration: %#v", woBadMap)
		}

		// 6. Verify rebound in-flight approval on WO-2 executes mfg.workorder.dispatch -> state "scheduled"!
		target.Lane.Lock()
		approvals, _, refusal := platform.Find[protocol.ApprovalRequest](target.automation(protocol.WorkApp, false), platform.Query{})
		target.Lane.Unlock()
		if refusal != nil || len(approvals) != 1 {
			t.Fatalf("expected 1 in-flight approval, got %+v err=%#v", approvals, refusal)
		}
		appReq := approvals[0]
		if appReq.Action != "mfg.workorder.dispatch" || appReq.State != "pending" {
			t.Fatalf("expected approval rebound to mfg.workorder.dispatch in pending state, got %+v", appReq)
		}
		if refusal := submitAs(sup, protocol.WorkApp, "work.approval.approve", protocol.WorkApprovalType, appReq.ID, map[string]any{"note": "Old supervisor must no longer be approver"}); refusal == nil {
			t.Fatalf("expected old supervisor sup-1 to be refused after rebind to director role")
		}
		if refusal := submitAs(dir, protocol.WorkApp, "work.approval.approve", protocol.WorkApprovalType, appReq.ID, map[string]any{"note": "Approved post-upgrade by director"}); refusal != nil {
			t.Fatalf("approve rebound approval as director failed: %#v", refusal)
		}
		wo2View, refusal := target.RecordOf(t.Context(), op, "mfg.workorder", "WO-2", invariantClock.Add(100*time.Second))
		if refusal != nil {
			t.Fatal(refusal)
		}
		var wo2Map map[string]any
		_ = json.Unmarshal(platform.Raw(wo2View.Record), &wo2Map)
		if wo2Map["state"] != "scheduled" || wo2Map["operatornote"] != "precision batch" || fmt.Sprint(wo2Map["scraprate"]) != "0.12" {
			t.Fatalf("approving rebound approval did not transition WO-2 to scheduled: %#v", wo2Map)
		}

		// 7. Verify suspended flow instances are stopped/held and process is paused/archived.
		target.Lane.Lock()
		instances, _, refusal := platform.Find[protocol.FlowInstance](target.automation(protocol.FlowApp, false), platform.Query{})
		target.Lane.Unlock()
		if refusal != nil || len(instances) == 0 {
			t.Fatalf("expected flow instances recorded, got %+v err=%#v", instances, refusal)
		}
		for _, inst := range instances {
			if strings.HasSuffix(inst.Flow, "legacywatcher") && (inst.State == "running" || inst.State == "waiting") {
				t.Fatalf("suspended legacywatcher flow instance remained active: %+v", inst)
			}
		}

		// 7b. Multi-generation rollback guard: edit WO-1 in v0.2.0, attempt v0.2.0 -> v0.3.0 (checkpoints on WO-3 0.20 > 0.18), rollback to v0.2.0 -> must preserve v0.2.0 edit!
		if refusal := submitAs(op, build.ID, "mfg.workorder.edit", "mfg.workorder", "WO-1", map[string]any{"operatornote": "edited in v0.2.0"}); refusal != nil {
			t.Fatalf("edit WO-1 in v0.2.0: %#v", refusal)
		}
		if refusal := submitAs(admin, "platform", packages.SchemaPackageUpgrade, protocol.PackageType, "mfg", map[string]any{"id": "mfg", "version": "0.3.0"}); refusal != nil {
			t.Fatalf("upgrade to 0.3.0: %#v", refusal)
		}
		heldV3Cp := target.PackageOwner.InstalledPackages()["mfg"]
		if heldV3Cp == nil || heldV3Cp.Migration == nil || heldV3Cp.Migration.Status != "checkpointed" || heldV3Cp.Migration.FailedRecord != "mfg.workorder/WO-3" {
			t.Fatalf("expected v0.3.0 checkpoint on WO-3, got %+v", heldV3Cp)
		}
		if refusal := submitAs(admin, "platform", packages.SchemaPackageRollback, protocol.PackageType, "mfg", map[string]any{"id": "mfg", "version": "0.2.0"}); refusal != nil {
			t.Fatalf("rollback 0.3.0 -> 0.2.0 failed: %#v", refusal)
		}
		wo1AfterV3Rb, refusal := target.RecordOf(t.Context(), op, "mfg.workorder", "WO-1", invariantClock.Add(110*time.Second))
		if refusal != nil {
			t.Fatal(refusal)
		}
		var wo1V3RbMap map[string]any
		_ = json.Unmarshal(platform.Raw(wo1AfterV3Rb.Record), &wo1V3RbMap)
		if wo1V3RbMap["operatornote"] != "edited in v0.2.0" || wo1V3RbMap["state"] != "scheduled" {
			t.Fatalf("multi-generation rollback 0.3.0 -> 0.2.0 lost v0.2.0 business edit: %#v", wo1V3RbMap)
		}

		// 8. Verify byte-identical journal replay (both in-memory and PostgreSQL 18.6)!
		entriesToReplay := target.entries
		if usePostgres && loadPGEntries != nil {
			var pErr error
			entriesToReplay, pErr = loadPGEntries()
			if pErr != nil {
				t.Fatal(pErr)
			}
		}
		replayed := newInvariantTenantReplayWithApps(t, target.ID, flowApps(target.ID), seats...)
		replayed.Files = target.Files
		if err := replayed.Replay(entriesToReplay); err != nil {
			t.Fatalf("replay: %v", err)
		}
		for _, id := range []string{"WO-1", "WO-2", "WO-3", "WO-9-BAD"} {
			origRec, r1 := target.RecordOf(t.Context(), op, "mfg.workorder", id, invariantClock.Add(120*time.Second))
			repRec, r2 := replayed.RecordOf(t.Context(), op, "mfg.workorder", id, invariantClock.Add(120*time.Second))
			if r1 != nil || r2 != nil || !bytes.Equal(platform.Raw(origRec.Record), platform.Raw(repRec.Record)) {
				t.Fatalf("replay mismatch on %s:\norig=%s\nrep =%s", id, platform.Raw(origRec.Record), platform.Raw(repRec.Record))
			}
		}
		if target.quarantined() {
			t.Fatal("target tenant quarantined")
		}
	}

	t.Run("memory", func(t *testing.T) {
		runScenario(t, false)
	})
	t.Run("postgres", func(t *testing.T) {
		runScenario(t, true)
	})
}
