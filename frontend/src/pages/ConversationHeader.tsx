import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { DrawerHeader } from "@astryxdesign/core/Drawer";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, LayoutHeader, LayoutPanel, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import {
  ArrowTopRightOnSquareIcon,
  BookmarkIcon,
  ClockIcon,
  InformationCircleIcon,
  LinkIcon,
  PlusIcon,
  SparklesIcon,
  UsersIcon,
} from "@heroicons/react/24/outline";
import type { Api } from "../host";
import { t } from "../i18n";
import { navigate } from "../router";
import { formatMentionsText } from "../semantic";
import { ChannelContextPane } from "./ChannelContextPane";
import { channelItemIcon, channelKindIcon } from "./channelIcons";
import { externalChannelProvider, externalProviderLabel } from "./ExternalIMBridgeDialog";
import { LiveConversationCopilot } from "./LiveConversationCopilot";
import { MessageThreadPane } from "./MessageThreadPane";
import type {
  AsyncDone,
  DirectNavItem,
  MessageAttachment,
  MessageItemView,
  MessageStreamView,
} from "./messagesModel";
import { SidebarToggleButton, useSidebarHeaderSlot } from "../shell/sidebarControl";
import { RecordPeek } from "./RecordPeek";

export type RightPaneState =
  | { kind: "closed" }
  | { kind: "thread"; rootId: string; editTopic?: boolean }
  | { kind: "record"; type: string; id: string; name?: string }
  | { kind: "context" }
  | { kind: "copilot" };

export function ConversationStreamHeader({
  gutter,
  view,
  isSelfChannel,
  isGroupDirect,
  directPeer,
  pinnedCount,
  latestPinned,
  contextOpen,
  copilotOpen,
  runtimeController,
  pendingConfirmCount = 0,
  onOpenNewChannel,
  onOpenExternalBridge,
  onToggleContext,
  onToggleCopilot,
  onTakeOver,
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
  copilotOpen?: boolean;
  runtimeController?: string;
  pendingConfirmCount?: number;
  onOpenNewChannel: () => void;
  onOpenExternalBridge?: () => void;
  onToggleContext: () => void;
  onToggleCopilot?: () => void;
  onTakeOver?: () => void;
  onJumpToPinned: (messageId: string) => void;
}) {
  const currentChannelId = view?.channel.id ?? "";
  const channelIcon = isSelfChannel
    ? BookmarkIcon
    : isGroupDirect
      ? UsersIcon
      : channelItemIcon(currentChannelId, view?.channel.kind);
  const memberCount = view?.channel.participants?.length ?? 0;
  const isWebChat = currentChannelId.startsWith("WEB-");
  const extProvider = externalChannelProvider(currentChannelId);
  const showExpandSidebar = useSidebarHeaderSlot();

  return (
    <LayoutHeader>
      <HStack paddingInline={gutter} paddingBlock={3} gap={2} vAlign="center" hAlign="between" wrap="wrap">
        <HStack gap={2} vAlign="center" wrap="wrap">
          {showExpandSidebar && <SidebarToggleButton mode="expand" />}
          <Icon icon={channelIcon} size="sm" color="secondary" />
          <Text as="h1" weight="semibold" size="lg">
            {isSelfChannel ? t("Saved messages") : view?.channel.name ?? t("Conversation")}
          </Text>
          {isWebChat && (
            <Token
              size="sm"
              color="blue"
              icon={<Icon icon={channelKindIcon("webchat")} size="xsm" />}
              label={t("Webchat")}
            />
          )}
          {extProvider && (
            <Token
              size="sm"
              color="blue"
              icon={<Icon icon={channelKindIcon(extProvider)} size="xsm" />}
              label={externalProviderLabel(extProvider)}
            />
          )}
          {isGroupDirect && memberCount > 0 && (
            <Token size="sm" label={t("{count} members").replace("{count}", String(memberCount))} />
          )}
          {view?.channel.archived && <Token size="sm" label={t("Archived")} />}
          {directPeer?.statusText && <Token size="sm" label={directPeer.statusText} />}
          {runtimeController === "handoff" && <Token size="sm" color="red" label={t("Handoff requested")} />}
          {runtimeController === "ai" && <Token size="sm" color="purple" label={t("AI auto-reply")} />}
          {view?.channel.description && (
            <Text type="supporting" color="secondary" maxLines={1}>{view.channel.description}</Text>
          )}
        </HStack>
        <HStack gap={1} vAlign="center">
          {runtimeController === "handoff" && onTakeOver && (
            <Button size="sm" variant="primary" label={t("Take over conversation")} onClick={onTakeOver} />
          )}
          {pendingConfirmCount > 0 && onToggleCopilot && (
            <Button size="sm" variant="secondary" label={t("Confirmation required")} onClick={onToggleCopilot} />
          )}
          {isWebChat && (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("Webchat portal")}
              tooltip={t("Webchat portal")}
              icon={<Icon icon={ArrowTopRightOnSquareIcon} size="sm" />}
              onClick={() => void navigate("/webchat")}
            />
          )}
          {extProvider && onOpenExternalBridge && (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("External IM bridges")}
              tooltip={t("External IM bridges")}
              icon={<Icon icon={LinkIcon} size="sm" />}
              onClick={onOpenExternalBridge}
            />
          )}
          {!isSelfChannel && onToggleCopilot && (
            <IconButton
              size="sm"
              variant={copilotOpen ? "secondary" : "ghost"}
              label={t("Live copilot")}
              tooltip={t("Live copilot")}
              icon={<Icon icon={SparklesIcon} size="sm" />}
              onClick={onToggleCopilot}
            />
          )}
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
  counterpartyName,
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
  counterpartyName?: string;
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
  if (rightPane.kind === "copilot") {
    const extProvider = externalChannelProvider(channelId);
    const channelKind = extProvider ?? (channelId.startsWith("WEB-") ? "webchat" : "messages");
    return (
      <LayoutPanel width={420} hasDivider padding={0} isScrollable={false} role="complementary" label={t("Live copilot")}>
        <Layout
          height="fill"
          padding={3}
          header={<DrawerHeader title={t("Live copilot")} onOpenChange={(open) => !open && onClosePane()} />}
          content={
            <LayoutContent isScrollable>
              <VStack gap={3}>
                <LiveConversationCopilot
                  sessionId={channelId}
                  channelKind={channelKind}
                  counterparty={counterpartyName}
                  entities={entities}
                  actions={actions}
                  stacked
                  onPeekRecord={onPeekRecord}
                />
              </VStack>
            </LayoutContent>
          }
        />
      </LayoutPanel>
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
