package gateway

import (
	"encoding/json"
	"net/http"
	pb "platformkernel/gen/platform/kernel/v1alpha1"
	"platformserver/kernel/protocol"
	"platformserver/platform"
	"slices"
	"strings"
	"time"
)

type slotSpec struct {
	slot        string
	layer       string
	app         string
	setting     string
	title       string
	description string
	policy      string
	modality    string
}

var routingSlotSpecs = []slotSpec{
	{
		slot:        "voice-live-asr",
		layer:       "L0",
		app:         protocol.AIApp,
		setting:     protocol.AISettingVoiceLiveASRModel,
		title:       "Live speech recognition",
		description: "Low-latency streaming audio-to-text for live captions and L0 turn detection.",
		policy:      "audio → text · streaming",
		modality:    "audio-in",
	},
	{
		slot:        "voice-tts",
		layer:       "L0",
		app:         protocol.AIApp,
		setting:     protocol.AISettingVoiceTTSModel,
		title:       "Live speech synthesis",
		description: "Low-latency text-to-speech when AI controls the spoken dialogue.",
		policy:      "text → audio · interruptible",
		modality:    "audio-out",
	},
	{
		slot:        "conversation-router",
		layer:       "L1",
		app:         protocol.AIApp,
		setting:     protocol.AISettingConversationRouterModel,
		title:       "Real-time intent gatekeeper",
		description: "Decides within milliseconds whether to ignore small talk, prefetch data, cancel stale tasks, or hand off.",
		policy:      "thinking: disabled · maxTokens ≤ 384",
		modality:    "text",
	},
	{
		slot:        "generation",
		layer:       "L2",
		app:         protocol.AIApp,
		setting:     protocol.AISettingAppModel,
		title:       "Unified business execution brain",
		description: "Plans tool calls, queries records under dual-principal RBAC, and prepares gated write confirmations.",
		policy:      "tools · RBAC · version-locked drafts",
		modality:    "text",
	},
	{
		slot:        "fallback",
		layer:       "L2",
		app:         protocol.AIApp,
		setting:     protocol.AISettingFallbackModel,
		title:       "Automatic failover backup",
		description: "Seamlessly takes over when the primary provider trips its circuit breaker or returns a 5xx error.",
		policy:      "auto-failover on 5xx / breaker",
		modality:    "text",
	},
	{
		slot:        "voice-post-asr",
		layer:       "L3",
		app:         protocol.AIApp,
		setting:     protocol.AISettingVoicePostASRModel,
		title:       "Post-session full transcription",
		description: "Dual-channel high-accuracy audio transcription after hangup.",
		policy:      "stereo diarization · inherits L0 if unset",
		modality:    "audio-in",
	},
	{
		slot:        "voice-summary",
		layer:       "L3",
		app:         protocol.AIApp,
		setting:     protocol.AISettingVoiceSummaryModel,
		title:       "Post-session proofreading & summary",
		description: "Proofreads ASR errors across full context and extracts structured summary and action items.",
		policy:      "maxTokens ≤ 8192 · dual-output",
		modality:    "text",
	},
}

func modelMatchesModality(m platform.AIModel, modality string) bool {
	c := m.Capabilities
	if c == nil {
		return modality == "text"
	}
	isAudioIn := slices.Contains(c.InputModalities, "audio") || slices.Contains(c.Purposes, "transcription")
	isAudioOut := slices.Contains(c.OutputModalities, "audio") || slices.Contains(c.Purposes, "tts")
	isEmbed := slices.Contains(c.Purposes, "embedding")
	switch modality {
	case "audio-in":
		return isAudioIn
	case "audio-out":
		return isAudioOut
	default:
		return !isAudioIn && !isAudioOut && !isEmbed
	}
}

func (r Runtime) RoutingMatrix(now time.Time, say func(string) string) protocol.AIRoutingMatrix {
	var models []platform.AIModel
	settingMap := map[string]string{}
	_ = r.Read(func(current Runtime) *platform.Error {
		if current.Models != nil {
			models = current.Models.AllModels()
		}
		if current.Settings != nil {
			for _, sp := range routingSlotSpecs {
				settingMap[sp.app+"/"+sp.setting] = strings.TrimSpace(current.Settings(sp.app, sp.setting))
			}
			settingMap[protocol.AgentApp+"/"+protocol.SettingAgentModel] = strings.TrimSpace(current.Settings(protocol.AgentApp, protocol.SettingAgentModel))
		}
		return nil
	})
	slices.SortFunc(models, func(a, b platform.AIModel) int { return strings.Compare(a.Name(), b.Name()) })
	if say == nil {
		say = func(s string) string { return s }
	}
	appDefault := settingMap[protocol.AIApp+"/"+protocol.AISettingAppModel]
	liveASR := settingMap[protocol.AIApp+"/"+protocol.AISettingVoiceLiveASRModel]
	fallback := settingMap[protocol.AIApp+"/"+protocol.AISettingFallbackModel]

	slots := make([]protocol.AIRoutingSlot, 0, len(routingSlotSpecs))
	for _, sp := range routingSlotSpecs {
		configured := settingMap[sp.app+"/"+sp.setting]
		effective := configured
		inherited := false
		if effective == "" {
			switch sp.slot {
			case "conversation-router", "voice-summary":
				if appDefault != "" {
					effective, inherited = appDefault, true
				}
			case "voice-post-asr":
				if liveASR != "" {
					effective, inherited = liveASR, true
				}
			}
		}
		compatible := []string{}
		for _, m := range models {
			if modelMatchesModality(m, sp.modality) {
				compatible = append(compatible, m.Name())
			}
		}
		online := false
		if effective != "" {
			prov, _, _ := strings.Cut(effective, "/")
			online = prov != "" && (r.Available == nil || r.Available(prov, now, false))
		}
		slots = append(slots, protocol.AIRoutingSlot{
			Slot:           sp.slot,
			Layer:          sp.layer,
			Setting:        sp.app + "/" + sp.setting,
			Title:          say(sp.title),
			Description:    say(sp.description),
			Configured:     configured,
			Effective:      effective,
			Inherited:      inherited,
			Policy:         say(sp.policy),
			ProviderOnline: online,
			Compatible:     compatible,
		})
	}
	return protocol.AIRoutingMatrix{
		Slots:    slots,
		Fallback: fallback,
		Ready:    appDefault != "",
	}
}

type TrainingExporter interface {
	TrainingExport(platform.Caller, string, time.Time) (protocol.AITrainingExport, *platform.Error)
}

func ExportTraining(tr TrainingExporter, caller platform.Caller, format string, now time.Time) (protocol.AITrainingExport, *platform.Error) {
	if tr == nil {
		return protocol.AITrainingExport{}, platform.Refuse(pb.ErrorCode_ERROR_CODE_NOT_FOUND, "Training data is unavailable")
	}
	return tr.TrainingExport(caller, format, now)
}

func ServeTrainingExport(
	w http.ResponseWriter,
	r *http.Request,
	fetch func() (protocol.AITrainingExport, *platform.Error),
	save func(id string, artifact []byte) error,
	say func(string) string,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
) {
	answer, refusal := fetch()
	if refusal != nil {
		replyErr(w, refusal)
		return
	}
	artifact, _ := json.Marshal(answer)
	if err := save(answer.ID, artifact); err != nil {
		http.Error(w, say("Training export could not be saved"), http.StatusInternalServerError)
		return
	}
	writeOut(w, http.StatusOK, answer)
}

func ServeChatCall(
	w http.ResponseWriter,
	r *http.Request,
	maxBytes int64,
	say func(string) string,
	said func(*platform.Error) *platform.Error,
	replyErr func(http.ResponseWriter, *platform.Error),
	writeOut func(http.ResponseWriter, int, any),
	chat func(platform.ChatRequest, ...func(string)) (platform.ChatAnswer, *platform.Error, *platform.AIError),
) {
	ChatEndpoint{MaxBytes: maxBytes, Say: say, Said: said, Reply: replyErr, JSON: writeOut, Chat: chat}.Serve(w, r)
}
