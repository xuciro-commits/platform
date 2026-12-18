import { isPreferenceWriteRecent, schedulePreferenceWrite } from "../host";

const profileSchema = "platform.profile.update";
const profileTarget = "platform.profile";
const navSchema = "work.navpreference.set";
const navTarget = "work.navpreference";

let activePrincipalId = "";

export function setActiveShellPrincipal(principalId: string) {
  activePrincipalId = principalId;
}

export function isProfilePreferenceRecent(): boolean {
  return activePrincipalId ? isPreferenceWriteRecent(profileSchema, activePrincipalId) : false;
}

export function scheduleProfilePreference(patch: {
  styleTheme?: string;
  accentTone?: string;
  railExpanded?: boolean;
  sidebarCollapsed?: boolean;
  sidebarWidth?: number;
}) {
  if (!activePrincipalId) return;
  schedulePreferenceWrite({
    schema: profileSchema,
    targetType: profileTarget,
    targetId: activePrincipalId,
    payload: patch,
  });
}

export function isNavPreferenceRecent(principalId: string, appId: string): boolean {
  if (!principalId || !appId) return false;
  return isPreferenceWriteRecent(navSchema, `${principalId}@${appId}`);
}

export function scheduleNavPreference(
  principalId: string,
  appId: string,
  patch: { collapsed?: string; order?: string },
) {
  if (!principalId || !appId) return;
  schedulePreferenceWrite({
    schema: navSchema,
    targetType: navTarget,
    targetId: `${principalId}@${appId}`,
    payload: { app: appId, ...patch },
  });
}
