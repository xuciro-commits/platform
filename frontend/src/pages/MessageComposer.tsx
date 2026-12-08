import { Banner } from "@astryxdesign/core/Banner";
import {
  ChatComposer,
  ChatComposerDrawer,
  ChatSendButton,
  useChatComposerContext,
} from "@astryxdesign/core/Chat";
import { FileInput } from "@astryxdesign/core/FileInput";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  AtSymbolIcon,
  ChartBarSquareIcon,
  ClockIcon,
  FaceSmileIcon,
  HashtagIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ChangeEvent, type KeyboardEvent, type RefObject, useEffect, useMemo, useRef, useState } from "react";
import { type Api, reasonOf, request } from "../host";
import { t } from "../i18n";
import { useFilePasteAndDrop } from "./AttachmentGallery";
import { EmojiPickerPopover } from "./EmojiPicker";
import { kindOf } from "./MediaPreview";
import {
  type ComposerSuggestion,
  findComposerTrigger,
  MessageComposerPicker,
  MessageComposerTokens,
  useComposerSuggestions,
} from "./MessageComposerPicker";
import {
  type AsyncDone,
  type ComposerDraftSeed,
  extractMentionIdsFromText,
  type MessageAttachment,
  type MessageItemView,
  type ObjectCardItem,
  readDraft,
  removeMentionFromText,
  sendTypingSignal,
  useObjectCards,
  writeDraft,
} from "./messagesModel";
import { useRecordSuggestions } from "./useRecordSuggestions";

const styles = stylex.create({
  dropActive: {
    borderWidth: borderVars["--border-width"],
    borderStyle: "dashed",
    borderColor: colorVars["--color-border-emphasized"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  embeddedTextArea: {
    borderWidth: 0,
    boxShadow: "none",
    backgroundColor: "transparent",
  },
});

function ComposerTextAreaInput({
  inputRef, value, disabled, onChange, onSyncCaret,
}: {
  inputRef: RefObject<HTMLTextAreaElement | null>;
  value: string;
  disabled: boolean;
  onChange: (nextValue: string, event: ChangeEvent<HTMLTextAreaElement>) => void;
  onSyncCaret: (caret: number) => void;
}) {
  const composerCtx = useChatComposerContext();
  useEffect(() => {
    const controlRef = composerCtx?.inputControlRef;
    if (!controlRef) return;
    controlRef.current = { focus: () => inputRef.current?.focus() };
    return () => { controlRef.current = null; };
  }, [composerCtx?.inputControlRef, inputRef]);

  return (
    <TextArea
      ref={inputRef}
      label={t("Message")}
      isLabelHidden
      rows={2}
      controlXstyle={styles.embeddedTextArea}
      placeholder={t("Write a message… (@ member, # record, / command)")}
      enterKeyHint="send"
      value={value}
      isDisabled={disabled}
      onClick={(event) => onSyncCaret((event.target as HTMLTextAreaElement).selectionStart ?? value.length)}
      onKeyUp={(event) => {
        if (event.key === "ArrowLeft" || event.key === "ArrowRight" || event.key === "Home" || event.key === "End") {
          onSyncCaret((event.target as HTMLTextAreaElement).selectionStart ?? value.length);
        }
      }}
      onChange={onChange}
    />
  );
}

export function MessageComposer({
  scopeKey,
  channelId,
  threadRoot,
  replyTo,
  replyAuthorName,
  quietNotice,
  disabled,
  people,
  draftSeed,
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
  people?: Record<string, string>;
  draftSeed?: ComposerDraftSeed | null;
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
  const localUrlsRef = useRef<string[]>([]);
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

  const releaseLocalUrls = () => {
    for (const url of localUrlsRef.current) URL.revokeObjectURL(url);
    localUrlsRef.current = [];
  };

  useEffect(() => () => releaseLocalUrls(), []);

  useEffect(() => {
    releaseLocalUrls();
    setBody(readDraft(scopeKey));
    setRefs([]);
    setRefTitles({});
    setMentionAll(false);
    setAttachments([]);
    setFailure("");
    setSelectedRecordType("all");
  }, [scopeKey]);

  useEffect(() => {
    if (!draftSeed) return;
    releaseLocalUrls();
    setBody(draftSeed.body);
    writeDraft(scopeKey, draftSeed.body);
    setRefs(draftSeed.refs);
    setAttachments(draftSeed.attachments);
    setCaret(draftSeed.body.length);
  }, [draftSeed, scopeKey]);

  useEffect(() => {
    if (replyTo) inputRef.current?.focus();
  }, [replyTo]);

  const trigger = findComposerTrigger(body, caret);
  const isPickerOpen = Boolean(trigger) && trigger?.start !== dismissedAt;
  const isRecordPickerOpen = isPickerOpen && trigger?.kind === "#";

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
  const mentionIds = useMemo(() => extractMentionIdsFromText(body), [body]);
  const suggestions = useComposerSuggestions({
    trigger,
    dismissedAt,
    channelParticipants,
    principalId,
    recordItems,
    hasPollCommand: Boolean(onOpenPoll),
    hasScheduleCommand: Boolean(onOpenSchedule),
  });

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

  const insertEmoji = (emoji: string) => {
    const node = inputRef.current;
    const pos = node ? (node.selectionStart ?? body.length) : body.length;
    const before = body.slice(0, pos);
    const after = body.slice(pos);
    focusAt(`${before}${emoji}${after}`, before.length + emoji.length);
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
      const remaining = `${body.slice(0, trigger.start)}${body.slice(trigger.end)}`.trim();
      setBody(remaining);
      writeDraft(scopeKey, remaining);
      if (item.action === "poll") onOpenPoll?.();
      else onOpenSchedule?.(remaining, refs, attachments);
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
    if (!list.length || uploading || disabled) return;
    setUploading(true);
    setFailure("");
    try {
      const uploaded: MessageAttachment[] = [];
      for (const file of list) {
        const res = await request<Api.Upload>(`/v1/files?${new URLSearchParams({ name: file.name })}`, {
          body: file,
          headers: file.type ? { "Content-Type": file.type } : undefined,
        });
        let localUrl: string | undefined;
        if (kindOf({ name: file.name, contentType: res.contentType }) === "image") {
          localUrl = URL.createObjectURL(file);
          localUrlsRef.current.push(localUrl);
        }
        uploaded.push({
          hash: res.hash,
          id: res.hash,
          name: res.name,
          mime: res.contentType,
          size: res.size,
          localUrl,
        });
      }
      setAttachments((prev) => [...prev, ...uploaded]);
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setUploading(false);
    }
  };

  const pasteDrop = useFilePasteAndDrop({
    enabled: !disabled && !uploading && !sending,
    onFiles: (incoming) => void uploadFiles(incoming),
  });

  const submitNow = async () => {
    const trimmed = body.trim();
    if ((!trimmed && refs.length === 0 && attachments.length === 0) || sending || uploading || disabled) return;
    setSending(true);
    setFailure("");
    const explicitMentions = (mentionAll || trimmed.includes("@channel")) && trimmed.includes("@channel")
      ? channelParticipants.filter((id) => id && id !== principalId && !id.startsWith("app:"))
      : undefined;
    try {
      await onSend({
        body: trimmed,
        replyTo: replyTo?.id,
        threadRoot,
        refs,
        mentions: explicitMentions,
        attachments: attachments.map(({ localUrl: _omit, ...rest }) => rest),
        clientBatchId: crypto.randomUUID(),
      });
      releaseLocalUrls();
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
  const hasTokensOrAttachments = mentionIds.length > 0 || refs.length > 0 || attachments.length > 0;
  const hasPicker = isRecordPickerOpen || suggestions.length > 0;
  const hasDrawer = Boolean(replyTo) || hasPicker || hasTokensOrAttachments;
  const composerStatus = failure
    ? { type: "error" as const, message: failure }
    : quietNotice
      ? { type: "warning" as const, message: quietNotice }
      : undefined;

  return (
    <VStack
      gap={2}
      padding={pasteDrop.isDragOver ? 2 : 0}
      xstyle={pasteDrop.isDragOver ? styles.dropActive : undefined}
      onKeyDown={onKeyDown}
      onPaste={pasteDrop.onPaste}
      {...pasteDrop.dropProps}
    >
      {pasteDrop.isDragOver && <Banner status="info" title={t("Drop files to attach")} />}

      <ChatComposer
        elevation="none"
        density="compact"
        value={body}
        isDisabled={Boolean(disabled || sending)}
        placeholder={t("Write a message… (@ member, # record, / command)")}
        onSubmit={() => void submitNow()}
        status={composerStatus}
        drawer={
          hasDrawer ? (
            <ChatComposerDrawer>
              <VStack gap={1.5}>
                {replyTo && (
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
                  mentionIds={mentionIds}
                  people={people}
                  refs={refs}
                  refTitles={refTitles}
                  attachments={attachments}
                  attachedCards={attachedCards}
                  entities={entities}
                  actions={actions}
                  onRemoveMention={(memberId) => {
                    const next = removeMentionFromText(body, memberId);
                    focusAt(next, Math.min(caret, next.length));
                  }}
                  onRemoveRef={(ref) => setRefs((prev) => prev.filter((item) => item !== ref))}
                  onRemoveAttachment={(index) => setAttachments((prev) => prev.filter((_, i) => i !== index))}
                />
              </VStack>
            </ChatComposerDrawer>
          ) : undefined
        }
        input={
          <ComposerTextAreaInput
            inputRef={inputRef}
            value={body}
            disabled={Boolean(disabled || sending)}
            onSyncCaret={setCaret}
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
        }
        footerActions={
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
            <EmojiPickerPopover
              label={t("Insert emoji")}
              placement="above"
              alignment="start"
              onSelect={insertEmoji}
            >
              <IconButton
                size="sm"
                variant="ghost"
                label={t("Insert emoji")}
                tooltip={t("Insert emoji")}
                isDisabled={disabled || sending}
                icon={<Icon icon={FaceSmileIcon} size="sm" />}
              />
            </EmojiPickerPopover>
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
        }
        sendButton={
          <ChatSendButton
            size="sm"
            isDisabled={!canSend}
            onSend={() => void submitNow()}
          />
        }
      />
    </VStack>
  );
}
