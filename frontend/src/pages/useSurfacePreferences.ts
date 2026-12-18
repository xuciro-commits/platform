import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  type Api,
  isPreferenceWriteRecent,
  readLocalPreference,
  schedulePreferenceWrite,
  useRead,
  useSession,
  writeLocalPreference,
} from "../host";
import {
  applySurfacePatch,
  clampColumnWidth,
  computeSurfacePatch,
  defaultInspectorPreference,
  hasActiveInspectorPreference,
  hasActiveViewPatch,
  type InspectorPreference,
  MAX_COLLAPSED_GROUPS,
  MAX_PINNED_FIELDS,
  parseInspectorPreference,
  parseSurfacePatch,
  serializeInspectorPreference,
  serializeSurfacePatch,
  type SurfacePatch,
} from "./surfacePatch";
import { readView, type ViewState } from "./view";

type ViewPreferenceRecord = {
  id: string;
  entity?: string;
  surface?: string;
  default?: string;
  pinned?: string[];
  patch?: string;
  inspector?: string;
};

const viewPrefSchema = "work.viewpreference.set";
const viewPrefTarget = "work.viewpreference";

function surfaceCacheKey(tenant: string | undefined, principal: string, surfaceKey: string) {
  return tenant && principal && surfaceKey ? `platform:surface-pref:v1:${tenant}:${principal}:${surfaceKey}` : "";
}

function inspectorCacheKey(tenant: string | undefined, principal: string, scopeKey: string) {
  return tenant && principal && scopeKey ? `platform:inspector-pref:v1:${tenant}:${principal}:${scopeKey}` : "";
}

export function useSurfacePreferences({
  surfaceKey,
  entity,
  fallback,
  currentSearch,
  validColumns,
  lockedColumn,
}: {
  surfaceKey: string;
  entity?: string;
  fallback: ViewState;
  currentSearch: string;
  validColumns?: ReadonlySet<string>;
  lockedColumn?: string;
}) {
  const session = useSession();
  const me = useRead<Api.MeView>(session?.tenant ? "/v1/me" : null);
  const principal = me.status === "ready" ? me.data.principalId : "";
  const surfaceTargetId = principal && surfaceKey ? `${principal}@${surfaceKey}` : "";
  const entityTargetId = principal && entity ? `${principal}@${entity}` : "";
  const ids = useMemo(
    () => Array.from(new Set([surfaceTargetId, entityTargetId].filter(Boolean))),
    [surfaceTargetId, entityTargetId],
  );
  const queryPath = useMemo(() => {
    if (ids.length === 0) return null;
    const domain = ids.length === 1 ? [["id", "=", ids[0]]] : [["id", "in", ids]];
    return `/v1/records/work.viewpreference?${new URLSearchParams({ domain: JSON.stringify(domain), limit: String(ids.length) })}`;
  }, [ids]);
  const prefRead = useRead<Api.RecordPage>(queryPath);
  const savedViewsRead = useRead<Api.SavedView[]>(entity ? "/v1/views" : null);

  const l1Key = surfaceCacheKey(session?.tenant, principal, surfaceKey);
  const [localPatch, setLocalPatch] = useState<SurfacePatch | undefined>(() =>
    l1Key ? parseSurfacePatch(readLocalPreference<string>(l1Key)) : undefined,
  );
  const patchRef = useRef<SurfacePatch | undefined>(localPatch);
  patchRef.current = localPatch;

  useEffect(() => {
    if (!l1Key) return;
    const cached = parseSurfacePatch(readLocalPreference<string>(l1Key));
    patchRef.current = cached;
    setLocalPatch(cached);
  }, [l1Key]);

  const records = prefRead.status === "ready" ? (prefRead.data.records as ViewPreferenceRecord[]) : undefined;
  const surfaceRecord = records?.find((item) => item.id === surfaceTargetId);
  const entityRecord = records?.find((item) => item.id === entityTargetId);

  useEffect(() => {
    if (!surfaceTargetId || prefRead.status !== "ready") return;
    if (isPreferenceWriteRecent(viewPrefSchema, surfaceTargetId)) return;
    const remote = parseSurfacePatch(surfaceRecord?.patch);
    if (serializeSurfacePatch(remote) === serializeSurfacePatch(patchRef.current)) return;
    patchRef.current = remote;
    setLocalPatch(remote);
    if (l1Key) writeLocalPreference(l1Key, serializeSurfacePatch(remote) || undefined);
  }, [l1Key, prefRead.status, surfaceRecord?.patch, surfaceTargetId]);

  const commitPatch = useCallback(
    (next: SurfacePatch | undefined) => {
      patchRef.current = next;
      setLocalPatch(next);
      const serialized = serializeSurfacePatch(next);
      if (l1Key) writeLocalPreference(l1Key, serialized || undefined);
      if (!surfaceTargetId) return;
      schedulePreferenceWrite({
        schema: viewPrefSchema,
        targetType: viewPrefTarget,
        targetId: surfaceTargetId,
        payload: {
          surface: surfaceKey,
          ...(entity ? { entity } : {}),
          patch: serialized,
        },
      });
    },
    [entity, l1Key, surfaceKey, surfaceTargetId],
  );

  const params = useMemo(() => new URLSearchParams(currentSearch), [currentSearch]);
  const urlView = params.get("view");
  const selectedSavedId = params.get("saved") ?? "";
  const explicitAll = typeof window !== "undefined" && Boolean((window.history.state as { explicitAll?: boolean } | null)?.explicitAll);

  const defaultSavedView = useMemo(() => {
    if (!entity || urlView || selectedSavedId || explicitAll) return undefined;
    const defaultId = entityRecord?.default;
    if (!defaultId || savedViewsRead.status !== "ready") return undefined;
    return savedViewsRead.data.find((candidate) => candidate.id === defaultId && candidate.entity === entity && !candidate.archived);
  }, [entity, entityRecord?.default, explicitAll, savedViewsRead, selectedSavedId, urlView]);

  const activeNamedSavedView = useMemo(() => {
    if (selectedSavedId && savedViewsRead.status === "ready") {
      return savedViewsRead.data.find((candidate) => candidate.id === selectedSavedId && !candidate.archived);
    }
    return defaultSavedView;
  }, [defaultSavedView, savedViewsRead, selectedSavedId]);

  const baseView = useMemo(() => {
    if (activeNamedSavedView) {
      return readView(activeNamedSavedView.state, fallback);
    }
    return applySurfacePatch(fallback, localPatch, validColumns, lockedColumn);
  }, [activeNamedSavedView, fallback, localPatch, lockedColumn, validColumns]);

  const view = useMemo(() => (urlView ? readView(urlView, baseView) : baseView), [baseView, urlView]);

  const recordViewEdit = useCallback(
    (nextView: ViewState) => {
      if (selectedSavedId || activeNamedSavedView) return;
      const nextPatch = computeSurfacePatch(fallback, nextView, patchRef.current);
      if (serializeSurfacePatch(nextPatch) === serializeSurfacePatch(patchRef.current)) return;
      commitPatch(nextPatch);
    },
    [activeNamedSavedView, commitPatch, fallback, selectedSavedId],
  );

  const updateColumnWidths = useCallback(
    (updates: Record<string, number>) => {
      const currentWidths = { ...(patchRef.current?.columnWidths ?? {}) };
      let changed = false;
      for (const [key, rawWidth] of Object.entries(updates)) {
        if (!key || key.startsWith("__")) continue;
        const clamped = clampColumnWidth(rawWidth);
        if (currentWidths[key] !== clamped) {
          currentWidths[key] = clamped;
          changed = true;
        }
      }
      if (!changed) return;
      commitPatch({ ...(patchRef.current ?? { version: 1 }), version: 1, columnWidths: currentWidths });
    },
    [commitPatch],
  );

  const resetColumnWidths = useCallback(() => {
    if (!patchRef.current?.columnWidths) return;
    const { columnWidths: _removed, ...rest } = patchRef.current;
    const cleaned = parseSurfacePatch(JSON.stringify(rest));
    commitPatch(cleaned);
  }, [commitPatch]);

  const updateCollapsedGroups = useCallback(
    (collapsed: ReadonlySet<string>) => {
      const list = [...collapsed].slice(0, MAX_COLLAPSED_GROUPS);
      const prevList = patchRef.current?.collapsedGroups ?? [];
      if (list.join("\0") === prevList.join("\0")) return;
      const base: SurfacePatch = { ...(patchRef.current ?? { version: 1 }), version: 1 };
      if (list.length > 0) base.collapsedGroups = list;
      else delete base.collapsedGroups;
      commitPatch(parseSurfacePatch(JSON.stringify(base)));
    },
    [commitPatch],
  );

  const updateSmartTab = useCallback(
    (tab: string) => {
      const normalized = tab && tab !== "overview" ? tab : undefined;
      if (patchRef.current?.smartTab === normalized) return;
      const base: SurfacePatch = { ...(patchRef.current ?? { version: 1 }), version: 1 };
      if (normalized) base.smartTab = normalized;
      else delete base.smartTab;
      commitPatch(parseSurfacePatch(JSON.stringify(base)));
    },
    [commitPatch],
  );

  const resetSurfacePatch = useCallback(() => {
    commitPatch(undefined);
  }, [commitPatch]);

  const columnWidths = useMemo(() => localPatch?.columnWidths ?? {}, [localPatch?.columnWidths]);
  const collapsedGroups = useMemo(() => new Set(localPatch?.collapsedGroups ?? []), [localPatch?.collapsedGroups]);

  return {
    view,
    baseView,
    patch: localPatch,
    activeSavedId: selectedSavedId || defaultSavedView?.id || "",
    columnWidths,
    collapsedGroups,
    smartTab: localPatch?.smartTab,
    hasCustomViewPatch: !selectedSavedId && !activeNamedSavedView && hasActiveViewPatch(localPatch),
    hasCustomWidths: Object.keys(columnWidths).length > 0,
    recordViewEdit,
    updateColumnWidths,
    resetColumnWidths,
    updateCollapsedGroups,
    updateSmartTab,
    resetSurfacePatch,
  };
}

export function useInspectorPreferences({ entity, surfaceKey }: { entity?: string; surfaceKey?: string }) {
  const session = useSession();
  const me = useRead<Api.MeView>(session?.tenant ? "/v1/me" : null);
  const principal = me.status === "ready" ? me.data.principalId : "";
  const scopeKey = entity || surfaceKey || "";
  const targetId = principal && scopeKey ? `${principal}@${scopeKey}` : "";
  const queryPath = useMemo(() => {
    if (!targetId) return null;
    const query = new URLSearchParams({ domain: JSON.stringify([["id", "=", targetId]]), limit: "1" });
    return `/v1/records/work.viewpreference?${query}`;
  }, [targetId]);
  const prefRead = useRead<Api.RecordPage>(queryPath);

  const l1Key = inspectorCacheKey(session?.tenant, principal, scopeKey);
  const [pref, setPref] = useState<InspectorPreference>(() =>
    l1Key ? parseInspectorPreference(readLocalPreference<string>(l1Key)) : defaultInspectorPreference(),
  );
  const prefRef = useRef(pref);
  prefRef.current = pref;

  useEffect(() => {
    if (!l1Key) return;
    const cached = parseInspectorPreference(readLocalPreference<string>(l1Key));
    prefRef.current = cached;
    setPref(cached);
  }, [l1Key]);

  const record = prefRead.status === "ready" ? (prefRead.data.records[0] as ViewPreferenceRecord | undefined) : undefined;

  useEffect(() => {
    if (!targetId || prefRead.status !== "ready") return;
    if (isPreferenceWriteRecent(viewPrefSchema, targetId)) return;
    const remote = parseInspectorPreference(record?.inspector);
    if (serializeInspectorPreference(remote) === serializeInspectorPreference(prefRef.current)) return;
    prefRef.current = remote;
    setPref(remote);
    if (l1Key) writeLocalPreference(l1Key, serializeInspectorPreference(remote) || undefined);
  }, [l1Key, prefRead.status, record?.inspector, targetId]);

  const commit = useCallback(
    (next: InspectorPreference) => {
      prefRef.current = next;
      setPref(next);
      const serialized = serializeInspectorPreference(next);
      if (l1Key) writeLocalPreference(l1Key, serialized || undefined);
      if (!targetId) return;
      schedulePreferenceWrite({
        schema: viewPrefSchema,
        targetType: viewPrefTarget,
        targetId,
        payload: {
          ...(entity ? { entity } : { surface: scopeKey }),
          inspector: serialized,
        },
      });
    },
    [entity, l1Key, scopeKey, targetId],
  );

  const setHideEmpty = useCallback(
    (hideEmpty: boolean) => {
      commit({ ...prefRef.current, hideEmpty });
    },
    [commit],
  );

  const togglePinField = useCallback(
    (fieldName: string) => {
      const current = prefRef.current;
      const exists = current.pinnedFields.includes(fieldName);
      const nextPinned = exists
        ? current.pinnedFields.filter((name) => name !== fieldName)
        : [...current.pinnedFields, fieldName].slice(0, MAX_PINNED_FIELDS);
      const firstPin = current.pinnedFields.length === 0 && nextPinned.length === 1;
      commit({
        ...current,
        pinnedFields: nextPinned,
        foldedOpen: firstPin ? false : current.foldedOpen,
      });
    },
    [commit],
  );

  const setFoldedOpen = useCallback(
    (foldedOpen: boolean) => {
      commit({ ...prefRef.current, foldedOpen });
    },
    [commit],
  );

  const resetInspector = useCallback(() => {
    commit(defaultInspectorPreference());
  }, [commit]);

  return {
    hideEmpty: pref.hideEmpty,
    pinnedFields: pref.pinnedFields,
    foldedOpen: pref.foldedOpen,
    hasCustomInspector: hasActiveInspectorPreference(pref),
    setHideEmpty,
    togglePinField,
    setFoldedOpen,
    resetInspector,
  };
}
