import type { Api } from "./host";
import { t } from "./i18n";
import { iconOf } from "./pages/icons";
import type { IconType } from "@astryxdesign/core/Icon";
import {
  AdjustmentsHorizontalIcon,
  ArchiveBoxIcon,
  ArrowTopRightOnSquareIcon,
  ArrowUpTrayIcon,
  ArrowsRightLeftIcon,
  BeakerIcon,
  BellAlertIcon,
  BoltIcon,
  BookOpenIcon,
  BookmarkIcon,
  BuildingOffice2Icon,
  BuildingOfficeIcon,
  BuildingStorefrontIcon,
  CalendarDaysIcon,
  ChartBarIcon,
  ChartPieIcon,
  ChatBubbleLeftEllipsisIcon,
  ChatBubbleLeftRightIcon,
  CircleStackIcon,
  ClipboardDocumentCheckIcon,
  ClockIcon,
  CodeBracketIcon,
  Cog6ToothIcon,
  CommandLineIcon,
  CpuChipIcon,
  CubeIcon,
  CubeTransparentIcon,
  DocumentCheckIcon,
  DocumentTextIcon,
  EyeIcon,
  FingerPrintIcon,
  FolderIcon,
  HashtagIcon,
  HeartIcon,
  HomeIcon,
  InboxIcon,
  KeyIcon,
  LanguageIcon,
  LifebuoyIcon,
  LinkIcon,
  LockClosedIcon,
  MapIcon,
  PhotoIcon,
  PlayIcon,
  PresentationChartLineIcon,
  PuzzlePieceIcon,
  QueueListIcon,
  RectangleGroupIcon,
  RectangleStackIcon,
  ScaleIcon,
  ServerIcon,
  ServerStackIcon,
  ShareIcon,
  ShieldCheckIcon,
  SignalIcon,
  SparklesIcon,
  Square3Stack3DIcon,
  Squares2X2Icon,
  SquaresPlusIcon,
  SwatchIcon,
  TagIcon,
  TruckIcon,
  UserGroupIcon,
  UserIcon,
  UsersIcon,
  WindowIcon,
  WrenchScrewdriverIcon,
} from "@heroicons/react/24/outline";

export type NavItem = { id: string; href?: string; label: string; icon: IconType; kind?: "page" | "dashboard" | "report" | "note" | "canvas"; object?: string; description?: string; body?: string; report?: string; view?: string; settings?: { type: string; label: string; description?: string }[] };
export type NavGroup = { id: string; title: string; collapsed?: boolean; items: NavItem[] };
export type NavSection = { id?: string; title: string; collapsed?: boolean; items: NavItem[]; groups?: NavGroup[] };

export function sectionItems(section: NavSection): NavItem[] {
  return [...section.items, ...(section.groups ?? []).flatMap((group) => group.items)];
}
export type RailGroup = "start" | "installed" | "build" | "run" | "manage";

const slug = (text: string) => text.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") || "settings";
export const settingsItemId = (title?: string) => `settings-${slug(title || "settings")}`;
export type App = { id: string; label: string; description?: string; icon: IconType; badge?: boolean; group: RailGroup; sections: NavSection[]; routes?: NavItem[]; dashboard?: Api.DashboardBlock[]; packageId?: string; hasDemo?: boolean; canLoadDemo?: boolean; surface?: string };

export const apps: App[] = [
  {
    id: "home",
    group: "start",
    label: "Home",
    icon: HomeIcon,
    sections: [
      {
        title: "Workspace",
        items: [
          { id: "overview", label: "Overview", icon: Squares2X2Icon },
          { id: "inbox", label: "Inbox", icon: InboxIcon },
          { id: "proposals", label: "Proposals", icon: DocumentCheckIcon },
          { id: "projects", label: "Projects", icon: FolderIcon },
        ],
      },
    ],
  },
  {
    id: "messages",
    group: "start",
    label: "Messages",
    icon: ChatBubbleLeftRightIcon,
    sections: [
      {
        title: "Messages",
        items: [
          { id: "unreads", label: "Unreads", icon: InboxIcon },
          { id: "threads", label: "Threads", icon: ChatBubbleLeftEllipsisIcon },
          { id: "saved", label: "Saved messages", icon: BookmarkIcon },
          { id: "channels", label: "Channels", icon: HashtagIcon },
          { id: "operations", label: "Service operations", icon: PresentationChartLineIcon },
        ],
      },
    ],
  },
  {
    id: "data",
    group: "build",
    label: "Data",
    icon: CircleStackIcon,
    sections: [
      {
        title: "Ingest",
        items: [
          { id: "connections", label: "Connections", icon: LinkIcon },
          { id: "devices", label: "Devices", icon: CpuChipIcon },
          { id: "sources", label: "Sources", icon: ServerStackIcon },
          { id: "listeners", label: "Listeners", icon: SignalIcon },
          { id: "writebacks", label: "Writebacks", icon: ArrowUpTrayIcon },
          { id: "observation-sources", label: "Observation sources", icon: EyeIcon },
        ],
      },
      {
        title: "Transform",
        items: [
          { id: "datasets", label: "Datasets", icon: RectangleStackIcon },
          { id: "pipelines", label: "Pipelines", icon: ArrowsRightLeftIcon },
          { id: "schedules", label: "Schedules", icon: CalendarDaysIcon },
          { id: "matching-rules", label: "Matching rules", icon: ScaleIcon },
          { id: "media-sets", label: "Media sets", icon: PhotoIcon },
        ],
      },
      {
        title: "Trace",
        items: [
          { id: "lineage", label: "Lineage", icon: ShareIcon },
        ],
      },
    ],
  },
  {
    id: "ontology",
    group: "build",
    label: "Ontology",
    icon: CubeIcon,
    sections: [
      {
        title: "Define",
        items: [
          { id: "object-types", label: "Object types", icon: CubeIcon },
          { id: "link-types", label: "Link types", icon: LinkIcon },
          { id: "action-types", label: "Action types", icon: BoltIcon },
          { id: "interfaces", label: "Interfaces", icon: PuzzlePieceIcon },
          { id: "shared-properties", label: "Shared properties", icon: SwatchIcon },
          { id: "value-types", label: "Value types", icon: AdjustmentsHorizontalIcon },
          { id: "object-type-groups", label: "Object type groups", icon: Square3Stack3DIcon },
          { id: "contracts", label: "Capability contracts", icon: ClipboardDocumentCheckIcon },
          { id: "implementations", label: "Capability implementations", icon: CpuChipIcon },
          { id: "connector-setups", label: "Connector setups", icon: WrenchScrewdriverIcon },
          { id: "capability-calls", label: "Capability calls", icon: PlayIcon },
        ],
      },
      {
        title: "Explore",
        items: [
          { id: "objects", label: "Objects", icon: CubeTransparentIcon },
        ],
      },
    ],
  },
  {
    id: "logic",
    group: "build",
    label: "Logic",
    icon: CodeBracketIcon,
    sections: [
      {
        title: "Build",
        items: [
          { id: "functions", label: "Functions", icon: CommandLineIcon },
          { id: "automations", label: "Automations", icon: PlayIcon },
        ],
      },
    ],
  },
  {
    id: "apps",
    group: "build",
    label: "Apps",
    icon: RectangleGroupIcon,
    sections: [
      {
        title: "Build",
        items: [
          { id: "modules", label: "Modules", icon: RectangleGroupIcon },
          { id: "object-views", label: "Object views", icon: WindowIcon },
        ],
      },
    ],
  },
  {
    id: "ai",
    group: "build",
    label: "AI",
    icon: SparklesIcon,
    sections: [
      {
        title: "Build",
        items: [
          { id: "delegations", label: "Delegations", icon: BoltIcon },
          { id: "knowledge", label: "Knowledge", icon: BookOpenIcon },
          { id: "evaluations", label: "Evaluations", icon: ClipboardDocumentCheckIcon },
        ],
      },
    ],
  },
  {
    id: "delivery",
    group: "run",
    label: "Delivery",
    icon: TruckIcon,
    sections: [
      {
        title: "Install",
        items: [
          { id: "marketplace", label: "Marketplace", icon: BuildingStorefrontIcon },
          { id: "installations", label: "Installations", icon: WrenchScrewdriverIcon },
        ],
      },
      {
        title: "Release",
        items: [
          { id: "products", label: "Products", icon: CubeIcon },
          { id: "versions", label: "Versions", icon: TagIcon },
          { id: "test-plans", label: "Test plans", icon: BeakerIcon },
          { id: "sample-sets", label: "Sample sets", icon: QueueListIcon },
        ],
      },
    ],
  },
  {
    id: "operations",
    group: "run",
    label: "Operations",
    icon: ChartBarIcon,
    sections: [
      {
        title: "Observe",
        items: [
          { id: "runs", label: "Runs", icon: PlayIcon },
          { id: "logs", label: "Logs", icon: DocumentTextIcon },
          { id: "traces", label: "Traces", icon: MapIcon },
          { id: "metrics", label: "Metrics", icon: PresentationChartLineIcon },
          { id: "alerts", label: "Alerts", icon: BellAlertIcon },
          { id: "schedules", label: "Schedules", icon: ClockIcon },
          { id: "dispatches", label: "Device dispatches", icon: QueueListIcon },
          { id: "effects", label: "Effects", icon: BoltIcon },
          { id: "health", label: "Health", icon: HeartIcon },
          { id: "audit", label: "Audit", icon: ShieldCheckIcon },
        ],
      },
    ],
  },
  {
    id: "admin",
    group: "manage",
    label: "Admin",
    icon: Cog6ToothIcon,
    sections: [
      {
        title: "People",
        items: [
          { id: "members", label: "Members", icon: UsersIcon },
          { id: "people", label: "People", icon: UserIcon },
          { id: "teams", label: "Teams", icon: UserGroupIcon },
          { id: "organization", label: "Organization", icon: BuildingOffice2Icon },
        ],
      },
      {
        title: "Access",
        items: [
          { id: "access-requests", label: "Access requests", icon: InboxIcon },
          { id: "roles", label: "Roles & permissions", icon: KeyIcon },
          { id: "policies", label: "Policies & inspector", icon: ShieldCheckIcon },
          { id: "markings", label: "Markings", icon: TagIcon },
          { id: "support-grants", label: "Support grants", icon: LifebuoyIcon },
          { id: "tokens", label: "Personal tokens", icon: FingerPrintIcon },
        ],
      },
      {
        title: "Workspace",
        items: [
          { id: "capabilities", label: "Capabilities", icon: SquaresPlusIcon },
          { id: "models", label: "Models", icon: CpuChipIcon },
          { id: "ai-usage", label: "AI usage", icon: ChartPieIcon },
          { id: "ai-limits", label: "AI limits", icon: AdjustmentsHorizontalIcon },
          { id: "vocabulary", label: "Language and vocabulary", icon: LanguageIcon },
          { id: "credentials", label: "Credentials", icon: LockClosedIcon },
          { id: "settings", label: "Settings", icon: Cog6ToothIcon },
        ],
      },
    ],
  },
  {
    id: "host",
    group: "manage",
    label: "Host",
    icon: ServerIcon,
    sections: [
      {
        title: "Operate",
        items: [
          { id: "tenants", label: "Tenants", icon: BuildingOfficeIcon },
          { id: "alerts", label: "Host alerts", icon: BellAlertIcon },
          { id: "plans", label: "Plans", icon: ScaleIcon },
        ],
      },
    ],
  },
];

export function locate(path: string, available: App[] = apps) {
  const [, appId, itemId] = path.split("/");
  const app = available.find((candidate) => candidate.id === appId) ?? available[0];
  const items = app.sections.flatMap((section) => sectionItems(section));
  const direct = items.find((candidate) => candidate.id === itemId) ?? app.routes?.find((candidate) => candidate.id === itemId);
  const item = direct ?? items[0];
  return { app, item, found: (!appId || app.id === appId) && (!itemId || Boolean(direct)) };
}

export function pathOf(app: App, item?: NavItem) {
  const fallback = app.sections.flatMap((section) => sectionItems(section))[0];
  const entry = item ?? fallback;
  return entry.href ?? `/${app.id}/${entry.id}`;
}

const CROSS_APP_LINK_RE = /^\[[^\]]+\]\((\/([a-z0-9_-]+)\/([a-z0-9_.-]+))\)$/;
const CONFIG_SLUG_RE = /(?:^|_)(?:settings?|configs?|polic(?:y|ies)|postingrule|tax_template|tax_rule|withholding|fiscal_year|dimension|account_category|report_template|mode_of_payment|payment_terms|currency_exchange|cost_centers|company|item_group|item_attribute|packunit|suppliergroup)(?:$|_)/i;
const localSlugOf = (value?: string) => (value && value.includes(".") ? value.slice(value.indexOf(".") + 1) : value ?? "");

function findMenuPage(view: Api.ApplicationView, pageName: string): Api.ApplicationPage | undefined {
  for (const grp of view.menu ?? []) {
    for (const p of grp.entries ?? []) {
      if (p.name === pageName) return p;
    }
    for (const sub of grp.groups ?? []) {
      for (const p of sub.entries ?? []) {
        if (p.name === pageName) return p;
      }
    }
  }
  return undefined;
}

function menuEntries(entries: Api.ApplicationPage[] | undefined, entities: Api.EntityInfo[], allViews: Api.ApplicationView[] = []): NavItem[] {
  return (entries ?? []).flatMap((page): NavItem[] => {
    if (page.kind === "note") {
      const linkMatch = CROSS_APP_LINK_RE.exec((page.body ?? "").trim());
      if (linkMatch) {
        const [, targetHref, targetAppId, targetPageId] = linkMatch;
        const slugIdx = targetPageId.indexOf(".");
        const pageSlug = slugIdx >= 0 ? targetPageId.slice(slugIdx + 1) : targetPageId;
        let resolvedView = allViews.find((v) => (v.name || v.app) === targetAppId);
        let resolvedPage = resolvedView ? findMenuPage(resolvedView, targetPageId) : undefined;
        let resolvedHref = targetHref;
        if (!resolvedPage && slugIdx >= 0) {
          for (const candidateView of allViews) {
            const candidateAppId = candidateView.name || candidateView.app;
            const candidatePageId = `${candidateAppId}.${pageSlug}`;
            const found = findMenuPage(candidateView, candidatePageId);
            if (found) {
              resolvedView = candidateView;
              resolvedPage = found;
              resolvedHref = `/${candidateAppId}/${candidatePageId}`;
              break;
            }
          }
        }
        if (!resolvedView || !resolvedPage) return [];
        const targetObj = resolvedPage.object;
        const resolvedIcon = targetObj
          ? iconOf(entities.find((entity) => entity.type === targetObj)?.icon, ArrowTopRightOnSquareIcon)
          : ArrowTopRightOnSquareIcon;
        return [{ id: page.name, label: page.title, icon: resolvedIcon, href: resolvedHref, kind: "page" }];
      }
      return [{ id: page.name, label: page.title, icon: DocumentTextIcon, kind: "note", body: page.body }];
    }
    if (page.kind === "dashboard") {
      return [{ id: page.name || "dashboard", label: page.title || "Dashboard", icon: ChartPieIcon, kind: "dashboard" }];
    }
    if (page.kind === "report" && page.object) {
      return [{ id: page.name, label: page.title, icon: ChartBarIcon, kind: "report", object: page.object, report: page.report }];
    }
    if (page.kind === "canvas" && page.view) {
      return [{ id: page.name, label: page.title, icon: SquaresPlusIcon, kind: "canvas", view: page.view, object: page.object, description: page.description }];
    }
    if (!page.object) return [];
    return [{
      id: page.name,
      label: page.title,
      icon: iconOf(entities.find((entity) => entity.type === page.object)?.icon, RectangleGroupIcon),
      kind: "page",
      object: page.object,
      description: page.description,
    }];
  });
}

export function installedApps(views: Api.ApplicationView[], entities: Api.EntityInfo[]): App[] {
  const reportHosts = new Set(
    entities.filter((e) => ((e.view as { reports?: { name: string }[] } | undefined)?.reports?.length ?? 0) > 0).map((e) => e.type),
  );
  return views.flatMap((view) => {
    const id = view.name || view.app;
    const isDedicatedConfigApp = /(?:^|[-_])settings$/i.test(id) || view.surface === "master-data" || id === "build";
    const explicitSettings: { type: string; label: string; description?: string }[] = [];
    const settingsRoutes: NavItem[] = [];
    let settingsTitle = "";
    const rawSections = (view.menu ?? []).flatMap((group, index): NavSection[] => {
      if (group.layout === "settings") {
        if (!settingsTitle && group.title) settingsTitle = group.title;
        settingsRoutes.push(...menuEntries(group.entries, entities, views));
        for (const page of group.entries ?? []) {
          if (page.object && !explicitSettings.some((s) => s.type === page.object)) {
            explicitSettings.push({ type: page.object, label: page.title || page.name, description: page.description });
          }
        }
        return [];
      }
      const items = menuEntries(group.entries, entities, views);
      const groups = (group.groups ?? []).flatMap((sub, subIndex): NavGroup[] => {
        const subItems = menuEntries(sub.entries, entities, views);
        return subItems.length ? [{ id: sub.id || subItems[0]?.id || `${group.id || index}-${subIndex}`, title: sub.title || "Pages", collapsed: sub.collapsed, items: subItems }] : [];
      });
      return items.length || groups.length
        ? [{ id: group.id || items[0]?.id || groups[0]?.id || `section-${index}`, title: group.title || "Pages", collapsed: group.collapsed, items, groups: groups.length ? groups : undefined }]
        : [];
    });
    const allRoutes = [...rawSections.flatMap(sectionItems), ...settingsRoutes];
    if (!rawSections.length && !explicitSettings.length) return [];
    const seenReports = new Set(allRoutes.filter((entry) => entry.kind === "report").map((entry) => `${entry.object}:${entry.report}`));
    const appObjects = Array.from(new Set([...allRoutes.flatMap((entry) => entry.object ? [entry.object] : []), ...explicitSettings.map((s) => s.type)]));
    const declaredReports: NavItem[] = appObjects.flatMap((objectType) => {
      const entity = entities.find((candidate) => candidate.type === objectType);
      const reports = (entity?.view as { reports?: { name: string; title?: string }[] } | undefined)?.reports ?? [];
      return reports.flatMap((rep): NavItem[] => {
        if (!rep.name || seenReports.has(`${objectType}:${rep.name}`)) return [];
        seenReports.add(`${objectType}:${rep.name}`);
        return [{ id: `${objectType}--${rep.name}`, label: rep.title || rep.name, icon: ChartBarIcon, kind: "report", object: objectType, report: rep.name }];
      });
    });
    const settingTypes = new Set(explicitSettings.map((s) => s.type));
    const canFoldToSettings = (entry: NavItem) => {
      if (isDedicatedConfigApp || !entry.object || entry.href || (entry.kind && entry.kind !== "page")) return false;
      if (reportHosts.has(entry.object)) return false;
      return CONFIG_SLUG_RE.test(localSlugOf(entry.object)) || CONFIG_SLUG_RE.test(localSlugOf(entry.id));
    };
    const totalPageEntries = allRoutes.filter((entry) => Boolean(entry.object) && (!entry.kind || entry.kind === "page"));
    const foldableExist = !isDedicatedConfigApp && totalPageEntries.some((entry) => !canFoldToSettings(entry) && !settingTypes.has(entry.object!));
    const canonicalHrefs = new Set(
      rawSections
        .flatMap(sectionItems)
        .filter((entry) => Boolean(entry.object) && !entry.href && (!entry.kind || entry.kind === "page"))
        .map((entry) => `/${id}/${entry.id}`),
    );
    const seenHrefs = new Set<string>();
    const seenVisibleObjects = new Set<string>();
    const filterItems = (items: NavItem[]) => items.filter((entry) => {
      if (entry.href) {
        if (canonicalHrefs.has(entry.href) || seenHrefs.has(entry.href)) return false;
        seenHrefs.add(entry.href);
        return true;
      }
      if (!entry.object || (entry.kind && entry.kind !== "page")) return true;
      if (foldableExist && canFoldToSettings(entry)) {
        if (!settingTypes.has(entry.object)) {
          settingTypes.add(entry.object);
          explicitSettings.push({ type: entry.object, label: entry.label, description: entry.description });
        }
        return false;
      }
      if (settingTypes.has(entry.object) || seenVisibleObjects.has(entry.object)) return false;
      seenVisibleObjects.add(entry.object);
      return true;
    });
    const filteredSections = rawSections.flatMap((sec): NavSection[] => {
      const items = filterItems(sec.items);
      const groups = (sec.groups ?? []).flatMap((sub): NavGroup[] => {
        const subItems = filterItems(sub.items);
        return subItems.length ? [{ ...sub, items: subItems }] : [];
      });
      return items.length || groups.length ? [{ ...sec, items, groups: groups.length ? groups : undefined }] : [];
    });
    const ledgerSec = filteredSections.find((sec) => sec.items.some((item) => localSlugOf(item.object) === "book"));
    const lonePeriodIdx = ledgerSec
      ? filteredSections.findIndex((sec) => sec !== ledgerSec && !sec.groups?.length && sec.items.length === 1 && localSlugOf(sec.items[0].object) === "period")
      : -1;
    if (ledgerSec && lonePeriodIdx >= 0) {
      ledgerSec.items.push(...filteredSections[lonePeriodIdx].items);
      filteredSections.splice(lonePeriodIdx, 1);
    }
    const isReportsSection = (sec: NavSection) => {
      const rawId = (sec.id ?? "").trim().toLowerCase();
      const rawTitle = sec.title.trim();
      const pages = sectionItems(sec);
      return rawId === "reports" || rawTitle.toLowerCase() === "reports" || rawTitle === t("Reports") || (pages.length > 0 && pages.every((entry) => entry.kind === "report"));
    };
    const existingReportSections = filteredSections.filter(isReportsSection);
    const businessSections = filteredSections.filter((sec) => !isReportsSection(sec));
    const mergedReportGroups = existingReportSections.flatMap((sec) => sec.groups ?? []);
    const mergedReportItems = [...existingReportSections.flatMap((sec) => sec.items), ...declaredReports];
    const reportSections: NavSection[] = mergedReportItems.length > 0 || mergedReportGroups.length > 0
      ? [{
          id: existingReportSections[0]?.id || "reports",
          title: existingReportSections[0]?.title || "Reports",
          collapsed: existingReportSections[0]?.collapsed,
          items: mergedReportItems,
          groups: mergedReportGroups.length ? mergedReportGroups : undefined,
        }]
      : [];
    const resolvedSettingsTitle = settingsTitle || "Settings";
    const sid = settingsItemId(resolvedSettingsTitle);
    const settingsSections: NavSection[] = explicitSettings.length
      ? [{ id: sid, title: "", items: [{ id: sid, label: resolvedSettingsTitle, icon: Cog6ToothIcon, settings: explicitSettings }] }]
      : [];
    const sections = [...businessSections, ...reportSections, ...settingsSections];
    if (!sections.length) return [];
    const allItems = sections.flatMap((section) => sectionItems(section));
    const hasDashboardEntry = allItems.some((page) => page.id === "dashboard" || page.kind === "dashboard");
    const dashboard = view.dashboard?.length ? view.dashboard : undefined;
    if (dashboard && !hasDashboardEntry && sections[0]) {
      sections[0].items = [{ kind: "dashboard", id: "dashboard", label: "Dashboard", icon: ChartPieIcon }, ...sections[0].items];
    }
    const builtinIcon = id === "build" ? WrenchScrewdriverIcon : undefined;
    const group: RailGroup = id === "build" ? "build" : "installed";
    return [{ id, label: view.title, description: view.description, icon: view.icon ? iconOf(view.icon, RectangleGroupIcon) : (builtinIcon ?? RectangleGroupIcon), badge: !view.icon && !builtinIcon, group, sections, routes: allRoutes, dashboard, packageId: view.package, hasDemo: view.hasDemo, canLoadDemo: view.canLoadDemo, surface: view.surface }];
  });
}

export const MASTER_DATA_PATH = "/master-data/overview";
export const settingsHref = (href: string, type: string) => `${href}#${encodeURIComponent(type)}`;

export function masterDataCenter(installed: App[]): App {
  return {
    id: "master-data", label: "Master data", description: "Shared records from the master data available in this workspace.", icon: ArchiveBoxIcon, group: "installed",
    sections: [
      { id: "overview", title: "", items: [{ id: "overview", label: "Overview", icon: Squares2X2Icon }] },
      ...installed.filter((app) => app.surface === "master-data").map((app) => ({
        id: app.id, title: app.label,
        items: app.sections.flatMap(sectionItems).map((item) => ({ ...item, id: `${app.id}/${item.id}`, href: pathOf(app, item) })),
      })),
    ],
  };
}

export function navigationApps(installed: App[], canManage = false): App[] {
  const center = masterDataCenter(installed);
  return [...(canManage || center.sections.length > 1 ? [center] : []), ...installed.filter((app) => app.surface !== "master-data" && app.id !== "build")];
}

export function visibleObjectEntries(app: App): NavItem[] {
  return app.sections.flatMap(sectionItems).filter((entry) => Boolean(entry.object) && (!entry.kind || entry.kind === "page"));
}
