import type { ComponentProps } from "react";
import type { Token } from "@astryxdesign/core/Token";
import type { Api } from "../host";
import type { Dot } from "../pages/Transitions";

export type CategoricalHue = "blue" | "purple" | "teal" | "orange" | "pink" | "green" | "cyan" | "red";
export type PaletteColor = NonNullable<ComponentProps<typeof Token>["color"]>;
export type DeadlineUrgency = "overdue" | "soon";

export const CATEGORICAL_HUES: readonly CategoricalHue[] = [
  "blue",
  "teal",
  "purple",
  "cyan",
  "orange",
  "pink",
  "green",
];

const POSITIVE_KEYS = new Set([
  "done",
  "complete",
  "completed",
  "won",
  "closed_won",
  "closedwon",
  "active",
  "enabled",
  "approved",
  "verified",
  "validated",
  "paid",
  "settled",
  "met",
  "on_track",
  "ontrack",
  "customer",
  "published",
  "passed",
  "pass",
  "healthy",
  "ok",
  "resolved",
  "delivered",
  "received",
  "posted",
  "issued",
  "qualified",
  "in_stock",
  "instock",
  "available",
  "online",
  "fulfilled",
]);

const PROGRESS_KEYS = new Set([
  "in_progress",
  "inprogress",
  "progress",
  "doing",
  "working",
  "running",
  "processing",
  "open",
  "opened",
  "assigned",
  "connected",
  "attempting",
  "qualifying",
  "qualification",
  "prospect",
  "lead",
  "sending",
  "shipped",
  "in_transit",
  "intransit",
  "scheduled",
  "planned",
  "confirmed",
  "accepted",
  "picking",
  "packing",
  "producing",
  "executing",
]);

const REVIEW_KEYS = new Set([
  "review",
  "in_review",
  "inreview",
  "reviewing",
  "negotiation",
  "negotiating",
  "proposal",
  "quoting",
  "quoted",
  "partner",
  "strategic",
  "testing",
  "qa",
  "auditing",
  "inspecting",
  "inspection",
  "submitted",
  "approval",
  "approving",
  "verifying",
]);

const WARNING_KEYS = new Set([
  "pending",
  "waiting",
  "hold",
  "on_hold",
  "onhold",
  "paused",
  "delayed",
  "warning",
  "warn",
  "high",
  "p2",
  "partial",
  "partially_paid",
  "partially_received",
  "expiring",
  "due_soon",
  "rework",
  "draining",
  "at_risk",
  "atrisk",
  "degraded",
]);

const DANGER_KEYS = new Set([
  "urgent",
  "critical",
  "blocker",
  "severe",
  "bug",
  "defect",
  "incident",
  "p0",
  "p1",
  "overdue",
  "missed",
  "breached",
  "failed",
  "fail",
  "error",
  "rejected",
  "refused",
  "cancelled",
  "canceled",
  "void",
  "voided",
  "lost",
  "closed_lost",
  "closedlost",
  "escalated",
  "blocked",
  "quarantined",
  "scrapped",
  "anomaly",
  "exception",
  "out_of_stock",
  "unpaid",
]);

const NEUTRAL_KEYS = new Set([
  "draft",
  "backlog",
  "todo",
  "to_do",
  "new",
  "unassigned",
  "none",
  "empty",
  "low",
  "medium",
  "normal",
  "routine",
  "standard",
  "regular",
  "p3",
  "p4",
  "former",
  "inactive",
  "disabled",
  "archived",
  "retired",
  "closed",
  "withdrawn",
  "skipped",
  "unknown",
  "other",
]);

const TERMINAL_STATE_KEYS = new Set([
  "done",
  "complete",
  "completed",
  "won",
  "closed_won",
  "closedwon",
  "lost",
  "closed_lost",
  "closedlost",
  "closed",
  "cancelled",
  "canceled",
  "void",
  "voided",
  "archived",
  "retired",
  "resolved",
  "paid",
  "settled",
  "delivered",
  "fulfilled",
]);

const DEADLINE_FIELD_PATTERN = /(?:^|_)(?:due|duedate|deadline|expire|expiry|expires|warrantyexpiry|responseby|resolveby|nextstepdue|closing|expectedclose|sla_due|target_date|neededon)(?:$|_)/i;
const SEMANTIC_CHOICE_FIELD_PATTERN = /(?:^|_)(?:status|state|stage|phase|priority|severity|urgency|health|verdict|result|outcome|relationship|risk|approval)(?:$|_)/i;

export function hashSeed(input: string): number {
  let hash = 2166136261;
  for (let i = 0; i < input.length; i += 1) {
    hash ^= input.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}

function normalizeChoiceToken(raw: string): string {
  return raw.trim().toLowerCase().replace(/[\s-]+/g, "_");
}

function resolveKnownVocabularyDot(token: string): Dot | undefined {
  if (POSITIVE_KEYS.has(token)) return "green";
  if (DANGER_KEYS.has(token)) return "red";
  if (WARNING_KEYS.has(token)) return "orange";
  if (REVIEW_KEYS.has(token)) return "purple";
  if (PROGRESS_KEYS.has(token)) return "blue";
  if (NEUTRAL_KEYS.has(token)) return "neutral";
  return undefined;
}

export function toneFromExplicit(tone?: string): Dot | undefined {
  if (!tone) return undefined;
  const clean = tone.trim().toLowerCase();
  if (clean === "success") return "success";
  if (clean === "warning" || clean === "amber" || clean === "yellow") return "warning";
  if (clean === "danger" || clean === "error") return "error";
  if (clean === "info" || clean === "accent") return "accent";
  if (clean === "neutral" || clean === "gray") return "neutral";
  if (
    clean === "blue" ||
    clean === "purple" ||
    clean === "teal" ||
    clean === "cyan" ||
    clean === "pink" ||
    clean === "green" ||
    clean === "orange" ||
    clean === "red"
  ) {
    return clean;
  }
  return undefined;
}

export function resolveSemanticDot(
  rawKey?: string,
  explicitTone?: string,
  choices?: readonly string[],
  fallbackIndex?: number,
): Dot | undefined {
  const explicit = toneFromExplicit(explicitTone);
  if (explicit) return explicit;
  if (!rawKey) return undefined;
  const token = normalizeChoiceToken(rawKey);
  if (!token) return undefined;
  const known = resolveKnownVocabularyDot(token);
  if (known) return known;
  if (choices && choices.length > 0 && choices.length <= 12) {
    const idx = choices.indexOf(rawKey);
    if (idx >= 0) return CATEGORICAL_HUES[idx % CATEGORICAL_HUES.length];
  }
  if (fallbackIndex !== undefined && fallbackIndex >= 0) {
    return CATEGORICAL_HUES[fallbackIndex % CATEGORICAL_HUES.length];
  }
  return CATEGORICAL_HUES[hashSeed(token) % CATEGORICAL_HUES.length];
}

export function resolveChoiceDot(
  field: Pick<Api.FieldInfo, "choices"> | undefined,
  rawValue: unknown,
  explicitTone?: string,
  fallbackIndex?: number,
): Dot | undefined {
  if (rawValue == null || rawValue === "") return toneFromExplicit(explicitTone);
  return resolveSemanticDot(String(rawValue), explicitTone, field?.choices, fallbackIndex);
}

export function resolveInlineChoiceDot(
  field: Pick<Api.FieldInfo, "choices"> | undefined,
  rawValue: unknown,
  explicitTone?: string,
  fieldName?: string,
): Dot | undefined {
  const explicit = toneFromExplicit(explicitTone);
  if (explicit) return explicit;
  if (rawValue == null || rawValue === "") return undefined;
  const rawKey = String(rawValue);
  const token = normalizeChoiceToken(rawKey);
  if (!token) return undefined;
  const known = resolveKnownVocabularyDot(token);
  if (known) return known;
  if (fieldName && SEMANTIC_CHOICE_FIELD_PATTERN.test(fieldName)) {
    return resolveSemanticDot(rawKey, undefined, field?.choices);
  }
  return undefined;
}

export function dotToTokenColor(dot?: Dot): PaletteColor {
  if (!dot) return "default";
  if (dot === "success" || dot === "green") return "green";
  if (dot === "warning" || dot === "orange") return "orange";
  if (dot === "error" || dot === "red") return "red";
  if (dot === "accent" || dot === "blue") return "blue";
  if (dot === "purple") return "purple";
  if (dot === "teal") return "teal";
  if (dot === "cyan") return "cyan";
  if (dot === "pink") return "pink";
  if (dot === "neutral") return "gray";
  return "default";
}

export function resolveTagDot(label: string): Dot {
  const token = normalizeChoiceToken(label);
  if (!token) return "neutral";
  const known = resolveKnownVocabularyDot(token);
  if (known) return known;
  return CATEGORICAL_HUES[hashSeed(token) % CATEGORICAL_HUES.length];
}

export function resolveTagColor(label: string): PaletteColor {
  return dotToTokenColor(resolveTagDot(label));
}

const APP_HUE_OVERRIDES: Record<string, CategoricalHue> = {
  home: "blue",
  messages: "purple",
  crm: "blue",
  sales: "blue",
  helpdesk: "teal",
  erp: "green",
  accounting: "green",
  finance: "green",
  manufacturing: "orange",
  discrete_manufacturing: "orange",
  inventory: "cyan",
  stock: "cyan",
  warehouse: "cyan",
  field: "teal",
  hrms: "pink",
  hr: "pink",
  projects: "purple",
  assets: "teal",
  portal: "blue",
  corporate: "purple",
  ontology: "purple",
  data: "cyan",
  logic: "orange",
  ai: "purple",
  delivery: "teal",
  operations: "red",
  admin: "blue",
  host: "cyan",
};

const ENTITY_NOUN_HUES: Record<string, CategoricalHue> = {
  workorder: "blue",
  work_order: "blue",
  order: "blue",
  sales_order: "blue",
  purchase_order: "cyan",
  operation: "purple",
  routing: "purple",
  process: "purple",
  step: "purple",
  workcenter: "teal",
  work_center: "teal",
  station: "teal",
  equipment: "teal",
  machine: "teal",
  device: "teal",
  endpoint: "teal",
  asset: "teal",
  item: "cyan",
  material: "cyan",
  product: "cyan",
  bom: "cyan",
  warehouse: "green",
  location: "green",
  lot: "green",
  batch: "green",
  invoice: "green",
  payment: "green",
  journal: "green",
  account: "blue",
  customer: "blue",
  contact: "purple",
  lead: "purple",
  opportunity: "blue",
  ticket: "orange",
  exception: "red",
  incident: "red",
  defect: "red",
  anomaly: "red",
};

export function resolveAppHue(id?: string): CategoricalHue {
  if (!id) return "blue";
  const prefix = id.split(".")[0].toLowerCase().replace(/-/g, "_");
  return APP_HUE_OVERRIDES[prefix] ?? CATEGORICAL_HUES[hashSeed(prefix) % CATEGORICAL_HUES.length];
}

export function resolveEntityHue(entityType?: string): CategoricalHue {
  if (!entityType) return "blue";
  const normalized = entityType.trim().toLowerCase().replace(/-/g, "_");
  const noun = normalized.split(".").pop() ?? normalized;
  if (ENTITY_NOUN_HUES[noun]) return ENTITY_NOUN_HUES[noun];
  return CATEGORICAL_HUES[hashSeed(normalized) % CATEGORICAL_HUES.length];
}

export function isTerminalRecordState(stateKey?: string, archived?: boolean): boolean {
  if (archived) return true;
  if (!stateKey) return false;
  return TERMINAL_STATE_KEYS.has(normalizeChoiceToken(stateKey));
}

export function isDeadlineFieldName(fieldName: string): boolean {
  return DEADLINE_FIELD_PATTERN.test(fieldName);
}

export function resolveDeadlineUrgency(
  fieldName: string,
  rawValue: unknown,
  terminal = false,
): DeadlineUrgency | undefined {
  if (terminal || rawValue == null || rawValue === "" || !isDeadlineFieldName(fieldName)) return undefined;
  const text = String(rawValue).trim();
  if (!text) return undefined;
  const now = new Date();
  const todayKey = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
  if (/^\d{4}-\d{2}-\d{2}$/.test(text)) {
    if (text < todayKey) return "overdue";
    if (text === todayKey) return "soon";
    return undefined;
  }
  const parsed = Date.parse(text);
  if (Number.isNaN(parsed)) return undefined;
  if (parsed < now.getTime()) return "overdue";
  const parsedDate = new Date(parsed);
  const parsedKey = `${parsedDate.getFullYear()}-${String(parsedDate.getMonth() + 1).padStart(2, "0")}-${String(parsedDate.getDate()).padStart(2, "0")}`;
  if (parsedKey === todayKey) return "soon";
  return undefined;
}

const SUMMARY_PERCENT_RE = /(?:^|_)(?:probability|percent|percentage|progress|winrate|discountrate)(?:$|_)/i;
const SUMMARY_COUNTER_RE = /(?:count|replies|tickets|issues|orders|tasks|deals|claims|lines|items|^open|^total)/i;

function unwrapSummaryValue(raw: unknown): unknown {
  if (typeof raw === "object" && raw !== null && "kind" in raw && "value" in raw) {
    return (raw as { value: unknown }).value;
  }
  return raw;
}

export function isAnomalyChoiceToken(raw?: string): boolean {
  if (!raw) return false;
  const token = normalizeChoiceToken(raw);
  return (
    DANGER_KEYS.has(token) ||
    token === "at_risk" ||
    token === "atrisk" ||
    token === "delayed" ||
    token === "expiring" ||
    token === "due_soon" ||
    token === "rework" ||
    token === "degraded"
  );
}

export function pickSummaryFields(
  entity: Pick<Api.EntityInfo, "display" | "fields" | "lifecycle" | "view"> | undefined,
  values: Record<string, unknown> | undefined,
  options?: { restricted?: ReadonlySet<string>; refs?: Record<string, Record<string, string>>; max?: number },
): Api.FieldInfo[] {
  if (!entity || !values) return [];
  const max = options?.max ?? 4;
  const restricted = options?.restricted;
  const refs = options?.refs;
  const lifecycleField = entity.lifecycle?.field;
  const stateVal = lifecycleField ? unwrapSummaryValue(values[lifecycleField]) : undefined;
  const terminal = isTerminalRecordState(stateVal != null ? String(stateVal) : undefined);
  const viewCols = (entity.view as { columns?: string[] } | undefined)?.columns ?? [];
  const viewRank = new Map(viewCols.map((name, idx) => [name, idx]));
  const rawDisplay = entity.display ? unwrapSummaryValue(values[entity.display]) : undefined;
  const displayVal = rawDisplay != null ? (refs?.[entity.display]?.[String(rawDisplay)] ?? String(rawDisplay)).trim() : "";

  type Bucket = "urgent" | "context" | "metric" | "signal" | "owner" | "detail" | "date" | "longtext";
  const scored: { field: Api.FieldInfo; bucket: Bucket; tier: number; order: number }[] = [];

  entity.fields.forEach((field, index) => {
    if (field.name === entity.display || field.name === lifecycleField) return;
    if (restricted?.has(field.name) || field.type === "attachment") return;
    const val = unwrapSummaryValue(values[field.name]);
    if (val == null || val === "" || (Array.isArray(val) && val.length === 0)) return;
    if (field.type === "boolean" && val !== true && val !== "true") return;
    if ((field.type === "integer" || field.type === "decimal" || field.type === "float") && Number(val) === 0 && SUMMARY_COUNTER_RE.test(field.name)) {
      return;
    }
    const resolvedLabel = typeof val === "string" ? refs?.[field.name]?.[val] : undefined;
    if (displayVal && ((typeof val === "string" && val.trim() === displayVal) || (resolvedLabel && resolvedLabel.trim() === displayVal))) {
      return;
    }

    const order = viewRank.get(field.name) ?? (100 + index);
    let bucket: Bucket = "detail";
    let tier = 5;
    if ((field.type === "date" || field.type === "datetime") && resolveDeadlineUrgency(field.name, val, terminal)) {
      bucket = "urgent";
      tier = 0;
    } else if (field.type === "choice" || SEMANTIC_CHOICE_FIELD_PATTERN.test(field.name)) {
      bucket = "signal";
      tier = isAnomalyChoiceToken(String(val)) ? 0 : 2;
    } else if (
      field.type === "money" ||
      field.type === "quantity" ||
      ((field.type === "integer" || field.type === "decimal" || field.type === "float") &&
        (SUMMARY_PERCENT_RE.test(field.name) || /\(%\)|％|%/.test(field.title)))
    ) {
      bucket = "metric";
      tier = 1;
    } else if (field.type === "reference" || field.type === "references") {
      bucket = "context";
      tier = 1;
    } else if (field.type === "member") {
      bucket = "owner";
      tier = 3;
    } else if (field.type === "longtext") {
      bucket = "longtext";
      tier = 7;
    } else if (field.type === "date" || field.type === "datetime") {
      bucket = "date";
      tier = 6;
    }
    scored.push({ field, bucket, tier, order });
  });

  scored.sort((a, b) => a.tier - b.tier || a.order - b.order);

  const chosen = new Set<string>();
  const picked: typeof scored = [];
  const reserveBuckets: readonly Bucket[] = ["urgent", "context", "metric", "signal", "owner"];
  for (const targetBucket of reserveBuckets) {
    if (picked.length >= max) break;
    const match = scored.find((entry) => entry.bucket === targetBucket && !chosen.has(entry.field.name));
    if (match) {
      chosen.add(match.field.name);
      picked.push(match);
    }
  }
  for (const entry of scored) {
    if (picked.length >= max) break;
    if (!chosen.has(entry.field.name)) {
      chosen.add(entry.field.name);
      picked.push(entry);
    }
  }

  return picked.sort((a, b) => a.order - b.order).map((entry) => entry.field);
}
