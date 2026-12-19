import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Stack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import {
  borderVars,
  colorVars,
  durationVars,
  easeVars,
  radiusVars,
  shadowVars,
} from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowRightIcon,
  ArrowsPointingOutIcon,
  ChevronDownIcon,
  ChevronUpIcon,
  CubeIcon,
  KeyIcon,
  LinkIcon,
  SparklesIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import {
  Handle,
  Position,
  useUpdateNodeInternals,
  useViewport,
  type Node,
  type NodeProps,
} from "@xyflow/react";
import { useEffect } from "react";
import { t } from "../i18n";
import type { CategoricalHue } from "../semantic/palette";
import { DotMark } from "./DotMark";
import type { ErPlacedDomainData, ErPlacedEntityData } from "./erGraphLayout";
import { iconOf } from "./icons";

const entityWidth = 296;
const domainWidth = 304;
const headerHeight = 56;
const pkRowHeight = 30;
const fkRowHeight = 28;
const ER_ATTR_ROW_HEIGHT = 26;
const ER_EXPAND_ROW_HEIGHT = 28;
const ER_FOOTER_HEIGHT = 32;
const sectionDivider = 1;

const hueAccentStyles = stylex.create({
  blue: { backgroundColor: colorVars["--color-border-blue"] },
  cyan: { backgroundColor: colorVars["--color-border-cyan"] },
  green: { backgroundColor: colorVars["--color-border-green"] },
  orange: { backgroundColor: colorVars["--color-border-orange"] },
  pink: { backgroundColor: colorVars["--color-border-pink"] },
  purple: { backgroundColor: colorVars["--color-border-purple"] },
  red: { backgroundColor: colorVars["--color-border-red"] },
  teal: { backgroundColor: colorVars["--color-border-teal"] },
});

export const hueTileStyles = stylex.create({
  blue: { backgroundColor: colorVars["--color-background-blue"], color: colorVars["--color-icon-blue"] },
  cyan: { backgroundColor: colorVars["--color-background-cyan"], color: colorVars["--color-icon-cyan"] },
  green: { backgroundColor: colorVars["--color-background-green"], color: colorVars["--color-icon-green"] },
  orange: { backgroundColor: colorVars["--color-background-orange"], color: colorVars["--color-icon-orange"] },
  pink: { backgroundColor: colorVars["--color-background-pink"], color: colorVars["--color-icon-pink"] },
  purple: { backgroundColor: colorVars["--color-background-purple"], color: colorVars["--color-icon-purple"] },
  red: { backgroundColor: colorVars["--color-background-red"], color: colorVars["--color-icon-red"] },
  teal: { backgroundColor: colorVars["--color-background-teal"], color: colorVars["--color-icon-teal"] },
});

const styles = stylex.create({
  entityCard: (height: number) => ({
    position: "relative",
    width: entityWidth,
    height,
    boxSizing: "border-box",
    overflow: "hidden",
    cursor: "pointer",
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-surface"],
    boxShadow: shadowVars["--shadow-low"],
    transitionProperty: "border-color, box-shadow, opacity",
    transitionDuration: durationVars["--duration-fast"],
    transitionTimingFunction: easeVars["--ease-standard"],
  }),
  domainCard: (height: number) => ({
    position: "relative",
    width: domainWidth,
    height,
    boxSizing: "border-box",
    overflow: "hidden",
    cursor: "pointer",
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-container"],
    backgroundColor: colorVars["--color-background-surface"],
    boxShadow: shadowVars["--shadow-low"],
    transitionProperty: "border-color, box-shadow, opacity",
    transitionDuration: durationVars["--duration-fast"],
    transitionTimingFunction: easeVars["--ease-standard"],
  }),
  anchorCard: {
    borderStyle: "dashed",
    borderColor: colorVars["--color-border-emphasized"],
    backgroundColor: colorVars["--color-background-body"],
    boxShadow: "none",
  },
  cardHighlighted: {
    borderColor: colorVars["--color-border-emphasized"],
    boxShadow: shadowVars["--shadow-med"],
  },
  cardSelected: {
    borderColor: colorVars["--color-accent"],
    boxShadow: shadowVars["--shadow-inset-selected"],
  },
  cardFocal: {
    borderColor: colorVars["--color-accent"],
    boxShadow: shadowVars["--shadow-med"],
  },
  cardMatched: { borderColor: colorVars["--color-accent"] },
  cardDimmed: { opacity: 0.36 },
  accentBar: { width: "100%", height: 3, flexShrink: 0 },
  accentBarMuted: { opacity: 0.55 },
  headerBox: { height: headerHeight - 3, boxSizing: "border-box", flexShrink: 0 },
  domainHeaderBox: { height: 61, boxSizing: "border-box", flexShrink: 0 },
  iconTile: { width: 28, height: 28, borderRadius: radiusVars["--radius-element"], flexShrink: 0 },
  domainIconTile: { width: 32, height: 32, borderRadius: radiusVars["--radius-element"], flexShrink: 0 },
  minZero: { minWidth: 0, overflow: "hidden" },
  sectionRule: { width: "100%", height: sectionDivider, flexShrink: 0, backgroundColor: colorVars["--color-border"] },
  pkRow: { height: pkRowHeight, boxSizing: "border-box", flexShrink: 0, backgroundColor: colorVars["--color-background-muted"] },
  fkRow: { height: fkRowHeight, boxSizing: "border-box", flexShrink: 0 },
  attrRow: { height: ER_ATTR_ROW_HEIGHT, boxSizing: "border-box", flexShrink: 0 },
  hubRow: {
    height: 28,
    boxSizing: "border-box",
    flexShrink: 0,
    borderRadius: radiusVars["--radius-inner"],
    ":hover": { backgroundColor: colorVars["--color-overlay-hover"] },
  },
  expandRow: {
    height: ER_EXPAND_ROW_HEIGHT,
    boxSizing: "border-box",
    flexShrink: 0,
    cursor: "pointer",
    ":hover": { backgroundColor: colorVars["--color-overlay-hover"] },
  },
  footerRow: { height: ER_FOOTER_HEIGHT, boxSizing: "border-box", flexShrink: 0, backgroundColor: colorVars["--color-background-muted"] },
  domainFooterRow: { height: 38, boxSizing: "border-box", flexShrink: 0, backgroundColor: colorVars["--color-background-muted"] },
  macroBody: { flexGrow: 1, minHeight: 0 },
  portDotLeft: (top: number) => ({
    position: "absolute",
    left: -3,
    top: top - 3,
    width: 6,
    height: 6,
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-border-emphasized"],
    pointerEvents: "none",
  }),
  portDotRight: (top: number) => ({
    position: "absolute",
    right: -3,
    top: top - 3,
    width: 6,
    height: 6,
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-accent"],
    opacity: 0.65,
    pointerEvents: "none",
  }),
  handlePosLeft: (top: number) => ({ top, left: 0, width: 4, height: 4, opacity: 0, pointerEvents: "none" }),
  handlePosRight: (top: number) => ({ top, right: 0, width: 4, height: 4, opacity: 0, pointerEvents: "none" }),
  handlePosTop: (left: number) => ({ top: 0, left, width: 4, height: 4, opacity: 0, pointerEvents: "none" }),
  handlePosBottom: (left: number) => ({ bottom: 0, left, width: 4, height: 4, opacity: 0, pointerEvents: "none" }),
  badgeTextAccent: { color: colorVars["--color-text-accent"] },
  badgeTextSuccess: { color: colorVars["--color-text-success"] },
  badgeTextWarning: { color: colorVars["--color-text-warning"] },
  badgeTextPurple: { color: colorVars["--color-text-purple"] },
  requiredMark: { color: colorVars["--color-text-warning"] },
});

function archetypeLabel(
  archetype: ErPlacedEntityData["summary"]["archetype"],
  externalAnchor: boolean,
  stateCount: number,
): { text: string; variant: "neutral" | "info" | "success" | "purple" | "orange" } {
  if (externalAnchor) return { text: t("External anchor"), variant: "neutral" };
  if (archetype === "ledger") return { text: t("Ledger"), variant: "success" };
  if (archetype === "extension") return { text: t("Extension"), variant: "purple" };
  if (archetype === "aggregate") return { text: t("Aggregate"), variant: "info" };
  if (archetype === "detail") return { text: t("Detail line"), variant: "neutral" };
  if (archetype === "stateful" && stateCount > 0) {
    return { text: t("{n} states").replace("{n}", String(stateCount)), variant: "info" };
  }
  return { text: t("Master"), variant: "neutral" };
}

export type ErEntityFlowNode = Node<ErPlacedEntityData, "erEntity">;
export type ErDomainFlowNode = Node<ErPlacedDomainData, "erDomain">;
export type ErFlowNode = ErEntityFlowNode | ErDomainFlowNode;

export function ErEntityNodeView({ id, height, data }: NodeProps<ErEntityFlowNode>) {
  const { zoom } = useViewport();
  const updateInternals = useUpdateNodeInternals();
  const {
    summary,
    externalAnchor,
    focal,
    expanded,
    visibleFkRows,
    visibleAttrRows,
    hiddenAttrCount,
    matchedQuery,
    selected,
    highlighted,
    dimmed,
    direction,
    onToggleExpand,
    onFocusEntity,
  } = data;

  const fkKey = visibleFkRows.map((r) => r.name).join(",");
  useEffect(() => {
    updateInternals(id);
  }, [id, fkKey, expanded, direction, height, updateInternals]);

  const cardHeight = height ?? 160;
  const macroMode = zoom < 0.44 && !selected && !focal && !expanded;
  const EntityIcon = iconOf(summary.icon, CubeIcon);
  const hue: CategoricalHue = summary.hue;
  const arch = archetypeLabel(summary.archetype, externalAnchor, summary.stateCount);
  const pkTop = Math.round(headerHeight + sectionDivider + pkRowHeight / 2);
  const fkBaseTop = headerHeight + sectionDivider + pkRowHeight + sectionDivider;

  return (
    <VStack
      gap={0}
      xstyle={[
        styles.entityCard(cardHeight),
        externalAnchor && styles.anchorCard,
        highlighted && styles.cardHighlighted,
        matchedQuery && styles.cardMatched,
        focal && styles.cardFocal,
        selected && styles.cardSelected,
        dimmed && styles.cardDimmed,
      ]}
    >
      {direction === "RIGHT" ? (
        <>
          <Handle id="__pk" type="target" position={Position.Left} isConnectable={false} {...stylex.props(styles.handlePosLeft(pkTop))} />
          <Handle id="__out" type="source" position={Position.Right} isConnectable={false} {...stylex.props(styles.handlePosRight(pkTop))} />
          <Stack aria-hidden="true" xstyle={styles.portDotLeft(pkTop)} />
          {visibleFkRows.map((fk, idx) => {
            const y = Math.round(fkBaseTop + idx * fkRowHeight + fkRowHeight / 2);
            return (
              <Stack key={`port-${fk.name}`}>
                <Handle id={`fk:${fk.name}`} type="source" position={Position.Right} isConnectable={false} {...stylex.props(styles.handlePosRight(y))} />
                <Stack aria-hidden="true" xstyle={styles.portDotRight(y)} />
              </Stack>
            );
          })}
        </>
      ) : (
        <>
          <Handle id="__pk" type="target" position={Position.Top} isConnectable={false} {...stylex.props(styles.handlePosTop(Math.round(entityWidth / 2)))} />
          <Handle id="__out" type="source" position={Position.Bottom} isConnectable={false} {...stylex.props(styles.handlePosBottom(Math.round(entityWidth / 2)))} />
          {visibleFkRows.map((fk, idx) => {
            const x = Math.round(((idx + 1) / (visibleFkRows.length + 1)) * entityWidth);
            return (
              <Handle key={`port-${fk.name}`} id={`fk:${fk.name}`} type="source" position={Position.Bottom} isConnectable={false} {...stylex.props(styles.handlePosBottom(x))} />
            );
          })}
        </>
      )}

      <Stack xstyle={[styles.accentBar, hueAccentStyles[hue], externalAnchor && styles.accentBarMuted]} />

      {macroMode ? (
        <VStack padding={3} gap={1.5} justify="center" xstyle={styles.macroBody}>
          <HStack gap={2} vAlign="center">
            <HStack hAlign="center" vAlign="center" xstyle={[styles.iconTile, hueTileStyles[hue]]}>
              <Icon icon={EntityIcon} size="sm" />
            </HStack>
            <StackItem size="fill" xstyle={styles.minZero}>
              <Text type="body" weight="semibold" maxLines={1}>{summary.title}</Text>
            </StackItem>
            <Badge variant={arch.variant} label={arch.text} />
          </HStack>
          <HStack justify="between" vAlign="center" gap={2}>
            <Text type="supporting" color="secondary" maxLines={1}>{summary.domainTitle}</Text>
            <Text type="supporting" color="secondary" hasTabularNumbers maxLines={1}>
              {`${summary.entity.fields.length} ${t("Fields")} · ${summary.outgoing.length + summary.incoming.length} ${t("Links")}`}
            </Text>
          </HStack>
        </VStack>
      ) : (
        <>
          <HStack paddingInline={3} gap={2} vAlign="center" xstyle={styles.headerBox}>
            <HStack hAlign="center" vAlign="center" xstyle={[styles.iconTile, hueTileStyles[hue]]}>
              <Icon icon={EntityIcon} size="sm" />
            </HStack>
            <StackItem size="fill" xstyle={styles.minZero}>
              <VStack gap={0}>
                <Text type="body" weight="semibold" maxLines={1}>{summary.title}</Text>
                <Text type="supporting" color="secondary" maxLines={1}>
                  {externalAnchor ? `${summary.domainTitle} · ${summary.type}` : summary.type}
                </Text>
              </VStack>
            </StackItem>
            <Badge variant={arch.variant} label={arch.text} />
          </HStack>

          <Stack xstyle={styles.sectionRule} />

          <HStack paddingInline={3} gap={1.5} vAlign="center" xstyle={styles.pkRow}>
            <Icon icon={KeyIcon} size="xsm" color="secondary" />
            <StackItem size="fill" xstyle={styles.minZero}>
              <Text type="supporting" weight="medium" maxLines={1}>{summary.pkFieldTitle}</Text>
            </StackItem>
            <Text type="supporting" color="secondary" hasTabularNumbers maxLines={1}>
              {summary.entity.naming || t("Primary key")}
            </Text>
          </HStack>

          {visibleFkRows.length > 0 && (
            <>
              <Stack xstyle={styles.sectionRule} />
              {visibleFkRows.map((fk) => (
                <HStack key={fk.name} paddingInline={3} gap={1.5} vAlign="center" xstyle={styles.fkRow}>
                  <Icon icon={LinkIcon} size="xsm" color="accent" />
                  <StackItem size="fill" xstyle={styles.minZero}>
                    <HStack gap={1} vAlign="center">
                      <Text type="supporting" maxLines={1}>{fk.title}</Text>
                      {fk.required && <Text type="supporting" weight="semibold" xstyle={styles.requiredMark}>{"*"}</Text>}
                    </HStack>
                  </StackItem>
                  <Text type="supporting" color="secondary" maxLines={1} xstyle={styles.badgeTextAccent}>
                    {`→ ${fk.refTargetTitle ?? fk.badge}`}
                  </Text>
                </HStack>
              ))}
            </>
          )}

          {visibleAttrRows.length > 0 && (
            <>
              <Stack xstyle={styles.sectionRule} />
              {visibleAttrRows.map((attr) => (
                <HStack key={attr.name} paddingInline={3} gap={1.5} vAlign="center" xstyle={styles.attrRow}>
                  <StackItem size="fill" xstyle={styles.minZero}>
                    <HStack gap={1} vAlign="center">
                      <Text type="supporting" color="secondary" maxLines={1}>{attr.title}</Text>
                      {attr.required && <Text type="supporting" xstyle={styles.requiredMark}>{"*"}</Text>}
                    </HStack>
                  </StackItem>
                  <Text
                    type="supporting"
                    color="secondary"
                    hasTabularNumbers
                    maxLines={1}
                    xstyle={[
                      attr.badgeTone === "accent" && styles.badgeTextAccent,
                      attr.badgeTone === "success" && styles.badgeTextSuccess,
                      attr.badgeTone === "warning" && styles.badgeTextWarning,
                      attr.badgeTone === "purple" && styles.badgeTextPurple,
                    ]}
                  >
                    {attr.badge}
                  </Text>
                </HStack>
              ))}
            </>
          )}

          {!externalAnchor && (hiddenAttrCount > 0 || (expanded && summary.attributeRows.length > 4)) && (
            <HStack
              paddingInline={3}
              gap={1}
              vAlign="center"
              justify="between"
              xstyle={styles.expandRow}
              onClick={(event) => {
                event.stopPropagation();
                onToggleExpand(summary.type);
              }}
            >
              <Text type="supporting" color="secondary">
                {expanded ? t("Collapse extra fields") : t("+{count} more fields").replace("{count}", String(hiddenAttrCount))}
              </Text>
              <Icon icon={expanded ? ChevronUpIcon : ChevronDownIcon} size="xsm" color="secondary" />
            </HStack>
          )}

          {!externalAnchor && (
            <>
              <Stack xstyle={styles.sectionRule} />
              <HStack paddingInline={2} justify="between" vAlign="center" xstyle={styles.footerRow}>
                <HStack gap={1.5} vAlign="center" xstyle={styles.minZero}>
                  {summary.actionCount > 0 && <Icon icon={SparklesIcon} size="xsm" color="secondary" />}
                  <Text type="supporting" color="secondary" hasTabularNumbers maxLines={1}>
                    {summary.actionCount > 0
                      ? `${summary.incoming.length} ${t("Inbound")} · ${summary.actionCount} ${t("Actions")}`
                      : `${summary.incoming.length} ${t("Inbound")} · ${summary.entity.fields.length} ${t("Fields")}`}
                  </Text>
                </HStack>
                <IconButton
                  label={t("Focus lineage")}
                  tooltip={t("Focus lineage")}
                  variant="ghost"
                  size="sm"
                  icon={<Icon icon={ArrowsPointingOutIcon} size="xsm" />}
                  onClick={(event) => {
                    event.stopPropagation();
                    onFocusEntity(summary.type);
                  }}
                />
              </HStack>
            </>
          )}
        </>
      )}
    </VStack>
  );
}

export function ErDomainNodeView({ height, data }: NodeProps<ErDomainFlowNode>) {
  const { domain, hubSummaries, selected, highlighted, dimmed, direction, onEnterDomain, onFocusEntity } = data;
  const DomainIcon = iconOf(domain.icon, CubeIcon);
  const cardHeight = height ?? 220;

  return (
    <VStack
      gap={0}
      xstyle={[styles.domainCard(cardHeight), highlighted && styles.cardHighlighted, selected && styles.cardSelected, dimmed && styles.cardDimmed]}
      onDoubleClick={() => onEnterDomain(domain.id)}
    >
      {direction === "RIGHT" ? (
        <>
          <Handle id="in" type="target" position={Position.Left} isConnectable={false} {...stylex.props(styles.handlePosLeft(36))} />
          <Handle id="out" type="source" position={Position.Right} isConnectable={false} {...stylex.props(styles.handlePosRight(36))} />
        </>
      ) : (
        <>
          <Handle id="in" type="target" position={Position.Top} isConnectable={false} {...stylex.props(styles.handlePosTop(Math.round(domainWidth / 2)))} />
          <Handle id="out" type="source" position={Position.Bottom} isConnectable={false} {...stylex.props(styles.handlePosBottom(Math.round(domainWidth / 2)))} />
        </>
      )}

      <Stack xstyle={[styles.accentBar, hueAccentStyles[domain.hue]]} />

      <HStack paddingInline={3} gap={2} vAlign="center" xstyle={styles.domainHeaderBox}>
        <HStack hAlign="center" vAlign="center" xstyle={[styles.domainIconTile, hueTileStyles[domain.hue]]}>
          <Icon icon={DomainIcon} size="sm" />
        </HStack>
        <StackItem size="fill" xstyle={styles.minZero}>
          <VStack gap={0}>
            <Text type="body" weight="semibold" maxLines={1}>{domain.title}</Text>
            <Text type="supporting" color="secondary" hasTabularNumbers maxLines={1}>
              {`${domain.internalEdgeCount} ${t("In-domain")} · ${domain.inboundEdgeCount + domain.outboundEdgeCount} ${t("Cross-domain")}`}
            </Text>
          </VStack>
        </StackItem>
        <Badge variant={domain.hue} label={t("{count} types").replace("{count}", String(domain.entityTypes.length))} />
      </HStack>

      <Stack xstyle={styles.sectionRule} />

      <VStack paddingInline={2} paddingBlock={1.5} gap={0} xstyle={styles.macroBody}>
        {hubSummaries.map((hub) => (
          <HStack
            key={hub.type}
            paddingInline={2}
            gap={2}
            vAlign="center"
            xstyle={styles.hubRow}
            onClick={(event) => {
              event.stopPropagation();
              onFocusEntity(hub.type);
            }}
          >
            <DotMark dot={domain.hue} label={hub.title} decorative />
            <StackItem size="fill" xstyle={styles.minZero}>
              <Text type="supporting" weight="medium" maxLines={1}>{hub.title}</Text>
            </StackItem>
            <Text type="supporting" color="secondary" hasTabularNumbers maxLines={1}>
              {hub.entity.ledger ? t("Ledger") : `${hub.incoming.length + hub.outgoing.length} ${t("Links")}`}
            </Text>
          </HStack>
        ))}
      </VStack>

      <Stack xstyle={styles.sectionRule} />

      <HStack paddingInline={2} justify="between" vAlign="center" xstyle={styles.domainFooterRow}>
        <Text type="supporting" color="secondary" hasTabularNumbers maxLines={1}>
          {domain.ledgerCount > 0
            ? `${domain.ledgerCount} ${t("Ledgers")} · ${domain.lifecycleCount} ${t("Stateful")}`
            : `${domain.lifecycleCount} ${t("Stateful")}`}
        </Text>
        <Button
          label={t("Open domain ER")}
          variant="ghost"
          size="sm"
          endContent={<Icon icon={ArrowRightIcon} size="xsm" />}
          onClick={(event) => {
            event.stopPropagation();
            onEnterDomain(domain.id);
          }}
        />
      </HStack>
    </VStack>
  );
}

export const erNodeTypes = {
  erEntity: ErEntityNodeView,
  erDomain: ErDomainNodeView,
};
