import { Button } from "@astryxdesign/core/Button";
import { Code } from "@astryxdesign/core/Code";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { StatusDot, type StatusDotVariant } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import type { PublicPortalMediaRef, PublicPortalSectionView } from "../host";
import { t } from "../i18n";
import { PublicMedia } from "./PublicMedia";

const styles = stylex.create({
  windowShell: {
    width: "100%",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border-emphasized"],
    backgroundColor: colorVars["--color-background-surface"],
    overflow: "hidden",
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
  kpiStrip: {
    width: "100%",
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  kpiCell: {
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
  },
  studioSplit: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 7fr) minmax(0, 5fr)",
    width: "100%",
  },
  studioLeft: {
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
  },
  studioRight: {
    backgroundColor: colorVars["--color-background-muted"],
  },
  dealRow: {
    width: "100%",
    cursor: "pointer",
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  dealRowSelected: {
    width: "100%",
    cursor: "pointer",
    backgroundColor: colorVars["--color-background-muted"],
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  aiCard: {
    width: "100%",
    borderRadius: radiusVars["--radius-element"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border-emphasized"],
    backgroundColor: colorVars["--color-background-surface"],
  },
  factRow: {
    width: "100%",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
  diffLine: {
    width: "100%",
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-success-muted"],
  },
});

type HeroDeal = {
  id: string;
  titleKey: string;
  accountKey: string;
  stageKey: string;
  tone: StatusDotVariant;
  ownerKey: string;
  amountKey: string;
  margin: string;
  quoteDoc: string;
};

const HERO_DEALS: HeroDeal[] = [
  {
    id: "OPP-26-0104",
    titleKey: "Northwind Stamping Line Upgrade",
    accountKey: "Northwind Heavy Manufacturing",
    stageKey: "Negotiation",
    tone: "warning",
    ownerKey: "Wang Dan",
    amountKey: "$1,840,000",
    margin: "28.5%",
    quoteDoc: "QT-2026-0418.pdf",
  },
  {
    id: "OPP-26-0108",
    titleKey: "Harbor Fleet Telemetry Rollout",
    accountKey: "Harbor Cold-Chain Logistics",
    stageKey: "Proposal",
    tone: "accent",
    ownerKey: "Han Ao",
    amountKey: "$975,000",
    margin: "31.0%",
    quoteDoc: "QT-2026-0421.pdf",
  },
  {
    id: "OPP-26-0112",
    titleKey: "Meridian Clinic Scheduling Suite",
    accountKey: "Meridian Health Group",
    stageKey: "Won",
    tone: "success",
    ownerKey: "Tian Xue",
    amountKey: "$2,280,000",
    margin: "34.2%",
    quoteDoc: "QT-2026-0399.pdf",
  },
  {
    id: "OPP-26-0119",
    titleKey: "Kestrel Robotics Cell Integration",
    accountKey: "Kestrel Intelligent Equipment",
    stageKey: "Qualifying",
    tone: "neutral",
    ownerKey: "Zhao Min",
    amountKey: "$1,385,000",
    margin: "26.8%",
    quoteDoc: "QT-2026-0429.pdf",
  },
];

const BUILTIN_SNAPSHOTS: Record<string, PublicPortalMediaRef> = {
  workspace: {
    track: "snapshot",
    alt: "Platform commercial workspace with field-level privacy and AI assistant",
    lightZhUrl: "/media/portal/workspace-overview.zh.light.svg",
    darkZhUrl: "/media/portal/workspace-overview.zh.dark.svg",
    lightEnUrl: "/media/portal/workspace-overview.en.light.svg",
    darkEnUrl: "/media/portal/workspace-overview.en.dark.svg",
  },
  pdf: {
    track: "snapshot",
    alt: "Server-rendered vector A4 quotation with automatic role-based column redaction",
    lightZhUrl: "/media/portal/pdf-quote.zh.light.svg",
    darkZhUrl: "/media/portal/pdf-quote.zh.dark.svg",
    lightEnUrl: "/media/portal/pdf-quote.en.light.svg",
    darkEnUrl: "/media/portal/pdf-quote.en.dark.svg",
  },
  inbox: {
    track: "snapshot",
    alt: "Human approval card in workspace Inbox for AI-proposed actions",
    lightZhUrl: "/media/portal/ai-inbox.zh.light.svg",
    darkZhUrl: "/media/portal/ai-inbox.zh.dark.svg",
    lightEnUrl: "/media/portal/ai-inbox.en.light.svg",
    darkEnUrl: "/media/portal/ai-inbox.en.dark.svg",
  },
};

export function PublicStudioWindow({ section }: { section: PublicPortalSectionView }) {
  const [surface, setSurface] = useState<"workspace" | "pdf" | "inbox" | "model">("workspace");
  const [viewerRole, setViewerRole] = useState<"manager" | "partner">("manager");
  const [selectedDealId, setSelectedDealId] = useState<string>(HERO_DEALS[0].id);
  const [inboxApproved, setInboxApproved] = useState(false);

  const activeDeal = HERO_DEALS.find((d) => d.id === selectedDealId) ?? HERO_DEALS[0];
  const canSeeMargin = viewerRole === "manager";

  return (
    <VStack xstyle={styles.windowShell}>
      <HStack paddingBlock={3} paddingInline={4} gap={3} vAlign="center" wrap="wrap" xstyle={styles.windowChrome}>
        <HStack gap={1.5} vAlign="center">
          <VStack xstyle={styles.windowDot} />
          <VStack xstyle={styles.windowDot} />
          <VStack xstyle={styles.windowDot} />
        </HStack>
        <Text type="supporting" weight="semibold">
          {t("Platform · Northwind Industrial Workspace")}
        </Text>
        <StackItem size="fill" />
        <SegmentedControl
          label={t("Showcase surface")}
          value={surface}
          onChange={(next) => {
            if (next === "workspace" || next === "pdf" || next === "inbox" || next === "model") {
              setSurface(next);
            }
          }}
          size="sm"
        >
          <SegmentedControlItem value="workspace" label={t("Workspace")} />
          <SegmentedControlItem value="pdf" label={t("A4 Quote PDF")} />
          <SegmentedControlItem value="inbox" label={t("AI Inbox")} />
          <SegmentedControlItem value="model" label={t("20-Line Model")} />
        </SegmentedControl>
      </HStack>

      {surface === "workspace" ? (
        <VStack width="100%">
          <VStack xstyle={styles.kpiStrip}>
            <Grid columns={4} gap={0} width="100%">
              <VStack paddingBlock={4} paddingInline={5} gap={0.5} xstyle={styles.kpiCell}>
                <Text type="supporting" color="secondary">{t("Active pipeline")}</Text>
                <Heading level={3}>{t("$8,100,000")}</Heading>
              </VStack>
              <VStack paddingBlock={4} paddingInline={5} gap={0.5} xstyle={styles.kpiCell}>
                <Text type="supporting" color="secondary">{t("Confirmed won")}</Text>
                <Heading level={3}>{t("$2,280,000")}</Heading>
              </VStack>
              <VStack paddingBlock={4} paddingInline={5} gap={0.5} xstyle={styles.kpiCell}>
                <Text type="supporting" color="secondary">{t("Gross margin")}</Text>
                <Heading level={3}>{canSeeMargin ? "30.4%" : t("Restricted")}</Heading>
              </VStack>
              <VStack paddingBlock={4} paddingInline={5} gap={1}>
                <Text type="supporting" color="secondary">{t("Viewer role")}</Text>
                <SegmentedControl
                  label={t("Viewer role")}
                  value={viewerRole}
                  onChange={(next) => {
                    if (next === "manager" || next === "partner") setViewerRole(next);
                  }}
                  size="sm"
                >
                  <SegmentedControlItem value="manager" label={t("Manager")} />
                  <SegmentedControlItem value="partner" label={t("Partner")} />
                </SegmentedControl>
              </VStack>
            </Grid>
          </VStack>

          <VStack xstyle={styles.studioSplit}>
            <VStack xstyle={styles.studioLeft}>
              <HStack paddingBlock={3} paddingInline={5} vAlign="center" xstyle={styles.kpiStrip}>
                <Text type="supporting" weight="bold">{t("Commercial Opportunities")}</Text>
                <StackItem size="fill" />
                <Token
                  label={canSeeMargin ? t("Margin visible to manager") : t("Margin auto-redacted")}
                  color={canSeeMargin ? "green" : "orange"}
                  size="sm"
                />
              </HStack>

              {HERO_DEALS.map((deal) => {
                const selected = deal.id === activeDeal.id;
                return (
                  <HStack
                    key={deal.id}
                    paddingBlock={3}
                    paddingInline={5}
                    gap={3}
                    vAlign="center"
                    onClick={() => setSelectedDealId(deal.id)}
                    xstyle={selected ? styles.dealRowSelected : styles.dealRow}
                  >
                    <VStack gap={0.5}>
                      <HStack gap={2} vAlign="center">
                        <Code>{deal.id}</Code>
                        <Text type="body" weight="semibold">{t(deal.titleKey)}</Text>
                      </HStack>
                      <Text type="supporting" color="secondary">
                        {`${t(deal.accountKey)} · ${t(deal.ownerKey)}`}
                      </Text>
                    </VStack>
                    <StackItem size="fill" />
                    <HStack gap={3} vAlign="center">
                      <HStack gap={1.5} vAlign="center">
                        <StatusDot variant={deal.tone} label={t(deal.stageKey)} />
                        <Text type="supporting" weight="medium">{t(deal.stageKey)}</Text>
                      </HStack>
                      <Text type="body" weight="semibold" hasTabularNumbers>{t(deal.amountKey)}</Text>
                      {canSeeMargin ? <Token label={deal.margin} color="gray" size="sm" /> : null}
                    </HStack>
                  </HStack>
                );
              })}
            </VStack>

            <VStack padding={5} gap={4} xstyle={styles.studioRight}>
              <HStack gap={2} vAlign="center">
                <StatusDot variant="success" label={t("Workspace AI")} />
                <Text type="supporting" weight="bold">{t("Workspace AI Assistant")}</Text>
                <StackItem size="fill" />
                <Token label={t("Field-scoped")} color="blue" size="sm" />
              </HStack>

              <VStack padding={4} gap={3} xstyle={styles.aiCard}>
                <Text type="body" weight="semibold">{t(activeDeal.titleKey)}</Text>
                <Text type="supporting" color="secondary">
                  {canSeeMargin
                    ? t("Prepared official A4 quote omitting internal cost columns for the customer, and queued win confirmation in your Inbox.")
                    : t("Partner view active: confidential cost and margin fields are withheld automatically across this page, PDF exports, and AI answers.")}
                </Text>

                <VStack gap={2}>
                  <HStack paddingBlockStart={2} vAlign="center" xstyle={styles.factRow}>
                    <Text type="supporting" color="secondary">{t("Official quote PDF")}</Text>
                    <StackItem size="fill" />
                    <Code>{activeDeal.quoteDoc}</Code>
                  </HStack>
                  <HStack paddingBlockStart={2} vAlign="center" xstyle={styles.factRow}>
                    <Text type="supporting" color="secondary">{t("Confidential cost & margin")}</Text>
                    <StackItem size="fill" />
                    <Text type="supporting" weight="semibold">
                      {canSeeMargin ? activeDeal.margin : t("Stripped pre-prompt")}
                    </Text>
                  </HStack>
                </VStack>

                <HStack gap={2} wrap="wrap">
                  <Button label={t("Preview A4 PDF")} variant="secondary" size="sm" onClick={() => setSurface("pdf")} />
                  <Button label={t("Open Inbox approval")} variant="primary" size="sm" onClick={() => setSurface("inbox")} />
                </HStack>
              </VStack>
            </VStack>
          </VStack>
        </VStack>
      ) : surface === "pdf" ? (
        <VStack padding={4} gap={3} width="100%">
          <PublicMedia media={BUILTIN_SNAPSHOTS.pdf} ratio={16 / 9} frameless hideCaption />
        </VStack>
      ) : surface === "inbox" ? (
        <VStack padding={5} gap={4} width="100%">
          <Grid columns={2} gap={5} width="100%">
            <PublicMedia media={BUILTIN_SNAPSHOTS.inbox} ratio={16 / 10} hideCaption />
            <VStack gap={4} padding={4} xstyle={styles.aiCard}>
              <HStack gap={2} vAlign="center">
                <StatusDot
                  variant={inboxApproved ? "success" : "warning"}
                  label={inboxApproved ? t("Approved") : t("Awaiting human sign-off")}
                />
                <Text type="supporting" weight="bold">
                  {inboxApproved ? t("Committed in one atomic transaction") : t("Guarded action · Requires human confirmation")}
                </Text>
              </HStack>
              <Heading level={3}>{t("Confirm Win: Northwind Stamping Line Upgrade")}</Heading>
              <Text type="supporting" color="secondary">
                {t("AI assistants can prepare quotes and stage contract updates, while high-impact commitments always wait for a human decision in Inbox.")}
              </Text>
              <VStack padding={3} xstyle={styles.diffLine}>
                <Text type="supporting" weight="semibold">
                  {t("+ Stage: Negotiation → Won · Creates Fulfillment Order DLV-2026-0089")}
                </Text>
              </VStack>
              <HStack gap={2} wrap="wrap">
                {!inboxApproved ? (
                  <Button label={t("Approve & execute")} variant="primary" size="sm" onClick={() => setInboxApproved(true)} />
                ) : (
                  <Button label={t("Reset approval demo")} variant="secondary" size="sm" onClick={() => setInboxApproved(false)} />
                )}
                <Button label={t("Inspect model YAML")} variant="secondary" size="sm" onClick={() => setSurface("model")} />
              </HStack>
            </VStack>
          </Grid>
        </VStack>
      ) : (
        <VStack padding={5} width="100%">
          <Grid columns={2} gap={5} width="100%">
            <PublicMedia media={BUILTIN_SNAPSHOTS.workspace} ratio={16 / 10} hideCaption />
            <CodeBlock
              code={section.code || ""}
              language={section.codeLanguage || "yaml"}
              title={section.codeTitle || t("Unified business object configuration")}
              isWrapped
              hasCopyButton
              width="100%"
              size="sm"
            />
          </Grid>
        </VStack>
      )}
    </VStack>
  );
}
