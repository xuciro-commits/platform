import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { t } from "../i18n";

type ExpectationItem = { column?: string; rule?: string; value?: string };
type MatchKeyItem = { fields?: string[]; normalize?: string };
type MatchPreferItem = { field?: string; producer?: string };
type BalanceItem = { name?: string; title?: string; keys?: string[]; measures?: string[] };

const splitCsv = (raw: string) => raw.split(",").map((s) => s.trim()).filter(Boolean);

export function PipelineExpectationsEditor({ value, onChange }: { value: unknown; onChange: (next: unknown) => void }) {
  const rows: ExpectationItem[] = Array.isArray(value) ? (value as ExpectationItem[]) : [];
  const update = (idx: number, patch: Partial<ExpectationItem>) =>
    onChange(rows.map((r, i) => (i === idx ? { ...r, ...patch } : r)));

  return (
    <VStack gap={2}>
      {rows.map((row, idx) => (
        <Card key={idx} padding={3}>
          <VStack gap={2}>
            <HStack justify="between" vAlign="center">
              <Token label={`${t("Quality assertion")} #${idx + 1}`} color="blue" size="sm" />
              <Button label={t("Remove")} variant="ghost" size="sm" onClick={() => onChange(rows.filter((_, i) => i !== idx))} />
            </HStack>
            <HStack gap={2} wrap="wrap">
              <StackItem size="fill">
                <TextInput label={t("Column")} value={row.column ?? ""} onChange={(v) => update(idx, { column: v })} placeholder={t("Column name")} />
              </StackItem>
              <StackItem size="fill">
                <Selector
                  label={t("Assertion rule")}
                  value={row.rule ?? "not_null"}
                  onChange={(v) => update(idx, { rule: v })}
                  options={[
                    { value: "not_null", label: t("Not null") },
                    { value: "unique", label: t("Unique") },
                    { value: "positive", label: t("Positive (> 0)") },
                    { value: "non_negative", label: t("Non-negative (>= 0)") },
                    { value: "min", label: t("Minimum value") },
                    { value: "max", label: t("Maximum value") },
                    { value: "regex", label: t("Regex pattern") },
                  ]}
                />
              </StackItem>
              <StackItem size="fill">
                <TextInput label={t("Threshold / pattern (optional)")} value={row.value ?? ""} onChange={(v) => update(idx, { value: v || undefined })} />
              </StackItem>
            </HStack>
          </VStack>
        </Card>
      ))}
      <HStack>
        <Button label={t("Add quality assertion")} variant="secondary" size="sm" onClick={() => onChange([...rows, { column: "", rule: "not_null" }])} />
      </HStack>
    </VStack>
  );
}

export function MatchKeysEditor({ value, onChange }: { value: unknown; onChange: (next: unknown) => void }) {
  const rows: MatchKeyItem[] = Array.isArray(value) ? (value as MatchKeyItem[]) : [];
  const update = (idx: number, patch: Partial<MatchKeyItem>) =>
    onChange(rows.map((r, i) => (i === idx ? { ...r, ...patch } : r)));

  return (
    <VStack gap={2}>
      {rows.map((row, idx) => (
        <Card key={idx} padding={3}>
          <HStack gap={2} vAlign="end" wrap="wrap">
            <StackItem size="fill">
              <TextInput
                label={t("Matching fields (comma-separated)")}
                value={(row.fields ?? []).join(", ")}
                onChange={(v) => update(idx, { fields: splitCsv(v) })}
                placeholder={t("taxId, email")}
              />
            </StackItem>
            <Selector
              label={t("Normalization")}
              value={row.normalize ?? ""}
              onChange={(v) => update(idx, { normalize: v || undefined })}
              options={[
                { value: "", label: t("Exact match") },
                { value: "trim_lower", label: t("Trim & lowercase") },
                { value: "digits", label: t("Digits only") },
                { value: "alnum", label: t("Alphanumeric") },
              ]}
            />
            <Button label={t("Remove")} variant="ghost" size="sm" onClick={() => onChange(rows.filter((_, i) => i !== idx))} />
          </HStack>
        </Card>
      ))}
      <HStack>
        <Button label={t("Add matching key")} variant="secondary" size="sm" onClick={() => onChange([...rows, { fields: [] }])} />
      </HStack>
    </VStack>
  );
}

export function MatchPreferEditor({ value, onChange }: { value: unknown; onChange: (next: unknown) => void }) {
  const rows: MatchPreferItem[] = Array.isArray(value) ? (value as MatchPreferItem[]) : [];
  const update = (idx: number, patch: Partial<MatchPreferItem>) =>
    onChange(rows.map((r, i) => (i === idx ? { ...r, ...patch } : r)));

  return (
    <VStack gap={2}>
      {rows.map((row, idx) => (
        <HStack key={idx} gap={2} vAlign="end">
          <StackItem size="fill">
            <TextInput label={t("Field")} value={row.field ?? ""} onChange={(v) => update(idx, { field: v })} placeholder={t("Field name")} />
          </StackItem>
          <StackItem size="fill">
            <TextInput label={t("Winning source / producer")} value={row.producer ?? ""} onChange={(v) => update(idx, { producer: v })} placeholder={t("Dataset or source name")} />
          </StackItem>
          <Button label={t("Remove")} variant="ghost" size="sm" onClick={() => onChange(rows.filter((_, i) => i !== idx))} />
        </HStack>
      ))}
      <HStack>
        <Button label={t("Add survivorship preference")} variant="secondary" size="sm" onClick={() => onChange([...rows, { field: "", producer: "" }])} />
      </HStack>
    </VStack>
  );
}

export function ObservationBindingEditor({ value, onChange }: { value: unknown; onChange: (next: unknown) => void }) {
  const cur = (typeof value === "object" && value !== null && !Array.isArray(value) ? value : {}) as Record<string, unknown>;
  const objName = typeof cur.object === "object" && cur.object !== null
    ? String((cur.object as { name?: string }).name ?? "")
    : String(cur.object ?? "");
  const patch = (next: Record<string, unknown>) => onChange({ ...cur, ...next });

  return (
    <Card padding={3}>
      <FormLayout>
        <TextInput
          label={t("Binding link / object")}
          value={objName}
          onChange={(v) => patch({ object: v ? { kind: "object", name: v } : undefined })}
        />
        <TextInput label={t("Subject field")} value={String(cur.subjectField ?? "")} onChange={(v) => patch({ subjectField: v })} />
        <TextInput label={t("Device field")} value={String(cur.deviceField ?? "")} onChange={(v) => patch({ deviceField: v })} />
        <TextInput label={t("Valid-from field")} value={String(cur.validFromField ?? "")} onChange={(v) => patch({ validFromField: v })} />
        <TextInput label={t("Valid-until field (optional)")} value={String(cur.validUntilField ?? "")} onChange={(v) => patch({ validUntilField: v || undefined })} />
      </FormLayout>
    </Card>
  );
}

export function ObservationDecisionEditor({ value, onChange }: { value: unknown; onChange: (next: unknown) => void }) {
  const cur = (typeof value === "object" && value !== null && !Array.isArray(value) ? value : {}) as Record<string, unknown>;
  const actName = typeof cur.action === "object" && cur.action !== null
    ? String((cur.action as { name?: string }).name ?? "")
    : String(cur.action ?? "");
  const patch = (next: Record<string, unknown>) => onChange({ ...cur, ...next });

  return (
    <Card padding={3}>
      <FormLayout>
        <Selector
          label={t("Evaluation mode")}
          value={String(cur.mode ?? "summary")}
          onChange={(v) => patch({ mode: v })}
          options={[
            { value: "summary", label: t("Window summary") },
            { value: "intervals", label: t("Continuous intervals") },
          ]}
        />
        <TextInput
          label={t("Trigger expression (WHEN)")}
          value={typeof cur.when === "string" ? cur.when : (cur.when ? JSON.stringify(cur.when) : "")}
          onChange={(v) => patch({ when: v })}
          placeholder={t("summary.max > 80")}
        />
        <TextInput
          label={t("Target action schema")}
          value={actName}
          onChange={(v) => patch({ action: v ? { kind: "action", name: v } : undefined })}
        />
      </FormLayout>
    </Card>
  );
}

export function LedgerBalancesEditor({ value, onChange }: { value: unknown; onChange: (next: unknown) => void }) {
  const rows: BalanceItem[] = Array.isArray(value) ? (value as BalanceItem[]) : [];
  const update = (idx: number, patch: Partial<BalanceItem>) =>
    onChange(rows.map((r, i) => (i === idx ? { ...r, ...patch } : r)));

  return (
    <VStack gap={2}>
      {rows.map((row, idx) => (
        <Card key={idx} padding={3}>
          <VStack gap={2}>
            <HStack justify="between" vAlign="center">
              <Token label={`${t("Ledger balance")} #${idx + 1}`} color="purple" size="sm" />
              <Button label={t("Remove")} variant="ghost" size="sm" onClick={() => onChange(rows.filter((_, i) => i !== idx))} />
            </HStack>
            <FormLayout>
              <TextInput label={t("Balance API name")} value={row.name ?? ""} onChange={(v) => update(idx, { name: v })} />
              <TextInput label={t("Display title")} value={row.title ?? ""} onChange={(v) => update(idx, { title: v })} />
              <TextInput
                label={t("Dimension keys (comma-separated)")}
                value={(row.keys ?? []).join(", ")}
                onChange={(v) => update(idx, { keys: splitCsv(v) })}
              />
              <TextInput
                label={t("Conserved measure fields (comma-separated)")}
                value={(row.measures ?? []).join(", ")}
                onChange={(v) => update(idx, { measures: splitCsv(v) })}
              />
            </FormLayout>
          </VStack>
        </Card>
      ))}
      <HStack>
        <Button label={t("Add ledger balance")} variant="secondary" size="sm" onClick={() => onChange([...rows, { name: "", title: "", keys: [], measures: [] }])} />
      </HStack>
    </VStack>
  );
}

export function ObjectSpatialViewEditor({ value, onChange }: { value: unknown; onChange: (next: unknown) => void }) {
  const cur = (typeof value === "object" && value !== null && !Array.isArray(value) ? value : {}) as Record<string, unknown>;
  const plan = (typeof cur.plan === "object" && cur.plan !== null ? cur.plan : {}) as Record<string, unknown>;
  const patch = (next: Record<string, unknown>) => onChange({ ...cur, ...next });
  const patchPlan = (next: Record<string, unknown>) => onChange({ ...cur, plan: { ...plan, ...next } });

  return (
    <Card padding={3}>
      <FormLayout>
        <Selector
          label={t("Default surface layout")}
          value={String(cur.layout ?? "table")}
          onChange={(v) => patch({ layout: v })}
          options={[
            { value: "table", label: t("Table") },
            { value: "board", label: t("Board") },
            { value: "calendar", label: t("Calendar") },
            { value: "gantt", label: t("Gantt") },
            { value: "plan", label: t("2D spatial plan (Twin)") },
          ]}
        />
        <TextInput label={t("Spatial zone field")} value={String(plan.zoneField ?? "")} onChange={(v) => patchPlan({ zoneField: v || undefined })} />
        <TextInput label={t("2D pose X field")} value={String(plan.xField ?? "")} onChange={(v) => patchPlan({ xField: v || undefined })} />
        <TextInput label={t("2D pose Y field")} value={String(plan.yField ?? "")} onChange={(v) => patchPlan({ yField: v || undefined })} />
      </FormLayout>
    </Card>
  );
}
