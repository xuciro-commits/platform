import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Field } from "@astryxdesign/core/Field";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { useId, useState } from "react";
import { t } from "../i18n";
import type { InputStatus } from "./fieldRules";
import {
  LedgerBalancesEditor,
  MatchKeysEditor,
  MatchPreferEditor,
  ObjectSpatialViewEditor,
  ObservationBindingEditor,
  ObservationDecisionEditor,
  PipelineExpectationsEditor,
} from "./SpecializedJsonEditors";

export function StringListInput({
  label,
  description,
  required,
  labelHidden,
  value,
  onChange,
}: {
  label: string;
  description?: string;
  required?: boolean;
  labelHidden?: boolean;
  value: unknown;
  onChange: (next: string[]) => void;
}) {
  const id = useId();
  const items = Array.isArray(value) ? value.map(String) : [];
  const [draft, setDraft] = useState("");

  const addItem = () => {
    const trimmed = draft.trim();
    if (!trimmed) return;
    if (!items.includes(trimmed)) onChange([...items, trimmed]);
    setDraft("");
  };

  return (
    <Field label={label} inputID={id} isRequired={required} isLabelHidden={labelHidden} description={description}>
      <VStack gap={2}>
        <HStack gap={2} vAlign="center">
          <StackItem size="fill">
            <TextInput
              id={id}
              label={label}
              isLabelHidden
              value={draft}
              onChange={setDraft}
              onEnter={addItem}
              placeholder={t("Type an item and press Enter…")}
            />
          </StackItem>
          <Button label={t("Add")} variant="secondary" size="sm" isDisabled={!draft.trim()} onClick={addItem} />
        </HStack>
        {items.length > 0 && (
          <HStack gap={1.5} wrap="wrap">
            {items.map((item) => (
              <Button
                key={item}
                label={`${item} ×`}
                variant="ghost"
                size="sm"
                onClick={() => onChange(items.filter((candidate) => candidate !== item))}
              />
            ))}
          </HStack>
        )}
      </VStack>
    </Field>
  );
}

type StepRow = { name?: string; kind?: string; act?: string; next?: string; expression?: string };
type ConditionTriple = [string, string, unknown];

function parseValue(raw: unknown): unknown {
  if (typeof raw === "string") {
    const trimmed = raw.trim();
    if (!trimmed) return undefined;
    try {
      return JSON.parse(trimmed);
    } catch {
      return raw;
    }
  }
  return raw;
}

export function StructuredJsonInput({
  name,
  label,
  description,
  required,
  labelHidden,
  status,
  value,
  onChange,
}: {
  name: string;
  label: string;
  description?: string;
  required?: boolean;
  labelHidden?: boolean;
  status?: InputStatus;
  value: unknown;
  onChange: (next: unknown) => void;
}) {
  const id = useId();
  const parsed = parseValue(value);
  const specializedNames = new Set(["expectations", "keys", "prefer", "subjectBinding", "decision", "balances", "view", "objectView"]);
  const isSpecialized = specializedNames.has(name);
  const isStepsField = name === "steps";
  const isConditionsField = ["where", "domain", "filter", "trigger"].includes(name) && (parsed === undefined || Array.isArray(parsed));
  const isFlatMap = !isSpecialized && !isStepsField && !isConditionsField && (parsed === undefined || (typeof parsed === "object" && parsed !== null && !Array.isArray(parsed)));

  const [mode, setMode] = useState<"visual" | "code">(isSpecialized || isStepsField || isConditionsField || isFlatMap ? "visual" : "code");
  const [rawText, setRawText] = useState(() => (parsed === undefined ? "" : JSON.stringify(parsed, null, 2)));
  const [parseError, setParseError] = useState("");
  const [newKey, setNewKey] = useState("");
  const [newVal, setNewVal] = useState("");

  const syncValue = (next: unknown) => {
    onChange(next);
    setRawText(next === undefined ? "" : JSON.stringify(next, null, 2));
    setParseError("");
  };

  const steps: StepRow[] = Array.isArray(parsed) ? (parsed as StepRow[]) : [];
  const triples: ConditionTriple[] = Array.isArray(parsed)
    ? (parsed.filter((r) => Array.isArray(r) && r.length >= 3) as ConditionTriple[])
    : [];
  const kvObj: Record<string, unknown> = typeof parsed === "object" && parsed !== null && !Array.isArray(parsed)
    ? (parsed as Record<string, unknown>)
    : {};

  return (
    <Field label={label} inputID={id} isRequired={required} isLabelHidden={labelHidden} description={description} status={status}>
      <VStack gap={2}>
        <HStack justify="between" vAlign="center">
          <SegmentedControl size="sm" label={t("Editor mode")} value={mode} onChange={(next) => setMode(next as "visual" | "code")}>
            <SegmentedControlItem value="visual" label={t("Visual builder")} />
            <SegmentedControlItem value="code" label={t("JSON spec")} />
          </SegmentedControl>
        </HStack>

        {mode === "code" ? (
          <VStack gap={2}>
            <TextArea
              id={id}
              label={label}
              isLabelHidden
              rows={5}
              value={rawText}
              onChange={(txt) => {
                setRawText(txt);
                if (!txt.trim()) {
                  setParseError("");
                  onChange(undefined);
                  return;
                }
                try {
                  const next = JSON.parse(txt);
                  setParseError("");
                  onChange(next);
                } catch (err) {
                  setParseError(err instanceof Error ? err.message : t("Invalid JSON"));
                }
              }}
            />
            {parseError && <Banner status="error" title={t("Invalid JSON")} description={parseError} />}
          </VStack>
        ) : name === "expectations" ? (
          <PipelineExpectationsEditor value={parsed} onChange={syncValue} />
        ) : name === "keys" ? (
          <MatchKeysEditor value={parsed} onChange={syncValue} />
        ) : name === "prefer" ? (
          <MatchPreferEditor value={parsed} onChange={syncValue} />
        ) : name === "subjectBinding" ? (
          <ObservationBindingEditor value={parsed} onChange={syncValue} />
        ) : name === "decision" ? (
          <ObservationDecisionEditor value={parsed} onChange={syncValue} />
        ) : name === "balances" ? (
          <LedgerBalancesEditor value={parsed} onChange={syncValue} />
        ) : (name === "view" || name === "objectView") ? (
          <ObjectSpatialViewEditor value={parsed} onChange={syncValue} />
        ) : isStepsField ? (
          <VStack gap={2}>
            {steps.map((step, idx) => (
              <Card key={idx} padding={3}>
                <VStack gap={2}>
                  <HStack justify="between" vAlign="center">
                    <Token label={`${t("Step")} #${idx + 1}`} color="blue" size="sm" />
                    <Button
                      label={t("Remove")}
                      variant="ghost"
                      size="sm"
                      onClick={() => syncValue(steps.filter((_, i) => i !== idx))}
                    />
                  </HStack>
                  <HStack gap={2} wrap="wrap">
                    <StackItem size="fill">
                      <TextInput
                        label={t("Step ID")}
                        value={step.name ?? ""}
                        onChange={(v) => syncValue(steps.map((s, i) => (i === idx ? { ...s, name: v } : s)))}
                      />
                    </StackItem>
                    <StackItem size="fill">
                      <Selector
                        label={t("Step kind")}
                        value={step.kind ?? "act"}
                        onChange={(v) => syncValue(steps.map((s, i) => (i === idx ? { ...s, kind: v } : s)))}
                        options={[
                          { value: "act", label: t("Execute action") },
                          { value: "notify", label: t("Send notification") },
                          { value: "filter", label: t("Filter rows") },
                          { value: "project", label: t("Project columns") },
                          { value: "aggregate", label: t("Aggregate") },
                          { value: "branch", label: t("Conditional branch") },
                        ]}
                      />
                    </StackItem>
                    <StackItem size="fill">
                      <TextInput
                        label={t("Action or expression")}
                        value={step.act ?? step.expression ?? ""}
                        onChange={(v) => syncValue(steps.map((s, i) => (i === idx ? { ...s, act: v } : s)))}
                      />
                    </StackItem>
                    <StackItem size="fill">
                      <TextInput
                        label={t("Next step")}
                        value={step.next ?? ""}
                        onChange={(v) => syncValue(steps.map((s, i) => (i === idx ? { ...s, next: v || undefined } : s)))}
                      />
                    </StackItem>
                  </HStack>
                </VStack>
              </Card>
            ))}
            <HStack>
              <Button
                label={t("Add step")}
                variant="secondary"
                size="sm"
                onClick={() => syncValue([...steps, { name: `step_${steps.length + 1}`, kind: "act" }])}
              />
            </HStack>
          </VStack>
        ) : isConditionsField ? (
          <VStack gap={2}>
            {triples.map((triple, idx) => (
              <HStack key={idx} gap={2} vAlign="end">
                <StackItem size="fill">
                  <TextInput
                    label={t("Field")}
                    value={String(triple[0] ?? "")}
                    onChange={(v) => syncValue(triples.map((r, i) => (i === idx ? [v, r[1], r[2]] : r)))}
                  />
                </StackItem>
                <Selector
                  label={t("Operator")}
                  value={String(triple[1] ?? "=")}
                  onChange={(v) => syncValue(triples.map((r, i) => (i === idx ? [r[0], v, r[2]] : r)))}
                  options={[
                    { value: "=", label: "=" },
                    { value: "!=", label: "!=" },
                    { value: ">", label: ">" },
                    { value: ">=", label: ">=" },
                    { value: "<", label: "<" },
                    { value: "<=", label: "<=" },
                    { value: "in", label: "in" },
                  ]}
                />
                <StackItem size="fill">
                  <TextInput
                    label={t("Value")}
                    value={typeof triple[2] === "string" ? triple[2] : JSON.stringify(triple[2] ?? "")}
                    onChange={(v) => syncValue(triples.map((r, i) => (i === idx ? [r[0], r[1], v] : r)))}
                  />
                </StackItem>
                <Button
                  label={t("Remove")}
                  variant="ghost"
                  size="sm"
                  onClick={() => syncValue(triples.filter((_, i) => i !== idx))}
                />
              </HStack>
            ))}
            <HStack>
              <Button
                label={t("Add condition")}
                variant="secondary"
                size="sm"
                onClick={() => syncValue([...triples, ["state", "=", "active"]])}
              />
            </HStack>
          </VStack>
        ) : (
          <VStack gap={2}>
            {Object.entries(kvObj).map(([k, v]) => (
              <HStack key={k} gap={2} vAlign="center">
                <Token label={k} color="gray" size="sm" />
                <StackItem size="fill">
                  <Text type="code" maxLines={1}>{typeof v === "string" ? v : JSON.stringify(v)}</Text>
                </StackItem>
                <Button
                  label={t("Remove")}
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    const copy = { ...kvObj };
                    delete copy[k];
                    syncValue(copy);
                  }}
                />
              </HStack>
            ))}
            <HStack gap={2} vAlign="end">
              <StackItem size="fill">
                <TextInput label={t("Property key")} value={newKey} onChange={setNewKey} placeholder={t("Key")} />
              </StackItem>
              <StackItem size="fill">
                <TextInput label={t("Value")} value={newVal} onChange={setNewVal} placeholder={t("Value")} />
              </StackItem>
              <Button
                label={t("Add entry")}
                variant="secondary"
                size="sm"
                isDisabled={!newKey.trim()}
                onClick={() => {
                  let parsedVal: unknown = newVal;
                  if (newVal === "true") parsedVal = true;
                  else if (newVal === "false") parsedVal = false;
                  else if (newVal.trim() !== "" && Number.isFinite(Number(newVal))) parsedVal = Number(newVal);
                  syncValue({ ...kvObj, [newKey.trim()]: parsedVal });
                  setNewKey("");
                  setNewVal("");
                }}
              />
            </HStack>
          </VStack>
        )}
      </VStack>
    </Field>
  );
}
