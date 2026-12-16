import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { Token, type TokenColor } from "@astryxdesign/core/Token";
import { useMemo } from "react";
import { t } from "../i18n";
import {
  type PlanEpistemicState,
  type PlanSubject,
  type PlanViewport,
  type PlanZone,
  projectPoint,
} from "./planModel";
import { planStyles as styles } from "./planStyles";

export function epistemicTokenMeta(state: PlanEpistemicState): { label: string; color: TokenColor } {
  switch (state) {
    case "measuring":
      return { label: t("Reading changing"), color: "yellow" };
    case "measured":
      return { label: t("Reading stable"), color: "blue" };
    case "confirmed":
      return { label: t("Confirmed presence"), color: "green" };
    case "reserved":
      return { label: t("Reserved · Awaiting arrival"), color: "yellow" };
    case "uncertain":
      return { label: t("Boundary uncertain"), color: "orange" };
    case "gap":
      return { label: t("Telemetry gap"), color: "yellow" };
    case "discrepancy":
      return { label: t("Zone discrepancy"), color: "red" };
    case "cancelled":
      return { label: t("Cancelled"), color: "gray" };
  }
}

export type PlanStageProps = {
  zones: PlanZone[];
  activeSubjects: PlanSubject[];
  viewport: PlanViewport;
  activeId?: string | null;
  onSelect: (id: string) => void;
};

export function PlanStage({ zones, activeSubjects, viewport, activeId, onSelect }: PlanStageProps) {
  const gridTicksX = useMemo(() => [0.2, 0.4, 0.6, 0.8].map((f) => Math.round(viewport.width * f)), [viewport.width]);
  const gridTicksY = useMemo(() => [0.25, 0.5, 0.75].map((f) => Math.round(viewport.height * f)), [viewport.height]);

  return (
    <VStack xstyle={styles.stageWrap} hAlign="center" vAlign="center">
      <VStack role="region" aria-label={t("Spatial floorplan")} xstyle={styles.floorCanvas(viewport.width, viewport.height)}>
        {gridTicksX.map((x) => (
          <VStack key={`gx-${x}`} xstyle={styles.gridVLine(x)} />
        ))}
        {gridTicksY.map((y) => (
          <VStack key={`gy-${y}`} xstyle={styles.gridHLine(y)} />
        ))}

        {zones.map((zone) => {
          const topLeft = projectPoint(viewport, zone.minX, zone.minY);
          const bottomRight = projectPoint(viewport, zone.maxX, zone.maxY);
          const boxW = Math.max(88, bottomRight.left - topLeft.left);
          const boxH = Math.max(72, bottomRight.top - topLeft.top);
          const zoneAssigned = activeSubjects.filter((s) => s.zoneId === zone.id);
          const hasConfirmed = zoneAssigned.some((s) => s.epistemic === "confirmed");
          const hasDiscrepancy = activeSubjects.some((s) => s.actualZoneId === zone.id || (s.zoneId === zone.id && s.epistemic === "discrepancy"));
          const readings = zoneAssigned.filter((s) => s.reading);
          const reservedOnly = zoneAssigned.filter((s) => s.epistemic === "reserved");

          return (
            <VStack
              key={zone.id}
              gap={1.5}
              role="group"
              aria-label={`${t("Zone")} ${zone.title}`}
              xstyle={[
                styles.zoneBox(topLeft.left, topLeft.top, boxW, boxH),
                hasConfirmed && styles.zoneConfirmed,
                !hasConfirmed && reservedOnly.length > 0 && styles.zoneReserved,
                hasDiscrepancy && styles.zoneDiscrepancy,
              ]}
            >
              <HStack gap={1} vAlign="center" wrap="wrap">
                <Text type="label" weight="semibold" maxLines={1}>{zone.title}</Text>
                <StackItem size="fill" />
                {hasDiscrepancy ? (
                  <Token label={t("Zone discrepancy")} color="red" size="sm" />
                ) : hasConfirmed ? (
                  <Token label={t("Confirmed presence")} color="green" size="sm" />
                ) : readings.length > 0 ? (
                  <Token label={t("Live measurement")} color="blue" size="sm" />
                ) : reservedOnly.length > 0 ? (
                  <Token label={t("Reserved · Awaiting arrival")} color="yellow" size="sm" />
                ) : (
                  <Token label={t("Available")} color="gray" size="sm" />
                )}
              </HStack>

              {readings.map((sub) => (
                <Text key={sub.id} type="label" hasTabularNumbers>{sub.reading}</Text>
              ))}
              {reservedOnly.map((sub) => (
                <HStack
                  key={`res-${sub.id}`}
                  gap={1}
                  vAlign="center"
                  role="button"
                  tabIndex={0}
                  aria-label={`${sub.title} · ${t("Reserved · Awaiting arrival")}`}
                  xstyle={styles.reservationSlot}
                  onClick={() => onSelect(sub.id)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      onSelect(sub.id);
                    }
                  }}
                >
                  <Text type="supporting" color="secondary" maxLines={1}>
                    {`${sub.title} · ${t("Awaiting arrival")}`}
                  </Text>
                </HStack>
              ))}
            </VStack>
          );
        })}

        {activeSubjects.map((subject) => {
          let markerPose = subject.pose;
          if (!markerPose && viewport.schematic && subject.zoneId && subject.epistemic === "confirmed") {
            const targetZone = zones.find((z) => z.id === subject.zoneId);
            if (targetZone) {
              markerPose = {
                frame: targetZone.frame,
                x: (targetZone.minX + targetZone.maxX) / 2,
                y: (targetZone.minY + targetZone.maxY) / 2,
                accuracy: 0.6,
              };
            }
          }
          if (!markerPose) return null;

          const pt = projectPoint(viewport, markerPose.x, markerPose.y);
          const diameter = Math.max(20, Math.round(markerPose.accuracy * 2 * viewport.scale));
          const ringLeft = Math.round(pt.left - diameter / 2);
          const ringTop = Math.round(pt.top - diameter / 2);
          const isGhost = subject.epistemic === "uncertain" || subject.epistemic === "gap";
          const isSelected = activeId === subject.id;
          const badge = epistemicTokenMeta(subject.epistemic);

          return (
            <VStack key={`mk-${subject.id}`}>
              <VStack
                xstyle={[
                  styles.accuracyRing(ringLeft, ringTop, diameter),
                  subject.epistemic === "confirmed" && styles.ringConfirmed,
                  isGhost && styles.ringGhost,
                  subject.epistemic === "discrepancy" && styles.ringDiscrepancy,
                ]}
              />
              <HStack
                gap={1}
                vAlign="center"
                role="button"
                tabIndex={0}
                aria-label={`${subject.title} · ${badge.label}`}
                xstyle={[
                  styles.markerPin(pt.left, pt.top),
                  subject.epistemic === "confirmed" && styles.markerConfirmed,
                  subject.epistemic === "reserved" && styles.markerReserved,
                  isGhost && styles.markerGhost,
                  subject.epistemic === "discrepancy" && styles.markerDiscrepancy,
                  isSelected && styles.markerSelected,
                ]}
                onClick={() => onSelect(subject.id)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    onSelect(subject.id);
                  }
                }}
              >
                <Text type="supporting" weight="semibold" maxLines={1}>{subject.title}</Text>
              </HStack>
            </VStack>
          );
        })}
      </VStack>
    </VStack>
  );
}
