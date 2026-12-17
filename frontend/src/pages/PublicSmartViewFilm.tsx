import { Button } from "@astryxdesign/core/Button";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { PauseIcon, PlayIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { t } from "../i18n";

const media = "/media/portal/smart-views/relationship-film";
const av1 = { src: media + "/xirang-smart-map-2880p-av1.mp4", type: 'video/mp4; codecs="av01.0.12M.10"' };
const h264 = { src: media + "/xirang-smart-map-1920p-h264.mp4", type: "video/mp4" };
const videoAttrs = { muted: true, loop: true, playsInline: true, preload: "none", poster: media + "/poster.webp" } as const;
const avifPoster = { srcSet: media + "/poster.avif", type: "image/avif" };

const styles = stylex.create({
  figure: { margin: 0, minWidth: 0 },
  stage: {
    width: "100%",
    aspectRatio: "16 / 10",
    position: "relative",
    overflow: "hidden",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  layer: { position: "absolute", inset: 0, width: "100%", height: "100%" },
  pixels: { width: "100%", height: "100%", objectFit: "contain" },
  waiting: { opacity: 0 },
});

export function PublicSmartViewFilm({ viewStill }: { viewStill: ReactNode }) {
  const reduce = useMediaQuery("(prefers-reduced-motion: reduce)");
  const frame = useRef<HTMLElement>(null);
  const video = useRef<HTMLVideoElement>(null);
  const [visible, setVisible] = useState(false);
  const [requested, setRequested] = useState(false);
  const [stopped, setStopped] = useState(false);
  const [playing, setPlaying] = useState(false);
  const [hasFrame, setHasFrame] = useState(false);
  const enabled = requested && !reduce;

  useEffect(() => {
    const view = frame.current;
    if (reduce || !view) return;
    const observer = new IntersectionObserver(([entry]) => {
      const intersects = entry.isIntersecting && entry.intersectionRatio >= 0.35;
      setVisible(intersects);
      if (intersects) setRequested(true);
    }, { threshold: 0.35 });
    observer.observe(view);
    return () => observer.disconnect();
  }, [reduce]);

  useEffect(() => {
    const element = video.current;
    if (!element) return;
    if (!visible || stopped) element.pause();
    else void element.play().catch(() => setPlaying(false));
    return () => element.pause();
  }, [enabled, visible, stopped]);

  const toggle = () => {
    const element = video.current;
    if (element && !element.paused) {
      setStopped(true);
      element.pause();
    } else {
      setStopped(false);
      if (element && visible) void element.play().catch(() => setPlaying(false));
      else setRequested(true);
    }
  };

  const alt = t("A relationship map filters to one customer and opens its record.");
  const webpPoster = { src: media + "/poster.webp", alt, width: 1440, height: 900, loading: "lazy" };
  return (
    <VStack as="figure" gap={1} xstyle={styles.figure}>
      <VStack ref={frame} xstyle={styles.stage} data-smart-view-film>
        <VStack as="picture" xstyle={styles.layer}>
          <VStack as="source" {...avifPoster} />
          <VStack as="img" {...webpPoster} xstyle={styles.pixels} />
        </VStack>
        {enabled && (
          <VStack as="video" {...videoAttrs} ref={video} aria-hidden
            xstyle={[styles.layer, styles.pixels, !hasFrame && styles.waiting]}
            onPlay={() => setPlaying(true)} onPlaying={() => setHasFrame(true)}
            onPause={() => setPlaying(false)} onError={() => { setHasFrame(false); setPlaying(false); }}>
            <VStack as="source" {...av1} />
            <VStack as="source" {...h264} />
          </VStack>
        )}
      </VStack>
      <HStack as="figcaption" gap={2} vAlign="center" hAlign="between" wrap="wrap" width="100%">
        <Text type="supporting" color="secondary">
          {t("12-second product capture (Chinese interface)")}
        </Text>
        <HStack gap={1} vAlign="center" wrap="wrap">
          {!reduce && <Button size="sm" variant="ghost" label={playing ? t("Pause film") : t("Play film")}
            icon={<Icon icon={playing ? PauseIcon : PlayIcon} size="sm" />} onClick={toggle} />}
          {viewStill}
        </HStack>
      </HStack>
    </VStack>
  );
}
