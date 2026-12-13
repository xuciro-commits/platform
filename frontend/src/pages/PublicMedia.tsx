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
  photo: { aspectRatio: "4 / 3" },
  screenshot: { aspectRatio: "69 / 40" },
  diagram: { aspectRatio: "16 / 9" },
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

export function PublicMedia({ media, hideCaption = false }: { media?: PublicPortalMediaRef; hideCaption?: boolean }) {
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
          styles.framed,
          media?.track === "snapshot" ? styles.screenshot : media?.track === "photo" ? styles.photo : styles.diagram,
          styles.contain(src),
        ]}
      />
      {!hideCaption && media?.caption && <Text type="supporting">{media.caption}</Text>}
    </VStack>
  );
}
