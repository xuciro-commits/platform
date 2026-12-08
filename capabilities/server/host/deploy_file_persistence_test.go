package host

import (
	"os"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	fileowner "platformserver/services/data/blobs"
	"platformserver/services/devops/packages"
	"platformserver/services/security/idp"
	"strings"
	"testing"
)

func TestInvariantK9DurableJournalRequiresFilePersistence(t *testing.T) {
	for _, tt := range []struct {
		name      string
		flags     idp.Flags
		custom    bool
		wantError bool
	}{
		{name: "memory"},
		{name: "lightweight", flags: idp.Flags{Profile: "lightweight", Data: "data"}},
		{name: "postgres without files", flags: idp.Flags{Database: "configured"}, wantError: true},
		{name: "postgres with files", flags: idp.Flags{Database: "configured", Files: "http://files/bucket"}},
		{name: "custom without files", custom: true, wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := Deployment{Flags: tt.flags}
			if tt.custom {
				p := FileProvider(t.TempDir())
				d.Storage = &p
			}
			if err := d.checkFilePersistence(); (err != nil) != tt.wantError {
				t.Fatalf("unexpected persistence decision: %v", err)
			}
		})
	}
}

func TestInvariantK9PackageArtifactsSurviveRestart(t *testing.T) {
	seat := protocol.Seat{Subjects: []string{"admin"}, Member: platform.Member{ID: "admin", Roles: map[string]string{"platform": "admin"}}}
	raw, err := os.ReadFile(fixturePath(t, "party-next"))
	if err != nil {
		t.Fatal(err)
	}
	live := newInvariantTenant(t, "package-restart", seat)
	dir := t.TempDir()
	live.Files, err = fileowner.NewLocalFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := live.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: raw})
	if err != nil {
		t.Fatal(err)
	}
	admin, _ := live.Member("admin")
	id := preview.Descriptor.ID
	s := live.submission(packages.SchemaPackageImport, protocol.PackageType, id, map[string]any{"id": id, "digest": preview.Digest})
	s.Authority, s.PrincipalId = "platform", admin.ID
	if _, r := live.Submit(admin, s, invariantClock); r != nil {
		t.Fatal(r.Message)
	}
	for _, durable := range []bool{true, false} {
		fresh := newInvariantTenantSetup(t, live.ID, nil, seat)
		if durable {
			fresh.Files, err = fileowner.NewLocalFiles(dir)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := fresh.recoverEntries(live.entries); err != nil {
			t.Fatal(err)
		}
		err := packages.CheckPackageArtifacts(t.Context(), fresh.ID, fresh.IdentityOwner.PackageState(), fresh.files())
		if durable && err != nil || !durable && err == nil {
			t.Fatalf("durable=%t audit=%v", durable, err)
		}
		_, err = fresh.PackageOwner.Precheck(preview.Descriptor)
		if durable && err != nil || !durable && (err == nil || !strings.Contains(err.Error(), "party@0.2.2")) {
			t.Fatalf("durable=%t check=%v", durable, err)
		}
		repaired, err := fresh.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: raw})
		if err != nil || repaired.Digest != preview.Digest {
			t.Fatalf("reinspect: %v", err)
		}
	}
}
