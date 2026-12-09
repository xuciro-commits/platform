package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"platformvoice/transcribe"
)

func TestP2bCaptionHubSSEHistoryAndLiveDelivery(t *testing.T) {
	store := NewIntelligenceStore()
	// Publish one historical caption before subscriber connects.
	store.Captions.Publish(CaptionEvent{
		CallID:  "call-live-1",
		Speaker: "员工",
		Start:   0.2,
		End:     2.1,
		Text:    "您好，这里是星河科技。",
		Model:   "sensevoice-small",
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
	srv := httptest.NewServer(ControlHandlerWithIntelligence(gw, dir, pm, store, "secret-token"))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/v1/voice/calls/call-live-1/captions", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret-token")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("SSE request failed: %v", err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	// Publish a second live caption after SSE connection is established.
	go func() {
		time.Sleep(80 * time.Millisecond)
		store.Captions.Publish(CaptionEvent{
			CallID:  "call-live-1",
			Speaker: "对方",
			Start:   2.5,
			End:     4.0,
			Text:    "收到，明天上午签合同。",
			Model:   "sensevoice-small",
		})
	}()

	var received []CaptionEvent
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			var evt CaptionEvent
			if err := json.Unmarshal([]byte(data), &evt); err == nil {
				received = append(received, evt)
				if len(received) == 2 {
					cancel()
					break
				}
			}
		}
	}
	if len(received) != 2 {
		t.Fatalf("expected 2 SSE caption events (1 replay + 1 live), got %d", len(received))
	}
	if received[0].Speaker != "员工" || received[1].Speaker != "对方" {
		t.Fatalf("unexpected speaker order: %+v", received)
	}

	// Also verify newLiveCaptionStreamer end-to-end with mock ASR.
	asr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "sensevoice-small", "elapsed_ms": 48, "text": "报价单已发"})
	}))
	defer asr.Close()
	pipe := transcribe.NewPipeline(transcribe.Config{ASRBaseURL: asr.URL + "/v1", ASRModel: "sensevoice-small"})
	st := newLiveCaptionStreamer("call-live-2", store.Captions, pipe, nil)
	loud := make([]byte, 160)
	for i := 0; i < 25; i++ {
		st.WriteBrowser(loud)
	}
	st.Close()
	hist := store.Captions.History("call-live-2")
	if len(hist) != 1 || hist[0].Speaker != "员工" || hist[0].Text != "报价单已发" {
		t.Fatalf("expected live streamed caption in hub, got %+v", hist)
	}
}
