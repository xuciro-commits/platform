package host

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	"platformserver/services/actions"
	automation "platformserver/services/automate/runtime"
	fileowner "platformserver/services/data/blobs"
	"platformserver/services/resources/files"
	controlowner "platformserver/services/security/control"
	"platformserver/services/security/idp"
	enterprise "platformserver/services/security/organization"
	"platformserver/services/work"
)

type stage13TestHarness struct {
	t         *testing.T
	workspace string
	host      *Host
	handler   http.Handler
	accounts  *idp.Accounts
	token     string
	actorID   string
	seq       int
}

func newStage13TestHarness(t *testing.T, workspace string, fixedNow func() time.Time) *stage13TestHarness {
	t.Helper()
	workDir := t.TempDir()
	tenantsPath := filepath.Join(workDir, "tenants.json")
	if err := os.WriteFile(tenantsPath, []byte("[]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := idp.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := idp.NewLocal(key)
	if err != nil {
		t.Fatal(err)
	}
	accounts := idp.NewAccounts(signer, idp.AccountOptions{
		Path:     filepath.Join(workDir, "idp-accounts.json"),
		TokenTTL: 12 * time.Hour,
	})
	filesURI := "file://" + filepath.Join(workDir, "files")
	blobStore, err := fileowner.NewFiles(t.Context(), filesURI)
	if err != nil {
		t.Fatal(err)
	}

	deploy := &Deployment{}
	deploy.TenantsFile = tenantsPath
	deploy.Files = filesURI
	deploy.Rebuild = func(id string) (*Tenant, error) {
		seats := deploy.SeatsFor(id)
		svc := []platform.Service{
			enterprise.New(id, actions.NewAuthority, platform.OrgSeed{Memberships: controlowner.Memberships(seats)}),
			work.New(id, actions.NewAuthority),
			files.New(id, actions.NewAuthority),
			automation.New(id, actions.NewAuthority, PublicationResolver()),
		}
		tn := newInvariantTenantSetup(t, id, svc, seats...).Tenant
		tn.Files = blobStore
		tn.Outbound = func(req *http.Request, _ bool) (*http.Response, error) { return http.DefaultClient.Do(req) }
		return tn, nil
	}
	_ = deploy.Tenants(runtimeprotocol.TenantSpec{})
	h, err := newOnboardingTestHost(t, deploy, accounts, runtimeprotocol.MailChannel{})
	if err != nil {
		t.Fatal(err)
	}
	if fixedNow != nil {
		h.Now = fixedNow
	}
	handler := h.Handler()
	mintAt := time.Now().UTC()
	if fixedNow != nil {
		mintAt = fixedNow()
	}
	token := accounts.Mint("user:founder@stage13.test", mintAt)

	th := &stage13TestHarness{
		t:         t,
		workspace: workspace,
		host:      h,
		handler:   handler,
		accounts:  accounts,
		token:     token,
	}
	code, raw := th.callAs(token, http.MethodPost, "/v1/onboarding/workspaces", "", runtimeprotocol.CreateWorkspaceRequest{
		IdempotencyKey: "ws-" + workspace,
		ID:             workspace,
		Name:           "全域协同孪生",
		Language:       "en",
		Timezone:       "UTC",
	}, nil)
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create workspace: %d %s", code, raw)
	}
	code, meRaw := th.call(http.MethodGet, "/v1/me", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /v1/me: %d %s", code, meRaw)
	}
	var me struct {
		PrincipalID string `json:"principalId"`
	}
	_ = json.Unmarshal(meRaw, &me)
	th.actorID = me.PrincipalID
	th.mustSubmit("platform.member.grant", "platform.member", th.actorID, map[string]any{"app": "build", "role": "builder"}, nil)
	th.mustSubmit("platform.member.grant", "platform.member", th.actorID, map[string]any{"app": "build", "role": "integrator"}, nil)
	return th
}

func (th *stage13TestHarness) callAs(token, method, path, tenantHdr string, body any, extra map[string]string) (int, []byte) {
	th.t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.RemoteAddr = "127.0.0.1:54321"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if tenantHdr != "" {
		req.Header.Set(TenantHeader, tenantHdr)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	th.handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func (th *stage13TestHarness) call(method, path string, body any, extra map[string]string) (int, []byte) {
	return th.callAs(th.token, method, path, th.workspace, body, extra)
}

func (th *stage13TestHarness) submitAs(token, schema, targetType, targetID string, payload map[string]any, rev *uint32) (int, []byte) {
	th.t.Helper()
	th.seq++
	_, catRaw := th.callAs(token, http.MethodGet, "/v1/actions", th.workspace, nil, nil)
	_, idRaw := th.callAs(token, http.MethodGet, "/v1/me", th.workspace, nil, nil)
	_, declRaw := th.callAs(token, http.MethodGet, "/v1/declarations", th.workspace, nil, nil)

	var catalog []struct {
		Schema        string `json:"schema"`
		SchemaVersion struct {
			Family  int32  `json:"family"`
			Version string `json:"version"`
		} `json:"schemaVersion"`
	}
	_ = json.Unmarshal(catRaw, &catalog)
	var foundFamily int32 = 1
	var foundVersion string
	found := false
	for _, entry := range catalog {
		if entry.Schema == schema {
			found = true
			foundFamily = entry.SchemaVersion.Family
			foundVersion = entry.SchemaVersion.Version
			break
		}
	}
	if !found {
		th.t.Fatalf("missing action %s in catalog", schema)
	}
	var ident struct {
		TenantID    string `json:"tenantId"`
		PrincipalID string `json:"principalId"`
	}
	_ = json.Unmarshal(idRaw, &ident)
	var decls []struct {
		DataClass   string `json:"dataClass"`
		AuthorityID string `json:"authorityId"`
	}
	_ = json.Unmarshal(declRaw, &decls)
	authority := "build"
	for _, d := range decls {
		if d.DataClass == targetType && d.AuthorityID != "" {
			authority = d.AuthorityID
			break
		}
	}
	pRaw, _ := json.Marshal(payload)
	body := map[string]any{
		"tenantId":       ident.TenantID,
		"principalId":    ident.PrincipalID,
		"authority":      authority,
		"target":         map[string]any{"type": targetType, "id": targetID},
		"schema":         map[string]any{"name": schema, "version": foundFamily},
		"idempotencyKey": fmt.Sprintf("s13-%s-%s-%d", schema, targetID, th.seq),
		"payload":        base64.StdEncoding.EncodeToString(pRaw),
	}
	if rev != nil {
		body["expectedRevision"] = *rev
	}
	return th.callAs(token, http.MethodPost, "/v1/submissions", th.workspace, body, map[string]string{
		"Platform-Schema-Version": foundVersion,
	})
}

func (th *stage13TestHarness) mustSubmit(schema, targetType, targetID string, payload map[string]any, rev *uint32) {
	th.t.Helper()
	code, raw := th.submitAs(th.token, schema, targetType, targetID, payload, rev)
	if code != http.StatusOK {
		th.t.Fatalf("submit %s(%s) failed (%d): %s", schema, targetID, code, raw)
	}
}

func (th *stage13TestHarness) drainDispatches(at time.Time) {
	th.t.Helper()
	for _, tn := range th.host.currentTenants() {
		if tn.ID == th.workspace {
			tn.CheckConnections(at)
			for _, fn := range tn.dispatches(at) {
				fn()
			}
		}
	}
}

func TestInvariantK84TemporalSubjectBindingAndBiTemporalKnownAt(t *testing.T) {
	clockNow := time.Date(2026, 10, 12, 10, 5, 0, 0, time.UTC)
	th := newStage13TestHarness(t, "s13k84", func() time.Time { return clockNow })

	type rawSample struct {
		Device     string
		At         time.Time
		ReceivedAt time.Time
		Quality    string
		Value      string
		Clock      string
	}
	tm := func(hhmmss string) time.Time {
		parsed, err := time.Parse(time.RFC3339, "2026-10-12T"+hhmmss+"Z")
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	samples := []rawSample{
		{Device: "TAG-01", At: tm("09:58:00"), ReceivedAt: tm("09:58:01"), Quality: "good", Value: "present"},
		{Device: "TAG-01", At: tm("09:59:30"), ReceivedAt: tm("10:01:00"), Quality: "good", Value: "present"},
		{Device: "TAG-01", At: tm("10:00:20"), ReceivedAt: tm("10:00:21"), Quality: "good", Value: "present"},
		{Device: "TAG-02", At: tm("10:00:00"), ReceivedAt: tm("10:00:02"), Quality: "good", Value: "present"},
		{Device: "TAG-UNTRUSTED", At: tm("10:01:10"), ReceivedAt: tm("10:01:00"), Quality: "good", Value: "present", Clock: "untrusted"},
	}

	tsdbHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.URL.Path == "/" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		var req struct {
			Device  string     `json:"device"`
			Signal  string     `json:"signal"`
			Since   time.Time  `json:"since"`
			Until   time.Time  `json:"until"`
			KnownAt *time.Time `json:"knownAt,omitempty"`
			Mode    string     `json:"mode"`
			Limit   int        `json:"limit,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var pts []map[string]any
		counts := map[string]int64{}
		for _, s := range samples {
			if s.Device != req.Device || s.At.Before(req.Since) || !s.At.Before(req.Until) {
				continue
			}
			pt := map[string]any{
				"at":         s.At.UTC(),
				"receivedAt": s.ReceivedAt.UTC(),
				"quality":    s.Quality,
				"value":      s.Value,
			}
			if s.Clock != "" {
				pt["clock"] = s.Clock
			}
			pts = append(pts, pt)
			counts[s.Quality]++
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"intervals": map[string]any{
				"since":    req.Since.UTC(),
				"until":    req.Until.UTC(),
				"revision": "tsdb-rev-1",
				"points":   pts,
				"coverage": map[string]any{
					"availableSince": tm("08:00:00"),
					"completeUntil":  tm("11:00:00"),
					"truncated":      false,
					"good":           counts["good"],
					"bad":            counts["bad"],
					"uncertain":      counts["uncertain"],
					"stale":          counts["stale"],
				},
			},
		})
	})
	for _, tn := range th.host.currentTenants() {
		if tn.ID == th.workspace {
			tn.Outbound = func(req *http.Request, _ bool) (*http.Response, error) {
				rec := httptest.NewRecorder()
				tsdbHandler.ServeHTTP(rec, req)
				return rec.Result(), nil
			}
		}
	}

	rev0 := uint32(0)
	th.mustSubmit("build.app.create", "build.app", "s13", map[string]any{"name": "s13", "title": "Stage 13 Twin"}, &rev0)

	th.mustSubmit("build.object.create", "build.object", "S13-SUBJECT", map[string]any{
		"project": "s13", "name": "subject", "title": "Tracked Subject", "plural": "Tracked Subjects", "display": "title",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
		},
	}, nil)
	th.mustSubmit("build.object.publish", "build.object", "S13-SUBJECT", map[string]any{}, nil)

	th.mustSubmit("build.object.create", "build.object", "S13-BINDING", map[string]any{
		"project": "s13", "name": "binding", "title": "Device Binding", "plural": "Device Bindings", "display": "device",
		"fields": []map[string]any{
			{"name": "subject", "title": "Subject", "type": "reference", "ref": "s13.subject", "required": true},
			{"name": "device", "title": "Device", "type": "text", "required": true, "search": true, "read": []string{"builder"}},
			{"name": "validfrom", "title": "Valid from", "type": "datetime", "required": true},
			{"name": "validuntil", "title": "Valid until", "type": "datetime"},
		},
	}, nil)
	th.mustSubmit("build.object.publish", "build.object", "S13-BINDING", map[string]any{}, nil)

	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-A", map[string]any{"title": "Carrier Alpha"}, nil)
	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-B", map[string]any{"title": "Carrier Bravo"}, nil)
	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-CLOCK", map[string]any{"title": "Untrusted Clock Subject"}, nil)

	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-A1", map[string]any{
		"subject": "SUBJ-A", "device": "TAG-01", "validfrom": "2026-10-12T09:00:00Z", "validuntil": "2026-10-12T10:00:00Z",
	}, nil)
	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-B1", map[string]any{
		"subject": "SUBJ-B", "device": "TAG-01", "validfrom": "2026-10-12T10:00:00Z", "validuntil": "2026-10-12T11:00:00Z",
	}, nil)
	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-A2", map[string]any{
		"subject": "SUBJ-A", "device": "TAG-02", "validfrom": "2026-10-12T10:00:00Z", "validuntil": "2026-10-12T10:05:00Z",
	}, nil)
	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-CLK", map[string]any{
		"subject": "SUBJ-CLOCK", "device": "TAG-UNTRUSTED", "validfrom": "2026-10-12T10:00:00Z",
	}, nil)

	th.mustSubmit("build.connection.create", "build.connection", "CONN-S13", map[string]any{
		"project": "s13", "name": "s13tsdb", "title": "S13 Telemetry", "kind": "http", "address": "https://tsdb.stage13.test", "allowPrivate": true,
	}, nil)
	th.mustSubmit("build.connection.check", "build.connection", "CONN-S13", map[string]any{}, nil)
	th.drainDispatches(clockNow)

	th.mustSubmit("build.observation.create", "build.observation", "OBS-PRESENCE", map[string]any{
		"project":    "s13",
		"name":       "presence",
		"title":      "Presence telemetry",
		"connection": "CONN-S13",
		"object":     "s13.subject",
		"subjectBinding": map[string]any{
			"object":          map[string]any{"app": "build", "kind": "object", "name": "s13.binding"},
			"subjectField":    "subject",
			"deviceField":     "device",
			"validFromField":  "validfrom",
			"validUntilField": "validuntil",
		},
		"signal":                     "presence",
		"unit":                       "state",
		"path":                       "/query",
		"windowSeconds":              3600,
		"expectedRetentionSeconds":   86400,
		"expectedGranularitySeconds": 10,
		"roles":                      []string{"*"},
		"intervals": map[string]any{
			"valueKind":       "choice",
			"when":            platform.Expr{Op: "=", Kind: "boolean", Args: []platform.Expr{{Kind: "choice", Ref: "sample.value"}, platform.ExprLiteralValue("choice", "present")}},
			"maxGapSeconds":   90,
			"latePolicy":      "correct",
			"latenessSeconds": 600,
			"maxIntervals":    16,
		},
	}, nil)
	th.mustSubmit("build.observation.publish", "build.observation", "OBS-PRESENCE", map[string]any{}, nil)

	readObs := func(token, record, since, until string, knownAt *string) (int, platform.ObservationResult, []byte) {
		body := map[string]any{
			"record": record,
			"since":  "2026-10-12T" + since + "Z",
			"until":  "2026-10-12T" + until + "Z",
			"mode":   "intervals",
		}
		if knownAt != nil {
			body["knownAt"] = "2026-10-12T" + *knownAt + "Z"
		}
		code, raw := th.callAs(token, http.MethodPost, "/v1/observations/build/presence/read", th.workspace, body, nil)
		var res platform.ObservationResult
		_ = json.Unmarshal(raw, &res)
		return code, res, raw
	}

	k1002 := "10:02:00"
	code, resB, rawB := readObs(th.token, "SUBJ-B", "09:58:00", "10:01:30", &k1002)
	if code != http.StatusOK || resB.Intervals == nil {
		t.Fatalf("read SUBJ-B failed (%d): %s", code, rawB)
	}
	if len(resB.Segments) != 1 || resB.Segments[0].Device != "TAG-01" || !resB.Segments[0].Since.Equal(tm("10:00:00")) {
		t.Fatalf("expected SUBJ-B segment strictly [10:00, 10:01:30) on TAG-01, got %+v", resB.Segments)
	}
	if resB.Intervals.Count != 1 || len(resB.Intervals.Intervals) != 1 || !resB.Intervals.Intervals[0].Since.Equal(tm("10:00:20")) {
		t.Fatalf("SUBJ-B must only see post-10:00 packet (10:00:20), got intervals=%+v", resB.Intervals)
	}
	if len(resB.Intervals.Unknown) == 0 || !resB.Intervals.Unknown[0].Since.Equal(tm("09:58:00")) || !resB.Intervals.Unknown[0].Until.Equal(tm("10:00:20")) || resB.Intervals.Unknown[0].Reason != "gap" {
		t.Fatalf("expected pre-binding & pre-packet [09:58:00, 10:00:20) to be honest gap, got %+v", resB.Intervals.Unknown)
	}

	k1000 := "10:00:00"
	code, auditA, rawAuditA := readObs(th.token, "SUBJ-A", "09:58:00", "10:00:00", &k1000)
	if code != http.StatusOK || auditA.Intervals == nil {
		t.Fatalf("audit read SUBJ-A failed (%d): %s", code, rawAuditA)
	}
	if auditA.Intervals.Ready || auditA.Intervals.Count != 1 || len(auditA.Intervals.Unknown) != 1 || auditA.Intervals.Unknown[0].Reason != "gap" || !auditA.Intervals.Unknown[0].Since.Equal(tm("09:59:30")) {
		t.Fatalf("audit mode at knownAt=10:00:00 must exclude 10:01 late packet and report [09:59:30, 10:00:00] gap, got %+v", auditA.Intervals)
	}

	code, postA, rawPostA := readObs(th.token, "SUBJ-A", "09:58:00", "10:01:00", &k1002)
	if code != http.StatusOK || postA.Intervals == nil {
		t.Fatalf("postmortem read SUBJ-A failed (%d): %s", code, rawPostA)
	}
	if len(postA.Segments) != 2 || postA.Segments[0].Device != "TAG-01" || postA.Segments[1].Device != "TAG-02" {
		t.Fatalf("expected 2 ordered segments [TAG-01, TAG-02], got %+v", postA.Segments)
	}
	if !postA.Intervals.Ready || len(postA.Intervals.Unknown) != 0 || len(postA.Intervals.Intervals) != 1 || !postA.Intervals.Intervals[0].Since.Equal(tm("09:58:00")) || !postA.Intervals.Intervals[0].Until.Equal(tm("10:01:00")) {
		t.Fatalf("postmortem mode must attribute 09:59:30 packet to SUBJ-A and stitch TAG-01->TAG-02 into [09:58, 10:01], got %+v", postA.Intervals)
	}

	code, clkRes, rawClk := readObs(th.token, "SUBJ-CLOCK", "10:01:00", "10:02:00", &k1002)
	if code != http.StatusOK || clkRes.Intervals == nil {
		t.Fatalf("untrusted clock read failed (%d): %s", code, rawClk)
	}
	if clkRes.Intervals.Ready || len(clkRes.Intervals.Intervals) != 0 {
		t.Fatalf("untrusted ahead-clock sample must not produce ready interval, got %+v", clkRes.Intervals)
	}
	hasUncertain := false
	for _, u := range clkRes.Intervals.Unknown {
		if u.Reason == "uncertain" {
			hasUncertain = true
		}
	}
	if !hasUncertain {
		t.Fatalf("expected uncertain unknown segment for untrusted clock, got %+v", clkRes.Intervals.Unknown)
	}

	guestToken := th.accounts.Mint("user:guest@stage13.test", clockNow)
	th.mustSubmit("platform.member.add", "platform.member", "guest-s13", map[string]any{"subject": "user:guest@stage13.test", "name": "Guest Viewer"}, nil)
	th.mustSubmit("platform.member.grant", "platform.member", "guest-s13", map[string]any{"app": "build", "role": "viewer"}, nil)
	guestCode, _, guestRaw := readObs(guestToken, "SUBJ-A", "09:58:00", "10:00:00", &k1002)
	if guestCode != http.StatusForbidden {
		t.Fatalf("expected 403 for member without read access to s13.binding#device, got %d: %s", guestCode, guestRaw)
	}

	th.mustSubmit("s13.binding.create", "s13.binding", "BIND-B-OVERLAP", map[string]any{
		"subject": "SUBJ-B", "device": "TAG-99", "validfrom": "2026-10-12T10:01:00Z", "validuntil": "2026-10-12T10:04:00Z",
	}, nil)
	ovCode, _, ovRaw := readObs(th.token, "SUBJ-B", "10:00:00", "10:04:00", nil)
	if ovCode != http.StatusConflict {
		t.Fatalf("expected 409 conflict on overlapping active bindings for SUBJ-B, got %d: %s", ovCode, ovRaw)
	}
}

func (th *stage13TestHarness) journalCount() int {
	th.t.Helper()
	for _, tn := range th.host.currentTenants() {
		if tn.ID == th.workspace {
			entries, err := tn.JournalEntries(th.t.Context(), 0)
			if err != nil {
				th.t.Fatalf("read journal entries: %v", err)
			}
			return len(entries)
		}
	}
	th.t.Fatalf("tenant %s not found", th.workspace)
	return 0
}

func TestInvariantK85PoseFenceUncertaintyAndBoundedTelemetryStore(t *testing.T) {
	clockNow := time.Date(2026, 10, 12, 12, 5, 0, 0, time.UTC)
	th := newStage13TestHarness(t, "s13k85", func() time.Time { return clockNow })

	rev0 := uint32(0)
	th.mustSubmit("build.app.create", "build.app", "s13", map[string]any{"name": "s13", "title": "Stage 13 Pose"}, &rev0)

	th.mustSubmit("build.object.create", "build.object", "S13-SUBJECT", map[string]any{
		"project": "s13", "name": "subject", "title": "Spatial Subject", "plural": "Spatial Subjects", "display": "title",
		"fields": []map[string]any{
			{"name": "title", "title": "Title", "type": "text", "required": true, "search": true},
			{"name": "device", "title": "Device", "type": "text", "required": true, "search": true},
			{"name": "status", "title": "Status", "type": "text"},
		},
	}, nil)
	th.mustSubmit("build.object.publish", "build.object", "S13-SUBJECT", map[string]any{}, nil)

	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-EDGE", map[string]any{"title": "Boundary Straddler", "device": "TAG-EDGE", "status": "assigned"}, nil)
	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-FRAME", map[string]any{"title": "Wrong Frame", "device": "TAG-FRAME", "status": "assigned"}, nil)
	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-OUT", map[string]any{"title": "Outside Subject", "device": "TAG-OUT", "status": "assigned"}, nil)
	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-IN", map[string]any{"title": "Inside Subject", "device": "TAG-IN", "status": "assigned"}, nil)
	th.mustSubmit("s13.subject.create", "s13.subject", "SUBJ-RING", map[string]any{"title": "Ring Subject", "device": "TAG-RING", "status": "assigned"}, nil)

	th.mustSubmit("build.connection.create", "build.connection", "CONN-RING", map[string]any{
		"project": "s13", "name": "internalring", "title": "Internal Telemetry Ring", "kind": "http", "address": "https://telemetry.platform.internal",
	}, nil)
	th.mustSubmit("build.connection.check", "build.connection", "CONN-RING", map[string]any{}, nil)
	th.drainDispatches(clockNow)

	th.mustSubmit("build.observation.create", "build.observation", "OBS-ZONEPOSE", map[string]any{
		"project":                    "s13",
		"name":                       "zonepose",
		"title":                      "Zone pose containment",
		"connection":                 "CONN-RING",
		"object":                     "s13.subject",
		"deviceField":                "device",
		"signal":                     "pose",
		"unit":                       "m",
		"path":                       "/internal/pose",
		"windowSeconds":              120,
		"expectedRetentionSeconds":   86400,
		"expectedGranularitySeconds": 5,
		"roles":                      []string{"*"},
		"intervals": map[string]any{
			"valueKind": "pose",
			"fence": map[string]any{
				"frame": "site-plan",
				"minX":  0.0,
				"minY":  0.0,
				"maxX":  10.0,
				"maxY":  10.0,
			},
			"when":            platform.Expr{Op: "=", Kind: "boolean", Args: []platform.Expr{{Kind: "boolean", Ref: "sample.inside"}, platform.ExprLiteralValue("boolean", true)}},
			"maxGapSeconds":   90,
			"latePolicy":      "correct",
			"latenessSeconds": 60,
			"maxIntervals":    32,
		},
		"decision": map[string]any{
			"mode":   "intervals",
			"when":   platform.Expr{Op: ">", Kind: "boolean", Args: []platform.Expr{{Kind: "integer", Ref: "intervals.count"}, platform.ExprLiteralValue("integer", 0)}},
			"action": map[string]any{"app": "build", "kind": "action", "name": "s13.subject.edit"},
			"inputs": map[string]any{
				"status": platform.ExprLiteralValue("text", "arrived"),
			},
		},
	}, nil)
	th.mustSubmit("build.observation.publish", "build.observation", "OBS-ZONEPOSE", map[string]any{}, nil)

	guestToken := th.accounts.Mint("user:viewer@stage13.test", clockNow)
	th.mustSubmit("platform.member.add", "platform.member", "viewer-s13", map[string]any{"subject": "user:viewer@stage13.test", "name": "Read Viewer"}, nil)
	th.mustSubmit("platform.member.grant", "platform.member", "viewer-s13", map[string]any{"app": "build", "role": "viewer"}, nil)

	unauthCode, unauthRaw := th.callAs(guestToken, http.MethodPost, "/v1/observations/build/zonepose/samples", th.workspace, map[string]any{
		"samples": []map[string]any{
			{"device": "TAG-IN", "at": "2026-10-12T12:03:00Z", "value": map[string]any{"frame": "site-plan", "x": 5.0, "y": 5.0, "accuracy": 0.5}},
		},
	}, nil)
	if unauthCode != http.StatusForbidden {
		t.Fatalf("expected 403 for unprivileged viewer ingesting samples, got %d: %s", unauthCode, unauthRaw)
	}

	journalBefore := th.journalCount()

	ingest := func(samples []map[string]any) {
		t.Helper()
		code, raw := th.call(http.MethodPost, "/v1/observations/build/zonepose/samples", map[string]any{"samples": samples}, nil)
		if code != http.StatusOK {
			t.Fatalf("ingest samples failed (%d): %s", code, raw)
		}
	}

	ingest([]map[string]any{
		{"device": "TAG-EDGE", "at": "2026-10-12T12:03:00Z", "receivedAt": "2026-10-12T12:03:01Z", "value": map[string]any{"frame": "site-plan", "x": 9.6, "y": 5.0, "accuracy": 1.0}},
		{"device": "TAG-EDGE", "at": "2026-10-12T12:04:00Z", "receivedAt": "2026-10-12T12:04:01Z", "value": map[string]any{"frame": "site-plan", "x": 9.7, "y": 5.0, "accuracy": 0.9}},
		{"device": "TAG-FRAME", "at": "2026-10-12T12:03:00Z", "receivedAt": "2026-10-12T12:03:01Z", "value": map[string]any{"frame": "wrong-floor", "x": 5.0, "y": 5.0, "accuracy": 0.3}},
		{"device": "TAG-FRAME", "at": "2026-10-12T12:04:00Z", "receivedAt": "2026-10-12T12:04:01Z", "value": map[string]any{"frame": "wrong-floor", "x": 5.0, "y": 5.0, "accuracy": 0.3}},
		{"device": "TAG-OUT", "at": "2026-10-12T12:03:00Z", "receivedAt": "2026-10-12T12:03:01Z", "value": map[string]any{"frame": "site-plan", "x": 16.0, "y": 5.0, "accuracy": 0.8}},
		{"device": "TAG-OUT", "at": "2026-10-12T12:04:00Z", "receivedAt": "2026-10-12T12:04:01Z", "value": map[string]any{"frame": "site-plan", "x": 15.5, "y": 5.0, "accuracy": 0.8}},
		{"device": "TAG-IN", "at": "2026-10-12T12:04:00Z", "receivedAt": "2026-10-12T12:04:02Z", "value": map[string]any{"frame": "site-plan", "x": 5.2, "y": 4.8, "yaw": 90.0, "accuracy": 0.6}},
		{"device": "TAG-IN", "at": "2026-10-12T12:03:00Z", "receivedAt": "2026-10-12T12:03:05Z", "value": map[string]any{"frame": "site-plan", "x": 5.0, "y": 5.0, "yaw": 90.0, "accuracy": 0.6}},
	})

	ringBase := time.Date(2026, 10, 12, 11, 0, 0, 0, time.UTC)
	var bulk []map[string]any
	for i := 0; i < 2100; i++ {
		ts := ringBase.Add(time.Duration(i) * time.Second).Format(time.RFC3339)
		bulk = append(bulk, map[string]any{
			"device":     "TAG-RING",
			"at":         ts,
			"receivedAt": ts,
			"value":      map[string]any{"frame": "site-plan", "x": 4.0, "y": 4.0, "accuracy": 0.5},
		})
		if len(bulk) == 500 || i == 2099 {
			ingest(bulk)
			bulk = nil
		}
	}

	if got := th.journalCount(); got != journalBefore {
		t.Fatalf("raw telemetry ingestion must NEVER write to kernel journal: before=%d after=%d", journalBefore, got)
	}

	readPose := func(record, since, until string) (int, platform.ObservationResult, []byte) {
		t.Helper()
		code, raw := th.call(http.MethodPost, "/v1/observations/build/zonepose/read", map[string]any{
			"record": record,
			"since":  since,
			"until":  until,
			"mode":   "intervals",
		}, nil)
		var res platform.ObservationResult
		_ = json.Unmarshal(raw, &res)
		return code, res, raw
	}

	code, edgeRes, edgeRaw := readPose("SUBJ-EDGE", "2026-10-12T12:03:00Z", "2026-10-12T12:05:00Z")
	if code != http.StatusOK || edgeRes.Intervals == nil {
		t.Fatalf("read SUBJ-EDGE failed (%d): %s", code, edgeRaw)
	}
	if edgeRes.Intervals.Ready || len(edgeRes.Intervals.Intervals) != 0 || len(edgeRes.Intervals.Unknown) != 1 || edgeRes.Intervals.Unknown[0].Reason != "uncertain" {
		t.Fatalf("boundary-straddling pose accuracy circle must yield unknown=uncertain and Ready=false, got %+v", edgeRes.Intervals)
	}
	if edgeRes.Latest == nil || edgeRes.Latest.Device != "TAG-EDGE" || edgeRes.Latest.Type != "pose" {
		t.Fatalf("expected Latest pose sample on SUBJ-EDGE, got %+v", edgeRes.Latest)
	}

	evalEdgeCode, evalEdgeRaw := th.call(http.MethodPost, "/v1/observations/build/zonepose/evaluate", map[string]any{
		"record": "SUBJ-EDGE",
		"until":  "2026-10-12T12:05:00Z",
		"key":    "eval-edge-1",
	}, nil)
	if evalEdgeCode != http.StatusConflict {
		t.Fatalf("expected 409 conflict blocking auto-decision on boundary-uncertain pose, got %d: %s", evalEdgeCode, evalEdgeRaw)
	}
	if got := th.journalCount(); got != journalBefore {
		t.Fatalf("blocked uncertain evaluation must write 0 journal entries: before=%d after=%d", journalBefore, got)
	}

	code, frameRes, frameRaw := readPose("SUBJ-FRAME", "2026-10-12T12:03:00Z", "2026-10-12T12:05:00Z")
	if code != http.StatusOK || frameRes.Intervals == nil || frameRes.Intervals.Ready || len(frameRes.Intervals.Unknown) == 0 || frameRes.Intervals.Unknown[0].Reason != "uncertain" {
		t.Fatalf("coordinate frame mismatch must yield unknown=uncertain, got (%d) %+v %s", code, frameRes.Intervals, frameRaw)
	}

	code, outRes, outRaw := readPose("SUBJ-OUT", "2026-10-12T12:03:00Z", "2026-10-12T12:05:00Z")
	if code != http.StatusOK || outRes.Intervals == nil || !outRes.Intervals.Ready || len(outRes.Intervals.Intervals) != 0 {
		t.Fatalf("clearly-outside pose must yield Ready=true with 0 matching intervals, got (%d) %+v %s", code, outRes.Intervals, outRaw)
	}
	evalOutCode, evalOutRaw := th.call(http.MethodPost, "/v1/observations/build/zonepose/evaluate", map[string]any{
		"record": "SUBJ-OUT",
		"until":  "2026-10-12T12:05:00Z",
		"key":    "eval-out-1",
	}, nil)
	var evalOut ObservationEvaluation
	_ = json.Unmarshal(evalOutRaw, &evalOut)
	if evalOutCode != http.StatusOK || evalOut.Matched || evalOut.Receipt != nil {
		t.Fatalf("clearly-outside pose evaluation must return Matched=false with nil Receipt, got (%d) %+v %s", evalOutCode, evalOut, evalOutRaw)
	}

	code, evictedRes, evictedRaw := readPose("SUBJ-RING", "2026-10-12T11:00:00Z", "2026-10-12T11:01:00Z")
	if code != http.StatusOK || evictedRes.Intervals == nil || evictedRes.Intervals.Ready || len(evictedRes.Intervals.Unknown) == 0 || evictedRes.Intervals.Unknown[0].Reason != "coverage" {
		t.Fatalf("evicted ring tail must report honest coverage unknown rather than silently passing, got (%d) %+v %s", code, evictedRes.Intervals, evictedRaw)
	}
	code, retainedRes, retainedRaw := readPose("SUBJ-RING", "2026-10-12T11:33:00Z", "2026-10-12T11:35:00Z")
	if code != http.StatusOK || retainedRes.Intervals == nil || !retainedRes.Intervals.Ready || len(retainedRes.Intervals.Intervals) != 1 {
		t.Fatalf("retained ring head must remain readable and Ready=true, got (%d) %+v %s", code, retainedRes.Intervals, retainedRaw)
	}

	evalInCode, evalInRaw := th.call(http.MethodPost, "/v1/observations/build/zonepose/evaluate", map[string]any{
		"record": "SUBJ-IN",
		"until":  "2026-10-12T12:05:00Z",
		"key":    "eval-in-1",
	}, nil)
	var evalIn ObservationEvaluation
	_ = json.Unmarshal(evalInRaw, &evalIn)
	if evalInCode != http.StatusOK || !evalIn.Matched || evalIn.Receipt == nil {
		t.Fatalf("clearly-inside pose must auto-confirm arrival via compact decision receipt, got (%d) %s", evalInCode, evalInRaw)
	}
	if got := th.journalCount(); got != journalBefore+1 {
		t.Fatalf("accepted arrival decision must append exactly 1 compact journal entry: want=%d got=%d", journalBefore+1, got)
	}
	recCode, recRaw := th.call(http.MethodGet, "/v1/records/s13.subject/SUBJ-IN", nil, nil)
	if recCode != http.StatusOK || !bytes.Contains(recRaw, []byte(`"status":"arrived"`)) {
		t.Fatalf("expected SUBJ-IN status=arrived after accepted decision, got (%d) %s", recCode, recRaw)
	}
}
