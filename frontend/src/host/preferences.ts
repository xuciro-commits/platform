import type { Api } from "./contract";
import { changedScopes } from "./read";
import { refusal, request } from "./request";
import { currentSession, requireSession, type Session } from "./session";

type Identity = { tenantId: string; principalId: string };
type Declaration = { dataClass: string; authorityId: string };
type Accepted = { record?: { revision: number; changeId: string; submission?: { target?: { id?: string } } }; error?: { code?: string; message?: string } };

type SessionCatalog = {
  session: Session | null;
  identity?: Promise<Identity>;
  declarations?: Promise<Declaration[]>;
  actions?: Promise<Api.Action[]>;
};

type PendingWrite = {
  session: Session;
  schema: string;
  targetType: string;
  targetId: string;
  payload: Record<string, unknown>;
  timer: number;
};

let metaCache: SessionCatalog | undefined;
const pendingWrites = new Map<string, PendingWrite>();
const recentWrites = new Map<string, number>();
const keepaliveBytes = 32_000;
const defaultDebounceMs = 1200;
const defaultGraceMs = 4500;
let lifecycleBound = false;

function writeKey(tenant: string, schema: string, targetId: string) {
  return `${tenant}:${schema}:${targetId}`;
}

function catalogFor(session: Session | null) {
  requireSession(session);
  if (!metaCache || metaCache.session !== session) metaCache = { session };
  const active = metaCache;
  if (!active.identity) {
    const loading = request<Identity>("/v1/me").catch((err) => {
      if (active.identity === loading) active.identity = undefined;
      throw err;
    });
    active.identity = loading;
  }
  if (!active.declarations) {
    const loading = request<Declaration[]>("/v1/declarations").catch((err) => {
      if (active.declarations === loading) active.declarations = undefined;
      throw err;
    });
    active.declarations = loading;
  }
  if (!active.actions) {
    const loading = request<Api.Action[]>("/v1/actions").catch((err) => {
      if (active.actions === loading) active.actions = undefined;
      throw err;
    });
    active.actions = loading;
  }
  return active as SessionCatalog & {
    identity: Promise<Identity>;
    declarations: Promise<Declaration[]>;
    actions: Promise<Api.Action[]>;
  };
}

async function commitPreference(entry: PendingWrite) {
  const session = currentSession();
  if (!session || session !== entry.session) return;
  const key = writeKey(session.tenant, entry.schema, entry.targetId);
  recentWrites.set(key, Date.now());
  try {
    const meta = catalogFor(session);
    const [identity, declarations, actions] = await Promise.all([meta.identity, meta.declarations, meta.actions]);
    if (currentSession() !== session) return;
    const action = actions.find((candidate) => candidate.schema === entry.schema);
    const authority = declarations.find((declaration) => declaration.dataClass === entry.targetType)?.authorityId ?? "";
    if (!action || !authority) return;
    const bytes = new TextEncoder().encode(JSON.stringify(entry.payload));
    const answer = await request<Accepted>("/v1/submissions", {
      keepalive: bytes.length < keepaliveBytes,
      headers: action.schemaVersion ? { "Platform-Schema-Version": action.schemaVersion.version } : {},
      body: {
        tenantId: identity.tenantId,
        principalId: identity.principalId,
        authority,
        target: { type: entry.targetType, id: entry.targetId },
        schema: { name: entry.schema, version: action.schemaVersion?.family ?? 1 },
        idempotencyKey: crypto.randomUUID(),
        payload: btoa(String.fromCharCode(...bytes)),
      },
    });
    if (currentSession() !== session) return;
    if (!answer.record) throw refusal(200, answer);
    recentWrites.set(key, Date.now());
    const scopes = entry.targetType === "platform.profile" ? ["owner:platform"] : undefined;
    changedScopes([entry.targetType], scopes);
  } catch {
    return;
  }
}

function bindLifecycleFlush() {
  if (lifecycleBound || typeof window === "undefined") return;
  lifecycleBound = true;
  const onHidden = () => {
    if (typeof document !== "undefined" && document.visibilityState === "hidden") {
      flushPreferenceWrites();
    }
  };
  window.addEventListener("visibilitychange", onHidden);
  window.addEventListener("pagehide", flushPreferenceWrites);
}

export function flushPreferenceWrites() {
  for (const [key, entry] of pendingWrites) {
    if (typeof window !== "undefined") window.clearTimeout(entry.timer);
    pendingWrites.delete(key);
    void commitPreference(entry);
  }
}

export function schedulePreferenceWrite(options: {
  schema: string;
  targetType: string;
  targetId: string;
  payload: Record<string, unknown>;
  delayMs?: number;
}) {
  const session = currentSession();
  if (!session || !session.tenant || !options.targetId) return;
  bindLifecycleFlush();
  const key = writeKey(session.tenant, options.schema, options.targetId);
  const existing = pendingWrites.get(key);
  if (existing && typeof window !== "undefined") {
    window.clearTimeout(existing.timer);
  }
  const mergedPayload = existing ? { ...existing.payload, ...options.payload } : { ...options.payload };
  recentWrites.set(key, Date.now());
  const delay = options.delayMs ?? defaultDebounceMs;
  const timer = typeof window !== "undefined"
    ? window.setTimeout(() => {
        const current = pendingWrites.get(key);
        if (!current) return;
        pendingWrites.delete(key);
        void commitPreference(current);
      }, delay)
    : 0;
  const nextEntry: PendingWrite = {
    session,
    schema: options.schema,
    targetType: options.targetType,
    targetId: options.targetId,
    payload: mergedPayload,
    timer,
  };
  if (typeof window === "undefined") {
    void commitPreference(nextEntry);
    return;
  }
  pendingWrites.set(key, nextEntry);
}

export function isPreferenceWriteRecent(schema: string, targetId: string, graceMs = defaultGraceMs): boolean {
  const session = currentSession();
  if (!session || !session.tenant || !targetId) return false;
  const key = writeKey(session.tenant, schema, targetId);
  if (pendingWrites.has(key)) return true;
  const last = recentWrites.get(key);
  return typeof last === "number" && Date.now() - last < graceMs;
}

export function readLocalPreference<T>(storageKey: string): T | undefined {
  if (!storageKey || typeof window === "undefined") return undefined;
  try {
    const raw = localStorage.getItem(storageKey);
    if (!raw) return undefined;
    return JSON.parse(raw) as T;
  } catch {
    return undefined;
  }
}

export function writeLocalPreference<T>(storageKey: string, value: T | undefined) {
  if (!storageKey || typeof window === "undefined") return;
  try {
    if (value === undefined) localStorage.removeItem(storageKey);
    else localStorage.setItem(storageKey, JSON.stringify(value));
  } catch {
    return;
  }
}
