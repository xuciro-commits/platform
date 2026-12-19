import { AppShell, useAppShellMobile } from "@astryxdesign/core/AppShell";
import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { useHotkeys } from "@astryxdesign/core/hooks";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { MobileNav } from "@astryxdesign/core/MobileNav";
import { useToast } from "@astryxdesign/core/Toast";
import { lazy, type ReactNode, Suspense, useEffect, useMemo } from "react";
import { type App, apps, installedApps, locate, MASTER_DATA_PATH, type NavItem, navigationApps, pathOf, sectionItems } from "../apps";
import { entries } from "../apps/entries";
import { type Api, useRead, useSession } from "../host";
import { setCurrency, setDateFormat, setLanguage, setNumberFormat, setTimeZone, t } from "../i18n";
import { CallDock } from "../pages/CallDock";
import { useGutter } from "../pages/frame";
import { motionStyles } from "../pages/motion";
import { Records } from "../pages/RecordList";
import { StudioBranchBar } from "../pages/StudioBranchBar";
import { useRecordHome } from "../recordRoutes";
import { navigate, useHash, usePath, useSearch } from "../router";
import { AppRail } from "./AppRail";
import { hydrateAccentTone, hydrateStyleTheme, setAppearance } from "./appearance";
import { AppSidebar } from "./AppSidebar";
import { openSettingsPanel } from "./MemberMenu";
import { isProfilePreferenceRecent, scheduleProfilePreference, setActiveShellPrincipal } from "./shellPreferences";
import type { SettingsPanelId } from "./settings/SettingsDialog";
import { CommandSearch } from "./CommandSearch";
import { ErrorBoundary } from "./ErrorBoundary";
import { legacyTarget } from "./legacy";
import { SidebarControlProvider, SidebarToggleButton, useSidebarControl } from "./sidebarControl";
import {
  AppRailDrawer,
  type AppRailDrawerController,
  AppRailResizeSash,
  SidebarDrawer,
  type SidebarDrawerController,
  SidebarResizeSash,
  useAppRailDrawer,
  useSidebarDrawer,
} from "./SidebarDrawer";
import { SignIn } from "./SignIn";
import { SignUpPage } from "./SignUpPage";
import { WorkspaceEntry } from "./WorkspaceEntry";

const AppDashboard = lazy(() => import("../pages/AppDashboard").then((module) => ({ default: module.AppDashboard })));
const SettingsTables = lazy(() => import("../pages/SettingsTables").then((module) => ({ default: module.SettingsTables })));
const NotePage = lazy(() => import("../pages/NotePage").then((module) => ({ default: module.NotePage })));
const CustomViewCanvasPage = lazy(() => import("../pages/CustomViewSurface").then((module) => ({ default: module.CustomViewCanvasPage })));
const WebChatPortalPage = lazy(() => import("../pages/WebChatPortalPage").then((module) => ({ default: module.WebChatPortalPage })));
const PublicPortalPage = lazy(() => import("../pages/PublicPortalPage").then((module) => ({ default: module.PublicPortalPage })));
const PublicDocsPage = lazy(() => import("../pages/PublicDocsPage").then((module) => ({ default: module.PublicDocsPage })));
const emptyEntities: Api.EntityInfo[] = [];

export function Shell() {
  const session = useSession();
  const rawPath = usePath();
  const movedPrefixes: [string, string][] = [
    ["/build/applications", "/ontology/modules"],
    ["/build/pages", "/ontology/object-views"],
    ["/build/objects", "/ontology/object-types"],
    ["/home/projects", "/ontology/modules"],
    ["/home/proposals", "/ontology/branches"],
    ["/logic/automations", "/ontology/automations"],
    ["/logic/functions", "/ai/functions"],
    ["/apps/modules", "/ontology/modules"],
    ["/apps/object-views", "/ontology/object-views"],
    ["/delivery/marketplace", "/admin/marketplace"],
    ["/delivery/installations", "/admin/installations"],
    ["/delivery/products", "/ontology/products"],
    ["/delivery/versions", "/ontology/products"],
    ["/delivery/test-plans", "/ontology/test-plans"],
    ["/delivery/sample-sets", "/ontology/test-plans"],
    ["/data/schedules", "/operations/schedules"],
    ["/operations/audit", "/admin/audit"],
    ["/admin/models", "/ai/models"],
    ["/admin/ai-usage", "/ai/ai-usage"],
    ["/admin/ai-limits", "/ai/ai-limits"],
    ["/admin/credentials", "/data/connections"],
  ];
  const exactRedirects: Record<string, string> = {
    "/admin/master-data": MASTER_DATA_PATH,
    "/build": "/ontology/object-types",
    "/logic": "/ontology/automations",
    "/apps": "/ontology/modules",
    "/delivery": "/admin/marketplace",
    "/admin/tokens": "/home/overview",
  };
  let path = exactRedirects[rawPath] ?? rawPath;
  if (path === rawPath) {
    for (const [fromPrefix, toPrefix] of movedPrefixes) {
      if (rawPath === fromPrefix || rawPath.startsWith(`${fromPrefix}/`)) {
        path = toPrefix + rawPath.slice(fromPrefix.length);
        break;
      }
    }
  }
  const search = useSearch();
  const hasInvite = Boolean(new URLSearchParams(search).get("invite"));
  const hash = useHash();
  const recordHref = useRecordHome();
  const legacy = useMemo(() => legacyTarget(hash, recordHref), [hash, recordHref]);
  const toast = useToast();
  const segments = path.split("/");
  const hasTenant = Boolean(session?.tenant);
  const signInOptions = useRead<Api.SignIn>(!session && path === "/" ? "/v1/sign-in" : null);
  const projected = useRead<Api.ApplicationView[]>(hasTenant ? "/v1/applications" : null);
  const me = useRead<Api.MeView>(hasTenant ? "/v1/me" : null);
  const entities = useRead<Api.EntityInfo[]>(hasTenant ? "/v1/entities" : null);
  useEffect(() => {
    if (me.status !== "ready") return;
    setActiveShellPrincipal(me.data.principalId);
    setLanguage(me.data.language);
    setTimeZone(me.data.account.effective.timezone);
    setDateFormat(me.data.account.effective.dateFormat);
    setNumberFormat(me.data.account.effective.numberFormat || me.data.tenant?.settings?.numberFormat || "1,234.56");
    setCurrency(me.data.currency || me.data.tenant?.settings?.currency || "EUR");
    if (!isProfilePreferenceRecent()) {
      setAppearance(me.data.account.theme);
      hydrateStyleTheme(me.data.account.styleTheme);
      hydrateAccentTone(me.data.account.accentTone);
    }
  }, [me]);
  const signedIn = hasTenant && me.status !== "loading";
  const resourcePath = signedIn && legacy && legacy !== "unmatched" && "rid" in legacy
    ? `/v1/resources/${encodeURIComponent(legacy.rid)}`
    : null;
  const resource = useRead<Api.ResourceEntry>(resourcePath);
  useEffect(() => {
    if (!signedIn || !legacy || location.hash !== hash) return;
    let destination: string | undefined;
    if (legacy !== "unmatched") {
      if ("path" in legacy) {
        destination = legacy.path;
      } else {
        if (resource.path !== resourcePath || resource.status === "loading") return;
        if (resource.status === "ready" && resource.data.type && resource.data.draft) {
          destination = recordHref(resource.data.type, resource.data.draft) + legacy.tab;
        }
      }
    }
    void navigate(destination ?? "/home/overview", null, true);
    if (!destination) toast({ body: t("This legacy link has no corresponding page in the new frontend.") });
  }, [signedIn, legacy, hash, resource, resourcePath, toast, recordHref]);
  const installed = useMemo(() => projected.status === "ready"
    ? installedApps(projected.data, entities.status === "ready" ? entities.data : emptyEntities).filter((app) => !apps.some((known) => known.id === app.id))
    : [], [projected, entities]);
  const available = useMemo(() => {
    if (me.status !== "ready") return apps;
    const admin = me.data.apps.some((entry) => entry.id === "platform");
    const host = Boolean(me.data.hostAdmin);
    const builder = admin || host || me.data.apps.some((entry) => entry.id === "build" && entry.role !== "user");
    const ai = builder || me.data.apps.some((entry) => entry.id === "ai" || entry.id === "agent");
    const operations = builder || me.data.apps.some((entry) => entry.id === "flow" || entry.id === "data");
    const granted: Record<string, boolean> = {
      home: true,
      messages: true,
      data: builder,
      ontology: builder,
      ai,
      operations,
      admin,
      host,
    };
    const fixed = apps.filter((known) => granted[known.id]);
    return [...fixed, ...navigationApps(installed, admin)];
  }, [installed, me]);
  useEffect(() => {
    if (!signedIn || rawPath === path) return;
    if (rawPath === "/admin/tokens") {
      openSettingsPanel("tokens");
      void navigate("/home/overview", null, true);
      return;
    }
    if (rawPath === "/delivery/versions" && !search) {
      void navigate("/ontology/products?surface=versions", null, true);
      return;
    }
    if (rawPath === "/delivery/sample-sets" && !search) {
      void navigate("/ontology/test-plans?surface=samples", null, true);
      return;
    }
    void navigate(path + search, null, true);
  }, [signedIn, rawPath, path, search]);
  useEffect(() => {
    if (!signedIn || !search) return;
    const params = new URLSearchParams(search);
    const panel = params.get("settings");
    if (panel === "field") {
      void navigate("/data/devices", null, true);
      return;
    }
    if (panel && ["profile", "voice", "access", "tokens", "security", "appearance", "notifications", "language"].includes(panel)) {
      openSettingsPanel(panel as SettingsPanelId);
      params.delete("settings");
      const rest = params.toString();
      void navigate(path + (rest ? `?${rest}` : ""), null, true);
    }
  }, [signedIn, path, search]);
  const directObject = segments[1] === "ontology" && segments[2] === "objects" && Boolean(segments[3]);
  const routes = me.status === "ready" ? [...available, ...installed.filter((candidate) => !available.some((app) => app.id === candidate.id))] : available;
  const { app, item, found } = locate(path, directObject ? apps : routes);
  const navApp = available.find((candidate) => candidate.id === app.id)
    ?? available.find((candidate) => candidate.sections.some((section) => sectionItems(section).some((entry) => entry.href === pathOf(app, item))))
    ?? available[0];
  const navItem = found
    ? (navApp.sections.flatMap(sectionItems).find((entry) => pathOf(navApp, entry) === pathOf(app, item))
      ?? (item.object ? navApp.sections.flatMap(sectionItems).find((entry) => entry.settings?.some((s) => s.type === item.object)) : undefined))
    : undefined;
  const object = item.object ?? (app.id === "ontology" && item.id === "objects" ? decodeURIComponent(segments[3] ?? "") : "");
  const listPath = app.id === "ontology" && item.id === "objects" ? `/ontology/objects/${encodeURIComponent(object)}` : item.object ? `/${app.id}/${item.id}` : undefined;
  if (path === "/welcome" || path === "/site" || segments[1] === "welcome" || segments[1] === "site") {
    const slug = segments[1] === "welcome" || segments[1] === "site" ? decodeURIComponent(segments[2] ?? "") : "";
    return (
      <ErrorBoundary resetKey={path}>
        <Suspense fallback={null}><PublicPortalPage slug={slug} fallbackToLanding={!slug} /></Suspense>
      </ErrorBoundary>
    );
  }
  if (path === "/docs" || segments[1] === "docs") {
    const space = decodeURIComponent(segments[2] ?? "");
    const slug = decodeURIComponent(segments[3] ?? "");
    return (
      <ErrorBoundary resetKey={path}>
        <Suspense fallback={null}><PublicDocsPage space={space} slug={slug} /></Suspense>
      </ErrorBoundary>
    );
  }
  if (path === "/webchat") {
    return (
      <ErrorBoundary resetKey="webchat">
        <Suspense fallback={null}><WebChatPortalPage /></Suspense>
      </ErrorBoundary>
    );
  }
  if (!session) {
    if (path === "/signup") return <SignUpPage />;
    if (path === "/sign-in") return <SignIn />;
    const forcePortal = new URLSearchParams(search).get("portal") === "1";
    if (path === "/" && (forcePortal || (signInOptions.status === "ready" && !signInOptions.data.issuer && (signInOptions.data.identities?.length ?? 0) === 0))) {
      return (
        <ErrorBoundary resetKey="public-root">
          <Suspense fallback={null}><PublicPortalPage slug="" fallbackToLanding /></Suspense>
        </ErrorBoundary>
      );
    }
    return <SignIn />;
  }
  if (!session.tenant || path === "/onboarding" || hasInvite) return <WorkspaceEntry />;
  if (legacy) return null;
  const Entry = entries[`${app.id}/${item.id}`];
  const retiredLink = projected.status === "ready" && segments[3] && !directObject && !routes.some((application) => application.id === segments[1]);
  const missing = !found && projected.status === "ready" && me.status === "ready";
  const content = retiredLink ? <RetainedRecord key={path} path={path} />
    : missing ? <Missing home={pathOf(navApp)} label={t(navApp.label)} />
    : Entry ? <Entry key={`${app.id}/${item.id}`} />
    : item.kind === "note" ? <NotePage key={`${app.id}/${item.id}`} title={item.label} body={item.body ?? ""} />
    : item.kind === "canvas" && item.view ? <CustomViewCanvasPage key={`${app.id}/${item.id}`} packageId={app.packageId} namespace={app.id} viewName={item.view} title={item.label} object={item.object} />
    : app.dashboard && (item.id === "dashboard" || item.kind === "dashboard") ? <AppDashboard key={app.id} app={app} title={item.label} blocks={app.dashboard} listOf={(type) => listOf(app, type)} />
    : app.group === "installed" && item.settings ? <SettingsTables key={`${app.id}/${item.id}`} title={item.label} types={item.settings.map((setting) => setting.type)} />
    : app.group === "installed" && item.object && listPath ? <Records key={`${app.id}/${item.id}`} declared={{ title: item.label, about: item.description ?? "", type: item.object }} listPath={listPath} id={segments[3]} report={item.report} />
    : null;
  if (segments[segments.length - 1] === "print") {
    return (
      <ErrorBoundary resetKey={path}>
        <Suspense fallback={null}>{content}</Suspense>
      </ErrorBoundary>
    );
  }
  return (
    <CommandSearch app={navApp} item={navItem ?? sectionItems(navApp.sections[0])[0]} apps={available} entities={entities.status === "ready" ? entities.data : emptyEntities} object={object || undefined} tenant={session.tenant}>
      <WorkspaceShellFrame
        path={path}
        pageKey={`${app.id}/${item.id}`}
        navApp={navApp}
        navItem={navItem}
        available={available}
        object={object || undefined}
        listPath={listPath}
        account={me.status === "ready" ? me.data.account : undefined}
      >
        {content}
      </WorkspaceShellFrame>
    </CommandSearch>
  );
}

function WorkspaceShellFrame({
  path,
  pageKey,
  navApp,
  navItem,
  available,
  object,
  listPath,
  account,
  children,
}: {
  path: string;
  pageKey: string;
  navApp: App;
  navItem?: NavItem;
  available: App[];
  object?: string;
  listPath?: string;
  account?: Api.Account;
  children: ReactNode;
}) {
  const rail = useAppRailDrawer({ onPersist: (railExpanded) => scheduleProfilePreference({ railExpanded }), isWritePending: isProfilePreferenceRecent });
  const drawer = useSidebarDrawer({ onPersist: (sidebarWidth, sidebarCollapsed) => scheduleProfilePreference({ sidebarWidth, sidebarCollapsed }), isWritePending: isProfilePreferenceRecent });
  useEffect(() => {
    if (!account) return;
    rail.hydrate(account.railExpanded);
    drawer.hydrate(account.sidebarWidth, account.sidebarCollapsed);
  }, [account?.railExpanded, account?.sidebarCollapsed, account?.sidebarWidth, drawer.hydrate, rail.hydrate]);
  return (
    <SidebarControlProvider
      collapsed={drawer.collapsed}
      collapse={drawer.collapse}
      expand={drawer.expand}
      toggle={drawer.toggle}
    >
      <AppShell
        contentPadding={0}
        sideNav={<Navigation app={navApp} item={navItem} apps={available} object={object} listPath={listPath} rail={rail} drawer={drawer} />}
        mobileNav={{ content: (
          <MobileNav header={<AppRail current={navApp} apps={available} compact />}>
            <AppSidebar app={navApp} item={navItem} apps={available} object={object} listPath={listPath} inDrawer />
          </MobileNav>
        ) }}
      >
        <SidebarHotkeys onToggle={drawer.toggle} />
        <ErrorBoundary resetKey={path}>
          <ErrorBoundary resetKey="calls"><CallDock /></ErrorBoundary>
          <VStack key={pageKey} xstyle={[motionStyles.pageSlot, motionStyles.contentEnter]}>
            <Suspense fallback={null}>
              {navApp.id === "ontology" && <StudioBranchBar />}
              <HeaderlessSidebarExpand />
              {children}
            </Suspense>
          </VStack>
        </ErrorBoundary>
      </AppShell>
    </SidebarControlProvider>
  );
}

function SidebarHotkeys({ onToggle }: { onToggle: () => void }) {
  const { isMobile } = useAppShellMobile();
  useHotkeys([
    ...["meta+b", "ctrl+b"].map((keys) => ({ keys, onPress: onToggle, allowInInputs: true, isDisabled: isMobile })),
    { keys: "[", onPress: onToggle, isDisabled: isMobile },
  ]);
  return null;
}

function HeaderlessSidebarExpand() {
  const gutter = useGutter();
  const control = useSidebarControl();
  const { isMobile } = useAppShellMobile();
  if (!control || !control.collapsed || isMobile || control.hasInlineHeader) return null;
  return (
    <HStack paddingInline={gutter} paddingBlockStart={3}>
      <SidebarToggleButton mode="expand" />
    </HStack>
  );
}

function listOf(app: App, type: string) {
  const page = [...app.sections.flatMap((section) => sectionItems(section)), ...(app.routes ?? [])].find((item) => item.object === type && item.kind !== "report");
  return page && `/${app.id}/${page.id}`;
}

function Missing({ home, label }: { home: string; label: string }) {
  return (
    <EmptyState
      headingLevel={1}
      title={t("This page does not exist")}
      description={t("The address may be mistyped, or the page was moved or removed.")}
      actions={<Button label={t("Open {app}").replace("{app}", label)} variant="primary" href={home} />}
    />
  );
}

function RetainedRecord({ path }: { path: string }) {
  const [, app, page, id, tab] = path.split("/");
  const search = useSearch();
  const link = useRead<Api.RetainedRecordLink>(`/v1/applications/${app}/${page}/records/${id}`);
  useEffect(() => {
    if (link.status === "ready") {
      void navigate(`/ontology/objects/${encodeURIComponent(link.data.object)}/${id}${tab ? `/${tab}` : ""}${search}`, null, true);
    }
  }, [id, tab, search, link]);
  return (link.status === "refused" || link.status === "error")
    ? <EmptyState headingLevel={2} title={t("You cannot see this record")} description={link.reason} />
    : null;
}

function Navigation({
  app,
  item,
  apps,
  object,
  listPath,
  rail,
  drawer,
}: {
  app: App;
  item?: NavItem;
  apps: App[];
  object?: string;
  listPath?: string;
  rail: AppRailDrawerController;
  drawer: SidebarDrawerController;
}) {
  const { isMobile } = useAppShellMobile();
  if (isMobile) return <AppSidebar app={app} item={item} apps={apps} object={object} listPath={listPath} />;
  return (
    <HStack height="100%">
      <AppRailDrawer controller={rail}>
        <AppRail current={app} apps={apps} expanded={rail.showExpanded} onExpand={drawer.expand} />
      </AppRailDrawer>
      <AppRailResizeSash controller={rail} sidebarCollapsed={drawer.collapsed && !drawer.dragVisual} />
      <SidebarDrawer controller={drawer}>
        <AppSidebar app={app} item={item} apps={apps} object={object} listPath={listPath} onCollapse={drawer.collapse} />
      </SidebarDrawer>
      <SidebarResizeSash controller={drawer} />
    </HStack>
  );
}
