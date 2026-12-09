package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"platformvoice/transcribe"
)

func TestP2MissedCallPrivacyIsolationAndIntelligenceHTTP(t *testing.T) {
	store := NewIntelligenceStore()
	store.RecordMissed(MissedCall{
		ID:            "rec-1",
		Tenant:        "t1",
		CallID:        "sip-call-1",
		Number:        "13800138000",
		LineID:        "line-alice",
		Scope:         ScopePersonal,
		TargetMembers: []string{"alice"},
		Reason:        "unanswered",
		OccurredAt:    time.Now().UTC(),
	})
	store.SaveIntelligence(transcribe.Intelligence{
		CallID:      "rec-2",
		GeneratedAt: time.Now().UTC(),
		Transcript:  transcribe.Transcript{Model: "sensevoice-small", Text: "[员工] 你好\n[对方] 明天签合同"},
		Summary:     &transcribe.Summary{Model: "workbuddy/deepseek-v4.1-flash", Summary: "约定明天签合同", FollowUpNeeded: true},
	})

	dir, err := NewDirectory(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	gw, err := New(Config{Realm: "test.local"}, func(*Call) {})
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()
	pm := NewPairingManager(gw, dir, "127.0.0.1:5060", "udp")
	h := ControlHandlerWithIntelligence(gw, dir, pm, store, "secret-token")

	// Bob must NOT see Alice's personal missed call.
	req := httptest.NewRequest(http.MethodGet, "/v1/voice/missed?tenant=t1&member=bob", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var bobResp struct {
		Items []MissedCall `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &bobResp)
	if len(bobResp.Items) != 0 {
		t.Fatalf("privacy leak: bob saw %d missed calls", len(bobResp.Items))
	}

	// Bob cannot dismiss Alice's missed call.
	req = httptest.NewRequest(http.MethodPost, "/v1/voice/missed/rec-1/dismiss?tenant=t1&member=bob", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bob dismissing alice's missed call, got %d", w.Code)
	}

	// Alice sees and dismisses her missed call.
	req = httptest.NewRequest(http.MethodGet, "/v1/voice/missed?tenant=t1&member=alice", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var aliceResp struct {
		Items []MissedCall `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &aliceResp)
	if len(aliceResp.Items) != 1 || aliceResp.Items[0].Number != "13800138000" {
		t.Fatalf("alice expected 1 missed call, got %+v", aliceResp.Items)
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/voice/missed/rec-1/dismiss?tenant=t1&member=alice", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 dismissing missed call, got %d", w.Code)
	}

	// Call intelligence endpoint returns transcript + DeepSeek summary.
	req = httptest.NewRequest(http.MethodGet, "/v1/voice/calls/rec-2/intelligence", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for intelligence, got %d", w.Code)
	}
	var got transcribe.Intelligence
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if got.Summary == nil || got.Summary.Model != "workbuddy/deepseek-v4.1-flash" {
		t.Fatalf("unexpected intelligence payload: %+v", got)
	}
}
