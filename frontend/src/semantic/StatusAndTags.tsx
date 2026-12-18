import { HoverCard } from "@astryxdesign/core/HoverCard";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Stack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ExclamationCircleIcon } from "@heroicons/react/24/solid";
import * as stylex from "@stylexjs/stylex";
import type { ComponentProps } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import { DotMark } from "../pages/DotMark";
import { icons } from "../pages/icons";
import type { Dot } from "../pages/Transitions";
import { resolveInlineChoiceDot, resolveTagDot } from "./palette";
import { iconSizeOf, type SemanticSize, textTypeOf, tokenSizeOf } from "./types";

export type TokenColor = NonNullable<ComponentProps<typeof Token>["color"]>;

export function toneToTokenColor(tone?: string): TokenColor {
  if (!tone) return "default";
  if (tone === "success" || tone === "green") return "green";
  if (tone === "warning" || tone === "orange" || tone === "yellow") return "orange";
  if (tone === "danger" || tone === "error" || tone === "red") return "red";
  if (tone === "info" || tone === "accent" || tone === "blue") return "blue";
  if (tone === "purple") return "purple";
  if (tone === "pink") return "pink";
  if (tone === "teal") return "teal";
  if (tone === "cyan") return "cyan";
  if (tone === "neutral" || tone === "gray") return "gray";
  return "default";
}

export function toneToDot(tone?: string): Dot {
  if (tone === "success") return "success";
  if (tone === "warning") return "warning";
  if (tone === "danger" || tone === "error") return "error";
  if (tone === "info" || tone === "accent") return "accent";
  if (
    tone === "blue" ||
    tone === "purple" ||
    tone === "teal" ||
    tone === "cyan" ||
    tone === "pink" ||
    tone === "green" ||
    tone === "orange" ||
    tone === "red"
  ) {
    return tone;
  }
  return "neutral";
}

export function StatusValue({
  label,
  dot,
  tone,
  size = "sm",
  appearance = "dot",
  color,
}: {
  label: string;
  dot?: Dot;
  tone?: string;
  size?: SemanticSize;
  appearance?: "dot" | "pill";
  color?: "primary" | "secondary";
}) {
  if (!label) return null;
  const effectiveDot = dot ?? (tone ? toneToDot(tone) : "neutral");
  if (appearance === "pill" || size === "lg") {
    const pillColor = toneToTokenColor(tone ?? dot);
    return (
      <Token
        size={tokenSizeOf(size)}
        color={pillColor}
        icon={<DotMark dot={effectiveDot} label={label} decorative />}
        label={label}
      />
    );
  }
  return (
    <HStack gap={size === "xs" ? 1.5 : 2} vAlign="center">
      <DotMark dot={effectiveDot} label={label} />
      <Text type={textTypeOf(size)} color={color} maxLines={1}>
        {label}
      </Text>
    </HStack>
  );
}

const PRIORITY_FIELD_RE = /(?:^|_)(?:priority|urgency|severity)(?:$|_)/i;

const prioStyles = stylex.create({
  signal: {
    height: 12,
    flexShrink: 0,
  },
  bar1: { width: 2.5, height: 4, borderRadius: 1, flexShrink: 0 },
  bar2: { width: 2.5, height: 7.5, borderRadius: 1, flexShrink: 0 },
  bar3: { width: 2.5, height: 11, borderRadius: 1, flexShrink: 0 },
  litHigh: { backgroundColor: colorVars["--color-warning"] },
  litNormal: { backgroundColor: colorVars["--color-text-secondary"] },
  dim: { backgroundColor: colorVars["--color-border-emphasized"], opacity: 0.85 },
  urgentText: { color: colorVars["--color-text-error"] },
});

export function resolvePriorityLevel(raw?: string): "urgent" | "high" | "medium" | "low" | "none" | undefined {
  if (!raw) return undefined;
  const k = raw.trim().toLowerCase().replace(/[\s-]+/g, "_");
  if (k === "urgent" || k === "critical" || k === "blocker" || k === "p0") return "urgent";
  if (k === "high" || k === "severe" || k === "p1") return "high";
  if (k === "medium" || k === "normal" || k === "p2") return "medium";
  if (k === "low" || k === "minor" || k === "p3") return "low";
  if (k === "none" || k === "no_priority" || k === "p4") return "none";
  return undefined;
}

export function PrioritySignal({ level, size = "sm" }: { level: "urgent" | "high" | "medium" | "low" | "none"; size?: SemanticSize }) {
  if (level === "urgent") {
    return <Icon icon={ExclamationCircleIcon} color="error" size={iconSizeOf(size)} />;
  }
  const bars = level === "high" ? 3 : level === "medium" ? 2 : level === "low" ? 1 : 0;
  const lit = level === "high" ? prioStyles.litHigh : prioStyles.litNormal;
  return (
    <HStack gap={0.5} vAlign="end" aria-hidden="true" xstyle={prioStyles.signal}>
      <Stack xstyle={[prioStyles.bar1, bars >= 1 ? lit : prioStyles.dim]} />
      <Stack xstyle={[prioStyles.bar2, bars >= 2 ? lit : prioStyles.dim]} />
      <Stack xstyle={[prioStyles.bar3, bars >= 3 ? lit : prioStyles.dim]} />
    </HStack>
  );
}

export function ChoiceValue({
  field,
  fieldName,
  value,
  rawKey,
  dot,
  tone,
  size = "md",
  color,
  iconOnly = false,
}: {
  field?: Pick<Api.FieldInfo, "name" | "choices" | "choiceTitles">;
  fieldName?: string;
  value: unknown;
  rawKey?: string;
  dot?: Dot;
  tone?: string;
  size?: SemanticSize;
  color?: "primary" | "secondary";
  iconOnly?: boolean;
}) {
  if (value == null || value === "") return null;
  const raw = String(value);
  const index = field?.choices?.indexOf(raw) ?? -1;
  const rawTitle = index >= 0 ? (field?.choiceTitles?.[index] ?? raw) : raw;
  const label = t(rawTitle);
  const effectiveField = fieldName ?? field?.name ?? "";
  const prioLevel = PRIORITY_FIELD_RE.test(effectiveField) ? resolvePriorityLevel(rawKey ?? raw) : undefined;
  if (prioLevel) {
    if (iconOnly) return <PrioritySignal level={prioLevel} size={size} />;
    return (
      <HStack gap={1.5} vAlign="center">
        <PrioritySignal level={prioLevel} size={size} />
        <Text
          type={textTypeOf(size)}
          color={prioLevel === "urgent" ? undefined : color}
          weight={prioLevel === "urgent" ? "medium" : undefined}
          maxLines={1}
          xstyle={prioLevel === "urgent" ? prioStyles.urgentText : undefined}
        >
          {label}
        </Text>
      </HStack>
    );
  }
  if (dot) {
    return <StatusValue label={label} dot={dot} tone={tone} size={size} color={color} appearance="dot" />;
  }
  if (tone) {
    return <Token size={tokenSizeOf(size)} color={toneToTokenColor(tone)} label={label} />;
  }
  const inferredDot = resolveInlineChoiceDot(field, rawKey ?? raw, undefined, effectiveField);
  if (inferredDot) {
    return (
      <HStack gap={size === "xs" ? 1.5 : 2} vAlign="center">
        <DotMark dot={inferredDot} label={label} decorative />
        <Text type={textTypeOf(size)} color={color} maxLines={1}>
          {label}
        </Text>
      </HStack>
    );
  }
  return (
    <Text type={textTypeOf(size)} color={color} maxLines={1}>
      {label}
    </Text>
  );
}

export type TagItem = string | { label: string; color?: TokenColor; icon?: string; dot?: Dot };

export function TagListValue({
  items,
  max = 3,
  size = "sm",
  defaultColor = "default",
}: {
  items: TagItem[];
  max?: number;
  size?: SemanticSize;
  defaultColor?: TokenColor;
}) {
  const normalized = items
    .map((item) => {
      if (typeof item === "string") {
        const clean = item.trim();
        return {
          label: clean,
          color: defaultColor,
          dot: defaultColor === "default" ? resolveTagDot(clean) : undefined,
          icon: undefined,
        };
      }
      const clean = item.label.trim();
      return {
        ...item,
        label: clean,
        color: item.color ?? defaultColor,
        dot: item.dot ?? (!item.color && defaultColor === "default" ? resolveTagDot(clean) : undefined),
      };
    })
    .filter((item) => item.label.length > 0);
  if (normalized.length === 0) return null;

  const limit = normalized.length <= max + 1 ? normalized.length : max;
  const shown = normalized.slice(0, limit);
  const hidden = normalized.slice(limit);
  const tokenSize = tokenSizeOf(size);

  const renderLeading = (item: (typeof normalized)[number]) => {
    const resolvedIcon = item.icon ? icons[item.icon] : undefined;
    if (resolvedIcon) return <Icon icon={resolvedIcon} size={iconSizeOf(size)} />;
    if (item.dot) return <DotMark dot={item.dot} label={t(item.label)} decorative />;
    return undefined;
  };

  return (
    <HStack gap={1} vAlign="center" wrap={size === "md" || size === "lg" ? "wrap" : "nowrap"}>
      {shown.map((item, index) => (
        <Token
          key={`${item.label}-${index}`}
          size={tokenSize}
          color={item.color}
          icon={renderLeading(item)}
          label={t(item.label)}
        />
      ))}
      {hidden.length > 0 && (
        <HoverCard
          placement="below"
          content={
            <HStack gap={1} wrap="wrap">
              {hidden.map((item, index) => (
                <Token
                  key={`${item.label}-${index}`}
                  size="sm"
                  color={item.color}
                  icon={item.dot ? <DotMark dot={item.dot} label={t(item.label)} decorative /> : undefined}
                  label={t(item.label)}
                />
              ))}
            </HStack>
          }
        >
          <Token size={tokenSize} color="gray" label={`+${hidden.length}`} />
        </HoverCard>
      )}
    </HStack>
  );
}
