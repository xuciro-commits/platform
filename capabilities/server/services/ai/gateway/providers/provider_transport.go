package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"platformserver/platform"
	"time"
)

type Client struct {
	HTTP interface {
		Do(*http.Request) (*http.Response, error)
	}
	Credential func(platform.AIProvider) ([]byte, error)
}

func (c Client) Request(pv platform.AIProvider, method, path string, body []byte, timeout time.Duration) (int, []byte, *platform.AIError) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	resp, failure := c.Send(ctx, pv, method, path, body)
	if failure != nil {
		return 0, nil, failure
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp.StatusCode, answer, nil
}

func (c Client) Send(ctx context.Context, pv platform.AIProvider, method, path string, body []byte) (*http.Response, *platform.AIError) {
	req, _ := http.NewRequestWithContext(ctx, method, pv.BaseURL+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if pv.Secret != "" {
		key, err := c.Credential(pv)
		if err != nil {
			return nil, &platform.AIError{Detail: err.Error()}
		}
		req.Header.Set("Authorization", "Bearer "+string(key))
	}
	if pv.Vendor == "openrouter" {
		req.Header.Set("X-Title", "Platform")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &platform.AIError{Detail: "no answer: " + err.Error()}
	}
	return resp, nil
}

func (c Client) Models(pv platform.AIProvider) ([]json.RawMessage, *platform.AIError) {
	if pv.Wire == "anthropic" {
		return c.anthropicModels(pv)
	}
	entries := []json.RawMessage{}
	path, seen := "/models", map[string]bool{}
	for {
		status, raw, failure := c.Request(pv, http.MethodGet, path, nil, 30*time.Second)
		if failure != nil {
			return nil, failure
		}
		var page struct {
			Data    []json.RawMessage `json:"data"`
			HasMore bool              `json:"has_more"`
			LastID  string            `json:"last_id"`
		}
		if status >= 300 || json.Unmarshal(raw, &page) != nil {
			return nil, &platform.AIError{Status: status, Detail: fmt.Sprintf("catalog: %s", raw[:min(len(raw), 200)])}
		}
		entries = append(entries, page.Data...)
		if !page.HasMore {
			return entries, nil
		}
		if page.LastID == "" || seen[page.LastID] {
			return nil, &platform.AIError{Status: 502, Detail: "The provider returned an invalid catalog cursor"}
		}
		seen[page.LastID] = true
		path = "/models?after_id=" + url.QueryEscape(page.LastID)
	}
}

func (c Client) Embeddings(pv platform.AIProvider, model string, input []string) (int, []byte, *platform.AIError) {
	body, _ := json.Marshal(map[string]any{"model": model, "input": input})
	return c.Request(pv, http.MethodPost, "/embeddings", body, aiTimeout)
}

// Transcribe sends an audio file to an OpenAI-compatible /audio/transcriptions endpoint.
func (c Client) Transcribe(pv platform.AIProvider, model, filename string, audio []byte, language string) (int, []byte, *platform.AIError) {
	if filename == "" {
		filename = "audio.wav"
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return 0, nil, &platform.AIError{Detail: err.Error()}
	}
	if _, err := part.Write(audio); err != nil {
		return 0, nil, &platform.AIError{Detail: err.Error()}
	}
	if model != "" {
		_ = mw.WriteField("model", model)
	}
	_ = mw.WriteField("response_format", "verbose_json")
	if language != "" {
		_ = mw.WriteField("language", language)
	}
	if err := mw.Close(); err != nil {
		return 0, nil, &platform.AIError{Detail: err.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), aiTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pv.BaseURL+"/audio/transcriptions", &body)
	if err != nil {
		return 0, nil, &platform.AIError{Detail: err.Error()}
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if pv.Secret != "" {
		key, err := c.Credential(pv)
		if err != nil {
			return 0, nil, &platform.AIError{Detail: err.Error()}
		}
		req.Header.Set("Authorization", "Bearer "+string(key))
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, &platform.AIError{Detail: "no answer: " + err.Error()}
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp.StatusCode, answer, nil
}

// SynthesizeSpeech sends text to an OpenAI-compatible /audio/speech endpoint and returns raw audio bytes.
func (c Client) SynthesizeSpeech(pv platform.AIProvider, model, input, voice, responseFormat string, speed float64, sampleRate int) (int, []byte, *platform.AIError) {
	payload := map[string]any{
		"model": model,
		"input": input,
	}
	if voice != "" {
		payload["voice"] = voice
	} else {
		payload["voice"] = "alloy"
	}
	if responseFormat != "" {
		payload["response_format"] = responseFormat
	} else {
		payload["response_format"] = "wav"
	}
	if speed > 0 {
		payload["speed"] = speed
	}
	if sampleRate > 0 {
		payload["sample_rate"] = sampleRate
	}
	body, _ := json.Marshal(payload)
	return c.Request(pv, http.MethodPost, "/audio/speech", body, aiTimeout)
}
