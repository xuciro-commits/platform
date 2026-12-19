import type { Api } from "../host";
import { t } from "../i18n";
import { resolveAppHue, resolveEntityHue, type CategoricalHue } from "../semantic/palette";

export type ErViewMode = "galaxy" | "domain" | "focus";
export type ErDensity = "compact" | "standard" | "all";
export type ErDirection = "RIGHT" | "DOWN";
export type ErRelationKind = "composition" | "extends" | "required_ref" | "optional_ref";

export type ErDomainSummary = {
  id: string;
  title: string;
  description: string;
  icon: string;
  hue: CategoricalHue;
  entityTypes: string[];
  hubTypes: string[];
  internalEdgeCount: number;
  inboundEdgeCount: number;
  outboundEdgeCount: number;
  ledgerCount: number;
  lifecycleCount: number;
};

export type ErRelation = {
  id: string;
  source: string;
  target: string;
  fieldName: string;
  fieldTitle: string;
  kind: ErRelationKind;
  cardinality: "1:N" | "1:0..1" | "N:1" | "N:0..1";
  required: boolean;
  crossDomain: boolean;
};

export type ErDomainBundle = {
  id: string;
  sourceDomain: string;
  targetDomain: string;
  count: number;
  sampleFields: string[];
};

export type ErFieldRow = {
  name: string;
  title: string;
  badge: string;
  badgeTone: "neutral" | "accent" | "success" | "warning" | "purple";
  required: boolean;
  isDisplay: boolean;
  isLifecycle: boolean;
  isConserved: boolean;
  refTarget?: string;
  refTargetTitle?: string;
  provenance?: Api.FieldInfo["provenance"];
};

export type ErEntitySummary = {
  entity: Api.EntityInfo;
  type: string;
  title: string;
  domainId: string;
  domainTitle: string;
  hue: CategoricalHue;
  icon: string;
  archetype: "ledger" | "aggregate" | "detail" | "extension" | "stateful" | "master";
  centrality: number;
  pkFieldName: string;
  pkFieldTitle: string;
  fkRows: ErFieldRow[];
  attributeRows: ErFieldRow[];
  allFieldRows: ErFieldRow[];
  outgoing: ErRelation[];
  incoming: ErRelation[];
  selfRefs: ErFieldRow[];
  actionCount: number;
  stateCount: number;
  conservedFields: Set<string>;
};

export type ErCatalog = {
  entitiesByType: Map<string, ErEntitySummary>;
  domains: ErDomainSummary[];
  domainsById: Map<string, ErDomainSummary>;
  relations: ErRelation[];
  domainBundles: ErDomainBundle[];
  actionsByTarget: Map<string, Api.Action[]>;
  totalEntities: number;
  totalRelations: number;
  totalActions: number;
};

export const ER_ENTITY_WIDTH = 296;
export const ER_DOMAIN_WIDTH = 304;
export const ER_HEADER_HEIGHT = 56;
export const ER_PK_ROW_HEIGHT = 30;
export const ER_FK_ROW_HEIGHT = 28;
export const ER_ATTR_ROW_HEIGHT = 26;
export const ER_EXPAND_ROW_HEIGHT = 28;
export const ER_FOOTER_HEIGHT = 32;
export const ER_SECTION_DIVIDER = 1;

function resolvePresetDomainMeta(ns: string): { title: string; icon: string; desc: string } | undefined {
  const key = ns.replace(/-/g, "_");
  if (key === "build") {
    return {
      title: t("Platform Studio & Metadata"),
      icon: "puzzle-piece",
      desc: t("Declarative projects, ontology drafts, workflows, decision tables, releases and test plans."),
    };
  }
  if (key === "core") {
    return {
      title: t("Kernel & Governance"),
      icon: "shield-check",
      desc: t("Workspace identity, approvals, tasks, connections, AI governance and runtime policies."),
    };
  }
  return undefined;
}

function namespaceOf(entity: Api.EntityInfo): string {
  if (entity.type.includes(".")) return entity.type.split(".")[0];
  if (entity.app) return entity.app;
  return "core";
}

function formatFallbackNamespace(ns: string): string {
  return ns.replace(/[_-]+/g, " ").replace(/\b\w/g, (ch) => ch.toUpperCase());
}

function isDerivedLookupField(field: Api.FieldInfo): boolean {
  return field.provenance === "from" || Boolean(field.fromField);
}

function describeFieldBadge(
  field: Api.FieldInfo,
  isLifecycle: boolean,
  isConserved: boolean,
): { badge: string; tone: ErFieldRow["badgeTone"] } {
  if (isConserved) return { badge: t("Ledger"), tone: "success" };
  if (field.provenance === "live") return { badge: t("Live fx"), tone: "purple" };
  if (field.provenance === "formula") return { badge: t("Formula"), tone: "purple" };
  if (isDerivedLookupField(field)) return { badge: t("Derived"), tone: "neutral" };
  if (isLifecycle) return { badge: t("State"), tone: "accent" };
  if (field.type === "quantity") return { badge: field.dimension ? t(field.dimension) : t("Quantity"), tone: "accent" };
  if (field.type === "money") return { badge: t("Money"), tone: "success" };
  if (field.type === "choice") return { badge: t("Enum"), tone: "neutral" };
  if (field.type === "member") return { badge: t("Member"), tone: "neutral" };
  if (field.type === "date" || field.type === "datetime") return { badge: t("Date"), tone: "neutral" };
  if (field.type === "integer" || field.type === "decimal" || field.type === "float") return { badge: t("Numeric"), tone: "neutral" };
  if (field.type === "boolean") return { badge: t("Flag"), tone: "neutral" };
  if (field.type === "lines") return { badge: t("Lines"), tone: "warning" };
  if (field.type === "attachment") return { badge: t("File"), tone: "neutral" };
  return { badge: t("String"), tone: "neutral" };
}

const NON_DETAIL_LINE_NOUNS = new Set([
  "pipeline", "guideline", "deadline", "baseline", "airline",
  "online", "outline", "timeline", "hotline",
]);

function isDetailLineEntity(entity: Api.EntityInfo): boolean {
  const noun = (entity.type.split(".").pop() ?? entity.type).toLowerCase();
  if (NON_DETAIL_LINE_NOUNS.has(noun)) return false;
  return (
    noun.endsWith("_line") ||
    noun.endsWith("_item") ||
    noun.endsWith("_entry") ||
    noun.endsWith("_leg") ||
    noun.endsWith("_row") ||
    noun.endsWith("_step") ||
    (noun.length > 4 && (noun.endsWith("line") || noun.endsWith("step") || noun.endsWith("leg")))
  );
}

export function buildErCatalog(
  entities: readonly Api.EntityInfo[],
  applications: readonly Api.ApplicationView[],
  actions: readonly Api.Action[],
): ErCatalog {
  const appByNamespace = new Map<string, Api.ApplicationView>();
  for (const app of applications) {
    if (app.app && !appByNamespace.has(app.app)) appByNamespace.set(app.app, app);
    if (app.name && !appByNamespace.has(app.name)) appByNamespace.set(app.name, app);
    if (app.package) {
      const pkgKey = app.package.replace(/-/g, "_");
      if (!appByNamespace.has(pkgKey)) appByNamespace.set(pkgKey, app);
    }
  }

  const actionsByTarget = new Map<string, Api.Action[]>();
  for (const act of actions) {
    if (!act.target) continue;
    const list = actionsByTarget.get(act.target) ?? [];
    list.push(act);
    actionsByTarget.set(act.target, list);
  }

  const entityRawByType = new Map<string, Api.EntityInfo>();
  for (const ent of entities) entityRawByType.set(ent.type, ent);

  const compositionPairs = new Set<string>();
  for (const ent of entities) {
    for (const set of ent.sets ?? []) {
      if (set.object && entityRawByType.has(set.object)) compositionPairs.add(`${set.object}->${ent.type}`);
    }
  }

  const resolveDomainMeta = (ns: string) => {
    const app = appByNamespace.get(ns) ?? appByNamespace.get(ns.replace(/_/g, "-"));
    const preset = resolvePresetDomainMeta(ns);
    const title = app?.title ? t(app.title) : preset ? preset.title : formatFallbackNamespace(ns);
    const description = app?.description
      ? t(app.description)
      : preset
        ? preset.desc
        : t("Declarative business object domain and reference topology.");
    const icon = app?.icon || preset?.icon || "cube";
    return { title, description, icon, hue: resolveAppHue(app?.app || ns) };
  };

  const relations: ErRelation[] = [];
  const outgoingMap = new Map<string, ErRelation[]>();
  const incomingMap = new Map<string, ErRelation[]>();
  const seenEdgeIds = new Set<string>();

  for (const ent of entities) {
    const srcDomain = namespaceOf(ent);
    if (ent.extends && entityRawByType.has(ent.extends) && ent.extends !== ent.type) {
      const dstDomain = namespaceOf(entityRawByType.get(ent.extends)!);
      const rel: ErRelation = {
        id: `${ent.type}::__extends->${ent.extends}`,
        source: ent.type,
        target: ent.extends,
        fieldName: "__extends",
        fieldTitle: t("Extends"),
        kind: "extends",
        cardinality: "1:0..1",
        required: true,
        crossDomain: srcDomain !== dstDomain,
      };
      seenEdgeIds.add(rel.id);
      relations.push(rel);
      outgoingMap.set(ent.type, [...(outgoingMap.get(ent.type) ?? []), rel]);
      incomingMap.set(ent.extends, [...(incomingMap.get(ent.extends) ?? []), rel]);
    }

    for (const field of ent.fields) {
      if (!field.ref || !entityRawByType.has(field.ref) || field.ref === ent.type) continue;
      if (isDerivedLookupField(field)) continue;
      const dstDomain = namespaceOf(entityRawByType.get(field.ref)!);
      const edgeId = `${ent.type}:${field.name}->${field.ref}`;
      if (seenEdgeIds.has(edgeId)) continue;
      seenEdgeIds.add(edgeId);

      const isComp =
        Boolean(field.inverse) ||
        compositionPairs.has(`${ent.type}->${field.ref}`) ||
        (Boolean(field.required) && isDetailLineEntity(ent) && srcDomain === dstDomain);
      const kind: ErRelationKind = isComp ? "composition" : field.required ? "required_ref" : "optional_ref";
      const cardinality: ErRelation["cardinality"] = isComp ? "1:N" : field.required ? "N:1" : "N:0..1";
      const rel: ErRelation = {
        id: edgeId,
        source: ent.type,
        target: field.ref,
        fieldName: field.name,
        fieldTitle: field.title ? t(field.title) : field.name,
        kind,
        cardinality,
        required: Boolean(field.required),
        crossDomain: srcDomain !== dstDomain,
      };
      relations.push(rel);
      outgoingMap.set(ent.type, [...(outgoingMap.get(ent.type) ?? []), rel]);
      incomingMap.set(field.ref, [...(incomingMap.get(field.ref) ?? []), rel]);
    }
  }

  const entitiesByType = new Map<string, ErEntitySummary>();
  const domainGroups = new Map<string, Api.EntityInfo[]>();

  for (const ent of entities) {
    const domainId = namespaceOf(ent);
    const domainMeta = resolveDomainMeta(domainId);
    domainGroups.set(domainId, [...(domainGroups.get(domainId) ?? []), ent]);

    const conservedFields = new Set<string>();
    for (const bal of ent.ledger?.balances ?? []) {
      for (const k of bal.keys ?? []) conservedFields.add(k);
      for (const m of bal.measures ?? []) conservedFields.add(m);
    }

    const pkField =
      ent.fields.find((f) => f.name === ent.display) ??
      ent.fields.find((f) => f.name === "code" || f.name === "number" || f.name === "name" || f.name === "title") ??
      ent.fields[0];
    const pkFieldName = pkField?.name ?? "id";
    const pkFieldTitle = pkField?.title ? t(pkField.title) : t("Identifier");
    const lifecycleField = ent.lifecycle?.field;

    const fkRows: ErFieldRow[] = [];
    const selfRefs: ErFieldRow[] = [];
    const scoredAttrs: { row: ErFieldRow; rank: number }[] = [];
    const allFieldRows: ErFieldRow[] = [];

    ent.fields.forEach((field, idx) => {
      const isDisplay = field.name === pkFieldName;
      const isLifecycle = Boolean(lifecycleField && field.name === lifecycleField);
      const isConserved = conservedFields.has(field.name);
      const derivedLookup = isDerivedLookupField(field);
      const targetEnt = field.ref ? entityRawByType.get(field.ref) : undefined;
      const { badge, tone } = describeFieldBadge(field, isLifecycle, isConserved);
      const row: ErFieldRow = {
        name: field.name,
        title: field.title ? t(field.title) : field.name,
        badge: targetEnt && !derivedLookup ? (targetEnt.title ? t(targetEnt.title) : targetEnt.type) : badge,
        badgeTone: targetEnt && !derivedLookup ? "accent" : tone,
        required: Boolean(field.required),
        isDisplay,
        isLifecycle,
        isConserved,
        refTarget: !derivedLookup ? targetEnt?.type : undefined,
        refTargetTitle: targetEnt && !derivedLookup ? (targetEnt.title ? t(targetEnt.title) : targetEnt.type) : undefined,
        provenance: field.provenance,
      };
      allFieldRows.push(row);
      if (isDisplay) return;
      if (targetEnt && !derivedLookup) {
        if (targetEnt.type === ent.type) selfRefs.push(row);
        else fkRows.push(row);
        return;
      }
      let rank = 50 + idx;
      if (isConserved) rank = 1 + idx * 0.01;
      else if (field.provenance === "live" || field.provenance === "formula") rank = 5 + idx * 0.01;
      else if (isLifecycle) rank = 10 + idx * 0.01;
      else if (field.type === "quantity" || field.type === "money") rank = 15 + idx * 0.01;
      else if (field.required) rank = 22 + idx * 0.01;
      else if (field.type === "choice" || field.type === "member" || field.type === "date") rank = 30 + idx * 0.01;
      scoredAttrs.push({ row, rank });
    });

    scoredAttrs.sort((a, b) => a.rank - b.rank);
    const outgoing = outgoingMap.get(ent.type) ?? [];
    const incoming = incomingMap.get(ent.type) ?? [];
    const entActions = actionsByTarget.get(ent.type) ?? [];
    const stateCount = ent.lifecycle?.states?.length ?? 0;

    const archetype: ErEntitySummary["archetype"] = ent.ledger
      ? "ledger"
      : ent.extends
        ? "extension"
        : (ent.sets?.length ?? 0) > 0
          ? "aggregate"
          : isDetailLineEntity(ent)
            ? "detail"
            : stateCount > 0
              ? "stateful"
              : "master";

    const centrality =
      incoming.length * 3 +
      outgoing.length * 1.5 +
      (ent.sets?.length ?? 0) * 3 +
      (ent.ledger ? 5 : 0) +
      (stateCount > 0 ? 2 : 0) +
      Math.min(entActions.length, 6) * 0.5;

    entitiesByType.set(ent.type, {
      entity: ent,
      type: ent.type,
      title: ent.title ? t(ent.title) : ent.type,
      domainId,
      domainTitle: domainMeta.title,
      hue: domainMeta.hue || resolveEntityHue(ent.type),
      icon: ent.icon || domainMeta.icon,
      archetype,
      centrality,
      pkFieldName,
      pkFieldTitle,
      fkRows,
      attributeRows: scoredAttrs.map((s) => s.row),
      allFieldRows,
      outgoing,
      incoming,
      selfRefs,
      actionCount: entActions.length,
      stateCount,
      conservedFields,
    });
  }

  const bundleAcc = new Map<string, { sourceDomain: string; targetDomain: string; count: number; fields: string[] }>();
  const internalCount = new Map<string, number>();
  const inboundCount = new Map<string, number>();
  const outboundCount = new Map<string, number>();

  for (const rel of relations) {
    const src = entitiesByType.get(rel.source);
    const dst = entitiesByType.get(rel.target);
    if (!src || !dst) continue;
    if (src.domainId === dst.domainId) {
      internalCount.set(src.domainId, (internalCount.get(src.domainId) ?? 0) + 1);
    } else {
      outboundCount.set(src.domainId, (outboundCount.get(src.domainId) ?? 0) + 1);
      inboundCount.set(dst.domainId, (inboundCount.get(dst.domainId) ?? 0) + 1);
      const key = `${src.domainId}->${dst.domainId}`;
      const existing = bundleAcc.get(key) ?? { sourceDomain: src.domainId, targetDomain: dst.domainId, count: 0, fields: [] };
      existing.count += 1;
      if (existing.fields.length < 3 && !existing.fields.includes(dst.title)) existing.fields.push(dst.title);
      bundleAcc.set(key, existing);
    }
  }

  const domains: ErDomainSummary[] = [];
  const domainsById = new Map<string, ErDomainSummary>();

  for (const [domainId, group] of domainGroups.entries()) {
    const meta = resolveDomainMeta(domainId);
    const sorted = [...group]
      .map((e) => entitiesByType.get(e.type)!)
      .sort((a, b) => b.centrality - a.centrality || a.title.localeCompare(b.title));
    const derivedIcon =
      meta.icon !== "cube" ? meta.icon : sorted.find((s) => Boolean(s.entity.icon))?.entity.icon ?? "cube";
    const summary: ErDomainSummary = {
      id: domainId,
      title: meta.title,
      description: meta.description,
      icon: derivedIcon,
      hue: meta.hue,
      entityTypes: sorted.map((s) => s.type),
      hubTypes: sorted.slice(0, 5).map((s) => s.type),
      internalEdgeCount: internalCount.get(domainId) ?? 0,
      inboundEdgeCount: inboundCount.get(domainId) ?? 0,
      outboundEdgeCount: outboundCount.get(domainId) ?? 0,
      ledgerCount: sorted.filter((s) => Boolean(s.entity.ledger)).length,
      lifecycleCount: sorted.filter((s) => s.stateCount > 0).length,
    };
    domains.push(summary);
    domainsById.set(domainId, summary);
  }

  domains.sort(
    (a, b) =>
      b.entityTypes.length + b.internalEdgeCount - (a.entityTypes.length + a.internalEdgeCount) ||
      a.title.localeCompare(b.title),
  );

  const domainBundles: ErDomainBundle[] = [...bundleAcc.values()]
    .sort((a, b) => b.count - a.count)
    .map((b) => ({
      id: `bundle:${b.sourceDomain}->${b.targetDomain}`,
      sourceDomain: b.sourceDomain,
      targetDomain: b.targetDomain,
      count: b.count,
      sampleFields: b.fields,
    }));

  return {
    entitiesByType,
    domains,
    domainsById,
    relations,
    domainBundles,
    actionsByTarget,
    totalEntities: entities.length,
    totalRelations: relations.length,
    totalActions: actions.length,
  };
}

export function matchesEntityQuery(summary: ErEntitySummary, rawQuery: string): boolean {
  const q = rawQuery.trim().toLowerCase();
  if (!q) return true;
  if (summary.type.toLowerCase().includes(q)) return true;
  if (summary.title.toLowerCase().includes(q)) return true;
  if (summary.domainTitle.toLowerCase().includes(q)) return true;
  return summary.allFieldRows.some(
    (f) => f.name.toLowerCase().includes(q) || f.title.toLowerCase().includes(q),
  );
}
