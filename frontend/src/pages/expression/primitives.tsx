import { HStack, Stack, VStack } from "@astryxdesign/core/Layout";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, durationVars, easeVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { t } from "../../i18n";
import { MoneyValue, NumberValue } from "../../semantic";
import type { ConservationBalance, ExactTotal } from "./exactMath";

export type ExpressionTone =
  | "accent"
  | "success"
  | "warning"
  | "error"
  | "info"
  | "neutral"
  | "blue"
  | "purple"
  | "teal"
  | "cyan"
  | "pink"
  | "green"
  | "orange"
  | "red";

const styles = stylex.create({
  track: {
    position: "relative",
    width: "100%",
    overflow: "hidden",
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  trackHairline: { height: 4 },
  trackSm: { height: 6 },
  trackMd: { height: 8 },
  fillBase: {
    height: "100%",
    borderRadius: radiusVars["--radius-full"],
    transitionProperty: "width",
    transitionDuration: durationVars["--duration-fast"],
    transitionTimingFunction: easeVars["--ease-move"],
    "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  },
  fillWidth: (pct: number) => ({
    width: `${Math.max(0, Math.min(100, Number(pct.toFixed(2))))}%`,
  }),
  toneAccent: { backgroundColor: colorVars["--color-accent"] },
  toneInfo: { backgroundColor: colorVars["--color-info"] },
  toneSuccess: { backgroundColor: colorVars["--color-success"] },
  toneWarning: { backgroundColor: colorVars["--color-warning"] },
  toneError: { backgroundColor: colorVars["--color-error"] },
  toneNeutral: { backgroundColor: colorVars["--color-border-emphasized"] },
  toneCategorical: (hue: string) => ({ backgroundColor: `var(--color-data-categorical-${hue})` }),
  benchmarkTick: (pct: number) => ({
    position: "absolute",
    insetBlock: 0,
    insetInlineStart: `${Math.max(0, Math.min(100, Number(pct.toFixed(2))))}%`,
    width: borderVars["--border-width"],
    backgroundColor: colorVars["--color-text-secondary"],
    pointerEvents: "none",
  }),
  metricCard: {
    minWidth: 180,
    flexGrow: 1,
    flexBasis: 200,
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-surface"],
  },
});

function fillToneStyle(tone: ExpressionTone = "accent") {
  switch (tone) {
    case "success":
      return styles.toneSuccess;
    case "warning":
      return styles.toneWarning;
    case "error":
      return styles.toneError;
    case "info":
      return styles.toneInfo;
    case "neutral":
      return styles.toneNeutral;
    case "blue":
    case "purple":
    case "teal":
    case "cyan":
    case "pink":
    case "green":
    case "orange":
    case "red":
      return styles.toneCategorical(tone);
    default:
      return styles.toneAccent;
  }
}

export type ProportionBarProps = {
  ratio: number;
  tone?: ExpressionTone;
  size?: "hairline" | "sm" | "md";
  benchmarkRatio?: number;
};

export function ProportionBar({
  ratio,
  tone = "accent",
  size = "hairline",
  benchmarkRatio,
}: ProportionBarProps) {
  const clamped = Number.isFinite(ratio) ? Math.max(0, Math.min(1, ratio)) : 0;
  const pct = clamped * 100;
  const heightStyle = size === "hairline" ? styles.trackHairline : size === "md" ? styles.trackMd : styles.trackSm;
  return (
    <Stack aria-hidden="true" xstyle={[styles.track, heightStyle]}>
      <Stack xstyle={[styles.fillBase, fillToneStyle(tone), styles.fillWidth(pct)]} />
      {benchmarkRatio !== undefined && Number.isFinite(benchmarkRatio) && (
        <Stack xstyle={styles.benchmarkTick(benchmarkRatio * 100)} />
      )}
    </Stack>
  );
}

export function ExactTotalValue({
  total,
  size = "sm",
  compact = false,
  color,
  weight,
}: {
  total: ExactTotal;
  size?: "xs" | "sm" | "md";
  compact?: boolean;
  color?: "primary" | "secondary";
  weight?: "normal" | "medium" | "semibold";
}) {
  if (total.kind === "money") {
    return (
      <MoneyValue
        value={total.formatted}
        size={size}
        compact={compact}
        color={color}
        weight={weight}
      />
    );
  }
  if (total.kind === "mixed") {
    return (
      <Text type="supporting" color="secondary" hasTabularNumbers>
        {total.currencies.join(" / ")}
      </Text>
    );
  }
  return (
    <HStack gap={1} vAlign="center">
      <NumberValue value={total.text} size={size} compact={compact} color={color} weight={weight} />
      {total.unit && (
        <Text type="supporting" color="secondary">
          {total.unit}
        </Text>
      )}
    </HStack>
  );
}

export type MetricItem = {
  key: string;
  label: string;
  total?: ExactTotal;
  text?: string;
  tone?: "success" | "warning" | "error" | "neutral";
};

export function MetricStrip({
  items,
  conservation,
}: {
  items: readonly MetricItem[];
  conservation?: ConservationBalance;
}) {
  if (!items.length && !conservation) return null;
  return (
    <HStack gap={3} wrap="wrap" vAlign="stretch">
      {items.map((item) => (
        <VStack key={item.key} gap={0.5} paddingBlock={2} paddingInline={3} xstyle={styles.metricCard}>
          <Text type="supporting" color="secondary" maxLines={1}>
            {item.label}
          </Text>
          <HStack gap={1.5} vAlign="center">
            {item.tone && <StatusDot variant={item.tone} label={item.label} />}
            {item.total ? (
              <ExactTotalValue total={item.total} size="sm" weight="semibold" />
            ) : (
              <Text type="body" weight="semibold" hasTabularNumbers>
                {item.text ?? "—"}
              </Text>
            )}
          </HStack>
        </VStack>
      ))}
      {conservation && (
        <VStack gap={0.5} paddingBlock={2} paddingInline={3} xstyle={styles.metricCard}>
          <Text type="supporting" color="secondary" maxLines={1}>
            {t(conservation.leftField.title)} / {t(conservation.rightField.title)}
          </Text>
          <HStack gap={2} vAlign="center">
            <StatusDot
              variant={conservation.balanced ? "success" : "warning"}
              label={conservation.balanced ? t("Equilibrium") : t("Imbalance")}
            />
            <ExactTotalValue total={conservation.left} size="sm" weight="medium" />
            <Text type="supporting" color="secondary">/</Text>
            <ExactTotalValue total={conservation.right} size="sm" weight="medium" />
            {!conservation.balanced && conservation.deltaText && (
              <Text type="supporting" color="secondary" hasTabularNumbers>
                ({t("Variance")} {conservation.deltaText}{conservation.currency ? " " + conservation.currency : ""})
              </Text>
            )}
          </HStack>
        </VStack>
      )}
    </HStack>
  );
}
