package host

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	runtimeprotocol "platformserver/kernel/protocol"
	"platformserver/platform"
	controlowner "platformserver/services/security/control"
)

func TestInvariantWorkspaceDeleteGracePeriodAndRestore(t *testing.T) {
	now := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	live := newInvariantTenant(t, "acme-grace",
		runtimeprotocol.Seat{Member: platform.Member{ID: "alice", Roles: map[string]string{controlowner.PlatformApp: controlowner.Admin, "build": "builder"}}, Subjects: []string{"user:alice@acme.test"}},
		runtimeprotocol.Seat{Member: platform.Member{ID: "bob", Roles: map[string]string{"build": "builder"}}, Subjects: []string{"user:bob@acme.test"}},
	)
	live.accept(t, runtimeprotocol.AppType+".create", runtimeprotocol.AppType, "A1", map[string]any{"name": "keepapp", "title": "Keep across grace period"})

	h := NewHost(Tokens(map[string]string{
		"alice":                     "user:alice@acme.test",
		"alice-after-admin-restore": "user:alice@acme.test",
		"alice-after-host-restore":  "user:alice@acme.test",
		"bob":                       "user:bob@acme.test",
		"ops":                       "user:ops@platform.test",
	}), live.Tenant)
	h.HostAdmins = map[string]bool{"user:ops@platform.test": true}
	h.Development = true
	h.Now = func() time.Time { return now }
	handler := h.Handler()

	doReq := func(method, path, token, tenantHeader string, body any) *httptest.ResponseRecorder {
		var rdr *bytes.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rdr = bytes.NewReader(raw)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rdr)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if tenantHeader != "" {
			req.Header.Set("X-Tenant-Id", tenantHeader)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Non-admin member cannot delete workspace
	if rec := doReq(http.MethodPost, "/v1/workspace/delete", "bob", live.ID, map[string]string{"reason": "try"}); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin delete status=%d, want 403: %s", rec.Code, rec.Body.String())
	}

	// 2. Workspace admin deletes workspace into 30-day grace period
	rec := doReq(http.MethodPost, "/v1/workspace/delete", "alice", live.ID, map[string]string{"reason": "retire workspace"})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin delete status=%d, want 200: %s", rec.Code, rec.Body.String())
	}
	var delAns runtimeprotocol.WorkspaceLifecycleAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &delAns); err != nil {
		t.Fatal(err)
	}
	wantGrace := now.Add(controlowner.WorkspaceGracePeriod)
	if delAns.Lifecycle != "deleted" || delAns.DeletedAt == nil || delAns.GraceUntil == nil || !delAns.GraceUntil.Equal(wantGrace) {
		t.Fatalf("unexpected delete answer: %+v (want graceUntil=%v)", delAns, wantGrace)
	}

	// 3. During grace period: sign-in & writes blocked, data preserved
	if rec := doReq(http.MethodGet, "/v1/records/"+runtimeprotocol.AppType+"/A1", "alice", live.ID, nil); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "TENANT_DELETED") {
		t.Fatalf("read during grace status=%d body=%s, want 503 TENANT_DELETED", rec.Code, rec.Body.String())
	}
	if _, refusal := live.Submit(live.member(t), &pb.Submission{
		TenantId: live.ID, PrincipalId: "alice", Authority: "build", IdempotencyKey: "blocked-write-1",
		Target: &pb.EntityRef{Type: runtimeprotocol.AppType, Id: "A2"}, Schema: &pb.SchemaRef{Name: runtimeprotocol.AppType + ".create", Version: 1},
		Payload: []byte(`{"name":"blockedapp","title":"Blocked write"}`),
	}, now); refusal == nil {
		t.Fatal("direct submit during grace period must be refused")
	}

	// Non-admin sees no active workspace and no recoverable workspace, and cannot restore
	bobMeRec := doReq(http.MethodGet, "/v1/auth/me", "bob", "", nil)
	if bobMeRec.Code != http.StatusOK {
		t.Fatalf("bob /v1/auth/me status=%d", bobMeRec.Code)
	}
	var bobMe runtimeprotocol.IdentityEntry
	if err := json.Unmarshal(bobMeRec.Body.Bytes(), &bobMe); err != nil {
		t.Fatal(err)
	}
	if len(bobMe.Workspaces) != 0 || len(bobMe.Recoverable) != 0 {
		t.Fatalf("bob must see no workspaces or recoverable: %+v", bobMe)
	}
	if rec := doReq(http.MethodPost, "/v1/auth/workspaces/"+live.ID+"/restore", "bob", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("bob restore status=%d, want 403", rec.Code)
	}

	// Workspace admin sees no active workspace, but sees it in recoverable with graceUntil
	aliceMeRec := doReq(http.MethodGet, "/v1/auth/me", "alice", "", nil)
	var aliceMe runtimeprotocol.IdentityEntry
	if err := json.Unmarshal(aliceMeRec.Body.Bytes(), &aliceMe); err != nil {
		t.Fatal(err)
	}
	if len(aliceMe.Workspaces) != 0 || len(aliceMe.Recoverable) != 1 || aliceMe.Recoverable[0].ID != live.ID || !aliceMe.Recoverable[0].GraceUntil.Equal(wantGrace) {
		t.Fatalf("alice /v1/auth/me unexpected: %+v", aliceMe)
	}

	// 4. Advance 15 days (within grace period): workspace admin restores, data intact & writes work again
	now = now.Add(15 * 24 * time.Hour)
	if rec := doReq(http.MethodPost, "/v1/auth/workspaces/"+live.ID+"/restore", "alice", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("alice restore status=%d, want 200: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodGet, "/v1/records/"+runtimeprotocol.AppType+"/A1", "alice-after-admin-restore", live.ID, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Keep across grace period") {
		t.Fatalf("record after admin restore status=%d body=%s", rec.Code, rec.Body.String())
	}
	live.accept(t, runtimeprotocol.AppType+".create", runtimeprotocol.AppType, "A2", map[string]any{"name": "afterrestore", "title": "Write after restore"})

	// 5. Delete again; advance 20 days; host operator restores via /v1/host/tenants/{id}/lifecycle
	if rec := doReq(http.MethodPost, "/v1/workspace/delete", "alice-after-admin-restore", live.ID, map[string]string{"reason": "second delete"}); rec.Code != http.StatusOK {
		t.Fatalf("second delete status=%d: %s", rec.Code, rec.Body.String())
	}
	now = now.Add(20 * 24 * time.Hour)
	if rec := doReq(http.MethodPost, "/v1/host/tenants/"+live.ID+"/lifecycle", "ops", "", map[string]string{"action": "restore", "reason": "operator restore"}); rec.Code != http.StatusOK {
		t.Fatalf("host operator restore status=%d: %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodGet, "/v1/records/"+runtimeprotocol.AppType+"/A2", "alice-after-host-restore", live.ID, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Write after restore") {
		t.Fatalf("record after host restore status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 6. Delete a third time; advance past 30-day grace period; both admin and host operator restore are refused
	if rec := doReq(http.MethodPost, "/v1/workspace/delete", "alice-after-host-restore", live.ID, map[string]string{"reason": "final delete"}); rec.Code != http.StatusOK {
		t.Fatalf("third delete status=%d: %s", rec.Code, rec.Body.String())
	}
	now = now.Add(controlowner.WorkspaceGracePeriod + time.Second)
	aliceExpiredRec := doReq(http.MethodGet, "/v1/auth/me", "alice", "", nil)
	var aliceExpired runtimeprotocol.IdentityEntry
	if err := json.Unmarshal(aliceExpiredRec.Body.Bytes(), &aliceExpired); err != nil {
		t.Fatal(err)
	}
	if len(aliceExpired.Recoverable) != 0 {
		t.Fatalf("expired workspace must not appear in recoverable: %+v", aliceExpired.Recoverable)
	}
	if rec := doReq(http.MethodPost, "/v1/auth/workspaces/"+live.ID+"/restore", "alice", "", nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "30-day grace period") {
		t.Fatalf("expired admin restore status=%d body=%s, want 409 grace period ended", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/v1/host/tenants/"+live.ID+"/lifecycle", "ops", "", map[string]string{"action": "restore", "reason": "late"}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "30-day grace period") {
		t.Fatalf("expired host restore status=%d body=%s, want 409 grace period ended", rec.Code, rec.Body.String())
	}
}
