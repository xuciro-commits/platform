import type { Api } from "./contract";
import { readObservation } from "./observations";
import { subscribeChangeDeltas, useRead } from "./read";
import { HostRefusal, reasonOf, request } from "./request";
import { currentSession, endSessionIfCurrent } from "./session";

export type CustomViewSurface = "list" | "record" | "canvas";

export type CustomViewActRequest = {
  schema: string;
  id: string;
  payload?: Record<string, unknown>;
  expectedRevision?: number;
  interactive?: boolean;
};

export type CustomViewActFailure = {
  message: string;
  code?: string;
  currentRevision?: number;
  currentValues?: Record<string, unknown>;
};

export type CustomViewRuntimeContext = {
  surface: CustomViewSurface;
  packageId: string;
  namespace: string;
  view: string;
  digest: string;
  object: string;
  recordId?: string;
  activeId?: string | null;
  locale: string;
  dark: boolean;
  themeTokens: Record<string, string>;
  reads: string[];
  actions: string[];
  records?: Record<string, unknown>[];
  record?: Record<string, unknown>;
};

export type CustomViewSandboxOptions = {
  container: HTMLElement;
  descriptor: Api.CustomViewDescriptor;
  surface: CustomViewSurface;
  locale: string;
  dark: boolean;
  recordId?: string;
  activeId?: string | null;
  records?: Record<string, unknown>[];
  record?: Record<string, unknown>;
  observations?: Api.ObservationInfo[];
  onAct: (req: CustomViewActRequest) => Promise<unknown>;
  onSelectRecord?: (id: string) => void;
  onOpenRecord?: (id: string, type?: string) => void;
  onReady?: () => void;
  onError?: (reason: string) => void;
};

export type CustomViewSandboxHandle = {
  updateContext: (patch: Partial<CustomViewRuntimeContext>) => void;
  destroy: () => void;
};

const tokenVarNames = [
  "--color-background-body",
  "--color-background-surface",
  "--color-background-card",
  "--color-background-popover",
  "--color-background-muted",
  "--color-text-primary",
  "--color-text-secondary",
  "--color-text-accent",
  "--color-text-success",
  "--color-text-warning",
  "--color-text-error",
  "--color-border",
  "--color-border-emphasized",
  "--color-accent",
  "--color-accent-muted",
  "--color-success",
  "--color-warning",
  "--color-error",
  "--font-family-body",
  "--font-family-code",
];

export function collectThemeTokens(dark: boolean): Record<string, string> {
  const out: Record<string, string> = {};
  if (typeof window === "undefined") return out;
  const themeRoot = document.querySelector("[data-astryx-theme]") ?? document.documentElement;
  const computed = window.getComputedStyle(themeRoot);
  for (const name of tokenVarNames) {
    const val = computed.getPropertyValue(name).trim();
    if (val) out[name] = val;
  }
  if (out["--color-background-card"]) out["--color-background-elevated"] = out["--color-background-card"];
  if (out["--color-border"]) out["--color-border-primary"] = out["--color-border"];
  if (out["--color-accent"]) out["--color-accent-primary"] = out["--color-accent"];
  if (out["--color-success"]) out["--color-status-success"] = out["--color-success"];
  if (out["--color-warning"]) out["--color-status-warning"] = out["--color-warning"];
  if (out["--color-error"]) out["--color-status-error"] = out["--color-error"];
  if (out["--color-background-surface"]) out["--xirang-bg"] = out["--color-background-surface"];
  if (out["--color-background-muted"]) out["--xirang-muted"] = out["--color-background-muted"];
  if (out["--color-text-primary"]) out["--xirang-fg"] = out["--color-text-primary"];
  if (out["--color-text-secondary"]) out["--xirang-fg-muted"] = out["--color-text-secondary"];
  if (out["--color-border"]) out["--xirang-border"] = out["--color-border"];
  if (out["--color-accent"]) out["--xirang-accent"] = out["--color-accent"];
  if (out["--color-success"]) out["--xirang-success"] = out["--color-success"];
  if (out["--color-warning"]) out["--xirang-warning"] = out["--color-warning"];
  if (out["--color-error"]) out["--xirang-error"] = out["--color-error"];
  out["--xirang-scheme"] = dark ? "dark" : "light";
  return out;
}

export function useCustomViews(enabled = true) {
  return useRead<Api.CustomViewDescriptor[]>(enabled ? "/v1/custom-views" : null);
}

function parseObservationFrame(block: string): Api.ObservationStreamFrame | null {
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

export function mountCustomViewSandbox(options: CustomViewSandboxOptions): CustomViewSandboxHandle {
  const session = currentSession();
  const allowedReads = new Set<string>(options.descriptor.reads ?? []);
  if (options.descriptor.object) allowedReads.add(options.descriptor.object);
  const allowedActions = new Set<string>(options.descriptor.actions ?? []);
  let closed = false;
  let port: MessagePort | null = null;
  let frame: HTMLIFrameElement | null = null;
  let bootHandler: ((event: MessageEvent) => void) | null = null;
  const fetchAbort = new AbortController();
  const obsStreams = new Map<string, AbortController>();

  let contextSnapshot: CustomViewRuntimeContext = {
    surface: options.surface,
    packageId: options.descriptor.package,
    namespace: options.descriptor.namespace,
    view: options.descriptor.name,
    digest: options.descriptor.digest,
    object: options.descriptor.object ?? "",
    recordId: options.recordId,
    activeId: options.activeId,
    locale: options.locale,
    dark: options.dark,
    themeTokens: collectThemeTokens(options.dark),
    reads: [...allowedReads],
    actions: [...allowedActions],
    records: options.records,
    record: options.record,
  };

  const owns = () => !closed && Boolean(session) && currentSession() === session;

  const detachBoot = () => {
    if (bootHandler && typeof window !== "undefined") {
      window.removeEventListener("message", bootHandler);
      bootHandler = null;
    }
  };

  const unsubscribeChanges = subscribeChangeDeltas((types, scopes) => {
    if (!owns() || !port) return;
    if (!types || types.length === 0) {
      port.postMessage({ type: "xirang.view.changes", delta: { types: [...allowedReads], scopes } });
      return;
    }
    const matched = types.filter((typ) => allowedReads.has(typ));
    if (matched.length > 0) {
      port.postMessage({ type: "xirang.view.changes", delta: { types: matched, scopes } });
    }
  });

  const checkObservationAllowed = (app: string, name: string) => {
    const obsList = options.observations ?? [];
    if (obsList.length === 0) return true;
    const found = obsList.find(
      (item) => (item.ref.app === app && item.ref.name === name) || item.ref.name === `${app}.${name}`,
    );
    if (!found) return false;
    const targetObj = found.definition.object.name.includes(".")
      ? found.definition.object.name
      : `${found.definition.object.app}.${found.definition.object.name}`;
    return allowedReads.has(targetObj) || allowedReads.has(found.definition.object.name);
  };

  const openObservationSubscription = (app: string, name: string, records: string[]) => {
    if (!owns() || !session?.token || !session?.tenant) {
      throw new Error("Workspace session is inactive");
    }
    if (!app || !name || !checkObservationAllowed(app, name)) {
      const err = new Error(`Observation ${app}/${name} is outside this custom view's authorized reads`);
      Object.assign(err, { code: "POLICY_DENIED" });
      throw err;
    }
    const cleanIds = Array.from(new Set(records.map((r) => String(r).trim()).filter(Boolean))).slice(0, 64);
    if (cleanIds.length === 0) return { subscribed: 0 };
    const streamKey = `${app}/${name}`;
    obsStreams.get(streamKey)?.abort();
    const ctrl = new AbortController();
    obsStreams.set(streamKey, ctrl);
    const query = new URLSearchParams({ app, name, records: cleanIds.join(",") });
    void (async () => {
      try {
        const res = await fetch(`/v1/observations/stream?${query}`, {
          headers: { authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant },
          signal: ctrl.signal,
        });
        if (!owns()) return;
        if (res.status === 401) {
          endSessionIfCurrent(session);
          return;
        }
        if (!res.ok || !res.body) return;
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";
        for (;;) {
          const { done, value } = await reader.read();
          if (done || !owns()) break;
          buffer += decoder.decode(value, { stream: true });
          for (let idx = buffer.indexOf("\n\n"); idx >= 0; idx = buffer.indexOf("\n\n")) {
            const chunk = buffer.slice(0, idx);
            buffer = buffer.slice(idx + 2);
            const parsed = parseObservationFrame(chunk);
            if (parsed && port) {
              port.postMessage({ type: "xirang.view.observation", frame: parsed });
            }
          }
        }
      } catch {
        return;
      }
    })();
    return { subscribed: cleanIds.length };
  };

  const handleCall = async (kind: string, payload: Record<string, unknown>) => {
    if (!owns()) throw new Error("Workspace session changed");
    switch (kind) {
      case "readRecords": {
        const targetType = String(payload.type || contextSnapshot.object || "").trim();
        if (!targetType || !allowedReads.has(targetType)) {
          const err = new Error(`Custom view is not authorized to read object type ${targetType || "(empty)"}`);
          Object.assign(err, { code: "POLICY_DENIED" });
          throw err;
        }
        const params = new URLSearchParams();
        const limit = typeof payload.limit === "number" ? Math.min(Math.max(1, Math.trunc(payload.limit)), 200) : 100;
        params.set("limit", String(limit));
        params.set("actions", "1");
        if (typeof payload.offset === "number" && payload.offset > 0) params.set("offset", String(Math.trunc(payload.offset)));
        if (typeof payload.search === "string" && payload.search.trim()) params.set("search", payload.search.trim());
        if (Array.isArray(payload.domain) && payload.domain.length > 0) params.set("domain", JSON.stringify(payload.domain));
        if (typeof payload.sort === "string" && payload.sort.trim()) params.set("sort", payload.sort.trim());
        return request<Api.RecordPage>(`/v1/records/${encodeURIComponent(targetType)}?${params}`);
      }
      case "readRecord": {
        const targetType = String(payload.type || contextSnapshot.object || "").trim();
        const targetId = String(payload.id || contextSnapshot.recordId || "").trim();
        if (!targetType || !allowedReads.has(targetType)) {
          const err = new Error(`Custom view is not authorized to read object type ${targetType || "(empty)"}`);
          Object.assign(err, { code: "POLICY_DENIED" });
          throw err;
        }
        if (!targetId) throw new Error("readRecord requires a record id");
        return request<Api.RecordView>(`/v1/records/${encodeURIComponent(targetType)}/${encodeURIComponent(targetId)}`);
      }
      case "readObservation": {
        const app = String(payload.app || "build").trim();
        const name = String(payload.name || "").trim();
        if (!name || !checkObservationAllowed(app, name)) {
          const err = new Error(`Observation ${app}/${name} is outside this custom view's authorized reads`);
          Object.assign(err, { code: "POLICY_DENIED" });
          throw err;
        }
        const body = (payload.body && typeof payload.body === "object" ? payload.body : {}) as Api.ObservationRead;
        return readObservation(app, name, body);
      }
      case "subscribeObservations": {
        const app = String(payload.app || "build").trim();
        const name = String(payload.name || "").trim();
        const recs = Array.isArray(payload.records) ? payload.records.map(String) : [];
        return openObservationSubscription(app, name, recs);
      }
      case "act": {
        const schema = String(payload.schema || "").trim();
        const id = String(payload.id || contextSnapshot.recordId || "").trim();
        if (!schema || !allowedActions.has(schema)) {
          const err = new Error(`Action ${schema || "(empty)"} is not declared in this custom view's action allowlist`);
          Object.assign(err, { code: "UNDECLARED_ACTION" });
          throw err;
        }
        return options.onAct({
          schema,
          id,
          payload: payload.payload && typeof payload.payload === "object" ? (payload.payload as Record<string, unknown>) : undefined,
          expectedRevision: typeof payload.expectedRevision === "number" ? payload.expectedRevision : undefined,
          interactive: typeof payload.interactive === "boolean" ? payload.interactive : undefined,
        });
      }
      case "selectRecord": {
        const id = String(payload.id || "").trim();
        if (id) options.onSelectRecord?.(id);
        return { selected: id };
      }
      case "openRecord": {
        const id = String(payload.id || "").trim();
        const typ = typeof payload.type === "string" ? payload.type.trim() : undefined;
        if (id) options.onOpenRecord?.(id, typ);
        return { opened: id };
      }
      default: {
        const err = new Error(`Unsupported host bridge method ${kind}`);
        Object.assign(err, { code: "UNSUPPORTED_METHOD" });
        throw err;
      }
    }
  };

  const boot = async () => {
    if (!session?.token || !session?.tenant) {
      options.onError?.("Sign in to load this view.");
      return;
    }
    const url = `/v1/custom-views/${encodeURIComponent(options.descriptor.package)}/${encodeURIComponent(options.descriptor.name)}/${encodeURIComponent(options.descriptor.digest)}`;
    try {
      const response = await fetch(url, {
        headers: {
          authorization: `Bearer ${session.token}`,
          "Platform-Tenant": session.tenant,
          "Accept-Language": options.locale || "en",
        },
        signal: fetchAbort.signal,
      });
      if (!owns()) return;
      if (response.status === 401) {
        endSessionIfCurrent(session);
        return;
      }
      if (!response.ok) {
        let message = `HTTP ${response.status}`;
        try {
          const body = (await response.json()) as { error?: { message?: string } | string };
          if (typeof body.error === "string" && body.error) message = body.error;
          else if (body.error && typeof body.error === "object" && body.error.message) message = body.error.message;
        } catch {
          message = `HTTP ${response.status}`;
        }
        options.onError?.(message);
        return;
      }
      const headerDigest = response.headers.get("X-Platform-View-Digest") ?? "";
      if (headerDigest !== options.descriptor.digest) {
        options.onError?.("Custom view artifact digest verification failed.");
        return;
      }
      const htmlDoc = await response.text();
      if (!owns()) return;

      const iframe = document.createElement("iframe");
      iframe.setAttribute("sandbox", "allow-scripts");
      iframe.setAttribute("referrerpolicy", "no-referrer");
      iframe.dataset.customView = `${options.descriptor.package}/${options.descriptor.name}`;
      iframe.dataset.customSurface = options.surface;
      iframe.title = options.descriptor.title || options.descriptor.name;
      iframe.style.width = "100%";
      iframe.style.height = "100%";
      iframe.style.border = "0";
      iframe.style.display = "block";
      iframe.srcdoc = htmlDoc;

      const channel = new MessageChannel();
      port = channel.port1;
      port.onmessage = (event) => {
        if (!owns() || !port) return;
        const msg = event.data as { type?: string; id?: string; kind?: string; payload?: Record<string, unknown> } | null;
        if (!msg || typeof msg !== "object") return;
        if (msg.type === "xirang.view.ready") {
          options.onReady?.();
          return;
        }
        if (msg.type === "xirang.view.call" && typeof msg.id === "string" && typeof msg.kind === "string") {
          const callId = msg.id;
          void handleCall(msg.kind, msg.payload ?? {}).then(
            (result) => {
              if (owns() && port) port.postMessage({ type: "xirang.view.reply", id: callId, ok: true, result });
            },
            (problem: unknown) => {
              if (!owns() || !port) return;
              const typed = problem as Partial<CustomViewActFailure> & { reasonCode?: string };
              const code = typed.code ?? (problem instanceof HostRefusal ? problem.reasonCode || "HOST_REFUSED" : "BRIDGE_REFUSED");
              port.postMessage({
                type: "xirang.view.reply",
                id: callId,
                ok: false,
                error: typed.message || reasonOf(problem),
                code,
                currentRevision: typed.currentRevision,
                currentValues: typed.currentValues,
              });
            },
          );
        }
      };
      port.start();

      let portSent = false;
      const transferPort = () => {
        if (portSent || !owns() || !iframe.contentWindow) return;
        portSent = true;
        detachBoot();
        iframe.contentWindow.postMessage({ type: "xirang.view.init", context: contextSnapshot }, "*", [channel.port2]);
      };

      bootHandler = (event: MessageEvent) => {
        if (!owns() || event.source !== iframe.contentWindow) return;
        const data = event.data as { type?: string } | null;
        if (data && typeof data === "object" && data.type === "xirang.view.boot") {
          transferPort();
        }
      };
      window.addEventListener("message", bootHandler);
      iframe.addEventListener("load", transferPort, { once: true });

      options.container.replaceChildren(iframe);
      frame = iframe;
    } catch (problem) {
      if (!owns()) return;
      options.onError?.(reasonOf(problem));
    }
  };

  void boot();

  return {
    updateContext: (patch) => {
      if (!owns()) return;
      const nextDark = patch.dark ?? contextSnapshot.dark;
      contextSnapshot = {
        ...contextSnapshot,
        ...patch,
        dark: nextDark,
        themeTokens: collectThemeTokens(nextDark),
        reads: [...allowedReads],
        actions: [...allowedActions],
      };
      if (port) {
        port.postMessage({ type: "xirang.view.context", context: contextSnapshot });
      }
    },
    destroy: () => {
      if (closed) return;
      closed = true;
      detachBoot();
      unsubscribeChanges();
      fetchAbort.abort();
      for (const ctrl of obsStreams.values()) ctrl.abort();
      obsStreams.clear();
      try {
        port?.close();
      } catch {
        port = null;
      }
      port = null;
      if (frame && frame.parentNode) frame.parentNode.removeChild(frame);
      frame = null;
    },
  };
}
