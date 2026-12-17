import type { Api } from "../../host";
import { t } from "../../i18n";
import { dimension, firstBlock, slots, temporal, type Block, type Kind, type Plan } from "../../host/viewPlan";
import type { Described } from "../describe";
import type { ListProjection, RowActionSignal } from "../listModel";
import type { Options } from "../options";
import { plain, present } from "../values";
import { newView, readView } from "../view";
import { detectConservation, rollupRows, type ConservationBalance } from "./exactMath";
import { valueKey, type Slice } from "./focus";
import type { MetricItem } from "./primitives";

export type Row = Record<string, unknown>;
export type Field = Api.FieldInfo;
export type Bucket = Slice & { rows: Row[] };
export type Surface = {
  projection: ListProjection;
  described: Described;
  rows: Row[];
  refs?: Api.RecordPage["refs"];
  options: Options;
  activeId: string | null;
  onSelect: (id: string) => void;
};
export type BlockProps = Surface & {
  solo?: boolean;
  operable?: boolean;
  fields: Field[];
  filters: Slice[];
  universe: Row[];
  drill: (slices: Slice[]) => void;
};

const nonAdditiveName =
  /(?:^|_)(?:idx|index|seq|sequence|rate|factor|numerator|denominator|ratio|percent|version|level|priority|sort|hours|minutes|days|sla|target|age|leadtime|score|capacity)(?:$|_)|(?:hours|minutes|days|rate|ratio|percent|score)$/i;

export function primaryMeasureOf(described: Described, fields: readonly Field[]): Field | undefined {
  const moneyField = fields.find((f) => f.type === "money" && !nonAdditiveName.test(f.name));
  if (moneyField) return moneyField;
  const qtyField = fields.find((f) => f.type === "quantity" && !nonAdditiveName.test(f.name));
  if (qtyField) return qtyField;
  return fields.find(
    (f) =>
      (f.type === "decimal" || f.type === "integer") &&
      f.name !== described.entity.display &&
      !nonAdditiveName.test(f.name),
  );
}

export function actionableCountOf(rows: readonly Row[], signalOf?: (row: Row) => RowActionSignal | undefined): number {
  if (!signalOf) return 0;
  let count = 0;
  for (const row of rows) {
    if (signalOf(row)?.needsMe) count += 1;
  }
  return count;
}

export function rankWorkbenchRows(rows: readonly Row[], signalOf?: (row: Row) => RowActionSignal | undefined): Row[] {
  if (!signalOf || rows.length < 2) return [...rows];
  const scored = rows.map((row, index) => {
    const signal = signalOf(row);
    const rank = (signal?.needsMe ? 100 : 0) + (signal?.urgency ?? 0);
    return { row, index, rank };
  });
  if (!scored.some((item) => item.rank > 0)) return [...rows];
  scored.sort((a, b) => b.rank - a.rank || a.index - b.index);
  return scored.map((item) => item.row);
}

export function overviewSummary(surface: Surface, fields: readonly Field[]): {
  items: MetricItem[];
  conservation?: ConservationBalance;
} {
  const { rows, described, projection } = surface;
  if (!rows.length) return { items: [] };
  const items: MetricItem[] = [];
  const actionable = actionableCountOf(rows, projection.rowSignal);
  if (actionable > 0) {
    items.push({
      key: "needs-action",
      label: t("Needs your action"),
      text: String(actionable),
      tone: "warning",
    });
  }
  const moneyFields = fields.filter((f) => f.type === "money" && !nonAdditiveName.test(f.name)).slice(0, 2);
  const measures = moneyFields.length ? moneyFields : [primaryMeasureOf(described, fields)].filter((f): f is Field => Boolean(f));
  for (const field of measures) {
    const total = rollupRows(rows, field);
    if (total && total.kind !== "mixed") {
      items.push({ key: "sum:" + field.name, label: t(field.title), total });
    }
  }
  const lifecycle = described.lifecycle;
  if (lifecycle && lifecycle.states.length > 1) {
    let activeCount = 0;
    let doneCount = 0;
    for (const row of rows) {
      const tone = String(described.state(row)?.tone ?? "");
      if (tone === "success") doneCount += 1;
      else if (tone && tone !== "neutral" && tone !== "danger") activeCount += 1;
    }
    if (activeCount > 0 || doneCount > 0) {
      items.push({
        key: "lifecycle",
        label: t("In progress") + " / " + t("Completed"),
        text: `${activeCount} / ${doneCount}`,
      });
    }
  }
  const conservation = detectConservation(rows, fields);
  return { items: items.slice(0, 4), conservation };
}

export function labelOf(kind: Kind) {
  switch (kind) {
    case "bars": return t("Record distribution");
    case "map": return t("Relationship map");
    case "matrix": return t("Pivot matrix");
    case "timeline": return t("Timeline");
    case "groups": return t("Grouped records");
    case "board": return t("Flow board");
    case "cards": return t("Record cards");
    case "coverage": return t("Field coverage");
    case "records": return t("Records");
  }
}

export const keyOf = (row: Row, field: string) => valueKey(plain(row[field]));

export function textOf(surface: Surface, field: Field, row: Row): string {
  const value = plain(row[field.name]);
  if (value == null || value === "") return t("Not set");
  if (field.type === "reference" || field.type === "member") {
    const name = surface.refs?.[field.name]?.[String(value)] ?? surface.options[field.name]?.find((o) => o.value === String(value))?.label;
    if (name) return name;
    if (field.type === "reference") return t("Unnamed reference");
  }
  if (field.name === surface.described.lifecycle?.field) {
    const state = surface.described.state(row);
    if (state) return t(state.title);
  }
  return present(field, value) || t("Not set");
}

export function buckets(surface: Surface, field: Field) {
  const groups = new Map<string, Bucket>();
  for (const row of surface.rows) {
    const key = keyOf(row, field.name);
    let bucket = groups.get(key);
    if (!bucket) {
      bucket = { key, label: textOf(surface, field, row), field: field.name, rows: [] };
      groups.set(key, bucket);
    }
    bucket.rows.push(row);
  }
  return [...groups.values()].sort((a, b) => b.rows.length - a.rows.length || a.label.localeCompare(b.label) || a.key.localeCompare(b.key));
}

type ViewDeclaration = {
  columns?: string[];
  lanes?: string;
  dates?: string;
  inbox?: { member?: string; due?: string };
  reports?: { group?: string; subGroup?: string }[];
};

function layoutFields(described: Described, fields: Field[]) {
  const view = described.entity.view as ViewDeclaration | undefined;
  const byName = (key?: string) => fields.find((f) => f.name === key);
  const columnNames = Array.isArray(view?.columns) ? view.columns : [];
  const columns = [...new Set(columnNames.flatMap((name) => byName(name) ?? []))].filter((f) => f.name !== described.entity.display);
  const others = fields.filter((f) => f.name !== described.entity.display && f.type !== "longtext");
  const ranked = columns.length ? columns : others.length ? others : fields;
  const state = byName(described.lifecycle?.field);
  const lane = [byName(view?.lanes), state].find((f): f is Field => !!f && dimension(f));
  const member = byName(view?.inbox?.member);
  const due = byName(view?.inbox?.due);
  const owner = member?.type === "member" ? member : ranked.find((f) => f.type === "member");
  const clock = [due, byName(view?.dates), ranked.find(temporal), fields.find(temporal)].find((f): f is Field => !!f && temporal(f));
  const reference = ranked.find((f) => f.type === "reference" && f !== lane);
  const measure = primaryMeasureOf(described, ranked) ?? primaryMeasureOf(described, fields);
  const report = Array.isArray(view?.reports) ? view.reports[0] : undefined;
  const group = byName(report?.subGroup);
  const breakdown = group && dimension(group) && group !== lane && group !== member ? group : ranked.find((f) => f !== lane && f.type === "choice");
  const category =
    ranked.find((f) => f.aside && f.type === "reference" && f !== lane && f !== breakdown) ??
    ranked.find((f) => f.type === "reference" && f !== lane && f !== reference && f !== breakdown);
  const required = [reference, lane, state, owner, measure, clock].filter((f): f is Field => !!f && ranked.includes(f));
  const selected = [...new Set([...required, ...ranked])].slice(0, slots("records").length);
  const records = firstBlock("records", ranked.filter((f) => selected.includes(f)));
  const details = (kind: "timeline" | "board" | "cards", ...items: (Field | undefined)[]): Block => {
    const names = [...new Set(items.flatMap((f, index) => (f && (f.name !== described.entity.display || (kind !== "cards" && !index)) ? [f.name] : [])))];
    return [kind, ...names.slice(0, slots(kind).length)];
  };
  const board = lane && details("board", lane, owner, measure, reference, state, clock, breakdown, ...ranked);
  const workbench: Plan = [];
  if (lane && member?.type === "member" && due && temporal(due) && lane !== member) {
    if (category) workbench.push(["bars", category.name]);
    if (category || breakdown) workbench.push(["coverage", member.name]);
    if (breakdown) workbench.push(["bars", breakdown.name]);
    workbench.push(details("board", lane, member, due, measure ?? breakdown, reference, ...ranked));
  } else if (lane) {
    workbench.push(["bars", lane.name]);
    const secondaryBar = category && category !== lane ? category : breakdown && breakdown !== lane ? breakdown : undefined;
    if (secondaryBar) workbench.push(["bars", secondaryBar.name]);
    if (owner && owner !== lane) workbench.push(["coverage", owner.name]);
  }
  if (lane && records) workbench.push(records);
  else if (board && !workbench.some(([kind]) => kind === "board")) workbench.push(board);
  const distribution = lane ?? ranked.find((f) => f.type === "choice") ?? reference;
  const overview: Plan = [];
  if (distribution) overview.push(["bars", distribution.name]);
  const extra = category ?? (reference && reference !== distribution ? reference : breakdown && breakdown !== distribution ? breakdown : undefined);
  if (distribution && extra && extra !== distribution) overview.push(["bars", extra.name]);
  if (distribution && owner && owner !== distribution) overview.push(["coverage", owner.name]);
  if (records) overview.push(records);
  return { overview, records, ranked, board, lane, workbench, measure, owner, clock };
}

export function initialPlan(fields: Field[], described: Described): Plan {
  return layoutFields(described, fields).overview;
}

export function workbenchPlanOf(fields: Field[], described: Described): Plan {
  return layoutFields(described, fields).workbench;
}

export function hasWorkbenchLens(described: Described): boolean {
  const fields = described.table;
  return fields.length > 0 && layoutFields(described, fields).workbench.length > 0;
}

export function workbenchHref(listPath: string, described: Described, currentSearch = ""): string {
  const columns = described.columns.map((field) => field.name);
  const base = described.entity.view == null ? newView(columns) : readView(JSON.stringify(described.entity.view), newView(columns));
  const params = new URLSearchParams(currentSearch);
  params.delete("lens");
  params.set("view", JSON.stringify({ ...base, layout: "workbench", version: 1 }));
  return `${listPath}?${params}`;
}

export function hasSmartSemantics(described: Described): boolean {
  const fields = described.table;
  if (!fields.length) return false;
  if ((described.lifecycle?.states.length ?? 0) > 1) return true;
  if (described.entity.ledger?.balances?.length || described.entity.balanceOf) return true;
  if (fields.some((f) => f.type === "reference" && f.ref === described.type)) return true;
  if (primaryMeasureOf(described, fields)?.type === "money") return true;
  const dims = fields.filter((f) => (f.type === "choice" || f.type === "reference" || f.type === "member") && f.name !== described.entity.display);
  return dims.length >= 2;
}

export type Builtin = { id: string; title: string; plan?: Plan; parent?: Field };

export function builtinViews(surface: Surface, fields: Field[], ledger: boolean): Builtin[] {
  const { described, rows } = surface;
  const { overview, records, board, lane, workbench, ranked, measure, owner, clock } = layoutFields(described, fields);
  const out: Builtin[] = [{ id: "overview", title: t("Overview"), plan: overview }];
  if (workbench.length) out.push({ id: "workbench", title: t("Workbench"), plan: workbench });
  if (board) out.push({ id: "board", title: labelOf("board"), plan: [board] });
  for (const parent of fields.filter((f) => f.type === "reference" && f.ref === described.type)) {
    out.push({ id: "tree:" + parent.name, title: t("Hierarchy") + " · " + t(parent.title), parent });
  }
  const dims = [...new Set([...ranked, ...fields])].filter((f) => dimension(f) && f.name !== described.entity.display);
  const sample = rows.slice(0, 100);
  const shared = dims.filter((f) => {
    const keys = sample.flatMap((row) => (row[f.name] == null ? [] : [keyOf(row, f.name)]));
    return keys.length > new Set(keys).size;
  });
  const axis = shared.find((f) => f !== lane && f.type === "reference") ?? shared.find((f) => f !== lane) ?? owner ?? lane ?? dims[0];
  if (axis) {
    const second = lane && lane !== axis ? lane : shared.find((f) => f !== axis) ?? dims.find((f) => f !== axis);
    const detail = [measure, owner, clock].find((f) => f && f !== axis && f !== second && f.name !== described.entity.display);
    const map: Block = ["map", axis.name, ...[second, detail].flatMap((f) => (f ? [f.name] : []))];
    out.push({ id: "map", title: labelOf("map"), plan: [map] });
    if (second) out.push({ id: "matrix", title: labelOf("matrix"), plan: [["matrix", axis.name, second.name]] });
  }
  if (ledger) out.push({ id: "ledger", title: t("Ledger balances") });
  if (records) out.push({ id: "records", title: t("Records"), plan: [records] });
  return out;
}
