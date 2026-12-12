import { Button } from "@astryxdesign/core/Button";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ArrowRightIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import type { PublicPortalSectionView } from "../host";
import { t } from "../i18n";
import { PublicMedia } from "./PublicMedia";
import { PublicStudioWindow } from "./PublicStudioWindow";

const styles = stylex.create({
  heroCenterHead: {
    maxWidth: 860,
    width: "100%",
  },
  heroCenterLead: {
    maxWidth: 680,
    width: "100%",
  },
  windowChrome: {
    width: "100%",
    backgroundColor: colorVars["--color-background-muted"],
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  windowDot: {
    width: 9,
    height: 9,
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-border-emphasized"],
  },
  metricBar: {
    width: "100%",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
  metricCell: {
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
  },
  subHeroGrid: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 7fr) minmax(0, 5fr)",
    gap: 40,
    width: "100%",
    alignItems: "center",
  },
  subVisualBox: {
    width: "100%",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border-emphasized"],
    backgroundColor: colorVars["--color-background-surface"],
    overflow: "hidden",
  },
});

export function PublicHeroStage({
  section,
  pageSlug,
}: {
  section: PublicPortalSectionView;
  pageSlug: string;
}) {
  const isOverview = !pageSlug || pageSlug === "home";
  const [subTab, setSubTab] = useState<"visual" | "code">("visual");
  const items = section.items ?? [];

  if (!isOverview) {
    return (
      <VStack width="100%">
        <VStack paddingBlock={10} paddingInline={8} width="100%">
          <VStack xstyle={styles.subHeroGrid}>
            <VStack gap={5}>
              <VStack gap={3}>
                {section.eyebrow ? (
                  <HStack gap={2} vAlign="center">
                    <StatusDot variant="success" label={section.eyebrow} />
                    <Text type="supporting" weight="semibold" color="secondary">
                      {section.eyebrow}
                    </Text>
                  </HStack>
                ) : null}
                {section.title ? (
                  <Heading level={1} type="display-2" textWrap="balance">
                    {section.title}
                  </Heading>
                ) : null}
                {section.body ? (
                  <Text type="body" color="secondary" textWrap="balance">
                    {section.body}
                  </Text>
                ) : null}
              </VStack>

              {section.ctaPrimaryLabel || section.ctaSecondaryLabel ? (
                <HStack gap={3} wrap="wrap">
                  {section.ctaPrimaryLabel ? (
                    <Button
                      label={section.ctaPrimaryLabel}
                      variant="primary"
                      size="lg"
                      href={section.ctaPrimaryHref || "/signup"}
                      endContent={<Icon icon={ArrowRightIcon} size="sm" color="inherit" />}
                    />
                  ) : null}
                  {section.ctaSecondaryLabel ? (
                    <Button
                      label={section.ctaSecondaryLabel}
                      variant="secondary"
                      size="lg"
                      href={section.ctaSecondaryHref || "/docs"}
                    />
                  ) : null}
                </HStack>
              ) : null}
            </VStack>

            <VStack xstyle={styles.subVisualBox}>
              {section.code && section.media ? (
                <HStack paddingBlock={3} paddingInline={4} vAlign="center" xstyle={styles.windowChrome}>
                  <HStack gap={1.5} vAlign="center">
                    <VStack xstyle={styles.windowDot} />
                    <VStack xstyle={styles.windowDot} />
                    <VStack xstyle={styles.windowDot} />
                  </HStack>
                  <StackItem size="fill" />
                  <SegmentedControl
                    label={t("Preview mode")}
                    value={subTab}
                    onChange={(next) => {
                      if (next === "visual" || next === "code") setSubTab(next);
                    }}
                    size="sm"
                  >
                    <SegmentedControlItem value="visual" label={t("Product view")} />
                    <SegmentedControlItem value="code" label={t("Configuration")} />
                  </SegmentedControl>
                </HStack>
              ) : null}

              {subTab === "code" && section.code ? (
                <VStack padding={3} width="100%">
                  <CodeBlock
                    code={section.code}
                    language={section.codeLanguage || "yaml"}
                    title={section.codeTitle}
                    isWrapped
                    hasCopyButton
                    width="100%"
                    size="sm"
                  />
                </VStack>
              ) : (
                <VStack padding={2} width="100%">
                  <PublicMedia media={section.media} ratio={16 / 10} frameless hideCaption />
                </VStack>
              )}
            </VStack>
          </VStack>
        </VStack>

        {items.length > 0 ? (
          <VStack xstyle={styles.metricBar}>
            <Grid columns={Math.max(1, Math.min(4, items.length))} gap={0} width="100%">
              {items.map((item, idx) => (
                <VStack
                  key={item.id ?? idx}
                  paddingBlock={5}
                  paddingInline={6}
                  gap={1}
                  xstyle={idx < items.length - 1 ? styles.metricCell : undefined}
                >
                  <Heading level={2}>{item.value || item.title}</Heading>
                  {item.value ? <Text type="body" weight="semibold">{item.title}</Text> : null}
                  {item.description ? (
                    <Text type="supporting" color="secondary">{item.description}</Text>
                  ) : null}
                </VStack>
              ))}
            </Grid>
          </VStack>
        ) : null}
      </VStack>
    );
  }

  return (
    <VStack width="100%">
      <VStack paddingBlockStart={10} paddingBlockEnd={8} paddingInline={8} gap={8} hAlign="center" width="100%">
        <VStack gap={4} hAlign="center" xstyle={styles.heroCenterHead}>
          {section.eyebrow ? (
            <HStack gap={2} vAlign="center">
              <StatusDot variant="success" label={section.eyebrow} />
              <Text type="supporting" weight="semibold" color="secondary">
                {section.eyebrow}
              </Text>
            </HStack>
          ) : null}
          {section.title ? (
            <Heading level={1} type="display-1" justify="center" textWrap="balance">
              {section.title}
            </Heading>
          ) : null}
          {section.body ? (
            <VStack xstyle={styles.heroCenterLead}>
              <Text type="body" color="secondary" justify="center" textWrap="balance">
                {section.body}
              </Text>
            </VStack>
          ) : null}
        </VStack>

        {section.ctaPrimaryLabel || section.ctaSecondaryLabel ? (
          <HStack gap={3} wrap="wrap" hAlign="center">
            {section.ctaPrimaryLabel ? (
              <Button
                label={section.ctaPrimaryLabel}
                variant="primary"
                size="lg"
                href={section.ctaPrimaryHref || "/signup"}
                endContent={<Icon icon={ArrowRightIcon} size="sm" color="inherit" />}
              />
            ) : null}
            {section.ctaSecondaryLabel ? (
              <Button
                label={section.ctaSecondaryLabel}
                variant="secondary"
                size="lg"
                href={section.ctaSecondaryHref || "/docs"}
              />
            ) : null}
          </HStack>
        ) : null}

        <PublicStudioWindow section={section} />
      </VStack>

      {items.length > 0 ? (
        <VStack xstyle={styles.metricBar}>
          <Grid columns={Math.max(1, Math.min(4, items.length))} gap={0} width="100%">
            {items.map((item, idx) => (
              <VStack
                key={item.id ?? idx}
                paddingBlock={5}
                paddingInline={6}
                gap={1}
                xstyle={idx < items.length - 1 ? styles.metricCell : undefined}
              >
                <Heading level={2}>{item.value || item.title}</Heading>
                {item.value ? <Text type="body" weight="semibold">{item.title}</Text> : null}
                {item.description ? (
                  <Text type="supporting" color="secondary">{item.description}</Text>
                ) : null}
              </VStack>
            ))}
          </Grid>
        </VStack>
      ) : null}
    </VStack>
  );
}
