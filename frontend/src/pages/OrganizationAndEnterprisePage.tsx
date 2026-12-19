import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { createElement, useState } from "react";
import { type Api, reread, useRead } from "../host";
import { t } from "../i18n";
import { ActionDialog } from "./ActionDialog";
import { useGutter } from "./frame";
import { UnitAccessPanel } from "./rebac/UnitAccessPanel";
import { treeList } from "./TreeList";

type Span = { from?: string; until?: string; periods?: Api.Period[] };
type Unit = { name: string; kind: string; own: number; people: number };

const current = (span: Span, today: string) =>
  (span.periods?.length ? span.periods : [span]).some((period) => (!period.from || period.from <= today) && (!period.until || today < period.until));

const OrgUnitsTree = treeList<Api.OrgSeed, Unit>({
  title: "Organization",
  about: "The organization's units in each structure, with the people who belong to each unit and everything below it.",
  read: "/v1/organization",
  views: (answer) => answer.structures.map((structure) => ({ value: structure.id, label: t(structure.name) })),
  nodes: (answer, structure) => {
    const today = new Date().toISOString().slice(0, 10);
    const members = new Map<string, Set<string>>();
    for (const membership of answer.memberships.filter((each) => current(each, today))) {
      members.set(membership.unit, (members.get(membership.unit) ?? new Set()).add(membership.party));
    }
    const edges = answer.edges.filter((edge) => edge.structure === structure && current(edge, today));
    return answer.units.filter((unit) => current(unit, today)).map((unit) => {
      const own = members.get(unit.id)?.size ?? 0;
      return { id: unit.id, parent: edges.find((edge) => edge.unit === unit.id)?.parent, row: { name: unit.name, kind: unit.kind, own, people: own } };
    });
  },
  rollup: (unit, children) => ({ ...unit, people: unit.own + children.reduce((total, child) => total + child.people, 0) }),
  columns: [
    { key: "name", header: "Unit", text: (unit) => unit.name },
    { key: "kind", header: "Kind", width: 140, text: (unit) => t(unit.kind) },
    { key: "people", header: "People", width: 110, kind: "number", text: (unit) => String(unit.people), value: (unit) => unit.people },
  ],
  detail: (unitId, answer) => createElement(UnitAccessPanel, { unitId, org: answer }),
});

type EnterpriseView = {
  elements?: { id: string; name?: string; title?: string; kind?: string; state?: string }[];
  relationships?: { id: string; from?: string; to?: string; kind?: string }[];
};

function EnterpriseLinksPanel() {
  const gutter = useGutter();
  const enterprise = useRead<EnterpriseView>("/v1/enterprise");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const [linking, setLinking] = useState(false);

  const linkAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "enterprise.tenant-link.save") : undefined;
  const elements = enterprise.status === "ready" ? (enterprise.data.elements ?? []) : [];
  const relationships = enterprise.status === "ready" ? (enterprise.data.relationships ?? []) : [];

  return (
    <VStack padding={gutter} gap={4}>
      <Card padding={4}>
        <VStack gap={3}>
          <HStack justify="between" vAlign="center">
            <VStack gap={0.5}>
              <Heading level={3}>{t("Enterprise architecture & tenant links")}</Heading>
              <Text type="supporting" color="secondary">
                {t("Cross-tenant subsidiary/partner links and UAF enterprise architecture elements.")}
              </Text>
            </VStack>
            {linkAction && (
              <Button label={t("Link workspace")} variant="primary" size="sm" onClick={() => setLinking(true)} />
            )}
          </HStack>
          {elements.length === 0 && relationships.length === 0 ? (
            <EmptyState
              isCompact
              headingLevel={4}
              title={t("No enterprise elements or linked tenants yet")}
              description={t("Connect sister workspaces or register enterprise architecture nodes to enable cross-tenant resolution.")}
            />
          ) : (
            <List hasDividers aria-label={t("Enterprise architecture & tenant links")}>
              {elements.map((el) => (
                <ListItem
                  key={el.id}
                  label={el.title || el.name || el.id}
                  description={el.kind || el.id}
                  endContent={<Token label={t(el.state || "active")} color="blue" size="sm" />}
                />
              ))}
            </List>
          )}
        </VStack>
      </Card>
      {linking && linkAction && (
        <ActionDialog
          action={linkAction}
          heading={t(linkAction.title)}
          confirm={t("Save")}
          id={`link-${crypto.randomUUID().slice(0, 8)}`}
          onClose={() => setLinking(false)}
          onDone={() => {
            setLinking(false);
            reread();
          }}
        />
      )}
    </VStack>
  );
}

export function OrganizationAndEnterprisePage() {
  const [tab, setTab] = useState<"org" | "enterprise">("org");
  const gutter = useGutter();
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "org" | "enterprise")}>
          <SegmentedControlItem value="org" label={t("Organization tree")} />
          <SegmentedControlItem value="enterprise" label={t("Enterprise & tenant links")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "org" ? <OrgUnitsTree /> : <EnterpriseLinksPanel />}
      </StackItem>
    </VStack>
  );
}
