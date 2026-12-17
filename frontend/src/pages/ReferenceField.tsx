import type { StyleXStyles } from "@stylexjs/stylex";
import { Field } from "@astryxdesign/core/Field";
import { VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { CubeIcon } from "@heroicons/react/24/outline";
import { useCallback, useId, useRef, useState } from "react";
import { type Api, request, useRead } from "../host";
import { t } from "../i18n";
import { ElementInput } from "./ElementField";
import { elementType, stereotypesOf } from "./enterprise";
import { enterable, type InputStatus } from "./fieldRules";
import { iconOf } from "./icons";
import { useReferenceCreation } from "./referenceCreation";
import { ReferenceDropdown, type ReferenceOption } from "./ReferenceDropdown";
import { plain, shown } from "./values";

function canCreate(actions: Api.Action[] | undefined, type: string) {
  return actions?.find((action) => action.target === type && action.schema === `${type}.create` && !action.payload.some((parameter) => parameter.required && !enterable(parameter)));
}

type ReferenceInputProps = {
  control?: StyleXStyles;
  type: string;
  id: string;
  name?: string;
  label: string;
  description?: string;
  required?: boolean;
  labelHidden?: boolean;
  status?: InputStatus;
  stereotypes?: string[];
  allowCreate?: boolean;
  filter?: Api.FieldCondition[];
  form?: Record<string, unknown>;
  onNameChange?: (label: string) => void;
  onChange: (value: string) => void;
  onDismiss?: () => void;
};

export function ReferenceInput(props: ReferenceInputProps) {
  return props.type === elementType ? <ElementInput {...props} /> : <RecordReferenceInput {...props} />;
}

function RecordReferenceInput({
  type,
  id,
  name,
  label,
  description,
  required,
  labelHidden,
  status,
  onNameChange,
  onChange,
  onDismiss,
  control,
  filter,
  form,
  allowCreate: requestedCreate = true,
}: ReferenceInputProps) {
  const allowCreate = requestedCreate && !filter?.length;
  const CreateReference = useReferenceCreation();
  const [picked, setPicked] = useState<ReferenceOption>();
  const [creating, setCreating] = useState<string | false>(false);
  const [searchFailed, setSearchFailed] = useState(false);
  const creatingModalRef = useRef(false);
  const types = useRead<Api.EntityInfo[]>("/v1/entities");
  const actions = useRead<Api.Action[]>("/v1/actions");
  const target = types.status === "ready" ? types.data.find((item) => item.type === type) : undefined;
  const create = allowCreate && actions.status === "ready" ? canCreate(actions.data, type) : undefined;
  const filters = filter ?? [];
  const missingDependency = filters.some((condition) => Boolean(condition.fromField) && !String(form?.[condition.fromField!] ?? ""));
  const ready = !missingDependency && (!filters.length || (Boolean(target) && filters.every((condition) => target!.fields.some((field) => field.name === condition.field))));
  const filterDomain = filters.length && ready && target ? JSON.stringify(filters.map((condition) => {
    if (condition.fromField) {
      return [condition.field, "=", String(form?.[condition.fromField] ?? "")];
    }
    const property = target.fields.find((field) => field.name === condition.field);
    const allowed = condition.in ?? [];
    if (property?.type === "boolean") {
      return [condition.field, "in", allowed.map((value) => (value === "true" ? 1 : 0))];
    }
    return [condition.field, "in", allowed];
  })) : "";
  const EntityIcon = iconOf(target?.icon, CubeIcon);
  const display = target?.display;
  const displayRef = useRef(display);
  displayRef.current = display;
  const createLabel = create && target ? `${t("New")} ${t(target.title)}…` : "";
  const createLabelRef = useRef(createLabel);
  createLabelRef.current = createLabel;
  const named = useRead<Api.RecordView>(id && !name && picked?.id !== id ? `/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(id)}` : null);
  const known = named.status === "ready" && display ? shown(plain(named.data.values?.[display])) : "";

  const loadOptions = useCallback(async (query: string) => {
    if (!ready) return { items: [], createLabel: "" };
    try {
      const [answer, described, catalog] = await Promise.all([
        request<Api.RecordPage>(
          `/v1/records/${encodeURIComponent(type)}?${new URLSearchParams({
            ...(query ? { search: query } : {}),
            limit: "50",
            ...(filterDomain ? { domain: filterDomain } : {}),
          })}`,
        ),
        displayRef.current && (!allowCreate || createLabelRef.current) ? undefined : request<Api.EntityInfo[]>("/v1/entities"),
        !allowCreate || createLabelRef.current ? undefined : request<Api.Action[]>("/v1/actions"),
      ]);
      const entity = described?.find((item) => item.type === type);
      const field = displayRef.current ?? entity?.display;
      const resolvedIcon = iconOf(entity?.icon ?? target?.icon, CubeIcon);
      const resolvedCreate = createLabelRef.current || (allowCreate && entity && canCreate(catalog, type) ? `${t("New")} ${t(entity.title)}…` : "");
      if (resolvedCreate) createLabelRef.current = resolvedCreate;
      setSearchFailed(false);
      const items = (answer.records as Record<string, unknown>[]).map((row) => ({
        id: String(row.id),
        label: shown(plain(field ? row[field] : row.id)) || String(row.id),
        icon: resolvedIcon,
      }));
      return { items, total: answer.total, createLabel: resolvedCreate };
    } catch {
      setSearchFailed(true);
      return { items: [], createLabel: createLabelRef.current };
    }
  }, [type, allowCreate, filterDomain, ready, target?.icon]);

  const selection = id
    ? {
        id,
        label: name ?? (picked?.id === id ? picked.label : known || id),
        icon: EntityIcon,
      }
    : null;

  const handleCreated = async (createdId: string) => {
    const fallbackLabel = (typeof creating === "string" && creating) || createdId;
    let createdLabel = fallbackLabel;
    try {
      const view = await request<Api.RecordView>(`/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(createdId)}`);
      const field = displayRef.current;
      if (field) createdLabel = shown(plain(view.values?.[field])) || fallbackLabel;
    } catch {
      createdLabel = fallbackLabel;
    }
    creatingModalRef.current = false;
    setPicked({ id: createdId, label: createdLabel, icon: EntityIcon });
    onNameChange?.(createdLabel);
    onChange(createdId);
    setCreating(false);
  };

  return (
    <>
      <ReferenceDropdown
        label={label}
        labelHidden={labelHidden}
        description={description}
        required={required}
        disabled={missingDependency}
        disabledMessage={missingDependency ? t("Fill in the fields this choice depends on first") : undefined}
        status={status}
        control={control}
        startIcon={EntityIcon}
        placeholder={t("Select…")}
        searchPlaceholder={t("Search all records…")}
        emptyText={missingDependency ? t("Fill in the fields this choice depends on first") : searchFailed ? t("Records could not be searched") : t("No matching records")}
        value={selection}
        createLabel={createLabel}
        loadOptions={loadOptions}
        onChange={(next) => {
          setPicked(next ?? undefined);
          onNameChange?.(next?.label ?? "");
          onChange(next?.id ?? "");
        }}
        onCreate={allowCreate ? (query) => {
          creatingModalRef.current = true;
          setCreating(query);
        } : undefined}
        onDismiss={() => {
          if (!creatingModalRef.current) onDismiss?.();
        }}
      />
      {creating !== false && create && target && (
        <CreateReference
          action={create}
          described={target}
          initialQuery={creating}
          onClose={() => {
            creatingModalRef.current = false;
            setCreating(false);
            onDismiss?.();
          }}
          onDone={(createdId) => void handleCreated(createdId)}
        />
      )}
    </>
  );
}

type OneOfInputProps = {
  title: string;
  members: Api.FieldInfo[];
  values: Record<string, unknown>;
  names?: Record<string, string | undefined>;
  status?: InputStatus;
  onChange: (name: string, id: string) => void;
};

export function OneOfInput({ title, members, values, names, status, onChange }: OneOfInputProps) {
  const [picked, setPicked] = useState<string>();
  const inputID = useId();
  const linked = members.find((member) => String(values[member.name] ?? "") !== "");
  const active = members.find((member) => member.name === picked) ?? linked ?? members[0];
  return (
    <Field label={title} inputID={inputID} isGroupLabel>
      <VStack gap={2}>
        <SegmentedControl label={title} size="sm" value={active.name} onChange={setPicked}>
          {members.map((member) => <SegmentedControlItem key={member.name} value={member.name} label={t(member.title)} />)}
        </SegmentedControl>
        <ReferenceInput
          key={active.name}
          type={String(active.ref)}
          filter={active.refWhere}
          form={values}
          id={String(values[active.name] ?? "")}
          name={names?.[active.name]}
          label={t(active.title)}
          labelHidden
          stereotypes={stereotypesOf(active)}
          status={status}
          onChange={(next) => onChange(active.name, next)}
        />
      </VStack>
    </Field>
  );
}
