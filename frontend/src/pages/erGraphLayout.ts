import ELK from "elkjs/lib/elk.bundled.js";
import { t } from "../i18n";
import {
  ER_ATTR_ROW_HEIGHT,
  ER_DOMAIN_WIDTH,
  ER_ENTITY_WIDTH,
  ER_EXPAND_ROW_HEIGHT,
  ER_FK_ROW_HEIGHT,
  ER_FOOTER_HEIGHT,
  ER_HEADER_HEIGHT,
  ER_PK_ROW_HEIGHT,
  ER_SECTION_DIVIDER,
  matchesEntityQuery,
  type ErCatalog,
  type ErDensity,
  type ErDirection,
  type ErDomainSummary,
  type ErEntitySummary,
  type ErFieldRow,
  type ErRelationKind,
  type ErViewMode,
} from "./erGraphModel";

export type ErPlacedEntityData = {
  summary: ErEntitySummary;
  externalAnchor: boolean;
  focal: boolean;
  expanded: boolean;
  visibleFkRows: ErFieldRow[];
  visibleAttrRows: ErFieldRow[];
  hiddenAttrCount: number;
  matchedQuery: boolean;
  selected: boolean;
  highlighted: boolean;
  dimmed: boolean;
  direction: ErDirection;
  onToggleExpand: (entityType: string) => void;
  onFocusEntity: (entityType: string) => void;
};

export type ErPlacedDomainData = {
  domain: ErDomainSummary;
  hubSummaries: ErEntitySummary[];
  selected: boolean;
  highlighted: boolean;
  dimmed: boolean;
  matchedCount: number;
  direction: ErDirection;
  onEnterDomain: (domainId: string) => void;
  onFocusEntity: (entityType: string) => void;
};

export type ErCanvasNodeSpec =
  | {
      id: string;
      kind: "entity";
      width: number;
      height: number;
      portIds: ReadonlySet<string>;
      summary: ErEntitySummary;
      externalAnchor: boolean;
      focal: boolean;
      expanded: boolean;
      visibleFkRows: ErFieldRow[];
      visibleAttrRows: ErFieldRow[];
      hiddenAttrCount: number;
      matchedQuery: boolean;
    }
  | {
      id: string;
      kind: "domain";
      width: number;
      height: number;
      portIds: ReadonlySet<string>;
      domain: ErDomainSummary;
      hubSummaries: ErEntitySummary[];
      matchedCount: number;
    };

export type ErCanvasEdgeSpec = {
  id: string;
  source: string;
  target: string;
  sourceHandle: string;
  targetHandle: string;
  kind: ErRelationKind | "domain_bundle";
  cardinality: string;
  label: string;
  sublabel?: string;
  weight: number;
  crossDomain: boolean;
};

function buildEntityNodeSpec(
  summary: ErEntitySummary,
  options: {
    density: ErDensity;
    expanded: boolean;
    externalAnchor: boolean;
    focal: boolean;
    matchedQuery: boolean;
    visibleEntitySet: ReadonlySet<string>;
  },
): ErCanvasNodeSpec {
  const { density, expanded, externalAnchor, focal, matchedQuery, visibleEntitySet } = options;
  const isDenseCanvas = visibleEntitySet.size >= 26;
  const connectedFks = summary.fkRows.filter((fk) => fk.refTarget && visibleEntitySet.has(fk.refTarget));
  const otherFks = summary.fkRows.filter((fk) => !fk.refTarget || !visibleEntitySet.has(fk.refTarget));

  const fkCap = externalAnchor
    ? 0
    : expanded || focal || density === "all"
      ? summary.fkRows.length
      : density === "compact"
        ? Math.min(connectedFks.length, 2)
        : isDenseCanvas
          ? Math.min(Math.max(connectedFks.length, 2), 4)
          : Math.max(connectedFks.length, 5);

  const visibleFkRows = [...connectedFks, ...otherFks].slice(0, fkCap);
  const attrBudget = externalAnchor
    ? 0
    : expanded || focal || density === "all"
      ? Math.min(summary.attributeRows.length, 18)
      : density === "compact"
        ? 0
        : isDenseCanvas
          ? 2
          : 4;

  const visibleAttrRows = summary.attributeRows.slice(0, attrBudget);
  const hiddenFkCount = Math.max(0, summary.fkRows.length - visibleFkRows.length);
  const hiddenAttrCount = Math.max(0, summary.attributeRows.length - visibleAttrRows.length) + hiddenFkCount;
  const showExpandRow = !externalAnchor && (hiddenAttrCount > 0 || (expanded && summary.attributeRows.length > 4));
  const showFooter = !externalAnchor;

  let cursorY = ER_HEADER_HEIGHT + ER_SECTION_DIVIDER + ER_PK_ROW_HEIGHT;
  const portIds = new Set<string>(["__pk", "__out"]);

  if (visibleFkRows.length > 0) {
    cursorY += ER_SECTION_DIVIDER + visibleFkRows.length * ER_FK_ROW_HEIGHT;
    for (const fk of visibleFkRows) portIds.add(`fk:${fk.name}`);
  }
  if (visibleAttrRows.length > 0) {
    cursorY += ER_SECTION_DIVIDER + visibleAttrRows.length * ER_ATTR_ROW_HEIGHT;
  }
  if (showExpandRow) cursorY += ER_EXPAND_ROW_HEIGHT;
  if (showFooter) cursorY += ER_SECTION_DIVIDER + ER_FOOTER_HEIGHT;
  else cursorY += 8;

  return {
    id: summary.type,
    kind: "entity",
    width: ER_ENTITY_WIDTH,
    height: Math.max(externalAnchor ? 94 : 124, cursorY),
    portIds,
    summary,
    externalAnchor,
    focal,
    expanded,
    visibleFkRows,
    visibleAttrRows,
    hiddenAttrCount,
    matchedQuery,
  };
}

const DOMAIN_PORT_SET: ReadonlySet<string> = new Set(["in", "out"]);

export function buildGraphProjection(
  catalog: ErCatalog,
  params: {
    mode: ErViewMode;
    domain: string;
    focusType: string;
    hops: 1 | 2;
    query: string;
    density: ErDensity;
    showAnchors: boolean;
    expandedIds: ReadonlySet<string>;
    direction: ErDirection;
  },
): { nodes: ErCanvasNodeSpec[]; edges: ErCanvasEdgeSpec[]; effectiveMode: ErViewMode } {
  const { mode, domain, focusType, hops, query, density, showAnchors, expandedIds } = params;
  const trimmedQuery = query.trim();

  const effectiveMode: ErViewMode =
    mode === "focus" && catalog.entitiesByType.has(focusType)
      ? "focus"
      : domain !== "all" || trimmedQuery.length > 0 || mode === "domain"
        ? "domain"
        : "galaxy";

  if (effectiveMode === "galaxy") {
    const domainNodes: ErCanvasNodeSpec[] = catalog.domains.map((dom) => {
      const hubSummaries = dom.hubTypes
        .map((id) => catalog.entitiesByType.get(id))
        .filter((x): x is ErEntitySummary => Boolean(x));
      const height = 64 + Math.max(1, hubSummaries.length) * 28 + 44;
      return {
        id: `domain:${dom.id}`,
        kind: "domain",
        width: ER_DOMAIN_WIDTH,
        height,
        portIds: DOMAIN_PORT_SET,
        domain: dom,
        hubSummaries,
        matchedCount: dom.entityTypes.length,
      };
    });

    const visibleDomainIds = new Set(catalog.domains.map((d) => d.id));
    const bundleEdges: ErCanvasEdgeSpec[] = catalog.domainBundles
      .filter((b) => visibleDomainIds.has(b.sourceDomain) && visibleDomainIds.has(b.targetDomain))
      .filter((b) => b.count >= (catalog.domains.length > 14 ? 2 : 1))
      .slice(0, 64)
      .map((b) => ({
        id: b.id,
        source: `domain:${b.sourceDomain}`,
        target: `domain:${b.targetDomain}`,
        sourceHandle: "out",
        targetHandle: "in",
        kind: "domain_bundle",
        cardinality: `${b.count}`,
        label: t("{count} links").replace("{count}", String(b.count)),
        sublabel: b.sampleFields.join(" · "),
        weight: b.count,
        crossDomain: true,
      }));

    return { nodes: domainNodes, edges: bundleEdges, effectiveMode };
  }

  const primaryIds = new Set<string>();
  const anchorIds = new Set<string>();

  if (effectiveMode === "focus") {
    const focalDomain = catalog.entitiesByType.get(focusType)?.domainId ?? "";
    primaryIds.add(focusType);
    const frontier = new Set<string>([focusType]);
    for (let step = 0; step < hops; step += 1) {
      const candidatesSecondHop: { id: string; score: number }[] = [];
      const nextFrontier = new Set<string>();
      for (const current of frontier) {
        const summary = catalog.entitiesByType.get(current);
        if (!summary) continue;
        const isExternalSuperHub =
          step > 0 && summary.domainId !== focalDomain && summary.incoming.length > 10;
        for (const rel of summary.outgoing) {
          if (primaryIds.has(rel.target)) continue;
          if (step === 0) {
            primaryIds.add(rel.target);
            nextFrontier.add(rel.target);
          } else {
            const dst = catalog.entitiesByType.get(rel.target);
            const sameDom = dst?.domainId === focalDomain ? 20 : 0;
            candidatesSecondHop.push({ id: rel.target, score: sameDom + (rel.kind === "composition" ? 10 : 4) });
          }
        }
        if (!isExternalSuperHub) {
          for (const rel of summary.incoming) {
            if (primaryIds.has(rel.source)) continue;
            if (step === 0) {
              primaryIds.add(rel.source);
              nextFrontier.add(rel.source);
            } else {
              const src = catalog.entitiesByType.get(rel.source);
              const sameDom = src?.domainId === focalDomain ? 20 : 0;
              candidatesSecondHop.push({ id: rel.source, score: sameDom + (rel.kind === "composition" ? 12 : 3) });
            }
          }
        }
      }
      if (step > 0 && candidatesSecondHop.length > 0) {
        const bestById = new Map<string, number>();
        for (const c of candidatesSecondHop) {
          bestById.set(c.id, Math.max(bestById.get(c.id) ?? 0, c.score));
        }
        const budget = Math.max(0, 28 - primaryIds.size);
        for (const [cid] of [...bestById.entries()].sort((a, b) => b[1] - a[1]).slice(0, budget)) {
          primaryIds.add(cid);
          nextFrontier.add(cid);
        }
      }
      frontier.clear();
      for (const item of nextFrontier) frontier.add(item);
    }
  } else {
    const candidates = [...catalog.entitiesByType.values()]
      .filter((s) => (domain === "all" ? true : s.domainId === domain))
      .filter((s) => matchesEntityQuery(s, trimmedQuery))
      .sort((a, b) => b.centrality - a.centrality || a.title.localeCompare(b.title));

    const cap = domain === "all" && !trimmedQuery ? 48 : 96;
    for (const item of candidates.slice(0, cap)) primaryIds.add(item.type);

    if (showAnchors && domain !== "all") {
      const externalRefCounts = new Map<string, number>();
      for (const id of primaryIds) {
        const summary = catalog.entitiesByType.get(id);
        if (!summary) continue;
        for (const rel of summary.outgoing) {
          if (!primaryIds.has(rel.target)) {
            externalRefCounts.set(rel.target, (externalRefCounts.get(rel.target) ?? 0) + 1);
          }
        }
      }
      for (const [extId] of [...externalRefCounts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 10)) {
        anchorIds.add(extId);
      }
    }
  }

  const allVisibleIds = new Set<string>([...primaryIds, ...anchorIds]);
  const nodeSpecs: ErCanvasNodeSpec[] = [];
  const portLookup = new Map<string, ReadonlySet<string>>();

  for (const id of allVisibleIds) {
    const summary = catalog.entitiesByType.get(id);
    if (!summary) continue;
    const spec = buildEntityNodeSpec(summary, {
      density,
      expanded: expandedIds.has(id),
      externalAnchor: anchorIds.has(id) && !primaryIds.has(id),
      focal: effectiveMode === "focus" && id === focusType,
      matchedQuery: Boolean(trimmedQuery) && matchesEntityQuery(summary, trimmedQuery),
      visibleEntitySet: allVisibleIds,
    });
    nodeSpecs.push(spec);
    portLookup.set(spec.id, spec.portIds);
  }

  const edgeSpecs: ErCanvasEdgeSpec[] = [];
  for (const rel of catalog.relations) {
    if (!allVisibleIds.has(rel.source) || !allVisibleIds.has(rel.target)) continue;
    if (anchorIds.has(rel.source) && anchorIds.has(rel.target)) continue;
    const preferredHandle = `fk:${rel.fieldName}`;
    const hasFieldPort = Boolean(portLookup.get(rel.source)?.has(preferredHandle));
    edgeSpecs.push({
      id: rel.id,
      source: rel.source,
      target: rel.target,
      sourceHandle: hasFieldPort ? preferredHandle : "__out",
      targetHandle: "__pk",
      kind: rel.kind,
      cardinality: rel.cardinality,
      label: `${rel.fieldTitle} · ${rel.cardinality}`,
      weight: rel.kind === "composition" ? 3 : rel.required ? 2 : 1,
      crossDomain: rel.crossDomain,
    });
  }

  return { nodes: nodeSpecs, edges: edgeSpecs, effectiveMode };
}

const elk = new ELK();
const layoutCache = new Map<string, Map<string, { x: number; y: number }>>();

export function getCachedErLayout(signature: string): Map<string, { x: number; y: number }> | undefined {
  return layoutCache.get(signature);
}

export async function layoutErProjection(
  nodes: readonly ErCanvasNodeSpec[],
  edges: readonly ErCanvasEdgeSpec[],
  direction: ErDirection,
  signature?: string,
): Promise<Map<string, { x: number; y: number }>> {
  if (nodes.length === 0) return new Map();
  if (signature && layoutCache.has(signature)) {
    return layoutCache.get(signature)!;
  }

  const isGalaxy = nodes[0]?.kind === "domain";
  const seenPairs = new Set<string>();
  const dedupedEdges: { id: string; sources: string[]; targets: string[] }[] = [];
  for (const edge of edges) {
    const pairKey = `${edge.source}>${edge.target}`;
    if (seenPairs.has(pairKey)) continue;
    seenPairs.add(pairKey);
    dedupedEdges.push({ id: edge.id, sources: [edge.source], targets: [edge.target] });
  }

  const graph = await elk.layout({
    id: "er-root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": direction,
      "elk.layered.spacing.nodeNodeBetweenLayers": isGalaxy ? "92" : "96",
      "elk.spacing.nodeNode": isGalaxy ? "32" : "30",
      "elk.layered.nodePlacement.strategy": "BRANDES_KOEPF",
      "elk.layered.crossingMinimization.strategy": "LAYER_SWEEP",
      "elk.separateConnectedComponents": "true",
      "elk.spacing.componentComponent": "56",
      "elk.aspectRatio": "1.65",
    },
    children: nodes.map((node) => ({
      id: node.id,
      width: node.width,
      height: node.height,
    })),
    edges: dedupedEdges,
  });

  const result = new Map((graph.children ?? []).map((child) => [child.id, { x: child.x ?? 0, y: child.y ?? 0 }]));
  if (signature) {
    if (layoutCache.size >= 32) {
      const oldest = layoutCache.keys().next().value;
      if (oldest) layoutCache.delete(oldest);
    }
    layoutCache.set(signature, result);
  }
  return result;
}
