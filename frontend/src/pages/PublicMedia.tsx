import { Card } from "@astryxdesign/core/Card";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars, shadowVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import type { PublicPortalMediaRef } from "../host";
import { t, useLocale } from "../i18n";
import { useIsDark } from "../shell/appearance";

export type PublicMediaAspect = "auto" | "21:9" | "16:9" | "16:10" | "4:3" | "1:1";
export type PublicMediaFit = "auto" | "cover" | "contain";

const styles = stylex.create({
  framed: {
    width: "100%",
    overflow: "hidden",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  elevatedWindow: {
    width: "100%",
    overflow: "hidden",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"],
    boxShadow: shadowVars["--shadow-low"],
  },
  windowBar: {
    borderBottomWidth: borderVars["--border-width"],
    borderBottomStyle: "solid",
    borderBottomColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  dot: {
    width: 9,
    height: 9,
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-border"],
  },
  noShrink: {
    flexShrink: 0,
    whiteSpace: "nowrap",
  },
  titleSlot: {
    minWidth: 0,
    overflow: "hidden",
  },
  surfaceCanvas: {
    width: "100%",
    backgroundColor: colorVars["--color-background-muted"],
  },
  ratio21x9: { aspectRatio: "21 / 9" },
  ratio16x9: { aspectRatio: "16 / 9" },
  ratio16x10: { aspectRatio: "69 / 43" },
  ratioShot: { aspectRatio: "69 / 40" },
  ratio4x3: { aspectRatio: "4 / 3" },
  ratio1x1: { aspectRatio: "1 / 1" },
  coverBg: (src: string) => ({
    backgroundImage: "url(" + JSON.stringify(src) + ")",
    backgroundPosition: "center top",
    backgroundSize: "cover",
    backgroundRepeat: "no-repeat",
  }),
  centerCoverBg: (src: string) => ({
    backgroundImage: "url(" + JSON.stringify(src) + ")",
    backgroundPosition: "center",
    backgroundSize: "cover",
    backgroundRepeat: "no-repeat",
  }),
  containBg: (src: string) => ({
    backgroundImage: "url(" + JSON.stringify(src) + ")",
    backgroundPosition: "center",
    backgroundSize: "contain",
    backgroundRepeat: "no-repeat",
  }),
});

export function resolveMediaUrl(media: PublicPortalMediaRef | undefined, isDark: boolean, locale: string): string {
  if (!media) return "";
  const isZh = locale.startsWith("zh");
  if (media.track === "snapshot") {
    if (isZh) {
      return (isDark ? media.darkZhUrl : media.lightZhUrl) || media.lightZhUrl || media.darkZhUrl || media.url || "";
    }
    return (isDark ? media.darkEnUrl : media.lightEnUrl) || media.lightEnUrl || media.darkEnUrl || media.url || "";
  }
  if (media.track === "anatomy") {
    return (isDark ? media.darkUrl : media.lightUrl) || media.lightUrl || media.darkUrl || media.url || "";
  }
  return media.url || (isDark ? media.darkUrl : media.lightUrl) || media.lightUrl || media.darkUrl || "";
}

function inferAspectFromSrc(src: string, track?: string, requested: PublicMediaAspect = "auto"): PublicMediaAspect {
  if (requested !== "auto") return requested;
  if (src.includes("scene-command")) return "21:9";
  if (src.includes("scene-spatial")) return "16:9";
  if (src.includes("scene-voice")) return "4:3";
  if (src.includes("scene-sovereign")) return "1:1";
  if (src.includes("/motions/")) return "16:10";
  if (track === "snapshot") return "auto";
  if (track === "photo") return "4:3";
  return "16:9";
}

export function PublicMedia({
  media,
  hideCaption = false,
  aspect = "auto",
  fit = "auto",
  windowChrome = "auto",
  windowLabel,
}: {
  media?: PublicPortalMediaRef;
  hideCaption?: boolean;
  aspect?: PublicMediaAspect;
  fit?: PublicMediaFit;
  windowChrome?: "auto" | "always" | "never";
  windowLabel?: string;
}) {
  const isDark = useIsDark();
  const locale = useLocale();
  const src = resolveMediaUrl(media, isDark, locale);
  if (!src) return null;

  const isMotion = src.includes("/motions/");
  const resolvedAspect = inferAspectFromSrc(src, media?.track, aspect);
  const ratioStyle =
    resolvedAspect === "21:9"
      ? styles.ratio21x9
      : resolvedAspect === "16:9"
        ? styles.ratio16x9
        : resolvedAspect === "16:10"
          ? styles.ratio16x10
          : resolvedAspect === "4:3"
            ? styles.ratio4x3
            : resolvedAspect === "1:1"
              ? styles.ratio1x1
              : styles.ratioShot;

  const useCover =
    fit === "cover" ||
    (fit === "auto" && (media?.track === "photo" || isMotion));

  const bgStyle = useCover
    ? (isMotion ? styles.coverBg(src) : styles.centerCoverBg(src))
    : styles.containBg(src);

  const showWindow =
    windowChrome === "always" ||
    (windowChrome === "auto" && isMotion);

  if (showWindow) {
    return (
      <VStack gap={2} width="100%">
        <VStack gap={0} xstyle={styles.elevatedWindow}>
          <HStack gap={3} paddingInline={4} paddingBlock={2} vAlign="center" hAlign="between" xstyle={styles.windowBar}>
            <HStack gap={1.5} vAlign="center" xstyle={styles.noShrink}>
              <VStack xstyle={styles.dot} />
              <VStack xstyle={styles.dot} />
              <VStack xstyle={styles.dot} />
            </HStack>
            <VStack xstyle={styles.titleSlot}>
              <Text type="supporting" color="secondary" maxLines={1}>
                {windowLabel || media?.alt || t("Live runtime walkthrough")}
              </Text>
            </VStack>
            <HStack gap={1.5} vAlign="center" xstyle={styles.noShrink}>
              <StatusDot variant="success" label={t("Live recording")} />
              <Text type="supporting" weight="medium">{t("Live")}</Text>
            </HStack>
          </HStack>
          <Card
            variant="transparent"
            padding={0}
            role="img"
            aria-label={media?.alt || media?.caption || ""}
            xstyle={[styles.surfaceCanvas, ratioStyle, bgStyle]}
          />
        </VStack>
        {!hideCaption && media?.caption && <Text type="supporting" color="secondary">{media.caption}</Text>}
      </VStack>
    );
  }

  return (
    <VStack gap={2} width="100%">
      <Card
        variant="transparent"
        padding={0}
        role="img"
        aria-label={media?.alt || media?.caption || ""}
        xstyle={[styles.framed, ratioStyle, bgStyle]}
      />
      {!hideCaption && media?.caption && <Text type="supporting" color="secondary">{media.caption}</Text>}
    </VStack>
  );
}
