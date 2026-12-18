import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Switch } from "@astryxdesign/core/Switch";
import { TextInput } from "@astryxdesign/core/TextInput";
import { BellAlertIcon, BoltIcon, PrinterIcon, ScaleIcon } from "@heroicons/react/24/outline";
import { useState } from "react";
import { type Api, reasonOf, reread, send } from "../host";
import { type DeviceOrgan, pushDeviceSignal, type WorkspaceDevice } from "../host/devices";
import { t } from "../i18n";

export function RegisterDeviceDialog({
  actions,
  onClose,
  onCreated,
}: {
  actions: Api.Action[];
  onClose: () => void;
  onCreated: () => void;
}) {
  const createAction = actions.find((a) => a.schema === "build.device.create");
  const [title, setTitle] = useState(() => t("Workshop 3 Main Printer"));
  const [name, setName] = useState("ws3-main-printer");
  const [space, setSpace] = useState(() => t("Workshop 3"));
  const [organ, setOrgan] = useState<DeviceOrgan>("output");
  const [dimension, setDimension] = useState("document");
  const [unit, setUnit] = useState("");
  const [deliveryMode, setDeliveryMode] = useState<"standby" | "guarded">("standby");
  const [protocol, setProtocol] = useState("zpl");
  const [endpoint, setEndpoint] = useState("tcp://192.168.3.21:9100");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const applyPreset = (preset: "printer" | "scale" | "sensor" | "actuator") => {
    if (preset === "printer") {
      setTitle(t("Workshop 3 Main Printer"));
      setName("ws3-main-printer");
      setSpace(t("Workshop 3"));
      setOrgan("output");
      setDimension("document");
      setUnit("");
      setDeliveryMode("standby");
      setProtocol("zpl");
      setEndpoint("tcp://192.168.3.21:9100");
    } else if (preset === "scale") {
      setTitle(t("Warehouse 1 Bench Scale"));
      setName("wh1-bench-scale");
      setSpace(t("Raw Warehouse"));
      setOrgan("meter");
      setDimension("mass");
      setUnit("kg");
      setDeliveryMode("standby");
      setProtocol("sics");
      setEndpoint("tcp://192.168.1.50:9001");
    } else if (preset === "sensor") {
      setTitle(t("Workshop 3 Env & Andon Sensor"));
      setName("ws3-env-andon");
      setSpace(t("Workshop 3"));
      setOrgan("sensor");
      setDimension("temperature");
      setUnit("°C");
      setDeliveryMode("standby");
      setProtocol("mqtt");
      setEndpoint("mqtt://broker.local/ws3/env");
    } else {
      setTitle(t("Line 1 Pass-Through Gate Actuator"));
      setName("line1-stopper-plc");
      setSpace(t("Assembly Line 1"));
      setOrgan("actuator");
      setDimension("interlock");
      setUnit("");
      setDeliveryMode("guarded");
      setProtocol("modbus-tcp");
      setEndpoint("tcp://192.168.2.88:502");
    }
  };

  const submitCreate = async () => {
    if (!createAction || !title.trim() || !name.trim() || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const id = `DEV-${name.trim().toUpperCase().replace(/[^A-Z0-9_-]/g, "-")}`;
      await send(
        createAction,
        id,
        {
          name: name.trim().toLowerCase(),
          title: title.trim(),
          space: space.trim(),
          organ,
          dimension: dimension.trim(),
          unit: unit.trim(),
          deliveryMode,
          protocol: protocol.trim(),
          endpoint: endpoint.trim(),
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
        header={<DialogHeader title={t("Register shared physical device")} onOpenChange={() => !busy && onClose()} />}
        content={
          <LayoutContent>
            <VStack gap={3}>
              <HStack gap={1.5} wrap="wrap">
                <Button size="sm" variant="secondary" icon={<PrinterIcon width={14} height={14} />} label={t("Preset: Workshop printer")} onClick={() => applyPreset("printer")} />
                <Button size="sm" variant="secondary" icon={<ScaleIcon width={14} height={14} />} label={t("Preset: Shared scale")} onClick={() => applyPreset("scale")} />
                <Button size="sm" variant="secondary" icon={<BellAlertIcon width={14} height={14} />} label={t("Preset: Env / Andon sensor")} onClick={() => applyPreset("sensor")} />
                <Button size="sm" variant="secondary" icon={<BoltIcon width={14} height={14} />} label={t("Preset: Shopfloor actuator")} onClick={() => applyPreset("actuator")} />
              </HStack>

              <FormLayout defaultOptionality="optional">
                {failure && <Banner status="error" title={t("Could not register device")} description={failure} />}
                <TextInput label={t("Device name")} isRequired value={title} onChange={setTitle} />
                <TextInput label={t("Device code")} isRequired value={name} onChange={setName} />
                <TextInput label={t("Location / workshop")} value={space} onChange={setSpace} />
                <Selector
                  label={t("Device category")}
                  isRequired
                  value={organ}
                  onChange={(v) => setOrgan((v as DeviceOrgan) || "meter")}
                  options={[
                    { value: "meter", label: t("Measurement & sampling (scales, calipers, meters)") },
                    { value: "output", label: t("Standby print & display (printers, labelers, boards)") },
                    { value: "sensor", label: t("Environment & signal sensor (temp, odor, light, Andon)") },
                    { value: "actuator", label: t("Guarded physical muscle (AGV, PLC gate, lock)") },
                  ]}
                />
                <Selector
                  label={t("Physical dimension / media")}
                  value={dimension}
                  onChange={(v) => setDimension(v ?? "")}
                  options={[
                    { value: "mass", label: t("Mass / weight (mass)") },
                    { value: "document", label: t("Documents, cards & labels (document)") },
                    { value: "temperature", label: t("Temperature (temperature)") },
                    { value: "humidity", label: t("Humidity (humidity)") },
                    { value: "odor", label: t("Gas / odor / VOC (odor)") },
                    { value: "light", label: t("Light / optical pass (light)") },
                    { value: "signal", label: t("Andon / discrete button pulse (signal)") },
                    { value: "length", label: t("Length / thickness (length)") },
                    { value: "interlock", label: t("Mechanical actuator / interlock") },
                  ]}
                />
                <TextInput label={t("Default unit (e.g. kg, g, °C, ppm)")} value={unit} onChange={setUnit} />
                <Selector
                  label={t("Execution mode")}
                  value={deliveryMode}
                  onChange={(v) => setDeliveryMode((v as "standby" | "guarded") || "standby")}
                  options={[
                    { value: "standby", label: t("Standby ordered FIFO queue / immediate live reading") },
                    { value: "guarded", label: t("Guarded interlock / scan-at-device confirmation") },
                  ]}
                />
                <TextInput label={t("Driver protocol")} value={protocol} onChange={setProtocol} />
                <TextInput label={t("Physical endpoint")} value={endpoint} onChange={setEndpoint} />
              </FormLayout>
            </VStack>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" isDisabled={busy} onClick={onClose} />
              <Button
                label={t("Register device")}
                variant="primary"
                isLoading={busy}
                isDisabled={!createAction || !title.trim() || !name.trim()}
                onClick={() => void submitCreate()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

export function SimulateSignalDialog({ device, onClose }: { device: WorkspaceDevice; onClose: () => void }) {
  const [value, setValue] = useState(device.organ === "meter" ? "12.50" : "32.8");
  const [unit, setUnit] = useState(device.unit || (device.organ === "meter" ? "kg" : "°C"));
  const [event, setEvent] = useState(device.organ === "sensor" ? "alert" : "");
  const [stable, setStable] = useState(true);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState("");
  const [failure, setFailure] = useState("");

  const sendSample = async (overrideVal?: string, overrideStable?: boolean) => {
    setBusy(true);
    setFailure("");
    try {
      const res = await pushDeviceSignal(device.id, {
        value: overrideVal ?? value,
        unit,
        stable: overrideStable ?? stable,
        event: event.trim() || undefined,
        force: true,
      });
      reread();
      const fired = res.triggeredWires?.length ?? 0;
      setResult(
        fired > 0
          ? t("Pushed {v} {u} — triggered {n} wiring rule(s) ({q} device job(s), {s} action(s)).")
              .replace("{v}", res.sample.value)
              .replace("{u}", res.sample.unit || "")
              .replace("{n}", String(fired))
              .replace("{q}", String(res.queuedJobs))
              .replace("{s}", String(res.executedSteps))
          : t("Live reading updated: {v} {u} (placement #{p}).")
              .replace("{v}", res.sample.value)
              .replace("{u}", res.sample.unit || "")
              .replace("{p}", String(res.sample.placementSeq)),
      );
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={(open) => !open && !busy && onClose()} width={500} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={`${t("Live test")} · ${device.title}`} onOpenChange={() => !busy && onClose()} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Signal failed")} description={failure} />}
              {result && <Banner status="success" title={result} />}
              <TextInput label={t("Reading / signal value")} isRequired value={value} onChange={setValue} />
              <TextInput label={t("Unit")} value={unit} onChange={setUnit} />
              {device.organ === "sensor" && (
                <TextInput label={t("Signal event code (e.g. andon_red, odor_high, pass)")} value={event} onChange={setEvent} />
              )}
              {device.organ === "meter" && <Switch label={t("Reading settled & stable")} value={stable} onChange={setStable} />}
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign={device.organ === "meter" ? "between" : "end"} wrap="wrap">
              {device.organ === "meter" && (
                <Button
                  size="sm"
                  variant="secondary"
                  label={t("Reset to zero (0)")}
                  isDisabled={busy}
                  onClick={() => void sendSample("0", true)}
                />
              )}
              <HStack gap={2}>
                <Button label={t("Close")} variant="secondary" isDisabled={busy} onClick={onClose} />
                <Button
                  label={device.organ === "meter" ? t("Push reading") : t("Emit signal")}
                  variant="primary"
                  isLoading={busy}
                  onClick={() => void sendSample()}
                />
              </HStack>
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
