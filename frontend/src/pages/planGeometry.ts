import type { Api } from "../host";
import type { Described } from "./describe";
import type { Options } from "./options";
import { plain } from "./values";

export type PlanPose = {
  frame: string;
  x: number;
  y: number;
  z?: number;
  yaw?: number;
  accuracy: number;
};

export type PlanZone = {
  id: string;
  title: string;
  frame: string;
  minX: number;
  minY: number;
  maxX: number;
  maxY: number;
  schematic: boolean;
};

export type PlanViewDeclaration = {
  zoneField?: string;
  frame?: string;
  zones?: Array<{
    id: string;
    title?: string;
    frame?: string;
    minX?: number;
    minY?: number;
    maxX?: number;
    maxY?: number;
  }>;
};

export type PlanViewport = {
  width: number;
  height: number;
  minX: number;
  minY: number;
  maxX: number;
  maxY: number;
  scale: number;
  pad: number;
  schematic: boolean;
};

export function readPlanDeclaration(rawView: unknown): PlanViewDeclaration | undefined {
  if (!rawView || typeof rawView !== "object") return undefined;
  const candidate = (rawView as { plan?: unknown }).plan;
  if (!candidate || typeof candidate !== "object") return undefined;
  return candidate as PlanViewDeclaration;
}

export function extractPose(rawValue: unknown): PlanPose | undefined {
  let obj: unknown = rawValue;
  if (typeof rawValue === "string" && rawValue.trim().startsWith("{")) {
    try {
      obj = JSON.parse(rawValue);
    } catch {
      return undefined;
    }
  }
  if (!obj || typeof obj !== "object") return undefined;
  const rec = obj as Record<string, unknown>;
  const frame = typeof rec.frame === "string" ? rec.frame.trim() : "";
  const x = Number(rec.x);
  const y = Number(rec.y);
  const accuracy = Number(rec.accuracy ?? 0);
  if (!frame || !Number.isFinite(x) || !Number.isFinite(y) || !Number.isFinite(accuracy) || accuracy < 0) {
    return undefined;
  }
  const z = rec.z != null && Number.isFinite(Number(rec.z)) ? Number(rec.z) : undefined;
  const yaw = rec.yaw != null && Number.isFinite(Number(rec.yaw)) ? Number(rec.yaw) : undefined;
  return { frame, x, y, z, yaw, accuracy };
}

function readNum(row: Record<string, unknown>, keys: string[], fields?: Api.FieldInfo[]): number | undefined {
  for (const key of keys) {
    const val = plain(row[key]);
    if (val === undefined || val === null || val === "") continue;
    const num = Number(val);
    if (Number.isFinite(num)) return num;
  }
  // Dynamic records omit zero values. Only a required numeric field establishes a zero coordinate.
  return fields?.some((field) => keys.includes(field.name) && field.required &&
    (field.type === "decimal" || field.type === "integer") && !field.read?.length && !field.markings && !field.provenance)
    ? 0 : undefined;
}

export function detectZoneField(described: Described, decl?: PlanViewDeclaration): Api.FieldInfo | undefined {
  if (decl?.zoneField) {
    const named = described.field(decl.zoneField);
    if (named) return named;
  }
  const refField = described.entity.fields.find(
    (field) => field.type === "reference" && /(?:zone|bay|slot|station|location|area|spot|target)/i.test(field.name),
  );
  if (refField) return refField;
  return described.entity.fields.find(
    (field) => (field.type === "choice" || field.type === "text") && /(?:zone|bay|slot|station|location|area)/i.test(field.name),
  );
}

export function buildPlanZones(params: {
  decl?: PlanViewDeclaration;
  zoneRecords: Record<string, unknown>[];
  zoneFields?: Api.FieldInfo[];
  zoneOptions?: Options[string];
  fence?: Api.ObservationFence;
  rows: Record<string, unknown>[];
  zoneField?: Api.FieldInfo;
}): PlanZone[] {
  const { decl, zoneRecords, zoneOptions, fence, rows, zoneField } = params;
  const defaultFrame = fence?.frame || decl?.frame || "plan";
  const rawZones: Array<{ id: string; title: string; frame: string; minX?: number; minY?: number; maxX?: number; maxY?: number }> = [];

  if (decl?.zones?.length) {
    for (const z of decl.zones) {
      rawZones.push({
        id: z.id,
        title: z.title || z.id,
        frame: z.frame || defaultFrame,
        minX: z.minX,
        minY: z.minY,
        maxX: z.maxX,
        maxY: z.maxY,
      });
    }
  } else if (zoneRecords.length > 0) {
    for (const rec of zoneRecords) {
      const id = String(rec.id ?? "");
      if (!id) continue;
      const title = String(plain(rec.title) ?? plain(rec.name) ?? id);
      const frame = String(plain(rec.frame) ?? defaultFrame);
      rawZones.push({
        id,
        title,
        frame,
        minX: readNum(rec, ["minx", "minX", "x0"], params.zoneFields),
        minY: readNum(rec, ["miny", "minY", "y0"], params.zoneFields),
        maxX: readNum(rec, ["maxx", "maxX", "x1"], params.zoneFields),
        maxY: readNum(rec, ["maxy", "maxY", "y1"], params.zoneFields),
      });
    }
  } else if (zoneOptions?.length) {
    for (const opt of zoneOptions) {
      rawZones.push({ id: opt.value, title: opt.label || opt.value, frame: defaultFrame });
    }
  } else if (zoneField) {
    const seen = new Set<string>();
    for (const row of rows) {
      const val = String(plain(row[zoneField.name]) ?? "").trim();
      if (val && !seen.has(val)) {
        seen.add(val);
        rawZones.push({ id: val, title: val, frame: defaultFrame });
      }
    }
  }

  if (rawZones.length === 0 && fence && fence.minX !== undefined && fence.maxX !== undefined && fence.minY !== undefined && fence.maxY !== undefined && fence.minX < fence.maxX && fence.minY < fence.maxY) {
    return [{
      id: "fence-primary",
      title: fence.frame,
      frame: fence.frame,
      minX: fence.minX,
      minY: fence.minY,
      maxX: fence.maxX,
      maxY: fence.maxY,
      schematic: false,
    }];
  }

  const allHaveCoords = rawZones.length > 0 && rawZones.every(
    (z) => z.minX !== undefined && z.minY !== undefined && z.maxX !== undefined && z.maxY !== undefined && z.minX < z.maxX && z.minY < z.maxY,
  );

  if (allHaveCoords) {
    return rawZones.map((z) => ({
      id: z.id,
      title: z.title,
      frame: z.frame,
      minX: z.minX!,
      minY: z.minY!,
      maxX: z.maxX!,
      maxY: z.maxY!,
      schematic: false,
    }));
  }

  const cols = Math.max(1, Math.min(3, Math.ceil(Math.sqrt(Math.max(1, rawZones.length)))));
  const cellW = 12;
  const cellH = 10;
  const gap = 4;
  if (rawZones.length === 0) {
    return [{ id: "schematic-0", title: defaultFrame, frame: defaultFrame, minX: 0, minY: 0, maxX: cellW, maxY: cellH, schematic: true }];
  }
  return rawZones.map((z, idx) => {
    const col = idx % cols;
    const row = Math.floor(idx / cols);
    const minX = col * (cellW + gap);
    const minY = row * (cellH + gap);
    return { id: z.id, title: z.title, frame: z.frame, minX, minY, maxX: minX + cellW, maxY: minY + cellH, schematic: true };
  });
}

export function checkZoneContainment(pose: PlanPose, zone: PlanZone): "inside" | "outside" | "uncertain" {
  if (pose.frame !== zone.frame) return "uncertain";
  const inside = pose.x > zone.minX && pose.x < zone.maxX && pose.y > zone.minY && pose.y < zone.maxY;
  const dx = pose.x < zone.minX ? zone.minX - pose.x : pose.x > zone.maxX ? pose.x - zone.maxX : Math.min(pose.x - zone.minX, zone.maxX - pose.x);
  const dy = pose.y < zone.minY ? zone.minY - pose.y : pose.y > zone.maxY ? pose.y - zone.maxY : Math.min(pose.y - zone.minY, zone.maxY - pose.y);
  const distToEdge = inside
    ? Math.min(dx, dy)
    : Math.hypot(
        pose.x < zone.minX ? zone.minX - pose.x : pose.x > zone.maxX ? pose.x - zone.maxX : 0,
        pose.y < zone.minY ? zone.minY - pose.y : pose.y > zone.maxY ? pose.y - zone.maxY : 0,
      );
  if (distToEdge < 1e-6 || distToEdge < pose.accuracy) return "uncertain";
  return inside ? "inside" : "outside";
}

export function buildPlanViewport(zones: PlanZone[], poses: PlanPose[], canvasWidth = 680, canvasHeight = 400): PlanViewport {
  let minX = 0;
  let minY = 0;
  let maxX = 24;
  let maxY = 14;
  let seeded = false;

  const expand = (x0: number, y0: number, x1: number, y1: number) => {
    if (!seeded) {
      minX = x0;
      minY = y0;
      maxX = x1;
      maxY = y1;
      seeded = true;
      return;
    }
    minX = Math.min(minX, x0);
    minY = Math.min(minY, y0);
    maxX = Math.max(maxX, x1);
    maxY = Math.max(maxY, y1);
  };

  for (const z of zones) expand(z.minX, z.minY, z.maxX, z.maxY);
  const primaryFrame = zones[0]?.frame;
  for (const p of poses) {
    if (!primaryFrame || p.frame === primaryFrame) {
      const r = Math.max(0.5, p.accuracy);
      expand(p.x - r, p.y - r, p.x + r, p.y + r);
    }
  }

  const marginX = Math.max(2, (maxX - minX) * 0.12);
  const marginY = Math.max(2, (maxY - minY) * 0.14);
  minX -= marginX;
  minY -= marginY;
  maxX += marginX;
  maxY += marginY;

  const pad = 20;
  const scale = Math.min((canvasWidth - pad * 2) / Math.max(1, maxX - minX), (canvasHeight - pad * 2) / Math.max(1, maxY - minY));
  return { width: canvasWidth, height: canvasHeight, minX, minY, maxX, maxY, scale, pad, schematic: zones.some((z) => z.schematic) };
}

export function projectPoint(vp: PlanViewport, x: number, y: number) {
  return { left: Math.round(vp.pad + (x - vp.minX) * vp.scale), top: Math.round(vp.pad + (y - vp.minY) * vp.scale) };
}
