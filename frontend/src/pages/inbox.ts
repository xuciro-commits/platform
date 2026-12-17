import { Button } from "@astryxdesign/core/Button";
import type { IconType } from "@astryxdesign/core/Icon";
import { useToast } from "@astryxdesign/core/Toast";
import { BellIcon, SparklesIcon } from "@heroicons/react/24/outline";
import { createElement, useCallback, useEffect, useMemo, useState } from "react";
import { type Api, reasonOf, reread, send, useRead, useReads, useSession } from "../host";
import { t } from "../i18n";
import { usePersonDirectory } from "../semantic";
import { iconOf } from "./icons";

export type InboxItem = Api.InboxListItem & Record<string, unknown>;
export type InboxTab = "all" | "todo" | "available" | "mentions" | "notifications" | "alerts" | "closed" | "routing";

export const inboxTabs: { value: InboxTab; label: string }[] = [
  { value: "all", label: "All" },
  { value: "todo", label: "To do" },
  { value: "available", label: "Available work" },
  { value: "mentions", label: "Mentions" },
  { value: "notifications", label: "Notifications" },
  { value: "alerts", label: "Alerts" },
  { value: "closed", label: "Closed" },
  { value: "routing", label: "Work routing" },
];

export type InboxIdentityValue = {
  name: string;
  app: string;
  icon?: IconType;
  person?: { id: string; name: string; avatar?: string; agent?: boolean };
};

const intentLabels: Record<string, string> = {
  question: "Question",
  approval: "Approval",
  proposal: "Batch proposal",
  access: "Access request",
  alert: "Alert",
  mention: "Mention",
  comment: "Comment",
  watched: "Watched",
  assignment: "Assignment",
  "follow-up": "Follow-up",
  "task-result": "Task result",
};

export const inboxItemKey = (item: Pick<Api.InboxListItem, "kind" | "id">) => `${item.kind}:${item.id}`;

const deliveryLabels: Record<string, string> = {
  direct: "Direct assignment",
  pool: "Team queue",
  claimed: "Taken",
  blocked: "Routing blocked",
};

export const deliveryOf = (item: InboxItem) => item.delivery ? t(deliveryLabels[item.delivery] ?? item.delivery) : "";
export const directWork = (item: InboxItem) => item.intent === "task" && item.delivery === "direct";
export const kindOf = (item: InboxItem) =>
  deliveryOf(item) || (item.task?.ref?.startsWith("read:proposal:")
    ? t("Batch proposal")
    : t(item.record?.kind ?? intentLabels[item.intent] ?? (item.kind === "task" ? "Task" : "Notification")));

export const requiresDecision = (item: InboxItem) =>
  item.intent === "question" ||
  item.intent === "approval" ||
  item.intent === "proposal" ||
  item.intent === "access" ||
  Boolean(
    item.task?.ref?.startsWith("work.question/") ||
    item.task?.ref?.startsWith("work.approval/") ||
    item.task?.ref?.startsWith("read:proposal:") ||
    item.task?.ref === "read:access-requests",
  );

export function snoozeChoices(base = new Date()): { id: string; label: string; until: string }[] {
  const later = new Date(base.getTime() + 3 * 60 * 60 * 1000);
  const tomorrow = new Date(base);
  tomorrow.setDate(tomorrow.getDate() + 1);
  tomorrow.setHours(9, 0, 0, 0);
  const nextWeek = new Date(base);
  const daysUntilMonday = ((8 - nextWeek.getDay()) % 7) || 7;
  nextWeek.setDate(nextWeek.getDate() + daysUntilMonday);
  nextWeek.setHours(9, 0, 0, 0);
  return [
    { id: "later", label: "Later today", until: later.toISOString() },
    { id: "tomorrow", label: "Tomorrow morning", until: tomorrow.toISOString() },
    { id: "next-week", label: "Next week", until: nextWeek.toISOString() },
  ];
}

const pageSize = 40;

function pagePath(tab: InboxTab, cursor: string, options: InboxOptions) {
  const { unreadOnly, query = "", app, objects = [], limit = pageSize } = options;
  const trimmed = query.trim();
  const params = new URLSearchParams({ tab, limit: String(limit) });
  if (cursor) params.set("cursor", cursor);
  if (unreadOnly) params.set("unread", "1");
  if (trimmed) params.set("q", trimmed);
  if (app) params.set("app", app);
  for (const object of objects) params.append("object", object);
  return "/v1/inbox/items?" + params;
}

export function useInboxSummaryData() {
  const read = useRead<Api.InboxSummary>("/v1/inbox/summary");
  if (read.status !== "ready") return { unread: 0, alerts: 0, muted: [] as string[], ready: false };
  return {
    unread: read.data.unread,
    alerts: read.data.alerts ?? 0,
    muted: read.data.muted ?? [],
    ready: true,
  };
}

export function useInboxSummary() {
  return useInboxSummaryData().unread;
}

export function useInboxIdentity() {
  const directory = usePersonDirectory();
  const apps = useRead<Api.AppInfo[]>("/v1/apps");
  const applications = useRead<Api.ApplicationView[]>("/v1/applications");
  return useMemo(() => {
    const appNames = new Map((apps.status === "ready" ? apps.data : []).map((app) => [app.id, app.title]));
    const views = new Map(
      (applications.status === "ready" ? applications.data : []).flatMap((app) => [
        [app.app, app] as const,
        [app.name, app] as const,
      ]),
    );
    const identities = new Map<string, InboxIdentityValue>();
    return (item: InboxItem): InboxIdentityValue => {
      const appId = item.sourceApp || item.task?.app || item.note?.app || item.from;
      const key = JSON.stringify([appId, item.actorMember, item.actorKind, item.actorName]);
      const cached = identities.get(key);
      if (cached) return cached;
      const app = appNames.get(appId) ?? t(appId);
      const person = item.actorMember ? directory.resolve(item.actorMember) : undefined;
      const view = views.get(appId);
      const identity: InboxIdentityValue =
        item.actorKind === "ai"
          ? { name: item.actorName || t("AI"), app, icon: SparklesIcon }
          : { name: person?.name ?? app, app, person, icon: view?.icon ? iconOf(view.icon, BellIcon) : !view ? BellIcon : undefined };
      identities.set(key, identity);
      return identity;
    };
  }, [directory, apps, applications]);
}

export type InboxOptions = {
  unreadOnly?: boolean;
  query?: string;
  app?: string;
  objects?: string[];
  limit?: number;
};

export function useInbox(tab: InboxTab, options: InboxOptions = {}) {
  const scopeKey = pagePath(tab, "", options);
  const session = useSession();
  const [windowState, setWindowState] = useState<{ session: typeof session; scope: string; cursors: string[]; wanted: number }>({
    session,
    scope: scopeKey,
    cursors: [],
    wanted: 0,
  });
  const same = windowState.session === session && windowState.scope === scopeKey;
  const cursors = same ? windowState.cursors : [];
  const first = useRead<Api.InboxListPage>(scopeKey);
  const tails = useReads<Api.InboxListPage>(cursors.map((cursor) => pagePath(tab, cursor, options)));
  const [retained, setRetained] = useState<{ session: typeof session; scope: string; pages: Api.InboxListPage[]; cursors: string[] }>({
    session,
    scope: scopeKey,
    pages: [],
    cursors: [],
  });
  useEffect(() => {
    if (!same) setWindowState({ session, scope: scopeKey, cursors: [], wanted: 0 });
  }, [same, session, scopeKey]);
  useEffect(() => {
    if (tails.status === "ready") setRetained({ session, scope: scopeKey, pages: tails.data, cursors });
  }, [tails, session, scopeKey, cursors]);
  const mismatchIndex = cursors.findIndex((cursor, i) => retained.cursors[i] !== cursor);
  const candidate =
    tails.status === "ready"
      ? tails.data
      : retained.session === session && retained.scope === scopeKey && tails.status === "loading"
        ? retained.pages.slice(0, mismatchIndex < 0 ? retained.pages.length : mismatchIndex)
        : [];
  const later = useMemo(() => {
    const valid: Api.InboxListPage[] = [];
    let expected = first.status === "ready" ? first.data.nextCursor : undefined;
    for (let i = 0; i < candidate.length && expected && cursors[i] === expected; i++) {
      valid.push(candidate[i]);
      expected = candidate[i].nextCursor;
    }
    return valid;
  }, [first, candidate, cursors]);
  const items = useMemo(() => {
    if (first.status !== "ready") return [];
    const seen = new Set<string>();
    const out: InboxItem[] = [];
    for (const page of [first.data, ...later]) {
      for (const item of page.items) {
        const key = inboxItemKey(item);
        if (!seen.has(key)) {
          seen.add(key);
          out.push(item);
        }
      }
    }
    return out;
  }, [first, later]);
  const cursor = (later.at(-1) ?? (first.status === "ready" ? first.data : undefined))?.nextCursor;
  const loading = first.status === "loading" || tails.status === "loading";
  useEffect(() => {
    if (!same || loading || tails.status !== "ready" || first.status !== "ready") return;
    if (later.length === cursors.length && (later.length >= windowState.wanted || !cursor)) return;
    const prefix = cursors.slice(0, later.length);
    if (cursor && prefix.length < windowState.wanted) prefix.push(cursor);
    if (JSON.stringify(prefix) !== JSON.stringify(cursors)) {
      setWindowState({ session, scope: scopeKey, cursors: prefix, wanted: windowState.wanted });
    }
  }, [same, loading, tails.status, first.status, later.length, cursors, cursor, windowState.wanted, session, scopeKey]);
  const loadMore = useCallback(() => {
    if (!cursor || loading) return;
    setWindowState((previous) => {
      const old = previous.session === session && previous.scope === scopeKey ? previous.cursors : [];
      return old.includes(cursor) ? previous : { session, scope: scopeKey, cursors: [...old, cursor], wanted: old.length + 1 };
    });
  }, [session, scopeKey, cursor, loading]);
  const error = [first, tails].find((read) => read.status === "error" || read.status === "refused");
  const unread = first.status === "ready" ? first.data.unread : {};
  return {
    items,
    unread,
    status: error?.status ?? first.status,
    reason: error && "reason" in error ? error.reason : "",
    page: { hasMore: Boolean(cursor), loading, loadMore },
  };
}

export function useInboxActions() {
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const me = useRead<Api.MeView>("/v1/me");
  const toast = useToast();
  const [failure, setFailure] = useState("");
  const principalId = me.status === "ready" ? me.data.principalId : "";
  const findAction = useCallback(
    (schema: string) => (catalog.status === "ready" ? catalog.data.find((candidate) => candidate.schema === schema) : undefined),
    [catalog],
  );
  const triageAction = findAction("work.inbox.triage");

  const undoControl = useCallback(
    (performUndo: (dismiss: () => void) => Promise<void>, getDismiss: () => () => void) =>
      createElement(Button, {
        label: t("Undo"),
        variant: "ghost",
        onClick: async () => {
          const close = getDismiss();
          close();
          try {
            await performUndo(close);
            reread();
          } catch (problem) {
            toast({ body: reasonOf(problem), type: "error" });
          }
        },
      }),
    [toast],
  );

  const submitTriage = useCallback(
    async (payload: Record<string, unknown>, undoPayload?: Record<string, unknown>, message?: string) => {
      if (!triageAction || !principalId) return;
      setFailure("");
      try {
        await send(triageAction, principalId, payload);
        reread();
        if (message) {
          if (undoPayload) {
            let dismiss = () => undefined as void;
            dismiss = toast({
              body: message,
              endContent: undoControl(
                async () => {
                  await send(triageAction, principalId, undoPayload);
                },
                () => dismiss,
              ),
            });
          } else {
            toast({ body: message });
          }
        }
      } catch (problem) {
        setFailure(reasonOf(problem));
      }
    },
    [triageAction, principalId, toast, undoControl],
  );

  const setUnread = useCallback(
    async (item: InboxItem, unread: boolean, silent = false) => {
      setFailure("");
      try {
        if (!unread && item.note && !item.note.read) {
          const readAction = findAction("platform.notification.read");
          if (readAction) await send(readAction, item.note.id, {});
        }
        if (triageAction && principalId) {
          const key = inboxItemKey(item);
          await send(triageAction, principalId, { item: key, unread });
        }
        reread();
        if (!silent) {
          const label = unread ? t("Marked as unread") : t("Marked as read");
          const key = inboxItemKey(item);
          if (triageAction && principalId) {
            let dismiss = () => undefined as void;
            dismiss = toast({
              body: `${label}: “${item.title}”`,
              endContent: undoControl(
                async () => {
                  await send(triageAction, principalId, { item: key, unread: !unread });
                },
                () => dismiss,
              ),
            });
          } else {
            toast({ body: `${label}: “${item.title}”` });
          }
        }
      } catch (problem) {
        setFailure(reasonOf(problem));
      }
    },
    [findAction, triageAction, principalId, toast, undoControl],
  );

  const setArchived = useCallback(
    async (item: InboxItem, archived: boolean) => {
      if (archived && item.note && !item.note.read) {
        const readAction = findAction("platform.notification.read");
        if (readAction) {
          try {
            await send(readAction, item.note.id, {});
          } catch {
            return;
          }
        }
      }
      const key = inboxItemKey(item);
      const label = archived ? t("Archived") : t("Restored");
      await submitTriage({ item: key, archived }, { item: key, archived: !archived }, `${label}: “${item.title}”`);
    },
    [findAction, submitTriage],
  );

  const setSnooze = useCallback(
    async (item: InboxItem, snoozeUntil: string, choiceLabel?: string) => {
      const key = inboxItemKey(item);
      const previous = item.snoozedUntil ?? "";
      const message = snoozeUntil
        ? `${t("Snoozed")}${choiceLabel ? " · " + t(choiceLabel) : ""}: “${item.title}”`
        : `${t("Unsnoozed")}: “${item.title}”`;
      await submitTriage({ item: key, snoozeUntil }, { item: key, snoozeUntil: previous }, message);
    },
    [submitTriage],
  );

  const markAllRead = useCallback(async () => {
    await submitTriage({ markAllRead: true }, undefined, t("All notifications marked as read."));
  }, [submitTriage]);

  const archiveAllRead = useCallback(async () => {
    await submitTriage({ archiveRead: true }, undefined, t("Read notifications archived."));
  }, [submitTriage]);

  const setMuted = useCallback(
    async (muted: string[]) => {
      await submitTriage({ muted });
    },
    [submitTriage],
  );

  const takeAction = findAction("work.inbox.take");
  const [taking, setTaking] = useState(false);
  const takeWork = useCallback(async (item?: InboxItem) => {
    if (!takeAction || !principalId || taking || (item && !item.task?.changed.change)) return false;
    setTaking(true);
    setFailure("");
    try {
      await send(takeAction, principalId, item?.task ? { task: item.task.id, observed: item.task.changed.change } : {});
      reread();
      toast({ body: t("Moved to your to-do list.") });
      return true;
    } catch (problem) {
      reread();
      setFailure(reasonOf(problem));
      return false;
    } finally {
      setTaking(false);
    }
  }, [takeAction, principalId, taking, toast]);

  const runTaskAction = useCallback(
    async (item: InboxItem, schema: string, payload: Record<string, unknown> = {}) => {
      const action = findAction(schema);
      const target = item.task;
      if (!action || !target) return;
      setFailure("");
      try {
        const kept = await send(action, target.id, payload, target.revision);
        reread();
        const reverseSchema =
          action.reverse ||
          (schema === "work.task.complete" ? "work.task.reopen" : schema === "work.task.reopen" ? "work.task.complete" : undefined);
        const back = reverseSchema ? findAction(reverseSchema) : undefined;
        const label = schema === "work.task.reopen" ? t("Reopened") : t("Done");
        if (back && Object.keys(payload).length === 0) {
          let dismiss = () => undefined as void;
          dismiss = toast({
            body: `${label}: “${item.title}”`,
            endContent: undoControl(
              async () => {
                await send(back, target.id, {}, kept.revision);
              },
              () => dismiss,
            ),
          });
        } else {
          toast({ body: `${label}: “${item.title}”` });
        }
      } catch (problem) {
        setFailure(reasonOf(problem));
      }
    },
    [findAction, toast, undoControl],
  );

  return {
    failure,
    taking,
    takeWork,
    canTake: Boolean(takeAction && principalId),
    canTriage: Boolean(triageAction && principalId),
    canReopenTask: Boolean(findAction("work.task.reopen")),
    setUnread,
    setArchived,
    setSnooze,
    markAllRead,
    archiveAllRead,
    setMuted,
    runTaskAction,
  };
}
