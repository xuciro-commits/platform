import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { HStack, Stack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { BaseEdge, getBezierPath, Handle, Position, ReactFlow, type Edge, type EdgeProps, type Node, type NodeProps } from "@xyflow/react";
import { type ReactNode, useLayoutEffect, useMemo, useRef, useState } from "react";
import { t } from "../../i18n";
import { dimension } from "../../host/viewPlan";
import { useIsDark } from "../../shell/appearance";
import { ListCell } from "../ListDetail";
import { motionStyles } from "../motion";
import { type BlockProps, type Bucket, buckets, type Row, textOf } from "./data";
import { paint } from "./Facets";
import { selected } from "./focus";
import { useWindowed } from "./Pager";

const styles = stylex.create({
  frame: {
    borderRadius: radiusVars["--radius-container"],
    borderWidth: 1, borderColor: colorVars["--color-border"], borderStyle: "solid",
    overflow: "hidden", width: "100%", backgroundColor: colorVars["--color-background-muted"],
  },
  canvas: (height: number) => ({ height, width: "100%" }),
  map: { "--xy-background-color": "transparent" },
  card: (width: number) => ({ width, height: 76, pointerEvents: "auto", boxSizing: "border-box" }),
  hub: (color: string) => ({
    backgroundColor: "color-mix(in srgb, " + color + " 10%, var(--color-background-surface))",
    borderColor: "color-mix(in srgb, " + color + " 35%, var(--color-border))",
  }),
  line: (color: string) => ({
    "--xy-edge-stroke": color, "--xy-edge-stroke-width": "4",
    opacity: 0.48, transitionProperty: "opacity", transitionDuration: "var(--motion-snappy)",
    "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  }),
  highlighted: { opacity: 1, "--xy-edge-stroke-width": "5" },
  muted: { opacity: 0.12 },
  active: { borderColor: colorVars["--color-info"], boxShadow: "inset 0 0 0 1px var(--color-info)" },
  handle: { opacity: 0, pointerEvents: "none" },
  cap: (start: number, width: number) => ({ position: "absolute", insetInlineStart: start, width, top: 12 }),
  head: { position: "relative", height: 28, flexShrink: 0 },
  selector: { maxWidth: "100%", width: 250 },
  mark: (color: string) => ({ backgroundColor: color, width: 4, height: 36, borderRadius: radiusVars["--radius-full"], flexShrink: 0 }),
  content: { minWidth: 0, overflow: "hidden" },
});

type Card = {
  name: string;
  detail: string;
  role: "root" | "record" | "target";
  width: number;
  active?: boolean;
  color: string;
  content?: ReactNode;
  actions?: ReactNode;
  open: () => void;
};
type Placed = Node<Card, "item">;

function ItemCard({ data, mobile }: { data: Card; mobile?: boolean }) {
  const { role, name, detail, open, active, color } = data;
  return (
    <ClickableCard label={name + " · " + detail} onClick={open} padding={3}
      xstyle={[!mobile && styles.card(data.width), role !== "record" && styles.hub(color), active && styles.active, motionStyles.pressable]}>
      <HStack gap={3} vAlign="center">
        <Stack aria-hidden="true" xstyle={styles.mark(color)} />
        <StackItem size="fill" xstyle={styles.content}>
          <VStack gap={1}>
            <Text type="body" weight="semibold" maxLines={mobile ? 2 : 1}>{name}</Text>
            {data.content ?? <Text type="supporting" color="secondary" maxLines={1} hasTabularNumbers>{detail}</Text>}
          </VStack>
        </StackItem>
        {data.actions}
      </HStack>
    </ClickableCard>
  );
}

function Item({ data }: NodeProps<Placed>) {
  return (
    <VStack>
      {data.role !== "root" && <Handle type="target" position={Position.Left} isConnectable={false} {...stylex.props(styles.handle)} />}
      <ItemCard data={data} />
      {data.role !== "target" && <Handle type="source" position={Position.Right} isConnectable={false} {...stylex.props(styles.handle)} />}
    </VStack>
  );
}
type Branch = Edge<{ color: string; lit: boolean; muted: boolean }, "branch">;
function BranchPath({ id, sourceX, sourceY, sourcePosition, targetX, targetY, targetPosition, data }: EdgeProps<Branch>) {
  const [path] = getBezierPath({ sourceX, sourceY, sourcePosition, targetX, targetY, targetPosition });
  return <BaseEdge id={id} path={path} {...stylex.props(styles.line(data!.color), data?.lit && styles.highlighted, data?.muted && styles.muted)} />;
}
const edgeTypes = { branch: BranchPath };
const nodeTypes = { item: Item };
const gap = 94;
const top = 22;
const margin = 24;

export default function RelationMap(props: BlockProps) {
  const dark = useIsDark();
  const frame = useRef<HTMLElement>(null);
  const [width, resize] = useState(0);
  const [hover, highlight] = useState("");
  useLayoutEffect(() => {
    const host = frame.current;
    if (!host) return;
    const observer = new ResizeObserver(([entry]) => resize(Math.floor(entry.contentRect.width)));
    observer.observe(host);
    return () => observer.disconnect();
  }, []);
  const [field, ...details] = props.fields;
  const { described, rows, refs, options, projection } = props;
  const groups = useMemo(() => buckets(props, field), [described, rows, refs, options, field]);
  const axis = details.find(dimension);
  const second = width >= 840 ? axis : undefined;
  const items = useMemo(() => groups.flatMap(group => {
    if (!axis) return group.rows.map(row => ({ row, group, target: undefined as Bucket | undefined }));
    return buckets({ ...props, rows: group.rows }, axis).flatMap(target => target.rows.map(row => ({ row, group, target })));
  }), [groups, axis, described, refs, options]);
  const [left, right] = useMemo(() => {
    const source = { ...props, rows: props.universe };
    const palette = (key: typeof field) => new Map(buckets(source, key).map((g, i) => [g.key, paint(props, g, i)]));
    return [palette(field), axis && palette(axis)] as const;
  }, [props.universe, projection.cells, described, refs, options, field, axis]);
  const { visible, pager } = useWindowed(items, 5, t("Showing records"), JSON.stringify(props.filters));
  const height = top * 2 + 76 + (visible.length - 1) * gap;
  const edges: Branch[] = [];
  const nodes: Placed[] = [];
  const available = Math.min(1140, width);
  const outer = Math.floor((width - available) / 2) + margin;
  const side = Math.min(264, Math.floor(available * (second ? 0.23 : 0.33)));
  const center = Math.min(420, Math.floor(available * (second ? 0.33 : 0.45)));
  const centerX = second ? (width - center) / 2 : width - outer - center;
  const place = (id: string, x: number, index: number, data: Card) => {
    nodes.push({ id, position: { x, y: top + index * gap }, data, type: "item", width: data.width, height: 76 });
  };
  const link = (source: string, target: string, color: string, lit: boolean) => {
    edges.push({ id: source + ":" + target, source, target, type: "branch", data: { color, lit, muted: Boolean(hover) && !lit } });
  };
  const hub = (bucket: Bucket, title: string, role: "root" | "target", group: Bucket, color: string): Card => ({
    name: bucket.label, detail: title + " · " + bucket.rows.length, role, width: side, color,
    active: selected(props.filters, [bucket]),
    open: () => props.drill(role === "root" ? [group] : [group, bucket]),
  });
  function record(row: Row, color: string): Card {
    const id = String(row.id);
    const cells = projection.cells.get(id)!;
    const supporting = details.filter(f => f !== second && f.name !== described.entity.display);
    const detail = supporting.map(f => t(f.title) + " " + textOf(props, f, row)).join(" · ") || t(described.entity.title);
    const content = supporting.length > 0 && (
      <HStack gap={2} vAlign="center" xstyle={styles.content}>
        {supporting.map(f => {
          const column = projection.columns.find(c => c.key === f.name);
          return (
            <HStack key={f.name} xstyle={styles.content} vAlign="center" gap={1}>
              <Text type="supporting" color="secondary" maxLines={1}>{t(f.title)}</Text>
              {column && cells[f.name] ? <ListCell column={column} cells={cells} surface="card" /> : <Text type="supporting">{textOf(props, f, row)}</Text>}
            </HStack>
          );
        })}
      </HStack>
    );
    return {
      role: "record", name: described.name(row, id), detail, width: center, color, active: id === props.activeId,
      open: () => props.onSelect(id), content: content || undefined, actions: props.operable && projection.actions?.(row),
    };
  }
  let root = "";
  let end = "";
  visible.forEach(({ row, group, target }, i) => {
    const primary = left.get(group.key)!;
    const color = (target && right?.get(target.key)) ?? primary;
    if (group !== visible[i - 1]?.group) {
      root = "group:" + i;
      const last = visible.findLastIndex(item => item.group === group);
      place(root, outer, (i + last) / 2, hub(group, t(field.title), "root", group, primary));
    }
    if (second && target && target !== visible[i - 1]?.target) {
      end = "end:" + i;
      const last = visible.findLastIndex(item => item.target === target);
      place(end, width - outer - side, (i + last) / 2, hub(target, t(second.title), "target", group, color));
    }
    const node = "item:" + i;
    const data = record(row, color);
    place(node, centerX, i, data);
    const lit = hover ? hover === node || hover === root || hover === end : Boolean(data.active);
    link(root, node, color, lit);
    if (second) link(node, end, color, lit);
  });
  const pinned = props.filters.find(s => s.field === field.name);
  const choices = groups.map(g => ({ value: g.key, label: g.label + " · " + g.rows.length }));
  const columns = [{ name: t(field.title), x: outer, width: side }, { name: t(described.entity.title), x: centerX, width: center }];
  if (second) columns.push({ name: t(second.title), x: width - outer - side, width: side });
  return (
    <VStack gap={2}>
      {(pager || choices.length > 1) && (
        <HStack gap={2} vAlign="center" wrap="wrap">
          {choices.length > 1 && (choices.length <= 6 ? groups.map((g, index) => (
            <ToggleButton key={g.key} isPressed={g.key === pinned?.key} size="sm"
              label={choices[index].label} onPressedChange={() => props.drill([g])} />
          )) : (
            <VStack xstyle={styles.selector}>
              <Selector label={t(field.title)} isLabelHidden value={pinned?.key ?? ""} options={[{ label: t("All"), value: "" }, ...choices]}
                onChange={key => { const group = groups.find(g => g.key === key); if (group) props.drill([group]); }} />
            </VStack>
          ))}
          <StackItem size="fill" />
          {pager}
        </HStack>
      )}
      <VStack ref={frame} xstyle={styles.frame} onMouseLeave={() => highlight("")}>
        {width >= 560 ? (
          <VStack>
            <HStack xstyle={styles.head}>
              {columns.map(({ name, x, width }, i) => (
                <HStack key={i} xstyle={styles.cap(x, width)} paddingInline={3}>
                  <Text type="supporting" color="secondary" weight="medium" maxLines={1}>{name}</Text>
                </HStack>
              ))}
            </HStack>
            <VStack xstyle={styles.canvas(height)}>
              <ReactFlow
                aria-label={t("Relationship map")} nodes={nodes} edges={edges} nodeTypes={nodeTypes} edgeTypes={edgeTypes}
                forceColorMode={dark ? "dark" : "light"} nodesDraggable={false} nodesConnectable={false}
                onNodeMouseEnter={(_, node) => highlight(node.id)} onNodeMouseLeave={() => highlight("")}
                nodesFocusable={false} edgesFocusable={false} elementsSelectable={false}
                panOnDrag={false} zoomOnScroll={false} zoomOnPinch={false} zoomOnDoubleClick={false}
                preventScrolling={false} minZoom={1} maxZoom={1} proOptions={{ hideAttribution: true }}
                {...stylex.props(styles.map)}
              />
            </VStack>
          </VStack>
        ) : width > 0 && (
          <VStack gap={2} padding={2}>
            {nodes.map(({ id, data }) => (
              <VStack key={id} paddingInlineStart={data.role === "record" ? 3 : 0}>
                <ItemCard data={data} mobile />
              </VStack>
            ))}
          </VStack>
        )}
      </VStack>
    </VStack>
  );
}
