import { useClickableContainer } from "@astryxdesign/core/hooks";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { borderVars, colorVars, fontWeightVars, radiusVars, shadowVars } from "@astryxdesign/core/theme/tokens.stylex";
import { CheckIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useRef } from "react";
import { t } from "../../i18n";
import { resolveChoiceDot } from "../../semantic";
import { DotMark } from "../DotMark";
import { dotOf } from "../ListDetail";
import { motionStyles } from "../motion";
import type { Dot } from "../Transitions";
import { plain } from "../values";
import { buckets, type BlockProps, type Bucket, keyOf, primaryMeasureOf } from "./data";
import { exactRatio, rollupRows, type ExactTotal } from "./exactMath";
import { coverageKey, selected, type Slice } from "./focus";
import { useWindowed } from "./Pager";
import { ExactTotalValue, type ExpressionTone, ProportionBar } from "./primitives";

export function bucketDot(props: BlockProps, group: Bucket): Dot | undefined {
  const first = group.rows[0];
  if (!first) return undefined;
  return props.projection.cells.get(String(first.id))?.[dotOf(group.field)] as Dot | undefined;
}

function toneForDot(dot: Dot | undefined, active: boolean): ExpressionTone {
  if (active) return "accent";
  if (dot === "success") return "success";
  if (dot === "warning") return "warning";
  if (dot === "error") return "error";
  if (dot === "accent") return "info";
  if (
    dot === "blue" ||
    dot === "purple" ||
    dot === "teal" ||
    dot === "cyan" ||
    dot === "pink" ||
    dot === "green" ||
    dot === "orange" ||
    dot === "red"
  ) {
    return dot;
  }
  return "neutral";
}

const styles = stylex.create({
  row: {
    borderRadius: radiusVars["--radius-element"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: "transparent",
    minWidth: 0,
    backgroundColor: { default: "transparent", ":hover": colorVars["--color-overlay-hover"] },
    cursor: "pointer",
  },
  rowActive: {
    backgroundColor: "var(--_accent-soft)",
    borderColor: "var(--_accent-line)",
    boxShadow: shadowVars["--shadow-inset-selected"],
  },
  disabled: { cursor: "default", backgroundColor: "transparent" },
  label: { minWidth: 0, justifyContent: "flex-start" },
  restingLabel: { fontWeight: fontWeightVars["--font-weight-normal"] },
  share: { width: 38, flexShrink: 0 },
  legend: { minWidth: 0 },
  blockCard: {
    flexGrow: 1,
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-surface"],
  },
});

function Choice({
  slice,
  count,
  total,
  ratio,
  dot,
  measureTotal,
  surface,
  compact,
}: {
  slice: Slice;
  count: number;
  total: number;
  ratio: number;
  dot?: Dot;
  measureTotal?: ExactTotal;
  surface: BlockProps;
  compact?: boolean;
}) {
  const active = selected(surface.filters, [slice]);
  const disabled = !count && !active;
  const containerRef = useRef<HTMLElement>(null);
  const choose = () => surface.drill([slice]);
  const click = useClickableContainer({ containerRef, onClick: choose, disabled });
  const countShare = total ? count / total : 0;
  return (
    <VStack
      ref={containerRef}
      {...click}
      gap={1}
      paddingInline={2}
      paddingBlock={1}
      xstyle={[styles.row, active && styles.rowActive, !disabled && motionStyles.pressable, disabled && styles.disabled]}
    >
      <HStack gap={1.5} vAlign="center">
        {dot && <DotMark dot={dot} label={slice.label} decorative />}
        <StackItem size="fill" xstyle={styles.legend}>
          <ToggleButton
            size="sm"
            label={slice.label}
            isPressed={active}
            isDisabled={disabled}
            onPressedChange={choose}
            xstyle={[styles.label, !active && styles.restingLabel]}
            tooltip={slice.label}
          >
            {slice.label}
          </ToggleButton>
        </StackItem>
        {active && <Icon icon={CheckIcon} size="sm" color="accent" />}
        {measureTotal && (measureTotal.kind === "money" || (measureTotal.kind === "number" && Boolean(measureTotal.unit))) && (
          <ExactTotalValue total={measureTotal} size="xs" compact color="secondary" weight="medium" />
        )}
        <Text type="label" weight="medium" hasTabularNumbers>
          {count}
        </Text>
        {!compact && (
          <HStack xstyle={styles.share} hAlign="end">
            <Text type="supporting" color="secondary" hasTabularNumbers>
              {Math.round(countShare * 100)}%
            </Text>
          </HStack>
        )}
      </HStack>
      {!compact && <ProportionBar ratio={ratio} tone={toneForDot(dot, active)} size="hairline" />}
    </VStack>
  );
}

export function Bars(props: BlockProps) {
  const field = props.fields[0];
  const measure = primaryMeasureOf(props.described, props.described.table);
  const groups = buckets({ ...props, rows: props.universe }, field);
  const { visible, pager } = useWindowed(groups, 7, t("Groups"));
  const rowsByBucket = new Map<string, Record<string, unknown>[]>();
  for (const row of props.rows) {
    const key = keyOf(row, field.name);
    const list = rowsByBucket.get(key) ?? [];
    list.push(row);
    rowsByBucket.set(key, list);
  }
  const grandTotal = rollupRows(props.rows, measure);
  const useValueRatio = Boolean(grandTotal && grandTotal.kind !== "mixed" && grandTotal.scaled > 0n);

  return (
    <VStack gap={1} padding={3} xstyle={styles.blockCard}>
      {visible.map((group, index) => {
        const matched = rowsByBucket.get(group.key) ?? [];
        const bucketMeasure = rollupRows(matched, measure);
        const ratio =
          useValueRatio && grandTotal && grandTotal.kind !== "mixed" && bucketMeasure && bucketMeasure.kind !== "mixed"
            ? exactRatio(bucketMeasure.scaled > 0n ? bucketMeasure.scaled : 0n, grandTotal.scaled)
            : props.rows.length
              ? matched.length / props.rows.length
              : 0;
        const resolvedDot = bucketDot(props, group) ?? (group.key ? resolveChoiceDot(field, group.key, undefined, index) : "neutral");
        return (
          <Choice
            key={group.key}
            slice={group}
            count={matched.length}
            total={props.rows.length}
            ratio={ratio}
            dot={resolvedDot}
            measureTotal={bucketMeasure}
            surface={props}
          />
        );
      })}
      {pager}
    </VStack>
  );
}

export function Coverage(props: BlockProps) {
  const { fields, rows } = props;
  const field = fields[0].name;
  const present = rows.reduce((n, row) => n + Number(coverageKey(plain(row[field])) === "present"), 0);
  const missing = rows.length - present;
  const ratio = rows.length ? present / rows.length : 0;
  return (
    <VStack gap={2} padding={3} xstyle={styles.blockCard}>
      <HStack vAlign="center" hAlign="between" gap={2}>
        <Text type="supporting" color="secondary">
          {t("Completeness")}
        </Text>
        <Text type="body" weight="semibold" hasTabularNumbers>
          {rows.length ? Math.round(100 * ratio) + "%" : "—"}
        </Text>
      </HStack>
      <ProportionBar ratio={ratio} tone={ratio >= 1 ? "success" : "accent"} size="hairline" />
      <VStack gap={0.5}>
        <Choice
          slice={{ field, key: "present", label: t("Has value") }}
          count={present}
          total={rows.length}
          ratio={ratio}
          dot={present > 0 ? "success" : undefined}
          surface={props}
          compact
        />
        <Choice
          slice={{ field, key: "missing", label: t("Not set") }}
          count={missing}
          total={rows.length}
          ratio={rows.length ? missing / rows.length : 0}
          dot={missing > 0 ? "neutral" : undefined}
          surface={props}
          compact
        />
      </VStack>
    </VStack>
  );
}
