import type { ReactNode } from "react";
import type { Api } from "../host";
import type { Values } from "./describe";
import { enterable, missingValue } from "./fieldRules";

const SKIP_INHERIT_RE = /^(?:id|state|status|stage|priority|urgency|severity|description|notes|body|summary|title|name)$/i;

export type ConnectedWorkspaceSet = {
  panelValue: string;
  setName: string;
  linkField: string;
  childEntity: Api.EntityInfo;
  defaultLayout?: "table" | "board" | "calendar" | "gantt";
};

export type InlineRapidComposerSpec = {
  action: Api.Action;
  childEntity: Api.EntityInfo;
  displayField: string;
  basePayload: Values;
  onOpenFullForm: (draftText: string) => void;
};

export type EmbeddedSetRenderArgs = {
  type: string;
  about: string;
  scopedDomain: unknown[][];
  scopedDefaults: Values;
  scopedFixed: Values;
  defaultLayout?: "table" | "board" | "calendar" | "gantt";
};

export function todayInZone(timeZone?: string) {
  try {
    return new Intl.DateTimeFormat("en-CA", {
      timeZone: timeZone || undefined,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    }).format(new Date());
  } catch {
    return new Date().toISOString().slice(0, 10);
  }
}

function resolveActionDefault(raw: unknown, me?: Api.MeView): unknown {
  if (raw === "member") return me?.principalId || undefined;
  if (raw === "today") return todayInZone(me?.account?.effective?.timezone);
  if (raw === "now") return new Date().toISOString();
  if (typeof raw === "string" && raw.startsWith("setting:")) return undefined;
  return raw;
}

function resolveDefaultLayout(childEntity: Api.EntityInfo): "table" | "board" | "calendar" | "gantt" | undefined {
  const statesCount = childEntity.lifecycle?.states?.length ?? 0;
  const viewSpec = childEntity.view as { layout?: string; board?: unknown; lanes?: string } | undefined;
  if (viewSpec?.layout === "board" || viewSpec?.layout === "calendar" || viewSpec?.layout === "gantt") {
    return viewSpec.layout;
  }
  if (viewSpec?.board || (viewSpec?.lanes && statesCount >= 4)) return "board";
  return undefined;
}

export function resolveInverseFieldName(
  parentType: string,
  set: Api.RecordSet,
  childEntity: Api.EntityInfo | undefined,
): string | undefined {
  if (!childEntity) return undefined;
  const match =
    childEntity.fields.find(
      (f) => f.type === "reference" && f.ref === parentType && (f.inverse === set.from || f.inverse === set.name),
    ) ??
    childEntity.fields.find((f) => f.type === "reference" && f.ref === parentType && f.name === set.from) ??
    childEntity.fields.find((f) => f.type === "reference" && f.ref === parentType);
  return match?.name;
}

export function resolveConnectedWorkspaceSets(
  entity: Api.EntityInfo | undefined,
  entities: Api.EntityInfo[],
): ConnectedWorkspaceSet[] {
  if (!entity || entity.type.startsWith("build.") || entity.type.startsWith("platform.")) return [];
  const out: ConnectedWorkspaceSet[] = [];
  const seenPanels = new Set<string>();
  const seenPairs = new Set<string>();
  const inlineObjects = new Set(
    (entity.sets ?? [])
      .filter((s) => s.direction === "inverse")
      .map((s) => s.object)
      .filter((obj) => {
        const target = entities.find((e) => e.type === obj);
        return Boolean(target && (target.lifecycle?.states?.length ?? 0) <= 1 && !target.ledger);
      }),
  );
  for (const set of entity.sets ?? []) {
    if (set.direction !== "inverse" || !set.from || set.object === entity.type || inlineObjects.has(set.object)) continue;
    if (set.path && set.path.length > 1) continue;
    const childEntity = entities.find((entry) => entry.type === set.object);
    const linkField = resolveInverseFieldName(entity.type, set, childEntity);
    if (!childEntity || !linkField) continue;
    const statesCount = childEntity.lifecycle?.states?.length ?? 0;
    if (statesCount <= 1 && !childEntity.ledger) continue;
    const panelValue = `set-${set.name}`;
    if (seenPanels.has(panelValue)) continue;
    seenPanels.add(panelValue);
    seenPairs.add(`${childEntity.type}:${linkField}`);
    out.push({ panelValue, setName: set.name, linkField, childEntity, defaultLayout: resolveDefaultLayout(childEntity) });
    if (out.length >= 4) return out;
  }
  const parentNs = entity.type.split(".")[0];
  const parentStates = entity.lifecycle?.states ?? [];
  const parentIsLeafVoucher =
    Boolean(entity.ledger) ||
    (parentStates.length >= 2 && entity.fields.some((f) => f.type === "money" && !f.readOnly) && (entity.sets?.length ?? 0) === 0);
  if (parentIsLeafVoucher) return out;
  const incomingCandidates = entities
    .filter((candidate) => {
      if (candidate.type === entity.type || inlineObjects.has(candidate.type)) return false;
      if (candidate.type.split(".")[0] !== parentNs) return false;
      const sc = candidate.lifecycle?.states?.length ?? 0;
      return sc >= 2 || Boolean(candidate.ledger);
    })
    .flatMap((candidate) => {
      const refField = candidate.fields.find((f) => f.type === "reference" && f.ref === entity.type);
      if (!refField || seenPairs.has(`${candidate.type}:${refField.name}`)) return [];
      const viewSpec = candidate.view as { inbox?: unknown; board?: unknown } | undefined;
      const priority = (viewSpec?.inbox ? 4 : 0) + (viewSpec?.board ? 2 : 0) + (!candidate.ledger ? 2 : 0);
      return [{ candidate, linkField: refField.name, priority }];
    })
    .sort((a, b) => b.priority - a.priority);
  for (const { candidate, linkField } of incomingCandidates) {
    if (out.length >= 4) break;
    const slug = candidate.type.includes(".") ? candidate.type.slice(candidate.type.indexOf(".") + 1) : candidate.type;
    const panelValue = `ref-${slug}-${linkField}`;
    if (seenPanels.has(panelValue)) continue;
    seenPanels.add(panelValue);
    seenPairs.add(`${candidate.type}:${linkField}`);
    out.push({ panelValue, setName: slug, linkField, childEntity: candidate, defaultLayout: resolveDefaultLayout(candidate) });
  }
  return out;
}

export function inheritParentContext(
  parentEntity: Api.EntityInfo | undefined,
  parentId: string,
  parentValues: Values | undefined,
  childEntity: Api.EntityInfo | undefined,
  linkField: string,
): Values {
  const initial: Values = { [linkField]: parentId };
  if (!parentEntity || !parentValues || !childEntity) return initial;
  for (const field of childEntity.fields) {
    if (field.name === linkField || field.readOnly || field.name === childEntity.display) continue;
    if (field.name === childEntity.lifecycle?.field || SKIP_INHERIT_RE.test(field.name)) continue;
    const match = parentEntity.fields.find((candidate) => candidate.name === field.name);
    if (!match || match.type !== field.type) continue;
    if (field.ref && match.ref !== field.ref) continue;
    const raw = parentValues[field.name];
    if (raw !== undefined && raw !== null && raw !== "") {
      initial[field.name] = raw;
    }
  }
  return initial;
}

export function findCreatableAction(
  catalog: Api.Action[],
  childEntity: Api.EntityInfo | undefined,
  linkField: string,
): Api.Action | undefined {
  if (!childEntity || !linkField || linkField === "link") return undefined;
  const action = catalog.find((entry) => entry.target === childEntity.type && entry.schema === `${childEntity.type}.create`);
  if (!action) return undefined;
  const acceptsLink = action.payload.some((param) => param.name === linkField && enterable(param));
  return acceptsLink ? action : undefined;
}

export function buildInlineRapidSpec(
  action: Api.Action | undefined,
  childEntity: Api.EntityInfo | undefined,
  inherited: Values,
  fixed: Values,
  me: Api.MeView | undefined,
  onOpenFullForm: (draftText: string) => void,
): InlineRapidComposerSpec | undefined {
  if (!action || !childEntity || action.needsApproval || action.confirmationOnly || action.ask) return undefined;
  const displayParam = action.payload.find(
    (p) => p.name === childEntity.display && enterable(p) && (p.type === "string" || p.type === "text"),
  );
  if (!displayParam) return undefined;
  const merged: Values = {};
  for (const param of action.payload) {
    if (param.default != null) {
      const resolved = resolveActionDefault(param.default, me);
      if (resolved !== undefined) merged[param.name] = resolved;
    }
  }
  Object.assign(merged, inherited, fixed);
  for (const param of action.payload) {
    if (param.name === displayParam.name || param.name in fixed) continue;
    if (param.required && (!enterable(param) || missingValue(param, merged[param.name]))) {
      return undefined;
    }
  }
  return {
    action,
    childEntity,
    displayField: displayParam.name,
    basePayload: merged,
    onOpenFullForm,
  };
}

export function buildWorkspaceSetPanels(
  entity: Api.EntityInfo | undefined,
  entities: Api.EntityInfo[],
  existingValues: ReadonlySet<string>,
  renderSet: (args: EmbeddedSetRenderArgs) => ReactNode,
) {
  return resolveConnectedWorkspaceSets(entity, entities)
    .filter((ws) => !existingValues.has(ws.panelValue))
    .map((ws) => ({
      value: ws.panelValue,
      label: ws.childEntity.plural,
      render: ({ id: recId, values: recValues }: { id: string; values: Values; record: Values }) =>
        renderSet({
          type: ws.childEntity.type,
          about: ws.childEntity.description || ws.childEntity.plural,
          scopedDomain: [[ws.linkField, "=", recId]],
          scopedDefaults: inheritParentContext(entity, recId, recValues, ws.childEntity, ws.linkField),
          scopedFixed: { [ws.linkField]: recId },
          defaultLayout: ws.defaultLayout,
        }),
    }));
}
