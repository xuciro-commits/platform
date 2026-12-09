package work

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVoiceHTTPUnconfiguredReturnsGracefulDefault(t *testing.T) {
	t.Setenv("PLATFORM_VOICE_GATEWAY_URL", "")
	rec := httptest.NewRecorder()
	VoiceHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/voice/my-phone", nil), "tenant-a", "alice", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200", rec.Code)
	}
	var got struct {
		Configured bool `json:"configured"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Configured {
		t.Fatalf("unexpected unconfigured body: %s", rec.Body.String())
	}
}

func TestVoiceHTTPInjectsTrustedTenantMemberAndToken(t *testing.T) {
	var seenAuth, seenTenant, seenMember, seenMode string
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		if r.Method == http.MethodPut && r.URL.Path == "/v1/voice/my-phone/preference" {
			var body struct {
				Tenant string `json:"tenant"`
				Member string `json:"member"`
				Mode   string `json:"mode"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			seenTenant, seenMember, seenMode = body.Tenant, body.Member, body.Mode
			writeVoiceJSON(w, http.StatusOK, map[string]any{"configured": true, "preference": map[string]string{"mode": body.Mode}})
			return
		}
		http.NotFound(w, r)
	}))
	defer gw.Close()

	t.Setenv("PLATFORM_VOICE_GATEWAY_URL", gw.URL)
	t.Setenv("PLATFORM_VOICE_CONTROL_TOKEN", "top-secret")

	// Spoofed tenant/member in client payload must be ignored in favor of session identity.
	req := httptest.NewRequest(http.MethodPut, "/v1/voice/my-phone/preference",
		bytes.NewBufferString(`{"tenant":"evil","member":"boss","mode":"shared"}`))
	rec := httptest.NewRecorder()
	VoiceHTTP(rec, req, "tenant-real", "alice", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if seenAuth != "Bearer top-secret" || seenTenant != "tenant-real" || seenMember != "alice" || seenMode != "shared" {
		t.Fatalf("forwarded auth=%q tenant=%q member=%q mode=%q", seenAuth, seenTenant, seenMember, seenMode)
	}
}
