import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, LayoutHeader, LayoutPanel } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import {
  BookmarkIcon,
  ClockIcon,
  HashtagIcon,
  InformationCircleIcon,
  LockClosedIcon,
  PlusIcon,
  UserIcon,
  UsersIcon,
} from "@heroicons/react/24/outline";
import type { Api } from "../host";
import { t } from "../i18n";
import { formatMentionsText } from "../semantic";
import { ChannelContextPane } from "./ChannelContextPane";
import { MessageThreadPane } from "./MessageThreadPane";
import type {
  AsyncDone,
  DirectNavItem,
  MessageAttachment,
  MessageItemView,
  MessageStreamView,
} from "./messagesModel";
import { RecordPeek } from "./RecordPeek";

export type RightPaneState =
  | { kind: "closed" }
  | { kind: "thread"; rootId: string; editTopic?: boolean }
  | { kind: "record"; type: string; id: string; name?: string }
  | { kind: "context" };

export function ConversationStreamHeader({
  gutter,
  view,
  isSelfChannel,
  isGroupDirect,
  directPeer,
  pinnedCount,
  latestPinned,
  contextOpen,
  onOpenNewChannel,
  onToggleContext,
  onJumpToPinned,
}: {
  gutter: 3 | 4 | 6;
  view?: MessageStreamView;
  isSelfChannel: boolean;
  isGroupDirect: boolean;
  directPeer?: DirectNavItem;
  pinnedCount: number;
  latestPinned?: MessageItemView;
  contextOpen: boolean;
  onOpenNewChannel: () => void;
  onToggleContext: () => void;
  onJumpToPinned: (messageId: string) => void;
}) {
  const channelIcon = isSelfChannel
    ? BookmarkIcon
    : isGroupDirect
      ? UsersIcon
      : view?.channel.kind === "direct"
        ? UserIcon
        : view?.channel.kind === "private"
          ? LockClosedIcon
          : HashtagIcon;
  const memberCount = view?.channel.participants?.length ?? 0;

  return (
    <LayoutHeader>
      <HStack paddingInline={gutter} paddingBlock={3} gap={2} vAlign="center" hAlign="between" wrap="wrap">
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Icon icon={channelIcon} size="sm" color="secondary" />
          <Text as="h1" weight="semibold" size="lg">
            {isSelfChannel ? t("Saved messages") : view?.channel.name ?? t("Conversation")}
          </Text>
          {isGroupDirect && memberCount > 0 && (
            <Token size="sm" label={t("{count} members").replace("{count}", String(memberCount))} />
          )}
          {view?.channel.archived && <Token size="sm" label={t("Archived")} />}
          {directPeer?.statusText && <Token size="sm" label={directPeer.statusText} />}
          {view?.channel.description && (
            <Text type="supporting" color="secondary" maxLines={1}>{view.channel.description}</Text>
          )}
        </HStack>
        <HStack gap={1} vAlign="center">
          <IconButton
            size="sm"
            variant="ghost"
            label={t("New channel")}
            tooltip={t("New channel")}
            icon={<Icon icon={PlusIcon} size="sm" />}
            onClick={onOpenNewChannel}
          />
          <IconButton
            size="sm"
            variant={contextOpen ? "secondary" : "ghost"}
            label={t("Channel details")}
            tooltip={t("Channel details")}
            icon={<Icon icon={InformationCircleIcon} size="sm" />}
            onClick={onToggleContext}
          />
        </HStack>
      </HStack>
      {latestPinned && (
        <>
          <Divider />
          <HStack paddingInline={gutter} paddingBlock={1.5} gap={2} vAlign="center" hAlign="between">
            <HStack gap={1.5} vAlign="center">
              <Icon icon={BookmarkIcon} size="sm" color="secondary" />
              <Token size="sm" label={`${pinnedCount} ${t("Pinned")}`} />
              <Text type="supporting" color="secondary" maxLines={1}>
                {formatMentionsText(latestPinned.body, view?.people) || t("Shared an attachment or record")}
              </Text>
            </HStack>
            <Button size="sm" variant="ghost" label={t("View")} onClick={() => onJumpToPinned(latestPinned.id)} />
          </HStack>
        </>
      )}
      <Divider />
    </LayoutHeader>
  );
}

export function ScheduledQueueBar({
  gutter,
  count,
  onManage,
}: {
  gutter: 3 | 4 | 6;
  count: number;
  onManage: () => void;
}) {
  if (count <= 0) return null;
  return (
    <>
      <Divider />
      <HStack paddingInline={gutter} paddingBlock={1.5} gap={2} vAlign="center" hAlign="between">
        <HStack gap={1.5} vAlign="center">
          <Icon icon={ClockIcon} size="sm" color="secondary" />
          <Token size="sm" color="blue" label={t("{count} scheduled").replace("{count}", String(count))} />
        </HStack>
        <Button size="sm" variant="secondary" label={t("Manage scheduled")} onClick={onManage} />
      </HStack>
    </>
  );
}

export function renderConversationEndPane({
  rightPane,
  mainMessages,
  channelId,
  tenantId,
  principalId,
  entities,
  actions,
  view,
  onClosePane,
  onPeekRecord,
  onUpdateTopic,
  onSend,
  onReact,
  onEdit,
  onRetract,
  onForwardMessage,
  onSaveMessage,
  onCreateTodoFromMessage,
  onCreateRecordFromMessage,
  onAttachFileToRecord,
  onVotePoll,
  onUpdatePreference,
  onEditChannelClick,
  onInviteClick,
  onRemoveMember,
  onLeaveChannel,
  onArchiveChannel,
}: {
  rightPane: RightPaneState;
  mainMessages: MessageItemView[];
  channelId: string;
  tenantId: string;
  principalId: string;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  view?: MessageStreamView;
  onClosePane: () => void;
  onPeekRecord: (type: string, id: string, name?: string) => void;
  onUpdateTopic: (rootMessageId: string, topic: string) => AsyncDone;
  onSend: (payload: {
    body: string;
    replyTo?: string;
    threadRoot?: string;
    refs: string[];
    mentions?: string[];
    attachments: MessageAttachment[];
    clientBatchId: string;
  }) => AsyncDone;
  onReact: (messageId: string, emoji: string) => void;
  onEdit: (messageId: string, body: string) => AsyncDone;
  onRetract: (messageId: string) => void;
  onForwardMessage: (msg: MessageItemView) => void;
  onSaveMessage?: (msg: MessageItemView) => void;
  onCreateTodoFromMessage: (msg: MessageItemView) => void;
  onCreateRecordFromMessage: (msg: MessageItemView) => void;
  onAttachFileToRecord: (att: MessageAttachment) => void;
  onVotePoll: (pollId: string, choices: string[]) => void;
  onUpdatePreference: (patch: { muted?: boolean; pinned?: boolean; group?: string }) => AsyncDone;
  onEditChannelClick: () => void;
  onInviteClick: () => void;
  onRemoveMember: (memberId: string) => AsyncDone;
  onLeaveChannel: () => void;
  onArchiveChannel: () => void;
}) {
  if (rightPane.kind === "record") {
    return (
      <RecordPeek
        type={rightPane.type}
        id={rightPane.id}
        name={rightPane.name}
        isOpen
        surface="panel"
        hasScrim={false}
        onOpenChange={(open) => !open && onClosePane()}
      />
    );
  }
  if (rightPane.kind === "thread") {
    const rootFallback = mainMessages.find((m) => m.id === rightPane.rootId);
    return (
      <LayoutPanel width={420} hasDivider padding={0} isScrollable={false} role="complementary" label={t("Thread")}>
        <MessageThreadPane
          channelId={channelId}
          threadRootId={rightPane.rootId}
          rootFallback={rootFallback}
          autoEditTopic={rightPane.editTopic}
          tenantId={tenantId}
          principalId={principalId}
          channelParticipants={view?.channel.participants ?? []}
          entities={entities}
          actions={actions}
          onClose={onClosePane}
          onUpdateTopic={onUpdateTopic}
          onSend={onSend}
          onReact={onReact}
          onEdit={onEdit}
          onRetract={onRetract}
          onForwardMessage={onForwardMessage}
          onSaveMessage={onSaveMessage}
          onCreateTodoFromMessage={onCreateTodoFromMessage}
          onCreateRecordFromMessage={onCreateRecordFromMessage}
          onAttachFileToRecord={onAttachFileToRecord}
          onVotePoll={onVotePoll}
          onPeekRecord={onPeekRecord}
        />
      </LayoutPanel>
    );
  }
  if (rightPane.kind === "context" && view) {
    return (
      <LayoutPanel width={360} hasDivider padding={0} isScrollable={false} role="complementary" label={t("Channel details")}>
        <ChannelContextPane
          view={view}
          pref={view.member}
          principalId={principalId}
          onClose={onClosePane}
          onUpdatePreference={onUpdatePreference}
          onEditClick={onEditChannelClick}
          onInviteClick={onInviteClick}
          onRemoveMember={onRemoveMember}
          onLeaveChannel={onLeaveChannel}
          onArchiveChannel={onArchiveChannel}
        />
      </LayoutPanel>
    );
  }
  return null;
}
