import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useMemo, useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { useRecordHome } from "../recordRoutes";
import { navigate } from "../router";
import { PageTitle, useGutter } from "./frame";
import { SelfAccessPanel } from "./rebac/SelfAccessPanel";

type FollowRow = {
  id: string;
  member?: string;
  target?: string;
  created?: { at?: string };
};

export function FollowingDelegationsPage() {
  const gutter = useGutter();
  const toast = useToast();
  const recordHref = useRecordHome();
  const [tab, setTab] = useState<"following" | "access">("following");
  const me = useRead<Api.MeView>("/v1/me");
  const follows = useRead<Api.RecordPage>("/v1/records/platform.follow?limit=200");
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const [busyId, setBusyId] = useState("");

  const removeAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "platform.follow.remove") : undefined;
  const principalId = me.status === "ready" ? me.data.principalId : "";

  const entityTitles = useMemo(() => {
    const map = new Map<string, string>();
    if (entities.status === "ready") {
      for (const entity of entities.data) map.set(entity.type, entity.title || entity.type);
    }
    return map;
  }, [entities]);

  const myFollows = useMemo(() => {
    if (follows.status !== "ready") return [];
    const all = follows.data.records as FollowRow[];
    return principalId ? all.filter((row) => !row.member || row.member === principalId) : all;
  }, [follows, principalId]);

  const handleUnfollow = async (row: FollowRow) => {
    if (!removeAction || busyId) return;
    setBusyId(row.id);
    try {
      await send(removeAction, row.id, {});
      reread();
      toast({ body: t("Unfollowed record.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusyId("");
    }
  };

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <VStack gap={3}>
            <PageTitle title={t("Following & delegations")}>
              <Text type="body" color="secondary">
                {t("Records you follow for real-time updates, your active workspace roles and temporary colleague delegations.")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center">
              <SegmentedControl size="sm" label={t("View")} value={tab} onChange={(next) => setTab(next as "following" | "access")}>
                <SegmentedControlItem value="following" label={`${t("Following")} (${myFollows.length})`} />
                <SegmentedControlItem value="access" label={t("Access & delegation")} />
              </SegmentedControl>
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {tab === "access" ? (
            <SelfAccessPanel />
          ) : (
            <VStack gap={4}>
              {follows.status === "loading" && <Skeleton height={120} />}
              {follows.status === "error" && (
                <Banner status="error" title={t("This list could not be loaded")} description={follows.reason} />
              )}
              {follows.status === "ready" && myFollows.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={t("No followed records yet")}
                  description={t("Follow any business record from its detail header to track comments, state transitions and updates here.")}
                />
              )}
              {follows.status === "ready" && myFollows.length > 0 && (
                <Card padding={0}>
                  <List hasDividers aria-label={t("Following")}>
                    {myFollows.map((row) => {
                      const rawTarget = String(row.target ?? "");
                      const slash = rawTarget.indexOf("/");
                      const type = slash > 0 ? rawTarget.slice(0, slash) : "";
                      const recordId = slash > 0 ? rawTarget.slice(slash + 1) : rawTarget;
                      const typeLabel = type ? (entityTitles.get(type) ?? type) : t("Record");
                      const href = type && recordId ? recordHref(type, recordId) : "";
                      return (
                        <ListItem
                          key={row.id}
                          label={recordId || row.id}
                          description={`${typeLabel}${type ? ` · ${type}` : ""}`}
                          onClick={href ? () => void navigate(href) : undefined}
                          endContent={
                            <HStack gap={2} vAlign="center">
                              <Token label={typeLabel} color="blue" size="sm" />
                              {href && (
                                <Button
                                  label={t("Open")}
                                  variant="secondary"
                                  size="sm"
                                  onClick={() => void navigate(href)}
                                />
                              )}
                              {removeAction && (
                                <Button
                                  label={t("Unfollow")}
                                  variant="ghost"
                                  size="sm"
                                  isLoading={busyId === row.id}
                                  onClick={() => void handleUnfollow(row)}
                                />
                              )}
                            </HStack>
                          }
                        />
                      );
                    })}
                  </List>
                </Card>
              )}
            </VStack>
          )}
        </LayoutContent>
      }
    />
  );
}
