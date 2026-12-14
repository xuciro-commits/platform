import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { useEffect } from "react";
import { usePublicPage, usePublicSite } from "../host";
import { t, useLocale } from "../i18n";
import { LandingPage } from "../shell/LandingPage";
import { SignIn } from "../shell/SignIn";
import { PublicSectionBlock } from "./PublicSections";
import { PublicShell } from "./PublicShell";

export function PublicPortalPage({
  slug = "",
  fallbackToLanding = true,
  fallbackToSignIn = false,
}: {
  slug?: string;
  fallbackToLanding?: boolean;
  fallbackToSignIn?: boolean;
}) {
  const locale = useLocale();
  const siteState = usePublicSite(locale);
  const resolvedSlug = slug || (siteState.status === "ready" ? siteState.data.defaultPage || "home" : "home");
  const pageState = usePublicPage(resolvedSlug, locale);

  useEffect(() => {
    if (pageState.status === "ready") {
      document.title = pageState.data.seoTitle || pageState.data.title;
    } else if (siteState.status === "ready") {
      document.title = siteState.data.title;
    }
  }, [pageState, siteState]);

  if (siteState.status === "missing" || siteState.status === "error") {
    if (fallbackToSignIn) return <SignIn />;
    return fallbackToLanding ? (
      <LandingPage />
    ) : (
      <EmptyState
        headingLevel={1}
        title={t("Portal is not published")}
        description={t("Activate a portal site record to publish public pages.")}
        actions={<Button label={t("Sign in")} variant="primary" href="/sign-in" />}
      />
    );
  }

  if (siteState.status === "loading") {
    return <Skeleton height={56} />;
  }

  if (pageState.status === "missing" || pageState.status === "error") {
    if (!slug || slug === siteState.data.defaultPage || slug === "home") {
      if (fallbackToSignIn) return <SignIn />;
      if (fallbackToLanding) return <LandingPage />;
    }
    return (
      <PublicShell site={siteState.data}>
        <VStack padding={10} width="100%">
          <EmptyState
            headingLevel={1}
            title={t("This page does not exist")}
            description={t("The address may be mistyped, or the page was moved or removed.")}
            actions={<Button label={t("Back to home")} variant="primary" href="/welcome" />}
          />
        </VStack>
      </PublicShell>
    );
  }

  if (pageState.status === "loading") {
    return <PublicShell site={siteState.data}><Skeleton height={240} /></PublicShell>;
  }

  const page = pageState.data;
  const site = siteState.data;
  const blocks = page.sections ?? [];
  return (
    <PublicShell site={siteState.data}>
      <VStack width="100%" gap={10}>
        {!blocks.some(block => block.kind === "hero") && (
          <PublicSectionBlock pageSlug={page.slug}
            section={{ ...page, id: page.pageId, rowPosition: 0, kind: "hero", body: page.summary, media: page.heroAsset }} />
        )}
        {blocks.map(section => <PublicSectionBlock key={section.id} brand={page.slug === site.defaultPage ? site.title : undefined} section={section} pageSlug={page.slug} />)}
      </VStack>
    </PublicShell>
  );
}
