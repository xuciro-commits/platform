import assert from "node:assert/strict";
import test from "node:test";
import * as mod from "../src/pages/surfacePatch.ts";

function makeView(columns) {
  return {
    version: 1,
    layout: "table",
    columns: [...columns],
    sort: [],
    filters: [],
    search: "",
    group: "none",
    subGroup: "none",
    lanes: "",
    dates: "",
    until: "",
    after: "",
    scale: "day",
    month: "",
    density: "balanced",
    stickyStart: "none",
    stickyEnd: "none",
  };
}

test("SurfacePatch: K88 schema evolution preserves new fields at relative anchors and heals deleted fields", () => {
  const initialFallback = makeView(["subject", "stage", "customer", "amount", "closing"]);
  const customized = {
    ...initialFallback,
    layout: "table",
    columns: ["subject", "amount", "stage", "customer", "next"],
    density: "compact",
    stickyStart: "one",
    sort: [{ sortKey: "amount", direction: "descending" }],
  };
  const patch = mod.computeSurfacePatch(initialFallback, customized);
  assert.deepEqual(patch.addedColumns, ["next"]);
  assert.deepEqual(patch.hiddenColumns, ["closing"]);
  assert.deepEqual(patch.columnOrder, ["subject", "amount", "stage", "customer", "next"]);
  assert.equal(patch.density, "compact");
  assert.equal(patch.stickyStart, "one");

  const upgradedFallback = makeView(["subject", "stage", "region", "amount", "closing"]);
  const upgradedValid = new Set(["subject", "stage", "region", "amount", "closing", "next"]);
  const resolved = mod.applySurfacePatch(upgradedFallback, patch, upgradedValid, "subject");

  assert.equal(resolved.columns[0], "subject");
  assert.ok(resolved.columns.includes("region"), "newly added K88 field appears automatically");
  assert.ok(!resolved.columns.includes("customer"), "deleted field heals silently without error");
  assert.ok(!resolved.columns.includes("closing"), "explicitly hidden field remains hidden");
  assert.ok(resolved.columns.includes("next"), "explicitly added optional field remains visible");
  assert.equal(resolved.columns.indexOf("region"), resolved.columns.indexOf("stage") + 1, "new field anchors right after its schema predecessor");
  assert.equal(resolved.density, "compact");
  assert.equal(resolved.stickyStart, "one");
  assert.deepEqual(resolved.sort, [{ sortKey: "amount", direction: "descending" }]);
});

test("SurfacePatch: returning to fallback produces empty sparse delta and preserves column widths", () => {
  const fallback = makeView(["subject", "stage", "amount"]);
  assert.equal(mod.computeSurfacePatch(fallback, { ...fallback }), undefined);

  const withWidths = mod.computeSurfacePatch(
    fallback,
    { ...fallback },
    { version: 1, columnWidths: { subject: 312, amount: 184 } },
  );
  assert.deepEqual(withWidths, { version: 1, columnWidths: { subject: 312, amount: 184 } });

  const serialized = mod.serializeSurfacePatch(withWidths);
  const reparsed = mod.parseSurfacePatch(serialized);
  assert.deepEqual(reparsed, withWidths);
});

test("SurfacePatch: column width clamping and route surface key normalization", () => {
  assert.equal(mod.clampColumnWidth(24), 96);
  assert.equal(mod.clampColumnWidth(980), 640);
  assert.equal(mod.clampColumnWidth(218.6), 219);
  assert.equal(mod.clampColumnWidth(Number.NaN), 96);

  assert.equal(mod.normalizeSurfaceKey("/ontology/objects/sales.opportunity?focus=mine"), "route:ontology:objects:sales.opportunity");
  assert.equal(mod.normalizeSurfaceKey("/accounting/reports", "trial-balance"), "route:accounting:reports:report:trial-balance");
  assert.equal(mod.normalizeSurfaceKey("/"), "route:root");
});

test("InspectorPreference: hideEmpty, pinnedFields deduplication/cap, and reset serialization", () => {
  const clean = mod.defaultInspectorPreference();
  assert.equal(mod.hasActiveInspectorPreference(clean), false);
  assert.equal(mod.serializeInspectorPreference(clean), "");

  const active = {
    version: 1,
    hideEmpty: true,
    pinnedFields: ["stage", "owner", "amount"],
    foldedOpen: false,
  };
  assert.equal(mod.hasActiveInspectorPreference(active), true);
  const raw = mod.serializeInspectorPreference(active);
  const parsed = mod.parseInspectorPreference(raw);
  assert.deepEqual(parsed, active);

  const malformed = mod.parseInspectorPreference(
    JSON.stringify({ version: 1, hideEmpty: "yes", pinnedFields: ["stage", "", "stage", 42], foldedOpen: true }),
  );
  assert.deepEqual(malformed, {
    version: 1,
    hideEmpty: false,
    pinnedFields: ["stage"],
    foldedOpen: true,
  });
});
