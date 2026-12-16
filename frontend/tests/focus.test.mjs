import { deepStrictEqual as same, equal } from "node:assert/strict";
import { test } from "node:test";
import { coverageKey, focusRows, toggle, valueKey } from "../src/pages/expression/focus.ts";

const items = [{ queue: "a", owner: null }, { queue: "a", owner: "Lee" }, { queue: "b", owner: "Lee" }];
const facet = (field, key) => ({ field, key: valueKey(key), label: "Same label" });
const a = facet("queue", "a"), b = facet("queue", "b"), lee = facet("owner", "Lee");
const focus = filters => focusRows(items, filters, (row, field) => row[field]);

test("the clicked axis stays switchable while all other surfaces share one intersection", () => {
  const read = focus([a, lee]);
  same(read(), [items[1]]);
  equal(read(), read("date"));
  same(read("queue"), items.slice(1));
  same(read("owner"), items.slice(0, 2));
  equal(read("queue", "owner"), items);
  same(toggle([a, lee], [b]), [lee, b]);
  same(toggle([lee, b], [lee]), [b]);
  same(toggle([b], [b]), []);
  same(toggle([lee, a], []), []);
});

test("matrix selections are atomic; a selection never retains records or relies on display text", () => {
  const pair = toggle([a], [{ ...b, rows: items }, lee]);
  same(pair, [b, lee]);
  same(toggle(pair, [b, lee]), []);
  same(focus(pair)(), [items[2]]);
  same(focus([facet("owner", "removed")])(), []);
});

test("coverage distinguishes missing from false, zero and literal tags", () => {
  for (const value of [null, undefined, "", []]) equal(coverageKey(value), "missing");
  for (const value of [0, false, [0], "missing"]) equal(coverageKey(value), "present");
  same(focus([{ ...lee, key: "missing" }])(), [items[0]]);
  same(focus([facet("owner", "missing")])(), []);
  same(focus([b, { ...lee, key: "present" }])(), [items[2]]);
});
