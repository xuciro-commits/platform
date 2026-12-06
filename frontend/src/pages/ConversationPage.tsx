import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import {
  HStack,
  Layout,
  LayoutContent,
  LayoutFooter,
  LayoutHeader,
  LayoutPanel,
  StackItem,
  VStack,
} from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import {
  BookmarkIcon,
  HashtagIcon,
  InformationCircleIcon,
  LockClosedIcon,
  PlusIcon,
} from "@heroicons/react/24/outline";
import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import { type Api, reasonOf, useRead } from "../host";
import { t } from "../i18n";
import { navigate, usePath, useSearch } from "../router";
import { ChannelContextPane } from "./ChannelContextPane";
import { CreateChannelDialog, InviteChannelMembersDialog, NewDirectDialog } from "./ChannelDialogs";
import { useGutter } from "./frame";
import {
  AttachFileToRecordDialog,
  CreatePollDialog,
  MessageToRecordDialog,
  ScheduleMessageDialog,
} from "./MessageActionDialogs";
import { MessageComposer } from "./MessageComposer";
import { MessageRow } from "./MessageRow";
import { MessagesDirectoryView, MessagesFeedView } from "./MessagesFeedViews";
import { MessageThreadPane } from "./MessageThreadPane";
import {
  type DirectNavItem,
  type MessageAttachment,
  type MessageItemView,
  useMessageCatalogActions,
  useMessageStream,
  useMessagesSidebar,
  useObjectCards,
} from "./messagesModel";
import { RecordPeek } from "./RecordPeek";

type AsyncTask = Promise<unknown>;
type RightPaneState =
  | { kind: "closed" }
  | { kind: "thread"; rootId: string }
  | { kind: "record"; type: string; id: string; name?: string }
  | { kind: "context" };

function ConversationStreamView({
  channelId,
  initialThreadId,
  onOpenNewChannel,
}: {
  channelId: string;
  initialThreadId?: string;
  onOpenNewChannel: () => void;
}) {
  const gutter = useGutter();
  const [beforeSeq, setBeforeSeq] = useState<number | undefined>(undefined);
  const [replyTarget, setReplyTarget] = useState<MessageItemView | null>(null);
  const [rightPane, setRightPane] = useState<RightPaneState>(() =>
    initialThreadId ? { kind: "thread", rootId: initialThreadId } : { kind: "closed" },
  );
  const [pollOpen, setPollOpen] = useState(false);
  const [scheduleInitial, setScheduleInitial] = useState<string | null>(null);
  const [inviteOpen, setInviteOpen] = useState(false);
  const [recordSeed, setRecordSeed] = useState<MessageItemView | null>(null);
  const [attachSeed, setAttachSeed] = useState<MessageAttachment | null>(null);
  const [actionFailure, setActionFailure] = useState("");
  const lastMarkedSeq = useRef<number>(0);

  useEffect(() => {
    setBeforeSeq(undefined);
    setReplyTarget(null);
    setActionFailure("");
    lastMarkedSeq.current = 0;
    setRightPane(initialThreadId ? { kind: "thread", rootId: initialThreadId } : { kind: "closed" });
  }, [channelId, initialThreadId]);

  const me = useRead<Api.MeView>("/v1/me");
  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const sidebar = useMessagesSidebar();
  const stream = useMessageStream(channelId, { before: beforeSeq, limit: 50 });
  const { catalog, run } = useMessageCatalogActions();

  const principalId = me.status === "ready" ? me.data.principalId : "";
  const entities = entitiesRead.status === "ready" ? entitiesRead.data : [];
  const actions = catalog.status === "ready" ? catalog.data : [];
  const view = stream.status === "ready" ? stream.data : undefined;
  const mainMessages = useMemo(() => (view ? view.messages.filter((m) => !m.threadRoot) : []), [view]);
  const allRefs = useMemo(() => mainMessages.flatMap((m) => m.refs ?? []), [mainMessages]);
  const cardsRead = useObjectCards(allRefs);
  const cards = cardsRead.status === "ready" ? cardsRead.data.cards : undefined;

  useEffect(() => {
    if (!view) return;
    const latestSeq = view.channel.lastMainSeq ?? 0;
    const readSeq = view.lastReadSeq ?? 0;
    if (latestSeq <= readSeq || latestSeq <= lastMarkedSeq.current || document.visibilityState !== "visible") return;
    const timer = window.setTimeout(() => {
      lastMarkedSeq.current = latestSeq;
      void run("work.channel.read", channelId, { seq: latestSeq }).catch(() => undefined);
    }, 800);
    return () => window.clearTimeout(timer);
  }, [view, channelId, run]);

  const directPeer = useMemo(() => {
    if (sidebar.status !== "ready" || view?.channel.kind !== "direct") return undefined;
    return sidebar.data.directs.find((dm) => dm.channelId === channelId);
  }, [sidebar, view?.channel.kind, channelId]);

  const quietNotice = directPeer?.quietActive
    ? t("{name} has notifications paused during quiet hours.").replace("{name}", directPeer.name)
    : undefined;

  const postMessage = async (payload: {
    body: string;
    replyTo?: string;
    threadRoot?: string;
    refs: string[];
    attachments: MessageAttachment[];
    clientBatchId: string;
  }) => {
    setActionFailure("");
    await run("work.message.post", `MSG-${crypto.randomUUID()}`, {
      channel: channelId,
      body: payload.body,
      replyTo: payload.replyTo,
      threadRoot: payload.threadRoot,
      refs: payload.refs,
      attachments: payload.attachments,
      clientBatchId: payload.clientBatchId,
    }, 0);
  };

  const guardAction = (fn: () => AsyncTask) => {
    setActionFailure("");
    void fn().catch((err) => setActionFailure(reasonOf(err)));
  };

  const endSlot = useMemo(() => {
    if (rightPane.kind === "record") {
      return (
        <RecordPeek
          type={rightPane.type}
          id={rightPane.id}
          name={rightPane.name}
          isOpen
          surface="panel"
          hasScrim={false}
          onOpenChange={(open) => !open && setRightPane({ kind: "closed" })}
        />
      );
    }
    if (rightPane.kind === "thread") {
      const rootFallback = mainMessages.find((m) => m.id === rightPane.rootId);
      return (
        <LayoutPanel width={400} hasDivider padding={0} isScrollable={false} role="complementary" label={t("Thread")}>
          <MessageThreadPane
            channelId={channelId}
            threadRootId={rightPane.rootId}
            rootFallback={rootFallback}
            principalId={principalId}
            entities={entities}
            actions={actions}
            onClose={() => setRightPane({ kind: "closed" })}
            onSend={postMessage}
            onReact={(msgId, emoji) => guardAction(() => run("work.message.react", msgId, { emoji }))}
            onEdit={async (msgId, body) => { await run("work.message.edit", msgId, { body }); }}
            onRetract={(msgId) => guardAction(() => run("work.message.retract", msgId, {}))}
            onCreateRecordFromMessage={(msg) => setRecordSeed(msg)}
            onAttachFileToRecord={(att) => setAttachSeed(att)}
            onVotePoll={(pollId, choices) => guardAction(() => run("work.poll.vote", pollId, { choices }))}
            onPeekRecord={(type, id, name) => setRightPane({ kind: "record", type, id, name })}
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
            onClose={() => setRightPane({ kind: "closed" })}
            onUpdatePreference={async (patch) => { await run("work.channel.preference", channelId, patch); }}
            onInviteClick={() => setInviteOpen(true)}
            onLeaveChannel={() => guardAction(async () => {
              await run("work.channel.leave", channelId, {});
              void navigate("/messages/channels");
            })}
            onArchiveChannel={() => guardAction(async () => {
              await run("work.channel.archive", channelId, {});
              void navigate("/messages/channels");
            })}
          />
        </LayoutPanel>
      );
    }
    return null;
  }, [rightPane, mainMessages, channelId, principalId, entities, actions, view, run]);

  const channelIcon = view?.channel.kind === "self" ? BookmarkIcon : view?.channel.kind === "private" ? LockClosedIcon : HashtagIcon;
  const typingNames = (view?.typing ?? []).filter((id) => id !== principalId).map((id) => view?.people?.[id] ?? id);

  return (
    <>
      <Layout
        height="fill"
        padding={0}
        header={
          <LayoutHeader>
            <HStack paddingInline={gutter} paddingBlock={3} gap={2} vAlign="center" hAlign="between" wrap="wrap">
              <HStack gap={2} vAlign="center" wrap="wrap">
                <Icon icon={channelIcon} size="sm" color="secondary" />
                <Text as="h1" weight="semibold" size="lg">
                  {view?.channel.kind === "self" ? t("Saved messages") : view?.channel.name ?? t("Conversation")}
                </Text>
                {view?.channel.archived && <Token size="sm" label={t("Archived")} />}
                {directPeer?.statusText && <Token size="sm" label={directPeer.statusText} />}
                {view?.channel.description && (
                  <Text type="supporting" color="secondary" maxLines={1}>{view.channel.description}</Text>
                )}
              </HStack>
              <HStack gap={1} vAlign="center">
                <IconButton size="sm" variant="ghost" label={t("New channel")} tooltip={t("New channel")} icon={<Icon icon={PlusIcon} size="sm" />} onClick={onOpenNewChannel} />
                <IconButton
                  size="sm"
                  variant={rightPane.kind === "context" ? "secondary" : "ghost"}
                  label={t("Channel details")}
                  tooltip={t("Channel details")}
                  icon={<Icon icon={InformationCircleIcon} size="sm" />}
                  onClick={() => setRightPane((prev) => (prev.kind === "context" ? { kind: "closed" } : { kind: "context" }))}
                />
              </HStack>
            </HStack>
            <Divider />
          </LayoutHeader>
        }
        content={
          <LayoutContent isScrollable>
            <VStack padding={gutter} gap={1}>
              {actionFailure && <Banner status="error" title={t("Not done")} description={actionFailure} />}
              {stream.status === "loading" && !view && (
                <VStack gap={2}>
                  <Skeleton height={44} index={0} />
                  <Skeleton height={44} index={1} />
                  <Skeleton height={44} index={2} />
                </VStack>
              )}
              {(stream.status === "error" || stream.status === "refused") && (
                <EmptyState
                  headingLevel={2}
                  title={t("Conversation unavailable")}
                  description={stream.reason}
                  actions={<Button variant="secondary" label={t("Browse channels")} onClick={() => void navigate("/messages/channels")} />}
                />
              )}
              {view?.hasOlder && mainMessages.length > 0 && (
                <HStack hAlign="center" paddingBlock={2}>
                  <Button size="sm" variant="ghost" label={t("Load earlier messages")} onClick={() => setBeforeSeq(mainMessages[0].seq)} />
                </HStack>
              )}
              {view && mainMessages.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={view.channel.kind === "self" ? t("Your personal space") : t("Start the conversation")}
                  description={
                    view.channel.kind === "self"
                      ? t("Jot down notes, draft messages, or pin #records here for quick access.")
                      : t("Mention a teammate with @ or cite any business record with # to collaborate in place.")
                  }
                />
              )}
              {mainMessages.map((msg, index) => {
                const prev = index > 0 ? mainMessages[index - 1] : undefined;
                const showUnreadLine = Boolean(view) && (view?.lastReadSeq ?? 0) > 0 && msg.seq > (view?.lastReadSeq ?? 0) && (!prev || prev.seq <= (view?.lastReadSeq ?? 0));
                const grouped = !showUnreadLine && Boolean(prev) && prev?.kind !== "system" && prev?.by === msg.by && Date.parse(msg.at) - Date.parse(prev.at) < 300_000;
                return (
                  <Fragment key={msg.id}>
                    {showUnreadLine && (
                      <HStack gap={2} vAlign="center" paddingBlock={1.5}>
                        <StackItem size="fill"><Divider /></StackItem>
                        <Token size="sm" color="blue" label={t("New messages")} />
                        <StackItem size="fill"><Divider /></StackItem>
                      </HStack>
                    )}
                    <MessageRow
                      message={msg}
                      groupedWithPrevious={grouped}
                      principalId={principalId}
                      people={view?.people ?? {}}
                      poll={msg.pollId ? view?.polls?.[msg.pollId] : undefined}
                      cards={cards}
                      cardsLoading={cardsRead.status === "loading"}
                      entities={entities}
                      actions={actions}
                      onReplyInline={(target) => setReplyTarget(target)}
                      onOpenThread={(target) => setRightPane({ kind: "thread", rootId: target.id })}
                      onReact={(msgId, emoji) => guardAction(() => run("work.message.react", msgId, { emoji }))}
                      onEdit={async (msgId, body) => { await run("work.message.edit", msgId, { body }); }}
                      onRetract={(msgId) => guardAction(() => run("work.message.retract", msgId, {}))}
                      onTogglePin={(msgId, nextPinned) => guardAction(() => run("work.channel.pinMessage", channelId, { messageId: msgId, pinned: nextPinned }))}
                      onCreateRecordFromMessage={(target) => setRecordSeed(target)}
                      onAttachFileToRecord={(att) => setAttachSeed(att)}
                      onVotePoll={(pollId, choices) => guardAction(() => run("work.poll.vote", pollId, { choices }))}
                      onClosePoll={(pollId) => guardAction(() => run("work.poll.close", pollId, {}))}
                      onPeekRecord={(type, id, name) => setRightPane({ kind: "record", type, id, name })}
                    />
                  </Fragment>
                );
              })}
              {typingNames.length > 0 && (
                <HStack paddingInline={3} paddingBlock={1}>
                  <Text type="supporting" color="secondary">{t("{names} typing…").replace("{names}", typingNames.join(", "))}</Text>
                </HStack>
              )}
            </VStack>
          </LayoutContent>
        }
        footer={
          view ? (
            <LayoutFooter>
              <Divider />
              <VStack padding={3}>
                <MessageComposer
                  scopeKey={channelId}
                  channelId={channelId}
                  replyTo={replyTarget}
                  quietNotice={quietNotice}
                  disabled={Boolean(view.channel.archived || (view.channel.orgUnit && !view.channel.joined && view.channel.kind === "private"))}
                  onClearReply={() => setReplyTarget(null)}
                  onSend={postMessage}
                  onOpenPoll={() => setPollOpen(true)}
                  onOpenSchedule={(draftBody) => setScheduleInitial(draftBody)}
                />
              </VStack>
            </LayoutFooter>
          ) : undefined
        }
        end={endSlot}
      />

      {pollOpen && (
        <CreatePollDialog
          onClose={() => setPollOpen(false)}
          onSubmit={async (pollPayload) => {
            await run("work.poll.create", `POLL-${crypto.randomUUID()}`, { channel: channelId, ...pollPayload }, 0);
          }}
        />
      )}
      {scheduleInitial !== null && (
        <ScheduleMessageDialog
          initialBody={scheduleInitial}
          onClose={() => setScheduleInitial(null)}
          onSubmit={async ({ body, sendAt }) => {
            await run("work.scheduledmessage.create", `SMSG-${crypto.randomUUID()}`, { channel: channelId, body, sendAt }, 0);
          }}
        />
      )}
      {inviteOpen && view && (
        <InviteChannelMembersDialog
          channelId={channelId}
          existingMembers={view.channel.participants ?? []}
          onClose={() => setInviteOpen(false)}
          onDone={() => setInviteOpen(false)}
        />
      )}
      {recordSeed && (
        <MessageToRecordDialog
          message={recordSeed}
          entities={entities}
          actions={actions}
          onClose={() => setRecordSeed(null)}
          onCreated={(createdType, createdId) => {
            const origin = recordSeed;
            setRecordSeed(null);
            guardAction(() => postMessage({
              body: t("Created record from message"),
              replyTo: origin.id,
              refs: [`${createdType}/${createdId}`],
              attachments: [],
              clientBatchId: crypto.randomUUID(),
            }));
          }}
        />
      )}
      {attachSeed && (
        <AttachFileToRecordDialog
          attachment={attachSeed}
          actions={actions}
          onClose={() => setAttachSeed(null)}
          onAttached={(target) => {
            setAttachSeed(null);
            guardAction(() => postMessage({
              body: t("Attached file to record"),
              refs: [target],
              attachments: [],
              clientBatchId: crypto.randomUUID(),
            }));
          }}
        />
      )}
    </>
  );
}

function ConversationModalHost({
  modal,
  directs,
  principalId,
  onClose,
}: {
  modal: "channel" | "direct" | null;
  directs: DirectNavItem[];
  principalId: string;
  onClose: () => void;
}) {
  if (modal === "channel") {
    return (
      <CreateChannelDialog
        onClose={onClose}
        onCreated={(id) => {
          onClose();
          void navigate(`/messages/channels?channel=${encodeURIComponent(id)}`);
        }}
      />
    );
  }
  if (modal === "direct") {
    return (
      <NewDirectDialog
        existingDirects={directs}
        principalId={principalId}
        onClose={onClose}
        onOpened={(id) => {
          onClose();
          void navigate(`/messages/channels?channel=${encodeURIComponent(id)}`);
        }}
      />
    );
  }
  return null;
}

export function MessagesUnreadsEntry() {
  return <MessagesFeedView mode="unreads" />;
}

export function MessagesThreadsEntry() {
  return <MessagesFeedView mode="threads" />;
}

export function MessagesSavedEntry() {
  const gutter = useGutter();
  const sidebar = useMessagesSidebar();
  const me = useRead<Api.MeView>("/v1/me");
  const [modal, setModal] = useState<"channel" | "direct" | null>(null);
  const principalId = me.status === "ready" ? me.data.principalId : "";

  if (sidebar.status === "loading") {
    return (
      <VStack padding={gutter} gap={2}>
        <Skeleton height={44} index={0} />
        <Skeleton height={44} index={1} />
      </VStack>
    );
  }
  if (sidebar.status !== "ready" || !sidebar.data.selfChannelId) {
    return (
      <VStack padding={gutter}>
        <EmptyState
          headingLevel={2}
          title={t("Saved messages")}
          description={sidebar.status === "error" || sidebar.status === "refused" ? sidebar.reason : t("Your personal memo channel will appear automatically.")}
        />
      </VStack>
    );
  }
  return (
    <>
      <ConversationStreamView channelId={sidebar.data.selfChannelId} onOpenNewChannel={() => setModal("channel")} />
      <ConversationModalHost modal={modal} directs={sidebar.data.directs} principalId={principalId} onClose={() => setModal(null)} />
    </>
  );
}

export function MessagesChannelsEntry() {
  const path = usePath();
  const search = useSearch();
  const params = useMemo(() => new URLSearchParams(search), [search]);
  const channelParam = params.get("channel") ?? "";
  const threadParam = params.get("thread") ?? undefined;
  const createMode = params.get("create");

  const sidebar = useMessagesSidebar();
  const me = useRead<Api.MeView>("/v1/me");
  const { run } = useMessageCatalogActions();
  const [modal, setModal] = useState<"channel" | "direct" | null>(null);

  useEffect(() => {
    if (createMode === "channel" || createMode === "direct") {
      setModal(createMode);
      const next = new URLSearchParams(search);
      next.delete("create");
      const query = next.toString();
      void navigate(`${path}${query ? `?${query}` : ""}`, null, true);
    }
  }, [createMode, path, search]);

  const principalId = me.status === "ready" ? me.data.principalId : "";
  const directs = sidebar.status === "ready" ? sidebar.data.directs : [];
  const channels = sidebar.status === "ready" ? sidebar.data.channels : [];

  return (
    <>
      {channelParam ? (
        <ConversationStreamView channelId={channelParam} initialThreadId={threadParam} onOpenNewChannel={() => setModal("channel")} />
      ) : (
        <MessagesDirectoryView
          channels={channels}
          directs={directs}
          loading={sidebar.status === "loading"}
          errorReason={sidebar.status === "error" || sidebar.status === "refused" ? sidebar.reason : undefined}
          onNewChannel={() => setModal("channel")}
          onNewDirect={() => setModal("direct")}
          onJoinChannel={async (id) => { await run("work.channel.join", id, {}); }}
        />
      )}
      <ConversationModalHost modal={modal} directs={directs} principalId={principalId} onClose={() => setModal(null)} />
    </>
  );
}
