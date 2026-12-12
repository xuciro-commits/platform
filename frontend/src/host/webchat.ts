import { useEffect, useState } from "react";
import type { Api } from "./contract";
import { refusal } from "./request";

export type WebChatStreamStatus = "connecting" | "live" | "unavailable";

type StoredWebChatCredentials = {
  tenant: string;
  sessionId: string;
  visitorToken: string;
};

type WebChatSsePayload = {
  type: string;
  sessionId: string;
  at: string;
  snapshot?: Api.WebChatSessionView;
  message?: Api.WebChatMessage;
  controller?: string;
  agentName?: string;
  closed?: boolean;
  summary?: string;
};

const STORAGE_KEY = "platform:webchat-session";

export function readStoredWebChat(): StoredWebChatCredentials | null {
  try {
    const raw = sessionStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as StoredWebChatCredentials;
    if (!parsed.sessionId || !parsed.visitorToken) return null;
    return parsed;
  } catch {
    return null;
  }
}

export function saveStoredWebChat(creds: StoredWebChatCredentials | null) {
  try {
    if (!creds) sessionStorage.removeItem(STORAGE_KEY);
    else sessionStorage.setItem(STORAGE_KEY, JSON.stringify(creds));
  } catch {
    return;
  }
}

function parseFrame(frame: string): { event: string; data: string } | null {
  let event = "";
  let data = "";
  for (const line of frame.split("\n")) {
    if (line.startsWith("event:")) event = line.slice(6).trim();
    else if (line.startsWith("data:")) data += (data ? "\n" : "") + line.slice(5).trim();
  }
  return event ? { event, data } : null;
}

function applyWebChatEvent(
  prev: Api.WebChatSessionView | null,
  evt: WebChatSsePayload,
): Api.WebChatSessionView | null {
  if (evt.type === "webchat.snapshot" && evt.snapshot) {
    return {
      ...evt.snapshot,
      visitorToken: prev?.visitorToken ?? evt.snapshot.visitorToken,
    };
  }
  if (!prev) return prev;
  if (evt.type === "webchat.control") {
    return {
      ...prev,
      controller: evt.controller ?? prev.controller,
      agentName: evt.agentName ?? prev.agentName,
      updatedAt: evt.at,
    };
  }
  if (evt.type === "webchat.closed") {
    return {
      ...prev,
      closed: true,
      closedAt: evt.at,
      summary: evt.summary ?? prev.summary,
      updatedAt: evt.at,
    };
  }
  if (evt.type === "webchat.message" && evt.message) {
    const incoming = evt.message;
    if (prev.messages.some((entry) => entry.id === incoming.id)) {
      return prev;
    }
    const nextList = [...prev.messages, incoming];
    return {
      ...prev,
      messages: nextList.length > 200 ? nextList.slice(-200) : nextList,
      updatedAt: evt.at,
    };
  }
  return prev;
}

async function publicJson<T>(path: string, body: unknown, token?: string, tenant?: string): Promise<T> {
  const headers: Record<string, string> = {
    "content-type": "application/json",
    "accept-language": navigator.language || "zh-CN",
  };
  if (token) headers["X-Webchat-Token"] = token;
  if (tenant) headers["Platform-Tenant"] = tenant;
  const response = await fetch(path, {
    method: "POST",
    headers,
    body: JSON.stringify(body),
  });
  const payload = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw refusal(response.status, payload);
  }
  return payload as T;
}

export async function startWebChatSession(req: Api.WebChatStartRequest): Promise<Api.WebChatSessionView> {
  const view = await publicJson<Api.WebChatSessionView>("/v1/webchat/sessions", req, req.visitorToken, req.tenant);
  if (view.sessionId && view.visitorToken) {
    saveStoredWebChat({
      tenant: view.tenant,
      sessionId: view.sessionId,
      visitorToken: view.visitorToken,
    });
  }
  return view;
}

export async function postWebChatMessage(
  sessionId: string,
  visitorToken: string,
  input: { body?: string; requestHuman?: boolean },
  tenant?: string,
): Promise<Api.WebChatSessionView> {
  return publicJson<Api.WebChatSessionView>(
    `/v1/webchat/sessions/${encodeURIComponent(sessionId)}/messages`,
    { visitorToken, ...input },
    visitorToken,
    tenant,
  );
}

export async function closeWebChatSession(
  sessionId: string,
  visitorToken: string,
  tenant?: string,
): Promise<Api.WebChatSessionView> {
  return publicJson<Api.WebChatSessionView>(
    `/v1/webchat/sessions/${encodeURIComponent(sessionId)}/close`,
    { visitorToken },
    visitorToken,
    tenant,
  );
}

export function webChatAttachmentPath(
  sessionId: string,
  hash: string,
  visitorToken: string,
  tenant?: string,
): string {
  const params = new URLSearchParams({ token: visitorToken });
  if (tenant) params.set("tenant", tenant);
  return `/v1/webchat/sessions/${encodeURIComponent(sessionId)}/attachments/${encodeURIComponent(hash)}?${params.toString()}`;
}

export function useWebChatStream(
  sessionId: string | null,
  visitorToken: string | null,
  tenant?: string,
): {
  session: Api.WebChatSessionView | null;
  status: WebChatStreamStatus;
  setSession: (next: Api.WebChatSessionView | null) => void;
} {
  const [session, setSession] = useState<Api.WebChatSessionView | null>(null);
  const [status, setStatus] = useState<WebChatStreamStatus>("connecting");

  useEffect(() => {
    if (!sessionId || !visitorToken) {
      setSession(null);
      return;
    }
    let closed = false;
    let active: AbortController | null = null;
    let retryTimer: number | undefined;

    const connect = async (delayMs: number) => {
      if (closed) return;
      const controller = new AbortController();
      active = controller;
      setStatus("connecting");
      try {
        const params = new URLSearchParams({ token: visitorToken });
        if (tenant) params.set("tenant", tenant);
        const res = await fetch(
          `/v1/webchat/sessions/${encodeURIComponent(sessionId)}/events?${params.toString()}`,
          {
            headers: { "X-Webchat-Token": visitorToken },
            signal: controller.signal,
          },
        );
        if (closed) return;
        if (!res.ok || !res.body) {
          if (res.status === 404 || res.status === 403) {
            saveStoredWebChat(null);
          }
          setStatus("unavailable");
          return;
        }
        setStatus("live");
        delayMs = 800;
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";
        for (;;) {
          const { done, value } = await reader.read();
          if (done || closed) break;
          buffer += decoder.decode(value, { stream: true });
          for (let end = buffer.indexOf("\n\n"); end >= 0; end = buffer.indexOf("\n\n")) {
            const raw = buffer.slice(0, end);
            buffer = buffer.slice(end + 2);
            const parsed = parseFrame(raw);
            if (!parsed || parsed.event !== "webchat") continue;
            try {
              const evt = JSON.parse(parsed.data) as WebChatSsePayload;
              setSession((current) => applyWebChatEvent(current, evt));
            } catch {
              continue;
            }
          }
        }
      } catch {
        if (closed) return;
      }
      if (!closed) {
        retryTimer = window.setTimeout(() => void connect(Math.min(delayMs * 2, 5000)), delayMs);
      }
    };

    void connect(600);
    return () => {
      closed = true;
      if (retryTimer !== undefined) window.clearTimeout(retryTimer);
      active?.abort();
    };
  }, [sessionId, visitorToken, tenant]);

  return { session, status, setSession };
}
