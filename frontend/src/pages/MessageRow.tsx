import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { ChatSystemMessage } from "@astryxdesign/core/Chat";
import { useContainerReveal } from "@astryxdesign/core/hooks";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { MoreMenu } from "@astryxdesign/core/MoreMenu";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars, shadowVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowRightCircleIcon,
  ArrowUturnLeftIcon,
  BookmarkIcon,
  ChatBubbleLeftEllipsisIcon,
  CheckIcon,
  ClipboardDocumentCheckIcon,
  DocumentPlusIcon,
  EnvelopeIcon,
  FaceSmileIcon,
  HandThumbUpIcon,
  PaperClipIcon,
  PencilSquareIcon,
  TagIcon,
  TrashIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useMemo, useState } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import {
  formatMentionsText,
  isAgentIdentity,
  PersonAvatar,
  resolveBuiltinIdentityName,
  TemporalValue,
  useMentionInlinePlugins,
} from "../semantic";
import { AttachmentGallery } from "./AttachmentGallery";
import { EmojiPickerPopover } from "./EmojiPicker";
import { InboxQuestionSection } from "./InboxQuestionCard";
import {
  type AsyncDone,
  type MessageAttachment,
  type MessageItemView,
  type ObjectCardItem,
  type PollView,
  resolveThreadTopic,
  toPlatformAttachment,
} from "./messagesModel";
import { ObjectCard } from "./ObjectCard";

const styles = stylex.create({
  row: {
    position: "relative",
    paddingInline: spacingVars["--spacing-3"],
    paddingBlock: spacingVars["--spacing-1-5"],
    borderRadius: radiusVars["--radius-element"],
    ":hover": { backgroundColor: colorVars["--color-background-muted"] },
  },
  menuOpenRow: { backgroundColor: colorVars["--color-background-muted"] },
  highlightedRow: { backgroundColor: colorVars["--color-background-surface"] },
  avatarSlot: { width: 28, flexShrink: 0, alignItems: "center" },
  quoteBar: {
    borderInlineStartWidth: 2,
    borderInlineStartStyle: "solid",
    borderInlineStartColor: colorVars["--color-border"],
    paddingInlineStart: spacingVars["--spacing-2"],
  },
  bodySlot: { minWidth: 0 },
  actionBar: {
    position: { default: "static", "@media (hover: hover)": "absolute" },
    insetBlockStart: { default: null, "@media (hover: hover)": spacingVars["--spacing-1"] },
    insetInlineEnd: { default: null, "@media (hover: hover)": spacingVars["--spacing-3"] },
    zIndex: 2,
    backgroundColor: colorVars["--color-background-popover"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-element"],
    boxShadow: shadowVars["--shadow-low"],
    paddingInline: spacingVars["--spacing-0-5"],
    paddingBlock: spacingVars["--spacing-0-5"],
  },
  actionBarGrouped: {
    insetBlockStart: { default: null, "@media (hover: hover)": `calc(-1 * ${spacingVars["--spacing-3"]})` },
  },
});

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
  highlighted,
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
  onEditThreadTitle,
  onJumpToMessage,
  onReact,
  onEdit,
  onRetract,
  onTogglePin,
  onForwardMessage,
  onMarkUnread,
  onSaveMessage,
  onCreateTodoFromMessage,
  onCreateRecordFromMessage,
  onAttachFileToRecord,
  onVotePoll,
  onClosePoll,
  onPeekRecord,
}: {
  message: MessageItemView;
  groupedWithPrevious?: boolean;
  highlighted?: boolean;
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
  onEditThreadTitle?: (message: MessageItemView) => void;
  onJumpToMessage?: (messageId: string) => void;
  onReact: (messageId: string, emoji: string) => void;
  onEdit: (messageId: string, body: string) => AsyncDone;
  onRetract: (messageId: string) => void;
  onTogglePin?: (messageId: string, nextPinned: boolean) => void;
  onForwardMessage?: (message: MessageItemView) => void;
  onMarkUnread?: (message: MessageItemView) => void;
  onSaveMessage?: (message: MessageItemView) => void;
  onCreateTodoFromMessage?: (message: MessageItemView) => void;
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
  const [reactionMenuOpen, setReactionMenuOpen] = useState(false);
  const [moreMenuOpen, setMoreMenuOpen] = useState(false);
  const menuOpen = reactionMenuOpen || moreMenuOpen;

  const mentionPlugins = useMentionInlinePlugins({ people, principalId });
  const attachments = message.attachments ?? [];
  const galleryItems = useMemo(
    () => attachments.map((att, idx) => toPlatformAttachment(att, idx)),
    [attachments],
  );

  const authorName = people[message.by] ?? resolveBuiltinIdentityName(message.by) ?? message.by;
  const isAuthorAgent = isAgentIdentity(message.by) || Boolean(message.caller);
  const mine = message.by === principalId;
  const retracted = Boolean(message.retractedAt);
  const threadTopic = resolveThreadTopic(message);
  const replyCount = message.replyCount ?? 0;

  if (message.kind === "system") {
    return (
      <ChatSystemMessage>
        <HStack gap={1.5} vAlign="center">
          <Text type="supporting" color="secondary">{formatMentionsText(message.body, people)}</Text>
          <TemporalValue value={message.at} kind="datetime" mode="compact" size="xs" surface="inline" />
        </HStack>
      </ChatSystemMessage>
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
  const refs = message.refs ?? [];

  const overflowItems = [
    ...(onForwardMessage
      ? [{
          id: "forward-message",
          label: t("Forward message"),
          icon: ArrowRightCircleIcon,
          onClick: () => onForwardMessage(message),
        }]
      : []),
    ...(onMarkUnread && !hideThreadButton
      ? [{
          id: "mark-unread",
          label: t("Mark as unread"),
          icon: EnvelopeIcon,
          onClick: () => onMarkUnread(message),
        }]
      : []),
    ...(onEditThreadTitle && !hideThreadButton
      ? [{
          id: "thread-title",
          label: threadTopic ? t("Edit thread title") : t("Set thread title"),
          icon: TagIcon,
          onClick: () => onEditThreadTitle(message),
        }]
      : []),
    ...(onSaveMessage
      ? [{
          id: "save-message",
          label: t("Save to bookmarks"),
          icon: BookmarkIcon,
          onClick: () => onSaveMessage(message),
        }]
      : []),
    ...(onTogglePin
      ? [{
          id: "pin",
          label: message.pinned ? t("Unpin") : t("Pin"),
          icon: BookmarkIcon,
          onClick: () => onTogglePin(message.id, !message.pinned),
        }]
      : []),
    ...(onCreateTodoFromMessage
      ? [{
          id: "create-todo",
          label: t("Create to-do"),
          icon: ClipboardDocumentCheckIcon,
          onClick: () => onCreateTodoFromMessage(message),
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

  const containerProps = reveal.getContainerProps({
    hoverDelay: 40,
    forceState: menuOpen ? "active" : undefined,
  });
  const showThreadPill = Boolean(onOpenThread) && !hideThreadButton && (replyCount > 0 || Boolean(threadTopic));
  const replyCountLabel = `${replyCount} ${replyCount === 1 ? t("reply") : t("replies")}`;
  const threadPillLabel = threadTopic
    ? replyCount > 0
      ? `${threadTopic} · ${replyCountLabel}`
      : `${threadTopic} · ${t("Open thread")}`
    : replyCountLabel;

  return (
    <HStack
      gap={2}
      vAlign="start"
      xstyle={[styles.row, menuOpen && styles.menuOpenRow, highlighted && styles.highlightedRow]}
      {...containerProps}
    >
      <VStack xstyle={styles.avatarSlot}>
        {!groupedWithPrevious ? (
          <PersonAvatar id={message.by} name={authorName} agent={isAuthorAgent} size="sm" />
        ) : (
          <HStack {...reveal.getContentRevealProps({ isLayoutPreserved: true })}>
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
                {isAuthorAgent && <Token size="sm" color="purple" label={t("AI")} />}
                {message.by.startsWith("visitor:") && <Token size="sm" color="blue" label={t("Visitor")} />}
                {message.pinned && <Token size="sm" label={t("Pinned")} />}
                <TemporalValue value={message.at} kind="datetime" mode="relative" size="xs" surface="inline" />
                {message.editedAt && !retracted && (
                  <Text type="supporting" color="secondary">{t("Edited")}</Text>
                )}
              </HStack>
            </HStack>
          )}

          {message.replyPreview && !retracted && (
            <HStack
              xstyle={styles.quoteBar}
              gap={1.5}
              vAlign="center"
              onClick={message.replyTo && onJumpToMessage ? () => onJumpToMessage(message.replyTo!) : undefined}
            >
              <Text type="supporting" weight="medium" color="secondary">
                {people[message.replyPreview.by] ?? resolveBuiltinIdentityName(message.replyPreview.by) ?? message.replyPreview.by}
              </Text>
              <Text type="supporting" color="secondary" maxLines={1}>
                {formatMentionsText(message.replyPreview.body, people) || t("Shared an attachment or record")}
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
            message.body && (!poll || message.body.trim() !== poll.question.trim()) && (
              <Markdown headingLevelStart={3} inlinePlugins={mentionPlugins}>
                {message.body}
              </Markdown>
            )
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
            <VStack gap={1.5} maxWidth={640}>
              {refs.map((ref) => (
                <ObjectCard
                  key={ref}
                  reference={ref}
                  card={cards?.[ref]}
                  loading={cardsLoading}
                  entities={entities}
                  actions={actions}
                  channelId={message.channel}
                  onPeek={onPeekRecord}
                />
              ))}
            </VStack>
          )}

          {!retracted && galleryItems.length > 0 && (
            <AttachmentGallery items={galleryItems} scale="lg" />
          )}

          {!retracted && (reactionEntries.length > 0 || showThreadPill) && (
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
              {showThreadPill && onOpenThread && (
                <Button
                  size="sm"
                  variant={threadTopic ? "secondary" : "ghost"}
                  icon={<Icon icon={ChatBubbleLeftEllipsisIcon} size="sm" />}
                  label={threadPillLabel}
                  onClick={() => onOpenThread(message)}
                />
              )}
            </HStack>
          )}
        </VStack>
      </StackItem>

      {!retracted && !editing && (
        <HStack
          {...reveal.getContentRevealProps({ isLayoutPreserved: true })}
          xstyle={[styles.actionBar, groupedWithPrevious && styles.actionBarGrouped]}
          gap={0.5}
          vAlign="center"
        >
          <IconButton
            size="sm"
            variant="ghost"
            label={t("React")}
            tooltip={`${t("React")} 👍`}
            icon={<Icon icon={HandThumbUpIcon} size="sm" />}
            onClick={() => onReact(message.id, "👍")}
          />
          <EmojiPickerPopover
            label={t("Add reaction")}
            placement="below"
            alignment="end"
            onOpenChange={setReactionMenuOpen}
            onSelect={(emoji) => onReact(message.id, emoji)}
          >
            <IconButton
              size="sm"
              variant="ghost"
              label={t("Add reaction")}
              tooltip={t("Add reaction")}
              icon={<Icon icon={FaceSmileIcon} size="sm" />}
            />
          </EmojiPickerPopover>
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
          {onForwardMessage && (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("Forward message")}
              tooltip={t("Forward message")}
              icon={<Icon icon={ArrowRightCircleIcon} size="sm" />}
              onClick={() => onForwardMessage(message)}
            />
          )}
          {onCreateTodoFromMessage && (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("Create to-do")}
              tooltip={t("Create to-do")}
              icon={<Icon icon={ClipboardDocumentCheckIcon} size="sm" />}
              onClick={() => onCreateTodoFromMessage(message)}
            />
          )}
          {onSaveMessage && (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("Save to bookmarks")}
              tooltip={t("Save to bookmarks")}
              icon={<Icon icon={BookmarkIcon} size="sm" />}
              onClick={() => onSaveMessage(message)}
            />
          )}
          <MoreMenu
            size="sm"
            alignment="end"
            label={t("More options")}
            items={overflowItems}
            onOpenChange={setMoreMenuOpen}
          />
        </HStack>
      )}
    </HStack>
  );
}
