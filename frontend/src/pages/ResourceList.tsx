import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import {
  type App,
  installedApps,
  pathOf,
  sectionItems,
  visibleObjectEntries,
} from "../apps";
import { type Api, type Read, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { inferPrimaryHub, readPrimaryHubMeta, resolvePrimaryHub } from "../primaryHub";
import { useRecordHome } from "../recordRoutes";
import { listPage } from "./ListEntry";
import { type ListColumn, type ListShape, ListView } from "./ListPage";
import type { Dot } from "./Transitions";

const stateDot = (state: string): Dot =>
  state === "active" || state === "published" ? "success" : state === "draft" ? "warning" : "neutral";

type AppPolicyRecord = {
  id: string;
  revision?: number;
  app: string;
  hubMode: "auto" | "object" | "off";
  hubObject?: string;
  hubLimit?: number;
};

type ModuleRow = {
  id: string;
  appId: string;
  title: string;
  source: string;
  project: string;
  state: string;
  version: number;
  updated: string;
  pageCount: number;
  hubText: string;
  hubDot?: Dot;
  liveApp?: App;
  draftHref?: string;
};

function ModuleHubInspector({
  row,
  entities,
  policy,
  saveAction,
  removeAction,
}: {
  row: ModuleRow;
  entities: Api.EntityInfo[];
  policy?: AppPolicyRecord;
  saveAction?: Api.Action;
  removeAction?: Api.Action;
}) {
  const toast = useToast();
  const liveApp = row.liveApp;
  const objectOptions = useMemo(() => {
    if (!liveApp) return [];
    const seen = new Set<string>();
    return visibleObjectEntries(liveApp).flatMap((entry) => {
      if (!entry.object || seen.has(entry.object)) return [];
      seen.add(entry.object);
      const entity = entities.find((candidate) => candidate.type === entry.object);
      const label = entity ? `${t(entity.plural || entity.title)} (${entity.type})` : `${t(entry.label)} (${entry.object})`;
      return [{ value: entry.object, label }];
    });
  }, [entities, liveApp]);

  const inferred = useMemo(() => (liveApp ? inferPrimaryHub(liveApp, entities) : undefined), [entities, liveApp]);
  const initialMode: "auto" | "object" | "off" = policy?.hubMode ?? "auto";
  const initialObject = policy?.hubObject || inferred?.entity.type || objectOptions[0]?.value || "";
  const initialLimit = String(policy?.hubLimit || 12);

  const [mode, setMode] = useState<"auto" | "object" | "off">(initialMode);
  const [hubObject, setHubObject] = useState<string>(initialObject);
  const [hubLimit, setHubLimit] = useState<string>(initialLimit);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    setMode(policy?.hubMode ?? "auto");
    setHubObject(policy?.hubObject || inferred?.entity.type || objectOptions[0]?.value || "");
    setHubLimit(String(policy?.hubLimit || 12));
    setFailure("");
  }, [row.appId, policy, inferred?.entity.type, objectOptions]);

  const canConfigure = Boolean(liveApp && liveApp.group === "installed" && saveAction);
  const invalid = mode === "object" && !hubObject;
  const dirty =
    mode !== (policy?.hubMode ?? "auto") ||
    (mode === "object" && hubObject !== (policy?.hubObject ?? "")) ||
    (mode !== "off" && Number(hubLimit) !== (policy?.hubLimit || 12));

  const savePolicy = async () => {
    if (!saveAction || busy || invalid) return;
    setBusy(true);
    setFailure("");
    try {
      const policyId = policy?.id || `app-hub-${row.appId.replace(/[^a-zA-Z0-9_-]/g, "-")}-${crypto.randomUUID().slice(0, 6)}`;
      await send(
        saveAction,
        policyId,
        {
          app: row.appId,
          hubMode: mode,
          hubObject: mode === "object" ? hubObject : "",
          hubLimit: mode === "off" ? 0 : Number(hubLimit) || 12,
        },
        policy?.revision,
      );
      reread();
      toast({ body: t("Module navigation saved and applied.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const resetPolicy = async () => {
    if (!removeAction || !policy || busy) return;
    setBusy(true);
    setFailure("");
    try {
      await send(removeAction, policy.id, {}, policy.revision ?? 0);
      reread();
      toast({ body: t("Returned to default module navigation.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <VStack gap={4}>
      <HStack gap={2} wrap="wrap">
        {liveApp && (
          <Button
            size="sm"
            variant="primary"
            label={t("Open {app}").replace("{app}", row.title)}
            href={pathOf(liveApp)}
          />
        )}
        {row.draftHref && (
          <Button size="sm" variant="secondary" label={t("Edit")} href={row.draftHref} />
        )}
      </HStack>

      {liveApp && liveApp.group === "installed" && (
        <Card padding={4}>
          <VStack gap={3}>
            <HStack hAlign="between" vAlign="center" gap={2} wrap="wrap">
              <Heading level={3}>{t("Primary sidebar hub")}</Heading>
              <Badge variant="neutral" label={policy ? t("Custom workspace rule") : t("From the installed package")} />
            </HStack>
            <Text type="supporting" color="secondary">
              {t("Surface top-level context records (such as teams, books, or workshops) directly in this module's sidebar for everyone in the workspace.")}
            </Text>
            {failure && <Banner status="error" title={t("Not saved")} description={failure} />}
            <FormLayout defaultOptionality="optional">
              <SegmentedControl
                label={t("Primary sidebar hub")}
                size="sm"
                value={mode}
                onChange={(next) => setMode(next as "auto" | "object" | "off")}
              >
                <SegmentedControlItem value="auto" label={t("Automatic")} />
                <SegmentedControlItem value="object" label={t("Object")} />
                <SegmentedControlItem value="off" label={t("Disabled")} />
              </SegmentedControl>

              {mode === "auto" && (
                <Text type="supporting" color="secondary">
                  {inferred
                    ? `${t("Automatic")}: ${t(inferred.entity.plural || inferred.entity.title)} (${inferred.entity.type})`
                    : t("No root container object detected in this module.")}
                </Text>
              )}

              {mode === "object" && (
                <Selector
                  label={t("Source object")}
                  isRequired
                  options={objectOptions}
                  value={hubObject}
                  isDisabled={!canConfigure || busy}
                  onChange={setHubObject}
                />
              )}

              {mode !== "off" && (
                <Selector
                  label={t("Sidebar limit")}
                  options={["5", "8", "12", "20"].map((val) => ({ value: val, label: val }))}
                  value={hubLimit}
                  isDisabled={!canConfigure || busy}
                  onChange={setHubLimit}
                />
              )}
            </FormLayout>
            {canConfigure && (
              <HStack gap={2} hAlign="end">
                {policy && removeAction && (
                  <Button size="sm" variant="ghost" label={t("Reset to default")} isDisabled={busy} onClick={() => void resetPolicy()} />
                )}
                <Button
                  size="sm"
                  variant="primary"
                  label={t("Save")}
                  isLoading={busy}
                  isDisabled={busy || invalid || !dirty}
                  onClick={() => void savePolicy()}
                />
              </HStack>
            )}
          </VStack>
        </Card>
      )}

      {liveApp && (
        <Card padding={4}>
          <VStack gap={3}>
            <HStack hAlign="between" vAlign="center">
              <Heading level={3}>{t("Navigation")}</Heading>
              <Badge variant="neutral" label={String(row.pageCount)} />
            </HStack>
            <VStack gap={2}>
              {liveApp.sections.map((sec, index) => {
                const items = sectionItems(sec);
                if (items.length === 0) return null;
                return (
                  <VStack key={sec.id || sec.title || index} gap={1}>
                    {sec.title && (
                      <Text type="supporting" weight="medium" color="secondary">
                        {t(sec.title)}
                      </Text>
                    )}
                    <HStack gap={1.5} wrap="wrap">
                      {items.map((entry) => (
                        <Button
                          key={entry.id}
                          size="sm"
                          variant="ghost"
                          label={t(entry.label)}
                          href={pathOf(liveApp, entry)}
                        />
                      ))}
                    </HStack>
                  </VStack>
                );
              })}
            </VStack>
          </VStack>
        </Card>
      )}
    </VStack>
  );
}

function ModulesStudio({ title, about, emptyActions }: { title: string; about: string; emptyActions?: ReactNode }) {
  const recordHref = useRecordHome();
  const directory = useRead<{ resources: Api.ResourceEntry[] }>("/v1/resources");
  const projected = useRead<Api.ApplicationView[]>("/v1/applications");
  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const catalogRead = useRead<Api.Action[]>("/v1/actions");

  const saveAction = catalogRead.status === "ready" ? catalogRead.data.find((a) => a.schema === "work.app.policy.save") : undefined;
  const removeAction = catalogRead.status === "ready" ? catalogRead.data.find((a) => a.schema === "work.app.policy.remove") : undefined;
  const policiesRead = useRead<Api.RecordPage>(saveAction ? "/v1/records/work.app.policy?limit=200" : null);

  const policiesByApp = useMemo(() => {
    const map = new Map<string, AppPolicyRecord>();
    if (policiesRead.status !== "ready") return map;
    for (const rec of policiesRead.data.records as AppPolicyRecord[]) {
      if (rec.app) map.set(rec.app, rec);
    }
    return map;
  }, [policiesRead]);

  const entities = entitiesRead.status === "ready" ? entitiesRead.data : [];
  const liveApps = useMemo(
    () => (projected.status === "ready" ? installedApps(projected.data, entities) : []),
    [entities, projected],
  );

  const read: Read<ModuleRow[]> = useMemo(() => {
    if (directory.status !== "ready") return directory;
    if (projected.status !== "ready") return projected;
    if (entitiesRead.status !== "ready") return entitiesRead;

    const appMap = new Map(liveApps.map((app) => [app.id, app]));
    const seenApps = new Set<string>();
    const rows: ModuleRow[] = [];

    const describeHub = (liveApp: App | undefined): { text: string; dot?: Dot } => {
      if (!liveApp || liveApp.group !== "installed") return { text: t("Not set") };
      const entries = visibleObjectEntries(liveApp);
      const disabledByPolicy = entries.some((entry) => {
        const entity = entities.find((e) => e.type === entry.object);
        return entity && readPrimaryHubMeta(entity.view).primaryHubMode === "off";
      });
      if (disabledByPolicy) return { text: t("Disabled"), dot: "neutral" };
      const resolved = resolvePrimaryHub(liveApp, entities);
      if (!resolved) return { text: t("Not set") };
      const suffix = resolved.source === "policy" ? t("Custom workspace rule") : t("Automatic");
      return {
        text: `${t(resolved.entity.plural || resolved.entity.title)} · ${suffix}`,
        dot: resolved.source === "policy" ? "accent" : "success",
      };
    };

    for (const resource of directory.data.resources) {
      if (resource.ref.kind !== "app" || resource.archived || resource.state === "archived") continue;
      const appId = resource.ref.name || resource.ref.app;
      seenApps.add(appId);
      const liveApp = appMap.get(appId) ?? appMap.get(resource.ref.app);
      if (liveApp) seenApps.add(liveApp.id);
      const pageCount = liveApp ? liveApp.sections.flatMap(sectionItems).length : 0;
      const hub = describeHub(liveApp);
      const source = resource.managedBy && resource.managedBy !== "platform" ? t("Package definition") : t("Workspace definition");
      const draftHref = resource.type && resource.draft && resource.canOpen ? recordHref(resource.type, resource.draft) : undefined;
      rows.push({
        id: resource.id,
        appId: liveApp?.id ?? appId,
        title: t(liveApp?.label || resource.title || appId),
        source,
        project: resource.project ? t(resource.project) : "",
        state: resource.state || "published",
        version: resource.version,
        updated: resource.changed?.at ?? "",
        pageCount,
        hubText: hub.text,
        hubDot: hub.dot,
        liveApp,
        draftHref,
      });
    }

    for (const liveApp of liveApps) {
      if (seenApps.has(liveApp.id) || liveApp.group !== "installed" || liveApp.surface === "master-data") continue;
      const hub = describeHub(liveApp);
      rows.push({
        id: `app:${liveApp.id}`,
        appId: liveApp.id,
        title: t(liveApp.label),
        source: liveApp.packageId ? t("Package definition") : t("Platform definition"),
        project: "",
        state: "active",
        version: 1,
        updated: "",
        pageCount: liveApp.sections.flatMap(sectionItems).length,
        hubText: hub.text,
        hubDot: hub.dot,
        liveApp,
      });
    }

    return { status: "ready", data: rows };
  }, [directory, entities, entitiesRead, liveApps, projected, recordHref]);

  const shape = useMemo<ListShape<ModuleRow[], ModuleRow>>(() => {
    const rows = read.status === "ready" ? read.data : [];
    const columns: ListColumn<ModuleRow>[] = [
      { key: "title", header: "Name", text: (row) => row.title },
      { key: "appId", header: "API name", width: 150, kind: "code", text: (row) => row.appId },
      { key: "hub", header: "Primary sidebar hub", width: 240, text: (row) => row.hubText, dot: (row) => row.hubDot },
      { key: "pages", header: "Pages", width: 90, kind: "number", text: (row) => String(row.pageCount), value: (row) => row.pageCount },
      { key: "source", header: "Source", width: 140, text: (row) => row.source },
      { key: "state", header: "State", width: 120, text: (row) => t(row.state), dot: (row) => stateDot(row.state) },
      { key: "updated", header: "Updated", width: 140, kind: "time", text: (row) => row.updated },
    ];
    return {
      title,
      about,
      rows: (answer) => answer,
      id: (row) => row.id,
      emptyActions,
      columns,
      groups: [
        { key: "source", label: "Source", of: (row) => row.source },
        { key: "state", label: "State", of: (row) => t(row.state) },
      ],
      detail: (selectedId) => {
        const row = rows.find((candidate) => candidate.id === selectedId);
        if (!row) return null;
        return (
          <VStack gap={3}>
            <StackItem>
              <ModuleHubInspector
                row={row}
                entities={entities}
                policy={policiesByApp.get(row.appId)}
                saveAction={saveAction}
                removeAction={removeAction}
              />
            </StackItem>
          </VStack>
        );
      },
    };
  }, [about, emptyActions, entities, policiesByApp, read, removeAction, saveAction, title]);

  return <ListView definition={shape} read={read} />;
}

export function resourceList({ kind, title, about, emptyActions }: { kind: string; title: string; about: string; emptyActions?: ReactNode }) {
  if (kind === "app") {
    return function ModulesEntry() {
      return <ModulesStudio title={title} about={about} emptyActions={emptyActions} />;
    };
  }
  return listPage<{ resources: Api.ResourceEntry[] }, Api.ResourceEntry>({
    title,
    about,
    read: "/v1/resources",
    rows: (answer) => answer.resources.filter((resource) => resource.ref.kind === kind),
    id: (resource) => resource.id,
    link: (resource, recordHref) => (resource.type && resource.draft && resource.canOpen ? recordHref(resource.type, resource.draft) : ""),
    emptyActions,
    columns: [
      { key: "title", header: "Name", text: (resource) => t(resource.title) },
      { key: "owner", header: "Owner", width: 140, text: (resource) => t(resource.ref.app) },
      { key: "project", header: "Project", width: 160, text: (resource) => t(resource.project) },
      { key: "state", header: "State", width: 120, text: (resource) => t(resource.state), dot: (resource) => stateDot(resource.state) },
      { key: "version", header: "Version", width: 90, kind: "number", text: (resource) => String(resource.version), value: (resource) => resource.version },
      { key: "changed", header: "Updated", width: 140, kind: "time", text: (resource) => resource.changed.at ?? "" },
    ],
    groups: [
      { key: "owner", label: "Owner", of: (resource) => t(resource.ref.app) },
      { key: "project", label: "Project", of: (resource) => t(resource.project) },
      { key: "state", label: "State", of: (resource) => t(resource.state) },
    ],
  });
}
