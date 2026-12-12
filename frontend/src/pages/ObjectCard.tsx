import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Icon } from "@astryxdesign/core/Icon";
import { InfoTip } from "@astryxdesign/core/InfoTip";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { MoreMenu } from "@astryxdesign/core/MoreMenu";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { ArrowTopRightOnSquareIcon, DocumentTextIcon, LockClosedIcon, RectangleGroupIcon } from "@heroicons/react/24/outline";
import { useMemo, useState } from "react";
import { type Api, reasonOf, renderRecordPdf, reread, useDocumentRenderBound, useRead } from "../host";
import { t } from "../i18n";
import { useRecordHref } from "../recordRoutes";
import { CodeValue, StatusValue } from "../semantic";
import { isDangerAction, stepIntent, useAct } from "./act";
import { describe, headerStatus } from "./describe";
import { iconOf } from "./icons";
import type { ObjectCardItem } from "./messagesModel";
import { plain, present } from "./values";

export function ObjectCard({
  reference,
  card,
  loading,
  entities,
  actions,
  channelId,
  onPeek,
}: {
  reference: string;
  card?: ObjectCardItem;
  loading?: boolean;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  channelId?: string;
  onPeek?: (type: string, id: string, name?: string) => void;
}) {
  const [rawType, rawId] = reference.split("/");
  const type = card?.type || rawType || "";
  const id = card?.id || rawId || "";
  const toast = useToast();
  const recordHref = useRecordHref();
  const docRenderBound = useDocumentRenderBound();
  const fallbackRead = useRead<Api.RecordView>(!loading && !card && type && id ? `/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(id)}` : null);
  const resolved: ObjectCardItem | undefined = useMemo(() => {
    if (card) return card;
    if (fallbackRead.status === "refused") {
      return { ref: reference, type, id, readable: false, reason: fallbackRead.reason };
    }
    if (fallbackRead.status === "ready") {
      const kept = fallbackRead.data.record as { revision?: number; archived?: boolean } | undefined;
      return {
        ref: reference,
        type,
        id,
        readable: true,
        archived: kept?.archived,
        revision: kept?.revision ?? 0,
        values: Object.fromEntries(Object.entries(fallbackRead.data.values ?? {}).map(([k, v]) => [k, plain(v)])),
        refs: fallbackRead.data.refs,
        restricted: fallbackRead.data.restricted,
        actions: fallbackRead.data.actions,
      };
    }
    return undefined;
  }, [card, fallbackRead, reference, type, id]);

  const entity = useMemo(() => entities.find((entry) => entry.type === type), [entities, type]);
  const described = useMemo(() => (entity ? describe(entity, actions) : undefined), [entity, actions]);
  const act = useAct(described);
  const [failure, setFailure] = useState("");
  const [sendingPdf, setSendingPdf] = useState(false);

  if (loading || (!resolved && fallbackRead.status === "loading")) {
    return (
      <Card padding={3}>
        <Skeleton height={36} index={0} />
      </Card>
    );
  }

  if (!resolved || !resolved.readable) {
    return (
      <Card padding={3}>
        <HStack gap={2} vAlign="center">
          <Icon icon={LockClosedIcon} size="sm" color="secondary" />
          <CodeValue value={reference} size="xs" />
          <Text type="supporting" color="secondary" maxLines={1}>
            {resolved?.reason && resolved.reason !== "forbidden_or_missing" ? resolved.reason : t("You cannot see this record")}
          </Text>
        </HStack>
      </Card>
    );
  }

  const values = resolved.values ?? {};
  const restricted = new Set(resolved.restricted ?? []);
  const title = described ? described.name(values, id) : id;
  const status = described ? headerStatus(described, values, resolved.archived) : undefined;
  const fullHref = recordHref(type, id);
  const glyph = iconOf(entity?.icon, RectangleGroupIcon);

  const summaryFields = described
    ? described.columns
        .filter((field) => field.name !== entity?.display && field.name !== described.lifecycle?.field && !restricted.has(field.name))
        .filter((field) => {
          const val = plain(values[field.name]);
          return val !== undefined && val !== null && val !== "";
        })
        .slice(0, 4)
    : [];

  const revision = resolved.revision ?? 0;
  const currentState = described?.lifecycle ? String(plain(values[described.lifecycle.field]) ?? "") : "";
  const verdicts = new Map((resolved.actions ?? []).map((entry) => [entry.schema, entry]));
  const offeredSteps = described
    ? described.steps.flatMap((step) => {
        const verdict = verdicts.get(step.action.schema);
        return verdict && step.transition.from.includes(currentState) ? [{ step, verdict }] : [];
      })
    : [];
  const primarySteps = offeredSteps.filter((entry) => entry.verdict.allowed).slice(0, 2);
  const overflowSteps = offeredSteps.slice(primarySteps.length);
  const canSendPdf =
    Boolean(channelId) &&
    docRenderBound &&
    Boolean(type) &&
    Boolean(id) &&
    type !== "files.file" &&
    actions.some((entry) => entry.schema === "files.file.render");

  const runStep = (entry: (typeof offeredSteps)[number]) => {
    setFailure("");
    act.run({
      ...stepIntent(described!, entry.step, currentState, { id, revision, name: title }, {
        onRefused: setFailure,
        onDone: () => reread(),
      }),
      prefill: entry.verdict.inputs as Record<string, unknown> | undefined,
    });
  };

  const handleSendPdf = async () => {
    if (!channelId || !canSendPdf || sendingPdf) return;
    setSendingPdf(true);
    setFailure("");
    try {
      await renderRecordPdf({ target: `${type}/${id}`, channel: channelId });
      toast({ body: t("Official PDF sent to conversation") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setSendingPdf(false);
    }
  };

  return (
    <Card padding={3}>
      <VStack gap={2}>
        {failure && <Banner status="error" title={t("Not done")} description={failure} />}
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Icon icon={glyph} size="sm" color="secondary" />
          <StackItem size="fill">
            <HStack gap={1.5} vAlign="center" wrap="wrap">
              {onPeek ? (
                <Button
                  variant="ghost"
                  size="sm"
                  label={title}
                  onClick={() => onPeek(type, id, title)}
                />
              ) : (
                <Link href={fullHref} weight="medium" maxLines={1}>{title}</Link>
              )}
              <CodeValue value={id} size="xs" />
              {entity && <Text type="supporting" color="secondary" maxLines={1}>{t(entity.title)}</Text>}
            </HStack>
          </StackItem>
          <HStack gap={1.5} vAlign="center">
            {status && <StatusValue label={t(status.title)} tone={status.tone} size="xs" appearance="pill" />}
            <Link href={fullHref} aria-label={t("Open full page")}>
              <Icon icon={ArrowTopRightOnSquareIcon} size="sm" color="secondary" />
            </Link>
          </HStack>
        </HStack>

        {summaryFields.length > 0 && (
          <MetadataList>
            {summaryFields.map((field) => {
              const rawVal = plain(values[field.name]);
              const refName = typeof rawVal === "string" ? resolved.refs?.[field.name]?.[rawVal] : undefined;
              const formatted = refName || present(field, values[field.name]);
              return (
                <MetadataListItem key={field.name} label={t(field.title)}>
                  <Text type="supporting" maxLines={1}>{formatted}</Text>
                </MetadataListItem>
              );
            })}
          </MetadataList>
        )}

        {(primarySteps.length > 0 || overflowSteps.length > 0 || canSendPdf) && (
          <HStack gap={1.5} vAlign="center" wrap="wrap">
            {canSendPdf && (
              <Button
                size="sm"
                variant="secondary"
                icon={<Icon icon={DocumentTextIcon} size="sm" />}
                label={t("Send official PDF")}
                isLoading={sendingPdf}
                isDisabled={act.busy || sendingPdf}
                onClick={() => void handleSendPdf()}
              />
            )}
            {primarySteps.map((entry) => {
              const tone = described?.lifecycle?.states.find((s) => s.name === entry.step.transition.to[0])?.tone;
              const danger = isDangerAction(entry.step.action, tone);
              return (
                <HStack key={entry.step.transition.name} gap={1} vAlign="center">
                  <Button
                    size="sm"
                    variant={danger ? "destructive" : "secondary"}
                    label={t(entry.step.transition.title)}
                    isDisabled={act.busy || sendingPdf}
                    onClick={() => runStep(entry)}
                  />
                  {!entry.verdict.allowed && entry.verdict.reason && (
                    <InfoTip label={t(entry.step.transition.title)} content={entry.verdict.reason} />
                  )}
                </HStack>
              );
            })}
            {overflowSteps.length > 0 && (
              <MoreMenu
                size="sm"
                label={t("More actions")}
                items={overflowSteps.map((entry) => ({
                  id: entry.step.action.schema,
                  label: t(entry.step.transition.title),
                  description: entry.verdict.allowed ? undefined : entry.verdict.reason,
                  isDisabled: !entry.verdict.allowed || act.busy || sendingPdf,
                  onClick: () => runStep(entry),
                }))}
              />
            )}
          </HStack>
        )}
        {act.element}
      </VStack>
    </Card>
  );
}
