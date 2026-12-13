import { ArrowRightIcon, CubeIcon } from "@heroicons/react/24/outline";
import { Icon } from "@astryxdesign/core/Icon";
import { Link } from "@astryxdesign/core/Link";
import { Markdown } from "@astryxdesign/core/Markdown";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Collapsible } from "@astryxdesign/core/Collapsible";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type PublicPortalSectionItem, type PublicPortalSectionView, submitPublicInquiry } from "../host";
import { t, useLocale } from "../i18n";
import { iconOf } from "./icons";
import { kindLabel } from "./PackageCard";
import { PublicLiveSandbox } from "./PublicLiveSandbox";
import { PublicMedia } from "./PublicMedia";

const styles = stylex.create({
  wordmark: {
    color: "var(--color-brand)",
    fontSize: "clamp(calc(var(--font-size-4xl) * 1.7), 9vw, calc(var(--text-display-1-size) * 3))",
    lineHeight: 1,
    letterSpacing: "-0.065em",
  },
  buttons: { width: "100%", maxWidth: "45ch", marginInline: "auto" },
  artwork: { maxWidth: "44ch", width: "100%" },
  title: { maxWidth: "26ch" },
  lead: { maxWidth: "60ch" },
  block: { width: "100%", minWidth: 0 },
  grid: {
    display: "grid",
    gridTemplateColumns: "repeat(auto-fit, minmax(min(100%, 18rem), 1fr))",
    width: "100%",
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
      </HStack>
    </VStack>
  );
}

function Features({ items, catalog }: { items: PublicPortalSectionItem[]; catalog: boolean }) {
  const [filter, setFilter] = useState("");
  const query = filter.trim().toLowerCase();
  const visible = items.filter(item => !query || [item.title, item.description, item.href, item.badge && kindLabel(item.badge)]
    .some(value => value?.toLowerCase().includes(query)));
  return (
    <VStack gap={6} width="100%">
      {catalog && <TextInput label={t("Search packages")} isLabelHidden placeholder={t("Search packages")} value={filter} onChange={setFilter} />}
      {!visible.length && query && <Text type="body" color="secondary">{t("No matching results")}</Text>}
      <VStack gap={8} xstyle={styles.grid}>
        {visible.map(item => (
          <VStack key={item.id} gap={3} xstyle={styles.block}>
            <PublicMedia media={item.media} />
            <HStack gap={2} vAlign="center">
              <Icon icon={iconOf(item.sourceRef, CubeIcon)} />
              {catalog && item.badge && <Text type="supporting">{kindLabel(item.badge)}</Text>}
              {item.value && <Text type="supporting">{catalog ? "v" : ""}{item.value}</Text>}
            </HStack>
            {item.href ? (
              <Link href={item.href} isStandalone>
                <HStack gap={2} vAlign="center">
                  <Heading level={3}>{item.title}</Heading>
                  <Icon icon={ArrowRightIcon} size="sm" />
                </HStack>
              </Link>
            ) : <Heading level={3}>{item.title}</Heading>}
            {item.description && <Text type="body" color="secondary" textWrap="pretty">{item.description}</Text>}
            {item.code && <CodeBlock code={item.code} language={item.language} isWrapped />}
            {item.col2 && <Text type="body">{item.col2}</Text>}
            {item.col3 && <Text type="body">{item.col3}</Text>}
            {item.author && <Text type="supporting">{item.author} {item.role}</Text>}
          </VStack>
        ))}
      </VStack>
    </VStack>
  );
}

export function PublicSectionBlock({ section, pageSlug, brand, preview = false }: {
  section: PublicPortalSectionView;
  pageSlug: string;
  brand?: string;
  preview?: boolean;
}) {
  const small = useMediaQuery("(max-width: 760px)");
  const { kind, title, eyebrow, body, items = [], media, code } = section;
  const actions = (section.ctaPrimaryLabel || section.ctaSecondaryLabel) && (
    <Grid columns={section.ctaPrimaryLabel && section.ctaSecondaryLabel ? 2 : 1} gap={3} xstyle={styles.buttons}>
      {section.ctaPrimaryLabel && <Button label={section.ctaPrimaryLabel} variant="primary" size="lg"
        href={preview ? undefined : section.ctaPrimaryHref} endContent={<Icon icon={ArrowRightIcon} size="sm" color="inherit" />} />}
      {section.ctaSecondaryLabel && <Button label={section.ctaSecondaryLabel} variant="secondary" size="lg" href={preview ? undefined : section.ctaSecondaryHref} />}
    </Grid>
  );
  if (kind === "hero") return (
    <VStack gap={10} hAlign="center" paddingBlock={small ? 4 : 8} xstyle={styles.block}>
      <VStack gap={6} hAlign="center">
        {brand && <Text type="display-1" weight="bold" justify="center" xstyle={styles.wordmark}>{brand}</Text>}
        <VStack gap={3} hAlign="center">
          {eyebrow && <Text type="body" color="secondary">{eyebrow}</Text>}
          <Heading level={1} type={small ? "display-3" : "display-1"} weight={brand ? "medium" : "semibold"} justify="center" textWrap="balance" xstyle={styles.title}>{title}</Heading>
          {body && <Text type="large" color="secondary" justify="center" textWrap="balance" xstyle={styles.lead}>{body}</Text>}
        </VStack>
        {actions}
      </VStack>
      {media && <VStack xstyle={media.track === "photo" ? styles.artwork : styles.block}>
        <PublicMedia media={media} hideCaption />
      </VStack>}
    </VStack>
  );

  const heading = (
    <VStack gap={3} xstyle={styles.lead}>
      {eyebrow && <Text type="supporting">{eyebrow}</Text>}
      {title && <Heading level={2} type="display-3" weight="semibold" textWrap="balance">{title}</Heading>}
      {body && (kind === "markdown" ? <Markdown>{body}</Markdown> : <Text type="large" color="secondary">{body}</Text>)}
    </VStack>
  );
  if (kind === "cta_band") return (
    <Grid columns={small ? 1 : 2} gap={8} width="100%">
      <VStack gap={6} hAlign="start">{heading}{actions}</VStack>
      {preview ? <Heading level={3}>{t("Request a demo or talk to us")}</Heading> : <InquiryForm pageSlug={pageSlug} />}
    </Grid>
  );
  return (
    <VStack gap={6} paddingBlock={4} xstyle={kind === "markdown" ? styles.lead : styles.block}>
      {heading}
      <PublicMedia media={media} />
      {kind === "live_sandbox" ? <PublicLiveSandbox section={section} /> : (
        <>
          {code && <CodeBlock code={code} language={section.codeLanguage} title={section.codeTitle} isWrapped hasCopyButton />}
          {kind === "faq" ? items.map(item => (
            <Collapsible key={item.id} trigger={<Text type="large" weight="medium">{item.title}</Text>}>
              <VStack paddingBlock={3}><Text type="body" color="secondary">{item.description}</Text></VStack>
            </Collapsible>
          )) : items.length > 0 && <Features items={items} catalog={kind === "catalog"} />}
          {actions}
        </>
      )}
    </VStack>
  );
}
