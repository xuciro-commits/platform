import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { createElement, useState } from "react";
import { type Api, reasonOf, reread, send, synthesizeWorkspaceSpeech, useRead } from "../host";
import { t } from "../i18n";
import { ActionDialog } from "./ActionDialog";
import { useGutter } from "./frame";
import { listPage } from "./ListEntry";
import { AddModelProviderDialog, EnableModelDialog } from "./ModelConfigurationDialogs";
import { ModelRoutingBar } from "./ModelRoutingBar";

const EnabledModelsList = listPage<Api.Model[], Api.Model>({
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

type ProviderRow = { id: string; kind?: string; baseUrl?: string; wire?: string };

function ProvidersAndSpeechTab() {
  const gutter = useGutter();
  const toast = useToast();
  const providers = useRead<ProviderRow[]>("/v1/ai-providers");
  const voiceCfg = useRead<Record<string, unknown>>("/v1/ai/voice-config");
  const catalog = useRead<Api.Action[]>("/v1/actions");

  const [editingProvider, setEditingProvider] = useState<ProviderRow | null>(null);
  const [speechText, setSpeechText] = useState("");
  const [busyId, setBusyId] = useState("");

  const editProviderAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "ai.provider.edit") : undefined;
  const removeProviderAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "ai.provider.remove") : undefined;

  const handleRemove = async (id: string) => {
    if (!removeProviderAction || busyId) return;
    setBusyId(id);
    try {
      await send(removeProviderAction, id, {});
      reread();
      toast({ body: t("AI provider removed.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusyId("");
    }
  };

  const handleSpeak = async () => {
    if (!speechText.trim() || busyId) return;
    setBusyId("tts");
    try {
      const blob = await synthesizeWorkspaceSpeech({ text: speechText.trim() });
      const url = URL.createObjectURL(blob);
      const audio = new Audio(url);
      void audio.play().finally(() => URL.revokeObjectURL(url));
      toast({ body: t("Synthesized speech audio.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusyId("");
    }
  };

  const rows = providers.status === "ready" ? providers.data : [];

  return (
    <VStack padding={gutter} gap={4}>
      <Card padding={4}>
        <VStack gap={3}>
          <Heading level={3}>{t("Configured AI providers")}</Heading>
          <List hasDividers aria-label={t("Configured AI providers")}>
            {rows.map((p) => (
              <ListItem
                key={p.id}
                label={p.id}
                description={[p.kind, p.wire, p.baseUrl].filter(Boolean).join(" · ")}
                endContent={
                  <HStack gap={2} vAlign="center">
                    {p.kind && <Token label={p.kind} color="blue" size="sm" />}
                    {editProviderAction && (
                      <Button label={t("Edit")} variant="secondary" size="sm" onClick={() => setEditingProvider(p)} />
                    )}
                    {removeProviderAction && (
                      <Button label={t("Remove")} variant="ghost" size="sm" isLoading={busyId === p.id} onClick={() => void handleRemove(p.id)} />
                    )}
                  </HStack>
                }
              />
            ))}
          </List>
        </VStack>
      </Card>

      <Card padding={4}>
        <VStack gap={3}>
          <HStack justify="between" vAlign="center">
            <Heading level={3}>{t("Speech synthesis (TTS) & ASR probe")}</Heading>
            <Token label={voiceCfg.status === "ready" ? t("Configured") : t("Ready")} color="green" size="sm" />
          </HStack>
          <FormLayout>
            <TextInput label={t("Sample text to speak")} value={speechText} onChange={setSpeechText} placeholder={t("Enter a sentence to test voice synthesis…")} />
          </FormLayout>
          <HStack justify="end">
            <Button label={t("Synthesize & play")} variant="primary" size="sm" isLoading={busyId === "tts"} isDisabled={!speechText.trim()} onClick={() => void handleSpeak()} />
          </HStack>
        </VStack>
      </Card>

      {editingProvider && editProviderAction && (
        <ActionDialog
          action={editProviderAction}
          heading={t(editProviderAction.title)}
          confirm={t("Save")}
          id={editingProvider.id}
          initial={{ baseUrl: editingProvider.baseUrl ?? "" }}
          onClose={() => setEditingProvider(null)}
          onDone={() => {
            setEditingProvider(null);
            reread();
          }}
        />
      )}
    </VStack>
  );
}

export function ModelsAndSpeechPage() {
  const [tab, setTab] = useState<"models" | "providers">("models");
  const gutter = useGutter();
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "models" | "providers")}>
          <SegmentedControlItem value="models" label={t("Models & routing")} />
          <SegmentedControlItem value="providers" label={t("Providers & speech")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "models" ? <EnabledModelsList /> : <ProvidersAndSpeechTab />}
      </StackItem>
    </VStack>
  );
}
