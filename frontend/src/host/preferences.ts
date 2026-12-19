import { currentSession, type Session } from "./session";
import { submitPreferenceBySchema } from "./write";

type PendingWrite = {
  session: Session;
  schema: string;
  targetType: string;
  targetId: string;
  payload: Record<string, unknown>;
  timer: number;
};

const pendingWrites = new Map<string, PendingWrite>();
const recentWrites = new Map<string, number>();
const defaultDebounceMs = 1200;
const defaultGraceMs = 4500;
let lifecycleBound = false;

function writeKey(tenant: string, schema: string, targetId: string) {
  return `${tenant}:${schema}:${targetId}`;
}

async function commitPreference(entry: PendingWrite) {
  const session = currentSession();
  if (!session || session !== entry.session) return;
  const key = writeKey(session.tenant, entry.schema, entry.targetId);
  recentWrites.set(key, Date.now());
  try {
    const ok = await submitPreferenceBySchema(session, entry.schema, entry.targetType, entry.targetId, entry.payload);
    if (ok) recentWrites.set(key, Date.now());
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
