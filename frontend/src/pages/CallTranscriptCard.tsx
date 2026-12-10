import { Avatar } from "@astryxdesign/core/Avatar";
import { Card } from "@astryxdesign/core/Card";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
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
  kind: "voice" | "conversation";
  summary: string;
  keyPoints: string[];
  actionItems: string[];
  transcript: TranscriptLine[];
};

const styles = stylex.create({
  transcriptBox: {
    backgroundColor: colorVars["--color-background-surface"],
    borderRadius: radiusVars["--radius-container"],
    padding: spacingVars["--spacing-2"],
    maxHeight: 520,
    overflowY: "auto",
  },
  row: {
    paddingInline: spacingVars["--spacing-3"],
    paddingBlock: spacingVars["--spacing-2"],
    borderRadius: radiusVars["--radius-element"],
    ":hover": { backgroundColor: colorVars["--color-background-muted"] },
  },
  avatarSlot: {
    width: 28,
    flexShrink: 0,
    alignItems: "center",
  },
  bodySlot: {
    minWidth: 0,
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
const CONV_SUMMARY_HDR = "### AI \u4f1a\u8bdd\u7eaa\u8981";
const CONV_TRANSCRIPT_HDR = "### \u4f1a\u8bdd\u5bf9\u8bdd\u8bb0\u5f55";
const KEYPOINTS_HDR = "**\u6838\u5fc3\u8981\u70b9**";
const ACTIONS_HDR = "**\u5f85\u529e\u4e8b\u9879**";
const AGENT_LABELS = new Set([
  "\u5458\u5de5",
  "\u5ba2\u670d",
  "\u5ba2\u670d\u4e13\u5458",
  "\u4e13\u5458",
  "\u5750\u5e2d",
  "\u6211\u65b9",
  "agent",
  "local",
  "ai",
  "assistant",
]);
const LINE_RE = /^(?:\[(\d{2}:\d{2})\]\s*)?\[([^\]]+)\]\s*(.+)$/;

function isAgentSpeaker(speaker: string): boolean {
  const norm = speaker.trim().toLowerCase();
  return AGENT_LABELS.has(norm) || norm.includes("\u5ba2\u670d") || norm.includes("\u4e13\u5458");
}

export function parseCallIntelligence(raw: string): ParsedCallIntelligence | null {
  const isConv =
    raw.includes(CONV_SUMMARY_HDR) ||
    raw.includes(CONV_TRANSCRIPT_HDR) ||
    raw.includes("### Conversation Summary") ||
    raw.includes("### Conversation Transcript");
  const isCall =
    raw.includes(SUMMARY_HDR) ||
    raw.includes(TRANSCRIPT_HDR) ||
    raw.includes("### Call Summary") ||
    raw.includes("### Call Transcript");
  if (!isConv && !isCall) {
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
    if (line === SUMMARY_HDR || line === CONV_SUMMARY_HDR || line === "### Call Summary" || line === "### Conversation Summary") {
      section = "summary";
      continue;
    }
    if (line === TRANSCRIPT_HDR || line === CONV_TRANSCRIPT_HDR || line === "### Call Transcript" || line === "### Conversation Transcript") {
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
    kind: isConv ? "conversation" : "voice",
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
  const summaryTitle = parsed.kind === "conversation" ? t("AI conversation summary") : t("AI call summary");
  const dialogueTitle = parsed.kind === "conversation" ? t("Conversation dialogue") : t("Call dialogue");

  return (
    <VStack gap={3}>
      {hasSummary && (
        <Card padding={3}>
          <VStack gap={2}>
            <HStack gap={1.5} vAlign="center">
              <Icon icon={SparklesIcon} size="sm" color="secondary" />
              <Text type="body" weight="semibold">{summaryTitle}</Text>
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
            <Text type="label" color="secondary">{dialogueTitle}</Text>
            <Text type="supporting" color="secondary">{`${turns.length} ${t("utterances")}`}</Text>
          </HStack>
          <VStack gap={0.5} xstyle={styles.transcriptBox}>
            {turns.map((turn, turnIndex) => {
              const isAI = turn.speaker.trim().toLowerCase() === "ai" || turn.speaker.trim().toLowerCase() === "assistant";
              const displayName = isAI ? t("AI") : turn.isAgent ? (agentName || turn.speaker) : turn.speaker;
              const firstTime = turn.lines.find((l) => l.time)?.time;
              return (
                <HStack key={turnIndex} gap={2} vAlign="start" xstyle={styles.row}>
                  <VStack xstyle={styles.avatarSlot}>
                    {isAI ? (
                      <PersonAvatar id="assistant" name={displayName} agent size="sm" />
                    ) : turn.isAgent ? (
                      <PersonAvatar id={agentId} name={displayName} size="sm" />
                    ) : (
                      <Avatar name={displayName} size="sm" />
                    )}
                  </VStack>
                  <StackItem size="fill" xstyle={styles.bodySlot}>
                    <VStack gap={1}>
                      <HStack gap={1.5} vAlign="center" wrap="wrap">
                        <Text type="body" weight="medium">{displayName}</Text>
                        {isAI && <Token size="sm" color="purple" label={t("AI")} />}
                        {firstTime && <Text type="supporting" color="secondary">{firstTime}</Text>}
                      </HStack>
                      <VStack gap={0.5}>
                        {turn.lines.map((line, lineIndex) => (
                          <Text key={lineIndex} type="body">{line.text}</Text>
                        ))}
                      </VStack>
                    </VStack>
                  </StackItem>
                </HStack>
              );
            })}
          </VStack>
        </VStack>
      )}
    </VStack>
  );
}
