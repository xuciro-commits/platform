import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { Token } from "@astryxdesign/core/Token";
import { useCallback, useEffect, useMemo, useState } from "react";
import {
  type Api,
  evaluateObservation,
  readObservation,
  reasonOf,
  reread,
  send,
  useObservationStream,
  useRead,
} from "../host";
import { t } from "../i18n";
import type { Described } from "./describe";
import { useGutter } from "./frame";
import type { Options } from "./options";
import {
  buildPlanViewport,
  buildPlanZones,
  classifyPlanSubjects,
  detectZoneField,
  type PlanSubject,
  type PlanTemporalMode,
  readPlanDeclaration,
} from "./planModel";
import { epistemicTokenMeta, PlanStage } from "./PlanStage";
import { planStyles as styles } from "./planStyles";

export type PlanViewProps = {
  described: Described;
  rows: Record<string, unknown>[];
  refs?: Api.RecordPage["refs"];
  rowActions?: Api.RecordPage["actions"];
  observations: Api.ObservationInfo[];
  options: Options;
  activeId?: string | null;
  onSelect: (id: string) => void;
};

export function PlanView({
  described,
  rows,
  refs,
  rowActions,
  observations,
  options,
  activeId,
  onSelect,
}: PlanViewProps) {
  const gutter = useGutter();
  const toast = useToast();
  const [mode, setMode] = useState<PlanTemporalMode>("live");
  const [cutoffInput, setCutoffInput] = useState(() => new Date().toISOString().replace(/\.\d{3}Z$/, "Z"));
  const [appliedCutoff, setAppliedCutoff] = useState(() => cutoffInput);
  const [replayResults, setReplayResults] = useState<Record<string, Api.ObservationResult>>({});
  const [replayBusy, setReplayBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const [evalBusyId, setEvalBusyId] = useState<string | null>(null);
  const [showCancelled, setShowCancelled] = useState(false);
  const [verifying, setVerifying] = useState<PlanSubject | null>(null);
  const [verifyReason, setVerifyReason] = useState("");
  const [verifyBusy, setVerifyBusy] = useState(false);

  const [selectedObsKey, setSelectedObsKey] = useState(() =>
    observations[0] ? `${observations[0].ref.app}/${observations[0].ref.name}` : "",
  );

  useEffect(() => {
    if (!observations.length) return;
    const exists = observations.some((o) => `${o.ref.app}/${o.ref.name}` === selectedObsKey);
    if (!exists) setSelectedObsKey(`${observations[0].ref.app}/${observations[0].ref.name}`);
  }, [observations, selectedObsKey]);

  const activeObservation = useMemo(
    () => observations.find((o) => `${o.ref.app}/${o.ref.name}` === selectedObsKey) ?? observations[0],
    [observations, selectedObsKey],
  );

  const planDecl = useMemo(() => readPlanDeclaration(described.entity.view), [described.entity.view]);
  const zoneField = useMemo(() => detectZoneField(described, planDecl), [described, planDecl]);
  const zoneRefType = zoneField?.type === "reference" && zoneField.ref ? zoneField.ref : null;
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const zoneFields = entities.status === "ready" ? entities.data.find((type) => type.type === zoneRefType)?.fields : undefined;
  const zoneRead = useRead<Api.RecordPage>(zoneRefType ? `/v1/records/${zoneRefType}?limit=100` : null);
  const zoneRecords = useMemo(
    () => (zoneRead.status === "ready" ? (zoneRead.data.records as Record<string, unknown>[]) : []),
    [zoneRead],
  );

  const zones = useMemo(
    () =>
      buildPlanZones({
        decl: planDecl,
        zoneRecords,
        zoneFields,
        zoneOptions: zoneField ? options[zoneField.name] : undefined,
        fence: activeObservation?.definition.intervals?.fence,
        rows,
        zoneField,
      }),
    [activeObservation, options, planDecl, rows, zoneField, zoneFields, zoneRecords],
  );

  const recordIds = useMemo(() => rows.map((row) => String(row.id ?? "")).filter(Boolean), [rows]);

  const stream = useObservationStream({
    app: activeObservation?.ref.app ?? "",
    name: activeObservation?.ref.name ?? "",
    records: recordIds,
    enabled: mode === "live" && Boolean(activeObservation),
  });

  const loadReplay = useCallback(
    async (targetMode: PlanTemporalMode, cutoffIso: string) => {
      if (targetMode === "live" || !activeObservation || recordIds.length === 0) return;
      const untilDate = new Date(cutoffIso);
      if (Number.isNaN(untilDate.getTime())) {
        setFailure(t("Enter a valid ISO-8601 UTC timestamp."));
        return;
      }
      setReplayBusy(true);
      setFailure("");
      const winSec = Math.max(60, activeObservation.definition.windowSeconds || 300);
      const sinceIso = new Date(untilDate.getTime() - winSec * 1000).toISOString();
      const untilFormatted = untilDate.toISOString();
      const readMode = activeObservation.definition.intervals ? "intervals" : "summary";
      try {
        const entries = await Promise.all(
          recordIds.slice(0, 64).map(async (recId) => {
            const res = await readObservation(activeObservation.ref.app, activeObservation.ref.name, {
              record: recId,
              since: sinceIso,
              until: untilFormatted,
              ...(targetMode === "audit" ? { knownAt: untilFormatted } : {}),
              mode: readMode,
            });
            return [recId, res] as const;
          }),
        );
        setReplayResults(Object.fromEntries(entries));
      } catch (problem) {
        setFailure(reasonOf(problem));
      } finally {
        setReplayBusy(false);
      }
    },
    [activeObservation, recordIds],
  );

  useEffect(() => {
    if (mode !== "live") void loadReplay(mode, appliedCutoff);
  }, [appliedCutoff, loadReplay, mode]);

  const subjects = useMemo(
    () =>
      classifyPlanSubjects({
        rows,
        described,
        zones,
        zoneField,
        refs,
        rowActions,
        mode,
        liveFrames: stream.frames,
        replayResults,
        hasDecision: Boolean(activeObservation?.definition.decision),
      }),
    [activeObservation, described, mode, refs, replayResults, rowActions, rows, stream.frames, zoneField, zones],
  );

  const activeSubjects = useMemo(() => subjects.filter((s) => s.epistemic !== "cancelled"), [subjects]);
  const cancelledSubjects = useMemo(() => subjects.filter((s) => s.epistemic === "cancelled"), [subjects]);
  const listedSubjects = showCancelled ? subjects : activeSubjects;
  const activePoses = useMemo(() => activeSubjects.flatMap((s) => (s.pose ? [s.pose] : [])), [activeSubjects]);
  const viewport = useMemo(() => buildPlanViewport(zones, activePoses), [activePoses, zones]);

  const runAutoEvaluate = async (subject: PlanSubject) => {
    if (!activeObservation) return;
    setEvalBusyId(subject.id);
    setFailure("");
    try {
      const res = await evaluateObservation(activeObservation.ref.app, activeObservation.ref.name, {
        record: subject.id,
        until: new Date().toISOString(),
        key: `plan-eval-${subject.id}-${subject.revision}-${Date.now()}`,
      });
      if (res.matched && res.receipt) {
        toast({ body: t("Arrival confirmed from telemetry evidence.") });
        reread();
      } else {
        setFailure(t("Telemetry evidence did not match the confirmation threshold."));
      }
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setEvalBusyId(null);
    }
  };

  const openManualVerify = (subject: PlanSubject) => {
    setVerifying(subject);
    setVerifyReason("");
    setFailure("");
  };

  const submitManualVerify = async () => {
    if (!verifying?.manualAction || !verifying.manualReasonField || !verifyReason.trim()) return;
    setVerifyBusy(true);
    setFailure("");
    try {
      const payload: Record<string, unknown> = { [verifying.manualReasonField]: verifyReason.trim() };
      if (zoneField && verifying.zoneId && verifying.manualAction.payload.some((p) => p.name === zoneField.name)) {
        payload[zoneField.name] = verifying.zoneId;
      }
      await send(verifying.manualAction, verifying.id, payload, verifying.revision);
      toast({ body: t("Manual verification recorded.") });
      setVerifying(null);
      setVerifyReason("");
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setVerifyBusy(false);
    }
  };

  return (
    <VStack gap={3} paddingInline={gutter} paddingBlockEnd={gutter} xstyle={styles.root}>
      <HStack gap={2} vAlign="center" wrap="wrap">
        <SegmentedControl
          size="sm"
          label={t("Temporal perspective")}
          value={mode}
          onChange={(next) => {
            const nextMode = next as PlanTemporalMode;
            setMode(nextMode);
            if (nextMode !== "live") setAppliedCutoff(cutoffInput.trim());
          }}
        >
          <SegmentedControlItem value="live" label={t("Live")} />
          <SegmentedControlItem value="audit" label={t("Known then")} />
          <SegmentedControlItem value="postmortem" label={t("Full evidence")} />
        </SegmentedControl>

        {mode !== "live" && (
          <HStack gap={1.5} vAlign="center">
            <VStack xstyle={styles.toolbarInput}>
              <TextInput
                label={t("Cutoff time (UTC)")}
                isLabelHidden
                size="sm"
                value={cutoffInput}
                onChange={setCutoffInput}
                placeholder={t("UTC timestamp (ISO-8601)")}
              />
            </VStack>
            <Button
              label={t("Apply cutoff")}
              size="sm"
              variant="secondary"
              isLoading={replayBusy}
              onClick={() => setAppliedCutoff(cutoffInput.trim())}
            />
          </HStack>
        )}

        {observations.length > 1 && (
          <Selector
            label={t("Observation source")}
            isLabelHidden
            size="sm"
            variant="secondary"
            value={selectedObsKey}
            onChange={setSelectedObsKey}
            options={observations.map((o) => ({ value: `${o.ref.app}/${o.ref.name}`, label: o.definition.title || o.ref.name }))}
          />
        )}

        <StackItem size="fill" />

        {viewport.schematic && <Token label={t("Schematic grid")} color="gray" size="sm" />}
        {mode === "live" && activeObservation && (
          <Token
            label={stream.status === "live" ? t("Live stream") : t("Connecting stream")}
            color={stream.status === "live" ? "green" : "gray"}
            size="sm"
          />
        )}
        {cancelledSubjects.length > 0 && (
          <ToggleButton
            size="sm"
            label={`${t("Cancelled")} (${cancelledSubjects.length})`}
            isPressed={showCancelled}
            onPressedChange={setShowCancelled}
          />
        )}
      </HStack>

      {failure && <Banner status="error" title={t("Verification blocked")} description={failure} />}

      <HStack gap={0} xstyle={styles.workspaceSplit}>
        <PlanStage zones={zones} activeSubjects={activeSubjects} viewport={viewport} activeId={activeId} onSelect={onSelect} />

        <VStack gap={2} xstyle={styles.inspector} role="complementary" aria-label={t("Spatial subjects")}>
          <HStack vAlign="center">
            <Heading level={4}>{t("Spatial subjects")}</Heading>
            <StackItem size="fill" />
            <Text type="supporting" color="secondary" hasTabularNumbers>{listedSubjects.length}</Text>
          </HStack>

          {listedSubjects.length === 0 ? (
            <EmptyState
              isCompact
              headingLevel={4}
              title={t("No active subjects")}
              description={t("Active assignments and tracked subjects appear here.")}
            />
          ) : (
            listedSubjects.map((subject) => {
              const badge = epistemicTokenMeta(subject.epistemic);
              const isSelected = activeId === subject.id;
              const isGhost = subject.epistemic === "uncertain" || subject.epistemic === "gap";
              const segmentChain = subject.segments?.length
                ? Array.from(new Set(subject.segments.map((seg) => seg.device))).join(" → ")
                : subject.device;

              return (
                <VStack
                  key={subject.id}
                  gap={1.5}
                  xstyle={[
                    styles.subjectRow,
                    isSelected && styles.subjectRowActive,
                    isGhost && styles.subjectRowGhost,
                    subject.epistemic === "discrepancy" && styles.subjectRowDiscrepancy,
                  ]}
                  onClick={() => onSelect(subject.id)}
                >
                  <HStack gap={1.5} vAlign="center" wrap="wrap">
                    <Text type="label" weight="semibold" maxLines={1}>{subject.title}</Text>
                    <StackItem size="fill" />
                    <Token label={badge.label} color={badge.color} size="sm" />
                  </HStack>

                  <HStack gap={1.5} vAlign="center" wrap="wrap">
                    {subject.zoneTitle && <Text type="supporting" color="secondary">{`${t("Zone")}: ${subject.zoneTitle}`}</Text>}
                    {subject.actualZoneTitle && <Text type="supporting" color="secondary">{`${t("Observed in")}: ${subject.actualZoneTitle}`}</Text>}
                    {segmentChain && <Text type="supporting" color="secondary" hasTabularNumbers>{`${t("Device")}: ${segmentChain}`}</Text>}
                  </HStack>

                  {subject.reading && (
                    <Text type="label" hasTabularNumbers>{subject.reading}</Text>
                  )}

                  {subject.pose && (
                    <Text type="supporting" color="secondary" hasTabularNumbers>
                      {`(${subject.pose.x.toFixed(1)}, ${subject.pose.y.toFixed(1)}) ±${subject.pose.accuracy.toFixed(1)} m`}
                    </Text>
                  )}

                  {subject.manualReason && <Text type="supporting" color="secondary">{`${t("Verified reason")}: ${subject.manualReason}`}</Text>}
                  {isGhost && <Text type="supporting" color="secondary">{t("Automated confirmation is blocked until telemetry is unambiguous.")}</Text>}

                  {subject.epistemic !== "cancelled" && (
                    <HStack gap={1.5} vAlign="center" wrap="wrap">
                      {mode === "live" && Boolean(activeObservation?.definition.decision) && (
                        <Button
                          size="sm"
                          variant={subject.canEvaluate ? "primary" : "secondary"}
                          label={t("Auto-evaluate")}
                          isLoading={evalBusyId === subject.id}
                          onClick={(e) => {
                            e.stopPropagation();
                            void runAutoEvaluate(subject);
                          }}
                        />
                      )}
                      {subject.manualAction && (isGhost || subject.epistemic === "reserved" || subject.epistemic === "discrepancy") && (
                        <Button
                          size="sm"
                          variant="secondary"
                          label={t("Manual verify")}
                          onClick={(e) => {
                            e.stopPropagation();
                            openManualVerify(subject);
                          }}
                        />
                      )}
                    </HStack>
                  )}
                </VStack>
              );
            })
          )}
        </VStack>
      </HStack>

      {verifying && (
        <Dialog isOpen onOpenChange={() => !verifyBusy && setVerifying(null)} width={520} purpose="form">
          <Layout
            padding={4}
            header={<DialogHeader title={t("Manual verify")} onOpenChange={() => !verifyBusy && setVerifying(null)} />}
            content={
              <LayoutContent>
                <VStack gap={3}>
                  <Banner
                    status="warning"
                    title={epistemicTokenMeta(verifying.epistemic).label}
                    description={t("Telemetry cannot confirm physical containment automatically. Record the human verification evidence to proceed.")}
                  />
                  <TextInput
                    label={t("Verification reason")}
                    isRequired
                    value={verifyReason}
                    onChange={setVerifyReason}
                    placeholder={t("State visual or physical evidence")}
                  />
                </VStack>
              </LayoutContent>
            }
            footer={
              <LayoutFooter>
                <HStack gap={2} vAlign="center">
                  <StackItem size="fill" />
                  <Button label={t("Cancel")} variant="secondary" isDisabled={verifyBusy} onClick={() => setVerifying(null)} />
                  <Button
                    label={t("Confirm manual verification")}
                    variant="primary"
                    isLoading={verifyBusy}
                    isDisabled={!verifyReason.trim() || verifyBusy}
                    onClick={() => void submitManualVerify()}
                  />
                </HStack>
              </LayoutFooter>
            }
          />
        </Dialog>
      )}
    </VStack>
  );
}
