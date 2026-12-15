import {
  ArrowUpRightIcon,
  Bars3Icon,
  ChatBubbleLeftRightIcon,
  CubeIcon,
  GlobeAltIcon,
  MagnifyingGlassIcon,
  MoonIcon,
  SunIcon,
} from "@heroicons/react/24/outline";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { Grid } from "@astryxdesign/core/Grid";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import {
  TopNav,
  TopNavHeading,
  TopNavItem,
  TopNavMegaMenu,
  TopNavMegaMenuFeaturedCard,
  TopNavMegaMenuItem,
} from "@astryxdesign/core/TopNav";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import type { PublicPortalSiteView } from "../host";
import { t } from "../i18n";
import {
  chapterEntriesOf,
  isNavActive,
  type ParsedNavCta,
  type ParsedNavDirect,
  type ParsedNavGroup,
  type ParsedNavNode,
} from "./publicNav";

const styles = stylex.create({
  brand: { color: colorVars["--color-text-primary"] },
  activeMegaTrigger: {
    backgroundColor: colorVars["--color-background-muted"],
    color: colorVars["--color-text-primary"],
  },
  subnavStrip: {
    borderTopWidth: borderVars["--border-width"],
    borderTopStyle: "solid",
    borderTopColor: colorVars["--color-border"],
  },
  subnavScroll: {
    overflowX: "auto",
    width: "100%",
    maxWidth: "100%",
    minWidth: 0,
    contain: "inline-size",
    scrollbarWidth: "none",
  },
  subnavTrack: {
    flexShrink: 0,
  },
  chapterBadge: {
    paddingBlock: 3,
    paddingInline: 9,
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-background-muted"],
    whiteSpace: "nowrap",
    flexShrink: 0,
  },
  siblingPill: {
    paddingBlock: 4,
    paddingInline: 11,
    borderRadius: radiusVars["--radius-full"],
    whiteSpace: "nowrap",
    flexShrink: 0,
    ":hover": {
      backgroundColor: colorVars["--color-overlay-hover"],
    },
  },
  siblingPillActive: {
    backgroundColor: colorVars["--color-background-surface"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border-emphasized"],
  },
  drawerItem: {
    width: "100%",
    paddingBlock: 6,
    paddingInline: 10,
    borderRadius: radiusVars["--radius-inner"],
    ":hover": {
      backgroundColor: colorVars["--color-overlay-hover"],
    },
  },
  drawerItemActive: {
    backgroundColor: colorVars["--color-background-muted"],
  },
});

type NavChromeProps = {
  brandParts: { superheading?: string; heading: string };
  nodes: ParsedNavNode[];
  groups: ParsedNavGroup[];
  directs: ParsedNavDirect[];
  ctas: ParsedNavCta[];
  activeGroup?: ParsedNavGroup;
  currentPath: string;
  isDark: boolean;
  hasSession: boolean;
  webchatEnabled?: boolean;
  onOpenSearch: () => void;
  onOpenChat: () => void;
  onToggleLanguage: () => void;
  onToggleTheme: () => void;
};

export function PublicDesktopTopNav({
  brandParts,
  nodes,
  ctas,
  activeGroup,
  currentPath,
  isDark,
  hasSession,
  webchatEnabled,
  onOpenSearch,
  onOpenChat,
  onToggleLanguage,
  onToggleTheme,
}: NavChromeProps) {
  return (
    <TopNav
      label={t("Main navigation")}
      heading={
        <TopNavHeading
          logo={<Icon icon={CubeIcon} />}
          superheading={brandParts.superheading}
          heading={brandParts.heading}
          headingHref="/welcome"
        />
      }
      startContent={
        <HStack gap={1} vAlign="center">
          {nodes.map((node) =>
            node.kind === "group" ? (
              <TopNavMegaMenu
                key={node.label}
                label={node.label}
                xstyle={activeGroup?.label === node.label ? styles.activeMegaTrigger : undefined}
                items={node.items.map((entry) => (
                  <TopNavMegaMenuItem
                    key={entry.href + entry.title}
                    title={entry.title}
                    description={entry.description}
                    href={entry.href}
                  />
                ))}
                featured={
                  node.featured ? (
                    <TopNavMegaMenuFeaturedCard
                      title={node.featured.title}
                      description={node.featured.description}
                      linkLabel={t("Learn more")}
                      linkHref={node.featured.href}
                    />
                  ) : undefined
                }
              />
            ) : (
              <TopNavItem
                key={node.href}
                label={node.label}
                href={node.href}
                isSelected={isNavActive(currentPath, node.href)}
              />
            ),
          )}
        </HStack>
      }
      endContent={
        <HStack gap={1.5} vAlign="center">
          <IconButton
            label={t("Search")}
            icon={<Icon icon={MagnifyingGlassIcon} />}
            variant="ghost"
            onClick={onOpenSearch}
          />
          {webchatEnabled ? (
            <Button
              label={t("Ask AI")}
              variant="ghost"
              size="sm"
              icon={<Icon icon={ChatBubbleLeftRightIcon} size="sm" />}
              onClick={onOpenChat}
            />
          ) : null}
          <IconButton
            label={t("Switch language")}
            icon={<Icon icon={GlobeAltIcon} />}
            variant="ghost"
            onClick={onToggleLanguage}
          />
          <IconButton
            label={t("Switch appearance")}
            icon={<Icon icon={isDark ? SunIcon : MoonIcon} />}
            variant="ghost"
            onClick={onToggleTheme}
          />
          {ctas.map((cta) => (
            <Button
              key={cta.href + cta.label}
              label={cta.label}
              href={cta.href}
              variant="secondary"
              size="sm"
            />
          ))}
          <Button
            label={hasSession ? t("Open workspace") : t("Sign in")}
            href={hasSession ? "/home/overview" : "/sign-in"}
            variant="primary"
            size="sm"
          />
        </HStack>
      }
    />
  );
}

export function PublicMobileHeaderBar({
  heading,
  isDark,
  onOpenSearch,
  onToggleLanguage,
  onToggleTheme,
  onOpenMenu,
}: {
  heading: string;
  isDark: boolean;
  onOpenSearch: () => void;
  onToggleLanguage: () => void;
  onToggleTheme: () => void;
  onOpenMenu: () => void;
}) {
  return (
    <HStack gap={1.5} vAlign="center" paddingBlock={1}>
      <Link href="/welcome" isStandalone>
        <HStack gap={2} vAlign="center" xstyle={styles.brand}>
          <Icon icon={CubeIcon} color="inherit" />
          <Text type="large" color="inherit" weight="bold" maxLines={1}>
            {heading}
          </Text>
        </HStack>
      </Link>
      <StackItem size="fill" />
      <IconButton label={t("Search")} icon={<Icon icon={MagnifyingGlassIcon} />} variant="ghost" onClick={onOpenSearch} />
      <IconButton label={t("Switch language")} icon={<Icon icon={GlobeAltIcon} />} variant="ghost" onClick={onToggleLanguage} />
      <IconButton label={t("Switch appearance")} icon={<Icon icon={isDark ? SunIcon : MoonIcon} />} variant="ghost" onClick={onToggleTheme} />
      <IconButton label={t("Menu")} icon={<Icon icon={Bars3Icon} />} variant="ghost" onClick={onOpenMenu} />
    </HStack>
  );
}

export function PublicChapterSubnav({
  group,
  currentPath,
}: {
  group: ParsedNavGroup;
  currentPath: string;
}) {
  const entries = chapterEntriesOf(group);
  if (entries.length < 2) return null;
  return (
    <HStack
      gap={2}
      vAlign="center"
      paddingBlockStart={1.5}
      paddingBlockEnd={0.5}
      role="navigation"
      aria-label={t("Chapter navigation")}
      xstyle={[styles.subnavStrip, styles.subnavScroll]}
    >
      <HStack vAlign="center" xstyle={styles.chapterBadge}>
        <Text type="supporting" weight="semibold" color="secondary">
          {group.label}
        </Text>
      </HStack>
      <HStack gap={1} vAlign="center" xstyle={styles.subnavTrack}>
        {entries.map((entry) => {
          const active = isNavActive(currentPath, entry.href);
          return (
            <Link key={entry.href + entry.title} href={entry.href} isStandalone>
              <HStack vAlign="center" xstyle={[styles.siblingPill, active && styles.siblingPillActive]}>
                <Text
                  type="supporting"
                  weight={active ? "semibold" : "normal"}
                  color={active ? "primary" : "secondary"}
                >
                  {entry.title}
                </Text>
              </HStack>
            </Link>
          );
        })}
      </HStack>
    </HStack>
  );
}

export function PublicMobileNavDrawer({
  isOpen,
  onOpenChange,
  heading,
  groups,
  directs,
  ctas,
  currentPath,
  hasSession,
  webchatEnabled,
  onOpenChat,
}: {
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  heading: string;
  groups: ParsedNavGroup[];
  directs: ParsedNavDirect[];
  ctas: ParsedNavCta[];
  currentPath: string;
  hasSession: boolean;
  webchatEnabled?: boolean;
  onOpenChat: () => void;
}) {
  return (
    <Drawer isOpen={isOpen} onOpenChange={onOpenChange} side="end" width={320} label={t("Main navigation")}>
      <Layout
        header={<DrawerHeader title={heading} onOpenChange={onOpenChange} />}
        content={
          <LayoutContent padding={4}>
            <VStack gap={4} width="100%">
              {groups.map((group) => (
                <VStack key={group.label} gap={1} width="100%">
                  <Text type="supporting" weight="bold" color="secondary">
                    {group.label}
                  </Text>
                  {chapterEntriesOf(group).map((entry) => {
                    const active = isNavActive(currentPath, entry.href);
                    return (
                      <Link key={entry.href + entry.title} href={entry.href} isStandalone>
                        <VStack gap={0.5} xstyle={[styles.drawerItem, active && styles.drawerItemActive]}>
                          <Text type="body" weight={active ? "semibold" : "normal"}>
                            {entry.title}
                          </Text>
                          {entry.description ? (
                            <Text type="supporting" color="secondary" maxLines={1}>
                              {entry.description}
                            </Text>
                          ) : null}
                        </VStack>
                      </Link>
                    );
                  })}
                  <Divider />
                </VStack>
              ))}

              {directs.length > 0 ? (
                <VStack gap={1} width="100%">
                  {directs.map((direct) => {
                    const active = isNavActive(currentPath, direct.href);
                    return (
                      <Link key={direct.href} href={direct.href} isStandalone>
                        <HStack xstyle={[styles.drawerItem, active && styles.drawerItemActive]}>
                          <Text type="body" weight={active ? "semibold" : "normal"}>
                            {direct.label}
                          </Text>
                        </HStack>
                      </Link>
                    );
                  })}
                  <Divider />
                </VStack>
              ) : null}

              <HStack gap={2} wrap="wrap" width="100%">
                {webchatEnabled ? (
                  <Button
                    label={t("Ask AI")}
                    variant="ghost"
                    size="sm"
                    icon={<Icon icon={ChatBubbleLeftRightIcon} size="sm" />}
                    onClick={() => {
                      onOpenChange(false);
                      onOpenChat();
                    }}
                  />
                ) : null}
                {ctas.map((cta) => (
                  <Button key={cta.href} label={cta.label} href={cta.href} variant="secondary" size="sm" />
                ))}
                <Button
                  label={hasSession ? t("Open workspace") : t("Sign in")}
                  href={hasSession ? "/home/overview" : "/sign-in"}
                  variant="primary"
                  size="sm"
                />
              </HStack>
            </VStack>
          </LayoutContent>
        }
      />
    </Drawer>
  );
}

export function PublicSiteFooter({
  site,
  brandParts,
  taglineParts,
  groups,
  directs,
  ctas,
  hasSession,
  columns,
}: {
  site: PublicPortalSiteView;
  brandParts: { superheading?: string; heading: string };
  taglineParts: { summary?: string; notice?: string };
  groups: ParsedNavGroup[];
  directs: ParsedNavDirect[];
  ctas: ParsedNavCta[];
  hasSession: boolean;
  columns: number;
}) {
  const telemetry = site.telemetry;
  return (
    <VStack gap={8} paddingBlockStart={8} width="100%">
      <Divider />
      <Grid columns={columns} gap={6} width="100%">
        <VStack gap={3}>
          <HStack gap={2} vAlign="center" xstyle={styles.brand}>
            <Icon icon={CubeIcon} color="inherit" />
            <Text type="large" color="inherit" weight="bold">
              {brandParts.heading}
            </Text>
          </HStack>
          {brandParts.superheading ? (
            <Text type="supporting" weight="semibold">
              {brandParts.superheading}
            </Text>
          ) : null}
          {taglineParts.summary ? (
            <Text type="supporting" color="secondary" textWrap="pretty">
              {taglineParts.summary}
            </Text>
          ) : null}
          {telemetry ? (
            <VStack gap={1} paddingBlockStart={1}>
              <HStack gap={1.5} vAlign="center">
                <StatusDot
                  variant="success"
                  label={t("Epoch {epoch} · Same-origin live projection").replace("{epoch}", String(telemetry.schemaEpoch))}
                />
                <Text type="supporting" color="secondary" hasTabularNumbers>
                  {t("Epoch {epoch} · Same-origin live projection").replace("{epoch}", String(telemetry.schemaEpoch))}
                </Text>
              </HStack>
              <Text type="supporting" color="secondary" hasTabularNumbers>
                {t("{types} published types · {pages} pages · {articles} public docs")
                  .replace("{types}", String(telemetry.publishedTypes))
                  .replace("{pages}", String(telemetry.publishedPages))
                  .replace("{articles}", String(telemetry.publicArticles))}
              </Text>
            </VStack>
          ) : null}
        </VStack>

        {groups.map((group) => (
          <VStack key={group.label} gap={2}>
            <Text type="supporting" weight="bold">
              {group.label}
            </Text>
            {chapterEntriesOf(group).map((entry) => (
              <Link key={entry.href + entry.title} href={entry.href} isStandalone>
                <Text type="supporting" color="secondary">
                  {entry.title}
                </Text>
              </Link>
            ))}
          </VStack>
        ))}

        <VStack gap={2}>
          <Text type="supporting" weight="bold">
            {t("Workspace & Machine Index")}
          </Text>
          {directs.map((direct) => (
            <Link key={direct.href} href={direct.href} isStandalone>
              <Text type="supporting" color="secondary">
                {direct.label}
              </Text>
            </Link>
          ))}
          {ctas.map((cta) => (
            <Link key={cta.href} href={cta.href} isStandalone>
              <Text type="supporting" color="secondary">
                {cta.label}
              </Text>
            </Link>
          ))}
          <Link href={hasSession ? "/home/overview" : "/sign-in"} isStandalone>
            <Text type="supporting" color="secondary">
              {hasSession ? t("Open workspace") : t("Sign in")}
            </Text>
          </Link>
          <Link href="/llms.txt" isStandalone>
            <HStack gap={1} vAlign="center">
              <Text type="supporting" color="secondary">
                {t("Full /llms.txt index")}
              </Text>
              <Icon icon={ArrowUpRightIcon} size="sm" color="secondary" />
            </HStack>
          </Link>
          <Link href="/sitemap.xml" isStandalone>
            <HStack gap={1} vAlign="center">
              <Text type="supporting" color="secondary">
                {t("Public /sitemap.xml")}
              </Text>
              <Icon icon={ArrowUpRightIcon} size="sm" color="secondary" />
            </HStack>
          </Link>
        </VStack>
      </Grid>

      {taglineParts.notice ? (
        <>
          <Divider />
          <HStack gap={4} vAlign="center" wrap="wrap" width="100%">
            <Text type="supporting" color="secondary">
              {taglineParts.notice}
            </Text>
          </HStack>
        </>
      ) : null}
    </VStack>
  );
}
