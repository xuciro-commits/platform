import { useEffect, useMemo, useState } from "react";
import type { Recent } from "../commandScope";
import { type Api, request, useRead } from "../host";
import { t } from "../i18n";
import { describe } from "./describe";
import { isCiteableRecordType, type ObjectCardItem, type ObjectCardsAnswer } from "./messagesModel";
import { plain } from "./values";

export type RecordPickItem = {
  ref: string;
  type: string;
  id: string;
  title: string;
  typeTitle: string;
  subtitle: string;
  source: "channel" | "recent" | "workspace";
};

export type RecordTypeChip = {
  type: string;
  label: string;
};

function readRecentEntries(tenantId?: string, principalId?: string): Recent[] {
  if (!tenantId || !principalId) return [];
  const key = `platform:recent:${tenantId}:${principalId}`;
  try {
    const raw = localStorage.getItem(key) ?? sessionStorage.getItem(key);
    return raw ? (JSON.parse(raw) as Recent[]) : [];
  } catch {
    return [];
  }
}

function extractTypeFromHref(href: string, knownTypes: Set<string>): string {
  const clean = href.split("?")[0].split("#")[0];
  const parts = clean.split("/").filter(Boolean).map((p) => decodeURIComponent(p));
  if (parts[0] === "ontology" && parts[1] === "objects" && parts[2] && knownTypes.has(parts[2])) {
    return parts[2];
  }
  for (const part of parts) {
    if (knownTypes.has(part)) return part;
  }
  return "";
}

function collectMenuClassification(apps: Api.ApplicationView[] | undefined): {
  primaryTypes: Set<string>;
  settingsOnlyTypes: Set<string>;
} {
  const primaryTypes = new Set<string>();
  const settingsTypes = new Set<string>();
  const walkGroup = (group: Api.ApplicationMenuGroup, inSettings: boolean) => {
    const isSettings = inSettings || group.layout === "settings";
    for (const page of group.entries ?? []) {
      if (!page.object || page.kind === "report") continue;
      if (isSettings) settingsTypes.add(page.object);
      else primaryTypes.add(page.object);
    }
    for (const sub of group.groups ?? []) {
      walkGroup(sub, isSettings);
    }
  };
  for (const app of apps ?? []) {
    for (const group of app.menu ?? []) {
      walkGroup(group, false);
    }
  }
  const settingsOnlyTypes = new Set<string>();
  for (const type of settingsTypes) {
    if (!primaryTypes.has(type)) settingsOnlyTypes.add(type);
  }
  return { primaryTypes, settingsOnlyTypes };
}

export function formatRecordChipLabel(
  ref: string,
  card: ObjectCardItem | undefined,
  entities: Api.EntityInfo[],
  actions: Api.Action[],
  cachedTitle?: string,
): string {
  const [rawType, rawId] = ref.split("/");
  const type = card?.type || rawType || "";
  const id = card?.id || rawId || ref;
  const entity = entities.find((entry) => entry.type === type);
  const typeLabel = entity ? t(entity.title) : type;
  if (cachedTitle) {
    return typeLabel ? `${typeLabel} · ${cachedTitle}` : cachedTitle;
  }
  if (card?.readable && card.values && entity) {
    const described = describe(entity, actions);
    const name = described.name(card.values, id);
    return `${typeLabel} · ${name}`;
  }
  return typeLabel ? `${typeLabel} · ${id}` : ref;
}

export function useRecordSuggestions({
  open,
  query,
  selectedType,
  entities,
  actions,
  channelRefs = [],
  channelCards,
  tenantId,
  principalId,
  excludeRefs = [],
}: {
  open: boolean;
  query: string;
  selectedType: string;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  channelRefs?: string[];
  channelCards?: Record<string, ObjectCardItem>;
  tenantId?: string;
  principalId?: string;
  excludeRefs?: string[];
}) {
  const [fetchedItems, setFetchedItems] = useState<RecordPickItem[]>([]);
  const [loading, setLoading] = useState(false);
  const appsRead = useRead<Api.ApplicationView[]>(open ? "/v1/applications" : null);

  const { primaryTypes, settingsOnlyTypes } = useMemo(
    () => collectMenuClassification(appsRead.status === "ready" ? appsRead.data : undefined),
    [appsRead],
  );

  const citeableEntities = useMemo(
    () => entities.filter((entity) => isCiteableRecordType(entity.type) && !settingsOnlyTypes.has(entity.type)),
    [entities, settingsOnlyTypes],
  );
  const entityMap = useMemo(
    () => new Map(entities.filter((entity) => isCiteableRecordType(entity.type)).map((entity) => [entity.type, entity])),
    [entities],
  );
  const recentList = useMemo(
    () => (open ? readRecentEntries(tenantId, principalId) : []),
    [open, tenantId, principalId],
  );

  const rankedTypes = useMemo(() => {
    const knownSet = new Set(citeableEntities.map((e) => e.type));
    const scoreByType = new Map<string, number>();
    channelRefs.forEach((ref, idx) => {
      const [type] = ref.split("/");
      if (knownSet.has(type)) scoreByType.set(type, Math.max(scoreByType.get(type) ?? 0, 700 - idx * 10));
    });
    recentList.forEach((entry, idx) => {
      const type = "type" in entry ? entry.type : extractTypeFromHref(entry.href, knownSet);
      if (type && knownSet.has(type)) {
        scoreByType.set(type, Math.max(scoreByType.get(type) ?? 0, 500 - idx * 15));
      }
    });
    for (const entity of citeableEntities) {
      let base = 40;
      if (entity.lifecycle) base += 180;
      if (primaryTypes.has(entity.type)) base += 120;
      if (entity.naming) base += 60;
      if (entity.type === "work.task") base = 90;
      if (entity.type === "work.approval") base = 50;
      const existing = scoreByType.get(entity.type) ?? 0;
      scoreByType.set(entity.type, Math.max(existing, base));
    }
    return [...citeableEntities].sort((a, b) => {
      const diff = (scoreByType.get(b.type) ?? 0) - (scoreByType.get(a.type) ?? 0);
      return diff !== 0 ? diff : t(a.title).localeCompare(t(b.title));
    });
  }, [citeableEntities, channelRefs, recentList, primaryTypes]);

  const typeChips = useMemo<RecordTypeChip[]>(() => {
    const seenLabels = new Set<string>();
    const chips: RecordTypeChip[] = [{ type: "all", label: t("All types") }];
    for (const entity of rankedTypes) {
      const label = t(entity.title);
      if (seenLabels.has(label)) continue;
      seenLabels.add(label);
      chips.push({ type: entity.type, label });
      if (chips.length >= 7) break;
    }
    return chips;
  }, [rankedTypes]);

  const channelItems = useMemo<RecordPickItem[]>(() => {
    if (!open) return [];
    const seen = new Set<string>();
    const list: RecordPickItem[] = [];
    for (const ref of channelRefs) {
      if (!ref.includes("/") || seen.has(ref)) continue;
      seen.add(ref);
      const [type, id] = ref.split("/");
      if (!isCiteableRecordType(type)) continue;
      if (selectedType !== "all" && type !== selectedType) continue;
      const card = channelCards?.[ref];
      if (card && !card.readable) continue;
      const entity = entityMap.get(type);
      const typeTitle = entity ? t(entity.title) : type;
      const title = card?.values && entity ? describe(entity, actions).name(card.values, id) : id;
      list.push({
        ref,
        type,
        id,
        title,
        typeTitle,
        subtitle: `${typeTitle} · ${id}`,
        source: "channel",
      });
    }
    return list;
  }, [open, channelRefs, selectedType, channelCards, entityMap, actions]);

  useEffect(() => {
    if (!open) {
      setFetchedItems([]);
      setLoading(false);
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    const trimmed = query.trim();
    setLoading(true);

    const runFetch = async () => {
      const results: RecordPickItem[] = [];
      const pushUnique = (item: RecordPickItem) => {
        if (!results.some((existing) => existing.ref === item.ref)) {
          results.push(item);
        }
      };

      if (!trimmed) {
        const recentRefs = recentList
          .flatMap((entry) => ("type" in entry && isCiteableRecordType(entry.type) && !settingsOnlyTypes.has(entry.type) ? [`${entry.type}/${entry.id}`] : []))
          .filter((ref) => selectedType === "all" || ref.startsWith(`${selectedType}/`))
          .slice(0, 6);

        const targetTypes = selectedType !== "all"
          ? [selectedType]
          : rankedTypes.filter((e) => e.type !== "work.approval").slice(0, 4).map((e) => e.type);

        const [cardsAns, ...pages] = await Promise.allSettled([
          recentRefs.length > 0
            ? request<ObjectCardsAnswer>("/v1/messages/object-cards", { body: { refs: recentRefs }, signal })
            : Promise.resolve({ cards: {} } as ObjectCardsAnswer),
          ...targetTypes.map((type) =>
            request<Api.RecordPage>(`/v1/records/${encodeURIComponent(type)}?limit=${selectedType !== "all" ? 10 : 4}`, { signal }),
          ),
        ]);

        if (signal.aborted) return;

        if (cardsAns.status === "fulfilled") {
          for (const ref of recentRefs) {
            const card = cardsAns.value.cards?.[ref];
            if (!card || !card.readable) continue;
            const entity = entityMap.get(card.type);
            const typeTitle = entity ? t(entity.title) : card.type;
            const title = card.values && entity ? describe(entity, actions).name(card.values, card.id) : card.id;
            pushUnique({
              ref,
              type: card.type,
              id: card.id,
              title,
              typeTitle,
              subtitle: `${typeTitle} · ${card.id}`,
              source: "recent",
            });
          }
        }

        pages.forEach((pageRes, idx) => {
          if (pageRes.status !== "fulfilled") return;
          const type = targetTypes[idx];
          const entity = entityMap.get(type);
          const typeTitle = entity ? t(entity.title) : type;
          const described = entity ? describe(entity, actions) : undefined;
          for (const raw of pageRes.value.records ?? []) {
            const rec = raw as Record<string, unknown>;
            const id = String(plain(rec.id) ?? "");
            if (!id) continue;
            const title = described ? described.name(rec, id) : id;
            pushUnique({
              ref: `${type}/${id}`,
              type,
              id,
              title,
              typeTitle,
              subtitle: `${typeTitle} · ${id}`,
              source: "workspace",
            });
          }
        });

        setFetchedItems(results.slice(0, 10));
        setLoading(false);
        return;
      }

      let effectiveType = selectedType;
      let searchWords = trimmed;
      if (selectedType === "all" && trimmed.includes(" ")) {
        const firstSpace = trimmed.indexOf(" ");
        const prefix = trimmed.slice(0, firstSpace).trim().toLocaleLowerCase();
        const rest = trimmed.slice(firstSpace + 1).trim();
        const matchedEntity = citeableEntities.find(
          (e) =>
            t(e.title).toLocaleLowerCase() === prefix ||
            e.title.toLocaleLowerCase() === prefix ||
            e.type.toLocaleLowerCase() === prefix ||
            e.type.split(".").pop()?.toLocaleLowerCase() === prefix,
        );
        if (matchedEntity && rest) {
          effectiveType = matchedEntity.type;
          searchWords = rest;
        }
      }

      const [globalHits, scopedPage] = await Promise.allSettled([
        request<Api.Hit[]>(`/v1/search?q=${encodeURIComponent(searchWords)}`, { signal }),
        effectiveType !== "all"
          ? request<Api.RecordPage>(
              `/v1/records/${encodeURIComponent(effectiveType)}?search=${encodeURIComponent(searchWords)}&limit=12`,
              { signal },
            )
          : Promise.resolve(null),
      ]);

      if (signal.aborted) return;

      if (scopedPage.status === "fulfilled" && scopedPage.value) {
        const entity = entityMap.get(effectiveType);
        const typeTitle = entity ? t(entity.title) : effectiveType;
        const described = entity ? describe(entity, actions) : undefined;
        for (const raw of scopedPage.value.records ?? []) {
          const rec = raw as Record<string, unknown>;
          const id = String(plain(rec.id) ?? "");
          if (!id) continue;
          const title = described ? described.name(rec, id) : id;
          pushUnique({
            ref: `${effectiveType}/${id}`,
            type: effectiveType,
            id,
            title,
            typeTitle,
            subtitle: `${typeTitle} · ${id}`,
            source: "workspace",
          });
        }
      }

      if (globalHits.status === "fulfilled") {
        for (const hit of globalHits.value) {
          if (!hit.id || hit.group === "member" || !isCiteableRecordType(hit.type) || settingsOnlyTypes.has(hit.type)) continue;
          if (effectiveType !== "all" && hit.type !== effectiveType) continue;
          const entity = entityMap.get(hit.type);
          const typeTitle = hit.typeTitle ? t(hit.typeTitle) : entity ? t(entity.title) : hit.type;
          pushUnique({
            ref: `${hit.type}/${hit.id}`,
            type: hit.type,
            id: hit.id,
            title: hit.title || hit.id,
            typeTitle,
            subtitle: `${typeTitle} · ${hit.id}`,
            source: "workspace",
          });
        }
      }

      setFetchedItems(results.slice(0, 10));
      setLoading(false);
    };

    void runFetch().catch(() => {
      if (!signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [open, query, selectedType, rankedTypes, recentList, entityMap, actions, citeableEntities, settingsOnlyTypes]);

  const items = useMemo(() => {
    if (!open) return [];
    const excluded = new Set(excludeRefs);
    const needle = query.trim().toLocaleLowerCase();
    const localChannelMatches = channelItems.filter(
      (item) =>
        !excluded.has(item.ref) &&
        (!needle ||
          item.title.toLocaleLowerCase().includes(needle) ||
          item.id.toLocaleLowerCase().includes(needle) ||
          item.typeTitle.toLocaleLowerCase().includes(needle)),
    );
    const merged = [...localChannelMatches];
    for (const item of fetchedItems) {
      if (excluded.has(item.ref)) continue;
      if (!merged.some((existing) => existing.ref === item.ref)) {
        merged.push(item);
      }
    }
    return merged.slice(0, 10);
  }, [open, excludeRefs, query, channelItems, fetchedItems]);

  return { typeChips, items, loading };
}
