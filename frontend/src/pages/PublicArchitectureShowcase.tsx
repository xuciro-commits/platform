import { Badge } from "@astryxdesign/core/Badge";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { StatusDot, type StatusDotVariant } from "@astryxdesign/core/StatusDot";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Table } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import type { PublicPortalSectionItem, PublicPortalSectionView } from "../host";
import { t } from "../i18n";
import { PublicMedia } from "./PublicMedia";

const styles = stylex.create({
  frame: {
    borderRadius: radiusVars["--radius-page"],
  },
  pulseRow: {
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  scrollTable: {
    overflowX: "auto",
    width: "100%",
  },
});

function toneToVariant(tone?: string): StatusDotVariant {
  if (tone === "success") return "success";
  if (tone === "warning") return "warning";
  if (tone === "danger" || tone === "error") return "error";
  if (tone === "info" || tone === "accent") return "accent";
  return "neutral";
}

export function PublicArchitectureTabs({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const [activeIndex, setActiveIndex] = useState("0");
  const idx = Math.max(0, Math.min(items.length - 1, Number(activeIndex) || 0));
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

  return (
    <Card variant="default" padding={5} xstyle={styles.frame}>
      <VStack gap={5} width="100%">
        <TabList value={String(idx)} onChange={setActiveIndex} hasDivider>
          {items.map((item, i) => (
            <Tab key={item.id ?? String(i)} value={String(i)} label={item.badge || item.title} />
          ))}
        </TabList>

        {current ? (
          <Grid columns={activeCode ? 2 : 1} gap={5} width="100%">
            <VStack gap={4}>
              <VStack gap={2}>
                <Heading level={3}>{current.title}</Heading>
                {current.description ? (
                  <Text type="body" color="secondary">{current.description}</Text>
                ) : null}
              </VStack>
              <PublicMedia media={activeMedia} ratio={16 / 9} />
              {current.verifiedBy ? (
                <HStack gap={2} vAlign="center">
                  <StatusDot variant="success" label={t("Verified")} />
                  <Text type="supporting" color="secondary">{current.verifiedBy}</Text>
                </HStack>
              ) : null}
            </VStack>

            {activeCode ? (
              <VStack gap={2} width="100%">
                <CodeBlock
                  code={activeCode}
                  language={activeLang === "diff" ? "yaml" : activeLang}
                  title={current.value || undefined}
                  isDiff={activeLang === "diff"}
                  isWrapped
                  hasLanguageLabel
                  hasCopyButton
                  width="100%"
                  size="sm"
                />
              </VStack>
            ) : null}
          </Grid>
        ) : null}
      </VStack>
    </Card>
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
          <Card key={item.id ?? idx} variant="default" padding={4} xstyle={styles.frame}>
            <VStack gap={2}>
              <HStack gap={2} vAlign="center">
                <Heading level={3}>{item.title}</Heading>
                {item.badge ? <Badge variant="neutral" label={item.badge} /> : null}
              </HStack>
              {item.value ? <Text type="body" weight="semibold">{item.value}</Text> : null}
              {item.description ? <Text type="body" color="secondary">{item.description}</Text> : null}
            </VStack>
          </Card>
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
        <VStack gap={0.5}>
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
    <Card variant="default" padding={0} xstyle={styles.frame}>
      <VStack xstyle={styles.scrollTable}>
        <Table
          aria-label={section.title || t("Product comparison")}
          data={rows}
          columns={columns}
          idKey="id"
          density="balanced"
          dividers="grid"
          hasHover
        />
      </VStack>
    </Card>
  );
}

export function PublicAgentPulse({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  return (
    <Card variant="default" padding={5} xstyle={styles.frame}>
      <VStack gap={3} width="100%">
        <HStack gap={2} vAlign="center" wrap="wrap">
          <StatusDot variant="success" label={t("Content update log")} isPulsing />
          <Text type="supporting" weight="bold">{t("Automated update drafts & human review history")}</Text>
        </HStack>
        <VStack width="100%">
          {items.map((item, idx) => (
            <VStack
              key={item.id ?? idx}
              gap={1.5}
              paddingBlock={3}
              xstyle={idx < items.length - 1 ? styles.pulseRow : undefined}
            >
              <HStack gap={2} vAlign="center" wrap="wrap">
                <StatusDot variant={toneToVariant(item.tone || "success")} label={item.badge || t("Verified")} />
                {item.badge ? <Badge variant="neutral" label={item.badge} /> : null}
                <Text type="body" weight="semibold">{item.title}</Text>
                <StackItem size="fill" />
                {item.value ? <Text type="supporting" color="secondary">{item.value}</Text> : null}
              </HStack>
              {item.description ? (
                <Text type="body" color="secondary">{item.description}</Text>
              ) : null}
              {item.verifiedBy || item.author ? (
                <HStack gap={4} vAlign="center" wrap="wrap">
                  {item.author ? (
                    <Text type="supporting" color="secondary">{`${t("Proposed by")}: ${item.author}`}</Text>
                  ) : null}
                  {item.verifiedBy ? (
                    <Text type="supporting" color="secondary">{`${t("Review status")}: ${item.verifiedBy}`}</Text>
                  ) : null}
                </HStack>
              ) : null}
            </VStack>
          ))}
        </VStack>
      </VStack>
    </Card>
  );
}
