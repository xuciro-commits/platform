package gateway

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
)

const (
	transcribeMaxBytes = 32 << 20
	speakMaxBytes      = 1 << 20
)

type VoiceConfig struct {
	LiveASRModel  string `json:"liveAsrModel"`
	PostASRModel  string `json:"postAsrModel"`
	TTSModel      string `json:"ttsModel"`
	SummaryModel  string `json:"summaryModel"`
	SummaryPrompt string `json:"summaryPrompt"`
}

type SpeakRequest struct {
	Model          string  `json:"model,omitempty"`
	Input          string  `json:"input"`
	Voice          string  `json:"voice,omitempty"`
	ResponseFormat string  `json:"responseFormat,omitempty"`
	Speed          float64 `json:"speed,omitempty"`
	SampleRate     int     `json:"sampleRate,omitempty"`
}

func (r Runtime) withRead(fn func(Runtime) *platform.Error) *platform.Error {
	if r.Read != nil {
		return r.Read(fn)
	}
	return fn(r)
}

func voiceConfigFrom(current Runtime) VoiceConfig {
	get := func(app, key string) string {
		if current.Settings == nil {
			return ""
		}
		return strings.TrimSpace(current.Settings(app, key))
	}
	live := get(protocol.AIApp, protocol.AISettingVoiceLiveASRModel)
	post := get(protocol.AIApp, protocol.AISettingVoicePostASRModel)
	if post == "" {
		post = live
	}
	tts := get(protocol.AIApp, protocol.AISettingVoiceTTSModel)
	summary := get(protocol.AIApp, protocol.AISettingVoiceSummaryModel)
	if summary == "" {
		summary = get(protocol.AIApp, protocol.AISettingAppModel)
	}
	prompt := get(protocol.AIApp, protocol.AISettingVoiceSummaryPrompt)
	if prompt == "" {
		prompt = protocol.DefaultVoiceSummaryPrompt
	}
	return VoiceConfig{
		LiveASRModel:  live,
		PostASRModel:  post,
		TTSModel:      tts,
		SummaryModel:  summary,
		SummaryPrompt: prompt,
	}
}

func (r Runtime) VoiceConfig() VoiceConfig {
	var cfg VoiceConfig
	_ = r.withRead(func(current Runtime) *platform.Error {
		cfg = voiceConfigFrom(current)
		return nil
	})
	return cfg
}

func (r Runtime) TranscribeAudio(m platform.Member, purpose, modelOverride, filename string, audio []byte, language string, now time.Time) ([]byte, *platform.Error, *platform.AIError) {
	var (
		model platform.AIModel
		pv    platform.AIProvider
	)
	if refusal := r.withRead(func(current Runtime) *platform.Error {
		if current.Suspended != nil && current.Suspended(protocol.AIApp) {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The AI service is suspended")
		}
		if current.Models == nil {
			return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		name := strings.TrimSpace(modelOverride)
		if name == "" {
			cfg := voiceConfigFrom(current)
			if strings.EqualFold(strings.TrimSpace(purpose), "live") {
				name = cfg.LiveASRModel
			} else {
				name = cfg.PostASRModel
			}
		}
		if name == "" {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "No voice transcription model is configured in AI settings")
		}
		var err *platform.Error
		model, pv, err = current.Models.Callable(m, name)
		if err != nil {
			return err
		}
		if current.ModelAllowed != nil {
			if err := current.ModelAllowed(m, model.Name()); err != nil {
				return err
			}
		}
		if pv.Wire == "anthropic" {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "This provider does not support audio transcription")
		}
		return nil
	}); refusal != nil {
		return nil, refusal, nil
	}
	if !r.Available(pv.ID, now, false) || !r.Available(pv.ID, now, true) {
		return nil, nil, &platform.AIError{Status: http.StatusServiceUnavailable, Detail: fmt.Sprintf("the provider %s failed repeatedly; transcription waits", pv.ID)}
	}
	started := time.Now()
	dispatched := false
	status, answer, failure := r.Provider(pv, func() { dispatched = true }).Transcribe(pv, model.Model, filename, audio, language)
	r.Report(pv.ID, failure == nil && status < 500 && status != http.StatusTooManyRequests, now)
	if !dispatched {
		if failure != nil {
			return nil, nil, failure
		}
		return nil, nil, &platform.AIError{Status: http.StatusBadGateway, Detail: "The transcription call was not dispatched"}
	}
	u := platform.AIUsage{
		Call:            "transcribe:" + rand.Text(),
		At:              now,
		Member:          m.ID,
		Model:           model.Name(),
		Millis:          time.Since(started).Milliseconds(),
		Input:           max(1, len(audio)/1600),
		TokensEstimated: true,
		Outcome:         "ok",
	}
	if failure != nil {
		u.Outcome = failure.Detail
	} else if status/100 != 2 {
		u.Outcome = fmt.Sprintf("HTTP %d: transcription failed", status)
		failure = &platform.AIError{Status: status, Detail: strings.TrimSpace(string(answer))}
	}
	if r.Meter != nil {
		_ = r.Meter(m, u)
	}
	if failure != nil {
		return nil, nil, failure
	}
	return answer, nil, nil
}

func (r Runtime) SynthesizeSpeech(m platform.Member, req SpeakRequest, now time.Time) ([]byte, string, *platform.Error, *platform.AIError) {
	text := strings.TrimSpace(req.Input)
	if text == "" {
		return nil, "", platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "Speech input text is required"), nil
	}
	var (
		model platform.AIModel
		pv    platform.AIProvider
	)
	if refusal := r.withRead(func(current Runtime) *platform.Error {
		if current.Suspended != nil && current.Suspended(protocol.AIApp) {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_POLICY_DENIED, "The AI service is suspended")
		}
		if current.Models == nil {
			return &platform.Error{Code: pb.ErrorCode_ERROR_CODE_NOT_FOUND}
		}
		name := strings.TrimSpace(req.Model)
		if name == "" {
			name = voiceConfigFrom(current).TTSModel
		}
		if name == "" {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "No speech synthesis model is configured in AI settings")
		}
		var err *platform.Error
		model, pv, err = current.Models.Callable(m, name)
		if err != nil {
			return err
		}
		if current.ModelAllowed != nil {
			if err := current.ModelAllowed(m, model.Name()); err != nil {
				return err
			}
		}
		if pv.Wire == "anthropic" {
			return platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "This provider does not support speech synthesis")
		}
		return nil
	}); refusal != nil {
		return nil, "", refusal, nil
	}
	if !r.Available(pv.ID, now, false) || !r.Available(pv.ID, now, true) {
		return nil, "", nil, &platform.AIError{Status: http.StatusServiceUnavailable, Detail: fmt.Sprintf("the provider %s failed repeatedly; speech synthesis waits", pv.ID)}
	}
	format := strings.ToLower(strings.TrimSpace(req.ResponseFormat))
	if format == "" {
		format = "wav"
	}
	started := time.Now()
	dispatched := false
	status, audio, failure := r.Provider(pv, func() { dispatched = true }).SynthesizeSpeech(pv, model.Model, text, strings.TrimSpace(req.Voice), format, req.Speed, req.SampleRate)
	r.Report(pv.ID, failure == nil && status < 500 && status != http.StatusTooManyRequests, now)
	if !dispatched {
		if failure != nil {
			return nil, "", nil, failure
		}
		return nil, "", nil, &platform.AIError{Status: http.StatusBadGateway, Detail: "The speech synthesis call was not dispatched"}
	}
	u := platform.AIUsage{
		Call:            "speak:" + rand.Text(),
		At:              now,
		Member:          m.ID,
		Model:           model.Name(),
		Millis:          time.Since(started).Milliseconds(),
		Input:           max(1, len([]rune(text))),
		Output:          max(1, len(audio)/1600),
		TokensEstimated: true,
		Outcome:         "ok",
	}
	if failure != nil {
		u.Outcome = failure.Detail
	} else if status/100 != 2 {
		u.Outcome = fmt.Sprintf("HTTP %d: speech synthesis failed", status)
		failure = &platform.AIError{Status: status, Detail: strings.TrimSpace(string(audio))}
	}
	if r.Meter != nil {
		_ = r.Meter(m, u)
	}
	if failure != nil {
		return nil, "", nil, failure
	}
	contentType := "audio/wav"
	if format == "pcm" {
		contentType = "audio/pcm"
	} else if format == "mp3" {
		contentType = "audio/mpeg"
	}
	return audio, contentType, nil, nil
}

func (r Runtime) ServeTranscribe(w http.ResponseWriter, req *http.Request, m platform.Member, now time.Time, say func(string) string, said func(*platform.Error) *platform.Error, reply func(http.ResponseWriter, *platform.Error), writeJSON func(http.ResponseWriter, int, any)) {
	TranscribeEndpoint{
		Say: say, Said: said, Reply: reply, JSON: writeJSON,
		Transcribe: func(purpose, model, filename string, audio []byte, language string) ([]byte, *platform.Error, *platform.AIError) {
			return r.TranscribeAudio(m, purpose, model, filename, audio, language, now)
		},
	}.Serve(w, req)
}

func (r Runtime) ServeSpeak(w http.ResponseWriter, req *http.Request, m platform.Member, now time.Time, say func(string) string, said func(*platform.Error) *platform.Error, reply func(http.ResponseWriter, *platform.Error), writeJSON func(http.ResponseWriter, int, any)) {
	var body SpeakRequest
	if json.NewDecoder(http.MaxBytesReader(w, req.Body, speakMaxBytes)).Decode(&body) != nil {
		reply(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT})
		return
	}
	audio, contentType, refusal, failure := r.SynthesizeSpeech(m, body, now)
	switch {
	case refusal != nil:
		reply(w, said(refusal))
	case failure != nil:
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"code": "PROVIDER_ERROR", "status": failure.Status, "detail": say(failure.Detail)}})
	default:
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(audio)
	}
}

func ServeProviderModels(w http.ResponseWriter, models []protocol.CatalogModel, err *platform.Error, failure *platform.AIError, say func(string) string, reply func(http.ResponseWriter, *platform.Error), writeJSON func(http.ResponseWriter, int, any)) {
	switch {
	case err != nil:
		reply(w, err)
	case failure != nil:
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"code": "PROVIDER_ERROR", "status": failure.Status, "detail": say(failure.Detail)}})
	default:
		writeJSON(w, http.StatusOK, models)
	}
}

type TranscribeEndpoint struct {
	Transcribe func(purpose, model, filename string, audio []byte, language string) ([]byte, *platform.Error, *platform.AIError)
	Say        func(string) string
	Said       func(*platform.Error) *platform.Error
	Reply      func(http.ResponseWriter, *platform.Error)
	JSON       func(http.ResponseWriter, int, any)
}

func (e TranscribeEndpoint) Serve(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, transcribeMaxBytes)
	if err := r.ParseMultipartForm(transcribeMaxBytes); err != nil {
		e.Reply(w, &platform.Error{Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT})
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		e.Reply(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "An audio file is required"))
		return
	}
	defer f.Close()
	audio, err := io.ReadAll(io.LimitReader(f, transcribeMaxBytes))
	if err != nil || len(audio) == 0 {
		e.Reply(w, platform.Refuse(pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "The audio file is empty"))
		return
	}
	filename := "audio.wav"
	if hdr != nil && strings.TrimSpace(hdr.Filename) != "" {
		filename = hdr.Filename
	}
	raw, refusal, failure := e.Transcribe(
		r.FormValue("purpose"),
		r.FormValue("model"),
		filename,
		audio,
		r.FormValue("language"),
	)
	switch {
	case refusal != nil:
		e.Reply(w, e.Said(refusal))
	case failure != nil:
		e.JSON(w, http.StatusBadGateway, map[string]any{"error": map[string]any{"code": "PROVIDER_ERROR", "status": failure.Status, "detail": e.Say(failure.Detail)}})
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	}
}
