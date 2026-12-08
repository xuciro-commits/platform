import { useEffect, useState } from "react";
import { requestBlob } from "./request";
import { currentSession, type Session, useSession } from "./session";

type Resource = {
  users: number;
  controller: AbortController;
  pending: Promise<string>;
  url?: string;
};
const resources = new WeakMap<Session, Map<string, Resource>>();

function acquire(session: Session, path: string) {
  let entries = resources.get(session);
  if (!entries) {
    entries = new Map();
    resources.set(session, entries);
  }
  const owned = entries;
  let resource = owned.get(path);
  if (!resource) {
    const controller = new AbortController();
    const next: Resource = {
      users: 0,
      controller,
      pending: requestBlob(path, controller.signal).then(
        (blob) => {
          if (controller.signal.aborted || currentSession() !== session || !next.users) return "";
          next.url = URL.createObjectURL(blob);
          return next.url;
        },
        (problem) => {
          if (owned.get(path) === next) owned.delete(path);
          throw problem;
        },
      ),
    };
    owned.set(path, next);
    resource = next;
  }
  resource.users += 1;
  const leased = resource;
  return {
    resource: leased,
    pending: leased.pending,
    release: () => {
      leased.users -= 1;
      queueMicrotask(() => {
        if (leased.users || owned.get(path) !== leased) return;
        owned.delete(path);
        leased.controller.abort();
        if (leased.url) URL.revokeObjectURL(leased.url);
      });
    },
  };
}

type Settled =
  | { kind: "ready"; session: Session; path: string; url: string; resource: Resource }
  | { kind: "failed"; session: Session; path: string };

export function useBlobState(path: string | null): { url?: string; loading: boolean; failed: boolean } {
  const session = useSession();
  const [settled, setSettled] = useState<Settled>();
  useEffect(() => {
    if (!path || !session || currentSession() !== session) return;
    const lease = acquire(session, path);
    let active = true;
    void lease.pending.then(
      (url) => {
        if (active && currentSession() === session) {
          setSettled({ kind: "ready", session, path, url, resource: lease.resource });
        }
      },
      () => {
        if (active && currentSession() === session) {
          setSettled({ kind: "failed", session, path });
        }
      },
    );
    return () => {
      active = false;
      lease.release();
    };
  }, [session, path]);

  if (!session || !path) return { url: undefined, loading: false, failed: false };
  if (settled?.session === session && settled.path === path) {
    if (settled.kind === "failed") return { url: undefined, loading: false, failed: true };
    if (resources.get(session)?.get(path) === settled.resource) {
      return { url: settled.url || undefined, loading: false, failed: !settled.url };
    }
  }
  return { url: undefined, loading: true, failed: false };
}

export function useBlobUrl(path: string | null) {
  return useBlobState(path).url;
}
