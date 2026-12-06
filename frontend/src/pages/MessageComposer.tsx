import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { FileInput } from "@astryxdesign/core/FileInput";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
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
import { PersonAvatar } from "../semantic";
import { type AsyncDone,
  type MessageAttachment,
  type MessageItemView,
  readDraft,
  sendTypingSignal,
  writeDraft,
} from "./messagesModel";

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

type Suggestion =
  | { id: string; kind: "member"; label: string; subtitle: string; memberId: string }
  | { id: string; kind: "record"; label: string; subtitle: string; ref: string }
  | { id: string; kind: "command"; label: string; subtitle: string; action: "poll" | "schedule" };

export function MessageComposer({
  scopeKey,
  channelId,
  threadRoot,
  replyTo,
  quietNotice,
  disabled,
  onClearReply,
  onSend,
  onOpenPoll,
  onOpenSchedule,
}: {
  scopeKey: string;
  channelId: string;
  threadRoot?: string;
  replyTo?: MessageItemView | null;
  quietNotice?: string;
  disabled?: boolean;
  onClearReply?: () => void;
  onSend: (payload: {
    body: string;
    replyTo?: string;
    threadRoot?: string;
    refs: string[];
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
  const [refs, setRefs] = useState<string[]>([]);
  const [attachments, setAttachments] = useState<MessageAttachment[]>([]);
  const [recordHits, setRecordHits] = useState<Api.Hit[]>([]);
  const [uploading, setUploading] = useState(false);
  const [sending, setSending] = useState(false);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    setBody(readDraft(scopeKey));
    setRefs([]);
    setAttachments([]);
    setFailure("");
  }, [scopeKey]);

  const directory = useRead<Api.MemberOption[]>("/v1/member-directory");
  const trigger = findComposerTrigger(body, caret);
  const needle = trigger?.query.trim().toLocaleLowerCase() ?? "";

  useEffect(() => {
    if (!trigger || trigger.kind !== "#") {
      setRecordHits([]);
      return;
    }
    const controller = new AbortController();
    const q = trigger.query.trim();
    if (!q) {
      setRecordHits([]);
      return;
    }
    request<Api.Hit[]>(`/v1/search?q=${encodeURIComponent(q)}`, { signal: controller.signal })
      .then((hits) => {
        if (!controller.signal.aborted) {
          setRecordHits(
            hits.filter((h) => h.id && h.group !== "member" && !h.type.startsWith("work.") && !h.type.startsWith("platform.")).slice(0, 8),
          );
        }
      })
      .catch(() => undefined);
    return () => controller.abort();
  }, [trigger?.kind, trigger?.query]);

  const suggestions = useMemo<Suggestion[]>(() => {
    if (!trigger || trigger.start === dismissedAt) return [];
    if (trigger.kind === "@") {
      const assistantItem: Suggestion = {
        id: "member:assistant",
        kind: "member",
        label: t("Assistant"),
        subtitle: "@assistant",
        memberId: "assistant",
      };
      const members = directory.status === "ready" ? directory.data : [];
      const matched = members
        .filter((m) => !needle || m.name.toLocaleLowerCase().includes(needle) || m.id.toLocaleLowerCase().includes(needle))
        .slice(0, 6)
        .map((m): Suggestion => ({ id: `member:${m.id}`, kind: "member", label: m.name, subtitle: `@${m.id}`, memberId: m.id }));
      return (!needle || "assistant".includes(needle) ? [assistantItem, ...matched] : matched).slice(0, 7);
    }
    if (trigger.kind === "#") {
      return recordHits.map((hit): Suggestion => ({
        id: `record:${hit.type}/${hit.id}`,
        kind: "record",
        label: hit.title || hit.id,
        subtitle: hit.typeTitle ? `${t(hit.typeTitle)} · ${hit.id}` : `${hit.type}/${hit.id}`,
        ref: `${hit.type}/${hit.id}`,
      }));
    }
    const cmds: Suggestion[] = [];
    if (onOpenPoll && (!needle || "poll".startsWith(needle))) {
      cmds.push({ id: "cmd:poll", kind: "command", label: "/poll", subtitle: t("Create poll"), action: "poll" });
    }
    if (onOpenSchedule && (!needle || "schedule".startsWith(needle))) {
      cmds.push({ id: "cmd:schedule", kind: "command", label: "/schedule", subtitle: t("Schedule message"), action: "schedule" });
    }
    return cmds;
  }, [trigger, dismissedAt, directory, needle, recordHits, onOpenPoll, onOpenSchedule]);

  const selectedIndex = suggestions.length > 0 ? Math.min(activeIdx, suggestions.length - 1) : 0;

  const applySuggestion = (item: Suggestion) => {
    if (!trigger) return;
    if (item.kind === "command") {
      setBody("");
      writeDraft(scopeKey, "");
      if (item.action === "poll") onOpenPoll?.();
      else onOpenSchedule?.(body, refs, attachments);
      return;
    }
    if (item.kind === "record") {
      if (!refs.includes(item.ref)) setRefs((prev) => [...prev, item.ref]);
      const next = `${body.slice(0, trigger.start)}${body.slice(trigger.end).replace(/^\s+/, "")}`;
      setBody(next);
      writeDraft(scopeKey, next);
      setDismissedAt(null);
      return;
    }
    const inserted = `@${item.memberId} `;
    const after = body.slice(trigger.end);
    const next = `${body.slice(0, trigger.start)}${inserted}${after.startsWith(" ") ? after.slice(1) : after}`;
    const nextCaret = trigger.start + inserted.length;
    const node = inputRef.current;
    if (node) {
      node.value = next;
      node.focus();
      node.setSelectionRange(nextCaret, nextCaret);
    }
    setBody(next);
    writeDraft(scopeKey, next);
    setCaret(nextCaret);
    setDismissedAt(null);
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
        uploaded.push({
          hash: res.hash,
          id: res.hash,
          name: res.name,
          mime: res.contentType,
          size: res.size,
        });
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
    const batchId = crypto.randomUUID();
    try {
      await onSend({
        body: trimmed,
        replyTo: replyTo?.id,
        threadRoot,
        refs,
        attachments,
        clientBatchId: batchId,
      });
      setBody("");
      writeDraft(scopeKey, "");
      setRefs([]);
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
    if (suggestions.length > 0 && !(event.metaKey || event.ctrlKey)) {
      if (event.key === "ArrowDown") {
        event.preventDefault();
        setActiveIdx((selectedIndex + 1) % suggestions.length);
        return;
      }
      if (event.key === "ArrowUp") {
        event.preventDefault();
        setActiveIdx((selectedIndex - 1 + suggestions.length) % suggestions.length);
        return;
      }
      if (event.key === "Enter" || event.key === "Tab") {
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
        <HStack gap={2} vAlign="center" hAlign="between">
          <Text type="supporting" color="secondary" maxLines={1}>
            {`${t("Replying to")} ${replyTo.by}: ${replyTo.body ?? ""}`}
          </Text>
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
      )}

      {suggestions.length > 0 && (
        <Card padding={2}>
          <List density="compact" edge="bleed">
            {suggestions.map((entry, idx) => (
              <ListItem
                key={entry.id}
                label={entry.label}
                description={entry.subtitle}
                startContent={entry.kind === "member" ? <PersonAvatar id={entry.memberId} name={entry.label} size="xs" /> : undefined}
                isSelected={idx === selectedIndex}
                onClick={() => applySuggestion(entry)}
              />
            ))}
          </List>
        </Card>
      )}

      {(refs.length > 0 || attachments.length > 0) && (
        <HStack gap={1.5} wrap="wrap" vAlign="center">
          {refs.map((ref) => (
            <HStack key={ref} gap={0.5} vAlign="center">
              <Token size="sm" color="blue" label={ref} />
              <IconButton
                size="sm"
                variant="ghost"
                label={t("Remove reference")}
                icon={<Icon icon={XMarkIcon} size="sm" />}
                onClick={() => setRefs((prev) => prev.filter((item) => item !== ref))}
              />
            </HStack>
          ))}
          {attachments.map((att, index) => (
            <HStack key={`${att.name}-${index}`} gap={0.5} vAlign="center">
              <Token size="sm" label={att.name} />
              <IconButton
                size="sm"
                variant="ghost"
                label={t("Remove file")}
                icon={<Icon icon={XMarkIcon} size="sm" />}
                onClick={() => setAttachments((prev) => prev.filter((_, i) => i !== index))}
              />
            </HStack>
          ))}
        </HStack>
      )}

      <TextArea
        ref={inputRef}
        label={t("Message")}
        isLabelHidden
        placeholder={t("Write a message… (@ member, # record, / command)")}
        enterKeyHint="send"
        value={body}
        isDisabled={disabled || sending}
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
            variant="ghost"
            label={t("Mention a member")}
            tooltip={t("Mention a member")}
            icon={<Icon icon={AtSymbolIcon} size="sm" />}
            onClick={() => {
              const next = `${body}${body && !body.endsWith(" ") ? " " : ""}@`;
              setBody(next);
              setCaret(next.length);
              inputRef.current?.focus();
            }}
          />
          <IconButton
            size="sm"
            variant="ghost"
            label={t("Attach a record")}
            tooltip={t("Attach a record")}
            icon={<Icon icon={HashtagIcon} size="sm" />}
            onClick={() => {
              const next = `${body}${body && !body.endsWith(" ") ? " " : ""}#`;
              setBody(next);
              setCaret(next.length);
              inputRef.current?.focus();
            }}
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
