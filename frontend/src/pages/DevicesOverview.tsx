import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutFooter, LayoutHeader, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Thumbnail } from "@astryxdesign/core/Thumbnail";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import {
  ArrowsRightLeftIcon,
  CpuChipIcon,
  PlusIcon,
  PrinterIcon,
  QrCodeIcon,
  QueueListIcon,
  SignalIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useMemo, useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import {
  type DeviceOrgan,
  type DeviceQueueJob,
  pairWorkspaceDevice,
  useDeviceJobs,
  useDeviceLiveMap,
  useWorkspaceDevices,
  type WorkspaceDevice,
} from "../host/devices";
import { t } from "../i18n";
import { navigate } from "../router";
import { RegisterDeviceDialog, SimulateSignalDialog } from "./DeviceDialogs";
import { PageTitle, useGutter } from "./frame";
import { qrDataUri } from "./qr";

const styles = stylex.create({
  qr: { width: 168 },
  grid: {
    display: "grid",
    gridTemplateColumns: "repeat(auto-fill, minmax(340px, 1fr))",
    gap: 16,
    width: "100%",
  },
});

export const ORGAN_META: Record<DeviceOrgan, { label: string; color: "blue" | "purple" | "orange" | "teal" }> = {
  meter: { label: "Measurement & sampling", color: "blue" },
  output: { label: "Standby print & display", color: "purple" },
  sensor: { label: "Environment & signal sensor", color: "orange" },
  actuator: { label: "Guarded physical muscle", color: "teal" },
};

export function deviceStateToken(state: string): { label: string; color: "green" | "blue" | "orange" | "gray" } {
  if (state === "online") return { label: t("Online"), color: "green" };
  if (state === "maintenance") return { label: t("Maintenance hold"), color: "orange" };
  if (state === "offline") return { label: t("Offline"), color: "gray" };
  return { label: t("Standby ready"), color: "blue" };
}

export function DeviceHubTabs({ active }: { active: "overview" | "queues" | "switchboard" }) {
  return (
    <HStack gap={1.5} wrap="wrap">
      <Button
        size="sm"
        variant={active === "overview" ? "primary" : "secondary"}
        icon={<CpuChipIcon width={15} height={15} />}
        label={t("All devices")}
        onClick={() => void navigate("/devices/overview")}
      />
      <Button
        size="sm"
        variant={active === "queues" ? "primary" : "secondary"}
        icon={<QueueListIcon width={15} height={15} />}
        label={t("Print & output queues")}
        onClick={() => void navigate("/devices/queues")}
      />
      <Button
        size="sm"
        variant={active === "switchboard" ? "primary" : "secondary"}
        icon={<ArrowsRightLeftIcon width={15} height={15} />}
        label={t("Wiring switchboard")}
        onClick={() => void navigate("/devices/switchboard")}
      />
    </HStack>
  );
}

export function DevicesOverviewPage() {
  const gutter = useGutter();
  const devicesRead = useWorkspaceDevices();
  const jobsRead = useDeviceJobs();
  const actionsRead = useRead<Api.Action[]>("/v1/actions");
  const liveMap = useDeviceLiveMap();
  const toast = useToast();

  const [spaceFilter, setSpaceFilter] = useState("all");
  const [organFilter, setOrganFilter] = useState<"all" | DeviceOrgan>("all");
  const [creating, setCreating] = useState(false);
  const [pairing, setPairing] = useState<{ device: WorkspaceDevice; code: string } | null>(null);
  const [simDevice, setSimDevice] = useState<WorkspaceDevice | null>(null);
  const [busyId, setBusyId] = useState("");
  const [failure, setFailure] = useState("");

  const devices = useMemo(() => {
    if (devicesRead.status !== "ready") return [];
    return (devicesRead.data.records as WorkspaceDevice[]).filter((d) => !d.archived);
  }, [devicesRead]);

  const spaces = useMemo(() => {
    const set = new Set<string>();
    for (const d of devices) {
      if (d.space?.trim()) set.add(d.space.trim());
    }
    return Array.from(set).sort();
  }, [devices]);

  const queueCounts = useMemo(() => {
    const counts = new Map<string, number>();
    if (jobsRead.status === "ready") {
      for (const j of jobsRead.data.records as DeviceQueueJob[]) {
        if (!j.archived && (j.state === "queued" || j.state === "running" || j.state === "blocked")) {
          counts.set(j.device, (counts.get(j.device) ?? 0) + 1);
        }
      }
    }
    return counts;
  }, [jobsRead]);

  const visible = useMemo(
    () =>
      devices.filter(
        (d) =>
          (spaceFilter === "all" || (d.space || "") === spaceFilter) &&
          (organFilter === "all" || d.organ === organFilter),
      ),
    [devices, spaceFilter, organFilter],
  );

  const actions = actionsRead.status === "ready" ? actionsRead.data : [];
  const holdAction = actions.find((a) => a.schema === "build.device.hold");
  const enableAction = actions.find((a) => a.schema === "build.device.enable");
  const rotateAction = actions.find((a) => a.schema === "build.device.rotate");
  const printAction = actions.find((a) => a.schema === "build.device.print");

  const startPair = async (dev: WorkspaceDevice) => {
    setBusyId(`pair:${dev.id}`);
    setFailure("");
    try {
      const res = await pairWorkspaceDevice(dev.id);
      setPairing({ device: dev, code: res.code });
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusyId("");
    }
  };

  const toggleHold = async (dev: WorkspaceDevice) => {
    const act = dev.state === "maintenance" ? enableAction : holdAction;
    if (!act) return;
    setBusyId(`hold:${dev.id}`);
    setFailure("");
    try {
      await send(act, dev.id, {}, dev.revision);
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusyId("");
    }
  };

  const rotateCredential = async (dev: WorkspaceDevice) => {
    if (!rotateAction) return;
    setBusyId(`rot:${dev.id}`);
    setFailure("");
    try {
      await send(rotateAction, dev.id, {}, dev.revision);
      reread();
      toast({ body: t("Rotated credential for {name}; previous hardware links are revoked.").replace("{name}", dev.title) });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusyId("");
    }
  };

  const testPrint = async (dev: WorkspaceDevice) => {
    if (!printAction) return;
    setBusyId(`prt:${dev.id}`);
    setFailure("");
    try {
      await send(printAction, dev.id, {
        devices: [dev.id],
        kind: "document",
        title: `${t("Workshop test page")} · ${dev.title}`,
        content: `${dev.space || t("Workspace")} · ${dev.title} (${dev.name})\n${new Date().toISOString()}`,
        copies: 1,
      });
      reread();
      toast({
        body: t("Test slip queued on {name}.").replace("{name}", dev.title),
        endContent: <Button label={t("View queue")} variant="ghost" onClick={() => void navigate("/devices/queues")} />,
      });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusyId("");
    }
  };

  return (
    <>
      <Layout
        height="fill"
        contentWidth={1600}
        header={
          <LayoutHeader padding={0} hasDivider>
            <VStack gap={3} padding={gutter} paddingBlockStart={3} paddingBlockEnd={4}>
              <PageTitle
                title={t("Physical devices")}
                actions={
                  <HStack gap={2} vAlign="center" wrap="wrap">
                    <DeviceHubTabs active="overview" />
                    <Button
                      variant="primary"
                      icon={<PlusIcon width={16} height={16} />}
                      label={t("Register device")}
                      onClick={() => setCreating(true)}
                    />
                  </HStack>
                }
              />
              <Text type="body" color="secondary">
                {t("Shared scales, workshop printers, environmental sensors and shopfloor actuators available across the entire workspace without tying hardware to personal accounts.")}
              </Text>
              <HStack gap={2} vAlign="center" wrap="wrap">
                <Button
                  size="sm"
                  variant={organFilter === "all" ? "primary" : "ghost"}
                  label={`${t("All categories")} (${devices.length})`}
                  onClick={() => setOrganFilter("all")}
                />
                {(["meter", "output", "sensor", "actuator"] as DeviceOrgan[]).map((org) => {
                  const count = devices.filter((d) => d.organ === org).length;
                  return (
                    <Button
                      key={org}
                      size="sm"
                      variant={organFilter === org ? "primary" : "ghost"}
                      label={`${t(ORGAN_META[org].label)} (${count})`}
                      onClick={() => setOrganFilter(org)}
                    />
                  );
                })}
                {spaces.length > 0 && (
                  <Selector
                    label={t("Filter by workshop")}
                    isLabelHidden
                    size="sm"
                    value={spaceFilter}
                    options={[
                      { value: "all", label: t("All locations & workshops") },
                      ...spaces.map((sp) => ({ value: sp, label: sp })),
                    ]}
                    onChange={(v) => setSpaceFilter(v ?? "all")}
                  />
                )}
              </HStack>
            </VStack>
          </LayoutHeader>
        }
        content={
          <LayoutContent padding={gutter}>
            <VStack gap={4}>
              {failure && <Banner status="error" title={t("Operation failed")} description={failure} />}
              {devicesRead.status === "loading" && (
                <VStack gap={2}>
                  <Skeleton height={120} />
                  <Skeleton height={120} />
                </VStack>
              )}
              {devicesRead.status === "ready" && visible.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={t("No physical devices in this view")}
                  description={t("Register workshop printers, shared warehouse scales, environmental sensors or automated actuators so any application or AI assistant can wire to them in one click.")}
                  actions={
                    <Button
                      variant="primary"
                      icon={<PlusIcon width={16} height={16} />}
                      label={t("Register device")}
                      onClick={() => setCreating(true)}
                    />
                  }
                />
              )}

              {visible.length > 0 && (
                <VStack xstyle={styles.grid}>
                  {visible.map((dev) => {
                    const live = liveMap[dev.id];
                    const st = deviceStateToken(live ? "online" : dev.state);
                    const organInfo = ORGAN_META[dev.organ] ?? ORGAN_META.meter;
                    const qDepth = queueCounts.get(dev.id) ?? 0;
                    const readingText = live
                      ? `${live.value}${live.unit ? ` ${live.unit}` : ""}${live.event ? ` · ${live.event}` : ""}`
                      : dev.lastValue || "";

                    return (
                      <Card key={dev.id} padding={4}>
                        <VStack gap={3}>
                          <HStack gap={2} vAlign="start" hAlign="between">
                            <VStack gap={0.5}>
                              <HStack gap={1.5} vAlign="center" wrap="wrap">
                                <Heading level={3}>{dev.title}</Heading>
                                <Token size="sm" color={st.color} label={st.label} />
                              </HStack>
                              <Text type="code" color="secondary">{dev.name}</Text>
                            </VStack>
                            {dev.space && <Token size="sm" color="gray" label={dev.space} />}
                          </HStack>

                          <HStack gap={1.5} wrap="wrap">
                            <Token size="sm" color={organInfo.color} label={t(organInfo.label)} />
                            {dev.dimension && <Token size="sm" color="gray" label={`${t("Dimension")}: ${t(dev.dimension)}${dev.unit ? ` (${dev.unit})` : ""}`} />}
                            {dev.organ === "output" && (
                              <Token
                                size="sm"
                                color={qDepth > 0 ? "orange" : "green"}
                                label={qDepth > 0 ? `${t("Queued")}: ${qDepth}` : t("Queue idle")}
                              />
                            )}
                          </HStack>

                          {readingText ? (
                            <HStack gap={2} vAlign="center" hAlign="between">
                              <Text type="supporting" color="secondary">
                                {dev.organ === "output" ? t("Latest output") : t("Live reading / signal")}
                              </Text>
                              <HStack gap={1} vAlign="center">
                                <Text type="code" weight="semibold">{readingText}</Text>
                                {live && dev.organ === "meter" && (
                                  <Token
                                    size="sm"
                                    color={live.stable ? "green" : "orange"}
                                    label={live.stable ? t("Stable") : t("Changing")}
                                  />
                                )}
                              </HStack>
                            </HStack>
                          ) : (
                            <Text type="supporting" color="secondary">
                              {dev.endpoint ? `${dev.protocol || "driver"} · ${dev.endpoint}` : t("Ready for pairing or simulated test input.")}
                            </Text>
                          )}

                          <HStack gap={1.5} wrap="wrap">
                            <Button
                              size="sm"
                              variant="secondary"
                              icon={<QrCodeIcon width={14} height={14} />}
                              isLoading={busyId === `pair:${dev.id}`}
                              label={t("Pair")}
                              onClick={() => void startPair(dev)}
                            />
                            {(dev.organ === "meter" || dev.organ === "sensor") && (
                              <Button
                                size="sm"
                                variant="secondary"
                                icon={<SignalIcon width={14} height={14} />}
                                label={dev.organ === "meter" ? t("Simulate reading") : t("Trigger signal")}
                                onClick={() => setSimDevice(dev)}
                              />
                            )}
                            {(dev.organ === "output" || dev.organ === "actuator") && (
                              <Button
                                size="sm"
                                variant="secondary"
                                icon={<PrinterIcon width={14} height={14} />}
                                isLoading={busyId === `prt:${dev.id}`}
                                label={dev.organ === "output" ? t("Test print") : t("Queue command")}
                                onClick={() => void testPrint(dev)}
                              />
                            )}
                            <Button
                              size="sm"
                              variant="ghost"
                              isLoading={busyId === `hold:${dev.id}`}
                              label={dev.state === "maintenance" ? t("Resume") : t("Hold")}
                              onClick={() => void toggleHold(dev)}
                            />
                            <Button
                              size="sm"
                              variant="ghost"
                              isLoading={busyId === `rot:${dev.id}`}
                              label={t("Rotate key")}
                              onClick={() => void rotateCredential(dev)}
                            />
                          </HStack>
                        </VStack>
                      </Card>
                    );
                  })}
                </VStack>
              )}
            </VStack>
          </LayoutContent>
        }
      />

      {creating && (
        <RegisterDeviceDialog
          actions={actions}
          onClose={() => setCreating(false)}
          onCreated={() => {
            setCreating(false);
            reread();
          }}
        />
      )}

      {pairing && (
        <Dialog isOpen onOpenChange={() => setPairing(null)} width={440} purpose="form">
          <Layout
            height="fill"
            padding={4}
            header={<DialogHeader title={`${t("Pair workspace device")} · ${pairing.device.title}`} onOpenChange={() => setPairing(null)} />}
            content={
              <LayoutContent>
                <VStack gap={3} hAlign="center">
                  <Thumbnail src={qrDataUri(pairing.code)} alt={t("Pairing code")} label={t("Pairing code")} xstyle={styles.qr} />
                  <Heading level={2}>{pairing.code}</Heading>
                  <Text type="supporting" color="secondary">
                    {t("Scan or enter this 12-character code on the edge daemon within 3 minutes. It mints a workspace-scoped device credential (dev_*) independent of your personal login.")}
                  </Text>
                </VStack>
              </LayoutContent>
            }
            footer={
              <LayoutFooter>
                <HStack hAlign="end">
                  <Button variant="primary" label={t("Done")} onClick={() => setPairing(null)} />
                </HStack>
              </LayoutFooter>
            }
          />
        </Dialog>
      )}

      {simDevice && <SimulateSignalDialog device={simDevice} onClose={() => setSimDevice(null)} />}
    </>
  );
}
