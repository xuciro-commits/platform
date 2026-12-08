import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { RectangleGroupIcon, SparklesIcon, UsersIcon, XMarkIcon } from "@heroicons/react/24/outline";
import { type MouseEvent, useMemo } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import { PersonAvatar } from "../semantic";
import { iconOf } from "./icons";
import type { MessageAttachment, ObjectCardItem } from "./messagesModel";
import { formatRecordChipLabel, type RecordTypeChip } from "./useRecordSuggestions";

export type ComposerSuggestion =
  | { id: string; kind: "member"; label: string; subtitle: string; memberId: string; isChannelAll?: boolean; isAgent?: boolean; inChannel?: boolean }
  | { id: string; kind: "record"; label: string; subtitle: string; ref: string; type: string; badge?: string }
  | { id: string; kind: "command"; label: string; subtitle: string; action: "poll" | "schedule" };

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
    <Card padding={2}>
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
                  : entry.isAgent
                    ? <Icon icon={SparklesIcon} size="sm" color="secondary" />
                    : <PersonAvatar id={entry.memberId} name={entry.label} size="xs" />
                : entry.kind === "record"
                  ? <Icon icon={recordIcon} size="sm" color="secondary" />
                  : undefined;
              return (
                <ListItem
                  key={entry.id}
                  label={entry.label}
                  description={entry.subtitle}
                  startContent={startSlot}
                  endContent={entry.kind === "record" && entry.badge ? <Badge variant="neutral" label={entry.badge} /> : undefined}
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
  refs,
  refTitles,
  attachments,
  attachedCards,
  entities,
  actions,
  onRemoveRef,
  onRemoveAttachment,
}: {
  refs: string[];
  refTitles: Record<string, string>;
  attachments: MessageAttachment[];
  attachedCards?: Record<string, ObjectCardItem>;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  onRemoveRef: (ref: string) => void;
  onRemoveAttachment: (index: number) => void;
}) {
  if (refs.length === 0 && attachments.length === 0) return null;
  return (
    <HStack gap={1.5} wrap="wrap" vAlign="center">
      {refs.map((ref) => (
        <HStack key={ref} gap={0.5} vAlign="center">
          <Token
            size="sm"
            color="blue"
            label={formatRecordChipLabel(ref, attachedCards?.[ref], entities, actions, refTitles[ref])}
          />
          <IconButton
            size="sm"
            variant="ghost"
            label={t("Remove reference")}
            icon={<Icon icon={XMarkIcon} size="sm" />}
            onClick={() => onRemoveRef(ref)}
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
            onClick={() => onRemoveAttachment(index)}
          />
        </HStack>
      ))}
    </HStack>
  );
}
