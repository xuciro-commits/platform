import { createElement } from "react";
import type { Api } from "../../host";
import { t } from "../../i18n";
import { listPage } from "../../pages/ListEntry";
import { AddModelProviderDialog, EnableModelDialog } from "../../pages/ModelConfigurationDialogs";
import { ModelRoutingBar } from "../../pages/ModelRoutingBar";

export default listPage<Api.Model[], Api.Model>({
  title: "Models",
  about: "A model is a provider's language model this workspace lets members call, with who may call it and a daily token cap.",
  read: "/v1/ai-models",
  banner: createElement(ModelRoutingBar),
  rows: (answer) => answer,
  id: (model) => `${model.provider}/${model.model}`,
  columns: [
    { key: "model", header: "Model", kind: "code", text: (model) => model.model },
    { key: "provider", header: "Provider", width: 140, kind: "code", text: (model) => model.provider },
    { key: "access", header: "Access", width: 130, text: (model) => t(model.access), value: (model) => model.access },
    { key: "daily", header: "Daily tokens", width: 140, kind: "number", text: (model) => (model.dailyTokens ? model.dailyTokens.toLocaleString() : t("No cap")), value: (model) => model.dailyTokens ?? 0 },
  ],
  groups: [{ key: "provider", label: "Provider", of: (model) => model.provider }],
  createLabel: "Enable model",
  creator: (props) => createElement(EnableModelDialog, props),
  secondaryCreate: { schema: "ai.provider.add", label: "Add AI provider", creator: (props) => createElement(AddModelProviderDialog, props) },
  actions: {
    create: "ai.model.enable",
    row: (model) => [
      { schema: "ai.model.enable", initial: { access: model.access, dailyTokens: model.dailyTokens ?? 0 }, fixed: { expectedRevision: model.revision } },
      { schema: "platform.setting.set", id: "ai/app-model", label: "Use for L2 execution brain", fixed: { value: `${model.provider}/${model.model}` } },
      { schema: "platform.setting.set", id: "ai/conversation-router-model", label: "Use for L1 intent gatekeeper", fixed: { value: `${model.provider}/${model.model}` } },
      { schema: "platform.setting.set", id: "ai/fallback-model", label: "Use as failover backup", fixed: { value: `${model.provider}/${model.model}` } },
      { schema: "platform.setting.set", id: "ai/voice-live-asr-model", label: "Use for live voice transcription", fixed: { value: `${model.provider}/${model.model}` } },
      { schema: "platform.setting.set", id: "ai/voice-post-asr-model", label: "Use for post-call transcription", fixed: { value: `${model.provider}/${model.model}` } },
      { schema: "platform.setting.set", id: "ai/voice-summary-model", label: "Use for call summary", fixed: { value: `${model.provider}/${model.model}` } },
      { schema: "ai.model.disable" },
    ],
  },
});
