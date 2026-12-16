import { Button } from "@astryxdesign/core/Button";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MultiSelector } from "@astryxdesign/core/MultiSelector";
import { Selector } from "@astryxdesign/core/Selector";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useEffect, useState } from "react";
import type { Api } from "../host";
import { t } from "../i18n";

export type ConditionKind = "discrete" | "integer" | "decimal" | "money";
export type ConditionOperator = "=" | "<=" | "<" | ">=" | ">";
export type ConditionSource = {
  name: string;
  title: string;
  kind?: ConditionKind;
  values: { value: string; label: string }[];
};

const numericKinds = new Set<string>(["integer", "decimal", "money"]);
const decimalPattern = /^[+-]?(?:\d+(?:\.\d+)?|\.\d+)$/;
const integerPattern = /^[+-]?\d+$/;

export const choicesOf = (value: unknown) =>
  (Array.isArray(value) ? value.map(String) : typeof value === "string" ? value.split(",") : []).flatMap((item) => {
    const [name, ...title] = item.split(":");
    return name.trim() ? [{ value: name.trim(), label: t(title.join(":").trim() || name.trim()) }] : [];
  });

export function conditionSources(
  fields: { name?: unknown; title?: unknown; type?: unknown; choices?: unknown; when?: unknown }[],
  states: { name?: unknown; title?: unknown }[],
  self?: unknown,
  options?: { includeNumeric?: boolean },
): ConditionSource[] {
  const fromFields = fields.flatMap((field): ConditionSource[] => {
    if (!field.name || field.name === self || field.when) return [];
    const name = String(field.name);
    const title = t(String(field.title ?? name));
    const fieldType = String(field.type ?? "");
    if (fieldType === "choice") return [{ name, title, kind: "discrete", values: choicesOf(field.choices) }];
    if (fieldType === "boolean") {
      return [{ name, title, kind: "discrete", values: [{ value: "true", label: t("Yes") }, { value: "false", label: t("No") }] }];
    }
    if (options?.includeNumeric && numericKinds.has(fieldType)) {
      return [{ name, title, kind: fieldType as ConditionKind, values: [] }];
    }
    return [];
  });
  const named = states.filter((state) => state.name);
  return named.length
    ? [
        ...fromFields,
        {
          name: "state",
          title: t("State"),
          kind: "discrete",
          values: named.map((state) => ({ value: String(state.name), label: t(String(state.title ?? state.name)) })),
        },
      ]
    : fromFields;
}

type ParsedCondition = {
  field: string;
  operator: ConditionOperator;
  values: string[];
  threshold: string;
};

export function parseConditionText(text: string): ParsedCondition {
  const trimmed = text.trim();
  if (!trimmed) return { field: "", operator: "=", values: [], threshold: "" };
  const match = /^([a-zA-Z0-9_.]+)\s*(<=|>=|<|>|=)\s*(.*)$/.exec(trimmed);
  if (!match) return { field: "", operator: "=", values: [], threshold: "" };
  const [, field, rawOp, rhs] = match;
  const operator = rawOp as ConditionOperator;
  const cleanRhs = rhs.trim();
  return {
    field,
    operator,
    values: operator === "=" ? cleanRhs.split(",").map((s) => s.trim()).filter(Boolean) : [],
    threshold: cleanRhs,
  };
}

function formatDiscrete(field: string, values: string[]) {
  return field && values.length ? `${field}=${values.join(",")}` : "";
}

function formatNumeric(field: string, operator: ConditionOperator, threshold: string) {
  const clean = threshold.trim();
  return field && clean ? `${field}${operator}${clean}` : "";
}

function isNumericSource(source?: ConditionSource) {
  return Boolean(source?.kind && source.kind !== "discrete");
}

function fits(text: string, sources: ConditionSource[]) {
  if (!text.trim()) return true;
  const parsed = parseConditionText(text);
  if (!parsed.field) return false;
  const source = sources.find((candidate) => candidate.name === parsed.field);
  if (!source) return false;
  if (isNumericSource(source)) {
    const pattern = source.kind === "integer" ? integerPattern : decimalPattern;
    return pattern.test(parsed.threshold);
  }
  return parsed.operator === "=" && parsed.values.length > 0 && parsed.values.every((val) => source.values.some((opt) => opt.value === val));
}

export function ConditionFields({
  label,
  field,
  values,
  sources,
  onChange,
}: {
  label: string;
  field: string;
  values: string[];
  sources: ConditionSource[];
  onChange: (field: string, values: string[]) => void;
}) {
  const source = sources.find((candidate) => candidate.name === field);
  return (
    <HStack gap={2} vAlign="end">
      <StackItem size="fill">
        <Selector
          label={label}
          placeholder={t("Always")}
          hasClear
          options={sources.map((candidate) => ({ value: candidate.name, label: candidate.title }))}
          value={source ? field : null}
          onChange={(next) => onChange(next ?? "", [])}
        />
      </StackItem>
      {source && (
        <StackItem size="fill">
          <MultiSelector label={t("Values")} options={source.values} value={values} onChange={(next) => onChange(field, next)} isRequired />
        </StackItem>
      )}
    </HStack>
  );
}

export function ReferenceConditions({
  value,
  sources,
  onChange,
}: {
  value: Api.FieldCondition[];
  sources: ConditionSource[];
  onChange: (value: Api.FieldCondition[]) => void;
}) {
  return (
    <VStack gap={2}>
      {value.map((condition, i) => (
        <HStack key={i} gap={2} vAlign="end">
          <StackItem size="fill">
            <ConditionFields
              label={t("Reference filter")}
              field={condition.field}
              values={condition.in}
              sources={sources.filter((source) => source.name === condition.field || !value.some((other) => other.field === source.name))}
              onChange={(field, values) => onChange(value.map((other, index) => (index === i ? { field, in: values } : other)))}
            />
          </StackItem>
          <Button label={t("Remove")} variant="secondary" size="sm" onClick={() => onChange(value.filter((_, index) => index !== i))} />
        </HStack>
      ))}
      {value.length < Math.min(sources.length, 16) && (
        <HStack hAlign="start">
          <Button label={t("Add condition")} variant="secondary" size="sm" onClick={() => onChange([...value, { field: "", in: [] }])} />
        </HStack>
      )}
    </VStack>
  );
}

const operatorOptions: { value: ConditionOperator; label: string }[] = [
  { value: "<=", label: "At most (≤)" },
  { value: "<", label: "Less than" },
  { value: ">=", label: "At least (≥)" },
  { value: ">", label: "Greater than" },
  { value: "=", label: "Equals" },
];

export function ConditionBuilder({
  label,
  value,
  sources,
  onChange,
}: {
  label: string;
  value: string;
  sources: ConditionSource[];
  onChange: (value: string) => void;
}) {
  const [asText, setAsText] = useState(() => !fits(value, sources));
  const [picked, setPicked] = useState<ParsedCondition>(() => parseConditionText(value));

  useEffect(() => {
    if (!asText && fits(value, sources)) {
      setPicked(parseConditionText(value));
    }
  }, [value, sources, asText]);

  const source = sources.find((candidate) => candidate.name === picked.field);
  const numeric = isNumericSource(source);

  const selectField = (nextField: string | null) => {
    const clean = nextField ?? "";
    const target = sources.find((candidate) => candidate.name === clean);
    const defaultOp: ConditionOperator = isNumericSource(target) ? "<=" : "=";
    setPicked({ field: clean, operator: defaultOp, values: [], threshold: "" });
    onChange("");
  };

  if (asText) {
    return (
      <VStack gap={2}>
        <TextInput label={label} value={value} onChange={(next) => onChange(next.trim())} />
        <HStack hAlign="start">
          <Button
            label={t("Edit with fields")}
            variant="secondary"
            size="sm"
            onClick={() => {
              setPicked(parseConditionText(value));
              setAsText(false);
            }}
          />
        </HStack>
      </VStack>
    );
  }

  return (
    <VStack gap={2}>
      <HStack gap={2} vAlign="end" wrap="wrap">
        <StackItem size="fill">
          <Selector
            label={label}
            placeholder={t("Always")}
            hasClear
            options={sources.map((candidate) => ({ value: candidate.name, label: candidate.title }))}
            value={source ? picked.field : null}
            onChange={selectField}
          />
        </StackItem>
        {source && !numeric && (
          <StackItem size="fill">
            <MultiSelector
              label={t("Values")}
              options={source.values}
              value={picked.values}
              onChange={(nextValues) => {
                setPicked((prev) => ({ ...prev, operator: "=", values: nextValues }));
                onChange(formatDiscrete(picked.field, nextValues));
              }}
              isRequired
            />
          </StackItem>
        )}
        {source && numeric && (
          <>
            <StackItem size="fill">
              <Selector
                label={t("Operator")}
                options={operatorOptions.map((opt) => ({ value: opt.value, label: t(opt.label) }))}
                value={picked.operator}
                onChange={(nextOp) => {
                  const op = (nextOp || "<=") as ConditionOperator;
                  setPicked((prev) => ({ ...prev, operator: op }));
                  onChange(formatNumeric(picked.field, op, picked.threshold));
                }}
              />
            </StackItem>
            <StackItem size="fill">
              <TextInput
                label={t("Threshold")}
                value={picked.threshold}
                onChange={(nextThreshold) => {
                  const cleaned = nextThreshold.replace(/[^\d.+-]/g, "");
                  setPicked((prev) => ({ ...prev, threshold: cleaned }));
                  onChange(formatNumeric(picked.field, picked.operator, cleaned));
                }}
                isRequired
              />
            </StackItem>
          </>
        )}
      </HStack>
    </VStack>
  );
}
