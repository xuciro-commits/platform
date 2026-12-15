import { Badge } from "@astryxdesign/core/Badge";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Divider } from "@astryxdesign/core/Divider";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { LayerProvider } from "@astryxdesign/core/Layer";
import { HStack, Layout, LayoutContent, LayoutHeader, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useHotkeys, useMediaQuery } from "@astryxdesign/core/hooks";
import { Theme } from "@astryxdesign/core/theme";
import { borderVars, colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { lazy, Suspense, type ReactNode, useEffect, useMemo, useState } from "react";
import {
  type PublicPortalSearchHit,
  type PublicPortalSiteView,
  searchPublicPortal,
  useSession,
} from "../host";
import { setLanguage, t, useLocale } from "../i18n";
import { navigate, usePath } from "../router";
import { setAppearance, useAppearance, useIsDark } from "../shell/appearance";
import { platformPublicTheme as publicTheme } from "./platform-public";
import {
  PublicChapterSubnav,
  PublicDesktopTopNav,
  PublicMobileHeaderBar,
  PublicMobileNavDrawer,
  PublicSiteFooter,
} from "./PublicNavChrome";
import { findActiveNavGroup, parsePortalNav, splitBrandHeading, splitTaglineAndNotice } from "./publicNav";
import "./platform-public.css";

const WebChatPortalPage = lazy(() =>
  import("./WebChatPortalPage").then((module) => ({ default: module.WebChatPortalPage })),
);

const styles = stylex.create({
  barInner: (w: number) => ({
    maxWidth: w,
    width: "100%",
    minWidth: 0,
    marginInline: "auto",
  }),
  cover: { backgroundColor: "var(--color-cover)" },
  headerBar: {
    width: "100%",
    minWidth: 0,
    overflowX: "clip",
    borderBottomWidth: borderVars["--border-width"],
    borderBottomStyle: "solid",
    borderBottomColor: colorVars["--color-border"],
  },
  frame: { width: "100%", height: "100dvh" },
  content: { minWidth: 0, width: "100%" },
});

export function PublicShell({
  site,
  children,
  maxWidth = 1260,
  docs = false,
}: {
  site: PublicPortalSiteView;
  children: ReactNode;
  maxWidth?: number;
  docs?: boolean;
}) {
  const session = useSession();
  const locale = useLocale();
  const isDark = useIsDark();
  const currentPath = usePath();
  const [searchOpen, setSearchOpen] = useState(false);
  const [chatOpen, setChatOpen] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<PublicPortalSearchHit[]>([]);
  const [searching, setSearching] = useState(false);

  useHotkeys([
    { keys: "meta+k", onPress: () => setSearchOpen(true), allowInInputs: true },
    { keys: "ctrl+k", onPress: () => setSearchOpen(true), allowInInputs: true },
  ]);

  useEffect(() => {
    setMenuOpen(false);
  }, [currentPath]);

  useEffect(() => {
    if (!searchOpen) return;
    const trimmed = query.trim();
    if (!trimmed) {
      setHits([]);
      setSearching(false);
      return;
    }
    let cancelled = false;
    setSearching(true);
    const timer = window.setTimeout(() => {
      void searchPublicPortal(trimmed, locale)
        .then((res) => {
          if (!cancelled) setHits(res.hits ?? []);
        })
        .catch(() => {
          if (!cancelled) setHits([]);
        })
        .finally(() => {
          if (!cancelled) setSearching(false);
        });
    }, 160);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [query, locale, searchOpen]);

  const toggleLanguage = () => setLanguage(locale.startsWith("zh") ? "en" : "zh-CN");
  const toggleTheme = () => setAppearance(isDark ? "light" : "dark");

  const small = useMediaQuery("(max-width: 1180px)");
  const mediumFooter = useMediaQuery("(max-width: 1080px)");
  const mobileFooter = useMediaQuery("(max-width: 720px)");

  const parsedNav = useMemo(() => parsePortalNav(site.navItems), [site.navItems]);
  const activeGroup = useMemo(
    () => (docs ? undefined : findActiveNavGroup(parsedNav.groups, currentPath)),
    [docs, parsedNav.groups, currentPath],
  );
  const brandParts = useMemo(() => splitBrandHeading(site.title), [site.title]);
  const taglineParts = useMemo(() => splitTaglineAndNotice(site.tagline), [site.tagline]);

  const totalFooterCols = 2 + parsedNav.groups.length;
  const footerCols = mobileFooter ? 1 : mediumFooter ? 3 : Math.min(totalFooterCols, 6);

  return (
    <Theme theme={publicTheme} mode={useAppearance()}>
      <LayerProvider>
        <VStack xstyle={styles.frame}>
          <Layout
            height="fill"
            header={
              <LayoutHeader padding={0}>
                <VStack
                  paddingInline={small ? 4 : 6}
                  paddingBlock={1.5}
                  xstyle={[!docs && styles.cover, styles.headerBar]}
                >
                  <VStack gap={1} xstyle={styles.barInner(maxWidth)}>
                    {!small ? (
                      <PublicDesktopTopNav
                        brandParts={brandParts}
                        nodes={parsedNav.nodes}
                        groups={parsedNav.groups}
                        directs={parsedNav.directs}
                        ctas={parsedNav.ctas}
                        activeGroup={activeGroup}
                        currentPath={currentPath}
                        isDark={isDark}
                        hasSession={Boolean(session)}
                        webchatEnabled={site.webchatEnabled}
                        onOpenSearch={() => setSearchOpen(true)}
                        onOpenChat={() => setChatOpen(true)}
                        onToggleLanguage={toggleLanguage}
                        onToggleTheme={toggleTheme}
                      />
                    ) : (
                      <PublicMobileHeaderBar
                        heading={brandParts.heading}
                        isDark={isDark}
                        onOpenSearch={() => setSearchOpen(true)}
                        onToggleLanguage={toggleLanguage}
                        onToggleTheme={toggleTheme}
                        onOpenMenu={() => setMenuOpen(true)}
                      />
                    )}
                    {!docs && activeGroup ? (
                      <PublicChapterSubnav group={activeGroup} currentPath={currentPath} />
                    ) : null}
                  </VStack>
                </VStack>
              </LayoutHeader>
            }
            content={
              <LayoutContent padding={0} role="main">
                <VStack paddingInline={small ? 4 : 6} xstyle={[styles.content, !docs && styles.cover]}>
                  <VStack gap={docs ? 6 : 10} paddingBlock={docs || small ? 6 : 10} xstyle={styles.barInner(maxWidth)}>
                    {!docs && site.announcement ? (
                      <HStack hAlign="center" gap={2} vAlign="center" wrap="wrap">
                        <Badge variant="neutral" label={t("Release")} />
                        {site.announcementUrl ? (
                          <Link href={site.announcementUrl}>{site.announcement}</Link>
                        ) : (
                          <Text type="supporting">{site.announcement}</Text>
                        )}
                      </HStack>
                    ) : null}
                    {children}
                    {!docs ? (
                      <PublicSiteFooter
                        site={site}
                        brandParts={brandParts}
                        taglineParts={taglineParts}
                        groups={parsedNav.groups}
                        directs={parsedNav.directs}
                        ctas={parsedNav.ctas}
                        hasSession={Boolean(session)}
                        columns={footerCols}
                      />
                    ) : null}
                  </VStack>
                </VStack>
              </LayoutContent>
            }
          />
        </VStack>

        <PublicMobileNavDrawer
          isOpen={menuOpen}
          onOpenChange={setMenuOpen}
          heading={brandParts.heading}
          groups={parsedNav.groups}
          directs={parsedNav.directs}
          ctas={parsedNav.ctas}
          currentPath={currentPath}
          hasSession={Boolean(session)}
          webchatEnabled={site.webchatEnabled}
          onOpenChat={() => setChatOpen(true)}
        />

        <Dialog isOpen={searchOpen} onOpenChange={setSearchOpen} width={600} purpose="info">
          <Layout
            header={<DialogHeader title={t("Search pages and docs")} onOpenChange={setSearchOpen} />}
            content={
              <LayoutContent padding={4}>
                <VStack gap={4}>
                  <TextInput
                    label={t("Search")}
                    value={query}
                    onChange={setQuery}
                    placeholder={t("Search pages and documentation")}
                  />
                  <Divider />
                  {searching ? (
                    <Text type="supporting" color="secondary">{t("Searching...")}</Text>
                  ) : query.trim() && hits.length === 0 ? (
                    <EmptyState
                      title={t("No matching results")}
                      description={t("Try a different keyword or browse the documentation index.")}
                    />
                  ) : (
                    <VStack gap={2}>
                      {hits.map((hit) => (
                        <ClickableCard
                          key={hit.kind + hit.document}
                          label={hit.title}
                          padding={3}
                          onClick={() => {
                            setSearchOpen(false);
                            void navigate(hit.href);
                          }}
                        >
                          <VStack gap={1}>
                            <HStack gap={2} vAlign="center">
                              <Text type="body" weight="semibold">{hit.title}</Text>
                              <Text type="supporting">{hit.kind === "article" ? t("Docs") : t("Page")}</Text>
                            </HStack>
                            {hit.snippet || hit.summary ? (
                              <Text type="supporting" color="secondary">
                                {hit.snippet || hit.summary}
                              </Text>
                            ) : null}
                          </VStack>
                        </ClickableCard>
                      ))}
                    </VStack>
                  )}
                </VStack>
              </LayoutContent>
            }
          />
        </Dialog>

        {site.webchatEnabled ? (
          <Drawer isOpen={chatOpen} onOpenChange={setChatOpen} width={460} label={t("Public assistant")}>
            <Layout
              header={<DrawerHeader title={t("Public assistant")} onOpenChange={setChatOpen} />}
              content={
                <LayoutContent padding={0}>
                  <Suspense fallback={null}>
                    {chatOpen ? <WebChatPortalPage /> : null}
                  </Suspense>
                </LayoutContent>
              }
            />
          </Drawer>
        ) : null}
      </LayerProvider>
    </Theme>
  );
}
