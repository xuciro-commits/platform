import { useEffect, useMemo, useState } from "react";
import type { Api } from "./contract";
import { useRead } from "./read";
import { request } from "./request";
import { currentSession, endSessionIfCurrent, useSession } from "./session";

export type ObservationStreamStatus = "idle" | "connecting" | "live" | "error";

export function useObservations(enabled = true) {
  return useRead<Api.ObservationInfo[]>(enabled ? "/v1/observations" : null);
}

export function readObservation(app: string, name: string, body: Api.ObservationRead, signal?: AbortSignal) {
  return request<Api.ObservationResult>(
    `/v1/observations/${encodeURIComponent(app)}/${encodeURIComponent(name)}/read`,
    { method: "POST", body, signal },
  );
}

export function evaluateObservation(app: string, name: string, body: Api.ObservationEvaluate, signal?: AbortSignal) {
  return request<Api.ObservationEvaluation>(
    `/v1/observations/${encodeURIComponent(app)}/${encodeURIComponent(name)}/evaluate`,
    { method: "POST", body, signal },
  );
}

export function ingestObservationSamples(app: string, name: string, body: Api.ObservationIngestRequest, signal?: AbortSignal) {
  return request<Api.ObservationIngestAnswer>(
    `/v1/observations/${encodeURIComponent(app)}/${encodeURIComponent(name)}/samples`,
    { method: "POST", body, signal },
  );
}

function parseStreamEvent(block: string): Api.ObservationStreamFrame | null {
  let eventName = "";
  let dataText = "";
  for (const line of block.split("\n")) {
    if (line.startsWith("event:")) eventName = line.slice(6).trim();
    else if (line.startsWith("data:")) dataText += (dataText ? "\n" : "") + line.slice(5).trim();
  }
  if (!eventName || !dataText.startsWith("{")) return null;
  try {
    return JSON.parse(dataText) as Api.ObservationStreamFrame;
  } catch {
    return null;
  }
}

export function useObservationStream(options: {
  app: string;
  name: string;
  records: string[];
  enabled?: boolean;
}) {
  const session = useSession();
  const token = session?.token;
  const tenant = session?.tenant;
  const enabled = options.enabled !== false;
  const recordKey = useMemo(() => {
    const clean = Array.from(new Set(options.records.map((id) => id.trim()).filter(Boolean))).slice(0, 64);
    return clean.join(",");
  }, [options.records]);

  const [frames, setFrames] = useState<Record<string, Api.ObservationStreamFrame>>({});
  const [status, setStatus] = useState<ObservationStreamStatus>("idle");

  useEffect(() => {
    if (!enabled || !token || !tenant || !options.app || !options.name || !recordKey) {
      setStatus("idle");
      return;
    }
    let closed = false;
    let active: AbortController | null = null;
    let timer: number | undefined;

    const owns = () => !closed && currentSession() === session;

    const connect = async (delayMs: number) => {
      if (!owns()) return;
      const reconnect = () => {
        timer = window.setTimeout(() => void connect(Math.min(delayMs * 2, 4000)), delayMs);
      };
      setFrames({});
      setStatus("connecting");
      const controller = new AbortController();
      active = controller;
      try {
        const query = new URLSearchParams({
          app: options.app,
          name: options.name,
          records: recordKey,
        });
        const response = await fetch(`/v1/observations/stream?${query}`, {
          headers: { authorization: `Bearer ${token}`, "Platform-Tenant": tenant },
          signal: controller.signal,
        });
        if (!owns()) return;
        if (response.status === 401) {
          endSessionIfCurrent(session);
          return;
        }
        if (!response.ok || !response.body) {
          if (response.status === 409) {
            reconnect();
            return;
          }
          setStatus("error");
          return;
        }
        setStatus("live");
        delayMs = 500;
        const reader = response.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";
        for (;;) {
          const { done, value } = await reader.read();
          if (done || !owns()) break;
          buffer += decoder.decode(value, { stream: true });
          for (let idx = buffer.indexOf("\n\n"); idx >= 0; idx = buffer.indexOf("\n\n")) {
            const chunk = buffer.slice(0, idx);
            buffer = buffer.slice(idx + 2);
            const frame = parseStreamEvent(chunk);
            if (!frame || !frame.record) continue;
            setFrames((prev) => ({ ...prev, [frame.record]: frame }));
          }
        }
      } catch {
        if (closed) return;
        setStatus("error");
      }
      if (owns()) {
        setStatus("connecting");
        setFrames({});
        reconnect();
      }
    };

    void connect(300);
    return () => {
      closed = true;
      if (timer !== undefined) window.clearTimeout(timer);
      active?.abort();
    };
  }, [enabled, options.app, options.name, recordKey, session, tenant, token]);

  return { frames, status };
}
