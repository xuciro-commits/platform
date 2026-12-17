import { Divider } from "@astryxdesign/core/Divider";
import { Button } from "@astryxdesign/core/Button";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Text } from "@astryxdesign/core/Text";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { ArrowsPointingOutIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { lazy, Suspense, type ReactNode, useEffect, useId, useRef, useState } from "react";
import type { PublicPortalSectionView } from "../host";
import { t, useLocale } from "../i18n";
import { useHash } from "../router";
import { useIsDark } from "../shell/appearance";
import { PublicMedia, resolveMediaUrl } from "./PublicMedia";
import { PublicSmartViewFilm } from "./PublicSmartViewFilm";

const Lightbox = lazy(() => import("@astryxdesign/core/Lightbox").then(module => ({ default: module.Lightbox })));
const relationshipAsset = "AST-SMART-VIEW-RELATIONSHIPS";

const styles = stylex.create({
  section: { minWidth: 0 },
  title: { letterSpacing: "-.034em", whiteSpace: "pre-line", lineHeight: 1.12 },
  introSplit: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 1.08fr) minmax(0, .8fr)",
    alignItems: "center",
  },
  introText: { maxWidth: "52ch", lineHeight: 1.65 },
  exhibit: {
    backgroundColor: colorVars["--color-background-surface"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    minWidth: 0,
  },
  stageSplit: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 2.65fr) minmax(0, 1fr)",
    alignItems: "center",
  },
  figure: { margin: 0, minWidth: 0 },
  printField: { width: "100%", aspectRatio: "16 / 9" },
  feature: { minWidth: 0 },
  quote: {
    margin: 0,
    borderBlockStartStyle: "solid",
    borderBlockStartWidth: borderVars["--border-width"],
    borderBlockStartColor: colorVars["--color-border-emphasized"],
  },
  takeaway: {
    borderBlockEndWidth: borderVars["--border-width"],
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
  },
});

export function PublicViewStories({ section, actions, preview }: {
  section: PublicPortalSectionView;
  actions?: ReactNode;
  preview: boolean;
}) {
  const [active, setActive] = useState("0");
  const [zoom, setZoom] = useState(false);
  const compact = useMediaQuery("(max-width: 900px)");
  const locale = useLocale();
  const dark = useIsDark();
  const hash = useHash();
  const root = useRef<HTMLElement>(null);
  const uid = useId();
  const anchor = preview ? uid : section.id;
  const items = section.items ?? [];
  const filmIndex = items.findIndex(item => item.media?.assetId === relationshipAsset);
  const filmAnchor = hash === "#" + anchor + "-relationships" && filmIndex >= 0;
  const index = items[Number(active)] ? Number(active) : 0;
  const story = items[index];
  const panel = uid + "-story";
  const src = resolveMediaUrl(story?.media, dark, locale);

  useEffect(() => {
    if (preview || (!filmAnchor && hash !== "#" + anchor)) return;
    if (filmAnchor) setActive(String(filmIndex));
    root.current?.scrollIntoView({ block: "start" });
  }, [anchor, filmAnchor, filmIndex, hash, preview]);

  if (!story) return null;
  const viewStill = <Button size={compact ? "md" : "sm"} variant="ghost"
    endContent={<Icon icon={ArrowsPointingOutIcon} size="sm" />}
    label={t("Enlarge product capture")} onClick={() => setZoom(true)} />;
  return (
    <VStack as="section" id={anchor} ref={root} aria-labelledby={uid + "-title"} gap={compact ? 5 : 6}
      paddingBlock={compact ? 3 : 6} xstyle={styles.section}>
      <Divider />
      <VStack gap={compact ? 2 : 8} xstyle={!compact && styles.introSplit}>
        <Heading id={uid + "-title"} level={2} type={compact ? "display-3" : "display-1"} weight="semibold" xstyle={styles.title}>
          {section.title}
        </Heading>
        {section.body && <Text type="large" color="secondary" xstyle={styles.introText}>{section.body}</Text>}
      </VStack>

      <VStack width="100%" gap={3}>
        <TabList value={String(index)} onChange={setActive} layout={compact ? "hug" : "fill"} size={compact ? "sm" : "md"}
          role="tablist" aria-label={t("Smart view examples")} hasDivider>
          {items.map((item, i) => (
            <Tab key={item.id ?? i} id={uid + "-case-" + i} value={String(i)} label={item.badge || item.title} panelId={panel} />
          ))}
        </TabList>
        <VStack role="tabpanel" id={panel} aria-labelledby={uid + "-case-" + index} tabIndex={0}
          gap={compact ? 4 : 6} padding={compact ? 3 : 5} xstyle={[styles.exhibit, !compact && styles.stageSplit]}>
          {src && (index === filmIndex ? <PublicSmartViewFilm viewStill={viewStill} /> : (
            <VStack as="figure" gap={1} xstyle={styles.figure}>
              <VStack vAlign="center" xstyle={styles.printField}>
                <PublicMedia media={story.media} aspect={story.sourceRef === "wide-shot" ? "8:3" : "16:9"}
                  fit="contain" windowChrome="never" hideCaption />
              </VStack>
              <HStack as="figcaption" gap={2} vAlign="center" hAlign="between" width="100%">
                <Text type="supporting" color="secondary">{story.media?.caption || t("Product capture with demo data")}</Text>
                {viewStill}
              </HStack>
            </VStack>
          ))}
          <VStack gap={3} paddingInline={compact ? 1 : 2} paddingBlockEnd={compact ? 1 : 0} xstyle={styles.feature}>
            <Heading level={3} type={compact ? undefined : "display-3"} weight="semibold" textWrap="balance">
              {story.title}
            </Heading>
            {story.description && <Text type="body" color="secondary" xstyle={styles.introText}>
              {story.description}
            </Text>}
            {story.value && (
              <VStack as="blockquote" paddingBlockStart={3} xstyle={styles.quote}>
                <Text type="body" weight="medium">{story.value}</Text>
              </VStack>
            )}
          </VStack>
        </VStack>
      </VStack>
      {section.verifiedBy && (
        <VStack paddingBlockEnd={4} xstyle={styles.takeaway}>
          <Text type="body" weight="medium">{section.verifiedBy}</Text>
        </VStack>
      )}
      {actions}
      {zoom && src && <Suspense>
        <Lightbox isOpen onOpenChange={setZoom} hasZoom media={{
          src, alt: story.media?.alt || story.title, caption: story.media?.caption,
        }} />
      </Suspense>}
    </VStack>
  );
}
