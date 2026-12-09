package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"
)

func TestP1PairingLifecycleRotateRevokeAndHealth(t *testing.T) {
	g, gw, _ := startGateway(t, 5*time.Second)
	dir, err := NewDirectory(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pm := NewPairingManager(g, dir, gw.Host+":5060", "tls")

	// 1. Create single-use pairing code.
	sess, err := pm.CreatePairing("tenant-a", "alice", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Code == "" || !strings.Contains(sess.QRPayload, sess.Code) || sess.Transport != "tls" {
		t.Fatalf("unexpected pairing session: %+v", sess)
	}

	// 2. Phone claims pairing with dual SIM confirmation (SIM0 personal, SIM1 shared).
	claimed, err := pm.ClaimPairing(sess.Code, ClaimRequest{
		DeviceName: "Alice Android",
		Lines: []ClaimSimLine{
			{Number: "13800001111", SimSlot: "0", Scope: ScopePersonal},
			{Number: "13800002222", SimSlot: "1", Scope: ScopeShared, Members: []string{"bob"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if claimed.SIPUsername == "" || len(claimed.SIPPassword) < 24 || len(claimed.Lines) != 2 {
		t.Fatalf("unexpected claimed device: %+v", claimed)
	}

	// 3. Replaying the same single-use code is refused with ErrPairingUsed.
	if _, err := pm.ClaimPairing(sess.Code, ClaimRequest{Lines: []ClaimSimLine{{Number: "13800001111", Scope: ScopePersonal}}}); !errors.Is(err, ErrPairingUsed) {
		t.Fatalf("replay pairing got %v, want ErrPairingUsed", err)
	}

	// 4. Device registers with provisioned credentials -> health becomes "online".
	tr := newNamedTrunk(t, claimed.SIPUsername, gw)
	if res := tr.registerAs(t, claimed.SIPUsername, claimed.SIPPassword, 300); res.StatusCode != sip.StatusOK {
		t.Fatalf("register with paired credentials failed: %d", res.StatusCode)
	}
	view := MyPhone(g, dir, "tenant-a", "alice")
	if len(view.Devices) != 1 || view.Devices[0].Health != "online" || len(view.Lines) != 2 {
		t.Fatalf("alice MyPhone view unexpected: %+v", view)
	}
	// Bob only sees the shared line, not Alice's personal line.
	bobView := MyPhone(g, dir, "tenant-a", "bob")
	if len(bobView.Lines) != 1 || bobView.Lines[0].Scope != ScopeShared {
		t.Fatalf("bob MyPhone view should only include shared line: %+v", bobView)
	}

	// 5. Bob cannot rotate or revoke Alice's device.
	if _, err := pm.RotateDevice("tenant-a", "bob", claimed.Device.ID, false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bob rotating alice's device got %v, want ErrForbidden", err)
	}
	if err := pm.RevokeDevice("tenant-a", "bob", claimed.Device.ID, false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bob revoking alice's device got %v, want ErrForbidden", err)
	}

	// 6. Alice rotates credentials -> old password is rejected and health reports auth_error.
	rotated, err := pm.RotateDevice("tenant-a", "alice", claimed.Device.ID, false)
	if err != nil || rotated.SIPPassword == claimed.SIPPassword {
		t.Fatalf("rotate failed: %+v %v", rotated, err)
	}
	if res := tr.registerAs(t, claimed.SIPUsername, claimed.SIPPassword, 300); res.StatusCode != sip.StatusForbidden {
		t.Fatalf("old password after rotate got %d, want 403", res.StatusCode)
	}
	afterAuthFail := MyPhone(g, dir, "tenant-a", "alice")
	if len(afterAuthFail.Devices) != 1 || afterAuthFail.Devices[0].Health != "auth_error" || afterAuthFail.Devices[0].AuthFailures < 1 {
		t.Fatalf("expected auth_error health after failed auth: %+v", afterAuthFail.Devices)
	}
	// Re-register with new rotated password -> back online, authFailures reset.
	if res := tr.registerAs(t, rotated.SIPUsername, rotated.SIPPassword, 300); res.StatusCode != sip.StatusOK {
		t.Fatalf("register with rotated password failed: %d", res.StatusCode)
	}
	afterRecover := MyPhone(g, dir, "tenant-a", "alice")
	if afterRecover.Devices[0].Health != "online" || afterRecover.Devices[0].AuthFailures != 0 {
		t.Fatalf("expected recovered online health: %+v", afterRecover.Devices)
	}

	// 7. Alice revokes device -> removed from directory and SIP credentials invalidated immediately.
	if err := pm.RevokeDevice("tenant-a", "alice", claimed.Device.ID, false); err != nil {
		t.Fatal(err)
	}
	if res := tr.registerAs(t, rotated.SIPUsername, rotated.SIPPassword, 300); res.StatusCode != sip.StatusForbidden {
		t.Fatalf("revoked device register got %d, want 403", res.StatusCode)
	}
	if got := MyPhone(g, dir, "tenant-a", "alice"); len(got.Devices) != 0 || len(got.Lines) != 0 {
		t.Fatalf("revoked device still visible: %+v", got)
	}
}

func TestP1OutboundPreferenceAndControlHTTP(t *testing.T) {
	g, gw, _ := startGateway(t, 5*time.Second)
	dir, err := NewDirectory(
		[]Device{{ID: "dev-1", Tenant: "tenant-a", Trunk: testTrunk, MaxConcurrent: 1}},
		[]Line{
			{ID: "line-personal", Tenant: "tenant-a", DeviceID: "dev-1", Number: "13800001111", SimSlot: "0", Scope: ScopePersonal, Owner: "alice", Enabled: true},
			{ID: "line-shared", Tenant: "tenant-a", DeviceID: "dev-1", Number: "13800002222", SimSlot: "1", Scope: ScopeShared, Members: []string{"alice", "bob"}, Enabled: true},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	pm := NewPairingManager(g, dir, gw.Host+":5060", "udp")
	handler := ControlHandler(g, dir, pm, "ctrl-secret")

	// Control endpoints require bearer token when configured.
	unauth := httptest.NewRecorder()
	handler.ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "/v1/voice/my-phone?tenant=tenant-a&member=alice", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /v1/voice/my-phone got %d, want 401", unauth.Code)
	}

	// Switch Alice's default preference to "shared" via HTTP control API.
	body, _ := json.Marshal(map[string]any{"tenant": "tenant-a", "member": "alice", "mode": "shared"})
	req := httptest.NewRequest(http.MethodPut, "/v1/voice/my-phone/preference", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer ctrl-secret")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT preference got %d: %s", rec.Code, rec.Body.String())
	}

	routes, err := dir.OutboundRoutes("tenant-a", "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0].Line.ID != "line-shared" {
		t.Fatalf("shared preference returned %+v, want only line-shared", routes)
	}

	// Bob cannot set default preference to Alice's personal line.
	if err := dir.SetMemberPreference("tenant-a", "bob", OutboundPreference{Mode: PreferenceLine, LineID: "line-personal"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bob locking alice's line got %v, want ErrForbidden", err)
	}
}
