import { CheckCircleIcon, ShieldCheckIcon } from "@heroicons/react/24/outline";
import { Badge } from "@astryxdesign/core/Badge";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Divider } from "@astryxdesign/core/Divider";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Slider } from "@astryxdesign/core/Slider";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Switch } from "@astryxdesign/core/Switch";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Text } from "@astryxdesign/core/Text";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useId, useMemo, useState } from "react";
import type { PublicPortalSectionView } from "../host";
import { t, useLocale } from "../i18n";
import { PublicEditionsGrid } from "./PublicComparisonSection";

const styles = stylex.create({
  full: { width: "100%", minWidth: 0 },
  readoutTile: {
    borderRadius: radiusVars["--radius-element"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  calcSplit: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 1.05fr) minmax(0, 1.15fr)",
    width: "100%",
    alignItems: "stretch",
  },
});

type LocalizedText = { en: string; zh?: string };

type EstimatorModeOption = { id: string; en: string; zh?: string };
type EstimatorToggleSpec = { id: string; default?: boolean; en: string; zh?: string };
type EstimatorTierSpec = {
  upTo: number;
  values: Record<string, LocalizedText | string>;
};
type EstimatorMetricSpec = {
  label: LocalizedText | string;
  tierKey?: string;
  value?: LocalizedText | string;
  sub?: LocalizedText | string;
  subTierKey?: string;
  toggleOverrides?: Record<string, LocalizedText | string>;
  modeOverrides?: Record<string, LocalizedText | string>;
};

type EstimatorSchema = {
  badge?: LocalizedText | string;
  sliderLabel: LocalizedText | string;
  min?: number;
  max?: number;
  step?: number;
  defaultValue?: number;
  marks?: number[];
  modeLabel?: LocalizedText | string;
  defaultMode?: string;
  modes?: EstimatorModeOption[];
  toggles?: EstimatorToggleSpec[];
  tiers?: EstimatorTierSpec[];
  metrics: EstimatorMetricSpec[];
};

function pickLang(val: LocalizedText | string | undefined, isZh: boolean): string {
  if (!val) return "";
  if (typeof val === "string") return val;
  return (isZh ? val.zh || val.en : val.en || val.zh) || "";
}

function parseEstimatorSchema(raw?: string): EstimatorSchema | null {
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as EstimatorSchema;
    if (!parsed || typeof parsed !== "object" || !Array.isArray(parsed.metrics) || !parsed.sliderLabel) {
      return null;
    }
    return parsed;
  } catch {
    return null;
  }
}

function splitList(raw?: string): string[] {
  if (!raw) return [];
  return raw
    .split(/·|；|;|\n/)
    .map((entry) => entry.trim())
    .filter(Boolean);
}

export function PublicPricingCalculator({
  section,
  preview = false,
}: {
  section: PublicPortalSectionView;
  preview?: boolean;
}) {
  const locale = useLocale();
  const isZh = locale.startsWith("zh");
  const spec = useMemo(() => parseEstimatorSchema(section.code), [section.code]);
  const narrow = useMediaQuery("(max-width: 920px)");

  const [mode, setMode] = useState(() => spec?.defaultMode || spec?.modes?.[0]?.id || "");
  const [scale, setScale] = useState(() => spec?.defaultValue ?? spec?.min ?? 100);
  const [toggles, setToggles] = useState<Record<string, boolean>>(() =>
    Object.fromEntries((spec?.toggles ?? []).map((tg) => [tg.id, Boolean(tg.default)])),
  );

  if (!spec) {
    return <PublicEditionsGrid section={section} preview={preview} />;
  }

  const activeTier =
    (spec.tiers ?? []).find((tier) => Math.max(scale, tier.upTo) === tier.upTo) ?? spec.tiers?.[spec.tiers.length - 1];

  const resolveMetricValue = (metric: EstimatorMetricSpec): string => {
    if (metric.modeOverrides && mode && metric.modeOverrides[mode]) {
      return pickLang(metric.modeOverrides[mode], isZh);
    }
    if (metric.toggleOverrides) {
      for (const [tgId, overrideVal] of Object.entries(metric.toggleOverrides)) {
        if (toggles[tgId]) return pickLang(overrideVal, isZh);
      }
    }
    if (metric.tierKey && activeTier?.values[metric.tierKey]) {
      return pickLang(activeTier.values[metric.tierKey], isZh);
    }
    return pickLang(metric.value, isZh);
  };

  const resolveMetricSub = (metric: EstimatorMetricSpec): string => {
    if (metric.subTierKey && activeTier?.values[metric.subTierKey]) {
      return pickLang(activeTier.values[metric.subTierKey], isZh);
    }
    return pickLang(metric.sub, isZh);
  };

  const badgeLabel = pickLang(spec.badge, isZh) || section.codeTitle;
  const sliderLabel = pickLang(spec.sliderLabel, isZh);
  const modeLabel = pickLang(spec.modeLabel, isZh) || sliderLabel;
  const marks = (spec.marks ?? []).map((v) => ({ value: v, label: String(v) }));

  return (
    <VStack gap={6} xstyle={styles.full}>
      <Card padding={narrow ? 4 : 6} width="100%">
        <VStack gap={5} xstyle={styles.full}>
          {(badgeLabel || section.verifiedBy) && (
            <HStack gap={2} vAlign="center" wrap="wrap">
              {badgeLabel && <Badge variant="neutral" label={badgeLabel} />}
              <StackItem size="fill" />
              {section.verifiedBy && (
                <HStack gap={1.5} vAlign="center">
                  <StatusDot variant="success" label={section.verifiedBy} />
                  <Text type="supporting" color="secondary">{section.verifiedBy}</Text>
                </HStack>
              )}
            </HStack>
          )}

          <VStack gap={6} xstyle={narrow ? styles.full : styles.calcSplit}>
            <VStack gap={5} xstyle={styles.full}>
              {spec.modes && spec.modes.length > 1 && (
                <VStack gap={2} width="100%">
                  <Text type="supporting" weight="semibold">{modeLabel}</Text>
                  <SegmentedControl label={modeLabel} value={mode} onChange={setMode} size="sm">
                    {spec.modes.map((opt) => (
                      <SegmentedControlItem
                        key={opt.id}
                        value={opt.id}
                        label={isZh ? opt.zh || opt.en : opt.en}
                      />
                    ))}
                  </SegmentedControl>
                </VStack>
              )}

              <Slider
                label={sliderLabel}
                value={scale}
                min={spec.min ?? 10}
                max={spec.max ?? 5000}
                step={spec.step ?? 10}
                valueDisplay="text"
                onChange={setScale}
                width="100%"
                marks={marks.length > 0 ? marks : undefined}
              />

              {spec.toggles && spec.toggles.length > 0 && (
                <HStack gap={5} paddingBlockStart={2} vAlign="center" wrap="wrap">
                  {spec.toggles.map((tg) => (
                    <Switch
                      key={tg.id}
                      label={isZh ? tg.zh || tg.en : tg.en}
                      value={Boolean(toggles[tg.id])}
                      onChange={(checked) => setToggles((prev) => ({ ...prev, [tg.id]: checked }))}
                    />
                  ))}
                </HStack>
              )}
            </VStack>

            <Grid columns={narrow ? 1 : 2} gap={3} width="100%">
              {spec.metrics.map((metric, idx) => {
                const subText = resolveMetricSub(metric);
                return (
                  <VStack key={idx} gap={1} padding={4} xstyle={styles.readoutTile}>
                    <Text type="supporting" color="secondary">{pickLang(metric.label, isZh)}</Text>
                    <Text type="large" weight="semibold">{resolveMetricValue(metric)}</Text>
                    {subText && <Text type="supporting" color="secondary">{subText}</Text>}
                  </VStack>
                );
              })}
            </Grid>
          </VStack>
        </VStack>
      </Card>

      {(section.items?.length ?? 0) > 0 && <PublicEditionsGrid section={section} preview={preview} />}
    </VStack>
  );
}

function timelineDot(tone?: string): "success" | "accent" | "warning" | "neutral" {
  if (tone === "info") return "accent";
  if (tone === "warning") return "warning";
  if (tone === "neutral") return "neutral";
  return "success";
}

function timelineStatusLabel(tone?: string): string {
  if (tone === "info") return t("In progress");
  if (tone === "warning") return t("Planned");
  return t("Completed");
}

export function PublicRoadmapTimeline({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const [filter, setFilter] = useState("all");
  const narrow = useMediaQuery("(max-width: 900px)");
  if (!items.length) return null;

  const visible = items.filter((item) => {
    if (filter === "done") return !item.tone || item.tone === "success";
    if (filter === "active") return item.tone === "info";
    if (filter === "planned") return item.tone === "warning";
    return true;
  });

  return (
    <VStack gap={5} xstyle={styles.full}>
      <HStack gap={3} vAlign="center" wrap="wrap" width="100%">
        <SegmentedControl label={t("Status")} value={filter} onChange={setFilter} size="sm">
          <SegmentedControlItem value="all" label={t("All")} />
          <SegmentedControlItem value="done" label={t("Completed")} />
          <SegmentedControlItem value="active" label={t("In progress")} />
          <SegmentedControlItem value="planned" label={t("Planned")} />
        </SegmentedControl>
        <StackItem size="fill" />
        {section.verifiedBy && <Text type="supporting" color="secondary">{section.verifiedBy}</Text>}
      </HStack>

      <Grid columns={narrow ? 1 : 2} gap={5} width="100%">
        {visible.map((item, idx) => {
          const highlights = splitList(item.col2);
          const tags = splitList(item.col3);
          return (
            <Card key={item.id ?? String(idx)} padding={5} width="100%">
              <VStack gap={3} width="100%">
                <HStack gap={2} vAlign="center" wrap="wrap">
                  {item.badge && <Badge variant="neutral" label={item.badge} />}
                  {item.value && <Text type="supporting" weight="bold">{item.value}</Text>}
                  <StackItem size="fill" />
                  <HStack gap={1.5} vAlign="center">
                    <StatusDot variant={timelineDot(item.tone)} label={timelineStatusLabel(item.tone)} />
                    <Text type="supporting" weight="medium" color="secondary">{timelineStatusLabel(item.tone)}</Text>
                  </HStack>
                </HStack>

                <Heading level={3} type="display-3" weight="semibold">
                  {item.title}
                </Heading>

                {item.description && (
                  <Text type="body" color="secondary" textWrap="pretty">
                    {item.description}
                  </Text>
                )}

                {highlights.length > 0 && (
                  <VStack gap={1.5} width="100%">
                    <Divider />
                    {highlights.map((point, pIdx) => (
                      <HStack key={pIdx} gap={2} vAlign="start">
                        <Icon icon={CheckCircleIcon} size="sm" />
                        <Text type="body" textWrap="pretty">{point}</Text>
                      </HStack>
                    ))}
                  </VStack>
                )}

                {tags.length > 0 && (
                  <HStack gap={1.5} vAlign="center" wrap="wrap" paddingBlockStart={1}>
                    {tags.map((tag, gIdx) => (
                      <Badge key={gIdx} variant="neutral" label={tag} />
                    ))}
                  </HStack>
                )}
              </VStack>
            </Card>
          );
        })}
      </Grid>
    </VStack>
  );
}

export function PublicLegalCenter({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const panelId = useId();
  const [selected, setSelected] = useState("0");
  const narrow = useMediaQuery("(max-width: 860px)");
  if (!items.length) return null;

  const activeIndex = Math.min(Number(selected) || 0, items.length - 1);
  const current = items[activeIndex] ?? items[0];
  const clauses = splitList(current.col2);

  return (
    <Card padding={narrow ? 4 : 6} width="100%">
      <VStack gap={5} xstyle={styles.full}>
        <TabList value={String(activeIndex)} onChange={setSelected} role="tablist" hasDivider>
          {items.map((item, idx) => (
            <Tab
              key={item.id ?? String(idx)}
              id={`${panelId}-${idx}`}
              value={String(idx)}
              label={item.badge || item.title}
              panelId={panelId}
            />
          ))}
        </TabList>

        <VStack
          gap={4}
          id={panelId}
          role="tabpanel"
          aria-labelledby={`${panelId}-${activeIndex}`}
          xstyle={styles.full}
        >
          <HStack gap={2} vAlign="center" wrap="wrap">
            <Icon icon={ShieldCheckIcon} size="sm" />
            {current.badge && <Badge variant="neutral" label={current.badge} />}
            {current.value && <Badge variant="success" label={current.value} />}
            <StackItem size="fill" />
            {current.verifiedBy && <Text type="supporting" color="secondary">{current.verifiedBy}</Text>}
          </HStack>

          <Heading level={3} type="display-3" weight="semibold">
            {current.title}
          </Heading>

          {current.description && (
            <Markdown contentWidth="100%">{current.description}</Markdown>
          )}

          {clauses.length > 0 && (
            <Grid columns={narrow ? 1 : 2} gap={3} width="100%">
              {clauses.map((clause, cIdx) => (
                <HStack key={cIdx} gap={2} padding={4} vAlign="start" xstyle={styles.readoutTile}>
                  <Icon icon={CheckCircleIcon} size="sm" />
                  <Text type="body" textWrap="pretty">{clause}</Text>
                </HStack>
              ))}
            </Grid>
          )}

          {current.code && (
            <CodeBlock
              code={current.code}
              language={current.language || "text"}
              title={current.col3 || current.sourceRef}
              isWrapped
              hasCopyButton
              size="sm"
              width="100%"
            />
          )}
        </VStack>
      </VStack>
    </Card>
  );
}
