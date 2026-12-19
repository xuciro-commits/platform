import { useEffect } from "react";
import { changedScopes } from "./read";
import { readSseFrames } from "./sse";
import { currentSession, endSessionIfCurrent, useSession } from "./session";

type ChangePayload = { seq?: number; types?: string[]; scopes?: string[] };

function parseChange(data: string): { types?: string[]; scopes?: string[] } {
  if (!data.startsWith("{")) return {};
  try {
    const parsed = JSON.parse(data) as ChangePayload;
    return {
      types: Array.isArray(parsed.types) && parsed.types.length > 0 ? parsed.types : undefined,
      scopes: Array.isArray(parsed.scopes) && parsed.scopes.length > 0 ? parsed.scopes : undefined,
    };
  } catch {
    return {};
  }
}

export function useLiveChanges() {
  const session = useSession();
  const token = session?.token;
  const tenant = session?.tenant;

  useEffect(() => {
    if (!token || !tenant) return;
    let closed = false;
    let active: AbortController | null = null;
    let timer: number | undefined;
    let connectedBefore = false;
    let missedAll = false;
    const missedTypes = new Set<string>();
    const missedScopes = new Set<string>();

    const owns = () => !closed && currentSession() === session;
    const dispatch = (types?: string[], scopes?: string[]) => {
      if (!owns()) return;
      if (document.visibilityState !== "visible") {
        if ((!types || types.length === 0) && (!scopes || scopes.length === 0)) missedAll = true;
        else {
          for (const typ of types ?? []) missedTypes.add(typ);
          for (const scope of scopes ?? []) missedScopes.add(scope);
        }
        return;
      }
      changedScopes(types, scopes);
    };

    const onVisibility = () => {
      if (!owns() || document.visibilityState !== "visible") return;
      if (missedAll) {
        missedAll = false;
        missedTypes.clear();
        missedScopes.clear();
        changedScopes();
      } else if (missedTypes.size > 0 || missedScopes.size > 0) {
        const types = [...missedTypes];
        const scopes = [...missedScopes];
        missedTypes.clear();
        missedScopes.clear();
        changedScopes(types, scopes);
      }
    };
    document.addEventListener("visibilitychange", onVisibility);

    const connect = async (delayMs: number) => {
      if (!owns()) return;
      const controller = new AbortController();
      active = controller;
      let firstChanged = true;
      try {
        const response = await fetch("/v1/changes", {
          headers: { authorization: `Bearer ${token}`, "Platform-Tenant": tenant },
          signal: controller.signal,
        });
        if (!owns()) return;
        if (response.status === 401) {
          endSessionIfCurrent(session);
          return;
        }
        if (!response.ok || !response.body) throw new Error(`/v1/changes: HTTP ${response.status}`);
        if (connectedBefore) dispatch();
        connectedBefore = true;
        delayMs = 500;
        await readSseFrames(response.body, owns, (parsed) => {
          if (parsed.event !== "changed") return;
          if (firstChanged) {
            firstChanged = false;
            return;
          }
          const delta = parseChange(parsed.data);
          dispatch(delta.types, delta.scopes);
        });
      } catch {
        if (closed) return;
      }
      if (owns()) {
        timer = window.setTimeout(() => void connect(Math.min(delayMs * 2, 5000)), delayMs);
      }
    };

    void connect(500);
    return () => {
      closed = true;
      document.removeEventListener("visibilitychange", onVisibility);
      if (timer !== undefined) window.clearTimeout(timer);
      active?.abort();
    };
  }, [session, token, tenant]);
}
