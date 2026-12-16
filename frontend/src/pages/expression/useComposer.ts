import { useEffect, useRef, useState } from "react";
import { type Api, type Session, reasonOf, reread, send, useRead, useSession } from "../../host";
import { generateView } from "../../host/viewGeneration";
import { composeRequest, type Plan, planState, restorePlan, validatePlan } from "../../host/viewPlan";
import { t } from "../../i18n";
import { type Field, initialPlan, type Surface } from "./data";

type Snapshot = { plan: Plan; source: "model" | "manual" | "local" | "saved" };
type History = { past: Snapshot[]; now: Snapshot; future: Snapshot[] };
type Base = { revision: number; plan?: Plan };
const drafts = new WeakMap<Session, Map<string, { base: Base; now: Snapshot; title: string }>>();
const initial = (now: Snapshot): History => ({ past: [], now, future: [] });

export type SavedLayout = Pick<Api.SavedView, "id" | "title" | "state" | "revision">;

export type Workspace = Surface & {
  fields: Field[];
  id: string;
  saved?: SavedLayout;
  seed?: Plan;
  onSaved: (saved: SavedLayout) => void;
  canLoad: boolean;
  cacheKey: string;
};

export function useComposer({ id, fields, described, saved, canLoad, cacheKey, seed, onSaved }: Workspace) {
  const session = useSession();
  const actions = useRead<Api.Action[]>("/v1/actions");
  const saveAction = actions.status === "ready" ? actions.data.find(a => a.schema === "work.view.save") : undefined;
  const models = useRead<Api.ModelSelection>("/v1/ai/model-selection?purpose=generation");
  const model = models.status === "ready" && models.data.resolvedDefault ? models.data : undefined;
  const [cached] = useState(() => {
    const draft = canLoad && session && drafts.get(session)?.get(cacheKey);
    return draft && validatePlan(draft.now.plan, fields) ? draft : undefined;
  });
  const [base, setBase] = useState<Base>(() => cached?.base ?? { revision: saved?.revision ?? 0, plan: saved && restorePlan(saved.state, fields) });
  const [history, setHistory] = useState<History>(() => {
    if (cached) return initial(cached.now);
    if (base.plan) return initial({ plan: base.plan, source: "saved" });
    return initial({ plan: seed ?? initialPlan(fields, described), source: "local" });
  });
  const { past, now, future } = history;
  const [instruction, setInstruction] = useState("");
  const [title, rename] = useState(cached?.title ?? saved?.title ?? "");
  const [working, setWorking] = useState<"model" | "saving" | "">("");
  const [failure, fail] = useState("");
  const controller = useRef<AbortController | null>(null);
  const conflict = (saved?.revision ?? 0) > base.revision;
  const dirty = JSON.stringify(base.plan) !== JSON.stringify(now.plan) || title.trim() !== (saved?.title ?? "");

  function remember(plan: Snapshot, name: string) {
    if (!session) return;
    if (base.plan && JSON.stringify(plan.plan) === JSON.stringify(base.plan) && name === (saved?.title ?? "")) {
      drafts.get(session)?.delete(cacheKey);
      return;
    }
    let map = drafts.get(session);
    if (!map) drafts.set(session, map = new Map());
    if (map.size >= 24 && !map.has(cacheKey)) map.delete(map.keys().next().value!);
    map.set(cacheKey, { base, now: plan, title: name });
  }

  function update(next: History) {
    fail("");
    setHistory(next);
    remember(next.now, title);
  }

  function setTitle(name: string) {
    rename(name);
    remember(now, name);
  }

  function change(plan: Plan, source: Snapshot["source"] = "manual") {
    if (!validatePlan(plan, fields)) {
      fail(t("Check for duplicate blocks or unavailable fields."));
      return;
    }
    if (JSON.stringify(now.plan) === JSON.stringify(plan)) update({ ...history, now: { plan, source } });
    else update({ past: [...past.slice(-11), now], now: { plan, source }, future: [] });
  }

  async function generate() {
    if (!model || controller.current || working || conflict) return;
    const running = new AbortController();
    controller.current = running;
    setWorking("model");
    fail("");
    const deadline = window.setTimeout(() => {
      if (controller.current !== running) return;
      stop();
      fail(t("Generation timed out. Your layout is unchanged."));
    }, 24000);
    try {
      const body = composeRequest(model, described.type, fields, instruction, now.plan, {
        display: described.entity.display, lifecycle: described.lifecycle?.field,
      });
      const plan = await generateView(body, fields, running.signal);
      if (running.signal.aborted) return;
      change(plan, "model");
      setInstruction("");
    } catch (error) {
      if (!running.signal.aborted) fail(reasonOf(error));
    } finally {
      window.clearTimeout(deadline);
      if (controller.current === running) {
        controller.current = null;
        setWorking("");
      }
    }
  }

  function stop() {
    controller.current?.abort();
    controller.current = null;
    setWorking("");
  }

  useEffect(() => () => { controller.current?.abort(); }, []);
  async function save() {
    if (!saveAction || !canLoad || !dirty || working || conflict || !title.trim()) return;
    setWorking("saving");
    fail("");
    try {
      const state = planState(now.plan, fields);
      const result = await send(saveAction, id, { entity: described.type, title: title.trim(), state }, base.revision);
      setBase({ revision: result.revision, plan: now.plan });
      onSaved({ id, title: title.trim(), state, revision: result.revision });
      if (session) drafts.get(session)?.delete(cacheKey);
    } catch (error) {
      reread();
      fail(reasonOf(error));
    } finally {
      setWorking("");
    }
  }

  function reload() {
    if (!saved) return;
    stop();
    const plan = restorePlan(saved.state, fields);
    setBase({ revision: saved.revision, plan });
    rename(saved.title);
    fail("");
    if (session) drafts.get(session)?.delete(cacheKey);
    setHistory(initial(plan ? { plan, source: "saved" } : { plan: seed ?? initialPlan(fields, described), source: "local" }));
  }

  const previous = past.at(-1);
  const next = future.at(0);
  return {
    plan: now.plan, source: now.source, working, failure, dirty, conflict, save, stop, generate, change, reload,
    canSave: canLoad && Boolean(saveAction) && !conflict && Boolean(title.trim()),
    title, setTitle,
    unavailable: models.status !== "loading" && !model,
    model, instruction, setInstruction, stale: Boolean(base.revision && !base.plan),
    undo: previous && (() => update({ past: past.slice(0, -1), now: previous, future: [now, ...future] })),
    redo: next && (() => update({ past: [...past, now], now: next, future: future.slice(1) })),
    reset: base.plan && dirty && !conflict ? reload : undefined,
  };
}
