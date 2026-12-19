import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { Code } from "@astryxdesign/core/Code";
import { Divider } from "@astryxdesign/core/Divider";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Stack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { ScrollableArea } from "@astryxdesign/core/ScrollableArea";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  ArrowRightIcon,
  ArrowsPointingOutIcon,
  ArrowTopRightOnSquareIcon,
  CubeIcon,
  KeyIcon,
  LinkIcon,
  SparklesIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { t } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import { navigate } from "../router";
import { resolveSemanticDot } from "../semantic/palette";
import { DotMark } from "./DotMark";
import type { ErCatalog, ErDomainSummary, ErEntitySummary, ErViewMode } from "./erGraphModel";
import { iconOf } from "./icons";

const hueTileStyles = stylex.create({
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
  drawer: {
    width: 368,
    maxWidth: "100%",
    height: "100%",
    flexShrink: 0,
    boxSizing: "border-box",
    borderLeftWidth: borderVars["--border-width"],
    borderLeftStyle: "solid",
    borderLeftColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-surface"],
  },
  iconTile: { width: 36, height: 36, borderRadius: radiusVars["--radius-element"], flexShrink: 0 },
  minZero: { minWidth: 0, overflow: "hidden" },
  scrollFill: { flexGrow: 1, minHeight: 0 },
  statCell: {
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-muted"],
  },
  fieldRow: {
    borderBottomWidth: borderVars["--border-width"],
    borderBottomStyle: "solid",
    borderBottomColor: colorVars["--color-border"],
  },
  requiredMark: { color: colorVars["--color-text-warning"] },
  accentText: { color: colorVars["--color-text-accent"] },
  successText: { color: colorVars["--color-text-success"] },
  purpleText: { color: colorVars["--color-text-purple"] },
});

type InspectorTab = "relations" | "fields" | "kinetic";

function StatBox({ title, value }: { title: string; value: number }) {
  return (
    <StackItem size="fill">
      <VStack padding={2} gap={0.5} xstyle={styles.statCell}>
        <Text type="supporting" color="secondary">{title}</Text>
        <Text type="body" weight="semibold" hasTabularNumbers>{String(value)}</Text>
      </VStack>
    </StackItem>
  );
}

export function ErGraphInspector({
  catalog,
  entitySummary,
  domainSummary,
  effectiveMode,
  focusType,
  onClose,
  onSelectEntity,
  onFocusEntity,
  onEnterDomain,
}: {
  catalog: ErCatalog;
  entitySummary?: ErEntitySummary;
  domainSummary?: ErDomainSummary;
  effectiveMode: ErViewMode;
  focusType: string;
  onClose: () => void;
  onSelectEntity: (entityType: string) => void;
  onFocusEntity: (entityType: string) => void;
  onEnterDomain: (domainId: string) => void;
}) {
  const [tab, setTab] = useState<InspectorTab>("relations");
  const recordHref = useRecordHref();

  if (entitySummary) {
    const EntityIcon = iconOf(entitySummary.icon, CubeIcon);
    const actions = catalog.actionsByTarget.get(entitySummary.type) ?? [];
    const lifecycle = entitySummary.entity.lifecycle;
    const schemaHref = `/ontology/object-types/${encodeURIComponent(entitySummary.type)}`;
    const liveRecordsHref = recordHref(entitySummary.type);
    const hasLiveRecordsView = !entitySummary.type.startsWith("build.");
    const isAlreadyFocused = effectiveMode === "focus" && focusType === entitySummary.type;

    return (
      <VStack gap={0} xstyle={styles.drawer}>
        <VStack padding={3} gap={2}>
          <HStack gap={2} vAlign="start">
            <HStack hAlign="center" vAlign="center" xstyle={[styles.iconTile, hueTileStyles[entitySummary.hue]]}>
              <Icon icon={EntityIcon} size="md" />
            </HStack>
            <StackItem size="fill" xstyle={styles.minZero}>
              <VStack gap={0.5}>
                <Heading level={3}>{entitySummary.title}</Heading>
                <Text type="supporting" color="secondary"><Code color="secondary">{entitySummary.type}</Code></Text>
              </VStack>
            </StackItem>
            <IconButton label={t("Close")} tooltip={t("Close")} variant="ghost" size="sm" icon={<Icon icon={XMarkIcon} size="sm" />} onClick={onClose} />
          </HStack>

          <HStack gap={1.5} wrap="wrap" vAlign="center">
            <Badge variant={entitySummary.hue} label={entitySummary.domainTitle} />
            {entitySummary.entity.ledger && <Badge variant="success" label={t("Conserved ledger")} />}
            {entitySummary.entity.extends && <Badge variant="purple" label={t("Extension")} />}
            {entitySummary.entity.naming && <Token size="sm" color="gray" label={entitySummary.entity.naming} />}
          </HStack>

          {entitySummary.entity.description && (
            <Text type="supporting" color="secondary">{t(entitySummary.entity.description)}</Text>
          )}

          <HStack gap={1.5} wrap="wrap">
            {!isAlreadyFocused && (
              <Button label={t("Focus lineage")} variant="primary" size="sm" icon={<Icon icon={ArrowsPointingOutIcon} size="xsm" />} onClick={() => onFocusEntity(entitySummary.type)} />
            )}
            {hasLiveRecordsView && (
              <Button label={t("Open records")} variant={isAlreadyFocused ? "primary" : "secondary"} size="sm" icon={<Icon icon={ArrowTopRightOnSquareIcon} size="xsm" />} onClick={() => void navigate(liveRecordsHref)} />
            )}
            <Button label={t("Object schema")} variant="secondary" size="sm" onClick={() => void navigate(schemaHref)} />
          </HStack>

          <SegmentedControl label={t("Details")} size="sm" layout="fill" value={tab} onChange={(next) => setTab(next as InspectorTab)}>
            <SegmentedControlItem value="relations" label={`${t("Topology")} (${entitySummary.incoming.length + entitySummary.outgoing.length})`} />
            <SegmentedControlItem value="fields" label={`${t("Fields")} (${entitySummary.entity.fields.length})`} />
            <SegmentedControlItem value="kinetic" label={`${t("Actions")} (${actions.length})`} />
          </SegmentedControl>
        </VStack>

        <Divider />

        <Stack xstyle={styles.scrollFill}>
          <ScrollableArea axis="block" role="region" label={entitySummary.title} height="100%">
            <VStack padding={3} gap={3}>
              {tab === "relations" && (
                <>
                  <HStack gap={2}>
                    <StatBox title={t("Referenced by")} value={entitySummary.incoming.length} />
                    <StatBox title={t("References")} value={entitySummary.outgoing.length} />
                    <StatBox title={t("Child sets")} value={entitySummary.entity.sets?.length ?? 0} />
                  </HStack>

                  {entitySummary.outgoing.length > 0 && (
                    <VStack gap={1.5}>
                      <Text type="supporting" weight="semibold" color="secondary">{t("Outbound references (Foreign keys)")}</Text>
                      {entitySummary.outgoing.map((rel) => {
                        const dst = catalog.entitiesByType.get(rel.target);
                        return (
                          <ClickableCard key={rel.id} label={`${rel.fieldTitle} → ${dst?.title ?? rel.target}`} padding={2} onClick={() => onSelectEntity(rel.target)}>
                            <HStack justify="between" vAlign="center" gap={2}>
                              <StackItem size="fill" xstyle={styles.minZero}>
                                <VStack gap={0.5}>
                                  <HStack gap={1.5} vAlign="center">
                                    <Icon icon={LinkIcon} size="xsm" color="accent" />
                                    <Text type="supporting" weight="medium" maxLines={1}>{dst?.title ?? rel.target}</Text>
                                  </HStack>
                                  <Text type="supporting" color="secondary" maxLines={1}>{`${rel.fieldTitle} (${rel.fieldName})`}</Text>
                                </VStack>
                              </StackItem>
                              <VStack gap={0.5} hAlign="end">
                                <Badge variant={rel.kind === "extends" ? "purple" : rel.required ? "info" : "neutral"} label={rel.cardinality} />
                                {rel.crossDomain && dst && <Text type="supporting" color="secondary" maxLines={1}>{dst.domainTitle}</Text>}
                              </VStack>
                            </HStack>
                          </ClickableCard>
                        );
                      })}
                    </VStack>
                  )}

                  {entitySummary.incoming.length > 0 && (
                    <VStack gap={1.5}>
                      <Text type="supporting" weight="semibold" color="secondary">{t("Inbound references (Used by)")}</Text>
                      {entitySummary.incoming.map((rel) => {
                        const src = catalog.entitiesByType.get(rel.source);
                        return (
                          <ClickableCard key={rel.id} label={`${src?.title ?? rel.source} → ${rel.fieldTitle}`} padding={2} onClick={() => onSelectEntity(rel.source)}>
                            <HStack justify="between" vAlign="center" gap={2}>
                              <StackItem size="fill" xstyle={styles.minZero}>
                                <VStack gap={0.5}>
                                  <HStack gap={1.5} vAlign="center">
                                    <DotMark dot={src?.hue ?? "blue"} label={src?.title ?? rel.source} decorative />
                                    <Text type="supporting" weight="medium" maxLines={1}>{src?.title ?? rel.source}</Text>
                                  </HStack>
                                  <Text type="supporting" color="secondary" maxLines={1}>{`${t("Via")} ${rel.fieldTitle} (${rel.fieldName})`}</Text>
                                </VStack>
                              </StackItem>
                              <VStack gap={0.5} hAlign="end">
                                <Badge variant={rel.kind === "composition" ? "info" : "neutral"} label={rel.cardinality} />
                                {rel.crossDomain && src && <Text type="supporting" color="secondary" maxLines={1}>{src.domainTitle}</Text>}
                              </VStack>
                            </HStack>
                          </ClickableCard>
                        );
                      })}
                    </VStack>
                  )}

                  {(entitySummary.entity.sets?.length ?? 0) > 0 && (
                    <VStack gap={1.5}>
                      <Text type="supporting" weight="semibold" color="secondary">{t("Aggregated record sets")}</Text>
                      {(entitySummary.entity.sets ?? []).map((set) => {
                        const child = catalog.entitiesByType.get(set.object);
                        const ratioLabel = "1:N";
                        return (
                          <ClickableCard key={set.name} label={`${set.name} → ${child?.title ?? set.object}`} padding={2} onClick={() => { if (child) onSelectEntity(child.type); }}>
                            <HStack justify="between" vAlign="center" gap={2}>
                              <VStack gap={0.5} xstyle={styles.minZero}>
                                <Text type="supporting" weight="medium" maxLines={1}>{child?.title ?? set.object}</Text>
                                <Text type="supporting" color="secondary" maxLines={1}>{`${set.name} · ${set.from}`}</Text>
                              </VStack>
                              <Badge variant="info" label={ratioLabel} />
                            </HStack>
                          </ClickableCard>
                        );
                      })}
                    </VStack>
                  )}

                  {entitySummary.selfRefs.length > 0 && (
                    <VStack gap={1}>
                      <Text type="supporting" weight="semibold" color="secondary">{t("Self-referential hierarchy")}</Text>
                      <HStack gap={1} wrap="wrap">
                        {entitySummary.selfRefs.map((sr) => (
                          <Token key={sr.name} size="sm" color="blue" label={`${sr.title} (${sr.name})`} />
                        ))}
                      </HStack>
                    </VStack>
                  )}

                  {entitySummary.incoming.length === 0 && entitySummary.outgoing.length === 0 && entitySummary.selfRefs.length === 0 && (
                    <Text type="supporting" color="secondary">{t("Standalone object with no foreign-key links.")}</Text>
                  )}
                </>
              )}

              {tab === "fields" && (
                <VStack gap={0}>
                  {entitySummary.entity.ledger && (
                    <VStack paddingBlockEnd={2} gap={1}>
                      <Text type="supporting" weight="semibold" color="secondary">{t("Conservation ledger balances")}</Text>
                      {entitySummary.entity.ledger.balances.map((bal) => (
                        <VStack key={bal.name} padding={2} gap={0.5} xstyle={styles.statCell}>
                          <Text type="supporting" weight="medium">{bal.name}</Text>
                          <Text type="supporting" color="secondary">
                            {`${t("Keys")}: ${bal.keys.join(", ")} · ${t("Measures")}: ${bal.measures.join(", ")}`}
                          </Text>
                        </VStack>
                      ))}
                    </VStack>
                  )}
                  {entitySummary.allFieldRows.map((row) => (
                    <HStack key={row.name} paddingBlock={2} justify="between" vAlign="center" gap={2} xstyle={styles.fieldRow}>
                      <StackItem size="fill" xstyle={styles.minZero}>
                        <VStack gap={0}>
                          <HStack gap={1} vAlign="center">
                            {row.isDisplay && <Icon icon={KeyIcon} size="xsm" color="secondary" />}
                            {row.refTarget && <Icon icon={LinkIcon} size="xsm" color="accent" />}
                            <Text type="supporting" weight="medium" maxLines={1}>{row.title}</Text>
                            {row.required && <Text type="supporting" weight="semibold" xstyle={styles.requiredMark}>{"*"}</Text>}
                          </HStack>
                          <Text type="supporting" color="secondary" maxLines={1}>{row.name}</Text>
                        </VStack>
                      </StackItem>
                      {row.refTarget ? (
                        <Button label={`→ ${row.refTargetTitle ?? row.refTarget}`} variant="ghost" size="sm" onClick={() => onSelectEntity(row.refTarget!)} />
                      ) : (
                        <Text
                          type="supporting"
                          color="secondary"
                          hasTabularNumbers
                          xstyle={[
                            row.badgeTone === "accent" && styles.accentText,
                            row.badgeTone === "success" && styles.successText,
                            row.badgeTone === "purple" && styles.purpleText,
                          ]}
                        >
                          {row.isDisplay ? t("Primary key") : row.badge}
                        </Text>
                      )}
                    </HStack>
                  ))}
                </VStack>
              )}

              {tab === "kinetic" && (
                <>
                  {lifecycle && lifecycle.states.length > 0 && (
                    <VStack gap={1.5}>
                      <HStack justify="between" vAlign="center">
                        <Text type="supporting" weight="semibold" color="secondary">{t("Lifecycle state machine")}</Text>
                        <Text type="supporting" color="secondary"><Code color="secondary">{lifecycle.field}</Code></Text>
                      </HStack>
                      <HStack gap={1.5} wrap="wrap">
                        {lifecycle.states.map((st, idx) => {
                          const dot = resolveSemanticDot(st.name, st.tone, undefined, idx) ?? "neutral";
                          const stateTitle = st.title ? t(st.title) : st.name;
                          return (
                            <Token
                              key={st.name}
                              size="sm"
                              color={st.name === lifecycle.initial ? "blue" : "default"}
                              icon={<DotMark dot={dot} label={stateTitle} decorative />}
                              label={st.name === lifecycle.initial ? `${stateTitle} (${t("Initial")})` : stateTitle}
                            />
                          );
                        })}
                      </HStack>
                    </VStack>
                  )}

                  <VStack gap={1.5}>
                    <Text type="supporting" weight="semibold" color="secondary">{t("Governed business actions")}</Text>
                    {actions.length === 0 ? (
                      <Text type="supporting" color="secondary">{t("No direct business actions declared on this object.")}</Text>
                    ) : (
                      actions.map((act) => (
                        <VStack key={act.schema} padding={2} gap={1} xstyle={styles.statCell}>
                          <HStack justify="between" vAlign="center" gap={2}>
                            <HStack gap={1.5} vAlign="center" xstyle={styles.minZero}>
                              <Icon icon={SparklesIcon} size="xsm" color="accent" />
                              <Text type="supporting" weight="semibold" maxLines={1}>{act.title ? t(act.title) : act.schema}</Text>
                            </HStack>
                            {(act.needsApproval || act.ask) && <Badge variant="warning" label={t("Approvals")} />}
                          </HStack>
                          <Text type="supporting" color="secondary"><Code color="secondary">{act.schema}</Code></Text>
                          {act.description && <Text type="supporting" color="secondary">{t(act.description)}</Text>}
                          {(act.uses?.length ?? 0) > 0 && (
                            <HStack gap={1} wrap="wrap">
                              {(act.uses ?? []).map((proto) => (
                                <Token key={proto} size="sm" color="purple" label={proto} />
                              ))}
                            </HStack>
                          )}
                        </VStack>
                      ))
                    )}
                  </VStack>
                </>
              )}
            </VStack>
          </ScrollableArea>
        </Stack>
      </VStack>
    );
  }

  if (domainSummary) {
    const DomainIcon = iconOf(domainSummary.icon, CubeIcon);
    const domainEntities = domainSummary.entityTypes
      .map((id) => catalog.entitiesByType.get(id))
      .filter((x): x is ErEntitySummary => Boolean(x));
    const outboundBundles = catalog.domainBundles.filter((b) => b.sourceDomain === domainSummary.id);
    const inboundBundles = catalog.domainBundles.filter((b) => b.targetDomain === domainSummary.id);

    return (
      <VStack gap={0} xstyle={styles.drawer}>
        <VStack padding={3} gap={2}>
          <HStack gap={2} vAlign="start">
            <HStack hAlign="center" vAlign="center" xstyle={[styles.iconTile, hueTileStyles[domainSummary.hue]]}>
              <Icon icon={DomainIcon} size="md" />
            </HStack>
            <StackItem size="fill" xstyle={styles.minZero}>
              <VStack gap={0.5}>
                <Heading level={3}>{domainSummary.title}</Heading>
                <Text type="supporting" color="secondary"><Code color="secondary">{domainSummary.id}</Code></Text>
              </VStack>
            </StackItem>
            <IconButton label={t("Close")} tooltip={t("Close")} variant="ghost" size="sm" icon={<Icon icon={XMarkIcon} size="sm" />} onClick={onClose} />
          </HStack>

          <Text type="supporting" color="secondary">{domainSummary.description}</Text>

          <Button
            label={t("Open domain ER")}
            variant="primary"
            size="sm"
            width="100%"
            endContent={<Icon icon={ArrowRightIcon} size="xsm" />}
            onClick={() => onEnterDomain(domainSummary.id)}
          />
        </VStack>

        <Divider />

        <Stack xstyle={styles.scrollFill}>
          <ScrollableArea axis="block" role="region" label={domainSummary.title} height="100%">
            <VStack padding={3} gap={3}>
              <HStack gap={2}>
                <StatBox title={t("Object types")} value={domainSummary.entityTypes.length} />
                <StatBox title={t("In-domain")} value={domainSummary.internalEdgeCount} />
                <StatBox title={t("Cross-domain")} value={domainSummary.inboundEdgeCount + domainSummary.outboundEdgeCount} />
              </HStack>

              {(outboundBundles.length > 0 || inboundBundles.length > 0) && (
                <VStack gap={1.5}>
                  <Text type="supporting" weight="semibold" color="secondary">{t("Cross-domain dependencies")}</Text>
                  {outboundBundles.slice(0, 6).map((b) => {
                    const dst = catalog.domainsById.get(b.targetDomain);
                    return (
                      <ClickableCard key={b.id} label={`${domainSummary.title} → ${dst?.title ?? b.targetDomain}`} padding={2} onClick={() => onEnterDomain(b.targetDomain)}>
                        <HStack justify="between" vAlign="center" gap={2}>
                          <Text type="supporting" weight="medium" maxLines={1}>{`→ ${dst?.title ?? b.targetDomain}`}</Text>
                          <Badge variant="neutral" label={t("{count} links").replace("{count}", String(b.count))} />
                        </HStack>
                      </ClickableCard>
                    );
                  })}
                  {inboundBundles.slice(0, 6).map((b) => {
                    const src = catalog.domainsById.get(b.sourceDomain);
                    return (
                      <ClickableCard key={`in-${b.id}`} label={`${src?.title ?? b.sourceDomain} → ${domainSummary.title}`} padding={2} onClick={() => onEnterDomain(b.sourceDomain)}>
                        <HStack justify="between" vAlign="center" gap={2}>
                          <Text type="supporting" color="secondary" maxLines={1}>{`← ${src?.title ?? b.sourceDomain}`}</Text>
                          <Badge variant="neutral" label={t("{count} links").replace("{count}", String(b.count))} />
                        </HStack>
                      </ClickableCard>
                    );
                  })}
                </VStack>
              )}

              <VStack gap={1.5}>
                <Text type="supporting" weight="semibold" color="secondary">{t("Domain object roster")}</Text>
                {domainEntities.map((ent) => (
                  <ClickableCard key={ent.type} label={ent.title} padding={2} onClick={() => onFocusEntity(ent.type)}>
                    <HStack justify="between" vAlign="center" gap={2}>
                      <StackItem size="fill" xstyle={styles.minZero}>
                        <VStack gap={0}>
                          <Text type="supporting" weight="medium" maxLines={1}>{ent.title}</Text>
                          <Text type="supporting" color="secondary" maxLines={1}>{ent.type}</Text>
                        </VStack>
                      </StackItem>
                      <Text type="supporting" color="secondary" hasTabularNumbers>
                        {`${ent.entity.fields.length} ${t("Fields")} · ${ent.incoming.length + ent.outgoing.length} ${t("Links")}`}
                      </Text>
                    </HStack>
                  </ClickableCard>
                ))}
              </VStack>
            </VStack>
          </ScrollableArea>
        </Stack>
      </VStack>
    );
  }

  return null;
}
