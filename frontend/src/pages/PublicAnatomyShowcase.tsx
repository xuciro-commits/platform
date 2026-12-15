import { ArrowRightIcon, ArrowsPointingOutIcon, CubeIcon } from "@heroicons/react/24/outline";
import { Badge } from "@astryxdesign/core/Badge";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Heading } from "@astryxdesign/core/Heading";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Text } from "@astryxdesign/core/Text";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useId, useState } from "react";
import type { PublicPortalMediaRef, PublicPortalSectionView } from "../host";
import { t } from "../i18n";
import { iconOf } from "./icons";
import { PublicMedia } from "./PublicMedia";
import { splitPortalChips } from "./publicNav";

const styles = stylex.create({
  full: { width: "100%", minWidth: 0 },
  plateShell: {
    width: "100%",
    borderRadius: radiusVars["--radius-container"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"],
    overflow: "hidden",
  },
  plateCornerBar: {
    borderBottomWidth: borderVars["--border-width"],
    borderBottomStyle: "solid",
    borderBottomColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  plateFooterBar: {
    borderTopWidth: borderVars["--border-width"],
    borderTopStyle: "solid",
    borderTopColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  stageSurface: {
    width: "100%",
    backgroundColor: colorVars["--color-background-muted"],
  },
  gallerySplit: {
    display: "grid",
    gridTemplateColumns: "minmax(0, 0.85fr) minmax(0, 1.25fr)",
    width: "100%",
    alignItems: "center",
  },
  telemetryBox: {
    borderRadius: radiusVars["--radius-element"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-muted"],
  },
});



function ZoomFigureDialog({
  open,
  onOpenChange,
  title,
  figLabel,
  readout,
  media,
}: {
  open: boolean;
  onOpenChange: (next: boolean) => void;
  title: string;
  figLabel?: string;
  readout?: string;
  media?: PublicPortalMediaRef;
}) {
  const headerTitle = figLabel ? `${figLabel} · ${title}` : title;
  return (
    <Dialog isOpen={open} onOpenChange={onOpenChange} width={880} purpose="info">
      <Layout
        header={<DialogHeader title={headerTitle} onOpenChange={onOpenChange} />}
        content={
          <LayoutContent padding={5}>
            <VStack gap={4} width="100%">
              <PublicMedia media={media} hideCaption aspect="16:9" fit="contain" windowChrome="never" />
              {readout && (
                <HStack gap={2} vAlign="center" wrap="wrap">
                  <StatusDot variant="success" label={readout} />
                  <Text type="supporting" weight="semibold" hasTabularNumbers>{readout}</Text>
                </HStack>
              )}
            </VStack>
          </LayoutContent>
        }
      />
    </Dialog>
  );
}

export function PublicAnatomyPlate({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const [regime, setRegime] = useState("0");
  const [zoomOpen, setZoomOpen] = useState(false);
  const narrow = useMediaQuery("(max-width: 860px)");

  const activeIndex = Math.min(Number(regime) || 0, Math.max(items.length - 1, 0));
  const current = items[activeIndex];
  const activeMedia = current?.media ?? section.media;
  const figTag = section.codeTitle || current?.badge || "";
  const specCode = current?.col3 || section.verifiedBy || "";
  const readout = current?.value || "";

  if (!activeMedia && !items.length) return null;

  return (
    <VStack gap={4} xstyle={styles.full}>
      <VStack gap={0} xstyle={styles.plateShell}>
        <HStack gap={3} paddingInline={4} paddingBlock={2} vAlign="center" wrap="wrap" xstyle={styles.plateCornerBar}>
          {figTag && <Badge variant="neutral" label={figTag} />}
          {specCode && <Text type="supporting" weight="semibold" color="secondary">{specCode}</Text>}
          <StackItem size="fill" />
          {readout && (
            <HStack gap={1.5} vAlign="center">
              <StatusDot variant="success" label={readout} />
              <Text type="supporting" weight="semibold" hasTabularNumbers>{readout}</Text>
            </HStack>
          )}
          <IconButton
            label={t("Zoom in")}
            icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />}
            variant="ghost"
            size="sm"
            onClick={() => setZoomOpen(true)}
          />
        </HStack>

        <VStack padding={narrow ? 2 : 4} xstyle={styles.stageSurface}>
          <PublicMedia media={activeMedia} hideCaption aspect="16:9" fit="contain" windowChrome="never" />
        </VStack>

        {items.length > 0 && (
          <VStack gap={3} paddingInline={4} paddingBlock={3} xstyle={styles.plateFooterBar}>
            <HStack gap={3} vAlign="center" wrap="wrap" width="100%">
              {items.length > 1 && (
                <SegmentedControl label={t("Interactive state")} value={String(activeIndex)} onChange={setRegime} size="sm">
                  {items.map((item, idx) => (
                    <SegmentedControlItem
                      key={item.id ?? String(idx)}
                      value={String(idx)}
                      label={item.badge || item.title}
                    />
                  ))}
                </SegmentedControl>
              )}
              <StackItem size="fill" />
              {current?.col2 && <Text type="supporting" weight="medium" color="secondary">{current.col2}</Text>}
            </HStack>
            {current && (
              <HStack gap={3} vAlign="center" wrap="wrap" width="100%">
                <Text type="body" weight="semibold">{current.title}</Text>
                {current.description && <Text type="body" color="secondary" textWrap="pretty">{current.description}</Text>}
                <StackItem size="fill" />
                {current.href && (
                  <Link href={current.href} isStandalone>
                    <HStack gap={1} vAlign="center">
                      <Text type="supporting" weight="semibold">{t("Learn more")}</Text>
                      <Icon icon={ArrowRightIcon} size="sm" />
                    </HStack>
                  </Link>
                )}
              </HStack>
            )}
          </VStack>
        )}
      </VStack>

      <ZoomFigureDialog
        open={zoomOpen}
        onOpenChange={setZoomOpen}
        title={current?.title || section.title || ""}
        figLabel={figTag}
        readout={readout}
        media={activeMedia}
      />
    </VStack>
  );
}

export function PublicAnatomyGallery({ section }: { section: PublicPortalSectionView }) {
  const items = section.items ?? [];
  const panelId = useId();
  const [selected, setSelected] = useState("0");
  const [poseIdx, setPoseIdx] = useState("0");
  const [zoomOpen, setZoomOpen] = useState(false);
  const narrow = useMediaQuery("(max-width: 960px)");

  if (!items.length) return null;

  const activeIndex = Math.min(Number(selected) || 0, items.length - 1);
  const current = items[activeIndex] ?? items[0];
  const activeMedia = current.media ?? section.media;
  const figTag = t("FIG. {num}").replace("{num}", String(activeIndex + 1).padStart(2, "0"));
  const regimes = splitPortalChips(current.col2);
  const readouts = splitPortalChips(current.value);
  const currentPose = Math.min(Number(poseIdx) || 0, Math.max(regimes.length - 1, 0));
  const activeReadout = readouts[currentPose] || readouts[0] || current.value || "";
  const tags = splitPortalChips(current.col3);

  const handleSelectTab = (next: string) => {
    setSelected(next);
    setPoseIdx("0");
  };

  return (
    <Card padding={narrow ? 4 : 6} width="100%">
      <VStack gap={6} xstyle={styles.full}>
        <TabList value={String(activeIndex)} onChange={handleSelectTab} role="tablist" hasDivider>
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
          xstyle={narrow ? styles.full : styles.gallerySplit}
        >
          <VStack gap={4} xstyle={styles.full}>
            <HStack gap={2} vAlign="center" wrap="wrap">
              <Icon icon={iconOf(current.sourceRef, CubeIcon)} size="sm" />
              <Badge variant="neutral" label={figTag} />
              {current.verifiedBy && <Text type="supporting" weight="medium" color="secondary">{current.verifiedBy}</Text>}
            </HStack>

            <Heading level={3} type="display-3" weight="semibold" textWrap="balance">
              {current.title}
            </Heading>

            {current.description && (
              <Text type="large" color="secondary" textWrap="pretty">
                {current.description}
              </Text>
            )}

            {activeReadout && (
              <VStack gap={1.5} padding={4} xstyle={styles.telemetryBox} width="100%">
                <HStack gap={2} vAlign="center">
                  <StatusDot variant="success" label={t("Live telemetry")} />
                  <Text type="supporting" weight="semibold" color="secondary">
                    {section.codeTitle || t("Live telemetry")}
                  </Text>
                </HStack>
                <Text type="large" weight="semibold" hasTabularNumbers>{activeReadout}</Text>
              </VStack>
            )}

            {tags.length > 0 && (
              <HStack gap={2} vAlign="center" wrap="wrap">
                {tags.map((tag, idx) => (
                  <Badge key={idx} variant="neutral" label={tag} />
                ))}
              </HStack>
            )}

            {current.href && (
              <HStack paddingBlockStart={1}>
                <Link href={current.href} isStandalone>
                  <HStack gap={1.5} vAlign="center">
                    <Text type="body" weight="semibold">{t("Learn more")}</Text>
                    <Icon icon={ArrowRightIcon} size="sm" />
                  </HStack>
                </Link>
              </HStack>
            )}
          </VStack>

          <VStack gap={0} xstyle={styles.plateShell}>
            <HStack gap={2} paddingInline={4} paddingBlock={2} vAlign="center" wrap="wrap" xstyle={styles.plateCornerBar}>
              <Text type="supporting" weight="bold" hasTabularNumbers>{figTag}</Text>
              <Text type="supporting" color="secondary">{current.badge || current.title}</Text>
              <StackItem size="fill" />
              <IconButton
                label={t("Zoom in")}
                icon={<Icon icon={ArrowsPointingOutIcon} size="sm" />}
                variant="ghost"
                size="sm"
                onClick={() => setZoomOpen(true)}
              />
            </HStack>

            <VStack padding={narrow ? 2 : 3} xstyle={styles.stageSurface}>
              <PublicMedia media={activeMedia} hideCaption aspect="16:9" fit="contain" windowChrome="never" />
            </VStack>

            {regimes.length > 1 && (
              <VStack paddingInline={4} paddingBlock={3} xstyle={styles.plateFooterBar}>
                <HStack gap={2} vAlign="center" wrap="wrap" width="100%">
                  <Text type="supporting" color="secondary">{t("Interactive state")}</Text>
                  <StackItem size="fill" />
                  <SegmentedControl label={t("Interactive state")} value={String(currentPose)} onChange={setPoseIdx} size="sm">
                    {regimes.map((label, rIdx) => (
                      <SegmentedControlItem key={rIdx} value={String(rIdx)} label={label} />
                    ))}
                  </SegmentedControl>
                </HStack>
              </VStack>
            )}
          </VStack>
        </VStack>
      </VStack>

      <ZoomFigureDialog
        open={zoomOpen}
        onOpenChange={setZoomOpen}
        title={current.title}
        figLabel={figTag}
        readout={activeReadout}
        media={activeMedia}
      />
    </Card>
  );
}
