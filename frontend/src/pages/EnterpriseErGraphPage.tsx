import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { lazy, Suspense, useMemo, useState } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { navigate } from "../router";
import type { FlowEdge, FlowNode } from "./FlowCanvas";
import { PageTitle, useGutter } from "./frame";

const FlowCanvas = lazy(() => import("./FlowCanvas"));

export function EnterpriseErGraphPage() {
  const gutter = useGutter();
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const metamodel = useRead<{ domains?: { name?: string; title?: string }[]; contracts?: { name?: string }[] }>("/v1/enterprise-metamodel");
  const [domain, setDomain] = useState("all");
  const [query, setQuery] = useState("");

  const namespaces = useMemo(() => {
    if (entities.status !== "ready") return [];
    const set = new Set<string>();
    for (const ent of entities.data) {
      const ns = ent.type.includes(".") ? ent.type.split(".")[0] : "core";
      set.add(ns);
    }
    return [...set].sort();
  }, [entities]);

  const { nodes, edges } = useMemo(() => {
    if (entities.status !== "ready") return { nodes: [] as FlowNode[], edges: [] as FlowEdge[] };
    const q = query.trim().toLowerCase();
    const chosen = entities.data.filter((ent) => {
      const ns = ent.type.includes(".") ? ent.type.split(".")[0] : "core";
      if (domain !== "all" && ns !== domain) return false;
      if (q && !ent.type.toLowerCase().includes(q) && !(ent.title ?? "").toLowerCase().includes(q)) return false;
      return true;
    }).slice(0, 64);

    const visibleIds = new Set(chosen.map((ent) => ent.type));
    const outNodes: FlowNode[] = chosen.map((ent) => {
      const ns = ent.type.includes(".") ? ent.type.split(".")[0] : "core";
      const refCount = ent.fields.filter((f) => Boolean(f.ref)).length;
      return {
        id: ent.type,
        kind: ns,
        title: ent.title || ent.type,
        subtitle: `${ent.type} · ${ent.fields.length} ${t("Fields")}${refCount ? ` · ${refCount} ${t("Links")}` : ""}`,
        href: `/ontology/objects/${encodeURIComponent(ent.type)}`,
      };
    });

    const outEdges: FlowEdge[] = [];
    for (const ent of chosen) {
      for (const field of ent.fields) {
        if (field.ref && visibleIds.has(field.ref) && field.ref !== ent.type) {
          outEdges.push({
            id: `${ent.type}:${field.name}->${field.ref}`,
            from: ent.type,
            to: field.ref,
          });
        }
      }
    }
    return { nodes: outNodes, edges: outEdges };
  }, [entities, domain, query]);

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <VStack gap={3}>
            <PageTitle title={t("Enterprise ontology map")}>
              <Text type="body" color="secondary">
                {t("Visual entity-relationship topology across all business domains, shared interfaces and reference links.")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center" wrap="wrap">
              <Selector
                label={t("Domain")}
                isLabelHidden
                value={domain}
                onChange={setDomain}
                options={[
                  { value: "all", label: t("All domains") },
                  ...namespaces.map((ns) => ({ value: ns, label: ns })),
                ]}
              />
              <TextInput label={t("Search")} isLabelHidden value={query} onChange={setQuery} placeholder={t("Filter object types…")} />
              <Token label={`${nodes.length} ${t("Object types")}`} color="blue" size="sm" />
              <Token label={`${edges.length} ${t("Relationships")}`} color="purple" size="sm" />
              {metamodel.status === "ready" && (metamodel.data.contracts?.length ?? 0) > 0 && (
                <Token label={`${metamodel.data.contracts?.length ?? 0} ${t("Capability contracts")}`} color="green" size="sm" />
              )}
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {entities.status === "loading" && <Skeleton height={460} />}
          {entities.status === "ready" && nodes.length === 0 && (
            <EmptyState headingLevel={2} title={t("No matching object types")} description={t("Choose another domain or clear your search filter.")} />
          )}
          {entities.status === "ready" && nodes.length > 0 && (
            <VStack height="100%" minHeight={520}>
              <Suspense fallback={<Skeleton height={480} />}>
                <FlowCanvas
                  label={t("Enterprise ontology map")}
                  nodes={nodes}
                  edges={edges}
                  onSelect={(id) => void navigate(`/ontology/objects/${encodeURIComponent(id)}`)}
                />
              </Suspense>
            </VStack>
          )}
        </LayoutContent>
      }
    />
  );
}
