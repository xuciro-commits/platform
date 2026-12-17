import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Table, TableBody, TableCell, TableFooter, TableHeader, TableHeaderCell, TableRow } from "@astryxdesign/core/Table";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TrashIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ClipboardEvent, type KeyboardEvent, useRef, useState } from "react";
import { type Api, reasonOf, reread, useRead } from "../host";
import { currentCurrency, t } from "../i18n";
import { useAct } from "./act";
import type { Described } from "./describe";
import { bindAssembly } from "./expression/assembly";
import { AssemblyLines } from "./expression/AssemblyLines";
import { bindSteps } from "./expression/steps";
import { StepLines } from "./expression/StepLines";
import { enterable } from "./fieldRules";
import { PropertyField } from "./PropertyField";
import { EditorConflict, useEditor } from "./RecordFields";
import {
  actionsMinWidth,
  type CellPos,
  cellToCsv,
  columnMinWidth,
  type DraftLine,
  emptyDraft,
  hasContent,
  isHeaderRow,
  isNumericColumn,
  type Line,
  parsePasted,
  resolveLineFields,
} from "./recordLinesModel";
import { SemanticValue } from "../semantic";
import { importRowErrors, postImportCsv } from "./workbook";

const styles = stylex.create({
  endCell: {
    textAlign: "end",
    fontVariantNumeric: "tabular-nums",
  },
  nowrap: {
    whiteSpace: "nowrap",
  },
  minWidth: (px: number) => ({
    minWidth: px,
  }),
});

export function RecordLines({ parent, id, set, child, parentView, canAddRows, canEditRows }: { parent: string; id: string; set: Api.RecordSet; child: Described; parentView?: unknown; canAddRows: boolean; canEditRows: boolean }) {
  const read = useRead<Api.RecordSetResult>(`/v1/record-sets/${parent}/${encodeURIComponent(id)}/${encodeURIComponent(set.name)}`);
  const me = useRead<Api.MeView>("/v1/me");
  const [layout, setLayout] = useState("structure");
  const [drafts, setDrafts] = useState<DraftLine[]>([]);
  const draftsRef = useRef<DraftLine[]>([]);
  const [active, setActive] = useState<CellPos | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [refusal, setRefusal] = useState("");
  const [banner, setBanner] = useState("");
  const act = useAct(child);

  const updateDrafts = (next: DraftLine[] | ((prev: DraftLine[]) => DraftLine[])) => {
    setDrafts((prev) => {
      const resolved = typeof next === "function" ? next(prev) : next;
      draftsRef.current = resolved;
      return resolved;
    });
  };

  const via = child.entity.fields.find((field) => field.ref === parent && field.inverse === set.from);
  const create = canAddRows && via ? child.create : undefined;
  const editAction = canEditRows ? child.edit : undefined;
  const baseFields = child.table.filter((field) => field.name !== via?.name && !field.aside);
  const createParams = new Map((create?.payload ?? []).filter(enterable).map((p) => [p.name, p]));
  const editParams = new Map((editAction?.payload ?? []).filter(enterable).map((p) => [p.name, p]));
  const fields = resolveLineFields(baseFields, set.name, parentView, Boolean(create), createParams);
  const columnWidths = fields.map((field, index) => columnMinWidth(field, index));
  const editableFields = fields.filter((field) => !field.readOnly && (createParams.has(field.name) || editParams.has(field.name)));
  const archive = canEditRows ? child.action(`${child.type}.archive`) : undefined;
  const savedChild = canEditRows ? child : { ...child, edit: undefined, editable: new Set<string>() };
  const title = t(child.plural);
  const answer = read.status === "ready" ? read.data : null;
  const savedRows = (answer?.records ?? []) as Line[];
  const withheld = new Map(answer?.authorization?.elements.map((item) => [item.record, item.decision.withheld ?? []]));
  const currency = me.status === "ready" && me.data.currency ? me.data.currency : currentCurrency();
  const allRowKeys = [...savedRows.map((row) => row.id), ...drafts.map((row) => row.key)];

  const addDraftRow = (focusField?: string) => {
    if (!create || editableFields.length === 0) return;
    const next = emptyDraft();
    updateDrafts((prev) => [...prev, next]);
    setActive({ row: next.key, field: focusField ?? editableFields[0].name });
  };

  const moveTab = (rowKey: string, fieldName: string, shift: boolean) => {
    const colIdx = editableFields.findIndex((f) => f.name === fieldName);
    const rowIdx = allRowKeys.indexOf(rowKey);
    if (colIdx < 0 || rowIdx < 0) return;
    const step = shift ? -1 : 1;
    const nextCol = colIdx + step;
    if (nextCol >= 0 && nextCol < editableFields.length) {
      setActive({ row: rowKey, field: editableFields[nextCol].name });
      return;
    }
    const nextRowKey = allRowKeys[rowIdx + step];
    if (nextRowKey) {
      setActive({ row: nextRowKey, field: shift ? editableFields[editableFields.length - 1].name : editableFields[0].name });
      return;
    }
    if (!shift && create) addDraftRow(editableFields[0].name);
  };

  const moveEnter = (rowKey: string, fieldName: string) => {
    const rowIdx = allRowKeys.indexOf(rowKey);
    if (rowIdx < 0) return;
    const nextRowKey = allRowKeys[rowIdx + 1];
    if (nextRowKey) {
      setActive({ row: nextRowKey, field: fieldName });
      return;
    }
    if (create) addDraftRow(fieldName);
  };

  const submitDrafts = async () => {
    if (!create || !via || submitting) return;
    const nonEmpty = draftsRef.current.filter((draft) => hasContent(draft, editableFields));
    if (nonEmpty.length === 0) {
      updateDrafts([]);
      setBanner("");
      return;
    }
    setSubmitting(true);
    setRefusal("");
    setBanner("");
    try {
      const csvRows = nonEmpty.map((draft) => {
        const record: Record<string, string> = { [via.name]: id };
        for (const field of editableFields) {
          record[field.name] = cellToCsv(field, draft.values[field.name], draft.raw[field.name]);
        }
        return record;
      });
      const preview = await postImportCsv(child.type, csvRows, true);
      const errorsByKey = new Map<string, Record<string, string>>();
      let totalErrors = 0;
      let firstBad: CellPos | null = null;
      nonEmpty.forEach((draft, index) => {
        const result = preview[index];
        if (!result || result.outcome === "ok") return;
        const cellErrors = importRowErrors(result);
        if (Object.keys(cellErrors).length === 0 && editableFields[0]) {
          cellErrors[editableFields[0].name] = result.error?.message || t("Not saved");
        }
        errorsByKey.set(draft.key, cellErrors);
        const badFields = Object.keys(cellErrors);
        totalErrors += badFields.length;
        if (!firstBad && badFields[0]) {
          const matchedField = editableFields.find((f) => f.name === badFields[0])?.name ?? editableFields[0]?.name;
          if (matchedField) firstBad = { row: draft.key, field: matchedField };
        }
      });
      if (errorsByKey.size > 0) {
        updateDrafts(nonEmpty.map((draft) => ({ ...draft, errors: errorsByKey.get(draft.key) ?? {} })));
        setBanner(`${totalErrors} ${t("cells need fixing")}`);
        if (firstBad) setActive(firstBad);
        return;
      }
      const committed = await postImportCsv(child.type, csvRows, false);
      const remaining: DraftLine[] = [];
      let commitBad: CellPos | null = null;
      nonEmpty.forEach((draft, index) => {
        const result = committed[index];
        if (result?.outcome === "ok") return;
        const cellErrors = result ? importRowErrors(result) : {};
        if (Object.keys(cellErrors).length === 0 && editableFields[0]) {
          cellErrors[editableFields[0].name] = result?.error?.message || t("Not saved");
        }
        remaining.push({ ...draft, errors: cellErrors });
        if (!commitBad) {
          const badField = Object.keys(cellErrors)[0];
          const matched = editableFields.find((f) => f.name === badField)?.name ?? editableFields[0]?.name;
          if (matched) commitBad = { row: draft.key, field: matched };
        }
      });
      updateDrafts(remaining);
      if (remaining.length === 0) {
        setActive(null);
        setBanner("");
      } else {
        setBanner(`${remaining.length} ${t("need fixing")}`);
        if (commitBad) setActive(commitBad);
      }
      reread();
    } catch (problem) {
      setRefusal(reasonOf(problem));
    } finally {
      setSubmitting(false);
    }
  };

  const handlePaste = (event: ClipboardEvent<HTMLElement>) => {
    if (!create || !via || editableFields.length === 0) return;
    const text = event.clipboardData.getData("text/plain");
    if (!text || (!text.includes("\t") && !text.includes("\n"))) return;
    event.preventDefault();
    event.stopPropagation();
    const rawLines = text.replace(/\r?\n$/, "").split(/\r?\n/).map((line) => line.split("\t"));
    if (rawLines.length === 0) return;
    const activeCol = active ? editableFields.findIndex((f) => f.name === active.field) : -1;
    const startCol = activeCol >= 0 ? activeCol : 0;
    const lines = rawLines.length >= 2 && isHeaderRow(rawLines[0], editableFields, startCol) ? rawLines.slice(1) : rawLines;
    if (lines.length === 0) return;
    const prev = draftsRef.current;
    const activeDraftIdx = active ? prev.findIndex((d) => d.key === active.row) : -1;
    let startRow = activeDraftIdx >= 0 ? activeDraftIdx : prev.length;
    if (activeDraftIdx < 0 && startRow > 0 && !hasContent(prev[startRow - 1], editableFields)) startRow -= 1;
    const next = prev.map((d) => ({ ...d, values: { ...d.values }, raw: { ...d.raw }, names: { ...d.names }, errors: { ...d.errors } }));
    while (next.length < startRow + lines.length) next.push(emptyDraft());
    lines.forEach((cells, r) => {
      const target = next[startRow + r];
      cells.forEach((cellText, c) => {
        const field = editableFields[startCol + c];
        if (!field) return;
        target.raw[field.name] = cellText;
        delete target.names[field.name];
        target.values[field.name] = parsePasted(field, cellText, currency);
        delete target.errors[field.name];
      });
    });
    updateDrafts(next);
    setBanner("");
    setRefusal("");
    setActive({ row: next[startRow].key, field: editableFields[startCol].name });
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if ((event.metaKey || event.ctrlKey) && event.key === "Enter" && draftsRef.current.length > 0) {
      event.preventDefault();
      event.stopPropagation();
      void submitDrafts();
      return;
    }
    if (event.key === "Enter" && !event.metaKey && !event.ctrlKey && savedRows.length === 0 && draftsRef.current.length === 0 && create && !(event.target instanceof HTMLButtonElement)) {
      event.preventDefault();
      event.stopPropagation();
      addDraftRow();
    }
  };

  const changeDraftReferenceName = (key: string, fieldName: string, label: string) => {
    updateDrafts((prev) => prev.map((draft) => {
      if (draft.key !== key) return draft;
      const nextNames = { ...draft.names };
      if (label) nextNames[fieldName] = label;
      else delete nextNames[fieldName];
      return { ...draft, names: nextNames };
    }));
  };

  const changeDraftCell = (key: string, fieldName: string, value: unknown) => {
    const dependentFields = child.entity.fields.filter((f) => f.refWhere?.some((c) => c.fromField === fieldName)).map((f) => f.name);
    updateDrafts((prev) => prev.map((draft) => {
      if (draft.key !== key) return draft;
      const nextValues = { ...draft.values, [fieldName]: value };
      const nextRaw = { ...draft.raw };
      delete nextRaw[fieldName];
      const nextNames = { ...draft.names };
      if (value == null || value === "") delete nextNames[fieldName];
      const nextErrors = { ...draft.errors };
      delete nextErrors[fieldName];
      if (draft.values[fieldName] !== value) {
        for (const dep of dependentFields) {
          delete nextValues[dep];
          delete nextRaw[dep];
          delete nextNames[dep];
          delete nextErrors[dep];
        }
      }
      return { ...draft, values: nextValues, raw: nextRaw, names: nextNames, errors: nextErrors };
    }));
  };

  const removeDraftRow = (key: string) => {
    updateDrafts((prev) => prev.filter((draft) => draft.key !== key));
    if (active?.row === key) setActive(null);
  };

  const linked = via && answer?.object === child.type && savedRows.length > 0 ? via : undefined;
  const binding = linked && bindAssembly(child.entity, linked, fields);
  const steps = linked && !binding && bindSteps(child.entity, linked, fields);
  const structured = (binding || steps) && layout === "structure" && drafts.length === 0;
  const partial = Boolean(answer?.partial || answer?.authorization?.filtered);
  const hasRows = savedRows.length > 0 || drafts.length > 0;
  const showActions = Boolean(archive || drafts.length > 0);
  const tableMinWidth = columnWidths.reduce((sum, width) => sum + width, showActions ? actionsMinWidth : 0);

  return (
    <VStack gap={3} onPaste={handlePaste} onKeyDown={handleKeyDown}>
      <HStack vAlign="center" gap={2}>
        <StackItem size="fill"><Heading level={3} accessibilityLevel={2}>{title}</Heading></StackItem>
        {drafts.length > 0 && (
          <HStack gap={2} vAlign="center">
            <Text type="supporting">{`${drafts.length} ${t("Pending rows")}`}</Text>
            <Button label={t("Discard")} variant="ghost" size="sm" isDisabled={submitting} onClick={() => { updateDrafts([]); setBanner(""); setActive(null); }} />
            <Button label={t("Submit rows")} variant="primary" size="sm" isLoading={submitting} onClick={() => void submitDrafts()} />
          </HStack>
        )}
        {answer && create && <Button label={t("Add a row")} variant="secondary" onClick={() => addDraftRow()} />}
      </HStack>
      {read.status === "loading" && <Text type="supporting">{t("Loading…")}</Text>}
      {read.status === "error" && <Banner status="error" title={t("Rows could not be loaded")} description={read.reason} />}
      {read.status === "refused" && <Banner status="warning" title={t("You cannot see these rows")} description={read.reason} />}
      {refusal && <Banner status="error" title={t("Not done")} description={refusal} />}
      {banner && <Banner status="error" title={banner} />}
      {partial && !structured && <Banner status="warning" title={t("Some rows are unavailable")} />}
      {answer && !hasRows && (
        <EmptyState headingLevel={4} title={t("No rows yet")} description={create ? t("Paste from spreadsheet or press Enter to add rows") : undefined} />
      )}
      {(binding || steps) && (
        <SegmentedControl size="sm" label={t("Structure")} value={structured ? "structure" : "items"} onChange={setLayout} isDisabled={drafts.length > 0}>
          <SegmentedControlItem value="structure" label={binding ? t("Assembly structure") : t("Step times")} />
          <SegmentedControlItem value="items" label={t("Line items")} />
        </SegmentedControl>
      )}
      {answer && binding && structured && (
        <AssemblyLines key={id} binding={binding} child={savedChild} id={id} rows={savedRows} withheld={withheld} refs={answer.refs} partial={partial} />
      )}
      {answer && steps && structured && (
        <StepLines key={id} binding={steps} child={savedChild} id={id} rows={savedRows} withheld={withheld} refs={answer.refs} partial={partial} />
      )}
      {answer && hasRows && !structured && (
        <Table aria-label={title} density="compact" dividers="grid" xstyle={styles.minWidth(tableMinWidth)}>
          <TableHeader>
            <TableRow>
              {fields.map((field, index) => (
                <TableHeaderCell key={field.name} xstyle={[styles.nowrap, styles.minWidth(columnWidths[index]), isNumericColumn(field) && styles.endCell]}>
                  {t(field.title)}
                </TableHeaderCell>
              ))}
              {showActions && <TableHeaderCell xstyle={[styles.nowrap, styles.minWidth(actionsMinWidth)]}>{t("Actions")}</TableHeaderCell>}
            </TableRow>
          </TableHeader>
          <TableBody>
            {savedRows.map((row) => (
              <LineRow
                key={row.id}
                row={row}
                child={savedChild}
                fields={fields}
                columnWidths={columnWidths}
                withheld={withheld.get(row.id)}
                refs={answer.refs}
                activeField={active?.row === row.id ? active.field : undefined}
                onTab={(fieldName, shift) => moveTab(row.id, fieldName, shift)}
                onEnter={(fieldName) => moveEnter(row.id, fieldName)}
                onSubmit={drafts.length > 0 ? () => void submitDrafts() : undefined}
                onClose={(fieldName) => setActive((cur) => (cur?.row === row.id && cur.field === fieldName ? null : cur))}
                archive={archive && (() => act.run({
                  action: archive, id: row.id, revision: row.revision, label: t("Archive row"), name: child.name(row, row.id),
                  reversible: false, onRefused: setRefusal,
                }))}
                showActions={showActions}
              />
            ))}
            {drafts.map((draft) => (
              <DraftRow
                key={draft.key}
                draft={draft}
                child={child}
                fields={fields}
                columnWidths={columnWidths}
                createParams={createParams}
                activeField={active?.row === draft.key ? active.field : undefined}
                onReferenceName={(fieldName, label) => changeDraftReferenceName(draft.key, fieldName, label)}
                onChange={(fieldName, value) => changeDraftCell(draft.key, fieldName, value)}
                onTab={(fieldName, shift) => moveTab(draft.key, fieldName, shift)}
                onEnter={(fieldName) => moveEnter(draft.key, fieldName)}
                onSubmit={() => void submitDrafts()}
                onClose={(fieldName) => setActive((cur) => (cur?.row === draft.key && cur.field === fieldName ? null : cur))}
                onRemove={() => removeDraftRow(draft.key)}
                showActions={showActions}
              />
            ))}
          </TableBody>
          {answer.sums && (
            <TableFooter>
              <TableRow>
                {fields.map((field, index) => {
                  const numericCol = isNumericColumn(field);
                  const sumError = answer.sumErrors?.[field.name];
                  return (
                    <TableCell key={field.name} xstyle={[styles.minWidth(columnWidths[index]), numericCol && styles.endCell]}>
                      {index === 0 && <Text type="supporting" weight="medium">{t("Totals")}</Text>}
                      {sumError ? (
                        <Text type="supporting" color="secondary">{t(sumError)}</Text>
                      ) : (
                        <SemanticValue field={field} value={answer.sums?.[field.name]} size="sm" surface="cell" align={numericCol ? "end" : "start"} interactive={false} />
                      )}
                    </TableCell>
                  );
                })}
                {showActions && <TableCell xstyle={styles.minWidth(actionsMinWidth)} />}
              </TableRow>
            </TableFooter>
          )}
        </Table>
      )}
      {act.element}
    </VStack>
  );
}

type LineRowProps = {
  row: Line;
  child: Described;
  fields: Api.FieldInfo[];
  columnWidths: number[];
  withheld?: string[];
  refs?: Api.RecordSetResult["refs"];
  activeField?: string;
  onTab: (field: string, shift: boolean) => void;
  onEnter: (field: string) => void;
  onSubmit?: () => void;
  onClose: (field: string) => void;
  archive?: () => void;
  showActions: boolean;
};

function LineRow({ row, child, fields, columnWidths, withheld, refs, activeField, onTab, onEnter, onSubmit, onClose, archive, showActions }: LineRowProps) {
  const editor = useEditor(child, row.id, row, row.revision);
  return (
    <TableRow>
      {fields.map((field, index) => {
        const parameter = child.edit?.payload.find((item) => item.name === field.name && enterable(item));
        const numericCol = isNumericColumn(field);
        return (
          <TableCell key={field.name} xstyle={[styles.minWidth(columnWidths[index]), field.type === "date" && styles.nowrap, numericCol && styles.endCell]}>
            {index === 0 && <EditorConflict editor={editor} described={child} />}
            {withheld?.includes(field.name) ? <Text type="supporting">{t("Cannot view")}</Text>
              : (
                <PropertyField
                  field={field}
                  parameter={parameter}
                  described={child.entity}
                  value={editor.values[field.name]}
                  form={editor.values}
                  name={refs?.[field.name]?.[String(editor.values[field.name] ?? "")]}
                  align={numericCol ? "end" : "start"}
                  surface="cell"
                  status={editor.status[field.name]}
                  saving={editor.saving.has(field.name)}
                  labelHidden
                  open={activeField === field.name}
                  onChange={parameter && ((value) => editor.change(parameter, value))}
                  onCommit={() => editor.commit(field.name)}
                  onTab={(shift) => onTab(field.name, shift)}
                  onEnter={() => onEnter(field.name)}
                  onSubmit={onSubmit}
                  onClose={() => onClose(field.name)}
                />
              )}
          </TableCell>
        );
      })}
      {showActions && (
        <TableCell xstyle={styles.minWidth(actionsMinWidth)}>
          {archive && <IconButton label={t("Archive row")} tooltip={t("Archive row")} variant="ghost" size="sm" icon={<Icon icon={TrashIcon} size="sm" />} onClick={archive} />}
        </TableCell>
      )}
    </TableRow>
  );
}

type DraftRowProps = {
  draft: DraftLine;
  child: Described;
  fields: Api.FieldInfo[];
  columnWidths: number[];
  createParams: Map<string, Api.Field>;
  activeField?: string;
  onReferenceName: (field: string, label: string) => void;
  onChange: (field: string, value: unknown) => void;
  onTab: (field: string, shift: boolean) => void;
  onEnter: (field: string) => void;
  onSubmit: () => void;
  onClose: (field: string) => void;
  onRemove: () => void;
  showActions: boolean;
};

function DraftRow({ draft, child, fields, columnWidths, createParams, activeField, onReferenceName, onChange, onTab, onEnter, onSubmit, onClose, onRemove, showActions }: DraftRowProps) {
  return (
    <TableRow>
      {fields.map((field, index) => {
        const parameter = field.readOnly ? undefined : createParams.get(field.name);
        const error = draft.errors[field.name];
        const value = draft.values[field.name] !== undefined ? draft.values[field.name] : draft.raw[field.name];
        const numericCol = isNumericColumn(field);
        const refName = field.type === "reference" ? (draft.names[field.name] ?? draft.raw[field.name]) : undefined;
        return (
          <TableCell key={field.name} xstyle={[styles.minWidth(columnWidths[index]), field.type === "date" && styles.nowrap, numericCol && styles.endCell]}>
            <PropertyField
              field={field}
              parameter={parameter}
              described={child.entity}
              value={value}
              form={draft.values}
              name={refName}
              align={numericCol ? "end" : "start"}
              surface="cell"
              status={error ? { type: "error", message: error } : undefined}
              labelHidden
              open={activeField === field.name}
              onReferenceName={field.type === "reference" ? ((label) => onReferenceName(field.name, label)) : undefined}
              onChange={parameter && ((next) => onChange(field.name, next))}
              onCommit={(next) => { if (parameter && next !== value) onChange(field.name, next); }}
              onTab={(shift) => onTab(field.name, shift)}
              onEnter={() => onEnter(field.name)}
              onSubmit={onSubmit}
              onClose={() => onClose(field.name)}
            />
          </TableCell>
        );
      })}
      {showActions && (
        <TableCell xstyle={styles.minWidth(actionsMinWidth)}>
          <IconButton label={t("Remove row")} tooltip={t("Remove row")} variant="ghost" size="sm" icon={<Icon icon={TrashIcon} size="sm" />} onClick={onRemove} />
        </TableCell>
      )}
    </TableRow>
  );
}
