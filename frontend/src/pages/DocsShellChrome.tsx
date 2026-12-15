import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { Grid } from "@astryxdesign/core/Grid";
import { Icon } from "@astryxdesign/core/Icon";
import { SideNavItem } from "@astryxdesign/core/SideNav";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import { BookOpenIcon, CubeIcon, DocumentTextIcon, CircleStackIcon, MapIcon, CommandLineIcon, PuzzlePieceIcon, ShieldCheckIcon, CpuChipIcon, ServerStackIcon, ClockIcon, ChatBubbleLeftRightIcon, DocumentCheckIcon, Cog6ToothIcon, ScaleIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type PublicPortalDocTreeItem, type PublicPortalSiteView, useSession } from "../host";
import { t } from "../i18n";
import { docDomains, docHref } from "./docsDomains";

const styles = stylex.create({
  stageFooter: {
    width: "100%", paddingBlockStart: 40, paddingBlockEnd: 24, paddingInline: 48,
    borderBlockStartWidth: borderVars["--border-width"], borderBlockStartStyle: "solid", borderBlockStartColor: colorVars["--color-border"],
  },
  stageFooterMobile: { paddingInline: 20, paddingBlockStart: 28 },
  betweenRow: { justifyContent: "space-between", width: "100%" },
});

export function countTreeArticles(nodes: PublicPortalDocTreeItem[]): number {
  return nodes.reduce((sum, n) => sum + 1 + (n.children?.length ? countTreeArticles(n.children) : 0), 0);
}

export function filterDocNodes(nodes: PublicPortalDocTreeItem[], query: string): PublicPortalDocTreeItem[] {
  if (!query) return nodes;
  const out: PublicPortalDocTreeItem[] = [];
  for (const node of nodes) {
    const children = node.children ? filterDocNodes(node.children, query) : [];
    const hit = node.title.toLowerCase().includes(query) || (node.summary ?? "").toLowerCase().includes(query) || node.slug.toLowerCase().includes(query);
    if (hit || children.length > 0) out.push({ ...node, children });
  }
  return out;
}

function branchContainsActive(nodes: PublicPortalDocTreeItem[], space: string, slug: string): boolean {
  return nodes.some((n) => (n.spaceSlug === space && n.slug === slug) || Boolean(n.children && branchContainsActive(n.children, space, slug)));
}

const articleIcons: Record<string, typeof BookOpenIcon> = {
  overview: BookOpenIcon, guide: BookOpenIcon, changelog: ClockIcon,
  "eight-decisions": ScaleIcon, "single-lane-kernel": CpuChipIcon,
  "ontology-and-views": CircleStackIcon, "stage12-quantity-unit-algebra": ScaleIcon,
  "business-twin-and-spatial": MapIcon, "deterministic-pdf-k77": DocumentCheckIcon,
  "clean-room-packages": CubeIcon, "capability-protocols": PuzzlePieceIcon,
  "erp-and-operations-suite": Cog6ToothIcon, "same-origin-portal": ChatBubbleLeftRightIcon,
  "agent-delegation-and-mcp": CommandLineIcon, "single-authorization-d5": ShieldCheckIcon,
  "security-hardening-and-compliance": ShieldCheckIcon, "self-hosting": ServerStackIcon,
};
export function docIcon(slug: string) { return articleIcons[slug] ?? DocumentTextIcon; }

export function DocNavBranch({ nodes, activeSpace, activeSlug, filterActive }: {
  nodes: PublicPortalDocTreeItem[]; activeSpace: string; activeSlug: string; filterActive: boolean;
}) {
  const [expandedMap, setExpandedMap] = useState<Record<string, boolean>>({});
  return (
    <>
      {nodes.map(node => {
        const current = node.spaceSlug === activeSpace && node.slug === activeSlug;
        const children = node.children ?? [];
        const open = filterActive || (expandedMap[node.id] ?? (current || branchContainsActive(children, activeSpace, activeSlug)));
        return <SideNavItem key={node.id} size="sm" label={node.title} icon={docIcon(node.slug)}
          href={docHref(node)} isSelected={current}
          collapsible={children.length > 0 ? {isCollapsed: !open, onCollapsedChange: collapsed => setExpandedMap(prev => ({...prev,[node.id]:!collapsed}))} : false}>
          {children.length ? <VStack gap={0.5} data-nav-child="true"><DocNavBranch nodes={children} activeSpace={activeSpace} activeSlug={activeSlug} filterActive={filterActive} /></VStack> : undefined}
        </SideNavItem>;
      })}
    </>
  );
}

export function DocsStageFooter({ site, mobile, onOpenAssistant }: {
  site: PublicPortalSiteView; mobile: boolean; onOpenAssistant: () => void;
}) {
  const session = useSession();
  const epochLabel = t("Epoch {epoch}").replace("{epoch}", String(site.telemetry?.schemaEpoch ?? 1));
  return (
    <VStack gap={6} xstyle={[styles.stageFooter, mobile && styles.stageFooterMobile]}>
      <HStack gap={4} vAlign="start" wrap="wrap" xstyle={styles.betweenRow}>
        <VStack gap={1}>
          <HStack gap={2} vAlign="center">
            <Icon icon={CubeIcon} size="sm" />
            <Text type="body" weight="bold">{site.title}</Text>
          </HStack>
          {site.tagline ? <Text type="supporting" color="secondary">{site.tagline}</Text> : null}
        </VStack>
        <Button label={t("Back to product site")} variant="secondary" size="sm" href="/welcome" />
      </HStack>
      <Grid columns={mobile ? 2 : 4} gap={6} width="100%">
        <VStack gap={1.5}>
          <Text type="supporting" weight="semibold">{t("Overview")}</Text>
          <Link href="/docs" isStandalone><Text type="supporting" color="secondary">{t("Documentation Hub")}</Text></Link>
          <Link href="/site/architecture" isStandalone><Text type="supporting" color="secondary">{t("Architecture")}</Text></Link>
          <Link href="/site/solutions" isStandalone><Text type="supporting" color="secondary">{t("Solutions Catalog")}</Text></Link>
          <Link href="/site/pricing" isStandalone><Text type="supporting" color="secondary">{t("Editions & Self-Hosting")}</Text></Link>
        </VStack>
        <VStack gap={1.5}>
          <Text type="supporting" weight="semibold">{t("Knowledge Spaces")}</Text>
          {docDomains.map(domain => <Link key={domain.id} href={"/docs/" + domain.id} isStandalone><Text type="supporting" color="secondary">{t(domain.label)}</Text></Link>)}
        </VStack>
        <VStack gap={1.5}>
          <Text type="supporting" weight="semibold">{t("Machine Index")}</Text>
          <Link href="/llms.txt" isStandalone><Text type="code" size="xsm" color="secondary">{"/llms.txt"}</Text></Link>
          <Link href="/docs/architecture/overview.md" isStandalone><Text type="code" size="xsm" color="secondary">{"/docs/architecture/overview.md"}</Text></Link>
          <Link href="/sitemap.xml" isStandalone><Text type="code" size="xsm" color="secondary">{"/sitemap.xml"}</Text></Link>
        </VStack>
        <VStack gap={1.5}>
          <Text type="supporting" weight="semibold">{t("Workspace")}</Text>
          <Link href={session ? "/home/overview" : "/sign-in"} isStandalone>
            <Text type="supporting" color="secondary">{session ? t("Open workspace") : t("Sign in")}</Text>
          </Link>
          {site.webchatEnabled ? <Link onClick={onOpenAssistant} isStandalone><Text type="supporting" color="secondary">{t("Ask AI")}</Text></Link> : null}
          <Link href="/site/agents" isStandalone><Text type="supporting" color="secondary">{t("Governed MCP Agents")}</Text></Link>
        </VStack>
      </Grid>
      <Divider />
      <HStack gap={4} vAlign="center" wrap="wrap" xstyle={styles.betweenRow}>
        <HStack gap={1.5} vAlign="center">
          <StatusDot variant="success" label={epochLabel} />
          <Text type="supporting" color="secondary">{epochLabel}</Text>
        </HStack>
        {site.telemetry ? (
          <HStack gap={3} vAlign="center" wrap="wrap">
            <Text type="supporting" color="secondary">{t("{count} published types").replace("{count}", String(site.telemetry.publishedTypes))}</Text>
            <Text type="supporting" color="secondary">{t("{count} public articles").replace("{count}", String(site.telemetry.publicArticles))}</Text>
          </HStack>
        ) : null}
      </HStack>
    </VStack>
  );
}
