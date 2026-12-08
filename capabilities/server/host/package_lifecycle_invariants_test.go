package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"platformserver/kernel/protocol"

	"slices"
	"strings"
	"testing"
	"time"

	"platformserver/kernel/transport"
	"platformserver/platform"
	fileowner "platformserver/services/data/blobs"
	"platformserver/services/devops/packages"
	build "platformserver/services/resources/authoring"
)

func TestInvariantK9PackageRetireAndReinstallPreserveData(t *testing.T) {
	source := newInvariantTenant(t, "package-lifecycle-source")
	defaultView := json.RawMessage(`{"columns":["note"],"layout":"table","version":1}`)
	object := invariantObject("alpha", "Alpha")
	object["view"] = defaultView
	source.accept(t, "build.object.create", build.ObjectType, "OBJ1", object)
	source.accept(t, "build.app.create", protocol.AppType, "APP1", map[string]any{
		"name": "alphaapp", "title": "Alpha application",
		"resources": []platform.AssetRef{{App: build.ID, Kind: platform.AssetObject, Name: "invariantproject.alpha"}},
	})
	candidateID := invariantPublishData(t, source, source.member(t), []build.JointDraftRef{
		{Kind: platform.AssetObject, ID: "OBJ1"},
		{Kind: platform.AssetApp, ID: "APP1"},
	}, "package-lifecycle")
	candidate, err := PublicationResolver().ReadCandidate(candidateID, source.releases.Raw(candidateID))
	if err != nil {
		t.Fatal(err)
	}
	descriptor := platform.PackageDescriptor{
		ID: "lifecycle", Version: "1.0.0", Namespace: "lifecycle", Title: "Lifecycle",
		Blueprint: &platform.PackageBlueprint{
			Roots:  []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: "alphaapp"}},
			Assets: candidate.Assets,
		},
	}

	seat := protocol.Seat{Subjects: []string{"package-admin"}, Member: platform.Member{
		ID: "package-admin", Roles: map[string]string{"platform": "admin"},
	}}
	target := newInvariantTenant(t, "package-lifecycle-target", seat)
	target.Files, err = fileowner.NewLocalFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	admin, _ := target.Member("package-admin")
	if admin.Holds(build.ID, build.Builder) {
		t.Fatal("the installation administrator must not need a builder role")
	}
	inspected, err := target.InspectPackage(context.Background(), protocol.PackageInspectRequest{Content: platform.Raw(descriptor)})
	if err != nil {
		t.Fatal(err)
	}
	submit := func(schema string, payload any) {
		t.Helper()
		submission := target.submission(schema, protocol.PackageType, descriptor.ID, payload)
		submission.Authority, submission.PrincipalId = "platform", admin.ID
		if _, refusal := target.Submit(admin, submission, invariantClock); refusal != nil {
			t.Fatalf("%s: %#v", schema, refusal)
		}
	}
	submit(packages.SchemaPackageImport, map[string]any{"id": descriptor.ID, "digest": inspected.Digest})
	// A recorded offer can be lost or damaged independently of the accepted directory.
	// Unrelated offers remain inspectable; the damaged identity cannot be replaced until its exact bytes are restored.
	other := descriptor
	other.ID, other.Namespace = "another-package", "anotherpackage"
	otherOffer, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(other)})
	if err != nil {
		t.Fatal(err)
	}
	key := packages.OfferKey(target.ID, inspected.Digest)
	for _, damage := range []string{"missing", "changed"} {
		if damage == "missing" {
			err = target.files().Delete(t.Context(), key)
		} else {
			err = target.files().Put(t.Context(), key, []byte(`{}`), "application/json")
		}
		if err != nil {
			t.Fatal(err)
		}
		want := "imported package lifecycle@1.0.0"
		if _, err = target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(other)}); err != nil {
			t.Fatalf("%s offer: unrelated inspection blocked: %v", damage, err)
		}
		next := descriptor
		next.Version = "2.0.0"
		if _, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(next)}); err != nil {
			t.Fatalf("healthy new version blocked: %v", err)
		}
		dependent := other
		dependent.Requires = []string{descriptor.ID + "@" + descriptor.Version}
		if _, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(dependent)}); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s offer: dependent package must be blocked: %v", damage, err)
		}
		if err := packages.CheckPackageArtifacts(t.Context(), target.ID, target.IdentityOwner.PackageState(), target.files()); err == nil {
			t.Fatalf("%s offer: recovery audit did not detect damage", damage)
		}
		changed := descriptor
		changed.Title = "different content"
		if _, err = target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(changed)}); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s offer: changed content must not replace unavailable historical version: %v", damage, err)
		}
		s := target.submission(packages.SchemaPackageImport, protocol.PackageType, other.ID, map[string]any{"id": other.ID, "digest": otherOffer.Digest})
		s.Authority, s.PrincipalId = "platform", admin.ID
		if _, refusal := target.Submit(admin, s, invariantClock); refusal != nil {
			t.Fatalf("%s offer: unrelated import blocked: %v", damage, refusal)
		}
		repaired, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(descriptor)})
		if err != nil || repaired.Digest != inspected.Digest {
			t.Fatalf("%s offer: exact reinspection must restore the recorded bytes: %v", damage, err)
		}
		if _, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(other)}); err != nil {
			t.Fatalf("%s offer: unrelated inspection still blocked after recovery: %v", damage, err)
		}
	}
	otherRemove := target.submission(packages.SchemaPackageRemoveSource, protocol.PackageType, other.ID, map[string]any{"id": other.ID, "digest": otherOffer.Digest})
	otherRemove.Authority, otherRemove.PrincipalId = "platform", admin.ID
	if _, refusal := target.Submit(admin, otherRemove, invariantClock); refusal != nil {
		t.Fatal(refusal.Message)
	}
	prep, prepErr := target.PackagePreparation(t.Context(), admin, descriptor.ID, descriptor.Version, invariantClock)
	if prepErr != nil || len(prep.Applications) != 1 {
		t.Fatalf("admin without builder role must read package preparation: %+v err=%#v", prep, prepErr)
	}
	taken := target.submission(packages.SchemaPackageInstall, protocol.PackageType, descriptor.ID, map[string]any{"id": descriptor.ID, "version": descriptor.Version})
	taken.Authority, taken.PrincipalId = "platform", admin.ID
	if _, refusal := target.Submit(admin, taken, invariantClock); refusal == nil || !strings.Contains(refusal.Message, "already exists") {
		t.Fatalf("installing over the tenant's own invariantproject must be refused, got %#v", refusal)
	}
	submit(packages.SchemaPackageInstall, map[string]any{"id": descriptor.ID, "version": descriptor.Version, "namespace": "lifecycle"})
	// A warmed descriptor/view cache cannot make a missing retained artifact look valid.
	if _, _, err := target.PackageOwner.PreparationBlueprint(descriptor.ID, descriptor.Version); err != nil {
		t.Fatal(err)
	}
	_ = target.App("platform").(interface{ PackageViews() []protocol.PackageView }).PackageViews()
	sealedKey := packages.ArtifactKey(target.ID, descriptor.ID, descriptor.Version)
	rc, _, err := target.files().Get(t.Context(), sealedKey)
	if err != nil {
		t.Fatal(err)
	}
	sealedRaw, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := target.files().Delete(t.Context(), sealedKey); err != nil {
		t.Fatal(err)
	}
	if _, _, err := target.PackageOwner.PreparationBlueprint(descriptor.ID, descriptor.Version); err == nil {
		t.Fatal("cached descriptor concealed missing artifact")
	}
	brokenViews := target.App("platform").(interface{ PackageViews() []protocol.PackageView }).PackageViews()
	broken := packages.FindView(brokenViews, descriptor.ID, descriptor.Version)
	if broken == nil || broken.Precheck.OK || len(broken.Plan.Problems) == 0 {
		t.Fatalf("list concealed missing artifact: %+v", broken)
	}
	if err := target.files().Put(t.Context(), sealedKey, sealedRaw, "application/json"); err != nil {
		t.Fatal(err)
	}
	state := target.IdentityOwner.PackageState()
	heldCopy := *state.Packages[descriptor.ID]
	heldCopy.Retained = append(slices.Clone(heldCopy.Retained), protocol.RetainedArtifact{Version: descriptor.Version, Digest: "sha256:" + strings.Repeat("0", 64)})
	state.Packages[descriptor.ID] = &heldCopy
	if _, _, err := packages.CollectWorkspaceArtifacts(t.Context(), target.ID, state, nil, target.files()); err == nil {
		t.Fatal("export accepted conflicting artifact digests")
	}
	if info, ok := target.Entity("lifecycle.alpha"); !ok || !slices.Equal(info.View, defaultView) {
		t.Fatalf("package installation lost the default view: %s", info.View)
	}
	views := target.App("platform").(interface{ PackageViews() []protocol.PackageView }).PackageViews()
	var receipt *protocol.PackageView
	for i := range views {
		if views[i].Descriptor.ID == descriptor.ID && views[i].Installed != nil && views[i].Installed.Version == descriptor.Version {
			receipt = &views[i]
		}
	}
	if receipt == nil || len(receipt.Plan.Steps) == 0 || receipt.Plan.Steps[0].Status != "installed" {
		t.Fatalf("install closure receipt: %+v", receipt)
	}
	words := target.Words("")
	if !slices.ContainsFunc(words.Words, func(word transport.Word) bool { return word.Text == "Alpha application" && word.App == build.ID }) {
		t.Fatalf("installed application texts are not available for translation: %+v", words)
	}

	target.accept(t, "lifecycle.alpha.create", "lifecycle.alpha", "A1", map[string]any{"note": "Keep my data"})
	impact, err := target.packageLifecycleImpact(admin, descriptor.ID, nil)
	if err != nil || len(impact.Outputs) != 1 || impact.Outputs[0].Records != 1 || !impact.Outputs[0].Retained {
		t.Fatalf("lifecycle impact must retain customer output: %+v: %v", impact, err)
	}
	objectRef := platform.AssetRef{App: build.ID, Kind: platform.AssetObject, Name: "lifecycle.alpha"}
	if resource := resourceRecord(t, target, objectRef); resource.Archived || resource.ManagedBy != descriptor.ID || resource.Project != "lifecycle" {
		t.Fatalf("installed resource is not managed: %+v", resource)
	}

	earlyRetire := target.submission(packages.SchemaPackageRetire, protocol.PackageType, descriptor.ID, map[string]any{"id": descriptor.ID})
	earlyRetire.Authority, earlyRetire.PrincipalId = "platform", admin.ID
	if _, refusal := target.Submit(admin, earlyRetire, invariantClock); refusal == nil {
		t.Fatal("retiring an active package without draining first must be refused")
	}
	submit(packages.SchemaPackageDrain, map[string]any{"id": descriptor.ID})
	submit(packages.SchemaPackageRetire, map[string]any{"id": descriptor.ID})
	if resource := resourceRecord(t, target, objectRef); !resource.Archived {
		t.Fatalf("retirement did not archive the package resource: %+v", resource)
	}
	view, refusal := target.RecordOf(t.Context(), target.member(t), "lifecycle.alpha", "A1", invariantClock)
	if refusal != nil {
		t.Fatalf("read customer record after retirement: %v", refusal)
	}
	var record map[string]any
	if json.Unmarshal(platform.Raw(view.Record), &record) != nil || record["note"] != "Keep my data" {
		t.Fatalf("retirement changed customer data: %#v", record)
	}

	submit(packages.SchemaPackageRemoveSource, map[string]any{"id": descriptor.ID, "digest": inspected.Digest})
	submit(packages.SchemaPackageInstall, map[string]any{"id": descriptor.ID, "version": descriptor.Version})
	if resource := resourceRecord(t, target, objectRef); resource.Archived || resource.ManagedBy != descriptor.ID {
		t.Fatalf("reinstall did not restore the package resource: %+v", resource)
	}
	view, refusal = target.RecordOf(t.Context(), target.member(t), "lifecycle.alpha", "A1", invariantClock)
	if refusal != nil {
		t.Fatalf("read customer record after reinstall: %v", refusal)
	}
	record = nil
	if json.Unmarshal(platform.Raw(view.Record), &record) != nil || record["note"] != "Keep my data" {
		t.Fatalf("reinstall changed customer data: %#v", record)
	}
	appRef := platform.AssetRef{App: build.ID, Kind: platform.AssetApp, Name: "alphaapp"}
	if resource := resourceRecord(t, target, appRef); resource.Archived || resource.ManagedBy != descriptor.ID {
		t.Fatalf("reinstall did not restore the application resource: %+v", resource)
	}
	replayed := target.restore(t, target.entries, seat)
	if resource := resourceRecord(t, replayed, objectRef); resource.Archived || resource.ManagedBy != descriptor.ID {
		t.Fatalf("replay did not preserve the restored package resource: %+v", resource)
	}
	view, refusal = replayed.RecordOf(t.Context(), replayed.member(t), "lifecycle.alpha", "A1", invariantClock)
	if refusal != nil {
		t.Fatalf("read customer record after replay: %v", refusal)
	}
	record = nil
	if json.Unmarshal(platform.Raw(view.Record), &record) != nil || record["note"] != "Keep my data" {
		t.Fatalf("replay changed customer data: %#v", record)
	}

	next := descriptor
	next.Version = "1.1.0"
	nextOffer, err := target.InspectPackage(context.Background(), protocol.PackageInspectRequest{Content: platform.Raw(next)})
	if err != nil {
		t.Fatal(err)
	}
	submit(packages.SchemaPackageImport, map[string]any{"id": next.ID, "digest": nextOffer.Digest})
	submit(packages.SchemaPackageUpgrade, map[string]any{"id": next.ID, "version": next.Version})
	submit(packages.SchemaPackageDowngrade, map[string]any{"id": next.ID, "version": descriptor.Version})
	installedVersion := func() string {
		for _, view := range target.App("platform").(interface{ PackageViews() []protocol.PackageView }).PackageViews() {
			if view.Descriptor.ID == descriptor.ID && view.Installed != nil {
				return view.Installed.Version
			}
		}
		return ""
	}
	if version := installedVersion(); version != descriptor.Version {
		t.Fatalf("downgrade installed %s, want %s", version, descriptor.Version)
	}
	submit(packages.SchemaPackageRollback, map[string]any{"id": next.ID, "version": next.Version})
	if version := installedVersion(); version != next.Version {
		t.Fatalf("rollback installed %s, want %s", version, next.Version)
	}
}

func TestInvariantK9PackageUpgradeFieldReviewAndIncompatibleGate(t *testing.T) {
	publishVersion := func(tag string, fields []map[string]any) platform.PackageDescriptor {
		t.Helper()
		source := newInvariantTenant(t, "pkg-upg-src-"+tag)
		object := invariantObject("lead", "Lead")
		object["fields"] = fields
		source.accept(t, "build.object.create", build.ObjectType, "OBJ1", object)
		source.accept(t, "build.app.create", protocol.AppType, "APP1", map[string]any{
			"name": "leadapp", "title": "Lead application",
			"resources": []platform.AssetRef{{App: build.ID, Kind: platform.AssetObject, Name: "invariantproject.lead"}},
		})
		candidateID := invariantPublishData(t, source, source.member(t), []build.JointDraftRef{
			{Kind: platform.AssetObject, ID: "OBJ1"},
			{Kind: platform.AssetApp, ID: "APP1"},
		}, "pkg-upg-"+tag)
		candidate, err := PublicationResolver().ReadCandidate(candidateID, source.releases.Raw(candidateID))
		if err != nil {
			t.Fatal(err)
		}
		return platform.PackageDescriptor{
			ID: "leadpkg", Version: tag, Namespace: "leadpkg", Title: "Lead package",
			Blueprint: &platform.PackageBlueprint{
				Roots:  []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: "leadapp"}},
				Assets: candidate.Assets,
			},
		}
	}

	size := map[string]any{"name": "size", "title": "Size", "type": "choice", "choices": "small,large"}
	v1 := publishVersion("1.0.0", []map[string]any{
		{"name": "note", "title": "Note", "type": "text"}, size,
	})
	v2 := publishVersion("1.1.0", []map[string]any{
		{"name": "note", "title": "Note", "type": "text"}, size,
		{"name": "channel", "title": "Channel", "type": "text"},
		{"name": "score", "title": "Score", "type": "integer"},
		{"name": "related", "title": "Related lead", "type": "reference", "ref": "invariantproject.lead"},
	})
	vRequired := publishVersion("1.1.1", []map[string]any{
		{"name": "note", "title": "Note", "type": "text"}, size,
		{"name": "channel", "title": "Channel", "type": "text"},
		{"name": "score", "title": "Score", "type": "integer"},
		{"name": "related", "title": "Related lead", "type": "reference", "ref": "invariantproject.lead"},
		{"name": "requiredref", "title": "Required lead", "type": "reference", "ref": "invariantproject.lead", "required": true},
	})
	v3BadType := publishVersion("1.2.0", []map[string]any{
		{"name": "note", "title": "Note", "type": "integer"}, size,
		{"name": "channel", "title": "Channel", "type": "text"},
		{"name": "score", "title": "Score", "type": "integer"},
	})
	v4BadRemove := publishVersion("1.3.0", []map[string]any{
		{"name": "note", "title": "Note", "type": "text"}, size,
	})

	seat := protocol.Seat{Subjects: []string{"package-admin"}, Member: platform.Member{
		ID: "package-admin", Roles: map[string]string{"platform": "admin"},
	}}
	target := newInvariantTenant(t, "pkg-upg-target", seat)
	admin, _ := target.Member("package-admin")
	submit := func(schema string, payload any) *platform.Error {
		submission := target.submission(schema, protocol.PackageType, v1.ID, payload)
		submission.Authority, submission.PrincipalId = "platform", admin.ID
		_, refusal := target.Submit(admin, submission, invariantClock)
		return refusal
	}
	importDesc := func(desc platform.PackageDescriptor) {
		t.Helper()
		preview, err := target.InspectPackage(context.Background(), protocol.PackageInspectRequest{Content: platform.Raw(desc)})
		if err != nil {
			t.Fatal(err)
		}
		if refusal := submit(packages.SchemaPackageImport, map[string]any{"id": desc.ID, "digest": preview.Digest}); refusal != nil {
			t.Fatalf("import %s: %#v", desc.Version, refusal)
		}
	}
	reviewVersion := func(version string) packages.PackageReview {
		t.Helper()
		catalog := target.App("platform").(interface {
			PackageViews() []protocol.PackageView
			LifecycleImpact(platform.Caller, string, []platform.ReleaseAsset) (platform.PackageLifecycleImpact, error)
		})
		views := catalog.PackageViews()
		chosen := packages.FindView(views, v1.ID, version)
		if chosen == nil {
			t.Fatalf("version %s not found", version)
		}
		c := target.caller(admin, target.App("platform"), false)
		answer, err := packages.Review{
			Resolver:  PublicationResolver(),
			Blueprint: target.builders[build.ID].CompleteBlueprintAssets,
			Impact: func(id string, after []platform.ReleaseAsset) (platform.PackageLifecycleImpact, error) {
				return catalog.LifecycleImpact(c, id, after)
			},
		}.Of(views, chosen, false)
		if err != nil {
			t.Fatal(err)
		}
		return answer
	}

	importDesc(v1)
	if refusal := submit(packages.SchemaPackageInstall, map[string]any{"id": v1.ID, "version": v1.Version, "namespace": "leadpkg"}); refusal != nil {
		t.Fatalf("install v1: %#v", refusal)
	}
	target.accept(t, "leadpkg.lead.create", "leadpkg.lead", "L1", map[string]any{"note": "Keep lead"})

	importDesc(v2)
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("PLATFORM_BENCH_DATABASE")
		if url == "" {
			t.Skip("requires isolated PostgreSQL")
		}
		ctx := t.Context()
		journal, err := OpenJournal(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		defer journal.Close()
		if _, err := journal.Entries(ctx, target.ID, 0); err != nil {
			t.Fatal(err)
		}
		for _, entry := range target.entries {
			id, err := acceptedIdentity(entry.Body)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := journal.AppendAccepted(ctx, target.ID, entry, id.Key, id.Hash); err != nil {
				t.Fatal(err)
			}
		}
		sql := target.restore(t, target.entries, seat)
		sql.Files = target.files()
		if err := sql.MigrateRuntimeState(ctx, journal.Journals, nil, sql.runtimeOwners()); err != nil {
			t.Fatal(err)
		}
		sql.AttachJournal(ctx, journal.Journals)
		// Package artifact bytes are cached outside the journal. Restore the exact inspected artifacts.
		for _, descriptor := range []platform.PackageDescriptor{v1, v2} {
			if _, err := sql.InspectPackage(ctx, protocol.PackageInspectRequest{Content: platform.Raw(descriptor)}); err != nil {
				t.Fatal(err)
			}
		}
		admin, _ := sql.Member("package-admin")
		apply := func(schema string, payload any) *platform.Error {
			req := sql.submission(schema, protocol.PackageType, v1.ID, payload)
			req.Authority, req.PrincipalId = "platform", admin.ID
			_, refusal := sql.Submit(admin, req, invariantClock)
			return refusal
		}
		if refusal := apply(packages.SchemaPackageUpgrade, map[string]any{"id": v2.ID, "version": v2.Version}); refusal != nil {
			t.Fatalf("SQL optional reference upgrade: %#v", refusal)
		}
		view, refusal := sql.RecordOf(ctx, sql.member(t), "leadpkg.lead", "L1", invariantClock)
		if refusal != nil {
			t.Fatalf("SQL read old record: %#v", refusal)
		}
		var rec map[string]any
		if err := json.Unmarshal(platform.Raw(view.Record), &rec); err != nil || rec["note"] != "Keep lead" || rec["related"] != nil && rec["related"] != "" {
			t.Fatalf("SQL old record: %#v, %v", rec, err)
		}
		sql.accept(t, "leadpkg.lead.create", "leadpkg.lead", "L2", map[string]any{"note": "Related lead", "related": "L1"})
		// Inspect and import the required-reference candidate after the SQL upgrade.
		offer, err := sql.InspectPackage(ctx, protocol.PackageInspectRequest{Content: platform.Raw(vRequired)})
		if err != nil {
			t.Fatal(err)
		}
		if refusal := apply(packages.SchemaPackageImport, map[string]any{"id": vRequired.ID, "digest": offer.Digest}); refusal != nil {
			t.Fatalf("SQL import required ref candidate: %#v", refusal)
		}
		if refusal := apply(packages.SchemaPackageUpgrade, map[string]any{"id": vRequired.ID, "version": vRequired.Version}); refusal == nil {
			t.Fatal("SQL required reference upgrade must be refused")
		}
		if sql.quarantined() {
			t.Fatal("SQL tenant quarantined")
		}
	})

	rev2 := reviewVersion("1.1.0")
	if len(rev2.Problems) != 0 {
		t.Fatalf("compatible upgrade review had problems: %+v", rev2.Problems)
	}
	var addedFields []string
	for _, change := range rev2.Changes {
		for _, field := range change.Fields {
			if field.Change == "added" {
				addedFields = append(addedFields, field.Name)
			}
		}
	}
	if !slices.Contains(addedFields, "channel") || !slices.Contains(addedFields, "score") || !slices.Contains(addedFields, "related") {
		t.Fatalf("upgrade review missing added fields: %+v", rev2.Changes)
	}
	if refusal := submit(packages.SchemaPackageUpgrade, map[string]any{"id": v2.ID, "version": v2.Version}); refusal != nil {
		t.Fatalf("upgrade to v2 with two optional fields failed: %#v", refusal)
	}
	view, refusal := target.RecordOf(t.Context(), target.member(t), "leadpkg.lead", "L1", invariantClock)
	if refusal != nil {
		t.Fatalf("read record after v2 upgrade: %v", refusal)
	}
	var rec map[string]any
	if json.Unmarshal(platform.Raw(view.Record), &rec) != nil || rec["note"] != "Keep lead" {
		t.Fatalf("upgrade lost existing record value: %#v", rec)
	}

	if rec["related"] != nil && rec["related"] != "" {
		t.Fatalf("optional reference was populated: %#v", rec)
	}
	target.accept(t, "leadpkg.lead.create", "leadpkg.lead", "L2", map[string]any{"note": "Related lead", "related": "L1"})
	importDesc(vRequired)
	if refusal := submit(packages.SchemaPackageUpgrade, map[string]any{"id": vRequired.ID, "version": vRequired.Version}); refusal == nil {
		t.Fatal("required reference upgrade must be refused")
	}

	importDesc(v3BadType)
	rev3 := reviewVersion("1.2.0")
	if len(rev3.Problems) == 0 || !strings.Contains(strings.Join(rev3.Problems, ";"), "Changing field") {
		t.Fatalf("type-change upgrade must be refused in review: %+v", rev3.Problems)
	}
	if refusal := submit(packages.SchemaPackageUpgrade, map[string]any{"id": v3BadType.ID, "version": v3BadType.Version}); refusal == nil {
		t.Fatal("type-change upgrade must be refused on submit")
	}

	importDesc(v4BadRemove)
	rev4 := reviewVersion("1.3.0")
	if len(rev4.Problems) == 0 || !strings.Contains(strings.Join(rev4.Problems, ";"), "Removing field") {
		t.Fatalf("field-removal upgrade must be refused in review: %+v", rev4.Problems)
	}
	if refusal := submit(packages.SchemaPackageUpgrade, map[string]any{"id": v4BadRemove.ID, "version": v4BadRemove.Version}); refusal == nil {
		t.Fatal("field-removal upgrade must be refused on submit")
	}

	rawV1 := platform.Raw(v1)
	if _, err := target.InspectPackage(context.Background(), protocol.PackageInspectRequest{Content: rawV1, ExpectedSha256: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}); err == nil {
		t.Fatal("mismatched expectedSha256 must be refused")
	}
	checked, err := target.InspectPackage(context.Background(), protocol.PackageInspectRequest{Content: rawV1})
	if err != nil || !strings.HasPrefix(checked.ArtifactSha256, "sha256:") {
		t.Fatalf("inspect must return artifactSha256: %+v err=%v", checked, err)
	}
	if _, err := target.InspectPackage(context.Background(), protocol.PackageInspectRequest{Content: rawV1, ExpectedSha256: checked.ArtifactSha256}); err != nil {
		t.Fatalf("matching expectedSha256 must succeed: %v", err)
	}
	file := append(append([]byte{}, rawV1...), '\n')
	fileSum := sha256.Sum256(file)
	fileDigest := "sha256:" + hex.EncodeToString(fileSum[:])
	exact, err := target.InspectPackage(context.Background(), protocol.PackageInspectRequest{ContentBase64: file, ExpectedSha256: fileDigest})
	if err != nil || exact.ArtifactSha256 != fileDigest || exact.Origin != "local-file" {
		t.Fatalf("a local file is checked by the SHA-256 of its exact bytes: %+v err=%v", exact, err)
	}
	if _, err := target.InspectPackage(context.Background(), protocol.PackageInspectRequest{Content: rawV1, ContentBase64: file}); err == nil {
		t.Fatal("content and contentBase64 together must be refused")
	}
}

func TestInvariantK9PackageMarketLibrary(t *testing.T) {
	packages.SetAllowLoopback(true)
	t.Cleanup(func() { packages.SetAllowLoopback(false) })
	source := newInvariantTenant(t, "pkg-lib-src")
	source.accept(t, "build.object.create", build.ObjectType, "OBJ1", invariantObject("item", "Item"))
	source.accept(t, "build.app.create", protocol.AppType, "APP1", map[string]any{
		"name": "itemapp", "title": "Item app",
		"resources": []platform.AssetRef{{App: build.ID, Kind: platform.AssetObject, Name: "invariantproject.item"}},
	})
	candidateID := invariantPublishData(t, source, source.member(t), []build.JointDraftRef{
		{Kind: platform.AssetObject, ID: "OBJ1"},
		{Kind: platform.AssetApp, ID: "APP1"},
	}, "pkg-lib")
	candidate, err := PublicationResolver().ReadCandidate(candidateID, source.releases.Raw(candidateID))
	if err != nil {
		t.Fatal(err)
	}
	desc := platform.PackageDescriptor{
		ID: "itempkg", Version: "1.0.0", Namespace: "itempkg", Title: "Item package",
		Blueprint: &platform.PackageBlueprint{
			Roots:  []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: "itemapp"}},
			Assets: candidate.Assets,
		},
	}
	pkgBytes := platform.Raw(desc)
	sum := sha256.Sum256(pkgBytes)
	pkgSha := "sha256:" + hex.EncodeToString(sum[:])
	catalogBytes := platform.Raw(map[string]any{
		"version": 1,
		"title":   "Acme Library",
		"packages": []map[string]any{{
			"id":          desc.ID,
			"version":     desc.Version,
			"title":       desc.Title,
			"description": "Remote catalog item package",
			"url":         "./packages/itempkg-1.0.0.json",
			"sha256":      pkgSha,
			"listing": map[string]any{
				"industries": []string{"general"}, "capabilities": []string{"sales"}, "keywords": []string{"item"}, "stage": "preview", "icon": "cube", "cover": "./cover.avif",
				"source": map[string]any{"ecosystem": "frappe", "app": "crm", "license": "AGPL-3.0", "relation": "redesign"},
			},
		}},
	})

	seat := protocol.Seat{Subjects: []string{"package-admin"}, Member: platform.Member{
		ID: "package-admin", Roles: map[string]string{"platform": "admin"},
	}}
	target := newInvariantTenant(t, "pkg-lib-target", seat)
	admin, _ := target.Member("package-admin")
	online := true
	target.Outbound = func(req *http.Request, _ bool) (*http.Response, error) {
		if !online {
			return nil, io.ErrUnexpectedEOF
		}
		switch req.URL.Path {
		case "/repo/catalog.json":
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(catalogBytes))}, nil
		case "/repo/packages/itempkg-1.0.0.json":
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"/assets/itempkg?signed=1"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		case "/assets/itempkg":
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(pkgBytes))}, nil
		case "/repo/packages/plain.json":
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"http://packages.example.com/itempkg"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("not found"))}, nil
		}
	}
	submit := func(schema, id string, payload any) *platform.Error {
		submission := target.submission(schema, protocol.PackageType, id, payload)
		submission.Authority, submission.PrincipalId = "platform", admin.ID
		_, refusal := target.Submit(admin, submission, invariantClock)
		return refusal
	}
	libURL := (&url.URL{Scheme: "http", Host: "127.0.0.1:18999", Path: "/repo"}).String()
	libID := packages.LibraryID(libURL)
	if refusal := submit(packages.SchemaPackageLibraryAdd, libID, map[string]any{"url": libURL}); refusal != nil {
		t.Fatalf("add library: %#v", refusal)
	}
	views, err := packages.RefreshLibraries(t.Context(), target.ID, target.PackageOwner.PackageLibraries(), libID, target.sender(), target.files())
	if err != nil || len(views) != 1 || views[0].Status != "ready" || len(views[0].Entries) != 1 {
		t.Fatalf("refresh library: %+v err=%v", views, err)
	}
	entry := views[0].Entries[0]
	expectedPkgURL := (&url.URL{Scheme: "http", Host: "127.0.0.1:18999", Path: "/repo/packages/itempkg-1.0.0.json"}).String()
	if entry.URL != expectedPkgURL || entry.Sha256 != pkgSha {
		t.Fatalf("resolved catalog entry mismatch: %+v", entry)
	}
	if entry.Listing == nil || entry.Listing.Stage != "preview" || entry.Listing.Source == nil || entry.Listing.Source.Relation != "redesign" || entry.Listing.Icon != "cube" || entry.Listing.Cover != "http://127.0.0.1:18999/repo/cover.avif" {
		t.Fatalf("a catalog entry keeps its listing: %+v", entry.Listing)
	}
	for _, bad := range []map[string]any{{"icon": "not-an-icon"}, {"cover": "javascript:alert(1)"}, {"cover": "https://user:pass@example.com/cover.png"}, {"industries": []string{"space"}}, {"stage": "beta"}, {"keywords": []string{"Two Words"}}, {"source": map[string]any{"ecosystem": "frappe", "app": "crm", "relation": "copied"}}} {
		raw := platform.Raw(map[string]any{"version": 1, "packages": []map[string]any{{"id": "x", "version": "1.0.0", "title": "X", "url": "./x.json", "sha256": pkgSha, "listing": bad}}})
		if _, _, err := packages.DecodeCatalog(raw, libURL+"/catalog.json"); err == nil {
			t.Fatalf("a listing outside the taxonomy must be refused: %v", bad)
		}
	}
	preview, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{URL: entry.URL, ExpectedSha256: entry.Sha256})
	if err != nil || preview.Descriptor.ID != desc.ID {
		t.Fatalf("inspect from catalog entry: %+v err=%v", preview, err)
	}
	if preview.Origin != entry.URL {
		t.Fatalf("a followed redirect keeps the catalog address as the origin: %q", preview.Origin)
	}
	plain := (&url.URL{Scheme: "http", Host: "127.0.0.1:18999", Path: "/repo/packages/plain.json"}).String()
	if _, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{URL: plain}); err == nil || !strings.Contains(err.Error(), "not HTTPS") {
		t.Fatalf("a redirect to a plain HTTP address must be refused: %v", err)
	}
	online = false
	stale, err := packages.RefreshLibraries(t.Context(), target.ID, target.PackageOwner.PackageLibraries(), libID, target.sender(), target.files())
	if err != nil || len(stale) != 1 || stale[0].Status != "stale" || len(stale[0].Entries) != 1 {
		t.Fatalf("offline refresh must preserve last-good cached entries: %+v err=%v", stale, err)
	}
	replayed := target.restore(t, target.entries, seat)
	if got := replayed.PackageOwner.PackageLibraries(); len(got) != 1 || got[0].ID != libID {
		t.Fatalf("replay lost configured package library: %+v", got)
	}
	if refusal := submit(packages.SchemaPackageLibraryRemove, libID, map[string]any{"id": libID}); refusal != nil {
		t.Fatalf("remove library: %#v", refusal)
	}
	if got := target.PackageOwner.PackageLibraries(); len(got) != 0 {
		t.Fatalf("library not removed: %+v", got)
	}
}

func TestInvariantK9PackageDirectoryReviewsFrozenVersions(t *testing.T) {
	const listingType = "platform.packagelisting"
	const listPath = "/v1/packages/listings"
	const catalogPath = "/v1/package-catalogs/review/catalog.json"
	seat := func(id string, admin bool) protocol.Seat {
		m := platform.Member{ID: id}
		if admin {
			m.Roles = map[string]string{"platform": "admin"}
		}
		return protocol.Seat{Subjects: []string{id}, Member: m}
	}
	source := newInvariantTenant(t, "listing-source")
	source.accept(t, "build.object.create", build.ObjectType, "OBJ1", invariantObject("item", "Item"))
	candidateID := invariantPublishData(t, source, source.member(t), []build.JointDraftRef{{Kind: platform.AssetObject, ID: "OBJ1"}}, "directory")
	candidate, err := PublicationResolver().ReadCandidate(candidateID, source.releases.Raw(candidateID))
	if err != nil {
		t.Fatal(err)
	}
	descriptor := platform.PackageDescriptor{ID: "publisher-item", Version: "1.0.0", Namespace: "publisher-item", Title: "Publisher item",
		Blueprint: &platform.PackageBlueprint{Roots: []platform.AssetRef{{App: build.ID, Kind: platform.AssetObject, Name: "invariantproject.item"}}, Assets: candidate.Assets}}
	seats := []protocol.Seat{seat("publisher", true), seat("reviewer", true), seat("observer", false), seat("agent", true)}
	seats[3].Member.Agent = true
	directory := newInvariantTenant(t, "review", seats...)
	buyer := newInvariantTenant(t, "buyer", seat("buyer-admin", true))
	h := NewHost(func(token string) (string, bool) { return token, token != "" }, directory.Tenant, buyer.Tenant)
	h.Now = func() time.Time { return invariantClock }
	handler := h.Handler()
	request := func(method, path, actor, tenant string, body any, status int) []byte {
		t.Helper()
		raw := platform.Raw(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		if actor != "" {
			r.Header.Set("Authorization", "Bearer "+actor)
			r.Header.Set(TenantHeader, tenant)
		}
		r.Header.Set("Idempotency-Key", fmt.Sprintf("listing:%x", sha256.Sum256(raw)))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s as %s: HTTP %d, want %d: %s", method, path, actor, w.Code, status, w.Body.Bytes())
		}
		return w.Body.Bytes()
	}
	submit := func(actor, schema, typ, id string, payload any, code string) {
		t.Helper()
		m, _ := directory.Member(actor)
		s := directory.submission(schema, typ, id, payload)
		s.Authority, s.PrincipalId = "platform", m.ID
		_, refusal := directory.Submit(m, s, invariantClock)
		if code == "" && refusal != nil || code != "" && (refusal == nil || refusal.Error() != code) {
			t.Fatalf("%s as %s: %v, want %q", schema, actor, refusal, code)
		}
	}
	digest := func(raw []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }
	upload := func(d platform.PackageDescriptor, raw []byte, sha string, status int) {
		t.Helper()
		request("POST", listPath, "publisher", directory.ID, map[string]any{
			"package": d.ID, "version": d.Version, "sha256": sha, "contentBase64": raw,
		}, status)
	}
	catalog := func() []protocol.PackageCatalogEntry {
		t.Helper()
		raw := request("GET", catalogPath, "", "", nil, http.StatusOK)
		_, entries, err := packages.DecodeCatalog(raw, "https://packages.example.com"+catalogPath)
		if err != nil {
			t.Fatal(err)
		}
		return entries
	}
	request("GET", catalogPath, "", "", nil, http.StatusNotFound)
	submit("reviewer", "platform.setting.set", "platform.setting", "platform/packageDirectory", map[string]string{"value": "true"}, "")
	if entries := catalog(); len(entries) != 0 {
		t.Fatalf("new directory: %+v", entries)
	}
	raw := platform.Raw(descriptor)
	id := descriptor.ID + "@" + descriptor.Version
	artifactPath := listPath + "/" + id + "/artifact"
	publicPath := "/v1/package-catalogs/review/artifacts/" + id
	for _, rejectedUpload := range []struct {
		pkg, ver string
		bytes    []byte
	}{
		{"junk-pkg", "1.0.0", []byte("not a valid package json")},
		{"invalid-pkg", "not-semver", platform.Raw(map[string]any{"id": "invalid-pkg", "version": "not-semver"})},
		{"wrong-id", "9.9.9", raw},
	} {
		request("POST", listPath, "observer", directory.ID, map[string]any{
			"package": rejectedUpload.pkg, "version": rejectedUpload.ver, "sha256": digest(rejectedUpload.bytes), "contentBase64": rejectedUpload.bytes,
		}, http.StatusBadRequest)
	}
	if orphans, err := directory.files().Inventory(t.Context(), "packages/"+directory.ID+"/listings/", "", 10); err != nil || len(orphans.Files) != 0 {
		t.Fatalf("rejected listing uploads must not store orphan artifacts: %+v, %v", orphans.Files, err)
	}
	upload(descriptor, raw, digest([]byte("different bytes")), http.StatusBadRequest)
	upload(descriptor, raw, digest(raw), http.StatusOK)
	upload(descriptor, raw, digest(raw), http.StatusOK)
	changed := append(bytes.Clone(raw), '\n')
	upload(descriptor, changed, digest(changed), http.StatusConflict)
	filesAfterConflict, err := directory.files().Inventory(t.Context(), "packages/"+directory.ID+"/listings/", "", 10)
	if err != nil || len(filesAfterConflict.Files) != 1 {
		t.Fatalf("same-version replacement must leave only the original artifact: %+v, %v", filesAfterConflict.Files, err)
	}
	request("GET", publicPath, "", "", nil, http.StatusNotFound)
	request("GET", artifactPath, "observer", directory.ID, nil, http.StatusNotFound)
	request("GET", artifactPath, "buyer-admin", buyer.ID, nil, http.StatusNotFound)
	if reviewed := request("GET", artifactPath, "reviewer", directory.ID, nil, http.StatusOK); !bytes.Equal(raw, reviewed) {
		t.Fatal("reviewer must read the exact submitted bytes")
	}
	submit("publisher", listingType+".approve", listingType, id, map[string]string{}, "ERROR_CODE_POLICY_DENIED")
	submit("observer", listingType+".approve", listingType, id, map[string]string{}, "ERROR_CODE_POLICY_DENIED")
	submit("agent", listingType+".approve", listingType, id, map[string]string{}, "ERROR_CODE_POLICY_DENIED")
	if entries := catalog(); len(entries) != 0 {
		t.Fatalf("pending version is visible: %+v", entries)
	}
	submit("reviewer", listingType+".approve", listingType, id, map[string]string{}, "")
	descriptor.Version = "1.1.0"
	rejected := platform.Raw(descriptor)
	rejectedID := descriptor.ID + "@" + descriptor.Version
	upload(descriptor, rejected, digest(rejected), http.StatusOK)
	submit("reviewer", listingType+".reject", listingType, rejectedID, map[string]string{"note": "Needs review"}, "")
	submit("reviewer", listingType+".approve", listingType, rejectedID, map[string]string{}, "ERROR_CODE_CONFLICT")
	request("GET", "/v1/package-catalogs/review/artifacts/"+rejectedID, "", "", nil, http.StatusNotFound)
	entries := catalog()
	if len(entries) != 1 || entries[0].Version != "1.0.0" || entries[0].Sha256 != digest(raw) || entries[0].URL != "https://packages.example.com"+publicPath || entries[0].Kind != "master-data" {
		t.Fatalf("directory must contain exactly the approved file: %+v", entries)
	}
	legacy, _ := platform.Get[packages.ListingApplication](directory.automation("platform", false), id)
	legacy.DirectKind, legacy.Requires = "", nil
	unavailable := legacy
	unavailable.ID, unavailable.Package, unavailable.Sha256 = "absent@1.0.0", "absent", digest([]byte("unavailable"))
	oldDirectory := packages.ApprovedDirectory{Listings: []packages.ListingApplication{legacy, unavailable}}
	if old := oldDirectory.Catalog(t.Context(), directory.ID, directory.files()); len(old.Packages) != 2 || old.Packages[0].Kind != entries[0].Kind || old.Packages[1].Kind != "" {
		t.Fatalf("legacy classification must preserve the directory when one artifact is unavailable: %+v", old)
	}
	if published := request("GET", publicPath, "", "", nil, http.StatusOK); !bytes.Equal(raw, published) {
		t.Fatal("directory must serve the exact approved bytes")
	}
	listings, _, refusal := platform.Find[packages.ListingApplication](directory.automation("platform", false), platform.Query{})
	if refusal != nil {
		t.Fatal(refusal)
	}
	refs, files, err := packages.CollectWorkspaceArtifacts(t.Context(), directory.ID, directory.IdentityOwner.PackageState(), listings, directory.files())
	if err != nil || len(refs) != 2 {
		t.Fatalf("workspace export must retain exactly the accepted submissions: %+v, %v", refs, err)
	}
	restored := directory.restore(t, directory.entries, seats...)
	if err := packages.WriteWorkspaceArtifacts(t.Context(), restored.files(), files); err != nil {
		t.Fatal(err)
	}
	handler = NewHost(nil, restored.Tenant).Handler()
	if after := catalog(); !bytes.Equal(platform.Raw(after), platform.Raw(entries)) {
		t.Fatalf("workspace replay changed the approved catalog: %+v", after)
	}
	if after := request("GET", publicPath, "", "", nil, http.StatusOK); !bytes.Equal(raw, after) {
		t.Fatal("workspace replay changed the approved file")
	}
}

func TestInvariantK9PackageUpgradeRemovedObjectAndLocalizedReview(t *testing.T) {
	buildPkg := func(tag, pkgID, appName string, objects []string, requires []string) platform.PackageDescriptor {
		t.Helper()
		src := newInvariantTenant(t, "pkg-rmobj-"+pkgID+"-"+tag)
		var resRefs []platform.AssetRef
		var draftRefs []build.JointDraftRef
		for i, name := range objects {
			objID := fmt.Sprintf("OBJ%d", i+1)
			src.accept(t, "build.object.create", build.ObjectType, objID, invariantObject(name, strings.ToUpper(name)))
			resRefs = append(resRefs, platform.AssetRef{App: build.ID, Kind: platform.AssetObject, Name: "invariantproject." + name})
			draftRefs = append(draftRefs, build.JointDraftRef{Kind: platform.AssetObject, ID: objID})
		}
		src.accept(t, "build.app.create", protocol.AppType, "APP1", map[string]any{
			"name": appName, "title": appName, "resources": resRefs,
		})
		draftRefs = append(draftRefs, build.JointDraftRef{Kind: platform.AssetApp, ID: "APP1"})
		cid := invariantPublishData(t, src, src.member(t), draftRefs, "cand-"+pkgID+"-"+tag)
		cand, err := PublicationResolver().ReadCandidate(cid, src.releases.Raw(cid))
		if err != nil {
			t.Fatal(err)
		}
		return platform.PackageDescriptor{
			ID: pkgID, Version: tag, Namespace: pkgID, Title: pkgID, Requires: requires,
			Blueprint: &platform.PackageBlueprint{
				Roots:  []platform.AssetRef{{App: build.ID, Kind: platform.AssetApp, Name: appName}},
				Assets: cand.Assets,
			},
		}
	}

	baseV1 := buildPkg("1.0.0", "basepkg", "baseapp", []string{"unit"}, nil)
	appV1 := buildPkg("1.0.0", "suitepkg", "suiteapp", []string{"deal", "navpending"}, []string{"basepkg@^1.0.0"})
	appV2 := buildPkg("1.1.0", "suitepkg", "suiteapp", []string{"deal"}, []string{"basepkg@^1.0.0"})

	seat := protocol.Seat{Subjects: []string{"pkg-admin"}, Member: platform.Member{
		ID: "pkg-admin", Roles: map[string]string{"platform": "admin", build.ID: build.Builder},
	}}
	target := newInvariantTenant(t, "pkg-rmobj-target", seat)
	admin, _ := target.Member("pkg-admin")
	h := NewHost(Tokens(map[string]string{"pkg-admin": "pkg-admin"}), target.Tenant).Handler()

	submitPkg := func(schema, id string, payload any) *platform.Error {
		sub := target.submission(schema, protocol.PackageType, id, payload)
		sub.Authority, sub.PrincipalId = "platform", admin.ID
		_, refusal := target.Submit(admin, sub, invariantClock)
		return refusal
	}
	importAndInstall := func(desc platform.PackageDescriptor, installSchema string) {
		t.Helper()
		prev, err := target.InspectPackage(t.Context(), protocol.PackageInspectRequest{Content: platform.Raw(desc)})
		if err != nil {
			t.Fatal(err)
		}
		if refusal := submitPkg(packages.SchemaPackageImport, desc.ID, map[string]any{"id": desc.ID, "digest": prev.Digest}); refusal != nil {
			t.Fatalf("import %s@%s: %#v", desc.ID, desc.Version, refusal)
		}
		if installSchema != "" {
			if refusal := submitPkg(installSchema, desc.ID, map[string]any{"id": desc.ID, "version": desc.Version, "namespace": desc.ID}); refusal != nil {
				t.Fatalf("%s %s@%s: %#v", installSchema, desc.ID, desc.Version, refusal)
			}
		}
	}

	importAndInstall(baseV1, packages.SchemaPackageInstall)
	importAndInstall(appV1, packages.SchemaPackageInstall)

	req := httptest.NewRequest(http.MethodGet, "/v1/packages/basepkg/review?version=1.0.0&mode=uninstall", nil)
	req.Header.Set("Authorization", "Bearer pkg-admin")
	req.Header.Set(TenantHeader, target.ID)
	req.Header.Set("Accept-Language", "zh-CN")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("uninstall review HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var uninstallRev packages.PackageReview
	if err := json.Unmarshal(rec.Body.Bytes(), &uninstallRev); err != nil {
		t.Fatal(err)
	}
	if len(uninstallRev.Problems) == 0 || !strings.Contains(uninstallRev.Problems[0], "仍依赖包") {
		t.Fatalf("expected localized zh-CN dependency blocker, got %+v", uninstallRev.Problems)
	}

	importAndInstall(appV2, "")
	upgReq := httptest.NewRequest(http.MethodGet, "/v1/packages/suitepkg/review?version=1.1.0", nil)
	upgReq.Header.Set("Authorization", "Bearer pkg-admin")
	upgReq.Header.Set(TenantHeader, target.ID)
	upgRec := httptest.NewRecorder()
	h.ServeHTTP(upgRec, upgReq)
	if upgRec.Code != http.StatusOK {
		t.Fatalf("upgrade review HTTP %d: %s", upgRec.Code, upgRec.Body.String())
	}
	var upgRev packages.PackageReview
	if err := json.Unmarshal(upgRec.Body.Bytes(), &upgRev); err != nil {
		t.Fatal(err)
	}
	if len(upgRev.Problems) != 0 {
		t.Fatalf("synthesized actions of removed internal object must not self-block upgrade: %+v", upgRev.Problems)
	}
	if refusal := submitPkg(packages.SchemaPackageUpgrade, appV2.ID, map[string]any{"id": appV2.ID, "version": appV2.Version}); refusal != nil {
		t.Fatalf("upgrade removing internal placeholder object failed: %#v", refusal)
	}
	if refusal := submitPkg(packages.SchemaPackageRollback, appV1.ID, map[string]any{"id": appV1.ID, "version": appV1.Version}); refusal != nil {
		t.Fatalf("rollback restoring removed internal object failed: %#v", refusal)
	}
}
