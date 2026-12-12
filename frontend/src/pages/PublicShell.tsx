import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Divider } from "@astryxdesign/core/Divider";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Grid } from "@astryxdesign/core/Grid";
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
  architecturalRail: (w: number) => ({
    maxWidth: w,
    width: "100%",
    marginInline: "auto",
    borderInlineStartWidth: borderVars["--border-width"],
    borderInlineStartStyle: "solid",
    borderInlineStartColor: colorVars["--color-border"],
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
  }),
  unframedInner: (w: number) => ({
    maxWidth: w,
    width: "100%",
    marginInline: "auto",
  }),
  navLinkWrap: {
    paddingBlock: 4,
  },
  navLinkActive: {
    paddingBlock: 4,
    borderBlockEndWidth: 2,
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-text-primary"],
  },
  footerWrap: {
    width: "100%",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  footerBottom: {
    width: "100%",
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
  maxWidth = 1200,
  framed = false,
}: {
  site: PublicPortalSiteView;
  children: ReactNode;
  maxWidth?: number;
  framed?: boolean;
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
        { label: t("Solutions"), href: "/site/solutions" },
        { label: t("AI & Automation"), href: "/site/agents" },
        { label: t("Deployment"), href: "/site/pricing" },
        { label: t("Docs"), href: "/docs" },
      ];

  const telemetry = site.telemetry;
  const signupHref = site.signupBundle ? `/signup?bundle=${encodeURIComponent(site.signupBundle)}` : "/signup";

  return (
    <>
      <Layout
        height="fill"
        header={
          <LayoutHeader hasDivider padding={0}>
            <VStack width="100%">
              {site.announcement ? (
                <HStack paddingBlock={1.5} paddingInline={6} xstyle={styles.ribbon} width="100%">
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
              <HStack paddingBlock={3} paddingInline={6} width="100%">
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
                        <VStack
                          key={item.href + item.label}
                          xstyle={active ? styles.navLinkActive : styles.navLinkWrap}
                        >
                          <Link href={item.href} isStandalone>
                            <Text
                              type="body"
                              weight={active ? "semibold" : "normal"}
                              color={active ? "primary" : "secondary"}
                            >
                              {item.label}
                            </Text>
                          </Link>
                        </VStack>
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
                        <Button label={t("Get started")} variant="primary" size="sm" href={signupHref} />
                      </HStack>
                    )}
                  </HStack>
                </HStack>
              </HStack>
            </VStack>
          </LayoutHeader>
        }
        content={
          <LayoutContent padding={0}>
            <VStack width="100%">
              {framed ? (
                <HStack paddingInline={6} width="100%">
                  <VStack xstyle={styles.architecturalRail(maxWidth)}>{children}</VStack>
                </HStack>
              ) : (
                <VStack padding={6} xstyle={styles.unframedInner(maxWidth)}>
                  {children}
                </VStack>
              )}

              <VStack paddingInline={6} xstyle={styles.footerWrap}>
                <VStack gap={8} paddingBlock={8} xstyle={styles.barInner(maxWidth)}>
                  <Grid columns={4} gap={8} width="100%">
                    <VStack gap={3}>
                      <HStack gap={2} vAlign="center">
                        <Icon icon={CubeIcon} size="sm" />
                        <Text type="body" weight="bold">{site.title || t("Platform")}</Text>
                      </HStack>
                      <Text type="supporting" color="secondary">
                        {site.tagline || t("Unified business workspace and AI collaboration platform.")}
                      </Text>
                      <HStack gap={2} vAlign="center">
                        <StatusDot variant="success" label={t("System operational")} />
                        <Text type="supporting" color="secondary">{t("Same-origin portal & workspace")}</Text>
                      </HStack>
                    </VStack>

                    <VStack gap={3}>
                      <Text type="supporting" weight="bold">{t("Product & Architecture")}</Text>
                      <Link href="/" isStandalone><Text type="supporting" color="secondary">{t("Overview")}</Text></Link>
                      <Link href="/site/architecture" isStandalone><Text type="supporting" color="secondary">{t("Product")}</Text></Link>
                      <Link href="/docs/architecture/single-lane-kernel" isStandalone><Text type="supporting" color="secondary">{t("Data & Transactions")}</Text></Link>
                      <Link href="/docs/architecture/deterministic-pdf-k77" isStandalone><Text type="supporting" color="secondary">{t("PDF & Printing")}</Text></Link>
                    </VStack>

                    <VStack gap={3}>
                      <Text type="supporting" weight="bold">{t("Suites & Governance")}</Text>
                      <Link href="/site/solutions" isStandalone><Text type="supporting" color="secondary">{t("Solutions")}</Text></Link>
                      <Link href="/site/agents" isStandalone><Text type="supporting" color="secondary">{t("AI & Automation")}</Text></Link>
                      <Link href="/docs/security/single-authorization-d5" isStandalone><Text type="supporting" color="secondary">{t("Access & Redaction")}</Text></Link>
                      <Link href="/site/pricing" isStandalone><Text type="supporting" color="secondary">{t("Deployment")}</Text></Link>
                    </VStack>

                    <VStack gap={3}>
                      <Text type="supporting" weight="bold">{t("Resources & Index")}</Text>
                      <Link href="/docs" isStandalone><Text type="supporting" color="secondary">{t("Docs")}</Text></Link>
                      <Link href="/docs/packages/self-hosting" isStandalone><Text type="supporting" color="secondary">{t("Self-hosting guide")}</Text></Link>
                      <Link href="/sitemap.xml" isStandalone><Text type="supporting" color="secondary">{t("Sitemap")}</Text></Link>
                      <Link href="/llms.txt" isStandalone><Text type="supporting" color="secondary">{t("LLMs index")}</Text></Link>
                    </VStack>
                  </Grid>

                  <HStack gap={4} paddingBlockStart={5} vAlign="center" wrap="wrap" xstyle={styles.footerBottom}>
                    {telemetry ? (
                      <HStack gap={4} vAlign="center" wrap="wrap">
                        <Text type="supporting" color="secondary" hasTabularNumbers>
                          {t("Active data models: {count}").replace("{count}", String(telemetry.publishedTypes))}
                        </Text>
                        <Text type="supporting" color="secondary" hasTabularNumbers>
                          {t("Published guides: {count}").replace("{count}", String(telemetry.publicArticles))}
                        </Text>
                        {telemetry.updatedAt ? (
                          <Text type="supporting" color="secondary">
                            {t("Last updated: {date}").replace("{date}", dateText(telemetry.updatedAt))}
                          </Text>
                        ) : null}
                      </HStack>
                    ) : null}
                    <StackItem size="fill" />
                    <HStack gap={4} vAlign="center">
                      <Link href="/sign-in" isStandalone><Text type="supporting" color="secondary">{t("Sign in")}</Text></Link>
                      <Link href={signupHref} isStandalone><Text type="supporting" weight="semibold">{t("Get started")}</Text></Link>
                    </HStack>
                  </HStack>
                </VStack>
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
