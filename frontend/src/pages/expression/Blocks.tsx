import { HStack, VStack } from "@astryxdesign/core/Layout";
import { pixel, Table, TableBody, TableCell, TableHeader, TableHeaderCell, type TableColumn, TableRow, useTableColumnResize } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { borderVars, colorVars, durationVars, easeVars, fontWeightVars, radiusVars, shadowVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { lazy, Suspense, useMemo } from "react";
import type { Kind } from "../../host/viewPlan";
import { t } from "../../i18n";
import { type Cells, idKey, ListCell } from "../ListDetail";
import { tableColumns } from "../listModel";
import { MAX_RESIZE_COLUMN_WIDTH, MIN_RESIZE_COLUMN_WIDTH } from "../surfacePatch";
import { buckets, type BlockProps, keyOf, labelOf, primaryMeasureOf, type Row } from "./data";
import { rollupRows, type ExactTotal } from "./exactMath";
import { Bars, Coverage } from "./Facets";
import { selected } from "./focus";
import { Agenda, Cards, FlowBoard } from "./NativeBlocks";
import { useWindowed } from "./Pager";
import { ExactTotalValue } from "./primitives";

const RelationMap = lazy(() => import("./RelationMap"));

const styles = stylex.create({
  table: { overflowX: "auto", width: "100%" },
  cellButton: {
    width: "100%",
    minWidth: 52,
    justifyContent: "flex-end",
    fontWeight: fontWeightVars["--font-weight-normal"],
    borderRadius: radiusVars["--radius-inner"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: "transparent",
  },
  cellOptimum: {
    backgroundColor: colorVars["--color-background-muted"],
    borderColor: colorVars["--color-border-emphasized"],
    fontWeight: fontWeightVars["--font-weight-medium"],
  },
  cellPicked: {
    backgroundColor: colorVars["--color-accent-muted"],
    borderColor: colorVars["--color-accent"],
    boxShadow: shadowVars["--shadow-inset-selected"],
    fontWeight: fontWeightVars["--font-weight-medium"],
  },
  endText: { textAlign: "end" },
  quietAction: {
    opacity: { default: 0.4, ":hover": 1, ":focus-within": 1 },
    transitionProperty: "opacity",
    transitionDuration: durationVars["--duration-fast"],
    transitionTimingFunction: easeVars["--ease-standard"],
  },
});

type CellStat = { rows: Row[]; total?: ExactTotal };

function Matrix(props: BlockProps) {
  const [a, b] = props.fields;
  const measure = primaryMeasureOf(props.described, props.described.table);
  const source = { ...props, rows: props.universe };
  const x = useWindowed(buckets(source, a), 10, t(a.title));
  const y = useWindowed(buckets(source, b), 7, t(b.title));

  const grid = useMemo(() => {
    const cells = new Map<string, Map<string, CellStat>>();
    const rowLists = new Map<string, Row[]>();
    for (const row of props.rows) {
      const rk = keyOf(row, a.name);
      const ck = keyOf(row, b.name);
      let rowMap = cells.get(rk);
      if (!rowMap) {
        rowMap = new Map();
        cells.set(rk, rowMap);
      }
      let stat = rowMap.get(ck);
      if (!stat) {
        stat = { rows: [] };
        rowMap.set(ck, stat);
      }
      stat.rows.push(row);
      const rList = rowLists.get(rk) ?? [];
      rList.push(row);
      rowLists.set(rk, rList);
    }
    for (const rowMap of cells.values()) {
      for (const stat of rowMap.values()) {
        stat.total = rollupRows(stat.rows, measure);
      }
    }
    const rowTotals = new Map<string, { count: number; total?: ExactTotal; bestCol?: string }>();
    for (const [rk, list] of rowLists) {
      const rowMap = cells.get(rk);
      let bestCol: string | undefined;
      let bestScore = -1n;
      let populatedCols = 0;
      if (rowMap) {
        for (const [ck, stat] of rowMap) {
          if (!stat.rows.length) continue;
          populatedCols += 1;
          const score = stat.total && stat.total.kind !== "mixed" ? stat.total.scaled : BigInt(stat.rows.length);
          if (score > bestScore) {
            bestScore = score;
            bestCol = ck;
          }
        }
      }
      rowTotals.set(rk, {
        count: list.length,
        total: rollupRows(list, measure),
        bestCol: populatedCols >= 2 ? bestCol : undefined,
      });
    }
    return { cells, rowTotals };
  }, [props.rows, a.name, b.name, measure]);

  return (
    <VStack gap={1} xstyle={styles.table}>
      <Table aria-label={t("Pivot matrix")} density="compact">
        <TableHeader>
          <TableRow>
            <TableHeaderCell>
              {t(a.title)} / {t(b.title)}
            </TableHeaderCell>
            {y.visible.map((col) => (
              <TableHeaderCell key={col.key} xstyle={styles.endText}>
                {col.label}
              </TableHeaderCell>
            ))}
            <TableHeaderCell xstyle={styles.endText}>{t("Total")}</TableHeaderCell>
          </TableRow>
        </TableHeader>
        <TableBody>
          {x.visible.map((row) => {
            const rowMap = grid.cells.get(row.key);
            const summary = grid.rowTotals.get(row.key);
            return (
              <TableRow key={row.key}>
                <TableCell>{row.label}</TableCell>
                {y.visible.map((col) => {
                  const stat = rowMap?.get(col.key);
                  const count = stat?.rows.length ?? 0;
                  const pair = [row, col];
                  const active = selected(props.filters, pair);
                  const isBest = !active && summary?.bestCol === col.key && count > 0;
                  const cellTotal = stat?.total;
                  const hasMeasure = Boolean(cellTotal && cellTotal.kind !== "mixed");
                  return (
                    <TableCell key={col.key} xstyle={styles.endText}>
                      {count || active ? (
                        <ToggleButton
                          size="sm"
                          label={row.label + " · " + col.label + " · " + count}
                          xstyle={[styles.cellButton, isBest && styles.cellOptimum, active && styles.cellPicked]}
                          isPressed={active}
                          onPressedChange={() => props.drill(pair)}
                        >
                          {hasMeasure && cellTotal ? (
                            <HStack gap={1} vAlign="center">
                              <ExactTotalValue total={cellTotal} size="xs" compact weight={active || isBest ? "medium" : "normal"} />
                              <Text type="supporting" color="secondary" hasTabularNumbers>
                                ({count})
                              </Text>
                            </HStack>
                          ) : (
                            <Text type="label" hasTabularNumbers>
                              {count}
                            </Text>
                          )}
                        </ToggleButton>
                      ) : (
                        <Text type="supporting" color="secondary" hasTabularNumbers>
                          —
                        </Text>
                      )}
                    </TableCell>
                  );
                })}
                <TableCell xstyle={styles.endText}>
                  {summary?.count ? (
                    <HStack gap={1} hAlign="end" vAlign="center">
                      {summary.total && summary.total.kind !== "mixed" ? (
                        <>
                          <ExactTotalValue total={summary.total} size="xs" compact weight="medium" />
                          <Text type="supporting" color="secondary" hasTabularNumbers>
                            ({summary.count})
                          </Text>
                        </>
                      ) : (
                        <Text type="label" weight="medium" hasTabularNumbers>
                          {summary.count}
                        </Text>
                      )}
                    </HStack>
                  ) : (
                    <Text type="supporting" color="secondary">
                      —
                    </Text>
                  )}
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
      <HStack hAlign="end" gap={4} wrap="wrap">
        {x.pager}
        {y.pager}
      </HStack>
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
    return groups.flatMap((group) => group.rows);
  }, [order, rows, first, props.refs, props.options, described, projection.sort]);
  const { visible, pager } = useWindowed(ordered, props.solo ? 50 : 25, t("Records"), JSON.stringify([projection.sort, props.filters]));
  const title = projection.columns.find((c) => c.key === described.entity.display) ?? { key: idKey, header: described.entity.title };
  const details = fields.flatMap((f) => projection.columns.find((c) => c.key === f.name && c.key !== title.key) ?? []);
  const grouped = order && details[0]?.key === first.name;
  const shown = grouped ? [details[0], title, ...details.slice(1)] : [title, ...details];
  const starts = new Set(
    grouped ? visible.filter((row, i) => !i || keyOf(row, first.name) !== keyOf(visible[i - 1], first.name)).map((row) => String(row.id)) : [],
  );
  const data = visible.map((row) => projection.cells.get(String(row.id))!);
  const columns = tableColumns(shown, data, projection.compact, 0, (column, cells, position) => {
    if (grouped && !position && !starts.has(cells[idKey])) return null;
    if (props.operable && column !== title) {
      const editor = projection.editCell?.(cells[idKey], column.key);
      if (editor) return editor;
    }
    return <ListCell column={column} cells={cells} first={column === title} onSelect={props.onSelect} />;
  });
  const actions = new Map(
    props.operable
      ? visible.flatMap((row) => {
          const menu = projection.actions?.(row);
          return menu ? [[String(row.id), menu] as const] : [];
        })
      : [],
  );
  const hasPrimary = props.operable && visible.some((row) => Boolean(projection.primaryAction?.(row)));
  if (actions.size) {
    columns.push({
      key: "__actions",
      header: "",
      width: pixel(hasPrimary ? 196 : 44),
      resizable: false,
      align: "end",
      renderCell: (cells) => {
        const menu = actions.get(cells[idKey]);
        return menu ? (
          <HStack hAlign="end" xstyle={hasPrimary ? undefined : styles.quietAction}>
            {menu}
          </HStack>
        ) : null;
      },
    });
  }
  const columnResize = useTableColumnResize<Cells>({
    columns: columns as unknown as TableColumn<Record<string, unknown>>[],
    columnWidths: projection.columnWidths,
    onColumnResizeEnd: projection.onColumnResizeEnd,
    minWidth: MIN_RESIZE_COLUMN_WIDTH,
    maxWidth: MAX_RESIZE_COLUMN_WIDTH,
  });
  return (
    <VStack gap={1} xstyle={styles.table}>
      <Table
        aria-label={labelOf(order ?? "records")}
        data={data}
        columns={columns}
        idKey={idKey}
        density={projection.density}
        dividers="grid"
        textOverflow="truncate"
        hasHover
        plugins={projection.onColumnResizeEnd ? { ...projection.plugins, columnResize } : projection.plugins}
      />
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
