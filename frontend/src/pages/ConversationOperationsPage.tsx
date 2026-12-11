import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { ClickableCard } from "@astryxdesign/core/ClickableCard";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Grid } from "@astryxdesign/core/Grid";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, LayoutHeader, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { ArrowPathIcon, ChatBubbleLeftRightIcon, LinkIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useMemo, useState } from "react";
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { type Api, reread, useRead } from "../host";
import { t } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import { navigate } from "../router";
import {
  type ChannelScope,
  channelIconOf,
  channelTitle,
  formatLatencyMs,
  formatRate,
  OperationsAttentionQueueCard,
  OperationsHeadlineCards,
  OperationsRecentSummariesSection,
  resolveOperationRefLabel,
  type TimeWindow,
} from "./ConversationOperationsSections";
import { ExternalIMBridgeDialog } from "./ExternalIMBridgeDialog";
import { PageTitle, useGutter } from "./frame";
import { useObjectCards } from "./messagesModel";

const chartTick = { fontSize: "var(--font-size-xs)", fill: "var(--color-text-secondary)" };
const chartGrid = "var(--color-border-subtle)";

const styles = stylex.create({
  chartFrame: { width: "100%", height: 224 },
  channelRow: {
    width: "100%",
    borderTopWidth: 1,
    borderTopStyle: "solid",
    borderTopColor: "var(--color-border-subtle)",
  },
});

type ChartRow = {
  kind: string;
  label: string;
  aiResolved: number;
  humanClosed: number;
  active: number;
  avgPickupMs: number;
  responded: number;
};

export function ConversationOperationsPage() {
  const gutter = useGutter();
  const recordHref = useRecordHref();
  const [windowKey, setWindowKey] = useState<TimeWindow>("7d");
  const [channelScope, setChannelScope] = useState<ChannelScope>("all");
  const [query, setQuery] = useState("");
  const [bridgeOpen, setBridgeOpen] = useState(false);

  const me = useRead<Api.MeView>("/v1/me");
  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const entities = useMemo(
    () => (entitiesRead.status === "ready" ? entitiesRead.data : []),
    [entitiesRead],
  );
  const canManageBridges = useMemo(() => {
    if (me.status !== "ready") return false;
    return me.data.apps.some((entry) => entry.id === "platform" || entry.id === "ai" || entry.id === "build");
  }, [me]);

  const opsPath = useMemo(() => {
    const params = new URLSearchParams({ window: windowKey });
    if (channelScope !== "all") params.set("channel", channelScope);
    return `/v1/ai/conversation-operations?${params.toString()}`;
  }, [channelScope, windowKey]);

  const read = useRead<Api.ConversationOperationsView>(opsPath);
  const data = read.status === "ready" ? read.data : undefined;

  const allRefs = useMemo(() => {
    const out: string[] = [];
    for (const item of data?.attentionQueue ?? []) {
      for (const ref of item.refs ?? []) out.push(ref);
    }
    for (const item of data?.recentSummaries ?? []) {
      for (const ref of item.summaryRefs ?? []) out.push(ref);
    }
    return out;
  }, [data?.attentionQueue, data?.recentSummaries]);

  const objectCardsRead = useObjectCards(allRefs);
  const objectCards = objectCardsRead.status === "ready" ? objectCardsRead.data.cards : undefined;

  const chartData = useMemo<ChartRow[]>(() => {
    if (!data) return [];
    return data.channels.map((ch) => ({
      kind: ch.channelKind,
      label: channelTitle(ch.channelKind),
      aiResolved: ch.aiResolvedCount,
      humanClosed: Math.max(0, ch.closedSessions - ch.aiResolvedCount),
      active: ch.activeSessions,
      avgPickupMs: ch.avgPickupMs,
      responded: ch.respondedSessions,
    }));
  }, [data]);

  const hasChartVolume = useMemo(
    () => chartData.some((row) => row.aiResolved + row.humanClosed + row.active > 0),
    [chartData],
  );

  const needle = query.trim().toLocaleLowerCase();
  const filteredSummaries = useMemo(() => {
    const list = data?.recentSummaries ?? [];
    if (!needle) return list;
    return list.filter((item) => {
      const refLabels = (item.summaryRefs ?? []).map(
        (ref) => resolveOperationRefLabel(ref, entities, objectCards)?.label ?? ref,
      );
      const hay = [item.counterparty ?? "", item.summary, item.sessionId, ...(item.summaryRefs ?? []), ...refLabels]
        .join(" ")
        .toLocaleLowerCase();
      return hay.includes(needle);
    });
  }, [data?.recentSummaries, entities, needle, objectCards]);

  return (
    <>
      <Layout
        height="fill"
        padding={gutter}
        contentWidth={1320}
        header={
          <LayoutHeader>
            <VStack gap={3}>
              <PageTitle
                title={t("Service operations")}
                actions={
                  <HStack gap={2} wrap="wrap" vAlign="center">
                    <SegmentedControl
                      size="sm"
                      label={t("Service operations")}
                      value={windowKey}
                      onChange={(next) => setWindowKey(next as TimeWindow)}
                    >
                      <SegmentedControlItem value="24h" label={t("24h")} />
                      <SegmentedControlItem value="7d" label={t("7d")} />
                      <SegmentedControlItem value="30d" label={t("30d")} />
                      <SegmentedControlItem value="all" label={t("All time")} />
                    </SegmentedControl>
                    {canManageBridges && (
                      <Button
                        size="sm"
                        variant="secondary"
                        icon={<Icon icon={LinkIcon} size="sm" />}
                        label={t("External IM bridges")}
                        onClick={() => setBridgeOpen(true)}
                      />
                    )}
                    <Button
                      size="sm"
                      variant="secondary"
                      icon={<Icon icon={ChatBubbleLeftRightIcon} size="sm" />}
                      label={t("Webchat portal")}
                      onClick={() => void navigate("/webchat")}
                    />
                    <Button
                      size="sm"
                      variant="ghost"
                      icon={<Icon icon={ArrowPathIcon} size="sm" />}
                      label={t("Refresh")}
                      onClick={reread}
                    />
                  </HStack>
                }
              />

              <SegmentedControl
                size="sm"
                label={t("All channels")}
                value={channelScope}
                onChange={(next) => setChannelScope(next as ChannelScope)}
              >
                <SegmentedControlItem value="all" icon={<Icon icon={channelIconOf("all")} size="sm" />} label={t("All channels")} />
                <SegmentedControlItem value="voice" icon={<Icon icon={channelIconOf("voice")} size="sm" />} label={t("Voice desk")} />
                <SegmentedControlItem value="webchat" icon={<Icon icon={channelIconOf("webchat")} size="sm" />} label={t("Webchat")} />
                <SegmentedControlItem value="wecom" icon={<Icon icon={channelIconOf("wecom")} size="sm" />} label={t("WeCom")} />
                <SegmentedControlItem value="feishu" icon={<Icon icon={channelIconOf("feishu")} size="sm" />} label={t("Feishu")} />
                <SegmentedControlItem value="dingtalk" icon={<Icon icon={channelIconOf("dingtalk")} size="sm" />} label={t("DingTalk")} />
                <SegmentedControlItem value="webhook" icon={<Icon icon={channelIconOf("webhook")} size="sm" />} label={t("Generic webhook")} />
                <SegmentedControlItem value="messages" icon={<Icon icon={channelIconOf("messages")} size="sm" />} label={t("Internal IM")} />
              </SegmentedControl>
            </VStack>
          </LayoutHeader>
        }
        content={
          <LayoutContent isScrollable>
            <VStack gap={4}>
              {read.status === "loading" && !data && (
                <VStack gap={3}>
                  <Grid columns={{ minWidth: 220, max: 4 }} gap={3}>
                    <Skeleton height={108} index={0} />
                    <Skeleton height={108} index={1} />
                    <Skeleton height={108} index={2} />
                    <Skeleton height={108} index={3} />
                  </Grid>
                  <Skeleton height={240} index={4} />
                  <Skeleton height={160} index={5} />
                </VStack>
              )}

              {(read.status === "error" || read.status === "refused") && (
                <Banner
                  status="error"
                  title={t("Omnichannel operations could not be loaded")}
                  description={read.reason}
                  endContent={<Button size="sm" variant="ghost" label={t("Retry")} onClick={reread} />}
                />
              )}

              {data && (
                <>
                  <OperationsHeadlineCards data={data} />

                  <Grid columns={{ minWidth: 380, repeat: "fit" }} gap={4}>
                    <Card padding={3}>
                      <VStack gap={3}>
                        <HStack hAlign="between" vAlign="center" wrap="wrap">
                          <Heading level={4} accessibilityLevel={2}>{t("Resolution breakdown by channel")}</Heading>
                          <HStack gap={1.5} wrap="wrap">
                            <Token size="sm" color="green" label={t("AI resolved")} />
                            <Token size="sm" color="blue" label={t("Human assisted")} />
                            <Token size="sm" color="orange" label={t("In progress")} />
                          </HStack>
                        </HStack>
                        {!hasChartVolume ? (
                          <EmptyState
                            headingLevel={3}
                            title={t("No conversations in this window")}
                            description={t("Start a webchat, external IM simulation, or voice session to see live service metrics.")}
                          />
                        ) : (
                          <HStack xstyle={styles.chartFrame}>
                            <ResponsiveContainer width="100%" height="100%">
                              <BarChart data={chartData} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
                                <CartesianGrid horizontal vertical={false} stroke={chartGrid} />
                                <XAxis dataKey="label" tick={chartTick} axisLine={false} tickLine={false} interval={0} />
                                <YAxis tick={chartTick} axisLine={false} tickLine={false} width={32} allowDecimals={false} />
                                <Tooltip
                                  cursor={{ fill: chartGrid }}
                                  content={({ active, payload }) => {
                                    const row = active && payload?.[0] ? (payload[0].payload as ChartRow) : undefined;
                                    if (!row) return null;
                                    return (
                                      <Card padding={2}>
                                        <VStack gap={0.5}>
                                          <Text weight="semibold">{row.label}</Text>
                                          <Text type="supporting" color="secondary" hasTabularNumbers>
                                            {`${t("AI resolved")}: ${row.aiResolved} · ${t("Human assisted")}: ${row.humanClosed} · ${t("In progress")}: ${row.active}`}
                                          </Text>
                                          <Text type="supporting" color="secondary" hasTabularNumbers>
                                            {`${t("Avg pickup latency")}: ${formatLatencyMs(row.avgPickupMs, row.responded > 0)}`}
                                          </Text>
                                        </VStack>
                                      </Card>
                                    );
                                  }}
                                />
                                <Bar
                                  dataKey="aiResolved"
                                  stackId="sessions"
                                  fill="var(--color-data-categorical-green)"
                                  cursor="pointer"
                                  onClick={(entry) => setChannelScope((entry.payload as ChartRow).kind as ChannelScope)}
                                />
                                <Bar
                                  dataKey="humanClosed"
                                  stackId="sessions"
                                  fill="var(--color-data-categorical-blue)"
                                  cursor="pointer"
                                  onClick={(entry) => setChannelScope((entry.payload as ChartRow).kind as ChannelScope)}
                                />
                                <Bar
                                  dataKey="active"
                                  stackId="sessions"
                                  fill="var(--color-data-categorical-orange)"
                                  radius={[4, 4, 0, 0]}
                                  cursor="pointer"
                                  onClick={(entry) => setChannelScope((entry.payload as ChartRow).kind as ChannelScope)}
                                />
                              </BarChart>
                            </ResponsiveContainer>
                          </HStack>
                        )}
                      </VStack>
                    </Card>

                    <Card padding={3}>
                      <VStack gap={2}>
                        <HStack hAlign="between" vAlign="center">
                          <Heading level={4} accessibilityLevel={2}>{t("Channel service matrix")}</Heading>
                          {channelScope !== "all" && (
                            <Button
                              size="sm"
                              variant="ghost"
                              label={t("Clear channel filter")}
                              onClick={() => setChannelScope("all")}
                            />
                          )}
                        </HStack>
                        <VStack gap={1.5}>
                          {data.channels.map((ch, idx) => {
                            const selected = channelScope === ch.channelKind;
                            const ChIcon = channelIconOf(ch.channelKind);
                            return (
                              <ClickableCard
                                key={ch.channelKind}
                                label={channelTitle(ch.channelKind)}
                                padding={2}
                                xstyle={idx > 0 ? styles.channelRow : undefined}
                                onClick={() =>
                                  setChannelScope((cur) => (cur === ch.channelKind ? "all" : (ch.channelKind as ChannelScope)))
                                }
                              >
                                <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                                  <HStack gap={1.5} vAlign="center" wrap="wrap">
                                    <Icon icon={ChIcon} size="sm" color="secondary" />
                                    <Text weight={selected ? "semibold" : "medium"}>{channelTitle(ch.channelKind)}</Text>
                                    <Badge variant={selected ? "success" : "neutral"} label={String(ch.totalSessions)} />
                                    {!ch.bridgeEnabled && <Badge variant="warning" label={t("Bridge paused")} />}
                                    {ch.pendingHandoffCount > 0 && (
                                      <Badge variant="warning" label={`${ch.pendingHandoffCount} ${t("Waiting for specialist")}`} />
                                    )}
                                    {(ch.outboundFailedCount ?? 0) > 0 && (
                                      <Badge
                                        variant="error"
                                        label={t("{failed} delivery failures").replace("{failed}", String(ch.outboundFailedCount))}
                                      />
                                    )}
                                  </HStack>
                                  <HStack gap={2} vAlign="center" wrap="wrap">
                                    <Text type="supporting" color="secondary" hasTabularNumbers>
                                      {t("Pickup {latency}").replace(
                                        "{latency}",
                                        formatLatencyMs(ch.avgPickupMs, ch.respondedSessions > 0),
                                      )}
                                    </Text>
                                    <Token
                                      size="sm"
                                      color="green"
                                      label={`AI ${ch.closedSessions > 0 ? formatRate(ch.aiResolutionRate) : "—"}`}
                                    />
                                    <Token
                                      size="sm"
                                      color="blue"
                                      label={`${t("Human takeover rate")} ${ch.totalSessions > 0 ? formatRate(ch.humanTakeoverRate) : "—"}`}
                                    />
                                  </HStack>
                                </HStack>
                              </ClickableCard>
                            );
                          })}
                        </VStack>
                      </VStack>
                    </Card>
                  </Grid>

                  <OperationsAttentionQueueCard
                    items={data.attentionQueue ?? []}
                    pendingHandoffCount={data.pendingHandoffCount}
                    entities={entities}
                    cards={objectCards}
                    recordHref={recordHref}
                  />

                  <OperationsRecentSummariesSection
                    items={filteredSummaries}
                    query={query}
                    onQueryChange={setQuery}
                    entities={entities}
                    cards={objectCards}
                    recordHref={recordHref}
                  />
                </>
              )}
            </VStack>
          </LayoutContent>
        }
      />

      {bridgeOpen && <ExternalIMBridgeDialog onClose={() => setBridgeOpen(false)} />}
    </>
  );
}
