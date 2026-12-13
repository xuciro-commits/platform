import { CommandPalette, CommandPaletteFooter, CommandPaletteInput } from "@astryxdesign/core/CommandPalette";
import { useHotkeys } from "@astryxdesign/core/hooks";
import { Kbd } from "@astryxdesign/core/Kbd";
import { HStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import type { SearchSource } from "@astryxdesign/core/Typeahead";
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { type App, type NavItem, pathOf, sectionItems, settingsHref } from "../apps";
import { entries } from "../apps/entries";
import { type Command, type Destination, type Recent, SearchScope } from "../commandScope";
import { type Api, request, useRead } from "../host";
import { t } from "../i18n";
import { enterable } from "../pages/fieldRules";
import { useRecordHref } from "../recordRoutes";
import { navigate, usePath, useSearch } from "../router";

type Result = Command & { subtitle?: string; auxiliaryData: { group: string } };
type SearchResults = { query: string; items: Result[] };
type TargetItem = Destination & { subtitle?: string; appId?: string; objectType?: string; keywords: string[] };
type MessageSearchHit = { id: string; channel: string; channelName?: string; threadRoot?: string; body?: string };

const baseCreatePrefixes = ["new ", "create ", "add "];

function destination(item: Destination & { subtitle?: string }, group: string): Result {
  return { id: item.href, label: item.label, subtitle: item.subtitle, auxiliaryData: { group }, run: () => void navigate(item.href) };
}

function readStoredRecent(storageKey: string): Recent[] {
  if (!storageKey) return [];
  try {
    const raw = localStorage.getItem(storageKey) ?? sessionStorage.getItem(storageKey);
    return raw ? (JSON.parse(raw) as Recent[]) : [];
  } catch {
    return [];
  }
}

function writeStoredRecent(storageKey: string, items: Recent[]) {
  if (!storageKey) return;
  const serialized = JSON.stringify(items);
  try {
    localStorage.setItem(storageKey, serialized);
  } catch {
    sessionStorage.setItem(storageKey, serialized);
  }
}

function initialsOf(text: string): string {
  return text
    .toLocaleLowerCase()
    .split(/[\s._/-]+/)
    .filter(Boolean)
    .map((part) => part[0])
    .join("");
}

function scoreToken(token: string, primary: string, extras: string[]): number {
  const label = primary.toLocaleLowerCase();
  if (label === token) return 1000;
  if (label.startsWith(token)) return 620;
  const words = label.split(/[\s._/-]+/).filter(Boolean);
  if (words.some((word) => word === token)) return 520;
  if (words.some((word) => word.startsWith(token))) return 440;
  const labelInitials = initialsOf(primary);
  if (token.length >= 2 && labelInitials.startsWith(token)) return 380;
  if (label.includes(token)) return 240;
  for (const raw of extras) {
    const extra = raw.toLocaleLowerCase();
    if (!extra) continue;
    if (extra === token) return 320;
    if (extra.startsWith(token)) return 220;
    if (token.length >= 2 && initialsOf(raw).startsWith(token)) return 190;
    if (extra.includes(token)) return 120;
  }
  return 0;
}

function scoreCandidate(needle: string, primary: string, extras: string[], recentIdx: number, inCurrentApp: boolean): number {
  const tokens = needle.split(/\s+/).filter(Boolean);
  if (tokens.length === 0) return 1 + (recentIdx >= 0 ? 200 - recentIdx * 15 : 0) + (inCurrentApp ? 40 : 0);
  let total = 0;
  for (const token of tokens) {
    const part = scoreToken(token, primary, extras);
    if (part === 0) return 0;
    total += part;
  }
  const full = primary.toLocaleLowerCase();
  if (full === needle) total += 600;
  else if (full.startsWith(needle)) total += 260;
  if (recentIdx >= 0) total += Math.max(30, 180 - recentIdx * 18);
  if (inCurrentApp) total += 35;
  return total;
}

function stripCreateVerb(query: string): { hasVerb: boolean; rest: string } {
  const lower = query.toLocaleLowerCase();
  const localized = [t("New"), t("Create")].filter((word) => !/^[a-z]+$/i.test(word));
  for (const prefix of [...baseCreatePrefixes, ...localized]) {
    const pLower = prefix.toLocaleLowerCase();
    if (lower.startsWith(pLower) && query.length > prefix.length) {
      return { hasVerb: true, rest: query.slice(prefix.length).trim() };
    }
  }
  return { hasVerb: false, rest: query };
}

export function CommandSearch({
  app,
  item,
  apps,
  entities,
  object,
  tenant,
  children,
}: {
  app: App;
  item: NavItem;
  apps: App[];
  entities: Api.EntityInfo[];
  object?: string;
  tenant: string;
  children: ReactNode;
}) {
  const path = usePath();
  const searchParams = useSearch();
  const recordAt = useRecordHref(true);
  const [open, setOpen] = useState(false);
  const [failure, setFailure] = useState("");
  const me = useRead<Api.MeView>("/v1/me");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const savedViews = useRead<Api.RecordPage>("/v1/records/work.view?limit=200");
  const storageKey = me.status === "ready" ? `platform:recent:${tenant}:${me.data.principalId}` : "";
  const registry = useRef(new Set<() => Command[]>());
  const shown = useRef<SearchResults>({ query: "", items: [] });

  const remember = useCallback((target: Recent) => {
    if (!storageKey) return;
    const recent = readStoredRecent(storageKey);
    writeStoredRecent(storageKey, [target, ...recent.filter((candidate) => candidate.href !== target.href)].slice(0, 12));
  }, [storageKey]);

  const scope = useMemo(() => ({
    openSearch: () => setOpen(true),
    remember,
    register: (commands: () => Command[]) => {
      registry.current.add(commands);
      return () => { registry.current.delete(commands); };
    },
  }), [remember]);
  useHotkeys(["meta+k", "ctrl+k"].map((keys) => ({ keys, onPress: scope.openSearch, allowInInputs: true, isDisabled: open })));

  const entityMap = useMemo(() => new Map(entities.map((entity) => [entity.type, entity])), [entities]);

  const { targets, homeByObject } = useMemo(() => {
    const map = new Map<string, { href: string; appId: string; appLabel: string }>();
    const list: TargetItem[] = [];
    const seenHref = new Set<string>();
    for (const application of apps) {
      const appLabel = t(application.label);
      for (const section of application.sections) {
        const sectionTitle = section.title ? t(section.title) : "";
        for (const entry of sectionItems(section)) {
          if (application.group !== "installed" && !Object.hasOwn(entries, `${application.id}/${entry.id}`)) continue;
          const href = pathOf(application, entry);
          if (seenHref.has(href)) continue;
          seenHref.add(href);
          const entity = entry.object ? entityMap.get(entry.object) : undefined;
          const label = t(entry.label);
          const subtitle = sectionTitle && sectionTitle !== appLabel ? `${appLabel} · ${sectionTitle}` : appLabel;
          list.push({
            href,
            label,
            subtitle,
            appId: application.id,
            objectType: entry.object,
            keywords: [entry.label, appLabel, application.label, sectionTitle, entry.object ?? "", entity ? t(entity.title) : "", entity?.plural ? t(entity.plural) : ""],
          });
          if (entry.object && (!entry.kind || entry.kind === "page") && !map.has(entry.object)) {
            map.set(entry.object, { href, appId: application.id, appLabel });
          }
          for (const setting of entry.settings ?? []) {
            const settingType = setting.type;
            if (!map.has(settingType)) map.set(settingType, { href, appId: application.id, appLabel });
            const settingEntity = entityMap.get(settingType);
            if (settingEntity) {
              const settingLabel = t(setting.label);
              const settingHref = settingsHref(href, settingType);
              if (!seenHref.has(settingHref)) {
                seenHref.add(settingHref);
                list.push({
                  href: settingHref,
                  label: settingLabel,
                  subtitle: `${appLabel} · ${label}`,
                  appId: application.id,
                  objectType: settingType,
                  keywords: [settingEntity.title, settingEntity.plural ?? "", settingType, appLabel, label],
                });
              }
            }
          }
        }
      }
    }
    for (const entity of entities) {
      if (map.has(entity.type) || entity.type.startsWith("build.") || entity.type.startsWith("platform.") || entity.type.startsWith("work.")) continue;
      const href = `/ontology/objects/${encodeURIComponent(entity.type)}`;
      if (seenHref.has(href)) continue;
      seenHref.add(href);
      const label = t(entity.plural || entity.title);
      list.push({
        href,
        label,
        subtitle: t("Objects"),
        appId: "ontology",
        objectType: entity.type,
        keywords: [entity.title, entity.plural ?? "", entity.type, t(entity.title)],
      });
    }
    return { targets: list, homeByObject: map };
  }, [apps, entities, entityMap]);

  const savedViewTargets = useMemo<TargetItem[]>(() => {
    if (savedViews.status !== "ready") return [];
    return (savedViews.data.records as Api.SavedView[]).map((view) => {
      const owner = homeByObject.get(view.entity);
      const baseHref = owner?.href ?? `/ontology/objects/${encodeURIComponent(view.entity)}`;
      const entity = entityMap.get(view.entity);
      const entityLabel = entity ? t(entity.plural || entity.title) : view.entity;
      const appLabel = owner?.appLabel ?? t("Objects");
      return {
        href: `${baseHref}?view=${encodeURIComponent(view.state)}&saved=${encodeURIComponent(view.id)}`,
        label: view.title,
        subtitle: `${appLabel} · ${t("Saved views")}`,
        appId: owner?.appId ?? "ontology",
        objectType: view.entity,
        keywords: [view.title, entityLabel, view.entity, appLabel, t("Saved views"), "view"],
      };
    });
  }, [savedViews, homeByObject, entityMap]);

  const createTargets = useMemo(() => {
    if (catalog.status !== "ready") return [];
    const actionsBySchema = new Map(catalog.data.map((action) => [action.schema, action]));
    const list: { id: string; label: string; subtitle: string; appId: string; objectType: string; href: string; keywords: string[] }[] = [];
    for (const entity of entities) {
      if (entity.type.startsWith("platform.") || entity.type.startsWith("work.")) continue;
      const createAction = actionsBySchema.get(`${entity.type}.create`);
      if (!createAction || createAction.confirmationOnly) continue;
      if (createAction.payload.some((parameter) => parameter.required && !enterable(parameter))) continue;
      const owner = homeByObject.get(entity.type);
      if (!owner && entity.type.startsWith("build.")) continue;
      const baseHref = owner?.href ?? `/ontology/objects/${encodeURIComponent(entity.type)}`;
      const entityTitle = t(entity.title);
      const rawActionTitle = t(createAction.title);
      const label = rawActionTitle === t("New") || rawActionTitle === t("Create")
        ? t("New {type}").replace("{type}", entityTitle)
        : rawActionTitle;
      const appLabel = owner?.appLabel ?? t("Objects");
      list.push({
        id: `create:${entity.type}`,
        label,
        subtitle: appLabel,
        appId: owner?.appId ?? "ontology",
        objectType: entity.type,
        href: `${baseHref}?create=1`,
        keywords: [entityTitle, entity.title, entity.plural ? t(entity.plural) : "", entity.plural ?? "", entity.type, appLabel, rawActionTitle],
      });
    }
    return list;
  }, [catalog, entities, homeByObject]);

  const entryHref = pathOf(app, item);
  const currentSavedId = new URLSearchParams(searchParams).get("saved");
  useEffect(() => {
    if (currentSavedId && savedViewTargets.length > 0) {
      const matchedView = savedViewTargets.find((candidate) => candidate.href.includes(`saved=${encodeURIComponent(currentSavedId)}`));
      if (matchedView) {
        remember({ href: matchedView.href, label: matchedView.label });
        return;
      }
    }
    if ((path === "/" || path === entryHref) && targets.some((target) => target.href === entryHref)) {
      remember({ href: entryHref, label: t(item.label) });
    }
  }, [path, entryHref, item.label, remember, targets, currentSavedId, savedViewTargets]);

  const currentFullHref = path === "/" ? entryHref : path + (currentSavedId ? searchParams : "");
  const latest = useRef({ appId: app.id, storageKey, targets, savedViewTargets, createTargets, entityMap, object, currentFullHref, recordAt });
  latest.current = { appId: app.id, storageKey, targets, savedViewTargets, createTargets, entityMap, object, currentFullHref, recordAt };

  const source = useMemo<SearchSource<Result>>(() => {
    let controller: AbortController | undefined;
    const cancel = () => controller?.abort();
    return {
      cancel,
      async bootstrap() {
        cancel();
        controller = new AbortController();
        const { signal } = controller;
        const { storageKey, targets, savedViewTargets, entityMap, currentFullHref } = latest.current;
        setFailure("");
        const recent = readStoredRecent(storageKey);
        const validHref = new Set([...targets.map((entry) => entry.href), ...savedViewTargets.map((entry) => entry.href)]);
        const subtitleByHref = new Map([...targets, ...savedViewTargets].map((entry) => [entry.href, entry.subtitle]));
        const checked = await Promise.allSettled(recent.map(async (target) => {
          if ("type" in target) {
            await request<Api.RecordView>(`/v1/records/${encodeURIComponent(target.type)}/${encodeURIComponent(target.id)}`, { signal });
            const entity = entityMap.get(target.type);
            return destination({ ...target, subtitle: entity ? t(entity.title) : undefined }, t("Recent"));
          }
          if (!validHref.has(target.href) && !target.href.includes("saved=")) return null;
          return destination({ ...target, subtitle: subtitleByHref.get(target.href) }, t("Recent"));
        }));
        const verified = checked.flatMap((result) => (result.status === "fulfilled" && result.value ? [result.value] : []));
        const ordered = verified.length > 1
          ? [...verified.filter((entry) => entry.id !== currentFullHref), ...verified.filter((entry) => entry.id === currentFullHref)]
          : verified;
        const results = ordered.slice(0, 8);
        if (!signal.aborted) shown.current = { query: "", items: results };
        return results;
      },
      async search(query) {
        cancel();
        controller = new AbortController();
        const { signal } = controller;
        const { appId, storageKey, targets, savedViewTargets, createTargets, object, recordAt } = latest.current;
        if (!recordAt) return [];
        setFailure("");
        const term = query.trim();
        const prefix = term[0];
        const scoped = [">", "+", "@", "#", ":"].includes(prefix);
        const rawBody = scoped ? term.slice(1).trim() : term;
        const { hasVerb, rest } = !scoped ? stripCreateVerb(rawBody) : { hasVerb: false, rest: rawBody };
        const needle = (hasVerb && rest ? rest : rawBody).toLocaleLowerCase();

        const recent = readStoredRecent(storageKey);
        const recentByHref = new Map<string, number>();
        const recentByObject = new Map<string, number>();
        recent.forEach((entry, idx) => {
          if (!recentByHref.has(entry.href)) recentByHref.set(entry.href, idx);
          if ("type" in entry && !recentByObject.has(entry.type)) recentByObject.set(entry.type, idx);
          const targetObj = targets.find((candidate) => candidate.href === entry.href)?.objectType;
          if (targetObj && !recentByObject.has(targetObj)) recentByObject.set(targetObj, idx);
        });

        const pageCommands = [...registry.current].flatMap((get) => get());
        const pageCommandIds = new Set(pageCommands.map((cmd) => cmd.id));

        if (prefix === "+") {
          const rankedCreates = createTargets
            .map((candidate) => {
              const currentObjBoost = object && candidate.objectType === object ? 2000 : 0;
              const recIdx = recentByObject.get(candidate.objectType) ?? recentByHref.get(candidate.href.replace("?create=1", "")) ?? -1;
              const base = scoreCandidate(needle, candidate.label, candidate.keywords, recIdx, candidate.appId === appId);
              return { candidate, score: base > 0 ? base + currentObjBoost : 0 };
            })
            .filter((entry) => entry.score > 0)
            .sort((a, b) => b.score - a.score)
            .slice(0, 20)
            .map(({ candidate }): Result => ({
              id: candidate.id,
              label: candidate.label,
              subtitle: candidate.subtitle,
              auxiliaryData: { group: t("Commands") },
              run: () => {
                const live = [...registry.current].flatMap((get) => get()).find((cmd) => cmd.id === candidate.id);
                if (live) live.run();
                else void navigate(candidate.href);
              },
            }));
          if (!signal.aborted) shown.current = { query, items: rankedCreates };
          return rankedCreates;
        }

        const matchedPageCommands: { item: Result; score: number }[] = !scoped || prefix === ">"
          ? pageCommands
              .map((cmd) => ({
                item: { ...cmd, auxiliaryData: { group: t("Commands") } } as Result,
                score: scoreCandidate(rawBody.toLocaleLowerCase(), cmd.label, [], -1, true),
              }))
              .filter((entry) => entry.score > 0)
          : [];

        const includeCreateInCommands = prefix === ">" || hasVerb;
        const matchedCreates = !scoped || prefix === ">"
          ? createTargets
              .filter((candidate) => !pageCommandIds.has(candidate.id))
              .map((candidate) => {
                const recIdx = recentByObject.get(candidate.objectType) ?? -1;
                const currentObjBoost = object && candidate.objectType === object ? 120 : 0;
                const queryForCreate = includeCreateInCommands ? needle : rawBody.toLocaleLowerCase();
                const score = scoreCandidate(queryForCreate, includeCreateInCommands ? candidate.keywords[0] || candidate.label : candidate.label, candidate.keywords, recIdx, candidate.appId === appId);
                return {
                  item: {
                    id: candidate.id,
                    label: candidate.label,
                    subtitle: candidate.subtitle,
                    auxiliaryData: { group: includeCreateInCommands ? t("Commands") : t("Create") },
                    run: () => void navigate(candidate.href),
                  } as Result,
                  score: score > 0 ? score + currentObjBoost : 0,
                };
              })
              .filter((entry) => entry.score > 0)
              .sort((a, b) => b.score - a.score)
              .slice(0, 10)
          : [];

        const commandGroup = [
          ...matchedPageCommands,
          ...(includeCreateInCommands ? matchedCreates : []),
        ].sort((a, b) => b.score - a.score).map((entry) => entry.item);

        const secondaryCreates = !includeCreateInCommands && !scoped ? matchedCreates.slice(0, 6).map((entry) => entry.item) : [];

        const allDestinations = [...targets, ...savedViewTargets];
        const scoredNav = scoped ? [] : allDestinations
          .map((target) => {
            const recIdx = recentByHref.get(target.href) ?? (target.objectType ? (recentByObject.get(target.objectType) ?? -1) : -1);
            const score = scoreCandidate(rawBody.toLocaleLowerCase(), target.label, target.keywords, recIdx, target.appId === appId);
            return { target, score };
          })
          .filter((entry) => entry.score > 0)
          .sort((a, b) => b.score - a.score);

        const seenNavHref = new Set<string>();
        const dedupedNav = scoredNav.filter(({ target }) => {
          if (seenNavHref.has(target.href)) return false;
          seenNavHref.add(target.href);
          return true;
        });

        const currentAppEntries = dedupedNav.filter(({ target }) => target.appId === appId);
        const otherAppEntries = dedupedNav.filter(({ target }) => target.appId !== appId);
        const currentAppItems = currentAppEntries.slice(0, 12).map(({ target }) => destination(target, t("Current app")));
        const otherAppItems = otherAppEntries.slice(0, 16).map(({ target }) => destination(target, t("Apps")));
        const preferOtherApps = (otherAppEntries[0]?.score ?? 0) > (currentAppEntries[0]?.score ?? 0) + 120;
        const navItems = preferOtherApps ? [...otherAppItems, ...currentAppItems] : [...currentAppItems, ...otherAppItems];
        const immediate = [...commandGroup, ...navItems, ...secondaryCreates];
        if (!signal.aborted && immediate.length > 0) {
          shown.current = { query, items: immediate };
        }

        const [objects, members, messages] = await Promise.allSettled([
          term && prefix !== ">" && prefix !== "@" ? request<Api.Hit[]>(`/v1/search?q=${encodeURIComponent(rawBody || term)}`, { signal }) : [],
          !scoped || prefix === "@" ? request<Api.MemberOption[]>("/v1/member-directory", { signal }) : [],
          term && !scoped ? request<MessageSearchHit[]>(`/v1/messages/search?q=${encodeURIComponent(rawBody || term)}`, { signal }).catch(() => []) : [],
        ]);
        const matchesSimple = (text: string) => text.toLocaleLowerCase().includes(rawBody.toLocaleLowerCase());
        const people = (members.status === "fulfilled" ? members.value : [])
          .filter((member) => matchesSimple(member.name) || matchesSimple(member.id)).slice(0, 8)
          .map((member) => destination({ href: `/admin/members?member=${encodeURIComponent(member.id)}`, label: member.name }, t("Members")));
        const found = (objects.status === "fulfilled" ? objects.value : [])
          .filter((hit) => hit.id && hit.group !== "member" && hit.type !== "work.view" && hit.type !== "work.viewpreference" && hit.type !== "work.inboxstate" && hit.resource?.canOpen !== false)
          .map((hit) => ({ resource: hit.group === "resource", item: {
            href: recordAt(hit.type, hit.id),
            label: hit.title || t(hit.typeTitle ?? hit.type),
            subtitle: hit.typeTitle ? t(hit.typeTitle) : undefined,
          } }));
        const unique = [...new Map(found.map((hit) => [hit.item.href, hit])).values()];
        const resources = unique.filter((hit) => hit.resource)
          .sort((a, b) => Number(b.item.label.toLocaleLowerCase() === rawBody.toLocaleLowerCase()) - Number(a.item.label.toLocaleLowerCase() === rawBody.toLocaleLowerCase()))
          .slice(0, 8).map((hit) => destination(hit.item, t("Resources")));
        const records = unique.filter((hit) => !hit.resource).slice(0, 12).map((hit) => destination(hit.item, t("Objects")));
        const messageHits = (messages.status === "fulfilled" ? messages.value : [])
          .slice(0, 8)
          .map((hit) => {
            const queryParams = new URLSearchParams({ channel: hit.channel });
            if (hit.threadRoot) queryParams.set("thread", hit.threadRoot);
            else queryParams.set("focus", hit.id);
            return destination(
              {
                href: `/messages/channels?${queryParams.toString()}`,
                label: (hit.body ?? "").trim().slice(0, 80) || t("Conversation"),
                subtitle: hit.channelName ? `#${hit.channelName}` : undefined,
              },
              t("Messages"),
            );
          });
        const results = [...commandGroup, ...navItems, ...secondaryCreates, ...resources, ...records, ...messageHits, ...people];
        if (!signal.aborted) {
          shown.current = { query, items: results };
          setFailure([
            objects.status === "rejected" && ((objects.reason instanceof Error && objects.reason.message) || t("Objects could not be searched")),
            members.status === "rejected" && ((members.reason instanceof Error && members.reason.message) || t("Members could not be searched")),
          ].filter(Boolean).join(" · "));
        }
        return results;
      },
    };
  }, [storageKey, apps.length]);

  const choose = (id: string) => {
    const picked = shown.current.items.find((result) => result.id === id);
    setOpen(false);
    if (picked) queueMicrotask(() => picked.run());
  };
  return (
    <SearchScope.Provider value={scope}>
      {children}
      {open && recordAt && <CommandPalette
        isOpen
        onOpenChange={setOpen}
        label={t("Command palette")}
        searchSource={source}
        renderItem={(result) => (
          <HStack vAlign="center" hAlign="between" gap={2} width="100%">
            <Text maxLines={1}>{result.label}</Text>
            {result.subtitle && (
              <HStack aria-hidden>
                <Text type="supporting" color="secondary" maxLines={1}>{result.subtitle}</Text>
              </HStack>
            )}
          </HStack>
        )}
        input={<CommandPaletteInput label={t("Search")} placeholder={t("Search…")} onKeyDown={(event) => {
          if (event.key !== "Enter" || event.nativeEvent.isComposing || event.keyCode === 229
            || event.currentTarget.getAttribute("aria-activedescendant") || shown.current.query !== event.currentTarget.value) return;
          const first = shown.current.items[0];
          if (first) {
            event.preventDefault();
            choose(first.id);
          }
        }} />}
        emptyBootstrapText={t("Type to search")}
        emptySearchText={t("No results")}
        footer={<CommandPaletteFooter>
          {failure ? <Text type="supporting">{failure}</Text> : <>
            <HStack gap={1} vAlign="center"><Kbd keys="up" /><Kbd keys="down" />{t("Navigate")}</HStack>
            <HStack gap={1} vAlign="center"><Kbd keys="enter" />{t("Select")}</HStack>
            <HStack gap={1} vAlign="center"><Kbd keys="escape" />{t("Close")}</HStack>
          </>}
        </CommandPaletteFooter>}
        onValueChange={choose}
      />}
    </SearchScope.Provider>
  );
}
