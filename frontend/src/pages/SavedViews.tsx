import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Banner } from "@astryxdesign/core/Banner";
import { BottomSheet } from "@astryxdesign/core/BottomSheet";
import { Button } from "@astryxdesign/core/Button";
import { CheckboxInput } from "@astryxdesign/core/CheckboxInput";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import type { PowerSearchFilter } from "@astryxdesign/core/PowerSearch";
import { Section } from "@astryxdesign/core/Section";
import { Selector } from "@astryxdesign/core/Selector";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { Token } from "@astryxdesign/core/Token";
import { BookmarkIcon, BookmarkSquareIcon, PencilIcon, XMarkIcon } from "@heroicons/react/24/outline";
import { BookmarkIcon as BookmarkSolidIcon } from "@heroicons/react/24/solid";
import * as stylex from "@stylexjs/stylex";
import { type ReactNode, useState } from "react";
import { type Api, reread, useRead, reasonOf, send } from "../host";
import { t } from "../i18n";
import { navigate, usePath, useSearch } from "../router";
import { chipChrome } from "./ListFilters";
import { readView, sameView, type ViewState } from "./view";

type Preference = { revision: number; pinned?: string[]; default?: string };
type Scope = "self" | "project" | "tenant";
type Draft = { title: string; scope: Scope; project: string; pinned: boolean; preferred: boolean };
type Work = { (): Promise<void> };

const styles = stylex.create({
  label: { flexShrink: 0 },
  slot: { flexShrink: 1, minWidth: 0 },
  scroller: { overflowX: "auto", overflowY: "hidden", overscrollBehaviorInline: "contain", scrollbarWidth: "none" },
  chip: { flexShrink: 0 },
  tokens: { flexWrap: "wrap", rowGap: 4 },
  token: { minWidth: 0, maxWidth: "100%" },
});

type SavedViewsProps = {
  entity: string;
  view: ViewState;
  fallback: ViewState;
  columnCount: number;
  filterLabel: (filter: PowerSearchFilter) => string;
  compact: boolean;
  activeSavedId?: string;
};

export function useSavedViews({ entity, view, fallback, columnCount, filterLabel, compact, activeSavedId }: SavedViewsProps) {
  const path = usePath();
  const search = useSearch();
  const selected = new URLSearchParams(search).get("saved") || activeSavedId || "";
  const [creating, setCreating] = useState<string | null>(null);
  const [editing, setEditing] = useState<Draft | null>(null);
  const [removing, setRemoving] = useState(false);
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);
  const [prefOverride, setPrefOverride] = useState<{ baseRevision: number; view: string; pinned: boolean; preferred: boolean } | null>(null);
  const catalog = useRead<Api.Action[]>(entity ? "/v1/actions" : null);
  const views = useRead<Api.SavedView[]>(entity ? "/v1/views" : null);
  const me = useRead<Api.MeView>(entity ? "/v1/me" : null);
  const projects = useRead<Api.RecordPage>(editing?.scope === "project" ? "/v1/records/build.app?limit=200" : null);
  const principal = me.status === "ready" ? me.data.principalId : "";
  const preferenceId = principal && entity ? `${principal}@${entity}` : "";
  const preferenceQuery = new URLSearchParams({ domain: JSON.stringify([["id", "=", preferenceId]]), limit: "1" });
  const preference = useRead<Api.RecordPage>(preferenceId ? `/v1/records/work.viewpreference?${preferenceQuery}` : null);
  const pref = preference.status === "ready" ? preference.data.records[0] as Preference | undefined : undefined;
  const activeOverride = prefOverride && (pref?.revision ?? 0) <= prefOverride.baseRevision ? prefOverride : null;
  const isPinned = (viewId: string) => activeOverride?.view === viewId ? activeOverride.pinned : Boolean(pref?.pinned?.includes(viewId));
  const isPreferred = (viewId: string) => activeOverride?.view === viewId ? activeOverride.preferred : pref?.default === viewId;
  const visible = views.status === "ready" ? views.data.filter((candidate) => candidate.entity === entity && !candidate.archived && (!candidate.id.startsWith("smart:") || candidate.owner === principal)) : [];
  const ordered = [...visible].sort((left, right) => Number(isPinned(right.id)) - Number(isPinned(left.id)));
  const current = ordered.find((candidate) => candidate.id === selected);
  const owned = current?.owner === principal;
  const actions = catalog.status === "ready" ? catalog.data : [];
  const action = (schema: string) => actions.find((candidate) => candidate.schema === schema);
  const saveAction = action("work.view.save");
  const removeAction = action("work.view.remove");
  const shareAction = action("work.view.share");
  const preferenceAction = action("work.viewpreference.set");
  const changed = current ? !sameView(readView(current.state, fallback), view) : false;

  const go = (next: URLSearchParams, state?: unknown) => navigate(path + (next.size ? "?" + next : ""), state);
  const apply = (candidate: Api.SavedView | null) => {
    const next = new URLSearchParams(search);
    if (candidate) {
      next.set("view", JSON.stringify(readView(candidate.state, fallback)));
      next.set("saved", candidate.id);
      go(next, null);
    } else {
      next.delete("view");
      next.delete("saved");
      go(next, { explicitAll: true });
    }
  };
  const attempt = async (work: Work) => {
    setBusy(true);
    setFailure("");
    try {
      await work();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };
  const create = (title: string) =>
    attempt(async () => {
      if (!saveAction) return;
      const id = `VIEW-${crypto.randomUUID()}`;
      await send(saveAction, id, { title: title.trim(), entity, state: JSON.stringify(view) }, 0);
      setCreating(null);
      reread();
      const next = new URLSearchParams(search);
      next.set("saved", id);
      go(next);
    });
  const edit = () => {
    if (!current) return;
    setFailure("");
    setEditing({
      title: current.title,
      scope: (current.share as Scope | undefined) ?? "self",
      project: current.project ?? "",
      pinned: isPinned(current.id),
      preferred: isPreferred(current.id),
    });
  };
  const saveEdit = (draft: Draft, state?: string) =>
    attempt(async () => {
      if (!current) return;
      if (owned && saveAction && (draft.title.trim() !== current.title || state)) {
        await send(saveAction, current.id, { title: draft.title.trim(), entity, state: state ?? current.state }, current.revision);
      }
      if (owned && shareAction && (draft.scope !== ((current.share as Scope | undefined) ?? "self") || draft.project !== (current.project ?? ""))) {
        await send(shareAction, current.id, { scope: draft.scope, project: draft.scope === "project" ? draft.project : "" }, current.revision + (draft.title.trim() !== current.title || state ? 1 : 0));
      }
      if (preferenceAction && preferenceId) {
        const pinned = isPinned(current.id);
        const preferred = isPreferred(current.id);
        if (draft.pinned !== pinned || draft.preferred !== preferred) {
          const baseRevision = pref?.revision ?? 0;
          await send(
            preferenceAction,
            preferenceId,
            {
              view: current.id,
              ...(draft.pinned !== pinned ? { pinned: draft.pinned } : {}),
              ...(draft.preferred !== preferred ? { default: draft.preferred } : {}),
            },
            baseRevision,
          );
          setPrefOverride({ baseRevision, view: current.id, pinned: draft.pinned, preferred: draft.preferred });
        }
      }
      setEditing(null);
      reread();
    });
  const remove = () =>
    attempt(async () => {
      if (!removeAction || !current) return;
      await send(removeAction, current.id, {}, current.revision);
      setRemoving(false);
      setEditing(null);
      reread();
      apply(null);
    });

  const summary = (state: ViewState) => (
    <MetadataList columns="single" label={{ position: "start", width: 104 }}>
      <MetadataListItem label={t("Filters")}>
        {state.filters.length === 0 && !state.search ? (
          <Text type="body">{t("None")}</Text>
        ) : (
          <HStack gap={1} xstyle={styles.tokens}>
            {state.search && <Token label={`“${state.search}”`} size="sm" xstyle={styles.token} />}
            {state.filters.map((filter, index) => (
              <Token key={index} label={filterLabel(filter)} size="sm" xstyle={styles.token} />
            ))}
          </HStack>
        )}
      </MetadataListItem>
      <MetadataListItem label={t("Columns")}>
        <Text type="body">{`${state.columns.length} / ${columnCount}`}</Text>
      </MetadataListItem>
      <MetadataListItem label={t("Density")}>
        <Text type="body">{t(state.density === "compact" ? "Compact" : state.density === "spacious" ? "Spacious" : "Balanced")}</Text>
      </MetadataListItem>
      <MetadataListItem label={t("Layout")}>
        <Text type="body">{t(state.layout === "smart" ? "Smart" : state.layout === "board" ? "Board" : "Table")}</Text>
      </MetadataListItem>
    </MetadataList>
  );

  const bar = (
    <HStack gap={2} vAlign="center" wrap="nowrap" minHeight={32}>
      <Text type="label" xstyle={styles.label}>
        {t("Saved views")}:
      </Text>
      <StackItem xstyle={styles.slot}>
        <HStack gap={2} vAlign="center" wrap="nowrap" xstyle={styles.scroller}>
          <ToggleButton
            label={t("All")}
            size="sm"
            isPressed={!current}
            xstyle={[styles.chip, chipChrome.chrome, current ? chipChrome.empty : undefined, current && chipChrome.surface]}
            onPressedChange={() => apply(null)}
          />
          {ordered.map((candidate) => {
            const pressed = candidate.id === selected;
            return (
              <ToggleButton
                key={candidate.id}
                label={candidate.title}
                size="sm"
                isPressed={pressed}
                icon={<Icon icon={BookmarkIcon} size="sm" />}
                xstyle={[styles.chip, chipChrome.chrome, !pressed && chipChrome.empty, !pressed && chipChrome.surface]}
                onPressedChange={(next) => apply(next ? candidate : null)}
              />
            );
          })}
          {current && <IconButton label={t("Edit saved view")} tooltip={t("Edit saved view")} variant="ghost" size="sm" icon={<Icon icon={PencilIcon} size="sm" />} xstyle={styles.chip} onClick={edit} />}
        </HStack>
      </StackItem>
    </HStack>
  );

  const createButton = (
    <IconButton label={t("Create saved view")} tooltip={t("Create saved view")} variant="ghost" size="sm" isDisabled={!saveAction} icon={<Icon icon={BookmarkSquareIcon} size="sm" />} onClick={() => { setFailure(""); setCreating(""); }} />
  );

  const unsaved = current && changed && (
    <VStack gap={1}>
      <HStack gap={2} vAlign="center" wrap="wrap">
        <Text type="supporting" color="secondary">{t("Unsaved view changes")}</Text>
        {saveAction && (
          <Button label={owned ? t("Save") : t("Create saved view")} variant="secondary" size="sm" isDisabled={busy}
            onClick={() => {
              if (!owned) { setFailure(""); setCreating(""); return; }
              void attempt(async () => {
                await send(saveAction, current.id, { title: current.title, entity, state: JSON.stringify(view) }, current.revision);
              });
            }} />
        )}
        <Button label={t("Reset view")} variant="ghost" size="sm" isDisabled={busy} onClick={() => { setFailure(""); apply(current); }} />
      </HStack>
      {failure && creating === null && editing === null && <Banner title={t("Not saved")} description={failure} status="error" />}
    </VStack>
  );

  const dialogs = (
    <>
      {creating != null && <Adaptive isOpen onOpenChange={(open) => !open && setCreating(null)} title={t("Create saved view")} subtitle={t("Captures the filters and the table as they are now.")} compact={compact}>
        {failure && <Banner status="error" title={t("Not saved")} description={failure} />}
        <TextInput label={t("View name")} value={creating ?? ""} onChange={setCreating} hasAutoFocus />
        <VStack gap={1}>
          <Text type="label">{t("This view saves")}</Text>
          {summary(view)}
        </VStack>
        <HStack hAlign="end">
          <Button label={t("Create")} variant="primary" isDisabled={busy || !(creating ?? "").trim()} onClick={() => create(creating ?? "")} />
        </HStack>
      </Adaptive>}
      {editing && <Adaptive isOpen onOpenChange={(open) => !open && setEditing(null)} title={t("Edit saved view")} subtitle={current?.title ?? ""} compact={compact}>
        {failure && <Banner status="error" title={t("Not saved")} description={failure} />}
        {editing && current && (
          <>
            <TextInput label={t("View name")} value={editing.title} isDisabled={!owned} onChange={(title) => setEditing({ ...editing, title })} />
            {owned && (
              <Selector
                label={t("Who can read this view")}
                value={editing.scope}
                onChange={(scope) => setEditing({ ...editing, scope: scope as Scope })}
                options={[
                  { value: "self", label: t("Only me") },
                  { value: "project", label: t("Project") },
                  { value: "tenant", label: t("Everyone in this workspace") },
                ]}
              />
            )}
            {owned && editing.scope === "project" && (
              <Selector
                label={t("Project")}
                value={editing.project}
                onChange={(project) => setEditing({ ...editing, project })}
                options={projects.status === "ready" ? (projects.data.records as { id: string; title: string }[]).map((entry) => ({ value: entry.id, label: entry.title })) : []}
              />
            )}
            <CheckboxInput label={t("Pin to the top")} value={editing.pinned} onChange={(pinned) => setEditing({ ...editing, pinned })} />
            <CheckboxInput label={t("Open this view by default")} value={editing.preferred} onChange={(preferred) => setEditing({ ...editing, preferred })} />
            <VStack gap={1}>
              <Text type="label">{t("This view saves")}</Text>
              {summary(readView(current.state, fallback))}
            </VStack>
            <HStack gap={2} vAlign="center" wrap="wrap">
              {owned && <Button label={t("Remove view")} variant="destructive" isDisabled={busy || !removeAction} onClick={() => setRemoving(true)} />}
              <StackItem size="fill">
                <HStack gap={2} hAlign="end">
                  {owned && changed && <Button label={t("Save the current table into it")} variant="secondary" isDisabled={busy || !editing.title.trim()} onClick={() => saveEdit(editing, JSON.stringify(view))} />}
                  <Button label={t("Save")} variant="primary" isDisabled={busy || !editing.title.trim() || (editing.scope === "project" && !editing.project)} onClick={() => saveEdit(editing)} />
                </HStack>
              </StackItem>
            </HStack>
          </>
        )}
      </Adaptive>}
      {removing && current && (
        <AlertDialog
          isOpen
          title={`${t("Remove view")} “${current.title}”?`}
          description={t("The saved definition is archived. Its records and permissions do not change.")}
          actionLabel={t("Remove view")}
          actionVariant="destructive"
          isActionLoading={busy}
          onOpenChange={(open) => !open && setRemoving(false)}
          onAction={remove}
        />
      )}
    </>
  );

  return { bar, unsaved, createButton, dialogs, toggleIcons: { off: BookmarkIcon, on: BookmarkSolidIcon } };
}

function Adaptive({ isOpen, onOpenChange, title, subtitle, compact, children }: { isOpen: boolean; onOpenChange: (open: boolean) => void; title: string; subtitle: string; compact: boolean; children: ReactNode }) {
  if (compact) {
    return (
      <BottomSheet isOpen={isOpen} onOpenChange={onOpenChange} label={title} purpose="form" height="tall">
        <Section variant="transparent" padding={4} paddingBlockStart={0}>
          <VStack gap={4}>
            <HStack gap={2}>
              <StackItem size="fill">
                <VStack gap={1}>
                  <Heading level={3}>{title}</Heading>
                  <Text type="supporting" color="secondary">
                    {subtitle}
                  </Text>
                </VStack>
              </StackItem>
              <IconButton label={t("Close")} variant="ghost" size="sm" icon={<Icon icon={XMarkIcon} size="sm" />} onClick={() => onOpenChange(false)} />
            </HStack>
            {children}
          </VStack>
        </Section>
      </BottomSheet>
    );
  }
  return (
    <Dialog isOpen={isOpen} onOpenChange={onOpenChange} purpose="form" width={440} padding={0}>
      <DialogHeader title={title} subtitle={subtitle} onOpenChange={onOpenChange} />
      <Section variant="transparent" padding={4}>
        <VStack gap={4}>{children}</VStack>
      </Section>
    </Dialog>
  );
}
