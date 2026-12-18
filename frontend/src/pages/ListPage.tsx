import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, LayoutFooter, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { type FieldDefinition, PowerSearch, type PowerSearchFilter, usePowerSearchConfig } from "@astryxdesign/core/PowerSearch";
import { ProgressBar } from "@astryxdesign/core/ProgressBar";
import { Section } from "@astryxdesign/core/Section";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { pixel, Table, type TableColumn, type TablePlugin, useTableColumnResize, useTableSelection, useTableSelectionState, useTableSortable, useTableStickyColumns } from "@astryxdesign/core/Table";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import { AdjustmentsHorizontalIcon, ArrowPathIcon, ArrowsPointingInIcon, ArrowsPointingOutIcon, Bars3BottomLeftIcon, CalendarDaysIcon, ChartBarIcon, MagnifyingGlassIcon, MapIcon, SparklesIcon, SquaresPlusIcon, TableCellsIcon, ViewColumnsIcon } from "@heroicons/react/24/outline";
import { AdjustmentsHorizontalIcon as AdjustmentsHorizontalSolidIcon } from "@heroicons/react/24/solid";
import * as stylex from "@stylexjs/stylex";
import { lazy, type ReactNode, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { HostRefusal, type Read, reread } from "../host";
import { t } from "../i18n";
import { navigate, usePath, useSearch } from "../router";
import { resolveInlineChoiceDot } from "../semantic";
import { hasWorkbenchLens } from "./expression/data";
import { PageTitle, useGutter } from "./frame";
import { type Cells, dotOf, idKey, ListCell, ListDetail, rawOf, toneOf } from "./ListDetail";
import { FilterBar } from "./ListFilters";
import { boardCard, buildFilterChips, formatFilterLabel, type ListProjection, prepareRows, type RawRow, resolveTitleColumn, sortPreparedRows, stuck, tableColumns } from "./listModel";
import { ListOptions } from "./ListOptions";
import type { ListShape } from "./listShape";
import { buildListTablePlugins } from "./listTablePlugins";
import { useListWindow } from "./ListWindow";
import { motionStyles } from "./motion";
import { CellProperty } from "./PropertyField";
import { useSavedViews } from "./SavedViews";
import { MAX_RESIZE_COLUMN_WIDTH, MIN_RESIZE_COLUMN_WIDTH, normalizeSurfaceKey } from "./surfacePatch";
import type { Dot } from "./Transitions";
import { useNestedGroupedRows } from "./useNestedGroupedRows";
import { useSurfacePreferences } from "./useSurfacePreferences";
import { type GanttScale, hasFilters, newView, readView, shownMonth, type ViewSort, type ViewState } from "./view";
import { WorkDesk } from "./WorkDesk";
export type { ListColumn, ListGroup, ListShape, Move } from "./listShape";

const BoardView = lazy(() => import("./BoardView").then((module) => ({ default: module.BoardView })));
const CalendarView = lazy(() => import("./CalendarView").then((module) => ({ default: module.CalendarView })));
const GanttView = lazy(() => import("./GanttView").then((module) => ({ default: module.GanttView })));
const SummaryView = lazy(() => import("./SummaryView").then((module) => ({ default: module.SummaryView })));
const PlanView = lazy(() => import("./PlanView").then((module) => ({ default: module.PlanView })));
const CustomViewSurface = lazy(() => import("./CustomViewSurface").then((module) => ({ default: module.CustomViewSurface })));
const SmartView = lazy(() => import("./expression/SmartView").then((module) => ({ default: module.SmartView })));

type KeySet = Set<string>;
const textKey = "__text";
const compactQuery = "(max-width: 768px), (max-width: 1024px) and (pointer: coarse) and (hover: none)";

const styles = stylex.create({
  headerWrap: { position: "relative" },
  progress: { position: "absolute", insetBlockStart: 0, insetInline: 0 },
  toolbarContainer: { containerName: "toolbar", containerType: "inline-size" },
  toolbarPrimary: { flexBasis: { default: 0, "@container toolbar (max-width: 860px)": "100%" } },
  toolbarEnd: { marginInlineStart: "auto" },
  surface: { backgroundColor: colorVars["--color-background-surface"], "--table-sticky-background": colorVars["--color-background-surface"] },
  tableBox: { minHeight: 0 },
});

type ListViewProps<Answer, Row> = {
  definition: ListShape<Answer, Row>;
  read: Read<Answer>;
  primary?: ReactNode;
  embedded?: boolean;
  smartActions?: ListProjection["actions"];
  primaryRowAction?: ListProjection["primaryAction"];
  quickToggle?: (row: RawRow) => { done: boolean; node: ReactNode } | undefined;
  rowSignal?: ListProjection["rowSignal"];
  canEditSmartCell?: (row: Record<string, unknown>, key: string) => boolean;
  back?: { href: string; label: string };
  exportRef?: { current: (() => { headers: string[]; rows: string[][] }) | null };
};

export function ListView<Answer, Row>({ definition, read, primary, embedded, smartActions, primaryRowAction, quickToggle, rowSignal, canEditSmartCell, back, exportRef }: ListViewProps<Answer, Row>) {
  const currentPath = usePath();
  const currentSearch = useSearch();
  const gutter = useGutter();
  const compactSurface = useMediaQuery(compactQuery);
  const [power, setPower] = useState(false);
  const [viewsOpen, setViewsOpen] = useState(false);
  const hasPeek = Boolean(definition.peekType || definition.detail);
  const onlyActionable = Boolean(definition.peekType) && new URLSearchParams(currentSearch).get("focus") === "mine";
  const [active, setActive] = useState<string | null>(null);
  const [editing, setEditing] = useState<{ id: string; key: string } | null>(null);
  const fallback = useMemo(() => {
    const base = newView(definition.columns.filter((column) => !column.hiddenByDefault).map((column) => column.key));
    if (definition.defaultView == null) return base;
    return readView(typeof definition.defaultView === "string" ? definition.defaultView : JSON.stringify(definition.defaultView), base);
  }, [definition.columns, definition.defaultView]);
  const resolvedSurfaceKey = useMemo(() => definition.surfaceKey || normalizeSurfaceKey(currentPath, new URLSearchParams(currentSearch).get("report") ?? undefined), [currentPath, currentSearch, definition.surfaceKey]);
  const validColumns = useMemo(() => new Set(definition.columns.map((column) => column.key)), [definition.columns]);
  const surfacePrefs = useSurfacePreferences({ surfaceKey: resolvedSurfaceKey, entity: definition.savedViews, fallback, currentSearch, validColumns, lockedColumn: definition.columns[0]?.key });
  const view = surfacePrefs.view;
  const scrollKey = `list-scroll:${currentPath}:${JSON.stringify(view)}:${new URLSearchParams(currentSearch).get("domain") ?? ""}`;
  const update = (next: Partial<ViewState>) => {
    const changed: ViewState = { ...view, ...next, version: 1 };
    const params = new URLSearchParams(currentSearch);
    const hadLens = params.has("lens");
    if (!onlyActionable && !hadLens && JSON.stringify(changed) === JSON.stringify(view)) return;
    surfacePrefs.recordViewEdit(changed);
    params.delete("focus");
    params.delete("lens");
    params.set("view", JSON.stringify(changed));
    navigate(currentPath + "?" + params, history.state);
  };
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set(surfacePrefs.collapsedGroups));
  const collapsedSyncRef = useRef("");
  useEffect(() => {
    const signature = `${resolvedSurfaceKey}:${[...surfacePrefs.collapsedGroups].join("\0")}`;
    if (collapsedSyncRef.current === signature) return;
    collapsedSyncRef.current = signature;
    setCollapsed(new Set(surfacePrefs.collapsedGroups));
  }, [resolvedSurfaceKey, surfacePrefs.collapsedGroups]);
  const changeCollapsed = useCallback((updater: (previous: KeySet) => KeySet) => {
    setCollapsed((previous) => {
      const next = updater(previous);
      collapsedSyncRef.current = `${resolvedSurfaceKey}:${[...next].join("\0")}`;
      surfacePrefs.updateCollapsedGroups(next);
      return next;
    });
  }, [resolvedSurfaceKey, surfacePrefs.updateCollapsedGroups]);
  const [failure, setFailure] = useState("");
  const moveFailed = (refused: Error) => {
    if (refused instanceof HostRefusal && refused.reasonCode === "stale_revision") reread();
    setFailure(refused.message);
  };
  const group = definition.groups?.find((candidate) => candidate.key === view.group);
  const subGroup = group && view.subGroup !== "none" && view.subGroup !== group.key ? definition.groups?.find((candidate) => candidate.key === view.subGroup) : undefined;
  const activeGroup = group?.key ?? "none";
  const activeSubGroup = subGroup?.key ?? "none";
  const lanes = definition.board;
  const legacyWorkbenchLens = new URLSearchParams(currentSearch).get("lens") === "workbench";
  const hasSmartWorkbench = Boolean(definition.smart && hasWorkbenchLens(definition.smart.described));
  const hasWorkbench = Boolean(definition.custom || hasSmartWorkbench);
  const duty = (definition.defaultView as { inbox?: { disabled?: boolean } } | undefined)?.inbox;
  const hasDeclaredDuty = Boolean(duty && !duty.disabled);
  const wantsWorkbench = view.layout === "workbench" || view.layout === "custom" || (view.layout === "smart" && legacyWorkbenchLens);
  const workbenchCustom = wantsWorkbench && definition.custom ? definition.custom : undefined;
  const workbenchSmart = wantsWorkbench && !workbenchCustom && hasSmartWorkbench ? definition.smart : undefined;
  const board = view.layout === "board" ? lanes : undefined;
  const calendar = view.layout === "calendar" && definition.calendar?.fields.length ? definition.calendar : undefined;
  const gantt = view.layout === "gantt" && definition.gantt ? definition.gantt : undefined;
  const summary = view.layout === "summary" && definition.summary ? definition.summary : undefined;
  const plan = view.layout === "plan" && definition.plan ? definition.plan : undefined;
  const smart = view.layout === "smart" && !legacyWorkbenchLens && definition.smart ? definition.smart : undefined;
  const activeSmart = workbenchSmart ?? smart;
  const activeLayout: ViewState["layout"] = workbenchCustom || workbenchSmart ? "workbench" : board ? "board" : calendar ? "calendar" : gantt ? "gantt" : summary ? "summary" : plan ? "plan" : smart ? "smart" : "table";
  const dateField = calendar ? (calendar.fields.find((field) => field.key === view.dates) ?? calendar.fields[0]).key : "";
  const orderedColumns = useMemo(() => {
    const ordered = view.columns.flatMap((key) => definition.columns.find((column) => column.key === key) ?? []);
    const shownColumns = ordered.filter((column, position) => position === 0 || (column.key !== activeGroup && column.key !== activeSubGroup));
    return shownColumns.length ? shownColumns : definition.columns.slice(0, 1);
  }, [definition.columns, view.columns, activeGroup, activeSubGroup]);
  const titleColumn = useMemo(
    () => resolveTitleColumn(definition.columns, orderedColumns, definition.displayKey) ?? orderedColumns[0],
    [definition.columns, orderedColumns, definition.displayKey],
  );

  const chips = useMemo(() => buildFilterChips(orderedColumns), [orderedColumns]);
  const fields = useMemo(
    () =>
      definition.columns
        .filter((column) => column.kind !== "member" || column.options)
        .map((column) => ({
          key: column.key,
          label: t(column.header),
          type: column.options ? "enum" : column.boolean ? "boolean" : column.kind === "time" || column.kind === "date" ? "date" : column.kind === "enum" ? "enum" : column.kind === "number" || column.kind === "money" || column.kind === "percent" ? "number" : "string",
          enumValues: column.options ?? column.choices?.map((choice) => ({ value: choice, label: t(choice) })),
        }))
        .concat({ key: textKey, label: t("Any text"), type: "string", enumValues: undefined }),
    [definition],
  );
  const { config: fieldConfig, applyFilters } = usePowerSearchConfig(fields as ReadonlyArray<FieldDefinition>);
  const config = useMemo(() => ({ ...fieldConfig, contentSearchFieldKey: textKey }), [fieldConfig]);
  const textField = config.fields.find((field) => field.key === textKey);
  const textOperator = textField?.defaultOperator ?? textField?.operators[0]?.key ?? "";
  const tokens = view.search ? [...view.filters, { field: textKey, operator: textOperator, value: { type: "string" as const, value: view.search } }] : view.filters;
  const filterLabel = (filter: PowerSearchFilter) => formatFilterLabel(definition.columns, filter);

  const all = useMemo(
    () => (read.status === "ready" ? prepareRows({ data: read.data, definition, group, subGroup, board: activeSmart ? lanes : board, calendar, gantt, dateField, currentSearch, view }) : []),
    [read, definition, group, subGroup, board, activeSmart, lanes, calendar, gantt, dateField, currentSearch, view],
  );
  const rowOf = useMemo(() => new Map(all.map((entry) => [entry.cells[idKey], entry.row])), [all]);
  const actionableTotal = useMemo(() => (rowSignal ? all.filter((entry) => rowSignal(entry.row as RawRow)?.needsMe).length : 0), [all, rowSignal]);
  const baseShown = useMemo(() => {
    if (definition.remote === "all") return sortPreparedRows(all, view.sort, group?.order, subGroup?.order);
    const query = definition.remote === "search" ? "" : view.search.trim().toLowerCase();
    const searched = query ? all.filter((entry) => definition.columns.some((column) => (entry.cells[column.key] ?? "").toLowerCase().includes(query))) : all;
    const passing = new Set((applyFilters(view.filters, searched.map((entry) => entry.raw) as never) as RawRow[]).map((raw) => raw[idKey]));
    return sortPreparedRows(searched.filter((entry) => passing.has(entry.cells[idKey])), view.sort, group?.order, subGroup?.order);
  }, [all, view.filters, view.search, view.sort, group, subGroup, applyFilters, definition.columns, definition.remote]);

  const shown = useMemo(() => {
    if (!rowSignal) return baseShown;
    const urg = (cells: Cells) => rowSignal(rowOf.get(cells[idKey]) as RawRow)?.urgency ?? 0;
    const mine = (cells: Cells) => Boolean(rowSignal(rowOf.get(cells[idKey]) as RawRow)?.needsMe);
    if (actionableTotal > 0 && view.sort.length === 0 && activeGroup === "none") {
      return [...baseShown.filter(mine).sort((a, b) => urg(b) - urg(a)), ...baseShown.filter((c) => !mine(c))];
    }
    return baseShown;
  }, [baseShown, rowSignal, rowOf, actionableTotal, view.sort.length, activeGroup]);

  if (exportRef) exportRef.current = () => ({ headers: orderedColumns.map((column) => t(column.header)), rows: shown.map((cells) => orderedColumns.map((column) => cells[column.key] ?? "")) });
  const groupDotFor = useCallback((groupKey: string) => (cells: Cells): Dot | undefined => {
    const explicit = cells[dotOf(groupKey)] as Dot | undefined;
    if (explicit) return explicit;
    const raw = cells[rawOf(groupKey)];
    if (!raw) return undefined;
    let parsed: unknown = raw;
    try { parsed = JSON.parse(raw); } catch { parsed = raw; }
    return typeof parsed === "string" && parsed ? resolveInlineChoiceDot(undefined, parsed, cells[toneOf(groupKey)] || undefined, groupKey) : undefined;
  }, []);
  const primaryGroup = useMemo(() => group ? { label: group.label, of: (cells: Cells) => cells.__group, order: group.order, dotOf: groupDotFor(group.key) } : undefined, [group, groupDotFor]);
  const secondaryGroup = useMemo(() => subGroup ? { label: subGroup.label, of: (cells: Cells) => cells.__subGroup, order: subGroup.order, dotOf: groupDotFor(subGroup.key) } : undefined, [subGroup, groupDotFor]);
  const getRowKey = useCallback((cells: Cells) => cells[idKey], []);
  const grouped = useNestedGroupedRows<Cells>({
    data: shown, primary: primaryGroup, secondary: secondaryGroup, collapsedGroups: collapsed, getRowKey, firstColumnKey: orderedColumns[0]?.key, hasSelection: Boolean(definition.bulk),
    onToggleGroup: (key) => changeCollapsed((previous) => {
      const next = new Set(previous);
      if (!next.delete(key)) { next.add(key); for (const childKey of grouped.childrenOf(key)) next.add(childKey); }
      return next;
    }),
  });
  const isHeader = grouped.isHeader;

  const { selectionConfig } = useTableSelectionState<Cells>({ data: shown, idKey, selectedKeys: selected, setSelectedKeys: setSelected });
  const selection = useTableSelection<Cells>({ ...selectionConfig, getRowLabel: (cells) => cells[orderedColumns[0]?.key] || cells[idKey], hasRowHighlight: false });
  const sortable = useTableSortable<Cells>({ sort: view.sort, onSortChange: (sort: ViewSort[]) => update({ sort }), allowUnsortedState: true, isMultiSortEnabled: true });
  const keys = orderedColumns.map((column) => column.key);
  const sticky = useTableStickyColumns<Cells>({ startKeys: stuck(compactSurface ? "none" : view.stickyStart, keys, false), endKeys: stuck(compactSurface ? "none" : view.stickyEnd, keys, true) });
  const chosen = shown.filter((cells) => selected.has(cells[idKey])).map((cells) => cells[idKey]);

  const { canEditCellAt, activation, frame, advanceCell } = buildListTablePlugins({
    orderedColumns, shown, rowOf, hasPeek, active, setActive, editing, setEditing, canEditSmartCell, grouped: Boolean(group), isHeader,
  });

  const groupDepth = subGroup ? 2 : group ? 1 : 0;
  const columns = tableColumns(orderedColumns, shown, compactSurface, groupDepth, (column, cells, position) => {
    if (group && isHeader(cells)) return null;
    const row = rowOf.get(cells[idKey]);
    const quick = position === 0 && row && quickToggle ? quickToggle(row as RawRow) : undefined;
    return column.edit && row && editing?.id === cells[idKey] && editing.key === column.key && canEditCellAt(cells[idKey], column)
      ? <CellProperty edit={column.edit} row={row} close={() => setEditing(null)} onTab={(shift) => advanceCell(cells[idKey], column.key, shift)} />
      : <ListCell column={column} cells={cells} first={position === 0} leading={quick?.node} completed={quick?.done} onPeek={position === 0 && hasPeek ? setActive : undefined} />;
  });
  if (primaryRowAction && shown.some((c) => Boolean(rowOf.get(c[idKey]) && primaryRowAction(rowOf.get(c[idKey]) as RawRow)))) {
    columns.push({ key: "__primary", header: "", width: pixel(176), resizable: false, align: "end", renderCell: (c) => (group && isHeader(c) ? null : rowOf.get(c[idKey]) ? <HStack hAlign="end">{primaryRowAction(rowOf.get(c[idKey]) as RawRow)}</HStack> : null) });
  }
  const columnResize = useTableColumnResize<Cells>({ columns: columns as unknown as TableColumn<Record<string, unknown>>[], columnWidths: surfacePrefs.columnWidths, onColumnResizeEnd: surfacePrefs.updateColumnWidths, minWidth: MIN_RESIZE_COLUMN_WIDTH, maxWidth: MAX_RESIZE_COLUMN_WIDTH });
  const sortIndicator: TablePlugin<Cells> = { transformHeaderCell: (props) => ({ ...props, xstyle: [...props.xstyle, stylex.defaultMarker()] }) };
  const rows = group ? grouped.data : shown;
  const groupRows = useMemo(() => group ? rows.map(isHeader) : undefined, [group, rows, isHeader]);
  const { first, last, plugin: windowing } = useListWindow<Cells>({ count: rows.length, groupRows, density: view.density, scrollKey, ready: read.status, page: definition.page });

  const saved = useSavedViews({ entity: definition.savedViews ?? "", view, fallback, columnCount: definition.columns.length, filterLabel, compact: compactSurface, activeSavedId: surfacePrefs.activeSavedId });
  const params = new URLSearchParams(currentSearch);
  const dirty = hasFilters(view, params.get("domain"));
  const total = definition.page?.total ?? all.length;
  const unfiltered = definition.remote ? definition.unfiltered : definition.page?.hasMore ? undefined : all.length;
  const matched = definition.remote === "all" || !dirty ? total : shown.length;
  const count = dirty && unfiltered !== undefined ? `${matched} / ${unfiltered}`
    : `${matched}${definition.page?.hasMore && definition.remote !== "all" ? "+" : ""}`;
  const clearAll = () => {
    params.delete("domain");
    params.set("view", JSON.stringify({ ...view, filters: [], search: "" }));
    void navigate(currentPath + "?" + params, history.state);
  };
  const resetToDefault = () => {
    surfacePrefs.resetSurfacePatch();
    setCollapsed(new Set());
    const nextParams = new URLSearchParams(currentSearch);
    if (nextParams.has("view")) {
      if (view.filters.length > 0 || view.search) nextParams.set("view", JSON.stringify({ ...fallback, filters: view.filters, search: view.search, month: view.month }));
      else nextParams.delete("view");
      void navigate(currentPath + (nextParams.size ? "?" + nextParams : ""), history.state);
    }
  };
  const selectFocus = (mine: boolean) => {
    if (mine) params.set("focus", "mine");
    else params.delete("focus");
    setActive(null); setSelected(new Set());
    void navigate(currentPath + (params.size ? "?" + params : ""), history.state);
  };
  const powerLabel = power ? t("Switch to filter chips") : t("Advanced search");
  const powerToggle = <ToggleButton label={powerLabel} tooltip={powerLabel} isIconOnly size="sm" isPressed={power}
    icon={<Icon icon={AdjustmentsHorizontalIcon} size="sm" />} pressedIcon={<Icon icon={AdjustmentsHorizontalSolidIcon} size="sm" />} onPressedChange={setPower} />;
  const filterBar = (
    <FilterBar chips={chips} filters={view.filters} onFilters={(filters) => update({ filters })}
      search={view.search} onSearch={(search) => update({ search })} count={count} onClear={dirty ? clearAll : undefined} compact={compactSurface} />
  );
  const onGroups = (primary: string, secondary: string) => {
    const nextSub = primary === "none" || secondary === primary ? "none" : secondary;
    update({ group: primary, subGroup: nextSub });
    changeCollapsed(() => new Set());
  };
  const allGroupsCollapsed = grouped.allKeys.length > 0 && grouped.allKeys.every((key) => collapsed.has(key));
  const collapseActions = useMemo(() => ({
    allCollapsed: allGroupsCollapsed,
    hasSubGroups: Boolean(subGroup && grouped.l2Keys.length > 0),
    onExpandAll: () => changeCollapsed(() => new Set()),
    onExpandLevelOne: () => changeCollapsed(() => new Set(grouped.l2Keys)),
    onCollapseAll: () => changeCollapsed(() => new Set(grouped.allKeys)),
  }), [allGroupsCollapsed, changeCollapsed, subGroup, grouped.l2Keys, grouped.allKeys]);
  const bulk = !onlyActionable && definition.bulk?.(chosen, () => setSelected(new Set()));
  const ready = read.status === "ready";
  const empty = ready && shown.length === 0;
  const hasAlternateViews = Boolean(hasWorkbench || lanes || definition.calendar?.fields.length || definition.gantt || definition.summary || definition.plan || definition.smart);
  const toolbar = onlyActionable || definition.columns.length > 0 && read.status !== "error" && read.status !== "refused"
    && (!empty || dirty || definition.remote === "search" || hasAlternateViews);

  const activeCells = active ? shown.find((cells) => cells[idKey] === active) : undefined;
  const activeUnscheduled = Boolean(active && gantt?.unscheduled.some((item) => item.id === active));
  useEffect(() => {
    if (active && ready && !activeCells && !activeUnscheduled) setActive(null);
  }, [active, ready, activeCells, activeUnscheduled]);

  const smartCells = useMemo(() => new Map(activeSmart ? shown.map((cells) => [cells[idKey], cells]) : []), [activeSmart, shown]);
  const editSmartCell: ListProjection["editCell"] = canEditSmartCell && read.status === "ready" ? (id, key, onSaved) => {
    const row = rowOf.get(id);
    const edit = definition.columns.find((column) => column.key === key)?.edit;
    return row && edit && canEditSmartCell(row as Record<string, unknown>, key)
      ? <CellProperty edit={edit} row={row} open={false} onSaved={onSaved} /> : null;
  } : undefined;
  const rawShownRecords = useMemo(
    () => (workbenchCustom || plan || activeSmart ? shown.flatMap((cells) => { const r = rowOf.get(cells[idKey]); return r ? [r as Record<string, unknown>] : []; }) : []),
    [workbenchCustom, plan, activeSmart, shown, rowOf],
  );
  const workbenchLabel = definition.custom?.descriptor.title ? t(definition.custom.descriptor.title) : t("Workbench");

  return (
    <>
      <Layout
        height="fill"
        padding={0}
        xstyle={styles.surface}
        header={
          <LayoutHeader label={t("List filters and actions")}>
            <VStack gap={0} xstyle={styles.headerWrap}>
              {!onlyActionable && definition.page?.loading && <ProgressBar label={t("Loading…")} isLabelHidden isIndeterminate xstyle={styles.progress} />}
              <Section variant="transparent" padding={embedded ? 0 : gutter} paddingBlockStart={embedded ? 0 : 3} paddingBlockEnd={3} xstyle={styles.toolbarContainer}>
                <VStack gap={3}>
                  {!embedded && <PageTitle title={t(definition.title)} back={back && { href: back.href, label: t(back.label) }} actions={!onlyActionable && (!empty || dirty || Boolean(board) || Boolean(calendar) || Boolean(gantt) || Boolean(plan) || Boolean(workbenchCustom) || Boolean(activeSmart)) && primary} />}
                  {(toolbar || embedded) && (
                    <HStack gap={3} vAlign="center" wrap="wrap" minHeight={30}>
                      <StackItem size="fill" xstyle={!onlyActionable ? styles.toolbarPrimary : undefined}>
                        {onlyActionable ? <ToggleButton size="sm" label={t("Focus actionable")} isPressed onPressedChange={selectFocus}>{t("Focus actionable")}</ToggleButton> : power ? (
                          <PowerSearch config={config} filters={tokens} label={t("Filter")} placeholder={t("Search or filter by any column")} resultCount={count}
                            onChange={(next) => {
                              const text = next.filter((filter) => filter.field === textKey).at(-1)?.value;
                              update({ filters: next.filter((filter) => filter.field !== textKey), search: text?.type === "string" ? text.value : "" });
                            }} />
                        ) : filterBar}
                      </StackItem>
                      <HStack gap={2} vAlign="center" wrap="wrap" xstyle={styles.toolbarEnd}>
                        {!onlyActionable && definition.peekType && (activeLayout === "table" || activeLayout === "workbench") && (hasWorkbench || hasDeclaredDuty || actionableTotal > 0) && (
                          <ToggleButton size="sm" label={t("Focus actionable")} isPressed={false} onPressedChange={selectFocus}>{t("Focus actionable")}</ToggleButton>
                        )}
                        <IconButton label={t("Refresh")} tooltip={t("Refresh")} variant="ghost" size="sm" icon={<Icon icon={ArrowPathIcon} size="sm" />} onClick={reread} />
                        {!onlyActionable && powerToggle}
                        {(!onlyActionable || !compactSurface) && <><Divider orientation="vertical" />
                        <HStack gap={1} vAlign="center" wrap="wrap" role="group" aria-label={t("View options")}>
                          {hasAlternateViews && (
                            <SegmentedControl size="sm" label={t("Layout")} value={activeLayout} onChange={(layout) => update({ layout: layout as ViewState["layout"], lanes: lanes?.key ?? view.lanes })}>
                              {hasWorkbench && <SegmentedControlItem value="workbench" label={workbenchLabel} icon={<Icon icon={SquaresPlusIcon} size="sm" />} />}
                              {definition.smart && <SegmentedControlItem value="smart" label={t("Smart")} icon={<Icon icon={SparklesIcon} size="sm" />} />}
                              <SegmentedControlItem value="table" label={t("Table")} icon={<Icon icon={TableCellsIcon} size="sm" />} />
                              {lanes && <SegmentedControlItem value="board" label={t("Board")} icon={<Icon icon={ViewColumnsIcon} size="sm" />} />}
                              {Boolean(definition.gantt) && <SegmentedControlItem value="gantt" label={t("Gantt")} icon={<Icon icon={Bars3BottomLeftIcon} size="sm" />} />}
                              {Boolean(definition.calendar?.fields.length) && <SegmentedControlItem value="calendar" label={t("Calendar")} icon={<Icon icon={CalendarDaysIcon} size="sm" />} />}
                              {Boolean(definition.plan) && <SegmentedControlItem value="plan" label={t("Plan")} icon={<Icon icon={MapIcon} size="sm" />} />}
                              {Boolean(definition.summary) && <SegmentedControlItem value="summary" label={t("Summary")} icon={<Icon icon={ChartBarIcon} size="sm" />} />}
                            </SegmentedControl>
                          )}
                          {!onlyActionable && group && grouped.l1Keys.length > 0 && activeLayout === "table" && (
                            <Button label={allGroupsCollapsed ? t("Expand all") : t("Collapse all")} variant="ghost" size="sm"
                              icon={<Icon icon={allGroupsCollapsed ? ArrowsPointingOutIcon : ArrowsPointingInIcon} size="sm" />}
                              onClick={allGroupsCollapsed ? collapseActions.onExpandAll : collapseActions.onCollapseAll} />
                          )}
                          {!onlyActionable && <ListOptions view={view} update={update} columns={definition.columns} locked={orderedColumns[0]?.key ?? ""} defaults={fallback.columns}
                            groups={definition.groups ?? []} onGroups={onGroups} collapseActions={collapseActions}
                            hasCustomWidths={surfacePrefs.hasCustomWidths} onResetWidths={surfacePrefs.resetColumnWidths} compact={compactSurface} />}
                          {!onlyActionable && surfacePrefs.hasCustomViewPatch && (
                            <Button label={t("Reset to default")} variant="ghost" size="sm" onClick={resetToDefault} />
                          )}
                          {!onlyActionable && definition.savedViews && (
                            <>
                              {saved.createButton}
                              <ToggleButton label={t("Saved views")} tooltip={t("Saved views")} isIconOnly size="sm" isPressed={viewsOpen}
                                icon={<Icon icon={saved.toggleIcons.off} size="sm" />} pressedIcon={<Icon icon={saved.toggleIcons.on} size="sm" />}
                                onPressedChange={setViewsOpen} />
                            </>
                          )}
                        </HStack></>}
                        {embedded && primary}
                      </HStack>
                    </HStack>
                  )}
                  {!onlyActionable && definition.savedViews && (
                    <VStack ref={(node) => { if (node) node.inert = !viewsOpen; }} aria-hidden={!viewsOpen || undefined}
                      xstyle={[motionStyles.collapseGrid, viewsOpen && motionStyles.collapseOpen]}>
                      <VStack xstyle={motionStyles.collapseInner}>{saved.bar}</VStack>
                    </VStack>
                  )}
                  {!onlyActionable && saved.unsaved}
                </VStack>
              </Section>
            </VStack>
          </LayoutHeader>
        }
        footer={bulk && <LayoutFooter padding={0}>{bulk}</LayoutFooter>}
        content={
          <Layout
            height="fill"
            padding={0}
            end={!compactSurface && !onlyActionable && hasPeek ? (
              <ListDetail recordType={definition.peekType} surfaceKey={resolvedSurfaceKey} activeId={active} columns={definition.columns}
                title={titleColumn} cells={activeCells} actions={activeCells ? definition.detail?.(activeCells[idKey]) : undefined}
                surface="panel" onClose={() => setActive(null)} />
            ) : undefined}
            content={
              <LayoutContent role="main" padding={0} label={t(definition.title)}>
            {onlyActionable ? (
              <VStack paddingInline={gutter} paddingBlockEnd={gutter}><WorkDesk object={definition.peekType} /></VStack>
            ) : <>
            {read.status === "loading" && !activeSmart && (
              <VStack gap={2} paddingInline={gutter}>
                {[0, 1, 2, 3, 4, 5].map((index) => <Skeleton key={index} height={32} index={index} />)}
              </VStack>
            )}
            {read.status === "error" && (
              <VStack paddingInline={gutter}>
                <Banner status="error" title={t("This list could not be loaded")} description={read.reason || t("Reload the page to try again.")} endContent={<Button label={t("Retry")} variant="ghost" size="sm" onClick={reread} />} />
              </VStack>
            )}
            {read.status === "refused" && <EmptyState headingLevel={2} title={t("You cannot see this list")} description={read.reason || t("Ask an administrator of this workspace for access.")} />}
            {ready && shown.length === 0 && !dirty && !calendar && !board && !gantt && !summary && !plan && !workbenchCustom && !activeSmart && <EmptyState headingLevel={2} title={t("Nothing here yet")} description={t(definition.about)} actions={definition.emptyActions ?? primary} />}
            {ready && shown.length === 0 && dirty && !calendar && !board && !gantt && !summary && !plan && !workbenchCustom && !activeSmart && (
              <EmptyState headingLevel={2} icon={<Icon icon={MagnifyingGlassIcon} size="lg" />} title={t("No matches")}
                description={t("Try clearing a filter, or switch to advanced search to build a broader query.")}
                actions={<><Button label={t("Clear all")} onClick={clearAll} /><Button label={t("Advanced search")} variant="secondary" onClick={() => setPower(true)} /></>} />
            )}
            {ready && definition.banner && <VStack paddingInline={gutter} paddingBlockEnd={3}>{definition.banner}</VStack>}
            {Boolean(definition.notices?.length) && (
              <VStack gap={2} paddingInline={gutter} paddingBlockEnd={3}>
                {definition.notices?.map((cap) => <Banner key={cap} status="info" title={t("{capability} not connected").replace("{capability}", t(cap))} />)}
              </VStack>
            )}
            {failure && (
              <VStack paddingInline={gutter} paddingBlockEnd={4} xstyle={motionStyles.bannerEnter}>
                <Banner status="error" title={t("Not saved")} description={failure} />
              </VStack>
            )}
            {ready && board && (
              <Suspense fallback={<VStack gap={2} paddingInline={gutter}><Skeleton height={240} /></VStack>}>
                <BoardView
                  columns={board.lanes}
                  page={definition.page}
                  total={board.total?.label}
                  selectedId={active}
                  onSelect={hasPeek ? setActive : undefined}
                  cards={shown.map((cells) => {
                    const card = boardCard(cells, orderedColumns, definition.columns, cells.__lane, { displayKey: definition.displayKey, laneKey: board.key });
                    const raw = rowOf.get(cells[idKey]);
                    const actNode = primaryRowAction && raw ? primaryRowAction(raw as RawRow) : undefined;
                    return actNode ? { ...card, actions: actNode } : card;
                  })}
                  accepts={board.accepts}
                  onCreate={board.create}
                  onMove={board.move && ((id, to) => { setFailure(""); return board.move?.(id, to).catch((err: Error) => { moveFailed(err); throw err; }); })}
                />
              </Suspense>
            )}
            {ready && calendar && (
              <Suspense fallback={<VStack gap={2} paddingInline={gutter}><Skeleton height={240} /></VStack>}>
                <CalendarView
                  month={shownMonth(view)}
                  field={dateField}
                  fields={calendar.fields}
                  onMonth={(month) => update({ month })}
                  onField={(dates) => update({ dates })}
                  onCreate={calendar.create && ((day) => calendar.create?.(dateField, day))}
                  page={definition.page}
                  items={shown.map((cells) => ({ id: cells[idKey], day: cells.__day, title: (titleColumn && cells[titleColumn.key]) || cells[idKey], href: cells.__href }))}
                  accepts={calendar.accepts}
                  onMove={calendar.move && ((id, day) => { setFailure(""); calendar.move?.(id, dateField, day).catch(moveFailed); })}
                />
              </Suspense>
            )}
            {ready && gantt && (
              <Suspense fallback={<VStack gap={2} paddingInline={gutter}><Skeleton height={240} /></VStack>}>
                <GanttView
                  month={shownMonth(view)} scale={view.scale} startField={gantt.startField} endField={gantt.endField} fields={gantt.fields}
                  grouped={Boolean(group)} groupOrder={group?.order} activeId={active} page={definition.page} unscheduled={gantt.unscheduled}
                  onMonth={(month) => update({ month })} onScale={(scale: GanttScale) => update({ scale })} onStartField={(dates) => update({ dates })} onEndField={(until) => update({ until })} onSelect={setActive}
                  items={shown.filter((cells) => Boolean(cells.__start && cells.__end)).map((cells) => ({ id: cells[idKey], title: (titleColumn && cells[titleColumn.key]) || cells[idKey], start: cells.__start, end: cells.__end, after: cells.__after || undefined, group: cells.__group || undefined, dot: (cells.__ganttDot || undefined) as Dot | undefined, href: cells.__href }))}
                  accepts={gantt.accepts}
                  onMove={gantt.move && ((id, start, end) => { setFailure(""); return gantt.move?.(id, gantt.startField, gantt.endField, start, end).catch((err: Error) => { moveFailed(err); throw err; }); })}
                />
              </Suspense>
            )}
            {ready && summary && (
              <Suspense fallback={<VStack gap={2} paddingInline={gutter}><Skeleton height={240} /></VStack>}>
                <SummaryView described={summary.described} listPath={summary.listPath} view={view} baseDomain={summary.baseDomain} options={summary.options} update={update} />
              </Suspense>
            )}
            {ready && plan && (
              <Suspense fallback={<VStack gap={2} paddingInline={gutter}><Skeleton height={240} /></VStack>}>
                <PlanView described={plan.described} rows={rawShownRecords}
                  refs={plan.refs} rowActions={plan.rowActions} observations={plan.observations} options={plan.options} activeId={active} onSelect={setActive} />
              </Suspense>
            )}
            {ready && workbenchCustom && (
              <Suspense fallback={<VStack gap={2} paddingInline={gutter}><Skeleton height={240} /></VStack>}>
                <VStack height="100%" paddingInline={gutter} paddingBlockEnd={gutter}><CustomViewSurface descriptor={workbenchCustom.descriptor} surface="list" described={workbenchCustom.described} actions={workbenchCustom.actions} observations={workbenchCustom.observations} activeId={active} onSelect={setActive} records={rawShownRecords} /></VStack>
              </Suspense>
            )}
            {(ready || read.status === "loading") && activeSmart && (
              <Suspense fallback={<VStack gap={2} paddingInline={gutter}><Skeleton height={240} /></VStack>}>
                <SmartView mode={workbenchSmart ? "workbench" : "smart"} described={activeSmart.described} rows={rawShownRecords} refs={activeSmart.refs} options={activeSmart.options} activeId={active} onSelect={setActive} page={definition.page}
                  initialTab={surfacePrefs.smartTab} onTabChange={surfacePrefs.updateSmartTab}
                  projection={{ columns: definition.columns, cells: smartCells, loading: !ready, compact: compactSurface, density: view.density,
                    plugins: { sortable, sortIndicator, activation }, sort: view.sort, columnWidths: surfacePrefs.columnWidths, onColumnResizeEnd: surfacePrefs.updateColumnWidths,
                    actions: smartActions, primaryAction: primaryRowAction, rowSignal, editCell: editSmartCell,
                    total: lanes?.total, partial: definition.page?.hasMore }}
                  ledger={(activeSmart.described.entity.ledger?.balances?.length || activeSmart.described.entity.balanceOf) && definition.summary ? (
                    <SummaryView described={definition.summary.described} listPath={definition.summary.listPath} view={view}
                      baseDomain={definition.summary.baseDomain} options={definition.summary.options} update={update} />
                  ) : undefined} />
              </Suspense>
            )}
            {ready && shown.length > 0 && !board && !calendar && !gantt && !summary && !plan && !workbenchCustom && !activeSmart && (
              <VStack key="table" height="100%" paddingInline={gutter} paddingBlockEnd={gutter} xstyle={[styles.tableBox, motionStyles.fadeEnter]}>
                <Table
                  data={rows.slice(first, last)}
                  columns={columns}
                  idKey={group ? grouped.idKey : idKey}
                  rowIndexStart={first + 1}
                  rowCount={definition.remote === "all" ? definition.page?.total : undefined}
                  density={view.density}
                  dividers="grid"
                  textOverflow="truncate"
                  hasHover
                  plugins={{ ...(definition.bulk ? { selection } : {}), sortable, sortIndicator, sticky, columnResize, activation, ...(group ? { grouped: grouped.plugin } : {}), frame, windowing }}
                />
              </VStack>
            )}
            </>}
              </LayoutContent>
            }
          />
        }
      />
      {compactSurface && !onlyActionable && hasPeek && (
        <ListDetail recordType={definition.peekType} surfaceKey={resolvedSurfaceKey} activeId={active} columns={definition.columns} title={titleColumn}
          cells={activeCells} actions={activeCells ? definition.detail?.(activeCells[idKey]) : undefined} surface="drawer" onClose={() => setActive(null)} />
      )}
      {saved.dialogs}
    </>
  );
}
