import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ArrowsPointingOutIcon, MagnifyingGlassMinusIcon, MagnifyingGlassPlusIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { Background, Handle, MarkerType, Panel, Position, ReactFlow, useReactFlow, type Edge, type Node, type NodeProps } from "@xyflow/react";
import ELK from "elkjs/lib/elk.bundled.js";
import { useEffect, useMemo, useState } from "react";
import { t } from "../i18n";
import { useIsDark } from "../shell/appearance";

export type FlowNode = {
  id: string;
  title: string;
  kind: string;
  subtitle?: string;
  selectId?: string;
  selected?: boolean;
  status?: { label: string; tone: "success" | "warning" | "error" | "neutral" };
  href?: string;
};
export type FlowEdge = { id: string; from: string; to: string; stale?: boolean };

const nodeWidth = 244;
const baseNodeHeight = 72;
const subtitleNodeHeight = 88;
const elk = new ELK();
const edgeColor = colorVars["--color-border-emphasized"];

const styles = stylex.create({
  flow: {
    width: "100%",
    height: "100%",
    minHeight: 420,
    borderWidth: 1,
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-body"],
    "--xy-edge-stroke": edgeColor,
    "--xy-edge-stroke-selected": colorVars["--color-accent"],
    "--xy-background-color": colorVars["--color-background-body"],
  },
  node: {
    width: nodeWidth,
    boxSizing: "border-box",
    borderWidth: 1,
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-surface"],
    transitionProperty: "border-color, box-shadow",
    transitionDuration: "140ms",
  },
  nodeCompact: { height: baseNodeHeight },
  nodeTall: { height: subtitleNodeHeight },
  nodeInteractive: { cursor: "pointer" },
  nodeSelected: {
    borderColor: colorVars["--color-accent"],
    boxShadow: "0 0 0 2px var(--color-accent-muted)",
  },
  handle: { opacity: 0, pointerEvents: "none" },
  controls: {
    borderWidth: 1,
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-surface"],
  },
  stale: { strokeDasharray: "4 4" },
});

type Placed = Node<FlowNode, "flow">;

function FlowNodeView({ data }: NodeProps<Placed>) {
  return (
    <VStack
      gap={0.5}
      padding={3}
      vAlign="center"
      xstyle={[
        styles.node,
        data.subtitle ? styles.nodeTall : styles.nodeCompact,
        Boolean(data.selectId) && styles.nodeInteractive,
        Boolean(data.selected) && styles.nodeSelected,
      ]}
    >
      <Handle type="target" position={Position.Left} isConnectable={false} {...stylex.props(styles.handle)} />
      <HStack gap={2} vAlign="center">
        <StackItem size="fill">
          <Text type="supporting" color="secondary" maxLines={1}>{data.kind}</Text>
        </StackItem>
        {data.status && (
          <HStack gap={1} vAlign="center">
            <StatusDot variant={data.status.tone} label={data.status.label} />
            <Text type="supporting" color="secondary" maxLines={1}>{data.status.label}</Text>
          </HStack>
        )}
      </HStack>
      <Text type="body" weight="semibold" maxLines={1}>
        {data.href ? <Link href={data.href}>{data.title}</Link> : data.title}
      </Text>
      {data.subtitle && (
        <Text type="supporting" color="secondary" hasTabularNumbers maxLines={1}>
          {data.subtitle}
        </Text>
      )}
      <Handle type="source" position={Position.Right} isConnectable={false} {...stylex.props(styles.handle)} />
    </VStack>
  );
}

const nodeTypes = { flow: FlowNodeView };
const fitting = { maxZoom: 1, padding: 0.15 };

function Zoom() {
  const flow = useReactFlow();
  return (
    <Panel position="bottom-right">
      <HStack gap={1} padding={1} xstyle={styles.controls}>
        <IconButton label={t("Zoom in")} tooltip={t("Zoom in")} variant="ghost" size="sm" icon={<Icon icon={MagnifyingGlassPlusIcon} size="sm" />} onClick={() => void flow.zoomIn()} />
        <IconButton label={t("Zoom out")} tooltip={t("Zoom out")} variant="ghost" size="sm" icon={<Icon icon={MagnifyingGlassMinusIcon} size="sm" />} onClick={() => void flow.zoomOut()} />
        <IconButton label={t("Fit to view")} tooltip={t("Fit to view")} variant="ghost" size="sm" icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />} onClick={() => void flow.fitView(fitting)} />
      </HStack>
    </Panel>
  );
}

export default function FlowCanvas({
  label,
  nodes,
  edges,
  activeId,
  onSelect,
}: {
  label: string;
  nodes: FlowNode[];
  edges: FlowEdge[];
  activeId?: string | null;
  onSelect?: (id: string) => void;
}) {
  const dark = useIsDark();
  const [coords, setCoords] = useState<Map<string, { x: number; y: number }>>();
  const links = useMemo(() => {
    const known = new Set(nodes.map((node) => node.id));
    return edges.filter((edge) => known.has(edge.from) && known.has(edge.to));
  }, [nodes, edges]);
  const layoutKey = useMemo(
    () => nodes.map((n) => `${n.id}:${n.subtitle ? 1 : 0}`).join("|") + "::" + links.map((e) => `${e.from}>${e.to}`).join("|"),
    [nodes, links],
  );

  useEffect(() => {
    let live = true;
    void elk.layout({
      id: "root",
      layoutOptions: {
        "elk.algorithm": "layered",
        "elk.direction": "RIGHT",
        "elk.layered.spacing.nodeNodeBetweenLayers": "64",
        "elk.spacing.nodeNode": "24",
        "elk.layered.nodePlacement.strategy": "BRANDES_KOEPF",
        "elk.layered.wrapping.strategy": "MULTI_EDGE",
        "elk.aspectRatio": "1.6",
      },
      children: nodes.map((node) => ({
        id: node.id,
        width: nodeWidth,
        height: node.subtitle ? subtitleNodeHeight : baseNodeHeight,
      })),
      edges: links.map((edge) => ({ id: edge.id, sources: [edge.from], targets: [edge.to] })),
    }).then((graph) => {
      if (!live) return;
      setCoords(new Map((graph.children ?? []).map((child) => [child.id, { x: child.x ?? 0, y: child.y ?? 0 }])));
    });
    return () => {
      live = false;
    };
  }, [layoutKey]);

  const placed = useMemo<Placed[] | undefined>(() => {
    if (!coords) return undefined;
    return nodes.map((node) => {
      const targetId = node.selectId ?? node.id;
      const selected = Boolean(activeId && targetId === activeId);
      const height = node.subtitle ? subtitleNodeHeight : baseNodeHeight;
      return {
        id: node.id,
        type: "flow",
        width: nodeWidth,
        height,
        position: coords.get(node.id) ?? { x: 0, y: 0 },
        data: { ...node, selected },
      };
    });
  }, [coords, nodes, activeId]);

  const lines = useMemo<Edge[]>(() => {
    const titles = new Map(nodes.map((node) => [node.id, node.title]));
    return links.map((edge) => ({
      id: edge.id,
      ariaLabel: `${titles.get(edge.from)} → ${titles.get(edge.to)}`,
      source: edge.from,
      target: edge.to,
      type: "smoothstep",
      markerEnd: { type: MarkerType.ArrowClosed, color: edgeColor },
      ...(edge.stale ? stylex.props(styles.stale) : {}),
    }));
  }, [nodes, links]);

  if (!placed) return <Skeleton height={420} />;
  return (
    <ReactFlow
      aria-label={label}
      nodes={placed}
      edges={lines}
      nodeTypes={nodeTypes}
      forceColorMode={dark ? "dark" : "light"}
      nodesDraggable={false}
      nodesConnectable={false}
      edgesFocusable={false}
      onNodeClick={(event, node) => {
        if ((event.target as HTMLElement).closest("a, button")) return;
        const chosen = node.data.selectId ?? node.id;
        if (chosen && onSelect) onSelect(chosen);
      }}
      fitView
      fitViewOptions={fitting}
      minZoom={0.2}
      proOptions={{ hideAttribution: true }}
      {...stylex.props(styles.flow)}
    >
      <Background color={colorVars["--color-border"]} />
      <Zoom />
    </ReactFlow>
  );
}
