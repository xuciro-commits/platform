import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Table, TableBody, TableCell, TableHeader, TableHeaderCell, TableRow, pixel } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import * as stylex from "@stylexjs/stylex";
import { lazy, Suspense, useMemo } from "react";
import { t } from "../../i18n";
import type { Kind } from "../../host/viewPlan";
import { idKey, ListCell } from "../ListDetail";
import { tableColumns } from "../listModel";
import { type BlockProps, buckets, keyOf, labelOf } from "./data";
import { Agenda, Cards, FlowBoard } from "./NativeBlocks";
import { Bars, Coverage } from "./Facets";
import { selected } from "./focus";
import { useWindowed } from "./Pager";

const RelationMap = lazy(() => import("./RelationMap"));
const styles = stylex.create({
  table: { overflowX: "auto", width: "100%" },
  heat: (value: number) => ({
    width: "100%", minWidth: 44, backgroundColor: "color-mix(in srgb, var(--color-info) " + value + "%, transparent)",
  }),
  picked: { boxShadow: "inset 0 0 0 2px var(--color-info)" },
});

function Matrix(props: BlockProps) {
  const [a, b] = props.fields;
  const source = { ...props, rows: props.universe };
  const x = useWindowed(buckets(source, a), 8, t(a.title));
  const y = useWindowed(buckets(source, b), 6, t(b.title));
  const cells = new Map<string, Map<string, number>>();
  let high = 1;
  for (const row of props.rows) {
    const key = keyOf(row, a.name);
    const counts = cells.get(key) ?? new Map<string, number>();
    cells.set(key, counts);
    const col = keyOf(row, b.name);
    const n = 1 + (counts.get(col) ?? 0);
    counts.set(col, n);
    high = Math.max(n, high);
  }
  return (
    <VStack gap={1} xstyle={styles.table}>
      <Table aria-label={t("Count matrix")} density="compact">
        <TableHeader>
          <TableRow>
            <TableHeaderCell>{t(a.title)} / {t(b.title)}</TableHeaderCell>
            {y.visible.map(col => <TableHeaderCell key={col.key}>{col.label}</TableHeaderCell>)}
          </TableRow>
        </TableHeader>
        <TableBody>
          {x.visible.map(row => {
            const counts = cells.get(row.key);
            return (
              <TableRow key={row.key}>
                <TableCell>{row.label}</TableCell>
                {y.visible.map(col => {
                  const count = counts?.get(col.key) ?? 0;
                  const pair = [row, col];
                  const active = selected(props.filters, pair);
                  return (
                    <TableCell key={col.key}>
                      {count || active ? (
                        <ToggleButton size="sm" label={row.label + " · " + col.label + " · " + count}
                          xstyle={[styles.heat(6 + Math.round(22 * count / high)), active && styles.picked]}
                          isPressed={active} onPressedChange={() => props.drill(pair)}>{count}</ToggleButton>
                      ) : <Text color="secondary">0</Text>}
                    </TableCell>
                  );
                })}
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
      <HStack hAlign="end" gap={4} wrap="wrap">{x.pager}{y.pager}</HStack>
    </VStack>
  );
}

export function Records(props: BlockProps & { order?: "groups" }) {
  const { described, rows, fields, order, projection } = props;
  const first = fields[0];
  const ordered = useMemo(() => {
    if (!order) return rows;
    const groups = buckets(props, first);
    if (projection.sort[0]?.sortKey === first.name) {
      const direction = projection.sort[0].direction === "descending" ? -1 : 1;
      groups.sort((a, b) => direction * a.label.localeCompare(b.label));
    }
    return groups.flatMap(group => group.rows);
  }, [order, rows, first, props.refs, props.options, described, projection.sort]);
  const { visible, pager } = useWindowed(ordered, props.solo ? 36 : 12, t("Records"), JSON.stringify([projection.sort, props.filters]));
  const title = projection.columns.find(c => c.key === described.entity.display) ?? { key: idKey, header: described.entity.title };
  const details = fields.flatMap(f => projection.columns.find(c => c.key === f.name && c.key !== title.key) ?? []);
  const grouped = order && details[0]?.key === first.name;
  const shown = grouped ? [details[0], title, ...details.slice(1)] : [title, ...details];
  const starts = new Set(grouped ? visible.filter((row, i) => !i || keyOf(row, first.name) !== keyOf(visible[i - 1], first.name)).map(row => String(row.id)) : []);
  const data = visible.map(row => projection.cells.get(String(row.id))!);
  const columns = tableColumns(shown, data, projection.compact, 0, (column, cells, position) => {
    if (grouped && !position && !starts.has(cells[idKey])) return null;
    if (props.operable && column !== title) {
      const editor = projection.editCell?.(cells[idKey], column.key);
      if (editor) return editor;
    }
    return <ListCell column={column} cells={cells} first={column === title} onSelect={props.onSelect} />;
  });
  const actions = new Map(props.operable ? visible.flatMap(row => {
    const menu = projection.actions?.(row);
    return menu ? [[String(row.id), menu] as const] : [];
  }) : []);
  if (actions.size) columns.splice(shown.indexOf(title) + 1, 0, {
    key: "__actions", header: t("Actions"), width: pixel(86), align: "center",
    renderCell: cells => actions.get(cells[idKey]),
  });
  return (
    <VStack gap={1} xstyle={styles.table}>
      <Table aria-label={labelOf(order ?? "records")} data={data}
        columns={columns} idKey={idKey} density={projection.density} dividers="rows" textOverflow="truncate"
        hasHover plugins={projection.plugins} />
      {pager}
    </VStack>
  );
}

export function BlockBody({ kind, ...props }: BlockProps & { kind: Kind }) {
  switch (kind) {
    case "bars": return <Bars {...props} />;
    case "matrix": return <Matrix {...props} />;
    case "map": return <Suspense fallback={<Text>{t("Loading")}</Text>}><RelationMap {...props} /></Suspense>;
    case "timeline": return <Agenda {...props} />;
    case "board": return <FlowBoard {...props} />;
    case "cards": return <Cards {...props} />;
    case "coverage": return <Coverage {...props} />;
    case "groups": return <Records {...props} order={kind} />;
    case "records": return <Records {...props} />;
  }
}
