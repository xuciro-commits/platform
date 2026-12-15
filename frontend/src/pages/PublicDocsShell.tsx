import { Button } from "@astryxdesign/core/Button";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Divider } from "@astryxdesign/core/Divider";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { useHotkeys, useMediaQuery } from "@astryxdesign/core/hooks";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { Kbd } from "@astryxdesign/core/Kbd";
import { HStack, Layout, LayoutContent, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { SideNav, SideNavItem, SideNavSection } from "@astryxdesign/core/SideNav";
import { TabList, Tab } from "@astryxdesign/core/TabList";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { borderVars, colorVars, shadowVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowUpRightIcon, Bars3Icon, BookOpenIcon, CircleStackIcon, PuzzlePieceIcon, ShieldCheckIcon, CpuChipIcon, ServerStackIcon, ClockIcon,
  CubeIcon, GlobeAltIcon, MagnifyingGlassIcon,
  MoonIcon, SparklesIcon, SunIcon, XMarkIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import {
  lazy, Suspense, type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent, type ReactNode,
  useCallback, useEffect, useMemo, useState,
} from "react";
import {
  type PublicPortalDocSpaceView, type PublicPortalSearchHit, type PublicPortalSiteView,
  searchPublicPortal, useSession,
} from "../host";
import { setLanguage, t, useLocale } from "../i18n";
import { navigate, usePath } from "../router";
import { setAppearance, useIsDark } from "../shell/appearance";
import { countTreeArticles, DocNavBranch, DocsStageFooter, filterDocNodes } from "./DocsShellChrome";
import { type OfficialPackageDocs } from "../host/portal";
import { docDomains, flattenDocs, packageSpace, packageTitle, type DocDomain, type DocGroup } from "./docsDomains";

const WebChatPortalPage = lazy(() => import("./WebChatPortalPage").then((m) => ({ default: m.WebChatPortalPage })));
const SIDEBAR_WIDTH_KEY = "platform:docs-sidebar-width";
const OPEN_GROUPS_KEY = "platform:docs-open-groups";
const MIN_SIDEBAR_WIDTH = 220;
const MAX_SIDEBAR_WIDTH = 340;
const DEFAULT_SIDEBAR_WIDTH = 260;

const styles = stylex.create({
  canvas: {
    backgroundColor: colorVars["--color-background-body"], minHeight: "100dvh", width: "100%", paddingBlockStart: 72,
  },
  headerFixed: { position: "fixed", top: 0, insetInline: 0, height: 72, zIndex: 35, paddingBlock: 8, paddingInline: 20, pointerEvents: "none",
  },
  headerPill: { maxWidth: 1312, width: "100%", minHeight: 48, marginInline: "auto", paddingBlock: 6, paddingInline: 10,
    backgroundColor: "color-mix(in srgb, var(--color-background-surface) 84%, transparent)", backdropFilter: "blur(20px)", borderWidth: borderVars["--border-width"], borderStyle: "solid", borderColor: colorVars["--color-border"], borderRadius: 16, boxShadow: shadowVars["--shadow-low"], pointerEvents: "auto",
  },
  spaceTrack: {
    backgroundColor: colorVars["--color-overlay-hover"], borderRadius: 10, padding: 3,
  },
  searchBar: { flex: 1, minWidth: 130, maxWidth: 268, height: 31, paddingInline: 9, borderRadius: 8, borderWidth: borderVars["--border-width"], borderStyle: "solid", borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-overlay-hover"], cursor: "pointer", userSelect: "none",
    ":hover": { backgroundColor: colorVars["--color-overlay-pressed"] },
  },
  langToggle: { height: 30, paddingInlineStart: 7, paddingInlineEnd: 4, borderRadius: 8, borderWidth: borderVars["--border-width"], borderStyle: "solid", borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-overlay-hover"], cursor: "pointer", userSelect: "none",
  },
  langChoice: { height: 22, paddingInline: 6, borderRadius: 5,
  },
  langChoiceActive: {
    backgroundColor: colorVars["--color-background-surface"], boxShadow: shadowVars["--shadow-low"],
  },
  darkCtaPill: { height: 30, paddingInline: 13, borderRadius: 8, backgroundColor: colorVars["--color-accent"], color: colorVars["--color-on-accent"], cursor: "pointer", userSelect: "none", whiteSpace: "nowrap",
    ":hover": { opacity: 0.88 },
  },
  askPill: { height: 30, paddingInline: 10, borderRadius: 8, borderWidth: borderVars["--border-width"], borderStyle: "solid", borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"], cursor: "pointer", userSelect: "none", whiteSpace: "nowrap",
    ":hover": { backgroundColor: colorVars["--color-overlay-hover"] },
  },
  onAccentText: { color: colorVars["--color-on-accent"] },
  sidebarFixed: (w: number) => ({ position: "fixed", top: 80, bottom: 0, left: 0, width: w, zIndex: 31, paddingInline: 12, paddingBlockEnd: 8, }),
  docsNav: { flex: 1, minHeight: 0, width: "100%", backgroundColor: "transparent", borderWidth: 0,
  },
  sidebarFooter: { width: "100%", minHeight: 38, paddingBlockStart: 6,
    borderBlockStartWidth: borderVars["--border-width"], borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
  resizeHandle: (leftPos: number, active: boolean) => ({ position: "fixed", top: 80, bottom: 0, left: leftPos - 3, width: 6, zIndex: 32, cursor: "col-resize", touchAction: "none",
    backgroundColor: active ? colorVars["--color-border-emphasized"] : "transparent",
    ":hover": { backgroundColor: colorVars["--color-border"] },
  }),
  readingStage: (leftMargin: number) => ({ marginInlineStart: leftMargin, marginInlineEnd: 8, marginBlockEnd: 8, minHeight: "calc(100dvh - 82px)",
    backgroundColor: colorVars["--color-background-surface"], borderWidth: borderVars["--border-width"], borderStyle: "solid", borderColor: colorVars["--color-border"], borderRadius: 16, boxShadow: shadowVars["--shadow-med"], overflow: "clip", }),
  stageContent: { width: "100%", minWidth: 0, flex: 1 },
  betweenRow: { justifyContent: "space-between", width: "100%" },
  searchHitActive: { boxShadow: shadowVars["--shadow-inset-selected"] },
  pillBtn: { borderRadius: 999 },
});

function onActivateKey(action: () => void) {
  return (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      action();
    }
  };
}

function clampSidebarWidth(value: number): number {
  return Math.min(MAX_SIDEBAR_WIDTH, Math.max(MIN_SIDEBAR_WIDTH, Math.round(value)));
}

function readSidebarWidth(): number {
  if (typeof window === "undefined") return DEFAULT_SIDEBAR_WIDTH;
  const raw = Number(window.localStorage.getItem(SIDEBAR_WIDTH_KEY));
  return Number.isFinite(raw) && raw > 0 ? clampSidebarWidth(raw) : DEFAULT_SIDEBAR_WIDTH;
}

function readOpenGroups(): Record<string, boolean> {
  if (typeof window === "undefined") return {};
  try {
    const raw = window.localStorage.getItem(OPEN_GROUPS_KEY);
    return raw ? (JSON.parse(raw) as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

export type PublicDocsShellProps = {
  site: PublicPortalSiteView; spaces: PublicPortalDocSpaceView[];
  domain: DocDomain; groups: DocGroup[]; packages: OfficialPackageDocs[]; activePackage?: OfficialPackageDocs;
  activeSpace?: string; activeSlug?: string;
  chatOpen?: boolean; onChatOpenChange?: (open: boolean) => void;
  children: ReactNode;
};

export function PublicDocsShell({
  site, spaces, domain, groups, packages, activePackage, activeSpace = "", activeSlug = "", chatOpen: controlledChatOpen, onChatOpenChange, children,
}: PublicDocsShellProps) {
  const session = useSession();
  const locale = useLocale();
  const isZh = locale.startsWith("zh");
  const isDark = useIsDark();
  const currentPath = usePath();
  const mobile = useMediaQuery("(max-width: 1100px)");

  const [sidebarWidth, setSidebarWidth] = useState<number>(readSidebarWidth);
  const [resizing, setResizing] = useState(false);
  const [treeFilter, setTreeFilter] = useState("");
  const [openGroups, setOpenGroups] = useState<Record<string, boolean>>(readOpenGroups);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [internalChatOpen, setInternalChatOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [spaceFilter, setSpaceFilter] = useState("");
  const [hits, setHits] = useState<PublicPortalSearchHit[]>([]);
  const [selectedHitIdx, setSelectedHitIdx] = useState(0);
  const [searching, setSearching] = useState(false);

  const chatOpen = controlledChatOpen ?? internalChatOpen;
  const setChatOpen = useCallback((next: boolean) => {
    if (onChatOpenChange) onChatOpenChange(next);
    else setInternalChatOpen(next);
  }, [onChatOpenChange]);

  useHotkeys([
    { keys: "meta+k", onPress: () => setSearchOpen(true), allowInInputs: true },
    { keys: "ctrl+k", onPress: () => setSearchOpen(true), allowInInputs: true },
  ]);

  useEffect(() => setMobileNavOpen(false), [currentPath]);
  useEffect(() => setTreeFilter(""), [domain]);

  useEffect(() => {
    if (!searchOpen) return;
    const trimmed = query.trim();
    if (!trimmed) { setHits([]); setSearching(false); return; }
    let cancelled = false;
    setSearching(true);
    const timer = window.setTimeout(() => {
      void searchPublicPortal(trimmed, locale)
        .then((res) => { if (!cancelled) { setHits(res.hits ?? []); setSelectedHitIdx(0); } })
        .catch(() => { if (!cancelled) setHits([]); })
        .finally(() => { if (!cancelled) setSearching(false); });
    }, 140);
    return () => { cancelled = true; window.clearTimeout(timer); };
  }, [query, locale, searchOpen]);

  const visibleHits = useMemo(() => (spaceFilter ? hits.filter((hit) => hit.spaceSlug === spaceFilter) : hits), [hits, spaceFilter]);
  const spaceTitleBySlug = useMemo(() => new Map(spaces.map((sp) => [sp.slug, sp.title])), [spaces]);

  const handleResizeStart = (event: ReactPointerEvent<HTMLElement>) => {
    event.preventDefault();
    const startX = event.clientX;
    const startWidth = sidebarWidth;
    setResizing(true);
    const onMove = (ev: PointerEvent) => {
      const next = clampSidebarWidth(startWidth + (ev.clientX - startX));
      setSidebarWidth(next);
      window.localStorage.setItem(SIDEBAR_WIDTH_KEY, String(next));
    };
    const onUp = () => {
      setResizing(false);
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  };

  const setGroupCollapsed = (slug: string, collapsed: boolean) => {
    const next = { ...openGroups, [slug]: !collapsed };
    setOpenGroups(next);
    if (typeof window !== "undefined") window.localStorage.setItem(OPEN_GROUPS_KEY, JSON.stringify(next));
  };

  const handleSearchKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (visibleHits.length === 0) return;
    if (event.key === "ArrowDown") { event.preventDefault(); setSelectedHitIdx((idx) => (idx + 1) % visibleHits.length); }
    else if (event.key === "ArrowUp") { event.preventDefault(); setSelectedHitIdx((idx) => (idx - 1 + visibleHits.length) % visibleHits.length); }
    else if (event.key === "Enter" && visibleHits[selectedHitIdx]) {
      event.preventDefault();
      setSearchOpen(false);
      void navigate(visibleHits[selectedHitIdx].href);
    }
  };

  const filterQuery = treeFilter.trim().toLowerCase();
  const filteredSpaces = useMemo(
    () => groups.map((sp) => ({ ...sp, totalCount: countTreeArticles(sp.articles), articles: filterDocNodes(sp.articles, filterQuery) })).filter((sp) => sp.articles.length > 0),
    [groups, filterQuery],
  );

  const domainTabs = <TabList value={domain} onChange={id => void navigate("/docs/" + id)} size="sm" aria-label={t("Documentation domain")}>
    {docDomains.map(d => <Tab key={d.id} value={d.id} label={t(d.label)} />)}
  </TabList>;
  const packageMatches = packages.filter(pkg => !filterQuery || packageTitle(pkg, locale).toLowerCase().includes(filterQuery) || pkg.id.includes(filterQuery));
  const sidebarContent = (
    <VStack gap={2} height="100%" width="100%">
      {mobile ? domainTabs : null}
      {packages.length ? <Selector label={t("Select a package")} isLabelHidden hasSearch size="sm"
        value={activePackage?.id ?? ""} placeholder={t("Select a package")}
        options={packages.map(pkg => ({value:pkg.id,label:packageTitle(pkg,locale),description:"v"+pkg.version}))}
        onChange={id => { const pkg=packages.find(p=>p.id===id); if(pkg) void navigate("/docs/"+packageSpace(pkg)); }} /> : null}
      <TextInput isLabelHidden label={t("Filter docs")} placeholder={t("Filter docs")} value={treeFilter} onChange={setTreeFilter} size="sm" />
      <SideNav aria-label={t("Documentation navigation")} xstyle={styles.docsNav}>
        {packages.length && !activePackage ? <SideNavSection title={t("Documentation catalog")}>
          {packageMatches.map(pkg => <SideNavItem key={pkg.id} size="sm" icon={CubeIcon} label={packageTitle(pkg,locale)} href={"/docs/"+packageSpace(pkg)} />)}
        </SideNavSection> : null}
        {filteredSpaces.map((group, idx) => {
          const hasCurrent = flattenDocs(group.articles).some(n => n.spaceSlug === activeSpace && n.slug === activeSlug);
          const isOpen = Boolean(filterQuery) || (openGroups[group.id] ?? (hasCurrent || idx === 0));
          const groupIcon = ({
            "platform-0": BookOpenIcon, "platform-1": CircleStackIcon,
            "platform-2": PuzzlePieceIcon, "platform-3": ShieldCheckIcon,
            "platform-4": CpuChipIcon, "platform-5": ServerStackIcon,
            "package-use": BookOpenIcon, "package-version": ClockIcon,
          } as Record<string, typeof BookOpenIcon>)[group.id] ?? BookOpenIcon;
          return <SideNavItem key={group.id} size="sm" label={group.title} icon={groupIcon}
            endContent={<Text type="supporting" color="secondary" hasTabularNumbers>{String(group.totalCount)}</Text>}
            collapsible={{isCollapsed: !isOpen, onCollapsedChange: collapsed => setGroupCollapsed(group.id, collapsed)}}>
            <VStack gap={0.5} data-nav-child="true">
              <DocNavBranch nodes={group.articles} activeSpace={activeSpace} activeSlug={activeSlug} filterActive={Boolean(filterQuery)} />
            </VStack>
          </SideNavItem>;
        })}
        {!filteredSpaces.length && (!packages.length || activePackage) ? <Text type="supporting" color="secondary">{t(filterQuery ? "No matching articles" : "No published articles yet")}</Text> : null}
      </SideNav>
      <HStack gap={2} vAlign="center" xstyle={[styles.sidebarFooter, styles.betweenRow]}>
        <Text type="supporting" color="secondary">{activePackage ? "v" + activePackage.version : t(docDomains.find(d => d.id === domain)!.label)}</Text>
        <Link href="/llms.txt" isStandalone><HStack gap={0.5} vAlign="center"><Text type="code" size="xsm" color="secondary">{"/llms.txt"}</Text><Icon icon={ArrowUpRightIcon} size="sm" color="secondary" /></HStack></Link>
      </HStack>
    </VStack>
  );

  const toggleLanguage = () => setLanguage(isZh ? "en" : "zh-CN");
  const primaryHref = session ? "/home/overview" : "/sign-in";
  const primaryLabel = session ? t("Open workspace") : t("Sign in");

  return (
    <>
      <VStack xstyle={styles.canvas}>
        <VStack xstyle={styles.headerFixed}>
          <HStack gap={2} vAlign="center" xstyle={styles.headerPill}>
            {mobile ? <IconButton label={t("Documentation navigation")} icon={<Icon icon={Bars3Icon} size="sm" />} variant="ghost" size="sm" onClick={() => setMobileNavOpen(true)} /> : null}

            <HStack gap={1.5} vAlign="center">
              <Link href="/welcome" isStandalone>
                <HStack gap={1.5} vAlign="center">
                  <Icon icon={CubeIcon} size="sm" />
                  <Text type="body" weight="bold" maxLines={1}>{site.title}</Text>
                </HStack>
              </Link>
              <Text type="supporting" color="disabled">{"/"}</Text>
              <Link href="/docs" isStandalone>
                <Text type="supporting" weight="medium" color="secondary">{t("Docs")}</Text>
              </Link>
            </HStack>

            {!mobile ? <HStack xstyle={styles.spaceTrack}>{domainTabs}</HStack> : null}

            <HStack
              gap={1.5}
              vAlign="center"
              role="button"
              tabIndex={0}
              aria-label={t("Search docs...")}
              xstyle={styles.searchBar}
              onClick={() => setSearchOpen(true)}
              onKeyDown={onActivateKey(() => setSearchOpen(true))}
            >
              <Icon icon={MagnifyingGlassIcon} size="sm" color="secondary" />
              <Text type="supporting" color="secondary" maxLines={1}>{mobile ? t("Search") : t("Search docs...")}</Text>
              <StackItem size="fill" />
              {!mobile ? <HStack gap={0.5} vAlign="center"><Kbd keys="⌘" /><Kbd keys="K" /></HStack> : null}
            </HStack>

            <StackItem size="fill" />

            <HStack gap={1.5} vAlign="center">
              <HStack
                gap={0.5}
                vAlign="center"
                role="button"
                tabIndex={0}
                aria-label={t("Switch language")}
                xstyle={styles.langToggle}
                onClick={toggleLanguage}
                onKeyDown={onActivateKey(toggleLanguage)}
              >
                <Icon icon={GlobeAltIcon} size="sm" color="secondary" />
                <HStack vAlign="center" xstyle={[styles.langChoice, !isZh && styles.langChoiceActive]}>
                  <Text type="supporting" weight={!isZh ? "semibold" : "normal"} color={!isZh ? "primary" : "secondary"}>{"EN"}</Text>
                </HStack>
                <HStack vAlign="center" xstyle={[styles.langChoice, isZh && styles.langChoiceActive]}>
                  <Text type="supporting" weight={isZh ? "semibold" : "normal"} color={isZh ? "primary" : "secondary"}>{"\u4e2d\u6587"}</Text>
                </HStack>
              </HStack>

              <IconButton
                label={t("Switch appearance")}
                icon={<Icon icon={isDark ? SunIcon : MoonIcon} size="sm" />}
                variant="ghost"
                size="sm"
                onClick={() => setAppearance(isDark ? "light" : "dark")}
              />

              <HStack
                vAlign="center"
                role="link"
                tabIndex={0}
                xstyle={styles.darkCtaPill}
                onClick={() => void navigate(primaryHref)}
                onKeyDown={onActivateKey(() => void navigate(primaryHref))}
              >
                <Text type="supporting" weight="semibold" color="inherit" xstyle={styles.onAccentText}>{primaryLabel}</Text>
              </HStack>

              {site.webchatEnabled && !mobile ? (
                <HStack
                  gap={1}
                  vAlign="center"
                  role="button"
                  tabIndex={0}
                  xstyle={styles.askPill}
                  onClick={() => setChatOpen(true)}
                  onKeyDown={onActivateKey(() => setChatOpen(true))}
                >
                  <Icon icon={SparklesIcon} size="sm" color="secondary" />
                  <Text type="supporting" weight="semibold">{t("Ask AI")}</Text>
                </HStack>
              ) : null}
            </HStack>
          </HStack>
        </VStack>

        {!mobile ? (
          <>
            <VStack xstyle={styles.sidebarFixed(sidebarWidth)}>{sidebarContent}</VStack>
            <VStack
              xstyle={styles.resizeHandle(sidebarWidth, resizing)}
              onPointerDown={handleResizeStart}
              role="separator"
              aria-orientation="vertical"
              aria-label={t("Resize navigation sidebar")}
            />
          </>
        ) : null}

        <VStack xstyle={styles.readingStage(mobile ? 8 : sidebarWidth)}>
          <VStack xstyle={styles.stageContent}>{children}</VStack>
          <DocsStageFooter site={site} mobile={mobile} onOpenAssistant={() => setChatOpen(true)} />
        </VStack>
      </VStack>

      <Drawer isOpen={mobileNavOpen} onOpenChange={setMobileNavOpen} side="start" width={296} label={t("Documentation navigation")}>
        <Layout header={<DrawerHeader title={t("Docs")} onOpenChange={setMobileNavOpen} />} content={<LayoutContent padding={3}>{sidebarContent}</LayoutContent>} />
      </Drawer>

      <Dialog isOpen={searchOpen} onOpenChange={setSearchOpen} width={640} purpose="info">
        <Layout
          header={<DialogHeader title={t("Search documentation")} onOpenChange={setSearchOpen} />}
          content={
            <LayoutContent padding={4}>
              <VStack gap={3}>
                <TextInput isLabelHidden label={t("Search")} value={query} onChange={setQuery} onKeyDown={handleSearchKeyDown} placeholder={t("Search docs...")} />
                <HStack gap={1} vAlign="center" wrap="wrap">
                  <Button label={t("All")} variant={spaceFilter === "" ? "primary" : "secondary"} size="sm" onClick={() => setSpaceFilter("")} xstyle={styles.pillBtn} />
                  {spaces.map((sp) => (
                    <Button key={sp.id} label={sp.title} variant={spaceFilter === sp.slug ? "primary" : "secondary"} size="sm" onClick={() => setSpaceFilter(sp.slug)} xstyle={styles.pillBtn} />
                  ))}
                </HStack>
                {query.trim() && site.webchatEnabled ? (
                  <Button label={t("Ask AI about “{query}”").replace("{query}", query.trim())} variant="secondary" size="sm" icon={<Icon icon={SparklesIcon} size="sm" />} onClick={() => { setSearchOpen(false); setChatOpen(true); }} />
                ) : null}
                <Divider />
                {searching ? (
                  <Text type="supporting" color="secondary">{t("Searching...")}</Text>
                ) : query.trim() && visibleHits.length === 0 ? (
                  <EmptyState isCompact title={t("No matching results")} description={t("Try a different keyword or browse the documentation index.")} />
                ) : (
                  <VStack gap={2}>
                    {visibleHits.map((hit, idx) => (
                      <ClickableCard key={hit.kind + hit.document} label={hit.title} padding={3} xstyle={idx === selectedHitIdx ? styles.searchHitActive : undefined} onClick={() => { setSearchOpen(false); void navigate(hit.href); }}>
                        <HStack gap={2} vAlign="center" xstyle={styles.betweenRow}>
                          <VStack gap={0.5}>
                            <Text type="supporting" color="secondary">{hit.spaceSlug ? (spaceTitleBySlug.get(hit.spaceSlug) ?? t("Docs")) : (hit.kind === "article" ? t("Docs") : t("Page"))}</Text>
                            <Text type="body" weight="semibold">{hit.title}</Text>
                            {hit.snippet || hit.summary ? <Text type="supporting" color="secondary" maxLines={2}>{hit.snippet || hit.summary}</Text> : null}
                          </VStack>
                          <Kbd keys="enter" />
                        </HStack>
                      </ClickableCard>
                    ))}
                  </VStack>
                )}
                <Divider />
                <HStack gap={4} vAlign="center" wrap="wrap">
                  <HStack gap={1} vAlign="center"><Kbd keys="up" /><Kbd keys="down" /><Text type="supporting" color="secondary">{t("Navigate")}</Text></HStack>
                  <HStack gap={1} vAlign="center"><Kbd keys="enter" /><Text type="supporting" color="secondary">{t("Open result")}</Text></HStack>
                  <HStack gap={1} vAlign="center"><Kbd keys="escape" /><Text type="supporting" color="secondary">{t("Close")}</Text></HStack>
                </HStack>
              </VStack>
            </LayoutContent>
          }
        />
      </Dialog>

      {site.webchatEnabled ? (
        <Drawer isOpen={chatOpen} onOpenChange={setChatOpen} width={460} label={t("Public assistant")}>
          <Layout
            header={<DrawerHeader title={t("Public assistant")} onOpenChange={setChatOpen} />}
            content={<LayoutContent padding={0}><Suspense fallback={<Skeleton height={120} />}>{chatOpen ? <WebChatPortalPage /> : null}</Suspense></LayoutContent>}
          />
        </Drawer>
      ) : null}
    </>
  );
}
