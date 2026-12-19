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
      ports: { id: string; side: "WEST" | "EAST" | "NORTH" | "SOUTH"; x: number; y: number }[];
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
      ports: { id: string; side: "WEST" | "EAST" | "NORTH" | "SOUTH"; x: number; y: number }[];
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
  sourcePortId: string;
  targetPortId: string;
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
    direction: ErDirection;
  },
): ErCanvasNodeSpec {
  const { density, expanded, externalAnchor, focal, matchedQuery, visibleEntitySet, direction } = options;
  const connectedFks = summary.fkRows.filter((fk) => fk.refTarget && visibleEntitySet.has(fk.refTarget));
  const otherFks = summary.fkRows.filter((fk) => !fk.refTarget || !visibleEntitySet.has(fk.refTarget));

  const fkCap = externalAnchor
    ? 0
    : expanded || focal || density === "all"
      ? summary.fkRows.length
      : density === "compact"
        ? Math.max(connectedFks.length, 2)
        : Math.max(connectedFks.length, 5);

  const visibleFkRows = [...connectedFks, ...otherFks].slice(0, fkCap);
  const attrBudget = externalAnchor
    ? 0
    : expanded || focal || density === "all"
      ? Math.min(summary.attributeRows.length, 18)
      : density === "compact"
        ? 0
        : 4;

  const visibleAttrRows = summary.attributeRows.slice(0, attrBudget);
  const hiddenFkCount = Math.max(0, summary.fkRows.length - visibleFkRows.length);
  const hiddenAttrCount = Math.max(0, summary.attributeRows.length - visibleAttrRows.length) + hiddenFkCount;
  const showExpandRow = !externalAnchor && (hiddenAttrCount > 0 || (expanded && summary.attributeRows.length > 4));
  const showFooter = !externalAnchor;

  let cursorY = ER_HEADER_HEIGHT + ER_SECTION_DIVIDER;
  const pkCenterY = cursorY + ER_PK_ROW_HEIGHT / 2;
  cursorY += ER_PK_ROW_HEIGHT;

  const ports: ErCanvasNodeSpec["ports"] = [];
  if (direction === "RIGHT") {
    ports.push({ id: `${summary.type}::__pk`, side: "WEST", x: 0, y: Math.round(pkCenterY) });
  } else {
    ports.push({ id: `${summary.type}::__pk`, side: "NORTH", x: Math.round(ER_ENTITY_WIDTH / 2), y: 0 });
  }

  if (visibleFkRows.length > 0) {
    cursorY += ER_SECTION_DIVIDER;
    visibleFkRows.forEach((fk, idx) => {
      const rowCenterY = cursorY + ER_FK_ROW_HEIGHT / 2;
      cursorY += ER_FK_ROW_HEIGHT;
      if (direction === "RIGHT") {
        ports.push({
          id: `${summary.type}::fk:${fk.name}`,
          side: "EAST",
          x: ER_ENTITY_WIDTH,
          y: Math.round(rowCenterY),
        });
      } else {
        const spread = Math.round(((idx + 1) / (visibleFkRows.length + 1)) * ER_ENTITY_WIDTH);
        ports.push({ id: `${summary.type}::fk:${fk.name}`, side: "SOUTH", x: spread, y: 0 });
      }
    });
  }

  if (visibleAttrRows.length > 0) {
    cursorY += ER_SECTION_DIVIDER + visibleAttrRows.length * ER_ATTR_ROW_HEIGHT;
  }
  if (showExpandRow) cursorY += ER_EXPAND_ROW_HEIGHT;
  if (showFooter) cursorY += ER_SECTION_DIVIDER + ER_FOOTER_HEIGHT;
  else cursorY += 8;

  const totalHeight = Math.max(externalAnchor ? 94 : 124, cursorY);
  if (direction === "DOWN") {
    for (const p of ports) {
      if (p.side === "SOUTH") p.y = totalHeight;
    }
  }
  ports.push({
    id: `${summary.type}::__out`,
    side: direction === "RIGHT" ? "EAST" : "SOUTH",
    x: direction === "RIGHT" ? ER_ENTITY_WIDTH : Math.round(ER_ENTITY_WIDTH / 2),
    y: direction === "RIGHT" ? Math.round(pkCenterY) : totalHeight,
  });

  return {
    id: summary.type,
    kind: "entity",
    width: ER_ENTITY_WIDTH,
    height: totalHeight,
    ports,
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
  const { mode, domain, focusType, hops, query, density, showAnchors, expandedIds, direction } = params;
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
        ports: [
          {
            id: `domain:${dom.id}::in`,
            side: direction === "RIGHT" ? "WEST" : "NORTH",
            x: direction === "RIGHT" ? 0 : Math.round(ER_DOMAIN_WIDTH / 2),
            y: direction === "RIGHT" ? 36 : 0,
          },
          {
            id: `domain:${dom.id}::out`,
            side: direction === "RIGHT" ? "EAST" : "SOUTH",
            x: direction === "RIGHT" ? ER_DOMAIN_WIDTH : Math.round(ER_DOMAIN_WIDTH / 2),
            y: direction === "RIGHT" ? 36 : height,
          },
        ],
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
        sourcePortId: `domain:${b.sourceDomain}::out`,
        targetPortId: `domain:${b.targetDomain}::in`,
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

  for (const id of allVisibleIds) {
    const summary = catalog.entitiesByType.get(id);
    if (!summary) continue;
    nodeSpecs.push(
      buildEntityNodeSpec(summary, {
        density,
        expanded: expandedIds.has(id),
        externalAnchor: anchorIds.has(id) && !primaryIds.has(id),
        focal: effectiveMode === "focus" && id === focusType,
        matchedQuery: Boolean(trimmedQuery) && matchesEntityQuery(summary, trimmedQuery),
        visibleEntitySet: allVisibleIds,
        direction,
      }),
    );
  }

  const portLookup = new Map<string, Set<string>>();
  for (const spec of nodeSpecs) portLookup.set(spec.id, new Set(spec.ports.map((p) => p.id)));

  const edgeSpecs: ErCanvasEdgeSpec[] = [];
  for (const rel of catalog.relations) {
    if (!allVisibleIds.has(rel.source) || !allVisibleIds.has(rel.target)) continue;
    if (anchorIds.has(rel.source) && anchorIds.has(rel.target)) continue;
    const preferredPort = `${rel.source}::fk:${rel.fieldName}`;
    const hasFieldPort = Boolean(portLookup.get(rel.source)?.has(preferredPort));
    edgeSpecs.push({
      id: rel.id,
      source: rel.source,
      target: rel.target,
      sourceHandle: hasFieldPort ? `fk:${rel.fieldName}` : "__out",
      targetHandle: "__pk",
      sourcePortId: hasFieldPort ? preferredPort : `${rel.source}::__out`,
      targetPortId: `${rel.target}::__pk`,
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

export async function layoutErProjection(
  nodes: readonly ErCanvasNodeSpec[],
  edges: readonly ErCanvasEdgeSpec[],
  direction: ErDirection,
): Promise<Map<string, { x: number; y: number }>> {
  if (nodes.length === 0) return new Map();
  const isGalaxy = nodes[0]?.kind === "domain";
  const graph = await elk.layout({
    id: "er-root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": direction,
      "elk.edgeRouting": "ORTHOGONAL",
      "elk.layered.spacing.nodeNodeBetweenLayers": isGalaxy ? "96" : "104",
      "elk.spacing.nodeNode": isGalaxy ? "36" : "34",
      "elk.layered.spacing.edgeNodeBetweenLayers": "32",
      "elk.layered.spacing.edgeEdgeBetweenLayers": "18",
      "elk.layered.nodePlacement.strategy": "NETWORK_SIMPLEX",
      "elk.layered.crossingMinimization.strategy": "LAYER_SWEEP",
      "elk.layered.considerModelOrder.strategy": "NODES_AND_EDGES",
      "elk.separateConnectedComponents": "true",
      "elk.spacing.componentComponent": "64",
      "elk.aspectRatio": "1.65",
    },
    children: nodes.map((node) => ({
      id: node.id,
      width: node.width,
      height: node.height,
      properties: { "org.eclipse.elk.portConstraints": "FIXED_POS" },
      ports: node.ports.map((port) => ({
        id: port.id,
        x: port.x,
        y: port.y,
        width: 1,
        height: 1,
        properties: { "org.eclipse.elk.port.side": port.side },
      })),
    })),
    edges: edges.map((edge) => ({
      id: edge.id,
      sources: [edge.sourcePortId],
      targets: [edge.targetPortId],
    })),
  });

  return new Map((graph.children ?? []).map((child) => [child.id, { x: child.x ?? 0, y: child.y ?? 0 }]));
}
