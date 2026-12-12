import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Divider } from "@astryxdesign/core/Divider";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { Kbd } from "@astryxdesign/core/Kbd";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useHotkeys } from "@astryxdesign/core/hooks";
import { borderVars, colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowUpRightIcon,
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
import { dateText, setLanguage, t, useLocale } from "../i18n";
import { navigate, usePath } from "../router";
import { setAppearance, useIsDark } from "../shell/appearance";

const WebChatPortalPage = lazy(() =>
  import("./WebChatPortalPage").then((module) => ({ default: module.WebChatPortalPage })),
);

const styles = stylex.create({
  ribbon: {
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  barInner: (w: number) => ({
    maxWidth: w,
    width: "100%",
    marginInline: "auto",
  }),
  contentInner: (w: number) => ({
    maxWidth: w,
    width: "100%",
    marginInline: "auto",
  }),
  footer: {
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
});

function isNavActive(currentPath: string, href: string): boolean {
  if (href === "/" || href === "/site/home") {
    return currentPath === "/" || currentPath === "/welcome" || currentPath === "/site" || currentPath === "/site/home";
  }
  return currentPath === href || currentPath.startsWith(href + "/");
}

export function PublicShell({
  site,
  children,
  maxWidth = 1160,
}: {
  site: PublicPortalSiteView;
  children: ReactNode;
  maxWidth?: number;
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

  const navItems = site.navItems && site.navItems.length > 0
    ? site.navItems
    : [
        { label: t("Overview"), href: "/" },
        { label: t("Product"), href: "/site/architecture" },
        { label: t("AI & Automation"), href: "/site/agents" },
        { label: t("Deployment"), href: "/site/pricing" },
        { label: t("Docs"), href: "/docs" },
      ];

  const telemetry = site.telemetry;

  return (
    <>
      <Layout
        height="fill"
        contentWidth={maxWidth}
        header={
          <LayoutHeader hasDivider padding={0}>
            <VStack width="100%">
              {site.announcement ? (
                <HStack paddingBlock={1.5} paddingInline={4} xstyle={styles.ribbon} width="100%">
                  <HStack gap={2} vAlign="center" hAlign="center" xstyle={styles.barInner(maxWidth)} wrap="wrap">
                    <StatusDot variant="success" label={t("Product update")} />
                    <Text type="supporting">{site.announcement}</Text>
                    {site.announcementUrl ? (
                      <Link href={site.announcementUrl} isStandalone>
                        <HStack gap={1} vAlign="center">
                          <Text type="supporting" weight="semibold">{t("Learn more")}</Text>
                          <Icon icon={ArrowUpRightIcon} size="sm" />
                        </HStack>
                      </Link>
                    ) : null}
                  </HStack>
                </HStack>
              ) : null}
              <HStack paddingBlock={3} paddingInline={4} width="100%">
                <HStack gap={6} vAlign="center" xstyle={styles.barInner(maxWidth)} wrap="wrap">
                  <Link href="/" isStandalone>
                    <HStack gap={2} vAlign="center">
                      <Icon icon={CubeIcon} />
                      <Text type="body" weight="bold">{site.title || t("Platform")}</Text>
                    </HStack>
                  </Link>
                  <HStack gap={5} vAlign="center" wrap="wrap">
                    {navItems.map((item) => {
                      const active = isNavActive(currentPath, item.href);
                      return (
                        <Link key={item.href + item.label} href={item.href} isStandalone>
                          <Text
                            type="body"
                            weight={active ? "semibold" : "normal"}
                            color={active ? "primary" : "secondary"}
                          >
                            {item.label}
                          </Text>
                        </Link>
                      );
                    })}
                  </HStack>
                  <StackItem size="fill" />
                  <HStack gap={2} vAlign="center">
                    <Button
                      label={t("Search")}
                      variant="secondary"
                      size="sm"
                      icon={<Icon icon={MagnifyingGlassIcon} size="sm" />}
                      endContent={<Kbd keys="mod+k" />}
                      onClick={() => setSearchOpen(true)}
                    />
                    {site.webchatEnabled ? (
                      <Button
                        label={t("Ask AI")}
                        variant="secondary"
                        size="sm"
                        icon={<Icon icon={ChatBubbleLeftRightIcon} size="sm" />}
                        onClick={() => setChatOpen(true)}
                      />
                    ) : null}
                    <IconButton
                      icon={<Icon icon={GlobeAltIcon} size="sm" />}
                      label={t("Switch language")}
                      variant="secondary"
                      size="sm"
                      onClick={toggleLanguage}
                    />
                    <IconButton
                      icon={<Icon icon={isDark ? SunIcon : MoonIcon} size="sm" />}
                      label={t("Switch appearance")}
                      variant="secondary"
                      size="sm"
                      onClick={toggleTheme}
                    />
                    {session ? (
                      <Button label={t("Open workspace")} variant="primary" size="sm" href="/home/overview" />
                    ) : (
                      <HStack gap={2} vAlign="center">
                        <Button label={t("Sign in")} variant="secondary" size="sm" href="/sign-in" />
                        <Button
                          label={t("Get started")}
                          variant="primary"
                          size="sm"
                          href={site.signupBundle ? `/signup?bundle=${encodeURIComponent(site.signupBundle)}` : "/signup"}
                        />
                      </HStack>
                    )}
                  </HStack>
                </HStack>
              </HStack>
            </VStack>
          </LayoutHeader>
        }
        content={
          <LayoutContent padding={6}>
            <VStack gap={10} xstyle={styles.contentInner(maxWidth)}>
              {children}
              <VStack gap={3} paddingBlockStart={6} xstyle={styles.footer}>
                <HStack gap={4} vAlign="center" wrap="wrap">
                  <HStack gap={2} vAlign="center">
                    <Icon icon={CubeIcon} size="sm" color="secondary" />
                    <Text type="supporting" weight="semibold">{site.title}</Text>
                    {site.tagline ? (
                      <Text type="supporting" color="secondary">{site.tagline}</Text>
                    ) : null}
                  </HStack>
                  <StackItem size="fill" />
                  <HStack gap={4} wrap="wrap">
                    <Link href="/docs" isStandalone>{t("Docs")}</Link>
                    <Link href="/sitemap.xml" isStandalone>{t("Sitemap")}</Link>
                    <Link href="/llms.txt" isStandalone>{t("LLMs index")}</Link>
                  </HStack>
                </HStack>
                {telemetry ? (
                  <HStack gap={4} vAlign="center" wrap="wrap">
                    <Text type="supporting" color="secondary">
                      {t("Active data models: {count}").replace("{count}", String(telemetry.publishedTypes))}
                    </Text>
                    <Text type="supporting" color="secondary">
                      {t("Published guides: {count}").replace("{count}", String(telemetry.publicArticles))}
                    </Text>
                    {telemetry.updatedAt ? (
                      <Text type="supporting" color="secondary">
                        {t("Last updated: {date}").replace("{date}", dateText(telemetry.updatedAt))}
                      </Text>
                    ) : null}
                  </HStack>
                ) : null}
              </VStack>
            </VStack>
          </LayoutContent>
        }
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
                            <Badge variant="neutral" label={hit.kind === "article" ? t("Docs") : t("Page")} />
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
    </>
  );
}
