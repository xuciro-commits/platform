import { ArrowRightIcon, CheckCircleIcon } from "@heroicons/react/24/outline";
import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Divider } from "@astryxdesign/core/Divider";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import * as stylex from "@stylexjs/stylex";
import type { PublicPortalSectionItem, PublicPortalSectionView } from "../host";
import { t } from "../i18n";

const styles = stylex.create({
  matrixWrap: {
    width: "100%",
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-surface"],
    overflow: "hidden",
  },
  headerBar: {
    backgroundColor: colorVars["--color-background-muted"],
  },
  cols4: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 0.95fr) minmax(0, 1.3fr) minmax(0, 1fr) minmax(0, 1fr)",
    width: "100%",
    alignItems: "stretch",
  },
  cols3: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 0.95fr) minmax(0, 1.35fr) minmax(0, 1.05fr)",
    width: "100%",
    alignItems: "stretch",
  },
  platformHighlight: {
    backgroundColor: "color-mix(in srgb, var(--color-background-muted) 65%, transparent)",
    borderRadius: radiusVars["--radius-element"],
  },
  full: { width: "100%", minWidth: 0 },
});

function dotTone(tone?: string): "success" | "warning" | "error" | "accent" | "neutral" {
  if (tone === "warning") return "warning";
  if (tone === "info") return "accent";
  if (tone === "neutral") return "neutral";
  return "success";
}

function splitPoints(raw?: string): string[] {
  if (!raw) return [];
  return raw
    .split(/\n|；|;/)
    .map((line) => line.trim())
    .filter(Boolean);
}

export function PublicComparisonMatrix({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const narrow = useMediaQuery("(max-width: 860px)");
  if (!items.length) return null;
  const hasCol3 = (section.matrixHeaders?.length ?? 0) >= 4 || items.some((item) => Boolean(item.col3));
  const h0 = section.matrixHeaders?.[0] || t("Evaluation dimension");
  const h1 = section.matrixHeaders?.[1] || t("Primary solution");
  const h2 = section.matrixHeaders?.[2] || t("Alternative approach A");
  const h3 = section.matrixHeaders?.[3] || t("Alternative approach B");
  const gridStyle = hasCol3 ? styles.cols4 : styles.cols3;

  if (narrow) {
    return (
      <VStack gap={4} xstyle={styles.matrixWrap} padding={4}>
        {items.map((item, idx) => (
          <VStack key={item.id ?? String(idx)} gap={3} width="100%">
            {idx > 0 && <Divider />}
            <VStack gap={1}>
              {item.badge && <Badge variant="neutral" label={item.badge} />}
              <Heading level={3}>{item.title}</Heading>
              {item.description && <Text type="supporting" color="secondary">{item.description}</Text>}
            </VStack>
            {item.value && (
              <VStack gap={1} padding={3} xstyle={styles.platformHighlight}>
                <HStack gap={1.5} vAlign="center"><StatusDot variant={dotTone(item.tone)} label={h1} /><Text type="supporting" weight="bold">{h1}</Text></HStack>
                <Text type="body" weight="semibold">{item.value}</Text>
              </VStack>
            )}
            {item.col2 && (
              <VStack gap={0.5}>
                <Text type="supporting" weight="semibold" color="secondary">{h2}</Text>
                <Text type="body" color="secondary">{item.col2}</Text>
              </VStack>
            )}
            {hasCol3 && item.col3 && (
              <VStack gap={0.5}>
                <Text type="supporting" weight="semibold" color="secondary">{h3}</Text>
                <Text type="body" color="secondary">{item.col3}</Text>
              </VStack>
            )}
          </VStack>
        ))}
      </VStack>
    );
  }

  return (
    <VStack gap={0} xstyle={styles.matrixWrap}>
      <VStack paddingInline={5} paddingBlock={3} xstyle={[gridStyle, styles.headerBar]} gap={4}>
        <Text type="supporting" weight="bold" color="secondary">{h0}</Text>
        <HStack gap={1.5} vAlign="center">
          <StatusDot variant="success" label={h1} />
          <Text type="supporting" weight="bold">{h1}</Text>
        </HStack>
        <Text type="supporting" weight="bold" color="secondary">{h2}</Text>
        {hasCol3 && <Text type="supporting" weight="bold" color="secondary">{h3}</Text>}
      </VStack>
      {items.map((item, idx) => (
        <VStack key={item.id ?? String(idx)} gap={0} width="100%">
          <Divider />
          <VStack paddingInline={5} paddingBlock={3} xstyle={gridStyle} gap={4}>
            <VStack gap={0.5} xstyle={styles.full}>
              {item.badge && <Text type="supporting" weight="semibold">{item.badge}</Text>}
              <Text type="body" weight="semibold">{item.title}</Text>
              {item.description && <Text type="supporting" color="secondary" textWrap="pretty">{item.description}</Text>}
            </VStack>
            <VStack gap={1} padding={3} xstyle={[styles.full, styles.platformHighlight]}>
              <Text type="body" weight="medium" textWrap="pretty">{item.value}</Text>
            </VStack>
            <VStack gap={1} paddingBlock={3} xstyle={styles.full}>
              <Text type="body" color="secondary" textWrap="pretty">{item.col2}</Text>
            </VStack>
            {hasCol3 && (
              <VStack gap={1} paddingBlock={3} xstyle={styles.full}>
                <Text type="body" color="secondary" textWrap="pretty">{item.col3}</Text>
              </VStack>
            )}
          </VStack>
        </VStack>
      ))}
    </VStack>
  );
}

export function PublicEditionsGrid({ section, preview = false }: { section: PublicPortalSectionView; preview?: boolean }) {
  const items = section.items ?? [];
  const narrow = useMediaQuery("(max-width: 900px)");
  if (!items.length) return null;

  return (
    <Grid columns={narrow ? 1 : Math.min(items.length, 3)} gap={5} width="100%">
      {items.map((item: PublicPortalSectionItem, idx: number) => {
        const points = [...splitPoints(item.col2), ...splitPoints(item.col3)];
        const featured = idx === 1 || item.tone === "info";
        return (
          <Card key={item.id ?? String(idx)} padding={5} width="100%">
            <VStack gap={4} width="100%">
              <HStack gap={2} vAlign="center" wrap="wrap">
                {item.badge && <Badge variant={featured ? "success" : "neutral"} label={item.badge} />}
                <StackItem size="fill" />
                {item.sourceRef && <Text type="supporting" color="secondary">{item.sourceRef}</Text>}
              </HStack>
              <VStack gap={1.5}>
                <Heading level={3} type="display-3" weight="semibold">{item.title}</Heading>
                {item.value && <Text type="large" weight="semibold">{item.value}</Text>}
                {item.description && <Text type="body" color="secondary" textWrap="pretty">{item.description}</Text>}
              </VStack>
              {points.length > 0 && (
                <VStack gap={2} width="100%">
                  <Divider />
                  {points.map((point, pIdx) => (
                    <HStack key={pIdx} gap={2} vAlign="start">
                      <Icon icon={CheckCircleIcon} size="sm" />
                      <Text type="body" textWrap="pretty">{point}</Text>
                    </HStack>
                  ))}
                </VStack>
              )}
              {item.verifiedBy && (
                <VStack gap={2} width="100%">
                  <Divider />
                  <Text type="supporting" color="secondary">{item.verifiedBy}</Text>
                </VStack>
              )}
              {item.href && (
                <HStack paddingBlockStart={2} width="100%">
                  <Button
                    label={t("Evaluate this edition")}
                    variant={featured ? "primary" : "secondary"}
                    href={preview ? undefined : item.href}
                    endContent={<Icon icon={ArrowRightIcon} size="sm" color="inherit" />}
                  />
                </HStack>
              )}
            </VStack>
          </Card>
        );
      })}
    </Grid>
  );
}

export function PublicGovernanceLedger({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  if (!items.length) return null;

  return (
    <VStack gap={0} xstyle={styles.matrixWrap}>
      {items.map((item, idx) => (
        <VStack key={item.id ?? String(idx)} gap={0} width="100%">
          {idx > 0 && <Divider />}
          <VStack padding={5} gap={3} width="100%">
            <HStack gap={2} vAlign="center" wrap="wrap">
              <HStack gap={1.5} vAlign="center"><StatusDot variant={dotTone(item.tone)} label={item.badge || t("Verified outcome")} /><Text type="supporting" weight="semibold">{item.badge || t("Verified outcome")}</Text></HStack>
              <Heading level={3}>{item.title}</Heading>
              <StackItem size="fill" />
              {item.value && <Badge variant="neutral" label={item.value} />}
              {item.sourceRef && <Text type="supporting" color="secondary">{item.sourceRef}</Text>}
            </HStack>
            {item.description && <Text type="body" color="secondary" textWrap="pretty">{item.description}</Text>}
            {item.code && (
              <CodeBlock code={item.code} language={item.language || "yaml"} isWrapped size="sm" width="100%" />
            )}
            {(item.author || item.role || item.verifiedBy) && (
              <HStack gap={3} vAlign="center" wrap="wrap">
                {item.author && <Text type="supporting" weight="medium">{item.author}</Text>}
                {item.role && <Text type="supporting" color="secondary">{item.role}</Text>}
                {item.verifiedBy && <Text type="supporting" color="secondary">{item.verifiedBy}</Text>}
              </HStack>
            )}
          </VStack>
        </VStack>
      ))}
    </VStack>
  );
}
