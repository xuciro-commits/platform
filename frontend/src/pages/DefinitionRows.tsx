import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { Icon, type IconType } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MoreMenu } from "@astryxdesign/core/MoreMenu";
import { MultiSelector } from "@astryxdesign/core/MultiSelector";
import { Selector } from "@astryxdesign/core/Selector";
import { Table, TableBody, TableCell, TableHeader, TableHeaderCell, TableRow } from "@astryxdesign/core/Table";
import { Heading, Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { useToast } from "@astryxdesign/core/Toast";
import { Typeahead } from "@astryxdesign/core/Typeahead";
import { ArrowsRightLeftIcon, ShieldCheckIcon, TableCellsIcon, TagIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useRef, useState } from "react";
import { type Api, reread, useRead, reasonOf, send } from "../host";
import { t } from "../i18n";
import { ActionRuleDialog, type EditableActionRow } from "./ActionRuleDialog";
import { AccessDialog, ActionTypeDialog, type ActionTypeRow, TransitionDialog } from "./DefinitionActions";
import { ObjectInboxCard } from "./ObjectInboxCard";
import type { Described, Values } from "./describe";
import { useListFlip } from "./motion";
import { ConditionBuilder, ReferenceConditions, conditionSources } from "./ConditionBuilder";
import { ExpressionEditor, useFieldExpressions } from "./ExpressionEditor";
import { ParameterInput } from "./ParameterInput";
import { enterable } from "./fieldRules";
import { present, shown } from "./values";

type DefinitionRow = EditableActionRow & { markings?: Api.MarkingSet };
type Slot = "fields" | "states" | "actions" | "access";
const fromStates = "from";
const slots: Slot[] = ["fields", "states", "actions", "access"];
const slotIcons: Record<Slot, IconType> = {
  fields: TableCellsIcon,
  states: TagIcon,
  actions: ArrowsRightLeftIcon,
  access: ShieldCheckIcon,
};
const styles = stylex.create({
  header: {
    borderBlockEndColor: colorVars["--color-border"],
    borderBlockEndStyle: "solid",
    borderBlockEndWidth: borderVars["--border-width"],
  },
  tile: {
    display: "grid",
    placeItems: "center",
    width: 24,
    height: 24,
    flexShrink: 0,
    borderRadius: radiusVars["--radius-inner"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  scroll: { overflowX: "auto", maxWidth: "100%" },
});
const metadata = {
  fields: { title: "Fields", add: "Add field", show: ["name", "title", "type", "group", "markings"], edit: ["name", "title", "type", "choices", "ref", "refWhere", "refType", "inverse", "sourceType", "required", "search", "group", "aside", "when", "default", "formula"] },
  states: { title: "States", add: "Add state", show: ["name", "title", "tone"], edit: ["name", "title", "tone", "description"] },
  actions: { title: "Transitions", add: "Add transition", show: ["name", "title", fromStates, "to"], edit: ["name", "title", fromStates, "to", "description"] },
  access: { title: "Access", add: "Add access rule", show: ["role", "read", "create", "edit", "archive"], edit: ["role", "read", "create", "edit", "archive"] },
};

function rowsOf(source: Values, slot: Slot): DefinitionRow[] {
  return Array.isArray(source[slot]) ? source[slot] : [];
}

function targetOf(row: DefinitionRow) {
  const transaction = row.transaction;
  if (!transaction || transaction.steps.length !== 1) return;
  const [step] = transaction.steps;
  const change = step.changes?.[0];
  if (step.kind !== "update" || step.target?.id !== "$subject" || step.when ||
    step.changes?.length !== 1 || change?.field !== "state") return;
  const value = change.expr?.lit?.value ?? (change.from?.startsWith("=") ? change.from.slice(1) : undefined);
  return typeof value === "string" ? value : undefined;
}

export function stateProblem(source: Values) {
  const states = rowsOf(source, "states");
  if (states.length < 2 || (Array.isArray(source.actionTypes) && source.actionTypes.length)) return "";
  const transitions = rowsOf(source, "actions").map((row) => ({ from: row.from ?? [], to: targetOf(row) }));
  if (transitions.some((row) => row.to === undefined)) return "";
  const reached = new Set([states[0].name]);
  for (let pass = 1; pass < states.length; pass++) {
    for (const step of transitions) if (step.from.some((from) => reached.has(from))) reached.add(step.to);
  }
  const missing = states.filter((state) => !reached.has(state.name)).map((state) => state.title ?? state.name);
  return missing.length ? `${t("These states cannot be reached from the initial state:")} ${missing.join(", ")}` : "";
}

export function DefinitionRows({ described, source, entities, catalog, id, revision, refreshing, onAccepted }: { described: Described; source: Values; entities: Api.EntityInfo[]; catalog: Api.Action[]; id: string; revision: number; refreshing: boolean; onAccepted: (revision: number) => void }) {
  const fields = rowsOf(source, "fields");
  const states = rowsOf(source, "states");
  const access = rowsOf(source, "access");
  const bound = Array.isArray(source.actionTypes) && source.actionTypes.length > 0;
  const extendsType = typeof source.extends === "string" ? source.extends : undefined;
  const isExtension = Boolean(extendsType);
  const edit = described.edit;
  return (
    <VStack gap={5}>
      {slots.map((slot) => {
        const field = described.field(slot);
        if (!field) return null;
        const action = edit?.payload.find((parameter) => parameter.name === slot);
        return (
          <DefinitionTable key={slot} slot={slot} field={field} rows={rowsOf(source, slot)} fields={fields} states={states} access={access}
            entities={entities} subject={`${String(source.namespace || "build")}.${source.name}`}
            bound={slot === "actions" && bound} isExtension={isExtension} extendsType={extendsType}
            catalog={catalog}
            objectId={id}
            objectRevision={revision}
            refreshing={refreshing}
            save={action && edit ? async (rows) => {
              const accepted = await send(edit, id, { [slot]: rows }, revision);
              onAccepted(accepted.revision);
              reread();
              return accepted.revision;
            } : undefined} />
        );
      })}
      {!isExtension && (
        <ObjectInboxCard
          source={source}
          fields={fields}
          states={states}
          editAction={edit}
          objectId={id}
          revision={revision}
          refreshing={refreshing}
          onAccepted={onAccepted}
        />
      )}
    </VStack>
  );
}

type SavedRows = Promise<number | void>;
type SaveRows = (rows: DefinitionRow[]) => SavedRows;

function DefinitionTable({ slot, field, rows, fields: objectFields, states, access, entities, subject, bound, isExtension, extendsType, catalog, objectId, objectRevision, refreshing, save }: {
  slot: Slot; field: Api.FieldInfo; rows: DefinitionRow[]; fields: DefinitionRow[]; states: DefinitionRow[]; access: DefinitionRow[];
  entities: Api.EntityInfo[]; subject: string; bound: boolean; isExtension: boolean; extendsType?: string; catalog: Api.Action[];
  objectId: string; objectRevision: number; refreshing: boolean; save?: SaveRows;
}) {
  const toast = useToast();
  const schema = metadata[slot];
  const title = t(schema.title);
  const [editing, setEditing] = useState<{ index: number; row: DefinitionRow }>();
  const [editingRule, setEditingRule] = useState<{ index: number; row: DefinitionRow }>();
  const [removing, setRemoving] = useState<number>();
  const [failure, setFailure] = useState("");
  const [saving, setSaving] = useState(false);
  const busy = saving || refreshing;
  const [creatingTransition, setCreatingTransition] = useState(false);
  const [creatingAction, setCreatingAction] = useState(false);
  const markingRead = useRead<Api.Marking[]>(slot === "fields" ? "/v1/markings" : null);
  const compartments = markingRead.status === "ready" ? markingRead.data.filter((marking) => !marking.classification) : [];
  const actionDomain = encodeURIComponent(JSON.stringify([["object", "=", subject]]));
  const linkedActions = useRead<Api.RecordPage>(slot === "actions" && bound ? `/v1/records/build.actiontype?domain=${actionDomain}&limit=200` : null);
  const linkedRows: DefinitionRow[] = slot === "actions" && bound && linkedActions.status === "ready"
    ? (linkedActions.data.records as ActionTypeRow[]).map((item) => ({
        name: item.definition?.name ?? item.name,
        title: item.definition?.title ?? item.title,
        from: item.definition?.from ?? [],
        roles: item.definition?.roles,
        inputs: item.definition?.inputs,
        approval: item.definition?.approval,
        transaction: item.definition?.transaction,
        actionTypeId: item.id,
        actionTypeRevision: item.revision,
        actionTypeName: item.name,
      }))
    : [];
  const displayedRows = slot === "actions" && bound && rows.length === 0 ? linkedRows : rows;
  const dragged = useRef<number | undefined>(undefined);
  const tableWrap = useRef<HTMLDivElement>(null);
  useListFlip(tableWrap, displayedRows.map((row, index) => String(row.name ?? row.role ?? index)).join(","));
  const columns = field.fields?.length ? field.fields : slot === "actions" ? [
    { name: "name", title: "Name", type: "text", required: true },
    { name: "title", title: "What people call it", type: "text", required: true },
    { name: fromStates, title: "From states", type: "text", required: true },
    { name: "description", title: "Description", type: "text" },
  ] as Api.FieldInfo[] : [];
  const label = (name: string) => name === "to" ? t("To state") : name === fromStates ? t("From states") : name === "markings" ? t("Markings") : t(columns.find((column) => column.name === name)?.title ?? name);
  const canWrite = Boolean(save && !bound);
  const canMove = slot === "fields" && canWrite && !busy;
  const applying = async (next: DefinitionRow[]) => {
    if (!save || busy) return;
    setSaving(true);
    setFailure("");
    try {
      await save(next);
      setEditing(undefined);
      setRemoving(undefined);
      toast({ body: t("Draft updated.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setSaving(false);
    }
  };
  const move = (index: number, to: number) => {
    if (!canMove || index === to) return;
    const next = [...rows];
    const [row] = next.splice(index, 1);
    next.splice(to, 0, row);
    void applying(next);
  };
  const show = (row: DefinitionRow, name: string) => {
    if (name === "to") return targetOf(row) ?? "";
    if (name === "type" || name === "tone" || name === "read") return t(shown(row[name]));
    if (name === "markings") {
      const level = row.markings?.level;
      const labels = (row.markings?.compartments ?? []).map((id) => compartments.find((marking) => marking.id === id)?.title ?? id);
      return [...(level && level !== "internal" ? [t(level)] : []), ...labels].join(", ");
    }
    const column = columns.find((item) => item.name === name);
    return column ? present(column, row[name]) : shown(row[name]);
  };
  const writableCount = objectFields.filter((candidate) => candidate.name && candidate.name !== "base" && !candidate.readOnly).length;
  return (
    <Card padding={0}>
      <HStack gap={2} vAlign="center" paddingInline={4} paddingBlock={3} xstyle={styles.header}>
        <HStack xstyle={styles.tile}>
          <Icon icon={slotIcons[slot]} size="sm" />
        </HStack>
        <Heading level={3}>{title}</Heading>
        <Badge variant="neutral" label={String(displayedRows.length)} />
        <StackItem size="fill" />
        {slot === "actions" && (
          <HStack gap={2} vAlign="center">
            <Button
              label={t("Create action")}
              variant="secondary"
              size="sm"
              isDisabled={busy || writableCount === 0}
              tooltip={writableCount === 0 ? t("Add at least one editable field before creating an action.") : undefined}
              onClick={() => setCreatingAction(true)}
            />
            <Button
              label={t("Create transition")}
              variant="secondary"
              size="sm"
              isDisabled={busy || states.length < 2}
              tooltip={states.length < 2 ? t("Add at least two states before creating a transition.") : undefined}
              onClick={() => setCreatingTransition(true)}
            />
          </HStack>
        )}
        {canWrite && slot !== "actions" && <Button label={t(schema.add)} variant="secondary" size="sm" isDisabled={busy} onClick={() => { setFailure(""); setEditing({ index: -1, row: {} }); }} />}
      </HStack>
      {bound && (
        <VStack paddingInline={4} paddingBlockStart={3}>
          <Text type="supporting" color="secondary">{t("Transitions use the linked action types.")}</Text>
        </VStack>
      )}
      {failure && !editing && removing === undefined && (
        <VStack paddingInline={4} paddingBlockStart={3}>
          <Banner status="error" title={t("Not saved")} description={failure} />
        </VStack>
      )}
      {displayedRows.length === 0 && !bound && (
        <VStack paddingInline={4} paddingBlock={4}>
          <Text type="supporting" color="secondary">
            {slot === "fields"
              ? t("No fields yet. Add fields to define the data stored on each record.")
              : slot === "states"
                ? t("No lifecycle states yet. Add states if records move through stages.")
                : slot === "actions"
                  ? (states.length < 2 ? t("Add at least two states to define transitions, or add an editable field to create an action.") : t("No transitions or actions yet."))
                  : t("No role rules yet. Without rules, only workspace administrators and builders can access records.")}
          </Text>
        </VStack>
      )}
      {displayedRows.length > 0 && (
        <VStack ref={tableWrap} paddingInline={2} paddingBlockEnd={1} xstyle={styles.scroll}>
        <Table aria-label={title} density="balanced" dividers="rows">
          <TableHeader><TableRow>
            {schema.show.map((name) => <TableHeaderCell key={name}>{label(name)}</TableHeaderCell>)}
            {(canWrite || (slot === "actions" && catalog.some((a) => a.schema === "build.actiontype.edit"))) && <TableHeaderCell>{t("Actions")}</TableHeaderCell>}
          </TableRow></TableHeader>
          <TableBody>
            {displayedRows.map((row, index) => {
              const rowKey = String(row.name ?? row.role ?? index);
              const rowTitle = String(row.title ?? row.name ?? row.role ?? index);
              const lockedBase = slot === "fields" && isExtension && row.name === "base";
              const canEditLinkedRule = slot === "actions" && Boolean(row.actionTypeId && catalog.some((a) => a.schema === "build.actiontype.edit"));
              return (
                <TableRow key={rowKey} data-flip-id={rowKey} draggable={canMove && !lockedBase}
                  onDragStart={(event) => { if (canMove && !lockedBase) { dragged.current = index; event.dataTransfer.setData("text/plain", String(index)); } }}
                  onDragEnd={() => { dragged.current = undefined; }}
                  onDragOver={(event) => { if (canMove && dragged.current !== undefined) event.preventDefault(); }}
                  onDrop={(event) => {
                    if (!canMove || dragged.current === undefined) return;
                    event.preventDefault();
                    move(dragged.current, index);
                    dragged.current = undefined;
                  }}>
                  {schema.show.map((name) => <TableCell key={name}>{show(row, name)}</TableCell>)}
                  {(canWrite || canEditLinkedRule) && (
                    <TableCell><MoreMenu label={`${t("Row actions")}: ${rowTitle}`} items={[
                      ...(slot === "actions"
                        ? [{ label: t("Edit action rule"), isDisabled: busy, onClick: () => { setFailure(""); setEditingRule({ index, row }); } }]
                        : [{ label: t("Edit"), isDisabled: busy || lockedBase, onClick: () => { setFailure(""); setEditing({ index, row }); } }]),
                      ...(canMove ? [
                        { label: t("Move up"), isDisabled: lockedBase || index === 0, onClick: () => move(index, index - 1) },
                        { label: t("Move down"), isDisabled: lockedBase || index === rows.length - 1, onClick: () => move(index, index + 1) },
                      ] : []),
                      ...(canWrite ? [{ label: t("Remove"), isDisabled: busy || lockedBase, onClick: () => { setFailure(""); setRemoving(index); } }] : []),
                    ]} /></TableCell>
                  )}
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
        </VStack>
      )}
      {editing && slot === "access" && (
        <AccessDialog
          row={editing.row}
          title={editing.index < 0 ? t(schema.add) : t("Edit row")}
          busy={busy}
          failure={failure}
          close={() => !busy && setEditing(undefined)}
          save={(row) => void applying(editing.index < 0 ? [...rows, row] : rows.map((current, index) => (index === editing.index ? row : current)))}
        />
      )}
      {editing && slot !== "access" && (
        <DefinitionForm slot={slot} row={editing.row} field={field} fields={objectFields} states={states} entities={entities} subject={subject} compartments={compartments}
          title={editing.index < 0 ? t(schema.add) : t("Edit row")} busy={busy} failure={failure} label={label}
          close={() => !busy && setEditing(undefined)}
          save={(row) => {
            void applying(editing.index < 0 ? [...rows, row] : rows.map((current, index) => index === editing.index ? row : current));
          }} />
      )}
      {removing !== undefined && (
        <AlertDialog isOpen title={`${t("Remove from draft")}: ${rows[removing]?.title ?? rows[removing]?.name ?? rows[removing]?.role}`}
          description={failure || t("The installed type changes only when you publish.")}
          cancelLabel={t("Cancel")}
          actionLabel={t("Remove")}
          actionVariant="destructive"
          isActionLoading={busy}
          onOpenChange={(open) => !open && !busy && setRemoving(undefined)}
          onAction={() => applying(rows.filter((_, index) => index !== removing))} />
      )}
      {creatingTransition && (
        <TransitionDialog
          subject={subject}
          objectId={objectId}
          objectRevision={objectRevision}
          states={states}
          catalog={catalog}
          close={() => setCreatingTransition(false)}
          done={() => {
            setCreatingTransition(false);
            reread();
            toast({ body: t("Transition added.") });
          }}
        />
      )}
      {creatingAction && (
        <ActionTypeDialog
          subject={subject}
          fields={objectFields}
          states={states}
          access={access}
          extendsType={extendsType}
          entities={entities}
          catalog={catalog}
          close={() => setCreatingAction(false)}
          done={() => {
            setCreatingAction(false);
            reread();
            toast({ body: t("Action created.") });
          }}
        />
      )}
      {editingRule && (
        <ActionRuleDialog
          subject={subject}
          row={editingRule.row}
          fields={objectFields}
          states={states}
          access={access}
          extendsType={extendsType}
          entities={entities}
          catalog={catalog}
          objectId={objectId}
          close={() => !busy && setEditingRule(undefined)}
          saveInline={save ? (updated) => save(rows.map((current, idx) => (idx === editingRule.index ? updated : current))) : undefined}
          done={() => {
            setEditingRule(undefined);
            reread();
            toast({ body: t("Rule updated and published.") });
          }}
        />
      )}
    </Card>
  );
}

function DefinitionForm({ slot, row, field, fields, states, entities, subject, compartments, title, busy, failure, label, close, save }: {
  slot: Exclude<Slot, "access">; row: DefinitionRow; field: Api.FieldInfo; fields: DefinitionRow[]; states: DefinitionRow[]; entities: Api.EntityInfo[]; subject: string;
  compartments: Api.Marking[];
  title: string; busy: boolean; failure: string; label: (name: string) => string; close: () => void; save: (row: DefinitionRow) => void;
}) {
  const [values, setValues] = useState(row);
  const [to, setTo] = useState(targetOf(row) ?? "");
  const set = (name: string, value: unknown) => setValues((previous) => {
    const next = { ...previous, [name]: value };
    if (slot === "fields" && name === "type" && value !== previous.type) {
      for (const key of ["ref", "refWhere", "refType", "inverse", "stereotype", "stereotypes", "oneOf", "choices", "sourceType", "default"]) delete next[key];
    }
    if (slot === "fields" && name === "ref" && value !== previous.ref) {
      for (const key of ["refWhere", "inverse", "stereotype", "stereotypes", "oneOf", "default"]) delete next[key];
    }
    return next;
  });
  const columns = field.fields?.length ? field.fields : slot === "actions" ? [
    { name: "name", title: "Name", type: "text", required: true },
    { name: "title", title: "What people call it", type: "text", required: true },
    { name: fromStates, title: "From states", type: "text", required: true },
    { name: "description", title: "Description", type: "text" },
  ] as Api.FieldInfo[] : [];
  const inputs = metadata[slot].edit.flatMap((name) => {
    const column = columns.find((item) => item.name === name);
    if (!column) return [];
    const type = column.type === "text" ? "string" : column.type;
    const parameter = { name, type, choices: column.choices, description: column.title, required: column.required };
    return enterable(parameter) ? [parameter] : [];
  });
  const described = { fields: columns } as Api.EntityInfo;
  const expressions = useFieldExpressions(slot === "fields" ? fields : [], slot === "fields" ? values : {});
  const written = ["ref", "refWhere", "refType", "inverse", "sourceType", "choices", "when", "default", "formula"];
  const stateOptions = states.flatMap((state) => state.name ? [{ value: state.name, label: t(state.title ?? state.name) }] : []);
  const targetTypes = entities.some(entity => entity.type === subject) ? entities : [...entities, { type: subject, title: subject }];
  const selectedType = targetTypes.find(entity => entity.type === values.ref);
  const referenceFilter = (values.refWhere ?? []) as Api.FieldCondition[];
  const targetConditions = values.ref === subject ? conditionSources(fields, states) : (entities.find(entity => entity.type === values.ref)?.fields ?? [])
    .filter(field => field.provenance !== "live" && !field.when)
    .flatMap(field => {
      const title = t(field.title);
      if (field.type === "choice") return [{ name: field.name, title, values: (field.choices ?? []).map((value, i) => ({ value, label: t(field.choiceTitles?.[i] ?? value) })) }];
      if (field.type === "boolean") return [{ name: field.name, title, values: [{ value: "true", label: t("Yes") }, { value: "false", label: t("No") }] }];
      return [];
    });
  const changingShape = slot === "fields" && Boolean(row.name) && (values.type !== row.type || values.ref !== row.ref);
  const missing = !values.name || !values.title || (slot === "fields" && (!values.type || values.type === "reference" && (!values.ref || referenceFilter.some(condition => !condition.field || (!condition.fromField && !condition.in?.length))))) ||
    (slot === "actions" && (!values.from?.length || !to));
  const apply = () => {
    const next = { ...values };
    if (slot === "fields") {
      if (next.type !== "reference") for (const key of ["ref", "refWhere", "inverse", "stereotype", "stereotypes", "oneOf"]) delete next[key];
      if (next.type !== "choice") delete next.choices;
      if (next.type !== "text") delete next.refType;
      if (next.type !== "text" && next.type !== "longtext") delete next.sourceType;
    }
    if (next.markings && (!next.markings.level || next.markings.level === "internal") && !next.markings.compartments?.length) delete next.markings;
    if (slot === "actions" && to !== targetOf(row)) {
      next.transaction = {
        ...row.transaction,
        subject,
        steps: [{ name: "update", kind: "update", target: { type: subject, id: "$subject" },
          changes: [{ field: "state", expr: { op: "", kind: "choice", lit: { value: to } } }] }],
      };
    }
    save(next);
  };
  return (
    <Dialog isOpen onOpenChange={close} purpose="form">
      <Layout header={<DialogHeader title={title} onOpenChange={close} />} content={
        <LayoutContent padding={4}>
          <FormLayout defaultOptionality="optional">
            {failure && <Banner status="error" title={t("Not saved")} description={failure} />}
            {inputs.filter((parameter) => !written.includes(parameter.name)).map((parameter) => (
              <ParameterInput key={parameter.name} parameter={parameter} described={described} value={values[parameter.name]} onChange={(value) => set(parameter.name, value)} />
            ))}
            {changingShape && <Banner status="warning" title={t("Field type or reference target changed")} description={t("This changes the draft only. Publishing checks existing records and dependencies; populated fields need an explicit migration.")} />}
            {slot === "fields" && values.type === "choice" && (
              <ParameterInput parameter={{ name: "choices", type: "string", description: label("choices") }} described={described} value={values.choices} onChange={value => set("choices", value)} />
            )}
            {slot === "fields" && values.type === "reference" && (
              <Typeahead label={t("Refers to")} isRequired hasEntriesOnFocus debounceMs={0}
                value={typeof values.ref === "string" && values.ref ? { id: values.ref, label: selectedType?.title ?? values.ref } : null}
                onChange={(next) => set("ref", next?.id ?? "")}
                searchSource={{
                  bootstrap: () => targetTypes.slice(0, 50).map((entity) => ({ id: entity.type, label: t(entity.title) })),
                  search: (query) => targetTypes.filter((entity) => `${entity.title} ${entity.type}`.toLowerCase().includes(query.toLowerCase()))
                    .map((entity) => ({ id: entity.type, label: t(entity.title) })),
                }} />
            )}
            {slot === "fields" && values.type === "reference" && selectedType && selectedType.type !== "enterprise.element" && (
              <>
                <ReferenceConditions key={String(values.ref)} value={referenceFilter} sources={targetConditions} onChange={value => set("refWhere", value.length ? value : undefined)} />
                <Text type="supporting" color="secondary">{t("Only matching records can be selected and submitted.")}</Text>
                <ParameterInput parameter={{ name: "inverse", type: "string", description: label("inverse") }} described={described} value={values.inverse} onChange={value => set("inverse", value)} />
              </>
            )}
            {slot === "fields" && (values.type === "text" || values.type === "longtext") && (
              <Selector label={t("Text source")} hasClear value={typeof values.sourceType === "string" ? values.sourceType : null}
                options={["user-input", "external-input", "record", "generated"].map(value => ({ value, label: t(value) }))} onChange={value => set("sourceType", value ?? "")} />
            )}
            {slot === "fields" && values.type === "text" && (
              <Selector label={t("Target type field")} hasClear value={typeof values.refType === "string" ? values.refType : null}
                options={fields.filter(field => field.name !== values.name && (field.type === "text" || field.type === "choice")).map(field => ({ value: String(field.name), label: t(String(field.title ?? field.name)) }))} onChange={value => set("refType", value ?? "")} />
            )}
            {slot === "fields" && inputs.some((parameter) => parameter.name === "when") && (
              <ConditionBuilder label={label("when")} value={typeof values.when === "string" ? values.when : ""}
                sources={conditionSources(fields, states, values.name)} onChange={(value) => set("when", value)} />
            )}
            {slot === "fields" && (["default", "formula"] as const).filter((name) => inputs.some((parameter) => parameter.name === name)).map((name) => (
              <ExpressionEditor key={name} label={label(name)} slot={name} value={typeof values[name] === "string" ? values[name] : ""}
                options={(name === "formula" ? expressions?.operands : expressions?.defaults) ?? []} issues={expressions?.issues ?? []}
                onChange={(value) => set(name, value)} />
            ))}
            {slot === "fields" && (
              <>
                <Selector label={t("Classification")} value={values.markings?.level ?? "internal"}
                  options={["internal", "confidential", "restricted"].map((value) => ({ value, label: t(value) }))}
                  onChange={(level) => set("markings", { ...values.markings, level })} />
                {compartments.length > 0 && (
                  <MultiSelector label={t("Compartment markings")} value={values.markings?.compartments ?? []} hasSearch
                    options={compartments.filter((marking) => !marking.archived || values.markings?.compartments?.includes(marking.id))
                      .map((marking) => ({ value: marking.id, label: marking.title }))}
                    onChange={(next) => set("markings", { ...values.markings, compartments: next })} />
                )}
              </>
            )}
            {slot === "actions" && (
              <>
                <MultiSelector label={label(fromStates)} options={stateOptions} value={values.from ?? []} onChange={(value) => set(fromStates, value)} />
                <Selector label={label("to")} options={stateOptions} value={to} onChange={setTo} isRequired />
              </>
            )}
          </FormLayout>
        </LayoutContent>
      } footer={
        <LayoutFooter padding={4}>
          <HStack gap={2} hAlign="end">
            <Button label={t("Cancel")} variant="secondary" onClick={close} />
            <Button label={t("Save")} variant="primary" isDisabled={busy || missing} onClick={apply} />
          </HStack>
        </LayoutFooter>
      } />
    </Dialog>
  );
}
