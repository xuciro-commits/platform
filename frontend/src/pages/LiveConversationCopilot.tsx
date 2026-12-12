import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Spinner } from "@astryxdesign/core/Spinner";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { colorVars, radiusVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useMemo, useRef, useState } from "react";
import { type Api, reasonOf, useConversationRuntime, useVoiceCaptions } from "../host";
import { t } from "../i18n";
import { formatMoneyValue } from "../semantic";
import { ObjectCard } from "./ObjectCard";

const styles = stylex.create({
  columns: {
    display: "grid",
    gridTemplateColumns: "repeat(auto-fit, minmax(300px, 1fr))",
    gap: spacingVars["--spacing-3"],
  },
  stacked: {
    display: "flex",
    flexDirection: "column",
    gap: spacingVars["--spacing-3"],
  },
  feedBox: {
    backgroundColor: colorVars["--color-background-body"],
    borderRadius: radiusVars["--radius-element"],
    padding: spacingVars["--spacing-2"],
    maxHeight: 240,
    overflowY: "auto",
  },
});

function formatStamp(sec: number): string {
  const whole = Math.max(0, Math.floor(sec));
  return `${Math.floor(whole / 60)}:${String(whole % 60).padStart(2, "0")}`;
}

function formatChangeValue(value: unknown): string {
  if (value == null) return "";
  if (Array.isArray(value)) return value.map(formatChangeValue).join(", ");
  if (typeof value === "object") return formatMoneyValue(value)?.text ?? "…";
  return String(value);
}

export function LiveConversationCopilot({
  sessionId,
  channelKind = "voice",
  counterparty,
  entities,
  actions,
  allowDialogueInput = false,
  stacked = false,
  onPeekRecord,
}: {
  sessionId: string;
  channelKind?: "voice" | "messages" | "webchat" | "wecom" | "feishu" | "dingtalk" | "webhook";
  counterparty?: string;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  allowDialogueInput?: boolean;
  stacked?: boolean;
  onPeekRecord?: (type: string, id: string, name?: string) => void;
}) {
  const isTextChannel = channelKind !== "voice";
  const captions = useVoiceCaptions(allowDialogueInput || isTextChannel ? "" : sessionId);
  const runtime = useConversationRuntime(sessionId);
  const [prompt, setPrompt] = useState("");
  const [inputMode, setInputMode] = useState<"utterance" | "copilot">(allowDialogueInput ? "utterance" : "copilot");
  const [sending, setSending] = useState(false);
  const [failure, setFailure] = useState("");

  const isClosed = Boolean(runtime.conversation?.closed);
  const defaultController = channelKind !== "voice" && channelKind !== "messages" ? "ai" : "human";
  const controller = runtime.conversation?.controller ?? defaultController;
  const tasks = useMemo(
    () => (runtime.conversation?.tasks ?? []).filter((entry) => entry.status !== "cancelled").slice(-4).reverse(),
    [runtime.conversation?.tasks],
  );
  const allRefs = useMemo(() => {
    const seen = new Set<string>();
    const out: string[] = [];
    for (const entry of tasks) {
      for (const ref of entry.refs ?? []) {
        if (!seen.has(ref)) {
          seen.add(ref);
          out.push(ref);
        }
      }
    }
    for (const ref of runtime.conversation?.summaryRefs ?? []) {
      if (!seen.has(ref)) {
        seen.add(ref);
        out.push(ref);
      }
    }
    return out.slice(0, 6);
  }, [runtime.conversation?.summaryRefs, tasks]);

  const utterances = runtime.conversation?.utterances ?? [];
  const recentCaptions = captions.items.slice(-8);
  const hydratedRef = useRef("");

  useEffect(() => {
    const clean = (counterparty ?? "").trim();
    if (!clean || !sessionId || runtime.conversation?.hydrated || hydratedRef.current === `${sessionId}:${clean}`) {
      return;
    }
    hydratedRef.current = `${sessionId}:${clean}`;
    void runtime.dispatch({
      type: "session.hydrate",
      channelKind,
      channelId: isTextChannel ? sessionId : undefined,
      counterparty: clean,
    }).catch(() => undefined);
  }, [channelKind, counterparty, isTextChannel, runtime, sessionId]);

  const act = async (input: Api.ConversationInput) => {
    setSending(true);
    setFailure("");
    try {
      await runtime.dispatch({
        ...input,
        channelKind,
        channelId: isTextChannel ? sessionId : input.channelId,
        counterparty,
      });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setSending(false);
    }
  };

  const submitEntry = async () => {
    const clean = prompt.trim();
    if (!clean || sending || isClosed) return;
    setPrompt("");
    if (allowDialogueInput && inputMode === "utterance") {
      await act({
        type: "utterance.final",
        role: "customer",
        speaker: counterparty || t("Speaker"),
        text: clean,
      });
      return;
    }
    await act({ type: "task.requested", goal: clean });
  };

  return (
    <Card padding={3} width="100%" variant="muted">
      <VStack gap={3}>
        <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
          <HStack gap={1.5} vAlign="center" wrap="wrap">
            <Text type="supporting" weight="semibold">{t("Conversation Runtime")}</Text>
            <Token
              size="sm"
              color={captions.status === "live" || runtime.status === "live" ? "green" : undefined}
              label={
                captions.status === "live" || runtime.status === "live"
                  ? t("Live perception")
                  : t("Connecting runtime")
              }
            />
            {isClosed && <Token size="sm" label={t("Archived")} />}
            {!isClosed && controller === "handoff" && <Token size="sm" color="red" label={t("Handoff requested")} />}
          </HStack>
          <HStack gap={2} vAlign="center" wrap="wrap">
            {!isClosed && utterances.length > 0 && (
              <Button
                size="sm"
                variant="secondary"
                label={t("Close & archive")}
                isLoading={sending}
                onClick={() => void act({ type: "session.close" })}
              />
            )}
            <SegmentedControl
              size="sm"
              label={t("Dialogue control")}
              isDisabled={isClosed}
              value={controller === "handoff" ? "human" : controller}
              onChange={(target) => void act({ type: "control.transfer", targetController: target })}
            >
              <SegmentedControlItem value="human" label={t("Human · AI copilot")} />
              <SegmentedControlItem value="ai" label={isTextChannel ? t("AI auto-reply") : t("AI speaker")} />
            </SegmentedControl>
          </HStack>
        </HStack>

        {isClosed && (
          <Banner
            status="success"
            title={t("Session archived to CRM timeline")}
            description={runtime.conversation?.summary || undefined}
          />
        )}

        {!isClosed && controller === "handoff" && (
          <VStack gap={2}>
            <Banner
              status="warning"
              title={t("Handoff requested")}
              description={t("Reply directly in the conversation or switch control to take over seamlessly.")}
            />
            <HStack hAlign="end">
              <Button
                size="sm"
                variant="primary"
                label={t("Take over conversation")}
                onClick={() => void act({ type: "control.transfer", targetController: "human" })}
              />
            </HStack>
          </VStack>
        )}

        {runtime.conversation?.handoffBrief && (
          <Banner
            status="info"
            title={t("Session context brief")}
            description={runtime.conversation.handoffBrief}
          />
        )}
        {failure && <Banner status="error" title={t("Not done")} description={failure} isDismissable onDismiss={() => setFailure("")} />}

        <VStack xstyle={stacked ? styles.stacked : styles.columns}>
          <VStack gap={2}>
            <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
              <Text type="label" color="secondary">{t("Live dialogue stream")}</Text>
              {allowDialogueInput && (
                <SegmentedControl
                  size="sm"
                  label={t("Live dialogue stream")}
                  isDisabled={isClosed}
                  value={inputMode}
                  onChange={(mode) => setInputMode(mode as "utterance" | "copilot")}
                >
                  <SegmentedControlItem value="utterance" label={t("Dialogue utterance")} />
                  <SegmentedControlItem value="copilot" label={t("Silent copilot command")} />
                </SegmentedControl>
              )}
            </HStack>
            <VStack gap={1.5} xstyle={styles.feedBox}>
              {recentCaptions.length === 0 && utterances.length === 0 ? (
                <Text type="supporting" color="secondary">
                  {isTextChannel
                    ? t("Listening to conversation messages; relevant records and actions appear automatically.")
                    : t("Listening on both audio channels; relevant records will appear automatically.")}
                </Text>
              ) : recentCaptions.length > 0 ? (
                recentCaptions.map((entry) => (
                  <HStack key={entry.seq} gap={1.5} vAlign="start">
                    <Token size="sm" label={entry.speaker} />
                    <Text type="supporting" color="secondary" hasTabularNumbers>{formatStamp(entry.start)}</Text>
                    <Text type="body">{entry.text}</Text>
                  </HStack>
                ))
              ) : (
                utterances.slice(-10).map((u) => (
                  <HStack key={u.seq} gap={1.5} vAlign="center" hAlign="between">
                    <HStack gap={1.5} vAlign="start">
                      <Token
                        size="sm"
                        color={u.role === "ai" ? "purple" : u.role === "customer" ? "blue" : undefined}
                        label={u.speaker}
                      />
                      <Text type="body">{u.text}</Text>
                    </HStack>
                    {!isTextChannel && !isClosed && u.role === "ai" && !u.interrupted && u.text.length > 6 && (
                      <Button
                        size="sm"
                        variant="ghost"
                        label={t("Interrupt")}
                        onClick={() =>
                          void act({
                            type: "utterance.interrupted",
                            utteranceSeq: u.seq,
                            spokenChars: Math.max(4, Math.floor(u.text.length / 2)),
                          })
                        }
                      />
                    )}
                  </HStack>
                ))
              )}
            </VStack>
            <HStack gap={2} vAlign="end">
              <StackItem size="fill">
                <TextInput
                  label={allowDialogueInput && inputMode === "utterance" ? t("Dialogue utterance") : t("Silent copilot command")}
                  isLabelHidden
                  isDisabled={isClosed}
                  placeholder={
                    allowDialogueInput && inputMode === "utterance"
                      ? t("Simulate customer or voice utterance to trigger real-time perception…")
                      : t("Ask background agent to look up records or prepare an action…")
                  }
                  value={prompt}
                  onChange={setPrompt}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      void submitEntry();
                    }
                  }}
                />
              </StackItem>
              <Button
                size="sm"
                variant="secondary"
                label={allowDialogueInput && inputMode === "utterance" ? t("Send utterance") : t("Dispatch")}
                isLoading={sending}
                isDisabled={isClosed || !prompt.trim()}
                onClick={() => void submitEntry()}
              />
            </HStack>
          </VStack>

          <VStack gap={2}>
            <Text type="label" color="secondary">{t("Active tasks & prepared records")}</Text>
            {tasks.length === 0 && allRefs.length === 0 ? (
              <VStack xstyle={styles.feedBox}>
                <Text type="supporting" color="secondary">
                  {t("When the counterparty asks about orders, warranties, or accounts, background tasks and cards surface here automatically.")}
                </Text>
              </VStack>
            ) : (
              <VStack gap={2}>
                {tasks.map((task) => (
                  <Card key={task.id} padding={3}>
                    <VStack gap={1.5}>
                      <HStack gap={1.5} vAlign="center" hAlign="between">
                        <HStack gap={1.5} vAlign="center">
                          {task.status === "running" && <Spinner size="sm" />}
                          <Text type="supporting" weight="medium">{task.goal}</Text>
                        </HStack>
                        {task.status === "running" && !isClosed && (
                          <Button
                            size="sm"
                            variant="ghost"
                            label={t("Cancel")}
                            onClick={() => void act({ type: "task.cancelled", taskId: task.id })}
                          />
                        )}
                      </HStack>
                      {task.progress && <Text type="supporting" color="secondary">{task.progress}</Text>}
                      {task.summary && <Text type="body">{task.summary}</Text>}
                      {task.confirmation && !task.confirmation.error && task.confirmation.changeId && (
                        <Banner
                          status="success"
                          title={t("Change applied")}
                          description={
                            task.confirmation.link ? (
                              <Link href={task.confirmation.link}>{task.confirmation.changeId}</Link>
                            ) : (
                              task.confirmation.changeId
                            )
                          }
                        />
                      )}
                      {task.pendingWrite && !isClosed && (
                        <Card padding={2}>
                          <VStack gap={2}>
                            <Text type="supporting" weight="semibold">{task.pendingWrite.title}</Text>
                            <MetadataList>
                              {task.pendingWrite.target && (
                                <MetadataListItem label={t("Record")}>
                                  <Text type="code" color="secondary">{task.pendingWrite.target}</Text>
                                </MetadataListItem>
                              )}
                              {task.pendingWrite.changes.map((chg) => (
                                <MetadataListItem key={chg.field} label={chg.label}>
                                  <Text type="supporting">{formatChangeValue(chg.value)}</Text>
                                </MetadataListItem>
                              ))}
                            </MetadataList>
                            <HStack gap={2}>
                              <Button
                                size="sm"
                                variant="primary"
                                label={t("Confirm")}
                                isLoading={sending}
                                onClick={() => void act({ type: "task.confirm", taskId: task.id })}
                              />
                              <Button
                                size="sm"
                                variant="secondary"
                                label={t("Dismiss")}
                                isDisabled={sending}
                                onClick={() => void act({ type: "task.reject", taskId: task.id })}
                              />
                            </HStack>
                          </VStack>
                        </Card>
                      )}
                    </VStack>
                  </Card>
                ))}
                {allRefs.map((ref) => (
                  <ObjectCard
                    key={ref}
                    reference={ref}
                    entities={entities}
                    actions={actions}
                    channelId={isTextChannel ? sessionId : undefined}
                    onPeek={onPeekRecord}
                  />
                ))}
              </VStack>
            )}
          </VStack>
        </VStack>
      </VStack>
    </Card>
  );
}
