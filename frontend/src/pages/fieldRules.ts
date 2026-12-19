import type { Api } from "../host";

export type InputStatus = { type: "error" | "success"; message?: string };

const typed = new Set(["string", "text", "longtext", "date", "datetime", "entity", "member", "json", "object"]);
const numeric = new Set(["integer", "decimal", "float", "number", "money", "quantity"]);
const multiple = new Set(["member[]", "action[]"]);

export function isNumericParameter(type: string) { return numeric.has(type); }

export function isMultipleParameter(type: string) { return multiple.has(type); }

export function enterable(parameter: Api.Field): boolean {
  if (parameter.type === "lines") return Boolean(parameter.fields?.length && parameter.fields.every(enterable));
  return Boolean(parameter.ref || parameter.refType || parameter.from || parameter.choices?.length) || parameter.type === "boolean" || parameter.type === "attachment" || parameter.type === "string[]" || typed.has(parameter.type) || isNumericParameter(parameter.type) || isMultipleParameter(parameter.type);
}

export function settles(parameter: Api.Field, field?: Api.FieldInfo) {
  return Boolean(parameter.ref || parameter.refType || field?.refType || parameter.choices) || field?.type === "reference" || field?.type === "member" || parameter.type === "member" || parameter.type === "reference" || parameter.type === "boolean" || parameter.type === "attachment" || parameter.type === "string[]" || isNumericParameter(parameter.type) || isMultipleParameter(parameter.type);
}

export function missingValue(parameter: Api.Field, value: unknown): boolean {
  if (value == null || value === "") return Boolean(parameter.required);
  if (parameter.type === "quantity") {
    if (!parameter.required) return false;
    if (typeof value !== "object" || value === null || !("amount" in value) || !("unit" in value)) return true;
    const candidate = value as { amount?: unknown; unit?: unknown };
    return String(candidate.amount ?? "").trim() === "" || String(candidate.unit ?? "").trim() === "";
  }
  if (parameter.type === "lines" && Array.isArray(value)) {
    return (Boolean(parameter.required) && value.length === 0) ||
      value.some((row) => parameter.fields?.some((field) => missingValue(field, row[field.name])));
  }
  if (parameter.type === "string[]" && Array.isArray(value)) {
    return Boolean(parameter.required) && value.length === 0;
  }
  return parameter.type === "action[]" && Boolean(parameter.required) && Array.isArray(value) && value.length === 0;
}

export function referenceTypeField(parameter: Api.Field, described?: Api.EntityInfo) {
  return parameter.refType ?? described?.fields.find(field => field.name === parameter.name)?.refType;
}

export function dependentReferences(name: string, parameters: Api.Field[], described?: Api.EntityInfo) {
  return parameters.filter((parameter) => {
    if (referenceTypeField(parameter, described) === name) return true;
    const refWhere = parameter.refWhere ?? described?.fields.find((field) => field.name === parameter.name)?.refWhere;
    return Boolean(refWhere?.some((condition) => condition.fromField === name));
  }).map((parameter) => parameter.name);
}

export function changeInput(values: Record<string, unknown>, name: string, value: unknown, parameters: Api.Field[], described?: Api.EntityInfo) {
  const next = { ...values, [name]: value };
  if (values[name] !== value) for (const dependent of dependentReferences(name, parameters, described)) next[dependent] = "";
  return next;
}
