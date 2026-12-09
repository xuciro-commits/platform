package protocol

import (
	"platformserver/platform"
	"time"
)

type AIVendor struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl"`
	Wire    string `json:"wire"`
}

type AILimit struct {
	Member      string `json:"member"`
	DailyTokens int    `json:"dailyTokens,omitempty"`
	PerMinute   int    `json:"perMinute,omitempty"`
}

type AIDefaults struct{ People, Agents, PerMinute int }

type AIReservation struct {
	RequestHash string    `json:"requestHash,omitempty"`
	Call        string    `json:"call"`
	At          time.Time `json:"at"`
	Member      string    `json:"member"`
	Agent       bool      `json:"agent,omitempty"`
	Model       string    `json:"model"`
	Run         string    `json:"run,omitempty"`
	Input       int       `json:"input"`
	Output      int       `json:"output"`
	Accounted   int       `json:"accounted,omitempty"`
	State       string    `json:"state"`
}

type AIReserveInput struct {
	Cancel      bool          `json:"cancel,omitempty"`
	Reservation AIReservation `json:"reservation"`
	Defaults    AIDefaults    `json:"defaults"`
	RunTokens   int           `json:"runTokens,omitempty"`
}

const AIReserveCall = "ai-reserve-call"

type AITotal struct {
	Day         string  `json:"day"`
	Member      string  `json:"member"`
	Model       string  `json:"model"`
	Calls       int     `json:"calls"`
	Failed      int     `json:"failed"`
	Input       int     `json:"input"`
	Output      int     `json:"output"`
	Cost        float64 `json:"cost"`
	Reported    int     `json:"reported"`
	Estimated   int     `json:"estimated"`
	CostUnknown int     `json:"costUnknown"`
}

type AIApplicationTotal struct {
	Resource    *platform.AssetRef    `json:"resource,omitempty"`
	Application platform.AssetBinding `json:"application"`
	Calls       int                   `json:"calls"`
	SharedCalls int                   `json:"sharedCalls"`
	Input       int                   `json:"input"`
	Output      int                   `json:"output"`
	Cost        float64               `json:"cost"`
	CostUnknown int                   `json:"costUnknown"`
}

type AIUsageReport struct {
	Reservations []AIReservation      `json:"reservations,omitempty"`
	Applications []AIApplicationTotal `json:"applications,omitempty"`
	Calls        []platform.AIUsage   `json:"calls"`
	Totals       []AITotal            `json:"totals"`
}

const AIApp = "ai"

const AIProviderType = "ai.provider"

const AIModelType = "ai.model"

const AISchemaProviderAdd = "ai.provider.add"

const AISchemaProviderEdit = "ai.provider.edit"

const AISchemaProviderRemove = "ai.provider.remove"

const AISchemaModelEnable = "ai.model.enable"

const AISchemaModelDisable = "ai.model.disable"

const AILimitType = "ai.limit"

const AISchemaLimitSet = "ai.limit.set"

const AISchemaLimitRemove = "ai.limit.remove"

const AISettingDailyTokens = "daily-tokens"

const AISettingPerMinute = "calls-per-minute"

const AISettingAppModel = "app-model"

const AISettingMaxTokens = "max-tokens"

const AISettingVoiceLiveASRModel = "voice-live-asr-model"

const AISettingVoicePostASRModel = "voice-post-asr-model"

const AISettingVoiceSummaryModel = "voice-summary-model"

const AISettingVoiceSummaryPrompt = "voice-summary-prompt"

const DefaultVoiceSummaryPrompt = `你是企业通话纪要与行动项抽取助手。请根据双人通话逐字稿，严格输出合法 JSON（不要包含 Markdown 代码块或额外解释），字段如下：
{
  "summary": "1-2句简明扼要的通话总结",
  "keyPoints": ["核心沟通要点1", "核心沟通要点2"],
  "actionItems": [{"owner": "员工或对方", "task": "明确待办事项", "due": "约定时间，无则留空"}],
  "sentiment": "positive 或 neutral 或 negative",
  "followUpNeeded": true 或 false
}
规则：只基于逐字稿事实抽取，不要编造未提及的承诺或数字。`

const AIAdmin = "admin"

const AIUser = "user"

var AIVendors = []AIVendor{
	{"anthropic", "Anthropic (Claude)", "https://api.anthropic.com", "anthropic"},
	{"openai", "OpenAI", "https://api.openai.com/v1", "openai"},
	{"gemini", "Google Gemini", "https://generativelanguage.googleapis.com/v1beta/openai", "openai"},
	{"moonshot", "Moonshot AI (Kimi)", "https://api.moonshot.cn/v1", "openai"},
	{"deepseek", "DeepSeek", "https://api.deepseek.com/v1", "openai"},
	{"qwen", "Alibaba Qwen (DashScope)", "https://dashscope.aliyuncs.com/compatible-mode/v1", "openai"},
	{"zhipu", "Zhipu GLM", "https://open.bigmodel.cn/api/paas/v4", "openai"},
	{"openrouter", "OpenRouter", "https://openrouter.ai/api/v1", "openai"},
}
