import type { Api } from "../host";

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
  immediate?: boolean;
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
export function isGovernableBusinessObject(type: string): boolean {
  return Boolean(type) && !systemPrefixes.some((prefix) => type.startsWith(prefix));
}

export function readEffectiveInbox(viewRaw: unknown): ViewInboxMeta {
  if (!viewRaw || typeof viewRaw !== "object") return {};
  const inbox = (viewRaw as { inbox?: unknown }).inbox;
  if (!inbox || typeof inbox !== "object") return {};
  return inbox as ViewInboxMeta;
}

export function workRuleActions(catalog: Api.Action[]) {
  const action = (schema: string) => catalog.find((item) => item.schema === schema);
  return {
    saveInbox: action("work.inbox.policy.save"),
    removeInbox: action("work.inbox.policy.remove"),
    saveApproval: action("work.approval.policy.save"),
    removeApproval: action("work.approval.policy.remove"),
  };
}
