import { useCallback, useEffect, useState } from "react";
import { isPreferenceWriteRecent, schedulePreferenceWrite } from "../host";

const profileSchema = "platform.profile.update";
const profileTarget = "platform.profile";
const navSchema = "work.navpreference.set";
const navTarget = "work.navpreference";
const FAV_EVENT = "platform:nav-favorites-changed";

export type SidebarFavorite = {
  type: string;
  id: string;
  label: string;
  href: string;
  icon?: string;
};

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
  patch: { collapsed?: string; order?: string; favorites?: string },
) {
  if (!principalId || !appId) return;
  schedulePreferenceWrite({
    schema: navSchema,
    targetType: navTarget,
    targetId: `${principalId}@${appId}`,
    payload: { app: appId, ...patch },
  });
}

function favStorageKey(tenantId: string, principalId: string, appId: string): string {
  return tenantId && principalId && appId ? `platform:nav-favorites:${tenantId}:${principalId}:${appId}` : "";
}

function parseFavorites(raw: string | undefined | null): SidebarFavorite[] {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw) as unknown;
    return Array.isArray(parsed)
      ? parsed.filter((entry): entry is SidebarFavorite => Boolean(entry && typeof entry === "object" && entry.type && entry.id && entry.href))
      : [];
  } catch {
    return [];
  }
}

function readCachedFavorites(key: string): SidebarFavorite[] | undefined {
  if (!key) return undefined;
  try {
    const raw = localStorage.getItem(key);
    return raw === null ? undefined : parseFavorites(raw);
  } catch {
    return undefined;
  }
}

export function usePersonalFavorites(
  tenantId: string,
  principalId: string,
  appId: string,
  remoteFavorites?: string,
) {
  const key = favStorageKey(tenantId, principalId, appId);
  const [, setTick] = useState(0);

  useEffect(() => {
    const bump = () => setTick((v) => v + 1);
    window.addEventListener(FAV_EVENT, bump);
    window.addEventListener("storage", bump);
    return () => {
      window.removeEventListener(FAV_EVENT, bump);
      window.removeEventListener("storage", bump);
    };
  }, []);

  useEffect(() => {
    if (!key || remoteFavorites === undefined || isNavPreferenceRecent(principalId, appId)) return;
    const remote = parseFavorites(remoteFavorites);
    const local = readCachedFavorites(key);
    if (local && JSON.stringify(local) === JSON.stringify(remote)) return;
    try {
      localStorage.setItem(key, JSON.stringify(remote));
      setTick((v) => v + 1);
    } catch {
      return;
    }
  }, [appId, key, principalId, remoteFavorites]);

  const items = readCachedFavorites(key) ?? parseFavorites(remoteFavorites);

  const toggle = useCallback(
    (item: SidebarFavorite) => {
      if (!tenantId || !principalId || !appId) return false;
      const current = readCachedFavorites(key) ?? parseFavorites(remoteFavorites);
      const exists = current.some((entry) => entry.type === item.type && entry.id === item.id);
      const next = exists
        ? current.filter((entry) => !(entry.type === item.type && entry.id === item.id))
        : [item, ...current].slice(0, 12);
      const serialized = JSON.stringify(next);
      if (key) {
        try {
          localStorage.setItem(key, serialized);
        } catch {
          void 0;
        }
      }
      scheduleNavPreference(principalId, appId, { favorites: serialized });
      window.dispatchEvent(new CustomEvent(FAV_EVENT));
      return !exists;
    },
    [appId, key, principalId, remoteFavorites, tenantId],
  );

  return { items, toggle };
}
