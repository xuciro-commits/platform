import { useEffect, useMemo, useState } from "react";
import type { Api } from "./contract";
import { useRead } from "./read";
import { request } from "./request";
import { currentSession, endSessionIfCurrent, type Session, useSession } from "./session";
import { readSseFrames } from "./sse";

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

export async function openObservationStream(options: {
  session: Session;
  app: string;
  name: string;
  recordsCsv: string;
  signal: AbortSignal;
  owns: () => boolean;
  onLive?: () => void;
  onFrame: (frame: Api.ObservationStreamFrame) => void;
}): Promise<"ended" | "conflict" | "unauthorized" | "failed"> {
  const query = new URLSearchParams({
    app: options.app,
    name: options.name,
    records: options.recordsCsv,
  });
  const response = await fetch(`/v1/observations/stream?${query}`, {
    headers: { authorization: `Bearer ${options.session.token}`, "Platform-Tenant": options.session.tenant },
    signal: options.signal,
  });
  if (!options.owns()) return "ended";
  if (response.status === 401) {
    endSessionIfCurrent(options.session);
    return "unauthorized";
  }
  if (!response.ok || !response.body) {
    return response.status === 409 ? "conflict" : "failed";
  }
  options.onLive?.();
  await readSseFrames(response.body, options.owns, ({ data }) => {
    if (!data.startsWith("{")) return;
    try {
      const frame = JSON.parse(data) as Api.ObservationStreamFrame;
      if (frame && frame.record) options.onFrame(frame);
    } catch {
      return;
    }
  });
  return "ended";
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
    if (!enabled || !session || !token || !tenant || !options.app || !options.name || !recordKey) {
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
        const outcome = await openObservationStream({
          session,
          app: options.app,
          name: options.name,
          recordsCsv: recordKey,
          signal: controller.signal,
          owns,
          onLive: () => {
            setStatus("live");
            delayMs = 500;
          },
          onFrame: (frame) => setFrames((prev) => ({ ...prev, [frame.record]: frame })),
        });
        if (outcome === "unauthorized") return;
        if (outcome === "conflict") {
          reconnect();
          return;
        }
        if (outcome === "failed") {
          setStatus("error");
          return;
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
