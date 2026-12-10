import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import {
  ChatBubbleLeftEllipsisIcon,
  ChatBubbleLeftRightIcon,
  CheckIcon,
  HashtagIcon,
  LinkIcon,
  LockClosedIcon,
  PlusIcon,
  PresentationChartLineIcon,
  TagIcon,
  UserPlusIcon,
  UsersIcon,
} from "@heroicons/react/24/outline";
import { useMemo, useState } from "react";
import { t } from "../i18n";
import { navigate } from "../router";
import { formatMentionsText, PersonAvatar, TemporalValue } from "../semantic";
import { PageTitle, useGutter } from "./frame";
import {
  type AsyncDone,
  type ChannelNavItem,
  type DirectNavItem,
  resolveThreadTopic,
  useMessageCatalogActions,
  useMessageFeed,
  useMessagesSidebar,
} from "./messagesModel";

export function MessagesFeedView({ mode }: { mode: "unreads" | "threads" }) {
  const gutter = useGutter();
  const feed = useMessageFeed(mode);
  const sidebar = useMessagesSidebar();
  const { run } = useMessageCatalogActions();
  const [marking, setMarking] = useState(false);

  const items = feed.status === "ready" ? feed.data.items : [];
  const people = feed.status === "ready" ? feed.data.people ?? {} : {};
  const unreadTargets = useMemo(() => {
    if (sidebar.status !== "ready") return [];
    const chIds = sidebar.data.channels.filter((ch) => ch.unreadCount > 0).map((ch) => ch.id);
    const dmIds = sidebar.data.directs.filter((dm) => dm.unreadCount > 0).map((dm) => dm.channelId);
    return [...chIds, ...dmIds];
  }, [sidebar]);

  const markAllRead = async () => {
    if (marking || unreadTargets.length === 0) return;
    setMarking(true);
    try {
      for (const id of unreadTargets) {
        await run("work.channel.read", id, {});
      }
    } finally {
      setMarking(false);
    }
  };

  const title = mode === "unreads" ? t("Unreads") : t("Threads");
  const emptyTitle = mode === "unreads" ? t("You are all caught up") : t("No active threads");
  const emptyDesc =
    mode === "unreads"
      ? t("New mentions, direct messages, and unread channel updates appear here.")
      : t("Replies to conversations you started or joined appear here.");

  return (
    <Layout
      height="fill"
      padding={gutter}
      contentWidth={960}
      header={
        <LayoutHeader>
          <PageTitle
            title={title}
            actions={
              mode === "unreads" && unreadTargets.length > 0 ? (
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<Icon icon={CheckIcon} size="sm" />}
                  label={t("Mark all as read")}
                  isLoading={marking}
                  onClick={() => void markAllRead()}
                />
              ) : undefined
            }
          />
        </LayoutHeader>
      }
      content={
        <LayoutContent isScrollable>
          <VStack gap={3}>
            {feed.status === "loading" && (
              <VStack gap={2}>
                <Skeleton height={56} index={0} />
                <Skeleton height={56} index={1} />
                <Skeleton height={56} index={2} />
              </VStack>
            )}
            {(feed.status === "error" || feed.status === "refused") && (
              <Banner status="error" title={t("Messages could not be loaded")} description={feed.reason} />
            )}
            {feed.status === "ready" && items.length === 0 && (
              <EmptyState headingLevel={2} title={emptyTitle} description={emptyDesc} />
            )}
            {items.map((entry) => {
              const author = people[entry.message.by] ?? entry.message.by;
              const targetThread = entry.message.threadRoot || (mode === "threads" ? entry.message.id : "");
              const topic = resolveThreadTopic(entry.message);
              const replyCount = entry.message.replyCount ?? 0;
              const params = new URLSearchParams({ channel: entry.channel });
              if (targetThread) params.set("thread", targetThread);
              else params.set("focus", entry.message.id);
              const ChannelIcon =
                entry.channelKind === "direct"
                  ? UsersIcon
                  : entry.channelKind === "private"
                    ? LockClosedIcon
                    : HashtagIcon;
              return (
                <Card key={entry.id} padding={3}>
                  <VStack gap={2}>
                    <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                      <HStack gap={1.5} vAlign="center" wrap="wrap">
                        <Icon
                          icon={ChannelIcon}
                          size="sm"
                          color="secondary"
                        />
                        <Text weight="medium">{entry.channelName}</Text>
                        {topic && (
                          <HStack gap={1} vAlign="center">
                            <Icon icon={TagIcon} size="sm" color="secondary" />
                            <Text weight="semibold">{topic}</Text>
                          </HStack>
                        )}
                        {mode === "threads" && replyCount > 0 && (
                          <Badge variant="neutral" label={`${replyCount} ${replyCount === 1 ? t("reply") : t("replies")}`} />
                        )}
                        {entry.unread && <Token size="sm" color="blue" label={t("Unread")} />}
                      </HStack>
                      <TemporalValue value={entry.message.at} kind="datetime" mode="relative" size="xs" surface="inline" />
                    </HStack>
                    <HStack gap={2} vAlign="start">
                      <PersonAvatar id={entry.message.by} name={author} size="xs" />
                      <StackItem size="fill">
                        <VStack gap={0.5}>
                          <Text weight="medium">{author}</Text>
                          <Text color="secondary" maxLines={2}>
                            {formatMentionsText(entry.message.body, people) || t("Shared an attachment or record")}
                          </Text>
                        </VStack>
                      </StackItem>
                      <Button
                        size="sm"
                        variant="secondary"
                        icon={<Icon icon={ChatBubbleLeftEllipsisIcon} size="sm" />}
                        label={t("Open conversation")}
                        onClick={() => void navigate(`/messages/channels?${params.toString()}`)}
                      />
                    </HStack>
                  </VStack>
                </Card>
              );
            })}
          </VStack>
        </LayoutContent>
      }
    />
  );
}

export function MessagesDirectoryView({
  channels,
  directs,
  loading,
  errorReason,
  onNewChannel,
  onNewDirect,
  onOpenExternalBridge,
  onJoinChannel,
}: {
  channels: ChannelNavItem[];
  directs: DirectNavItem[];
  loading: boolean;
  errorReason?: string;
  onNewChannel: () => void;
  onNewDirect: () => void;
  onOpenExternalBridge?: () => void;
  onJoinChannel: (channelId: string) => AsyncDone;
}) {
  const gutter = useGutter();
  const [filter, setFilter] = useState("");
  const [joiningId, setJoiningId] = useState("");
  const needle = filter.trim().toLocaleLowerCase();

  const filteredChannels = useMemo(
    () =>
      channels.filter(
        (ch) =>
          !needle ||
          ch.name.toLocaleLowerCase().includes(needle) ||
          (ch.description ?? "").toLocaleLowerCase().includes(needle),
      ),
    [channels, needle],
  );

  const filteredDirects = useMemo(
    () => directs.filter((dm) => !needle || dm.name.toLocaleLowerCase().includes(needle)),
    [directs, needle],
  );

  const joinAndOpen = async (ch: ChannelNavItem) => {
    if (ch.joined || ch.kind === "open") {
      void navigate(`/messages/channels?channel=${encodeURIComponent(ch.id)}`);
      return;
    }
    setJoiningId(ch.id);
    try {
      await onJoinChannel(ch.id);
      void navigate(`/messages/channels?channel=${encodeURIComponent(ch.id)}`);
    } finally {
      setJoiningId("");
    }
  };

  return (
    <Layout
      height="fill"
      padding={gutter}
      contentWidth={960}
      header={
        <LayoutHeader>
          <PageTitle
            title={t("Channels")}
            actions={
              <HStack gap={2} wrap="wrap">
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<Icon icon={PresentationChartLineIcon} size="sm" />}
                  label={t("Service operations")}
                  onClick={() => void navigate("/messages/operations")}
                />
                {onOpenExternalBridge && (
                  <Button
                    size="sm"
                    variant="secondary"
                    icon={<Icon icon={LinkIcon} size="sm" />}
                    label={t("External IM bridges")}
                    onClick={onOpenExternalBridge}
                  />
                )}
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<Icon icon={ChatBubbleLeftRightIcon} size="sm" />}
                  label={t("Webchat portal")}
                  onClick={() => void navigate("/webchat")}
                />
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<Icon icon={UserPlusIcon} size="sm" />}
                  label={t("New direct message")}
                  onClick={onNewDirect}
                />
                <Button
                  size="sm"
                  variant="primary"
                  icon={<Icon icon={PlusIcon} size="sm" />}
                  label={t("New channel")}
                  onClick={onNewChannel}
                />
              </HStack>
            }
          />
        </LayoutHeader>
      }
      content={
        <LayoutContent isScrollable>
          <VStack gap={4}>
            <TextInput
              label={t("Filter channels")}
              isLabelHidden
              placeholder={t("Filter channels or people…")}
              value={filter}
              onChange={setFilter}
            />
            {errorReason && <Banner status="error" title={t("Channels could not be loaded")} description={errorReason} />}
            {loading && (
              <VStack gap={2}>
                <Skeleton height={44} index={0} />
                <Skeleton height={44} index={1} />
              </VStack>
            )}
            {!loading && filteredChannels.length === 0 && filteredDirects.length === 0 && (
              <EmptyState
                headingLevel={2}
                title={t("No channels yet")}
                description={t("Create a channel for a project, department, or approval workflow to bring business records into conversation.")}
                actions={<Button variant="primary" label={t("New channel")} onClick={onNewChannel} />}
              />
            )}
            {filteredChannels.length > 0 && (
              <List header={t("Channels")}>
                {filteredChannels.map((ch) => (
                  <ListItem
                    key={ch.id}
                    label={ch.name}
                    description={ch.description || ch.lastPreview}
                    startContent={
                      <Icon icon={ch.kind === "private" ? LockClosedIcon : HashtagIcon} size="sm" color="secondary" />
                    }
                    endContent={
                      <HStack gap={2} vAlign="center">
                        {ch.unreadCount > 0 && <Badge variant="neutral" label={String(ch.unreadCount)} />}
                        <Button
                          size="sm"
                          variant={ch.joined || ch.kind === "open" ? "ghost" : "secondary"}
                          label={ch.joined || ch.kind === "open" ? t("Open") : t("Join channel")}
                          isLoading={joiningId === ch.id}
                          onClick={() => void joinAndOpen(ch)}
                        />
                      </HStack>
                    }
                  />
                ))}
              </List>
            )}
            {filteredDirects.length > 0 && (
              <List header={t("Direct messages")}>
                {filteredDirects.map((dm) => (
                  <ListItem
                    key={dm.channelId}
                    label={dm.name}
                    description={
                      dm.isGroup && dm.memberCount
                        ? t("{count} members").replace("{count}", String(dm.memberCount))
                        : dm.statusText
                    }
                    startContent={
                      dm.isGroup
                        ? <Icon icon={UsersIcon} size="sm" color="secondary" />
                        : <PersonAvatar id={dm.memberId} name={dm.name} size="xs" />
                    }
                    href={`/messages/channels?channel=${encodeURIComponent(dm.channelId)}`}
                    endContent={dm.unreadCount > 0 ? <Badge variant="neutral" label={String(dm.unreadCount)} /> : undefined}
                  />
                ))}
              </List>
            )}
          </VStack>
        </LayoutContent>
      }
    />
  );
}
