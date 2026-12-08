import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { FileInput } from "@astryxdesign/core/FileInput";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { Token } from "@astryxdesign/core/Token";
import {
  AtSymbolIcon,
  ChartBarSquareIcon,
  ClockIcon,
  HashtagIcon,
  PaperAirplaneIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import { type KeyboardEvent, useEffect, useMemo, useRef, useState } from "react";
import { type Api, reasonOf, request, useRead } from "../host";
import { t } from "../i18n";
import {
  type ComposerSuggestion,
  MessageComposerPicker,
  MessageComposerTokens,
} from "./MessageComposerPicker";
import {
  type AsyncDone,
  type MessageAttachment,
  type MessageItemView,
  type ObjectCardItem,
  readDraft,
  sendTypingSignal,
  useObjectCards,
  writeDraft,
} from "./messagesModel";
import { useRecordSuggestions } from "./useRecordSuggestions";

type TokenTrigger = { kind: "@" | "#" | "/"; start: number; end: number; query: string };

function findComposerTrigger(value: string, cursor: number): TokenTrigger | null {
  const head = value.slice(0, cursor);
  const slash = /^\/([a-z0-9-]*)$/i.exec(head);
  if (slash) return { kind: "/", start: 0, end: cursor, query: slash[1] };
  const mention = /(?:^|\s)@([^\s@]*)$/.exec(head);
  if (mention) {
    const start = head.lastIndexOf("@");
    return start >= 0 ? { kind: "@", start, end: cursor, query: mention[1] } : null;
  }
  const hash = /(?:^|\s)#([^\s#]*)$/.exec(head);
  if (hash) {
    const start = head.lastIndexOf("#");
    return start >= 0 ? { kind: "#", start, end: cursor, query: hash[1] } : null;
  }
  return null;
}

export function MessageComposer({
  scopeKey,
  channelId,
  threadRoot,
  replyTo,
  replyAuthorName,
  quietNotice,
  disabled,
  entities = [],
  actions = [],
  channelRefs = [],
  channelCards,
  channelParticipants = [],
  tenantId,
  principalId,
  onClearReply,
  onSend,
  onOpenPoll,
  onOpenSchedule,
}: {
  scopeKey: string;
  channelId: string;
  threadRoot?: string;
  replyTo?: MessageItemView | null;
  replyAuthorName?: string;
  quietNotice?: string;
  disabled?: boolean;
  entities?: Api.EntityInfo[];
  actions?: Api.Action[];
  channelRefs?: string[];
  channelCards?: Record<string, ObjectCardItem>;
  channelParticipants?: string[];
  tenantId?: string;
  principalId?: string;
  onClearReply?: () => void;
  onSend: (payload: {
    body: string;
    replyTo?: string;
    threadRoot?: string;
    refs: string[];
    mentions?: string[];
    attachments: MessageAttachment[];
    clientBatchId: string;
  }) => AsyncDone;
  onOpenPoll?: () => void;
  onOpenSchedule?: (body: string, refs: string[], attachments: MessageAttachment[]) => void;
}) {
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const lastTypingAt = useRef(0);
  const [body, setBody] = useState(() => readDraft(scopeKey));
  const [caret, setCaret] = useState(0);
  const [activeIdx, setActiveIdx] = useState(0);
  const [dismissedAt, setDismissedAt] = useState<number | null>(null);
  const [selectedRecordType, setSelectedRecordType] = useState("all");
  const [refs, setRefs] = useState<string[]>([]);
  const [refTitles, setRefTitles] = useState<Record<string, string>>({});
  const [mentionAll, setMentionAll] = useState(false);
  const [attachments, setAttachments] = useState<MessageAttachment[]>([]);
  const [uploading, setUploading] = useState(false);
  const [sending, setSending] = useState(false);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    setBody(readDraft(scopeKey));
    setRefs([]);
    setRefTitles({});
    setMentionAll(false);
    setAttachments([]);
    setFailure("");
    setSelectedRecordType("all");
  }, [scopeKey]);

  useEffect(() => {
    if (replyTo) inputRef.current?.focus();
  }, [replyTo]);

  const directory = useRead<Api.MemberOption[]>("/v1/member-directory");
  const trigger = findComposerTrigger(body, caret);
  const isPickerOpen = Boolean(trigger) && trigger?.start !== dismissedAt;
  const isRecordPickerOpen = isPickerOpen && trigger?.kind === "#";
  const needle = trigger?.query.trim().toLocaleLowerCase() ?? "";

  useEffect(() => {
    if (!isRecordPickerOpen) setSelectedRecordType("all");
  }, [isRecordPickerOpen]);

  const { typeChips, items: recordItems, loading: recordLoading } = useRecordSuggestions({
    open: isRecordPickerOpen,
    query: trigger?.kind === "#" ? trigger.query : "",
    selectedType: selectedRecordType,
    entities,
    actions,
    channelRefs,
    channelCards,
    tenantId,
    principalId,
    excludeRefs: refs,
  });

  const attachedCardsRead = useObjectCards(refs);
  const attachedCards = attachedCardsRead.status === "ready" ? attachedCardsRead.data.cards : channelCards;
  const participantSet = useMemo(() => new Set(channelParticipants), [channelParticipants]);

  const suggestions = useMemo<ComposerSuggestion[]>(() => {
    if (!trigger || trigger.start === dismissedAt) return [];
    if (trigger.kind === "@") {
      const list: ComposerSuggestion[] = [];
      const peerCount = channelParticipants.filter((id) => id && id !== principalId && !id.startsWith("app:")).length;
      if (peerCount > 0 && (!needle || "channel".startsWith(needle) || "all".startsWith(needle) || "here".startsWith(needle))) {
        list.push({
          id: "member:channel",
          kind: "member",
          label: t("Everyone in channel"),
          subtitle: "@channel",
          memberId: "channel",
          isChannelAll: true,
        });
      }
      if (!needle || "assistant".includes(needle) || t("Assistant").toLocaleLowerCase().includes(needle)) {
        list.push({
          id: "member:assistant",
          kind: "member",
          label: t("Assistant"),
          subtitle: "@assistant",
          memberId: "assistant",
          isAgent: true,
        });
      }
      const members = directory.status === "ready" ? directory.data : [];
      const sortedMembers = [...members]
        .filter((m) => m.id !== principalId)
        .sort((a, b) => Number(participantSet.has(b.id)) - Number(participantSet.has(a.id)));
      for (const member of sortedMembers) {
        if (needle && !member.name.toLocaleLowerCase().includes(needle) && !member.id.toLocaleLowerCase().includes(needle)) {
          continue;
        }
        const inChannel = participantSet.has(member.id);
        list.push({
          id: `member:${member.id}`,
          kind: "member",
          label: member.name,
          subtitle: inChannel ? `@${member.id} · ${t("In channel")}` : `@${member.id}`,
          memberId: member.id,
          inChannel,
        });
        if (list.length >= 8) break;
      }
      return list;
    }
    if (trigger.kind === "#") {
      return recordItems.map((hit): ComposerSuggestion => ({
        id: `record:${hit.ref}`,
        kind: "record",
        label: hit.title,
        subtitle: hit.subtitle,
        ref: hit.ref,
        type: hit.type,
        badge: hit.source === "channel" ? t("In conversation") : hit.source === "recent" ? t("Recent") : undefined,
      }));
    }
    const cmds: ComposerSuggestion[] = [];
    if (onOpenPoll && (!needle || "poll".startsWith(needle))) {
      cmds.push({ id: "cmd:poll", kind: "command", label: "/poll", subtitle: t("Create poll"), action: "poll" });
    }
    if (onOpenSchedule && (!needle || "schedule".startsWith(needle))) {
      cmds.push({ id: "cmd:schedule", kind: "command", label: "/schedule", subtitle: t("Schedule message"), action: "schedule" });
    }
    return cmds;
  }, [trigger, dismissedAt, channelParticipants, principalId, needle, directory, participantSet, recordItems, onOpenPoll, onOpenSchedule]);

  const selectedIndex = suggestions.length > 0 ? Math.min(activeIdx, suggestions.length - 1) : 0;

  const focusAt = (nextText: string, nextCaret: number) => {
    const node = inputRef.current;
    if (node) {
      node.value = nextText;
      node.focus();
      node.setSelectionRange(nextCaret, nextCaret);
    }
    setBody(nextText);
    writeDraft(scopeKey, nextText);
    setCaret(nextCaret);
    setActiveIdx(0);
    setDismissedAt(null);
  };

  const toggleSymbolTrigger = (symbol: "@" | "#") => {
    if (trigger && trigger.kind === symbol && trigger.start !== dismissedAt) {
      if (!trigger.query) {
        const prefixTrim = trigger.start > 0 && body[trigger.start - 1] === " " ? trigger.start - 1 : trigger.start;
        focusAt(`${body.slice(0, prefixTrim)}${body.slice(trigger.end)}`, prefixTrim);
      } else {
        setDismissedAt(trigger.start);
      }
      return;
    }
    const node = inputRef.current;
    const pos = node ? (node.selectionStart ?? body.length) : body.length;
    const before = body.slice(0, pos);
    const after = body.slice(pos);
    const inserted = `${before.length > 0 && !/\s$/.test(before) ? " " : ""}${symbol}`;
    focusAt(`${before}${inserted}${after}`, before.length + inserted.length);
  };

  const applySuggestion = (item: ComposerSuggestion) => {
    if (!trigger) return;
    if (item.kind === "command") {
      setBody("");
      writeDraft(scopeKey, "");
      if (item.action === "poll") onOpenPoll?.();
      else onOpenSchedule?.(body, refs, attachments);
      return;
    }
    if (item.kind === "record") {
      if (!refs.includes(item.ref)) {
        setRefs((prev) => [...prev, item.ref]);
        setRefTitles((prev) => ({ ...prev, [item.ref]: item.label }));
      }
      const trimStart = trigger.start > 0 && body[trigger.start - 1] === " " && trigger.end === body.length ? trigger.start - 1 : trigger.start;
      focusAt(`${body.slice(0, trimStart)}${body.slice(trigger.end).replace(/^\s+/, "")}`, trimStart);
      return;
    }
    if (item.isChannelAll) setMentionAll(true);
    const inserted = `@${item.memberId} `;
    const after = body.slice(trigger.end);
    focusAt(`${body.slice(0, trigger.start)}${inserted}${after.startsWith(" ") ? after.slice(1) : after}`, trigger.start + inserted.length);
  };

  const uploadFiles = async (files: FileList | File[]) => {
    const list = Array.from(files);
    if (!list.length || uploading) return;
    setUploading(true);
    setFailure("");
    try {
      const uploaded: MessageAttachment[] = [];
      for (const file of list) {
        const res = await request<Api.Upload>(`/v1/files?${new URLSearchParams({ name: file.name })}`, { body: file });
        uploaded.push({ hash: res.hash, id: res.hash, name: res.name, mime: res.contentType, size: res.size });
      }
      setAttachments((prev) => [...prev, ...uploaded]);
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setUploading(false);
    }
  };

  const submitNow = async () => {
    const trimmed = body.trim();
    if ((!trimmed && refs.length === 0 && attachments.length === 0) || sending || uploading || disabled) return;
    setSending(true);
    setFailure("");
    const explicitMentions = mentionAll && trimmed.includes("@channel")
      ? channelParticipants.filter((id) => id && id !== principalId && !id.startsWith("app:"))
      : undefined;
    try {
      await onSend({
        body: trimmed,
        replyTo: replyTo?.id,
        threadRoot,
        refs,
        mentions: explicitMentions,
        attachments,
        clientBatchId: crypto.randomUUID(),
      });
      setBody("");
      writeDraft(scopeKey, "");
      setRefs([]);
      setRefTitles({});
      setMentionAll(false);
      setAttachments([]);
      onClearReply?.();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setSending(false);
    }
  };

  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    if ((isRecordPickerOpen || suggestions.length > 0) && !(event.metaKey || event.ctrlKey)) {
      if (event.key === "ArrowDown" && suggestions.length > 0) {
        event.preventDefault();
        setActiveIdx((selectedIndex + 1) % suggestions.length);
        return;
      }
      if (event.key === "ArrowUp" && suggestions.length > 0) {
        event.preventDefault();
        setActiveIdx((selectedIndex - 1 + suggestions.length) % suggestions.length);
        return;
      }
      if ((event.key === "Enter" || event.key === "Tab") && suggestions.length > 0) {
        event.preventDefault();
        applySuggestion(suggestions[selectedIndex]);
        return;
      }
      if (event.key === "Escape") {
        event.preventDefault();
        if (trigger) setDismissedAt(trigger.start);
        return;
      }
    }
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      void submitNow();
    }
  };

  const canSend = (Boolean(body.trim()) || refs.length > 0 || attachments.length > 0) && !sending && !uploading && !disabled;

  return (
    <VStack gap={2} onKeyDown={onKeyDown}>
      {quietNotice && <Banner status="info" title={t("Quiet hours")} description={quietNotice} />}
      {failure && <Banner status="error" title={t("Not done")} description={failure} />}

      {replyTo && (
        <Card padding={2}>
          <HStack gap={2} vAlign="center" hAlign="between">
            <HStack gap={1.5} vAlign="center">
              <Token size="sm" color="blue" label={t("Replying to")} />
              <Text type="supporting" weight="medium">{replyAuthorName || replyTo.by}</Text>
              <Text type="supporting" color="secondary" maxLines={1}>
                {replyTo.body || t("Shared an attachment or record")}
              </Text>
            </HStack>
            {onClearReply && (
              <IconButton
                size="sm"
                variant="ghost"
                label={t("Cancel reply")}
                icon={<Icon icon={XMarkIcon} size="sm" />}
                onClick={onClearReply}
              />
            )}
          </HStack>
        </Card>
      )}

      <MessageComposerPicker
        isRecordPickerOpen={isRecordPickerOpen}
        typeChips={typeChips}
        selectedRecordType={selectedRecordType}
        recordLoading={recordLoading}
        suggestions={suggestions}
        selectedIndex={selectedIndex}
        entities={entities}
        onSelectRecordType={(type) => {
          setSelectedRecordType(type);
          setActiveIdx(0);
        }}
        onApplySuggestion={applySuggestion}
      />

      <MessageComposerTokens
        refs={refs}
        refTitles={refTitles}
        attachments={attachments}
        attachedCards={attachedCards}
        entities={entities}
        actions={actions}
        onRemoveRef={(ref) => setRefs((prev) => prev.filter((item) => item !== ref))}
        onRemoveAttachment={(index) => setAttachments((prev) => prev.filter((_, i) => i !== index))}
      />

      <TextArea
        ref={inputRef}
        label={t("Message")}
        isLabelHidden
        placeholder={t("Write a message… (@ member, # record, / command)")}
        enterKeyHint="send"
        value={body}
        isDisabled={disabled || sending}
        onClick={(event) => {
          setCaret((event.target as HTMLTextAreaElement).selectionStart ?? body.length);
        }}
        onKeyUp={(event) => {
          if (event.key === "ArrowLeft" || event.key === "ArrowRight" || event.key === "Home" || event.key === "End") {
            setCaret((event.target as HTMLTextAreaElement).selectionStart ?? body.length);
          }
        }}
        onChange={(nextValue, event) => {
          setBody(nextValue);
          writeDraft(scopeKey, nextValue);
          setCaret(event.target.selectionStart ?? nextValue.length);
          setActiveIdx(0);
          setDismissedAt(null);
          const now = Date.now();
          if (channelId && nextValue.trim() && now - lastTypingAt.current > 4000) {
            lastTypingAt.current = now;
            sendTypingSignal(channelId, "typing");
          }
        }}
      />

      <HStack gap={1.5} vAlign="center" hAlign="between" wrap="wrap">
        <HStack gap={1} vAlign="center">
          <FileInput
            label={t("Attach file")}
            isLabelHidden
            placeholder={t("Attach file")}
            mode="input"
            isMultiple
            value={null}
            isLoading={uploading}
            isDisabled={disabled || uploading}
            onChange={(selected) => {
              if (!selected) return;
              void uploadFiles(Array.isArray(selected) ? selected : [selected]);
            }}
          />
          <IconButton
            size="sm"
            variant={isPickerOpen && trigger?.kind === "@" ? "secondary" : "ghost"}
            label={t("Mention a member")}
            tooltip={t("Mention a member")}
            icon={<Icon icon={AtSymbolIcon} size="sm" />}
            onClick={() => toggleSymbolTrigger("@")}
          />
          <IconButton
            size="sm"
            variant={isRecordPickerOpen ? "secondary" : "ghost"}
            label={t("Attach a record")}
            tooltip={t("Attach a record")}
            icon={<Icon icon={HashtagIcon} size="sm" />}
            onClick={() => toggleSymbolTrigger("#")}
          />
          {onOpenPoll && !threadRoot && (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("Create poll")}
              tooltip={t("Create poll")}
              icon={<Icon icon={ChartBarSquareIcon} size="sm" />}
              onClick={onOpenPoll}
            />
          )}
          {onOpenSchedule && (
            <IconButton
              size="sm"
              variant="ghost"
              label={t("Schedule message")}
              tooltip={t("Schedule message")}
              icon={<Icon icon={ClockIcon} size="sm" />}
              onClick={() => onOpenSchedule(body.trim(), refs, attachments)}
            />
          )}
        </HStack>
        <Button
          size="sm"
          variant="primary"
          icon={<Icon icon={PaperAirplaneIcon} size="sm" />}
          label={t("Send")}
          isLoading={sending || uploading}
          isDisabled={!canSend}
          onClick={() => void submitNow()}
        />
      </HStack>
    </VStack>
  );
}
