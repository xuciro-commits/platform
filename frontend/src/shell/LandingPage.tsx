import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Grid } from "@astryxdesign/core/Grid";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ArrowRightIcon, CubeIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useSession } from "../host";
import { t, useLocale } from "../i18n";
import { useIsDark } from "./appearance";

const styles = stylex.create({
  rail: {
    maxWidth: 1200,
    width: "100%",
    marginInline: "auto",
    borderInlineStartWidth: borderVars["--border-width"],
    borderInlineStartStyle: "solid",
    borderInlineStartColor: colorVars["--color-border"],
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
  },
  masthead: {
    width: "100%",
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
  heroCopy: {
    maxWidth: 780,
    width: "100%",
  },
  heroSub: {
    maxWidth: 640,
    width: "100%",
  },
  stageFrame: (src: string) => ({
    width: "100%",
    aspectRatio: "16 / 9",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border-emphasized"],
    backgroundColor: colorVars["--color-background-muted"],
    backgroundImage: "url(" + JSON.stringify(src) + ")",
    backgroundSize: "cover",
    backgroundPosition: "center",
    backgroundRepeat: "no-repeat",
  }),
  pillarsWrap: {
    width: "100%",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartStyle: "solid",
    borderBlockStartColor: colorVars["--color-border"],
  },
  pillarCell: {
    borderInlineEndWidth: borderVars["--border-width"],
    borderInlineEndStyle: "solid",
    borderInlineEndColor: colorVars["--color-border"],
  },
});

export function LandingPage() {
  const session = useSession();
  const locale = useLocale();
  const isDark = useIsDark();
  const langKey = locale.startsWith("zh") ? "zh" : "en";
  const modeKey = isDark ? "dark" : "light";
  const heroSrc = `/media/portal/workspace-overview.${langKey}.${modeKey}.svg`;

  const pillars = [
    {
      index: "01",
      title: t("One unified business model"),
      detail: t("Configure fields, permissions, and workflows once—lists, boards, PDFs, and AI tools stay in sync."),
    },
    {
      index: "02",
      title: t("Unified field-level security"),
      detail: t("Sensitive pricing and margin rules apply identically across pages, exports, A4 documents, and AI."),
    },
    {
      index: "03",
      title: t("Human-approved AI collaboration"),
      detail: t("Assistants draft updates within authorized roles while critical changes pause for Inbox sign-off."),
    },
  ];

  return (
    <Layout
      content={
        <LayoutContent padding={0}>
          <HStack paddingInline={6} width="100%">
            <VStack xstyle={styles.rail}>
              <HStack paddingBlock={4} paddingInline={6} vAlign="center" xstyle={styles.masthead}>
                <HStack gap={2} vAlign="center">
                  <Icon icon={CubeIcon} />
                  <Text type="body" weight="bold">{t("Platform")}</Text>
                </HStack>
                <StackItem size="fill" />
                {session ? (
                  <Button label={t("Open workspace")} variant="primary" size="sm" href="/home/overview" />
                ) : (
                  <HStack gap={3} vAlign="center">
                    <Link href="/sign-in" isStandalone>{t("Sign in")}</Link>
                    <Button label={t("Get started")} variant="primary" size="sm" href="/signup" />
                  </HStack>
                )}
              </HStack>

              <VStack paddingBlock={10} paddingInline={8} gap={8} hAlign="center" width="100%">
                <VStack gap={4} hAlign="center" xstyle={styles.heroCopy}>
                  <HStack gap={2} vAlign="center">
                    <StatusDot variant="success" label={t("Unified workspace")} />
                    <Text type="supporting" weight="semibold" color="secondary">
                      {t("Enterprise Business & AI Workspace")}
                    </Text>
                  </HStack>
                  <Heading level={1} type="display-1" justify="center" textWrap="balance">
                    {t("Declare business objects, get a working workspace")}
                  </Heading>
                  <VStack xstyle={styles.heroSub}>
                    <Text type="body" color="secondary" justify="center" textWrap="balance">
                      {t("Model records, actions and roles once. Lists, boards, record pages and audit trails are generated from types, and declarative packages install in minutes.")}
                    </Text>
                  </VStack>
                </VStack>

                <HStack gap={3} wrap="wrap" hAlign="center">
                  <Button
                    label={t("Get started")}
                    variant="primary"
                    size="lg"
                    href="/signup"
                    endContent={<Icon icon={ArrowRightIcon} size="sm" color="inherit" />}
                  />
                  <Button label={t("Sign in")} variant="secondary" size="lg" href="/sign-in" />
                </HStack>

                <Card
                  variant="transparent"
                  padding={0}
                  role="img"
                  aria-label={t("Platform commercial workspace preview")}
                  xstyle={styles.stageFrame(heroSrc)}
                />
              </VStack>

              <VStack xstyle={styles.pillarsWrap}>
                <Grid columns={3} gap={0} width="100%">
                  {pillars.map((pillar, idx) => (
                    <VStack
                      key={pillar.index}
                      padding={6}
                      gap={2}
                      xstyle={idx < pillars.length - 1 ? styles.pillarCell : undefined}
                    >
                      <Text type="supporting" color="secondary" hasTabularNumbers>{pillar.index}</Text>
                      <Heading level={3}>{pillar.title}</Heading>
                      <Text type="supporting" color="secondary">{pillar.detail}</Text>
                    </VStack>
                  ))}
                </Grid>
              </VStack>
            </VStack>
          </HStack>
        </LayoutContent>
      }
    />
  );
}
