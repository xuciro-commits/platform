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
	writePkgFile(t, appB, "objects/note/object.yaml", "name: note\ntitle: Note\nexport: true\nfields:\n  - {name: title, title: Title, type: text, required: true, sourceType: user-input}\n")

	appA := filepath.Join(root, "appa")
	writePkgFile(t, appA, "package.yaml", "id: appa\nversion: 1.0.0\ntitle: App A\nnamespace: appa\nrequires:\n  - appb@^1.0.0\nroots:\n  - {app: build, kind: app, name: appa}\n")
	writePkgFile(t, appA, "applications/appa.yaml", "name: appa\ntitle: App A\n")
	writePkgFile(t, appA, "objects/entry/object.yaml", "name: entry\ntitle: Entry\nfields:\n  - {name: note, title: Note, type: reference, ref: appb.note}\n")

	_, err := lockPackage(appA)
	if err != nil {
		t.Fatal(err)
	}
	_, err = check(appA)
	if err == nil || !strings.Contains(err.Error(), "is an application and cannot require appb") {
		t.Fatalf("expected same-layer application rejection, got: %v", err)
	}
}

func TestGovernanceExportVisibility(t *testing.T) {
	root := t.TempDir()
	md := filepath.Join(root, "coremd")
	writePkgFile(t, md, "package.yaml", "id: coremd\nversion: 1.0.0\ntitle: Core MD\nnamespace: coremd\nroots:\n  - {app: build, kind: app, name: coremd}\n")
	writePkgFile(t, md, "applications/coremd.yaml", "name: coremd\ntitle: Core MD\nsurface: master-data\n")
	writePkgFile(t, md, "objects/anchor/object.yaml", "name: anchor\ntitle: Anchor\nexport: true\nfields:\n  - {name: title, title: Title, type: text, required: true, sourceType: user-input}\n")
	writePkgFile(t, md, "objects/internal_rule/object.yaml", "name: internal_rule\ntitle: Internal Rule\nfields:\n  - {name: code, title: Code, type: text, required: true, sourceType: user-input}\n")

	app := filepath.Join(root, "salesapp")
	writePkgFile(t, app, "package.yaml", "id: salesapp\nversion: 1.0.0\ntitle: Sales App\nnamespace: salesapp\nrequires:\n  - coremd@^1.0.0\nroots:\n  - {app: build, kind: app, name: salesapp}\n")
	writePkgFile(t, app, "applications/salesapp.yaml", "name: salesapp\ntitle: Sales App\n")
	writePkgFile(t, app, "objects/order/object.yaml", "name: order\ntitle: Order\nfields:\n  - {name: anchor, title: Anchor, type: reference, ref: coremd.anchor}\n  - {name: rule, title: Rule, type: reference, ref: coremd.internal_rule}\n")

	if _, err := lockPackage(app); err != nil {
		t.Fatal(err)
	}
	_, err := check(app)
	if err == nil || !strings.Contains(err.Error(), "unexported object coremd.internal_rule") {
		t.Fatalf("expected unexported object rejection, got: %v", err)
	}

	// Removing the private reference leaves only the exported anchor, which passes.
	writePkgFile(t, app, "objects/order/object.yaml", "name: order\ntitle: Order\nfields:\n  - {name: anchor, title: Anchor, type: reference, ref: coremd.anchor}\n")
	if _, err := lockPackage(app); err != nil {
		t.Fatal(err)
	}
	if _, err := check(app); err != nil {
		t.Fatalf("expected exported anchor reference to pass, got: %v", err)
	}
}

func TestGovernanceIdentitySovereigntyAndExtends(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "myapp")
	writePkgFile(t, app, "package.yaml", "id: myapp\nversion: 1.0.0\ntitle: My App\nnamespace: myapp\nroots:\n  - {app: build, kind: app, name: myapp}\n")
	writePkgFile(t, app, "applications/myapp.yaml", "name: myapp\ntitle: My App\n")
	writePkgFile(t, app, "objects/customer/object.yaml", "name: customer\ntitle: Customer\nfields:\n  - {name: title, title: Title, type: text, required: true, sourceType: user-input}\n")

	if _, err := lockPackage(app); err != nil {
		t.Fatal(err)
	}
	_, err := check(app)
	if err == nil || !strings.Contains(err.Error(), "duplicates canonical identity") {
		t.Fatalf("expected duplicate canonical identity rejection, got: %v", err)
	}

	// Side-attaching via extends on enterprise.element passes.
	writePkgFile(t, app, "objects/customer/object.yaml", "name: customer\ntitle: Customer\nextends: enterprise.element\nfields:\n  - {name: base, title: Base, type: reference, ref: enterprise.element, required: true}\n  - {name: tier, title: Tier, type: text, sourceType: user-input}\n")
	if _, err := lockPackage(app); err != nil {
		t.Fatal(err)
	}
	if _, err := check(app); err != nil {
		t.Fatalf("expected extends side-attachment to pass, got: %v", err)
	}
}
