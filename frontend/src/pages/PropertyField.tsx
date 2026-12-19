import { Button } from "@astryxdesign/core/Button";
import { Field } from "@astryxdesign/core/Field";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Spinner } from "@astryxdesign/core/Spinner";
import { Text } from "@astryxdesign/core/Text";
import { VisuallyHidden } from "@astryxdesign/core/VisuallyHidden";
import { useClickableContainer, usePressFeedback } from "@astryxdesign/core/hooks";
import { colorVars, radiusVars, sizeVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import { focusOutlineStyles, interactionOverlayStyles } from "@astryxdesign/core/utils";
import { ArrowPathIcon, ArrowTurnDownRightIcon, CalculatorIcon, CheckIcon, LockClosedIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type FocusEvent, type KeyboardEvent, type MouseEvent, type PointerEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
import { type Api, reasonOf } from "../host";
import { t } from "../i18n";
import { SemanticValue } from "../semantic";
import type { Values } from "./describe";
import type { InputStatus } from "./fieldRules";
import { fieldTypeIcon } from "./fieldTypeIcon";
import { iconField } from "./icons";
import { inspectorRowMarker } from "./inspectorMarker.stylex";
import { motionStyles } from "./motion";
import { ParameterInput } from "./ParameterInput";
import type { Dot } from "./Transitions";

const layers = "[role=listbox], [role=dialog], [role=menu], [role=grid], [role=tooltip]";
const direct = new Set(["boolean", "attachment", "lines", "member[]", "action[]", "string[]", "json", "object"]);
const blank = (value: unknown) => value == null || value === "";
const sources = {
  formula: { icon: CalculatorIcon, text: "Calculated by a formula" },
  from: { icon: ArrowTurnDownRightIcon, text: "Filled in from other fields; you can change it" },
  action: { icon: LockClosedIcon, text: "Changed only by actions" },
  live: { icon: ArrowPathIcon, text: "Read live from the records it refers to; not stored" },
};

const styles = stylex.create({
  surface: {
    minHeight: sizeVars["--size-element-md"],
    paddingInline: spacingVars["--spacing-1-5"],
    borderRadius: radiusVars["--radius-inner"],
    minWidth: 0,
  },
  inspectorSurface: {
    minHeight: sizeVars["--size-element-sm"],
    paddingInline: spacingVars["--spacing-1-5"],
    borderRadius: radiusVars["--radius-inner"],
    minWidth: 0,
  },
  cellSurface: {
    width: "100%",
    minHeight: sizeVars["--size-element-sm"],
    paddingInlineStart: spacingVars["--spacing-1"],
    paddingInlineEnd: spacingVars["--spacing-1"],
    borderRadius: radiusVars["--radius-inner"],
    minWidth: 0,
  },
  readOnlySurface: {
    cursor: "default",
  },
  pickerCursor: {
    cursor: "pointer",
  },
  textCursor: {
    cursor: "text",
  },
  cellEditable: {
    outlineWidth: { default: 0, ":hover": 1 },
    outlineStyle: "solid",
    outlineColor: { default: "transparent", ":hover": colorVars["--color-border-emphasized"] },
    outlineOffset: -1,
    backgroundColor: { default: "transparent", ":hover": colorVars["--color-overlay-hover"] },
  },
  cellEditing: {
    width: "100%",
    borderRadius: radiusVars["--radius-inner"],
    outlineWidth: 2,
    outlineStyle: "solid",
    outlineColor: colorVars["--color-accent"],
    outlineOffset: -1,
    backgroundColor: colorVars["--color-background-surface"],
  },
  value: { alignSelf: "stretch", display: "flex", alignItems: "center", minWidth: 0 },
  valueEnd: { justifyContent: "flex-end", textAlign: "end" },
  rowWrap: { minWidth: 0, width: "100%" },
  rowSlot: { minWidth: 0 },
});

export function picks(parameter: Api.Field, field?: Api.FieldInfo) {
  return Boolean(parameter.choices || parameter.ref || parameter.refType || field?.refType || parameter.from) || iconField(parameter.name, parameter.type) || ["choice", "reference", "member", "date"].includes(field?.type ?? parameter.type);
}

export function PropertyValue({
  field,
  value,
  name,
  dot,
  tone,
  align,
  surface = "detail",
  compact = false,
  editable = false,
  dynamicRefType,
  recordType,
  recordId,
  recordRevision,
}: {
  field: Api.FieldInfo;
  value: unknown;
  name?: string;
  dot?: Dot;
  tone?: string;
  align?: "start" | "end";
  surface?: "detail" | "cell";
  compact?: boolean;
  editable?: boolean;
  dynamicRefType?: string;
  recordType?: string;
  recordId?: string;
  recordRevision?: number;
}) {
  return (
    <SemanticValue
      field={field}
      value={value}
      name={name}
      dot={dot}
      tone={tone}
      align={align}
      size={surface === "cell" || compact ? "sm" : "md"}
      surface={surface}
      editable={editable}
      dynamicRefType={dynamicRefType}
      recordType={recordType}
      recordId={recordId}
      recordRevision={recordRevision}
    />
  );
}

export type CellEdit<Row> = {
  parameter: Api.Field;
  described?: Api.EntityInfo;
  value: (row: Row) => unknown;
  form?: (row: Row) => Values;
  name?: (row: Row) => string | undefined;
  save(row: Row, value: unknown): Promise<unknown>;
};

export function CellProperty<Row>({ edit, row, close, onTab, open = true, surface = "cell", onSaved }: {
  edit: CellEdit<Row>; row: Row; close?: () => void; onTab?: (shift: boolean) => void; open?: boolean; surface?: "form" | "cell"; onSaved?: () => void;
}) {
  const original = useRef<Row | undefined>(open ? row : undefined);
  const value = edit.value(row);
  const field = edit.described?.fields.find((candidate) => candidate.name === edit.parameter.name) ??
    { name: edit.parameter.name, title: edit.parameter.label ?? edit.parameter.name, type: "text" as const };
  return <PropertyField field={field} parameter={edit.parameter} described={edit.described} value={value} form={edit.form?.(row)} name={edit.name?.(row)} surface={surface} labelHidden open={open}
    onBegin={() => { original.current = row; }}
    onCommit={async (next) => {
      const basis = original.current ?? row;
      const previous = edit.value(basis);
      if ((blank(next) && blank(previous)) || next === previous) return;
      await edit.save(basis, next);
      onSaved?.();
    }} onClose={() => { original.current = undefined; close?.(); }} onTab={onTab} />;
}

type PropertyFieldProps = {
  field: Api.FieldInfo;
  parameter?: Api.Field;
  described?: Api.EntityInfo;
  value: unknown;
  form?: Record<string, unknown>;
  name?: string;
  dot?: Dot;
  tone?: string;
  align?: "start" | "end";
  surface?: "form" | "cell";
  inspector?: boolean;
  inspectorAction?: ReactNode;
  hint?: string;
  status?: InputStatus;
  saving?: boolean;
  labelHidden?: boolean;
  open?: boolean;
  recordId?: string;
  recordRevision?: number;
  onReferenceName?: (label: string) => void;
  onChange?: (value: unknown) => void;
  onBegin?: () => void;
  onCommit?(value: unknown): Promise<unknown> | void;
  onClose?: () => void;
  onTab?: (shift: boolean) => void;
  onEnter?: () => void;
  onSubmit?: () => void;
};

export function PropertyField(props: PropertyFieldProps) {
  const { field, described, value, form, name, status, saving, labelHidden, surface: fieldSurface = "form", inspector = false, onChange } = props;
  const isCell = fieldSurface === "cell";
  const parameter = props.parameter && !field.readOnly ? props.parameter : undefined;
  const isPicker = Boolean(parameter && picks(parameter, field));
  const label = t(field.title);
  const id = useId();
  const [editing, setEditing] = useState(Boolean(props.open));
  const [draft, setDraft] = useState(value);
  const [failure, setFailure] = useState("");
  const initial = useRef(value);
  const latest = useRef(value);
  const busy = useRef(false);
  const restoreFocus = useRef(false);
  const box = useRef<HTMLDivElement>(null);
  const surface = useRef<HTMLDivElement>(null);
  const control = useRef<HTMLButtonElement>(null);
  const pressable = usePressFeedback();
  const begin = () => {
    props.onBegin?.();
    initial.current = value;
    latest.current = value;
    setDraft(value);
    setFailure("");
    setEditing(true);
  };
  const clickable = useClickableContainer({ containerRef: surface, interactiveRef: control, onClick: begin, disabled: !parameter });
  const shownStatus = failure ? { type: "error" as const, message: failure } : status;
  const open = Boolean(parameter) && (editing || shownStatus?.type === "error");

  useEffect(() => {
    if (status?.type !== "error") setFailure("");
  }, [status]);

  useEffect(() => {
    if (!props.open) return;
    initial.current = value;
    latest.current = value;
    setDraft(value);
    setFailure("");
    setEditing(true);
  }, [props.open]);

  useEffect(() => {
    if (!editing && !props.open) return;
    box.current?.scrollIntoView({ block: "nearest", inline: "nearest" });
    const target = box.current?.querySelector<HTMLElement>("input, textarea") ?? box.current?.querySelector<HTMLElement>("button");
    target?.focus();
    if (target instanceof HTMLButtonElement && parameter?.type !== "boolean") target.click();
  }, [editing, props.open, parameter?.type]);

  useEffect(() => {
    if (open || !restoreFocus.current) return;
    restoreFocus.current = false;
    control.current?.focus({ preventScroll: true });
    queueMicrotask(() => {
      if (document.activeElement === document.body) {
        control.current?.focus({ preventScroll: true });
      }
    });
  }, [open]);

  const finish = () => {
    setEditing(false);
    props.onClose?.();
  };
  const leave = async (next: unknown, keepFocus = false) => {
    if (busy.current) return;
    busy.current = true;
    try {
      await props.onCommit?.(next);
      setFailure("");
      if (keepFocus) restoreFocus.current = true;
      finish();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      busy.current = false;
    }
  };
  const change = (next: unknown) => {
    latest.current = next;
    setDraft(next);
    setFailure("");
    onChange?.(next);
    if (parameter && picks(parameter, field)) void leave(next, Boolean(props.onTab));
  };
  const blur = (event: FocusEvent<HTMLElement>) => {
    const inside = event.currentTarget;
    setTimeout(() => {
      const now = document.activeElement;
      if (now && now !== document.body && (inside.contains(now) || now.closest(layers))) return;
      void leave(latest.current);
    });
  };
  const keys = (event: KeyboardEvent<HTMLElement>) => {
    if ((event.metaKey || event.ctrlKey) && event.key === "Enter" && props.onSubmit) {
      event.preventDefault();
      event.stopPropagation();
      if (event.target instanceof HTMLInputElement || event.target instanceof HTMLTextAreaElement) event.target.blur();
      void leave(latest.current).then(() => props.onSubmit?.());
      return;
    }
    if (event.key === "Tab" && props.onTab) {
      event.preventDefault();
      event.stopPropagation();
      const shift = event.shiftKey;
      if (event.target instanceof HTMLInputElement || event.target instanceof HTMLTextAreaElement) event.target.blur();
      void leave(latest.current).then(() => props.onTab?.(shift));
      return;
    }
    if (event.key !== "Escape") return;
    event.stopPropagation();
    latest.current = initial.current;
    setFailure("");
    onChange?.(initial.current);
    if (props.onTab) restoreFocus.current = true;
    finish();
  };
  const surfaceKeys = (event: KeyboardEvent<HTMLElement>) => {
    if ((event.metaKey || event.ctrlKey) && event.key === "Enter" && props.onSubmit) {
      event.preventDefault();
      event.stopPropagation();
      props.onSubmit();
      return;
    }
    if (event.key === "Tab" && props.onTab) {
      event.preventDefault();
      event.stopPropagation();
      props.onTab(event.shiftKey);
    }
  };

  const stopRowBubble = (event: { stopPropagation(): void }) => {
    if (isCell && parameter) event.stopPropagation();
  };

  const source = field.provenance && sources[field.provenance];
  const sourceField = field.fromField ? described?.fields.find((candidate) => candidate.name === field.fromField) : undefined;
  const fromNote = sourceField ? t("From {field}").replace("{field}", t(sourceField.title)) : undefined;
  const about = [field.help && t(field.help), fromNote, source && t(source.text)].filter(Boolean).join(" ");
  const resolvedIcon = inspector ? fieldTypeIcon(field) : source?.icon;

  if (parameter && direct.has(parameter.type)) {
    const useFieldWrap = inspector && !labelHidden && (parameter.type === "boolean" || parameter.type === "attachment");
    const directInput = (
      <ParameterInput parameter={parameter} described={described} value={value} form={form} status={shownStatus} labelHidden={labelHidden || useFieldWrap}
        onChange={(next) => { latest.current = next; onChange?.(next); void leave(next); }} />
    );
    if (isCell) {
      return (
        <HStack ref={box} vAlign="center" onBlur={props.open ? blur : undefined} onKeyDown={props.open ? keys : undefined}
          onClick={stopRowBubble} onPointerDown={stopRowBubble}>
          {directInput}
        </HStack>
      );
    }
    return useFieldWrap ? (
      <Field label={label} inputID={id} labelIcon={resolvedIcon} labelTooltip={about || undefined} xstyle={props.inspectorAction ? inspectorRowMarker : undefined}>
        <HStack gap={1} paddingInlineStart={1.5} vAlign="center" xstyle={props.inspectorAction ? [inspectorRowMarker, styles.rowWrap] : undefined}>
          {props.inspectorAction ? <StackItem size="fill" xstyle={styles.rowSlot}>{directInput}</StackItem> : directInput}
          {props.inspectorAction}
        </HStack>
      </Field>
    ) : directInput;
  }

  const savedCheck = !saving && shownStatus?.type === "success";
  const baseSurface = isCell ? styles.cellSurface : inspector ? styles.inspectorSurface : styles.surface;
  const shown = open && parameter ? (
    <VStack
      ref={box}
      onBlur={blur}
      onKeyDown={keys}
      onClick={stopRowBubble}
      onPointerDown={stopRowBubble}
      xstyle={[isCell && styles.cellEditing, shownStatus?.type === "error" && motionStyles.shakeError]}
    >
      <ParameterInput parameter={parameter} described={described} value={editing ? draft : value} form={form} referenceName={name} status={shownStatus}
        align={props.align} onReferenceName={props.onReferenceName} labelHidden onChange={change}
        onDismiss={finish} onEnter={() => void leave(latest.current).then(() => props.onEnter?.())} />
    </VStack>
  ) : (
    <HStack
      ref={surface}
      id={id}
      gap={1.5}
      vAlign="center"
      onKeyDown={surfaceKeys}
      xstyle={
        parameter
          ? isCell
            ? [baseSurface, motionStyles.overlayBadge, styles.cellEditable, isPicker ? styles.pickerCursor : styles.textCursor, focusOutlineStyles.focusWithin]
            : [baseSurface, motionStyles.overlayBadge, isPicker ? styles.pickerCursor : styles.textCursor, interactionOverlayStyles.backgroundColor, focusOutlineStyles.focusWithin]
          : [baseSurface, motionStyles.overlayBadge, styles.readOnlySurface]
      }
      {...(parameter
        ? {
            ...pressable,
            onClick: (event: MouseEvent<HTMLDivElement>) => {
              stopRowBubble(event);
              clickable.onClick(event);
            },
            onMouseUp: clickable.onMouseUp,
            onPointerDown: (event: PointerEvent<HTMLDivElement>) => {
              stopRowBubble(event);
              clickable.onPointerDown(event);
            },
          }
        : {})}
    >
      <StackItem size="fill" role="group" aria-label={label} xstyle={props.align === "end" ? [styles.value, styles.valueEnd] : styles.value}>
        {props.hint && blank(value) ? (
          <Text type="body" color="secondary">{props.hint}</Text>
        ) : (
          <PropertyValue
            field={field}
            value={value}
            name={name}
            dot={props.dot}
            tone={props.tone}
            align={props.align}
            surface={isCell ? "cell" : "detail"}
            compact={inspector}
            editable={Boolean(parameter)}
            dynamicRefType={field.refType && typeof form?.[field.refType] === "string" ? String(form[field.refType]) : undefined}
            recordType={described?.type}
            recordId={props.recordId ?? (typeof form?.id === "string" ? form.id : undefined)}
            recordRevision={props.recordRevision}
          />
        )}
      </StackItem>
      {saving && <Spinner size="sm" />}
      {savedCheck && (
        <HStack xstyle={[motionStyles.overlayCheck, motionStyles.popEnter]}>
          <Icon icon={CheckIcon} color="success" size="sm" label={t("Saved")} />
        </HStack>
      )}
      {parameter && <VisuallyHidden><Button ref={control} label={`${t("Edit")} ${label}`} onClick={begin} /></VisuallyHidden>}
    </HStack>
  );
  const content = fromNote ? <VStack gap={0}>{shown}<Text type="supporting" color="secondary">{fromNote}</Text></VStack> : shown;
  const activeAction = !open ? props.inspectorAction : undefined;
  const fieldBody = activeAction ? (
    <HStack gap={1} vAlign="center" xstyle={[inspectorRowMarker, styles.rowWrap]}>
      <StackItem size="fill" xstyle={styles.rowSlot}>{content}</StackItem>
      {activeAction}
    </HStack>
  ) : content;
  return labelHidden ? shown : (
    <Field label={label} inputID={id} labelIcon={resolvedIcon} labelTooltip={about || undefined} xstyle={activeAction ? inspectorRowMarker : undefined}>
      {fieldBody}
    </Field>
  );
}
