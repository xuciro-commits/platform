import { Button } from "@astryxdesign/core/Button";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Stack, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars, shadowVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowLeftIcon,
  ArrowsPointingOutIcon,
  ArrowsRightLeftIcon,
  ArrowsUpDownIcon,
  MagnifyingGlassMinusIcon,
  MagnifyingGlassPlusIcon,
  MapIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import {
  Background,
  BackgroundVariant,
  MiniMap,
  Panel,
  ReactFlow,
  useReactFlow,
} from "@xyflow/react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { t } from "../i18n";
import { useIsDark } from "../shell/appearance";
import { buildEdgeMarker, erEdgeTypes, type ErFlowEdge } from "./ErGraphEdges";
import {
  getCachedErLayout,
  layoutErProjection,
  type ErCanvasEdgeSpec,
  type ErCanvasNodeSpec,
} from "./erGraphLayout";
import type { ErCatalog, ErDirection, ErViewMode } from "./erGraphModel";
import { erNodeTypes, type ErFlowNode } from "./ErGraphNodes";

const styles = stylex.create({
  flow: {
    width: "100%",
    height: "100%",
    "--xy-background-color": colorVars["--color-background-body"],
    "--xy-edge-stroke": colorVars["--color-border-emphasized"],
    "--xy-edge-stroke-selected": colorVars["--color-accent"],
  },
  floatingBar: {
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-surface"],
    boxShadow: shadowVars["--shadow-low"],
  },
  minimapBox: {
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-surface"],
    boxShadow: shadowVars["--shadow-low"],
    overflow: "hidden",
  },
  legendLineSolid: { width: 16, height: 2, backgroundColor: colorVars["--color-text-secondary"] },
  legendLineRef: { width: 16, height: 1.5, backgroundColor: colorVars["--color-border-emphasized"] },
  legendLineDashed: {
    width: 16,
    height: 1,
    backgroundColor: colorVars["--color-border-emphasized"],
    opacity: 0.48,
  },
  legendLineExtends: {
    width: 16,
    height: 0,
    borderTopWidth: 1.5,
    borderTopStyle: "dashed",
    borderTopColor: colorVars["--color-border-purple"],
  },
  legendAnchorBox: {
    width: 12,
    height: 8,
    borderWidth: 1,
    borderStyle: "dashed",
    borderColor: colorVars["--color-border-emphasized"],
    borderRadius: 2,
  },
});

const FIT_OPTIONS = { maxZoom: 1.02, padding: 0.14, duration: 180 };

export function ErCanvasViewport({
  catalog,
  nodeSpecs,
  edgeSpecs,
  effectiveMode,
  domain,
  focusType,
  direction,
  selectedId,
  showMinimap,
  onToggleDirection,
  onToggleMinimap,
  onSelectNode,
  onClearSelection,
  onEnterDomain,
  onFocusEntity,
  onBackToGalaxy,
  onBackToDomain,
  onToggleExpand,
}: {
  catalog: ErCatalog;
  nodeSpecs: readonly ErCanvasNodeSpec[];
  edgeSpecs: readonly ErCanvasEdgeSpec[];
  effectiveMode: ErViewMode;
  domain: string;
  focusType: string;
  direction: ErDirection;
  selectedId: string;
  showMinimap: boolean;
  onToggleDirection: () => void;
  onToggleMinimap: () => void;
  onSelectNode: (id: string) => void;
  onClearSelection: () => void;
  onEnterDomain: (domainId: string) => void;
  onFocusEntity: (entityType: string) => void;
  onBackToGalaxy: () => void;
  onBackToDomain: (domainId: string) => void;
  onToggleExpand: (entityType: string) => void;
}) {
  const dark = useIsDark();
  const flow = useReactFlow();
  const [hoveredId, setHoveredId] = useState("");
  const isMovingRef = useRef(false);
  const hoverTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const prevCameraKey = useRef("");
  const prevNodesCacheRef = useRef<Map<string, ErFlowNode>>(new Map());
  const prevEdgesCacheRef = useRef<Map<string, ErFlowEdge>>(new Map());

  const layoutSignature = useMemo(
    () =>
      `${direction}::` +
      nodeSpecs.map((n) => `${n.id}@${n.width}x${n.height}`).join("|") +
      "::" +
      edgeSpecs.map((e) => `${e.source}>${e.target}`).join("|"),
    [nodeSpecs, edgeSpecs, direction],
  );

  const [coords, setCoords] = useState<Map<string, { x: number; y: number }> | undefined>(() =>
    getCachedErLayout(layoutSignature),
  );

  const cameraKey = `${effectiveMode}:${domain}:${focusType}:${direction}:${nodeSpecs.length}`;

  useEffect(() => {
    const cached = getCachedErLayout(layoutSignature);
    if (cached) {
      setCoords(cached);
      if (prevCameraKey.current && prevCameraKey.current !== cameraKey) {
        requestAnimationFrame(() => {
          void flow.fitView(FIT_OPTIONS);
        });
      }
      prevCameraKey.current = cameraKey;
      return;
    }

    let active = true;
    void layoutErProjection(nodeSpecs, edgeSpecs, direction, layoutSignature).then((map) => {
      if (!active) return;
      setCoords(map);
      if (prevCameraKey.current && prevCameraKey.current !== cameraKey) {
        requestAnimationFrame(() => {
          void flow.fitView(FIT_OPTIONS);
        });
      }
      prevCameraKey.current = cameraKey;
    });
    return () => {
      active = false;
    };
  }, [layoutSignature, cameraKey, flow, nodeSpecs, edgeSpecs, direction]);

  useEffect(
    () => () => {
      if (hoverTimerRef.current) clearTimeout(hoverTimerRef.current);
    },
    [],
  );

  const handleNodeMouseEnter = useCallback((_: unknown, node: ErFlowNode) => {
    if (isMovingRef.current) return;
    if (hoverTimerRef.current) clearTimeout(hoverTimerRef.current);
    hoverTimerRef.current = setTimeout(() => {
      if (!isMovingRef.current) setHoveredId(node.id);
    }, 40);
  }, []);

  const handleNodeMouseLeave = useCallback(() => {
    if (hoverTimerRef.current) {
      clearTimeout(hoverTimerRef.current);
      hoverTimerRef.current = null;
    }
    setHoveredId((prev) => (prev ? "" : prev));
  }, []);

  const handleMoveStart = useCallback(() => {
    isMovingRef.current = true;
    if (hoverTimerRef.current) {
      clearTimeout(hoverTimerRef.current);
      hoverTimerRef.current = null;
    }
  }, []);

  const handleMoveEnd = useCallback(() => {
    isMovingRef.current = false;
  }, []);

  const nodeIdSet = useMemo(() => new Set(nodeSpecs.map((n) => n.id)), [nodeSpecs]);
  const spotlightId = hoveredId && nodeIdSet.has(hoveredId) ? hoveredId : selectedId && nodeIdSet.has(selectedId) ? selectedId : "";

  const connectedNodeIds = useMemo(() => {
    if (!spotlightId) return new Set<string>();
    const set = new Set<string>([spotlightId]);
    for (const edge of edgeSpecs) {
      if (edge.source === spotlightId) set.add(edge.target);
      if (edge.target === spotlightId) set.add(edge.source);
    }
    return set;
  }, [spotlightId, edgeSpecs]);

  const placedNodes = useMemo<ErFlowNode[] | undefined>(() => {
    if (!coords) return undefined;
    const hasSpotlight = Boolean(spotlightId);
    const prevMap = prevNodesCacheRef.current;
    const nextMap = new Map<string, ErFlowNode>();

    const out = nodeSpecs.map((spec) => {
      const pos = coords.get(spec.id) ?? { x: 0, y: 0 };
      const isSelected = selectedId === spec.id;
      const isHighlighted = hasSpotlight && connectedNodeIds.has(spec.id) && !isSelected;
      const isDimmed = hasSpotlight && !connectedNodeIds.has(spec.id);
      const prev = prevMap.get(spec.id);

      if (spec.kind === "domain") {
        if (
          prev &&
          prev.type === "erDomain" &&
          prev.position.x === pos.x &&
          prev.position.y === pos.y &&
          prev.height === spec.height &&
          prev.data.domain === spec.domain &&
          prev.data.selected === isSelected &&
          prev.data.highlighted === isHighlighted &&
          prev.data.dimmed === isDimmed &&
          prev.data.direction === direction
        ) {
          nextMap.set(spec.id, prev);
          return prev;
        }
        const created: ErFlowNode = {
          id: spec.id,
          type: "erDomain",
          width: spec.width,
          height: spec.height,
          position: pos,
          data: {
            domain: spec.domain,
            hubSummaries: spec.hubSummaries,
            selected: isSelected,
            highlighted: isHighlighted,
            dimmed: isDimmed,
            matchedCount: spec.matchedCount,
            direction,
            onEnterDomain,
            onFocusEntity,
          },
        };
        nextMap.set(spec.id, created);
        return created;
      }

      if (
        prev &&
        prev.type === "erEntity" &&
        prev.position.x === pos.x &&
        prev.position.y === pos.y &&
        prev.height === spec.height &&
        prev.data.summary === spec.summary &&
        prev.data.externalAnchor === spec.externalAnchor &&
        prev.data.focal === spec.focal &&
        prev.data.expanded === spec.expanded &&
        prev.data.matchedQuery === spec.matchedQuery &&
        prev.data.selected === isSelected &&
        prev.data.highlighted === isHighlighted &&
        prev.data.dimmed === isDimmed &&
        prev.data.direction === direction &&
        prev.data.visibleFkRows.length === spec.visibleFkRows.length &&
        prev.data.visibleAttrRows.length === spec.visibleAttrRows.length
      ) {
        nextMap.set(spec.id, prev);
        return prev;
      }

      const created: ErFlowNode = {
        id: spec.id,
        type: "erEntity",
        width: spec.width,
        height: spec.height,
        position: pos,
        data: {
          summary: spec.summary,
          externalAnchor: spec.externalAnchor,
          focal: spec.focal,
          expanded: spec.expanded,
          visibleFkRows: spec.visibleFkRows,
          visibleAttrRows: spec.visibleAttrRows,
          hiddenAttrCount: spec.hiddenAttrCount,
          matchedQuery: spec.matchedQuery,
          selected: isSelected,
          highlighted: isHighlighted,
          dimmed: isDimmed,
          direction,
          onToggleExpand,
          onFocusEntity,
        },
      };
      nextMap.set(spec.id, created);
      return created;
    });

    prevNodesCacheRef.current = nextMap;
    return out;
  }, [
    coords,
    nodeSpecs,
    selectedId,
    spotlightId,
    connectedNodeIds,
    direction,
    onEnterDomain,
    onFocusEntity,
    onToggleExpand,
  ]);

  const placedEdges = useMemo<ErFlowEdge[]>(() => {
    const hasSpotlight = Boolean(spotlightId);
    const showRestingBadge = effectiveMode === "galaxy" || edgeSpecs.length <= 12;
    const prevMap = prevEdgesCacheRef.current;
    const nextMap = new Map<string, ErFlowEdge>();
    let activePillCount = 0;

    const out = edgeSpecs.map((spec) => {
      const lit = hasSpotlight && (spec.source === spotlightId || spec.target === spotlightId);
      const muted = hasSpotlight && !lit;
      let showPill = false;
      if (lit && activePillCount < 8) {
        showPill = true;
        activePillCount += 1;
      } else if (!hasSpotlight && showRestingBadge) {
        showPill = true;
      }

      const prev = prevMap.get(spec.id);
      if (
        prev &&
        prev.source === spec.source &&
        prev.target === spec.target &&
        prev.sourceHandle === spec.sourceHandle &&
        prev.targetHandle === spec.targetHandle &&
        prev.data?.lit === lit &&
        prev.data?.muted === muted &&
        prev.data?.showPill === showPill &&
        prev.data?.label === spec.label
      ) {
        nextMap.set(spec.id, prev);
        return prev;
      }

      const created: ErFlowEdge = {
        id: spec.id,
        source: spec.source,
        target: spec.target,
        sourceHandle: spec.sourceHandle,
        targetHandle: spec.targetHandle,
        type: "erEdge",
        zIndex: lit ? 10 : 1,
        markerEnd: buildEdgeMarker(lit, spec.kind),
        data: {
          kind: spec.kind,
          cardinality: spec.cardinality,
          label: spec.label,
          sublabel: spec.sublabel,
          weight: spec.weight,
          crossDomain: spec.crossDomain,
          lit,
          muted,
          showPill,
        },
      };
      nextMap.set(spec.id, created);
      return created;
    });

    prevEdgesCacheRef.current = nextMap;
    return out;
  }, [edgeSpecs, spotlightId, effectiveMode]);

  const activeDomain = domain !== "all" ? catalog.domainsById.get(domain) : undefined;
  const focalEntity = effectiveMode === "focus" ? catalog.entitiesByType.get(focusType) : undefined;
  const anchorCount = nodeSpecs.filter((n) => n.kind === "entity" && n.externalAnchor).length;
  const primaryCount = nodeSpecs.length - anchorCount;

  if (!placedNodes) return <Skeleton height={520} />;

  return (
    <ReactFlow
      aria-label={t("Enterprise ontology map")}
      nodes={placedNodes}
      edges={placedEdges}
      nodeTypes={erNodeTypes}
      edgeTypes={erEdgeTypes}
      forceColorMode={dark ? "dark" : "light"}
      nodesDraggable={false}
      nodesConnectable={false}
      edgesFocusable={false}
      elementsSelectable={false}
      onMoveStart={handleMoveStart}
      onMoveEnd={handleMoveEnd}
      onNodeMouseEnter={handleNodeMouseEnter}
      onNodeMouseLeave={handleNodeMouseLeave}
      onNodeClick={(event, node) => {
        if ((event.target as HTMLElement).closest("a, button")) return;
        onSelectNode(node.id);
      }}
      onNodeDoubleClick={(event, node) => {
        if ((event.target as HTMLElement).closest("a, button")) return;
        if (node.id.startsWith("domain:")) onEnterDomain(node.id.slice("domain:".length));
        else onFocusEntity(node.id);
      }}
      onPaneClick={() => {
        setHoveredId("");
        onClearSelection();
      }}
      fitView
      fitViewOptions={FIT_OPTIONS}
      minZoom={0.16}
      maxZoom={1.75}
      proOptions={{ hideAttribution: true }}
      {...stylex.props(styles.flow)}
    >
      <Background variant={BackgroundVariant.Dots} gap={48} size={1} color={colorVars["--color-border-emphasized"]} />

      <Panel position="top-left">
        <HStack paddingInline={3} paddingBlock={1.5} gap={2} vAlign="center" xstyle={styles.floatingBar}>
          {effectiveMode === "galaxy" && (
            <Text type="supporting" color="secondary">
              {t("Click a domain to inspect · Double-click to open its ER schema · Click any hub object for lineage")}
            </Text>
          )}
          {effectiveMode === "domain" && (
            <>
              <Button
                label={t("Domain galaxy")}
                variant="ghost"
                size="sm"
                icon={<Icon icon={ArrowLeftIcon} size="xsm" />}
                onClick={onBackToGalaxy}
              />
              <Text type="supporting" color="secondary">/</Text>
              <Text type="supporting" weight="semibold">
                {activeDomain ? activeDomain.title : t("Filtered schema")}
              </Text>
              <Text type="supporting" color="secondary" hasTabularNumbers>
                {anchorCount > 0
                  ? t("{n} objects · +{m} external anchors")
                      .replace("{n}", String(primaryCount))
                      .replace("{m}", String(anchorCount))
                  : `${primaryCount} ${t("Object types")} · ${edgeSpecs.length} ${t("Links")}`}
              </Text>
            </>
          )}
          {effectiveMode === "focus" && focalEntity && (
            <>
              <Button
                label={focalEntity.domainTitle}
                variant="ghost"
                size="sm"
                icon={<Icon icon={ArrowLeftIcon} size="xsm" />}
                onClick={() => onBackToDomain(focalEntity.domainId)}
              />
              <Text type="supporting" color="secondary">/</Text>
              <Text type="supporting" weight="semibold">{focalEntity.title}</Text>
              <Text type="supporting" color="secondary" hasTabularNumbers>
                {`${nodeSpecs.length} ${t("Object types")} · ${edgeSpecs.length} ${t("Links")}`}
              </Text>
            </>
          )}
        </HStack>
      </Panel>

      {effectiveMode !== "galaxy" && (
        <Panel position="bottom-left">
          <HStack paddingInline={3} paddingBlock={1.5} gap={3} vAlign="center" wrap="wrap" xstyle={styles.floatingBar}>
            <HStack gap={1.5} vAlign="center">
              <Stack aria-hidden="true" xstyle={styles.legendLineSolid} />
              <Text type="supporting" color="secondary">{t("Composition 1:N")}</Text>
            </HStack>
            <HStack gap={1.5} vAlign="center">
              <Stack aria-hidden="true" xstyle={styles.legendLineRef} />
              <Text type="supporting" color="secondary">{t("Required N:1")}</Text>
            </HStack>
            <HStack gap={1.5} vAlign="center">
              <Stack aria-hidden="true" xstyle={styles.legendLineDashed} />
              <Text type="supporting" color="secondary">{t("Optional / Cross-domain")}</Text>
            </HStack>
            <HStack gap={1.5} vAlign="center">
              <Stack aria-hidden="true" xstyle={styles.legendLineExtends} />
              <Text type="supporting" color="secondary">{t("Extension")}</Text>
            </HStack>
            {anchorCount > 0 && (
              <HStack gap={1.5} vAlign="center">
                <Stack aria-hidden="true" xstyle={styles.legendAnchorBox} />
                <Text type="supporting" color="secondary">{t("External anchor")}</Text>
              </HStack>
            )}
          </HStack>
        </Panel>
      )}

      <Panel position="bottom-right">
        <VStack gap={2} hAlign="end">
          {showMinimap && (
            <MiniMap
              pannable
              zoomable
              nodeStrokeWidth={2}
              maskColor="var(--color-overlay)"
              nodeColor="var(--color-border-emphasized)"
              {...stylex.props(styles.minimapBox)}
            />
          )}
          <HStack gap={0.5} padding={1} xstyle={styles.floatingBar}>
            <IconButton
              label={direction === "RIGHT" ? t("Vertical flow") : t("Horizontal flow")}
              tooltip={direction === "RIGHT" ? t("Vertical flow") : t("Horizontal flow")}
              variant="ghost"
              size="sm"
              icon={<Icon icon={direction === "RIGHT" ? ArrowsUpDownIcon : ArrowsRightLeftIcon} size="sm" />}
              onClick={onToggleDirection}
            />
            <IconButton
              label={t("Mini map")}
              tooltip={t("Mini map")}
              variant={showMinimap ? "secondary" : "ghost"}
              size="sm"
              icon={<Icon icon={MapIcon} size="sm" />}
              onClick={onToggleMinimap}
            />
            <IconButton
              label={t("Zoom in")}
              tooltip={t("Zoom in")}
              variant="ghost"
              size="sm"
              icon={<Icon icon={MagnifyingGlassPlusIcon} size="sm" />}
              onClick={() => void flow.zoomIn({ duration: 150 })}
            />
            <IconButton
              label={t("Zoom out")}
              tooltip={t("Zoom out")}
              variant="ghost"
              size="sm"
              icon={<Icon icon={MagnifyingGlassMinusIcon} size="sm" />}
              onClick={() => void flow.zoomOut({ duration: 150 })}
            />
            <IconButton
              label={t("Fit to view")}
              tooltip={t("Fit to view")}
              variant="ghost"
              size="sm"
              icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />}
              onClick={() => void flow.fitView(FIT_OPTIONS)}
            />
          </HStack>
        </VStack>
      </Panel>
    </ReactFlow>
  );
}
