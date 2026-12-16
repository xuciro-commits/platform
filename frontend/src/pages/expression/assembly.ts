import type { Api } from "../../host";
import type { Line } from "../recordLinesModel";

export type AssemblyBinding = { owner: string; component: Api.FieldInfo; quantity: Api.FieldInfo };

export function bindAssembly(child: Api.EntityInfo, via: Api.FieldInfo | undefined, fields: Api.FieldInfo[]): AssemblyBinding | undefined {
  if (!via?.inverse || via.type !== "reference" || child.display !== "component") return;
  const field = (name: string) => fields.find(f => f.name === name);
  const component = field(child.display);
  const quantity = field("quantity");
  const parent = field("parentrow");
  if (component?.type !== "reference" || !component.ref || !quantity || !["decimal", "quantity"].includes(quantity.type) ||
    field("idx")?.type !== "integer" || parent?.type !== "integer" || parent.default !== "0" ||
    field("isexpandable")?.type !== "boolean") return;
  if (!child.constraints?.some(c => c.kind === "unique" && c.fields.length === 2 && c.fields.includes(via.name) && c.fields.includes("idx"))) return;
  return { owner: via.name, component, quantity };
}

export type AssemblyNode = {
  id: string;
  row: Line;
  number?: number;
  parent?: number;
  issue?: "missing" | "cycle" | "duplicate" | "invalid" | "restricted";
  children: AssemblyNode[];
};

const index = (value: unknown) => typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : undefined;

export function projectAssembly(owner: string, id: string, rows: Line[], withheld: ReadonlyMap<string, string[]>) {
  const nodes: AssemblyNode[] = [];
  const byNumber = new Map<number, AssemblyNode>();
  for (const row of rows) {
    const hidden = withheld.get(row.id);
    if (hidden?.includes(owner) || row[owner] !== id) continue;
    const number = hidden?.includes("idx") ? undefined : index(row.idx);
    const parent = hidden?.includes("parentrow") ? undefined : index(row.parentrow === undefined ? 0 : row.parentrow);
    const node: AssemblyNode = { id: row.id, row, number, parent, children: [] };
    nodes.push(node);
    if (!number || parent == null) node.issue = hidden?.includes("idx") || hidden?.includes("parentrow") ? "restricted" : "invalid";
    if (!number) continue;
    const other = byNumber.get(number);
    if (other) node.issue = other.issue = "duplicate";
    else byNumber.set(number, node);
  }
  const roots: AssemblyNode[] = [];
  const detached: AssemblyNode[] = [];
  const checked = new Set<AssemblyNode>();
  nodes.sort((a, b) => (a.number ?? Infinity) - (b.number ?? Infinity));
  for (const node of nodes) {
    if (!checked.has(node)) {
      const path = new Set<AssemblyNode>();
      let cursor: AssemblyNode | undefined = node;
      while (cursor && !cursor.issue && !checked.has(cursor) && !path.has(cursor) && cursor.parent !== 0) {
        path.add(cursor);
        cursor = byNumber.get(cursor.parent!);
      }
      const issue = !cursor ? "missing" : path.has(cursor) ? "cycle" : cursor.issue;
      for (const step of path) {
        step.issue = issue;
        checked.add(step);
      }
    }
    if (node.issue) detached.push(node);
    else if (node.parent === 0) roots.push(node);
    else byNumber.get(node.parent!)!.children.push(node);
  }
  return { roots, detached, partial: nodes.length !== rows.length, expanded: nodes.filter(node => node.children.length).map(node => node.id) };
}
