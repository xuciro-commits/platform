import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Collapsible } from "@astryxdesign/core/Collapsible";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { Section } from "@astryxdesign/core/Section";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import {
  type PublicPortalSectionView,
  submitPublicInquiry,
} from "../host";
import { t, useLocale } from "../i18n";
import {
  PublicAgentPulse,
  PublicArchitectureTabs,
  PublicComparisonMatrix,
} from "./PublicArchitectureShowcase";
import { PublicBentoGrid, PublicOutcomeLedger } from "./PublicBentoShowcase";
import { PublicHeroStage } from "./PublicHeroStage";
import { PublicLiveSandbox } from "./PublicLiveSandbox";
import { PublicMedia } from "./PublicMedia";

const styles = stylex.create({
  sectionHead: {
    maxWidth: 720,
    width: "100%",
  },
  hairlineFrame: {
    width: "100%",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"],
    overflow: "hidden",
  },
  tierDivider: {
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
  },
  tierFeatured: {
    backgroundColor: colorVars["--color-background-muted"],
  },
  faqList: {
    width: "100%",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
  faqRow: {
    width: "100%",
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  ctaSplit: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 5fr) minmax(0, 7fr)",
    width: "100%",
  },
  ctaLeft: {
    backgroundColor: colorVars["--color-background-muted"],
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
  },
});

function formatChapter(n?: number): string {
  if (!n || n <= 0) return "01";
  return n < 10 ? `0${n}` : String(n);
}

function InquiryForm({ pageSlug }: { pageSlug: string }) {
  const locale = useLocale();
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [company, setCompany] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const [error, setError] = useState("");

  const handleSubmit = () => {
    if (!name.trim() || !email.trim()) {
      setError(t("Please enter your name and work email."));
      return;
    }
    setBusy(true);
    setError("");
    const idempotencyKey = `${pageSlug}-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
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
      .then(() => {
        setDone(true);
      })
      .catch((err: unknown) => {
        setError(err instanceof Error ? err.message : t("Unable to submit inquiry right now."));
      })
      .finally(() => {
        setBusy(false);
      });
  };

  if (done) {
    return (
      <Banner
        status="success"
        title={t("Inquiry received")}
        description={t("Thank you. Our team will follow up shortly.")}
      />
    );
  }

  return (
    <VStack gap={4} width="100%">
      <Heading level={3}>{t("Request a demo or talk to us")}</Heading>
      {error ? <Banner status="error" title={error} /> : null}
      <Grid columns={2} gap={3}>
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
        <Text type="supporting" color="secondary">
          {t("Direct response from product engineers within 1 business day.")}
        </Text>
      </HStack>
    </VStack>
  );
}

function SectionHeading({
  section,
  chapterIndex,
  centered = false,
}: {
  section: PublicPortalSectionView;
  chapterIndex?: number;
  centered?: boolean;
}) {
  return (
    <VStack gap={2} hAlign={centered ? "center" : "start"} xstyle={styles.sectionHead}>
      {section.eyebrow ? (
        <HStack gap={2} vAlign="center">
          <Text type="supporting" color="secondary" hasTabularNumbers>
            {formatChapter(chapterIndex)}
          </Text>
          <Text type="supporting" color="secondary">·</Text>
          <Text type="supporting" weight="semibold" color="secondary">
            {section.eyebrow}
          </Text>
        </HStack>
      ) : null}
      {section.title ? (
        <Heading level={2} justify={centered ? "center" : "start"} textWrap="balance">
          {section.title}
        </Heading>
      ) : null}
      {section.body ? (
        <Text type="body" color="secondary" justify={centered ? "center" : "start"}>
          {section.body}
        </Text>
      ) : null}
    </VStack>
  );
}

export function PublicSectionBlock({
  section,
  pageSlug,
  chapterIndex,
}: {
  section: PublicPortalSectionView;
  pageSlug: string;
  chapterIndex?: number;
}) {
  const items = section.items ?? [];

  switch (section.kind) {
    case "hero":
      return (
        <Section variant="transparent" padding={0}>
          <PublicHeroStage section={section} pageSlug={pageSlug} />
        </Section>
      );

    case "feature_grid":
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} gap={6} width="100%">
            <SectionHeading section={section} chapterIndex={chapterIndex} />
            <PublicBentoGrid items={items} />
          </VStack>
        </Section>
      );

    case "comparison":
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} gap={6} width="100%">
            <SectionHeading section={section} chapterIndex={chapterIndex} />
            <PublicComparisonMatrix section={section} />
          </VStack>
        </Section>
      );

    case "architecture":
    case "code_showcase":
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} gap={6} width="100%">
            <SectionHeading section={section} chapterIndex={chapterIndex} />
            <PublicArchitectureTabs section={section} />
          </VStack>
        </Section>
      );

    case "agent_pulse":
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} gap={6} width="100%">
            <SectionHeading section={section} chapterIndex={chapterIndex} />
            <PublicAgentPulse section={section} />
          </VStack>
        </Section>
      );

    case "live_sandbox":
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} gap={6} width="100%">
            <SectionHeading section={section} chapterIndex={chapterIndex} />
            <PublicLiveSandbox
              sandboxType={section.sandboxType}
              columns={section.sandboxColumns}
              rows={section.sandboxRows}
            />
          </VStack>
        </Section>
      );

    case "pricing":
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} gap={6} width="100%">
            <SectionHeading section={section} chapterIndex={chapterIndex} />
            <VStack xstyle={styles.hairlineFrame}>
              <Grid columns={Math.max(1, Math.min(3, items.length || 3))} gap={0} width="100%">
                {items.map((item, idx) => (
                  <VStack
                    key={item.id ?? idx}
                    padding={6}
                    gap={4}
                    height="100%"
                    xstyle={[
                      idx < items.length - 1 ? styles.tierDivider : null,
                      idx === 1 ? styles.tierFeatured : null,
                    ]}
                  >
                    <HStack gap={2} vAlign="center" wrap="wrap">
                      <Text type="supporting" color="secondary" hasTabularNumbers>
                        {formatChapter(idx + 1)}
                      </Text>
                      <StackItem size="fill" />
                      {item.badge ? (
                        <Token label={item.badge} color={idx === 1 ? "blue" : "gray"} size="sm" />
                      ) : null}
                    </HStack>
                    <Heading level={3}>{item.title}</Heading>
                    {item.value ? <Heading level={2}>{item.value}</Heading> : null}
                    {item.description ? <Text type="body" color="secondary">{item.description}</Text> : null}
                    {item.col2 ? <Text type="supporting" color="secondary">{item.col2}</Text> : null}
                    <StackItem size="fill" />
                    {item.href ? (
                      <HStack paddingBlockStart={2}>
                        <Button
                          label={item.col3 || t("Get started")}
                          variant={idx === 1 ? "primary" : "secondary"}
                          href={item.href}
                        />
                      </HStack>
                    ) : null}
                  </VStack>
                ))}
              </Grid>
            </VStack>
          </VStack>
        </Section>
      );

    case "faq":
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} gap={6} width="100%">
            <SectionHeading section={section} chapterIndex={chapterIndex} />
            <VStack xstyle={styles.faqList}>
              {items.map((item, idx) => (
                <VStack key={item.id ?? idx} paddingBlock={4} xstyle={styles.faqRow}>
                  <Collapsible trigger={<Text type="body" weight="semibold">{item.title}</Text>}>
                    <VStack gap={2} paddingBlockStart={3}>
                      <Text type="body" color="secondary">{item.description || ""}</Text>
                    </VStack>
                  </Collapsible>
                </VStack>
              ))}
            </VStack>
          </VStack>
        </Section>
      );

    case "testimonial":
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} gap={6} width="100%">
            <SectionHeading section={section} chapterIndex={chapterIndex} />
            <PublicOutcomeLedger items={items} />
          </VStack>
        </Section>
      );

    case "cta_band":
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} width="100%">
            <VStack xstyle={styles.hairlineFrame}>
              <VStack xstyle={styles.ctaSplit}>
                <VStack padding={6} gap={5} xstyle={styles.ctaLeft}>
                  <SectionHeading section={section} chapterIndex={chapterIndex} />
                  <VStack gap={3}>
                    <HStack gap={2} vAlign="center">
                      <StatusDot variant="success" label={t("Identical capabilities")} />
                      <Text type="supporting">{t("100% identical modules across cloud and private servers")}</Text>
                    </HStack>
                    <HStack gap={2} vAlign="center">
                      <StatusDot variant="success" label={t("Data ownership")} />
                      <Text type="supporting">{t("Full workspace export and PostgreSQL portability anytime")}</Text>
                    </HStack>
                    <HStack gap={2} vAlign="center">
                      <StatusDot variant="success" label={t("Private AI ready")} />
                      <Text type="supporting">{t("Supports local on-premise LLMs with zero outbound data")}</Text>
                    </HStack>
                  </VStack>
                  <StackItem size="fill" />
                  {section.ctaPrimaryLabel || section.ctaSecondaryLabel ? (
                    <HStack gap={3} wrap="wrap">
                      {section.ctaPrimaryLabel ? (
                        <Button
                          label={section.ctaPrimaryLabel}
                          variant="primary"
                          href={section.ctaPrimaryHref || "/signup"}
                        />
                      ) : null}
                      {section.ctaSecondaryLabel ? (
                        <Button
                          label={section.ctaSecondaryLabel}
                          variant="secondary"
                          href={section.ctaSecondaryHref || "/docs"}
                        />
                      ) : null}
                    </HStack>
                  ) : null}
                </VStack>

                <VStack padding={6}>
                  <InquiryForm pageSlug={pageSlug} />
                </VStack>
              </VStack>
            </VStack>
          </VStack>
        </Section>
      );

    default:
      return (
        <Section variant="transparent" padding={0}>
          <VStack paddingBlock={10} paddingInline={8} gap={4} width="100%">
            <SectionHeading section={section} chapterIndex={chapterIndex} />
            {section.body ? <Markdown>{section.body}</Markdown> : null}
            {section.code ? (
              <CodeBlock
                code={section.code}
                language={section.codeLanguage || "yaml"}
                title={section.codeTitle}
                isWrapped
                hasCopyButton
                width="100%"
                size="sm"
              />
            ) : null}
            <PublicMedia media={section.media} />
          </VStack>
        </Section>
      );
  }
}
