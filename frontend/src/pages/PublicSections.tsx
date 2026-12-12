import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Collapsible } from "@astryxdesign/core/Collapsible";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { Markdown } from "@astryxdesign/core/Markdown";
import { Section } from "@astryxdesign/core/Section";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ArrowRightIcon, ArrowUpRightIcon } from "@heroicons/react/24/outline";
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
import { PublicLiveSandbox } from "./PublicLiveSandbox";
import { PublicMedia } from "./PublicMedia";

const styles = stylex.create({
  heroHead: {
    maxWidth: 820,
    width: "100%",
  },
  heroLead: {
    maxWidth: 680,
    width: "100%",
  },
  sectionHead: {
    maxWidth: 740,
    width: "100%",
  },
  cardRadius: {
    borderRadius: radiusVars["--radius-page"],
  },
  metricStrip: {
    width: "100%",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  featureCell: {
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
});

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
    <Card variant="default" padding={5} xstyle={styles.cardRadius}>
      <VStack gap={3}>
        <Heading level={3}>{t("Request a demo or talk to us")}</Heading>
        {error ? <Banner status="error" title={error} /> : null}
        <Grid columns={2} gap={3}>
          <TextInput label={t("Your name")} value={name} onChange={setName} placeholder={t("Your name")} />
          <TextInput label={t("Work email")} value={email} onChange={setEmail} placeholder={t("Work email")} />
        </Grid>
        <TextInput label={t("Company or team")} value={company} onChange={setCompany} placeholder={t("Company or team")} />
        <TextArea label={t("How can we help?")} value={message} onChange={setMessage} placeholder={t("How can we help?")} rows={3} />
        <HStack gap={2}>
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

function SectionHeading({ section, centered = false }: { section: PublicPortalSectionView; centered?: boolean }) {
  return (
    <VStack gap={2} hAlign={centered ? "center" : "start"} xstyle={styles.sectionHead}>
      {section.eyebrow ? <Badge variant="neutral" label={section.eyebrow} /> : null}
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
}: {
  section: PublicPortalSectionView;
  pageSlug: string;
}) {
  const items = section.items ?? [];

  switch (section.kind) {
    case "hero":
      return (
        <Section variant="transparent" padding={0}>
          <VStack gap={8} hAlign="center" width="100%">
            <VStack gap={3} hAlign="center" xstyle={styles.heroHead}>
              {section.eyebrow ? <Badge variant="neutral" label={section.eyebrow} /> : null}
              {section.title ? (
                <Heading level={1} type="display-2" justify="center" textWrap="balance">
                  {section.title}
                </Heading>
              ) : null}
              {section.body ? (
                <VStack xstyle={styles.heroLead}>
                  <Text type="body" color="secondary" justify="center" textWrap="balance">
                    {section.body}
                  </Text>
                </VStack>
              ) : null}
            </VStack>

            {section.ctaPrimaryLabel || section.ctaSecondaryLabel ? (
              <HStack gap={3} wrap="wrap" hAlign="center">
                {section.ctaPrimaryLabel ? (
                  <Button
                    label={section.ctaPrimaryLabel}
                    variant="primary"
                    size="lg"
                    href={section.ctaPrimaryHref || "/signup"}
                    endContent={<Icon icon={ArrowRightIcon} size="sm" color="inherit" />}
                  />
                ) : null}
                {section.ctaSecondaryLabel ? (
                  <Button
                    label={section.ctaSecondaryLabel}
                    variant="secondary"
                    size="lg"
                    href={section.ctaSecondaryHref || "/docs"}
                  />
                ) : null}
              </HStack>
            ) : null}

            {section.code && section.media ? (
              <Card variant="muted" padding={4} width="100%" xstyle={styles.cardRadius}>
                <Grid columns={2} gap={4} width="100%">
                  <PublicMedia media={section.media} ratio={16 / 9} />
                  <CodeBlock
                    code={section.code}
                    language={section.codeLanguage || "yaml"}
                    title={section.codeTitle}
                    isWrapped
                    hasCopyButton
                    width="100%"
                    size="sm"
                  />
                </Grid>
              </Card>
            ) : (
              <PublicMedia media={section.media} ratio={16 / 9} />
            )}

            {items.length > 0 ? (
              <VStack paddingBlock={5} xstyle={styles.metricStrip}>
                <Grid columns={Math.max(1, Math.min(4, items.length))} gap={6} width="100%">
                  {items.map((item, idx) => (
                    <VStack key={item.id ?? idx} gap={1}>
                      <Heading level={2}>{item.value || item.title}</Heading>
                      <Text type="body" weight="semibold">{item.value ? item.title : ""}</Text>
                      {item.description ? (
                        <Text type="supporting" color="secondary">{item.description}</Text>
                      ) : null}
                    </VStack>
                  ))}
                </Grid>
              </VStack>
            ) : null}
          </VStack>
        </Section>
      );

    case "feature_grid":
      return (
        <Section variant="transparent" padding={0}>
          <VStack gap={6} width="100%">
            <SectionHeading section={section} />
            <Grid columns={Math.max(1, Math.min(3, items.length || 3))} gap={6} width="100%">
              {items.map((item, idx) => (
                <VStack key={item.id ?? idx} gap={3} paddingBlockStart={4} xstyle={styles.featureCell}>
                  {item.badge ? (
                    <HStack gap={2} vAlign="center">
                      <Badge variant="neutral" label={item.badge} />
                      <StackItem size="fill" />
                      {item.value ? <Text type="supporting" weight="bold">{item.value}</Text> : null}
                    </HStack>
                  ) : null}
                  <Heading level={3}>{item.title}</Heading>
                  {item.description ? <Text type="body" color="secondary">{item.description}</Text> : null}
                  <PublicMedia media={item.media} ratio={16 / 10} />
                  {item.href ? (
                    <Link href={item.href} isStandalone>
                      <HStack gap={1} vAlign="center">
                        <Text type="supporting" weight="semibold">{t("Learn more")}</Text>
                        <Icon icon={ArrowUpRightIcon} size="sm" />
                      </HStack>
                    </Link>
                  ) : null}
                </VStack>
              ))}
            </Grid>
          </VStack>
        </Section>
      );

    case "comparison":
      return (
        <Section variant="transparent" padding={0}>
          <VStack gap={5} width="100%">
            <SectionHeading section={section} />
            <PublicComparisonMatrix section={section} />
          </VStack>
        </Section>
      );

    case "architecture":
    case "code_showcase":
      return (
        <Section variant="transparent" padding={0}>
          <VStack gap={5} width="100%">
            <SectionHeading section={section} />
            <PublicArchitectureTabs section={section} />
          </VStack>
        </Section>
      );

    case "agent_pulse":
      return (
        <Section variant="transparent" padding={0}>
          <VStack gap={5} width="100%">
            <SectionHeading section={section} />
            <PublicAgentPulse section={section} />
          </VStack>
        </Section>
      );

    case "live_sandbox":
      return (
        <Section variant="transparent" padding={0}>
          <VStack gap={5} width="100%">
            <SectionHeading section={section} />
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
          <VStack gap={6} hAlign="center" width="100%">
            <SectionHeading section={section} centered />
            <Grid columns={Math.max(1, Math.min(3, items.length || 3))} gap={4} width="100%">
              {items.map((item, idx) => (
                <Card
                  key={item.id ?? idx}
                  variant={idx === 1 ? "muted" : "default"}
                  padding={5}
                  height="100%"
                  xstyle={styles.cardRadius}
                >
                  <VStack gap={3} height="100%">
                    <HStack gap={2} vAlign="center" wrap="wrap">
                      <Heading level={3}>{item.title}</Heading>
                      {item.badge ? <Badge variant="neutral" label={item.badge} /> : null}
                    </HStack>
                    {item.value ? <Heading level={2}>{item.value}</Heading> : null}
                    {item.description ? <Text type="body" color="secondary">{item.description}</Text> : null}
                    {item.col2 ? <Text type="supporting" color="secondary">{item.col2}</Text> : null}
                    <StackItem size="fill" />
                    {item.href ? (
                      <Button
                        label={item.col3 || t("Get started")}
                        variant={idx === 1 ? "primary" : "secondary"}
                        href={item.href}
                      />
                    ) : null}
                  </VStack>
                </Card>
              ))}
            </Grid>
          </VStack>
        </Section>
      );

    case "faq":
      return (
        <Section variant="transparent" padding={0}>
          <VStack gap={4} width="100%">
            <SectionHeading section={section} />
            <VStack gap={3} width="100%">
              {items.map((item, idx) => (
                <Card key={item.id ?? idx} variant="default" padding={4} xstyle={styles.cardRadius}>
                  <Collapsible trigger={<Text type="body" weight="semibold">{item.title}</Text>}>
                    <VStack gap={2} paddingBlockStart={2}>
                      <Text type="body" color="secondary">{item.description || ""}</Text>
                    </VStack>
                  </Collapsible>
                </Card>
              ))}
            </VStack>
          </VStack>
        </Section>
      );

    case "testimonial":
      return (
        <Section variant="transparent" padding={0}>
          <VStack gap={5} width="100%">
            <SectionHeading section={section} />
            <Grid columns={Math.max(1, Math.min(3, items.length || 2))} gap={4} width="100%">
              {items.map((item, idx) => (
                <Card key={item.id ?? idx} variant="default" padding={5} height="100%" xstyle={styles.cardRadius}>
                  <VStack gap={3} height="100%">
                    {item.value ? (
                      <HStack gap={2} vAlign="center">
                        <Heading level={2}>{item.value}</Heading>
                        {item.badge ? <Badge variant="neutral" label={item.badge} /> : null}
                      </HStack>
                    ) : null}
                    <Text type="body">{item.description || item.title}</Text>
                    <StackItem size="fill" />
                    <VStack gap={0.5}>
                      <Text type="supporting" weight="semibold">{item.author || item.title}</Text>
                      {item.role ? <Text type="supporting" color="secondary">{item.role}</Text> : null}
                    </VStack>
                  </VStack>
                </Card>
              ))}
            </Grid>
          </VStack>
        </Section>
      );

    case "cta_band":
      return (
        <Section variant="transparent" padding={0}>
          <Card variant="muted" padding={6} xstyle={styles.cardRadius}>
            <Grid columns={2} gap={6} width="100%">
              <VStack gap={4}>
                <SectionHeading section={section} />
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
              <InquiryForm pageSlug={pageSlug} />
            </Grid>
          </Card>
        </Section>
      );

    default:
      return (
        <Section variant="transparent" padding={0}>
          <VStack gap={4} width="100%">
            <SectionHeading section={section} />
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
