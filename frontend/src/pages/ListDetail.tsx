import { Button } from "@astryxdesign/core/Button";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Text } from "@astryxdesign/core/Text";
import { durationVars, easeVars } from "@astryxdesign/core/theme/tokens.stylex";
import { EyeIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ReactNode, useState } from "react";
import { t } from "../i18n";
import {
  AttachmentValue,
  BooleanValue,
  ChoiceValue,
  CodeValue,
  ContactValue,
  type DeadlineUrgency,
  MoneyValue,
  NumberValue,
  PercentValue,
  PersonValue,
  QuantityValue,
  ReferenceValue,
  StatusValue,
  TagListValue,
  TemporalValue,
  UrlValue,
} from "../semantic";
import type { DisplayColumn as Column } from "./listShape";
import { PeekDrawer, type PeekSurfaceMode, RecordPeek } from "./RecordPeek";
import type { Dot } from "./Transitions";

export type Cells = Record<string, string>;
export const idKey = "__id";
export const dotOf = (key: string) => `__dot:${key}`;
export const toneOf = (key: string) => `__tone:${key}`;
export const urgencyOf = (key: string) => `__urgency:${key}`;
export const typeOf = (key: string) => `__type:${key}`;
export const targetOf = (key: string) => `__target:${key}`;
export const hrefOf = (key: string) => `__href:${key}`;
export const rawOf = (key: string) => `__raw:${key}`;

const styles = stylex.create({
  firstCell: { minWidth: 0, width: "100%" },
  firstTitle: { minWidth: 0 },
  peekTrigger: {
    flexShrink: 0,
    opacity: {
      default: 0,
      ":focus-within": 1,
      [stylex.when.ancestor(":hover")]: 1,
    },
    transitionProperty: "opacity",
    transitionDuration: durationVars["--duration-fast"],
    transitionTimingFunction: easeVars["--ease-standard"],
  },
});

function parseSerialized(raw?: string): unknown {
  if (!raw) return undefined;
  try {
    return JSON.parse(raw);
  } catch {
    return raw;
  }
}

export function ListCell({ column, cells, first, onSelect, onPeek, surface = "cell" }: {
  column: Column; cells: Cells; first?: boolean; onSelect?: (id: string) => void; onPeek?: (id: string) => void; surface?: "cell" | "card";
}) {
  const card = surface === "card";
  const size = card ? "xs" : "sm";
  const color = card ? "secondary" : undefined;
  const align = card ? "start" : "end";
  const value = cells[column.key] ?? "";
  const dot = cells[dotOf(column.key)] as Dot | undefined;
  const tone = cells[toneOf(column.key)] || undefined;
  const targetId = cells[targetOf(column.key)] || undefined;
  const rawJson = cells[rawOf(column.key)];

  if (first && (cells.__href || onSelect)) {
    const link = (
      <Link
        href={cells.__href || undefined}
        onClick={onSelect ? (event) => {
          if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
          event.preventDefault();
          onSelect(cells[idKey]);
        } : undefined}
        color="primary"
        weight="medium"
        maxLines={1}
      >
        {(column.kind === "member" || column.kind === "person") && value ? (
          <PersonValue id={targetId} name={value} size={size} card={false} />
        ) : (
          value || cells[idKey]
        )}
      </Link>
    );
    if (!onPeek) return link;
    return (
      <HStack gap={1} vAlign="center" xstyle={styles.firstCell}>
        <StackItem size="fill" xstyle={styles.firstTitle}>{link}</StackItem>
        <HStack xstyle={styles.peekTrigger}>
          <IconButton
            variant="ghost"
            size="sm"
            icon={<Icon icon={EyeIcon} size="sm" />}
            label={t("Open side peek")}
            tooltip={t("Open side peek")}
            onClick={(event) => {
              event.stopPropagation();
              onPeek(cells[idKey]);
            }}
          />
        </HStack>
      </HStack>
    );
  }

  if (dot && value) {
    return <StatusValue label={value} dot={dot} tone={tone} size={size} color={color} appearance="dot" />;
  }

  if (cells[typeOf(column.key)] && targetId) {
    return <ReferenceValue type={cells[typeOf(column.key)]} id={targetId} name={value} size={size} color={color} />;
  }

  if ((column.kind === "member" || column.kind === "person") && (value || targetId)) {
    return <PersonValue id={targetId} name={value || undefined} size={size} color={color} />;
  }

  if (column.boolean) {
    if (!rawJson && !value) return null;
    const checked = rawJson ? rawJson === "true" : value === t("Yes");
    return <BooleanValue value={checked} size={size} surface={surface} />;
  }

  const cellHref = cells[hrefOf(column.key)] || undefined;
  const linkNum = (node: ReactNode) => (cellHref ? <HStack hAlign={align}><Link href={cellHref}>{node}</Link></HStack> : node);
  if (column.kind === "money") {
    const parsed = parseSerialized(rawJson);
    if (parsed) return linkNum(<MoneyValue value={parsed} size={size} align={align} weight={card ? "medium" : undefined} />);
    return value ? linkNum(<Text type="body" hasTabularNumbers maxLines={1}>{value}</Text>) : null;
  }

  if (column.kind === "percent") {
    const parsed = parseSerialized(rawJson);
    if (parsed != null && parsed !== "") return <PercentValue value={parsed} size={size} />;
    return value ? <Text type="body" hasTabularNumbers maxLines={1}>{value}</Text> : null;
  }

  if (column.kind === "quantity") {
    const parsed = parseSerialized(rawJson);
    if (parsed) return <QuantityValue value={parsed} size={size} />;
  }

  if (column.kind === "number" && rawJson !== undefined && rawJson !== "") {
    const parsed = parseSerialized(rawJson);
    if (typeof parsed === "number" || typeof parsed === "string") {
      return linkNum(<NumberValue value={parsed} integer={column.integer} size={size} align={align} />);
    }
  }

  if (column.kind === "tags" && rawJson) {
    const parsed = parseSerialized(rawJson);
    if (Array.isArray(parsed)) return <TagListValue items={parsed.map(String)} size={size} max={2} />;
  }

  if (column.kind === "attachment" && rawJson) {
    return <AttachmentValue value={parseSerialized(rawJson)} size={size} />;
  }

  if (column.kind === "url" && (rawJson || value)) {
    return <UrlValue value={parseSerialized(rawJson) ?? value} size={size} surface={surface} interactive={false} />;
  }

  if ((column.kind === "email" || column.kind === "phone") && value) {
    return <ContactValue kind={column.kind} value={value} size={size} surface={surface} interactive={false} />;
  }

  if (column.kind === "code" && value) {
    return <CodeValue value={value} size={size} />;
  }

  if (column.kind === "enum" && value) {
    const parsedRaw = parseSerialized(rawJson);
    const rawKey = typeof parsedRaw === "string" ? parsedRaw : undefined;
    return <ChoiceValue fieldName={column.key} value={value} rawKey={rawKey} tone={tone} size={size} color={color} />;
  }

  const urgency = (cells[urgencyOf(column.key)] || undefined) as DeadlineUrgency | undefined;

  if (column.kind === "date" && value) {
    return <TemporalValue value={parseSerialized(rawJson) ?? value} kind="date" size={size} surface={surface} urgency={urgency} />;
  }

  if (column.kind === "time" && value) {
    return <TemporalValue value={parseSerialized(rawJson) ?? value} kind="datetime" mode={rawJson ? "absolute" : "relative"} size={size} surface={surface} urgency={urgency} />;
  }

  if (!value) return null;
  return (
    <Text type={card ? "supporting" : "body"} color={color} maxLines={1} hasTabularNumbers={column.kind === "number"}>
      {value}
    </Text>
  );
}

type ListDetailProps = {
  recordType?: string;
  activeId: string | null;
  columns: Column[];
  title?: Column;
  cells?: Cells;
  actions?: ReactNode;
  surface: PeekSurfaceMode;
  onClose: () => void;
};

export function ListDetail({ recordType, activeId, columns, title, cells, actions, surface, onClose }: ListDetailProps) {
  const [kept, setKept] = useState<Cells>();
  if (cells && cells !== kept) setKept(cells);
  if (recordType) {
    return (
      <RecordPeek
        type={recordType}
        id={activeId ?? undefined}
        name={cells && title ? cells[title.key] || cells[idKey] : undefined}
        isOpen={Boolean(activeId)}
        onOpenChange={(open) => !open && onClose()}
        hasScrim={false}
        surface={surface}
        label={t("Details")}
      />
    );
  }
  const shown = cells ?? kept;
  if (!shown || !title) return null;
  const state = columns.find((column) => shown[dotOf(column.key)]);
  const heading = shown[title.key] || shown[idKey];
  return (
    <PeekDrawer
      isOpen={Boolean(cells)}
      onOpenChange={(open) => !open && onClose()}
      hasScrim={false}
      surface={surface}
      fullHref={shown.__href || undefined}
      label={t("Details")}
      title={heading}
      subtitle={state && (
        <StatusValue
          label={shown[state.key]}
          dot={shown[dotOf(state.key)] as Dot}
          tone={shown[toneOf(state.key)] || undefined}
          size="xs"
          appearance="pill"
        />
      )}
      footer={shown.__href ? (
        <HStack gap={2} hAlign="end">
          <Button label={t("Open full page")} variant="secondary" href={shown.__href} onClick={onClose} />
        </HStack>
      ) : undefined}
    >
      <VStack gap={3}>
        {actions && <HStack gap={2} vAlign="center" wrap="wrap">{actions}</HStack>}
        <MetadataList columns="single" label={{ position: "start", width: 128 }}>
          {columns
            .filter((column) => column.key !== title.key && column.key !== state?.key && Boolean(shown[column.key]))
            .map((column) => (
              <MetadataListItem key={column.key} label={t(column.header)}>
                <ListCell column={column} cells={shown} first={false} />
              </MetadataListItem>
            ))}
        </MetadataList>
      </VStack>
    </PeekDrawer>
  );
}
