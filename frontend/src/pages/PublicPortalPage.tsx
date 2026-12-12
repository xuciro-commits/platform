import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useEffect } from "react";
import { usePublicPage, usePublicSite } from "../host";
import { t, useLocale } from "../i18n";
import { LandingPage } from "../shell/LandingPage";
import { SignIn } from "../shell/SignIn";
import { PublicMedia } from "./PublicMedia";
import { PublicSectionBlock } from "./PublicSections";
import { PublicShell } from "./PublicShell";

const styles = stylex.create({
  heroHead: {
    maxWidth: 760,
    width: "100%",
  },
  chapterRow: {
    width: "100%",
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  chapterLast: {
    width: "100%",
  },
});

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
    return null;
  }

  if (pageState.status === "missing" || pageState.status === "error") {
    if (!slug || slug === siteState.data.defaultPage || slug === "home") {
      if (fallbackToSignIn) return <SignIn />;
      if (fallbackToLanding) return <LandingPage />;
    }
    return (
      <PublicShell site={siteState.data} framed>
        <VStack padding={10} width="100%">
          <EmptyState
            headingLevel={1}
            title={t("This page does not exist")}
            description={t("The address may be mistyped, or the page was moved or removed.")}
            actions={<Button label={t("Back to home")} variant="primary" href="/" />}
          />
        </VStack>
      </PublicShell>
    );
  }

  if (pageState.status === "loading") {
    return <PublicShell site={siteState.data} framed>{null}</PublicShell>;
  }

  const page = pageState.data;
  const hasHeroSection = page.sections.some((sec) => sec.kind === "hero");

  return (
    <PublicShell site={siteState.data} framed>
      <VStack width="100%">
        {!hasHeroSection ? (
          <VStack padding={8} gap={6} width="100%" xstyle={styles.chapterRow}>
            <VStack gap={3} xstyle={styles.heroHead}>
              <Heading level={1} type="display-2" textWrap="balance">
                {page.title}
              </Heading>
              {page.summary ? (
                <Text type="body" color="secondary" textWrap="balance">
                  {page.summary}
                </Text>
              ) : null}
            </VStack>
            {page.ctaPrimaryLabel || page.ctaSecondaryLabel ? (
              <HStack gap={3} wrap="wrap">
                {page.ctaPrimaryLabel ? (
                  <Button label={page.ctaPrimaryLabel} variant="primary" size="lg" href={page.ctaPrimaryHref || "/signup"} />
                ) : null}
                {page.ctaSecondaryLabel ? (
                  <Button label={page.ctaSecondaryLabel} variant="secondary" size="lg" href={page.ctaSecondaryHref || "/docs"} />
                ) : null}
              </HStack>
            ) : null}
            <PublicMedia media={page.heroAsset} />
          </VStack>
        ) : null}

        {page.sections.map((section, idx) => (
          <VStack
            key={section.id}
            width="100%"
            xstyle={idx < page.sections.length - 1 ? styles.chapterRow : styles.chapterLast}
          >
            <PublicSectionBlock
              section={section}
              pageSlug={page.slug}
              chapterIndex={idx + 1}
            />
          </VStack>
        ))}
      </VStack>
    </PublicShell>
  );
}
