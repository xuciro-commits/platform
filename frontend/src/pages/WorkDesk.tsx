import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { DropdownMenu } from "@astryxdesign/core/DropdownMenu";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Table, type TableColumn, pixel, proportional } from "@astryxdesign/core/Table";
import { Heading, Text } from "@astryxdesign/core/Text";
import { AdjustmentsHorizontalIcon, CheckIcon, InboxIcon, SquaresPlusIcon } from "@heroicons/react/24/outline";
import { type ReactNode, useMemo, useState } from "react";
import { type App, pathOf, sectionItems } from "../apps";
import { type Api, useCustomViews, useRead, useReads } from "../host";
import { dayText, t } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import { navigate } from "../router";
import { StatusValue } from "../semantic";
import { describe } from "./describe";
import { hasWorkbenchLens, workbenchHref } from "./expression/data";
import { kindOf, requiresDecision, useInbox, useInboxActions } from "./inbox";
import { newView, readView } from "./view";
import {
  ApprovalRowActions,
  RecordTodoActions,
  offers,
  pickBlocked,
  pickLead,
  summarizeRecord,
  trimSentenceEnd,
} from "./workDeskActions";

type Shortcut = { key: string; appLabel: string; shortTitle: string; title: string; href: string };
type DeskRow = {
  key: string;
  title: string;
  href?: string;
  kindLabel: string;
  statusLabel: string;
  tone: "warning" | "danger" | "info" | "neutral";
  summary: string;
  action: ReactNode;
};

const policyPattern = /(?:^|[._-\s])(?:settings?|configs?|polic(?:y|ies)|rules?)(?:$|[._-\s])/i;
const sep = " \u00b7 ";

function customListHref(listPath: string, entity: Api.EntityInfo): string {
  const cols = entity.fields.map((f) => f.name).slice(0, 8);
  const base = entity.view == null ? newView(cols) : readView(JSON.stringify(entity.view), newView(cols));
  return `${listPath}?${new URLSearchParams({ view: JSON.stringify({ ...base, layout: "workbench", version: 1 }) })}`;
}

export function WorkDesk({ apps, appId }: { apps: App[]; appId?: string }) {
  const meRead = useRead<Api.MeView>("/v1/me");
  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const catalogRead = useRead<Api.Action[]>("/v1/actions");
  const customViewsRead = useCustomViews(true);
  const inbox = useInbox("todo");
  const inboxActions = useInboxActions();
  const recordHref = useRecordHref();
  const [failure, setFailure] = useState("");

  const scopedApps = useMemo(() => (appId ? apps.filter((app) => app.id === appId) : apps), [apps, appId]);
  const entities = entitiesRead.status === "ready" ? entitiesRead.data : [];
  const catalog = catalogRead.status === "ready" ? catalogRead.data : [];
  const customViews = customViewsRead.status === "ready" ? customViewsRead.data : [];

  const appObjectTypes = useMemo(() => {
    const set = new Set<string>();
    if (!appId) return set;
    for (const app of scopedApps) {
      for (const section of app.sections) {
        for (const item of sectionItems(section)) {
          if (item.object) set.add(item.object);
        }
      }
    }
    return set;
  }, [scopedApps, appId]);

  const canWriteAppRules = useMemo(() => {
    const allowedApps = new Set<string>();
    if (meRead.status !== "ready") return allowedApps;
    const isGlobalAdmin = Boolean(meRead.data.hostAdmin) || meRead.data.apps.some((a) => a.id === "platform" || (a.id === "build" && a.role !== "user"));
    for (const app of scopedApps) {
      if (isGlobalAdmin) {
        allowedApps.add(app.id);
        continue;
      }
      const roles = meRead.data.apps.filter((a) => a.id === app.id).map((a) => a.role);
      if (roles.some((r) => r && r !== "clerk" && r !== "viewer" && r !== "guest" && r !== "member" && r !== "employee")) {
        allowedApps.add(app.id);
      }
    }
    return allowedApps;
  }, [meRead, scopedApps]);

  const { workbenches, ruleLinks } = useMemo(() => {
    const benches: Shortcut[] = [];
    const rules: Shortcut[] = [];
    const seenBench = new Set<string>();
    const seenRule = new Set<string>();
    if (!entities.length || !catalog.length) return { workbenches: benches, ruleLinks: rules };
    const byType = new Map(entities.map((e) => [e.type, e]));
    for (const app of scopedApps) {
      if (app.group !== "installed") continue;
      for (const section of app.sections) {
        for (const item of sectionItems(section)) {
          const itemHref = pathOf(app, item);
          const isRulePage = Boolean(item.settings?.length) || Boolean(item.object && policyPattern.test(`${section.id ?? ""} ${section.title} ${item.id} ${item.object}`));
          if (isRulePage && canWriteAppRules.has(app.id) && !seenRule.has(itemHref)) {
            const types = item.settings?.length ? item.settings.map((s) => s.type) : item.object ? [item.object] : [];
            const hasWritableType = types.some((tp) => catalog.some((a) => a.schema === `${tp}.edit` || a.schema === `${tp}.create`));
            if (hasWritableType) {
              seenRule.add(itemHref);
              const shortTitle = t(item.label);
              rules.push({
                key: itemHref,
                appLabel: t(app.label),
                shortTitle,
                title: appId ? shortTitle : `${t(app.label)}${sep}${shortTitle}`,
                href: itemHref,
              });
            }
          }
          if (item.kind === "canvas" && item.view && !seenBench.has(itemHref)) {
            seenBench.add(itemHref);
            const shortTitle = t(item.label);
            benches.push({
              key: itemHref,
              appLabel: t(app.label),
              shortTitle,
              title: appId ? shortTitle : `${t(app.label)}${sep}${shortTitle}`,
              href: itemHref,
            });
          }
          if (!item.object || item.kind === "report") continue;
          const entity = byType.get(item.object);
          if (!entity) continue;
          const described = describe(entity, catalog);
          const customList = customViews.find((cv) => cv.object === entity.type && cv.surfaces.includes("list"));
          if (customList) {
            const benchHref = customListHref(itemHref, entity);
            if (!seenBench.has(benchHref)) {
              seenBench.add(benchHref);
              const shortTitle = t(customList.title || item.label);
              benches.push({
                key: benchHref,
                appLabel: t(app.label),
                shortTitle,
                title: appId ? shortTitle : `${t(app.label)}${sep}${shortTitle}`,
                href: benchHref,
              });
            }
          } else if (hasWorkbenchLens(described)) {
            const benchHref = workbenchHref(itemHref, described);
            if (!seenBench.has(benchHref)) {
              seenBench.add(benchHref);
              const shortTitle = `${t(item.label)}${sep}${t("Workbench")}`;
              benches.push({
                key: benchHref,
                appLabel: t(app.label),
                shortTitle,
                title: shortTitle,
                href: benchHref,
              });
            }
          }
        }
      }
    }
    return { workbenches: benches, ruleLinks: rules };
  }, [scopedApps, entities, catalog, customViews, canWriteAppRules, appId]);

  const matchesAppType = (typeName: string, sourceApp?: string) => {
    if (!appId) return true;
    if (sourceApp === appId) return true;
    if (!typeName) return false;
    return typeName.startsWith(appId + ".") || appObjectTypes.has(typeName);
  };

  const candidateApprovalItems = useMemo(
    () => inbox.items.filter((item) => item.open && Boolean(item.task?.ref?.startsWith("work.approval/"))).slice(0, 15),
    [inbox.items],
  );
  const candidateApprovalIds = useMemo(
    () => candidateApprovalItems.map((item) => item.task!.ref!.slice("work.approval/".length)),
    [candidateApprovalItems],
  );
  const approvalReads = useReads<Api.RecordView>(
    candidateApprovalIds.map((id) => `/v1/records/work.approval/${encodeURIComponent(id)}`),
  );
  const approvalTargets = useMemo(() => {
    if (approvalReads.status !== "ready") return [] as string[];
    return approvalReads.data.map((view) =>
      typeof view.values?.target === "string" && view.values.target.includes("/") ? view.values.target : "",
    );
  }, [approvalReads]);
  const approvalTargetReads = useReads<Api.RecordView>(
    approvalTargets
      .map((target) => {
        if (!target) return "";
        const slash = target.indexOf("/");
        return `/v1/records/${encodeURIComponent(target.slice(0, slash))}/${encodeURIComponent(target.slice(slash + 1))}`;
      })
      .filter(Boolean),
  );

  const nonApprovalItems = useMemo(() => {
    return inbox.items.filter((item) => {
      if (!item.open || item.task?.ref?.startsWith("work.approval/")) return false;
      if (!appId) return true;
      const recType = item.record?.type ?? "";
      const ref = item.ref ?? "";
      const refType = ref.includes("/") ? ref.slice(0, ref.indexOf("/")) : ref;
      return matchesAppType(recType, item.sourceApp) || matchesAppType(refType, item.sourceApp);
    });
  }, [inbox.items, appId, appObjectTypes]);

  const recordTodoItems = useMemo(
    () => nonApprovalItems.filter((item) => item.kind === "record" && Boolean(item.record?.type && item.record?.id)).slice(0, 10),
    [nonApprovalItems],
  );
  const recordTodoReads = useReads<Api.RecordView>(
    recordTodoItems.map((item) => `/v1/records/${encodeURIComponent(item.record!.type)}/${encodeURIComponent(item.record!.id)}`),
  );

  const directTaskItems = useMemo(
    () => nonApprovalItems.filter((item) => item.kind === "task").slice(0, 10),
    [nonApprovalItems],
  );

  const { deskRows, matchedApprovalCount } = useMemo(() => {
    const rows: DeskRow[] = [];
    let approvalCount = 0;
    if (approvalReads.status === "ready") {
      let nonEmptyTargetIdx = 0;
      candidateApprovalItems.forEach((item, idx) => {
        const approvalId = candidateApprovalIds[idx];
        const view = approvalReads.data[idx];
        const target = approvalTargets[idx] ?? "";
        const targetView = target && approvalTargetReads.status === "ready" ? approvalTargetReads.data[nonEmptyTargetIdx++] : undefined;
        if (target && approvalTargetReads.status !== "ready") nonEmptyTargetIdx++;
        if (!approvalId || !view) return;
        const slash = target.indexOf("/");
        const targetType = slash > 0 ? target.slice(0, slash) : "";
        const targetId = slash > 0 ? target.slice(slash + 1) : "";
        if (!matchesAppType(targetType, item.sourceApp)) return;
        approvalCount++;
        const targetEntity = entities.find((e) => e.type === targetType);
        const targetDescribed = targetEntity ? describe(targetEntity, catalog) : undefined;
        const targetValues = targetView?.values ?? {};
        const title = targetDescribed && targetId ? targetDescribed.name(targetValues, targetId) : item.title;
        const summaryParts = [trimSentenceEnd(item.body ?? ""), targetDescribed ? summarizeRecord(targetDescribed, targetValues) : ""].filter(Boolean);
        rows.push({
          key: `approval:${approvalId}`,
          title,
          href: targetType && targetId ? recordHref(targetType, targetId) : undefined,
          kindLabel: targetDescribed ? t(targetDescribed.entity.title) : t("Approval"),
          statusLabel: t("Waiting for approval"),
          tone: "warning",
          summary: summaryParts.join(sep),
          action: <ApprovalRowActions approvalId={approvalId} itemTitle={item.title} view={view} catalog={catalog} onFailure={setFailure} />,
        });
      });
    } else if (!appId) {
      approvalCount = candidateApprovalItems.length;
    }
    if (recordTodoReads.status === "ready") {
      recordTodoItems.forEach((item, idx) => {
        const rec = item.record!;
        const view = recordTodoReads.data[idx];
        const entity = entities.find((e) => e.type === rec.type);
        const described = entity ? describe(entity, catalog) : undefined;
        const values = view?.values ?? {};
        const state = described ? described.state(values) : undefined;
        const tone = state?.tone === "danger" ? "danger" : state?.tone === "warning" ? "warning" : "info";
        const duePart = rec.due ? `${t("Due")}: ${rec.due.length === 10 ? dayText(rec.due) : rec.due}` : "";
        let blockedReason = "";
        if (described && view) {
          const { current, choices } = offers(described, values, view.actions);
          const lead = pickLead(described, current, choices);
          const blocked = !lead ? pickBlocked(described, current, choices) : undefined;
          if (blocked?.verdict.reason) blockedReason = trimSentenceEnd(blocked.verdict.reason);
        }
        const summary = [
          described ? summarizeRecord(described, values) : "",
          duePart,
          blockedReason,
        ].filter(Boolean).join(sep);
        rows.push({
          key: `record:${rec.type}/${rec.id}`,
          title: described ? described.name(values, rec.id) : item.title,
          href: recordHref(rec.type, rec.id),
          kindLabel: described ? t(described.entity.title) : t(rec.kind || "Record"),
          statusLabel: state ? t(state.title) : t("Follow-up"),
          tone,
          summary,
          action: described && view ? <RecordTodoActions described={described} id={rec.id} view={view} /> : null,
        });
      });
    }
    for (const item of directTaskItems) {
      const inboxHref = `/home/inbox?item=${encodeURIComponent(`${item.kind}:${item.id}`)}`;
      rows.push({
        key: `task:${item.id}`,
        title: item.title,
        href: inboxHref,
        kindLabel: kindOf(item),
        statusLabel: t("Open"),
        tone: "info",
        summary: trimSentenceEnd(item.body ?? ""),
        action:
          item.task?.state === "open" && !requiresDecision(item) ? (
            <HStack gap={1} hAlign="end" vAlign="center">
              {!item.task.assignee && (
                <Button
                  size="sm"
                  variant="ghost"
                  label={t("Take")}
                  onClick={() => void inboxActions.runTaskAction(item, "work.task.claim")}
                />
              )}
              <Button
                size="sm"
                variant="secondary"
                icon={<Icon icon={CheckIcon} size="sm" />}
                label={t("Done")}
                onClick={() => void inboxActions.runTaskAction(item, "work.task.complete")}
              />
            </HStack>
          ) : requiresDecision(item) ? (
            <Button size="sm" variant="ghost" label={t("Review")} href={inboxHref} />
          ) : null,
      });
    }
    return { deskRows: rows, matchedApprovalCount: approvalCount };
  }, [
    approvalReads,
    candidateApprovalItems,
    candidateApprovalIds,
    approvalTargets,
    approvalTargetReads,
    recordTodoReads,
    recordTodoItems,
    entities,
    catalog,
    recordHref,
    directTaskItems,
    inboxActions,
    appId,
    appObjectTypes,
  ]);

  const columns: TableColumn<DeskRow>[] = useMemo(
    () => [
      {
        key: "item",
        header: t("Item"),
        width: proportional(2, { minWidth: 200 }),
        renderCell: (row) => (
          <HStack gap={2} vAlign="center">
            {row.href ? (
              <Link href={row.href}>
                <Text weight="medium" maxLines={1}>{row.title}</Text>
              </Link>
            ) : (
              <Text weight="medium" maxLines={1}>{row.title}</Text>
            )}
            <Text type="supporting" color="secondary" maxLines={1}>{row.kindLabel}</Text>
          </HStack>
        ),
      },
      {
        key: "status",
        header: t("State"),
        width: pixel(148),
        renderCell: (row) => <StatusValue appearance="dot" tone={row.tone} label={row.statusLabel} size="sm" />,
      },
      {
        key: "summary",
        header: t("Why it needs attention"),
        width: proportional(3, { minWidth: 260 }),
        renderCell: (row) => (
          <Text type="supporting" color="secondary" maxLines={1}>
            {row.summary}
          </Text>
        ),
      },
      {
        key: "action",
        header: "",
        width: pixel(192),
        align: "end",
        renderCell: (row) => <HStack hAlign="end">{row.action}</HStack>,
      },
    ],
    [],
  );

  const totalCount = nonApprovalItems.length + matchedApprovalCount;
  if (totalCount === 0 && workbenches.length === 0 && ruleLinks.length === 0) return null;

  return (
    <Card>
      <VStack gap={deskRows.length > 0 ? 3 : 2}>
        {failure && <Banner status="error" title={t("Not done")} description={failure} />}
        <HStack gap={3} hAlign="between" vAlign="center" wrap="wrap">
          <HStack gap={2} vAlign="center" wrap="wrap">
            <Heading level={4} accessibilityLevel={2}>{t("Needs your action")}</Heading>
            {totalCount > 0 && <Badge variant="neutral" label={String(totalCount)} />}
            {totalCount === 0 && (
              <Text type="supporting" color="secondary">{t("No urgent items waiting on you right now.")}</Text>
            )}
          </HStack>
          <HStack gap={2} vAlign="center" wrap="wrap">
            {workbenches.length === 1 && (
              <Button
                size="sm"
                variant="secondary"
                icon={<Icon icon={SquaresPlusIcon} size="sm" />}
                label={appId ? t("Open workbench") : workbenches[0].title}
                href={workbenches[0].href}
              />
            )}
            {workbenches.length > 1 && (
              <DropdownMenu
                placement="below"
                alignment="end"
                items={workbenches.map((bench) => ({
                  label: bench.title,
                  onClick: () => void navigate(bench.href),
                }))}
                renderTrigger={(props) => (
                  <Button
                    {...props}
                    size="sm"
                    variant="secondary"
                    icon={<Icon icon={SquaresPlusIcon} size="sm" />}
                    label={t("Open workbench")}
                  />
                )}
              />
            )}
            {ruleLinks.length === 1 && (
              <Button
                size="sm"
                variant="ghost"
                icon={<Icon icon={AdjustmentsHorizontalIcon} size="sm" />}
                label={appId ? t("Edit rules") : `${ruleLinks[0].shortTitle}${sep}${t("Edit rules")}`}
                href={ruleLinks[0].href}
              />
            )}
            {ruleLinks.length > 1 && (
              <DropdownMenu
                placement="below"
                alignment="end"
                items={ruleLinks.map((rule) => ({
                  label: rule.title,
                  onClick: () => void navigate(rule.href),
                }))}
                renderTrigger={(props) => (
                  <Button
                    {...props}
                    size="sm"
                    variant="ghost"
                    icon={<Icon icon={AdjustmentsHorizontalIcon} size="sm" />}
                    label={t("Edit rules")}
                  />
                )}
              />
            )}
            {!appId && (
              <Button
                size="sm"
                variant="ghost"
                icon={<Icon icon={InboxIcon} size="sm" />}
                label={t("Open inbox")}
                href="/home/inbox/todo"
              />
            )}
          </HStack>
        </HStack>
        {deskRows.length > 0 && (
          <Table data={deskRows} columns={columns} idKey="key" density="compact" dividers="rows" textOverflow="truncate" hasHover />
        )}
      </VStack>
    </Card>
  );
}
