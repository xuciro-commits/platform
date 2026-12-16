import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { borderVars, colorVars, durationVars, easeVars, fontWeightVars, radiusVars, shadowVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { Background, BaseEdge, getSmoothStepPath, Handle, Position, ReactFlow, type Edge, type EdgeProps, type Node, type NodeProps } from "@xyflow/react";
import { type ReactNode, useLayoutEffect, useMemo, useRef, useState } from "react";
import { dimension } from "../../host/viewPlan";
import { t } from "../../i18n";
import { useIsDark } from "../../shell/appearance";
import { DotMark } from "../DotMark";
import { ListCell } from "../ListDetail";
import { motionStyles } from "../motion";
import type { Dot } from "../Transitions";
import { buckets, type BlockProps, type Bucket, primaryMeasureOf, type Row, textOf } from "./data";
import { rollupRows, type ExactTotal } from "./exactMath";
import { bucketDot } from "./Facets";
import { selected } from "./focus";
import { useWindowed } from "./Pager";
import { ExactTotalValue } from "./primitives";

const styles = stylex.create({
  frame: {
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderColor: colorVars["--color-border"],
    borderStyle: "solid",
    overflow: "hidden",
    width: "100%",
    backgroundColor: colorVars["--color-background-body"],
  },
  canvas: (height: number) => ({ height, width: "100%" }),
  map: { "--xy-background-color": colorVars["--color-background-body"] },
  card: (width: number) => ({
    width,
    height: 76,
    pointerEvents: "auto",
    boxSizing: "border-box",
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-surface"],
  }),
  hub: {
    borderColor: colorVars["--color-border-emphasized"],
    backgroundColor: colorVars["--color-background-card"],
  },
  line: {
    "--xy-edge-stroke": colorVars["--color-border-emphasized"],
    "--xy-edge-stroke-width": "1",
    opacity: 0.85,
    transitionProperty: "opacity, stroke",
    transitionDuration: durationVars["--duration-fast"],
    transitionTimingFunction: easeVars["--ease-standard"],
    "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  },
  highlighted: {
    opacity: 1,
    "--xy-edge-stroke": colorVars["--color-accent"],
    "--xy-edge-stroke-width": "1.5",
  },
  muted: { opacity: 0.2 },
  active: {
    borderColor: colorVars["--color-accent"],
    boxShadow: shadowVars["--shadow-inset-selected"],
  },
  handle: { opacity: 0, pointerEvents: "none" },
  cap: (start: number, width: number) => ({ position: "absolute", insetInlineStart: start, width, top: 10 }),
  head: {
    position: "relative",
    height: 32,
    flexShrink: 0,
    borderBottomWidth: borderVars["--border-width"],
    borderBottomStyle: "solid",
    borderBottomColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"],
  },
  selector: { maxWidth: "100%", width: 250 },
  content: { minWidth: 0, overflow: "hidden" },
  chipResting: { fontWeight: fontWeightVars["--font-weight-normal"] },
});

type Card = {
  name: string;
  detail: string;
  role: "root" | "record" | "target";
  width: number;
  active?: boolean;
  dot?: Dot;
  measureTotal?: ExactTotal;
  content?: ReactNode;
  actions?: ReactNode;
  open: () => void;
};
type Placed = Node<Card, "item">;

function ItemCard({ data, mobile }: { data: Card; mobile?: boolean }) {
  const { role, name, detail, open, active, dot, measureTotal } = data;
  return (
    <ClickableCard
      label={name + " · " + detail}
      onClick={open}
      padding={3}
      xstyle={[!mobile && styles.card(data.width), role !== "record" && styles.hub, active && styles.active, motionStyles.pressable]}
    >
      <HStack gap={2} vAlign="center">
        <StackItem size="fill" xstyle={styles.content}>
          <VStack gap={0.5}>
            <HStack gap={1.5} vAlign="center">
              {dot && <DotMark dot={dot} label={name} />}
              <Text type="body" weight={role === "record" ? "normal" : "medium"} maxLines={mobile ? 2 : 1}>
                {name}
              </Text>
            </HStack>
            {data.content ?? (
              <HStack gap={1.5} vAlign="center" xstyle={styles.content}>
                <Text type="supporting" color="secondary" maxLines={1} hasTabularNumbers>
                  {detail}
                </Text>
                {measureTotal && measureTotal.kind !== "mixed" && (
                  <>
                    <Text type="supporting" color="secondary">·</Text>
                    <ExactTotalValue total={measureTotal} size="xs" compact color="secondary" />
                  </>
                )}
              </HStack>
            )}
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

type Branch = Edge<{ lit: boolean; muted: boolean }, "branch">;
function BranchPath({ id, sourceX, sourceY, sourcePosition, targetX, targetY, targetPosition, data }: EdgeProps<Branch>) {
  const [path] = getSmoothStepPath({ sourceX, sourceY, sourcePosition, targetX, targetY, targetPosition, borderRadius: 8 });
  return <BaseEdge id={id} path={path} {...stylex.props(styles.line, data?.lit && styles.highlighted, data?.muted && styles.muted)} />;
}

const edgeTypes = { branch: BranchPath };
const nodeTypes = { item: Item };
const gap = 90;
const top = 20;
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
  const measure = primaryMeasureOf(described, described.table);
  const groups = useMemo(() => buckets(props, field), [described, rows, refs, options, field]);
  const axis = details.find(dimension);
  const second = width >= 840 ? axis : undefined;
  const items = useMemo(
    () =>
      groups.flatMap((group) => {
        if (!axis) return group.rows.map((row) => ({ row, group, target: undefined as Bucket | undefined }));
        return buckets({ ...props, rows: group.rows }, axis).flatMap((target) => target.rows.map((row) => ({ row, group, target })));
      }),
    [groups, axis, described, refs, options],
  );
  const { visible, pager } = useWindowed(items, 8, t("Showing records"), JSON.stringify(props.filters));
  const height = Math.max(180, top * 2 + 76 + Math.max(0, visible.length - 1) * gap);
  const edges: Branch[] = [];
  const nodes: Placed[] = [];
  const available = Math.min(1160, width);
  const outer = Math.floor((width - available) / 2) + margin;
  const side = Math.min(264, Math.floor(available * (second ? 0.23 : 0.33)));
  const center = Math.min(428, Math.floor(available * (second ? 0.34 : 0.45)));
  const centerX = second ? (width - center) / 2 : width - outer - center;
  const place = (id: string, x: number, index: number, data: Card) => {
    nodes.push({ id, position: { x, y: top + index * gap }, data, type: "item", width: data.width, height: 76 });
  };
  const link = (source: string, target: string, lit: boolean) => {
    edges.push({ id: source + ":" + target, source, target, type: "branch", data: { lit, muted: Boolean(hover) && !lit } });
  };
  const hub = (bucket: Bucket, title: string, role: "root" | "target", group: Bucket): Card => ({
    name: bucket.label,
    detail: title + " · " + bucket.rows.length,
    role,
    width: side,
    dot: bucketDot(props, bucket),
    measureTotal: rollupRows(bucket.rows, measure),
    active: selected(props.filters, [bucket]),
    open: () => props.drill(role === "root" ? [group] : [group, bucket]),
  });
  function record(row: Row): Card {
    const id = String(row.id);
    const cells = projection.cells.get(id)!;
    const supporting = details.filter((f) => f !== second && f.name !== described.entity.display);
    const detail = supporting.map((f) => t(f.title) + " " + textOf(props, f, row)).join(" · ") || t(described.entity.title);
    const content = supporting.length > 0 && (
      <HStack gap={2} vAlign="center" xstyle={styles.content}>
        {supporting.map((f) => {
          const column = projection.columns.find((c) => c.key === f.name);
          return (
            <HStack key={f.name} xstyle={styles.content} vAlign="center" gap={1}>
              <Text type="supporting" color="secondary" maxLines={1}>
                {t(f.title)}
              </Text>
              {column && cells[f.name] ? <ListCell column={column} cells={cells} surface="card" /> : <Text type="supporting">{textOf(props, f, row)}</Text>}
            </HStack>
          );
        })}
      </HStack>
    );
    return {
      role: "record",
      name: described.name(row, id),
      detail,
      width: center,
      active: id === props.activeId,
      open: () => props.onSelect(id),
      content: content || undefined,
      actions: props.operable && projection.actions?.(row),
    };
  }
  let root = "";
  let end = "";
  visible.forEach(({ row, group, target }, i) => {
    if (group !== visible[i - 1]?.group) {
      root = "group:" + i;
      const last = visible.findLastIndex((item) => item.group === group);
      place(root, outer, (i + last) / 2, hub(group, t(field.title), "root", group));
    }
    if (second && target && target !== visible[i - 1]?.target) {
      end = "end:" + i;
      const last = visible.findLastIndex((item) => item.target === target);
      place(end, width - outer - side, (i + last) / 2, hub(target, t(second.title), "target", group));
    }
    const node = "item:" + i;
    const data = record(row);
    place(node, centerX, i, data);
    const lit = hover ? hover === node || hover === root || hover === end : Boolean(data.active);
    link(root, node, lit);
    if (second) link(node, end, lit);
  });
  const pinned = props.filters.find((s) => s.field === field.name);
  const choices = groups.map((g) => ({ value: g.key, label: g.label + " · " + g.rows.length }));
  const columns = [
    { name: t(field.title), x: outer, width: side },
    { name: t(described.entity.title), x: centerX, width: center },
  ];
  if (second) columns.push({ name: t(second.title), x: width - outer - side, width: side });
  return (
    <VStack gap={2}>
      {(pager || choices.length > 1) && (
        <HStack gap={1.5} vAlign="center" wrap="wrap">
          {choices.length > 1 &&
            (choices.length <= 6 ? (
              groups.map((g, index) => {
                const pressed = g.key === pinned?.key;
                return (
                  <ToggleButton
                    key={g.key}
                    isPressed={pressed}
                    size="sm"
                    xstyle={!pressed ? styles.chipResting : undefined}
                    label={choices[index].label}
                    onPressedChange={() => props.drill([g])}
                  />
                );
              })
            ) : (
              <VStack xstyle={styles.selector}>
                <Selector
                  label={t(field.title)}
                  isLabelHidden
                  value={pinned?.key ?? ""}
                  options={[{ label: t("All"), value: "" }, ...choices]}
                  onChange={(key) => {
                    const group = groups.find((g) => g.key === key);
                    if (group) props.drill([group]);
                  }}
                />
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
              {columns.map(({ name, x, width: colWidth }, i) => (
                <HStack key={i} xstyle={styles.cap(x, colWidth)} paddingInline={3}>
                  <Text type="supporting" color="secondary" weight="medium" maxLines={1}>
                    {name}
                  </Text>
                </HStack>
              ))}
            </HStack>
            <VStack xstyle={styles.canvas(height)}>
              <ReactFlow
                aria-label={t("Relationship map")}
                nodes={nodes}
                edges={edges}
                nodeTypes={nodeTypes}
                edgeTypes={edgeTypes}
                forceColorMode={dark ? "dark" : "light"}
                nodesDraggable={false}
                nodesConnectable={false}
                onNodeMouseEnter={(_, node) => highlight(node.id)}
                onNodeMouseLeave={() => highlight("")}
                nodesFocusable={false}
                edgesFocusable={false}
                elementsSelectable={false}
                panOnDrag={false}
                zoomOnScroll={false}
                zoomOnPinch={false}
                zoomOnDoubleClick={false}
                preventScrolling={false}
                minZoom={1}
                maxZoom={1}
                proOptions={{ hideAttribution: true }}
                {...stylex.props(styles.map)}
              >
                <Background color={colorVars["--color-border"]} />
              </ReactFlow>
            </VStack>
          </VStack>
        ) : (
          width > 0 && (
            <VStack gap={2} padding={2}>
              {nodes.map(({ id, data }) => (
                <VStack key={id} paddingInlineStart={data.role === "record" ? 3 : 0}>
                  <ItemCard data={data} mobile />
                </VStack>
              ))}
            </VStack>
          )
        )}
      </VStack>
    </VStack>
  );
}
