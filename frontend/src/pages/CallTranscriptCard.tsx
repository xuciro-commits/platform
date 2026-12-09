import { Avatar } from "@astryxdesign/core/Avatar";
import { Card } from "@astryxdesign/core/Card";
import { ChatMessage, ChatMessageBubble, ChatMessageList, ChatMessageMetadata } from "@astryxdesign/core/Chat";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { colorVars, radiusVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import { SparklesIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { t } from "../i18n";
import { PersonAvatar } from "../semantic";

export type TranscriptLine = {
  speaker: string;
  isAgent: boolean;
  time?: string;
  text: string;
};

export type ParsedCallIntelligence = {
  summary: string;
  keyPoints: string[];
  actionItems: string[];
  transcript: TranscriptLine[];
};

const styles = stylex.create({
  transcriptBox: {
    backgroundColor: colorVars["--color-background-surface"],
    borderRadius: radiusVars["--radius-container"],
    padding: spacingVars["--spacing-3"],
    maxHeight: 460,
    overflowY: "auto",
  },
  bulletDot: {
    width: 6,
    height: 6,
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-icon-secondary"],
    marginBlockStart: 7,
    flexShrink: 0,
  },
});

const SUMMARY_HDR = "### AI \u901a\u8bdd\u7eaa\u8981";
const TRANSCRIPT_HDR = "### \u901a\u8bdd\u9010\u5b57\u7a3f";
const KEYPOINTS_HDR = "**\u6838\u5fc3\u8981\u70b9**";
const ACTIONS_HDR = "**\u5f85\u529e\u4e8b\u9879**";
const AGENT_LABELS = new Set([
  "\u5458\u5de5",
  "\u5ba2\u670d",
  "\u5750\u5e2d",
  "\u6211\u65b9",
  "agent",
  "local",
]);
const LINE_RE = /^(?:\[(\d{2}:\d{2})\]\s*)?\[([^\]]+)\]\s*(.+)$/;

function isAgentSpeaker(speaker: string): boolean {
  return AGENT_LABELS.has(speaker.trim().toLowerCase());
}

export function parseCallIntelligence(raw: string): ParsedCallIntelligence | null {
  if (!raw.includes(SUMMARY_HDR) && !raw.includes(TRANSCRIPT_HDR) && !raw.includes("### Call Summary") && !raw.includes("### Call Transcript")) {
    return null;
  }

  let section: "none" | "summary" | "keypoints" | "actions" | "transcript" = "none";
  const summaryLines: string[] = [];
  const keyPoints: string[] = [];
  const actionItems: string[] = [];
  const transcript: TranscriptLine[] = [];

  for (const rawLine of raw.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    if (line === SUMMARY_HDR || line === "### Call Summary") {
      section = "summary";
      continue;
    }
    if (line === TRANSCRIPT_HDR || line === "### Call Transcript") {
      section = "transcript";
      continue;
    }
    if (line === KEYPOINTS_HDR || line === "**Key points**") {
      section = "keypoints";
      continue;
    }
    if (line === ACTIONS_HDR || line === "**Action items**") {
      section = "actions";
      continue;
    }

    if (section === "summary") {
      summaryLines.push(line);
    } else if (section === "keypoints") {
      keyPoints.push(line.replace(/^[-*]\s*/, ""));
    } else if (section === "actions") {
      actionItems.push(line.replace(/^[-*]\s*/, ""));
    } else if (section === "transcript") {
      const m = LINE_RE.exec(line);
      if (m) {
        const [, time, speaker, text] = m;
        transcript.push({
          speaker: speaker.trim(),
          isAgent: isAgentSpeaker(speaker),
          time: time || undefined,
          text: text.trim(),
        });
      } else if (transcript.length > 0) {
        transcript[transcript.length - 1].text += ` ${line}`;
      } else {
        transcript.push({ speaker: t("Speaker"), isAgent: false, text: line });
      }
    }
  }

  if (summaryLines.length === 0 && keyPoints.length === 0 && actionItems.length === 0 && transcript.length === 0) {
    return null;
  }
  return {
    summary: summaryLines.join("\n"),
    keyPoints,
    actionItems,
    transcript,
  };
}

type TurnGroup = {
  speaker: string;
  isAgent: boolean;
  lines: TranscriptLine[];
};

function groupTurns(lines: TranscriptLine[]): TurnGroup[] {
  const groups: TurnGroup[] = [];
  for (const line of lines) {
    const prev = groups.at(-1);
    if (prev && prev.speaker === line.speaker && prev.isAgent === line.isAgent) {
      prev.lines.push(line);
    } else {
      groups.push({ speaker: line.speaker, isAgent: line.isAgent, lines: [line] });
    }
  }
  return groups;
}

export function CallTranscriptCard({
  parsed,
  agentId,
  agentName,
}: {
  parsed: ParsedCallIntelligence;
  agentId: string;
  agentName: string;
}) {
  const hasSummary = Boolean(parsed.summary || parsed.keyPoints.length > 0 || parsed.actionItems.length > 0);
  const turns = groupTurns(parsed.transcript);

  return (
    <VStack gap={3}>
      {hasSummary && (
        <Card padding={3}>
          <VStack gap={2}>
            <HStack gap={1.5} vAlign="center">
              <Icon icon={SparklesIcon} size="sm" color="secondary" />
              <Text type="body" weight="semibold">{t("AI call summary")}</Text>
              <Token size="sm" color="blue" label={t("AI")} />
            </HStack>
            {parsed.summary && <Text type="body">{parsed.summary}</Text>}
            {parsed.keyPoints.length > 0 && (
              <VStack gap={1}>
                <Text type="label" color="secondary">{t("Key points")}</Text>
                <VStack gap={1}>
                  {parsed.keyPoints.map((point, idx) => (
                    <HStack key={idx} gap={2} vAlign="start">
                      <VStack xstyle={styles.bulletDot} />
                      <Text type="supporting">{point}</Text>
                    </HStack>
                  ))}
                </VStack>
              </VStack>
            )}
            {parsed.actionItems.length > 0 && (
              <VStack gap={1}>
                <Text type="label" color="secondary">{t("Action items")}</Text>
                <VStack gap={1}>
                  {parsed.actionItems.map((action, idx) => (
                    <HStack key={idx} gap={2} vAlign="start">
                      <VStack xstyle={styles.bulletDot} />
                      <Text type="supporting">{action}</Text>
                    </HStack>
                  ))}
                </VStack>
              </VStack>
            )}
          </VStack>
        </Card>
      )}

      {turns.length > 0 && (
        <VStack gap={1.5}>
          <HStack gap={2} vAlign="center" hAlign="between">
            <Text type="label" color="secondary">{t("Call dialogue")}</Text>
            <Text type="supporting" color="secondary">{`${parsed.transcript.length} ${t("utterances")}`}</Text>
          </HStack>
          <VStack xstyle={styles.transcriptBox}>
            <ChatMessageList density="compact" align="top">
              {turns.map((turn, turnIndex) => {
                const displayName = turn.isAgent ? (agentName || turn.speaker) : turn.speaker;
                const lastTime = [...turn.lines].reverse().find((l) => l.time)?.time;
                return (
                  <ChatMessage
                    key={turnIndex}
                    sender={turn.isAgent ? "user" : "assistant"}
                    avatar={
                      turn.isAgent
                        ? <PersonAvatar id={agentId} name={displayName} size="sm" />
                        : <Avatar name={displayName} size="sm" />
                    }
                  >
                    {turn.lines.map((line, lineIndex) => {
                      const isFirst = lineIndex === 0;
                      const isLast = lineIndex === turn.lines.length - 1;
                      const group =
                        turn.lines.length === 1
                          ? undefined
                          : isFirst
                            ? "first"
                            : isLast
                              ? "last"
                              : "middle";
                      return (
                        <ChatMessageBubble
                          key={lineIndex}
                          group={group}
                          name={isFirst ? displayName : undefined}
                          metadata={isLast && lastTime ? <ChatMessageMetadata timestamp={lastTime} /> : undefined}
                        >
                          {line.text}
                        </ChatMessageBubble>
                      );
                    })}
                  </ChatMessage>
                );
              })}
            </ChatMessageList>
          </VStack>
        </VStack>
      )}
    </VStack>
  );
}
