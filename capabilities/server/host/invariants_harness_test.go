package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	appsauthoring "platformserver/services/apps/authoring"
	automationauthoring "platformserver/services/automate/authoring"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	acceptedformat "platformserver/kernel/acceptedformat"
	runtimeprotocol "platformserver/kernel/protocol"
	persistence "platformserver/kernel/store"
	"platformserver/platform"
	"platformserver/services/actions"
	actioncatalog "platformserver/services/actions/catalog"
	agentevaluation "platformserver/services/ai/evaluation"
	devopsauthoring "platformserver/services/devops/authoring"
	"platformserver/services/devops/packages"
	functionauthoring "platformserver/services/functions/authoring"
	"platformserver/services/objects"
	"platformserver/services/ontology"
	build "platformserver/services/resources/authoring"
	"platformserver/services/resources/publication"
	"platformserver/services/security"
	controlowner "platformserver/services/security/control"
)

var invariantKeys atomic.Int64

var invariantClock = time.Date(2026, 10, 31, 9, 0, 0, 0, time.UTC)

const invariantProject = "invariant-project"

type invariantTenant struct {
	*Tenant
	project string
	entries []Entry
}

func newInvariantTenant(tb testing.TB, id string, seats ...runtimeprotocol.Seat) *invariantTenant {
	tb.Helper()
	return newInvariantTenantWithApps(tb, id, nil, seats...)
}

func newInvariantTenantWithApps(tb testing.TB, id string, apps []platform.Service, seats ...runtimeprotocol.Seat) *invariantTenant {
	tb.Helper()
	live := newInvariantTenantSetup(tb, id, apps, seats...)
	seedInvariantProject(tb, live)
	return live
}

func newInvariantTenantReplayWithApps(tb testing.TB, id string, apps []platform.Service, seats ...runtimeprotocol.Seat) *invariantTenant {
	tb.Helper()
	live := newInvariantTenantSetup(tb, id, apps, seats...)
	live.project = invariantProject
	return live
}

func seedInvariantProject(tb testing.TB, live *invariantTenant) {
	tb.Helper()
	live.project = invariantProject
	live.accept(tb, runtimeprotocol.AppType+".create", runtimeprotocol.AppType, invariantProject, map[string]any{"name": "invariantproject", "title": "Invariant project"})
}

func newInvariantTenantSetup(tb testing.TB, id string, apps []platform.Service, seats ...runtimeprotocol.Seat) *invariantTenant {
	tb.Helper()
	services := runtimeprotocol.DefaultRuntimeCapabilities(security.Standard{})
	services.BindOwner = runtimeprotocol.BindOwner
	services.NewTransactionExecutor = actions.NewRuntime
	seat := runtimeprotocol.Seat{Subjects: []string{"builder"}, Member: platform.Member{ID: "builder", Roles: map[string]string{build.ID: build.Builder}}}
	console := controlowner.NewConsole(id, actions.NewAuthority, func(id string) controlowner.Owners {
		actions := append(runtimeprotocol.AccessActions(), runtimeprotocol.ProjectActions()...)
		actions = append(actions, packages.Actions(actioncatalog.EntityActions)...)
		return controlowner.Owners{Policies: security.NewPolicies(), Packages: packages.New(id, PublicationResolver()), Actions: actions}
	}, append([]runtimeprotocol.Seat{seat}, seats...)...)
	tenant, err := NewTenantWithCapabilities(id, services, append([]platform.Service{console, build.New(id, actions.NewAuthority, []publication.Hooks{ontology.ActionTypePublication()}, PublicationResolver(), ontology.ObjectPublication, objects.QueryPublication, functionauthoring.NewOwner, agentevaluation.NewOwner, devopsauthoring.TestPlanPublication, agentevaluation.EvaluationPublication, devopsauthoring.SampleSetPublication, build.ApplicationOwners{New: appsauthoring.NewOwner, ObjectPage: appsauthoring.CompileObjectPage, ListDetailPage: appsauthoring.ListDetailPage}, automationauthoring.New)}, apps...)...)
	if err != nil {
		tb.Fatal(err)
	}
	live := &invariantTenant{Tenant: tenant}
	tenant.RuntimePosition = func() int64 { return int64(len(live.entries)) }
	tenant.JournalEntries = func(_ context.Context, after int64) ([]persistence.Entry, error) {
		if after >= int64(len(live.entries)) {
			return nil, nil
		}
		return slices.Clone(live.entries[after:]), nil
	}
	tenant.AcceptResult = func(_ context.Context, e Entry, _, _ string) (*persistence.AcceptedWrite, error) {
		live.entries = append(live.entries, e)
		return &persistence.AcceptedWrite{Body: e.Body}, nil
	}
	tenant.AcceptResults = func(batch []persistence.AcceptedAppend) ([][]byte, error) {
		raw := make([][]byte, len(batch))
		for i, item := range batch {
			live.entries = append(live.entries, item.Entry)
			raw[i] = item.Entry.Body
		}
		return raw, nil
	}
	return live
}

func (t *invariantTenant) member(tb testing.TB) platform.Member {
	tb.Helper()
	m, ok := t.Member("builder")
	if !ok {
		tb.Fatalf("%s: the builder is not seated", t.ID)
	}
	return m
}

func (t *invariantTenant) submission(schema, typ, id string, payload any) *pb.Submission {
	if t.project != "" && typ != runtimeprotocol.AppType && build.BranchDraftType(typ) && schema == typ+".create" {
		raw, _ := json.Marshal(payload)
		var object map[string]any
		if json.Unmarshal(raw, &object) == nil {
			if _, exists := object["project"]; !exists {
				object["project"] = t.project
			}
			payload = object
		}
	}
	return &pb.Submission{TenantId: t.ID, PrincipalId: "builder", Authority: build.ID,
		IdempotencyKey: fmt.Sprintf("invariant-%d", invariantKeys.Add(1)),
		Target:         &pb.EntityRef{Type: typ, Id: id}, Schema: &pb.SchemaRef{Name: schema, Version: 1}, Payload: platform.Raw(payload)}
}

func (t *invariantTenant) accept(tb testing.TB, schema, typ, id string, payload any) *pb.ChangeRecord {
	tb.Helper()
	record, refusal := t.Submit(t.member(tb), t.submission(schema, typ, id, payload), invariantClock)
	if refusal != nil {
		tb.Fatalf("%s %s/%s was refused: %s: %s", schema, typ, id, refusal.Code, refusal.Message)
	}
	return record
}

func (t *invariantTenant) restore(tb testing.TB, entries []Entry, seats ...runtimeprotocol.Seat) *invariantTenant {
	tb.Helper()
	stored := make([]Entry, len(entries))
	for i, e := range entries {
		raw, err := json.Marshal(e)
		if err != nil {
			tb.Fatal(err)
		}
		if err := json.Unmarshal(raw, &stored[i]); err != nil {
			tb.Fatal(err)
		}
	}
	fresh := newInvariantTenantSetup(tb, t.ID, nil, seats...)
	fresh.project = invariantProject
	fresh.Outbound = func(*http.Request, bool) (*http.Response, error) {
		tb.Fatal("replay made an outbound call")
		return nil, nil
	}
	if err := fresh.recoverEntries(stored); err != nil {
		tb.Fatalf("replay of %d entries: %v", len(stored), err)
	}
	return fresh
}

func (t *invariantTenant) recordImage(tb testing.TB) map[string]json.RawMessage {
	tb.Helper()
	raw, _, err := t.Snapshot(func() int64 { return 0 })
	if err != nil {
		tb.Fatalf("snapshot: %v", err)
	}
	var state struct {
		Records map[string]json.RawMessage `json:"records"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		tb.Fatal(err)
	}
	return state.Records
}

func (t *invariantTenant) sealedRefusal(tb testing.TB, at int) (acceptedformat.Refusal, *pb.Submission) {
	tb.Helper()
	if at >= len(t.entries) || t.entries[at].Kind != "accepted-result" {
		tb.Fatalf("journal entry %d of %d is not an accepted result", at, len(t.entries))
	}
	saved, submission, err := acceptedformat.DecodeRefusal(t.entries[at].Body)
	if err != nil {
		tb.Fatalf("journal entry %d is not a sealed refusal: %v", at, err)
	}
	return saved, submission
}

func differingTypes(a, b map[string]json.RawMessage) []string {
	var out []string
	for typ, image := range a {
		if other, ok := b[typ]; !ok || !bytes.Equal(image, other) {
			out = append(out, typ)
		}
	}
	for typ := range b {
		if _, ok := a[typ]; !ok {
			out = append(out, typ)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func invariantObject(name, title string) map[string]any {
	return map[string]any{"name": name, "title": title, "fields": []ontology.Field{{Name: "note", Title: "Note", Type: "text"}}}
}

func invariantPublishData(t *testing.T, tenant *invariantTenant, member platform.Member, drafts []build.JointDraftRef, key string) string {
	t.Helper()
	preview, err := tenant.PreviewReleaseDrafts(member, drafts, "", invariantClock)
	if err != nil || preview.Diagnostic != "" {
		t.Fatalf("preview %s: %+v: %v", key, preview, err)
	}
	id, err := tenant.SaveReleaseCandidates(member, drafts, preview.CandidateID, key, invariantClock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tenant.ActivateRelease(member, id, key, invariantClock); err != nil {
		t.Fatal(err)
	}
	return id
}

func resourceRecord(t *testing.T, live *invariantTenant, ref platform.AssetRef) runtimeprotocol.Resource {
	t.Helper()
	rid := runtimeprotocol.ResourceID(live.ID, ref)
	view, refusal := live.RecordOf(t.Context(), live.member(t), build.ResourceType, rid, invariantClock)
	if refusal != nil {
		t.Fatalf("read resource %s: %v", ref, refusal)
	}
	var record runtimeprotocol.Resource
	if err := json.Unmarshal(platform.Raw(view.Record), &record); err != nil {
		t.Fatal(err)
	}
	return record
}
