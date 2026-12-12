import { Code } from "@astryxdesign/core/Code";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { StatusDot, type StatusDotVariant } from "@astryxdesign/core/StatusDot";
import { Table } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import type { PublicPortalSectionItem, PublicPortalSectionView } from "../host";
import { t } from "../i18n";
import { PublicMedia } from "./PublicMedia";

const styles = stylex.create({
  narrativeSplit: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 5fr) minmax(0, 7fr)",
    gap: 32,
    width: "100%",
    alignItems: "start",
  },
  chapterList: {
    width: "100%",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
  chapterItem: {
    width: "100%",
    cursor: "pointer",
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  chapterItemActive: {
    width: "100%",
    cursor: "pointer",
    backgroundColor: colorVars["--color-background-muted"],
    borderInlineStartWidth: 2,
    borderInlineStartStyle: "solid",
    borderInlineStartColor: colorVars["--color-text-primary"],
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  stageShell: {
    width: "100%",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border-emphasized"],
    backgroundColor: colorVars["--color-background-surface"],
    overflow: "hidden",
  },
  stageToolbar: {
    width: "100%",
    backgroundColor: colorVars["--color-background-muted"],
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  matrixShell: {
    width: "100%",
    overflowX: "auto",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  journalList: {
    width: "100%",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
  journalRow: {
    display: "grid",
    gridTemplateColumns: "220px minmax(0, 1fr)",
    gap: 24,
    width: "100%",
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  fallbackCell: {
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
  },
});

function toneToVariant(tone?: string): StatusDotVariant {
  if (tone === "success") return "success";
  if (tone === "warning") return "warning";
  if (tone === "danger" || tone === "error") return "error";
  if (tone === "info" || tone === "accent") return "accent";
  return "neutral";
}

function twoDigit(n: number): string {
  return n < 10 ? `0${n}` : String(n);
}

export function PublicArchitectureTabs({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const [activeIndex, setActiveIndex] = useState(0);
  const [paneMode, setPaneMode] = useState<"visual" | "code">("visual");
  const idx = Math.max(0, Math.min(items.length - 1, activeIndex));
  const current: PublicPortalSectionItem | undefined = items[idx];

  if (items.length === 0) {
    return (
      <VStack gap={5} width="100%">
        <PublicMedia media={section.media} ratio={16 / 9} />
        {section.code ? (
          <CodeBlock
            code={section.code}
            language={section.codeLanguage || "yaml"}
            title={section.codeTitle}
            isDiff={section.codeLanguage === "diff"}
            isWrapped
            hasCopyButton
            width="100%"
            size="sm"
          />
        ) : null}
      </VStack>
    );
  }

  const activeMedia = current?.media ?? section.media;
  const activeCode = current?.code ?? section.code;
  const activeLang = current?.language ?? section.codeLanguage ?? "yaml";
  const hasBoth = Boolean(activeMedia && activeCode);
  const showCode = hasBoth ? paneMode === "code" : Boolean(activeCode);

  return (
    <VStack xstyle={styles.narrativeSplit}>
      <VStack xstyle={styles.chapterList}>
        {items.map((item, i) => {
          const isCurrent = i === idx;
          return (
            <VStack
              key={item.id ?? String(i)}
              paddingBlock={4}
              paddingInline={4}
              gap={2}
              onClick={() => setActiveIndex(i)}
              xstyle={isCurrent ? styles.chapterItemActive : styles.chapterItem}
            >
              <HStack gap={3} vAlign="center">
                <Text type="supporting" color="secondary" hasTabularNumbers>
                  {twoDigit(i + 1)}
                </Text>
                {item.badge ? <Token label={item.badge} color={isCurrent ? "blue" : "gray"} size="sm" /> : null}
                <StackItem size="fill" />
                {item.value ? <Code>{item.value}</Code> : null}
              </HStack>
              <Text type="body" weight={isCurrent ? "bold" : "semibold"} color={isCurrent ? "primary" : "secondary"}>
                {item.title}
              </Text>
              {isCurrent && item.description ? (
                <Text type="supporting" color="secondary">
                  {item.description}
                </Text>
              ) : null}
              {isCurrent && item.verifiedBy ? (
                <HStack gap={2} vAlign="center" paddingBlockStart={1}>
                  <StatusDot variant="success" label={t("Verified")} />
                  <Text type="supporting" color="secondary">{item.verifiedBy}</Text>
                </HStack>
              ) : null}
            </VStack>
          );
        })}
      </VStack>

      <VStack xstyle={styles.stageShell}>
        <HStack paddingBlock={3} paddingInline={4} gap={2} vAlign="center" xstyle={styles.stageToolbar}>
          <Text type="supporting" weight="semibold">
            {current?.badge || current?.title || t("Capability preview")}
          </Text>
          {current?.value ? <Code>{current.value}</Code> : null}
          <StackItem size="fill" />
          {hasBoth ? (
            <SegmentedControl
              label={t("Artifact view")}
              value={paneMode}
              onChange={(next) => {
                if (next === "visual" || next === "code") setPaneMode(next);
              }}
              size="sm"
            >
              <SegmentedControlItem value="visual" label={t("Visual preview")} />
              <SegmentedControlItem value="code" label={t("Config & diff")} />
            </SegmentedControl>
          ) : null}
        </HStack>

        {showCode && activeCode ? (
          <VStack padding={4} width="100%">
            <CodeBlock
              code={activeCode}
              language={activeLang === "diff" ? "yaml" : activeLang}
              title={current?.value || undefined}
              isDiff={activeLang === "diff"}
              isWrapped
              hasLanguageLabel
              hasCopyButton
              width="100%"
              size="sm"
            />
          </VStack>
        ) : (
          <VStack padding={3} width="100%">
            <PublicMedia media={activeMedia} ratio={16 / 10} frameless />
          </VStack>
        )}
      </VStack>
    </VStack>
  );
}

type MatrixRow = {
  id: string;
  criterion: string;
  description?: string;
  platform: string;
  col2: string;
  col3: string;
  tone?: string;
};

export function PublicComparisonMatrix({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const headers = section.matrixHeaders && section.matrixHeaders.length >= 2
    ? section.matrixHeaders
    : [t("Platform"), t("Legacy Low-Code"), t("Custom Microservices")];

  const hasMatrixColumns = items.some((it) => Boolean(it.col2 || it.col3));
  if (!hasMatrixColumns) {
    return (
      <Grid columns={Math.max(1, Math.min(2, items.length || 2))} gap={4} width="100%">
        {items.map((item, idx) => (
          <VStack key={item.id ?? idx} padding={5} gap={2} xstyle={styles.fallbackCell}>
            <HStack gap={2} vAlign="center">
              <Heading level={3}>{item.title}</Heading>
              {item.badge ? <Token label={item.badge} color="gray" size="sm" /> : null}
            </HStack>
            {item.value ? <Text type="body" weight="semibold">{item.value}</Text> : null}
            {item.description ? <Text type="body" color="secondary">{item.description}</Text> : null}
          </VStack>
        ))}
      </Grid>
    );
  }

  const rows: MatrixRow[] = items.map((it, idx) => ({
    id: it.id ?? `row-${idx}`,
    criterion: it.title,
    description: it.description,
    platform: it.value || "",
    col2: it.col2 || "",
    col3: it.col3 || "",
    tone: it.tone,
  }));

  const hasThirdCol = rows.some((r) => Boolean(r.col3)) && headers.length >= 3;

  const columns = [
    {
      key: "criterion",
      header: t("Comparison dimension"),
      renderCell: (row: MatrixRow) => (
        <VStack gap={0.5} paddingBlock={1}>
          <Text type="body" weight="semibold">{row.criterion}</Text>
          {row.description ? (
            <Text type="supporting" color="secondary">{row.description}</Text>
          ) : null}
        </VStack>
      ),
    },
    {
      key: "platform",
      header: headers[0] ?? t("Platform"),
      renderCell: (row: MatrixRow) => (
        <HStack gap={2} vAlign="center">
          <StatusDot variant={toneToVariant(row.tone || "success")} label={t("Verified")} />
          <Text type="body" weight="semibold">{row.platform}</Text>
        </HStack>
      ),
    },
    {
      key: "col2",
      header: headers[1] ?? t("Legacy Low-Code"),
      renderCell: (row: MatrixRow) => (
        <Text type="supporting" color="secondary">{row.col2}</Text>
      ),
    },
    ...(hasThirdCol
      ? [
          {
            key: "col3",
            header: headers[2] ?? t("Custom Microservices"),
            renderCell: (row: MatrixRow) => (
              <Text type="supporting" color="secondary">{row.col3}</Text>
            ),
          },
        ]
      : []),
  ];

  return (
    <VStack xstyle={styles.matrixShell}>
      <Table
        aria-label={section.title || t("Product comparison")}
        data={rows}
        columns={columns}
        idKey="id"
        density="balanced"
        dividers="rows"
        hasHover
      />
    </VStack>
  );
}

export function PublicAgentPulse({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  return (
    <VStack gap={3} width="100%">
      <HStack gap={2} vAlign="center" wrap="wrap">
        <StatusDot variant="success" label={t("Content update log")} isPulsing />
        <Text type="supporting" weight="semibold" color="secondary">
          {t("Automated update drafts & human review history")}
        </Text>
      </HStack>
      <VStack xstyle={styles.journalList}>
        {items.map((item, idx) => (
          <VStack key={item.id ?? idx} paddingBlock={4} xstyle={styles.journalRow}>
            <VStack gap={1.5}>
              {item.value ? (
                <Text type="supporting" weight="semibold" hasTabularNumbers>
                  {item.value}
                </Text>
              ) : null}
              <HStack gap={1.5} vAlign="center">
                <StatusDot variant={toneToVariant(item.tone || "success")} label={item.badge || t("Verified")} />
                <Text type="supporting" color="secondary">
                  {item.badge || t("Verified")}
                </Text>
              </HStack>
            </VStack>

            <VStack gap={1.5}>
              <Heading level={3}>{item.title}</Heading>
              {item.description ? (
                <Text type="body" color="secondary">{item.description}</Text>
              ) : null}
              {item.verifiedBy || item.author ? (
                <HStack gap={4} vAlign="center" wrap="wrap" paddingBlockStart={1}>
                  {item.author ? (
                    <Text type="supporting" color="secondary">{`${t("Proposed by")}: ${item.author}`}</Text>
                  ) : null}
                  {item.verifiedBy ? (
                    <Text type="supporting" weight="medium">{`${t("Review status")}: ${item.verifiedBy}`}</Text>
                  ) : null}
                </HStack>
              ) : null}
            </VStack>
          </VStack>
        ))}
      </VStack>
    </VStack>
  );
}
