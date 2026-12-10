import { useEffect, useState } from "react";
import type { Api } from "./contract";
import { request } from "./request";
import { useSession } from "./session";

export type ConversationStreamStatus = "connecting" | "live" | "unavailable";

export type ConversationEvent = {
  type: string;
  conversationId: string;
  seq: number;
  at: string;
  snapshot?: Api.ConversationView;
  utterance?: Api.Utterance;
  task?: Api.ConversationTask;
  controller?: string;
  previous?: string;
  handoffBrief?: string;
  closed?: boolean;
  summary?: string;
  summaryRefs?: string[];
};

function parseSseFrame(frame: string): { event: string; data: string } | null {
  let event = "";
  let data = "";
  for (const line of frame.split("\n")) {
    if (line.startsWith("event:")) event = line.slice(6).trim();
    else if (line.startsWith("data:")) data += (data ? "\n" : "") + line.slice(5).trim();
  }
  return event ? { event, data } : null;
}

function applyConversationEvent(prev: Api.ConversationView | null, evt: ConversationEvent): Api.ConversationView | null {
  if (evt.type === "session.snapshot" && evt.snapshot) {
    return evt.snapshot;
  }
  if (!prev) return prev;
  if (evt.type === "control.transferred" && evt.controller) {
    return {
      ...prev,
      controller: evt.controller,
      handoffBrief: evt.handoffBrief ?? prev.handoffBrief,
      updatedAt: evt.at,
    };
  }
  if (evt.type === "session.closed") {
    return {
      ...prev,
      closed: true,
      closedAt: evt.at,
      summary: evt.summary ?? prev.summary,
      summaryRefs: evt.summaryRefs ?? prev.summaryRefs,
      updatedAt: evt.at,
    };
  }
  if (evt.type === "session.reopened") {
    return {
      ...prev,
      closed: false,
      closedAt: undefined,
      controller: evt.controller ?? prev.controller,
      updatedAt: evt.at,
    };
  }
  if ((evt.type === "utterance.delta" || evt.type === "utterance.final" || evt.type === "utterance.interrupted") && evt.utterance) {
    const incoming = evt.utterance;
    const list = [...prev.utterances];
    const idx = list.findIndex((u) => u.seq === incoming.seq);
    if (idx >= 0) list[idx] = incoming;
    else list.push(incoming);
    return {
      ...prev,
      utterances: list.length > 200 ? list.slice(-200) : list,
      updatedAt: evt.at,
    };
  }
  if (evt.task) {
    const incoming = evt.task;
    const tasks = [...prev.tasks];
    const idx = tasks.findIndex((entry) => entry.id === incoming.id);
    if (idx >= 0) tasks[idx] = incoming;
    else tasks.push(incoming);
    return {
      ...prev,
      epoch: Math.max(prev.epoch, incoming.epoch),
      tasks: tasks.length > 40 ? tasks.slice(-40) : tasks,
      updatedAt: evt.at,
    };
  }
  return prev;
}

export function sendConversationInput(conversationId: string, body: Api.ConversationInput): Promise<Api.ConversationView> {
  return request<Api.ConversationView>(`/v1/ai/conversations/${encodeURIComponent(conversationId)}/events`, { body });
}

export function updateExternalIMBridge(
  provider: string,
  body: Api.ExternalBridgeUpdateRequest,
): Promise<Api.ExternalBridgeConfig> {
  return request<Api.ExternalBridgeConfig>(`/v1/ai/im-bridges/${encodeURIComponent(provider)}`, { body });
}

export function simulateExternalIMBridge(
  provider: string,
  body: Api.ExternalBridgeInboundInput,
): Promise<Api.ExternalBridgeWebhookAnswer> {
  return request<Api.ExternalBridgeWebhookAnswer>(`/v1/ai/im-bridges/${encodeURIComponent(provider)}/simulate`, { body });
}

export function useConversationRuntime(conversationId: string | null): {
  conversation: Api.ConversationView | null;
  status: ConversationStreamStatus;
  dispatch: (input: Api.ConversationInput) => Promise<void>;
} {
  const session = useSession();
  const token = session?.token;
  const tenant = session?.tenant;
  const [conversation, setConversation] = useState<Api.ConversationView | null>(null);
  const [status, setStatus] = useState<ConversationStreamStatus>("connecting");

  useEffect(() => {
    setConversation(null);
    if (!conversationId || !token || !tenant) return;
    let closed = false;
    let active: AbortController | null = null;
    let retryTimer: number | undefined;

    const connect = async (delayMs: number) => {
      if (closed) return;
      const controller = new AbortController();
      active = controller;
      setStatus("connecting");
      try {
        const res = await fetch(`/v1/ai/conversations/${encodeURIComponent(conversationId)}/events`, {
          headers: { authorization: `Bearer ${token}`, "Platform-Tenant": tenant },
          signal: controller.signal,
        });
        if (closed) return;
        if (!res.ok || !res.body) {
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
            const parsed = parseSseFrame(raw);
            if (!parsed || parsed.event !== "conversation") continue;
            try {
              const evt = JSON.parse(parsed.data) as ConversationEvent;
              setConversation((current) => applyConversationEvent(current, evt));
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

    void connect(800);
    return () => {
      closed = true;
      if (retryTimer !== undefined) window.clearTimeout(retryTimer);
      active?.abort();
    };
  }, [conversationId, token, tenant]);

  const dispatch = async (input: Api.ConversationInput) => {
    if (!conversationId) return;
    const next = await sendConversationInput(conversationId, input);
    setConversation(next);
  };

  return { conversation, status, dispatch };
}
