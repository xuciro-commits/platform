import type { Api } from "../../host";
import type { Line } from "../recordLinesModel";

export type StepBinding = {
  owner: string;
  position: Api.FieldInfo;
  operation: Api.FieldInfo;
  station: Api.FieldInfo;
  minutes: Api.FieldInfo;
  notes?: Api.FieldInfo;
};

export function bindSteps(child: Api.EntityInfo, via: Api.FieldInfo, fields: Api.FieldInfo[]): StepBinding | undefined {
  if (!via.inverse || via.type !== "reference" || !via.ref) return;
  const field = (name: string) => fields.find(f => f.name === name);
  const position = field("idx");
  const operation = field("operation");
  const station = field("workstation");
  const minutes = field("timeminutes");
  if (position?.type !== "integer" || operation?.type !== "reference" || !operation.ref ||
      station?.type !== "reference" || !station.ref || station.ref === operation.ref || minutes?.type !== "decimal") return;
  if (!child.constraints?.some(c => c.kind === "unique" && c.fields.length === 2 && c.fields.includes(via.name) && c.fields.includes(position.name))) return;
  return { owner: via.name, position, operation, station, minutes, notes: fields.find(f => f.name === "notes" && f.type === "text") };
}

export function projectSteps(binding: StepBinding, id: string, rows: Line[], withheld: ReadonlyMap<string, string[]>) {
  const { owner, position, minutes } = binding;
  const ordered = rows.flatMap(row => {
    const hidden = withheld.get(row.id) ?? [];
    if (hidden.includes(owner) || row[owner] !== id) return [];
    const index = hidden.includes(position.name) ? undefined : row[position.name];
    const value = hidden.includes(minutes.name) ? undefined : row[minutes.name];
    const duration = typeof value === "number" || typeof value === "string" ? Number(value) : NaN;
    return [{
      id: row.id, row, hidden,
      position: typeof index === "number" && Number.isSafeInteger(index) && index > 0 ? index : undefined,
      duration: Number.isFinite(duration) && duration > 0 ? duration : undefined,
    }];
  });
  ordered.sort((a, b) => (a.position ?? Infinity) - (b.position ?? Infinity));
  const longest = ordered.reduce((max, step) => Math.max(max, step.duration ?? 0), 0);
  return { ordered, longest, partial: ordered.length !== rows.length };
}
