import { deepStrictEqual as same, equal } from "node:assert/strict";
import { test } from "node:test";
import { bindSteps, projectSteps } from "../src/pages/expression/steps.ts";

const owner = { name: "parent", inverse: "steps", ref: "route", type: "reference" };
const fields = [
  { name: "idx", type: "integer" },
  { name: "operation", type: "reference", ref: "activity" },
  { name: "workstation", type: "reference", ref: "resource" },
  { name: "timeminutes", type: "decimal" },
];
const child = { constraints: [{ kind: "unique", fields: ["parent", "idx"] }] };
const binding = bindSteps(child, owner, fields);

test("step views require typed roles, inverse ownership and a unique position per route", () => {
  equal(binding.owner, "parent");
  equal(bindSteps({}, owner, fields), undefined);
  equal(bindSteps(child, { ...owner, inverse: undefined }, fields), undefined);
  equal(bindSteps(child, owner, fields.slice(0, -1)), undefined);
  equal(bindSteps(child, owner, [...fields.slice(0, -1), { ...fields[3], type: "text" }]), undefined);
});

test("do not infer precedence, use hidden durations or connect unrelated steps", () => {
  const { ordered, longest, partial } = projectSteps(binding, "A", [
    { id: "a", parent: "A", idx: 30, timeminutes: 20 },
    { id: "n", parent: "B", idx: 10, timeminutes: 9000 },
    { id: "b", parent: "A", idx: 20, timeminutes: 99 },
    { id: "c", parent: "A", idx: 10, timeminutes: "10.5" },
    { id: "d", parent: "A", idx: 1, timeminutes: 102 },
  ], new Map([["b", ["timeminutes"]], ["d", ["parent"]]]));
  same(ordered.map(s => [s.id, s.duration]), [["c", 10.5], ["b", undefined], ["a", 20]]);
  equal(longest, 20);
  equal(partial, true);
});
