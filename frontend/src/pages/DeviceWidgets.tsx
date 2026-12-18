import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MultiSelector } from "@astryxdesign/core/MultiSelector";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { PrinterIcon, ScaleIcon } from "@heroicons/react/24/outline";
import { useEffect, useMemo, useRef, useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import {
  convertDeviceUnit,
  type DeviceQueueJob,
  type DeviceWireRule,
  useDeviceJobs,
  useDeviceLiveMap,
  useDeviceWires,
  useWorkspaceDevices,
  type WorkspaceDevice,
} from "../host/devices";
import { t } from "../i18n";
import { navigate } from "../router";
import type { Described } from "./describe";

type CaptureMode = "once" | "batch" | "continuous";

export function DeviceCaptureBar({
  dimension,
  targetUnit,
  objectType,
  fieldName,
  onCapture,
}: {
  dimension: string;
  targetUnit: string;
  objectType?: string;
  fieldName?: string;
  onCapture: (next: { amount: string; unit: string }, index: number, total: number) => void;
}) {
  const devicesRead = useWorkspaceDevices();
  const wiresRead = useDeviceWires();
  const liveMap = useDeviceLiveMap();

  const meters = useMemo(() => {
    if (devicesRead.status !== "ready") return [];
    const list = (devicesRead.data.records as WorkspaceDevice[]).filter(
      (d) => !d.archived && d.organ === "meter" && d.state !== "maintenance" && (!dimension || !d.dimension || d.dimension === dimension),
    );
    return list;
  }, [devicesRead, dimension]);

  const preferredRule = useMemo(() => {
    if (wiresRead.status !== "ready") return undefined;
    const rules = (wiresRead.data.records as DeviceWireRule[]).filter(
      (w) =>
        !w.archived &&
        w.enabled &&
        w.direction === "form_capture" &&
        (!w.triggerObject || w.triggerObject === objectType) &&
        (!w.triggerField || w.triggerField === fieldName),
    );
    return rules[0];
  }, [wiresRead, objectType, fieldName]);

  const [open, setOpen] = useState(false);
  const [selectedId, setSelectedId] = useState("");
  const [mode, setMode] = useState<CaptureMode>("once");
  const [batchTarget, setBatchTarget] = useState(5);
  const [armed, setArmed] = useState(false);
  const [capturedCount, setCapturedCount] = useState(0);
  const [lastStamp, setLastStamp] = useState("");
  const seenPlacementRef = useRef<number>(-1);
  const onCaptureRef = useRef(onCapture);
  onCaptureRef.current = onCapture;

  useEffect(() => {
    if (!preferredRule) return;
    if (preferredRule.sourceDevice && !selectedId) setSelectedId(preferredRule.sourceDevice);
    if (preferredRule.captureCount && preferredRule.captureCount > 1) {
      setMode("batch");
      setBatchTarget(preferredRule.captureCount);
    } else if (preferredRule.captureCount === 0 && preferredRule.sourceDevice) {
      setMode("continuous");
    }
  }, [preferredRule, selectedId]);

  const activeDevice = meters.find((m) => m.id === selectedId) ?? meters.find((m) => m.id === preferredRule?.sourceDevice) ?? meters[0];
  const live = activeDevice ? liveMap[activeDevice.id] : undefined;

  useEffect(() => {
    if (!armed || !activeDevice || !live) return;
    if (!live.stable || !live.value || Number(live.value) === 0) return;
    if (live.placementSeq <= seenPlacementRef.current) return;
    seenPlacementRef.current = live.placementSeq;

    const converted = convertDeviceUnit(live.value, live.unit || activeDevice.unit, targetUnit);
    const nextIdx = capturedCount + 1;
    const total = mode === "once" ? 1 : mode === "batch" ? batchTarget : 0;
    onCaptureRef.current({ amount: converted, unit: targetUnit }, nextIdx, total);
    setCapturedCount(nextIdx);
    setLastStamp(`${activeDevice.title} · ${converted} ${targetUnit}`);

    if (mode === "once" || (mode === "batch" && nextIdx >= batchTarget)) {
      setArmed(false);
    }
  }, [armed, activeDevice, live, mode, batchTarget, capturedCount, targetUnit]);

  if (meters.length === 0 || !activeDevice) return null;

  const startSession = (nextMode: CaptureMode) => {
    setMode(nextMode);
    setCapturedCount(0);
    seenPlacementRef.current = live?.placementSeq ?? 0;
    setArmed(true);
  };

  const takeCurrentNow = () => {
    const rawVal = live?.value || activeDevice.lastValue?.split(" ")[0] || "";
    if (!rawVal) return;
    const converted = convertDeviceUnit(rawVal, live?.unit || activeDevice.unit, targetUnit);
    const nextIdx = capturedCount + 1;
    const total = mode === "once" ? 1 : mode === "batch" ? batchTarget : 0;
    onCapture({ amount: converted, unit: targetUnit }, nextIdx, total);
    setCapturedCount(nextIdx);
    setLastStamp(`${activeDevice.title} · ${converted} ${targetUnit}`);
    if (mode === "once" || (mode === "batch" && nextIdx >= batchTarget)) {
      setArmed(false);
    }
  };

  const liveText = live?.value
    ? `${convertDeviceUnit(live.value, live.unit || activeDevice.unit, targetUnit)} ${targetUnit}`
    : activeDevice.lastValue || `0 ${targetUnit}`;

  return (
    <VStack gap={1.5}>
      <HStack gap={1.5} vAlign="center" wrap="wrap">
        <Button
          size="sm"
          variant={armed ? "primary" : "secondary"}
          icon={<ScaleIcon width={14} height={14} />}
          label={
            armed
              ? mode === "once"
                ? `${t("Waiting next reading")} · ${activeDevice.title}`
                : mode === "batch"
                  ? `${t("Sampling")} ${capturedCount}/${batchTarget} · ${activeDevice.title}`
                  : `${t("Live linked")} (${capturedCount}) · ${activeDevice.title}`
              : `${t("Read from device")} · ${activeDevice.title}`
          }
          onClick={() => setOpen((v) => !v)}
        />
        {lastStamp && !open && <Token size="sm" color="green" label={`${t("Captured")}: ${lastStamp}`} />}
      </HStack>

      {open && (
        <Card padding={3}>
          <VStack gap={2}>
            <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
              <HStack gap={2} vAlign="center" wrap="wrap">
                {meters.length > 1 ? (
                  <Selector
                    label={t("Select meter")}
                    isLabelHidden
                    size="sm"
                    value={activeDevice.id}
                    options={meters.map((m) => ({
                      value: m.id,
                      label: m.space ? `${m.space} · ${m.title}` : m.title,
                    }))}
                    onChange={(id) => {
                      setSelectedId(id ?? "");
                      setArmed(false);
                    }}
                  />
                ) : (
                  <Text type="body" weight="semibold">
                    {activeDevice.space ? `${activeDevice.space} · ${activeDevice.title}` : activeDevice.title}
                  </Text>
                )}
                <Token
                  size="sm"
                  color={live ? (live.stable ? "green" : "orange") : "blue"}
                  label={live ? (live.stable ? t("Reading stable") : t("Reading changing")) : t("Standby")}
                />
              </HStack>
              <Text type="code" weight="semibold">{liveText}</Text>
            </HStack>

            <HStack gap={1.5} vAlign="center" wrap="wrap">
              <Button
                size="sm"
                variant={armed && mode === "once" ? "primary" : "secondary"}
                label={t("Take next (1x)")}
                onClick={() => startSession("once")}
              />
              <Button
                size="sm"
                variant={armed && mode === "batch" ? "primary" : "secondary"}
                label={t("Next {n} readings").replace("{n}", String(batchTarget))}
                onClick={() => startSession("batch")}
              />
              <Selector
                label={t("Batch count")}
                isLabelHidden
                size="sm"
                value={String(batchTarget)}
                options={["3", "5", "10", "20"].map((n) => ({ value: n, label: `${n} ${t("times")}` }))}
                onChange={(n) => setBatchTarget(Number(n) || 5)}
              />
              <Button
                size="sm"
                variant={armed && mode === "continuous" ? "primary" : "secondary"}
                label={t("Keep connected")}
                onClick={() => startSession("continuous")}
              />
              { Boolean(live?.value || activeDevice.lastValue) && (
                <Button size="sm" variant="ghost" label={t("Fill current value")} onClick={takeCurrentNow} />
              )}
              {armed && (
                <Button size="sm" variant="ghost" label={t("Release")} onClick={() => setArmed(false)} />
              )}
            </HStack>
            <Text type="supporting" color="secondary">
              {armed
                ? t("Place the item on the device. Once stable, the reading fills automatically; lift to zero before the next sample.")
                : t("Choose whether to capture the next single reading, a fixed sampling batch, or stay linked for continuous entry.")}
            </Text>
          </VStack>
        </Card>
      )}
    </VStack>
  );
}

export function useAvailablePrinters() {
  const devicesRead = useWorkspaceDevices();
  return useMemo(() => {
    if (devicesRead.status !== "ready") return [];
    return (devicesRead.data.records as WorkspaceDevice[]).filter((d) => !d.archived && d.organ === "output");
  }, [devicesRead]);
}

export function DevicePrintDialog({
  described,
  id,
  title,
  values,
  onClose,
}: {
  described: Described;
  id: string;
  title: string;
  values: Record<string, unknown>;
  onClose: () => void;
}) {
  const printers = useAvailablePrinters();
  const jobsRead = useDeviceJobs();
  const actionsRead = useRead<Api.Action[]>("/v1/actions");
  const toast = useToast();

  const [selectedDevices, setSelectedDevices] = useState<string[]>(() =>
    printers[0] ? [printers[0].id] : [],
  );
  const [kind, setKind] = useState<"document" | "card" | "label">("document");
  const [copies, setCopies] = useState(1);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    if (selectedDevices.length === 0 && printers[0]) {
      setSelectedDevices([printers[0].id]);
    }
  }, [printers, selectedDevices.length]);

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

  const printAction = actionsRead.status === "ready"
    ? actionsRead.data.find((a) => a.schema === "build.device.print")
    : undefined;

  const printerOptions = printers.map((p) => {
    const q = queueCounts.get(p.id) ?? 0;
    const prefix = p.space ? `[${p.space}] ` : "";
    const suffix = p.state === "maintenance"
      ? ` (${t("Maintenance hold")})`
      : q > 0
        ? ` (${t("Queued")}: ${q})`
        : ` (${t("Standby ready")})`;
    return {
      value: p.id,
      label: `${prefix}${p.title}${suffix}`,
    };
  });

  const dispatchPrint = async () => {
    if (!printAction || selectedDevices.length === 0 || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const summaryLines = [
        `${t(described.entity.title || described.type)}: ${title} (${id})`,
        ...described.entity.fields
          .slice(0, 8)
          .flatMap((f) => {
            const v = values[f.name];
            if (v == null || v === "") return [];
            const rendered = typeof v === "object" ? JSON.stringify(v) : String(v);
            return [`${t(f.title || f.name)}: ${rendered}`];
          }),
      ];
      const kindLabel = kind === "card" ? t("Batch flow card") : kind === "label" ? t("Barcode label") : t("Workshop sheet");
      await send(printAction, selectedDevices[0], {
        devices: selectedDevices,
        kind,
        title: `${kindLabel} · ${title}`,
        sourceType: described.type,
        sourceId: id,
        content: summaryLines.join("\n"),
        copies: Math.max(1, copies),
      });
      reread();
      toast({
        body: t("Queued on {n} workshop printer(s) in order.").replace("{n}", String(selectedDevices.length)),
        endContent: <Button label={t("View queue")} variant="ghost" onClick={() => void navigate("/devices/queues")} />,
      });
      onClose();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={(open) => !open && !busy && onClose()} width={560} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Send to workshop printer")} onOpenChange={() => !busy && onClose()} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Could not queue print job")} description={failure} />}
              <MultiSelector
                label={t("Target printers (ordered FIFO queue per printer)")}
                isRequired
                hasSearch
                triggerDisplay="labels"
                options={printerOptions}
                value={selectedDevices}
                onChange={setSelectedDevices}
                placeholder={t("Choose one or more workshop printers…")}
              />
              <Selector
                label={t("Print template")}
                isRequired
                value={kind}
                onChange={(next) => setKind((next as "document" | "card" | "label") || "document")}
                options={[
                  { value: "document", label: t("Workshop notice / customer demand sheet") },
                  { value: "card", label: t("Production batch traveler card") },
                  { value: "label", label: t("Material / pallet barcode label") },
                ]}
              />
              <NumberInput
                label={t("Copies")}
                isIntegerOnly
                value={copies}
                onChange={(n) => setCopies(Number.isFinite(n) && n && n > 0 ? Math.min(50, Math.round(n)) : 1)}
              />
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} vAlign="center">
              <StackItem size="fill">
                <Button
                  size="sm"
                  variant="ghost"
                  icon={<PrinterIcon width={14} height={14} />}
                  label={t("Manage printers & queues")}
                  onClick={() => {
                    onClose();
                    void navigate("/devices/queues");
                  }}
                />
              </StackItem>
              <Button label={t("Cancel")} variant="secondary" isDisabled={busy} onClick={onClose} />
              <Button
                label={t("Queue print")}
                variant="primary"
                isLoading={busy}
                isDisabled={!printAction || selectedDevices.length === 0}
                onClick={() => void dispatchPrint()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
