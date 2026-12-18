import { Banner } from "@astryxdesign/core/Banner";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Divider } from "@astryxdesign/core/Divider";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { ArrowLeftIcon, ArrowsPointingInIcon } from "@heroicons/react/24/outline";
import { Fragment, type ReactNode, type SyntheticEvent, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { PeekContext, type PeekContextValue, type PeekTarget } from "../peekScope";
import { useRecordHref } from "../recordRoutes";
import { CodeValue, PersonLabel, StatusValue, TemporalValue } from "../semantic";
import { describe, headerStatus, statusField, withRestrictedFields } from "./describe";
import { elementHref, elementType } from "./enterprise";
import { enterable } from "./fieldRules";
import { motionStyles } from "./motion";
import { useOptions } from "./options";
import { ConnectedDownstreamSection } from "./ConnectedStream";
import { PropertyField } from "./PropertyField";
import { RecordApprovalBanner } from "./RecordApprovalBanner";
import { FieldGroup, useEditor } from "./RecordFields";
import { RecordLines } from "./RecordLines";
import { ElementExpandedBody, MemberExpandedBody } from "./ReferenceElementBody";
import { Transitions } from "./Transitions";
import { plain } from "./values";

type Stamp = { by?: string; at?: string };
type Kept = { id: string; revision: number; created?: Stamp; changed?: Stamp; archived?: boolean };

function stopDialogEvent(event: SyntheticEvent) {
  event.stopPropagation();
}

function Bullet() {
  return <Text type="supporting" color="secondary">{"・"}</Text>;
}

function RecordExpandedFields({
  described,
  detail,
  id,
  values,
  kept,
  refs,
  people,
  restricted,
  allowed,
  entities,
  catalog,
  heading,
  sections,
  options,
  parameters,
  title,
  onFailure,
}: {
  described: ReturnType<typeof describe>;
  detail: ReturnType<typeof describe>;
  id: string;
  values: Record<string, unknown>;
  kept: Kept;
  refs?: Api.RecordView["refs"];
  people?: Api.RecordView["people"];
  restricted: ReadonlySet<string>;
  allowed?: Api.RecordAction[];
  entities: Api.EntityInfo[];
  catalog: Api.Action[];
  heading: Api.FieldInfo[];
  sections: { title: string; fields: Api.FieldInfo[] }[];
  options: ReturnType<typeof useOptions>;
  parameters: Map<string, Api.Field>;
  title: string;
  onFailure: (reason: string) => void;
}) {
  const editor = useEditor(detail, id, values, kept.revision);
  const links = useRead<Api.RecordSectionView>(`/v1/records/${encodeURIComponent(described.type)}/${encodeURIComponent(id)}/sections/links`);
  const editAllowed = Boolean(detail.edit);
  const inlineSets = useMemo(
    () =>
      (described.entity.sets ?? []).flatMap((set) => {
        if (set.direction !== "inverse") return [];
        const childType = entities.find((entry) => entry.type === set.object);
        return childType && (childType.lifecycle?.states?.length ?? 0) <= 1 && !childType.ledger ? [{ set, type: childType }] : [];
      }),
    [described.entity.sets, entities],
  );
  const inlineTypes = useMemo(() => new Set(inlineSets.map((entry) => entry.type.type)), [inlineSets]);

  return (
    <VStack gap={5}>
      <HStack gap={2} vAlign="center" wrap="wrap">
        <Transitions
          described={described}
          id={id}
          values={values}
          revision={kept.revision}
          title={title}
          allowed={allowed}
          refreshing={editor.refreshing}
          onFailure={onFailure}
        />
        {heading.map((field) => {
          const value = editor.values[field.name];
          const parameter = parameters.get(field.name);
          return (
            <Fragment key={field.name}>
              <PropertyField
                field={field}
                parameter={parameter}
                described={detail.entity}
                value={value}
                form={editor.values}
                name={refs?.[field.name]?.[String(value ?? "")]}
                dot={options[field.name]?.find((option) => option.value === String(value ?? ""))?.dot}
                status={editor.status[field.name]}
                saving={editor.saving.has(field.name)}
                labelHidden
                hint={t(field.title)}
                onChange={parameter && ((next: unknown) => editor.change(parameter, next))}
                onCommit={() => editor.commit(field.name)}
              />
            </Fragment>
          );
        })}
      </HStack>
      <RecordApprovalBanner
        described={described}
        id={id}
        values={values}
        allowed={allowed}
        catalog={catalog}
        onFailure={onFailure}
      />
      <FieldGroup described={detail} editor={editor} sections={sections} direction="horizontal-labels" fold={false} refs={refs} restricted={restricted} />
      {inlineSets.map(({ set, type }) => {
        const initial = described.lifecycle?.initial ?? described.lifecycle?.states?.[0]?.name;
        const currentState = described.lifecycle ? String(values[described.lifecycle.field] ?? "") : "";
        const pastDraft = Boolean(described.lifecycle && (described.lifecycle.states?.length ?? 0) > 1 && initial && currentState && currentState !== initial);
        const canAddRows = !kept.archived && !pastDraft;
        return (
          <RecordLines
            key={set.name}
            parent={described.type}
            id={id}
            set={set}
            child={describe(type, catalog)}
            parentView={described.entity.view}
            canAddRows={canAddRows}
            canEditRows={canAddRows && editAllowed}
          />
        );
      })}
      <ConnectedDownstreamSection read={links} parentEntity={described.entity} id={id} values={values} archived={kept.archived} entities={entities} catalog={catalog} inlineTypes={inlineTypes} people={people} />
      <Divider />
      <VStack gap={2}>
        <Heading level={3} accessibilityLevel={3}>{t("Record")}</Heading>
        <MetadataList>
          <MetadataListItem label={t("Record ID")}>
            <CodeValue value={kept.id} size="xs" copyable />
          </MetadataListItem>
          {kept.created?.at && (
            <MetadataListItem label={t("Created")}>
              <HStack gap={2} vAlign="center" wrap="wrap">
                <TemporalValue value={kept.created.at} kind="datetime" mode="absolute" size="sm" surface="detail" />
                {kept.created.by && <PersonLabel id={kept.created.by} name={people?.[kept.created.by] ?? t("Unnamed member")} size="xs" />}
              </HStack>
            </MetadataListItem>
          )}
          {kept.changed?.at && (
            <MetadataListItem label={t("Updated")}>
              <HStack gap={2} vAlign="center" wrap="wrap">
                <TemporalValue value={kept.changed.at} kind="datetime" mode="absolute" size="sm" surface="detail" />
                {kept.changed.by && <PersonLabel id={kept.changed.by} name={people?.[kept.changed.by] ?? t("Unnamed member")} size="xs" />}
              </HStack>
            </MetadataListItem>
          )}
        </MetadataList>
      </VStack>
    </VStack>
  );
}

export function ReferenceDialogProvider({ children }: { children: ReactNode }) {
  const [stack, setStack] = useState<PeekTarget[]>([]);
  const [isOpen, setIsOpen] = useState(false);
  const stackRef = useRef<PeekTarget[]>([]);
  stackRef.current = stack;

  const expand = useCallback((target: PeekTarget) => {
    setStack((previous) => {
      if (!isOpen || previous.length === 0) return [target];
      const top = previous[previous.length - 1];
      if (top.type === target.type && top.id === target.id) return previous;
      return [...previous, target];
    });
    setIsOpen(true);
  }, [isOpen]);

  const collapse = useCallback(() => {
    const current = stackRef.current;
    setIsOpen(false);
    setStack([]);
    for (let index = current.length - 1; index >= 1; index -= 1) {
      current[index].onDismiss?.();
    }
    current[0]?.onCollapse?.();
  }, []);

  const dismiss = useCallback(() => {
    const current = stackRef.current;
    setIsOpen(false);
    setStack([]);
    for (const entry of current) {
      entry.onDismiss?.();
    }
  }, []);

  const goBack = useCallback(() => {
    setStack((previous) => {
      if (previous.length <= 1) return previous;
      previous[previous.length - 1]?.onDismiss?.();
      return previous.slice(0, -1);
    });
  }, []);

  const contextValue = useMemo<PeekContextValue>(() => ({ expand, collapse, dismiss }), [expand, collapse, dismiss]);
  const active = stack[stack.length - 1];

  return (
    <PeekContext.Provider value={contextValue}>
      {children}
      {active && (
        <ExpandedReferenceDialog
          target={active}
          isOpen={isOpen}
          canGoBack={stack.length > 1}
          onBack={goBack}
          onCollapse={collapse}
          onDismiss={dismiss}
        />
      )}
    </PeekContext.Provider>
  );
}

function ExpandedReferenceDialog({
  target,
  isOpen,
  canGoBack,
  onBack,
  onCollapse,
  onDismiss,
}: {
  target: PeekTarget;
  isOpen: boolean;
  canGoBack: boolean;
  onBack: () => void;
  onCollapse: () => void;
  onDismiss: () => void;
}) {
  const isElement = target.type === elementType;
  const isMember = target.type === "member";
  const isRecord = !isElement && !isMember;
  const [refusal, setRefusal] = useState("");
  const activeKey = `${target.type}:${target.id}`;
  useEffect(() => {
    setRefusal("");
  }, [activeKey]);

  const href = useRecordHref();
  const types = useRead<Api.EntityInfo[]>(isOpen && isRecord ? "/v1/entities" : null);
  const actions = useRead<Api.Action[]>(isOpen && isRecord ? "/v1/actions" : null);
  const read = useRead<Api.RecordView>(isOpen && isRecord ? `/v1/records/${encodeURIComponent(target.type)}/${encodeURIComponent(target.id)}` : null);
  const elementResolve = useRead<Api.EnterpriseQueryResult>(isOpen && isElement ? `/v1/enterprise-resolve?ids=${encodeURIComponent(target.id)}` : null);
  const modelRead = useRead<Api.EnterpriseModel>(isOpen && isMember ? "/v1/enterprise" : null);

  const entity = isRecord && types.status === "ready" ? types.data.find((candidate) => candidate.type === target.type) : undefined;
  const described = useMemo(() => (entity && actions.status === "ready" ? describe(entity, actions.data) : undefined), [entity, actions]);
  const values = useMemo(
    () => (read.status === "ready" ? Object.fromEntries(Object.entries(read.data.values ?? {}).map(([key, value]) => [key, plain(value)])) : {}),
    [read],
  );
  const kept = read.status === "ready" ? (read.data.record as Kept) : undefined;
  const refs = read.status === "ready" ? read.data.refs : undefined;
  const people = read.status === "ready" ? read.data.people : undefined;
  const restrictedFields = read.status === "ready" ? read.data.restrictedFields : undefined;
  const restricted = new Set(read.status === "ready" ? read.data.restricted : undefined);
  const editAllowed = Boolean(described?.edit) && read.status === "ready" && (read.data.actions ?? []).some((action) => action.schema === described?.edit?.schema && action.allowed);
  const detail = useMemo(() => {
    if (!described) return undefined;
    const baseDetail = restrictedFields?.length ? describe(withRestrictedFields(described.entity, restrictedFields), actions.status === "ready" ? actions.data : []) : described;
    return editAllowed ? baseDetail : { ...baseDetail, edit: undefined, editable: new Set<string>() };
  }, [actions, described, restrictedFields, editAllowed]);
  const laneField = detail ? statusField(detail) : undefined;
  const ownerField = detail?.entity.fields.find((field) => field.type === "member");
  const heading = kept ? [laneField, ownerField].flatMap((field) => field && !restricted.has(field.name) ? [field] : []) : [];
  const headed = heading.map((field) => field.name).join(",");
  const body = useMemo(() => {
    if (!detail) return undefined;
    const rest = (fields: Api.FieldInfo[]) => fields.filter((field) => !headed.split(",").includes(field.name));
    return { ...detail, aside: rest(detail.aside), sections: detail.sections.map((section) => ({ ...section, fields: rest(section.fields) })) };
  }, [detail, headed]);
  const options = useOptions(detail, laneField ? [laneField.name] : []);
  const parameters = new Map((detail?.edit?.payload ?? []).filter(enterable).map((parameter) => [parameter.name, parameter]));
  const status = described ? headerStatus(described, values, kept?.archived) : undefined;

  const elementItem = elementResolve.status === "ready" ? elementResolve.data.elements.find((entry) => entry.id === target.id) : undefined;
  const linkedPersonId = isMember && modelRead.status === "ready"
    ? (modelRead.data.elements.find((el) => el.id === target.id && !el.deleted)?.id
      ?? modelRead.data.relationships.find((rel) => rel.stereotype === "SignsInAs" && rel.source === `member:${target.id}`)?.target)
    : undefined;

  const title = isRecord
    ? (described && kept ? described.name(values, target.id) : target.name || target.id)
    : isElement
      ? (elementItem?.name || target.name || target.id)
      : (target.name || target.id);

  const fullHref = isRecord
    ? href(target.type, target.id)
    : isElement
      ? elementHref(target.id)
      : linkedPersonId
        ? elementHref(linkedPersonId)
        : undefined;

  const sections = body ? [...body.sections, ...(body.aside.length ? [{ title: "Properties", fields: body.aside }] : [])] : [];
  const typeLabel = isRecord
    ? (entity ? t(entity.title) : target.type)
    : isElement
      ? (elementItem?.kind ? t(elementItem.kind) : t("Organization element"))
      : t("Member");

  const subtitle = (
    <HStack gap={1.5} vAlign="center" wrap="wrap">
      <Text type="supporting" color="secondary">{typeLabel}</Text>
      <Bullet />
      <CodeValue value={target.id} size="xs" />
      {status && (
        <>
          <Bullet />
          <StatusValue label={t(status.title)} tone={status.tone} size="xs" appearance="pill" />
        </>
      )}
      {kept?.changed?.at && (
        <>
          <Bullet />
          <Text type="supporting" color="secondary">{t("Updated")}</Text>
          <TemporalValue value={kept.changed.at} kind="datetime" mode="auto" size="xs" surface="inline" />
        </>
      )}
    </HStack>
  );

  const loading = isRecord && isOpen && (read.status === "loading" || types.status === "loading" || actions.status === "loading");
  const failed = isRecord ? (read.status === "error" ? read.reason : types.status === "error" ? types.reason : actions.status === "error" ? actions.reason : "") : "";
  const refused = isRecord && read.status === "refused" ? read.reason : "";

  return (
    <Dialog
      isOpen={isOpen}
      onOpenChange={(next) => {
        if (!next) onDismiss();
      }}
      width={820}
      purpose="info"
      padding={0}
    >
      <VStack onClick={stopDialogEvent} onPointerDown={stopDialogEvent} onMouseUp={stopDialogEvent}>
        <Layout
          padding={4}
          header={
            <DialogHeader
              startContent={canGoBack ? (
                <IconButton
                  variant="ghost"
                  size="sm"
                  icon={<Icon icon={ArrowLeftIcon} size="sm" />}
                  label={t("Back")}
                  tooltip={t("Back")}
                  onClick={onBack}
                />
              ) : undefined}
              title={title}
              subtitle={subtitle}
              endContent={
                <HStack gap={1} vAlign="center">
                  {fullHref && (
                    <IconButton
                      variant="ghost"
                      size="sm"
                      icon={<Icon icon="externalLink" size="sm" />}
                      label={t("Open full page")}
                      tooltip={t("Open full page")}
                      href={fullHref}
                      onClick={onDismiss}
                    />
                  )}
                  <IconButton
                    variant="ghost"
                    size="sm"
                    icon={<Icon icon={ArrowsPointingInIcon} size="sm" />}
                    label={t("Collapse details")}
                    tooltip={t("Collapse details")}
                    onClick={onCollapse}
                  />
                </HStack>
              }
            />
          }
          content={
            <LayoutContent>
              <VStack key={activeKey} gap={4} xstyle={motionStyles.fadeEnter}>
                {isElement && <ElementExpandedBody id={target.id} fallbackName={target.name} />}
                {isMember && <MemberExpandedBody id={target.id} fallbackName={target.name} />}
                {isRecord && (
                  <>
                    {loading && (
                      <VStack gap={2}>
                        {[0, 1, 2, 3].map((index) => <Skeleton key={index} height={28} index={index} />)}
                      </VStack>
                    )}
                    {failed && <Banner status="error" title={t("This record could not be loaded")} description={failed || t("Reload the page to try again.")} />}
                    {refused && <EmptyState headingLevel={3} title={t("You cannot see this record")} description={refused || t("Ask an administrator of this workspace for access.")} />}
                    {refusal && <VStack xstyle={motionStyles.bannerEnter}><Banner status="error" title={t("Not done")} description={refusal} /></VStack>}
                    {kept && described && detail && body && types.status === "ready" && actions.status === "ready" && (
                      <RecordExpandedFields
                        described={described}
                        detail={detail}
                        id={target.id}
                        values={values}
                        kept={kept}
                        refs={refs}
                        people={people}
                        restricted={restricted}
                        allowed={read.status === "ready" ? read.data.actions : undefined}
                        entities={types.data}
                        catalog={actions.data}
                        heading={heading}
                        sections={sections}
                        options={options}
                        parameters={parameters}
                        title={title}
                        onFailure={setRefusal}
                      />
                    )}
                  </>
                )}
              </VStack>
            </LayoutContent>
          }
        />
      </VStack>
    </Dialog>
  );
}
