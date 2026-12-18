import type { Density, GanttScale, StickyEdge, ViewSort, ViewState } from "./view";

export const MIN_RESIZE_COLUMN_WIDTH = 96;
export const MAX_RESIZE_COLUMN_WIDTH = 640;
export const MAX_COLLAPSED_GROUPS = 50;
export const MAX_PINNED_FIELDS = 32;

export type SurfacePatch = {
  version: 1;
  layout?: ViewState["layout"];
  addedColumns?: string[];
  hiddenColumns?: string[];
  columnOrder?: string[];
  columnWidths?: Record<string, number>;
  density?: Density;
  stickyStart?: StickyEdge;
  stickyEnd?: StickyEdge;
  sort?: ViewSort[];
  group?: string;
  subGroup?: string;
  collapsedGroups?: string[];
  lanes?: string;
  dates?: string;
  until?: string;
  after?: string;
  scale?: GanttScale;
  measure?: string;
  smartTab?: string;
};

export type InspectorPreference = {
  version: 1;
  hideEmpty: boolean;
  pinnedFields: string[];
  foldedOpen: boolean;
};

const validLayouts = new Set<ViewState["layout"]>([
  "workbench",
  "smart",
  "table",
  "board",
  "calendar",
  "gantt",
  "summary",
  "plan",
  "custom",
]);
const validDensities = new Set<Density>(["compact", "balanced", "spacious"]);
const validEdges = new Set<StickyEdge>(["none", "one", "two"]);
const validScales = new Set<GanttScale>(["day", "week", "month"]);

export function clampColumnWidth(width: number): number {
  if (!Number.isFinite(width)) return MIN_RESIZE_COLUMN_WIDTH;
  return Math.min(MAX_RESIZE_COLUMN_WIDTH, Math.max(MIN_RESIZE_COLUMN_WIDTH, Math.round(width)));
}

export function normalizeSurfaceKey(path: string, report?: string): string {
  const cleaned = path
    .split("?")[0]
    .split("/")
    .filter(Boolean)
    .map((segment) => decodeURIComponent(segment).replace(/[/@\s]+/g, "_"))
    .join(":");
  const base = cleaned ? `route:${cleaned}` : "route:root";
  const safeReport = report ? report.replace(/[/@\s]+/g, "_") : "";
  const full = safeReport ? `${base}:report:${safeReport}` : base;
  return full.slice(0, 156);
}

function cleanStringList(input: unknown, maxLen = 64): string[] | undefined {
  if (!Array.isArray(input)) return undefined;
  const seen = new Set<string>();
  const out: string[] = [];
  for (const item of input) {
    if (typeof item === "string" && item.length > 0 && !seen.has(item)) {
      seen.add(item);
      out.push(item);
      if (out.length >= maxLen) break;
    }
  }
  return out.length > 0 ? out : undefined;
}

function cleanColumnWidths(input: unknown): Record<string, number> | undefined {
  if (!input || typeof input !== "object" || Array.isArray(input)) return undefined;
  const entries: [string, number][] = [];
  for (const [key, value] of Object.entries(input as Record<string, unknown>)) {
    if (key && typeof value === "number" && Number.isFinite(value)) {
      entries.push([key, clampColumnWidth(value)]);
      if (entries.length >= 64) break;
    }
  }
  return entries.length > 0 ? Object.fromEntries(entries) : undefined;
}

function cleanSorts(input: unknown): ViewSort[] | undefined {
  if (!Array.isArray(input)) return undefined;
  const out = input.filter(
    (item): item is ViewSort =>
      Boolean(
        item &&
          typeof item === "object" &&
          typeof (item as ViewSort).sortKey === "string" &&
          ((item as ViewSort).direction === "ascending" || (item as ViewSort).direction === "descending"),
      ),
  );
  return out.slice(0, 8);
}

export function parseSurfacePatch(raw?: string | null): SurfacePatch | undefined {
  if (!raw) return undefined;
  try {
    const parsed = JSON.parse(raw) as Partial<SurfacePatch>;
    if (!parsed || typeof parsed !== "object" || parsed.version !== 1) return undefined;
    const patch: SurfacePatch = { version: 1 };
    if (parsed.layout && validLayouts.has(parsed.layout)) patch.layout = parsed.layout;
    const added = cleanStringList(parsed.addedColumns);
    if (added) patch.addedColumns = added;
    const hidden = cleanStringList(parsed.hiddenColumns);
    if (hidden) patch.hiddenColumns = hidden;
    const order = cleanStringList(parsed.columnOrder);
    if (order) patch.columnOrder = order;
    const widths = cleanColumnWidths(parsed.columnWidths);
    if (widths) patch.columnWidths = widths;
    if (parsed.density && validDensities.has(parsed.density)) patch.density = parsed.density;
    if (parsed.stickyStart && validEdges.has(parsed.stickyStart)) patch.stickyStart = parsed.stickyStart;
    if (parsed.stickyEnd && validEdges.has(parsed.stickyEnd)) patch.stickyEnd = parsed.stickyEnd;
    if (Array.isArray(parsed.sort)) patch.sort = cleanSorts(parsed.sort);
    if (typeof parsed.group === "string" && parsed.group) patch.group = parsed.group;
    if (typeof parsed.subGroup === "string" && parsed.subGroup) patch.subGroup = parsed.subGroup;
    const collapsed = cleanStringList(parsed.collapsedGroups, MAX_COLLAPSED_GROUPS);
    if (collapsed) patch.collapsedGroups = collapsed;
    if (typeof parsed.lanes === "string" && parsed.lanes) patch.lanes = parsed.lanes;
    if (typeof parsed.dates === "string" && parsed.dates) patch.dates = parsed.dates;
    if (typeof parsed.until === "string" && parsed.until) patch.until = parsed.until;
    if (typeof parsed.after === "string" && parsed.after) patch.after = parsed.after;
    if (parsed.scale && validScales.has(parsed.scale)) patch.scale = parsed.scale;
    if (typeof parsed.measure === "string" && parsed.measure) patch.measure = parsed.measure;
    if (typeof parsed.smartTab === "string" && parsed.smartTab) patch.smartTab = parsed.smartTab;
    return hasActiveSurfacePatch(patch) ? patch : undefined;
  } catch {
    return undefined;
  }
}

export function hasActiveSurfacePatch(patch?: SurfacePatch): boolean {
  if (!patch) return false;
  return Boolean(
    patch.layout !== undefined ||
      (patch.addedColumns && patch.addedColumns.length > 0) ||
      (patch.hiddenColumns && patch.hiddenColumns.length > 0) ||
      (patch.columnOrder && patch.columnOrder.length > 0) ||
      (patch.columnWidths && Object.keys(patch.columnWidths).length > 0) ||
      patch.density !== undefined ||
      patch.stickyStart !== undefined ||
      patch.stickyEnd !== undefined ||
      patch.sort !== undefined ||
      patch.group !== undefined ||
      patch.subGroup !== undefined ||
      (patch.collapsedGroups && patch.collapsedGroups.length > 0) ||
      patch.lanes !== undefined ||
      patch.dates !== undefined ||
      patch.until !== undefined ||
      patch.after !== undefined ||
      patch.scale !== undefined ||
      patch.measure !== undefined ||
      patch.smartTab !== undefined,
  );
}

export function hasActiveViewPatch(patch?: SurfacePatch): boolean {
  if (!patch) return false;
  return Boolean(
    patch.layout !== undefined ||
      (patch.addedColumns && patch.addedColumns.length > 0) ||
      (patch.hiddenColumns && patch.hiddenColumns.length > 0) ||
      (patch.columnOrder && patch.columnOrder.length > 0) ||
      (patch.columnWidths && Object.keys(patch.columnWidths).length > 0) ||
      patch.density !== undefined ||
      patch.stickyStart !== undefined ||
      patch.stickyEnd !== undefined ||
      patch.sort !== undefined ||
      patch.group !== undefined ||
      patch.subGroup !== undefined ||
      patch.lanes !== undefined ||
      patch.dates !== undefined ||
      patch.until !== undefined ||
      patch.scale !== undefined ||
      patch.measure !== undefined,
  );
}

export function serializeSurfacePatch(patch?: SurfacePatch): string {
  if (!patch || !hasActiveSurfacePatch(patch)) return "";
  return JSON.stringify(patch);
}

function orderColumnsWithAnchors(natural: string[], savedOrder?: string[]): string[] {
  if (!savedOrder || savedOrder.length === 0 || natural.length < 2) return natural;
  const available = new Set(natural);
  const known = savedOrder.filter((key) => available.has(key));
  if (known.length === 0) return natural;
  const knownSet = new Set(known);
  const result = [...known];
  for (let i = 0; i < natural.length; i += 1) {
    const key = natural[i];
    if (knownSet.has(key)) continue;
    let anchor: string | undefined;
    for (let j = i - 1; j >= 0; j -= 1) {
      if (knownSet.has(natural[j])) {
        anchor = natural[j];
        break;
      }
    }
    if (!anchor) {
      result.unshift(key);
    } else {
      const idx = result.indexOf(anchor);
      result.splice(idx + 1, 0, key);
    }
    knownSet.add(key);
  }
  return result;
}

export function applySurfacePatch(
  fallback: ViewState,
  patch: SurfacePatch | undefined,
  validColumns?: ReadonlySet<string>,
  lockedFirstColumn?: string,
): ViewState {
  if (!patch) return fallback;
  const isKnown = (key: string) => !validColumns || validColumns.size === 0 || validColumns.has(key);
  const baseColumns = fallback.columns.filter(isKnown);
  const hidden = new Set((patch.hiddenColumns ?? []).filter((key) => key !== lockedFirstColumn));
  const natural = [...baseColumns.filter((key) => !hidden.has(key))];
  for (const added of patch.addedColumns ?? []) {
    if (isKnown(added) && !hidden.has(added) && !natural.includes(added)) {
      natural.push(added);
    }
  }
  let columns = orderColumnsWithAnchors(natural, patch.columnOrder);
  if (lockedFirstColumn && isKnown(lockedFirstColumn) && !columns.includes(lockedFirstColumn)) {
    columns = [lockedFirstColumn, ...columns];
  }
  if (columns.length === 0) {
    columns = baseColumns.length > 0 ? baseColumns.slice(0, 1) : fallback.columns.slice(0, 1);
  }
  const group = patch.group !== undefined ? patch.group : fallback.group;
  const rawSub = patch.subGroup !== undefined ? patch.subGroup : fallback.subGroup;
  const subGroup = group === "none" || rawSub === group ? "none" : rawSub;
  return {
    ...fallback,
    layout: patch.layout ?? fallback.layout,
    columns,
    sort: patch.sort !== undefined ? patch.sort : fallback.sort,
    group,
    subGroup,
    lanes: patch.lanes ?? fallback.lanes,
    dates: patch.dates ?? fallback.dates,
    until: patch.until ?? fallback.until,
    after: patch.after ?? fallback.after,
    scale: patch.scale ?? fallback.scale,
    density: patch.density ?? fallback.density,
    stickyStart: patch.stickyStart ?? fallback.stickyStart,
    stickyEnd: patch.stickyEnd ?? fallback.stickyEnd,
    ...(patch.measure !== undefined ? { measure: patch.measure } : fallback.measure ? { measure: fallback.measure } : {}),
  };
}

export function computeSurfacePatch(fallback: ViewState, next: ViewState, prev?: SurfacePatch): SurfacePatch | undefined {
  const patch: SurfacePatch = { version: 1 };
  if (next.layout !== fallback.layout) patch.layout = next.layout;
  const fallbackSet = new Set(fallback.columns);
  const nextSet = new Set(next.columns);
  const added = next.columns.filter((key) => !fallbackSet.has(key));
  const hidden = fallback.columns.filter((key) => !nextSet.has(key));
  if (added.length > 0) patch.addedColumns = added;
  if (hidden.length > 0) patch.hiddenColumns = hidden;
  const naturalOrder = [...fallback.columns.filter((key) => nextSet.has(key)), ...added];
  if (naturalOrder.join("\0") !== next.columns.join("\0")) {
    patch.columnOrder = [...next.columns];
  }
  if (prev?.columnWidths && Object.keys(prev.columnWidths).length > 0) {
    patch.columnWidths = { ...prev.columnWidths };
  }
  if (next.density !== fallback.density) patch.density = next.density;
  if (next.stickyStart !== fallback.stickyStart) patch.stickyStart = next.stickyStart;
  if (next.stickyEnd !== fallback.stickyEnd) patch.stickyEnd = next.stickyEnd;
  if (JSON.stringify(next.sort) !== JSON.stringify(fallback.sort)) {
    patch.sort = [...next.sort];
  }
  if (next.group !== fallback.group) patch.group = next.group;
  const normalizedFallbackSub = fallback.group === "none" || fallback.subGroup === fallback.group ? "none" : fallback.subGroup;
  const normalizedNextSub = next.group === "none" || next.subGroup === next.group ? "none" : next.subGroup;
  if (normalizedNextSub !== normalizedFallbackSub) patch.subGroup = normalizedNextSub;
  if (prev?.collapsedGroups && prev.collapsedGroups.length > 0) {
    patch.collapsedGroups = [...prev.collapsedGroups];
  }
  if (next.lanes !== fallback.lanes && next.lanes) patch.lanes = next.lanes;
  if (next.dates !== fallback.dates && next.dates) patch.dates = next.dates;
  if (next.until !== fallback.until && next.until) patch.until = next.until;
  if (next.after !== fallback.after && next.after) patch.after = next.after;
  if (next.scale !== fallback.scale) patch.scale = next.scale;
  if ((next.measure ?? "") !== (fallback.measure ?? "") && next.measure) patch.measure = next.measure;
  if (prev?.smartTab) patch.smartTab = prev.smartTab;
  return hasActiveSurfacePatch(patch) ? patch : undefined;
}

export function defaultInspectorPreference(): InspectorPreference {
  return { version: 1, hideEmpty: false, pinnedFields: [], foldedOpen: false };
}

export function parseInspectorPreference(raw?: string | null): InspectorPreference {
  if (!raw) return defaultInspectorPreference();
  try {
    const parsed = JSON.parse(raw) as Partial<InspectorPreference>;
    if (!parsed || typeof parsed !== "object" || parsed.version !== 1) return defaultInspectorPreference();
    const pinnedFields = cleanStringList(parsed.pinnedFields, MAX_PINNED_FIELDS) ?? [];
    return {
      version: 1,
      hideEmpty: parsed.hideEmpty === true,
      pinnedFields,
      foldedOpen: parsed.foldedOpen === true,
    };
  } catch {
    return defaultInspectorPreference();
  }
}

export function hasActiveInspectorPreference(pref: InspectorPreference): boolean {
  return pref.hideEmpty || pref.pinnedFields.length > 0;
}

export function serializeInspectorPreference(pref: InspectorPreference): string {
  if (!hasActiveInspectorPreference(pref) && !pref.foldedOpen) return "";
  return JSON.stringify({
    version: 1,
    ...(pref.hideEmpty ? { hideEmpty: true } : {}),
    ...(pref.pinnedFields.length > 0 ? { pinnedFields: pref.pinnedFields.slice(0, MAX_PINNED_FIELDS) } : {}),
    ...(pref.foldedOpen ? { foldedOpen: true } : {}),
  });
}
