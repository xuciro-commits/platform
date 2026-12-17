import { useMemo } from "react";
import { installedApps, pathOf, sectionItems } from "../apps";
import { type Api, useRead } from "../host";
import { usePath } from "../router";
import { describe, type Described } from "./describe";

export type InboxPolicyRecord = {
  id: string;
  revision?: number;
  app: string;
  object: string;
  enabled: boolean;
  member?: string;
  roles?: string[];
  due?: string;
  openStates?: string[];
};

export type ApprovalPolicyRecord = {
  id: string;
  revision?: number;
  app: string;
  schema: string;
  approvals: number;
  title?: string;
};

export type ViewInboxMeta = {
  member?: string;
  roles?: string[];
  due?: string;
  open?: Record<string, string[]>;
  disabled?: boolean;
  source?: string;
};

export type TransitionRow = {
  key: string;
  schema: string;
  title: string;
  routeText: string;
  needsApproval: boolean;
  policy?: ApprovalPolicyRecord;
};

const systemPrefixes = ["platform.", "work.", "build.", "monitoring.", "files.", "ai.", "data.", "enterprise."];
const frontlineRoles = new Set(["", "user", "viewer", "reader", "guest", "member", "clerk", "employee", "staff", "operator"]);
const policyTypePattern = /(?:^|[._-])(?:settings?|configs?|polic(?:y|ies)|rules?|thresholds?)(?:$|[._-])/i;

export function isGovernableBusinessObject(type: string): boolean {
  return Boolean(type) && !systemPrefixes.some((prefix) => type.startsWith(prefix));
}

export function readEffectiveInbox(viewRaw: unknown): ViewInboxMeta {
  if (!viewRaw || typeof viewRaw !== "object") return {};
  const inbox = (viewRaw as { inbox?: unknown }).inbox;
  if (!inbox || typeof inbox !== "object") return {};
  return inbox as ViewInboxMeta;
}

export function useCanManageObjectRules(described: Described | undefined, explicitAppId?: string): boolean {
  const me = useRead<Api.MeView>("/v1/me");
  const currentPath = usePath();
  const routeApp = currentPath.split("/")[1] || "";

  return useMemo(() => {
    if (!described || !isGovernableBusinessObject(described.type) || me.status !== "ready") return false;
    if (me.data.hostAdmin) return true;
    const heldByScope = new Map<string, Set<string>>();
    const addRole = (scope: string, role?: string) => {
      if (!scope || !role) return;
      let set = heldByScope.get(scope);
      if (!set) {
        set = new Set<string>();
        heldByScope.set(scope, set);
      }
      set.add(role.trim().toLowerCase());
    };
    for (const [sc, role] of Object.entries(me.data.profile?.roles ?? {})) addRole(sc, role);
    for (const grant of me.data.profile?.grants ?? []) addRole(grant.app, grant.role);
    for (const app of me.data.apps ?? []) addRole(app.id, app.role);

    if (heldByScope.get("platform")?.has("admin") || heldByScope.get("work")?.has("admin") || heldByScope.get("build")?.has("builder")) {
      return true;
    }
    const prefix = described.type.includes(".") ? described.type.split(".")[0] : "";
    const scopes = [explicitAppId, routeApp, described.entity.app, prefix, described.type].filter((s): s is string => Boolean(s));
    for (const sc of scopes) {
      const roles = heldByScope.get(sc);
      if (!roles) continue;
      for (const r of roles) {
        if (!frontlineRoles.has(r)) return true;
      }
    }
    return false;
  }, [described, explicitAppId, routeApp, me]);
}

export function discoverObjectRuleEntities(
  described: Described,
  entities: Api.EntityInfo[],
  catalog: Api.Action[],
  appViews: Api.ApplicationView[] | undefined,
  routeApp: string,
): { ruleEntities: Described[]; settingsPageHref: string } {
  const foundTypes = new Set<string>();
  let pageHref = "";
  for (const f of described.entity.fields) {
    if (f.type === "reference" && f.ref && policyTypePattern.test(f.ref)) {
      foundTypes.add(f.ref);
    }
  }
  if (appViews) {
    const builtApps = installedApps(appViews, entities);
    const owningApp =
      builtApps.find((a) => a.id === routeApp) ??
      builtApps.find((a) => a.sections.some((sec) => sectionItems(sec).some((it) => it.object === described.type)));
    if (owningApp) {
      for (const sec of owningApp.sections) {
        for (const it of sectionItems(sec)) {
          if (it.settings?.length) {
            if (!pageHref) pageHref = pathOf(owningApp, it);
            for (const s of it.settings) foundTypes.add(s.type);
          } else if (it.object && policyTypePattern.test(`${sec.id ?? ""} ${it.id} ${it.object}`)) {
            if (!pageHref) pageHref = pathOf(owningApp, it);
            foundTypes.add(it.object);
          }
        }
      }
    }
  }
  const list: Described[] = [];
  for (const tp of foundTypes) {
    if (tp === described.type) continue;
    const ent = entities.find((e) => e.type === tp);
    const canWrite = catalog.some((a) => a.schema === `${tp}.edit` || a.schema === `${tp}.create`);
    if (ent && canWrite) list.push(describe(ent, catalog));
  }
  return { ruleEntities: list, settingsPageHref: pageHref };
}
