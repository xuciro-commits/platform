import assert from "node:assert/strict";
import test from "node:test";
import {
  isDeadlineFieldName,
  isTerminalRecordState,
  resolveAppHue,
  resolveChoiceDot,
  resolveDeadlineUrgency,
  resolveEntityHue,
  resolveInlineChoiceDot,
  resolveSemanticDot,
  resolveTagColor,
  resolveTagDot,
} from "../src/semantic/palette.ts";

test("semantic vocabulary maps status, relationship, asymmetric priority and approval keys consistently across surfaces", () => {
  assert.equal(resolveSemanticDot("customer"), "green");
  assert.equal(resolveSemanticDot("prospect"), "blue");
  assert.equal(resolveSemanticDot("partner"), "purple");
  assert.equal(resolveSemanticDot("former"), "neutral");
  assert.equal(resolveSemanticDot("urgent"), "red");
  assert.equal(resolveSemanticDot("high"), "orange");
  assert.equal(resolveSemanticDot("medium"), "neutral");
  assert.equal(resolveSemanticDot("normal"), "neutral");
  assert.equal(resolveSemanticDot("low"), "neutral");
  assert.equal(resolveSemanticDot("approved"), "green");
  assert.equal(resolveSemanticDot("pending"), "orange");
  assert.equal(resolveSemanticDot("rejected"), "red");
  assert.equal(resolveSemanticDot("in_review"), "purple");
});

test("inline choice dots stay silent on static descriptive enums while lighting up semantic fields and chart facets", () => {
  const regionField = { choices: ["east_china", "south_china", "north_china", "southwest"] };
  assert.equal(resolveInlineChoiceDot(regionField, "east_china", undefined, "region"), undefined);
  assert.equal(resolveInlineChoiceDot(regionField, "east_china", "success", "region"), "success");
  assert.equal(resolveInlineChoiceDot({ choices: ["stage_a", "stage_b"] }, "stage_a", undefined, "deal_stage"), "blue");
  assert.equal(resolveInlineChoiceDot(undefined, "high", undefined, "priority"), "orange");
  assert.equal(resolveInlineChoiceDot(undefined, "medium", undefined, "priority"), "neutral");

  const facetDots = regionField.choices.map((choice) => resolveChoiceDot(regionField, choice));
  assert.equal(new Set(facetDots).size, 4);
});

test("entity hues distinguish distinct objects within the same package while tags resolve clean dots", () => {
  const workOrderHue = resolveEntityHue("discrete_manufacturing.work_order");
  const operationHue = resolveEntityHue("discrete_manufacturing.operation");
  const workCenterHue = resolveEntityHue("discrete_manufacturing.work_center");
  assert.equal(workOrderHue, "blue");
  assert.equal(operationHue, "purple");
  assert.equal(workCenterHue, "teal");
  assert.notEqual(workOrderHue, operationHue);
  assert.notEqual(operationHue, workCenterHue);

  assert.equal(resolveTagDot("bug"), "red");
  assert.equal(resolveTagColor("bug"), "red");
  assert.notEqual(resolveAppHue("crm"), resolveAppHue("manufacturing"));
});

test("deadline urgency highlights overdue and due-today fields only while record is active", () => {
  assert.equal(isDeadlineFieldName("due_date"), true);
  assert.equal(isDeadlineFieldName("sla_due"), true);
  assert.equal(isDeadlineFieldName("created_at"), false);

  const now = new Date();
  const today = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
  assert.equal(resolveDeadlineUrgency("due_date", "2020-01-01", false), "overdue");
  assert.equal(resolveDeadlineUrgency("due_date", today, false), "soon");
  assert.equal(resolveDeadlineUrgency("due_date", "2099-12-31", false), undefined);
  assert.equal(resolveDeadlineUrgency("due_date", "2020-01-01", isTerminalRecordState("completed", false)), undefined);
  assert.equal(resolveDeadlineUrgency("created_at", "2020-01-01", false), undefined);
});
