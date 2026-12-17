import { equal, notEqual } from "node:assert/strict";
import { test } from "node:test";
import {
  isTerminalRecordState,
  resolveAppHue,
  resolveChoiceDot,
  resolveDeadlineUrgency,
  resolveSemanticDot,
  resolveTagColor,
} from "../src/semantic/palette.ts";

test("semantic vocabulary maps status, relationship, priority and approval keys consistently across surfaces", () => {
  equal(resolveSemanticDot("customer"), "green");
  equal(resolveSemanticDot("won"), "green");
  equal(resolveSemanticDot("prospect"), "blue");
  equal(resolveSemanticDot("in_progress"), "blue");
  equal(resolveSemanticDot("partner"), "purple");
  equal(resolveSemanticDot("review"), "purple");
  equal(resolveSemanticDot("pending"), "orange");
  equal(resolveSemanticDot("high"), "orange");
  equal(resolveSemanticDot("urgent"), "red");
  equal(resolveSemanticDot("overdue"), "red");
  equal(resolveSemanticDot("former"), "neutral");
  equal(resolveSemanticDot("draft"), "neutral");
});

test("explicit tone overrides automatic choice inference while categorical choices get distinct deterministic hues", () => {
  const regionField = { choices: ["east", "central", "north", "south", "southwest"] };
  const east = resolveChoiceDot(regionField, "east");
  const central = resolveChoiceDot(regionField, "central");
  const north = resolveChoiceDot(regionField, "north");
  notEqual(east, central);
  notEqual(central, north);
  equal(resolveChoiceDot(regionField, "east", "warning"), "warning");
});

test("tags and app domains resolve stable non-monochrome hues", () => {
  equal(resolveTagColor("bug"), "red");
  equal(resolveTagColor("qa"), "purple");
  equal(resolveTagColor("Frontend"), resolveTagColor("frontend"));
  equal(resolveAppHue("crm.account"), "blue");
  equal(resolveAppHue("manufacturing.bom"), "orange");
  equal(resolveAppHue("erp.invoice"), "green");
});

test("deadline urgency highlights overdue and due-today fields only while record is active", () => {
  equal(resolveDeadlineUrgency("due", "2020-01-01", false), "overdue");
  equal(resolveDeadlineUrgency("due", "2020-01-01", true), undefined);
  equal(resolveDeadlineUrgency("created_at", "2020-01-01", false), undefined);
  equal(isTerminalRecordState("done"), true);
  equal(isTerminalRecordState("in_progress"), false);
});
