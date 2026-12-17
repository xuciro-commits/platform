import type { Api } from "./contract";
import { useRead } from "./read";
import { request } from "./request";
import { send } from "./write";

type Assignment = { id: string; station: string; source: string };

export function useAssignments(member?: string) {
  const domain = JSON.stringify([["operatorid", "=", member], ["state", "=", "active"]]);
  return useRead<{ records: Assignment[] }>(member ? "/v1/records/field.binding?limit=100&domain=" + encodeURIComponent(domain) : null);
}

export async function pairInstrument(issue: Api.Action, binding: string) {
  const id = crypto.randomUUID();
  await send(issue, id, { label: "Meridian · " + binding, scopes: ["field.measurement.capture", "field.binding:" + binding, "field.incident.create", "field.incident.recoverlink"] }, 0);
  return request<{ code: string }>(`/v1/field/pair/${id}/${encodeURIComponent(binding)}`, { method: "POST", body: {} });
}
