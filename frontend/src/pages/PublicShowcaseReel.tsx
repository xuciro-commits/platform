import { ArrowRightIcon, CubeIcon } from "@heroicons/react/24/outline";
import { Badge } from "@astryxdesign/core/Badge";
import { Card } from "@astryxdesign/core/Card";
import { Carousel } from "@astryxdesign/core/Carousel";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import * as stylex from "@stylexjs/stylex";
import type { PublicPortalSectionItem, PublicPortalSectionView } from "../host";
import { t, useLocale } from "../i18n";
import { useIsDark } from "../shell/appearance";
import { iconOf } from "./icons";
import { PublicMedia, type PublicMediaAspect, type PublicMediaFit, resolveMediaUrl } from "./PublicMedia";

const styles = stylex.create({
  slideMotion: {
    width: "min(86vw, 34.5rem)",
    flexShrink: 0,
    minWidth: 0,
    alignSelf: "stretch",
  },
  slideAnatomy: {
    width: "min(84vw, 31rem)",
    flexShrink: 0,
    minWidth: 0,
    alignSelf: "stretch",
  },
  slideCompactScene: {
    width: "min(78vw, 24rem)",
    flexShrink: 0,
    minWidth: 0,
    alignSelf: "stretch",
  },
  cardFill: {
    height: "100%",
    justifyContent: "space-between",
  },
  bentoDesktop: {
    display: "grid",
    gridTemplateColumns: "repeat(12, minmax(0, 1fr))",
    width: "100%",
    alignItems: "stretch",
  },
  bentoMobile: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 1fr)",
    width: "100%",
  },
  span7: { gridColumn: "span 7", minWidth: 0, display: "flex" },
  span5: { gridColumn: "span 5", minWidth: 0, display: "flex" },
  span6: { gridColumn: "span 6", minWidth: 0, display: "flex" },
  span4: { gridColumn: "span 4", minWidth: 0, display: "flex" },
  splitCard: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 0.92fr) minmax(0, 1.15fr)",
    width: "100%",
    height: "100%",
    alignItems: "center",
  },
  full: { width: "100%", minWidth: 0 },
});

function pickSlideSpec(src: string, track?: string): { kind: "motion" | "anatomy" | "compact"; aspect: PublicMediaAspect; fit: PublicMediaFit } {
  if (src.includes("/motions/")) return { kind: "motion", aspect: "16:10", fit: "cover" };
  if (track === "anatomy" || src.includes("/anatomy/")) return { kind: "anatomy", aspect: "16:9", fit: "contain" };
  return { kind: "compact", aspect: "4:3", fit: "cover" };
}

export function PublicSpotlightReel({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const isDark = useIsDark();
  const locale = useLocale();
  if (!items.length) return null;

  return (
    <Carousel
      gap={4}
      hasSnap
      hasButtons
      hasEdgeFade={false}
      aria-label={section.title || t("Capability showcase")}
    >
      {items.map((item, idx) => {
        const src = resolveMediaUrl(item.media, isDark, locale);
        const spec = pickSlideSpec(src, item.media?.track);
        const slideStyle =
          spec.kind === "motion"
            ? styles.slideMotion
            : spec.kind === "anatomy"
              ? styles.slideAnatomy
              : styles.slideCompactScene;

        return (
          <VStack key={item.id ?? String(idx)} xstyle={slideStyle}>
            <Card padding={4} width="100%" xstyle={styles.cardFill}>
              <VStack gap={3} width="100%" xstyle={styles.cardFill}>
                <VStack gap={3} width="100%">
                  <HStack gap={2} vAlign="center" wrap="wrap">
                    {item.badge && <Badge variant="neutral" label={item.badge} />}
                    <StackItem size="fill" />
                    {item.value && (
                      <HStack gap={1.5} vAlign="center">
                        <StatusDot variant={spec.kind === "motion" ? "success" : "accent"} label={item.value} />
                        <Text type="supporting" weight="medium" color="secondary">{item.value}</Text>
                      </HStack>
                    )}
                  </HStack>
                  <PublicMedia
                    media={item.media}
                    hideCaption
                    aspect={spec.aspect}
                    fit={spec.fit}
                    windowChrome={spec.kind === "motion" ? "always" : "never"}
                    windowLabel={item.col2 || item.title}
                  />
                </VStack>
                <VStack gap={1.5} width="100%">
                  {item.href ? (
                    <Link href={item.href} isStandalone>
                      <HStack gap={1.5} vAlign="center">
                        <Heading level={3}>{item.title}</Heading>
                        <Icon icon={ArrowRightIcon} size="sm" />
                      </HStack>
                    </Link>
                  ) : (
                    <Heading level={3}>{item.title}</Heading>
                  )}
                  {item.description && (
                    <Text type="body" color="secondary" textWrap="pretty">
                      {item.description}
                    </Text>
                  )}
                  {item.col3 && (
                    <Text type="supporting" weight="medium" color="secondary">
                      {item.col3}
                    </Text>
                  )}
                </VStack>
              </VStack>
            </Card>
          </VStack>
        );
      })}
    </Carousel>
  );
}

function bentoSpanStyle(index: number, total: number, narrow: boolean) {
  if (narrow) return styles.full;
  if (total === 6) {
    const pattern = [styles.span7, styles.span5, styles.span5, styles.span7, styles.span6, styles.span6];
    return pattern[index % pattern.length];
  }
  const pattern = [styles.span7, styles.span5, styles.span5, styles.span7, styles.span4, styles.span4, styles.span4];
  return pattern[index % pattern.length];
}

export function PublicBentoSuites({ items }: { items: PublicPortalSectionItem[] }) {
  const narrow = useMediaQuery("(max-width: 920px)");
  const isDark = useIsDark();
  const locale = useLocale();
  if (!items.length) return null;

  return (
    <VStack gap={4} xstyle={narrow ? styles.bentoMobile : styles.bentoDesktop}>
      {items.map((item, idx) => {
        const spanStyle = bentoSpanStyle(idx, items.length, narrow);
        const src = resolveMediaUrl(item.media, isDark, locale);
        const isPkgCover = src.includes("/packages/");
        const isAnatomy = item.media?.track === "anatomy" || src.includes("/anatomy/");
        const wideLead = !narrow && (idx === 0 || idx === 3) && Boolean(item.media);
        const aspect: PublicMediaAspect = isAnatomy ? "16:9" : wideLead ? "16:10" : isPkgCover ? "21:9" : "16:9";
        const fit: PublicMediaFit = isAnatomy || isPkgCover ? "contain" : "auto";

        return (
          <VStack key={item.id ?? String(idx)} xstyle={spanStyle}>
            <Card padding={5} width="100%" xstyle={styles.cardFill}>
              <VStack gap={4} xstyle={wideLead ? styles.splitCard : [styles.full, styles.cardFill]}>
                <VStack gap={2} xstyle={styles.full}>
                  <HStack gap={2} vAlign="center" wrap="wrap">
                    <Icon icon={iconOf(item.sourceRef, CubeIcon)} size="sm" />
                    {item.badge && <Badge variant="neutral" label={item.badge} />}
                    {item.value && <Text type="supporting" weight="semibold" color="secondary">{item.value}</Text>}
                  </HStack>
                  {item.href ? (
                    <Link href={item.href} isStandalone>
                      <HStack gap={1.5} vAlign="center">
                        <Heading level={3} weight="semibold">
                          {item.title}
                        </Heading>
                        <Icon icon={ArrowRightIcon} size="sm" />
                      </HStack>
                    </Link>
                  ) : (
                    <Heading level={3} weight="semibold">
                      {item.title}
                    </Heading>
                  )}
                  {item.description && (
                    <Text type="body" color="secondary" textWrap="pretty">
                      {item.description}
                    </Text>
                  )}
                  {item.col2 && (
                    <Text type="supporting" weight="medium" color="secondary">
                      {item.col2}
                    </Text>
                  )}
                </VStack>
                {item.media && (
                  <VStack xstyle={styles.full}>
                    <PublicMedia
                      media={item.media}
                      hideCaption
                      aspect={aspect}
                      fit={fit}
                      windowChrome={src.includes("/motions/") ? "always" : "never"}
                      windowLabel={item.badge || item.title}
                    />
                  </VStack>
                )}
              </VStack>
            </Card>
          </VStack>
        );
      })}
    </VStack>
  );
}
