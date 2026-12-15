import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { useEffect, useMemo, useState } from "react";
import {
  usePublicArticle,
  usePublicDocs,
  usePublicSite,
} from "../host";
import { t, useLocale } from "../i18n";
import { DocsArticleView, type ReadingLayout } from "./DocsArticleChrome";
import { PublicDocsLanding } from "./PublicDocsLanding";
import { PublicDocsShell } from "./PublicDocsShell";
import { useOfficialPackageDocs } from "../host/portal";
import { docDomains, domainFor, domainPackages, flattenDocs, groupsFor, packageArticle, packageSpace } from "./docsDomains";

const LAYOUT_STORAGE_KEY = "platform:docs-layout";

function readStoredLayout(): ReadingLayout {
  if (typeof window === "undefined") return "standard";
  const saved = window.localStorage.getItem(LAYOUT_STORAGE_KEY);
  if (saved === "standard" || saved === "wide" || saved === "compact") return saved;
  return "standard";
}

export function PublicDocsPage({ space = "", slug = "" }: { space?: string; slug?: string }) {
  const locale = useLocale();
  const siteState = usePublicSite(locale);
  const docsState = usePublicDocs(locale);
  const [readingLayout, setReadingLayout] = useState<ReadingLayout>(readStoredLayout);
  const [chatOpen, setChatOpen] = useState(false);

  const packagesState = useOfficialPackageDocs();
  const allPackages = packagesState.status === "ready" ? packagesState.data : [];
  const spaces = docsState.status === "ready" ? docsState.data.spaces : [];
  const isPackageRoute = space.startsWith("package-");
  const activePackage = allPackages.find(pkg => packageSpace(pkg) === space);
  const domain = domainFor(space, allPackages);
  const packages = domainPackages(domain, allPackages);
  const domainLanding = !space || docDomains.some(d => d.id === space) && !slug && !spaces.some(s=>s.slug === space);
  const activeSpace = domainLanding ? "" : space;
  const activeSlug = domainLanding ? "" : slug || (activePackage ? activePackage.docs[0]?.slug : spaces.find(s=>s.slug===space)?.articles[0]?.slug) || "";
  const articleState = usePublicArticle(isPackageRoute ? "" : activeSpace, isPackageRoute ? "" : activeSlug, locale);
  const groups = useMemo(()=>groupsFor(domain, spaces, activePackage), [domain,spaces,activePackage,locale]);
  const flatArticles = groups.flatMap(group=>flattenDocs(group.articles));
  const currentIdx = flatArticles.findIndex(item=>item.spaceSlug===activeSpace && item.slug===activeSlug);
  const prevItem = currentIdx > 0 ? flatArticles[currentIdx - 1] : undefined;
  const nextItem = currentIdx >= 0 ? flatArticles[currentIdx + 1] : undefined;
  const article = activePackage ? packageArticle(activePackage,activeSlug,locale) : articleState.status === "ready" && articleState.data.spaceSlug === activeSpace && articleState.data.slug === activeSlug ? articleState.data : undefined;
  const sourceHref = activePackage?.docs.find(d=>d.slug===activeSlug)?.source;
  const isLoadingArticle = isPackageRoute ? packagesState.status === "loading" : articleState.status === "loading";

  useEffect(() => {
    document.title = (article?.title ?? t(docDomains.find(d=>d.id===domain)!.label)) + " · " + t("Docs");
  }, [article?.title, domain, locale]);
  useEffect(() => { window.scrollTo(0,0); }, [space,slug]);

  const handleLayoutChange = (next: ReadingLayout) => {
    setReadingLayout(next);
    if (typeof window !== "undefined") {
      window.localStorage.setItem(LAYOUT_STORAGE_KEY, next);
    }
  };

  if (siteState.status === "missing" || siteState.status === "error") {
    return (
      <EmptyState
        headingLevel={1}
        title={t("Documentation is not published")}
        description={t("Activate a portal site and public documentation space to browse articles.")}
        actions={<Button label={t("Back to home")} variant="primary" href="/welcome" />}
      />
    );
  }

  if (siteState.status === "loading" || docsState.status === "loading" || (isPackageRoute && packagesState.status === "loading")) {
    return <Skeleton height={96} />;
  }

  return (
    <PublicDocsShell
      site={siteState.data}
      spaces={spaces}
      domain={domain}
      groups={groups}
      packages={packages}
      activePackage={activePackage}
      activeSpace={activeSpace}
      activeSlug={activeSlug}
      chatOpen={chatOpen}
      onChatOpenChange={setChatOpen}
    >
      {domainLanding ? (
        <PublicDocsLanding domain={domain} groups={groups} packages={packages} />
      ) : article ? (
        <DocsArticleView key={article.id}
          article={article}
          prevItem={prevItem}
          nextItem={nextItem}
          readingLayout={readingLayout}
          onLayoutChange={handleLayoutChange}
          onOpenAssistant={() => setChatOpen(true)}
          webchatEnabled={siteState.data.webchatEnabled}
          sourceHref={sourceHref}
        />
      ) : isLoadingArticle ? (
        <VStack padding={8}><Skeleton height={160} /></VStack>
      ) : (
        <VStack padding={8}>
          <EmptyState
            headingLevel={2}
            title={t("Article not found")}
            description={t("Choose another article from the documentation navigation.")}
            actions={<Button label={t("Documentation Hub")} variant="secondary" href="/docs" />}
          />
        </VStack>
      )}
    </PublicDocsShell>
  );
}
