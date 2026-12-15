import type { Api } from "../host";
import { t } from "../i18n";
import { numeric, type Values } from "./describe";
import { isPercentField, parseMoney, parseQuantity, STANDARD_DIMENSION_UNITS } from "../semantic";
import { importChoice } from "./workbook";

export type Line = Values & { id: string; revision: number };
export type TextMap = Record<string, string>;
export type DraftLine = { key: string; values: Values; raw: TextMap; names: TextMap; errors: TextMap };
export type CellPos = { row: string; field: string };
type ParentLinesView = { lines?: { field?: string; columns?: string[] } };

export const actionsMinWidth = 68;

export function isNumericColumn(field: Api.FieldInfo): boolean {
  return numeric.has(field.type) || isPercentField(field);
}

function visualWidth(label: string): number {
  let units = 0;
  for (const ch of label) units += (ch.codePointAt(0) ?? 0) > 0x2e7f ? 2 : 1;
  return units * 8 + 36;
}

export function columnMinWidth(field: Api.FieldInfo, index: number): number {
  const header = visualWidth(t(field.title));
  let floor = index === 0 ? 200 : 156;
  if (field.type === "reference") floor = field.readOnly ? 96 : index === 0 ? 236 : 164;
  else if (field.type === "date") floor = 136;
  else if (field.type === "datetime") floor = 176;
  else if (field.type === "money") floor = 128;
  else if (field.type === "quantity") floor = 152;
  else if (isNumericColumn(field)) floor = 104;
  else if (field.type === "choice") floor = 124;
  else if (field.type === "boolean") floor = 84;
  else if (field.type === "longtext") floor = 220;
  return Math.max(floor, header);
}

export function resolveLineFields(
  baseFields: Api.FieldInfo[],
  setName: string,
  parentView: unknown,
  canCreate: boolean,
  createParams: Map<string, Api.Field>,
): Api.FieldInfo[] {
  const linesSpec = (parentView as ParentLinesView | undefined)?.lines;
  const curatedNames = linesSpec?.field === setName && linesSpec.columns?.length ? linesSpec.columns : undefined;
  if (!curatedNames) return baseFields;
  return [
    ...curatedNames.flatMap((col) => {
      const found = baseFields.find((f) => f.name === col);
      return found ? [found] : [];
    }),
    ...(canCreate ? baseFields.filter((f) => !curatedNames.includes(f.name) && f.required && !f.readOnly && createParams.has(f.name)) : []),
  ];
}

export function isHeaderRow(cells: string[], editableFields: Api.FieldInfo[], startCol: number): boolean {
  let matched = 0;
  for (let c = 0; c < cells.length; c += 1) {
    const text = cells[c]?.trim();
    if (!text) continue;
    const field = editableFields[startCol + c];
    if (!field) return false;
    const low = text.toLocaleLowerCase();
    const candidates = [field.name, field.title, t(field.title)].map((item) => item.toLocaleLowerCase());
    if (!candidates.includes(low)) return false;
    matched += 1;
  }
  return matched >= 2;
}

export function parsePasted(field: Api.FieldInfo, text: string, currency: string): unknown {
  const trimmed = text.trim();
  if (!trimmed) return "";
  const plainNum = trimmed.replace(/,/g, "");
  if (field.type === "integer") {
    return /^-?\d+$/.test(plainNum) ? Number(plainNum) : undefined;
  }
  if (field.type === "decimal" || field.type === "float") {
    const num = Number(plainNum);
    return Number.isFinite(num) ? num : undefined;
  }
  if (field.type === "money") {
    const parsed = parseMoney(trimmed, currency);
    if (parsed) return parsed;
    const parts = trimmed.split(/\s+/);
    const cleaned = parts[0].replace(/^[$¥€£]+/, "").replace(/,/g, "");
    const amount = Number(cleaned);
    const code = parts[1] && /^[A-Z]{3}$/.test(parts[1]) ? parts[1] : currency;
    return cleaned !== "" && Number.isFinite(amount) ? { amount: Math.round(amount * 100), currency: code } : undefined;
  }
  if (field.type === "quantity") {
    const parsed = parseQuantity(trimmed);
    if (parsed) return parsed;
    const parts = trimmed.split(/\s+/);
    const cleaned = (parts[0] ?? "").replace(/,/g, "");
    const fallbackUnit = (field.dimension && STANDARD_DIMENSION_UNITS[field.dimension]?.[0]) || "pcs";
    const unit = parts.slice(1).join(" ").trim() || fallbackUnit;
    if (!cleaned) return undefined;
    if (/^[+-]?\d+\/\d+$/.test(cleaned) || Number.isFinite(Number(cleaned))) {
      return { amount: cleaned, unit };
    }
    return undefined;
  }
  if (field.type === "boolean") {
    const low = trimmed.toLowerCase();
    if (low === "true" || low === "1" || low === "yes") return true;
    if (low === "false" || low === "0" || low === "no") return false;
    return undefined;
  }
  if (field.type === "choice") {
    const options = field.choices?.map((key, index) => {
      const title = field.choiceTitles?.[index] ?? key;
      return { key, labels: [title, t(title)] };
    });
    return importChoice(trimmed, options);
  }
  return trimmed;
}

export function cellToCsv(field: Api.FieldInfo, value: unknown, raw?: string): string {
  if (raw !== undefined && (value === undefined || field.type === "reference")) return raw;
  if (value == null || value === "") return "";
  if (field.type === "money" && typeof value === "object" && value !== null && "amount" in value) {
    const money = value as { amount: number; currency?: string };
    const major = (money.amount / 100).toString();
    return money.currency ? `${major} ${money.currency}` : major;
  }
  if (field.type === "quantity") {
    const qty = parseQuantity(value);
    if (qty) return qty.unit ? `${qty.amount} ${qty.unit}` : qty.amount;
  }
  if (field.type === "boolean") return value ? "true" : "false";
  if (Array.isArray(value)) return value.map((item) => String(item)).join(";");
  return String(value);
}

export function emptyDraft(): DraftLine {
  return { key: `draft-${crypto.randomUUID()}`, values: {}, raw: {}, names: {}, errors: {} };
}

export function hasContent(draft: DraftLine, editableFields: Api.FieldInfo[]): boolean {
  return editableFields.some((field) => {
    const raw = draft.raw[field.name];
    if (raw !== undefined && raw.trim() !== "") return true;
    const val = draft.values[field.name];
    return val !== undefined && val !== null && val !== "";
  });
}
