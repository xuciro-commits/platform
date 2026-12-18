import { useEffect, useState, useSyncExternalStore } from "react";
import type { Api } from "./contract";
import { useRead } from "./read";
import { request } from "./request";
import { currentSession } from "./session";

export type DeviceOrgan = "meter" | "output" | "sensor" | "actuator";

export type WorkspaceDevice = {
  id: string;
  revision?: number;
  name: string;
  title: string;
  space?: string;
  organ: DeviceOrgan;
  dimension?: string;
  unit?: string;
  formats?: string[];
  deliveryMode?: "standby" | "guarded";
  protocol?: string;
  endpoint?: string;
  description?: string;
  state: "standby" | "online" | "maintenance" | "offline";
  tokenGeneration?: number;
  pairedBy?: string;
  pairedAt?: string;
  lastSeenAt?: string;
  lastValue?: string;
  archived?: boolean;
};

export type DeviceQueueJob = {
  id: string;
  revision?: number;
  device: string;
  space?: string;
  organ?: string;
  kind: "document" | "card" | "label" | "alert" | "command";
  title: string;
  sourceType?: string;
  sourceId?: string;
  content?: string;
  copies?: number;
  sequence: number;
  state: "queued" | "running" | "done" | "blocked" | "cancelled";
  requestedBy?: string;
  requestedAt?: string;
  completedAt?: string;
  receipt?: string;
  reason?: string;
  archived?: boolean;
};

export type DeviceWireAction = {
  kind: "print" | "action" | "actuator";
  title?: string;
  deviceId?: string;
  format?: string;
  schema?: string;
  targetType?: string;
  targetId?: string;
  payload?: Record<string, unknown>;
};

export type DeviceWireRule = {
  id: string;
  revision?: number;
  title: string;
  space?: string;
  direction: "signal_to_system" | "system_to_device" | "form_capture";
  sourceDevice?: string;
  signalEvent?: string;
  operator?: "gt" | "gte" | "lt" | "lte" | "eq" | "pulse";
  threshold?: string;
  triggerObject?: string;
  triggerField?: string;
  captureCount?: number;
  targetDevices?: string[];
  targetActions?: DeviceWireAction[];
  enabled: boolean;
  triggeredCount?: number;
  lastTriggeredAt?: string;
  archived?: boolean;
};

export type DeviceLiveSample = {
  deviceId: string;
  value: string;
  unit?: string;
  dimension?: string;
  stable: boolean;
  event?: string;
  seq: number;
  placementSeq: number;
  proof?: string;
  at: string;
};

export function useWorkspaceDevices() {
  return useRead<Api.RecordPage>("/v1/records/build.device?limit=200");
}

export function useDeviceJobs() {
  return useRead<Api.RecordPage>("/v1/records/build.devicejob?limit=200");
}

export function useDeviceWires() {
  return useRead<Api.RecordPage>("/v1/records/build.devicewire?limit=200");
}

export async function pairWorkspaceDevice(deviceId: string) {
  return request<{ code: string; deviceId: string }>(`/v1/devices/${encodeURIComponent(deviceId)}/pair`, {
    method: "POST",
    body: {},
  });
}

export async function pushDeviceSignal(
  deviceId: string,
  input: { value: string; unit?: string; stable?: boolean; event?: string; force?: boolean },
) {
  return request<{
    sample: DeviceLiveSample;
    triggeredWires?: string[];
    queuedJobs: number;
    executedSteps: number;
  }>(`/v1/devices/${encodeURIComponent(deviceId)}/signal`, {
    method: "POST",
    body: input,
  });
}

let liveSnapshot: Readonly<Record<string, DeviceLiveSample>> = {};
const liveListeners = new Set<() => void>();
let activeStreamAbort: AbortController | null = null;
let activeStreamKey = "";

function emitLive(next: Readonly<Record<string, DeviceLiveSample>>) {
  liveSnapshot = next;
  liveListeners.forEach((fn) => fn());
}

function ensureLiveStream() {
  const session = currentSession();
  if (!session?.token || !session.tenant || liveListeners.size === 0) {
    activeStreamAbort?.abort();
    activeStreamAbort = null;
    activeStreamKey = "";
    return;
  }
  const key = `${session.tenant}:${session.token}`;
  if (activeStreamAbort && activeStreamKey === key) return;
  activeStreamAbort?.abort();
  const controller = new AbortController();
  activeStreamAbort = controller;
  activeStreamKey = key;

  void (async () => {
    while (!controller.signal.aborted && liveListeners.size > 0) {
      try {
        const res = await fetch("/v1/devices/stream", {
          signal: controller.signal,
          headers: {
            authorization: `Bearer ${session.token}`,
            "Platform-Tenant": session.tenant,
          },
        });
        if (!res.ok || !res.body) throw new Error("stream closed");
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";
        while (!controller.signal.aborted) {
          const { value, done } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          let boundary = buffer.indexOf("\n\n");
          while (boundary >= 0) {
            const block = buffer.slice(0, boundary);
            buffer = buffer.slice(boundary + 2);
            boundary = buffer.indexOf("\n\n");
            for (const line of block.split("\n")) {
              if (!line.startsWith("data:")) continue;
              const raw = line.slice(5).trim();
              if (!raw) continue;
              const frame = JSON.parse(raw) as { kind: string; data: unknown };
              if (frame.kind === "snapshot" && Array.isArray(frame.data)) {
                const map: Record<string, DeviceLiveSample> = { ...liveSnapshot };
                for (const item of frame.data as DeviceLiveSample[]) {
                  if (item?.deviceId) map[item.deviceId] = item;
                }
                emitLive(map);
              } else if (frame.kind === "sample" && frame.data) {
                const sample = frame.data as DeviceLiveSample;
                if (sample.deviceId) {
                  emitLive({ ...liveSnapshot, [sample.deviceId]: sample });
                }
              }
            }
          }
        }
      } catch {
        if (controller.signal.aborted) return;
        await new Promise((r) => setTimeout(r, 1500));
      }
    }
  })();
}

function subscribeLive(listener: () => void) {
  liveListeners.add(listener);
  ensureLiveStream();
  return () => {
    liveListeners.delete(listener);
    if (liveListeners.size === 0) {
      activeStreamAbort?.abort();
      activeStreamAbort = null;
      activeStreamKey = "";
    }
  };
}

export function useDeviceLiveMap() {
  const map = useSyncExternalStore(subscribeLive, () => liveSnapshot);
  const [, setTick] = useState(0);
  useEffect(() => {
    ensureLiveStream();
    setTick((n) => n + 1);
  }, []);
  return map;
}

const UNIT_FACTORS: Record<string, { base: string; mul: number }> = {
  mg: { base: "g", mul: 0.001 },
  g: { base: "g", mul: 1 },
  kg: { base: "g", mul: 1000 },
  t: { base: "g", mul: 1_000_000 },
  ton: { base: "g", mul: 1_000_000 },
  mm: { base: "m", mul: 0.001 },
  cm: { base: "m", mul: 0.01 },
  m: { base: "m", mul: 1 },
  km: { base: "m", mul: 1000 },
  ml: { base: "l", mul: 0.001 },
  l: { base: "l", mul: 1 },
};

export function convertDeviceUnit(rawAmount: string, fromUnit?: string, toUnit?: string): string {
  const clean = rawAmount.trim();
  const num = Number(clean);
  if (!Number.isFinite(num) || !fromUnit || !toUnit) return clean;
  const fKey = fromUnit.trim().toLowerCase();
  const tKey = toUnit.trim().toLowerCase();
  if (fKey === tKey) return clean;
  const fMeta = UNIT_FACTORS[fKey];
  const tMeta = UNIT_FACTORS[tKey];
  if (!fMeta || !tMeta || fMeta.base !== tMeta.base) return clean;
  const converted = (num * fMeta.mul) / tMeta.mul;
  return Number(converted.toFixed(6)).toString();
}
