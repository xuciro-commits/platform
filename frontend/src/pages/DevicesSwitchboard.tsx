import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, LayoutHeader, VStack } from "@astryxdesign/core/Layout";
import { MultiSelector } from "@astryxdesign/core/MultiSelector";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import { Selector } from "@astryxdesign/core/Selector";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { BellAlertIcon, PrinterIcon, ScaleIcon } from "@heroicons/react/24/outline";
import { useMemo, useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import {
  type DeviceWireAction,
  type DeviceWireRule,
  pushDeviceSignal,
  useDeviceWires,
  useWorkspaceDevices,
  type WorkspaceDevice,
} from "../host/devices";
import { t } from "../i18n";
import { DeviceHubTabs } from "./DevicesOverview";
import { PageTitle, useGutter } from "./frame";

export function DevicesSwitchboardPage() {
  const gutter = useGutter();
  const devicesRead = useWorkspaceDevices();
  const wiresRead = useDeviceWires();
  const entitiesRead = useRead<Api.EntityInfo[]>("/v1/entities");
  const actionsRead = useRead<Api.Action[]>("/v1/actions");
  const toast = useToast();

  const [creatingMode, setCreatingMode] = useState<"signal_to_system" | "system_to_device" | "form_capture" | null>(null);
  const [busyId, setBusyId] = useState("");
  const [failure, setFailure] = useState("");

  const devices = useMemo(() => {
    if (devicesRead.status !== "ready") return [];
    return (devicesRead.data.records as WorkspaceDevice[]).filter((d) => !d.archived);
  }, [devicesRead]);

  const deviceNames = useMemo(() => {
    const map = new Map<string, WorkspaceDevice>();
    for (const d of devices) map.set(d.id, d);
    return map;
  }, [devices]);

  const wires = useMemo(() => {
    if (wiresRead.status !== "ready") return [];
    return (wiresRead.data.records as DeviceWireRule[]).filter((w) => !w.archived);
  }, [wiresRead]);

  const actions = actionsRead.status === "ready" ? actionsRead.data : [];
  const editWire = actions.find((a) => a.schema === "build.devicewire.edit");
  const archiveWire = actions.find((a) => a.schema === "build.devicewire.archive");

  const toggleWire = async (wire: DeviceWireRule) => {
    if (!editWire) return;
    setBusyId(`tog:${wire.id}`);
    setFailure("");
    try {
      await send(editWire, wire.id, { enabled: !wire.enabled }, wire.revision);
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusyId("");
    }
  };

  const removeWire = async (wire: DeviceWireRule) => {
    if (!archiveWire) return;
    setBusyId(`del:${wire.id}`);
    setFailure("");
    try {
      await send(archiveWire, wire.id, {}, wire.revision);
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusyId("");
    }
  };

  const fireTestWire = async (wire: DeviceWireRule) => {
    if (!wire.sourceDevice) return;
    setBusyId(`fire:${wire.id}`);
    setFailure("");
    try {
      const testVal = wire.threshold ? String(Number(wire.threshold) + 2) : "1";
      const res = await pushDeviceSignal(wire.sourceDevice, {
        value: testVal,
        event: wire.signalEvent || "pulse",
        stable: true,
        force: true,
      });
      reread();
      toast({
        body: t("Signal fired: {q} device job(s) queued, {s} system action(s) executed.")
          .replace("{q}", String(res.queuedJobs))
          .replace("{s}", String(res.executedSteps)),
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
              <PageTitle title={t("Wiring switchboard")} actions={<DeviceHubTabs active="switchboard" />} />
              <Text type="body" color="secondary">
                {t("Connect physical signals, shared scales and workshop printers to business workflows in three simple patterns: 1-to-many sensor triggers, auto-print fan-out, and default form capture bindings.")}
              </Text>
              <HStack gap={2} wrap="wrap">
                <Button
                  size="sm"
                  variant="primary"
                  icon={<BellAlertIcon width={15} height={15} />}
                  label={t("+ Sensor signal → System actions (1-to-many)")}
                  onClick={() => setCreatingMode("signal_to_system")}
                />
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<PrinterIcon width={15} height={15} />}
                  label={t("+ Business event → Workshop printers")}
                  onClick={() => setCreatingMode("system_to_device")}
                />
                <Button
                  size="sm"
                  variant="secondary"
                  icon={<ScaleIcon width={15} height={15} />}
                  label={t("+ Form field ← Preferred meter")}
                  onClick={() => setCreatingMode("form_capture")}
                />
              </HStack>
            </VStack>
          </LayoutHeader>
        }
        content={
          <LayoutContent padding={gutter}>
            <VStack gap={4}>
              {failure && <Banner status="error" title={t("Switchboard update failed")} description={failure} />}
              {wires.length === 0 && wiresRead.status === "ready" && (
                <EmptyState
                  headingLevel={2}
                  title={t("No wiring rules configured yet")}
                  description={t("Choose one of the three wiring buttons above to link an environmental or Andon signal to multiple responses, route business orders automatically to Workshop 3's printer, or set a default sampling scale.")}
                />
              )}
              {wires.map((wire) => {
                const src = wire.sourceDevice ? deviceNames.get(wire.sourceDevice) : undefined;
                const targets = (wire.targetDevices ?? []).map((id) => deviceNames.get(id)?.title || id);
                return (
                  <Card key={wire.id} padding={4}>
                    <HStack gap={3} vAlign="center" hAlign="between" wrap="wrap">
                      <VStack gap={1}>
                        <HStack gap={1.5} vAlign="center" wrap="wrap">
                          <Heading level={3}>{wire.title}</Heading>
                          <Token
                            size="sm"
                            color={wire.enabled ? "green" : "gray"}
                            label={wire.enabled ? t("Active") : t("Paused")}
                          />
                          <Token
                            size="sm"
                            color={wire.direction === "signal_to_system" ? "orange" : wire.direction === "system_to_device" ? "purple" : "blue"}
                            label={
                              wire.direction === "signal_to_system"
                                ? t("Signal → 1..N actions")
                                : wire.direction === "system_to_device"
                                  ? t("Business → 1..N printers")
                                  : t("Form field ← Preferred scale")
                            }
                          />
                          {(wire.triggeredCount ?? 0) > 0 && (
                            <Token size="sm" color="blue" label={`${t("Fired")}: ${wire.triggeredCount}×`} />
                          )}
                        </HStack>

                        <Text type="body" color="secondary">
                          {wire.direction === "signal_to_system" &&
                            `${src ? `${src.space ? `[${src.space}] ` : ""}${src.title}` : wire.sourceDevice || ""} ${
                              wire.operator && wire.operator !== "pulse" ? `${wire.operator} ${wire.threshold || ""}` : `(${wire.signalEvent || "pulse"})`
                            }  →  ${[...targets, ...(wire.targetActions ?? []).map((a) => a.title || a.schema || a.kind)].join(" + ") || t("Configured responses")}`}
                          {wire.direction === "system_to_device" &&
                            `${wire.triggerObject || "*"} (${wire.triggerField || "*"})  →  ${targets.join(" + ")}`}
                          {wire.direction === "form_capture" &&
                            `${wire.triggerObject || "*"}${wire.triggerField ? `.${wire.triggerField}` : ""}  ←  ${src?.title || wire.sourceDevice} (${
                              wire.captureCount && wire.captureCount > 1
                                ? `${t("Batch")} ${wire.captureCount}×`
                                : wire.captureCount === 0
                                  ? t("Continuous")
                                  : t("Next 1×")
                            })`}
                        </Text>
                      </VStack>

                      <HStack gap={1.5} wrap="wrap">
                        {wire.direction === "signal_to_system" && wire.sourceDevice && (
                          <Button
                            size="sm"
                            variant="secondary"
                            isLoading={busyId === `fire:${wire.id}`}
                            label={t("Test trigger")}
                            onClick={() => void fireTestWire(wire)}
                          />
                        )}
                        <Button
                          size="sm"
                          variant="secondary"
                          isLoading={busyId === `tog:${wire.id}`}
                          label={wire.enabled ? t("Pause") : t("Enable")}
                          onClick={() => void toggleWire(wire)}
                        />
                        <Button
                          size="sm"
                          variant="ghost"
                          isLoading={busyId === `del:${wire.id}`}
                          label={t("Remove")}
                          onClick={() => void removeWire(wire)}
                        />
                      </HStack>
                    </HStack>
                  </Card>
                );
              })}
            </VStack>
          </LayoutContent>
        }
      />

      {creatingMode && (
        <CreateWireDialog
          mode={creatingMode}
          devices={devices}
          entities={entitiesRead.status === "ready" ? entitiesRead.data : []}
          actions={actions}
          onClose={() => setCreatingMode(null)}
          onCreated={() => {
            setCreatingMode(null);
            reread();
          }}
        />
      )}
    </>
  );
}

function CreateWireDialog({
  mode,
  devices,
  entities,
  actions,
  onClose,
  onCreated,
}: {
  mode: "signal_to_system" | "system_to_device" | "form_capture";
  devices: WorkspaceDevice[];
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  onClose: () => void;
  onCreated: () => void;
}) {
  const createWire = actions.find((a) => a.schema === "build.devicewire.create");
  const sensors = devices.filter((d) => d.organ === "sensor" || d.organ === "meter");
  const outputs = devices.filter((d) => d.organ === "output" || d.organ === "actuator");
  const meters = devices.filter((d) => d.organ === "meter");

  const [title, setTitle] = useState(() =>
    mode === "signal_to_system"
      ? t("Workshop 3 High-Temp / Andon Multi-Alert")
      : mode === "system_to_device"
        ? t("Auto-Print New Demand to Workshop 3")
        : t("Default Sampling Scale for Warehouse & QC"),
  );
  const [sourceDevice, setSourceDevice] = useState(
    mode === "form_capture" ? meters[0]?.id ?? "" : sensors[0]?.id ?? "",
  );
  const [operator, setOperator] = useState<"gt" | "lt" | "eq" | "pulse">(mode === "signal_to_system" ? "gt" : "pulse");
  const [threshold, setThreshold] = useState(mode === "signal_to_system" ? "30" : "");
  const [signalEvent, setSignalEvent] = useState("");
  const [triggerObject, setTriggerObject] = useState("");
  const [triggerField, setTriggerField] = useState(mode === "system_to_device" ? "create" : "");
  const [captureCount, setCaptureCount] = useState(1);
  const [targetDevices, setTargetDevices] = useState<string[]>(outputs[0] ? [outputs[0].id] : []);
  const [extraActionSchema, setExtraActionSchema] = useState("");
  const [extraTargetId, setExtraTargetId] = useState("");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const businessEntities = useMemo(
    () =>
      entities
        .filter((e) => !e.type.startsWith("build.") && !e.type.startsWith("platform.") && !e.type.startsWith("work."))
        .map((e) => ({ value: e.type, label: `${t(e.title || e.type)} (${e.type})` })),
    [entities],
  );

  const businessActions = useMemo(
    () =>
      actions
        .filter((a) => !a.schema.startsWith("build.") && !a.schema.startsWith("platform."))
        .map((a) => ({ value: a.schema, label: `${t(a.title || a.schema)} (${a.schema})` })),
    [actions],
  );

  const save = async () => {
    if (!createWire || !title.trim() || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const targetActions: DeviceWireAction[] = [];
      if (mode === "signal_to_system" && extraActionSchema) {
        const actDef = actions.find((a) => a.schema === extraActionSchema);
        if (actDef) {
          targetActions.push({
            kind: "action",
            title: actDef.title,
            schema: actDef.schema,
            targetType: actDef.target,
            targetId: extraTargetId.trim() || undefined,
          });
        }
      }
      await send(
        createWire,
        `WIRE-${crypto.randomUUID().slice(0, 8).toUpperCase()}`,
        {
          title: title.trim(),
          direction: mode,
          sourceDevice: mode !== "system_to_device" ? sourceDevice : undefined,
          operator: mode === "signal_to_system" ? operator : undefined,
          threshold: mode === "signal_to_system" && operator !== "pulse" ? threshold.trim() : undefined,
          signalEvent: mode === "signal_to_system" ? signalEvent.trim() : undefined,
          triggerObject: mode !== "signal_to_system" ? triggerObject : undefined,
          triggerField: mode !== "signal_to_system" ? triggerField.trim() : undefined,
          captureCount: mode === "form_capture" ? captureCount : undefined,
          targetDevices: mode !== "form_capture" ? targetDevices : undefined,
          targetActions: targetActions.length > 0 ? targetActions : undefined,
          enabled: true,
        },
        0,
      );
      onCreated();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={(open) => !open && !busy && onClose()} width={620} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={
          <DialogHeader
            title={
              mode === "signal_to_system"
                ? t("Wire sensor signal to 1..N responses")
                : mode === "system_to_device"
                  ? t("Wire business document to workshop printers")
                  : t("Bind form field to preferred meter")
            }
            onOpenChange={() => !busy && onClose()}
          />
        }
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Could not save wiring rule")} description={failure} />}
              <TextInput label={t("Rule title")} isRequired value={title} onChange={setTitle} />

              {mode === "signal_to_system" && (
                <>
                  <Selector
                    label={t("When physical sensor / device")}
                    isRequired
                    value={sourceDevice}
                    onChange={(v) => setSourceDevice(v ?? "")}
                    options={sensors.map((d) => ({
                      value: d.id,
                      label: `${d.space ? `[${d.space}] ` : ""}${d.title} (${d.dimension || d.organ})`,
                    }))}
                  />
                  <Selector
                    label={t("Trigger condition")}
                    value={operator}
                    onChange={(v) => setOperator((v as "gt" | "lt" | "eq" | "pulse") || "gt")}
                    options={[
                      { value: "gt", label: t("Exceeds threshold (>)") },
                      { value: "lt", label: t("Falls below threshold (<)") },
                      { value: "eq", label: t("Equals value (=)") },
                      { value: "pulse", label: t("Discrete button press / pass pulse") },
                    ]}
                  />
                  {operator !== "pulse" ? (
                    <TextInput label={t("Threshold value")} value={threshold} onChange={setThreshold} />
                  ) : (
                    <TextInput label={t("Event code (optional, e.g. andon_red)")} value={signalEvent} onChange={setSignalEvent} />
                  )}
                  <MultiSelector
                    label={t("Fan-out to printers / alarm boards / actuators (1-to-many)")}
                    hasSearch
                    triggerDisplay="labels"
                    options={outputs.map((d) => ({
                      value: d.id,
                      label: `${d.space ? `[${d.space}] ` : ""}${d.title}`,
                    }))}
                    value={targetDevices}
                    onChange={setTargetDevices}
                  />
                  <Selector
                    label={t("Also invoke system business action (optional)")}
                    hasSearch
                    value={extraActionSchema}
                    onChange={(v) => setExtraActionSchema(v ?? "")}
                    options={[{ value: "", label: t("None") }, ...businessActions]}
                  />
                  {extraActionSchema && (
                    <TextInput
                      label={t("Target record ID (leave blank to auto-generate)")}
                      value={extraTargetId}
                      onChange={setExtraTargetId}
                    />
                  )}
                </>
              )}

              {mode === "system_to_device" && (
                <>
                  <Selector
                    label={t("When business document")}
                    hasSearch
                    isRequired
                    value={triggerObject}
                    onChange={(v) => setTriggerObject(v ?? "")}
                    options={businessEntities}
                  />
                  <TextInput
                    label={t("On action (e.g. create, confirm, or * for any update)")}
                    value={triggerField}
                    onChange={setTriggerField}
                  />
                  <MultiSelector
                    label={t("Automatically queue onto workshop printers (ordered FIFO)")}
                    isRequired
                    hasSearch
                    triggerDisplay="labels"
                    options={outputs.map((d) => ({
                      value: d.id,
                      label: `${d.space ? `[${d.space}] ` : ""}${d.title}`,
                    }))}
                    value={targetDevices}
                    onChange={setTargetDevices}
                  />
                </>
              )}

              {mode === "form_capture" && (
                <>
                  <Selector
                    label={t("Business form / object (optional, blank = all matching dimension fields)")}
                    hasSearch
                    value={triggerObject}
                    onChange={(v) => setTriggerObject(v ?? "")}
                    options={[{ value: "", label: t("All forms matching this meter's dimension") }, ...businessEntities]}
                  />
                  <TextInput
                    label={t("Specific field name (optional, blank = any matching field)")}
                    value={triggerField}
                    onChange={setTriggerField}
                  />
                  <Selector
                    label={t("Preferred meter / scale")}
                    isRequired
                    value={sourceDevice}
                    onChange={(v) => setSourceDevice(v ?? "")}
                    options={meters.map((d) => ({
                      value: d.id,
                      label: `${d.space ? `[${d.space}] ` : ""}${d.title} (${d.unit || d.dimension || "meter"})`,
                    }))}
                  />
                  <NumberInput
                    label={t("Default capture count (1 = next single reading, 5 = 5-sample batch, 0 = stay linked)")}
                    isIntegerOnly
                    value={captureCount}
                    onChange={(n) => setCaptureCount(Number.isFinite(n) && n != null && n >= 0 ? Math.round(n) : 1)}
                  />
                </>
              )}
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" isDisabled={busy} onClick={onClose} />
              <Button
                label={t("Save wiring")}
                variant="primary"
                isLoading={busy}
                isDisabled={!createWire || !title.trim()}
                onClick={() => void save()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
