import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { ActionDialog } from "./ActionDialog";
import { PageTitle, useGutter } from "./frame";

type SwitchRow = { id: string; suspended?: boolean; by?: string; reason?: string; revision?: number };
type AgentRunRow = { id: string; title?: string; agent?: string; goal?: string; state?: string; revision?: number };
type WorkerRow = { id: string; name?: string };

export function AgentControlCenterPage() {
  const gutter = useGutter();
  const toast = useToast();
  const [tab, setTab] = useState<"runs" | "workers">("runs");
  const switches = useRead<Api.RecordPage>("/v1/records/agent.switch?limit=10");
  const runs = useRead<Api.RecordPage>("/v1/records/agent.run?limit=100");
  const workers = useRead<Api.RecordPage>("/v1/records/agent.worker?limit=100");
  const catalog = useRead<Api.Action[]>("/v1/actions");

  const [reason, setReason] = useState("");
  const [busyId, setBusyId] = useState("");
  const [registeringWorker, setRegisteringWorker] = useState(false);

  const findAction = (schema: string) =>
    catalog.status === "ready" ? catalog.data.find((a) => a.schema === schema) : undefined;

  const suspendAction = findAction("agent.suspend");
  const resumeAction = findAction("agent.resume");
  const cancelRunAction = findAction("agent.run.cancel");
  const workerKeyAction = findAction("agent.delegation.worker-key");

  const switchRow = switches.status === "ready" ? ((switches.data.records as SwitchRow[])[0] ?? null) : null;
  const isSuspended = Boolean(switchRow?.suspended);
  const runRows = runs.status === "ready" ? (runs.data.records as AgentRunRow[]) : [];
  const workerRows = workers.status === "ready" ? (workers.data.records as WorkerRow[]) : [];

  const toggleKillSwitch = async () => {
    const act = isSuspended ? resumeAction : suspendAction;
    if (!act || busyId) return;
    setBusyId("switch");
    try {
      const targetId = switchRow?.id || "global";
      const payload = isSuspended ? {} : (reason.trim() ? { reason: reason.trim() } : {});
      await send(act, targetId, payload, switchRow?.revision);
      reread();
      setReason("");
      toast({ body: isSuspended ? t("Autonomous agents resumed.") : t("Emergency kill switch activated: all agents suspended.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusyId("");
    }
  };

  const handleCancelRun = async (row: AgentRunRow) => {
    if (!cancelRunAction || busyId) return;
    setBusyId(row.id);
    try {
      await send(cancelRunAction, row.id, {}, row.revision);
      reread();
      toast({ body: t("Agent run stopped.") });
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
              title={t("Control & kill switch")}
              actions={
                workerKeyAction ? (
                  <Button label={t("Register external worker")} variant="secondary" size="sm" onClick={() => setRegisteringWorker(true)} />
                ) : undefined
              }
            >
              <Text type="body" color="secondary">
                {t("Supervise live autonomous agent runs, manage external autoloop workers and enforce the workspace-wide emergency kill switch.")}
              </Text>
            </PageTitle>
            <Card padding={3}>
              <HStack gap={3} vAlign="center" wrap="wrap">
                <Token
                  label={isSuspended ? t("Kill switch engaged (Suspended)") : t("Agents operational")}
                  color={isSuspended ? "red" : "green"}
                  size="sm"
                />
                <StackItem size="fill">
                  <Text type="supporting" color="secondary">
                    {isSuspended
                      ? `${t("All autonomous agent executions are halted.")}${switchRow?.reason ? ` (${switchRow.reason})` : ""}`
                      : t("Engage the tenant kill switch to immediately freeze all background agent delegations and tool executions.")}
                  </Text>
                </StackItem>
                {!isSuspended && suspendAction && (
                  <TextInput
                    label={t("Reason")}
                    isLabelHidden
                    value={reason}
                    onChange={setReason}
                    placeholder={t("Suspension reason (optional)")}
                  />
                )}
                {(isSuspended ? resumeAction : suspendAction) && (
                  <Button
                    label={isSuspended ? t("Resume agents") : t("Emergency suspend")}
                    variant={isSuspended ? "primary" : "destructive"}
                    size="sm"
                    isLoading={busyId === "switch"}
                    onClick={() => void toggleKillSwitch()}
                  />
                )}
              </HStack>
            </Card>
            <HStack gap={2} vAlign="center">
              <SegmentedControl size="sm" label={t("View")} value={tab} onChange={(next) => setTab(next as "runs" | "workers")}>
                <SegmentedControlItem value="runs" label={`${t("Agent runs")} (${runRows.length})`} />
                <SegmentedControlItem value="workers" label={`${t("External workers")} (${workerRows.length})`} />
              </SegmentedControl>
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {tab === "runs" ? (
            <VStack gap={4}>
              {runs.status === "loading" && <Skeleton height={140} />}
              {runs.status === "error" && <Banner status="error" title={t("This list could not be loaded")} description={runs.reason} />}
              {runs.status === "ready" && runRows.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={t("No agent runs yet")}
                  description={t("Autonomous runs triggered by delegations or assistant handoffs appear here with live cancellation controls.")}
                />
              )}
              {runs.status === "ready" && runRows.length > 0 && (
                <Card padding={0}>
                  <List hasDividers aria-label={t("Agent runs")}>
                    {runRows.map((run) => (
                      <ListItem
                        key={run.id}
                        label={run.title || run.goal || run.id}
                        description={[run.agent, run.id].filter(Boolean).join(" · ")}
                        endContent={
                          <HStack gap={2} vAlign="center">
                            {run.state && <Token label={t(run.state)} color={run.state === "running" ? "blue" : "gray"} size="sm" />}
                            {cancelRunAction && run.state === "running" && (
                              <Button
                                label={t("Stop run")}
                                variant="destructive"
                                size="sm"
                                isLoading={busyId === run.id}
                                onClick={() => void handleCancelRun(run)}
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
              {workers.status === "loading" && <Skeleton height={140} />}
              {workers.status === "ready" && workerRows.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={t("No external workers registered")}
                  description={t("Issue a worker credential to connect external autoloop agent runners (/autoloop/{tenant}) to your delegation queue.")}
                  actions={workerKeyAction ? <Button label={t("Register external worker")} variant="primary" onClick={() => setRegisteringWorker(true)} /> : undefined}
                />
              )}
              {workers.status === "ready" && workerRows.length > 0 && (
                <Card padding={0}>
                  <List hasDividers aria-label={t("External workers")}>
                    {workerRows.map((w) => (
                      <ListItem
                        key={w.id}
                        label={w.name || w.id}
                        description={w.id}
                        endContent={<Token label={t("Registered")} color="green" size="sm" />}
                      />
                    ))}
                  </List>
                </Card>
              )}
            </VStack>
          )}

          {registeringWorker && workerKeyAction && (
            <ActionDialog
              action={workerKeyAction}
              heading={t("Register external worker")}
              confirm={t("Register external worker")}
              id={`worker-${crypto.randomUUID().slice(0, 8)}`}
              onClose={() => setRegisteringWorker(false)}
              onDone={() => {
                setRegisteringWorker(false);
                reread();
              }}
            />
          )}
        </LayoutContent>
      }
    />
  );
}
