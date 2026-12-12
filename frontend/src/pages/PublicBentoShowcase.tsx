import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ArrowUpRightIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import type { PublicPortalSectionItem } from "../host";
import { t } from "../i18n";
import { PublicMedia } from "./PublicMedia";

const styles = stylex.create({
  matrixFrame: {
    width: "100%",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"],
    overflow: "hidden",
  },
  asymmetricRowTop: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 7fr) minmax(0, 5fr)",
    width: "100%",
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  asymmetricRowBottom: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 5fr) minmax(0, 7fr)",
    width: "100%",
  },
  cellRightDivider: {
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
  },
  cellBottomDivider: {
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  featuredTint: {
    backgroundColor: colorVars["--color-background-muted"],
  },
});

function formatIndex(n: number): string {
  return n < 10 ? `0${n}` : String(n);
}

function BentoCellContent({
  item,
  index,
}: {
  item: PublicPortalSectionItem;
  index: number;
}) {
  return (
    <VStack padding={6} gap={4} height="100%" width="100%">
      <HStack gap={2} vAlign="center" width="100%">
        <Text type="supporting" color="secondary" hasTabularNumbers>
          {formatIndex(index + 1)}
        </Text>
        {item.badge ? <Token label={item.badge} color="gray" size="sm" /> : null}
        <StackItem size="fill" />
        {item.value ? (
          <Text type="supporting" weight="bold" hasTabularNumbers>
            {item.value}
          </Text>
        ) : null}
      </HStack>

      <VStack gap={1.5}>
        <Heading level={3}>{item.title}</Heading>
        {item.description ? (
          <Text type="body" color="secondary">
            {item.description}
          </Text>
        ) : null}
      </VStack>

      {item.media ? (
        <VStack paddingBlockStart={1} width="100%">
          <PublicMedia media={item.media} ratio={16 / 10} hideCaption />
        </VStack>
      ) : null}

      <StackItem size="fill" />

      {item.href ? (
        <Link href={item.href} isStandalone>
          <HStack gap={1} vAlign="center">
            <Text type="supporting" weight="semibold">
              {item.col3 || t("Learn more")}
            </Text>
            <Icon icon={ArrowUpRightIcon} size="sm" />
          </HStack>
        </Link>
      ) : null}
    </VStack>
  );
}

export function PublicBentoGrid({ items }: { items: PublicPortalSectionItem[] }) {
  if (items.length === 0) return null;

  if (items.length === 4) {
    return (
      <VStack xstyle={styles.matrixFrame}>
        <VStack xstyle={styles.asymmetricRowTop}>
          <VStack xstyle={[styles.cellRightDivider, styles.featuredTint]}>
            <BentoCellContent item={items[0]} index={0} />
          </VStack>
          <VStack>
            <BentoCellContent item={items[1]} index={1} />
          </VStack>
        </VStack>
        <VStack xstyle={styles.asymmetricRowBottom}>
          <VStack xstyle={styles.cellRightDivider}>
            <BentoCellContent item={items[2]} index={2} />
          </VStack>
          <VStack xstyle={styles.featuredTint}>
            <BentoCellContent item={items[3]} index={3} />
          </VStack>
        </VStack>
      </VStack>
    );
  }

  const cols = items.length === 2 ? 2 : 3;
  const totalRows = Math.ceil(items.length / cols);

  return (
    <VStack xstyle={styles.matrixFrame}>
      <Grid columns={cols} gap={0} width="100%">
        {items.map((item, idx) => {
          const colIdx = idx % cols;
          const rowIdx = Math.floor(idx / cols);
          const hasRight = colIdx < cols - 1;
          const hasBottom = rowIdx < totalRows - 1;
          return (
            <VStack
              key={item.id ?? idx}
              height="100%"
              xstyle={[
                hasRight ? styles.cellRightDivider : null,
                hasBottom ? styles.cellBottomDivider : null,
                idx === 0 && items.length >= 6 ? styles.featuredTint : null,
              ]}
            >
              <BentoCellContent item={item} index={idx} />
            </VStack>
          );
        })}
      </Grid>
    </VStack>
  );
}

export function PublicOutcomeLedger({ items }: { items: PublicPortalSectionItem[] }) {
  if (items.length === 0) return null;
  const cols = Math.max(1, Math.min(3, items.length));

  return (
    <VStack xstyle={styles.matrixFrame}>
      <Grid columns={cols} gap={0} width="100%">
        {items.map((item, idx) => (
          <VStack
            key={item.id ?? idx}
            padding={6}
            gap={4}
            height="100%"
            xstyle={idx < items.length - 1 ? styles.cellRightDivider : undefined}
          >
            <HStack gap={2} vAlign="center">
              {item.value ? <Heading level={2}>{item.value}</Heading> : null}
              <StackItem size="fill" />
              {item.badge ? <Token label={item.badge} color="gray" size="sm" /> : null}
            </HStack>
            <Text type="body">{item.description || item.title}</Text>
            <StackItem size="fill" />
            <VStack gap={0.5}>
              <Text type="supporting" weight="semibold">{item.author || item.title}</Text>
              {item.role ? <Text type="supporting" color="secondary">{item.role}</Text> : null}
            </VStack>
          </VStack>
        ))}
      </Grid>
    </VStack>
  );
}
