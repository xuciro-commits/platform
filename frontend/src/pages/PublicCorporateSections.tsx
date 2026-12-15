import { ArrowRightIcon, CheckCircleIcon, CubeIcon } from "@heroicons/react/24/outline";
import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Divider } from "@astryxdesign/core/Divider";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Markdown } from "@astryxdesign/core/Markdown";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useId, useState } from "react";
import { type PublicPortalSectionView, submitPublicInquiry } from "../host";
import { t, useLocale } from "../i18n";
import { iconOf } from "./icons";
import { PublicMedia } from "./PublicMedia";

const styles = stylex.create({
  full: { width: "100%", minWidth: 0 },
  stepBadge: {
    width: 32,
    height: 32,
    borderRadius: radiusVars["--radius-full"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border-emphasized"],
    backgroundColor: colorVars["--color-background-muted"],
    flexShrink: 0,
  },
  readoutTile: {
    borderRadius: radiusVars["--radius-element"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  caseSplit: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 1.15fr) minmax(0, 0.95fr)",
    width: "100%",
    alignItems: "start",
  },
});

function splitList(raw?: string): string[] {
  if (!raw) return [];
  return raw
    .split(/·|；|;|\n/)
    .map((entry) => entry.trim())
    .filter(Boolean);
}

export function PublicProcessBlueprint({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const narrow = useMediaQuery("(max-width: 880px)");
  if (!items.length) return null;

  return (
    <Grid columns={narrow ? 1 : 2} gap={5} width="100%">
      {items.map((item, idx) => {
        const deliverables = splitList(item.col2);
        const stepCode = String(idx + 1).padStart(2, "0");
        const gateText = item.col3 || item.verifiedBy;
        return (
          <Card key={item.id ?? String(idx)} padding={5} width="100%">
            <VStack gap={3} xstyle={styles.full}>
              <HStack gap={2} vAlign="center" wrap="wrap">
                <VStack vAlign="center" hAlign="center" xstyle={styles.stepBadge}>
                  <Text type="supporting" weight="bold" hasTabularNumbers>
                    {stepCode}
                  </Text>
                </VStack>
                {item.badge ? <Badge variant="neutral" label={item.badge} /> : null}
                <StackItem size="fill" />
                {item.value ? <Text type="supporting" weight="semibold">{item.value}</Text> : null}
              </HStack>

              <Heading level={3} type="display-3" weight="semibold">
                {item.title}
              </Heading>

              {item.description ? (
                <Text type="body" color="secondary" textWrap="pretty">
                  {item.description}
                </Text>
              ) : null}

              {deliverables.length > 0 ? (
                <VStack gap={1.5} width="100%">
                  <Divider />
                  <Text type="supporting" weight="semibold" color="secondary">
                    {t("Delivered scope & artifacts")}
                  </Text>
                  {deliverables.map((point, pIdx) => (
                    <HStack key={pIdx} gap={2} vAlign="start">
                      <Icon icon={CheckCircleIcon} size="sm" />
                      <Text type="body" textWrap="pretty">{point}</Text>
                    </HStack>
                  ))}
                </VStack>
              ) : null}

              {gateText ? (
                <VStack gap={1.5} width="100%">
                  <Divider />
                  <HStack gap={1.5} vAlign="center">
                    <StatusDot variant="success" label={t("Acceptance gate")} />
                    <Text type="supporting" color="secondary">
                      {`${t("Acceptance gate")}: ${gateText}`}
                    </Text>
                  </HStack>
                </VStack>
              ) : null}
            </VStack>
          </Card>
        );
      })}
    </Grid>
  );
}

export function PublicCaseStudyShowcase({
  section,
  preview = false,
}: {
  section: PublicPortalSectionView;
  preview?: boolean;
}) {
  const items = section.items ?? [];
  const panelId = useId();
  const [selected, setSelected] = useState("0");
  const narrow = useMediaQuery("(max-width: 920px)");
  if (!items.length) return null;

  const activeIndex = Math.min(Number(selected) || 0, items.length - 1);
  const current = items[activeIndex] ?? items[0];
  const modules = splitList(current.col2);
  const outcomes = splitList(current.col3);

  return (
    <Card padding={narrow ? 4 : 6} width="100%">
      <VStack gap={5} xstyle={styles.full}>
        <TabList value={String(activeIndex)} onChange={setSelected} role="tablist" hasDivider>
          {items.map((item, idx) => (
            <Tab
              key={item.id ?? String(idx)}
              id={`${panelId}-${idx}`}
              value={String(idx)}
              label={item.badge || item.title}
              panelId={panelId}
            />
          ))}
        </TabList>

        <VStack
          gap={6}
          id={panelId}
          role="tabpanel"
          aria-labelledby={`${panelId}-${activeIndex}`}
          xstyle={narrow ? styles.full : styles.caseSplit}
        >
          <VStack gap={4} xstyle={styles.full}>
            <HStack gap={2} vAlign="center" wrap="wrap">
              <Icon icon={iconOf(current.sourceRef, CubeIcon)} size="sm" />
              {current.badge ? <Badge variant="neutral" label={current.badge} /> : null}
              {current.verifiedBy ? (
                <HStack gap={1.5} vAlign="center">
                  <StatusDot variant="success" label={current.verifiedBy} />
                  <Text type="supporting" color="secondary">{current.verifiedBy}</Text>
                </HStack>
              ) : null}
            </HStack>

            <Heading level={3} type="display-3" weight="semibold">
              {current.title}
            </Heading>

            {current.description ? (
              <Markdown contentWidth="100%">{current.description}</Markdown>
            ) : null}

            {modules.length > 0 ? (
              <VStack gap={2} width="100%">
                <Text type="supporting" weight="semibold" color="secondary">
                  {t("Deployed modules & contracts")}
                </Text>
                <HStack gap={1.5} vAlign="center" wrap="wrap">
                  {modules.map((mod, mIdx) => (
                    <Badge key={mIdx} variant="neutral" label={mod} />
                  ))}
                </HStack>
              </VStack>
            ) : null}

            {current.href ? (
              <HStack paddingBlockStart={1}>
                <Button
                  label={t("Explore details")}
                  variant="secondary"
                  size="sm"
                  href={preview ? undefined : current.href}
                  endContent={<Icon icon={ArrowRightIcon} size="sm" color="inherit" />}
                />
              </HStack>
            ) : null}
          </VStack>

          <VStack gap={4} xstyle={styles.full}>
            {current.media ? (
              <PublicMedia
                media={current.media}
                hideCaption
                fit={current.media.track === "anatomy" ? "contain" : "auto"}
              />
            ) : null}

            {current.value ? (
              <VStack gap={1} padding={4} xstyle={styles.readoutTile}>
                <Text type="supporting" color="secondary">{t("Verified outcome")}</Text>
                <Text type="large" weight="semibold">{current.value}</Text>
              </VStack>
            ) : null}

            {outcomes.length > 0 ? (
              <VStack gap={2} padding={4} xstyle={styles.readoutTile}>
                <Text type="supporting" weight="semibold" color="secondary">
                  {t("Verified outcomes")}
                </Text>
                {outcomes.map((point, oIdx) => (
                  <HStack key={oIdx} gap={2} vAlign="start">
                    <Icon icon={CheckCircleIcon} size="sm" />
                    <Text type="body" textWrap="pretty">{point}</Text>
                  </HStack>
                ))}
              </VStack>
            ) : null}
          </VStack>
        </VStack>
      </VStack>
    </Card>
  );
}

export function PublicContactHub({
  section,
  pageSlug,
  preview = false,
}: {
  section: PublicPortalSectionView;
  pageSlug: string;
  preview?: boolean;
}) {
  const locale = useLocale();
  const narrow = useMediaQuery("(max-width: 900px)");
  const items = section.items ?? [];

  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [phone, setPhone] = useState("");
  const [company, setCompany] = useState("");
  const [role, setRole] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [receiptId, setReceiptId] = useState("");
  const [error, setError] = useState("");

  const handleSubmit = () => {
    if (preview) return;
    if (!name.trim() || !email.trim()) {
      setError(t("Please enter your name and work email."));
      return;
    }
    setBusy(true);
    setError("");
    void submitPublicInquiry(
      {
        pageSlug,
        name: name.trim(),
        email: email.trim(),
        phone: phone.trim() || undefined,
        company: company.trim() || undefined,
        role: role.trim() || undefined,
        message: message.trim() || undefined,
        source: "portal",
      },
      crypto.randomUUID(),
      locale,
    )
      .then((res) => setReceiptId(res.id || "OK"))
      .catch((err: unknown) =>
        setError(err instanceof Error ? err.message : t("Unable to submit inquiry right now.")),
      )
      .finally(() => setBusy(false));
  };

  return (
    <Grid columns={narrow ? 1 : 2} gap={6} width="100%">
      <VStack gap={4} xstyle={styles.full}>
        {items.map((item, idx) => (
          <Card key={item.id ?? String(idx)} padding={4} width="100%">
            <VStack gap={2} width="100%">
              <HStack gap={2} vAlign="center" wrap="wrap">
                <Icon icon={iconOf(item.sourceRef, CubeIcon)} size="sm" />
                {item.badge ? <Badge variant="neutral" label={item.badge} /> : null}
                <StackItem size="fill" />
                {item.value ? <Text type="supporting" weight="semibold">{item.value}</Text> : null}
              </HStack>
              <Heading level={3}>{item.title}</Heading>
              {item.description ? (
                <Text type="body" color="secondary" textWrap="pretty">{item.description}</Text>
              ) : null}
              {item.col2 ? (
                <Text type="supporting" color="secondary">{item.col2}</Text>
              ) : null}
            </VStack>
          </Card>
        ))}
      </VStack>

      <Card padding={narrow ? 4 : 6} width="100%">
        {receiptId ? (
          <Banner
            status="success"
            title={t("Inquiry received")}
            description={`${t("Thank you. Our team will follow up shortly.")} (${receiptId})`}
          />
        ) : (
          <VStack gap={4} width="100%">
            <Heading level={3}>{t("Request a demo or talk to us")}</Heading>
            {error ? <Banner status="error" title={error} /> : null}
            <Grid columns={narrow ? 1 : 2} gap={3}>
              <TextInput label={t("Your name")} value={name} onChange={setName} placeholder={t("Your name")} />
              <TextInput label={t("Work email")} value={email} onChange={setEmail} placeholder={t("Work email")} />
            </Grid>
            <Grid columns={narrow ? 1 : 2} gap={3}>
              <TextInput
                label={t("Company or team")}
                value={company}
                onChange={setCompany}
                placeholder={t("Company or team")}
              />
              <TextInput
                label={t("Role or department (optional)")}
                value={role}
                onChange={setRole}
                placeholder={t("Role or department (optional)")}
              />
            </Grid>
            <TextInput
              label={t("Phone or WeChat (optional)")}
              value={phone}
              onChange={setPhone}
              placeholder={t("Phone or WeChat (optional)")}
            />
            <TextArea
              label={t("Inquiry topic or requirements")}
              value={message}
              onChange={setMessage}
              placeholder={t("How can we help?")}
              rows={4}
            />
            <HStack gap={2} vAlign="center">
              <Button
                label={busy ? t("Submitting...") : t("Submit inquiry")}
                variant="primary"
                isDisabled={busy || preview}
                onClick={handleSubmit}
              />
            </HStack>
          </VStack>
        )}
      </Card>
    </Grid>
  );
}
