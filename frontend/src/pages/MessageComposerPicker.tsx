import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { RectangleGroupIcon, UsersIcon } from "@heroicons/react/24/outline";
import { type MouseEvent, useMemo } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import { isAgentIdentity, PersonAvatar, resolveMentionDisplayName, usePersonDirectory } from "../semantic";
import { AttachmentGallery } from "./AttachmentGallery";
import { iconOf } from "./icons";
import {
  type MessageAttachment,
  type ObjectCardItem,
  toPlatformAttachment,
  useCommunicableDirectory,
} from "./messagesModel";
import { formatRecordChipLabel, type RecordPickItem, type RecordTypeChip } from "./useRecordSuggestions";

export type TokenTrigger = { kind: "@" | "#" | "/"; start: number; end: number; query: string };

export function findEditableNode(root: HTMLDivElement | null): HTMLElement | null {
  return root?.querySelector<HTMLElement>('[contenteditable="true"]') ?? null;
}

export function readEditableCaretOffset(root: HTMLDivElement | null, fallback: number): number {
  const editable = findEditableNode(root);
  const selection = window.getSelection();
  if (!editable || !selection || selection.rangeCount === 0) return fallback;
  const range = selection.getRangeAt(0);
  if (!editable.contains(range.endContainer)) return fallback;
  const prefix = range.cloneRange();
  prefix.selectNodeContents(editable);
  prefix.setEnd(range.endContainer, range.endOffset);
  return prefix.toString().length;
}

export function placeEditableCaret(root: HTMLDivElement | null, targetOffset: number): void {
  const editable = findEditableNode(root);
  const selection = window.getSelection();
  if (!editable || !selection) return;
  editable.focus();
  const walker = document.createTreeWalker(editable, NodeFilter.SHOW_TEXT);
  let remaining = Math.max(0, targetOffset);
  let current = walker.nextNode();
  const range = document.createRange();
  while (current) {
    const len = current.textContent?.length ?? 0;
    if (remaining <= len) {
      range.setStart(current, remaining);
      range.collapse(true);
      selection.removeAllRanges();
      selection.addRange(range);
      return;
    }
    remaining -= len;
    current = walker.nextNode();
  }
  range.selectNodeContents(editable);
  range.collapse(false);
  selection.removeAllRanges();
  selection.addRange(range);
}

export function openComposerFilePicker(onSelect: (files: FileList) => void): void {
  const picker = document.createElement("input");
  picker.type = "file";
  picker.multiple = true;
  picker.onchange = () => {
    if (picker.files && picker.files.length > 0) onSelect(picker.files);
  };
  picker.click();
}

export type ComposerSuggestion =
  | { id: string; kind: "member"; label: string; subtitle: string; memberId: string; avatar?: string; isChannelAll?: boolean; isAgent?: boolean; inChannel?: boolean }
  | { id: string; kind: "record"; label: string; subtitle: string; ref: string; type: string; badge?: string }
  | { id: string; kind: "command"; label: string; subtitle: string; action: "poll" | "schedule" };

export function findComposerTrigger(value: string, cursor: number): TokenTrigger | null {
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

export function useComposerSuggestions({
  trigger,
  dismissedAt,
  channelParticipants,
  principalId,
  recordItems,
  hasPollCommand,
  hasScheduleCommand,
}: {
  trigger: TokenTrigger | null;
  dismissedAt: number | null;
  channelParticipants: string[];
  principalId?: string;
  recordItems: RecordPickItem[];
  hasPollCommand: boolean;
  hasScheduleCommand: boolean;
}): ComposerSuggestion[] {
  const communicable = useCommunicableDirectory(principalId ? [principalId] : undefined);
  const participantSet = useMemo(() => new Set(channelParticipants), [channelParticipants]);
  const needle = trigger?.query.trim().toLocaleLowerCase() ?? "";

  return useMemo<ComposerSuggestion[]>(() => {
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
      const sorted = [...communicable].sort((a, b) => {
        if (a.id === "assistant") return -1;
        if (b.id === "assistant") return 1;
        return Number(participantSet.has(b.id)) - Number(participantSet.has(a.id));
      });
      for (const member of sorted) {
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
          avatar: member.avatar,
          isAgent: member.agent,
          inChannel,
        });
        if (list.length >= 9) break;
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
    if (hasPollCommand && (!needle || "poll".startsWith(needle))) {
      cmds.push({ id: "cmd:poll", kind: "command", label: "/poll", subtitle: t("Create poll"), action: "poll" });
    }
    if (hasScheduleCommand && (!needle || "schedule".startsWith(needle))) {
      cmds.push({ id: "cmd:schedule", kind: "command", label: "/schedule", subtitle: t("Schedule message"), action: "schedule" });
    }
    return cmds;
  }, [trigger, dismissedAt, channelParticipants, principalId, needle, communicable, participantSet, recordItems, hasPollCommand, hasScheduleCommand]);
}

export function MessageComposerPicker({
  isRecordPickerOpen,
  typeChips,
  selectedRecordType,
  recordLoading,
  suggestions,
  selectedIndex,
  entities,
  onSelectRecordType,
  onApplySuggestion,
}: {
  isRecordPickerOpen: boolean;
  typeChips: RecordTypeChip[];
  selectedRecordType: string;
  recordLoading: boolean;
  suggestions: ComposerSuggestion[];
  selectedIndex: number;
  entities: Api.EntityInfo[];
  onSelectRecordType: (type: string) => void;
  onApplySuggestion: (item: ComposerSuggestion) => void;
}) {
  const entityMap = useMemo(() => new Map(entities.map((e) => [e.type, e])), [entities]);
  const keepFocus = (event: MouseEvent<HTMLElement>) => {
    event.preventDefault();
  };

  if (!isRecordPickerOpen && suggestions.length === 0) return null;

  return (
    <Card padding={2} width="100%">
      <VStack gap={2} onMouseDown={keepFocus}>
        {isRecordPickerOpen && (
          <HStack gap={1.5} vAlign="center" hAlign="between" wrap="wrap">
            <HStack gap={1} vAlign="center" wrap="wrap">
              {typeChips.map((chip) => (
                <Button
                  key={chip.type}
                  size="sm"
                  variant={selectedRecordType === chip.type ? "secondary" : "ghost"}
                  label={chip.label}
                  onClick={() => onSelectRecordType(chip.type)}
                />
              ))}
            </HStack>
            <Text type="supporting" color="secondary">
              {t("Only records you have permission to view are listed")}
            </Text>
          </HStack>
        )}

        {suggestions.length > 0 ? (
          <List density="compact" edge="bleed">
            {suggestions.map((entry, idx) => {
              const entity = entry.kind === "record" ? entityMap.get(entry.type) : undefined;
              const recordIcon = iconOf(entity?.icon, RectangleGroupIcon);
              const startSlot = entry.kind === "member"
                ? entry.isChannelAll
                  ? <Icon icon={UsersIcon} size="sm" color="secondary" />
                  : <PersonAvatar id={entry.memberId} name={entry.label} avatar={entry.avatar} agent={entry.isAgent} size="xs" />
                : entry.kind === "record"
                  ? <Icon icon={recordIcon} size="sm" color="secondary" />
                  : undefined;
              const endSlot = entry.kind === "record" && entry.badge
                ? <Badge variant="neutral" label={entry.badge} />
                : entry.kind === "member" && entry.isAgent
                  ? <Token size="sm" color="purple" label={t("AI")} />
                  : undefined;
              return (
                <ListItem
                  key={entry.id}
                  label={entry.label}
                  description={entry.subtitle}
                  startContent={startSlot}
                  endContent={endSlot}
                  isSelected={idx === selectedIndex}
                  onClick={() => onApplySuggestion(entry)}
                />
              );
            })}
          </List>
        ) : isRecordPickerOpen ? (
          <HStack padding={2} vAlign="center" hAlign="between">
            <Text type="supporting" color="secondary">
              {recordLoading ? t("Loading authorized records…") : t("No matching business records found.")}
            </Text>
          </HStack>
        ) : null}
      </VStack>
    </Card>
  );
}

export function MessageComposerTokens({
  mentionIds,
  people,
  refs,
  refTitles,
  attachments,
  attachedCards,
  entities,
  actions,
  onRemoveMention,
  onRemoveRef,
  onRemoveAttachment,
}: {
  mentionIds: string[];
  people?: Record<string, string>;
  refs: string[];
  refTitles: Record<string, string>;
  attachments: MessageAttachment[];
  attachedCards?: Record<string, ObjectCardItem>;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  onRemoveMention: (memberId: string) => void;
  onRemoveRef: (ref: string) => void;
  onRemoveAttachment: (index: number) => void;
}) {
  const personDir = usePersonDirectory();
  const galleryItems = useMemo(
    () => attachments.map((att, idx) => toPlatformAttachment(att, idx)),
    [attachments],
  );

  if (mentionIds.length === 0 && refs.length === 0 && galleryItems.length === 0) return null;

  return (
    <VStack gap={1.5}>
      {(mentionIds.length > 0 || refs.length > 0) && (
        <HStack gap={1.5} wrap="wrap" vAlign="center">
          {mentionIds.map((memberId) => {
            const label = resolveMentionDisplayName(memberId, people, (id) => personDir.resolve(id));
            return (
              <Token
                key={`mention:${memberId}`}
                size="sm"
                color={isAgentIdentity(memberId) ? "purple" : "blue"}
                label={`@${label}`}
                onRemove={() => onRemoveMention(memberId)}
              />
            );
          })}
          {refs.map((ref) => (
            <Token
              key={ref}
              size="sm"
              color="blue"
              label={formatRecordChipLabel(ref, attachedCards?.[ref], entities, actions, refTitles[ref])}
              onRemove={() => onRemoveRef(ref)}
            />
          ))}
        </HStack>
      )}
      {galleryItems.length > 0 && (
        <AttachmentGallery
          items={galleryItems}
          scale="sm"
          layout="carousel"
          onRemove={(idx) => onRemoveAttachment(idx)}
        />
      )}
    </VStack>
  );
}
