import { useCallback, useMemo } from "react";
import { type Api, type Read, request, reread, send, useRead, useSession } from "../host";

export type AsyncDone = Promise<void>;
export type ChannelKind = "open" | "public" | "private" | "direct" | "self";

export type ChannelNavItem = {
  id: string;
  name: string;
  description?: string;
  kind: ChannelKind;
  orgUnit?: string;
  archived?: boolean;
  pinned?: boolean;
  muted?: boolean;
  group?: string;
  joined?: boolean;
  unreadCount: number;
  mentionCount: number;
  lastMainSeq: number;
  lastMessageAt?: string;
  lastPreview?: string;
};

export type DirectNavItem = {
  channelId: string;
  memberId: string;
  name: string;
  avatar?: string;
  agent?: boolean;
  online?: boolean;
  statusText?: string;
  statusTone?: "neutral" | "info" | "warning";
  statusUntil?: string;
  quietActive?: boolean;
  unreadCount: number;
};

export type MessagesSummaryView = {
  unreadChannels: number;
  unreadDirect: number;
  unreadMentions: number;
};

export type MessagesSidebarView = {
  selfChannelId: string;
  channels: ChannelNavItem[];
  directs: DirectNavItem[];
};

export type MessageAttachment = {
  mediaSet?: string;
  item?: string;
  hash?: string;
  id?: string;
  name: string;
  mime: string;
  size: number;
  width?: number;
  height?: number;
};

export type PollOptionView = {
  id: string;
  label: string;
  count: number;
  voters?: string[];
};

export type PollView = {
  id: string;
  channel: string;
  messageId: string;
  question: string;
  options: PollOptionView[];
  maxChoices: number;
  anonymous?: boolean;
  closesAt?: string;
  closed?: boolean;
  totalVotes: number;
  myVotes?: string[];
};

export type MessageItemView = {
  id: string;
  channel: string;
  seq: number;
  by: string;
  at: string;
  kind: "text" | "poll" | "system" | "question";
  body?: string;
  replyTo?: string;
  replyPreview?: { by: string; body: string };
  threadRoot?: string;
  threadTopic?: string;
  replyCount?: number;
  lastReplyAt?: string;
  repliers?: string[];
  refs?: string[];
  mentions?: string[];
  attachments?: MessageAttachment[];
  reactions?: Record<string, string[]>;
  pollId?: string;
  questionId?: string;
  caller?: Api.AICaller;
  editedAt?: string;
  retractedAt?: string;
  pinned?: boolean;
};

export type ChannelMemberPref = {
  role?: "owner" | "member";
  lastReadSeq: number;
  unreadOverrideSeq?: number;
  muted?: boolean;
  pinned?: boolean;
  group?: string;
};

export type MessageStreamView = {
  channel: ChannelNavItem & { participants?: string[]; pinnedMessages?: string[] };
  member?: ChannelMemberPref;
  lastReadSeq: number;
  messages: MessageItemView[];
  polls?: Record<string, PollView>;
  people?: Record<string, string>;
  typing?: string[];
  hasOlder?: boolean;
  hasNewer?: boolean;
};

export type MessageFeedItem = {
  id: string;
  channel: string;
  channelName: string;
  channelKind: ChannelKind;
  message: MessageItemView;
  unread?: boolean;
};

export type MessageFeedPage = {
  items: MessageFeedItem[];
  people?: Record<string, string>;
  nextCursor?: string;
};

export type ObjectCardItem = {
  ref: string;
  type: string;
  id: string;
  readable: boolean;
  reason?: string;
  archived?: boolean;
  revision?: number;
  values?: Record<string, unknown>;
  refs?: Record<string, Record<string, string>>;
  restricted?: string[];
  actions?: Api.RecordAction[];
};

export type ObjectCardsAnswer = {
  cards: Record<string, ObjectCardItem>;
};

export function isCiteableRecordType(type: string): boolean {
  if (!type || type.startsWith("platform.") || type.startsWith("build.") || type.startsWith("files.") || type.startsWith("enterprise.")) {
    return false;
  }
  if (type.startsWith("work.")) {
    return type === "work.task" || type === "work.approval";
  }
  return true;
}

export function readLocalThreadTopic(messageId: string): string {
  if (!messageId) return "";
  try {
    return localStorage.getItem(`platform:thread-topic:${messageId}`) ?? "";
  } catch {
    return "";
  }
}

export function writeLocalThreadTopic(messageId: string, topic: string) {
  if (!messageId) return;
  try {
    const trimmed = topic.trim();
    if (trimmed) localStorage.setItem(`platform:thread-topic:${messageId}`, trimmed);
    else localStorage.removeItem(`platform:thread-topic:${messageId}`);
  } catch {
    return;
  }
}

export function resolveThreadTopic(message: MessageItemView | undefined): string {
  if (!message) return "";
  return message.threadTopic || readLocalThreadTopic(message.id);
}

export function useMessagesSummary(): MessagesSummaryView {
  const read = useRead<MessagesSummaryView>("/v1/messages/summary");
  return read.status === "ready" ? read.data : { unreadChannels: 0, unreadDirect: 0, unreadMentions: 0 };
}

export function useMessagesSidebar(): Read<MessagesSidebarView> {
  return useRead<MessagesSidebarView>("/v1/messages/sidebar");
}

export function useMessageStream(channelId: string | null, opts?: { thread?: string; before?: number; limit?: number }): Read<MessageStreamView> {
  const path = useMemo(() => {
    if (!channelId) return null;
    const params = new URLSearchParams({ channel: channelId, limit: String(opts?.limit ?? 50) });
    if (opts?.thread) params.set("thread", opts.thread);
    if (opts?.before && opts.before > 0) params.set("before", String(opts.before));
    return `/v1/messages/stream?${params.toString()}`;
  }, [channelId, opts?.thread, opts?.before, opts?.limit]);
  return useRead<MessageStreamView>(path);
}

export function useMessageFeed(tab: "unreads" | "threads"): Read<MessageFeedPage> {
  return useRead<MessageFeedPage>(`/v1/messages/feed?tab=${tab}&limit=50`);
}

export function useObjectCards(refs: string[]): Read<ObjectCardsAnswer> {
  const unique = useMemo(() => [...new Set(refs.filter((entry) => entry.includes("/")))].sort(), [refs]);
  const body = useMemo(() => (unique.length > 0 ? { refs: unique } : undefined), [unique]);
  return useRead<ObjectCardsAnswer>(unique.length > 0 ? "/v1/messages/object-cards" : null, body);
}

export function readDraft(scopeKey: string): string {
  if (!scopeKey) return "";
  try {
    return sessionStorage.getItem(`platform:msg-draft:${scopeKey}`) ?? "";
  } catch {
    return "";
  }
}

export function writeDraft(scopeKey: string, value: string) {
  if (!scopeKey) return;
  try {
    if (value) sessionStorage.setItem(`platform:msg-draft:${scopeKey}`, value);
    else sessionStorage.removeItem(`platform:msg-draft:${scopeKey}`);
  } catch {
    return;
  }
}

export function sendTypingSignal(channel: string, kind: "typing" | "viewing") {
  if (!channel) return;
  void request("/v1/messages/ephemeral", { body: { channel, kind } }).catch(() => undefined);
}

export function useMessageCatalogActions() {
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const session = useSession();
  const find = useCallback(
    (schema: string) => (catalog.status === "ready" ? catalog.data.find((entry) => entry.schema === schema) : undefined),
    [catalog],
  );
  const run = useCallback(
    async (schema: string, targetId: string, payload: Record<string, unknown>, revision?: number) => {
      const action = find(schema);
      if (!action) throw new Error(schema);
      const result = await send(action, targetId, payload, revision);
      reread();
      return result;
    },
    [find],
  );
  return { catalog, session, find, run };
}
