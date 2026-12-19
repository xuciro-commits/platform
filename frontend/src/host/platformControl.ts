import type { Api } from "./contract";
import { HostRefusal, refusal, request } from "./request";
import { currentSession } from "./session";

export type McpTool = {
  name: string;
  description?: string;
  inputSchema?: {
    type?: string;
    properties?: Record<string, { type?: string; description?: string; enum?: string[] }>;
    required?: string[];
  };
};

export type McpRpcResponse<T = unknown> = {
  jsonrpc: string;
  id: number | string;
  result?: T;
  error?: { code?: number; message?: string; data?: unknown };
};

export type MissedCallItem = {
  id: string;
  caller?: string;
  callee?: string;
  lineId?: string;
  at?: string;
  reason?: string;
  durationSeconds?: number;
};

export type MissedCallsView = {
  items: MissedCallItem[];
};

export type OpenApiDocument = {
  openapi?: string;
  info?: { title?: string; version?: string; description?: string };
  paths?: Record<string, Record<string, { summary?: string; operationId?: string; tags?: string[] }>>;
  components?: { schemas?: Record<string, unknown> };
};

export type KnowledgeIndexStatusView = {
  active?: string;
  preparing?: string;
  total?: number;
  completed?: number;
  ready?: boolean;
  problem?: string;
};

export type AiTrainingOverview = {
  policies?: Record<string, unknown>[];
  candidates?: Record<string, unknown>[];
};

export type PersonalReadEntry = {
  id?: string;
  at: string;
  member: string;
  type?: string;
  target?: string;
  fields?: string[];
  purpose?: string;
};

export type PersonalReadPageView = {
  entries: PersonalReadEntry[];
  hasMore?: boolean;
  nextCursor?: string;
};

export type LogPolicyItem = {
  app: string;
  level: string;
  retentionDays: number;
};

export type DeliveryLedgerEntry = {
  id?: string;
  at: string;
  app: string;
  action: string;
  target: string;
  subscriber: string;
  outcome: string;
  attempt: number;
  error?: string;
};

export type TranscriptRecord = {
  id?: string;
  at: string;
  member: string;
  model: string;
  run?: string;
  outcome?: string;
  request?: unknown;
  answer?: unknown;
};

export type LedgerChainView = {
  valid?: boolean;
  ok?: boolean;
  head?: string;
  length?: number;
  entries?: Record<string, unknown>[];
  decisions?: Record<string, unknown>[];
  effects?: Record<string, unknown>[];
  brokenAt?: string;
  problem?: string;
};

export type RecordProvenanceView = {
  record?: Record<string, unknown>;
  fields?: Record<string, { by?: string; at?: string; action?: string; source?: string; value?: unknown; previous?: unknown }>;
  entries?: Record<string, unknown>[];
};

export async function listMcpTools(): Promise<McpTool[]> {
  const res = await request<McpRpcResponse<{ tools?: McpTool[] }>>("/mcp", {
    body: { jsonrpc: "2.0", id: 1, method: "tools/list", params: {} },
  });
  return res.result?.tools ?? [];
}

export async function callMcpTool(name: string, args: Record<string, unknown>): Promise<unknown> {
  const res = await request<McpRpcResponse<unknown>>("/mcp", {
    body: { jsonrpc: "2.0", id: Date.now(), method: "tools/call", params: { name, arguments: args } },
  });
  if (res.error) {
    throw new Error(res.error.message || "MCP tool execution failed");
  }
  return res.result ?? res;
}

export function fetchOpenApiSpec() {
  return request<OpenApiDocument>("/v1/openapi.json");
}

export function dismissMissedCall(id: string) {
  return request<Record<string, unknown>>(`/v1/voice/missed/${encodeURIComponent(id)}/dismiss`, { body: {} });
}

export function createStudioBranch(body: { name: string; title?: string; description?: string }) {
  return request<Api.BranchDetail>("/v1/branches", { body });
}

export function checkStudioBranch(id: string, body: Record<string, unknown> = {}) {
  return request<Record<string, unknown>>(`/v1/branches/${encodeURIComponent(id)}/checks`, { body });
}

export function recheckStudioBranch(id: string, body: Record<string, unknown> = {}) {
  return request<Api.BranchDetail>(`/v1/branches/${encodeURIComponent(id)}/recheck`, { body });
}

export function rebaseStudioBranch(id: string, body: Record<string, unknown> = {}) {
  return request<Api.BranchDetail>(`/v1/branches/${encodeURIComponent(id)}/rebase`, { body });
}

export function proposeStudioBranch(id: string, body: { title?: string; description?: string; reviewers?: string[] }) {
  return request<Api.BranchDetail>(`/v1/branches/${encodeURIComponent(id)}/proposal`, { body });
}

export function reviewStudioBranch(id: string, body: { decision: "approved" | "changes_requested"; note?: string }) {
  return request<Api.BranchDetail>(`/v1/branches/${encodeURIComponent(id)}/proposal/review`, { body });
}

export function withdrawStudioBranch(id: string) {
  return request<Api.BranchDetail>(`/v1/branches/${encodeURIComponent(id)}/proposal/withdraw`, { body: {} });
}

export function mergeStudioBranch(id: string, body: Record<string, unknown> = {}) {
  return request<Record<string, unknown>>(`/v1/branches/${encodeURIComponent(id)}/merge`, { body });
}

export function closeStudioBranch(id: string) {
  return request<Api.BranchDetail>(`/v1/branches/${encodeURIComponent(id)}/close`, { body: {} });
}

export function compileBranchResource(branchId: string, type: string, draft: string) {
  return request<Api.BranchDetail>(
    `/v1/branches/${encodeURIComponent(branchId)}/resources/${encodeURIComponent(type)}/${encodeURIComponent(draft)}/compile`,
    { body: {} },
  );
}

export function simulateSandboxAction(
  submission: { schema: { name: string }; target: { object: string; id: string }; payload?: Record<string, unknown> },
  options?: { as?: string; branch?: string },
) {
  const query = new URLSearchParams();
  if (options?.as) query.set("as", options.as);
  if (options?.branch) query.set("branch", options.branch);
  const qs = query.toString();
  return request<Record<string, unknown>>(`/v1/simulate${qs ? `?${qs}` : ""}`, { body: submission });
}

export function generateComputeCodeSdk(body: { input?: unknown; output?: unknown; abi?: string }) {
  return request<{ source: string }>("/v1/build/code/sdk", { body });
}

export function checkProcessDefinition(process: Record<string, unknown>, branch?: string) {
  const qs = branch ? `?branch=${encodeURIComponent(branch)}` : "";
  return request<{ issues?: string[]; ok?: boolean; steps?: unknown[] }>(`/v1/build/process/check${qs}`, { body: process });
}

export function previewRelationMigrationPlan(body: Record<string, unknown>) {
  return request<Record<string, unknown>>("/v1/relation-migrations/preview", { body });
}

export function countObjectSetRecords(set: Record<string, unknown>) {
  return request<{ count: number }>("/v1/object-sets/count", { body: { set } });
}

export function loadObjectSetRecords(body: { set: Record<string, unknown>; limit?: number; offset?: number; sort?: string[] }) {
  return request<Api.RecordPage>("/v1/object-sets/load", { body });
}

export function aggregateObjectSetRecords(body: {
  set: Record<string, unknown>;
  groups?: string[];
  measures?: { field?: string; op: string; as?: string }[];
}) {
  return request<Record<string, unknown>>("/v1/object-sets/aggregate", { body });
}

export function invokeTypedCapability(body: {
  app?: string;
  kind?: string;
  name?: string;
  protocol?: string;
  action?: string;
  target?: string;
  input?: Record<string, unknown>;
}) {
  return request<Record<string, unknown>>("/v1/capabilities/invoke", { body });
}

export function sendStudioBuilderChat(body: { messages: { role: string; content: string }[]; model?: string }) {
  return request<{ message?: { content?: string }; text?: string; reply?: string }>("/v1/build/ai/chat", { body });
}

export function exportTrainingDataset(format: "sft" | "dpo") {
  return request<Record<string, unknown>>(`/v1/ai/training/export?format=${encodeURIComponent(format)}`);
}

export async function synthesizeWorkspaceSpeech(body: { text: string; voice?: string; model?: string }): Promise<Blob> {
  const session = currentSession();
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  if (session?.token) headers.authorization = `Bearer ${session.token}`;
  if (session?.tenant) headers["Platform-Tenant"] = session.tenant;
  const response = await fetch("/v1/ai/speak", { method: "POST", headers, body: JSON.stringify(body) });
  if (!response.ok) {
    const errBody = await response.json().catch(() => null);
    throw errBody ? refusal(response.status, errBody) : new HostRefusal(response.status, "speak_failed", "Speech synthesis failed");
  }
  return response.blob();
}

export function triggerReleaseEvaluation(body: { candidateId: string; planId?: string; agent?: string; key: string }) {
  return request<{ id: string }>("/v1/releases/evaluations", { body });
}

export function retryQuarantinedTenantRecovery() {
  return request<Api.TenantHealth>("/v1/recovery/retry", { body: {} });
}

export function verifyRecordLedgerChain(type: string, id: string) {
  return request<LedgerChainView>(`/v1/chain/${encodeURIComponent(type)}/${encodeURIComponent(id)}`);
}

export function fetchRecordProvenance(type: string, id: string) {
  return request<RecordProvenanceView>(`/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(id)}/provenance`);
}

export function pairSharedDevice(id: string) {
  return request<{ code?: string; expiresAt?: string; token?: string }>(`/v1/devices/${encodeURIComponent(id)}/pair`, { body: {} });
}

export function ingestSharedDeviceSignal(id: string, body: { value?: number | string; signal?: string; unit?: string; event?: string }) {
  return request<Record<string, unknown>>(`/v1/devices/${encodeURIComponent(id)}/ingest`, { body });
}

export type DevMailMessage = {
  id: string;
  from: string;
  to: string;
  subject: string;
  text: string;
  sentAt: string;
};

export function fetchDevMailbox(to?: string) {
  const qs = to && to.trim() ? `?to=${encodeURIComponent(to.trim())}` : "";
  return request<DevMailMessage[]>(`/v1/dev/mailbox${qs}`);
}

export function restoreDeletedWorkspace(tenant: string) {
  return request<Api.MeTenant>(`/v1/auth/workspaces/${encodeURIComponent(tenant)}/restore`, { body: {} });
}
