import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Grid } from "@astryxdesign/core/Grid";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import {
  ArrowDownIcon, ArrowUpIcon, Bars3BottomLeftIcon, CalendarDaysIcon, CheckCircleIcon,
  PlusIcon, QueueListIcon, RectangleGroupIcon, RectangleStackIcon, ShareIcon, Squares2X2Icon, TableCellsIcon, XMarkIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ReactNode, useState } from "react";
import { type Plan, type Block, type Kind, firstBlock, fits, kinds, maxBlocks, required, slots } from "../../host/viewPlan";
import { t } from "../../i18n";
import { type Field, labelOf } from "./data";

const container = "smart-editor";
const styles = stylex.create({
  container: { containerType: "inline-size", containerName: container, width: "100%" },
  split: {
    display: "grid", gap: 12, alignItems: "start", gridTemplateColumns: "minmax(0, 1fr)",
    ["@container " + container + " (min-width: 680px)"]: { gridTemplateColumns: "minmax(240px, 28%) minmax(0, 1fr)" },
  },
  outline: { minWidth: 0 },
  rail: {
    display: "none", minWidth: 0,
    ["@container " + container + " (min-width: 680px)"]: { display: "block" },
  },
  mobile: {
    ["@container " + container + " (min-width: 680px)"]: { display: "none" },
  },
  slot: { flex: "0 1 220px", minWidth: 148, maxWidth: "100%" },
  tile: { minWidth: 0, height: "100%" },
});

const icons = {
  bars: Bars3BottomLeftIcon, matrix: Squares2X2Icon, groups: QueueListIcon, records: TableCellsIcon,
  timeline: CalendarDaysIcon, map: ShareIcon, board: RectangleGroupIcon, cards: RectangleStackIcon, coverage: CheckCircleIcon,
};

function explanation(kind: Kind) {
  switch (kind) {
    case "bars": return t("See the size of each category.");
    case "coverage": return t("Check how often a field has a value.");
    case "matrix": return t("Compare totals and counts across two fields.");
    case "groups": return t("Read records together by category.");
    case "records": return t("Read individual values in a dense table.");
    case "timeline": return t("Read dated records in chronological order.");
    case "map": return t("See connections, then pick a group or record.");
    case "board": return t("Read a workflow or queue in lanes.");
    case "cards": return t("Choose what to read at a glance.");
  }
}

function slotLabel(kind: Kind, at: number) {
  const slot = slots(kind)[at];
  if (slot === "time") return t("Date field");
  if (kind === "matrix") return at === 0 ? t("Rows") : t("Columns");
  if (slot === "dimension") return t("Group by");
  return t(at < required(kind) ? "Field" : "Detail field");
}

export function Editor({ fields, plan, change, preview }: {
  fields: Field[]; plan: Plan; change: (plan: Plan) => void; preview: (block: Block) => ReactNode;
}) {
  const [chosen, choose] = useState(0);
  const [library, showLibrary] = useState(false);
  const index = Math.min(chosen, plan.length - 1);
  const [kind, ...names] = plan[index];
  const byName = new Map(fields.map(f => [f.name, f]));
  function move(by: number) {
    const next = plan.slice();
    next.splice(index + by, 0, ...next.splice(index, 1));
    change(next);
    choose(index + by);
  }
  function setField(name: string, at: number) {
    const updated = names.slice();
    if (name) updated[at] = name;
    else updated.splice(at, 1);
    const next: Block = [kind, ...updated];
    change(plan.map((block, i) => i === index ? next : block));
  }
  const canAdd = plan.length < maxBlocks;
  return (
    <VStack gap={2} xstyle={styles.container}>
      <VStack xstyle={styles.split}>
        <VStack gap={2} xstyle={styles.mobile}>
          <Selector label={t("Layout order")} options={plan.map(([k], i) => ({ value: String(i), label: (i + 1) + " · " + labelOf(k) }))}
            value={String(index)} onChange={value => { choose(Number(value)); showLibrary(false); }} />
          <Button label={t("Add block")} size="sm" variant="secondary" icon={<Icon icon={PlusIcon} size="sm" />}
            isDisabled={!canAdd} onClick={() => showLibrary(!library)} />
        </VStack>
        <Card padding={3} variant="muted" xstyle={styles.rail}>
          <VStack gap={2}>
            <HStack gap={2} vAlign="center">
              <StackItem size="fill"><Text type="label" weight="semibold">{t("Layout order")}</Text></StackItem>
              <Button label={t("Add block")} size="sm" variant="secondary" icon={<Icon icon={PlusIcon} size="sm" />}
                isDisabled={!canAdd} onClick={() => showLibrary(!library)} />
            </HStack>
            <VStack gap={1}>
              {plan.map(([k, ...values], i) => (
                <ClickableCard key={i} padding={2} label={labelOf(k) + " · " + (i + 1)}
                  variant={i === index ? "blue" : "transparent"} onClick={() => { choose(i); showLibrary(false); }}>
                  <HStack gap={2} vAlign="center">
                    <Icon icon={icons[k]} size="sm" />
                    <StackItem size="fill">
                      <Text type="label" weight="semibold">{labelOf(k)}</Text>
                    </StackItem>
                    <Text type="supporting" color="secondary" maxLines={1}>{values.map(name => t(byName.get(name)!.title)).join(" · ")}</Text>
                  </HStack>
                </ClickableCard>
              ))}
            </VStack>
          </VStack>
        </Card>
        <VStack gap={3}>
          <Card padding={4} xstyle={styles.outline}>
            <VStack gap={3}>
              <HStack gap={2} vAlign="center" wrap="wrap">
                <Icon icon={icons[kind]} size="md" />
                <StackItem size="fill"><Text type="body" weight="semibold">{labelOf(kind)}</Text></StackItem>
                <IconButton variant="ghost" size="sm" label={t("Move up")} icon={<Icon icon={ArrowUpIcon} size="sm" />} isDisabled={!index} onClick={() => move(-1)} />
                <IconButton variant="ghost" size="sm" label={t("Move down")} icon={<Icon icon={ArrowDownIcon} size="sm" />} isDisabled={index === plan.length - 1} onClick={() => move(1)} />
                <IconButton variant="ghost" size="sm" label={t("Remove block")} icon={<Icon icon={XMarkIcon} size="sm" />} isDisabled={plan.length === 1}
                  onClick={() => change(plan.filter((_, i) => i !== index))} />
              </HStack>
              <Text type="supporting" color="secondary">{explanation(kind)}</Text>
              <HStack gap={2} wrap="wrap">
                {slots(kind).slice(0, names.length + 1).map((slot, at) => {
                  const options = fields.filter(f => fits(slot, f) && (!names.includes(f.name) || f.name === names[at]))
                    .map(f => ({ label: t(f.title), value: f.name }));
                  if (!options.length) return null;
                  if (at >= required(kind)) options.unshift({ value: "", label: names[at] ? t("Remove field") : t("Add field") });
                  return (
                    <VStack key={at} xstyle={styles.slot}>
                      <Selector label={slotLabel(kind, at)} value={names[at] ?? ""} options={options}
                        onChange={value => setField(value, at)} />
                    </VStack>
                  );
                })}
              </HStack>
            </VStack>
          </Card>
          <VStack gap={2} padding={3}>
            <Text type="supporting" color="secondary">{t("Current block preview")}</Text>
            {preview(plan[index])}
          </VStack>
        </VStack>
      </VStack>
      {canAdd && library && (
        <Grid columns={{ minWidth: 190, max: 4 }} gap={2}>
          {kinds.map(k => {
            const block = firstBlock(k, fields);
            if (!block || plan.some(b => JSON.stringify(b) === JSON.stringify(block))) return null;
            return (
              <ClickableCard key={k} padding={3} label={labelOf(k)} xstyle={styles.tile} onClick={() => {
                change([...plan, block]); choose(plan.length); showLibrary(false);
              }}>
                <VStack gap={1.5}>
                  <Icon icon={icons[k]} size="md" />
                  <Text type="label" weight="semibold">{labelOf(k)}</Text>
                  <Text type="supporting" color="secondary">{explanation(k)}</Text>
                </VStack>
              </ClickableCard>
            );
          })}
        </Grid>
      )}
    </VStack>
  );
}
