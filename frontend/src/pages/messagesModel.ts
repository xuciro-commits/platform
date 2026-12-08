import { useCallback, useMemo } from "react";
import { type Api, type Read, request, reread, send, useRead, useSession } from "../host";
import { t } from "../i18n";
import { isAgentIdentity } from "../semantic";
import type { PlatformAttachment } from "./AttachmentGallery";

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
  isGroup?: boolean;
  participants?: string[];
  memberCount?: number;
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
  agents?: Api.MessageMemberEntry[];
};

export type CommunicableEntity = {
  id: string;
  name: string;
  avatar?: string;
  agent: boolean;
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
  localUrl?: string;
};

export type ScheduledMessageView = {
  id: string;
  channel: string;
  body?: string;
  refs?: string[];
  attachments?: MessageAttachment[];
  sendAt: string;
};

export type ComposerDraftSeed = {
  nonce: string;
  body: string;
  refs: string[];
  attachments: MessageAttachment[];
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
  scheduled?: ScheduledMessageView[];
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

export function isGroupDirectChannel(channel: { id: string; kind: ChannelKind; participants?: string[] } | undefined): boolean {
  if (!channel || channel.kind !== "direct") return false;
  return channel.id.startsWith("GDM-") || (channel.participants?.length ?? 0) > 2;
}

export function attachmentPathOf(att: MessageAttachment): string | undefined {
  const key = att.id || att.item || att.hash || "";
  return key ? `/v1/files/${encodeURIComponent(key)}` : undefined;
}

export function toPlatformAttachment(att: MessageAttachment, index = 0): PlatformAttachment {
  const key = att.id || att.item || att.hash || `${att.name}-${index}`;
  return {
    id: key,
    path: attachmentPathOf(att),
    name: att.name,
    contentType: att.mime,
    size: att.size,
    localUrl: att.localUrl,
  };
}

export function extractMentionIdsFromText(text: string): string[] {
  if (!text) return [];
  const seen = new Set<string>();
  const regex = /(^|[^A-Za-z0-9_.:/-])@([A-Za-z0-9_.:-]+)/g;
  let match: RegExpExecArray | null;
  while ((match = regex.exec(text)) !== null) {
    const id = match[2]?.trim();
    if (id) seen.add(id);
  }
  return [...seen];
}

export function removeMentionFromText(text: string, memberId: string): string {
  const escaped = memberId.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const pattern = new RegExp(`(^|[^A-Za-z0-9_.:/-])@${escaped}(?=\\s|$|[^A-Za-z0-9_.:-])\\s?`, "g");
  return text.replace(pattern, "$1").replace(/\s{2,}/g, " ");
}

export function directChannelIdFor(a: string, b: string): string {
  return a > b ? `DM-${b}--${a}` : `DM-${a}--${b}`;
}

export function isAssistantOneOnOneChannel(channelId: string): boolean {
  if (!channelId.startsWith("DM-")) return false;
  const parts = channelId.slice(3).split("--");
  return parts.length === 2 && parts.includes("assistant");
}

export function shouldTriggerBuiltinAssistant(body: string, channelId: string): boolean {
  if (isAssistantOneOnOneChannel(channelId)) return Boolean(body.trim());
  return extractMentionIdsFromText(body).includes("assistant");
}

export async function requestAssistantChannelTurn({
  channelId,
  threadRoot,
  history,
  latestBody,
}: {
  channelId: string;
  threadRoot?: string;
  history: MessageItemView[];
  latestBody: string;
}): AsyncDone {
  const recent: Api.Message[] = history
    .filter((item) => !item.retractedAt && item.kind === "text" && Boolean(item.body?.trim()))
    .slice(-12)
    .map((item) => ({
      role: item.by === "assistant" ? "assistant" : "user",
      content: (item.body ?? "").trim(),
    }));
  const cleanedLatest = removeMentionFromText(latestBody, "assistant").trim() || latestBody.trim() || t("Assistant");
  const tail = recent[recent.length - 1];
  if (!tail || tail.role !== "user" || tail.content !== latestBody.trim()) {
    recent.push({ role: "user", content: cleanedLatest });
  } else {
    recent[recent.length - 1] = { role: "user", content: cleanedLatest };
  }
  await request<Api.AssistantReply>("/v1/ai/assistant", {
    body: {
      channel: channelId,
      threadRoot,
      messages: recent,
    },
  });
  reread();
}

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

export function useCommunicableDirectory(excludeIds?: Iterable<string>): CommunicableEntity[] {
  const directory = useRead<Api.MemberOption[]>("/v1/member-directory");
  const sidebar = useMessagesSidebar();
  const excludedKey = excludeIds ? [...excludeIds].filter(Boolean).sort().join("\0") : "";
  return useMemo(() => {
    const excluded = new Set(excludedKey ? excludedKey.split("\0") : []);
    const seen = new Set<string>();
    const out: CommunicableEntity[] = [];
    const push = (entry: CommunicableEntity) => {
      if (!entry.id || excluded.has(entry.id) || seen.has(entry.id)) return;
      seen.add(entry.id);
      out.push(entry);
    };
    push({ id: "assistant", name: t("Assistant"), agent: true });
    if (sidebar.status === "ready") {
      for (const agent of sidebar.data.agents ?? []) {
        push({
          id: agent.id,
          name: agent.id === "assistant" ? t("Assistant") : agent.name || agent.id,
          avatar: agent.avatar,
          agent: isAgentIdentity(agent.id, agent.agent ?? true),
        });
      }
    }
    if (directory.status === "ready") {
      for (const member of directory.data) {
        push({
          id: member.id,
          name: member.name || member.id,
          avatar: member.avatar,
          agent: isAgentIdentity(member.id),
        });
      }
    }
    return out;
  }, [directory, sidebar, excludedKey]);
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
