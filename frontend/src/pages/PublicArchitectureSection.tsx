import { ArrowRightIcon, CubeIcon } from "@heroicons/react/24/outline";
import { Badge } from "@astryxdesign/core/Badge";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Divider } from "@astryxdesign/core/Divider";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Markdown } from "@astryxdesign/core/Markdown";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Text } from "@astryxdesign/core/Text";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useId, useState } from "react";
import type { PublicPortalSectionView } from "../host";
import { t } from "../i18n";
import { iconOf } from "./icons";
import { PublicMedia } from "./PublicMedia";

const styles = stylex.create({
  full: { width: "100%", minWidth: 0 },
  split: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 0.88fr) minmax(0, 1.15fr)",
    width: "100%",
    alignItems: "start",
  },
  codeSplit: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 1.15fr) minmax(0, 1fr)",
    width: "100%",
    alignItems: "start",
  },
  stepRow: {
    borderRadius: radiusVars["--radius-element"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
});

const STEP_LETTERS = ["A", "B", "C"];

export function PublicArchitectureExplorer({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const panelId = useId();
  const [selected, setSelected] = useState("0");
  const narrow = useMediaQuery("(max-width: 960px)");
  if (!items.length) return null;
  const activeIndex = Math.min(Number(selected) || 0, items.length - 1);
  const current = items[activeIndex] ?? items[0];
  const activeMedia = current.media ?? section.media;
  const activeCode = current.code || section.code || "";
  const activeLang = current.language || section.codeLanguage || "yaml";
  const activeVerified = current.verifiedBy || section.verifiedBy;
  const activeRef = current.sourceRef || section.codeTitle || section.sourceRef;
  const hasRightPane = Boolean(activeMedia || activeCode);
  const specs = [current.value, current.col2, current.col3].filter((entry): entry is string => Boolean(entry));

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
          gap={6}
          id={panelId}
          role="tabpanel"
          aria-labelledby={`${panelId}-${activeIndex}`}
          xstyle={!narrow && hasRightPane ? styles.split : styles.full}
        >
          <VStack gap={4} xstyle={styles.full}>
            <HStack gap={2} vAlign="center" wrap="wrap">
              {current.badge && <Badge variant="neutral" label={current.badge} />}
              {activeVerified && (
                <HStack gap={1.5} vAlign="center">
                  <StatusDot variant="success" label={activeVerified} />
                  <Text type="supporting" color="secondary">{activeVerified}</Text>
                </HStack>
              )}
            </HStack>
            <Heading level={3} type="display-3" weight="semibold" textWrap="balance">
              {current.title}
            </Heading>
            {current.description && (
              <Markdown contentWidth="100%">{current.description}</Markdown>
            )}
            {specs.length > 0 && (
              <VStack gap={2} width="100%">
                {specs.map((spec, idx) => (
                  <HStack key={idx} gap={2} paddingInline={3} paddingBlock={2} vAlign="center" xstyle={styles.stepRow}>
                    <Badge variant="neutral" label={STEP_LETTERS[idx] ?? String(idx + 1)} />
                    <Text type="body" weight="medium">{spec}</Text>
                  </HStack>
                ))}
              </VStack>
            )}
            {current.href && (
              <HStack gap={2} vAlign="center" paddingBlockStart={1}>
                <Link href={current.href} isStandalone>
                  <HStack gap={1.5} vAlign="center">
                    <Text type="body" weight="semibold">{t("Read technical specification")}</Text>
                    <Icon icon={ArrowRightIcon} size="sm" />
                  </HStack>
                </Link>
              </HStack>
            )}
          </VStack>
          {hasRightPane && (
            <VStack gap={4} xstyle={styles.full}>
              {activeMedia && (
                <PublicMedia
                  media={activeMedia}
                  windowLabel={activeRef || current.title}
                />
              )}
              {activeCode && (
                <CodeBlock
                  code={activeCode}
                  language={activeLang}
                  title={activeRef}
                  isWrapped
                  hasCopyButton
                  width="100%"
                  size="sm"
                />
              )}
            </VStack>
          )}
        </VStack>
      </VStack>
    </Card>
  );
}

export function PublicCodeShowcase({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const narrow = useMediaQuery("(max-width: 920px)");
  const code = section.code || "";
  if (!code && !items.length) return null;

  const codePane = code ? (
    <VStack gap={3} xstyle={styles.full}>
      <CodeBlock
        code={code}
        language={section.codeLanguage || "yaml"}
        title={section.codeTitle || section.sourceRef}
        isWrapped
        hasLineNumbers
        hasCopyButton
        width="100%"
        size="sm"
      />
      {(section.verifiedBy || section.sourceRef) && (
        <HStack gap={2} vAlign="center" wrap="wrap">
          {section.verifiedBy && <HStack gap={1.5} vAlign="center"><StatusDot variant="success" label={section.verifiedBy} /><Text type="supporting" color="secondary">{section.verifiedBy}</Text></HStack>}
          <StackItem size="fill" />
          {section.sourceRef && <Text type="supporting" color="secondary">{section.sourceRef}</Text>}
        </HStack>
      )}
    </VStack>
  ) : null;

  if (!items.length) return codePane;

  return (
    <VStack gap={6} xstyle={!narrow && code ? styles.codeSplit : styles.full}>
      {codePane}
      <VStack gap={4} xstyle={styles.full}>
        {items.map((item, idx) => (
          <VStack key={item.id ?? String(idx)} gap={3} width="100%">
            {idx > 0 && <Divider />}
            <HStack gap={2} vAlign="center" wrap="wrap">
              <Icon icon={iconOf(item.sourceRef, CubeIcon)} size="sm" />
              {item.badge && <Badge variant="neutral" label={item.badge} />}
              {item.value && <Text type="supporting" weight="semibold">{item.value}</Text>}
            </HStack>
            {item.href ? (
              <Link href={item.href} isStandalone>
                <HStack gap={1.5} vAlign="center">
                  <Heading level={3}>{item.title}</Heading>
                  <Icon icon={ArrowRightIcon} size="sm" />
                </HStack>
              </Link>
            ) : (
              <Heading level={3}>{item.title}</Heading>
            )}
            {item.description && (
              <Text type="body" color="secondary" textWrap="pretty">{item.description}</Text>
            )}
            {item.col2 && (
              <Text type="supporting" color="secondary">{item.col2}</Text>
            )}
            {item.code && (
              <CodeBlock code={item.code} language={item.language || "yaml"} isWrapped size="sm" width="100%" />
            )}
          </VStack>
        ))}
      </VStack>
    </VStack>
  );
}
