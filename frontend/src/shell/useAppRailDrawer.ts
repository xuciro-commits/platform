import { useCallback, useMemo, useRef, useState } from "react";

function railRubberBand(distance: number, maxTravel: number): number {
  if (distance <= 0 || maxTravel <= 0) return 0;
  const scaled = distance * 0.55;
  return (scaled * maxTravel) / (maxTravel + scaled);
}

export const PRODUCT_MAJOR_VERSION = "v0.6";
export const RAIL_COLLAPSED_WIDTH = 48;
export const RAIL_EXPANDED_WIDTH = 204;
export const RAIL_EXPAND_LATCH_PX = 114;
export const RAIL_COLLAPSE_LATCH_PX = 138;
export const RAIL_LABEL_REVEAL_PX = 84;
const RAIL_HYSTERESIS_PX = 20;
const RAIL_MIN_RUBBER_PX = 8;
const RAIL_MAX_RUBBER_PX = 14;
const RAIL_STORAGE_KEY = "astryx-resizable:platform-app-rail";

export type RailDragEvaluation = {
  shownWidth: number;
  latchedExpanded: boolean;
  showExpanded: boolean;
};

export type AppRailDrawerController = {
  expanded: boolean;
  showExpanded: boolean;
  shownWidth: number;
  dragging: boolean;
  expand: () => void;
  collapse: () => void;
  toggle: () => void;
  beginDrag: (clientX: number) => void;
  moveDrag: (clientX: number, timeStamp: number) => void;
  endDrag: (timeStamp: number) => void;
  cancelDrag: () => void;
  hydrate: (nextExpanded?: boolean) => void;
};

export function evaluateRailDrag(
  startedExpanded: boolean,
  rawWidth: number,
  latchedExpanded: boolean,
): RailDragEvaluation {
  let shownWidth: number;
  if (rawWidth < RAIL_COLLAPSED_WIDTH) {
    shownWidth = Math.round(
      RAIL_COLLAPSED_WIDTH - railRubberBand(RAIL_COLLAPSED_WIDTH - rawWidth, RAIL_MIN_RUBBER_PX),
    );
  } else if (rawWidth > RAIL_EXPANDED_WIDTH) {
    shownWidth = Math.round(
      RAIL_EXPANDED_WIDTH + railRubberBand(rawWidth - RAIL_EXPANDED_WIDTH, RAIL_MAX_RUBBER_PX),
    );
  } else {
    shownWidth = Math.round(rawWidth);
  }

  let nextExpanded: boolean;
  if (startedExpanded) {
    nextExpanded = latchedExpanded
      ? rawWidth > RAIL_COLLAPSE_LATCH_PX
      : rawWidth >= RAIL_COLLAPSE_LATCH_PX + RAIL_HYSTERESIS_PX;
  } else {
    nextExpanded = latchedExpanded
      ? rawWidth >= RAIL_EXPAND_LATCH_PX - RAIL_HYSTERESIS_PX
      : rawWidth >= RAIL_EXPAND_LATCH_PX;
  }

  return {
    shownWidth,
    latchedExpanded: nextExpanded,
    showExpanded: shownWidth >= RAIL_LABEL_REVEAL_PX,
  };
}

function readInitialRailExpanded(): boolean {
  if (typeof window === "undefined") return false;
  try {
    const raw = localStorage.getItem(RAIL_STORAGE_KEY);
    if (!raw) return false;
    const parsed = JSON.parse(raw) as { expanded?: unknown };
    return Boolean(parsed && typeof parsed === "object" && parsed.expanded === true);
  } catch {
    return false;
  }
}

function writePersistedRailExpanded(expanded: boolean) {
  if (typeof window === "undefined") return;
  try {
    localStorage.setItem(RAIL_STORAGE_KEY, JSON.stringify({ expanded }));
  } catch {
    return;
  }
}

export function useAppRailDrawer(options?: { onPersist?: (expanded: boolean) => void; isWritePending?: () => boolean }): AppRailDrawerController {
  const [initialExpanded] = useState(readInitialRailExpanded);
  const [expanded, setExpanded] = useState(initialExpanded);
  const [dragging, setDragging] = useState(false);
  const [dragEval, setDragEval] = useState<RailDragEvaluation | null>(null);

  const expandedRef = useRef(initialExpanded);
  expandedRef.current = expanded;
  const committedRef = useRef(initialExpanded);
  const optionsRef = useRef(options);
  optionsRef.current = options;

  const gestureRef = useRef({
    active: false,
    startX: 0,
    startWidth: initialExpanded ? RAIL_EXPANDED_WIDTH : RAIL_COLLAPSED_WIDTH,
    startedExpanded: initialExpanded,
    latchedExpanded: initialExpanded,
    lastX: 0,
    lastTime: 0,
    velocityPxPerMs: 0,
    deltaX: 0,
  });

  const commitExpanded = useCallback((next: boolean) => {
    const changed = next !== committedRef.current;
    committedRef.current = next;
    setDragging(false);
    setDragEval(null);
    setExpanded(next);
    if (!changed) return;
    writePersistedRailExpanded(next);
    optionsRef.current?.onPersist?.(next);
  }, []);

  const hydrate = useCallback((nextExpanded?: boolean) => {
    if (gestureRef.current.active || Boolean(optionsRef.current?.isWritePending?.()) || typeof nextExpanded !== "boolean") return;
    if (nextExpanded === expandedRef.current) return;
    committedRef.current = nextExpanded;
    setExpanded(nextExpanded);
    writePersistedRailExpanded(nextExpanded);
  }, []);

  const expand = useCallback(() => commitExpanded(true), [commitExpanded]);
  const collapse = useCallback(() => commitExpanded(false), [commitExpanded]);
  const toggle = useCallback(() => commitExpanded(!expandedRef.current), [commitExpanded]);

  const beginDrag = useCallback((clientX: number) => {
    const isExp = expandedRef.current;
    const startWidth = isExp ? RAIL_EXPANDED_WIDTH : RAIL_COLLAPSED_WIDTH;
    const now = typeof performance !== "undefined" ? performance.now() : Date.now();
    gestureRef.current = {
      active: true,
      startX: clientX,
      startWidth,
      startedExpanded: isExp,
      latchedExpanded: isExp,
      lastX: clientX,
      lastTime: now,
      velocityPxPerMs: 0,
      deltaX: 0,
    };
    setDragging(true);
    setDragEval({
      shownWidth: startWidth,
      latchedExpanded: isExp,
      showExpanded: isExp,
    });
  }, []);

  const moveDrag = useCallback((clientX: number, timeStamp: number) => {
    const g = gestureRef.current;
    if (!g.active) return;
    const now = timeStamp > 0 ? timeStamp : typeof performance !== "undefined" ? performance.now() : Date.now();
    const dt = now - g.lastTime;
    if (dt > 1) {
      const instVel = (clientX - g.lastX) / dt;
      g.velocityPxPerMs = g.velocityPxPerMs * 0.6 + instVel * 0.4;
      g.lastX = clientX;
      g.lastTime = now;
    }
    const deltaX = clientX - g.startX;
    g.deltaX = deltaX;
    const evaluated = evaluateRailDrag(g.startedExpanded, g.startWidth + deltaX, g.latchedExpanded);
    g.latchedExpanded = evaluated.latchedExpanded;
    setDragEval(evaluated);
  }, []);

  const endDrag = useCallback(
    (timeStamp: number) => {
      const g = gestureRef.current;
      if (!g.active) return;
      g.active = false;
      const now = timeStamp > 0 ? timeStamp : typeof performance !== "undefined" ? performance.now() : Date.now();
      const velocity = now - g.lastTime > 90 ? 0 : g.velocityPxPerMs;
      if (!g.startedExpanded && !g.latchedExpanded && velocity > 0.42 && g.deltaX > 16) {
        commitExpanded(true);
        return;
      }
      if (g.startedExpanded && g.latchedExpanded && velocity < -0.42 && g.deltaX < -16) {
        commitExpanded(false);
        return;
      }
      commitExpanded(g.latchedExpanded);
    },
    [commitExpanded],
  );

  const cancelDrag = useCallback(() => {
    const g = gestureRef.current;
    if (!g.active) return;
    g.active = false;
    commitExpanded(g.startedExpanded);
  }, [commitExpanded]);

  const shownWidth = dragEval
    ? dragEval.shownWidth
    : expanded
      ? RAIL_EXPANDED_WIDTH
      : RAIL_COLLAPSED_WIDTH;
  const showExpanded = dragEval ? dragEval.showExpanded : expanded;

  return useMemo(
    () => ({
      expanded,
      showExpanded,
      shownWidth,
      dragging,
      expand,
      collapse,
      toggle,
      beginDrag,
      moveDrag,
      endDrag,
      cancelDrag,
      hydrate,
    }),
    [beginDrag, cancelDrag, collapse, dragging, endDrag, expand, expanded, hydrate, moveDrag, showExpanded, shownWidth, toggle],
  );
}
