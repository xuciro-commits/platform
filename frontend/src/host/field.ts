import type { Api } from "./contract";
import { useRead } from "./read";
import { request } from "./request";
import { send } from "./write";

type Assignment = { id: string; station: string; source?: string; device?: string; capability?: string };

export function useAssignments(member?: string, output = false) {
  const domain = JSON.stringify([["operatorid", "=", member], ["state", "=", output ? "ready" : "active"]]);
  const type = output ? "field.endpoint" : "field.binding";
  return useRead<{ records: Assignment[] }>(member ? "/v1/records/" + type + "?limit=100&domain=" + encodeURIComponent(domain) : null);
}

export async function pairInstrument(issue: Api.Action, binding: string) {
  const id = crypto.randomUUID();
  const scopes = binding.startsWith("endpoint:")
    ? ["field.execution.take", "field." + binding, "field.execution.rejectjob", "field.execution.result", "field.execution.scan"]
    : ["field.measurement.capture", "field.binding:" + binding, "field.incident.create", "field.incident.recoverlink"];
  await send(issue, id, { label: "Meridian · " + binding, scopes }, 0);
  return request<{ code: string }>(`/v1/field/pair/${id}/${encodeURIComponent(binding)}`, { method: "POST", body: {} });
}
