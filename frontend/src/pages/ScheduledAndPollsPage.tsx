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
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { dateText, t } from "../i18n";
import { ActionDialog } from "./ActionDialog";
import { PageTitle, useGutter } from "./frame";

type ScheduledRow = {
  id: string;
  channel?: string;
  by?: string;
  body?: string;
  sendAt?: string;
  state?: string;
};

type PollRow = {
  id: string;
  channel?: string;
  question?: string;
  options?: string[];
  closesAt?: string;
  closed?: boolean;
  votes?: Record<string, unknown>;
};

export function ScheduledAndPollsPage() {
  const gutter = useGutter();
  const toast = useToast();
  const [tab, setTab] = useState<"scheduled" | "polls">("scheduled");
  const scheduled = useRead<Api.RecordPage>("/v1/records/work.scheduledmessage?limit=100");
  const polls = useRead<Api.RecordPage>("/v1/records/work.poll?limit=100");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const [creatingAction, setCreatingAction] = useState<Api.Action | null>(null);
  const [busyId, setBusyId] = useState("");

  const findAction = (schema: string) =>
    catalog.status === "ready" ? catalog.data.find((a) => a.schema === schema) : undefined;

  const createScheduled = findAction("work.scheduledmessage.create");
  const cancelScheduled = findAction("work.scheduledmessage.cancel");
  const createPoll = findAction("work.poll.create");
  const closePoll = findAction("work.poll.close");

  const scheduledRows = scheduled.status === "ready" ? (scheduled.data.records as ScheduledRow[]) : [];
  const pollRows = polls.status === "ready" ? (polls.data.records as PollRow[]) : [];

  const runRowAction = async (action: Api.Action | undefined, id: string, doneMessage: string) => {
    if (!action || busyId) return;
    setBusyId(id);
    try {
      await send(action, id, {});
      reread();
      toast({ body: doneMessage });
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
              title={t("Scheduled & polls")}
              actions={
                <HStack gap={2} vAlign="center">
                  {tab === "scheduled" && createScheduled && (
                    <Button label={t("Schedule message")} variant="primary" size="sm" onClick={() => setCreatingAction(createScheduled)} />
                  )}
                  {tab === "polls" && createPoll && (
                    <Button label={t("New poll")} variant="primary" size="sm" onClick={() => setCreatingAction(createPoll)} />
                  )}
                </HStack>
              }
            >
              <Text type="body" color="secondary">
                {t("Manage queued scheduled messages and live channel polls across your workspace channels.")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center">
              <SegmentedControl size="sm" label={t("Type")} value={tab} onChange={(next) => setTab(next as "scheduled" | "polls")}>
                <SegmentedControlItem value="scheduled" label={`${t("Scheduled messages")} (${scheduledRows.length})`} />
                <SegmentedControlItem value="polls" label={`${t("Polls")} (${pollRows.length})`} />
              </SegmentedControl>
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {tab === "scheduled" ? (
            <VStack gap={4}>
              {scheduled.status === "loading" && <Skeleton height={120} />}
              {scheduled.status === "error" && (
                <Banner status="error" title={t("This list could not be loaded")} description={scheduled.reason} />
              )}
              {scheduled.status === "ready" && scheduledRows.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={t("No scheduled messages")}
                  description={t("Messages queued for future delivery appear here until they are sent or cancelled.")}
                  actions={createScheduled ? <Button label={t("Schedule message")} variant="primary" onClick={() => setCreatingAction(createScheduled)} /> : undefined}
                />
              )}
              {scheduled.status === "ready" && scheduledRows.length > 0 && (
                <Card padding={0}>
                  <List hasDividers aria-label={t("Scheduled messages")}>
                    {scheduledRows.map((item) => (
                      <ListItem
                        key={item.id}
                        label={item.body || item.id}
                        description={[item.channel ? `${t("Channel")}: ${item.channel}` : "", item.sendAt ? dateText(item.sendAt) : ""].filter(Boolean).join(" · ")}
                        endContent={
                          <HStack gap={2} vAlign="center">
                            <Token label={t(item.state || "pending")} color={item.state === "sent" ? "green" : item.state === "cancelled" ? "gray" : "blue"} size="sm" />
                            {cancelScheduled && item.state !== "sent" && item.state !== "cancelled" && (
                              <Button
                                label={t("Cancel")}
                                variant="ghost"
                                size="sm"
                                isLoading={busyId === item.id}
                                onClick={() => void runRowAction(cancelScheduled, item.id, t("Scheduled message cancelled."))}
                              />
                            )}
                          </HStack>
                        }
                      />
                    ))}
                  </List>
                </Card>
              )}
            </VStack>
          ) : (
            <VStack gap={4}>
              {polls.status === "loading" && <Skeleton height={120} />}
              {polls.status === "error" && (
                <Banner status="error" title={t("This list could not be loaded")} description={polls.reason} />
              )}
              {polls.status === "ready" && pollRows.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={t("No polls yet")}
                  description={t("Start a structured team poll in any channel and track votes or close voting here.")}
                  actions={createPoll ? <Button label={t("New poll")} variant="primary" onClick={() => setCreatingAction(createPoll)} /> : undefined}
                />
              )}
              {polls.status === "ready" && pollRows.length > 0 && (
                <Card padding={0}>
                  <List hasDividers aria-label={t("Polls")}>
                    {pollRows.map((poll) => {
                      const opts = Array.isArray(poll.options) ? poll.options.join(" / ") : "";
                      return (
                        <ListItem
                          key={poll.id}
                          label={poll.question || poll.id}
                          description={[poll.channel ? `${t("Channel")}: ${poll.channel}` : "", opts].filter(Boolean).join(" · ")}
                          endContent={
                            <HStack gap={2} vAlign="center">
                              <Token label={poll.closed ? t("Closed") : t("Open")} color={poll.closed ? "gray" : "green"} size="sm" />
                              {closePoll && !poll.closed && (
                                <Button
                                  label={t("Close poll")}
                                  variant="secondary"
                                  size="sm"
                                  isLoading={busyId === poll.id}
                                  onClick={() => void runRowAction(closePoll, poll.id, t("Poll closed."))}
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
          {creatingAction && (
            <ActionDialog
              action={creatingAction}
              heading={t(creatingAction.title)}
              confirm={t(creatingAction.title)}
              id={`msg-${crypto.randomUUID().slice(0, 8)}`}
              onClose={() => setCreatingAction(null)}
              onDone={() => {
                setCreatingAction(null);
                reread();
              }}
            />
          )}
        </LayoutContent>
      }
    />
  );
}
