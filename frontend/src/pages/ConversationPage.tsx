import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { ChatSystemMessage } from "@astryxdesign/core/Chat";
import { Divider } from "@astryxdesign/core/Divider";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutFooter, Stack, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { type Api, reasonOf, reread, useConversationRuntime, useRead } from "../host";
import { t } from "../i18n";
import { navigate, usePath, useSearch } from "../router";
import { ConversationStreamHeader, renderConversationEndPane, type RightPaneState, ScheduledQueueBar } from "./ConversationHeader";
import { ConversationActionModals, ConversationModalHost, type ScheduleDraftSeed } from "./ConversationModals";
import { ExternalIMBridgeDialog, externalChannelProvider } from "./ExternalIMBridgeDialog";
import { useGutter } from "./frame";
import { MessageComposer } from "./MessageComposer";
import { MessageRow } from "./MessageRow";
import { MessagesDirectoryView, MessagesFeedView } from "./MessagesFeedViews";
import {
  type ComposerDraftSeed,
  isAssistantOneOnOneChannel,
  isGroupDirectChannel,
  type MessageAttachment,
  type MessageItemView,
  type ScheduledMessageView,
  shouldTriggerBuiltinAssistant,
  useMessageCatalogActions,
  useMessageStream,
  useMessagesSidebar,
  useObjectCards,
  writeLocalThreadTopic,
} from "./messagesModel";

type AsyncTask = Promise<unknown>;

function ConversationStreamView({
  channelId,
  initialThreadId,
  initialFocusId,
  onOpenNewChannel,
}: {
  channelId: string;
  initialThreadId?: string;
  initialFocusId?: string;
  onOpenNewChannel: () => void;
}) {
  const gutter = useGutter();
  const toast = useToast();
  const isWebChatChannel = channelId.startsWith("WEB-");
  const extProvider = externalChannelProvider(channelId);
  const isExternalCustomer = isWebChatChannel || Boolean(extProvider);
  const [beforeSeq, setBeforeSeq] = useState<number | undefined>(undefined);
  const [replyTarget, setReplyTarget] = useState<MessageItemView | null>(null);
  const [highlightedId, setHighlightedId] = useState<string>(initialFocusId ?? "");
  const [, setTopicBump] = useState(0);
  const [runtimeArmed, setRuntimeArmed] = useState(() => isExternalCustomer || isAssistantOneOnOneChannel(channelId));
  const [rightPane, setRightPane] = useState<RightPaneState>(() =>
    initialThreadId ? { kind: "thread", rootId: initialThreadId } : isExternalCustomer ? { kind: "copilot" } : { kind: "closed" },
  );
  const [bridgeOpen, setBridgeOpen] = useState(false);
  const [pollOpen, setPollOpen] = useState(false);
  const [scheduleSeed, setScheduleSeed] = useState<ScheduleDraftSeed | null>(null);
  const [scheduledListOpen, setScheduledListOpen] = useState(false);
  const [composerSeed, setComposerSeed] = useState<ComposerDraftSeed | null>(null);
  const [editChannelOpen, setEditChannelOpen] = useState(false);
  const [inviteOpen, setInviteOpen] = useState(false);
  const [forwardSeed, setForwardSeed] = useState<MessageItemView | null>(null);
  const [todoSeed, setTodoSeed] = useState<MessageItemView | null>(null);
  const [recordSeed, setRecordSeed] = useState<MessageItemView | null>(null);
  const [attachSeed, setAttachSeed] = useState<MessageAttachment | null>(null);
  const [actionFailure, setActionFailure] = useState("");
  const lastMarkedSeq = useRef<number>(0);
  const manualUnreadHoldRef = useRef(false);
  const rowNodesRef = useRef(new Map<string, HTMLElement>());

  useEffect(() => {
    const ext = channelId.startsWith("WEB-") || Boolean(externalChannelProvider(channelId));
    setBeforeSeq(undefined);
    setReplyTarget(null);
    setComposerSeed(null);
    setActionFailure("");
    setHighlightedId(initialFocusId ?? "");
    lastMarkedSeq.current = 0;
    manualUnreadHoldRef.current = false;
    setRuntimeArmed(ext || isAssistantOneOnOneChannel(channelId));
    setRightPane(initialThreadId ? { kind: "thread", rootId: initialThreadId } : ext ? { kind: "copilot" } : { kind: "closed" });
  }, [channelId, initialThreadId, initialFocusId]);

  const jumpToMessage = useCallback((messageId: string) => {
    const node = rowNodesRef.current.get(messageId);
    setHighlightedId(messageId);
    if (node) node.scrollIntoView({ behavior: "smooth", block: "center" });
    window.setTimeout(() => setHighlightedId((cur) => (cur === messageId ? "" : cur)), 2200);
  }, []);

  const me = useRead<Api.MeView>("/v1/me");
  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const sidebar = useMessagesSidebar();
  const stream = useMessageStream(channelId, { before: beforeSeq, limit: 50 });
  const { catalog, find, run } = useMessageCatalogActions();

  const tenantId = me.status === "ready" ? me.data.tenantId : "";
  const principalId = me.status === "ready" ? me.data.principalId : "";
  const selfChannelId = sidebar.status === "ready" ? sidebar.data.selfChannelId : "";
  const sidebarChannels = sidebar.status === "ready" ? sidebar.data.channels : [];
  const sidebarDirects = sidebar.status === "ready" ? sidebar.data.directs : [];
  const entities = entitiesRead.status === "ready" ? entitiesRead.data : [];
  const actions = catalog.status === "ready" ? catalog.data : [];
  const view = stream.status === "ready" ? stream.data : undefined;
  const isSelfChannel = view?.channel.kind === "self";
  const runtimeSessionId = !isSelfChannel && (runtimeArmed || rightPane.kind === "copilot") ? channelId : null;
  const liveRuntime = useConversationRuntime(runtimeSessionId);
  const runtimeController = liveRuntime.conversation?.controller;
  const pendingConfirmCount = useMemo(
    () => (liveRuntime.conversation?.tasks ?? []).filter((entry) => entry.status === "confirmation_required").length,
    [liveRuntime.conversation?.tasks],
  );

  useEffect(() => {
    if ((runtimeController === "handoff" || pendingConfirmCount > 0) && rightPane.kind === "closed") {
      setRightPane({ kind: "copilot" });
    }
  }, [pendingConfirmCount, rightPane.kind, runtimeController]);

  const mainMessages = useMemo(() => (view ? view.messages.filter((m) => !m.threadRoot) : []), [view]);
  const scheduledItems = view?.scheduled ?? [];
  const allRefs = useMemo(
    () => [...new Set([...mainMessages.flatMap((m) => m.refs ?? []), ...scheduledItems.flatMap((s) => s.refs ?? [])])],
    [mainMessages, scheduledItems],
  );
  const cardsRead = useObjectCards(allRefs);
  const cards = cardsRead.status === "ready" ? cardsRead.data.cards : undefined;

  useEffect(() => {
    if (!view || manualUnreadHoldRef.current) return;
    const latestSeq = view.channel.lastMainSeq ?? 0;
    const readSeq = view.lastReadSeq ?? 0;
    if (latestSeq <= readSeq || latestSeq <= lastMarkedSeq.current || document.visibilityState !== "visible") return;
    const timer = window.setTimeout(() => {
      if (manualUnreadHoldRef.current) return;
      lastMarkedSeq.current = latestSeq;
      void run("work.channel.read", channelId, { seq: latestSeq }).catch(() => undefined);
    }, 800);
    return () => window.clearTimeout(timer);
  }, [view, channelId, run]);

  const isGroupDirect = isGroupDirectChannel(view?.channel);
  const directPeer = useMemo(() => {
    if (sidebar.status !== "ready" || view?.channel.kind !== "direct" || isGroupDirect) return undefined;
    return sidebar.data.directs.find((dm) => dm.channelId === channelId);
  }, [sidebar, view?.channel.kind, isGroupDirect, channelId]);

  const counterpartyName = useMemo(() => {
    if (isExternalCustomer) {
      const visitorMsg = mainMessages.find((m) => m.by.startsWith("visitor:"));
      if (visitorMsg) return view?.people?.[visitorMsg.by] ?? visitorMsg.by.slice("visitor:".length);
      return view?.channel.name?.split("·").pop()?.trim() ?? "";
    }
    return directPeer && !directPeer.agent ? directPeer.name : "";
  }, [directPeer, isExternalCustomer, mainMessages, view?.channel.name, view?.people]);

  const quietNotice = directPeer?.quietActive
    ? t("{name} has notifications paused during quiet hours.").replace("{name}", directPeer.name)
    : undefined;

  const postMessage = async (payload: {
    body: string;
    replyTo?: string;
    threadRoot?: string;
    refs: string[];
    mentions?: string[];
    attachments: MessageAttachment[];
    clientBatchId: string;
  }) => {
    setActionFailure("");
    manualUnreadHoldRef.current = false;
    if (shouldTriggerBuiltinAssistant(payload.body, channelId)) setRuntimeArmed(true);
    await run("work.message.post", `MSG-${crypto.randomUUID()}`, { channel: channelId, ...payload }, 0);
  };

  const guardAction = (fn: () => AsyncTask) => {
    setActionFailure("");
    void fn().catch((err) => setActionFailure(reasonOf(err)));
  };

  const markMessageUnread = useCallback((target: MessageItemView) => {
    manualUnreadHoldRef.current = true;
    guardAction(async () => {
      await run("work.channel.preference", channelId, { unreadOverrideSeq: target.seq });
      toast({ body: t("Marked as unread") });
    });
  }, [channelId, run, toast]);

  const saveMessageToBookmarks = useCallback((target: MessageItemView) => {
    if (!selfChannelId || view?.channel.kind === "self") return;
    const author = view?.people?.[target.by] ?? target.by;
    const sourceLabel = view?.channel.name ? `#${view.channel.name} · ${author}` : author;
    guardAction(async () => {
      await run("work.message.forward", `MSG-${crypto.randomUUID()}`, {
        sourceMessageId: target.id,
        channel: selfChannelId,
        comment: `${t("Saved from")} ${sourceLabel}`,
      }, 0);
      toast({ body: t("Saved to bookmarks") });
    });
  }, [selfChannelId, view?.channel.kind, view?.channel.name, view?.people, run, toast]);

  const restoreScheduledToDraft = useCallback(async (item: ScheduledMessageView) => {
    await run("work.scheduledmessage.cancel", item.id, {});
    setComposerSeed({ nonce: crypto.randomUUID(), body: item.body ?? "", refs: item.refs ?? [], attachments: item.attachments ?? [] });
    toast({ body: t("Restored to draft") });
  }, [run, toast]);

  const updateThreadTopic = useCallback(async (rootMessageId: string, topic: string) => {
    if (find("work.message.topic")) {
      await run("work.message.topic", rootMessageId, { topic });
      writeLocalThreadTopic(rootMessageId, topic);
      return;
    }
    writeLocalThreadTopic(rootMessageId, topic);
    setTopicBump((n) => n + 1);
    reread();
  }, [find, run]);

  const pinnedItems = useMemo(() => mainMessages.filter((m) => m.pinned && !m.retractedAt), [mainMessages]);
  const latestPinned = pinnedItems[pinnedItems.length - 1];
  const typingNames = (view?.typing ?? []).filter((id) => id !== principalId).map((id) => view?.people?.[id] ?? id);

  const toggleCopilotPane = () => {
    setRuntimeArmed(true);
    setRightPane((prev) => (prev.kind === "copilot" ? { kind: "closed" } : { kind: "copilot" }));
  };

  const takeOverConversation = () => {
    setRuntimeArmed(true);
    setRightPane({ kind: "copilot" });
    guardAction(() =>
      liveRuntime.dispatch({
        type: "control.transfer",
        channelKind: extProvider ?? (isWebChatChannel ? "webchat" : "messages"),
        channelId,
        targetController: "human",
      }),
    );
  };

  const endSlot = renderConversationEndPane({
    rightPane,
    mainMessages,
    channelId,
    counterpartyName,
    tenantId,
    principalId,
    entities,
    actions,
    view,
    onClosePane: () => setRightPane({ kind: "closed" }),
    onPeekRecord: (type, id, name) => setRightPane({ kind: "record", type, id, name }),
    onUpdateTopic: updateThreadTopic,
    onSend: postMessage,
    onReact: (msgId, emoji) => guardAction(() => run("work.message.react", msgId, { emoji })),
    onEdit: async (msgId, body) => { await run("work.message.edit", msgId, { body }); },
    onRetract: (msgId) => guardAction(() => run("work.message.retract", msgId, {})),
    onForwardMessage: (msg) => setForwardSeed(msg),
    onSaveMessage: !isSelfChannel && selfChannelId ? saveMessageToBookmarks : undefined,
    onCreateTodoFromMessage: (msg) => setTodoSeed(msg),
    onCreateRecordFromMessage: (msg) => setRecordSeed(msg),
    onAttachFileToRecord: (att) => setAttachSeed(att),
    onVotePoll: (pollId, choices) => guardAction(() => run("work.poll.vote", pollId, { choices })),
    onUpdatePreference: async (patch) => { await run("work.channel.preference", channelId, patch); },
    onEditChannelClick: () => setEditChannelOpen(true),
    onInviteClick: () => setInviteOpen(true),
    onRemoveMember: async (memberId) => { await run("work.channel.removeMember", channelId, { member: memberId }); },
    onLeaveChannel: () => guardAction(async () => { await run("work.channel.leave", channelId, {}); void navigate("/messages/channels"); }),
    onArchiveChannel: () => guardAction(async () => { await run("work.channel.archive", channelId, {}); void navigate("/messages/channels"); }),
  });

  return (
    <>
      <Layout
        height="fill"
        padding={0}
        header={
          <ConversationStreamHeader
            gutter={gutter}
            view={view}
            isSelfChannel={isSelfChannel}
            isGroupDirect={isGroupDirect}
            directPeer={directPeer}
            pinnedCount={pinnedItems.length}
            latestPinned={latestPinned}
            contextOpen={rightPane.kind === "context"}
            copilotOpen={rightPane.kind === "copilot"}
            runtimeController={runtimeController}
            pendingConfirmCount={pendingConfirmCount}
            onOpenNewChannel={onOpenNewChannel}
            onOpenExternalBridge={extProvider ? () => setBridgeOpen(true) : undefined}
            onToggleContext={() => setRightPane((prev) => (prev.kind === "context" ? { kind: "closed" } : { kind: "context" }))}
            onToggleCopilot={!isSelfChannel ? toggleCopilotPane : undefined}
            onTakeOver={!isSelfChannel ? takeOverConversation : undefined}
            onJumpToPinned={jumpToMessage}
          />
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
                  title={isSelfChannel ? t("Your personal space") : t("Start the conversation")}
                  description={
                    isSelfChannel
                      ? t("Jot down notes, draft messages, or pin #records here for quick access.")
                      : t("Mention a teammate with @ or cite any business record with # to collaborate in place.")
                  }
                />
              )}
              {mainMessages.map((msg, index) => {
                const prev = index > 0 ? mainMessages[index - 1] : undefined;
                const readCursor = view?.lastReadSeq ?? 0;
                const hasManualUnread = (view?.member?.unreadOverrideSeq ?? 0) > 0;
                const showUnreadLine = Boolean(view) && (readCursor > 0 || hasManualUnread) && msg.seq > readCursor && (!prev || prev.seq <= readCursor);
                const grouped = !showUnreadLine && Boolean(prev) && prev?.kind !== "system" && prev?.by === msg.by && Date.parse(msg.at) - Date.parse(prev.at) < 300_000;
                return (
                  <Fragment key={msg.id}>
                    {showUnreadLine && (
                      <ChatSystemMessage variant="divider">
                        <Token size="sm" color="blue" label={t("New messages")} />
                      </ChatSystemMessage>
                    )}
                    <Stack ref={(el: HTMLElement | null) => { if (el) rowNodesRef.current.set(msg.id, el); else rowNodesRef.current.delete(msg.id); }}>
                      <MessageRow
                        message={msg}
                        groupedWithPrevious={grouped}
                        highlighted={highlightedId === msg.id}
                        principalId={principalId}
                        people={view?.people ?? {}}
                        poll={msg.pollId ? view?.polls?.[msg.pollId] : undefined}
                        cards={cards}
                        cardsLoading={cardsRead.status === "loading"}
                        entities={entities}
                        actions={actions}
                        onReplyInline={(target) => setReplyTarget(target)}
                        onOpenThread={(target) => setRightPane({ kind: "thread", rootId: target.id })}
                        onEditThreadTitle={(target) => setRightPane({ kind: "thread", rootId: target.id, editTopic: true })}
                        onJumpToMessage={jumpToMessage}
                        onReact={(msgId, emoji) => guardAction(() => run("work.message.react", msgId, { emoji }))}
                        onEdit={async (msgId, body) => { await run("work.message.edit", msgId, { body }); }}
                        onRetract={(msgId) => guardAction(() => run("work.message.retract", msgId, {}))}
                        onTogglePin={(msgId, nextPinned) => guardAction(() => run("work.channel.pinMessage", channelId, { messageId: msgId, pinned: nextPinned }))}
                        onForwardMessage={(target) => setForwardSeed(target)}
                        onMarkUnread={!isSelfChannel ? markMessageUnread : undefined}
                        onSaveMessage={!isSelfChannel && selfChannelId ? saveMessageToBookmarks : undefined}
                        onCreateTodoFromMessage={(target) => setTodoSeed(target)}
                        onCreateRecordFromMessage={(target) => setRecordSeed(target)}
                        onAttachFileToRecord={(att) => setAttachSeed(att)}
                        onVotePoll={(pollId, choices) => guardAction(() => run("work.poll.vote", pollId, { choices }))}
                        onClosePoll={(pollId) => guardAction(() => run("work.poll.close", pollId, {}))}
                        onPeekRecord={(type, id, name) => setRightPane({ kind: "record", type, id, name })}
                      />
                    </Stack>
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
              <ScheduledQueueBar gutter={gutter} count={scheduledItems.length} onManage={() => setScheduledListOpen(true)} />
              <Divider />
              <VStack padding={3}>
                <MessageComposer
                  scopeKey={channelId}
                  channelId={channelId}
                  replyTo={replyTarget}
                  replyAuthorName={replyTarget ? (view.people?.[replyTarget.by] ?? replyTarget.by) : undefined}
                  quietNotice={quietNotice}
                  disabled={Boolean(view.channel.archived || (view.channel.orgUnit && !view.channel.joined && view.channel.kind === "private"))}
                  people={view.people}
                  draftSeed={composerSeed}
                  entities={entities}
                  actions={actions}
                  channelRefs={allRefs}
                  channelCards={cards}
                  channelParticipants={view.channel.participants ?? []}
                  tenantId={tenantId}
                  principalId={principalId}
                  onClearReply={() => setReplyTarget(null)}
                  onSend={postMessage}
                  onOpenPoll={() => setPollOpen(true)}
                  onOpenSchedule={(draftBody, draftRefs, draftAttachments) => setScheduleSeed({ body: draftBody, refs: draftRefs, attachments: draftAttachments })}
                />
              </VStack>
            </LayoutFooter>
          ) : undefined
        }
        end={endSlot}
      />

      {bridgeOpen && <ExternalIMBridgeDialog initialProvider={extProvider} onClose={() => setBridgeOpen(false)} />}

      <ConversationActionModals
        channelId={channelId}
        channelName={view?.channel.name}
        channelDescription={view?.channel.description}
        channelOrgUnit={view?.channel.orgUnit}
        isGroupDirect={isGroupDirect}
        isChannelOwner={view?.member?.role === "owner"}
        participants={view?.channel.participants ?? []}
        people={view?.people}
        channels={sidebarChannels}
        directs={sidebarDirects}
        selfChannelId={selfChannelId}
        scheduled={scheduledItems}
        tenantId={tenantId}
        principalId={principalId}
        entities={entities}
        actions={actions}
        allRefs={allRefs}
        cards={cards}
        pollOpen={pollOpen}
        scheduleSeed={scheduleSeed}
        scheduledListOpen={scheduledListOpen}
        editChannelOpen={editChannelOpen}
        inviteOpen={inviteOpen}
        forwardSeed={forwardSeed}
        todoSeed={todoSeed}
        recordSeed={recordSeed}
        attachSeed={attachSeed}
        onClosePoll={() => setPollOpen(false)}
        onCloseSchedule={() => setScheduleSeed(null)}
        onScheduledCreated={() => setComposerSeed({ nonce: crypto.randomUUID(), body: "", refs: [], attachments: [] })}
        onCloseScheduledList={() => setScheduledListOpen(false)}
        onRestoreScheduledDraft={restoreScheduledToDraft}
        onCloseEditChannel={() => setEditChannelOpen(false)}
        onCloseInvite={() => setInviteOpen(false)}
        onCloseForward={() => setForwardSeed(null)}
        onCloseTodo={() => setTodoSeed(null)}
        onCloseRecord={() => setRecordSeed(null)}
        onCloseAttach={() => setAttachSeed(null)}
        onRunAction={async (schema, id, payload, rev) => { await run(schema, id, payload, rev); }}
        onPostFollowUp={(payload) => guardAction(() => postMessage(payload))}
        onToast={(body) => toast({ body })}
      />
    </>
  );
}

export function MessagesUnreadsEntry() { return <MessagesFeedView mode="unreads" />; }
export function MessagesThreadsEntry() { return <MessagesFeedView mode="threads" />; }

export function MessagesSavedEntry() {
  const gutter = useGutter();
  const sidebar = useMessagesSidebar();
  const me = useRead<Api.MeView>("/v1/me");
  const [modal, setModal] = useState<"channel" | "direct" | null>(null);
  const principalId = me.status === "ready" ? me.data.principalId : "";
  if (sidebar.status === "loading") return <VStack padding={gutter} gap={2}><Skeleton height={44} index={0} /><Skeleton height={44} index={1} /></VStack>;
  if (sidebar.status !== "ready" || !sidebar.data.selfChannelId) {
    return (
      <VStack padding={gutter}>
        <EmptyState headingLevel={2} title={t("Saved messages")} description={sidebar.status === "error" || sidebar.status === "refused" ? sidebar.reason : t("Your personal memo channel will appear automatically.")} />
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
  const focusParam = params.get("focus") ?? undefined;
  const createMode = params.get("create");
  const sidebar = useMessagesSidebar();
  const me = useRead<Api.MeView>("/v1/me");
  const { run } = useMessageCatalogActions();
  const [modal, setModal] = useState<"channel" | "direct" | null>(null);
  const [bridgeOpen, setBridgeOpen] = useState(false);

  useEffect(() => {
    if (createMode === "channel" || createMode === "direct") {
      setModal(createMode);
      const next = new URLSearchParams(search);
      next.delete("create");
      const query = next.toString();
      void navigate(`${path}${query ? `?${query}` : ""}`, null, true);
    } else if (createMode === "bridge") {
      setBridgeOpen(true);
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
        <ConversationStreamView channelId={channelParam} initialThreadId={threadParam} initialFocusId={focusParam} onOpenNewChannel={() => setModal("channel")} />
      ) : (
        <MessagesDirectoryView
          channels={channels}
          directs={directs}
          loading={sidebar.status === "loading"}
          errorReason={sidebar.status === "error" || sidebar.status === "refused" ? sidebar.reason : undefined}
          onNewChannel={() => setModal("channel")}
          onNewDirect={() => setModal("direct")}
          onOpenExternalBridge={() => setBridgeOpen(true)}
          onJoinChannel={async (id) => { await run("work.channel.join", id, {}); }}
        />
      )}
      {bridgeOpen && <ExternalIMBridgeDialog onClose={() => setBridgeOpen(false)} />}
      <ConversationModalHost modal={modal} directs={directs} principalId={principalId} onClose={() => setModal(null)} />
    </>
  );
}
