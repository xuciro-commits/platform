import { Card } from "@astryxdesign/core/Card";
import { VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import type { PublicPortalMediaRef } from "../host";
import { useLocale } from "../i18n";
import { useIsDark } from "../shell/appearance";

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
  frameless: {
    width: "100%",
    overflow: "hidden",
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  ratio16x9: {
    aspectRatio: "16 / 9",
  },
  ratio16x10: {
    aspectRatio: "16 / 10",
  },
  ratio4x3: {
    aspectRatio: "4 / 3",
  },
  ratio21x9: {
    aspectRatio: "21 / 9",
  },
  cover: (src: string) => ({
    backgroundImage: "url(" + JSON.stringify(src) + ")",
    backgroundPosition: "center",
    backgroundSize: "cover",
    backgroundRepeat: "no-repeat",
  }),
  contain: (src: string) => ({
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

function pickRatioStyle(ratio: number) {
  if (ratio >= 2.1) return styles.ratio21x9;
  if (ratio >= 1.7) return styles.ratio16x9;
  if (ratio >= 1.5) return styles.ratio16x10;
  return styles.ratio4x3;
}

export function PublicMedia({
  media,
  ratio = 16 / 9,
  fit = "cover",
  frameless = false,
  hideCaption = false,
}: {
  media?: PublicPortalMediaRef;
  ratio?: number;
  fit?: "cover" | "contain";
  frameless?: boolean;
  hideCaption?: boolean;
}) {
  const isDark = useIsDark();
  const locale = useLocale();
  const src = resolveMediaUrl(media, isDark, locale);
  if (!src) return null;
  return (
    <VStack gap={2} width="100%">
      <Card
        variant="transparent"
        padding={0}
        role="img"
        aria-label={media?.alt || media?.caption || ""}
        xstyle={[
          frameless ? styles.frameless : styles.framed,
          pickRatioStyle(ratio),
          fit === "contain" ? styles.contain(src) : styles.cover(src),
        ]}
      />
      {!hideCaption && media?.caption ? (
        <Text type="supporting" color="secondary">
          {media.caption}
        </Text>
      ) : null}
    </VStack>
  );
}
