import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, VStack } from "@astryxdesign/core/Layout";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { useMemo, useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { type DeviceQueueJob, useDeviceJobs, useWorkspaceDevices, type WorkspaceDevice } from "../host/devices";
import { t } from "../i18n";
import { navigate } from "../router";
import { DeviceHubTabs, deviceStateToken } from "./DevicesOverview";
import { PageTitle, useGutter } from "./frame";

export function DevicesQueuesPage() {
  const gutter = useGutter();
  const devicesRead = useWorkspaceDevices();
  const jobsRead = useDeviceJobs();
  const actionsRead = useRead<Api.Action[]>("/v1/actions");
  const [busyId, setBusyId] = useState("");
  const [failure, setFailure] = useState("");

  const devices = useMemo(() => {
    if (devicesRead.status !== "ready") return [];
    return (devicesRead.data.records as WorkspaceDevice[]).filter(
      (d) => !d.archived && (d.organ === "output" || d.organ === "actuator"),
    );
  }, [devicesRead]);

  const jobsByDevice = useMemo(() => {
    const map = new Map<string, DeviceQueueJob[]>();
    if (jobsRead.status === "ready") {
      for (const j of jobsRead.data.records as DeviceQueueJob[]) {
        if (j.archived) continue;
        const list = map.get(j.device) ?? [];
        list.push(j);
        map.set(j.device, list);
      }
      for (const list of map.values()) {
        list.sort((a, b) => a.sequence - b.sequence);
      }
    }
    return map;
  }, [jobsRead]);

  const actions = actionsRead.status === "ready" ? actionsRead.data : [];
  const completeAct = actions.find((a) => a.schema === "build.devicejob.complete");
  const blockAct = actions.find((a) => a.schema === "build.devicejob.block");
  const resumeAct = actions.find((a) => a.schema === "build.devicejob.resume");
  const cancelAct = actions.find((a) => a.schema === "build.devicejob.cancel");

  const runJobAction = async (act: Api.Action | undefined, job: DeviceQueueJob, payload: Record<string, unknown>) => {
    if (!act) return;
    setBusyId(`${act.schema}:${job.id}`);
    setFailure("");
    try {
      await send(act, job.id, payload, job.revision);
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusyId("");
    }
  };

  return (
    <Layout
      height="fill"
      contentWidth={1600}
      header={
        <LayoutHeader padding={0} hasDivider>
          <VStack gap={3} padding={gutter} paddingBlockStart={3} paddingBlockEnd={4}>
            <PageTitle title={t("Print & output queues")} actions={<DeviceHubTabs active="queues" />} />
            <Text type="body" color="secondary">
              {t("Each standby printer and shopfloor actuator maintains its own strict FIFO queue. Multi-printer dispatches fan out concurrently and print in sequence on each machine.")}
            </Text>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter}>
          <VStack gap={4}>
            {failure && <Banner status="error" title={t("Queue action refused")} description={failure} />}
            {devices.length === 0 && devicesRead.status === "ready" && (
              <EmptyState
                headingLevel={2}
                title={t("No standby printers or actuators registered")}
                description={t("Register a workshop printer in All devices first to send customer demands, batch cards and labels directly to the shop floor.")}
                actions={<Button variant="primary" label={t("Go to All devices")} onClick={() => void navigate("/devices/overview")} />}
              />
            )}
            {devices.map((dev) => {
              const list = jobsByDevice.get(dev.id) ?? [];
              const activeJobs = list.filter((j) => j.state === "queued" || j.state === "running" || j.state === "blocked");
              const recentDone = list.filter((j) => j.state === "done" || j.state === "cancelled").slice(-5).reverse();
              const st = deviceStateToken(dev.state);
              return (
                <Card key={dev.id} padding={4}>
                  <VStack gap={3}>
                    <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                      <HStack gap={2} vAlign="center" wrap="wrap">
                        <Heading level={3}>{dev.space ? `${dev.space} · ${dev.title}` : dev.title}</Heading>
                        <Token size="sm" color={st.color} label={st.label} />
                        <Token
                          size="sm"
                          color={activeJobs.length > 0 ? "orange" : "green"}
                          label={activeJobs.length > 0 ? `${t("In queue")}: ${activeJobs.length}` : t("Queue empty")}
                        />
                      </HStack>
                      <Text type="code" color="secondary">{dev.endpoint || dev.name}</Text>
                    </HStack>

                    {activeJobs.length === 0 && recentDone.length === 0 && (
                      <Text type="supporting" color="secondary">{t("Standby — waiting for print or dispatch jobs.")}</Text>
                    )}

                    {activeJobs.map((job, idx) => (
                      <Card key={job.id} padding={3}>
                        <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                          <VStack gap={0.5}>
                            <HStack gap={1.5} vAlign="center" wrap="wrap">
                              <Token size="sm" color="blue" label={`#${job.sequence}`} />
                              <Text type="body" weight="semibold">{job.title}</Text>
                              <Token
                                size="sm"
                                color={job.state === "blocked" ? "red" : idx === 0 ? "green" : "gray"}
                                label={job.state === "blocked" ? `${t("Paused")}: ${job.reason || t("Paper out")}` : idx === 0 ? t("Head of queue") : t("Waiting turn")}
                              />
                              {(job.copies ?? 1) > 1 && <Token size="sm" color="gray" label={`×${job.copies}`} />}
                            </HStack>
                            {job.sourceId && (
                              <Text type="supporting" color="secondary">
                                {`${job.sourceType}/${job.sourceId}`}
                              </Text>
                            )}
                          </VStack>
                          <HStack gap={1.5} wrap="wrap">
                            {job.state !== "blocked" && (
                              <Button
                                size="sm"
                                variant={idx === 0 ? "primary" : "secondary"}
                                isDisabled={idx > 0 || dev.state === "maintenance"}
                                isLoading={busyId === `build.devicejob.complete:${job.id}`}
                                label={t("Mark printed")}
                                onClick={() => void runJobAction(completeAct, job, {})}
                              />
                            )}
                            {job.state !== "blocked" ? (
                              <Button
                                size="sm"
                                variant="secondary"
                                isLoading={busyId === `build.devicejob.block:${job.id}`}
                                label={t("Paper out / pause")}
                                onClick={() => void runJobAction(blockAct, job, { reason: t("Paper out") })}
                              />
                            ) : (
                              <Button
                                size="sm"
                                variant="primary"
                                isLoading={busyId === `build.devicejob.resume:${job.id}`}
                                label={t("Resume queue")}
                                onClick={() => void runJobAction(resumeAct, job, {})}
                              />
                            )}
                            <Button
                              size="sm"
                              variant="ghost"
                              isLoading={busyId === `build.devicejob.cancel:${job.id}`}
                              label={t("Cancel")}
                              onClick={() => void runJobAction(cancelAct, job, { reason: "Cancelled by operator" })}
                            />
                          </HStack>
                        </HStack>
                      </Card>
                    ))}

                    {recentDone.length > 0 && (
                      <VStack gap={1}>
                        <Text type="supporting" color="secondary">{t("Recently completed")}</Text>
                        {recentDone.map((job) => (
                          <HStack key={job.id} gap={2} vAlign="center" hAlign="between" wrap="wrap">
                            <HStack gap={1.5} vAlign="center">
                              <Text type="code" color="secondary">{`#${job.sequence}`}</Text>
                              <Text type="body">{job.title}</Text>
                            </HStack>
                            <Token
                              size="sm"
                              color={job.state === "done" ? "green" : "gray"}
                              label={job.state === "done" ? `${t("Printed")} · ${job.receipt || ""}` : t("Cancelled")}
                            />
                          </HStack>
                        ))}
                      </VStack>
                    )}
                  </VStack>
                </Card>
              );
            })}
          </VStack>
        </LayoutContent>
      }
    />
  );
}
