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
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { KeyIcon, PrinterIcon, ScaleIcon, SignalIcon } from "@heroicons/react/24/outline";
import { useEffect, useMemo, useRef, useState } from "react";
import { type Api, reasonOf, reread, request, send, useRead } from "../host";
import {
  convertDeviceUnit,
  type DeviceDispatchRecord,
  ingestWorkspaceDeviceSignal,
  pairWorkspaceDevice,
  useDeviceDispatches,
  useWorkspaceDevices,
  type WorkspaceDevice,
} from "../host/devices";
import { t } from "../i18n";
import { navigate } from "../router";
import type { Described } from "./describe";

type CaptureMode = "once" | "batch" | "continuous";

export function DevicePairingPanel({ id, values }: { id: string; values: Record<string, unknown> }) {
  const toast = useToast();
  const [pairCode, setPairCode] = useState("");
  const [pairing, setPairing] = useState(false);
  const [testValue, setTestValue] = useState("");
  const [testEvent, setTestEvent] = useState("");
  const [pushing, setPushing] = useState(false);
  const [failure, setFailure] = useState("");

  const unit = typeof values.unit === "string" ? values.unit : "";
  const category = typeof values.category === "string" ? values.category : "";

  const issueCode = async () => {
    setPairing(true);
    setFailure("");
    try {
      const res = await pairWorkspaceDevice(id);
      setPairCode(res.code);
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setPairing(false);
    }
  };

  const pushSample = async () => {
    if (!testValue.trim() && !testEvent.trim()) return;
    setPushing(true);
    setFailure("");
    try {
      await ingestWorkspaceDeviceSignal(id, {
        value: testValue.trim(),
        unit: unit || undefined,
        event: testEvent.trim() || undefined,
        stable: true,
      });
      reread();
      toast({ body: t("Reading ingested into observation telemetry and evaluated against active automations.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setPushing(false);
    }
  };

  return (
    <VStack gap={4}>
      {failure && <Banner status="error" title={t("Device operation failed")} description={failure} />}
      <Card padding={4}>
        <VStack gap={3}>
          <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
            <VStack gap={0.5}>
              <Text type="body" weight="semibold">{t("Independent device credential")}</Text>
              <Text type="supporting" color="secondary">
                {t("Issue a 3-minute one-time pairing code to provision a dedicated dev_* hardware token decoupled from personal user accounts.")}
              </Text>
            </VStack>
            <Button
              size="sm"
              variant="secondary"
              icon={<KeyIcon width={14} height={14} />}
              label={t("Issue pairing code")}
              isLoading={pairing}
              onClick={() => void issueCode()}
            />
          </HStack>
          {pairCode && (
            <Banner
              status="info"
              title={`${t("One-time pairing code")}: ${pairCode}`}
              description={t("Exchange via POST /v1/devices/claim within 3 minutes. Rotate credential from More actions to revoke existing hardware daemons.")}
            />
          )}
        </VStack>
      </Card>

      {(category === "meter" || category === "sensor") && (
        <Card padding={4}>
          <VStack gap={3}>
            <VStack gap={0.5}>
              <Text type="body" weight="semibold">{t("Telemetry & signal verification")}</Text>
              <Text type="supporting" color="secondary">
                {t("Send a test reading or event to verify observation ring ingestion and published automations under Logic → Automations.")}
              </Text>
            </VStack>
            <HStack gap={2} vAlign="end" wrap="wrap">
              <StackItem size="fill">
                <TextInput
                  label={unit ? `${t("Reading value")} (${unit})` : t("Reading value")}
                  value={testValue}
                  onChange={setTestValue}
                  placeholder={t("e.g. 25.0")}
                />
              </StackItem>
              <StackItem size="fill">
                <TextInput
                  label={t("Event code (optional)")}
                  value={testEvent}
                  onChange={setTestEvent}
                  placeholder={t("e.g. threshold_alert")}
                />
              </StackItem>
              <Button
                variant="secondary"
                icon={<SignalIcon width={14} height={14} />}
                label={t("Send test signal")}
                isLoading={pushing}
                isDisabled={!testValue.trim() && !testEvent.trim()}
                onClick={() => void pushSample()}
              />
            </HStack>
          </VStack>
        </Card>
      )}
    </VStack>
  );
}

export function DeviceCaptureBar({
  dimension,
  targetUnit,
  onCapture,
}: {
  dimension: string;
  targetUnit: string;
  objectType?: string;
  fieldName?: string;
  onCapture: (next: { amount: string; unit: string }, index: number, total: number) => void;
}) {
  const devicesRead = useWorkspaceDevices();

  const meters = useMemo(() => {
    if (devicesRead.status !== "ready") return [];
    return (devicesRead.data.records as WorkspaceDevice[]).filter(
      (d) => !d.archived && d.category === "meter" && d.state !== "maintenance" && (!dimension || !d.dimension || d.dimension === dimension),
    );
  }, [devicesRead, dimension]);

  const [open, setOpen] = useState(false);
  const [selectedId, setSelectedId] = useState("");
  const [mode, setMode] = useState<CaptureMode>("once");
  const [batchTarget, setBatchTarget] = useState(5);
  const [armed, setArmed] = useState(false);
  const [capturedCount, setCapturedCount] = useState(0);
  const [lastStamp, setLastStamp] = useState("");
  const [polledDevice, setPolledDevice] = useState<WorkspaceDevice | null>(null);
  const seenSampleSeqRef = useRef<number>(-1);
  const onCaptureRef = useRef(onCapture);
  onCaptureRef.current = onCapture;

  const baseDevice = meters.find((m) => m.id === selectedId) ?? meters[0];
  const activeDevice = polledDevice && baseDevice && polledDevice.id === baseDevice.id ? polledDevice : baseDevice;

  useEffect(() => {
    if ((!armed && !open) || !baseDevice) return;
    let alive = true;
    const poll = async () => {
      try {
        const view = await request<Api.RecordView>(`/v1/records/build.device/${encodeURIComponent(baseDevice.id)}`);
        if (alive && view?.record) {
          setPolledDevice(view.record as unknown as WorkspaceDevice);
        }
      } catch {
      }
    };
    void poll();
    const timer = window.setInterval(() => void poll(), 900);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, [armed, open, baseDevice?.id]);

  useEffect(() => {
    if (!armed || !activeDevice) return;
    const seq = activeDevice.sampleSeq ?? 0;
    const numVal = activeDevice.lastNumericValue;
    if (!activeDevice.stable || numVal == null || numVal === 0 || seq <= seenSampleSeqRef.current) return;
    seenSampleSeqRef.current = seq;

    const converted = convertDeviceUnit(String(numVal), activeDevice.unit, targetUnit);
    const nextIdx = capturedCount + 1;
    const total = mode === "once" ? 1 : mode === "batch" ? batchTarget : 0;
    onCaptureRef.current({ amount: converted, unit: targetUnit }, nextIdx, total);
    setCapturedCount(nextIdx);
    setLastStamp(`${activeDevice.title} · ${converted} ${targetUnit}`);

    if (mode === "once" || (mode === "batch" && nextIdx >= batchTarget)) {
      setArmed(false);
    }
  }, [armed, activeDevice, mode, batchTarget, capturedCount, targetUnit]);

  if (meters.length === 0 || !activeDevice) return null;

  const startSession = (nextMode: CaptureMode) => {
    setMode(nextMode);
    setCapturedCount(0);
    seenSampleSeqRef.current = activeDevice.sampleSeq ?? 0;
    setArmed(true);
  };

  const takeCurrentNow = () => {
    const rawVal = activeDevice.lastNumericValue != null
      ? String(activeDevice.lastNumericValue)
      : activeDevice.lastValue?.split(" ")[0] || "";
    if (!rawVal) return;
    const converted = convertDeviceUnit(rawVal, activeDevice.unit, targetUnit);
    const nextIdx = capturedCount + 1;
    const total = mode === "once" ? 1 : mode === "batch" ? batchTarget : 0;
    onCapture({ amount: converted, unit: targetUnit }, nextIdx, total);
    setCapturedCount(nextIdx);
    setLastStamp(`${activeDevice.title} · ${converted} ${targetUnit}`);
    if (mode === "once" || (mode === "batch" && nextIdx >= batchTarget)) {
      setArmed(false);
    }
  };

  const liveText = activeDevice.lastNumericValue != null
    ? `${convertDeviceUnit(String(activeDevice.lastNumericValue), activeDevice.unit, targetUnit)} ${targetUnit}`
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
                  : `${t("Continuous capture")} (${capturedCount}) · ${activeDevice.title}`
              : `${t("Read from meter")} · ${activeDevice.title}`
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
                      label: m.area ? `${m.area} · ${m.title}` : m.title,
                    }))}
                    onChange={(id) => {
                      setSelectedId(id ?? "");
                      setPolledDevice(null);
                      setArmed(false);
                    }}
                  />
                ) : (
                  <Text type="body" weight="semibold">
                    {activeDevice.area ? `${activeDevice.area} · ${activeDevice.title}` : activeDevice.title}
                  </Text>
                )}
                <Token
                  size="sm"
                  color={activeDevice.stable ? "green" : "blue"}
                  label={activeDevice.stable ? t("Reading stable") : t("Standby")}
                />
              </HStack>
              <Text type="code" weight="semibold">{liveText}</Text>
            </HStack>

            <HStack gap={1.5} vAlign="center" wrap="wrap">
              <Button
                size="sm"
                variant={armed && mode === "once" ? "primary" : "secondary"}
                label={t("Next reading (1x)")}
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
                options={["3", "5", "10", "20"].map((n) => ({ value: n, label: `${n} ${t("samples")}` }))}
                onChange={(n) => setBatchTarget(Number(n) || 5)}
              />
              <Button
                size="sm"
                variant={armed && mode === "continuous" ? "primary" : "secondary"}
                label={t("Continuous capture")}
                onClick={() => startSession("continuous")}
              />
              {Boolean(activeDevice.lastNumericValue != null || activeDevice.lastValue) && (
                <Button size="sm" variant="ghost" label={t("Fill current value")} onClick={takeCurrentNow} />
              )}
              {armed && (
                <Button size="sm" variant="ghost" label={t("Stop")} onClick={() => setArmed(false)} />
              )}
            </HStack>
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
    return (devicesRead.data.records as WorkspaceDevice[]).filter((d) => !d.archived && d.category === "printer");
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
  const dispatchesRead = useDeviceDispatches();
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
    if (dispatchesRead.status === "ready") {
      for (const d of dispatchesRead.data.records as DeviceDispatchRecord[]) {
        if (!d.archived && d.device && ["pending", "accepted", "running", "stuck"].includes(d.state)) {
          counts.set(d.device, (counts.get(d.device) ?? 0) + 1);
        }
      }
    }
    return counts;
  }, [dispatchesRead]);

  const enqueueAction = actionsRead.status === "ready"
    ? actionsRead.data.find((a) => a.schema === "build.device.enqueue")
    : undefined;

  const printerOptions = printers.map((p) => {
    const q = queueCounts.get(p.id) ?? 0;
    const prefix = p.area ? `${p.area} · ` : "";
    const suffix = p.state === "maintenance"
      ? ` (${t("Maintenance")})`
      : q > 0
        ? ` (${t("Queued")}: ${q})`
        : "";
    return {
      value: p.id,
      label: `${prefix}${p.title}${suffix}`,
    };
  });

  const dispatchPrint = async () => {
    if (!enqueueAction || selectedDevices.length === 0 || busy) return;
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
      const kindLabel = kind === "card" ? t("Flow card") : kind === "label" ? t("Barcode label") : t("Document sheet");
      await send(enqueueAction, selectedDevices[0], {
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
        body: t("Queued on {n} print terminal(s) in FIFO order.").replace("{n}", String(selectedDevices.length)),
        endContent: <Button label={t("Device dispatches")} variant="ghost" onClick={() => void navigate("/operations/dispatches")} />,
      });
      onClose();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={(open) => !open && !busy && onClose()} width={540} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Send to print terminal")} onOpenChange={() => !busy && onClose()} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Could not queue print dispatch")} description={failure} />}
              <MultiSelector
                label={t("Target print terminals")}
                isRequired
                hasSearch
                triggerDisplay="labels"
                options={printerOptions}
                value={selectedDevices}
                onChange={setSelectedDevices}
                placeholder={t("Select one or more print terminals…")}
              />
              <Selector
                label={t("Output format")}
                isRequired
                value={kind}
                onChange={(next) => setKind((next as "document" | "card" | "label") || "document")}
                options={[
                  { value: "document", label: t("Document sheet") },
                  { value: "card", label: t("Batch / traveler card") },
                  { value: "label", label: t("Barcode / item label") },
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
                  label={t("Device dispatches")}
                  onClick={() => {
                    onClose();
                    void navigate("/operations/dispatches");
                  }}
                />
              </StackItem>
              <Button label={t("Cancel")} variant="secondary" isDisabled={busy} onClick={onClose} />
              <Button
                label={t("Enqueue")}
                variant="primary"
                isLoading={busy}
                isDisabled={!enqueueAction || selectedDevices.length === 0}
                onClick={() => void dispatchPrint()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
