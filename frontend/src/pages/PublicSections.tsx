import { ArrowRightIcon, CubeIcon } from "@heroicons/react/24/outline";
import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Collapsible } from "@astryxdesign/core/Collapsible";
import { Divider } from "@astryxdesign/core/Divider";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Markdown } from "@astryxdesign/core/Markdown";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type PublicPortalSectionItem, type PublicPortalSectionView, submitPublicInquiry } from "../host";
import { t, useLocale } from "../i18n";
import { iconOf } from "./icons";
import { kindLabel } from "./PackageCard";
import { PublicAnatomyGallery, PublicAnatomyPlate } from "./PublicAnatomyShowcase";
import { PublicArchitectureExplorer, PublicCodeShowcase } from "./PublicArchitectureSection";
import { PublicComparisonMatrix, PublicEditionsGrid, PublicGovernanceLedger } from "./PublicComparisonSection";
import { PublicLegalCenter, PublicPricingCalculator, PublicRoadmapTimeline } from "./PublicEnterpriseSections";
import { PublicCaseStudyShowcase, PublicContactHub, PublicProcessBlueprint } from "./PublicCorporateSections";
import { PublicLiveSandbox } from "./PublicLiveSandbox";
import { PublicMedia } from "./PublicMedia";
import { PublicBentoSuites, PublicSpotlightReel } from "./PublicShowcaseReel";
import { PublicViewStories } from "./PublicViewStories";

const styles = stylex.create({
  artwork: { maxWidth: "56ch", width: "100%" },
  anatomyHeroWrap: {
    width: "100%",
    maxWidth: 940,
    marginInline: "auto",
  },
  title: { maxWidth: "24ch" },
  lead: { maxWidth: "60ch" },
  sectionLead: { maxWidth: "64ch" },
  block: { width: "100%", minWidth: 0 },
  eyebrowPill: {
    maxWidth: "100%",
    paddingBlock: 3,
    paddingInline: 10,
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  heroStageWrap: {
    width: "100%",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    overflow: "hidden",
    backgroundColor: colorVars["--color-background-muted"],
  },
  heroSceneBackdrop: (src: string) => ({
    width: "100%",
    backgroundImage:
      "linear-gradient(to bottom, color-mix(in srgb, var(--color-cover) 14%, transparent), color-mix(in srgb, var(--color-cover) 82%, transparent)), url(" +
      JSON.stringify(src) +
      ")",
    backgroundPosition: "center",
    backgroundSize: "cover",
    backgroundRepeat: "no-repeat",
  }),
  heroWindowInner: {
    width: "100%",
    maxWidth: 1020,
    marginInline: "auto",
  },
  grid: {
    display: "grid",
    gridTemplateColumns: "repeat(auto-fit, minmax(min(100%, 19rem), 1fr))",
    width: "100%",
  },
});

function InquiryForm({ pageSlug }: { pageSlug: string }) {
  const locale = useLocale();
  const narrowForm = useMediaQuery("(max-width: 640px)");
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [company, setCompany] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [receiptId, setReceiptId] = useState("");
  const [error, setError] = useState("");

  const handleSubmit = () => {
    if (!name.trim() || !email.trim()) {
      setError(t("Please enter your name and work email."));
      return;
    }
    setBusy(true);
    setError("");
    const idempotencyKey = crypto.randomUUID();
    void submitPublicInquiry(
      {
        pageSlug,
        name: name.trim(),
        email: email.trim(),
        company: company.trim() || undefined,
        message: message.trim() || undefined,
        source: "portal",
      },
      idempotencyKey,
      locale,
    )
      .then((res) => {
        setReceiptId(res.id || "OK");
      })
      .catch((err: unknown) => {
        setError(err instanceof Error ? err.message : t("Unable to submit inquiry right now."));
      })
      .finally(() => {
        setBusy(false);
      });
  };

  if (receiptId) {
    return (
      <Banner
        status="success"
        title={t("Inquiry received")}
        description={`${t("Thank you. Our team will follow up shortly.")} (${receiptId})`}
      />
    );
  }

  return (
    <Card padding={5} width="100%">
      <VStack gap={4} width="100%">
        <Heading level={3}>{t("Request a demo or talk to us")}</Heading>
        {error ? <Banner status="error" title={error} /> : null}
        <Grid columns={narrowForm ? 1 : 2} gap={3}>
          <TextInput label={t("Your name")} value={name} onChange={setName} placeholder={t("Your name")} />
          <TextInput label={t("Work email")} value={email} onChange={setEmail} placeholder={t("Work email")} />
        </Grid>
        <TextInput label={t("Company or team")} value={company} onChange={setCompany} placeholder={t("Company or team")} />
        <TextArea label={t("How can we help?")} value={message} onChange={setMessage} placeholder={t("How can we help?")} rows={3} />
        <HStack gap={2} vAlign="center">
          <Button
            label={busy ? t("Submitting...") : t("Submit inquiry")}
            variant="primary"
            isDisabled={busy}
            onClick={handleSubmit}
          />
        </HStack>
      </VStack>
    </Card>
  );
}

function HeroMetricsStrip({ items, small }: { items: PublicPortalSectionItem[]; small: boolean }) {
  if (!items.length) return null;
  return (
    <VStack gap={5} width="100%">
      <Divider />
      <Grid columns={small ? 2 : Math.min(items.length, 4)} gap={6} width="100%">
        {items.map((item, idx) => (
          <VStack key={item.id ?? String(idx)} gap={1.5} xstyle={styles.block}>
            {item.badge && <Text type="supporting" color="secondary">{item.badge}</Text>}
            {item.value && <Text type="display-3" weight="semibold" hasTabularNumbers>{item.value}</Text>}
            <Text type="body" weight="semibold">{item.title}</Text>
            {item.description && <Text type="supporting" color="secondary" textWrap="pretty">{item.description}</Text>}
          </VStack>
        ))}
      </Grid>
      <Divider />
    </VStack>
  );
}

function Features({ items, catalog }: { items: PublicPortalSectionItem[]; catalog: boolean }) {
  const [filter, setFilter] = useState("");
  const [layer, setLayer] = useState("all");
  const layers = catalog
    ? [...new Set(items.map((item) => item.badge).filter((entry): entry is string => Boolean(entry)))]
    : [];
  const query = filter.trim().toLowerCase();
  const visible = items.filter((item) => {
    if (catalog && layer !== "all" && item.badge !== layer) return false;
    if (!query) return true;
    return [item.title, item.description, item.href, item.col2, item.col3, item.badge && kindLabel(item.badge)]
      .some((value) => value?.toLowerCase().includes(query));
  });

  return (
    <VStack gap={6} width="100%">
      {catalog && (
        <HStack gap={3} vAlign="center" wrap="wrap" width="100%">
          <TextInput
            label={t("Search packages")}
            isLabelHidden
            placeholder={t("Search packages")}
            value={filter}
            onChange={setFilter}
          />
          {layers.length > 1 && (
            <SegmentedControl label={t("Package layer")} value={layer} onChange={setLayer} size="sm">
              <SegmentedControlItem value="all" label={t("All layers")} />
              {layers.map((kind) => (
                <SegmentedControlItem key={kind} value={kind} label={kindLabel(kind)} />
              ))}
            </SegmentedControl>
          )}
          <StackItem size="fill" />
          <Text type="supporting" color="secondary" hasTabularNumbers>
            {t("{count} packages").replace("{count}", String(visible.length))}
          </Text>
        </HStack>
      )}
      {!visible.length && (query || layer !== "all") && (
        <Text type="body" color="secondary">{t("No matching results")}</Text>
      )}
      <VStack gap={6} xstyle={styles.grid}>
        {visible.map((item) => (
          <Card key={item.id} padding={5} width="100%">
            <VStack gap={3} xstyle={styles.block}>
              {item.media && (
                <PublicMedia
                  media={item.media}
                  hideCaption
                  fit={item.media.track === "anatomy" ? "contain" : "auto"}
                />
              )}
              <HStack gap={2} vAlign="center" wrap="wrap">
                <Icon icon={iconOf(item.sourceRef, CubeIcon)} size="sm" />
                {catalog && item.badge ? (
                  <Badge variant="neutral" label={kindLabel(item.badge)} />
                ) : item.badge ? (
                  <Badge variant="neutral" label={item.badge} />
                ) : null}
                {item.value && (
                  <Text type="supporting" weight="semibold" hasTabularNumbers>{catalog ? "v" : ""}{item.value}</Text>
                )}
              </HStack>
              {item.href ? (
                <Link href={item.href} isStandalone>
                  <HStack gap={2} vAlign="center">
                    <Heading level={3}>{item.title}</Heading>
                    <Icon icon={ArrowRightIcon} size="sm" />
                  </HStack>
                </Link>
              ) : (
                <Heading level={3}>{item.title}</Heading>
              )}
              {item.description && <Text type="body" color="secondary" textWrap="pretty">{item.description}</Text>}
              {item.code && <CodeBlock code={item.code} language={item.language} isWrapped size="sm" />}
              {item.col2 && <Text type="supporting" color="secondary">{item.col2}</Text>}
              {item.col3 && <Text type="supporting" color="secondary">{item.col3}</Text>}
              {item.author && <Text type="supporting">{item.author} {item.role}</Text>}
            </VStack>
          </Card>
        ))}
      </VStack>
    </VStack>
  );
}

export function PublicSectionBlock({ section, pageSlug, preview = false }: {
  section: PublicPortalSectionView;
  pageSlug: string;
  brand?: string;
  preview?: boolean;
}) {
  const small = useMediaQuery("(max-width: 760px)");
  const { kind, title, eyebrow, body, items = [], media, code } = section;
  const actions = (section.ctaPrimaryLabel || section.ctaSecondaryLabel) && (
    <HStack gap={3} hAlign={kind === "hero" ? "center" : "start"} vAlign="center" wrap="wrap">
      {section.ctaPrimaryLabel && (
        <Button
          label={section.ctaPrimaryLabel}
          variant="primary"
          size="lg"
          href={preview ? undefined : section.ctaPrimaryHref}
          endContent={<Icon icon={ArrowRightIcon} size="sm" color="inherit" />}
        />
      )}
      {section.ctaSecondaryLabel && (
        <Button
          label={section.ctaSecondaryLabel}
          variant="secondary"
          size="lg"
          href={preview ? undefined : section.ctaSecondaryHref}
        />
      )}
    </HStack>
  );

  if (kind === "hero") {
    const isLandingStage = section.sourceRef === "hero-stage";
    const isAnatomyHero = media?.track === "anatomy";
    return (
      <VStack gap={8} hAlign="center" paddingBlock={small ? 3 : 6} xstyle={styles.block}>
        <VStack gap={5} hAlign="center" xstyle={styles.block}>
          <VStack gap={3} hAlign="center" xstyle={styles.block}>
            {eyebrow && (small ? (
              <HStack vAlign="center" hAlign="center" xstyle={styles.eyebrowPill}>
                <Text type="supporting" weight="medium" color="secondary" justify="center" textWrap="balance">
                  {eyebrow}
                </Text>
              </HStack>
            ) : (
              <Badge variant="neutral" label={eyebrow} />
            ))}
            <Heading
              level={1}
              type={small ? "display-3" : "display-1"}
              weight="semibold"
              justify="center"
              textWrap="balance"
              xstyle={styles.title}
            >
              {title}
            </Heading>
            {body && <Text type="large" color="secondary" justify="center" textWrap="balance" xstyle={styles.lead}>{body}</Text>}
          </VStack>
          {actions}
        </VStack>
        {media && isLandingStage ? (
          <VStack xstyle={styles.heroStageWrap}>
            <VStack
              paddingInline={small ? 3 : 8}
              paddingBlockStart={small ? 5 : 10}
              paddingBlockEnd={small ? 4 : 6}
              xstyle={styles.heroSceneBackdrop("/media/portal/scenes/scene-command.webp")}
            >
              <VStack xstyle={styles.heroWindowInner}>
                <PublicMedia
                  media={media}
                  hideCaption
                  windowChrome="always"
                  windowLabel={section.codeTitle || t("One schema · 7 native views & vector print")}
                />
              </VStack>
            </VStack>
          </VStack>
        ) : media && isAnatomyHero ? (
          <VStack xstyle={styles.anatomyHeroWrap}>
            <PublicMedia media={media} hideCaption aspect="16:9" fit="contain" windowChrome="never" />
          </VStack>
        ) : media ? (
          <VStack xstyle={media.track === "photo" ? styles.artwork : styles.block}>
            <PublicMedia media={media} hideCaption />
          </VStack>
        ) : null}
        <HeroMetricsStrip items={items} small={small} />
      </VStack>
    );
  }

  if (section.sourceRef === "view-stories" && items.length) {
    return <PublicViewStories section={section} actions={actions} preview={preview} />;
  }

  const heading = (
    <VStack gap={2} xstyle={styles.sectionLead}>
      {eyebrow && <Text type="supporting" weight="semibold" color="secondary">{eyebrow}</Text>}
      {title && <Heading level={2} type="display-3" weight="semibold" textWrap="balance">{title}</Heading>}
      {body && <Markdown>{body}</Markdown>}
    </VStack>
  );

  if (section.sourceRef === "figure-gallery" || section.sourceRef === "anatomy-gallery") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicAnatomyGallery section={section} />
        {actions}
      </VStack>
    );
  }

  if (section.sourceRef === "figure-plate" || section.sourceRef === "anatomy-plate") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicAnatomyPlate section={section} />
        {actions}
      </VStack>
    );
  }

  if (
    section.sourceRef === "estimator" ||
    section.sourceRef === "pricing-calculator" ||
    (kind === "pricing" && section.sourceRef !== "editions-only")
  ) {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicPricingCalculator section={section} preview={preview} />
        {actions}
      </VStack>
    );
  }

  if (section.sourceRef === "timeline" || section.sourceRef === "roadmap-timeline") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicRoadmapTimeline section={section} />
        {actions}
      </VStack>
    );
  }

  if (section.sourceRef === "tabbed-docs" || section.sourceRef === "legal-tabs") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicLegalCenter section={section} />
        {actions}
      </VStack>
    );
  }

  if (section.sourceRef === "process-steps") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicProcessBlueprint section={section} />
        {actions}
      </VStack>
    );
  }

  if (kind === "testimonial" || section.sourceRef === "case-studies") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicCaseStudyShowcase section={section} preview={preview} />
        {actions}
      </VStack>
    );
  }

  if (section.sourceRef === "contact-hub") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicContactHub section={section} pageSlug={pageSlug} preview={preview} />
        {actions}
      </VStack>
    );
  }

  if (kind === "cta_band") {
    return (
      <VStack gap={8} paddingBlock={4} width="100%">
        <Divider />
        <Grid columns={small ? 1 : 2} gap={8} width="100%">
          <VStack gap={6} hAlign="start">{heading}{actions}</VStack>
          {preview ? <Heading level={3}>{t("Request a demo or talk to us")}</Heading> : <InquiryForm pageSlug={pageSlug} />}
        </Grid>
      </VStack>
    );
  }

  if (kind === "architecture") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicArchitectureExplorer section={section} />
        {actions}
      </VStack>
    );
  }

  if (kind === "code_showcase") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        {media && <PublicMedia media={media} />}
        <PublicCodeShowcase section={section} />
        {actions}
      </VStack>
    );
  }

  if (kind === "comparison") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicComparisonMatrix section={section} />
        {actions}
      </VStack>
    );
  }

  if (kind === "pricing") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicEditionsGrid section={section} preview={preview} />
        {actions}
      </VStack>
    );
  }

  if (kind === "agent_pulse") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicGovernanceLedger section={section} />
        {actions}
      </VStack>
    );
  }

  if (section.sourceRef === "reel") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicSpotlightReel section={section} />
        {actions}
      </VStack>
    );
  }

  if (section.sourceRef === "bento") {
    return (
      <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
        {heading}
        <PublicBentoSuites items={items} />
        {actions}
      </VStack>
    );
  }

  return (
    <VStack gap={6} paddingBlock={3} xstyle={styles.block}>
      {heading}
      <PublicMedia media={media} />
      {kind === "live_sandbox" ? (
        <PublicLiveSandbox section={section} />
      ) : (
        <>
          {code && <CodeBlock code={code} language={section.codeLanguage} title={section.codeTitle} isWrapped hasCopyButton />}
          {kind === "faq" ? (
            <VStack gap={2} width="100%">
              {items.map((item) => (
                <Collapsible key={item.id} trigger={<Text type="large" weight="medium">{item.title}</Text>}>
                  <VStack paddingBlock={3}><Text type="body" color="secondary" textWrap="pretty">{item.description}</Text></VStack>
                </Collapsible>
              ))}
            </VStack>
          ) : (
            items.length > 0 && <Features items={items} catalog={section.sourceRef === "packages"} />
          )}
          {actions}
        </>
      )}
    </VStack>
  );
}
