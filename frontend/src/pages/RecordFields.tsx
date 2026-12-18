import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Divider } from "@astryxdesign/core/Divider";
import { Field } from "@astryxdesign/core/Field";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Heading, Text } from "@astryxdesign/core/Text";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { durationVars, easeVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import { BookmarkIcon, ChevronDownIcon, EyeSlashIcon } from "@heroicons/react/24/outline";
import { BookmarkIcon as BookmarkSolidIcon } from "@heroicons/react/24/solid";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useRef, useState } from "react";
import { type Api, HostRefusal, reasonOf, request, reread, send } from "../host";
import { t } from "../i18n";
import { beforeLeave } from "../router";
import { ReferenceValue, SemanticValue } from "../semantic";
import type { Described, Section, Values } from "./describe";
import { changeInput, dependentReferences, enterable, type InputStatus, settles } from "./fieldRules";
import { fieldTypeIcon } from "./fieldTypeIcon";
import { inspectorRowMarker } from "./inspectorMarker.stylex";
import { motionStyles } from "./motion";
import { picks, PropertyField } from "./PropertyField";
import { OneOfInput } from "./ReferenceField";
import { plain, present, shown } from "./values";

type Conflict = { name: string; before: unknown; mine: unknown; saved: unknown; revision: number; together?: Values };
export type Editor = {
  values: Values;
  stale?: boolean;
  refreshing?: boolean;
  conflict?: Conflict;
  resolve: (keep: "mine" | "saved") => void;
  status: Record<string, InputStatus>;
  saving: ReadonlySet<string>;
  change: (parameter: Api.Field, value: unknown) => void;
  settle: () => void;
  commit(name: string): Promise<void>;
  leave?: (discard: boolean) => void;
};

export type InspectorFieldPrefs = {
  hideEmpty: boolean;
  pinnedFields: string[];
  foldedOpen: boolean;
  hasCustom: boolean;
  onHideEmptyChange: (next: boolean) => void;
  onTogglePin: (fieldName: string) => void;
  onFoldedOpenChange: (next: boolean) => void;
  onReset: () => void;
};

const blank = (value: unknown) => value == null || value === "";
const same = (left: unknown, right: unknown) => left === right || (blank(left) && blank(right)) ||
  (Array.isArray(left) && Array.isArray(right) && JSON.stringify(left) === JSON.stringify(right));

type Written = Promise<{ revision: number }>;
type WriteRecord = (patch: Values, revision: number) => Written;

export function useEditor(described: Described, id: string, values: Values, revision: number, writeRecord?: WriteRecord): Editor {
  const edit = described.edit;
  const canWrite = Boolean(edit || writeRecord);
  const [drafts, setDrafts] = useState<Values>({});
  const [status, setStatus] = useState<Record<string, InputStatus>>({});
  const [conflict, setConflict] = useState<Conflict>();
  const recordKey = `${described.type}/${id}`;
  const [accepted, setAccepted] = useState<{ key: string; revision: number }>({ key: "", revision: 0 });
  const [saving, setSaving] = useState<ReadonlySet<string>>(new Set());
  const [leave, setLeave] = useState<Editor["leave"]>();
  const refused = useRef(new Set<string>());
  const reasons = useRef(new Map<string, string>());
  const latest = useRef(revision);
  const pending = useRef(drafts);
  const origins = useRef<Values>({});
  const queue = useRef(Promise.resolve());
  const sent = useRef<Values>({});
  const clearTimers = useRef<Map<string, number>>(new Map());
  const hasDraft = Object.keys(drafts).length > 0;
  if (!hasDraft && !conflict) latest.current = Math.max(latest.current, revision);
  pending.current = drafts;
  const stale = hasDraft && revision > latest.current;

  useEffect(() => () => {
    for (const timer of clearTimers.current.values()) window.clearTimeout(timer);
    clearTimers.current.clear();
  }, []);

  useEffect(() => {
    setDrafts((previous) => {
      const next = Object.fromEntries(Object.entries(previous).filter(([name, value]) => !same(value, values[name])));
      for (const name of Object.keys(origins.current)) if (!(name in next)) delete origins.current[name];
      return next;
    });
    setStatus((previous) => Object.fromEntries(Object.entries(previous).filter(([, entry]) => entry.type === "error" || entry.type === "success")));
  }, [values]);

  const write = async (name: string, value: unknown, before: unknown, together: Values = {}) => {
    if (!canWrite) return;
    try {
      const patch = { ...together, [name]: value };
      const written = writeRecord ? await writeRecord(patch, latest.current) : await send(edit!, id, patch, latest.current);
      latest.current = written.revision;
      setAccepted((previous) => ({ key: recordKey, revision: previous.key === recordKey ? Math.max(previous.revision, written.revision) : written.revision }));
      const savedFields = [name, ...Object.keys(together)];
      for (const field of savedFields) {
        refused.current.delete(field);
        reasons.current.delete(field);
        delete origins.current[field];
        const existing = clearTimers.current.get(field);
        if (existing) window.clearTimeout(existing);
        clearTimers.current.set(field, window.setTimeout(() => {
          clearTimers.current.delete(field);
          setStatus((previous) => (previous[field]?.type === "success" ? Object.fromEntries(Object.entries(previous).filter(([key]) => key !== field)) : previous));
        }, 1050));
      }
      setStatus((previous) => ({ ...previous, ...Object.fromEntries(savedFields.map((sentField) => [sentField, { type: "success" as const }])) }));
    } catch (problem) {
      if (!(problem instanceof HostRefusal && problem.reasonCode === "stale_revision")) {
        if (same(pending.current[name], value)) {
          refused.current.add(name);
          reasons.current.set(name, reasonOf(problem));
          setStatus((previous) => ({ ...previous, [name]: { type: "error", message: reasonOf(problem) } }));
        }
        return;
      }
      const now = await request<Api.RecordView>(`/v1/records/${described.type}/${encodeURIComponent(id)}`);
      const nextRevision = (now.record as { revision: number }).revision;
      const saved = plain(now.values?.[name]);
      latest.current = nextRevision;
      if (same(saved, before) && Object.keys(together).every(field => same(plain(now.values?.[field]), values[field]))) return write(name, value, before, together);
      setConflict({ name, before, mine: value, saved, revision: nextRevision, together });
    }
  };

  const save = (name: string, value: unknown) => {
    const before = name in origins.current ? origins.current[name] : values[name];
    if (!canWrite || same(value, before) || (name in sent.current && sent.current[name] === value)) return;
    const drafted = (other: string) => other !== name && other in pending.current && !same(pending.current[other], values[other]);
    const form = changeInput({ ...values, ...pending.current }, name, value, edit?.payload ?? [], described.entity);
    const controller = described.field(name)?.when?.field;
    const together: Values = controller && drafted(controller) ? { [controller]: pending.current[controller] } : {};
    const field = described.field(name);
    if (field && !blank(value)) for (const sibling of described.members(field)) if (sibling.name !== name && !blank(values[sibling.name])) together[sibling.name] = "";
    const dependents = dependentReferences(name, edit?.payload ?? [], described.entity);
    if (!same(value, before)) for (const dependent of dependents) together[dependent] = "";
    const changedFields = [name, ...Object.keys(together)];
    for (const candidate of described.entity.fields) {
      if (candidate.when && changedFields.includes(candidate.when.field) && drafted(candidate.name) && described.shows(candidate, form)) together[candidate.name] = pending.current[candidate.name];
    }
    const missing = described.needs(form, changedFields).filter((candidate) => candidate.name !== name && !(candidate.name in together));
    if (missing.length) {
      const message = `${t("Also fill in")}: ${missing.map((candidate) => t(candidate.title)).join(", ")}`;
      refused.current.add(name);
      reasons.current.set(name, message);
      setStatus((previous) => ({ ...previous, [name]: { type: "error", message } }));
      return;
    }
    sent.current[name] = value;
    Object.assign(sent.current, together);
    setSaving((previous) => new Set(previous).add(name));
    queue.current = queue.current.then(() => write(name, value, before, together)).finally(() => setSaving((previous) => {
      const next = new Set(previous);
      next.delete(name);
      return next;
    }));
  };

  const resolve = (keep: "mine" | "saved") => {
    if (!conflict) return;
    setConflict(undefined);
    delete sent.current[conflict.name];
    delete origins.current[conflict.name];
    if (keep === "mine") queue.current = queue.current.then(() => write(conflict.name, conflict.mine, conflict.saved, conflict.together));
    else {
      setDrafts(previous => Object.fromEntries(Object.entries(previous).filter(([name]) => name !== conflict.name && !(name in (conflict.together ?? {})))));
      reread();
    }
  };

  const text = new Set(((edit ?? (writeRecord ? described.create : undefined))?.payload ?? []).filter((parameter) => !settles(parameter, described.field(parameter.name))).map((parameter) => parameter.name));

  const settle = () => {
    for (const [name, value] of Object.entries(pending.current)) if (text.has(name)) save(name, value);
  };
  const commit = async (name: string) => {
    settle();
    await queue.current;
    const reason = reasons.current.get(name);
    if (reason) throw new Error(reason);
  };
  const flush = useRef(settle);
  flush.current = settle;
  useEffect(() => beforeLeave(async () => {
    flush.current();
    await queue.current;
    if (!refused.current.size) return true;
    return new Promise<boolean>((done) => {
      setLeave(() => (discard: boolean) => {
        setLeave(undefined);
        if (discard) {
          for (const name of refused.current) {
            delete sent.current[name];
            delete origins.current[name];
          }
          refused.current.clear();
          setDrafts({});
          setStatus({});
        }
        done(discard);
      });
    });
  }), []);

  const acceptedRevision = accepted.key === recordKey ? accepted.revision : 0;
  return {
    values: { ...values, ...drafts },
    stale,
    refreshing: Boolean(saving.size) || revision !== Math.max(revision, acceptedRevision),
    leave,
    status,
    saving,
    conflict,
    resolve,
    change: (parameter, value) => {
      refused.current.delete(parameter.name);
      reasons.current.delete(parameter.name);
      if (!(parameter.name in origins.current)) origins.current[parameter.name] = values[parameter.name];
      const field = described.field(parameter.name);
      const cleared = field && !blank(value) ? described.members(field).filter((sibling) => sibling.name !== parameter.name).map((sibling) => [sibling.name, ""]) : [];
      const all = { ...values, ...pending.current };
      const nextDrafts = { ...pending.current, ...Object.fromEntries(cleared), [parameter.name]: value };
      const updated = changeInput(all, parameter.name, value, edit?.payload ?? [], described.entity);
      for (const dependent of dependentReferences(parameter.name, edit?.payload ?? [], described.entity)) {
        if (!same(updated[dependent], all[dependent])) nextDrafts[dependent] = updated[dependent];
      }
      pending.current = nextDrafts;
      setDrafts(nextDrafts);
      setStatus(({ [parameter.name]: _, ...rest }) => rest);
      if (settles(parameter, described.field(parameter.name))) save(parameter.name, value);
    },
    settle,
    commit,
  };
}

export function EditorConflict({ editor, described }: { editor: Editor; described: Described }) {
  const clash = editor.conflict;
  const clashing = clash && described.field(clash.name);
  if (!clash || !clashing) return null;
  return (
    <Dialog isOpen onOpenChange={() => editor.resolve("saved")} width={520} purpose="form">
      <Layout
        padding={4}
        header={<DialogHeader title={t("Someone saved this first")} onOpenChange={() => editor.resolve("saved")} />}
        content={
          <LayoutContent>
            <VStack gap={3}>
              <Text type="body">{t("Choose the value to keep. Nothing is overwritten until you choose.")}</Text>
              <Heading level={4}>{t(clashing.title)}</Heading>
              <MetadataList>
                <MetadataListItem label={t("Before")}><SemanticValue field={clashing} value={clash.before} size="sm" surface="detail" interactive={false} /></MetadataListItem>
                <MetadataListItem label={t("Saved")}><SemanticValue field={clashing} value={clash.saved} size="sm" surface="detail" interactive={false} /></MetadataListItem>
                <MetadataListItem label={t("Yours")}><SemanticValue field={clashing} value={clash.mine} size="sm" surface="detail" interactive={false} /></MetadataListItem>
              </MetadataList>
            </VStack>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} vAlign="center">
              <StackItem size="fill" />
              <Button label={t("Keep saved")} variant="secondary" onClick={() => editor.resolve("saved")} />
              <Button label={t("Use mine")} variant="primary" onClick={() => editor.resolve("mine")} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

type FieldGroupProps = {
  described: Described;
  editor: Editor;
  sections: Section[];
  direction: "horizontal-labels" | "vertical";
  inspector?: boolean;
  inspectorPrefs?: InspectorFieldPrefs;
  hideSingleHeading?: boolean;
  focusEmpty?: boolean;
  fold?: boolean;
  refs?: Api.RecordView["refs"];
  options?: Record<string, { value: string; label: string; dot?: import("./Transitions").Dot }[]>;
  restricted?: ReadonlySet<string>;
};

const styles = stylex.create({
  aligned: { gridTemplateColumns: { default: "152px minmax(0, 1fr)", "@media (max-width: 480px)": "100%" }, rowGap: spacingVars["--spacing-1-5"], columnGap: spacingVars["--spacing-3"] },
  inspectorGrid: { gridTemplateColumns: { default: "128px minmax(0, 1fr)", "@media (max-width: 420px)": "100%" }, rowGap: spacingVars["--spacing-0-5"], columnGap: spacingVars["--spacing-2"] },
  longTextStack: { rowGap: spacingVars["--spacing-2"] },
  rowWrap: { minWidth: 0, width: "100%" },
  rowSlot: { minWidth: 0 },
  pinSlot: {
    flexShrink: 0,
    opacity: { default: 0, ":focus-within": 1, [stylex.when.ancestor(":hover", inspectorRowMarker)]: 1 },
    transitionProperty: "opacity",
    transitionDuration: durationVars["--duration-fast"],
    transitionTimingFunction: easeVars["--ease-standard"],
  },
  pinActive: { opacity: 0.9 },
});

export function FieldGroup({ described, editor, sections, direction, inspector = false, inspectorPrefs, hideSingleHeading = false, focusEmpty, fold, refs, options, restricted }: FieldGroupProps) {
  const parameters = new Map((described.edit?.payload ?? []).filter(enterable).map((parameter) => [parameter.name, parameter]));
  const isFieldEmpty = (field: Api.FieldInfo) => {
    if (restricted?.has(field.name)) return false;
    if (field.oneOf) return described.members(field).every((member) => blank(editor.values[member.name]));
    return present(field, editor.values[field.name]) === "";
  };
  const [localFolded] = useState(() => new Set(fold ? sections.flatMap((section) => section.fields)
    .filter((field) => parameters.has(field.name) && !field.required && !field.when && !field.oneOf && !restricted?.has(field.name) && present(field, editor.values[field.name]) === "")
    .map((field) => field.name) : []));
  const [localMore, setLocalMore] = useState(false);

  const visibleBase = (fields: Api.FieldInfo[]) =>
    fields.filter((field) => {
      if (restricted?.has(field.name)) return true;
      if (!described.shows(field, editor.values)) return false;
      if (field.oneOf) return described.members(field).some((member) => parameters.has(member.name) || !blank(editor.values[member.name]));
      if (parameters.has(field.name)) return true;
      const value = editor.values[field.name];
      const structured = field.type === "money" || (field.type as string) === "quantity" || field.type === "attachment" || field.type === "tags" || field.type === "references";
      return (structured || typeof value !== "object") && present(field, value) !== "";
    });

  const visible = (fields: Api.FieldInfo[]) => {
    const base = visibleBase(fields);
    if (!inspector || !inspectorPrefs?.hideEmpty) return base;
    return base.filter((field) => !isFieldEmpty(field) || editor.saving.has(field.name) || editor.status[field.name]?.type === "error");
  };

  const pinnedSet = new Set(inspector && inspectorPrefs ? inspectorPrefs.pinnedFields : []);
  const hasPinnedMode = inspector && Boolean(inspectorPrefs) && pinnedSet.size > 0;
  const more = inspector && inspectorPrefs ? inspectorPrefs.foldedOpen : localMore;
  const setMore = inspector && inspectorPrefs ? inspectorPrefs.onFoldedOpenChange : setLocalMore;
  const folded = inspector && inspectorPrefs?.hideEmpty ? new Set<string>() : localFolded;

  const pinActionFor = (field: Api.FieldInfo) => {
    if (!inspector || !inspectorPrefs) return undefined;
    const isPinned = pinnedSet.has(field.name);
    const label = t(field.oneOf ?? field.title);
    return (
      <HStack xstyle={[styles.pinSlot, isPinned && styles.pinActive]}>
        <IconButton variant="ghost" size="sm" label={isPinned ? `${t("Unpin field")} ${label}` : `${t("Pin field")} ${label}`}
          tooltip={isPinned ? t("Unpin field") : t("Pin field")}
          icon={<Icon icon={isPinned ? BookmarkSolidIcon : BookmarkIcon} size="sm" color={isPinned ? "accent" : "secondary"} />}
          onClick={(event) => { event.stopPropagation(); inspectorPrefs.onTogglePin(field.name); }} />
      </HStack>
    );
  };

  const renderField = (field: Api.FieldInfo, blockVertical = false, firstFocusName?: string) => {
    const parameter = parameters.get(field.name);
    const value = editor.values[field.name];
    const id = String(value ?? "");
    const referenceName = refs?.[field.name]?.[id];
    const dot = options?.[field.name]?.find((option) => option.value === id)?.dot;
    const pinButton = pinActionFor(field);
    if (field.oneOf) {
      const members = described.members(field);
      const editable = members.flatMap((member) => parameters.get(member.name) ?? []);
      const names = Object.fromEntries(members.map((member) => [member.name, refs?.[member.name]?.[String(editor.values[member.name] ?? "")]]));
      if (editable.length === members.length) {
        return <OneOfInput key={field.name} title={t(field.oneOf)} members={members} values={editor.values} names={names}
          status={members.map((member) => editor.status[member.name]).find(Boolean)}
          onChange={(name, next) => editor.change(editable.find((candidate) => candidate.name === name)!, next)} />;
      }
      const linked = members.find((member) => !blank(editor.values[member.name]));
      const inner = linked && names[linked.name]
        ? <ReferenceValue type={String(linked.ref)} id={String(editor.values[linked.name])} name={String(names[linked.name])} />
        : <Text type="body">{present(field, editor.values[linked?.name ?? field.name])}</Text>;
      return (
        <Field key={field.name} label={t(field.oneOf)} inputID={`shown-${field.name}`} labelIcon={inspector && !blockVertical ? fieldTypeIcon(field) : undefined} xstyle={pinButton ? inspectorRowMarker : undefined}>
          {pinButton ? <HStack gap={1} vAlign="center" xstyle={[inspectorRowMarker, styles.rowWrap]}><StackItem size="fill" xstyle={styles.rowSlot}>{inner}</StackItem>{pinButton}</HStack> : inner}
        </Field>
      );
    }
    if (restricted?.has(field.name)) {
      return (
        <Field key={field.name} label={t(field.title)} inputID={`restricted-${field.name}`} labelIcon={inspector && !blockVertical ? fieldTypeIcon(field) : undefined} xstyle={pinButton ? inspectorRowMarker : undefined}>
          <HStack gap={1} vAlign="center" xstyle={pinButton ? [inspectorRowMarker, styles.rowWrap] : undefined}>
            <StackItem size="fill" xstyle={styles.rowSlot}><Text type="supporting" color="secondary">{t("Cannot view")}</Text></StackItem>
            {pinButton}
          </HStack>
        </Field>
      );
    }
    return (
      <PropertyField key={field.name} field={field} parameter={parameter} described={described.entity} value={value} form={editor.values}
        name={referenceName} dot={dot} inspector={inspector && !blockVertical} inspectorAction={!blockVertical ? pinButton : undefined}
        status={editor.status[field.name]} saving={editor.saving.has(field.name)} open={field.name === firstFocusName}
        onChange={parameter && ((next: unknown) => editor.change(parameter, next))} onCommit={() => editor.commit(field.name)} />
    );
  };

  const renderBatch = (list: Api.FieldInfo[], firstFocusName?: string) => {
    if (list.length === 0) return null;
    if (!inspector) {
      return (
        <FormLayout direction={direction} defaultOptionality="optional" xstyle={direction === "horizontal-labels" ? styles.aligned : undefined}>
          {list.map((field) => renderField(field, false, firstFocusName))}
        </FormLayout>
      );
    }
    const scalars = list.filter((field) => field.type !== "longtext");
    const longTexts = list.filter((field) => field.type === "longtext");
    return (
      <VStack gap={3}>
        {scalars.length > 0 && <FormLayout direction="horizontal-labels" defaultOptionality="optional" xstyle={styles.inspectorGrid}>{scalars.map((field) => renderField(field, false, firstFocusName))}</FormLayout>}
        {longTexts.length > 0 && <FormLayout direction="vertical" defaultOptionality="optional" xstyle={styles.longTextStack}>{longTexts.map((field) => renderField(field, true, firstFocusName))}</FormLayout>}
      </VStack>
    );
  };

  const inspectorToolbar = inspector && inspectorPrefs && (
    <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
      <Text type="label" color="secondary">{t("Properties")}</Text>
      <HStack gap={1} vAlign="center">
        <ToggleButton size="sm" label={t("Hide empty")} icon={<Icon icon={EyeSlashIcon} size="sm" />}
          isPressed={inspectorPrefs.hideEmpty} onPressedChange={inspectorPrefs.onHideEmptyChange}>{t("Hide empty")}</ToggleButton>
        {inspectorPrefs.hasCustom && <Button size="sm" variant="ghost" label={t("Reset to default")} onClick={inspectorPrefs.onReset} />}
      </HStack>
    </HStack>
  );

  if (hasPinnedMode && inspectorPrefs) {
    const byName = new Map<string, Api.FieldInfo>();
    for (const field of sections.flatMap((section) => visible(section.fields))) if (!byName.has(field.name)) byName.set(field.name, field);
    const pinnedFields = inspectorPrefs.pinnedFields.flatMap((name) => (byName.has(name) ? [byName.get(name)!] : []));
    const activePinnedNames = new Set(pinnedFields.map((field) => field.name));
    const secondarySections = sections.map((section) => ({ title: section.title, fields: visible(section.fields).filter((field) => !activePinnedNames.has(field.name)) })).filter((section) => section.fields.length > 0);
    const secondaryCount = secondarySections.reduce((sum, section) => sum + section.fields.length, 0);
    const omitSecondaryHeading = secondarySections.length <= 1;

    return (
      <VStack gap={3} onBlur={editor.settle}>
        {editor.conflict && sections.some((section) => section.fields.some((field) => field.name === editor.conflict?.name)) && <EditorConflict editor={editor} described={described} />}
        {inspectorToolbar}
        {pinnedFields.length > 0 && renderBatch(pinnedFields)}
        {secondaryCount > 0 && (
          <VStack gap={2}>
            {pinnedFields.length > 0 && <Divider />}
            <HStack hAlign="start">
              <Button variant="ghost" size="sm"
                icon={<HStack xstyle={[motionStyles.chevron, more && motionStyles.chevronOpen]}><Icon icon={ChevronDownIcon} size="sm" /></HStack>}
                label={more ? t("Collapse more properties") : t("More properties · {count}").replace("{count}", String(secondaryCount))}
                onClick={() => setMore(!more)} />
            </HStack>
            <VStack ref={(node) => { if (node) node.inert = !more; }} aria-hidden={!more || undefined} xstyle={[motionStyles.collapseGrid, more && motionStyles.collapseOpen]}>
              <VStack gap={3} xstyle={motionStyles.collapseInner}>
                {secondarySections.map((section) => (
                  <VStack key={section.title} gap={2}>
                    {!omitSecondaryHeading && <Heading level={4} accessibilityLevel={3}>{t(section.title)}</Heading>}
                    {renderBatch(section.fields)}
                  </VStack>
                ))}
              </VStack>
            </VStack>
          </VStack>
        )}
      </VStack>
    );
  }

  const hidden = more ? 0 : sections.flatMap((section) => visible(section.fields)).filter((field) => folded.has(field.name)).length;
  const prepared = sections.map((section) => {
    const shownFields = visible(section.fields);
    return { title: section.title, primary: shownFields.filter((field) => !folded.has(field.name)), extra: shownFields.filter((field) => folded.has(field.name)) };
  }).filter((section) => section.primary.length > 0 || section.extra.length > 0);

  if (prepared.length === 0 && hidden === 0) return inspectorToolbar ? <VStack gap={3}>{inspectorToolbar}</VStack> : null;

  const typed = (field: Api.FieldInfo, parameter?: Api.Field) => parameter && !picks(parameter, field) && parameter.type !== "boolean" && parameter.type !== "attachment";
  const first = focusEmpty
    ? prepared.flatMap((section) => (more ? [...section.primary, ...section.extra] : section.primary)).find((field) => !restricted?.has(field.name) && typed(field, parameters.get(field.name)) && shown(editor.values[field.name]) === "")?.name
    : undefined;
  const omitHeading = (hideSingleHeading || (!inspector && prepared[0]?.title === "Details")) && prepared.length === 1;

  return (
    <VStack gap={inspector ? 3 : 5} onBlur={editor.settle}>
      {editor.conflict && sections.some((section) => section.fields.some((field) => field.name === editor.conflict?.name)) && <EditorConflict editor={editor} described={described} />}
      {inspectorToolbar}
      {prepared.map((section) => {
        const onlyExtra = section.primary.length === 0;
        const block = (
          <VStack gap={inspector ? 2 : 3}>
            {!omitHeading && <Heading level={inspector ? 4 : 3} accessibilityLevel={3}>{t(section.title)}</Heading>}
            {renderBatch(section.primary, first)}
            {section.extra.length > 0 && !onlyExtra && (
              <VStack ref={(node) => { if (node) node.inert = !more; }} aria-hidden={!more || undefined} xstyle={[motionStyles.collapseGrid, more && motionStyles.collapseOpen]}>
                <VStack xstyle={motionStyles.collapseInner}>{renderBatch(section.extra, first)}</VStack>
              </VStack>
            )}
            {onlyExtra && renderBatch(section.extra, first)}
          </VStack>
        );
        if (!onlyExtra) return <VStack key={section.title}>{block}</VStack>;
        return (
          <VStack key={section.title} ref={(node) => { if (node) node.inert = !more; }} aria-hidden={!more || undefined} xstyle={[motionStyles.collapseGrid, more && motionStyles.collapseOpen]}>
            <VStack xstyle={motionStyles.collapseInner}>{block}</VStack>
          </VStack>
        );
      })}
      {folded.size > 0 && (
        <HStack hAlign="start">
          <Button variant="ghost" size="sm"
            icon={<HStack xstyle={[motionStyles.chevron, more && motionStyles.chevronOpen]}><Icon icon={ChevronDownIcon} size="sm" /></HStack>}
            label={more ? t("Hide empty fields") : `${t("Show empty fields")} · ${hidden}`}
            onClick={() => setMore(!more)} />
        </HStack>
      )}
    </VStack>
  );
}
