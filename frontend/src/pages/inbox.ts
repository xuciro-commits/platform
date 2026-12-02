import { useCallback, useEffect, useMemo, useState } from "react";
import { type Api, useRead, useReads, useSession } from "../host";

export type InboxItem = Api.InboxListItem & Record<string, unknown>;
export type InboxTab = "all" | "todo" | "mentions" | "notifications" | "closed";

export const inboxTabs: { value: InboxTab; label: string }[] = [
  { value: "all", label: "All" },
  { value: "todo", label: "To do" },
  { value: "mentions", label: "Mentions" },
  { value: "notifications", label: "Notifications" },
  { value: "closed", label: "Closed" },
];

const pageSize = 40;
const pagePath = (tab: InboxTab, cursor = "") => "/v1/inbox/items?" + new URLSearchParams({ tab, limit: String(pageSize), ...(cursor ? { cursor } : {}) });

export function useInboxSummary() {
  const read = useRead<Api.InboxSummary>("/v1/inbox/summary");
  return read.status === "ready" ? read.data.unread : 0;
}

export function useInbox(tab: InboxTab) {
  const session = useSession();
  const [window, setWindow] = useState<{ session: typeof session; tab: InboxTab; cursors: string[]; wanted: number }>({ session, tab, cursors: [], wanted: 0 });
  const same = window.session === session && window.tab === tab;
  const cursors = same ? window.cursors : [];
  const first = useRead<Api.InboxListPage>(pagePath(tab));
  const tails = useReads<Api.InboxListPage>(cursors.map((cursor) => pagePath(tab, cursor)));
  const [retained, setRetained] = useState<{ session: typeof session; tab: InboxTab; pages: Api.InboxListPage[]; cursors: string[] }>({ session, tab, pages: [], cursors: [] });
  useEffect(() => {
    if (!same) setWindow({ session, tab, cursors: [], wanted: 0 });
  }, [same, session, tab]);
  useEffect(() => {
    if (tails.status === "ready") setRetained({ session, tab, pages: tails.data, cursors });
  }, [tails, session, tab]);
  const candidate = tails.status === "ready" ? tails.data : retained.session === session && retained.tab === tab && tails.status === "loading" ? retained.pages.slice(0, cursors.findIndex((cursor, i) => retained.cursors[i] !== cursor) < 0 ? retained.pages.length : cursors.findIndex((cursor, i) => retained.cursors[i] !== cursor)) : [];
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
    for (const page of [first.data, ...later]) for (const item of page.items) {
      const key = item.kind + ":" + item.id;
      if (!seen.has(key)) { seen.add(key); out.push(item); }
    }
    return out;
  }, [first, later]);
  const cursor = (later.at(-1) ?? (first.status === "ready" ? first.data : undefined))?.nextCursor;
  const loading = first.status === "loading" || tails.status === "loading";
  useEffect(() => {
    if (!same || loading || tails.status !== "ready" || first.status !== "ready") return;
    if (later.length === cursors.length && (later.length >= window.wanted || !cursor)) return;
    const prefix = cursors.slice(0, later.length);
    if (cursor && prefix.length < window.wanted) prefix.push(cursor);
    if (JSON.stringify(prefix) !== JSON.stringify(cursors)) setWindow({ session, tab, cursors: prefix, wanted: window.wanted });
  }, [same, loading, tails.status, first.status, later.length, cursors, cursor, window.wanted, session, tab]);
  const loadMore = useCallback(() => {
    if (!cursor || loading) return;
    setWindow((previous) => {
      const old = previous.session === session && previous.tab === tab ? previous.cursors : [];
      return old.includes(cursor) ? previous : { session, tab, cursors: [...old, cursor], wanted: old.length + 1 };
    });
  }, [session, tab, cursor, loading]);
  const error = [first, tails].find((read) => read.status === "error" || read.status === "refused");
  const unread = first.status === "ready" ? first.data.unread : {};
  return { items, unread, status: error?.status ?? first.status, reason: error && "reason" in error ? error.reason : "", page: { hasMore: Boolean(cursor), loading, loadMore } };
}
