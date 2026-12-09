package providers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"platformserver/platform"
	"testing"
)

func TestOpenAIProviderTranscribeAudio(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.FormValue("model") != "sensevoice-small" || r.FormValue("language") != "zh" {
			http.Error(w, "bad form fields", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "sensevoice-small", "text": "测试转写成功"})
	}))
	defer srv.Close()

	client := Client{HTTP: srv.Client()}
	pv := platform.AIProvider{ID: "macserver-asr", BaseURL: srv.URL + "/v1", Wire: "openai"}
	status, raw, failure := client.Transcribe(pv, "sensevoice-small", "call.wav", []byte("RIFFdata"), "zh")
	if failure != nil || status != http.StatusOK {
		t.Fatalf("Transcribe failed: status=%d failure=%+v", status, failure)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Text != "测试转写成功" {
		t.Fatalf("unexpected transcribe answer: %s", string(raw))
	}
}
