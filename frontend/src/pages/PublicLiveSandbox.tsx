import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Code } from "@astryxdesign/core/Code";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Divider } from "@astryxdesign/core/Divider";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { StatusDot, type StatusDotVariant } from "@astryxdesign/core/StatusDot";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Table } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useMemo, useState } from "react";
import { t, useLocale } from "../i18n";

const styles = stylex.create({
  shell: {
    width: "100%",
    borderRadius: radiusVars["--radius-page"],
  },
  toolbar: {
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  inspectorRow: {
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  scrollArea: {
    overflowX: "auto",
    width: "100%",
  },
});

type SandboxRecord = {
  id: string;
  recordTitle: string;
  state: string;
  owner: string;
  amount: string;
  detail: string;
  revision: number;
};

type SandboxPreset = {
  id: string;
  typeName: string;
  presetName: string;
  states: { name: string; stateName: string; variant: StatusDotVariant }[];
  yaml: string;
  mcpJson: string;
  rows: SandboxRecord[];
};

const PRESETS: SandboxPreset[] = [
  {
    id: "deal",
    typeName: "revenue.opportunity",
    presetName: "Commercial Pipeline",
    states: [
      { name: "qualifying", stateName: "Qualifying", variant: "neutral" },
      { name: "proposal", stateName: "Proposal", variant: "accent" },
      { name: "negotiation", stateName: "Negotiation", variant: "warning" },
      { name: "won", stateName: "Won", variant: "success" },
    ],
    yaml: `name: opportunity
namespace: revenue
display: title
naming: OPP-{year}-{n:5}
fields:
  - {name: title, type: text, required: true}
  - {name: account, type: reference, ref: party.organization}
  - {name: amount, type: money, read: [salesmanager]}
  - {name: owner, type: member, aside: true}
states:
  - {name: qualifying, tone: neutral}
  - {name: proposal, tone: info}
  - {name: negotiation, tone: warning}
  - {name: won, tone: success}
actions: [propose, negotiate, markwon]`,
    mcpJson: `{
  "name": "revenue_opportunity_markwon",
  "description": "Mark opportunity as won and create delivery order",
  "x-platform-ask": "Requires human confirmation before confirming contract",
  "inputSchema": {
    "type": "object",
    "required": ["id", "expectedRevision"],
    "properties": {
      "id": { "type": "string" },
      "contractRef": { "type": "string" }
    }
  }
}`,
    rows: [
      { id: "OPP-2026-00104", recordTitle: "Northwind Stamping Line Upgrade", state: "negotiation", owner: "Wang Dan", amount: "$184,000", detail: "Cost and margin fields hidden automatically from external partners", revision: 4 },
      { id: "OPP-2026-00108", recordTitle: "Harbor Fleet Telemetry Rollout", state: "proposal", owner: "Han Ao", amount: "$97,500", detail: "Linked to customer account with live line-item total", revision: 2 },
      { id: "OPP-2026-00112", recordTitle: "Meridian Clinic Scheduling Suite", state: "won", owner: "Tian Xue", amount: "$228,000", detail: "Signed A4 PDF quote archived directly on the record", revision: 7 },
      { id: "OPP-2026-00119", recordTitle: "Kestrel Robotics Cell Integration", state: "qualifying", owner: "Zhao Min", amount: "$138,000", detail: "Created from website inquiry with automatic deduplication", revision: 1 },
    ],
  },
  {
    id: "portal",
    typeName: "portal.article",
    presetName: "Portal & Knowledge Base",
    states: [
      { name: "draft", stateName: "Draft", variant: "neutral" },
      { name: "review", stateName: "In review", variant: "warning" },
      { name: "active", stateName: "Active", variant: "success" },
    ],
    yaml: `name: article
namespace: portal
knowledge: true
display: title
fields:
  - {name: slug, type: text, required: true}
  - {name: title, type: text, required: true, knowledge: true}
  - {name: visibility, type: choice, choices: "internal:Internal,public:Public"}
  - {name: body, type: longtext, required: true, knowledge: true}
states:
  - {name: draft, tone: neutral}
  - {name: review, tone: warning}
  - {name: active, tone: success}
actions: [submitreview, activate, withdraw]`,
    mcpJson: `{
  "name": "portal_article_activate",
  "description": "Publish reviewed article to public docs and AI search",
  "x-platform-ask": "Public release requires approval by a reviewer",
  "inputSchema": {
    "type": "object",
    "required": ["id", "expectedRevision"],
    "properties": {
      "id": { "type": "string" }
    }
  }
}`,
    rows: [
      { id: "ART-001", recordTitle: "Quickstart & Data Modeling Guide", state: "active", owner: "Product Team", amount: "Public", detail: "Live in public docs, search, and /llms.txt", revision: 5 },
      { id: "ART-002", recordTitle: "Role & Field Permission Setup", state: "active", owner: "Security", amount: "Public", detail: "Applied consistently across pages, exports, PDF, and AI", revision: 3 },
      { id: "ART-003", recordTitle: "Database Backup & Recovery Handbook", state: "draft", owner: "SRE Team", amount: "Internal", detail: "Visible only to internal ops staff; hidden from public visitors", revision: 6 },
      { id: "ART-004", recordTitle: "Multi-Unit Inventory Conversion Guide", state: "review", owner: "Agent Steward", amount: "Public", detail: "Drafted by AI assistant; awaiting reviewer sign-off", revision: 2 },
    ],
  },
  {
    id: "ledger",
    typeName: "ledger.entry",
    presetName: "Immutable Ledger",
    states: [
      { name: "draft", stateName: "Draft", variant: "neutral" },
      { name: "posted", stateName: "Posted", variant: "success" },
      { name: "reversed", stateName: "Reversed", variant: "warning" },
    ],
    yaml: `name: entry
namespace: ledger
ledger: true
balances:
  - name: bookbalance
    keys: [book, currency]
    measures: [debit, credit]
fields:
  - {name: voucher, type: text, required: true}
  - {name: book, type: reference, ref: ledger.book}
  - {name: debit, type: decimal, required: true}
  - {name: credit, type: decimal, required: true}`,
    mcpJson: `{
  "name": "ledger_entry_reverse",
  "description": "Create a red-ink reversal entry without overwriting history",
  "x-platform-ask": "Financial reversal requires finance manager confirmation",
  "inputSchema": {
    "type": "object",
    "required": ["id", "reason"],
    "properties": {
      "id": { "type": "string" },
      "reason": { "type": "string" }
    }
  }
}`,
    rows: [
      { id: "JRN-2026-0881", recordTitle: "Receivable Settlement — Northwind Milestone 1", state: "posted", owner: "Finance", amount: "$92,000.00", detail: "Entry and account balance updated together in one transaction", revision: 2 },
      { id: "JRN-2026-0882", recordTitle: "Deferred Subscription Recognition", state: "posted", owner: "Automation", amount: "$18,500.00", detail: "Full audit trail preserved; historical entries cannot be altered", revision: 2 },
      { id: "JRN-2026-0889", recordTitle: "FX Revaluation Adjustment Draft", state: "draft", owner: "Controller", amount: "$4,120.00", detail: "Protected by closed accounting period rules", revision: 1 },
    ],
  },
];

export function PublicLiveSandbox({
  sandboxType,
}: {
  sandboxType?: string;
  columns?: string[];
  rows?: Record<string, unknown>[];
}) {
  useLocale();
  const initialPreset = PRESETS.find((p) => p.typeName === sandboxType)?.id ?? "deal";
  const [presetId, setPresetId] = useState(initialPreset);
  const [viewMode, setViewMode] = useState<"table" | "board" | "inspector" | "mcp">("table");
  const [filter, setFilter] = useState("");
  const [mutatedStates, setMutatedStates] = useState<Record<string, { state: string; revDelta: number }>>({});
  const [selectedId, setSelectedId] = useState<string>("");

  const preset = PRESETS.find((p) => p.id === presetId) ?? PRESETS[0];

  const liveRows = useMemo(() => {
    return preset.rows.map((row) => {
      const mut = mutatedStates[`${preset.id}:${row.id}`];
      if (!mut) return row;
      return { ...row, state: mut.state, revision: row.revision + mut.revDelta };
    });
  }, [mutatedStates, preset]);

  const filteredRows = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return liveRows;
    return liveRows.filter((r) =>
      `${r.id} ${t(r.recordTitle)} ${t(r.owner)} ${t(r.detail)}`.toLowerCase().includes(q),
    );
  }, [filter, liveRows]);

  const activeRecord = filteredRows.find((r) => r.id === selectedId) ?? liveRows.find((r) => r.id === selectedId) ?? filteredRows[0] ?? liveRows[0];

  const transitionRecord = (recordId: string, nextState: string) => {
    const key = `${preset.id}:${recordId}`;
    setMutatedStates((prev) => {
      const cur = prev[key];
      return {
        ...prev,
        [key]: { state: nextState, revDelta: (cur?.revDelta ?? 0) + 1 },
      };
    });
  };

  const stateMeta = (name: string) =>
    preset.states.find((s) => s.name === name) ?? {
      name,
      stateName: name,
      variant: "neutral" as StatusDotVariant,
    };

  const tableColumns = [
    {
      key: "id",
      header: t("Identifier"),
      renderCell: (row: SandboxRecord) => <Code>{row.id}</Code>,
    },
    {
      key: "recordTitle",
      header: t("Record"),
      renderCell: (row: SandboxRecord) => (
        <VStack gap={0.5}>
          <Text type="body" weight="semibold">{t(row.recordTitle)}</Text>
          <Text type="supporting" color="secondary">{t(row.detail)}</Text>
        </VStack>
      ),
    },
    {
      key: "state",
      header: t("Status"),
      renderCell: (row: SandboxRecord) => {
        const meta = stateMeta(row.state);
        return (
          <HStack gap={2} vAlign="center">
            <StatusDot variant={meta.variant} label={t(meta.stateName)} />
            <Text type="supporting" weight="semibold">{t(meta.stateName)}</Text>
          </HStack>
        );
      },
    },
    {
      key: "owner",
      header: t("Owner"),
      renderCell: (row: SandboxRecord) => <Text type="supporting">{t(row.owner)}</Text>,
    },
    {
      key: "amount",
      header: t("Amount / Visibility"),
      renderCell: (row: SandboxRecord) => <Text type="body" weight="semibold">{t(row.amount)}</Text>,
    },
    {
      key: "inspect",
      header: t("Action"),
      renderCell: (row: SandboxRecord) => (
        <Button
          label={t("Inspect")}
          variant="secondary"
          size="sm"
          onClick={() => {
            setSelectedId(row.id);
            setViewMode("inspector");
          }}
        />
      ),
    },
  ];

  return (
    <Card variant="default" padding={0} xstyle={styles.shell}>
      <VStack width="100%">
        <VStack padding={4} gap={3} xstyle={styles.toolbar}>
          <HStack gap={3} vAlign="center" wrap="wrap" width="100%">
            <TabList
              value={preset.id}
              onChange={(next) => {
                setPresetId(next);
                setSelectedId("");
              }}
              size="sm"
            >
              {PRESETS.map((p) => (
                <Tab key={p.id} value={p.id} label={t(p.presetName)} />
              ))}
            </TabList>
            <Badge variant="neutral" label={t("Interactive preview")} />
            <StackItem size="fill" />
            <SegmentedControl
              label={t("Preview layout")}
              value={viewMode}
              onChange={(next) => {
                if (next === "table" || next === "board" || next === "inspector" || next === "mcp") {
                  setViewMode(next);
                }
              }}
              size="sm"
            >
              <SegmentedControlItem value="table" label={t("Table")} />
              <SegmentedControlItem value="board" label={t("Board")} />
              <SegmentedControlItem value="inspector" label={t("Record")} />
              <SegmentedControlItem value="mcp" label={t("YAML & MCP")} />
            </SegmentedControl>
          </HStack>

          {viewMode === "table" || viewMode === "board" ? (
            <HStack gap={3} vAlign="center" wrap="wrap">
              <TextInput
                label={t("Filter preview records")}
                value={filter}
                onChange={setFilter}
                placeholder={t("Filter preview records")}
                size="sm"
              />
              <Text type="supporting" color="secondary">
                {t("One model automatically powers the list, status board, detail page, and AI tool schema.")}
              </Text>
            </HStack>
          ) : null}
        </VStack>

        <VStack padding={4} width="100%">
          {viewMode === "table" ? (
            <VStack xstyle={styles.scrollArea}>
              <Table
                aria-label={preset.typeName}
                data={filteredRows}
                columns={tableColumns}
                idKey="id"
                density="balanced"
                dividers="rows"
                hasHover
              />
            </VStack>
          ) : viewMode === "board" ? (
            <Grid columns={preset.states.length} gap={3} width="100%">
              {preset.states.map((st) => {
                const laneRows = filteredRows.filter((r) => r.state === st.name);
                return (
                  <Card key={st.name} variant="muted" padding={3}>
                    <VStack gap={3}>
                      <HStack gap={2} vAlign="center">
                        <StatusDot variant={st.variant} label={t(st.stateName)} />
                        <Text type="supporting" weight="bold">{t(st.stateName)}</Text>
                        <Badge variant="neutral" label={String(laneRows.length)} />
                      </HStack>
                      {laneRows.map((row) => {
                        const nextIdx = (preset.states.findIndex((s) => s.name === row.state) + 1) % preset.states.length;
                        const nextSt = preset.states[nextIdx];
                        return (
                          <Card key={row.id} variant="default" padding={3}>
                            <VStack gap={2}>
                              <HStack gap={2} vAlign="center">
                                <Code>{row.id}</Code>
                                <StackItem size="fill" />
                                <Text type="supporting" color="secondary">{`rev ${row.revision}`}</Text>
                              </HStack>
                              <Text type="body" weight="semibold">{t(row.recordTitle)}</Text>
                              <Text type="supporting" color="secondary">{`${t(row.owner)} · ${t(row.amount)}`}</Text>
                              <HStack gap={2} wrap="wrap">
                                <Button
                                  label={`→ ${t(nextSt.stateName)}`}
                                  variant="secondary"
                                  size="sm"
                                  onClick={() => transitionRecord(row.id, nextSt.name)}
                                />
                              </HStack>
                            </VStack>
                          </Card>
                        );
                      })}
                    </VStack>
                  </Card>
                );
              })}
            </Grid>
          ) : viewMode === "inspector" && activeRecord ? (
            <Grid columns={2} gap={4} width="100%">
              <VStack gap={2}>
                {liveRows.map((row) => {
                  const meta = stateMeta(row.state);
                  return (
                    <ClickableCard
                      key={row.id}
                      label={t(row.recordTitle)}
                      padding={3}
                      onClick={() => setSelectedId(row.id)}
                    >
                      <HStack gap={2} vAlign="center">
                        <StatusDot variant={meta.variant} label={t(meta.stateName)} />
                        <VStack gap={0.5}>
                          <Text type="body" weight={row.id === activeRecord.id ? "bold" : "normal"}>
                            {t(row.recordTitle)}
                          </Text>
                          <Code>{`${row.id} · rev ${row.revision}`}</Code>
                        </VStack>
                      </HStack>
                    </ClickableCard>
                  );
                })}
              </VStack>
              <Card variant="muted" padding={4}>
                <VStack gap={4}>
                  <HStack gap={2} vAlign="center" wrap="wrap">
                    <Code>{activeRecord.id}</Code>
                    <Badge variant="neutral" label={`rev ${activeRecord.revision}`} />
                    <StackItem size="fill" />
                    <StatusDot
                      variant={stateMeta(activeRecord.state).variant}
                      label={t(stateMeta(activeRecord.state).stateName)}
                    />
                    <Text type="supporting" weight="bold">
                      {t(stateMeta(activeRecord.state).stateName)}
                    </Text>
                  </HStack>
                  <Heading level={3}>{t(activeRecord.recordTitle)}</Heading>
                  <Divider />
                  <VStack gap={2}>
                    <HStack paddingBlock={1.5} xstyle={styles.inspectorRow}>
                      <Text type="supporting" color="secondary">{t("Owner")}</Text>
                      <StackItem size="fill" />
                      <Text type="body" weight="semibold">{t(activeRecord.owner)}</Text>
                    </HStack>
                    <HStack paddingBlock={1.5} xstyle={styles.inspectorRow}>
                      <Text type="supporting" color="secondary">{t("Amount / Visibility")}</Text>
                      <StackItem size="fill" />
                      <Text type="body" weight="semibold">{t(activeRecord.amount)}</Text>
                    </HStack>
                    <VStack paddingBlock={1.5} gap={1}>
                      <Text type="supporting" color="secondary">{t("Built-in rule")}</Text>
                      <Text type="body">{t(activeRecord.detail)}</Text>
                    </VStack>
                  </VStack>
                  <VStack gap={2}>
                    <Text type="supporting" weight="semibold" color="secondary">{t("Try status transition")}</Text>
                    <HStack gap={2} wrap="wrap">
                      {preset.states.map((st) => (
                        <Button
                          key={st.name}
                          label={t(st.stateName)}
                          variant={activeRecord.state === st.name ? "primary" : "secondary"}
                          size="sm"
                          onClick={() => transitionRecord(activeRecord.id, st.name)}
                        />
                      ))}
                    </HStack>
                  </VStack>
                </VStack>
              </Card>
            </Grid>
          ) : (
            <Grid columns={2} gap={4} width="100%">
              <VStack gap={2}>
                <Text type="supporting" weight="bold" color="secondary">
                  {t("Model configuration (YAML)")}
                </Text>
                <CodeBlock
                  code={preset.yaml}
                  language="yaml"
                  isWrapped
                  hasCopyButton
                  width="100%"
                  size="sm"
                />
              </VStack>
              <VStack gap={2}>
                <Text type="supporting" weight="bold" color="secondary">
                  {t("Generated AI tool contract (MCP)")}
                </Text>
                <CodeBlock
                  code={preset.mcpJson}
                  language="json"
                  isWrapped
                  hasCopyButton
                  width="100%"
                  size="sm"
                />
              </VStack>
            </Grid>
          )}
        </VStack>
      </VStack>
    </Card>
  );
}
