import { type App, type NavItem, pathOf, visibleObjectEntries } from "./apps";
import type { Api } from "./host";

export type PrimaryHubMeta = {
  primaryHub?: boolean;
  primaryHubMode?: "auto" | "object" | "off";
  primaryHubLimit?: number;
  primaryHubSource?: string;
};

export type PrimaryHubMatch = {
  entry: NavItem;
  entity: Api.EntityInfo;
  basePath: string;
  limit: number;
  source: "policy" | "declared" | "inferred";
};

export function readPrimaryHubMeta(view: unknown): PrimaryHubMeta {
  return view && typeof view === "object" && !Array.isArray(view) ? (view as PrimaryHubMeta) : {};
}

export function inferPrimaryHub(app: App, entities: Api.EntityInfo[]): PrimaryHubMatch | undefined {
  if (app.group !== "installed" || entities.length === 0) return undefined;
  const entries = visibleObjectEntries(app);
  const operational = new Set(
    entities.filter((e) => (e.lifecycle?.states?.length ?? 0) >= 2 || Boolean(e.ledger)).map((e) => e.type),
  );
  const childOfAnySet = new Set<string>();
  for (const candidate of entities) {
    for (const s of candidate.sets ?? []) {
      if (s.direction === "inverse" && s.object && s.object !== candidate.type) {
        childOfAnySet.add(s.object);
      }
    }
  }
  let best: { entry: NavItem; entity: Api.EntityInfo; score: number; limit: number } | undefined;
  for (const entry of entries) {
    const entity = entities.find((candidate) => candidate.type === entry.object);
    if (!entity || entity.ledger || childOfAnySet.has(entity.type)) continue;
    const states = entity.lifecycle?.states ?? [];
    const statesCount = states.length;
    const startsInDraft = entity.lifecycle?.initial === "draft" || states[0]?.name === "draft";
    const isTransactional =
      startsInDraft ||
      statesCount >= 3 ||
      (statesCount >= 2 && entity.fields.some((f) => f.type === "money" && !f.readOnly));
    if (isTransactional) continue;
    const declaredOpSets = (entity.sets ?? []).filter(
      (s) => s.direction === "inverse" && s.object !== entity.type && operational.has(s.object),
    );
    if (declaredOpSets.length === 0) continue;
    const childTypes = new Set<string>(declaredOpSets.map((s) => s.object));
    for (const candidate of entities) {
      if (candidate.type === entity.type || !operational.has(candidate.type)) continue;
      if (candidate.fields.some((f) => f.type === "reference" && f.ref === entity.type)) {
        childTypes.add(candidate.type);
      }
    }
    const meta = readPrimaryHubMeta(entity.view);
    const limit = meta.primaryHubLimit && meta.primaryHubLimit >= 1 ? meta.primaryHubLimit : 12;
    const score = childTypes.size * 10 + declaredOpSets.length * 3;
    if (!best || score > best.score) best = { entry, entity, score, limit };
  }
  return best
    ? { entry: best.entry, entity: best.entity, basePath: pathOf(app, best.entry), limit: best.limit, source: "inferred" }
    : undefined;
}

export function resolvePrimaryHub(app: App, entities: Api.EntityInfo[]): PrimaryHubMatch | undefined {
  if (app.group !== "installed" || entities.length === 0) return undefined;
  let allDisabledByPolicy = false;
  let hasPolicyAuto = false;
  for (const entry of visibleObjectEntries(app)) {
    const entity = entities.find((candidate) => candidate.type === entry.object);
    if (!entity) continue;
    const meta = readPrimaryHubMeta(entity.view);
    const limit = meta.primaryHubLimit && meta.primaryHubLimit >= 1 ? meta.primaryHubLimit : 12;
    if (meta.primaryHubMode === "off") {
      allDisabledByPolicy = true;
      continue;
    }
    if (meta.primaryHubMode === "auto") hasPolicyAuto = true;
    if (meta.primaryHub === true) {
      return {
        entry,
        entity,
        basePath: pathOf(app, entry),
        limit,
        source: meta.primaryHubSource === "policy" ? "policy" : "declared",
      };
    }
  }
  if (allDisabledByPolicy) return undefined;
  const inferred = inferPrimaryHub(app, entities);
  if (!inferred || readPrimaryHubMeta(inferred.entity.view).primaryHub === false) return undefined;
  return hasPolicyAuto ? { ...inferred, source: "policy" } : inferred;
}
