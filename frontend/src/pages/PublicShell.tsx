import { Button } from "@astryxdesign/core/Button";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Divider } from "@astryxdesign/core/Divider";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useHotkeys, useMediaQuery } from "@astryxdesign/core/hooks";
import {
  Bars3Icon,
  ChatBubbleLeftRightIcon,
  CubeIcon,
  GlobeAltIcon,
  MagnifyingGlassIcon,
  MoonIcon,
  SunIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { lazy, Suspense, type ReactNode, useEffect, useState } from "react";
import {
  type PublicPortalSearchHit,
  type PublicPortalSiteView,
  searchPublicPortal,
  useSession,
} from "../host";
import { setLanguage, t, useLocale } from "../i18n";
import { navigate, usePath } from "../router";
import { Theme } from "@astryxdesign/core/theme";
import { platformPublicTheme as publicTheme } from "./platform-public";
import "./platform-public.css";
import { setAppearance, useAppearance, useIsDark } from "../shell/appearance";

const WebChatPortalPage = lazy(() =>
  import("./WebChatPortalPage").then((module) => ({ default: module.WebChatPortalPage })),
);

const styles = stylex.create({
  barInner: (w: number) => ({
    maxWidth: w,
    width: "100%",
    marginInline: "auto",
  }),
  cover: { backgroundColor: "var(--color-cover)" },
  frame: { width: "100%", height: "100dvh" },
  brand: { color: "var(--color-brand)" },
  center: { position: "absolute", left: "50%", transform: "translateX(-50%)" },
  content: { minWidth: 0, width: "100%" },
});

function isNavActive(currentPath: string, href: string): boolean {
  if (href === "/" || href === "/welcome" || href === "/site/home") {
    return currentPath === "/" || currentPath === "/welcome" || currentPath === "/site" || currentPath === "/site/home" || currentPath === "/welcome/home";
  }
  return currentPath === href || currentPath.startsWith(href + "/");
}

export function PublicShell({
  site,
  children,
  maxWidth = 1160,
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
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<PublicPortalSearchHit[]>([]);
  const [searching, setSearching] = useState(false);

  useHotkeys([
    {
      keys: "meta+k",
      onPress: () => setSearchOpen(true),
      allowInInputs: true,
    },
    {
      keys: "ctrl+k",
      onPress: () => setSearchOpen(true),
      allowInInputs: true,
    },
  ]);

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

  const toggleLanguage = () => {
    setLanguage(locale.startsWith("zh") ? "en" : "zh-CN");
  };

  const toggleTheme = () => {
    setAppearance(isDark ? "light" : "dark");
  };

  const small = useMediaQuery("(max-width: 1199px)");
  const [menu, setMenu] = useState(false);
  const links = site.navItems?.map(({ label, href }) => (
    <Link key={href} href={href} isStandalone>
      <Text type="body" weight={isNavActive(currentPath, href) ? "semibold" : "normal"}
        color={isNavActive(currentPath, href) ? "primary" : "secondary"}>{label}</Text>
    </Link>
  ));
  useEffect(() => setMenu(false), [currentPath]);
  const account = session
    ? <Button label={t("Open workspace")} href="/home/overview" variant="primary" size="sm" />
    : <Button label={t("Sign in")} href="/sign-in" variant="primary" size="sm" />;
  const assistant = site.webchatEnabled && (
    <Button label={t("Ask AI")} variant="ghost" size="sm" icon={<Icon icon={ChatBubbleLeftRightIcon} size="sm" />}
      onClick={() => { setMenu(false); setChatOpen(true); }} />
  );

  return (
    <Theme theme={publicTheme} mode={useAppearance()}>
      <VStack xstyle={styles.frame}>
        <Layout height="fill"
          header={
            <LayoutHeader padding={0}>
              <VStack paddingInline={4} paddingBlock={2} xstyle={!docs && styles.cover}>
                <HStack gap={small ? 2 : 5} vAlign="center" width="100%">
                  <Link href="/welcome" isStandalone>
                    <HStack gap={2} vAlign="center" xstyle={styles.brand}>
                      <Icon icon={CubeIcon} color="inherit" />
                      <Text type="large" color="inherit" weight="bold" maxLines={1}>{site.title}</Text>
                    </HStack>
                  </Link>
                  {!small && <HStack gap={6} vAlign="center" xstyle={styles.center}>{links}</HStack>}
                  <StackItem size="fill" />
                  <IconButton label={t("Search")} icon={<Icon icon={MagnifyingGlassIcon} />} variant="ghost" onClick={() => setSearchOpen(true)} />
                  <HStack gap={1} vAlign="center">
                    {!small && assistant}
                    <IconButton label={t("Switch language")} icon={<Icon icon={GlobeAltIcon} />} variant="ghost" onClick={toggleLanguage} />
                    <IconButton label={t("Switch appearance")} icon={<Icon icon={isDark ? SunIcon : MoonIcon} />} variant="ghost" onClick={toggleTheme} />
                    {small && <IconButton label={t("Menu")} icon={<Icon icon={Bars3Icon} />} variant="ghost" onClick={() => setMenu(!menu)} />}
                  </HStack>
                  {!small && account}
                </HStack>
                {small && menu && <VStack gap={4} paddingBlock={4} hAlign="start">{links}{assistant}{account}</VStack>}
              </VStack>
            </LayoutHeader>
          }
          content={
            <LayoutContent padding={0} role="main">
              <VStack paddingInline={small ? 4 : 6} xstyle={[styles.content, !docs && styles.cover]}>
                <VStack gap={docs ? 6 : 10} paddingBlock={docs || small ? 6 : 10} xstyle={styles.barInner(maxWidth)}>
                  {!docs && site.announcement && (
                    <HStack hAlign="center">
                      {site.announcementUrl ? <Link href={site.announcementUrl}>{site.announcement}</Link> : <Text type="supporting">{site.announcement}</Text>}
                    </HStack>
                  )}
                  {children}
                  {!docs && <>
                    <Divider />
                    <HStack gap={5} vAlign="center" wrap="wrap">
                      <VStack gap={1}>
                        <Text type="body" weight="semibold">{site.title}</Text>
                        {site.tagline && <Text type="supporting">{site.tagline}</Text>}
                      </VStack>
                      <StackItem size="fill" />
                      {links}
                    </HStack>
                  </>}
                </VStack>
              </VStack>
            </LayoutContent>
          }
        />

      </VStack>
      <Dialog isOpen={searchOpen} onOpenChange={setSearchOpen} width={600} purpose="info">
        <Layout
          header={<DialogHeader title={t("Search pages and docs")} onOpenChange={setSearchOpen} />}
          content={
            <LayoutContent padding={4}>
              <VStack gap={4}>
                <TextInput
                  label={t("Search")}
                  value={query}
                  onChange={(value) => setQuery(value)}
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
        <Drawer
          isOpen={chatOpen}
          onOpenChange={setChatOpen}
          width={460}
          label={t("Public assistant")}
        >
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
    </Theme>
  );
}
