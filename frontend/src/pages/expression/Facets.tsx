import { useClickableContainer } from "@astryxdesign/core/hooks";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Stack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Heading, Text } from "@astryxdesign/core/Text";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { CheckIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useRef } from "react";
import { t } from "../../i18n";
import { dotOf } from "../ListDetail";
import { motionStyles } from "../motion";
import { plain } from "../values";
import { buckets, type BlockProps, type Bucket, keyOf } from "./data";
import { coverageKey, selected, type Slice } from "./focus";
import { useWindowed } from "./Pager";

const palette = ["blue", "teal", "purple", "orange", "cyan", "pink", "indigo", "brown"];
export function paint(props: BlockProps, group: Bucket, rank: number) {
  const dot = props.projection.cells.get(String(group.rows[0].id))?.[dotOf(group.field)];
  if (dot === "accent") return colorVars["--color-info"];
  if (dot === "success" || dot === "warning" || dot === "error") return "var(--color-" + dot + ")";
  if (dot === "neutral" || group.key === "null") return "var(--color-data-neutral)";
  return "var(--color-data-categorical-" + (dot ?? palette[rank % palette.length]) + ")";
}

const styles = stylex.create({
  row: {
    position: "relative", borderRadius: radiusVars["--radius-inner"], minWidth: 0,
    backgroundColor: { default: "transparent", ":hover": colorVars["--color-overlay-hover"] },
    cursor: "pointer",
  },
  fill: (color: string, ratio: number) => ({
    position: "absolute", insetBlock: 0, insetInlineStart: 0, width: ratio * 100 + "%",
    backgroundColor: color, opacity: 0.13, borderRadius: radiusVars["--radius-inner"],
    transitionProperty: "width, opacity", transitionDuration: "var(--motion-spring)", transitionTimingFunction: "var(--ease-apple)",
    pointerEvents: "none", "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  }),
  mark: (color: string) => ({ backgroundColor: color, borderRadius: radiusVars["--radius-full"], width: 4, height: 18, flexShrink: 0 }),
  chosen: { opacity: 0.28 },
  disabled: { cursor: "default", backgroundColor: "transparent" },
  label: { minWidth: 0, justifyContent: "flex-start" },
  share: { width: 40, flexShrink: 0 },
  ring: (part: number) => ({
    flexShrink: 0, width: 92, height: 92, borderRadius: radiusVars["--radius-full"],
    backgroundImage: "conic-gradient(var(--color-data-categorical-teal) " + part * 100 + "%, var(--color-neutral) 0)",
  }),
  center: { width: 72, height: 72, borderRadius: radiusVars["--radius-full"], backgroundColor: colorVars["--color-background-surface"] },
  legend: { minWidth: 0 },
});

function Choice({ slice, count, total, color, surface, compact }: {
  slice: Slice; count: number; total: number; color: string; surface: BlockProps; compact?: boolean;
}) {
  const active = selected(surface.filters, [slice]);
  const disabled = !count && !active;
  const containerRef = useRef<HTMLElement>(null);
  const choose = () => surface.drill([slice]);
  const click = useClickableContainer({ containerRef, onClick: choose, disabled });
  const ratio = total ? count / total : 0;
  return (
    <HStack ref={containerRef} {...click} gap={1} paddingInline={2} vAlign="center"
      xstyle={[styles.row, !disabled && motionStyles.pressable, disabled && styles.disabled]}>
      {!compact && <Stack aria-hidden="true" xstyle={[styles.fill(color, ratio), active && styles.chosen]} />}
      <Stack aria-hidden="true" xstyle={styles.mark(color)} />
      <StackItem size="fill" xstyle={styles.legend}>
        <ToggleButton size="sm" label={slice.label} isPressed={active} isDisabled={disabled} onPressedChange={choose}
          xstyle={styles.label} tooltip={slice.label}>
          {slice.label}
        </ToggleButton>
      </StackItem>
      {active && <Icon icon={CheckIcon} size="sm" />}
      <Text type="label" weight="semibold" hasTabularNumbers>{count}</Text>
      {!compact && <HStack xstyle={styles.share} hAlign="end"><Text type="supporting" color="secondary" hasTabularNumbers>{Math.round(ratio * 100)}%</Text></HStack>}
    </HStack>
  );
}

export function Bars(props: BlockProps) {
  const field = props.fields[0];
  const groups = buckets({ ...props, rows: props.universe }, field);
  const { visible, pager } = useWindowed(groups, 5, t("Groups"));
  const counts = new Map<string, number>();
  for (const row of props.rows) {
    const key = keyOf(row, field.name);
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  return (
    <VStack gap={1}>
      {visible.map((group, i) => (
        <Choice key={group.key} slice={group} count={counts.get(group.key) ?? 0} total={props.rows.length}
          color={paint(props, group, i)} surface={props} />
      ))}
      {pager}
    </VStack>
  );
}

export function Coverage(props: BlockProps) {
  const { fields, rows } = props;
  const field = fields[0].name;
  const present = rows.reduce((n, row) => n + Number(coverageKey(plain(row[field])) === "present"), 0);
  const ratio = rows.length ? present / rows.length : 0;
  return (
    <HStack gap={3} vAlign="center" paddingBlock={2}>
      <HStack xstyle={styles.ring(ratio)} hAlign="center" vAlign="center">
        <HStack xstyle={styles.center} vAlign="center" hAlign="center">
          <Heading level={2}>{rows.length ? Math.round(100 * ratio) + "%" : "—"}</Heading>
        </HStack>
      </HStack>
      <StackItem size="fill" xstyle={styles.legend}>
        <VStack gap={1}>
          <Choice slice={{ field, key: "present", label: t("Has value") }} count={present} total={rows.length}
            surface={props} color="var(--color-data-categorical-teal)" compact />
          <Choice slice={{ field, key: "missing", label: t("Not set") }} count={rows.length - present} total={rows.length}
            surface={props} color="var(--color-data-neutral)" compact />
        </VStack>
      </StackItem>
    </HStack>
  );
}
