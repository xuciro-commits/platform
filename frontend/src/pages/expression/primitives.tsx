import { Stack } from "@astryxdesign/core/Layout";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";

export type ExpressionTone = "accent" | "success" | "warning" | "error" | "info" | "neutral";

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
    transitionDuration: "220ms",
    transitionTimingFunction: "cubic-bezier(0.22, 1, 0.36, 1)",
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
  benchmarkTick: (pct: number) => ({
    position: "absolute",
    insetBlock: 0,
    insetInlineStart: `${Math.max(0, Math.min(100, Number(pct.toFixed(2))))}%`,
    width: 2,
    backgroundColor: colorVars["--color-text-primary"],
    opacity: 0.45,
    pointerEvents: "none",
  }),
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
  size = "sm",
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
