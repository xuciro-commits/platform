import { deepStrictEqual as same, equal } from "node:assert/strict";
import { test } from "node:test";
import { bindAssembly, projectAssembly } from "../src/pages/expression/assembly.ts";

const via = { name: "parent", type: "reference", inverse: "items", ref: "work.design" };
const child = { display: "component", constraints: [{ kind: "unique", fields: ["parent", "idx"] }] };
const fields = [
  { name: "idx", type: "integer" },
  { name: "parentrow", type: "integer", default: "0" },
  { name: "component", type: "reference", ref: "product.item" },
  { name: "quantity", type: "decimal" },
  { name: "isexpandable", type: "boolean" },
];
const line = (idx, parentrow, id = String(idx)) => ({ id, parent: "A", idx, parentrow, component: "same", quantity: "0.12345678" });
const project = (rows, hidden = new Map()) => projectAssembly(via.name, "A", rows, hidden);

test("assembly requires the complete declared line contract, not two references or a field name", () => {
  equal(bindAssembly(child, via, fields).quantity, fields[3]);
  equal(bindAssembly(child, via, fields.slice(1)), undefined);
  equal(bindAssembly(child, { ...via, inverse: undefined }, fields), undefined);
  equal(bindAssembly({ ...child, constraints: [] }, via, fields), undefined);
  equal(bindAssembly({ ...child, display: "title" }, via, fields), undefined);
  equal(bindAssembly(child, via, fields.map(f => ({ ...f, default: undefined }))), undefined);
});

test("follow owner-scoped line numbers, preserve occurrences and raw per-batch quantities", () => {
  const parts = [line(11, 20), line(8, 20), line(35, 8), line(20, 0), line(22, 99), { ...line(99, 0), parent: "B" }];
  const { roots, detached, partial } = project(parts);
  equal(partial, true);
  same(roots.map(n => n.number), [20]);
  same(roots[0].children.map(n => n.number), [8, 11]);
  equal(roots[0].children[0].children[0].row, parts[2]);
  equal(roots[0].children[0].children[0].row.quantity, "0.12345678");
  same(detached.map(n => [n.number, n.issue]), [[22, "missing"]]);
});

test("malformed and inaccessible paths cannot be promoted to roots; never merge duplicate lines", () => {
  const { roots, detached, partial } = project([
    line(1, 2), line(2, 3), line(3, 2), line(4, 4), line(5, 0), line(5, 0, "again"), line(6, 5),
    line(7, -1), line(8, 0), line(9, 8), line(10, 0), line(11, 0), line(12, null), line(13, 0),
  ], new Map([["8", ["parentrow"]], ["10", ["parent"]], ["11", ["idx"]]]));
  equal(partial, true);
  same(roots.map(n => n.number), [13]);
  same(detached.map(n => n.issue), ["cycle", "cycle", "cycle", "cycle", "duplicate", "duplicate", "duplicate", "invalid", "restricted", "restricted", "invalid", "restricted"]);
  equal(detached.at(-1).number, undefined);
  equal(detached[8].parent, undefined);
});

test("backward order and deep chains are projected without recursion", () => {
  const rows = Array.from({ length: 10000 }, (_, i) => line(i + 1, i === 9999 ? 0 : i + 2));
  const { roots, expanded, detached } = project(rows);
  equal(roots[0].number, 10000);
  equal(expanded.length, 9999);
  equal(detached.length, 0);
});
