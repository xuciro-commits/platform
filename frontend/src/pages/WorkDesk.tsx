import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { DropdownMenu } from "@astryxdesign/core/DropdownMenu";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Section } from "@astryxdesign/core/Section";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Table, type TableColumn, type TablePlugin, pixel, proportional } from "@astryxdesign/core/Table";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { CheckIcon, InboxIcon, SquaresPlusIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useMemo, useState } from "react";
import { type App, pathOf, sectionItems } from "../apps";
import { type Api, reread, useCustomViews, useRead } from "../host";
import { dateText, dayText, t } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import { navigate } from "../router";
import { StatusValue } from "../semantic";
import { type Described, describe } from "./describe";
import { hasWorkbenchLens, workbenchHref } from "./expression/data";
import { type InboxItem, inboxItemKey, kindOf, requiresDecision, useInbox, useInboxActions } from "./inbox";
import { motionStyles } from "./motion";
import { QuickCompleteToggle, resolveQuickCompletion } from "./quickComplete";
import { offers, pickBlocked, pickLead } from "./recordListActions";
import { ApprovalRowActions, RecordTodoActions, trimSentenceEnd } from "./workDeskActions";

const noApps: App[] = [];
const noCatalog: Api.Action[] = [];
const todoHref = "/home/inbox/todo";
const approvalPrefix = "work.approval/";

type FocusFilter = "all" | "approvals" | "due";

const styles = stylex.create({
  clickableRow: { cursor: "pointer" },
  completedTitle: {
    opacity: 0.56,
    textDecoration: "line-through",
  },
});

function localToday() {
  const now = new Date();
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
}

function approvalOf(item: InboxItem) {
  return item.intent === "approval" && item.task?.ref?.startsWith(approvalPrefix) ? item.task.ref.slice(approvalPrefix.length) : "";
}

function itemDueDay(item: InboxItem) {
  const due = item.record?.due ?? item.task?.due;
  return due ? due.slice(0, 10) : "";
}

function itemHref(item: InboxItem) {
  return `${todoHref}?item=${encodeURIComponent(inboxItemKey(item))}`;
}

function recordPath(type: string, id: string) {
  return `/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(id)}`;
}

function useBusinessRecord(item: InboxItem) {
  const approval = approvalOf(item);
  const approvalRead = useRead<Api.RecordView>(approval ? recordPath("work.approval", approval) : null);
  const target = approvalRead.status === "ready" && typeof approvalRead.data.values?.target === "string" ? approvalRead.data.values.target : "";
  const source = item.task?.dispatch ? item.task.ref ?? "" : target;
  const slash = source.indexOf("/");
  const type = item.record?.type ?? (slash > 0 ? source.slice(0, slash) : "");
  const id = item.record?.id ?? (slash > 0 ? source.slice(slash + 1) : "");
  const read = useRead<Api.RecordView>(type && id ? recordPath(type, id) : null);
  return { type, id, read, approval, approvalRead };
}

function Subject({ item, entities }: { item: InboxItem; entities: ReadonlyMap<string, Described> }) {
  const { type, id, read, approval } = useBusinessRecord(item);
  const recordHref = useRecordHref();
  const described = entities.get(type);
  const values = read.status === "ready" ? read.data.values ?? {} : undefined;
  const href = (item.record || values) && type && id ? recordHref(type, id) : itemHref(item);
  const title = values && described ? described.name(values, id) : item.title;
  const state = !approval && values ? described?.state(values) : undefined;
  const tone = approval ? "warning" : state?.tone === "danger" || state?.tone === "warning" ? state.tone : "neutral";
  const quickSpec = !approval && values && described && read.status === "ready"
    ? resolveQuickCompletion(described, values, read.data.actions)
    : undefined;
  const revision = read.status === "ready" ? (read.data.record as { revision?: number } | undefined)?.revision : undefined;
  return (
    <HStack gap={2} vAlign="center">
      {quickSpec && id && <QuickCompleteToggle spec={quickSpec} id={id} revision={revision} />}
      <VStack gap={1}>
        <VStack xstyle={quickSpec?.done ? styles.completedTitle : undefined}>
          <Link href={href}><Text weight="medium" maxLines={2}>{title}</Text></Link>
        </VStack>
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Text type="supporting" color="secondary">{described ? t(described.entity.title) : kindOf(item)}</Text>
          {(approval || state) && <StatusValue appearance="dot" size="sm" tone={tone} label={approval ? t("Waiting for approval") : t(state!.title)} />}
        </HStack>
      </VStack>
    </HStack>
  );
}

function Why({ item, entities }: { item: InboxItem; entities: ReadonlyMap<string, Described> }) {
  const rec = item.record;
  const read = useRead<Api.RecordView>(!item.body && rec ? recordPath(rec.type, rec.id) : null);
  let summary = item.body?.trim() ?? "";
  const described = rec ? entities.get(rec.type) : undefined;
  if (!summary && described && read.status === "ready") {
    const { current, choices } = offers(described, read.data.values ?? {}, read.data.actions);
    if (!pickLead(described, current, choices)) summary = trimSentenceEnd(pickBlocked(described, current, choices)?.verdict.reason ?? "");
  }
  return summary ? <Text type="body" maxLines={3}>{summary}</Text> : null;
}

function Deadline({ item, compact }: { item: InboxItem; compact: boolean }) {
  const due = item.record?.due ?? item.task?.due;
  if (!due) return null;
  const label = due.length === 10 ? dayText(due) : dateText(due);
  return <Text type="supporting" color="secondary" hasTabularNumbers>{compact ? `${t("Due")}: ${label}` : label}</Text>;
}

function ActionCell({ item, entities, catalog, onTask, onFailure }: {
  item: InboxItem;
  entities: ReadonlyMap<string, Described>;
  catalog: Api.Action[];
  onTask: ReturnType<typeof useInboxActions>["runTaskAction"];
  onFailure: (message: string) => void;
}) {
  const { type, id, read, approval, approvalRead } = useBusinessRecord(item);
  const recordHref = useRecordHref();
  if (approval) {
    const href = read.status === "ready" && type && id ? recordHref(type, id) : itemHref(item);
    return approvalRead.status === "ready" ? (
      <ApprovalRowActions approvalId={approval} itemTitle={item.title} view={approvalRead.data} catalog={catalog} resultHref={href} onFailure={onFailure} />
    ) : approvalRead.status !== "loading" ? <Button variant="ghost" size="sm" label={t("Review")} href={itemHref(item)} /> : null;
  }
  if (item.record || item.task?.dispatch) {
    const described = entities.get(type);
    const href = recordHref(type, id);
    if (!described || read.status !== "ready") {
      return read.status === "loading" ? null : <Button variant="ghost" size="sm" label={t("Open record")} href={href} />;
    }
    return <RecordTodoActions described={described} id={id} view={read.data} resultHref={href} allowedActions={item.task?.dispatch?.actions} />;
  }
  return <TaskNext item={item} catalog={catalog} onTask={onTask} />;
}

function TaskNext({ item, catalog, onTask }: { item: InboxItem; catalog: Api.Action[]; onTask: ReturnType<typeof useInboxActions>["runTaskAction"] }) {
  const has = (schema: string) => catalog.some((action) => action.schema === schema);
  const [busy, setBusy] = useState(false);
  const run = async (schema: string) => {
    setBusy(true);
    try { await onTask(item, schema); } finally { setBusy(false); }
  };
  if (requiresDecision(item) || item.task?.withheld) return <Button size="sm" variant="ghost" label={t("Review")} href={itemHref(item)} />;
  if (item.task?.state !== "open") return null;
  if (!item.task.assignee && has("work.task.claim")) {
    return <Button size="sm" variant="secondary" label={t("Take")} isDisabled={busy} onClick={() => void run("work.task.claim")} />;
  }
  return has("work.task.complete") ? (
    <Button size="sm" variant="secondary" icon={<Icon icon={CheckIcon} size="sm" />}
      label={t("Done")} isDisabled={busy} onClick={() => void run("work.task.complete")} />
  ) : null;
}

export function WorkDesk({ apps = noApps, appId, object, hideWhenEmpty }: { apps?: App[]; appId?: string; object?: string; hideWhenEmpty?: boolean }) {
  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const catalogRead = useRead<Api.Action[]>("/v1/actions");
  const customViewsRead = useCustomViews(!object);
  const compact = useMediaQuery("(max-width: 1100px)");
  const [failure, setFailure] = useState("");
  const [focus, setFocus] = useState<FocusFilter>("all");
  const { failure: taskFailure, runTaskAction } = useInboxActions();
  const catalog = catalogRead.status === "ready" ? catalogRead.data : noCatalog;
  const entities = useMemo(() => new Map(entitiesRead.status === "ready" ? entitiesRead.data.map((e) => [e.type, describe(e, catalog)]) : []), [entitiesRead, catalog]);
  const workEntries = useMemo(() => apps.flatMap((app) => (
    app.group === "installed" && (!appId || app.id === appId)
      ? app.sections.flatMap((section) => sectionItems(section).flatMap((item) => item.object && item.kind !== "report" ? [{ app, item, type: item.object }] : []))
      : []
  )), [apps, appId]);
  const isHome = !appId && !object;
  const inbox = useInbox("todo", {
    app: appId,
    objects: object ? [object] : appId ? [...new Set(workEntries.map((entry) => entry.type))].sort() : [],
    limit: object ? 16 : appId ? 10 : 20,
  });
  const workbenches = useMemo(() => {
    if (object) return [];
    const activeTypes = new Set(inbox.items.flatMap((item) => item.record ? [item.record.type] : []));
    const customViews = customViewsRead.status === "ready" ? customViewsRead.data : [];
    const seen = new Set<string>();
    return workEntries.flatMap(({ app, item, type }) => {
      if (!appId && !activeTypes.has(type)) return [];
      const described = entities.get(type);
      if (!described || (appId && !activeTypes.has(type) && !hasWorkbenchLens(described))) return [];
      const customList = customViews.find((view) => view.object === type && view.surfaces.includes("list"));
      const path = pathOf(app, item);
      const href = customList || hasWorkbenchLens(described) ? workbenchHref(path, described, "?focus=mine") : path + "?focus=mine";
      if (seen.has(href)) return [];
      seen.add(href);
      const label = customList?.title ? t(customList.title) : `${t(item.label)} · ${t("Workbench")}`;
      return [{ href, label }];
    });
  }, [object, appId, inbox.items, customViewsRead, workEntries, entities]);
  const columns: TableColumn<InboxItem>[] = useMemo(() => {
    const subject = (item: InboxItem) => <Subject item={item} entities={entities} />;
    const why = (item: InboxItem) => <Why item={item} entities={entities} />;
    const due = (item: InboxItem) => <Deadline item={item} compact={compact} />;
    const action = (item: InboxItem) => <ActionCell item={item} entities={entities} catalog={catalog} onTask={runTaskAction} onFailure={setFailure} />;
    return compact ? [{
      key: "item", header: t("Item"), renderCell: (item) => (
        <VStack gap={1} paddingBlock={2}>
          {subject(item)}
          {why(item)}
          <HStack gap={2} vAlign="center" wrap="wrap">{due(item)}{action(item)}</HStack>
        </VStack>
      ),
    }] : [
      { key: "item", header: t("Item"), width: proportional(2, { minWidth: 200 }), renderCell: subject },
      { key: "reason", header: t("Why it needs attention"), width: proportional(3, { minWidth: 220 }), renderCell: why },
      { key: "due", header: t("Due"), width: pixel(144), align: "end", renderCell: due },
      { key: "action", header: t("Next step"), width: pixel(168), align: "end", renderCell: action },
    ];
  }, [compact, entities, catalog, runTaskAction]);
  const activation: TablePlugin<InboxItem & { key: string }> = useMemo(() => ({
    transformBodyRow: (props) => ({
      ...props,
      htmlProps: {
        ...props.htmlProps,
        onClick: (event) => {
          if (!(event.target instanceof Element) || event.target.closest("a, button, input, select, textarea, [role=menuitem]")) return;
          const link = event.currentTarget.querySelector<HTMLAnchorElement>("a[href]");
          const href = link?.getAttribute("href");
          if (href) void navigate(href);
        },
      },
      xstyle: [...props.xstyle, styles.clickableRow, motionStyles.pressableRow],
    }),
  }), []);
  const today = localToday();
  const filteredItems = useMemo(() => {
    if (!isHome || focus === "all") return inbox.items;
    if (focus === "approvals") return inbox.items.filter((item) => Boolean(approvalOf(item)) || item.intent === "approval");
    return inbox.items.filter((item) => {
      const due = itemDueDay(item);
      return Boolean(due && due <= today);
    });
  }, [inbox.items, isHome, focus, today]);
  if (!inbox.items.length && !workbenches.length && (hideWhenEmpty || appId && inbox.status === "ready")) return null;
  const rows = filteredItems.map((item) => ({ ...item, key: inboxItemKey(item) }));
  const noWork = inbox.status === "ready" && !rows.length;
  const hasProblem = inbox.status === "error" || inbox.status === "refused";
  const showMore = inbox.page.hasMore && focus === "all";
  return (
    <Section variant="transparent" padding={0}>
      <VStack gap={2} paddingBlock={2}>
        <HStack gap={2} hAlign="between" vAlign="center" wrap="wrap">
          <HStack gap={2} vAlign="center" wrap="wrap">
            <Heading level={3} accessibilityLevel={2}>{t("Needs your action")}</Heading>
            {inbox.items.length > 0 && <Badge variant="neutral" label={`${rows.length}${inbox.page.hasMore && focus === "all" ? "+" : ""}`} />}
            {isHome && inbox.items.length > 0 && (
              <SegmentedControl label={t("Needs your action")} size="sm" value={focus} onChange={(next) => setFocus(next as FocusFilter)}>
                <SegmentedControlItem value="all" label={t("All")} />
                <SegmentedControlItem value="approvals" label={t("Approvals")} />
                <SegmentedControlItem value="due" label={t("Due & overdue")} />
              </SegmentedControl>
            )}
          </HStack>
          <HStack gap={1} vAlign="center" wrap="wrap">
            {workbenches.length === 1 && (
              <Button size="sm" variant="ghost" icon={<Icon icon={SquaresPlusIcon} size="sm" />} label={workbenches[0].label} href={workbenches[0].href} />
            )}
            {workbenches.length > 1 && (
              <DropdownMenu placement="below" alignment="end" items={workbenches.map(({ label, href }) => ({ label, onClick: () => void navigate(href) }))}
                renderTrigger={(props) => <Button {...props} size="sm" variant="ghost" icon={<Icon icon={SquaresPlusIcon} size="sm" />} label={t("Open workbench")} />} />
            )}
            {isHome && (
              <>
                <Button size="sm" variant="ghost" label={t("Available work")} href="/home/inbox/available" />
                <Button size="sm" variant="ghost" icon={<Icon icon={InboxIcon} size="sm" />} label={t("Open inbox")} href={todoHref} />
              </>
            )}
          </HStack>
        </HStack>
        {(failure || taskFailure) && <Banner status="error" title={t("Not done")} description={failure || taskFailure} />}
        {hasProblem && <Banner status={inbox.status === "refused" ? "warning" : "error"} title={t("Your work could not be loaded")} description={inbox.reason}
          endContent={inbox.status === "error" && <Button variant="ghost" size="sm" label={t("Retry")} onClick={reread} />} />}
        {inbox.status === "loading" && inbox.items.length === 0 && <VStack gap={2}><Skeleton height={40} /><Skeleton height={40} /></VStack>}
        {noWork && <Text color="secondary">{t("Nothing waiting on you.")}</Text>}
        {rows.length > 0 && <Table data={rows} columns={columns} idKey="key" density="compact" dividers="grid" textOverflow="truncate" hasHover plugins={{ activation }} />}
        {showMore && <HStack hAlign="start"><Button size="sm" variant="secondary" label={t("Load more")} isDisabled={inbox.page.loading} onClick={inbox.page.loadMore} /></HStack>}
      </VStack>
    </Section>
  );
}
