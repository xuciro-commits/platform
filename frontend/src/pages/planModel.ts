import type { Api } from "../host";
import type { Described } from "./describe";
import {
  checkZoneContainment,
  extractPose,
  type PlanPose,
  type PlanZone,
} from "./planGeometry";
import { plain } from "./values";

export {
  buildPlanViewport,
  buildPlanZones,
  checkZoneContainment,
  detectZoneField,
  extractPose,
  type PlanPose,
  type PlanViewDeclaration,
  type PlanViewport,
  type PlanZone,
  projectPoint,
  readPlanDeclaration,
} from "./planGeometry";

export type PlanTemporalMode = "live" | "audit" | "postmortem";

export type PlanEpistemicState =
  | "measuring"
  | "measured"
  | "confirmed"
  | "reserved"
  | "uncertain"
  | "gap"
  | "discrepancy"
  | "cancelled";

export type PlanSubject = {
  id: string;
  title: string;
  revision: number;
  stateName: string;
  stateTitle: string;
  zoneId: string;
  zoneTitle: string;
  actualZoneId?: string;
  actualZoneTitle?: string;
  epistemic: PlanEpistemicState;
  pose?: PlanPose;
  device?: string;
  segments?: Api.ObservationSegment[];
  reading?: string;
  sampleAt?: string;
  receivedAt?: string;
  unknownReason?: string;
  manualReason?: string;
  canEvaluate: boolean;
  manualAction?: Api.Action;
  manualReasonField?: string;
};

const CANCELLED_STATES = new Set(["cancelled", "canceled", "voided", "closed", "retired"]);
const CONFIRMED_STATES = new Set(["arrived", "confirmed", "completed", "active", "verified"]);
const RESERVED_STATES = new Set(["assigned", "reserved", "scheduled", "booked", "dispatched"]);

export function findManualVerifyAction(
  described: Described,
  allowed?: Api.RecordAction[],
): { action: Api.Action; reasonField: string } | undefined {
  const allowedSet = allowed ? new Set(allowed.filter((a) => a.allowed).map((a) => a.schema)) : undefined;
  const candidates = [...described.steps.map((s) => s.action), ...described.other];
  for (const action of candidates) {
    if (action.new || action.automation || action.confirmationOnly) continue;
    if (allowedSet && !allowedSet.has(action.schema)) continue;
    if (!/(?:verify|confirm|arrive|resolve|override|check)/i.test(action.schema + " " + action.title)) continue;
    const reasonParam = action.payload.find((p) =>
      !p.ref && !p.choices?.length && ["string", "text", "longtext"].includes(p.type) &&
      (p.required || /(?:reason|note|evidence|verify|remark)/i.test(p.name)));
    if (reasonParam) return { action, reasonField: reasonParam.name };
  }
  return undefined;
}

export function classifyPlanSubjects(params: {
  rows: Record<string, unknown>[];
  described: Described;
  zones: PlanZone[];
  zoneField?: Api.FieldInfo;
  refs?: Api.RecordPage["refs"];
  rowActions?: Api.RecordPage["actions"];
  mode: PlanTemporalMode;
  liveFrames: Record<string, Api.ObservationStreamFrame>;
  replayResults: Record<string, Api.ObservationResult>;
  hasDecision: boolean;
}): PlanSubject[] {
  const { rows, described, zones, zoneField, refs, rowActions, mode, liveFrames, replayResults, hasDecision } = params;
  const zoneMap = new Map(zones.map((z) => [z.id, z]));
  const lifecycleField = described.lifecycle?.field;
  const reasonFieldCandidate = described.entity.fields.find((f) => /(?:reason|verification|evidence)/i.test(f.name))?.name;
  const isSchematic = zones.some((z) => z.schematic);

  return rows.map((row) => {
    const id = String(row.id ?? "");
    const title = described.name(row, id);
    const revision = Number(row.revision ?? 1);
    const rawState = String((lifecycleField ? plain(row[lifecycleField]) : undefined) ?? plain(row.state) ?? plain(row.status) ?? "").trim();
    const stateLower = rawState.toLowerCase();
    const stateTitle = described.state(row)?.title ?? (rawState || "active");
    const zoneId = zoneField ? String(plain(row[zoneField.name]) ?? "").trim() : "";
    const assignedZone = zoneId ? zoneMap.get(zoneId) : undefined;
    const zoneTitle = assignedZone?.title ?? (zoneField && zoneId ? refs?.[zoneField.name]?.[zoneId] ?? zoneId : "");
    const manualReason = reasonFieldCandidate ? String(plain(row[reasonFieldCandidate]) ?? "").trim() || undefined : undefined;
    const manual = findManualVerifyAction(described, rowActions?.[id]);
    const base = { id, title, revision, stateName: rawState, stateTitle, zoneId, zoneTitle, manualReason };

    if (CANCELLED_STATES.has(stateLower) || Boolean(row.archived)) {
      return { ...base, epistemic: "cancelled", canEvaluate: false };
    }

    if (mode !== "live") {
      const replay = replayResults[id];
      const latest = replay?.latest;
      const pose = extractPose(latest?.value);
      const intervals = replay?.intervals;
      const unknownReason = intervals?.unknown?.[0]?.reason;
      let epistemic: PlanEpistemicState = zoneId ? "reserved" : "gap";
      if (intervals) {
        if (intervals.unknown.some((u) => u.reason === "uncertain")) epistemic = "uncertain";
        else if (intervals.unknown.some((u) => u.reason === "gap" || u.reason === "coverage" || u.reason === "late")) epistemic = "gap";
        else if (intervals.ready && intervals.intervals.length > 0) epistemic = "confirmed";
        else if (zoneId) epistemic = "reserved";
      }
      if (pose && !isSchematic && zoneId) {
        const otherZone = zones.find((z) => z.id !== zoneId && checkZoneContainment(pose, z) === "inside");
        if (otherZone) {
          return {
            ...base,
            actualZoneId: otherZone.id,
            actualZoneTitle: otherZone.title,
            epistemic: "discrepancy",
            pose,
            device: replay?.device || latest?.device,
            segments: replay?.segments,
            sampleAt: latest?.at,
            receivedAt: latest?.receivedAt,
            unknownReason,
            canEvaluate: false,
            manualAction: manual?.action,
            manualReasonField: manual?.reasonField,
          };
        }
      }
      return {
        ...base,
        epistemic,
        pose,
        device: replay?.device || latest?.device,
        segments: replay?.segments,
        sampleAt: latest?.at,
        receivedAt: latest?.receivedAt,
        unknownReason,
        canEvaluate: false,
        manualAction: manual?.action,
        manualReasonField: manual?.reasonField,
      };
    }

    const frame = liveFrames[id];
    const sample = frame?.sample;
    const pose = extractPose(sample?.value);
    const device = frame?.device || sample?.device;
    const liveBase = { ...base, pose, device, sampleAt: sample?.at, receivedAt: sample?.receivedAt };
    if (sample?.type === "decimal" && typeof sample.value === "string") {
      const stable = frame.status === "ok" && sample.reason === "stable";
      const changing = frame.status === "uncertain" && sample.reason === "collecting";
      if (stable || changing) {
        return {
          ...liveBase,
          reading: [sample.value, sample.unit].filter(Boolean).join(" "),
          epistemic: stable ? "measured" : "measuring",
          canEvaluate: false,
        };
      }
    }
    const alreadyConfirmed = CONFIRMED_STATES.has(stateLower);

    if (alreadyConfirmed && (!frame || frame.status === "unbound" || (frame.status === "gap" && !sample))) {
      return { ...liveBase, epistemic: "confirmed", canEvaluate: false };
    }
    if (frame?.status === "uncertain" || frame?.containment === "uncertain") {
      return {
        ...liveBase,
        epistemic: alreadyConfirmed && manualReason ? "confirmed" : "uncertain",
        unknownReason: "uncertain",
        canEvaluate: false,
        manualAction: manual?.action,
        manualReasonField: manual?.reasonField,
      };
    }
    if (frame?.kind === "gap" || (frame?.status === "gap" && Boolean(sample)) || frame?.status === "bad" || frame?.status === "stale") {
      return {
        ...liveBase,
        epistemic: alreadyConfirmed && manualReason ? "confirmed" : "gap",
        unknownReason: frame.reason || frame.status,
        canEvaluate: false,
        manualAction: manual?.action,
        manualReasonField: manual?.reasonField,
      };
    }
    if (pose && !isSchematic) {
      const hitOther = zones.find((z) => z.id !== zoneId && checkZoneContainment(pose, z) === "inside");
      if (hitOther && zoneId) {
        return {
          ...liveBase,
          actualZoneId: hitOther.id,
          actualZoneTitle: hitOther.title,
          epistemic: "discrepancy",
          canEvaluate: false,
          manualAction: manual?.action,
          manualReasonField: manual?.reasonField,
        };
      }
      if (assignedZone) {
        const localCheck = checkZoneContainment(pose, assignedZone);
        if (localCheck === "uncertain") {
          return {
            ...liveBase,
            epistemic: alreadyConfirmed && manualReason ? "confirmed" : "uncertain",
            unknownReason: "uncertain",
            canEvaluate: false,
            manualAction: manual?.action,
            manualReasonField: manual?.reasonField,
          };
        }
        if (localCheck === "inside") {
          return { ...liveBase, epistemic: "confirmed", canEvaluate: hasDecision && !alreadyConfirmed };
        }
      }
    }
    if (frame?.status === "ok" && frame.containment === "inside") {
      return { ...liveBase, epistemic: "confirmed", canEvaluate: hasDecision && !alreadyConfirmed };
    }
    if (alreadyConfirmed) {
      return { ...liveBase, epistemic: "confirmed", canEvaluate: false };
    }
    if (zoneId || RESERVED_STATES.has(stateLower)) {
      return { ...liveBase, epistemic: "reserved", canEvaluate: false, manualAction: manual?.action, manualReasonField: manual?.reasonField };
    }
    return {
      ...liveBase,
      epistemic: "gap",
      unknownReason: "unbound",
      canEvaluate: false,
      manualAction: manual?.action,
      manualReasonField: manual?.reasonField,
    };
  });
}
