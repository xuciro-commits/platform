package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePkgFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGovernanceSameLayerAppDependencyRejected(t *testing.T) {
	root := t.TempDir()
	appB := filepath.Join(root, "appb")
	writePkgFile(t, appB, "package.yaml", "id: appb\nversion: 1.0.0\ntitle: App B\nnamespace: appb\nroots:\n  - {app: build, kind: app, name: appb}\n")
	writePkgFile(t, appB, "applications/appb.yaml", "name: appb\ntitle: App B\n")
	writePkgFile(t, appB, "objects/note/object.yaml", "namespace: appb\nname: note\ntitle: Note\nexport: true\nfields:\n  - {name: title, title: Title, type: text, required: true, sourceType: user-input}\n")

	appA := filepath.Join(root, "appa")
	writePkgFile(t, appA, "package.yaml", "id: appa\nversion: 1.0.0\ntitle: App A\nnamespace: appa\nrequires:\n  - appb@^1.0.0\nroots:\n  - {app: build, kind: app, name: appa}\n")
	writePkgFile(t, appA, "applications/appa.yaml", "name: appa\ntitle: App A\n")
	writePkgFile(t, appA, "objects/entry/object.yaml", "namespace: appa\nname: entry\ntitle: Entry\nfields:\n  - {name: note, title: Note, type: reference, ref: appb.note}\n")

	if _, err := lockPackage(appA); err != nil {
		t.Fatal(err)
	}
	_, err := check(appA)
	if err == nil || !strings.Contains(err.Error(), "is an application and cannot require appb") {
		t.Fatalf("expected same-layer application rejection, got: %v", err)
	}
}

func TestGovernanceExportVisibility(t *testing.T) {
	root := t.TempDir()
	md := filepath.Join(root, "coremd")
	writePkgFile(t, md, "package.yaml", "id: coremd\nversion: 1.0.0\ntitle: Core MD\nnamespace: coremd\nroots:\n  - {app: build, kind: app, name: coremd}\n")
	writePkgFile(t, md, "applications/coremd.yaml", "name: coremd\ntitle: Core MD\nsurface: master-data\n")
	writePkgFile(t, md, "objects/anchor/object.yaml", "namespace: coremd\nname: anchor\ntitle: Anchor\nexport: true\nfields:\n  - {name: title, title: Title, type: text, required: true, sourceType: user-input}\n")
	writePkgFile(t, md, "objects/internalrule/object.yaml", "namespace: coremd\nname: internalrule\ntitle: Internal Rule\nfields:\n  - {name: code, title: Code, type: text, required: true, sourceType: user-input}\n")

	app := filepath.Join(root, "orderapp")
	writePkgFile(t, app, "package.yaml", "id: orderapp\nversion: 1.0.0\ntitle: Order App\nnamespace: orderapp\nrequires:\n  - coremd@^1.0.0\nroots:\n  - {app: build, kind: app, name: orderapp}\n")
	writePkgFile(t, app, "applications/orderapp.yaml", "name: orderapp\ntitle: Order App\n")
	writePkgFile(t, app, "objects/order/object.yaml", "namespace: orderapp\nname: order\ntitle: Order\nfields:\n  - {name: anchor, title: Anchor, type: reference, ref: coremd.anchor}\n  - {name: rule, title: Rule, type: reference, ref: coremd.internalrule}\n")

	if _, err := lockPackage(app); err != nil {
		t.Fatal(err)
	}
	_, err := check(app)
	if err == nil || !strings.Contains(err.Error(), "unexported object coremd.internalrule") {
		t.Fatalf("expected unexported object rejection, got: %v", err)
	}

	writePkgFile(t, app, "objects/order/object.yaml", "namespace: orderapp\nname: order\ntitle: Order\nfields:\n  - {name: anchor, title: Anchor, type: reference, ref: coremd.anchor}\n")
	if _, err := lockPackage(app); err != nil {
		t.Fatal(err)
	}
	if _, err := check(app); err != nil {
		t.Fatalf("expected exported anchor reference to pass, got: %v", err)
	}
}

func TestGovernanceIdentitySovereigntyAndExtends(t *testing.T) {
	root := t.TempDir()
	md := filepath.Join(root, "coremd")
	writePkgFile(t, md, "package.yaml", "id: coremd\nversion: 1.0.0\ntitle: Core MD\nnamespace: coremd\nroots:\n  - {app: build, kind: app, name: coremd}\n")
	writePkgFile(t, md, "applications/coremd.yaml", "name: coremd\ntitle: Core MD\nsurface: master-data\n")
	writePkgFile(t, md, "objects/partner/object.yaml", "namespace: coremd\nname: partner\ntitle: Partner\nexport: true\nfields:\n  - {name: title, title: Title, type: text, required: true, sourceType: user-input}\n")

	app := filepath.Join(root, "myapp")
	writePkgFile(t, app, "package.yaml", "id: myapp\nversion: 1.0.0\ntitle: My App\nnamespace: myapp\nrequires:\n  - coremd@^1.0.0\nroots:\n  - {app: build, kind: app, name: myapp}\n")
	writePkgFile(t, app, "applications/myapp.yaml", "name: myapp\ntitle: My App\n")

	// 1. Shadowing required master-data noun "partner" as a standalone object is rejected.
	writePkgFile(t, app, "objects/partner/object.yaml", "namespace: myapp\nname: partner\ntitle: Partner\nfields:\n  - {name: tier, title: Tier, type: text, sourceType: user-input}\n")
	if _, err := lockPackage(app); err != nil {
		t.Fatal(err)
	}
	if _, err := check(app); err == nil || !strings.Contains(err.Error(), "shadows required master-data object coremd.partner") {
		t.Fatalf("expected master-data noun shadowing rejection, got: %v", err)
	}

	// 2. Building an unmanaged 1:1 unique reference table over coremd.partner without extends is rejected.
	if err := os.RemoveAll(filepath.Join(app, "objects/partner")); err != nil {
		t.Fatal(err)
	}
	writePkgFile(t, app, "objects/partnerprofile/object.yaml", "namespace: myapp\nname: partnerprofile\ntitle: Partner Profile\nfields:\n  - {name: partner, title: Partner, type: reference, ref: coremd.partner, required: true}\nconstraints:\n  - {name: onepartner, kind: unique, fields: [partner], message: One profile per partner.}\n")
	if _, err := lockPackage(app); err != nil {
		t.Fatal(err)
	}
	if _, err := check(app); err == nil || !strings.Contains(err.Error(), "1:1 unique reference") {
		t.Fatalf("expected 1:1 unique shadow profile rejection, got: %v", err)
	}

	// 3. Attaching domain fields via extends: coremd.partner with required base passes cleanly.
	writePkgFile(t, app, "objects/partnerprofile/object.yaml", "namespace: myapp\nname: partnerprofile\ntitle: Partner Profile\nextends: coremd.partner\nfields:\n  - {name: base, title: Base, type: reference, ref: coremd.partner, required: true}\n  - {name: tier, title: Tier, type: text, sourceType: user-input}\n")
	if _, err := lockPackage(app); err != nil {
		t.Fatal(err)
	}
	if _, err := check(app); err != nil {
		t.Fatalf("expected extends side-attachment to pass, got: %v", err)
	}
}
