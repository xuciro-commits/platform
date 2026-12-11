import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Grid } from "@astryxdesign/core/Grid";
import { Icon, type IconType } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { ProgressBar } from "@astryxdesign/core/ProgressBar";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import {
  BookOpenIcon,
  ChatBubbleLeftEllipsisIcon,
  DocumentTextIcon,
  PaperClipIcon,
  SparklesIcon,
} from "@heroicons/react/24/outline";
import type { Api } from "../host";
import { t } from "../i18n";
import { navigate } from "../router";
import { formatTenantNumber, TemporalValue } from "../semantic";
import { channelKindIcon } from "./channelIcons";
import { iconOf } from "./icons";
import type { ObjectCardItem } from "./messagesModel";
import { plain } from "./values";

export type TimeWindow = "24h" | "7d" | "30d" | "all";
export type ChannelScope = "all" | "voice" | "webchat" | "wecom" | "feishu" | "dingtalk" | "webhook" | "messages";

export function channelTitle(kind: string): string {
  switch (kind) {
    case "voice":
      return t("Voice desk");
    case "webchat":
      return t("Webchat");
    case "wecom":
      return t("WeCom");
    case "feishu":
      return t("Feishu");
    case "dingtalk":
      return t("DingTalk");
    case "webhook":
      return t("Generic webhook");
    case "messages":
      return t("Internal IM");
    default:
      return kind;
  }
}

export function channelIconOf(kind: string): IconType {
  return channelKindIcon(kind);
}

export function channelHue(kind: string): "blue" | "green" | "purple" | "orange" | undefined {
  switch (kind) {
    case "voice":
      return "purple";
    case "webchat":
      return "blue";
    case "wecom":
    case "feishu":
    case "dingtalk":
      return "green";
    case "webhook":
      return "orange";
    default:
      return undefined;
  }
}

export function formatLatencyMs(ms: number, hasSample = true): string {
  if (!hasSample || ms <= 0) return "—";
  if (ms < 1000) return `${formatTenantNumber(Math.max(0, ms), { maximumFractionDigits: 0 })} ms`;
  if (ms < 60_000) return `${formatTenantNumber(ms / 1000, { minimumFractionDigits: 1, maximumFractionDigits: 1 })} s`;
  const mins = Math.floor(ms / 60_000);
  const secs = Math.round((ms % 60_000) / 1000);
  return `${mins}m ${secs}s`;
}

export function formatRate(rate: number): string {
  return `${formatTenantNumber(rate, { minimumFractionDigits: 0, maximumFractionDigits: 1 })}%`;
}

export function resolveOperationRefLabel(
  ref: string,
  entities: Api.EntityInfo[],
  cards?: Record<string, ObjectCardItem>,
): { typ: string; id: string; glyph: IconType; label: string } | null {
  const [typ, id] = ref.split("/");
  if (!typ || !id) return null;
  const entity = entities.find((entry) => entry.type === typ);
  const card = cards?.[ref];
  const fallbackIcon =
    typ === "knowledge.document" ? BookOpenIcon : typ === "platform.file" ? PaperClipIcon : DocumentTextIcon;
  const glyph = iconOf(entity?.icon, fallbackIcon);
  const typeLabel = entity ? t(entity.title) : typ === "knowledge.document" ? t("Document") : "";

  let recordTitle = id;
  if (card?.readable && card.values) {
    const candidates = [entity?.display, "title", "fullname", "name", "subject", "number", "code"].filter(
      (key): key is string => Boolean(key),
    );
    for (const key of candidates) {
      const raw = plain(card.values[key]);
      if (typeof raw === "string" && raw.trim() !== "") {
        recordTitle = raw.trim();
        break;
      }
    }
  }
  const label = typeLabel && recordTitle !== typeLabel ? `${typeLabel} · ${recordTitle}` : recordTitle;
  return { typ, id, glyph, label };
}

function OperationRefBadges({
  refs,
  entities,
  cards,
  recordHref,
}: {
  refs?: string[];
  entities: Api.EntityInfo[];
  cards?: Record<string, ObjectCardItem>;
  recordHref: (type: string, id?: string) => string;
}) {
  if (!refs || refs.length === 0) return null;
  const seen = new Set<string>();
  const resolved = refs.flatMap((ref) => {
    const info = resolveOperationRefLabel(ref, entities, cards);
    if (!info || seen.has(info.label)) return [];
    seen.add(info.label);
    return [{ ref, href: recordHref(info.typ, info.id), glyph: info.glyph, label: info.label }];
  });
  if (resolved.length === 0) return null;
  return (
    <HStack gap={1.5} wrap="wrap" vAlign="center">
      {resolved.map((item) => (
        <Token
          key={item.ref}
          size="sm"
          href={item.href}
          icon={<Icon icon={item.glyph} size="xsm" />}
          label={item.label}
        />
      ))}
    </HStack>
  );
}

export function OperationsHeadlineCards({ data }: { data: Api.ConversationOperationsView }) {
  return (
    <Grid columns={{ minWidth: 220, max: 4 }} gap={3}>
      <Card padding={3}>
        <VStack gap={2}>
          <HStack hAlign="between" vAlign="center">
            <Text type="label" color="secondary">{t("Avg pickup latency")}</Text>
            {data.respondedSessions > 0 && data.p95PickupMs > 0 && (
              <Badge
                variant={data.avgPickupMs <= 5000 ? "success" : "neutral"}
                label={`P95 ${formatLatencyMs(data.p95PickupMs)}`}
              />
            )}
          </HStack>
          <Heading level={2}>
            {formatLatencyMs(data.avgPickupMs, data.respondedSessions > 0)}
          </Heading>
          <Text type="supporting" color="secondary" hasTabularNumbers>
            {t("P95 {latency} · {count} answered")
              .replace("{latency}", formatLatencyMs(data.p95PickupMs, data.respondedSessions > 0))
              .replace("{count}", formatTenantNumber(data.respondedSessions))}
          </Text>
        </VStack>
      </Card>

      <Card padding={3}>
        <VStack gap={2}>
          <HStack hAlign="between" vAlign="center">
            <Text type="label" color="secondary">{t("AI resolution rate")}</Text>
            <Token size="sm" color="green" label={t("AI autonomous")} />
          </HStack>
          <Heading level={2}>
            {data.closedSessions > 0 ? formatRate(data.aiResolutionRate) : "—"}
          </Heading>
          <ProgressBar
            value={data.closedSessions > 0 ? data.aiResolutionRate : 0}
            max={100}
            variant="success"
            label={t("AI resolution rate")}
            isLabelHidden
          />
          <Text type="supporting" color="secondary" hasTabularNumbers>
            {t("{resolved} of {closed} closed · {rag} knowledge hits")
              .replace("{resolved}", formatTenantNumber(data.aiResolvedCount))
              .replace("{closed}", formatTenantNumber(data.closedSessions))
              .replace("{rag}", formatTenantNumber(data.knowledgeAssistedCount))}
          </Text>
        </VStack>
      </Card>

      <Card padding={3}>
        <VStack gap={2}>
          <HStack hAlign="between" vAlign="center">
            <Text type="label" color="secondary">{t("Human takeover rate")}</Text>
            {data.pendingHandoffCount > 0 && (
              <Badge variant="warning" label={`${data.pendingHandoffCount} ${t("Waiting for specialist")}`} />
            )}
          </HStack>
          <Heading level={2}>
            {data.totalSessions > 0 ? formatRate(data.humanTakeoverRate) : "—"}
          </Heading>
          <ProgressBar
            value={data.totalSessions > 0 ? data.humanTakeoverRate : 0}
            max={100}
            variant={data.pendingHandoffCount > 0 ? "warning" : undefined}
            label={t("Human takeover rate")}
            isLabelHidden
          />
          <Text type="supporting" color="secondary" hasTabularNumbers>
            {t("{takeover} of {total} sessions · {waiting} waiting")
              .replace("{takeover}", formatTenantNumber(data.humanTakeoverCount))
              .replace("{total}", formatTenantNumber(data.totalSessions))
              .replace("{waiting}", formatTenantNumber(data.pendingHandoffCount))}
          </Text>
        </VStack>
      </Card>

      <Card padding={3}>
        <VStack gap={2}>
          <HStack hAlign="between" vAlign="center">
            <Text type="label" color="secondary">{t("Omnichannel sessions")}</Text>
            {data.pendingConfirmCount > 0 ? (
              <Badge variant="warning" label={`${data.pendingConfirmCount} ${t("Pending confirmation")}`} />
            ) : (
              <Icon icon={SparklesIcon} size="sm" color="secondary" />
            )}
          </HStack>
          <Heading level={2}>
            {formatTenantNumber(data.totalSessions)}
          </Heading>
          <Text type="supporting" color="secondary" hasTabularNumbers>
            {t("{active} active · {closed} closed · {hydrated} hydrated")
              .replace("{active}", formatTenantNumber(data.activeSessions))
              .replace("{closed}", formatTenantNumber(data.closedSessions))
              .replace("{hydrated}", formatTenantNumber(data.hydratedCount))}
          </Text>
        </VStack>
      </Card>
    </Grid>
  );
}

export function OperationsAttentionQueueCard({
  items,
  pendingHandoffCount,
  entities,
  cards,
  recordHref,
}: {
  items: Api.ActiveConversationItem[];
  pendingHandoffCount: number;
  entities: Api.EntityInfo[];
  cards?: Record<string, ObjectCardItem>;
  recordHref: (type: string, id?: string) => string;
}) {
  if (items.length === 0) return null;
  return (
    <Card padding={3}>
      <VStack gap={3}>
        <HStack gap={2} vAlign="center">
          <Heading level={4} accessibilityLevel={2}>{t("Live attention queue")}</Heading>
          <Badge variant={pendingHandoffCount > 0 ? "warning" : "neutral"} label={String(items.length)} />
        </HStack>
        <VStack gap={2}>
          {items.map((item) => (
            <Card key={item.sessionId} padding={3}>
              <VStack gap={1.5}>
                <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                  <HStack gap={1.5} vAlign="center" wrap="wrap">
                    <Token
                      size="sm"
                      color={channelHue(item.channelKind)}
                      icon={<Icon icon={channelIconOf(item.channelKind)} size="xsm" />}
                      label={channelTitle(item.channelKind)}
                    />
                    <Text weight="semibold">{item.counterparty || item.sessionId}</Text>
                    {item.controller === "handoff" ? (
                      <Badge variant="warning" label={t("Waiting for specialist")} />
                    ) : item.controller === "human" ? (
                      <Token size="sm" color="blue" label={t("Human · AI copilot")} />
                    ) : (
                      <Token size="sm" color="green" label={t("AI auto-reply")} />
                    )}
                    {(item.pendingConfirmCount ?? 0) > 0 && (
                      <Badge variant="warning" label={`${item.pendingConfirmCount} ${t("Pending confirmation")}`} />
                    )}
                    <TemporalValue value={item.updatedAt} kind="datetime" mode="relative" size="xs" surface="inline" />
                  </HStack>
                  {item.channelId && (
                    <Button
                      size="sm"
                      variant={item.controller === "handoff" ? "primary" : "secondary"}
                      icon={<Icon icon={ChatBubbleLeftEllipsisIcon} size="sm" />}
                      label={t("Open conversation")}
                      onClick={() => void navigate(`/messages/channels?channel=${encodeURIComponent(item.channelId!)}`)}
                    />
                  )}
                </HStack>
                {(item.handoffBrief || item.lastUtterance) && (
                  <Text color="secondary" maxLines={2}>{item.handoffBrief || item.lastUtterance}</Text>
                )}
                <OperationRefBadges refs={item.refs} entities={entities} cards={cards} recordHref={recordHref} />
              </VStack>
            </Card>
          ))}
        </VStack>
      </VStack>
    </Card>
  );
}

export function OperationsRecentSummariesSection({
  items,
  query,
  onQueryChange,
  entities,
  cards,
  recordHref,
}: {
  items: Api.ArchivedConversationItem[];
  query: string;
  onQueryChange: (next: string) => void;
  entities: Api.EntityInfo[];
  cards?: Record<string, ObjectCardItem>;
  recordHref: (type: string, id?: string) => string;
}) {
  return (
    <VStack gap={3}>
      <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
        <HStack gap={2} vAlign="center">
          <Heading level={4} accessibilityLevel={2}>{t("Recent closed summaries")}</Heading>
          <Badge variant="neutral" label={String(items.length)} />
        </HStack>
        <TextInput
          label={t("Recent closed summaries")}
          isLabelHidden
          placeholder={t("Filter summaries, customers, or record IDs…")}
          value={query}
          onChange={onQueryChange}
        />
      </HStack>

      {items.length === 0 ? (
        <EmptyState
          headingLevel={3}
          title={t("No closed conversation summaries yet")}
          description={t("Closed voice, webchat, and external IM sessions automatically archive structured L3 summaries here and onto linked customer timelines.")}
        />
      ) : (
        <VStack gap={2}>
          {items.map((item) => (
            <Card key={`${item.sessionId}-${item.closedAt}`} padding={3}>
              <VStack gap={2}>
                <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                  <HStack gap={1.5} vAlign="center" wrap="wrap">
                    <Token
                      size="sm"
                      color={channelHue(item.channelKind)}
                      icon={<Icon icon={channelIconOf(item.channelKind)} size="xsm" />}
                      label={channelTitle(item.channelKind)}
                    />
                    <Text weight="semibold">{item.counterparty || item.sessionId}</Text>
                    <Token
                      size="sm"
                      color={item.resolutionMode === "ai" ? "green" : "blue"}
                      label={item.resolutionMode === "ai" ? t("AI resolved") : t("Human assisted")}
                    />
                    {item.hasPickup && item.pickupMs > 0 && (
                      <Token size="sm" label={t("Pickup {latency}").replace("{latency}", formatLatencyMs(item.pickupMs))} />
                    )}
                    <Badge variant="neutral" label={t("{count} turns").replace("{count}", String(item.turnCount))} />
                  </HStack>
                  <HStack gap={2} vAlign="center">
                    <TemporalValue value={item.closedAt} kind="datetime" mode="relative" size="xs" surface="inline" />
                    {item.channelId && (
                      <Button
                        size="sm"
                        variant="secondary"
                        icon={<Icon icon={ChatBubbleLeftEllipsisIcon} size="sm" />}
                        label={t("Open conversation")}
                        onClick={() => void navigate(`/messages/channels?channel=${encodeURIComponent(item.channelId!)}`)}
                      />
                    )}
                  </HStack>
                </HStack>
                <Text>{item.summary}</Text>
                <OperationRefBadges refs={item.summaryRefs} entities={entities} cards={cards} recordHref={recordHref} />
              </VStack>
            </Card>
          ))}
        </VStack>
      )}
    </VStack>
  );
}
