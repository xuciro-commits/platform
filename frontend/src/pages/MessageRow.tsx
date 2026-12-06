import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { useContainerReveal } from "@astryxdesign/core/hooks";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { MoreMenu } from "@astryxdesign/core/MoreMenu";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { Token } from "@astryxdesign/core/Token";
import { colorVars, radiusVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowUturnLeftIcon,
  BookmarkIcon,
  ChatBubbleLeftEllipsisIcon,
  CheckIcon,
  DocumentPlusIcon,
  HandThumbUpIcon,
  PaperClipIcon,
  PencilSquareIcon,
  TrashIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import { PersonAvatar, TemporalValue } from "../semantic";
import { InboxQuestionSection } from "./InboxQuestionCard";
import { MediaPreview } from "./MediaPreview";
import type { AsyncDone, MessageAttachment, MessageItemView, ObjectCardItem, PollView } from "./messagesModel";
import { ObjectCard } from "./ObjectCard";

const styles = stylex.create({
  row: {
    paddingInline: spacingVars["--spacing-3"],
    paddingBlock: spacingVars["--spacing-1-5"],
    borderRadius: radiusVars["--radius-element"],
    ":hover": { backgroundColor: colorVars["--color-background-muted"] },
  },
  avatarSlot: { width: 28, flexShrink: 0, alignItems: "center" },
  quoteBar: {
    borderInlineStartWidth: 2,
    borderInlineStartStyle: "solid",
    borderInlineStartColor: colorVars["--color-border"],
    paddingInlineStart: spacingVars["--spacing-2"],
  },
  bodySlot: { minWidth: 0 },
});

const quickEmojis = ["👍", "✅", "👀"];

function PollSection({
  poll,
  canVote,
  onVote,
  onClosePoll,
}: {
  poll: PollView;
  canVote: boolean;
  onVote: (choices: string[]) => void;
  onClosePoll?: () => void;
}) {
  const mine = new Set(poll.myVotes ?? []);
  const toggleChoice = (optionId: string) => {
    if (poll.closed || !canVote) return;
    if (poll.maxChoices <= 1) {
      onVote(mine.has(optionId) ? [] : [optionId]);
      return;
    }
    const next = new Set(mine);
    if (next.has(optionId)) next.delete(optionId);
    else if (next.size < poll.maxChoices) next.add(optionId);
    onVote([...next]);
  };
  return (
    <Card padding={3}>
      <VStack gap={2}>
        <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
          <Text weight="medium">{poll.question}</Text>
          <HStack gap={1} vAlign="center">
            {poll.anonymous && <Token size="sm" label={t("Anonymous poll")} />}
            {poll.closed && <Token size="sm" label={t("Closed")} />}
          </HStack>
        </HStack>
        <VStack gap={1.5}>
          {poll.options.map((opt) => {
            const chosen = mine.has(opt.id);
            const share = poll.totalVotes > 0 ? Math.round((opt.count / poll.totalVotes) * 100) : 0;
            return (
              <HStack key={opt.id} gap={2} vAlign="center">
                <StackItem size="fill">
                  <Button
                    variant={chosen ? "secondary" : "ghost"}
                    size="sm"
                    width="100%"
                    icon={chosen ? <Icon icon={CheckIcon} size="sm" /> : undefined}
                    label={`${opt.label} (${opt.count} · ${share}%)`}
                    isDisabled={Boolean(poll.closed) || !canVote}
                    onClick={() => toggleChoice(opt.id)}
                  />
                </StackItem>
              </HStack>
            );
          })}
        </VStack>
        <HStack gap={2} vAlign="center" hAlign="between">
          <Text type="supporting" color="secondary">
            {`${poll.totalVotes} ${t("votes")}`}
          </Text>
          {!poll.closed && onClosePoll && (
            <Button variant="ghost" size="sm" label={t("Close poll")} onClick={onClosePoll} />
          )}
        </HStack>
      </VStack>
    </Card>
  );
}

export function MessageRow({
  message,
  groupedWithPrevious,
  principalId,
  people,
  poll,
  cards,
  cardsLoading,
  entities,
  actions,
  hideThreadButton,
  onReplyInline,
  onOpenThread,
  onReact,
  onEdit,
  onRetract,
  onTogglePin,
  onCreateRecordFromMessage,
  onAttachFileToRecord,
  onVotePoll,
  onClosePoll,
  onPeekRecord,
}: {
  message: MessageItemView;
  groupedWithPrevious?: boolean;
  principalId: string;
  people: Record<string, string>;
  poll?: PollView;
  cards?: Record<string, ObjectCardItem>;
  cardsLoading?: boolean;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  hideThreadButton?: boolean;
  onReplyInline: (message: MessageItemView) => void;
  onOpenThread?: (message: MessageItemView) => void;
  onReact: (messageId: string, emoji: string) => void;
  onEdit: (messageId: string, body: string) => AsyncDone;
  onRetract: (messageId: string) => void;
  onTogglePin?: (messageId: string, nextPinned: boolean) => void;
  onCreateRecordFromMessage: (message: MessageItemView) => void;
  onAttachFileToRecord: (attachment: MessageAttachment) => void;
  onVotePoll: (pollId: string, choices: string[]) => void;
  onClosePoll?: (pollId: string) => void;
  onPeekRecord?: (type: string, id: string, name?: string) => void;
}) {
  const reveal = useContainerReveal();
  const [editing, setEditing] = useState(false);
  const [editDraft, setEditDraft] = useState(message.body ?? "");
  const [savingEdit, setSavingEdit] = useState(false);
  const [previewFile, setPreviewFile] = useState<MessageAttachment | null>(null);

  const authorName = people[message.by] ?? message.by;
  const mine = message.by === principalId;
  const retracted = Boolean(message.retractedAt);

  if (message.kind === "system") {
    return (
      <HStack gap={2} vAlign="center" paddingInline={3} paddingBlock={1}>
        <Text type="supporting" color="secondary">{message.body ?? ""}</Text>
        <TemporalValue value={message.at} kind="datetime" mode="compact" size="xs" surface="inline" />
      </HStack>
    );
  }

  const commitEdit = async () => {
    const trimmed = editDraft.trim();
    if (!trimmed || savingEdit) return;
    setSavingEdit(true);
    try {
      await onEdit(message.id, trimmed);
      setEditing(false);
    } finally {
      setSavingEdit(false);
    }
  };

  const reactionEntries = Object.entries(message.reactions ?? {}).filter(([, members]) => members.length > 0);
  const attachments = message.attachments ?? [];
  const refs = message.refs ?? [];

  const overflowItems = [
    ...quickEmojis.slice(1).map((emoji) => ({
      id: `react:${emoji}`,
      label: `${t("React")} ${emoji}`,
      onClick: () => onReact(message.id, emoji),
    })),
    ...(onTogglePin
      ? [{
          id: "pin",
          label: message.pinned ? t("Unpin") : t("Pin"),
          icon: BookmarkIcon,
          onClick: () => onTogglePin(message.id, !message.pinned),
        }]
      : []),
    {
      id: "create-record",
      label: t("New record from message"),
      icon: DocumentPlusIcon,
      onClick: () => onCreateRecordFromMessage(message),
    },
    ...attachments.map((att, idx) => ({
      id: `attach-record:${idx}`,
      label: `${t("Attach file to record")} · ${att.name}`,
      icon: PaperClipIcon,
      onClick: () => onAttachFileToRecord(att),
    })),
    ...(mine && !retracted
      ? [
          {
            id: "edit",
            label: t("Edit"),
            icon: PencilSquareIcon,
            onClick: () => {
              setEditDraft(message.body ?? "");
              setEditing(true);
            },
          },
          {
            id: "retract",
            label: t("Retract message"),
            icon: TrashIcon,
            onClick: () => onRetract(message.id),
          },
        ]
      : []),
  ];

  const containerProps = reveal.getContainerProps({ hoverDelay: 60 });

  return (
    <HStack
      gap={2}
      vAlign="start"
      xstyle={styles.row}
      {...containerProps}
    >
      <VStack xstyle={styles.avatarSlot}>
        {!groupedWithPrevious ? (
          <PersonAvatar id={message.by} name={authorName} size="sm" />
        ) : (
          <HStack {...reveal.getContentRevealProps()}>
            <TemporalValue value={message.at} mode="compact" size="xs" surface="inline" />
          </HStack>
        )}
      </VStack>
      <StackItem size="fill" xstyle={styles.bodySlot}>
        <VStack gap={1.5}>
          {!groupedWithPrevious && (
            <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
              <HStack gap={1.5} vAlign="center" wrap="wrap">
                <Text weight="medium">{authorName}</Text>
                {message.caller && <Token size="sm" color="blue" label={t("AI")} />}
                {message.pinned && <Token size="sm" label={t("Pinned")} />}
                <TemporalValue value={message.at} kind="datetime" mode="relative" size="xs" surface="inline" />
                {message.editedAt && !retracted && (
                  <Text type="supporting" color="secondary">{t("Edited")}</Text>
                )}
              </HStack>
            </HStack>
          )}

          {message.replyPreview && !retracted && (
            <HStack xstyle={styles.quoteBar} gap={1.5} vAlign="center">
              <Text type="supporting" weight="medium" color="secondary">
                {people[message.replyPreview.by] ?? message.replyPreview.by}
              </Text>
              <Text type="supporting" color="secondary" maxLines={1}>
                {message.replyPreview.body}
              </Text>
            </HStack>
          )}

          {retracted ? (
            <Text type="supporting" color="secondary">{t("This message was retracted.")}</Text>
          ) : editing ? (
            <VStack gap={1.5}>
              <TextArea
                label={t("Edit message")}
                isLabelHidden
                value={editDraft}
                onChange={(val) => setEditDraft(val)}
                isDisabled={savingEdit}
              />
              <HStack gap={1.5} hAlign="end">
                <Button size="sm" variant="ghost" label={t("Cancel")} onClick={() => setEditing(false)} />
                <Button size="sm" variant="primary" label={t("Save")} isLoading={savingEdit} onClick={() => void commitEdit()} />
              </HStack>
            </VStack>
          ) : (
            message.body && (!poll || message.body.trim() !== poll.question.trim()) && <Markdown headingLevelStart={3}>{message.body}</Markdown>
          )}

          {!retracted && message.kind === "question" && message.questionId && (
            <Card padding={3}>
              <InboxQuestionSection questionId={message.questionId} />
            </Card>
          )}

          {!retracted && poll && (
            <PollSection
              poll={poll}
              canVote
              onVote={(choices) => onVotePoll(poll.id, choices)}
              onClosePoll={mine && onClosePoll ? () => onClosePoll(poll.id) : undefined}
            />
          )}

          {!retracted && refs.length > 0 && (
            <VStack gap={1.5}>
              {refs.map((ref) => (
                <ObjectCard
                  key={ref}
                  reference={ref}
                  card={cards?.[ref]}
                  loading={cardsLoading}
                  entities={entities}
                  actions={actions}
                  onPeek={onPeekRecord}
                />
              ))}
            </VStack>
          )}

          {!retracted && attachments.length > 0 && (
            <HStack gap={1.5} wrap="wrap">
              {attachments.map((att, index) => (
                <Button
                  key={`${att.name}-${index}`}
                  size="sm"
                  variant="secondary"
                  icon={<Icon icon={PaperClipIcon} size="sm" />}
                  label={att.name}
                  onClick={() => setPreviewFile(att)}
                />
              ))}
            </HStack>
          )}

          {!retracted && (reactionEntries.length > 0 || (Boolean(onOpenThread) && !hideThreadButton && (message.replyCount ?? 0) > 0)) && (
            <HStack gap={1.5} vAlign="center" wrap="wrap">
              {reactionEntries.map(([emoji, members]) => {
                const reacted = members.includes(principalId);
                return (
                  <Button
                    key={emoji}
                    size="sm"
                    variant={reacted ? "secondary" : "ghost"}
                    label={`${emoji} ${members.length}`}
                    onClick={() => onReact(message.id, emoji)}
                  />
                );
              })}
              {onOpenThread && !hideThreadButton && (message.replyCount ?? 0) > 0 && (
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<Icon icon={ChatBubbleLeftEllipsisIcon} size="sm" />}
                  label={`${message.replyCount} ${message.replyCount === 1 ? t("reply") : t("replies")}`}
                  onClick={() => onOpenThread(message)}
                />
              )}
            </HStack>
          )}
        </VStack>
      </StackItem>

      {!retracted && !editing && (
        <HStack {...reveal.getContentRevealProps()} gap={0.5} vAlign="center">
          <IconButton
            size="sm"
            variant="ghost"
            label={t("React")}
            tooltip={t("React")}
            icon={<Icon icon={HandThumbUpIcon} size="sm" />}
            onClick={() => onReact(message.id, quickEmojis[0])}
          />
          <IconButton
            size="sm"
            variant="ghost"
            label={t("Reply")}
            tooltip={t("Reply")}
            icon={<Icon icon={ArrowUturnLeftIcon} size="sm" />}
            onClick={() => onReplyInline(message)}
          />
          {onOpenThread && !hideThreadButton && (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("Reply in thread")}
              tooltip={t("Reply in thread")}
              icon={<Icon icon={ChatBubbleLeftEllipsisIcon} size="sm" />}
              onClick={() => onOpenThread(message)}
            />
          )}
          <MoreMenu size="sm" label={t("More options")} items={overflowItems} />
        </HStack>
      )}

      {previewFile && (previewFile.id || previewFile.item || previewFile.hash) && (
        <MediaPreview
          media={{
            name: previewFile.name,
            contentType: previewFile.mime,
            path: `/v1/files/${encodeURIComponent(previewFile.id || previewFile.item || previewFile.hash || "")}`,
          }}
          onClose={() => setPreviewFile(null)}
          onFailure={() => undefined}
        />
      )}
    </HStack>
  );
}
