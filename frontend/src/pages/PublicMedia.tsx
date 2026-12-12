import { AspectRatio } from "@astryxdesign/core/AspectRatio";
import { Card } from "@astryxdesign/core/Card";
import { VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import type { PublicPortalMediaRef } from "../host";
import { useLocale } from "../i18n";
import { useIsDark } from "../shell/appearance";

const styles = stylex.create({
  frame: {
    width: "100%",
    overflow: "hidden",
    borderRadius: radiusVars["--radius-page"],
    borderWidth: 1,
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  visual: (src: string) => ({
    width: "100%",
    height: "100%",
    backgroundImage: "url(" + JSON.stringify(src) + ")",
    backgroundPosition: "center",
    backgroundSize: "cover",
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

export function PublicMedia({ media, ratio = 16 / 9 }: { media?: PublicPortalMediaRef; ratio?: number }) {
  const isDark = useIsDark();
  const locale = useLocale();
  const src = resolveMediaUrl(media, isDark, locale);
  if (!src) return null;
  return (
    <VStack gap={2} width="100%">
      <AspectRatio ratio={ratio} xstyle={styles.frame}>
        <Card
          variant="transparent"
          padding={0}
          role="img"
          aria-label={media?.alt || media?.caption || ""}
          xstyle={styles.visual(src)}
        />
      </AspectRatio>
      {media?.caption ? (
        <Text type="supporting" color="secondary">
          {media.caption}
        </Text>
      ) : null}
    </VStack>
  );
}
