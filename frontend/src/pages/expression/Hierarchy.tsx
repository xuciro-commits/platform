import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { pixel, proportional, Table, type TableColumn, type TablePlugin, useTableTreeData, useTableTreeState } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useMemo } from "react";
import { t } from "../../i18n";
import { idKey, ListCell } from "../ListDetail";
import { motionStyles } from "../motion";
import { plain } from "../values";
import { type Field, primaryMeasureOf, type Row, type Surface } from "./data";
import { rollupRows, type ExactTotal } from "./exactMath";
import { ExactTotalValue } from "./primitives";

type TreeNode = {
  id: string;
  row: Row;
  context?: string;
  children: TreeNode[];
  subtreeCount: number;
  subtreeTotal?: ExactTotal;
};

const styles = stylex.create({
  table: { overflowX: "auto", width: "100%" },
  clickable: { cursor: "pointer" },
  activeRow: {
    backgroundColor: colorVars["--color-overlay-pressed"],
    "--table-row-overlay": colorVars["--color-overlay-pressed"],
  },
});

function buildTree(rows: Row[], parentField: Field, measure?: Field) {
  const byId = new Map<string, Row>();
  for (const row of rows) byId.set(String(row.id), row);
  const childMap = new Map<string, Row[]>();
  for (const row of rows) {
    const p = String(plain(row[parentField.name]) ?? "");
    const list = childMap.get(p) ?? [];
    list.push(row);
    childMap.set(p, list);
  }
  const visited = new Set<string>();
  const active = new Set<string>();

  function buildNode(row: Row, context?: string): TreeNode {
    const id = String(row.id);
    visited.add(id);
    active.add(id);
    const rawChildren = childMap.get(id) ?? [];
    const children: TreeNode[] = [];
    const subtreeRows: Row[] = [row];
    for (const child of rawChildren) {
      const cid = String(child.id);
      if (active.has(cid) || visited.has(cid)) continue;
      const built = buildNode(child);
      children.push(built);
    }
    active.delete(id);
    function collect(node: TreeNode) {
      for (const c of node.children) {
        subtreeRows.push(c.row);
        collect(c);
      }
    }
    const stub: TreeNode = { id, row, context, children, subtreeCount: 0 };
    collect(stub);
    stub.subtreeCount = subtreeRows.length - 1;
    stub.subtreeTotal = rollupRows(subtreeRows, measure);
    return stub;
  }

  const roots: TreeNode[] = [];
  for (const [parentId, list] of childMap) {
    if (byId.has(parentId)) continue;
    for (const row of list) {
      if (visited.has(String(row.id))) continue;
      roots.push(buildNode(row, parentId ? t("Parent not in visible records") : undefined));
    }
  }
  for (const row of rows) {
    if (!visited.has(String(row.id))) {
      roots.push(buildNode(row, t("Circular relationship")));
    }
  }

  const expanded: string[] = [];
  function collectExpanded(nodes: TreeNode[]) {
    for (const node of nodes) {
      if (node.children.length > 0) {
        expanded.push(node.id);
        collectExpanded(node.children);
      }
    }
  }
  collectExpanded(roots);
  return { roots, expanded };
}

export function Hierarchy({ parent, rows, described, projection, activeId, onSelect }: Surface & { parent: Field }) {
  const measure = primaryMeasureOf(described, described.table);
  const { roots, expanded } = useMemo(() => buildTree(rows, parent, measure), [rows, parent, measure]);
  const { visibleData, treeConfig } = useTableTreeState({ data: roots, idKey: "id", defaultExpandedIds: expanded, indent: "lg" });
  const tree = useTableTreeData({
    ...treeConfig,
    hasExpandAllControl: true,
    getRowLabel: (node) => described.name(node.row, node.id),
  });

  const extraColumns = useMemo(() => {
    const displayKey = described.entity.display;
    const preferred = new Set(described.columns.map((f) => f.name));
    return projection.columns
      .filter(
        (col) =>
          col.key !== displayKey &&
          col.key !== parent.name &&
          col.key !== "changed" &&
          col.key !== measure?.name &&
          (preferred.size === 0 || preferred.has(col.key)),
      )
      .slice(0, 3);
  }, [projection.columns, described.columns, described.entity.display, parent.name, measure?.name]);

  const activation: TablePlugin<TreeNode> = {
    transformBodyRow: (rowProps, node) => {
      const open = node.id === activeId;
      return {
        ...rowProps,
        htmlProps: {
          ...rowProps.htmlProps,
          tabIndex: 0,
          "aria-current": open ? true : undefined,
          onClick: (event) => {
            if (!(event.target instanceof Element) || event.target.closest("button, a, input")) return;
            onSelect(node.id);
          },
          onKeyDown: (event) => {
            if (event.target !== event.currentTarget) return;
            if (event.key === "Enter") {
              event.preventDefault();
              onSelect(node.id);
            }
          },
        },
        xstyle: open
          ? [...rowProps.xstyle, styles.clickable, motionStyles.pressableRow, styles.activeRow]
          : [...rowProps.xstyle, styles.clickable, motionStyles.pressableRow],
      };
    },
  };

  const columns: TableColumn<TreeNode>[] = [
    {
      key: described.entity.display || idKey,
      header: t(described.entity.title),
      width: proportional(1.8, { minWidth: 220 }),
      renderCell: (node) => {
        const isGroup = node.children.length > 0;
        const name = described.name(node.row, node.id);
        return (
          <HStack gap={2} vAlign="center" wrap="wrap">
            <Link onClick={() => onSelect(node.id)} color="primary" weight={isGroup ? "medium" : "normal"} maxLines={1}>
              {name}
            </Link>
            {isGroup && (
              <Text type="supporting" color="secondary" hasTabularNumbers>
                ({node.subtreeCount})
              </Text>
            )}
            {node.context && (
              <Text type="supporting" color="secondary">
                {node.context}
              </Text>
            )}
          </HStack>
        );
      },
    },
    ...extraColumns.map(
      (col): TableColumn<TreeNode> => ({
        key: col.key,
        header: t(col.header),
        width: proportional(1, { minWidth: 124 }),
        renderCell: (node) => {
          const cells = projection.cells.get(node.id);
          return cells ? <ListCell column={col} cells={cells} /> : null;
        },
      }),
    ),
    ...(measure
      ? [
          {
            key: "__rollup:" + measure.name,
            header: t(measure.title),
            align: "end" as const,
            width: pixel(168),
            renderCell: (node: TreeNode) =>
              node.subtreeTotal ? (
                <ExactTotalValue
                  total={node.subtreeTotal}
                  size="sm"
                  weight={node.children.length > 0 ? "medium" : "normal"}
                />
              ) : (
                <Text type="supporting" color="secondary">
                  —
                </Text>
              ),
          },
        ]
      : []),
  ];

  return (
    <VStack xstyle={styles.table}>
      <Table
        aria-label={t("Hierarchy")}
        data={visibleData}
        idKey="id"
        columns={columns}
        plugins={{ tree, activation }}
        density={projection.density}
        dividers="rows"
        textOverflow="truncate"
        hasHover
      />
    </VStack>
  );
}
