import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Code } from "@astryxdesign/core/Code";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Section } from "@astryxdesign/core/Section";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Table, type TableColumn, pixel, proportional } from "@astryxdesign/core/Table";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowsPointingOutIcon,
  ArrowTopRightOnSquareIcon,
  CubeIcon,
  KeyIcon,
  LinkIcon,
  PencilSquareIcon,
  SparklesIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useMemo, useState } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import { navigate } from "../router";
import { resolveSemanticDot } from "../semantic/palette";
import { describe } from "./describe";
import { DotMark } from "./DotMark";
import { buildErCatalog, type ErFieldRow } from "./erGraphModel";
import { PageTitle, useGutter } from "./frame";
import { iconOf } from "./icons";
import { ObjectGovernanceButton } from "./ObjectGovernanceDialog";

const hueTileStyles = stylex.create({
  blue: { backgroundColor: colorVars["--color-background-blue"], color: colorVars["--color-icon-blue"] },
  cyan: { backgroundColor: colorVars["--color-background-cyan"], color: colorVars["--color-icon-cyan"] },
  green: { backgroundColor: colorVars["--color-background-green"], color: colorVars["--color-icon-green"] },
  orange: { backgroundColor: colorVars["--color-background-orange"], color: colorVars["--color-icon-orange"] },
  pink: { backgroundColor: colorVars["--color-background-pink"], color: colorVars["--color-icon-pink"] },
  purple: { backgroundColor: colorVars["--color-background-purple"], color: colorVars["--color-icon-purple"] },
  red: { backgroundColor: colorVars["--color-background-red"], color: colorVars["--color-icon-red"] },
  teal: { backgroundColor: colorVars["--color-background-teal"], color: colorVars["--color-icon-teal"] },
});

const styles = stylex.create({
  surface: { backgroundColor: colorVars["--color-background-surface"] },
  iconTile: { width: 36, height: 36, borderRadius: radiusVars["--radius-element"], flexShrink: 0 },
  kpiGrid: { display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(200px, 1fr))" },
  relGrid: { display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(280px, 1fr))" },
  statCell: {
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  minZero: { minWidth: 0, overflow: "hidden" },
  requiredMark: { color: colorVars["--color-text-warning"] },
});

type DefinitionTab = "fields" | "relations" | "kinetic" | "governance";
type FieldTableRow = { key: string; row: ErFieldRow; raw: Api.FieldInfo; detailText: string };
type TransitionTableRow = { key: string; title: string; schema: string; routeText: string; needsApproval: boolean };
type ConstraintTableRow = { key: string; name: string; kind: string; fields: string; message: string };

function describeFieldDetail(raw: Api.FieldInfo, row: ErFieldRow): string {
  if (raw.type === "choice" && (raw.choices?.length ?? 0) > 0) {
    const labels: string[] = (raw.choiceTitles?.length === raw.choices?.length ? raw.choiceTitles : raw.choices) ?? [];
    const preview = labels.slice(0, 5).map((item) => t(item)).join(" / ");
    return labels.length > 5 ? `${row.badge} · ${preview} (+${labels.length - 5})` : `${row.badge} · ${preview}`;
  }
  if (raw.type === "quantity") return [row.badge, raw.unitRef].filter(Boolean).join(" · ");
  if (row.refTarget) return t("Reference");
  return row.badge;
}

function sourceTypeLabel(sourceType?: Api.FieldInfo["sourceType"]): string | undefined {
  if (sourceType === "external-input") return t("External input");
  if (sourceType === "generated") return t("Generated");
  if (sourceType === "user-input") return t("User input");
  return undefined;
}

function isDerivedField(raw: Api.FieldInfo): boolean {
  return Boolean(raw.fromField) || (raw.provenance !== undefined && raw.provenance !== "formula" && raw.provenance !== "live" && raw.provenance !== "action");
}

function constraintKindLabel(kind: string): string {
  if (kind === "unique") return t("Unique");
  if (kind === "required") return t("Required");
  return kind;
}

function SummaryMetric({ label, value, hint }: { label: string; value: number; hint: string }) {
  return (
    <VStack padding={3} gap={0.5} xstyle={styles.statCell}>
      <Text type="supporting" color="secondary">{label}</Text>
      <Heading level={3}>{String(value)}</Heading>
      <Text type="supporting" color="secondary" maxLines={1}>{hint}</Text>
    </VStack>
  );
}

export function ObjectDefinitionPage({ typeName, backHref }: { typeName: string; backHref: string }) {
  const gutter = useGutter();
  const recordHref = useRecordHref();
  const [tab, setTab] = useState<DefinitionTab>("fields");

  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const appsRead = useRead<Api.ApplicationView[]>("/v1/applications");
  const actionsRead = useRead<Api.Action[]>("/v1/actions");
  const definitionsRead = useRead<Api.Definition[]>("/v1/definitions?kind=object");
  const directoryRead = useRead<{ resources: Api.ResourceEntry[] }>("/v1/resources");

  const entityList = entitiesRead.status === "ready" ? entitiesRead.data : undefined;
  const appList = appsRead.status === "ready" ? appsRead.data : undefined;
  const actionList = actionsRead.status === "ready" ? actionsRead.data : undefined;

  const catalog = useMemo(
    () => (entityList && appList && actionList ? buildErCatalog(entityList, appList, actionList) : undefined),
    [entityList, appList, actionList],
  );
  const summary = catalog?.entitiesByType.get(typeName);
  const described = useMemo(
    () => (summary && actionList ? describe(summary.entity, actionList) : undefined),
    [summary, actionList],
  );
  const objectDef = useMemo(
    () => (definitionsRead.status === "ready" ? definitionsRead.data.find((d) => d.ref.name === typeName) : undefined),
    [definitionsRead, typeName],
  );
  const draftResource = useMemo(
    () =>
      directoryRead.status === "ready"
        ? directoryRead.data.resources.find((r) => r.type === "build.object" && r.ref.name === typeName && Boolean(r.draft))
        : undefined,
    [directoryRead, typeName],
  );

  const fieldRows = useMemo<FieldTableRow[]>(() => {
    if (!summary) return [];
    const byName = new Map(summary.entity.fields.map((f) => [f.name, f]));
    return summary.allFieldRows.flatMap((row) => {
      const raw = byName.get(row.name);
      return raw ? [{ key: row.name, row, raw, detailText: describeFieldDetail(raw, row) }] : [];
    });
  }, [summary]);

  const actionsForObject = useMemo(
    () => (summary && catalog ? (catalog.actionsByTarget.get(summary.type) ?? []) : []),
    [summary, catalog],
  );

  const transitionRows = useMemo<TransitionTableRow[]>(() => {
    const lifecycle = summary?.entity.lifecycle;
    if (!lifecycle) return [];
    const stateTitle = (name: string) => {
      const match = lifecycle.states.find((s) => s.name === name);
      return match?.title ? t(match.title) : name;
    };
    return lifecycle.transitions.map((tr) => {
      const act = actionsForObject.find((a) => a.schema === tr.schema);
      return {
        key: tr.schema,
        title: tr.title ? t(tr.title) : tr.name,
        schema: tr.schema,
        routeText: `${tr.from.map(stateTitle).join(" / ")} → ${tr.to.map(stateTitle).join(" / ")}`,
        needsApproval: Boolean(act?.needsApproval || tr.ask),
      };
    });
  }, [summary, actionsForObject]);

  const constraintRows = useMemo<ConstraintTableRow[]>(
    () =>
      (summary?.entity.constraints ?? []).map((c) => ({
        key: c.name,
        name: c.name,
        kind: constraintKindLabel(c.kind),
        fields: c.fields.join(", "),
        message: c.translations?.["zh-CN"] || t(c.message),
      })),
    [summary],
  );

  const fieldColumns = useMemo<TableColumn<FieldTableRow>[]>(
    () => [
      {
        key: "title",
        header: t("Label"),
        width: proportional(2, { minWidth: 180 }),
        renderCell: (item) => (
          <HStack gap={1.5} vAlign="center">
            {item.row.isDisplay && <Icon icon={KeyIcon} size="xsm" color="secondary" />}
            {item.row.refTarget && <Icon icon={LinkIcon} size="xsm" color="accent" />}
            <Text weight="medium" maxLines={1}>{item.row.title}</Text>
            {item.row.required && <Text weight="semibold" xstyle={styles.requiredMark}>{"*"}</Text>}
          </HStack>
        ),
      },
      {
        key: "name",
        header: t("API name"),
        width: proportional(1.4, { minWidth: 140 }),
        renderCell: (item) => <Code color="secondary">{item.row.name}</Code>,
      },
      {
        key: "dataType",
        header: t("Data type"),
        width: proportional(2.2, { minWidth: 180 }),
        renderCell: (item) => <Text type="supporting" color="secondary" maxLines={1}>{item.detailText}</Text>,
      },
      {
        key: "contract",
        header: t("Field contract"),
        width: proportional(2.2, { minWidth: 190 }),
        renderCell: (item) => {
          const srcLabel = sourceTypeLabel(item.raw.sourceType);
          const derived = isDerivedField(item.raw);
          return (
            <HStack gap={1} wrap="wrap" vAlign="center">
              {item.row.isDisplay && <Badge variant="info" label={t("Primary key")} />}
              <Badge variant={item.row.required ? "warning" : "neutral"} label={item.row.required ? t("Required") : t("Optional")} />
              {item.raw.readOnly && <Badge variant="neutral" label={t("Read-only")} />}
              {item.row.isConserved && <Badge variant="success" label={t("Ledger")} />}
              {item.row.provenance === "formula" && <Badge variant="purple" label={t("Formula")} />}
              {item.row.provenance === "live" && <Badge variant="purple" label={t("Live fx")} />}
              {derived && <Badge variant="neutral" label={t("Derived")} />}
              {srcLabel && <Token size="sm" color="gray" label={srcLabel} />}
            </HStack>
          );
        },
      },
      {
        key: "target",
        header: t("Refers to"),
        width: proportional(1.6, { minWidth: 160 }),
        renderCell: (item) =>
          item.row.refTarget ? (
            <Button
              size="sm"
              variant="ghost"
              label={`→ ${item.row.refTargetTitle ?? item.row.refTarget}`}
              onClick={() => void navigate(`${backHref}/${encodeURIComponent(item.row.refTarget!)}`)}
            />
          ) : (
            <Text type="supporting" color="secondary">{"—"}</Text>
          ),
      },
    ],
    [backHref],
  );

  const transitionColumns = useMemo<TableColumn<TransitionTableRow>[]>(
    () => [
      { key: "title", header: t("Action"), width: proportional(1.8, { minWidth: 160 }), renderCell: (item) => <Text weight="medium">{item.title}</Text> },
      { key: "schema", header: t("API name"), width: proportional(2, { minWidth: 180 }), renderCell: (item) => <Code color="secondary">{item.schema}</Code> },
      { key: "route", header: t("States"), width: proportional(2.4, { minWidth: 200 }), renderCell: (item) => <Text type="supporting" color="secondary">{item.routeText}</Text> },
      {
        key: "gate",
        header: t("Approvals"),
        width: pixel(160),
        renderCell: (item) => (item.needsApproval ? <Badge variant="warning" label={t("Approvals")} /> : <Text type="supporting" color="secondary">{t("Direct execution")}</Text>),
      },
    ],
    [],
  );

  const constraintColumns = useMemo<TableColumn<ConstraintTableRow>[]>(
    () => [
      { key: "name", header: t("Rule"), width: proportional(1.4, { minWidth: 140 }), renderCell: (item) => <Code color="secondary">{item.name}</Code> },
      { key: "kind", header: t("Kind"), width: pixel(130), renderCell: (item) => <Badge variant="neutral" label={item.kind} /> },
      { key: "fields", header: t("Fields"), width: proportional(1.6, { minWidth: 150 }), renderCell: (item) => <Code color="secondary">{item.fields}</Code> },
      { key: "message", header: t("Message"), width: proportional(3, { minWidth: 220 }), renderCell: (item) => <Text type="supporting" color="secondary">{item.message}</Text> },
    ],
    [],
  );

  if (entitiesRead.status === "loading" || appsRead.status === "loading" || actionsRead.status === "loading") {
    return (
      <VStack padding={gutter} gap={3}>
        <Skeleton height={40} />
        <Skeleton height={96} />
        <Skeleton height={280} />
      </VStack>
    );
  }

  if (!summary || !catalog) {
    return (
      <EmptyState
        headingLevel={2}
        title={t("This type is not published in this workspace.")}
        description={typeName}
        actions={<Button label={t("Object types")} variant="primary" href={backHref} />}
      />
    );
  }

  const EntityIcon = iconOf(summary.icon, CubeIcon);
  const managedBy = objectDef?.managedBy ?? "";
  const sourceKind =
    objectDef?.source === "code" || managedBy === "platform"
      ? t("Platform definition")
      : managedBy
        ? `${t("Package definition")} · ${managedBy}`
        : t("Workspace definition");
  const requiredCount = summary.entity.fields.filter((f) => f.required).length;
  const lifecycle = summary.entity.lifecycle;
  const totalRelations = summary.incoming.length + summary.outgoing.length + (summary.entity.sets?.length ?? 0);
  const totalGovernance = constraintRows.length + (summary.entity.ledger?.balances.length ?? 0);
  const liveRecordsHref = recordHref(summary.type);
  const openObjectType = (targetType: string) => void navigate(`${backHref}/${encodeURIComponent(targetType)}`);

  return (
    <Layout
      height="fill"
      padding={0}
      xstyle={styles.surface}
      header={
        <LayoutHeader label={summary.title}>
          <Section variant="transparent" padding={gutter} paddingBlockStart={3} paddingBlockEnd={3}>
            <VStack gap={3}>
              <PageTitle
                title={summary.title}
                back={{ href: backHref, label: t("Object types") }}
                actions={
                  <HStack gap={2} vAlign="center" wrap="wrap">
                    {draftResource?.draft && (
                      <Button label={t("Edit draft")} variant="secondary" icon={<Icon icon={PencilSquareIcon} size="sm" />} href={`${backHref}/${encodeURIComponent(draftResource.draft)}`} />
                    )}
                    {described && actionList && <ObjectGovernanceButton described={described} catalog={actionList} />}
                    <Button label={t("Focus lineage")} variant="secondary" icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />} href={`/ontology/er-graph?mode=focus&focus=${encodeURIComponent(summary.type)}`} />
                    {!summary.type.startsWith("build.") && (
                      <Button label={t("Open records")} variant="primary" icon={<Icon icon={ArrowTopRightOnSquareIcon} size="sm" />} href={liveRecordsHref} />
                    )}
                  </HStack>
                }
              >
                <HStack gap={2} vAlign="center" wrap="wrap">
                  <HStack hAlign="center" vAlign="center" xstyle={[styles.iconTile, hueTileStyles[summary.hue]]}>
                    <Icon icon={EntityIcon} size="md" />
                  </HStack>
                  <Code color="secondary">{summary.type}</Code>
                  <Badge variant={summary.hue} label={summary.domainTitle} />
                  <Badge variant="neutral" label={sourceKind} />
                  <Token size="sm" color="gray" label={`${t("Display field")}: ${summary.pkFieldTitle} (${summary.pkFieldName})`} />
                  {summary.entity.ledger && <Badge variant="success" label={t("Conserved ledger")} />}
                  {summary.entity.extends && <Badge variant="purple" label={`${t("Extends")} ${summary.entity.extends}`} />}
                  {summary.entity.naming && <Token size="sm" color="gray" label={summary.entity.naming} />}
                </HStack>
              </PageTitle>

              {summary.entity.description && <Text type="supporting" color="secondary">{t(summary.entity.description)}</Text>}

              <HStack gap={3} xstyle={styles.kpiGrid}>
                <SummaryMetric label={t("Fields")} value={summary.entity.fields.length} hint={`${requiredCount} ${t("Required")} · ${summary.fkRows.length} ${t("References")}`} />
                <SummaryMetric label={t("Topology")} value={totalRelations} hint={`${t("Referenced by")} ${summary.incoming.length} · ${t("References")} ${summary.outgoing.length} · ${t("Child sets")} ${summary.entity.sets?.length ?? 0}`} />
                <SummaryMetric label={t("Lifecycle & actions")} value={actionsForObject.length} hint={lifecycle ? `${lifecycle.states.length} ${t("States")} · ${lifecycle.transitions.length} ${t("Transitions")}` : `${actionsForObject.length} ${t("Actions")}`} />
                <SummaryMetric label={t("Constraints & ledger")} value={totalGovernance} hint={summary.entity.ledger ? t("Conserved ledger") : `${constraintRows.length} ${t("Integrity constraints")}`} />
              </HStack>

              <TabList value={tab} onChange={(next) => setTab(next as DefinitionTab)} size="md" hasDivider>
                <Tab value="fields" label={`${t("Fields")} (${summary.entity.fields.length})`} />
                <Tab value="relations" label={`${t("Topology")} (${totalRelations})`} />
                <Tab value="kinetic" label={`${t("Lifecycle & actions")} (${actionsForObject.length})`} />
                <Tab value="governance" label={`${t("Constraints & ledger")} (${totalGovernance})`} />
              </TabList>
            </VStack>
          </Section>
        </LayoutHeader>
      }
      content={
        <LayoutContent role="main" padding={0} label={summary.title}>
          <VStack paddingInline={gutter} paddingBlockEnd={gutter} gap={4}>
            {tab === "fields" && (
              <Card padding={0}>
                <Table data={fieldRows} columns={fieldColumns} idKey="key" density="compact" dividers="rows" textOverflow="truncate" />
              </Card>
            )}

            {tab === "relations" && (
              <VStack gap={4}>
                {summary.outgoing.length > 0 && (
                  <VStack gap={2}>
                    <Heading level={4}>{`${t("Outbound references (Foreign keys)")} (${summary.outgoing.length})`}</Heading>
                    <HStack gap={2} xstyle={styles.relGrid}>
                      {summary.outgoing.map((rel) => {
                        const dst = catalog.entitiesByType.get(rel.target);
                        return (
                          <ClickableCard key={rel.id} label={`${rel.fieldTitle} → ${dst?.title ?? rel.target}`} padding={3} onClick={() => openObjectType(rel.target)}>
                            <HStack justify="between" vAlign="center" gap={2}>
                              <StackItem size="fill" xstyle={styles.minZero}>
                                <VStack gap={0.5}>
                                  <HStack gap={1.5} vAlign="center">
                                    <Icon icon={LinkIcon} size="xsm" color="accent" />
                                    <Text weight="medium" maxLines={1}>{dst?.title ?? rel.target}</Text>
                                  </HStack>
                                  <Text type="supporting" color="secondary" maxLines={1}>{`${rel.fieldTitle} (${rel.fieldName})`}</Text>
                                </VStack>
                              </StackItem>
                              <VStack gap={0.5} hAlign="end">
                                <Badge variant={rel.kind === "extends" ? "purple" : rel.required ? "info" : "neutral"} label={rel.cardinality} />
                                {dst && <Text type="supporting" color="secondary" maxLines={1}>{dst.domainTitle}</Text>}
                              </VStack>
                            </HStack>
                          </ClickableCard>
                        );
                      })}
                    </HStack>
                  </VStack>
                )}

                {summary.incoming.length > 0 && (
                  <VStack gap={2}>
                    <Heading level={4}>{`${t("Inbound references (Used by)")} (${summary.incoming.length})`}</Heading>
                    <HStack gap={2} xstyle={styles.relGrid}>
                      {summary.incoming.map((rel) => {
                        const src = catalog.entitiesByType.get(rel.source);
                        return (
                          <ClickableCard key={rel.id} label={`${src?.title ?? rel.source} → ${rel.fieldTitle}`} padding={3} onClick={() => openObjectType(rel.source)}>
                            <HStack justify="between" vAlign="center" gap={2}>
                              <StackItem size="fill" xstyle={styles.minZero}>
                                <VStack gap={0.5}>
                                  <HStack gap={1.5} vAlign="center">
                                    <DotMark dot={src?.hue ?? "blue"} label={src?.title ?? rel.source} decorative />
                                    <Text weight="medium" maxLines={1}>{src?.title ?? rel.source}</Text>
                                  </HStack>
                                  <Text type="supporting" color="secondary" maxLines={1}>{`${t("Via")} ${rel.fieldTitle} (${rel.fieldName})`}</Text>
                                </VStack>
                              </StackItem>
                              <VStack gap={0.5} hAlign="end">
                                <Badge variant={rel.kind === "composition" ? "info" : "neutral"} label={rel.cardinality} />
                                {src && <Text type="supporting" color="secondary" maxLines={1}>{src.domainTitle}</Text>}
                              </VStack>
                            </HStack>
                          </ClickableCard>
                        );
                      })}
                    </HStack>
                  </VStack>
                )}

                {(summary.entity.sets?.length ?? 0) > 0 && (
                  <VStack gap={2}>
                    <Heading level={4}>{`${t("Aggregated record sets")} (${summary.entity.sets!.length})`}</Heading>
                    <HStack gap={2} xstyle={styles.relGrid}>
                      {(summary.entity.sets ?? []).map((set) => {
                        const child = catalog.entitiesByType.get(set.object);
                        const ratioLabel = "1:N";
                        return (
                          <ClickableCard key={set.name} label={`${set.name} → ${child?.title ?? set.object}`} padding={3} onClick={() => openObjectType(set.object)}>
                            <HStack justify="between" vAlign="center" gap={2}>
                              <VStack gap={0.5} xstyle={styles.minZero}>
                                <Text weight="medium" maxLines={1}>{child?.title ?? set.object}</Text>
                                <Text type="supporting" color="secondary" maxLines={1}>{`${set.name} · ${set.from}`}</Text>
                              </VStack>
                              <Badge variant="info" label={ratioLabel} />
                            </HStack>
                          </ClickableCard>
                        );
                      })}
                    </HStack>
                  </VStack>
                )}

                {summary.selfRefs.length > 0 && (
                  <VStack gap={1.5}>
                    <Heading level={4}>{t("Self-referential hierarchy")}</Heading>
                    <HStack gap={1.5} wrap="wrap">
                      {summary.selfRefs.map((sr) => (
                        <Token key={sr.name} size="sm" color="blue" label={`${sr.title} (${sr.name})`} />
                      ))}
                    </HStack>
                  </VStack>
                )}

                {totalRelations === 0 && summary.selfRefs.length === 0 && (
                  <EmptyState isCompact headingLevel={3} title={t("Standalone object with no foreign-key links.")} />
                )}
              </VStack>
            )}

            {tab === "kinetic" && (
              <VStack gap={4}>
                {lifecycle && lifecycle.states.length > 0 && (
                  <Card padding={4}>
                    <VStack gap={3}>
                      <HStack justify="between" vAlign="center">
                        <Heading level={4}>{t("Lifecycle state machine")}</Heading>
                        <Code color="secondary">{lifecycle.field}</Code>
                      </HStack>
                      <HStack gap={1.5} wrap="wrap">
                        {lifecycle.states.map((st, idx) => {
                          const dot = resolveSemanticDot(st.name, st.tone, undefined, idx) ?? "neutral";
                          const stateTitle = st.title ? t(st.title) : st.name;
                          return (
                            <Token
                              key={st.name}
                              size="sm"
                              color={st.name === lifecycle.initial ? "blue" : "default"}
                              icon={<DotMark dot={dot} label={stateTitle} decorative />}
                              label={st.name === lifecycle.initial ? `${stateTitle} (${t("Initial")})` : stateTitle}
                            />
                          );
                        })}
                      </HStack>
                      {transitionRows.length > 0 && (
                        <VStack gap={1.5}>
                          <Text type="supporting" weight="semibold" color="secondary">{t("State transitions")}</Text>
                          <Table data={transitionRows} columns={transitionColumns} idKey="key" density="compact" dividers="rows" textOverflow="truncate" />
                        </VStack>
                      )}
                    </VStack>
                  </Card>
                )}

                <VStack gap={2}>
                  <Heading level={4}>{`${t("Governed business actions")} (${actionsForObject.length})`}</Heading>
                  {actionsForObject.length === 0 ? (
                    <EmptyState isCompact headingLevel={3} title={t("No direct business actions declared on this object.")} />
                  ) : (
                    <HStack gap={2} xstyle={styles.relGrid}>
                      {actionsForObject.map((act) => (
                        <Card key={act.schema} padding={3}>
                          <VStack gap={1.5}>
                            <HStack justify="between" vAlign="center" gap={2}>
                              <HStack gap={1.5} vAlign="center" xstyle={styles.minZero}>
                                <Icon icon={SparklesIcon} size="xsm" color="accent" />
                                <Text weight="semibold" maxLines={1}>{act.title ? t(act.title) : act.schema}</Text>
                              </HStack>
                              {(act.needsApproval || act.ask) && <Badge variant="warning" label={t("Approvals")} />}
                            </HStack>
                            <Code color="secondary">{act.schema}</Code>
                            {act.description && <Text type="supporting" color="secondary">{t(act.description)}</Text>}
                            {act.payload.length > 0 && (
                              <Text type="supporting" color="secondary" maxLines={2}>
                                {`${t("Input parameters")}: ${act.payload.map((p) => (p.label ? t(p.label) : p.name)).join(", ")}`}
                              </Text>
                            )}
                            {(act.uses?.length ?? 0) > 0 && (
                              <HStack gap={1} wrap="wrap">
                                {(act.uses ?? []).map((proto) => (
                                  <Token key={proto} size="sm" color="purple" label={proto} />
                                ))}
                              </HStack>
                            )}
                          </VStack>
                        </Card>
                      ))}
                    </HStack>
                  )}
                </VStack>
              </VStack>
            )}

            {tab === "governance" && (
              <VStack gap={4}>
                {summary.entity.ledger && (
                  <VStack gap={2}>
                    <Heading level={4}>{t("Conservation ledger balances")}</Heading>
                    <HStack gap={2} xstyle={styles.relGrid}>
                      {summary.entity.ledger.balances.map((bal) => (
                        <Card key={bal.name} padding={3}>
                          <VStack gap={1}>
                            <Code color="secondary">{bal.name}</Code>
                            <Text type="supporting" color="secondary">{`${t("Keys")}: ${bal.keys.join(", ")}`}</Text>
                            <Text type="supporting" color="secondary">{`${t("Measures")}: ${bal.measures.join(", ")}`}</Text>
                          </VStack>
                        </Card>
                      ))}
                    </HStack>
                  </VStack>
                )}

                {constraintRows.length > 0 && (
                  <VStack gap={2}>
                    <Heading level={4}>{`${t("Integrity constraints")} (${constraintRows.length})`}</Heading>
                    <Card padding={0}>
                      <Table data={constraintRows} columns={constraintColumns} idKey="key" density="compact" dividers="rows" textOverflow="truncate" />
                    </Card>
                  </VStack>
                )}

                {!summary.entity.ledger && constraintRows.length === 0 && (
                  <EmptyState isCompact headingLevel={3} title={t("No constraints declared on this object.")} />
                )}
              </VStack>
            )}
          </VStack>
        </LayoutContent>
      }
    />
  );
}
