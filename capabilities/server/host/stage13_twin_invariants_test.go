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

	tsdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	}))
	defer tsdb.Close()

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
		"project": "s13", "name": "s13tsdb", "title": "S13 Telemetry", "kind": "http", "address": tsdb.URL, "allowPrivate": true,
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
