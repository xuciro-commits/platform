import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Heading, Text } from "@astryxdesign/core/Text";
import { spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import { PlusIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { Fragment, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { t, useFormatConfig } from "../i18n";
import { MoneyValue, NumberValue } from "../semantic";
import { DotMark } from "./DotMark";
import { dragStyles, useDrag } from "./drag";
import { useGutter } from "./frame";
import { type Cells, ListCell } from "./ListDetail";
import type { DisplayColumn } from "./listShape";
import { motionStyles } from "./motion";
import type { Dot } from "./Transitions";

export type BoardCard = {
  id: string;
  column: string;
  title: string;
  cells: Cells;
  context?: DisplayColumn;
  metric?: DisplayColumn;
  progress?: DisplayColumn;
  chips: DisplayColumn[];
  lines: DisplayColumn[];
  owner?: DisplayColumn;
  footerCode?: DisplayColumn;
  updated?: DisplayColumn;
  actions?: ReactNode;
};

type MoveResult = Promise<unknown> | void;
type BoardProps = {
  columns: { key: string; label: string; dot?: Dot; control?: ReactNode }[];
  cards: BoardCard[];
  total?: string;
  partial?: boolean;
  solo?: boolean;
  embedded?: boolean;
  onMove?: (id: string, to: string) => MoveResult;
  accepts?: (id: string, to: string) => boolean;
  onCreate?: (column: string) => void;
  onSelect?: (id: string) => void;
  selectedId?: string | null;
  page?: { hasMore: boolean; loading: boolean; loadMore: () => void };
};
const columnWidth = 300;
const PROGRESS_BAR_COL_RE = /(?:^|_)(?:progress|completion|complete_?pct|fulfill)/i;

const styles = stylex.create({
  columns: { overflowX: "auto", overflowY: "hidden", height: "100%" },
  embedded: (height: number) => ({ height, maxHeight: "clamp(288px, 49dvh, 540px)" }),
  solo: { maxHeight: "max(320px, calc(100dvh - 248px))" },
  fluidColumn: { flexGrow: 1, flexBasis: 266 },
  column: { flexShrink: 0, flexBasis: columnWidth, height: "100%" },
  cardBody: { minWidth: 0 },
  chipItem: { minWidth: 0, maxWidth: "100%" },
  footer: { minWidth: 0, paddingBlockStart: spacingVars["--spacing-0-5"] },
  clickableCard: { cursor: "pointer" },
});

export function CardBody({ card, onSelect, embedded }: { card: BoardCard; onSelect?: (id: string) => void; embedded?: boolean }) {
  const related = card.cells.__related || "";
  const inlineRelated = Boolean(related && card.chips.length && card.chips.length <= 2 && !related.includes("·") && related.length <= 10);
  const blockRelated = Boolean(related && !inlineRelated);
  const hasSignals = card.chips.length > 0 || inlineRelated;
  const hasFooter = Boolean(card.owner || card.footerCode || card.updated);
  const standaloneProgressLabeled = Boolean(card.progress && !card.metric && !PROGRESS_BAR_COL_RE.test(card.progress.key));

  return (
    <VStack gap={2} xstyle={styles.cardBody}>
      <VStack gap={1.5} xstyle={styles.cardBody}>
        <HStack gap={1.5} vAlign="start">
          <StackItem size="fill" xstyle={styles.cardBody}>
            <Heading level={4}>
              <Link
                href={card.cells.__href || undefined}
                color="primary"
                onClick={embedded && onSelect ? (event) => {
                  if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
                  event.preventDefault();
                  onSelect(card.id);
                } : undefined}
                maxLines={2}
              >
                {card.title || card.id}
              </Link>
            </Heading>
          </StackItem>
          {card.actions && (
            <HStack onClick={(event) => event.stopPropagation()} onPointerDown={(event) => event.stopPropagation()}>
              {card.actions}
            </HStack>
          )}
        </HStack>

        {card.context && (
          <HStack gap={1.5} vAlign="center" xstyle={styles.cardBody}>
            <ListCell column={card.context} cells={card.cells} surface="card" />
          </HStack>
        )}

        {(card.metric || card.progress) && (
          <HStack gap={1.5} vAlign="center" wrap="wrap" xstyle={styles.cardBody}>
            {card.metric && <ListCell column={card.metric} cells={card.cells} surface="card" />}
            {card.metric && card.progress && <Text type="supporting" color="secondary">·</Text>}
            {card.progress && (
              <HStack gap={1} vAlign="center" xstyle={styles.chipItem}>
                {standaloneProgressLabeled && <Text type="supporting" color="secondary" maxLines={1}>{t(card.progress.header)}</Text>}
                <ListCell column={card.progress} cells={card.cells} surface="card" />
              </HStack>
            )}
          </HStack>
        )}

        {card.lines.map((column) => (
          <HStack key={column.key} gap={1.5} vAlign="center" xstyle={styles.cardBody}>
            <ListCell column={column} cells={card.cells} surface="card" />
          </HStack>
        ))}

        {hasSignals && (
          <HStack gap={2} vAlign="center" wrap="wrap" xstyle={styles.cardBody}>
            {card.chips.map((column) => {
              const labeled = column.boolean || ["number", "date", "time", "quantity"].includes(column.kind ?? "");
              return (
                <HStack key={column.key} gap={1} vAlign="center" xstyle={styles.chipItem}>
                  {labeled && <Text type="supporting" color="secondary" maxLines={1}>{t(column.header)}</Text>}
                  <ListCell column={column} cells={card.cells} surface="card" />
                </HStack>
              );
            })}
            {inlineRelated && (
              <Text type="supporting" color="secondary" maxLines={1}>{related}</Text>
            )}
          </HStack>
        )}

        {blockRelated && (
          <Text type="supporting" color="secondary" maxLines={1}>{related}</Text>
        )}
      </VStack>

      {hasFooter && (
        <HStack gap={2} vAlign="center" xstyle={styles.footer}>
          {card.owner ? (
            <ListCell column={card.owner} cells={card.cells} surface="card" />
          ) : card.footerCode ? (
            <ListCell column={card.footerCode} cells={card.cells} surface="card" />
          ) : null}
          <StackItem size="fill" />
          {card.updated && <ListCell column={card.updated} cells={card.cells} surface="card" />}
        </HStack>
      )}
    </VStack>
  );
}

export function InteractiveCard({ card, onSelect, selected }: { card: BoardCard; onSelect: (id: string) => void; selected: boolean }) {
  return (
    <ClickableCard padding={3} variant={selected ? "blue" : "default"} xstyle={[styles.cardBody, motionStyles.pressable]}
      label={card.title} onClick={() => onSelect(card.id)}>
      <CardBody card={card} onSelect={onSelect} embedded />
    </ClickableCard>
  );
}

const sortColumn = (items: BoardCard[], ids?: string[]) => {
  if (!ids || ids.length === 0) return items;
  const rank = new Map(ids.map((id, position) => [id, position]));
  return [...items].sort((a, b) => {
    const ra = rank.get(a.id);
    const rb = rank.get(b.id);
    if (ra !== undefined && rb !== undefined) return ra - rb;
    if (ra !== undefined) return -1;
    if (rb !== undefined) return 1;
    return 0;
  });
};

export function BoardView({ columns, cards, onMove, accepts, onCreate, onSelect, selectedId, page, total, solo, embedded = false, partial = page?.hasMore }: BoardProps) {
  useFormatConfig();
  const shellGutter = useGutter();
  const gutter = embedded ? 0 : shellGutter;
  const columnsScroll = useRef<HTMLDivElement | null>(null);
  const [optimistic, setOptimistic] = useState<Record<string, string>>({});
  const [order, setOrder] = useState<Record<string, string[]>>({});

  useEffect(() => {
    setOptimistic((previous) => {
      if (Object.keys(previous).length === 0) return previous;
      const next: Record<string, string> = {};
      for (const [id, col] of Object.entries(previous)) {
        const card = cards.find((entry) => entry.id === id);
        if (card && card.column !== col) next[id] = col;
      }
      return Object.keys(next).length === Object.keys(previous).length ? previous : next;
    });
  }, [cards]);

  const shownCards = useMemo(
    () => (Object.keys(optimistic).length === 0 ? cards : cards.map((card) => (card.id in optimistic ? { ...card, column: optimistic[card.id] } : card))),
    [cards, optimistic],
  );

  const known = useMemo(() => new Set(columns.map((column) => column.key)), [columns]);

  const placeCard = (id: string, to: string, index: number) => {
    const targetKey = known.has(to) ? to : "";
    const currentInTarget = sortColumn(
      shownCards.filter((card) => (targetKey ? card.column === targetKey : !known.has(card.column)) && card.id !== id),
      order[targetKey],
    ).map((card) => card.id);
    const clamped = Math.max(0, Math.min(index, currentInTarget.length));
    const nextTargetIds = [...currentInTarget.slice(0, clamped), id, ...currentInTarget.slice(clamped)];
    setOrder((previous) => {
      const next: Record<string, string[]> = {};
      for (const [col, ids] of Object.entries(previous)) {
        if (col === targetKey) continue;
        const filtered = ids.filter((entry) => entry !== id);
        if (filtered.length > 0) next[col] = filtered;
      }
      next[targetKey] = nextTargetIds;
      return next;
    });
  };

  const handleMove = onMove && ((id: string, to: string, index: number) => {
    const existing = shownCards.find((card) => card.id === id);
    const from = existing?.column ?? "";
    const previousOrder = order;
    placeCard(id, to, index);
    if (to === from) return;
    setOptimistic((previous) => ({ ...previous, [id]: to }));
    const clear = () => {
      setOptimistic((previous) => {
        if (!(id in previous)) return previous;
        const { [id]: _, ...rest } = previous;
        return rest;
      });
      setOrder(previousOrder);
    };
    const pending = onMove(id, to);
    if (pending && typeof pending.then === "function") {
      pending.catch(clear);
    }
  });

  const { drag, press, floating, landing, target, item } = useDrag(handleMove, accepts, columnsScroll);

  const lifted = drag ? shownCards.find((card) => card.id === drag.id) : undefined;
  const heights = new Map<string, number>();
  if (embedded) for (const card of shownCards) {
    const bodyRows =
      (card.context ? 1 : 0) +
      (card.metric || card.progress ? 1 : 0) +
      card.lines.length +
      (card.chips.length > 0 || card.cells.__related ? 1 : 0);
    const height = (card.actions ? 80 : 58) + bodyRows * 24 + (card.owner || card.footerCode || card.updated ? 28 : 0);
    heights.set(card.column, (heights.get(card.column) ?? 0) + height);
  }
  const peekHeight = (total ? 96 : 60) + Math.max(144, ...heights.values());
  const missing = shownCards.filter((card) => !known.has(card.column));

  const handleCardClick = (event: ReactMouseEvent<HTMLElement>, id: string) => {
    if (!onSelect) return;
    if (event.target instanceof Element && event.target.closest("a, button, input, select, textarea, [role=menuitem]")) return;
    onSelect(id);
  };

  const column = ({ key, label, dot, control }: BoardProps["columns"][number]): ReactNode => {
    const raw = key ? shownCards.filter((card) => card.column === key) : missing;
    const own = sortColumn(raw, order[key]);
    const resting = drag ? own.filter((card) => card.id !== drag.id) : own;
    const ghostIndex = drag?.target === key ? Math.max(0, Math.min(drag.index, resting.length)) : -1;
    const amounts = new Map<string, bigint>();
    let numeric: number | undefined;
    for (const card of own) {
      const { __amount: amount, __currency: currency } = card.cells;
      if (!total || amount === undefined) continue;
      if (currency) amounts.set(currency, (amounts.get(currency) ?? 0n) + BigInt(amount));
      else numeric = (numeric ?? 0) + Number(amount);
    }
    const subtotalEntries: [string, string | number][] = [...amounts].map(([currency, amount]) => [currency, String(amount)]);
    if (numeric !== undefined) subtotalEntries.push(["", numeric]);
    return (
      <Card key={key} variant="muted" padding={0} xstyle={[styles.column, embedded && styles.fluidColumn]}>
        <Layout
          height="fill"
          header={
            <LayoutHeader hasDivider padding={3}>
              <VStack gap={1}>
                <HStack hAlign="between" vAlign="center">
                  <HStack gap={2} vAlign="center">
                    {dot && <DotMark dot={dot} label={label} />}
                    {control ?? <Heading level={4}>{label}</Heading>}
                  </HStack>
                  <HStack gap={1} vAlign="center">
                    <NumberValue value={own.length} integer size="xs" color="secondary" />
                    {partial && <Text type="supporting" color="secondary">+</Text>}
                    {onCreate && key && (
                      <IconButton label={t("New in {column}").replace("{column}", label)} tooltip={t("New in {column}").replace("{column}", label)}
                        variant="ghost" size="sm" icon={<Icon icon={PlusIcon} size="sm" />} onClick={() => onCreate(key)} />
                    )}
                  </HStack>
                </HStack>
                {total && subtotalEntries.length > 0 && (
                  <HStack gap={1} vAlign="center" wrap="wrap">
                    <Text type="supporting" color="secondary">
                      {t(total)} · {partial ? t("Loaded subtotal") : t("Total")} ·
                    </Text>
                    {subtotalEntries.map(([currency, amount], idx) => (
                      <Fragment key={currency || idx}>
                        {idx > 0 && <Text type="supporting" color="secondary">·</Text>}
                        {currency ? (
                          <MoneyValue value={{ amount, currency }} size="xs" compact color="secondary" />
                        ) : (
                          <NumberValue value={amount} size="xs" compact color="secondary" />
                        )}
                      </Fragment>
                    ))}
                  </HStack>
                )}
              </VStack>
            </LayoutHeader>
          }
          content={
            <LayoutContent
              role="region"
              label={label}
              padding={2}
              xstyle={[dragStyles.target, drag?.target === key && dragStyles.targetOver]}
              ref={target(key)}>
              <VStack gap={2}>
                {own.length === 0 && ghostIndex < 0 && !control && <Text type="supporting" color="secondary">{t("Nothing in this column yet")}</Text>}
                {resting.map((card, index) => (
                  <Fragment key={card.id}>
                    {drag && ghostIndex === index && <VStack ref={landing} xstyle={dragStyles.ghost(drag.height)} />}
                    {embedded && onSelect && !onMove ? <InteractiveCard card={card} onSelect={onSelect} selected={card.id === selectedId} /> : (
                      <Card
                        padding={3}
                        variant={selectedId === card.id ? "blue" : "default"}
                        xstyle={[dragStyles.item, drag && dragStyles.dragging, !onMove && dragStyles.fixed, Boolean(onSelect) && !onMove && styles.clickableCard]}
                        ref={item(card.id, key)}
                        onClick={(event: ReactMouseEvent<HTMLElement>) => handleCardClick(event, card.id)}
                        onPointerDown={(event: ReactPointerEvent) => press(event, card.id, card.column)}>
                        <CardBody card={card} onSelect={onSelect} embedded={embedded} />
                      </Card>
                    )}
                  </Fragment>
                ))}
                {drag && ghostIndex === resting.length && <VStack ref={landing} xstyle={dragStyles.ghost(drag.height)} />}
                {page?.hasMore && <Button label={t("Load more")} variant="secondary" size="sm" isLoading={page.loading} onClick={page.loadMore} />}
              </VStack>
            </LayoutContent>
          }
        />
      </Card>
    );
  };

  return (
    <>
      <HStack gap={embedded ? 2 : 3} paddingInline={gutter} paddingBlockEnd={gutter} ref={columnsScroll} xstyle={[styles.columns, embedded && styles.embedded(peekHeight), solo && styles.solo]}>
        {columns.map(column)}
        {missing.length > 0 && column({ key: "", label: t("None") })}
      </HStack>
      {drag && lifted && (
        <Card ref={floating} padding={3} xstyle={[dragStyles.floating, dragStyles.floatingAt(drag.x, drag.y, drag.width)]}>
          <CardBody card={lifted} embedded={embedded} />
        </Card>
      )}
    </>
  );
}
