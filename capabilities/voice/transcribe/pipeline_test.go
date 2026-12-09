package transcribe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPipelineTranscribeAndSummarize(t *testing.T) {
	asr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if got := r.FormValue("model"); got != "sensevoice-small" {
			t.Errorf("unexpected model: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":      "sensevoice-small",
			"duration":   12.5,
			"elapsed_ms": 180,
			"text":       "[员工] 您好，报价单已发您邮箱。\n[对方] 收到，明天上午十点前回复。",
			"segments": []map[string]any{
				{"speaker": "员工", "start": 0.0, "end": 4.2, "text": "您好，报价单已发您邮箱。"},
				{"speaker": "对方", "start": 5.0, "end": 9.8, "text": "收到，明天上午十点前回复。"},
			},
		})
	}))
	defer asr.Close()

	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer magpie" {
			t.Errorf("unexpected auth header: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "workbuddy/deepseek-v4.1-flash",
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": `{"summary":"员工已发送报价单，对方确认明天上午十点前反馈。","keyPoints":["已发送报价单"],"actionItems":[{"owner":"对方","task":"确认报价并回复","due":"明天上午十点前"}],"sentiment":"positive","followUpNeeded":true}`,
					},
				},
			},
		})
	}))
	defer llm.Close()

	wav := filepath.Join(t.TempDir(), "test.wav")
	if err := os.WriteFile(wav, []byte("RIFFfake"), 0o600); err != nil {
		t.Fatal(err)
	}
	pipe := NewPipeline(Config{
		ASRBaseURL: asr.URL + "/v1",
		ASRModel:   "sensevoice-small",
		LLMBaseURL: llm.URL + "/v1",
		LLMAPIKey:  "magpie",
		LLMModel:   "workbuddy/deepseek-v4.1-flash",
	})
	intel, err := pipe.Process(context.Background(), wav, CallMeta{CallID: "call-42", Direction: "outbound", Number: "13800138000", Seconds: 13})
	if err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if !strings.Contains(intel.Transcript.Text, "报价单") || len(intel.Transcript.Segments) != 2 {
		t.Fatalf("unexpected transcript: %+v", intel.Transcript)
	}
	if intel.Summary == nil || !intel.Summary.FollowUpNeeded || len(intel.Summary.ActionItems) != 1 {
		t.Fatalf("unexpected summary: %+v", intel.Summary)
	}
}

func TestPipelinePlatformSummarize(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/ai/voice-config":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"liveAsrModel":  "macserver-asr/sensevoice-small",
				"postAsrModel":  "macserver-asr/sensevoice-small",
				"summaryModel":  "magpie/workbuddy/deepseek-v4.1-flash",
				"summaryPrompt": "总结通话并输出 JSON",
			})
		case "/v1/ai/chat":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"content": `{"summary":"员工回访客户大模型使用体验。","keyPoints":["客户反馈智能性有待提升"],"actionItems":[{"owner":"员工","task":"同步产品团队评估需求","due":"本周五"}],"sentiment":"neutral","followUpNeeded":true}`,
				"usage":   map[string]any{"model": "magpie/workbuddy/deepseek-v4.1-flash"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	pipe := NewPipeline(Config{
		PlatformBaseURL: srv.URL,
		PlatformTenant:  "acceptance",
		PlatformToken:   func() (string, error) { return "admin", nil },
	})
	sum, err := pipe.Summarize(context.Background(), "[员工] 您好，回访一下模型使用体验。", CallMeta{CallID: "CALL-2", Direction: "outbound", Number: "13800000000", Seconds: 60})
	if err != nil {
		t.Fatalf("Summarize failed: %v", err)
	}
	if sum.Summary != "员工回访客户大模型使用体验。" || len(sum.KeyPoints) != 1 || len(sum.ActionItems) != 1 {
		t.Fatalf("unexpected platform summary: %+v", sum)
	}
	if sum.Model != "magpie/workbuddy/deepseek-v4.1-flash" {
		t.Fatalf("unexpected model: %q", sum.Model)
	}
}
