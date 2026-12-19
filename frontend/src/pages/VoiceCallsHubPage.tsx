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
import { useState } from "react";
import { dismissMissedCall, type MissedCallsView, reasonOf, reread, useRead } from "../host";
import { dateText, t } from "../i18n";
import { PhonePanel } from "../shell/settings/PhonePanel";
import { PageTitle, useGutter } from "./frame";

export function VoiceCallsHubPage() {
  const gutter = useGutter();
  const toast = useToast();
  const [tab, setTab] = useState<"missed" | "lines">("missed");
  const missed = useRead<MissedCallsView>("/v1/voice/missed");
  const [busyId, setBusyId] = useState("");

  const items = missed.status === "ready" ? (missed.data.items ?? []) : [];

  const handleDismiss = async (id: string) => {
    if (busyId) return;
    setBusyId(id);
    try {
      await dismissMissedCall(id);
      reread();
      toast({ body: t("Missed call dismissed.") });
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
            <PageTitle
              title={t("Voice & missed calls")}
              actions={
                <Button
                  label={t("Pair phone")}
                  variant="secondary"
                  size="sm"
                  onClick={() => setTab("lines")}
                />
              }
            >
              <Text type="body" color="secondary">
                {t("Follow up on missed inbound calls and manage your paired phone lines and outbound caller preference.")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center">
              <SegmentedControl size="sm" label={t("Section")} value={tab} onChange={(next) => setTab(next as "missed" | "lines")}>
                <SegmentedControlItem value="missed" label={`${t("Missed calls")} (${items.length})`} />
                <SegmentedControlItem value="lines" label={t("My phone & lines")} />
              </SegmentedControl>
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {tab === "lines" ? (
            <PhonePanel />
          ) : (
            <VStack gap={4}>
              {missed.status === "loading" && <Skeleton height={120} />}
              {missed.status === "error" && (
                <Banner
                  status="info"
                  title={t("Voice gateway status")}
                  description={missed.reason || t("Pair a phone or configure the workspace voice gateway to receive live telephony queues.")}
                  endContent={<Button label={t("My phone & lines")} variant="secondary" size="sm" onClick={() => setTab("lines")} />}
                />
              )}
              {missed.status === "ready" && items.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={t("No missed calls")}
                  description={t("All inbound calls have been answered or handled. Manage your phone pairing and SIM lines in My phone & lines.")}
                  actions={<Button label={t("My phone & lines")} variant="secondary" onClick={() => setTab("lines")} />}
                />
              )}
              {missed.status === "ready" && items.length > 0 && (
                <Card padding={0}>
                  <List hasDividers aria-label={t("Missed calls")}>
                    {items.map((call) => (
                      <ListItem
                        key={call.id}
                        label={call.caller || call.id}
                        description={[call.lineId ? `${t("Line")}: ${call.lineId}` : "", call.at ? dateText(call.at) : ""].filter(Boolean).join(" · ")}
                        endContent={
                          <HStack gap={2} vAlign="center">
                            {call.reason && <Token label={call.reason} color="orange" size="sm" />}
                            <Button
                              label={t("Dismiss")}
                              variant="ghost"
                              size="sm"
                              isLoading={busyId === call.id}
                              onClick={() => void handleDismiss(call.id)}
                            />
                          </HStack>
                        }
                      />
                    ))}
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
