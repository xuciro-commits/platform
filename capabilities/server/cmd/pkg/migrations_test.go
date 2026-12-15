package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPkgCheckValidatesBusinessMigrationsDeterminismTypeClosureAndOrphanStates(t *testing.T) {
	root := t.TempDir()
	pkgDir := filepath.Join(root, "mfg")

	// 1. Author and build v0.1.0 baseline artifact.
	writePkgFile(t, pkgDir, "package.yaml", "id: mfg\nversion: 0.1.0\ntitle: Manufacturing\nnamespace: mfg\nartifact: mfg.json\nroots:\n  - {app: build, kind: app, name: mfg}\n")
	writePkgFile(t, pkgDir, "applications/mfg.yaml", "name: mfg\ntitle: Manufacturing\npages:\n  - mfg.workorder\n")
	writePkgFile(t, pkgDir, "flows/mfg-legacy-watcher.yaml", "name: mfg.legacywatcher\ntitle: Legacy Watcher\ndefinition:\n  trigger: \"true\"\n")
	writePkgFile(t, pkgDir, "objects/workorder/object.yaml", `namespace: mfg
name: workorder
title: Work Order
plural: Work Orders
fields:
  - {name: title, title: Title, type: text, required: true, search: true, sourceType: user-input}
  - {name: legacynote, title: Legacy Note, type: text, sourceType: user-input}
  - {name: oldscrappct, title: Old Scrap Percent, type: decimal}
  - {name: urgent, title: Urgent, type: boolean}
  - {name: channel, title: Channel, type: choice, choices: "direct:Direct,partner:Partner,legacyfax:Fax"}
states:
  - {name: draft, title: Draft}
  - {name: queued, title: Queued}
  - {name: halted, title: Halted}
  - {name: pendingrelease, title: Pending Release}
  - {name: completed, title: Completed}
actions:
  - name: legacyrelease
    title: Legacy Release
    from: [draft]
    approval:
      pending: pendingrelease
      levels:
        - {title: Supervisor, manager: true}
    transaction:
      steps:
        - target: $subject
          set:
            state: "'queued'"
`)
	writePkgFile(t, pkgDir, "locales/zh-CN.yaml", `"Manufacturing": "生产制造"
"Legacy Watcher": "旧版监控流"
"Work Order": "生产工单"
"Work Orders": "生产工单"
"Title": "标题"
"Legacy Note": "旧版备注"
"Old Scrap Percent": "旧版损耗百分比"
"Urgent": "加急"
"Channel": "渠道"
"Direct": "直营"
"Partner": "伙伴"
"Fax": "传真"
"Draft": "草稿"
"Queued": "排队中"
"Halted": "已停机"
"Pending Release": "待下达审批"
"Completed": "已完工"
"Legacy Release": "旧版下达"
"Supervisor": "主管"
`)
	v1Built, err := lockPackage(pkgDir)
	if err != nil {
		t.Fatalf("lockPackage v0.1.0: %v", err)
	}
	if _, err := check(pkgDir); err != nil {
		t.Fatalf("check v0.1.0: %v", err)
	}
	// Save v0.1.0 baseline artifact next to pkgDir (standard baseline location).
	baselinePath := filepath.Join(root, "mfg.json")
	if err := os.WriteFile(baselinePath, []byte(v1Built.artifact), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Upgrade to v0.2.0: remove legacywatcher flow, rename legacynote -> operatornote,
	//    replace oldscrappct & urgent with required scraprate & prioritytier,
	//    replace queued/halted/pendingrelease states, narrow channel choices.
	if err := os.Remove(filepath.Join(pkgDir, "flows/mfg-legacy-watcher.yaml")); err != nil {
		t.Fatal(err)
	}
	writePkgFile(t, pkgDir, "package.yaml", "id: mfg\nversion: 0.2.0\ntitle: Manufacturing\nnamespace: mfg\nartifact: mfg.json\nroots:\n  - {app: build, kind: app, name: mfg}\n")
	writePkgFile(t, pkgDir, "objects/workorder/object.yaml", `namespace: mfg
name: workorder
title: Work Order
plural: Work Orders
fields:
  - {name: title, title: Title, type: text, required: true, search: true, sourceType: user-input}
  - {name: operatornote, title: Operator Note, type: text, sourceType: user-input}
  - {name: scraprate, title: Scrap Rate, type: decimal, required: true}
  - {name: prioritytier, title: Priority Tier, type: choice, choices: "standard:Standard,expedite:Expedite", required: true}
  - {name: channel, title: Channel, type: choice, choices: "direct:Direct,partner:Partner"}
states:
  - {name: draft, title: Draft}
  - {name: scheduled, title: Scheduled}
  - {name: paused, title: Paused}
  - {name: awaitingdispatch, title: Awaiting Dispatch}
  - {name: completed, title: Completed}
actions:
  - name: dispatch
    title: Dispatch
    from: [draft]
    approval:
      pending: awaitingdispatch
      levels:
        - {title: Supervisor, manager: true}
    transaction:
      steps:
        - target: $subject
          set:
            state: "'scheduled'"
`)
	baseZhLocale := `"Manufacturing": "生产制造"
"Work Order": "生产工单"
"Work Orders": "生产工单"
"Title": "标题"
"Operator Note": "作业备注"
"Scrap Rate": "损耗率"
"Priority Tier": "优先级档位"
"Standard": "标准"
"Expedite": "加急特批"
"Channel": "渠道"
"Direct": "直营"
"Partner": "伙伴"
"Draft": "草稿"
"Scheduled": "已排程"
"Paused": "已暂停"
"Awaiting Dispatch": "待派工审批"
"Completed": "已完工"
"Dispatch": "派工"
"Supervisor": "主管"
"Upgrade work orders to v2 dispatch model": "升级生产工单至 v2 派工模型"
"Rebind pending release approvals to v2 dispatch": "将在途下达审批改绑至 v2 派工审批"
"Suspend retired legacy watcher flow": "挂起已退役旧版监控流"
`
	writePkgFile(t, pkgDir, "locales/zh-CN.yaml", baseZhLocale)

	// Case A: Without migrations.yaml, pkg check must reject orphan states / removed flow!
	if _, err := lockPackage(pkgDir); err != nil {
		t.Fatalf("lockPackage v0.2.0 without migrations: %v", err)
	}
	if _, err := check(pkgDir); err == nil || !strings.Contains(err.Error(), "without a state migration mapping") {
		t.Fatalf("expected orphan state rejection without migrations.yaml, got: %v", err)
	}

	// Case B: Non-deterministic expression (now()) in migrations.yaml must be rejected!
	writePkgFile(t, pkgDir, "migrations.yaml", `migrations:
  - from: 0.1.0
    to: 0.2.0
    title: Upgrade work orders to v2 dispatch model
    objects:
      - object: workorder
        fields:
          - field: operatornote
            expr: "'at'"
          - field: scraprate
            expr: "if(now() != empty, 0.05, 0.01)"
`)
	if _, err := lockPackage(pkgDir); err == nil || !strings.Contains(err.Error(), "non-deterministic") {
		t.Fatalf("expected non-deterministic now() rejection, got: %v", err)
	}

	// Case C: Type closure violation (text expression for decimal field) must be rejected!
	writePkgFile(t, pkgDir, "migrations.yaml", `migrations:
  - from: 0.1.0
    to: 0.2.0
    title: Upgrade work orders to v2 dispatch model
    objects:
      - object: workorder
        fields:
          - field: scraprate
            expr: "title"
`)
	if _, err := lockPackage(pkgDir); err == nil || !strings.Contains(err.Error(), "scraprate") {
		t.Fatalf("expected type closure rejection for scraprate=title, got: %v", err)
	}

	// Case D: Orphan state (`halted` omitted from states mapping) must be rejected by pkg check!
	writePkgFile(t, pkgDir, "migrations.yaml", `migrations:
  - from: 0.1.0
    to: 0.2.0
    title: Upgrade work orders to v2 dispatch model
    objects:
      - object: workorder
        renameFields:
          legacynote: operatornote
        fields:
          - field: scraprate
            expr: "coalesce(oldscrappct, 0) / 100"
          - field: prioritytier
            expr: "if(coalesce(urgent, false), 'expedite', 'standard')"
        dropFields: [oldscrappct, urgent]
        states:
          queued: scheduled
          pendingrelease: awaitingdispatch
        choices:
          channel:
            legacyfax: direct
    work:
      - kind: approval
        from: workorder.legacyrelease
        policy: rebind
        to: workorder.dispatch
        reason: Rebind pending release approvals to v2 dispatch
      - kind: flow
        from: legacywatcher
        policy: suspend
        reason: Suspend retired legacy watcher flow
`)
	if _, err := lockPackage(pkgDir); err != nil {
		t.Fatalf("lockPackage partial states: %v", err)
	}
	if _, err := check(pkgDir); err == nil || !strings.Contains(err.Error(), "halted") {
		t.Fatalf("expected orphan state halted rejection, got: %v", err)
	}

	// Case E: Complete, valid governed migration passes lock, check, diff, and split round-trip!
	validMigrationsYAML := `migrations:
  - from: 0.1.0
    to: 0.2.0
    title: Upgrade work orders to v2 dispatch model
    objects:
      - object: workorder
        renameFields:
          legacynote: operatornote
        fields:
          - field: scraprate
            expr: "coalesce(oldscrappct, 0) / 100"
          - field: prioritytier
            expr: "if(coalesce(urgent, false), 'expedite', 'standard')"
        dropFields: [oldscrappct, urgent]
        states:
          queued: scheduled
          halted: paused
          pendingrelease: awaitingdispatch
        choices:
          channel:
            legacyfax: direct
    work:
      - kind: approval
        from: workorder.legacyrelease
        policy: rebind
        to: workorder.dispatch
        reason: Rebind pending release approvals to v2 dispatch
      - kind: flow
        from: legacywatcher
        policy: suspend
        reason: Suspend retired legacy watcher flow
`
	writePkgFile(t, pkgDir, "migrations.yaml", validMigrationsYAML)
	v2Built, err := lockPackage(pkgDir)
	if err != nil {
		t.Fatalf("lockPackage valid v0.2.0: %v", err)
	}
	if _, err := check(pkgDir); err != nil {
		t.Fatalf("check valid v0.2.0 failed: %v", err)
	}
	var diffOut bytes.Buffer
	if _, err := diff(pkgDir, &diffOut); err != nil {
		t.Fatalf("diff valid v0.2.0 failed: %v\n%s", err, diffOut.String())
	}
	if !strings.Contains(diffOut.String(), "migrated field scraprate") {
		t.Fatalf("expected diff output to report migrated field scraprate, got:\n%s", diffOut.String())
	}

	// Verify pkg split round-trips blueprint.migrations into migrations.yaml and passes check!
	v2ArtifactPath := filepath.Join(root, "mfg-0.2.0.json")
	if err := os.WriteFile(v2ArtifactPath, []byte(v2Built.artifact), 0o644); err != nil {
		t.Fatal(err)
	}
	splitParent := filepath.Join(root, "split-ws")
	if err := os.MkdirAll(splitParent, 0o755); err != nil {
		t.Fatal(err)
	}
	// Copy v2 artifact as the baseline of splitParent so check verifies exact equivalence too.
	if err := os.WriteFile(filepath.Join(splitParent, "mfg-0.2.0.json"), []byte(v2Built.artifact), 0o644); err != nil {
		t.Fatal(err)
	}
	splitDir := filepath.Join(splitParent, "mfg")
	if err := split(v2ArtifactPath, splitDir); err != nil {
		t.Fatalf("split v0.2.0 artifact: %v", err)
	}
	if !exists(filepath.Join(splitDir, "migrations.yaml")) {
		t.Fatal("expected split to materialize migrations.yaml")
	}
	if _, err := check(splitDir); err != nil {
		t.Fatalf("check after split round-trip failed: %v", err)
	}
}
