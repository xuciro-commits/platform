import { Button } from "@astryxdesign/core/Button";
import { Grid } from "@astryxdesign/core/Grid";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { ArrowsRightLeftIcon, XMarkIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ReactNode, useMemo, useState } from "react";
import { type Block, compactBlock, dimension, type Plan } from "../../host/viewPlan";
import { t } from "../../i18n";
import { motionStyles } from "../motion";
import { plain } from "../values";
import { BlockBody, Records } from "./Blocks";
import { type Field, labelOf, type Surface } from "./data";
import { focusRows, type Slice, toggle } from "./focus";

const styles = stylex.create({
  block: { minWidth: 0, height: "100%" },
  header: { minHeight: 26 },
  chip: { maxWidth: "100%" },
});

type Panel = { body: ReactNode; compact: boolean; binding: string; block: string };

function Shelf({ blocks, narrow }: { blocks: Panel[]; narrow: boolean }) {
  const [key, pick] = useState("");
  if (!narrow || blocks.length < 2) {
    return (
      <Grid columns={{ minWidth: 268, max: 3, repeat: "fit" }} gap={5}>
        {blocks.map((b) => b.body)}
      </Grid>
    );
  }
  const current = blocks.find((b) => b.block === key) ?? blocks[0];
  return (
    <VStack gap={1.5}>
      {blocks.length <= 3 ? (
        <SegmentedControl label={t("Filter")} size="sm" value={current.block} onChange={pick}>
          {blocks.map((b) => (
            <SegmentedControlItem key={b.block} value={b.block} label={b.binding} />
          ))}
        </SegmentedControl>
      ) : (
        <Selector
          label={t("Filter")}
          isLabelHidden
          value={current.block}
          onChange={pick}
          options={blocks.map((b) => ({ value: b.block, label: b.binding }))}
        />
      )}
      {current.body}
    </VStack>
  );
}

export function PlanPanel({
  plan,
  fields,
  onChange,
  operable = true,
  ...props
}: Surface & {
  plan: Plan;
  fields: Field[];
  operable?: boolean;
  onChange?: (plan: Plan) => void;
}) {
  const [filters, select] = useState<Slice[]>([]);
  const [swaps, swapLocally] = useState<Record<string, boolean>>({});
  const read = useMemo(() => focusRows(props.rows, filters, (row, field) => plain(row[field])), [props.rows, filters]);
  const visible = read();
  const byName = new Map(fields.map((f) => [f.name, f]));
  if (props.projection.loading) return <Skeleton height={240} />;
  if (!props.rows.length) return <Text color="secondary">{t("No matching records")}</Text>;

  function drill(slices: Slice[]) {
    select(toggle(filters, slices));
  }

  const shared = { ...props, universe: props.rows, filters, drill, operable };
  const responsible = plan.findIndex(([kind]) => !compactBlock(kind));
  const hasRecords = plan.some(([kind]) => kind === "records" || kind === "groups");
  const selection = filters.length > 0 && (
    <>
      <Text role="status" type="supporting" color="secondary" hasTabularNumbers>
        {t("Selected records")} · {visible.length} / {props.rows.length}
      </Text>
      {filters.map((slice) => (
        <HStack key={slice.field} xstyle={[styles.chip, motionStyles.popEnter]}>
          <Button
            variant="secondary"
            size="sm"
            endContent={<Icon icon={XMarkIcon} size="sm" />}
            label={t(byName.get(slice.field)!.title) + " · " + slice.label}
            onClick={() => drill([slice])}
          />
        </HStack>
      ))}
      <StackItem size="fill" />
      <Button variant="ghost" size="sm" label={t("Clear selection")} onClick={() => drill([])} />
    </>
  );
  const blocks = plan.map(([kind, ...names], index) => {
    const block = JSON.stringify([kind, ...names]);
    const pivot = kind === "map" || kind === "matrix" ? names.findIndex((name, i) => i > 0 && dimension(byName.get(name)!)) : -1;
    const flipped = names.slice();
    if (pivot > 0) [flipped[0], flipped[pivot]] = [flipped[pivot], flipped[0]];
    const selectedFields = (swaps[block] ? flipped : names).map((name) => byName.get(name)!);
    function swap() {
      if (onChange) {
        const replacement: Block = [kind, ...flipped];
        onChange(plan.map((b, i) => (i === index ? replacement : b)));
      } else {
        swapLocally({ ...swaps, [block]: !swaps[block] });
      }
    }
    const binding =
      kind === "records" || kind === "cards"
        ? ""
        : selectedFields
            .slice(0, kind === "matrix" ? 2 : 1)
            .map((f) => t(f.title))
            .join(" × ");
    const compact = compactBlock(kind);
    const axes = compact ? names.slice(0, 1) : kind === "matrix" ? names : [];
    const rows = read(...axes);
    const tucked = props.projection.compact && compact && [plan[index - 1], plan[index + 1]].some((b) => b && compactBlock(b[0]));
    const hasHeading = !tucked && (plan.length > 1 || (kind !== "records" && kind !== "cards"));
    const body = (
      <VStack key={block} gap={1.5} xstyle={styles.block}>
        {hasHeading && (
          <HStack vAlign="center" gap={2} wrap="wrap" xstyle={styles.header}>
            <Text type="label" weight="medium">
              {binding || labelOf(kind)}
            </Text>
            {pivot > 0 && (
              <IconButton
                size="sm"
                variant="ghost"
                label={t("Swap dimensions")}
                icon={<Icon icon={ArrowsRightLeftIcon} size="sm" />}
                onClick={swap}
              />
            )}
            {index === responsible && selection}
          </HStack>
        )}
        {rows.length || axes.length ? (
          <BlockBody
            key={selectedFields.map((f) => f.name).join(":")}
            {...shared}
            kind={kind}
            fields={selectedFields}
            rows={rows}
            solo={plan.length === 1}
          />
        ) : (
          <Text color="secondary">{t("No matching records")}</Text>
        )}
      </VStack>
    );
    return { body, compact, block, binding };
  });
  const rows: ReactNode[] = [];
  let shelf: Panel[] = [];
  function flush() {
    if (!shelf.length) return;
    rows.push(<Shelf key={"shelf:" + rows.length} blocks={shelf} narrow={props.projection.compact} />);
    shelf = [];
  }
  for (const block of blocks) {
    if (block.compact) shelf.push(block);
    else {
      flush();
      rows.push(block.body);
    }
  }
  flush();
  return (
    <VStack
      gap={4}
      onKeyDown={(event) => {
        if (event.key !== "Escape" || event.defaultPrevented || !filters.length || props.activeId) return;
        if (
          !(event.target instanceof HTMLElement) ||
          !event.target.closest("button") ||
          event.target.closest('[role=menu], [aria-haspopup="menu"]')
        ) {
          return;
        }
        event.stopPropagation();
        drill([]);
      }}
    >
      {rows}
      {selection && !hasRecords && (
        <VStack gap={2}>
          {responsible < 0 && (
            <HStack gap={2} wrap="wrap" vAlign="center">
              {selection}
            </HStack>
          )}
          {visible.length > 0 && <Records {...shared} rows={visible} fields={fields.slice(0, 5)} />}
        </VStack>
      )}
    </VStack>
  );
}
