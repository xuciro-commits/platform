import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { ArrowRightIcon, CubeIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import type { OfficialPackageDocs } from "../host/portal";
import { t, useLocale } from "../i18n";
import { navigate } from "../router";
import { docDomains, docHref, packageDescription, packageSpace, packageTitle, type DocDomain, type DocGroup } from "./docsDomains";
import { docIcon } from "./DocsShellChrome";

const styles = stylex.create({
  root: { width:"100%", maxWidth:1056, marginInline:"auto", paddingInline:48, paddingBlock:40 },
  compact: { paddingInline:20, paddingBlock:24 },
});
export function PublicDocsLanding({ domain, groups, packages }: {
  domain: DocDomain; groups: DocGroup[]; packages: OfficialPackageDocs[];
}) {
  const locale = useLocale();
  const compact = useMediaQuery("(max-width: 720px)");
  const title = domain === "company" ? t("Company documentation") : domain === "platform" ? t("Platform documentation") : t(docDomains.find(d=>d.id===domain)!.label);
  return <VStack gap={8} xstyle={[styles.root, compact && styles.compact]}>
    <VStack gap={2}>
      <Text type="supporting" color="secondary">{t("Documentation domain")}</Text>
      <Heading level={1}>{title}</Heading>
      <Text type="large" color="secondary">{t(domain === "platform" || domain === "company" ? "Browse published documentation by topic." : "Choose a package to view its documentation and release history.")}</Text>
    </VStack>
    {packages.length ? <Grid columns={compact ? 1 : 2} gap={3} width="100%">
      {packages.map(pkg=><ClickableCard key={pkg.id} label={packageTitle(pkg,locale)} padding={4} onClick={()=>void navigate("/docs/"+packageSpace(pkg))}>
        <VStack gap={2}>
          <HStack vAlign="center" gap={2}><Icon icon={CubeIcon} /><Text type="body" weight="semibold">{packageTitle(pkg,locale)}</Text><Text type="code" color="secondary">v{pkg.version}</Text></HStack>
          <Text type="supporting" color="secondary">{packageDescription(pkg,locale)}</Text>
          <HStack gap={1} vAlign="center"><Text type="supporting">{t("Official package documentation")}</Text><Icon icon={ArrowRightIcon} size="sm" /></HStack>
        </VStack>
      </ClickableCard>)}
    </Grid> : groups.length ? groups.map(group=><VStack key={group.id} gap={3}>
      <Heading level={2}>{group.title}</Heading>
      <Grid columns={compact ? 1 : 2} gap={3} width="100%">
        {group.articles.map(article=><ClickableCard key={article.id} label={article.title} padding={4} onClick={()=>void navigate(docHref(article))}>
          <VStack gap={2}><Icon icon={docIcon(article.slug)} color="secondary" /><Text type="body" weight="semibold">{article.title}</Text>{article.summary ? <Text type="supporting" color="secondary" maxLines={3}>{article.summary}</Text> : null}</VStack>
        </ClickableCard>)}
      </Grid>
    </VStack>) : <EmptyState title={t(domain === "company" ? "No company documents have been published yet." : "No published articles yet")} />}
  </VStack>;
}
