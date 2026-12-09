package work

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var voiceHTTPClient = &http.Client{Timeout: 10 * time.Second}
var voiceSSEClient = &http.Client{}

// VoiceHTTP proxies authenticated member requests under /v1/voice/* to the
// configured voice-gateway control endpoint, injecting trusted tenant, member,
// and admin claims from the platform session.
func VoiceHTTP(w http.ResponseWriter, r *http.Request, tenant, member string, isAdmin bool) {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("PLATFORM_VOICE_GATEWAY_URL")), "/")
	token := strings.TrimSpace(os.Getenv("PLATFORM_VOICE_CONTROL_TOKEN"))
	sub := strings.TrimPrefix(r.URL.Path, "/v1/voice")

	if base == "" {
		if r.Method == http.MethodGet && sub == "/my-phone" {
			writeVoiceJSON(w, http.StatusOK, map[string]any{
				"configured": false,
				"preference": map[string]any{"mode": "auto"},
				"devices":    []any{},
				"lines":      []any{},
			})
			return
		}
		writeVoiceJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "Voice gateway is not configured on this workspace.",
		})
		return
	}

	var targetURL string
	var bodyBytes []byte
	var err error

	switch {
	case r.Method == http.MethodGet && sub == "/my-phone":
		q := url.Values{"tenant": {tenant}, "member": {member}}
		targetURL = base + "/v1/voice/my-phone?" + q.Encode()

	case r.Method == http.MethodPut && sub == "/my-phone/preference":
		var in struct {
			Mode   string `json:"mode"`
			LineID string `json:"lineId,omitempty"`
		}
		if err = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
			writeVoiceJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		bodyBytes, _ = json.Marshal(map[string]any{
			"tenant": tenant,
			"member": member,
			"mode":   strings.TrimSpace(in.Mode),
			"lineId": strings.TrimSpace(in.LineID),
		})
		targetURL = base + "/v1/voice/my-phone/preference"

	case r.Method == http.MethodPost && sub == "/pairings":
		var in struct {
			TTLSeconds int `json:"ttlSeconds,omitempty"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in)
		bodyBytes, _ = json.Marshal(map[string]any{
			"tenant":     tenant,
			"member":     member,
			"ttlSeconds": in.TTLSeconds,
		})
		targetURL = base + "/v1/voice/pairings"

	case r.Method == http.MethodGet && sub == "/missed":
		q := url.Values{"tenant": {tenant}, "member": {member}}
		targetURL = base + "/v1/voice/missed?" + q.Encode()

	case r.Method == http.MethodPost && strings.HasPrefix(sub, "/missed/"):
		rest := strings.TrimPrefix(sub, "/missed/")
		id, action, ok := strings.Cut(rest, "/")
		if !ok || action != "dismiss" || id == "" {
			http.NotFound(w, r)
			return
		}
		q := url.Values{"tenant": {tenant}, "member": {member}}
		targetURL = base + "/v1/voice/missed/" + url.PathEscape(id) + "/dismiss?" + q.Encode()

	case r.Method == http.MethodGet && strings.HasPrefix(sub, "/calls/"):
		rest := strings.TrimPrefix(sub, "/calls/")
		callID, action, ok := strings.Cut(rest, "/")
		if !ok || callID == "" {
			http.NotFound(w, r)
			return
		}
		if action == "captions" {
			proxyVoiceSSE(w, r, base+"/v1/voice/calls/"+url.PathEscape(callID)+"/captions", token)
			return
		}
		if action != "intelligence" {
			http.NotFound(w, r)
			return
		}
		targetURL = base + "/v1/voice/calls/" + url.PathEscape(callID) + "/intelligence"

	case strings.HasPrefix(sub, "/devices/"):
		rest := strings.TrimPrefix(sub, "/devices/")
		deviceID, action, hasAction := strings.Cut(rest, "/")
		if deviceID == "" {
			http.NotFound(w, r)
			return
		}
		q := url.Values{"tenant": {tenant}, "member": {member}}
		if isAdmin {
			q.Set("admin", "1")
		}
		if r.Method == http.MethodDelete && !hasAction {
			targetURL = base + "/v1/voice/devices/" + url.PathEscape(deviceID) + "?" + q.Encode()
		} else if r.Method == http.MethodPost && action == "rotate" {
			targetURL = base + "/v1/voice/devices/" + url.PathEscape(deviceID) + "/rotate?" + q.Encode()
		} else {
			http.NotFound(w, r)
			return
		}

	default:
		http.NotFound(w, r)
		return
	}

	var reader io.Reader
	if len(bodyBytes) > 0 {
		reader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, targetURL, reader)
	if err != nil {
		writeVoiceJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if len(bodyBytes) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := voiceHTTPClient.Do(req)
	if err != nil {
		writeVoiceJSON(w, http.StatusBadGateway, map[string]string{"error": "Voice gateway is unreachable."})
		return
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if ct := res.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(res.StatusCode)
	_, _ = w.Write(raw)
}

func writeVoiceJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func proxyVoiceSSE(w http.ResponseWriter, r *http.Request, targetURL, token string) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		writeVoiceJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	req.Header.Set("Accept", "text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := voiceSSEClient.Do(req)
	if err != nil {
		writeVoiceJSON(w, http.StatusBadGateway, map[string]string{"error": "Voice gateway is unreachable."})
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(res.StatusCode)
		_, _ = w.Write(raw)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}
	buf := make([]byte, 4096)
	for {
		n, readErr := res.Body.Read(buf)
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if readErr != nil {
			return
		}
	}
}
