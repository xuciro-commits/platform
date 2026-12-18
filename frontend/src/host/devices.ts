import type { Api } from "./contract";
import { useRead } from "./read";
import { request } from "./request";

export type DeviceCategory = "meter" | "printer" | "sensor" | "actuator";

export type WorkspaceDevice = {
  id: string;
  revision: number;
  archived?: boolean;
  name: string;
  title: string;
  category: DeviceCategory;
  area?: string;
  protocol?: string;
  endpoint?: string;
  observation?: string;
  dimension?: string;
  unit?: string;
  description?: string;
  state: "standby" | "online" | "maintenance" | "offline";
  lastValue?: string;
  lastNumericValue?: number;
  lastEvent?: string;
  stable?: boolean;
  sampleSeq?: number;
  lastSeenAt?: string;
  tokenGeneration?: number;
  pairedBy?: string;
  pairedAt?: string;
};

export type DeviceDispatchRecord = {
  id: string;
  revision: number;
  archived?: boolean;
  device?: string;
  target: string;
  subject: string;
  title?: string;
  kind?: "command" | "document" | "card" | "label";
  sequence?: number;
  copies?: number;
  state: string;
  receipt?: string;
  reason?: string;
  startedAt?: string;
};

export function useWorkspaceDevices(enabled = true) {
  return useRead<Api.RecordPage>(enabled ? "/v1/records/build.device?limit=200" : null);
}

export function useDeviceDispatches(deviceId?: string, enabled = true) {
  const domain = deviceId ? `&domain=${encodeURIComponent(JSON.stringify([["device", "=", deviceId]]))}` : "";
  return useRead<Api.RecordPage>(enabled ? `/v1/records/build.dispatch?limit=200${domain}` : null);
}

export function pairWorkspaceDevice(id: string) {
  return request<{ code: string; deviceId: string }>(`/v1/devices/${encodeURIComponent(id)}/pair`, {
    method: "POST",
    body: {},
  });
}

export function ingestWorkspaceDeviceSignal(
  id: string,
  body: { value: string; unit?: string; stable?: boolean; event?: string; subject?: string },
) {
  return request<{
    deviceId: string;
    value: string;
    unit?: string;
    event?: string;
    stable: boolean;
    sampleSeq: number;
    observationRevision?: string;
    proof?: string;
    changeId?: string;
  }>(`/v1/devices/${encodeURIComponent(id)}/ingest`, {
    method: "POST",
    body,
  });
}

const MASS_TO_GRAMS: Record<string, number> = {
  mg: 0.001,
  g: 1,
  kg: 1000,
  t: 1_000_000,
  lb: 453.59237,
  oz: 28.349523125,
};

const LENGTH_TO_MM: Record<string, number> = {
  mm: 1,
  cm: 10,
  m: 1000,
  km: 1_000_000,
};

export function convertDeviceUnit(rawAmount: string, fromUnit?: string, toUnit?: string): string {
  const clean = rawAmount.trim();
  const num = Number(clean);
  if (!Number.isFinite(num)) return clean;
  const from = (fromUnit || "").trim().toLowerCase();
  const to = (toUnit || "").trim().toLowerCase();
  if (!from || !to || from === to) return clean;
  if (from in MASS_TO_GRAMS && to in MASS_TO_GRAMS) {
    const converted = (num * MASS_TO_GRAMS[from]) / MASS_TO_GRAMS[to];
    return String(Number(converted.toFixed(6)));
  }
  if (from in LENGTH_TO_MM && to in LENGTH_TO_MM) {
    const converted = (num * LENGTH_TO_MM[from]) / LENGTH_TO_MM[to];
    return String(Number(converted.toFixed(6)));
  }
  return clean;
}
