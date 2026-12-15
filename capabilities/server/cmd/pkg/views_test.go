package main

import (
	"path/filepath"
	"strings"
	"testing"

	"platformserver/kernel/protocol"
)

func TestPkgCheckBundlesDigestLockedCustomViewsAndRoundTripsSplit(t *testing.T) {
	root := t.TempDir()
	pkgDir := filepath.Join(root, "routingpkg")
	mustWrite := func(rel, content string) {
		t.Helper()
		if err := writeFile(filepath.Join(pkgDir, rel), content); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("package.yaml", `id: routingpkg
version: 0.1.0
namespace: routingpkg
title: Routing Suite
description: Precision routing control package
roots:
  - app: build
    kind: app
    name: routingapp
`)
	mustWrite("objects/workorder/object.yaml", `name: workorder
namespace: routingpkg
title: Work order
plural: Work orders
display: code
access:
  - role: planner
    read: all
    create: true
    edit: true
fields:
  - name: code
    title: Code
    type: text
    required: true
    sourceType: user-input
  - name: scraprate
    title: Scrap rate
    type: decimal
    required: true
states:
  - name: draft
    title: Draft
  - name: scheduled
    title: Scheduled
actions:
  - schedule
`)
	mustWrite("objects/workorder/actions/schedule.yaml", `title: Schedule
roles: [planner]
from: [draft]
transaction:
  steps:
    - target: $subject
      set:
        state: "'scheduled'"
`)
	mustWrite("applications/routingapp.yaml", `name: routingapp
title: Routing App
icon: cpu-chip
pages:
  - routingpkg.workorder
resources:
  - app: build
    kind: object
    name: routingpkg.workorder
groups:
  - id: ops
    title: Operations
    pages:
      - routingpkg.workorder
    entries:
      - kind: canvas
        id: dispatch-board
        title: Dispatch board
        view: routing-canvas
        object: workorder
`)
	jsModule := `window.XirangView.onContext((ctx) => {
  const el = document.getElementById("xirang-view-root");
  if (el) el.textContent = ctx.view + ":" + ctx.locale;
});
`
	mustWrite("views/routing-canvas.js", jsModule)
	mustWrite("views/routing-canvas.yaml", `name: routing-canvas
title: Routing canvas
description: Interactive routing canvas
surfaces: [list, record, canvas]
object: workorder
reads: [workorder]
actions: [schedule, workorder.edit]
`)
	mustWrite("locales/zh-CN.yaml", `Routing Suite: 工艺排程套件
Precision routing control package: 精密工艺排程控制包
Routing App: 工艺排程应用
Operations: 运营作业
Dispatch board: 派工画布
Work order: 工单
Work orders: 工单
planner: 计划员
Code: 工单编码
Scrap rate: 损耗率
Draft: 草稿
Scheduled: 已排程
Schedule: 排程
Routing canvas: 工艺路线画布
Interactive routing canvas: 交互式工艺路线画布
`)

	b, err := lockPackage(pkgDir)
	if err != nil {
		t.Fatalf("lockPackage failed: %v", err)
	}
	if _, err := check(pkgDir); err != nil {
		t.Fatalf("check failed: %v", err)
	}
	if b.descriptor.Blueprint == nil || len(b.descriptor.Blueprint.Views) != 1 {
		t.Fatalf("expected 1 compiled custom view in blueprint, got %+v", b.descriptor.Blueprint)
	}
	decoded, err := protocol.DecodePackageCustomViews(b.descriptor.Blueprint.Views)
	if err != nil {
		t.Fatalf("DecodePackageCustomViews: %v", err)
	}
	wantDigest := protocol.CustomViewModuleDigest(jsModule)
	if decoded[0].Digest != wantDigest || decoded[0].Object != "routingpkg.workorder" || decoded[0].Actions[0] != "routingpkg.workorder.schedule" {
		t.Fatalf("unexpected compiled custom view: %+v", decoded[0])
	}
	if locked, ok := b.lock.Assets["view/routing-canvas"]; !ok || locked.Digest != wantDigest {
		t.Fatalf("expected view/routing-canvas locked with digest %s, got %+v", wantDigest, b.lock.Assets)
	}

	// Missing translation for custom view title must be caught by locales gate!
	mustWrite("views/routing-canvas.yaml", `name: routing-canvas
title: Untranslated view title
surfaces: [canvas]
`)
	if _, err := check(pkgDir); err == nil || !strings.Contains(err.Error(), "Untranslated view title") {
		t.Fatalf("expected missing locale error for custom view title, got %v", err)
	}

	// Restore valid view YAML, write artifact and verify pkg split round-trip equivalence!
	mustWrite("views/routing-canvas.yaml", `name: routing-canvas
title: Routing canvas
description: Interactive routing canvas
surfaces: [list, record, canvas]
object: workorder
reads: [workorder]
actions: [schedule, workorder.edit]
`)
	b, err = lockPackage(pkgDir)
	if err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(root, "routingpkg-0.1.0.json")
	if err := writeFile(artifactPath, b.artifact); err != nil {
		t.Fatal(err)
	}
	splitDir := filepath.Join(root, "split-out")
	if err := split(artifactPath, splitDir); err != nil {
		t.Fatalf("split failed: %v", err)
	}
	rebuilt, err := check(splitDir)
	if err != nil {
		t.Fatalf("check on split output failed: %v", err)
	}
	if err := equivalent([]byte(b.artifact), []byte(rebuilt.artifact)); err != nil {
		t.Fatalf("split round-trip differed: %v", err)
	}
}
