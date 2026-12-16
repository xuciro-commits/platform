import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CheckboxInput } from "@astryxdesign/core/CheckboxInput";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MultiSelector } from "@astryxdesign/core/MultiSelector";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useMemo, useState } from "react";
import { type Api, reasonOf, send } from "../host";
import { currentCurrency, t } from "../i18n";
import { ConditionBuilder, type ConditionOperator, type ConditionSource, conditionSources, parseConditionText } from "./ConditionBuilder";
import { describe, type Values } from "./describe";
import { useOptions } from "./options";

export type ApprovalLevelDraft = {
  title: string;
  role?: string;
  manager?: boolean;
  all?: boolean;
};

export type ActionApprovalDraft = {
  pending: string;
  rejected?: string;
  levels: ApprovalLevelDraft[];
};

export type EditableActionRow = Values & {
  name?: string;
  title?: string;
  role?: string;
  read?: string;
  from?: string[];
  roles?: string[];
  inputs?: unknown[];
  approval?: ActionApprovalDraft;
  transaction?: Api.BusinessTxn;
  actionTypeId?: string;
  actionTypeRevision?: number;
  actionTypeName?: string;
};

const opSymbols: Record<ConditionOperator, string> = {
  "=": "=",
  "<=": "≤",
  "<": "<",
  ">=": "≥",
  ">": ">",
};

function currencyFractionDigits(currency: string): number {
  try {
    return new Intl.NumberFormat("en-US", { style: "currency", currency }).resolvedOptions().maximumFractionDigits ?? 2;
  } catch {
    return 2;
  }
}

function majorToExactMinor(decimalText: string, scale: number): string {
  const trimmed = decimalText.trim();
  const negative = trimmed.startsWith("-");
  const unsigned = trimmed.replace(/^[+-]/, "");
  const [wholeRaw = "0", fracRaw = ""] = unsigned.split(".");
  const whole = wholeRaw.replace(/^0+(?=\d)/, "") || "0";
  const paddedFrac = (fracRaw + "0".repeat(scale)).slice(0, scale);
  const combined = (whole + paddedFrac).replace(/^0+(?=\d)/, "") || "0";
  return negative && combined !== "0" ? `-${combined}` : combined;
}

function exactMinorToMajor(minorText: string, scale: number): string {
  const trimmed = String(minorText).trim();
  const negative = trimmed.startsWith("-");
  const digits = trimmed.replace(/^[+-]/, "").replace(/^0+(?=\d)/, "") || "0";
  if (scale <= 0) return negative && digits !== "0" ? `-${digits}` : digits;
  const padded = digits.padStart(scale + 1, "0");
  const whole = padded.slice(0, padded.length - scale);
  const frac = padded.slice(padded.length - scale).replace(/0+$/, "");
  const formatted = frac ? `${whole}.${frac}` : whole;
  return negative && formatted !== "0" ? `-${formatted}` : formatted;
}

export function buildActionGuard(
  when: string,
  fields: Values[],
  baseEntity: Api.EntityInfo | undefined,
  sources: ConditionSource[],
): { guard: Api.Expr; message: string } | undefined {
  const parsed = parseConditionText(when);
  if (!parsed.field) return undefined;
  const key = parsed.field;
  const isBase = key.startsWith("base.");
  const fieldName = isBase ? key.slice(5) : key;
  const fieldType = String(
    isBase
      ? (fieldName === "state" ? "choice" : baseEntity?.fields.find((field) => field.name === fieldName)?.type ?? "")
      : (fields.find((field) => field.name === fieldName)?.type ?? ""),
  );
  const matchedSource = sources.find((src) => src.name === key);

  if (fieldType === "integer" || fieldType === "decimal" || fieldType === "money") {
    const rawThreshold = parsed.threshold.trim();
    if (!rawThreshold) return undefined;
    const kind = fieldType;
    const left: Api.Expr = isBase
      ? { op: "path", kind, args: [{ op: "", ref: "base", kind: "reference" }], path: [fieldName] }
      : { op: "", ref: fieldName, kind };
    let litValue: unknown = rawThreshold;
    if (kind === "integer") {
      if (!/^[+-]?\d+$/.test(rawThreshold)) return undefined;
      litValue = rawThreshold.replace(/^\+/, "");
    } else if (kind === "decimal") {
      if (!/^[+-]?(?:\d+(?:\.\d+)?|\.\d+)$/.test(rawThreshold)) return undefined;
      litValue = rawThreshold.replace(/^\+/, "");
    } else {
      if (!/^[+-]?(?:\d+(?:\.\d+)?|\.\d+)$/.test(rawThreshold)) return undefined;
      const currency = currentCurrency() || "CNY";
      const minor = majorToExactMinor(rawThreshold, currencyFractionDigits(currency));
      litValue = { amount: minor, currency };
    }
    const guard: Api.Expr = {
      op: parsed.operator,
      kind: "boolean",
      args: [left, { op: "", kind, lit: { value: litValue } }],
    };
    const message = `${matchedSource?.title ?? key} ${opSymbols[parsed.operator]} ${rawThreshold}`;
    return { guard, message };
  }

  const rawValues = parsed.values;
  if (rawValues.length === 0) return undefined;
  const kind = fieldType === "boolean" ? "boolean" : fieldType === "choice" ? "choice" : fieldType === "reference" ? "reference" : "text";
  const left: Api.Expr = isBase
    ? { op: "path", kind, args: [{ op: "", ref: "base", kind: "reference" }], path: [fieldName] }
    : { op: "", ref: fieldName, kind };
  const comparisons: Api.Expr[] = rawValues.map((val) => ({
    op: "=",
    kind: "boolean",
    args: [left, { op: "", kind, lit: { value: kind === "boolean" ? val === "true" : val } }],
  }));
  const guard = comparisons.reduce((acc, next) => ({ op: "or", kind: "boolean", args: [acc, next] }));
  const valueLabels = rawValues.map((val) => matchedSource?.values.find((opt) => opt.value === val)?.label ?? val);
  const message = `${matchedSource?.title ?? key}: ${valueLabels.join(", ")}`;
  return { guard, message };
}

function extractRefKey(expr?: Api.Expr): string {
  if (!expr) return "";
  if (expr.ref) return expr.ref;
  if (expr.op === "path" && expr.args?.[0]?.ref === "base" && expr.path?.length === 1) return `base.${expr.path[0]}`;
  return "";
}

export function formatGuardToCondition(guard: Api.Expr | undefined): string {
  if (!guard) return "";
  if (guard.op === "or" && Array.isArray(guard.args) && guard.args.length > 0) {
    let field = "";
    const vals: string[] = [];
    for (const part of guard.args) {
      if (part.op !== "=" || !Array.isArray(part.args) || part.args.length !== 2) return "";
      const ref = extractRefKey(part.args[0]);
      if (!ref || (field && field !== ref)) return "";
      field = ref;
      const lit = part.args[1].lit?.value;
      if (lit === undefined || lit === null) return "";
      vals.push(String(lit));
    }
    return field && vals.length ? `${field}=${vals.join(",")}` : "";
  }
  if ((guard.op === "=" || guard.op === "<=" || guard.op === "<" || guard.op === ">=" || guard.op === ">") && Array.isArray(guard.args) && guard.args.length === 2) {
    const field = extractRefKey(guard.args[0]);
    const right = guard.args[1];
    const lit = right.lit?.value;
    if (!field || lit === undefined || lit === null) return "";
    if (right.kind === "money" && typeof lit === "object" && lit !== null && "amount" in lit) {
      const m = lit as { amount?: unknown; currency?: unknown };
      const scale = currencyFractionDigits(String(m.currency || currentCurrency() || "CNY"));
      return `${field}${guard.op}${exactMinorToMajor(String(m.amount ?? "0"), scale)}`;
    }
    return `${field}${guard.op}${String(lit)}`;
  }
  return "";
}

function transitionTargetOf(transaction?: Api.BusinessTxn): string | undefined {
  if (!transaction || transaction.steps.length !== 1) return undefined;
  const [step] = transaction.steps;
  const change = step.changes?.[0];
  if (step.kind !== "update" || step.target?.id !== "$subject" || step.when || step.changes?.length !== 1 || change?.field !== "state") {
    return undefined;
  }
  const value = change.expr?.lit?.value ?? (change.from?.startsWith("=") ? change.from.slice(1) : undefined);
  return typeof value === "string" ? value : undefined;
}

export function useActionConditionSources(
  fields: Values[],
  states: Values[],
  extendsType: string | undefined,
  entities: Api.EntityInfo[],
  catalog: Api.Action[],
): { sources: ConditionSource[]; baseEntity?: Api.EntityInfo } {
  const baseEntity = useMemo(
    () => (extendsType ? entities.find((entity) => entity.type === extendsType) : undefined),
    [entities, extendsType],
  );
  const baseDescribed = useMemo(
    () => (baseEntity ? describe(baseEntity, catalog) : undefined),
    [baseEntity, catalog],
  );
  const baseReferenceFields = useMemo(
    () => (baseDescribed ? baseDescribed.lanes.filter((field) => field.type === "reference").map((field) => field.name) : []),
    [baseDescribed],
  );
  const baseReferenceOptions = useOptions(baseDescribed, baseReferenceFields);

  const sources = useMemo<ConditionSource[]>(() => {
    const ownSources = conditionSources(fields, states, undefined, { includeNumeric: true });
    if (!baseEntity) return ownSources;
    const baseSources = conditionSources(baseEntity.fields, baseEntity.lifecycle?.states ?? [], undefined, { includeNumeric: true }).map((source) => ({
      ...source,
      name: `base.${source.name}`,
      title: `${t(baseEntity.title)} · ${source.title}`,
    }));
    const baseLaneSources: ConditionSource[] = (baseDescribed?.lanes ?? [])
      .filter((field) => field.type === "reference" && (baseReferenceOptions[field.name]?.length ?? 0) > 0)
      .map((field) => ({
        name: `base.${field.name}`,
        title: `${t(baseEntity.title)} · ${t(field.title)}`,
        kind: "discrete",
        values: (baseReferenceOptions[field.name] ?? []).map((opt) => ({ value: opt.value, label: opt.label })),
      }));
    return [...ownSources, ...baseLaneSources, ...baseSources];
  }, [baseDescribed, baseEntity, baseReferenceOptions, fields, states]);

  return { sources, baseEntity };
}

type SavedRevision = Promise<number | void>;
type SaveInlineAction = (updated: EditableActionRow) => SavedRevision;

export function ActionRuleDialog({
  subject,
  row,
  fields,
  states,
  access,
  extendsType,
  entities,
  catalog,
  objectId,
  close,
  saveInline,
  done,
}: {
  subject: string;
  row: EditableActionRow;
  fields: Values[];
  states: Values[];
  access: Values[];
  extendsType?: string;
  entities: Api.EntityInfo[];
  catalog: Api.Action[];
  objectId: string;
  close: () => void;
  saveInline?: SaveInlineAction;
  done: () => void;
}) {
  const { sources, baseEntity } = useActionConditionSources(fields, [], extendsType, entities, catalog);
  const initialTo = transitionTargetOf(row.transaction);
  const [title, setTitle] = useState(String(row.title ?? row.name ?? ""));
  const [from, setFrom] = useState<string[]>(() => (Array.isArray(row.from) ? row.from.map(String) : []));
  const [to, setTo] = useState(initialTo ?? "");
  const [roles, setRoles] = useState<string[]>(() => (Array.isArray(row.roles) ? row.roles.map(String) : []));
  const [when, setWhen] = useState(() => formatGuardToCondition(row.transaction?.guard));
  const [requireApproval, setRequireApproval] = useState(() => Boolean(row.approval?.levels?.length));
  const [pendingState, setPendingState] = useState(() => String(row.approval?.pending ?? states[0]?.name ?? ""));
  const [rejectedState, setRejectedState] = useState(() => String(row.approval?.rejected ?? ""));
  const [levels, setLevels] = useState<ApprovalLevelDraft[]>(() =>
    row.approval?.levels?.length
      ? row.approval.levels.map((lvl) => ({ title: lvl.title, role: lvl.role, manager: lvl.manager, all: lvl.all }))
      : [{ title: "", role: String(access.find((a) => a.read === "all")?.role ?? access[0]?.role ?? "") }],
  );
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const stateOptions = states.flatMap((st) => (st.name ? [{ value: String(st.name), label: t(String(st.title ?? st.name)) }] : []));
  const roleOptions = access.flatMap((entry) => (entry.role ? [{ value: String(entry.role), label: t(String(entry.role)) }] : []));
  const approverRoleOptions = access.flatMap((entry) =>
    entry.role && (!entry.read || entry.read === "all") ? [{ value: String(entry.role), label: t(String(entry.role)) }] : [],
  );

  const editActionType = catalog.find((a) => a.schema === "build.actiontype.edit");
  const publishActionType = catalog.find((a) => a.schema === "build.actiontype.publish");
  const publishObject = catalog.find((a) => a.schema === "build.object.publish");

  const invalidApproval =
    requireApproval &&
    (!pendingState ||
      levels.length === 0 ||
      levels.some((lvl) => !lvl.role && !lvl.manager));

  const missing = !title.trim() || (states.length > 0 && from.length === 0) || (initialTo !== undefined && !to) || invalidApproval;

  const apply = async () => {
    if (missing) return;
    setBusy(true);
    setFailure("");
    try {
      const guardSpec = when.trim() ? buildActionGuard(when, fields, baseEntity, sources) : undefined;
      const baseTxn: Api.BusinessTxn = row.transaction ?? {
        subject,
        steps: [
          {
            name: String(row.name || "update"),
            kind: "update",
            target: { type: subject, id: "$subject" },
            changes: to ? [{ field: "state", expr: { op: "", kind: "choice", lit: { value: to } } }] : [],
          },
        ],
      };
      const updatedSteps = initialTo !== undefined && to
        ? [{
            name: baseTxn.steps[0]?.name || "update",
            kind: "update" as const,
            target: { type: subject, id: "$subject" },
            changes: [{ field: "state", expr: { op: "", kind: "choice", lit: { value: to } } }],
          }]
        : baseTxn.steps;
      const nextTxn: Api.BusinessTxn = {
        ...baseTxn,
        subject,
        steps: updatedSteps,
      };
      if (guardSpec) {
        nextTxn.guard = guardSpec.guard;
        nextTxn.message = guardSpec.message;
      } else {
        delete nextTxn.guard;
        delete nextTxn.message;
      }
      const nextApproval: ActionApprovalDraft | undefined = requireApproval
        ? {
            pending: pendingState,
            ...(rejectedState ? { rejected: rejectedState } : {}),
            levels: levels.map((lvl) => ({
              title: lvl.title.trim() || t(lvl.role || "Approval"),
              ...(lvl.role ? { role: lvl.role } : {}),
              ...(lvl.manager ? { manager: true } : {}),
              ...(lvl.all ? { all: true } : {}),
            })),
          }
        : undefined;

      if (row.actionTypeId) {
        if (!editActionType || !publishActionType) throw new Error(t("This action is no longer available."));
        const cleanDef: Record<string, unknown> = {
          name: row.name,
          title: title.trim(),
          from: states.length > 0 ? from : [],
          ...(Array.isArray(row.inputs) && row.inputs.length > 0 ? { inputs: row.inputs } : {}),
          ...(roles.length > 0 ? { roles } : {}),
          ...(nextApproval ? { approval: nextApproval } : {}),
          transaction: nextTxn,
        };
        const edited = await send(
          editActionType,
          row.actionTypeId,
          { definition: cleanDef },
          row.actionTypeRevision ?? 1,
        );
        await send(publishActionType, row.actionTypeId, {}, edited.revision);
      } else if (saveInline) {
        const nextRow: EditableActionRow = {
          ...row,
          title: title.trim(),
          from: states.length > 0 ? from : [],
          transaction: nextTxn,
        };
        if (roles.length > 0) nextRow.roles = roles;
        else delete nextRow.roles;
        if (nextApproval) nextRow.approval = nextApproval;
        else delete nextRow.approval;
        delete nextRow.actionTypeId;
        delete nextRow.actionTypeRevision;
        delete nextRow.actionTypeName;
        const rev = await saveInline(nextRow);
        if (publishObject && typeof rev === "number" && rev > 0) {
          await send(publishObject, objectId, {}, rev);
        }
      }
      done();
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={close} purpose="form">
      <Layout
        header={<DialogHeader title={t("Edit action rule")} onOpenChange={close} />}
        content={
          <LayoutContent padding={4}>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Not saved")} description={failure} />}
              <TextInput label={t("What people call it")} isRequired value={title} onChange={setTitle} />
              {states.length > 0 && (
                <MultiSelector label={t("From states")} options={stateOptions} value={from} onChange={setFrom} />
              )}
              {initialTo !== undefined && stateOptions.length > 0 && (
                <Selector label={t("To state")} isRequired options={stateOptions} value={to} onChange={setTo} />
              )}
              {sources.length > 0 && (
                <ConditionBuilder label={t("Available when")} value={when} sources={sources} onChange={setWhen} />
              )}
              {roleOptions.length > 0 && (
                <MultiSelector label={t("Taken by")} options={roleOptions} value={roles} onChange={setRoles} placeholder={t("Select…")} />
              )}
              {states.length >= 2 && (
                <VStack gap={2}>
                  <CheckboxInput label={t("Require approval")} value={requireApproval} onChange={setRequireApproval} />
                  {requireApproval && (
                    <Card padding={3}>
                      <VStack gap={3}>
                        <HStack gap={2} wrap="wrap">
                          <StackItem size="fill">
                            <Selector label={t("Pending state")} isRequired options={stateOptions} value={pendingState} onChange={setPendingState} />
                          </StackItem>
                          <StackItem size="fill">
                            <Selector
                              label={t("Rejected state")}
                              hasClear
                              options={stateOptions}
                              value={rejectedState || null}
                              onChange={(val) => setRejectedState(val ?? "")}
                            />
                          </StackItem>
                        </HStack>
                        <Text type="label" weight="medium">{t("Approval levels")}</Text>
                        {levels.map((lvl, idx) => (
                          <Card key={idx} padding={2}>
                            <VStack gap={2}>
                              <HStack gap={2} vAlign="end" wrap="wrap">
                                <StackItem size="fill">
                                  <Selector
                                    label={t("Approver role")}
                                    options={approverRoleOptions.length > 0 ? approverRoleOptions : roleOptions}
                                    value={lvl.role}
                                    onChange={(nextRole) =>
                                      setLevels((prev) =>
                                        prev.map((item, i) =>
                                          i === idx ? { ...item, role: nextRole, title: item.title || t(nextRole) } : item,
                                        ),
                                      )
                                    }
                                  />
                                </StackItem>
                                <StackItem size="fill">
                                  <TextInput
                                    label={t("Step title")}
                                    value={lvl.title}
                                    onChange={(nextTitle) =>
                                      setLevels((prev) => prev.map((item, i) => (i === idx ? { ...item, title: nextTitle } : item)))
                                    }
                                  />
                                </StackItem>
                                {levels.length > 1 && (
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    label={t("Remove")}
                                    onClick={() => setLevels((prev) => prev.filter((_, i) => i !== idx))}
                                  />
                                )}
                              </HStack>
                              <CheckboxInput
                                label={t("All members in role must approve")}
                                value={Boolean(lvl.all)}
                                onChange={(all) => setLevels((prev) => prev.map((item, i) => (i === idx ? { ...item, all } : item)))}
                              />
                            </VStack>
                          </Card>
                        ))}
                        <HStack hAlign="start">
                          <Button
                            size="sm"
                            variant="secondary"
                            label={t("Add approval level")}
                            onClick={() =>
                              setLevels((prev) => [
                                ...prev,
                                { title: "", role: String((approverRoleOptions[0] ?? roleOptions[0])?.value ?? "") },
                              ])
                            }
                          />
                        </HStack>
                      </VStack>
                    </Card>
                  )}
                </VStack>
              )}
              <Text type="supporting" color="secondary">
                {t("Changes apply immediately to new operations; completed records keep their accepted snapshot.")}
              </Text>
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter padding={4}>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={close} />
              <Button label={t("Save")} variant="primary" isDisabled={busy || missing} isLoading={busy} onClick={() => void apply()} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
