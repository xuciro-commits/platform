import type { Api } from "../../host";

const SCALE_DIGITS = 12;
const SCALE = 10n ** 12n;

export type ExactTotal =
  | { kind: "money"; currency: string; scaled: bigint; formatted: { amount: string; currency: string } }
  | { kind: "mixed"; currencies: string[] }
  | { kind: "number"; scaled: bigint; text: string; unit?: string };

function unwrapEnvelope(value: unknown): unknown {
  if (typeof value === "object" && value !== null && "kind" in value && "value" in value) {
    return (value as { value: unknown }).value;
  }
  return value;
}

export function parseScaled(raw: unknown): bigint | undefined {
  const unwrapped = unwrapEnvelope(raw);
  if (typeof unwrapped === "bigint") return unwrapped * SCALE;
  if (typeof unwrapped === "number") {
    if (!Number.isFinite(unwrapped)) return undefined;
    return parseScaled(String(unwrapped));
  }
  if (typeof unwrapped !== "string") return undefined;
  const trimmed = unwrapped.trim().replace(/,/g, "");
  if (!trimmed) return undefined;
  const match = /^([+-])?(\d+)(?:\.(\d+))?(?:[eE]([+-]?\d+))?$/.exec(trimmed);
  if (!match) return undefined;
  const negative = match[1] === "-";
  let digits = (match[2] ?? "0") + (match[3] ?? "");
  let fracLen = (match[3] ?? "").length;
  const exp = match[4] ? Number(match[4]) : 0;
  if (!Number.isSafeInteger(exp)) return undefined;
  if (exp > 0) {
    if (exp >= fracLen) {
      digits += "0".repeat(exp - fracLen);
      fracLen = 0;
    } else {
      fracLen -= exp;
    }
  } else if (exp < 0) {
    fracLen += -exp;
  }
  if (fracLen > SCALE_DIGITS) {
    digits = digits.slice(0, Math.max(0, digits.length - (fracLen - SCALE_DIGITS))) || "0";
    fracLen = SCALE_DIGITS;
  }
  const padded = fracLen < SCALE_DIGITS ? digits + "0".repeat(SCALE_DIGITS - fracLen) : digits;
  const value = BigInt(padded || "0");
  return negative ? -value : value;
}

export function formatScaled(scaled: bigint, maxDecimals = 2): string {
  const negative = scaled < 0n;
  const abs = negative ? -scaled : scaled;
  const whole = abs / SCALE;
  const remainder = abs % SCALE;
  if (remainder === 0n || maxDecimals <= 0) {
    return (negative ? "-" : "") + whole.toString();
  }
  const full = remainder.toString().padStart(SCALE_DIGITS, "0");
  const keep = Math.min(SCALE_DIGITS, maxDecimals);
  let cut = full.slice(0, keep);
  const nextDigit = keep < SCALE_DIGITS ? Number(full[keep] ?? "0") : 0;
  if (nextDigit >= 5) {
    const bumped = BigInt(cut) + 1n;
    const bumpedStr = bumped.toString().padStart(keep, "0");
    if (bumpedStr.length > keep) {
      return (negative ? "-" : "") + (whole + 1n).toString();
    }
    cut = bumpedStr;
  }
  const trimmed = cut.replace(/0+$/, "");
  return (negative ? "-" : "") + whole.toString() + (trimmed ? "." + trimmed : "");
}

function parseMinorMoney(raw: unknown): { minor: bigint; currency: string } | undefined {
  const given = unwrapEnvelope(raw);
  if (!given || typeof given !== "object" || !("amount" in given)) return undefined;
  const candidate = given as { amount?: unknown; currency?: unknown };
  const currency = typeof candidate.currency === "string" ? candidate.currency.trim().toUpperCase() : "";
  if (typeof candidate.amount === "bigint") {
    return { minor: candidate.amount, currency };
  }
  if (typeof candidate.amount === "number") {
    if (!Number.isFinite(candidate.amount)) return undefined;
    return { minor: BigInt(Math.round(candidate.amount)), currency };
  }
  if (typeof candidate.amount === "string") {
    const trimmed = candidate.amount.trim();
    if (/^[+-]?\d+$/.test(trimmed)) {
      return { minor: BigInt(trimmed), currency };
    }
    const scaled = parseScaled(trimmed);
    if (scaled !== undefined) {
      return { minor: scaled / SCALE, currency };
    }
  }
  return undefined;
}

export function extractMeasure(field: Api.FieldInfo, raw: unknown): { scaled: bigint; currency?: string; unit?: string } | undefined {
  if (raw == null || raw === "") return undefined;
  if (field.type === "money") {
    const parsed = parseMinorMoney(raw);
    if (!parsed) return undefined;
    return { scaled: parsed.minor, currency: parsed.currency };
  }
  const given = unwrapEnvelope(raw);
  if (field.type === "quantity" && typeof given === "object" && given !== null) {
    const q = given as { baseAmount?: unknown; baseUnit?: unknown; amount?: unknown; value?: unknown; unit?: unknown };
    const useBase = q.baseAmount != null && String(q.baseAmount).trim() !== "" && typeof q.baseUnit === "string" && q.baseUnit.trim() !== "";
    const scaled = parseScaled(useBase ? q.baseAmount : (q.amount ?? q.value));
    if (scaled === undefined) return undefined;
    const unit = useBase ? String(q.baseUnit).trim() : typeof q.unit === "string" ? q.unit.trim() : undefined;
    return { scaled, unit };
  }
  const scaled = parseScaled(given);
  if (scaled === undefined) return undefined;
  return { scaled };
}

export function rollupRows(rows: readonly Record<string, unknown>[], field: Api.FieldInfo | undefined): ExactTotal | undefined {
  if (!field) return undefined;
  if (field.type === "money") {
    const byCurrency = new Map<string, bigint>();
    for (const row of rows) {
      const m = extractMeasure(field, row[field.name]);
      if (!m) continue;
      const cur = m.currency ?? "";
      byCurrency.set(cur, (byCurrency.get(cur) ?? 0n) + m.scaled);
    }
    if (byCurrency.size === 0) return undefined;
    if (byCurrency.size > 1) return { kind: "mixed", currencies: [...byCurrency.keys()].filter(Boolean) };
    const [[currency, minor]] = [...byCurrency.entries()];
    return {
      kind: "money",
      currency,
      scaled: minor,
      formatted: { amount: minor.toString(), currency },
    };
  }
  let sum = 0n;
  let seen = 0;
  let unit: string | undefined;
  let unitMismatch = false;
  for (const row of rows) {
    const m = extractMeasure(field, row[field.name]);
    if (!m) continue;
    sum += m.scaled;
    seen += 1;
    if (m.unit) {
      if (unit && unit !== m.unit) unitMismatch = true;
      else unit = m.unit;
    }
  }
  if (unitMismatch || !seen) return undefined;
  const decimals = field.type === "integer" ? 0 : 2;
  return {
    kind: "number",
    scaled: sum,
    text: formatScaled(sum, decimals),
    unit,
  };
}

export function exactRatio(part: bigint, whole: bigint): number {
  if (whole <= 0n || part <= 0n) return 0;
  if (part >= whole) return 1;
  return Number((part * 10000n) / whole) / 10000;
}

export type ConservationBalance = {
  leftField: Api.FieldInfo;
  rightField: Api.FieldInfo;
  left: ExactTotal;
  right: ExactTotal;
  balanced: boolean;
  deltaText?: string;
  currency?: string;
};

const CONSERVATION_PAIRS: readonly [RegExp, RegExp][] = [
  [/^(?:total_?)?debit(?:_?amount)?$/i, /^(?:total_?)?credit(?:_?amount)?$/i],
  [/^in_?(?:qty|quantity|amount)$/i, /^out_?(?:qty|quantity|amount)$/i],
  [/^(?:grand_?)?total$/i, /^paid(?:_?amount)?$/i],
];

function formatMoneyMinorDelta(minorAbs: bigint): string {
  const major = minorAbs / 100n;
  const cents = (minorAbs % 100n).toString().padStart(2, "0");
  return `${major}.${cents}`;
}

export function detectConservation(rows: readonly Record<string, unknown>[], fields: readonly Api.FieldInfo[]): ConservationBalance | undefined {
  if (!rows.length) return undefined;
  const numericFields = fields.filter((f) => ["money", "decimal", "quantity", "integer"].includes(f.type));
  for (const [leftRe, rightRe] of CONSERVATION_PAIRS) {
    const leftField = numericFields.find((f) => leftRe.test(f.name));
    const rightField = numericFields.find((f) => f !== leftField && rightRe.test(f.name));
    if (!leftField || !rightField || leftField.type !== rightField.type) continue;
    const left = rollupRows(rows, leftField);
    const right = rollupRows(rows, rightField);
    if (!left || !right || left.kind === "mixed" || right.kind === "mixed") continue;
    if (left.kind === "money" && right.kind === "money" && left.currency !== right.currency) continue;
    const delta = left.scaled - right.scaled;
    const absDelta = delta < 0n ? -delta : delta;
    const balanced = delta === 0n;
    const currency = left.kind === "money" ? left.currency : undefined;
    const deltaText = balanced
      ? undefined
      : left.kind === "money"
        ? formatMoneyMinorDelta(absDelta)
        : formatScaled(absDelta, 2);
    return {
      leftField,
      rightField,
      left,
      right,
      balanced,
      deltaText,
      currency,
    };
  }
  return undefined;
}
