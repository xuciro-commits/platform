import { HStack } from "@astryxdesign/core/Layout";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import * as stylex from "@stylexjs/stylex";
import type { Dot } from "./Transitions";

const hues = new Set(["blue", "purple", "teal", "cyan", "pink", "green", "orange", "red"]);

const styles = stylex.create({
  dot: (hue: string) => ({
    width: 7,
    height: 7,
    flexShrink: 0,
    borderRadius: "50%",
    backgroundColor: `var(--color-data-categorical-${hue})`,
  }),
});

export function DotMark({ dot, label, decorative = false }: { dot: Dot; label: string; decorative?: boolean }) {
  if (!hues.has(dot)) {
    if (decorative) {
      const toneVar =
        dot === "success"
          ? "green"
          : dot === "warning"
            ? "orange"
            : dot === "error"
              ? "red"
              : dot === "accent"
                ? "blue"
                : "gray";
      return <HStack aria-hidden="true" xstyle={styles.dot(toneVar)} />;
    }
    return <StatusDot variant={dot as "success" | "warning" | "error" | "accent" | "neutral"} label={label} />;
  }
  if (decorative) {
    return <HStack aria-hidden="true" xstyle={styles.dot(dot)} />;
  }
  return <HStack role="img" aria-label={label} xstyle={styles.dot(dot)} />;
}
