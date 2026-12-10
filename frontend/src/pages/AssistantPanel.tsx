import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { ChatComposer, ChatLayout, ChatMessage, ChatMessageBubble, ChatMessageList } from "@astryxdesign/core/Chat";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Markdown } from "@astryxdesign/core/Markdown";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Spinner } from "@astryxdesign/core/Spinner";
import { Text } from "@astryxdesign/core/Text";
import { useState } from "react";
import { type Api, reasonOf, request, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { navigate, usePath } from "../router";
import { formatMoneyValue } from "../semantic";
import { LiveConversationCopilot } from "./LiveConversationCopilot";

function shown(value: unknown): string {
  if (value == null) return "";
  if (Array.isArray(value)) return value.map(shown).join(", ");
  if (typeof value === "object") return formatMoneyValue(value)?.text ?? "…";
  return String(value);
}

function Confirmation({ write, busy, onConfirm, onSkip }: { write: Api.AssistantWrite; busy: boolean; onConfirm: () => void; onSkip: () => void }) {
  return (
    <Card padding={3}>
      <VStack gap={3}>
        <VStack gap={1}>
          <Text type="body" weight="semibold">{t(write.title)}</Text>
          <Text type="supporting" color="secondary">{t("This change runs only after you confirm it.")}</Text>
        </VStack>
        <MetadataList>
          {write.target && <MetadataListItem label={t("Record")}><Text type="code" color="secondary">{write.target}</Text></MetadataListItem>}
          {write.changes.map((change) => (
            <MetadataListItem key={change.field} label={t(change.label)}>{shown(change.value)}</MetadataListItem>
          ))}
        </MetadataList>
        <HStack gap={2}>
          <Button label={t("Confirm")} variant="primary" isLoading={busy} onClick={onConfirm} />
          <Button label={t("Not now")} variant="secondary" isDisabled={busy} onClick={onSkip} />
        </HStack>
      </VStack>
    </Card>
  );
}

function ConfirmationResult({ confirmation }: { confirmation: Api.AssistantConfirmation }) {
  if (confirmation.status === "accepted" || confirmation.status === "pending_approval") {
    const applied = confirmation.status === "accepted";
    return <Banner status={applied ? "success" : "info"} title={applied ? t("Change applied") : t("Waiting for approval")} description={
      confirmation.link ? <Link href={confirmation.link}>{confirmation.changeId}</Link> : confirmation.changeId
    } />;
  }
  return confirmation.error ? <Banner status="error" title={t("Action failed")} description={confirmation.error} /> : null;
}

export function AssistantPanel({ isOpen, onOpenChange }: { isOpen: boolean; onOpenChange: (open: boolean) => void }) {
  const [mode, setMode] = useState<"ask" | "live">("ask");
  const [messages, setMessages] = useState<Api.Message[]>([]);
  const [confirmations, setConfirmations] = useState<Map<string, Api.AssistantConfirmation>>(() => new Map());
  const [pending, setPending] = useState<Api.AssistantWrite>();
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [bindingBusy, setBindingBusy] = useState(false);
  const [status, setStatus] = useState<{ type: "error" | "warning"; message: string }>();
  const page = usePath();
  const routing = useRead<Api.AIRoutingMatrix>(isOpen ? "/v1/ai/routing" : null);
  const actions = useRead<Api.Action[]>(isOpen ? "/v1/actions" : null);
  const entities = useRead<Api.EntityInfo[]>(isOpen && mode === "live" ? "/v1/entities" : null);

  const l2Slot = routing.status === "ready" ? routing.data.slots.find((s) => s.slot === "generation") : undefined;
  const setAction = actions.status === "ready" ? actions.data.find((a) => a.schema === "platform.setting.set") : undefined;
  const needsSetup = routing.status === "ready" && !routing.data.ready;

  const quickBind = async (modelName: string) => {
    if (!setAction || bindingBusy) return;
    setBindingBusy(true);
    try {
      await send(setAction, "ai/app-model", { value: modelName });
      reread();
    } catch (problem) {
      setStatus({ type: "error", message: reasonOf(problem) });
    } finally {
      setBindingBusy(false);
    }
  };

  const turn = async (next: Api.Message[], confirm?: string) => {
    setBusy(true);
    setStatus(undefined);
    setMessages(next);
    if (!confirm) setPending(undefined);
    try {
      const reply = await request<Api.AssistantReply>("/v1/ai/assistant", { body: { messages: next, confirm, page } });
      setMessages(reply.messages);
      setPending(reply.pending);
      const confirmation = reply.confirmation;
      if (confirmation) setConfirmations((current) => new Map(current).set(confirmation.callId, confirmation));
      if (reply.problem) setStatus({ type: "warning", message: reply.problem });
    } catch (problem) {
      setMessages(messages);
      setPending(pending);
      if (!confirm) setDraft(draft);
      setStatus({ type: "error", message: reasonOf(problem) });
    } finally {
      setBusy(false);
    }
  };
  const said = messages.filter((message) => message.role === "tool"
    ? confirmations.has(message.toolCallId ?? "")
    : (message.role === "user" || message.role === "assistant") && message.content.trim());

  const setupState = needsSetup ? (
    <EmptyState
      headingLevel={3}
      title={t("Choose a model to start")}
      description={
        l2Slot && l2Slot.compatible.length > 0
          ? t("Pick one of the workspace's enabled models below to activate the assistant immediately.")
          : t("Connect an AI provider and enable a model to activate the assistant and live copilot.")
      }
      actions={
        l2Slot && l2Slot.compatible.length > 0 && setAction ? (
          <HStack gap={2} wrap="wrap" hAlign="center">
            {l2Slot.compatible.slice(0, 3).map((m) => (
              <Button key={m} size="sm" variant="primary" label={m} isLoading={bindingBusy} onClick={() => void quickBind(m)} />
            ))}
          </HStack>
        ) : (
          <Button
            size="sm"
            variant="primary"
            label={t("Configure AI models")}
            onClick={() => {
              onOpenChange(false);
              void navigate("/admin/models?create=1");
            }}
          />
        )
      }
    />
  ) : (
    <EmptyState headingLevel={3} title={t("Ask the assistant")} description={t("It reads the records you can read and changes data only after you confirm.")} />
  );

  return (
    <Drawer isOpen={isOpen} onOpenChange={onOpenChange} label={t("Assistant")} width={mode === "live" ? 520 : 440} hasScrim={false}>
      <Layout
        height="fill"
        header={
          <VStack gap={1}>
            <DrawerHeader title={t("Assistant")} onOpenChange={onOpenChange} />
            <HStack padding={2} hAlign="center">
              <SegmentedControl
                size="sm"
                label={t("Assistant")}
                value={mode}
                onChange={(next) => setMode(next as "ask" | "live")}
              >
                <SegmentedControlItem value="ask" label={t("Ask")} />
                <SegmentedControlItem value="live" label={t("Live session")} />
              </SegmentedControl>
            </HStack>
          </VStack>
        }
        content={
          <LayoutContent padding={mode === "live" ? 3 : 0}>
            {mode === "live" ? (
              needsSetup ? (
                setupState
              ) : (
                <LiveConversationCopilot
                  sessionId="LIVE-ASSISTANT"
                  entities={entities.status === "ready" ? entities.data : []}
                  actions={actions.status === "ready" ? actions.data : []}
                  allowDialogueInput
                  stacked
                />
              )
            ) : (
              <VStack height="100%">
                <ChatLayout
                  density="compact"
                  emptyState={setupState}
                  composer={
                    <ChatComposer
                      placeholder={t("Ask about your records")}
                      isDisabled={busy || needsSetup}
                      density="compact"
                      value={draft}
                      onChange={setDraft}
                      status={status}
                      onSubmit={(value) => void turn([...messages, { role: "user", content: value }])}
                    />
                  }
                >
                  {(said.length > 0 || pending || busy) && (
                  <ChatMessageList density="compact">
                    {said.map((message, index) => (
                      <ChatMessage key={index} sender={message.role === "user" ? "user" : "assistant"}>
                        {message.role === "user" && <ChatMessageBubble>{message.content}</ChatMessageBubble>}
                        {message.role === "assistant" && <Markdown density="compact">{message.content}</Markdown>}
                        {message.role === "tool" && <ConfirmationResult confirmation={confirmations.get(message.toolCallId ?? "")!} />}
                      </ChatMessage>
                    ))}
                    {pending && (
                      <ChatMessage sender="assistant">
                        <Confirmation write={pending} busy={busy} onConfirm={() => void turn(messages, pending.call)} onSkip={() => setPending(undefined)} />
                      </ChatMessage>
                    )}
                    {busy && (
                      <ChatMessage sender="assistant">
                        <HStack gap={2} vAlign="center">
                          <Spinner size="sm" />
                          <Text type="supporting" color="secondary">{t("Working on it")}</Text>
                        </HStack>
                      </ChatMessage>
                    )}
                  </ChatMessageList>
                  )}
                </ChatLayout>
              </VStack>
            )}
          </LayoutContent>
        }
      />
    </Drawer>
  );
}
