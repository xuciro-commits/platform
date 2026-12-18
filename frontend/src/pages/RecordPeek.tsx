import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, LayoutFooter, LayoutPanel, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Text } from "@astryxdesign/core/Text";
import { ArrowsPointingOutIcon } from "@heroicons/react/24/outline";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import type { PeekTarget } from "../peekScope";
import { useRecordHref } from "../recordRoutes";
import { CodeValue, StatusValue, TemporalValue } from "../semantic";
import { describe, headerStatus, statusField, withRestrictedFields } from "./describe";
import { motionStyles, motionTimings, usePresence } from "./motion";
import { useOptions } from "./options";
import { Collaboration, RecordActivity } from "./RecordActivity";
import { RecordFiles } from "./RecordAttachments";
import { FieldGroup, useEditor } from "./RecordFields";
import { RecordLines } from "./RecordLines";
import { Transitions } from "./Transitions";
import { useInspectorPreferences } from "./useSurfacePreferences";
import { plain } from "./values";

export type PeekSurfaceMode = "drawer" | "panel";
const inspectorWidth = 480;

type PeekDrawerProps = {
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  label: string;
  title: ReactNode;
  subtitle?: ReactNode;
  endContent?: ReactNode;
  fullHref?: string;
  hasScrim?: boolean;
  surface?: PeekSurfaceMode;
  footer?: ReactNode;
  children: ReactNode;
};

export function PeekDrawer({ isOpen, onOpenChange, label, title, subtitle, endContent, fullHref, hasScrim = true, surface = "drawer", footer, children }: PeekDrawerProps) {
  useEffect(() => {
    if (surface !== "panel" || !isOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (document.querySelector("dialog[open], [role=alertdialog]") || document.activeElement?.closest("[role=listbox], [role=menu], [aria-expanded=true]")) return;
      onOpenChange(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [surface, isOpen, onOpenChange]);

  const headerEnd = fullHref ? (
    <HStack gap={1} vAlign="center">
      {endContent}
      <IconButton
        variant="ghost"
        size="sm"
        icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />}
        label={t("Expand to full page")}
        tooltip={t("Expand to full page")}
        href={fullHref}
        onClick={() => onOpenChange(false)}
      />
    </HStack>
  ) : endContent;

  const inner = (
    <Layout
      height="fill"
      padding={surface === "panel" ? 4 : undefined}
      header={<DrawerHeader title={title} subtitle={subtitle} endContent={headerEnd} onOpenChange={onOpenChange} />}
      content={<LayoutContent>{children}</LayoutContent>}
      footer={footer ? <LayoutFooter>{footer}</LayoutFooter> : undefined}
    />
  );

  const presence = usePresence(surface === "panel" && isOpen, motionTimings.fluid);

  if (surface === "panel") {
    if (!presence.mounted) return null;
    return (
      <LayoutPanel
        width={inspectorWidth}
        hasDivider
        padding={0}
        isScrollable={false}
        role="dialog"
        label={label}
        xstyle={[motionStyles.panelTransition, !presence.visible && motionStyles.panelHidden]}
      >
        {inner}
      </LayoutPanel>
    );
  }
  return (
    <Drawer isOpen={isOpen} onOpenChange={onOpenChange} label={label} width={inspectorWidth} hasScrim={hasScrim}>
      {inner}
    </Drawer>
  );
}

type Kept = { id: string; revision: number; changed?: { at?: string }; archived?: boolean };

function Bullet() {
  return <Text type="supporting" color="secondary">{"・"}</Text>;
}

function RecordPeekBody({ described, detail, id, values, kept, refs, restricted, allowed, sections, options, title, entities, catalog, onFailure }: {
  described: ReturnType<typeof describe>;
  detail: ReturnType<typeof describe>;
  id: string;
  values: Record<string, unknown>;
  kept: Kept;
  refs?: Api.RecordView["refs"];
  restricted: ReadonlySet<string>;
  allowed?: Api.RecordAction[];
  sections: { title: string; fields: Api.FieldInfo[] }[];
  options: ReturnType<typeof useOptions>;
  title: string;
  entities: Api.EntityInfo[];
  catalog: Api.Action[];
  onFailure: (reason: string) => void;
}) {
  const editor = useEditor(detail, id, values, kept.revision);
  const inspectorPref = useInspectorPreferences({ entity: described.type });
  const [bottomTab, setBottomTab] = useState("activity");
  const sectionRoot = `/v1/records/${encodeURIComponent(described.type)}/${encodeURIComponent(id)}/sections`;
  const comments = useRead<Api.RecordSectionView>(`${sectionRoot}/comments`);
  const files = useRead<Api.RecordSectionView>(bottomTab === "files" ? `${sectionRoot}/files` : null);
  const attach = catalog.find((action) => action.schema === "files.file.attach" && action.target !== described.type);
  const detach = catalog.find((action) => action.schema === "files.file.detach" && action.target !== described.type);
  const inlineSets = useMemo(
    () =>
      (described.entity.sets ?? []).flatMap((set) => {
        if (set.direction !== "inverse") return [];
        const childEntity = entities.find((entry) => entry.type === set.object);
        const isBlockSet = childEntity?.fields.some((f) => f.name === "sectionkind" && f.type === "choice");
        return childEntity && !isBlockSet && (childEntity.lifecycle?.states?.length ?? 0) <= 1 && !childEntity.ledger
          ? [{ set, childEntity }]
          : [];
      }),
    [described.entity.sets, entities],
  );
  const editAllowed = Boolean(detail.edit);
  const initial = described.lifecycle?.initial ?? described.lifecycle?.states?.[0]?.name;
  const currentState = described.lifecycle ? String(values[described.lifecycle.field] ?? "") : "";
  const pastDraft = Boolean(described.lifecycle && (described.lifecycle.states?.length ?? 0) > 1 && initial && currentState && currentState !== initial);
  const canAddRows = !kept.archived && !pastDraft;

  return (
    <VStack gap={4}>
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
      <FieldGroup
        described={detail}
        editor={editor}
        sections={sections}
        direction="horizontal-labels"
        inspector
        inspectorPrefs={{
          hideEmpty: inspectorPref.hideEmpty,
          pinnedFields: inspectorPref.pinnedFields,
          foldedOpen: inspectorPref.foldedOpen,
          hasCustom: inspectorPref.hasCustomInspector,
          onHideEmptyChange: inspectorPref.setHideEmpty,
          onTogglePin: inspectorPref.togglePinField,
          onFoldedOpenChange: inspectorPref.setFoldedOpen,
          onReset: inspectorPref.resetInspector,
        }}
        hideSingleHeading
        fold
        refs={refs}
        options={options}
        restricted={restricted}
      />
      {inlineSets.map(({ set, childEntity }) => (
        <VStack key={set.name} gap={2}>
          <Divider />
          <RecordLines
            parent={described.type}
            id={id}
            set={set}
            child={describe(childEntity, catalog)}
            parentView={described.entity.view}
            canAddRows={canAddRows}
            canEditRows={canAddRows && editAllowed}
          />
        </VStack>
      ))}
      <Divider />
      <VStack gap={3}>
        <TabList value={bottomTab} onChange={setBottomTab} size="sm" hasDivider>
          <Tab value="activity" label={t("Activity")} />
          {Boolean(attach) && <Tab value="files" label={t("Files")} />}
        </TabList>
        {bottomTab === "activity" && (
          <VStack gap={3}>
            <Collaboration target={`${described.type}/${id}`} comments={comments} catalog={catalog} entities={entities} />
            <RecordActivity described={described} id={id} comments={comments} catalog={catalog} entities={entities} />
          </VStack>
        )}
        {bottomTab === "files" && Boolean(attach) && (
          <RecordFiles read={files} attach={attach} detach={detach} target={`${described.type}/${id}`} />
        )}
      </VStack>
    </VStack>
  );
}

export function RecordPeek({ type, id, name, isOpen, onOpenChange, hasScrim = true, surface = "drawer", label }: {
  type?: string;
  id?: string;
  name?: string;
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  hasScrim?: boolean;
  surface?: PeekSurfaceMode;
  label?: string;
}) {
  const [keptTarget, setKeptTarget] = useState<PeekTarget>();
  if (isOpen && type && id && (keptTarget?.type !== type || keptTarget?.id !== id || keptTarget?.name !== name)) {
    setKeptTarget({ type, id, name });
  }
  const active = isOpen && type && id ? { type, id, name } : keptTarget;
  const [refusal, setRefusal] = useState("");
  const activeKey = active ? `${active.type}:${active.id}` : "";
  useEffect(() => {
    setRefusal("");
  }, [activeKey]);

  const href = useRecordHref();
  const types = useRead<Api.EntityInfo[]>(isOpen && active ? "/v1/entities" : null);
  const actions = useRead<Api.Action[]>(isOpen && active ? "/v1/actions" : null);
  const read = useRead<Api.RecordView>(isOpen && active ? `/v1/records/${encodeURIComponent(active.type)}/${encodeURIComponent(active.id)}` : null);
  const entity = active && types.status === "ready" ? types.data.find((candidate) => candidate.type === active.type) : undefined;
  const described = useMemo(() => (entity && actions.status === "ready" ? describe(entity, actions.data) : undefined), [entity, actions]);
  const values = useMemo(
    () => (read.status === "ready" ? Object.fromEntries(Object.entries(read.data.values ?? {}).map(([key, value]) => [key, plain(value)])) : {}),
    [read],
  );
  const kept = read.status === "ready" ? (read.data.record as Kept) : undefined;
  const refs = read.status === "ready" ? read.data.refs : undefined;
  const restrictedFields = read.status === "ready" ? read.data.restrictedFields : undefined;
  const restricted = new Set(read.status === "ready" ? read.data.restricted : undefined);
  const editAllowed = Boolean(described?.edit) && read.status === "ready" && (read.data.actions ?? []).some((action) => action.schema === described?.edit?.schema && action.allowed);
  const detail = useMemo(() => {
    if (!described) return undefined;
    const baseDetail = restrictedFields?.length ? describe(withRestrictedFields(described.entity, restrictedFields), actions.status === "ready" ? actions.data : []) : described;
    return editAllowed ? baseDetail : { ...baseDetail, edit: undefined, editable: new Set<string>() };
  }, [actions, described, restrictedFields, editAllowed]);
  const laneField = described ? statusField(described) : undefined;
  const ownerField = described?.entity.fields.find((field) => field.type === "member");
  const topFields = kept ? [laneField, ownerField].flatMap((field) => field && !restricted.has(field.name) ? [field] : []) : [];
  const topSet = new Set(topFields.map((field) => field.name));
  const sections = useMemo(() => {
    if (!detail) return [];
    const rest = (fields: Api.FieldInfo[]) => fields.filter((field) => !topSet.has(field.name) && field.name !== detail.entity.display);
    const baseSections = detail.sections.map((section) => ({ ...section, fields: rest(section.fields) })).filter((section) => section.fields.length > 0);
    const asideRest = rest(detail.aside);
    const combined = [...baseSections, ...(asideRest.length ? [{ title: "Properties", fields: asideRest }] : [])];
    if (topFields.length === 0) return combined;
    if (combined.length === 0) return [{ title: "Details", fields: topFields }];
    return [{ title: combined[0].title, fields: [...topFields, ...combined[0].fields] }, ...combined.slice(1)];
  }, [detail, topFields.map((f) => f.name).join(",")]);
  const options = useOptions(described, laneField ? [laneField.name] : []);
  const status = described ? headerStatus(described, values, kept?.archived) : undefined;

  if (!active) return null;
  const title = described && kept ? described.name(values, active.id) : active.name || active.id;
  const fullHref = href(active.type, active.id);
  const subtitle = (
    <HStack gap={1.5} vAlign="center" wrap="wrap">
      <CodeValue value={active.id} size="xs" />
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
  const loading = isOpen && (read.status === "loading" || types.status === "loading" || actions.status === "loading");
  const failed = read.status === "error" ? read.reason : types.status === "error" ? types.reason : actions.status === "error" ? actions.reason : "";
  const refused = read.status === "refused" ? read.reason : "";

  return (
    <PeekDrawer
      isOpen={isOpen}
      onOpenChange={onOpenChange}
      label={label ?? title}
      title={title}
      subtitle={subtitle}
      fullHref={fullHref}
      hasScrim={hasScrim}
      surface={surface}
      footer={
        <HStack gap={2} hAlign="end">
          <Button label={t("Open full page")} variant="secondary" href={fullHref} onClick={() => onOpenChange(false)} />
        </HStack>
      }
    >
      <VStack gap={3}>
        {loading && (
          <VStack gap={1.5}>
            {[0, 1, 2, 3, 4].map((index) => <Skeleton key={index} height={24} index={index} />)}
          </VStack>
        )}
        {failed && <Banner status="error" title={t("This record could not be loaded")} description={failed || t("Reload the page to try again.")} />}
        {refused && <EmptyState headingLevel={3} title={t("You cannot see this record")} description={refused || t("Ask an administrator of this workspace for access.")} />}
        {refusal && <VStack xstyle={motionStyles.bannerEnter}><Banner status="error" title={t("Not done")} description={refusal} /></VStack>}
        {kept && described && detail && types.status === "ready" && actions.status === "ready" && (
          <VStack key={activeKey} gap={3} xstyle={motionStyles.fadeEnter}>
            <RecordPeekBody
              described={described}
              detail={detail}
              id={active.id}
              values={values}
              kept={kept}
              refs={refs}
              restricted={restricted}
              allowed={read.status === "ready" ? read.data.actions : undefined}
              sections={sections}
              options={options}
              title={title}
              entities={types.data}
              catalog={actions.data}
              onFailure={setRefusal}
            />
          </VStack>
        )}
      </VStack>
    </PeekDrawer>
  );
}
