import type { Api } from "./contract";
import { changed, changedScopes } from "./read";
import { reasonOf, refusal, request } from "./request";
import { t } from "../i18n";
import { currentSession, requireSession, type Session } from "./session";

type Identity = { tenantId: string; principalId: string };
type Declaration = { dataClass: string; authorityId: string };
export type WriteReceipt = { id?: string; revision: number; submission?: { target?: { id?: string; type?: string } } };
type Accepted = { record?: WriteReceipt & { changeId: string }; error?: { code?: string; message?: string } };

type SessionMeta = {
  session: Session | null;
  identity?: Promise<Identity>;
  declarations?: Promise<Declaration[]>;
  actions?: Promise<Api.Action[]>;
};
let cached: SessionMeta | undefined;
const keepaliveBytes = 32_000;

function declarationsOf(meta: SessionMeta) {
  const pending = request<Declaration[]>("/v1/declarations").catch((err) => {
    if (meta.declarations === pending) meta.declarations = undefined;
    throw err;
  });
  meta.declarations = pending;
  return pending;
}

function sessionMeta(session: Session | null) {
  requireSession(session);
  if (!cached || cached.session !== session) cached = { session };
  const meta = cached;
  if (!meta.identity) {
    const pending = request<Identity>("/v1/me").catch((err) => {
      if (meta.identity === pending) meta.identity = undefined;
      throw err;
    });
    meta.identity = pending;
  }
  if (!meta.declarations) declarationsOf(meta);
  return meta as SessionMeta & { identity: Promise<Identity>; declarations: Promise<Declaration[]> };
}

async function submit(session: Session | null, action: Api.Action, id: string, payload: Record<string, unknown>, expectedRevision: number | undefined, idempotencyKey: string) {
  const meta = sessionMeta(session);
  let [identity, declarations] = await Promise.all([meta.identity, meta.declarations]);
  requireSession(session);
  let authority = declarations.find((declaration) => declaration.dataClass === action.target)?.authorityId ?? "";
  if (!authority) {
    declarations = await declarationsOf(meta);
    requireSession(session);
    authority = declarations.find((declaration) => declaration.dataClass === action.target)?.authorityId ?? "";
  }
  const bytes = new TextEncoder().encode(JSON.stringify(payload));
  const answer = await request<Accepted>("/v1/submissions", {
    keepalive: bytes.length < keepaliveBytes,
    headers: action.schemaVersion ? { "Platform-Schema-Version": action.schemaVersion.version } : {},
    body: {
      tenantId: identity.tenantId,
      principalId: identity.principalId,
      authority,
      target: { type: action.target, id },
      schema: { name: action.schema, version: action.schemaVersion?.family ?? 1 },
      idempotencyKey,
      expectedRevision,
      payload: btoa(String.fromCharCode(...bytes)),
    },
  });
  requireSession(session);
  if (!answer.record) throw refusal(200, answer);
  const scopes: string[] = [];
  if (authority) scopes.push(`owner:${authority}`);
  if (action.target === "notification" || action.schema.includes("notification")) scopes.push("notifications");
  if (!action.schema.endsWith(".edit")) changed();
  else if (action.target || scopes.length > 0) changedScopes(action.target ? [action.target] : undefined, scopes);
  else changed();
  return { ...answer.record, id: answer.record.submission?.target?.id || id };
}

export async function submitPreferenceBySchema(
  session: Session | null,
  schema: string,
  targetType: string,
  targetId: string,
  payload: Record<string, unknown>,
): Promise<boolean> {
  if (!session || currentSession() !== session) return false;
  const meta = sessionMeta(session);
  if (!meta.actions) {
    const loading = request<Api.Action[]>("/v1/actions").catch((err) => {
      if (meta.actions === loading) meta.actions = undefined;
      throw err;
    });
    meta.actions = loading;
  }
  const [identity, declarations, actions] = await Promise.all([meta.identity, meta.declarations, meta.actions]);
  if (currentSession() !== session) return false;
  const action = actions.find((candidate) => candidate.schema === schema);
  const authority = declarations.find((declaration) => declaration.dataClass === targetType)?.authorityId ?? "";
  if (!action || !authority) return false;
  const bytes = new TextEncoder().encode(JSON.stringify(payload));
  const answer = await request<Accepted>("/v1/submissions", {
    keepalive: bytes.length < keepaliveBytes,
    headers: action.schemaVersion ? { "Platform-Schema-Version": action.schemaVersion.version } : {},
    body: {
      tenantId: identity.tenantId,
      principalId: identity.principalId,
      authority,
      target: { type: targetType, id: targetId },
      schema: { name: schema, version: action.schemaVersion?.family ?? 1 },
      idempotencyKey: crypto.randomUUID(),
      payload: btoa(String.fromCharCode(...bytes)),
    },
  });
  if (currentSession() !== session) return false;
  if (!answer.record) throw refusal(200, answer);
  const scopes = targetType === "platform.profile" ? ["owner:platform"] : undefined;
  changedScopes([targetType], scopes);
  return true;
}

const attempts = 3;

export async function send(action: Api.Action, id: string, payload: Record<string, unknown>, revision?: number) {
  const session = currentSession();
  const key = crypto.randomUUID();
  for (let attempt = 1; ; attempt += 1) {
    requireSession(session);
    try {
      return await submit(session, action, id, payload, revision, key);
    } catch (problem) {
      if (!(problem instanceof TypeError) || attempt === attempts) throw problem;
    }
  }
}

export type BatchRow = { id: string; name: string; revision: number; reason?: string };

export async function sendBatch(action: Api.Action, rows: BatchRow[], payload: Record<string, unknown>, retry: boolean) {
  const session = currentSession();
  const results: BatchRow[] = [];
  for (const row of rows) {
    try {
      requireSession(session);
      let revision = row.revision;
      if (retry) {
        const current = await request<Api.RecordView>(`/v1/records/${action.target}/${encodeURIComponent(row.id)}`);
        const choice = current.actions?.find((candidate) => candidate.schema === action.schema);
        if (!choice?.allowed) throw new Error(choice?.reason || t("This action is no longer available."));
        revision = (current.record as { revision: number }).revision;
      }
      requireSession(session);
      await send(action, row.id, payload, revision);
      results.push({ ...row, reason: undefined });
    } catch (problem) {
      results.push({ ...row, reason: reasonOf(problem) });
    }
  }
  return results;
}

export async function renderRecordPdf(input: {
  target: string;
  fileId?: string;
  title?: string;
  channel?: string;
  body?: string;
}): Promise<{ fileId: string; changeId: string; revision: number }> {
  const session = currentSession();
  requireSession(session);
  const fileId = input.fileId || `PDF-${crypto.randomUUID().slice(0, 12).toUpperCase()}`;
  const key = `doc-render:${crypto.randomUUID()}`;
  const payload: Record<string, unknown> = { target: input.target };
  if (input.title) payload.title = input.title;
  if (input.channel) payload.channel = input.channel;
  if (input.body) payload.body = input.body;
  const answer = await request<Accepted>(
    `/v1/protocols/document.render/1/render/${encodeURIComponent(fileId)}`,
    {
      headers: { "Idempotency-Key": key },
      body: payload,
    },
  );
  requireSession(session);
  if (!answer.record) throw refusal(200, answer);
  const scopes = ["owner:files"];
  const [targetType] = input.target.split("/");
  const types = ["files.file", ...(targetType ? [targetType] : [])];
  if (input.channel) {
    scopes.push("messages", "owner:work", `channel:${input.channel}`);
    types.push("work.message", "work.channel");
  }
  changedScopes(types, scopes);
  return {
    fileId: answer.record.submission?.target?.id || fileId,
    changeId: answer.record.changeId,
    revision: answer.record.revision,
  };
}

export async function applyEditProposal(input: {
  engine: string;
  id: string;
  key?: string;
  step?: string;
}): Promise<Api.CompositeAnswer> {
  const session = currentSession();
  requireSession(session);
  const body: Api.ApplyEditsRequest = {
    key: input.key || `proposal-apply:${input.id}:${crypto.randomUUID()}`,
    ...(input.step ? { step: input.step } : {}),
  };
  const answer = await request<Api.CompositeAnswer>(
    `/v1/capabilities/calls/${encodeURIComponent(input.engine)}/${encodeURIComponent(input.id)}/edits`,
    { body },
  );
  requireSession(session);
  changed();
  return answer;
}
