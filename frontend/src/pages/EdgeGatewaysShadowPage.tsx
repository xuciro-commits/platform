import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { Grid } from "@astryxdesign/core/Grid";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import {
  type Api,
  ingestSharedDeviceSignal,
  pairSharedDevice,
  reasonOf,
  reread,
  send,
  useRead,
  useSession,
} from "../host";
import { t } from "../i18n";
import { navigate } from "../router";
import { PageTitle, useGutter } from "./frame";

type DeviceRow = {
  id: string;
  name?: string;
  title?: string;
  category?: string;
  area?: string;
  protocol?: string;
  state?: string;
  lastValue?: unknown;
  unit?: string;
  revision?: number;
};

type DispatchRow = {
  id: string;
  title?: string;
  target?: string;
  command?: string;
  state?: string;
  sequence?: number;
};

export function EdgeGatewaysShadowPage() {
  const gutter = useGutter();
  const toast = useToast();
  const session = useSession();
  const [tab, setTab] = useState<"fleet" | "ingest" | "protocol">("fleet");
  const devices = useRead<Api.RecordPage>("/v1/records/build.device?limit=200");
  const dispatches = useRead<Api.RecordPage>("/v1/records/build.dispatch?limit=100");
  const catalog = useRead<Api.Action[]>("/v1/actions");

  const [pairCode, setPairCode] = useState<{ device: string; code: string } | null>(null);
  const [selectedDevice, setSelectedDevice] = useState("");
  const [signalValue, setSignalValue] = useState("");
  const [signalName, setSignalName] = useState("reading");
  const [busyId, setBusyId] = useState("");

  const deviceRows = devices.status === "ready" ? (devices.data.records as DeviceRow[]) : [];
  const dispatchRows = dispatches.status === "ready" ? (dispatches.data.records as DispatchRow[]) : [];
  const rotateAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "build.device.rotate") : undefined;

  const handlePair = async (id: string) => {
    setBusyId(id);
    try {
      const ans = await pairSharedDevice(id);
      if (ans.code) setPairCode({ device: id, code: ans.code });
      toast({ body: t("3-minute device pairing code generated.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusyId("");
    }
  };

  const handleRotate = async (row: DeviceRow) => {
    if (!rotateAction || busyId) return;
    setBusyId(row.id);
    try {
      await send(rotateAction, row.id, {}, row.revision);
      reread();
      toast({ body: t("Device credential rotated.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusyId("");
    }
  };

  const handleIngest = async () => {
    const target = selectedDevice || deviceRows[0]?.id || "";
    if (!target || !signalValue.trim() || busyId) return;
    setBusyId("ingest");
    try {
      const numeric = Number(signalValue);
      await ingestSharedDeviceSignal(target, {
        signal: signalName.trim() || "reading",
        value: Number.isFinite(numeric) ? numeric : signalValue.trim(),
      });
      reread();
      setSignalValue("");
      toast({ body: t("Telemetry signal ingested.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusyId("");
    }
  };

  const origin = typeof window !== "undefined" ? window.location.origin : "";
  const tenant = session?.tenant || "acceptance";
  const claimSample = `curl -X POST "${origin}/v1/devices/claim" \
  -H "Content-Type: application/json" \
  -d '{"code":"PAIRING_CODE"}'`;
  const channelSample = `curl -X POST "${origin}/v1/devices/channel" \
  -H "Authorization: Bearer DEVICE_TOKEN" \
  -H "X-Platform-Tenant: ${tenant}" \
  -H "Content-Type: application/json" \
  -d '{"samples":[{"signal":"temperature","value":42.5}]}'`;

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <VStack gap={3}>
            <PageTitle
              title={t("Edge & device twin")}
              actions={
                <HStack gap={2} vAlign="center">
                  <Button label={t("Manage devices")} variant="secondary" size="sm" href="/data/devices" />
                  <Button label={t("Dispatch queue")} variant="secondary" size="sm" href="/operations/dispatches" />
                </HStack>
              }
            >
              <Text type="body" color="secondary">
                {t("Reconcile shopfloor edge gateways, rotate hardware credentials, test telemetry ingestion and monitor FIFO device dispatches.")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center">
              <SegmentedControl size="sm" label={t("Section")} value={tab} onChange={(next) => setTab(next as "fleet" | "ingest" | "protocol")}>
                <SegmentedControlItem value="fleet" label={`${t("Edge fleet & twin")} (${deviceRows.length})`} />
                <SegmentedControlItem value="ingest" label={t("Telemetry simulator")} />
                <SegmentedControlItem value="protocol" label={t("Edge channel protocol")} />
              </SegmentedControl>
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {tab === "fleet" && (
            <VStack gap={4}>
              {pairCode && (
                <Banner
                  status="success"
                  title={t("One-time device pairing code")}
                  description={`${pairCode.device}: ${pairCode.code}`}
                  endContent={<Button label={t("Dismiss")} variant="ghost" size="sm" onClick={() => setPairCode(null)} />}
                />
              )}
              <Grid columns={3} gap={3}>
                <Card padding={4}>
                  <VStack gap={1}>
                    <Text type="supporting" color="secondary">{t("Registered devices")}</Text>
                    <Heading level={2}>{String(deviceRows.length)}</Heading>
                  </VStack>
                </Card>
                <Card padding={4}>
                  <VStack gap={1}>
                    <Text type="supporting" color="secondary">{t("Active / standby")}</Text>
                    <Heading level={2}>{String(deviceRows.filter((d) => d.state !== "hold").length)}</Heading>
                  </VStack>
                </Card>
                <Card padding={4}>
                  <VStack gap={1}>
                    <Text type="supporting" color="secondary">{t("Pending dispatches")}</Text>
                    <Heading level={2}>{String(dispatchRows.filter((d) => d.state === "queued" || d.state === "pending").length)}</Heading>
                  </VStack>
                </Card>
              </Grid>
              {devices.status === "loading" && <Skeleton height={160} />}
              {devices.status === "ready" && deviceRows.length === 0 && (
                <EmptyState
                  headingLevel={2}
                  title={t("No edge devices registered")}
                  description={t("Register physical terminals, printers, sensors or PLC gateways in Devices to start edge pairing and twin sync.")}
                  actions={<Button label={t("Open devices")} variant="primary" href="/data/devices" />}
                />
              )}
              {devices.status === "ready" && deviceRows.length > 0 && (
                <Card padding={0}>
                  <List hasDividers aria-label={t("Devices")}>
                    {deviceRows.map((dev) => (
                      <ListItem
                        key={dev.id}
                        label={dev.title || dev.name || dev.id}
                        description={[dev.category, dev.area, dev.protocol, dev.lastValue != null ? `${t("Last reading")}: ${String(dev.lastValue)}${dev.unit ? ` ${dev.unit}` : ""}` : ""].filter(Boolean).join(" · ")}
                        onClick={() => void navigate(`/data/devices/${encodeURIComponent(dev.id)}`)}
                        endContent={
                          <HStack gap={2} vAlign="center">
                            <Token label={t(dev.state || "standby")} color={dev.state === "hold" ? "orange" : "green"} size="sm" />
                            <Button
                              label={t("Pair code")}
                              variant="secondary"
                              size="sm"
                              isLoading={busyId === dev.id}
                              onClick={() => void handlePair(dev.id)}
                            />
                            {rotateAction && (
                              <Button
                                label={t("Rotate key")}
                                variant="ghost"
                                size="sm"
                                isLoading={busyId === dev.id}
                                onClick={() => void handleRotate(dev)}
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
          )}

          {tab === "ingest" && (
            <Card padding={4}>
              <VStack gap={4}>
                <Heading level={3}>{t("Inject live telemetry or discrete signal")}</Heading>
                <FormLayout>
                  <Selector
                    label={t("Target device")}
                    value={selectedDevice || deviceRows[0]?.id || ""}
                    onChange={setSelectedDevice}
                    options={deviceRows.map((d) => ({ value: d.id, label: d.title || d.name || d.id }))}
                  />
                  <TextInput label={t("Signal name")} value={signalName} onChange={setSignalName} placeholder={t("temperature")} />
                  <TextInput label={t("Reading value")} value={signalValue} onChange={setSignalValue} placeholder={t("42.5")} />
                </FormLayout>
                <HStack justify="end">
                  <Button
                    label={t("Send telemetry")}
                    variant="primary"
                    isLoading={busyId === "ingest"}
                    isDisabled={deviceRows.length === 0 || !signalValue.trim()}
                    onClick={() => void handleIngest()}
                  />
                </HStack>
              </VStack>
            </Card>
          )}

          {tab === "protocol" && (
            <VStack gap={4}>
              <Card padding={4}>
                <VStack gap={3}>
                  <Heading level={3}>{t("1. Exchange 3-minute pairing code for independent device token")}</Heading>
                  <CodeBlock code={claimSample} language="bash" hasCopyButton />
                </VStack>
              </Card>
              <Card padding={4}>
                <VStack gap={3}>
                  <Heading level={3}>{t("2. Poll FIFO standby dispatches & report high-frequency telemetry")}</Heading>
                  <CodeBlock code={channelSample} language="bash" hasCopyButton />
                </VStack>
              </Card>
            </VStack>
          )}
        </LayoutContent>
      }
    />
  );
}
