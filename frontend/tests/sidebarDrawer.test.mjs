import { equal, ok } from "node:assert/strict";
import { test } from "node:test";
import {
  PRODUCT_MAJOR_VERSION,
  RAIL_COLLAPSED_WIDTH,
  RAIL_COLLAPSE_LATCH_PX,
  RAIL_EXPANDED_WIDTH,
  RAIL_EXPAND_LATCH_PX,
  RAIL_LABEL_REVEAL_PX,
  evaluateRailDrag,
} from "../src/shell/useAppRailDrawer.ts";
import {
  COLLAPSE_LATCH_PX,
  PULL_OPEN_LATCH_PX,
  REOPEN_LATCH_PX,
  SIDEBAR_DEFAULT_WIDTH,
  SIDEBAR_MAX_WIDTH,
  SIDEBAR_MIN_WIDTH,
  clampExpanded,
  evaluateCollapsedPull,
  evaluateExpandedDrag,
  rubberBand,
} from "../src/shell/useSidebarDrawer.ts";

test("free resize snaps magnetically near default width only at low velocity", () => {
  const slowSnap = evaluateExpandedDrag(300, SIDEBAR_DEFAULT_WIDTH + 4, false, 0.12, false);
  equal(slowSnap.baseWidth, SIDEBAR_DEFAULT_WIDTH);
  equal(slowSnap.motionMode, "magnet");
  equal(slowSnap.visual?.magnetized, true);

  const fastPass = evaluateExpandedDrag(300, SIDEBAR_DEFAULT_WIDTH + 4, false, -0.9, false);
  equal(fastPass.baseWidth, SIDEBAR_DEFAULT_WIDTH + 4);
  equal(fastPass.visual?.magnetized, false);
});

test("min and max bounds apply bounded rubber-band resistance without losing clamped baseWidth", () => {
  const minZone = evaluateExpandedDrag(280, 150, false, -0.2, false);
  equal(minZone.latchedCollapsed, false);
  equal(minZone.baseWidth, SIDEBAR_MIN_WIDTH);
  equal(minZone.hadOvershoot, true);
  ok(minZone.visual.shownWidth < SIDEBAR_MIN_WIDTH && minZone.visual.shownWidth > SIDEBAR_MIN_WIDTH - 20);
  ok(minZone.visual.tension > 0 && minZone.visual.tension < 1);

  const maxZone = evaluateExpandedDrag(320, 520, false, 0.2, false);
  equal(maxZone.baseWidth, SIDEBAR_MAX_WIDTH);
  equal(maxZone.hadOvershoot, true);
  ok(maxZone.visual.shownWidth > SIDEBAR_MAX_WIDTH && maxZone.visual.shownWidth <= SIDEBAR_MAX_WIDTH + 18);
  equal(rubberBand(0, 20), 0);
  equal(clampExpanded(120), SIDEBAR_MIN_WIDTH);
  equal(clampExpanded(999), SIDEBAR_MAX_WIDTH);
});

test("past-latch drag collapses while preserving pre-drag width and uses hysteresis to reopen", () => {
  const preDrag = 336;
  const collapsed = evaluateExpandedDrag(preDrag, COLLAPSE_LATCH_PX - 4, false, -0.3, false);
  equal(collapsed.latchedCollapsed, true);
  equal(collapsed.justCollapsed, true);
  equal(collapsed.baseWidth, preDrag);
  equal(collapsed.visual?.shownWidth, 0);

  const heldShut = evaluateExpandedDrag(preDrag, REOPEN_LATCH_PX - 6, true, 0.2, false);
  equal(heldShut.latchedCollapsed, true);
  equal(heldShut.reopened, false);

  const reopened = evaluateExpandedDrag(preDrag, REOPEN_LATCH_PX + 10, true, 0.2, false);
  equal(reopened.latchedCollapsed, false);
  equal(reopened.reopened, true);
  equal(reopened.baseWidth, SIDEBAR_MIN_WIDTH);
});

test("pulling from collapsed state shows damped peek before latching open to remembered width", () => {
  const remembered = 312;
  const peek = evaluateCollapsedPull(remembered, 44, true, false);
  equal(peek.latchedCollapsed, true);
  equal(peek.reopened, false);
  ok(peek.visual.shownWidth > 0 && peek.visual.shownWidth < 28);
  equal(peek.visual.surfaceWidth, remembered);

  const poppedOpen = evaluateCollapsedPull(remembered, PULL_OPEN_LATCH_PX + 4, true, false);
  equal(poppedOpen.latchedCollapsed, false);
  equal(poppedOpen.reopened, true);
  equal(poppedOpen.baseWidth, remembered);
});

test("app rail two-stage drag latches between collapsed and expanded with hysteresis and rubber-band", () => {
  equal(PRODUCT_MAJOR_VERSION, "v0.6");

  const compressed = evaluateRailDrag(false, RAIL_COLLAPSED_WIDTH - 30, false);
  ok(compressed.shownWidth < RAIL_COLLAPSED_WIDTH && compressed.shownWidth >= RAIL_COLLAPSED_WIDTH - 8);
  equal(compressed.latchedExpanded, false);
  equal(compressed.showExpanded, false);

  const midReveal = evaluateRailDrag(false, RAIL_LABEL_REVEAL_PX + 6, false);
  equal(midReveal.latchedExpanded, false);
  equal(midReveal.showExpanded, true);

  const latchedOpen = evaluateRailDrag(false, RAIL_EXPAND_LATCH_PX + 4, false);
  equal(latchedOpen.latchedExpanded, true);
  equal(latchedOpen.showExpanded, true);

  const heldOpenInHysteresis = evaluateRailDrag(false, RAIL_EXPAND_LATCH_PX - 10, true);
  equal(heldOpenInHysteresis.latchedExpanded, true);

  const stretched = evaluateRailDrag(true, RAIL_EXPANDED_WIDTH + 60, true);
  ok(stretched.shownWidth > RAIL_EXPANDED_WIDTH && stretched.shownWidth <= RAIL_EXPANDED_WIDTH + 14);
  equal(stretched.latchedExpanded, true);

  const latchedClosed = evaluateRailDrag(true, RAIL_COLLAPSE_LATCH_PX - 4, true);
  equal(latchedClosed.latchedExpanded, false);

  const heldClosedInHysteresis = evaluateRailDrag(true, RAIL_COLLAPSE_LATCH_PX + 10, false);
  equal(heldClosedInHysteresis.latchedExpanded, false);
});
