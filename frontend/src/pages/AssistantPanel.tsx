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
import { Spinner } from "@astryxdesign/core/Spinner";
import { Text } from "@astryxdesign/core/Text";
import { useState } from "react";
import { type Api, reasonOf, request } from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import { formatMoneyValue } from "../semantic";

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
  const [messages, setMessages] = useState<Api.Message[]>([]);
  const [confirmations, setConfirmations] = useState<Map<string, Api.AssistantConfirmation>>(() => new Map());
  const [pending, setPending] = useState<Api.AssistantWrite>();
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState<{ type: "error" | "warning"; message: string }>();
  const page = usePath();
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
  return (
    <Drawer isOpen={isOpen} onOpenChange={onOpenChange} label={t("Assistant")} width={440} hasScrim={false}>
      <Layout
        height="fill"
        header={<DrawerHeader title={t("Assistant")} onOpenChange={onOpenChange} />}
        content={
          <LayoutContent padding={0}>
            <VStack height="100%">
            <ChatLayout
              density="compact"
              emptyState={<EmptyState headingLevel={3} title={t("Ask the assistant")} description={t("It reads the records you can read and changes data only after you confirm.")} />}
              composer={
                <ChatComposer
                  placeholder={t("Ask about your records")}
                  isDisabled={busy}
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
          </LayoutContent>
        }
      />
    </Drawer>
  );
}
