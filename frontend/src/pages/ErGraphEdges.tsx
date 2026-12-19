import { HStack, Stack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import {
  borderVars,
  colorVars,
  radiusVars,
  shadowVars,
} from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import {
  BaseEdge,
  EdgeLabelRenderer,
  getSmoothStepPath,
  MarkerType,
  type Edge,
  type EdgeProps,
} from "@xyflow/react";
import { memo } from "react";
import type { ErRelationKind } from "./erGraphModel";

const styles = stylex.create({
  edgeBase: {
    "--xy-edge-stroke": colorVars["--color-border-emphasized"],
    "--xy-edge-stroke-width": "1.3",
    opacity: 0.76,
  },
  edgeComposition: {
    "--xy-edge-stroke": colorVars["--color-text-secondary"],
    "--xy-edge-stroke-width": "1.8",
    opacity: 0.9,
  },
  edgeExtends: {
    "--xy-edge-stroke": colorVars["--color-border-purple"],
    "--xy-edge-stroke-width": "1.55",
    strokeDasharray: "6 3",
    opacity: 0.86,
  },
  edgeOptional: {
    "--xy-edge-stroke": colorVars["--color-border-emphasized"],
    "--xy-edge-stroke-width": "1.05",
    opacity: 0.44,
  },
  edgeCrossDomain: {
    "--xy-edge-stroke": colorVars["--color-border-emphasized"],
    "--xy-edge-stroke-width": "1.1",
    opacity: 0.48,
  },
  edgeBundleLight: {
    "--xy-edge-stroke": colorVars["--color-border-emphasized"],
    "--xy-edge-stroke-width": "1.45",
    opacity: 0.72,
  },
  edgeBundleHeavy: {
    "--xy-edge-stroke": colorVars["--color-text-secondary"],
    "--xy-edge-stroke-width": "2.1",
    opacity: 0.84,
  },
  edgeLit: {
    "--xy-edge-stroke": colorVars["--color-accent"],
    "--xy-edge-stroke-width": "2.1",
    strokeDasharray: "none",
    opacity: 1,
  },
  edgeMuted: {
    opacity: 0.12,
  },
  edgePillWrap: (x: number, y: number) => ({
    position: "absolute",
    left: x,
    top: y,
    transform: "translate(-50%, -50%)",
    pointerEvents: "none",
    zIndex: 10,
  }),
  edgePill: {
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border-emphasized"],
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-background-popover"],
  },
  edgePillLit: {
    borderColor: colorVars["--color-accent"],
    boxShadow: shadowVars["--shadow-low"],
  },
});

export type ErSemanticEdgeData = {
  kind: ErRelationKind | "domain_bundle";
  cardinality: string;
  label: string;
  sublabel?: string;
  weight: number;
  crossDomain: boolean;
  lit: boolean;
  muted: boolean;
  showPill: boolean;
};

export type ErFlowEdge = Edge<ErSemanticEdgeData, "erEdge">;

function ErSemanticEdgeInner({
  id,
  sourceX,
  sourceY,
  sourcePosition,
  targetX,
  targetY,
  targetPosition,
  markerEnd,
  data,
}: EdgeProps<ErFlowEdge>) {
  const [path, labelX, labelY] = getSmoothStepPath({
    sourceX,
    sourceY,
    sourcePosition,
    targetX,
    targetY,
    targetPosition,
    borderRadius: 8,
    offset: 20,
  });

  const kind = data?.kind ?? "required_ref";
  const lit = Boolean(data?.lit);
  const muted = Boolean(data?.muted);
  const showPill = Boolean(data?.showPill);

  return (
    <>
      <BaseEdge
        id={id}
        path={path}
        markerEnd={markerEnd}
        {...stylex.props(
          styles.edgeBase,
          kind === "composition" && styles.edgeComposition,
          kind === "extends" && styles.edgeExtends,
          kind === "optional_ref" && styles.edgeOptional,
          kind === "domain_bundle" && (data && data.weight >= 6 ? styles.edgeBundleHeavy : styles.edgeBundleLight),
          Boolean(data?.crossDomain) && kind !== "domain_bundle" && kind !== "extends" && styles.edgeCrossDomain,
          lit && styles.edgeLit,
          muted && styles.edgeMuted,
        )}
      />
      {showPill && data?.label && (
        <EdgeLabelRenderer>
          <Stack xstyle={styles.edgePillWrap(Math.round(labelX), Math.round(labelY))}>
            <HStack
              paddingInline={2}
              paddingBlock={0.5}
              gap={1}
              vAlign="center"
              xstyle={[styles.edgePill, lit && styles.edgePillLit]}
            >
              <Text
                type="supporting"
                weight={lit ? "medium" : "normal"}
                color={lit ? "primary" : "secondary"}
                hasTabularNumbers
                maxLines={1}
              >
                {kind === "domain_bundle" && !lit ? data.cardinality : data.label}
              </Text>
            </HStack>
          </Stack>
        </EdgeLabelRenderer>
      )}
    </>
  );
}

export const ErSemanticEdgeView = memo(
  ErSemanticEdgeInner,
  (prev, next) =>
    prev.sourceX === next.sourceX &&
    prev.sourceY === next.sourceY &&
    prev.targetX === next.targetX &&
    prev.targetY === next.targetY &&
    prev.sourcePosition === next.sourcePosition &&
    prev.targetPosition === next.targetPosition &&
    prev.data?.lit === next.data?.lit &&
    prev.data?.muted === next.data?.muted &&
    prev.data?.showPill === next.data?.showPill &&
    prev.data?.label === next.data?.label,
);

export const erEdgeTypes = {
  erEdge: ErSemanticEdgeView,
};

const MARKER_LIT = {
  type: MarkerType.ArrowClosed,
  width: 14,
  height: 14,
  color: colorVars["--color-accent"],
};

const MARKER_EXTENDS = {
  type: MarkerType.ArrowClosed,
  width: 14,
  height: 14,
  color: colorVars["--color-border-purple"],
};

const MARKER_COMPOSITION = {
  type: MarkerType.ArrowClosed,
  width: 14,
  height: 14,
  color: colorVars["--color-text-secondary"],
};

const MARKER_DEFAULT = {
  type: MarkerType.ArrowClosed,
  width: 14,
  height: 14,
  color: colorVars["--color-border-emphasized"],
};

export function buildEdgeMarker(lit: boolean, kind: ErSemanticEdgeData["kind"]) {
  if (lit) return MARKER_LIT;
  if (kind === "extends") return MARKER_EXTENDS;
  if (kind === "composition") return MARKER_COMPOSITION;
  return MARKER_DEFAULT;
}
