import { useCallback, useMemo, useRef, useState } from "react";

export const SIDEBAR_DEFAULT_WIDTH = 260;
export const SIDEBAR_MIN_WIDTH = 200;
export const SIDEBAR_MAX_WIDTH = 440;
export const COLLAPSE_LATCH_PX = 106;
export const REOPEN_LATCH_PX = 132;
export const PULL_OPEN_LATCH_PX = 92;
const MAGNET_RADIUS_PX = 6;
const MIN_RUBBER_MAX_PX = 20;
const MAX_RUBBER_MAX_PX = 18;
const PEEK_RUBBER_MAX_PX = 28;
const STORAGE_KEY = "astryx-resizable:platform-sidebar";
const LEGACY_COLLAPSED_KEY = "platform:sidebar-collapsed";

type PersistedSidebar = { size: number; isCollapsed: boolean };
export type SidebarMotionMode = "glide" | "settle" | "magnet" | "track";

export type SidebarDragVisual = {
  shownWidth: number;
  surfaceWidth: number;
  offsetX: number;
  opacity: number;
  tension: number;
  magnetized: boolean;
  gliding: boolean;
};

export type SidebarDrawerController = {
  collapsed: boolean;
  baseWidth: number;
  dragVisual: SidebarDragVisual | null;
  motionMode: SidebarMotionMode;
  collapse: () => void;
  expand: () => void;
  toggle: () => void;
  stepBy: (delta: number) => void;
  jumpToMin: () => void;
  jumpToMax: () => void;
  beginDrag: (clientX: number) => void;
  moveDrag: (clientX: number, timeStamp: number) => void;
  endDrag: (timeStamp: number) => void;
  cancelDrag: () => void;
  hydrate: (width?: number, isCollapsed?: boolean) => void;
};

export type DragFrameResult = {
  latchedCollapsed: boolean;
  reopened: boolean;
  justCollapsed: boolean;
  hadOvershoot: boolean;
  baseWidth: number;
  motionMode: SidebarMotionMode;
  visual: SidebarDragVisual | null;
};

export function rubberBand(distance: number, maxTravel: number): number {
  if (distance <= 0 || maxTravel <= 0) return 0;
  const scaled = distance * 0.55;
  return (scaled * maxTravel) / (maxTravel + scaled);
}

export function clampExpanded(width: number): number {
  return Math.min(SIDEBAR_MAX_WIDTH, Math.max(SIDEBAR_MIN_WIDTH, Math.round(width)));
}

export function evaluateCollapsedPull(
  preDragWidth: number,
  pull: number,
  latchedCollapsed: boolean,
  glidingCatchUp: boolean,
): DragFrameResult {
  const safePull = Math.max(0, pull);
  if (latchedCollapsed) {
    if (safePull < PULL_OPEN_LATCH_PX) {
      const peek = Math.round(rubberBand(safePull, PEEK_RUBBER_MAX_PX));
      const ratio = Math.min(1, safePull / PULL_OPEN_LATCH_PX);
      return {
        latchedCollapsed: true,
        reopened: false,
        justCollapsed: false,
        hadOvershoot: peek > 0,
        baseWidth: preDragWidth,
        motionMode: "track",
        visual: {
          shownWidth: peek,
          surfaceWidth: preDragWidth,
          offsetX: -Math.round((1 - ratio * 0.4) * 32),
          opacity: Number((0.32 + ratio * 0.54).toFixed(3)),
          tension: ratio,
          magnetized: false,
          gliding: false,
        },
      };
    }
    const openTarget = clampExpanded(Math.max(preDragWidth, safePull));
    return {
      latchedCollapsed: false,
      reopened: true,
      justCollapsed: false,
      hadOvershoot: false,
      baseWidth: openTarget,
      motionMode: "glide",
      visual: {
        shownWidth: openTarget,
        surfaceWidth: openTarget,
        offsetX: 0,
        opacity: 1,
        tension: 0,
        magnetized: false,
        gliding: true,
      },
    };
  }

  const rawAfterOpen = Math.max(preDragWidth, safePull);
  if (rawAfterOpen > SIDEBAR_MAX_WIDTH) {
    const excess = rawAfterOpen - SIDEBAR_MAX_WIDTH;
    const stretch = rubberBand(excess, MAX_RUBBER_MAX_PX);
    const stretched = Math.round(SIDEBAR_MAX_WIDTH + stretch);
    return {
      latchedCollapsed: false,
      reopened: false,
      justCollapsed: false,
      hadOvershoot: true,
      baseWidth: SIDEBAR_MAX_WIDTH,
      motionMode: "track",
      visual: {
        shownWidth: stretched,
        surfaceWidth: stretched,
        offsetX: 0,
        opacity: 1,
        tension: Math.min(1, excess / 110),
        magnetized: false,
        gliding: false,
      },
    };
  }

  const clamped = clampExpanded(rawAfterOpen);
  return {
    latchedCollapsed: false,
    reopened: false,
    justCollapsed: false,
    hadOvershoot: false,
    baseWidth: clamped,
    motionMode: glidingCatchUp ? "glide" : "track",
    visual: {
      shownWidth: clamped,
      surfaceWidth: clamped,
      offsetX: 0,
      opacity: 1,
      tension: 0,
      magnetized: false,
      gliding: glidingCatchUp,
    },
  };
}

export function evaluateExpandedDrag(
  preDragWidth: number,
  raw: number,
  latchedCollapsed: boolean,
  velocityPxPerMs: number,
  glidingCatchUp: boolean,
): DragFrameResult {
  if (latchedCollapsed) {
    if (raw < REOPEN_LATCH_PX) {
      return {
        latchedCollapsed: true,
        reopened: false,
        justCollapsed: false,
        hadOvershoot: false,
        baseWidth: preDragWidth,
        motionMode: "glide",
        visual: null,
      };
    }
    const reopenWidth = clampExpanded(raw);
    return {
      latchedCollapsed: false,
      reopened: true,
      justCollapsed: false,
      hadOvershoot: false,
      baseWidth: reopenWidth,
      motionMode: "glide",
      visual: {
        shownWidth: reopenWidth,
        surfaceWidth: reopenWidth,
        offsetX: 0,
        opacity: 1,
        tension: 0,
        magnetized: false,
        gliding: true,
      },
    };
  }

  if (raw < COLLAPSE_LATCH_PX) {
    return {
      latchedCollapsed: true,
      reopened: false,
      justCollapsed: true,
      hadOvershoot: false,
      baseWidth: preDragWidth,
      motionMode: "glide",
      visual: {
        shownWidth: 0,
        surfaceWidth: preDragWidth,
        offsetX: -Math.round(preDragWidth * 0.26),
        opacity: 0,
        tension: 0,
        magnetized: false,
        gliding: true,
      },
    };
  }

  if (raw < SIDEBAR_MIN_WIDTH) {
    const excess = SIDEBAR_MIN_WIDTH - raw;
    const span = SIDEBAR_MIN_WIDTH - COLLAPSE_LATCH_PX;
    const compression = rubberBand(excess, MIN_RUBBER_MAX_PX);
    const tension = Math.min(1, excess / span);
    return {
      latchedCollapsed: false,
      reopened: false,
      justCollapsed: false,
      hadOvershoot: true,
      baseWidth: SIDEBAR_MIN_WIDTH,
      motionMode: "track",
      visual: {
        shownWidth: Math.round(SIDEBAR_MIN_WIDTH - compression),
        surfaceWidth: SIDEBAR_MIN_WIDTH,
        offsetX: -Math.round(tension * 10),
        opacity: Number((1 - tension * 0.18).toFixed(3)),
        tension,
        magnetized: false,
        gliding: false,
      },
    };
  }

  if (raw > SIDEBAR_MAX_WIDTH) {
    const excess = raw - SIDEBAR_MAX_WIDTH;
    const stretch = rubberBand(excess, MAX_RUBBER_MAX_PX);
    const stretched = Math.round(SIDEBAR_MAX_WIDTH + stretch);
    const tension = Math.min(1, excess / 110);
    return {
      latchedCollapsed: false,
      reopened: false,
      justCollapsed: false,
      hadOvershoot: true,
      baseWidth: SIDEBAR_MAX_WIDTH,
      motionMode: "track",
      visual: {
        shownWidth: stretched,
        surfaceWidth: stretched,
        offsetX: 0,
        opacity: 1,
        tension,
        magnetized: false,
        gliding: false,
      },
    };
  }

  const inMagnet = Math.abs(raw - SIDEBAR_DEFAULT_WIDTH) <= MAGNET_RADIUS_PX && Math.abs(velocityPxPerMs) < 0.45;
  const resolved = inMagnet ? SIDEBAR_DEFAULT_WIDTH : Math.round(raw);
  return {
    latchedCollapsed: false,
    reopened: false,
    justCollapsed: false,
    hadOvershoot: false,
    baseWidth: resolved,
    motionMode: glidingCatchUp ? "glide" : inMagnet ? "magnet" : "track",
    visual: {
      shownWidth: resolved,
      surfaceWidth: resolved,
      offsetX: 0,
      opacity: 1,
      tension: 0,
      magnetized: inMagnet,
      gliding: glidingCatchUp,
    },
  };
}

function readInitialSidebar(): PersistedSidebar {
  if (typeof window === "undefined") {
    return { size: SIDEBAR_DEFAULT_WIDTH, isCollapsed: false };
  }
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as { size?: unknown; isCollapsed?: unknown };
      if (parsed && typeof parsed === "object") {
        const validSize =
          typeof parsed.size === "number" && Number.isFinite(parsed.size) && parsed.size > 0
            ? clampExpanded(parsed.size)
            : SIDEBAR_DEFAULT_WIDTH;
        return { size: validSize, isCollapsed: parsed.isCollapsed === true };
      }
    }
    const legacy = localStorage.getItem(LEGACY_COLLAPSED_KEY);
    if (legacy === "true") {
      return { size: SIDEBAR_DEFAULT_WIDTH, isCollapsed: true };
    }
  } catch {
    return { size: SIDEBAR_DEFAULT_WIDTH, isCollapsed: false };
  }
  return { size: SIDEBAR_DEFAULT_WIDTH, isCollapsed: false };
}

function writePersistedSidebar(state: PersistedSidebar) {
  if (typeof window === "undefined") return;
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
    localStorage.setItem(LEGACY_COLLAPSED_KEY, String(state.isCollapsed));
  } catch {
    return;
  }
}

export function useSidebarDrawer(options?: { onPersist?: (width: number, collapsed: boolean) => void; isWritePending?: () => boolean }): SidebarDrawerController {
  const [initial] = useState(readInitialSidebar);
  const [baseWidth, setBaseWidth] = useState(initial.size);
  const [collapsed, setCollapsed] = useState(initial.isCollapsed);
  const [motionMode, setMotionMode] = useState<SidebarMotionMode>("glide");
  const [dragVisual, setDragVisual] = useState<SidebarDragVisual | null>(null);

  const stateRef = useRef({ baseWidth: initial.size, collapsed: initial.isCollapsed });
  stateRef.current = { baseWidth, collapsed };
  const committedRef = useRef({ baseWidth: initial.size, collapsed: initial.isCollapsed });
  const optionsRef = useRef(options);
  optionsRef.current = options;

  const gestureRef = useRef({
    active: false,
    startX: 0,
    preDragWidth: initial.size,
    startedCollapsed: false,
    latchedCollapsed: initial.isCollapsed,
    reopenCatchUpUntil: 0,
    lastX: 0,
    lastTime: 0,
    velocityPxPerMs: 0,
    lastRaw: initial.size,
    hadOvershoot: false,
  });

  const commitState = useCallback((nextWidth: number, nextCollapsed: boolean, mode: SidebarMotionMode) => {
    const safeWidth = clampExpanded(nextWidth);
    const changed = safeWidth !== committedRef.current.baseWidth || nextCollapsed !== committedRef.current.collapsed;
    committedRef.current = { baseWidth: safeWidth, collapsed: nextCollapsed };
    setBaseWidth(safeWidth);
    setCollapsed(nextCollapsed);
    setMotionMode(mode);
    if (!changed) return;
    writePersistedSidebar({ size: safeWidth, isCollapsed: nextCollapsed });
    optionsRef.current?.onPersist?.(safeWidth, nextCollapsed);
  }, []);

  const hydrate = useCallback((width?: number, isCollapsed?: boolean) => {
    if (gestureRef.current.active || Boolean(optionsRef.current?.isWritePending?.())) return;
    const hasWidth = typeof width === "number" && width >= SIDEBAR_MIN_WIDTH && width <= SIDEBAR_MAX_WIDTH;
    const hasCollapsed = typeof isCollapsed === "boolean";
    if (!hasWidth && !hasCollapsed) return;
    const nextWidth = hasWidth ? clampExpanded(width) : stateRef.current.baseWidth;
    const nextCollapsed = hasCollapsed ? isCollapsed : stateRef.current.collapsed;
    if (nextWidth === stateRef.current.baseWidth && nextCollapsed === stateRef.current.collapsed) return;
    committedRef.current = { baseWidth: nextWidth, collapsed: nextCollapsed };
    setBaseWidth(nextWidth);
    setCollapsed(nextCollapsed);
    writePersistedSidebar({ size: nextWidth, isCollapsed: nextCollapsed });
  }, []);

  const collapse = useCallback(() => {
    setDragVisual(null);
    commitState(stateRef.current.baseWidth, true, "glide");
  }, [commitState]);

  const expand = useCallback(() => {
    setDragVisual(null);
    commitState(stateRef.current.baseWidth, false, "glide");
  }, [commitState]);

  const toggle = useCallback(() => {
    setDragVisual(null);
    commitState(stateRef.current.baseWidth, !stateRef.current.collapsed, "glide");
  }, [commitState]);

  const stepBy = useCallback(
    (delta: number) => {
      setDragVisual(null);
      if (stateRef.current.collapsed) {
        if (delta > 0) commitState(Math.max(SIDEBAR_MIN_WIDTH, stateRef.current.baseWidth), false, "settle");
        return;
      }
      const candidate = stateRef.current.baseWidth + delta;
      if (candidate < COLLAPSE_LATCH_PX) {
        commitState(stateRef.current.baseWidth, true, "glide");
        return;
      }
      commitState(candidate, false, "settle");
    },
    [commitState],
  );

  const jumpToMin = useCallback(() => {
    setDragVisual(null);
    commitState(SIDEBAR_MIN_WIDTH, false, "settle");
  }, [commitState]);

  const jumpToMax = useCallback(() => {
    setDragVisual(null);
    commitState(SIDEBAR_MAX_WIDTH, false, "settle");
  }, [commitState]);

  const beginDrag = useCallback((clientX: number) => {
    const { baseWidth: currentBase, collapsed: currentCollapsed } = stateRef.current;
    const now = typeof performance !== "undefined" ? performance.now() : Date.now();
    gestureRef.current = {
      active: true,
      startX: clientX,
      preDragWidth: clampExpanded(currentBase),
      startedCollapsed: currentCollapsed,
      latchedCollapsed: currentCollapsed,
      reopenCatchUpUntil: 0,
      lastX: clientX,
      lastTime: now,
      velocityPxPerMs: 0,
      lastRaw: currentCollapsed ? 0 : currentBase,
      hadOvershoot: false,
    };
  }, []);

  const moveDrag = useCallback((clientX: number, timeStamp: number) => {
    const g = gestureRef.current;
    if (!g.active) return;
    const now = timeStamp > 0 ? timeStamp : typeof performance !== "undefined" ? performance.now() : Date.now();
    const dt = now - g.lastTime;
    if (dt > 1) {
      const instVel = (clientX - g.lastX) / dt;
      g.velocityPxPerMs = g.velocityPxPerMs * 0.62 + instVel * 0.38;
      g.lastX = clientX;
      g.lastTime = now;
    }
    const deltaX = clientX - g.startX;

    if (g.startedCollapsed) {
      const pull = Math.max(0, deltaX);
      g.lastRaw = pull;
      const frame = evaluateCollapsedPull(g.preDragWidth, pull, g.latchedCollapsed, now < g.reopenCatchUpUntil);
      g.latchedCollapsed = frame.latchedCollapsed;
      g.hadOvershoot = frame.hadOvershoot;
      if (frame.reopened) {
        g.reopenCatchUpUntil = now + 240;
        setCollapsed(false);
      }
      setBaseWidth(frame.baseWidth);
      setMotionMode(frame.motionMode);
      if (frame.visual) setDragVisual(frame.visual);
      return;
    }

    const raw = g.preDragWidth + deltaX;
    g.lastRaw = raw;
    const frame = evaluateExpandedDrag(g.preDragWidth, raw, g.latchedCollapsed, g.velocityPxPerMs, now < g.reopenCatchUpUntil);
    if (g.latchedCollapsed && !frame.reopened) return;
    g.latchedCollapsed = frame.latchedCollapsed;
    g.hadOvershoot = frame.hadOvershoot;
    if (frame.reopened) {
      g.reopenCatchUpUntil = now + 220;
      setCollapsed(false);
    } else if (frame.justCollapsed) {
      setCollapsed(true);
      writePersistedSidebar({ size: g.preDragWidth, isCollapsed: true });
    }
    setBaseWidth(frame.baseWidth);
    setMotionMode(frame.motionMode);
    if (frame.visual) setDragVisual(frame.visual);
  }, []);

  const endDrag = useCallback(
    (timeStamp: number) => {
      const g = gestureRef.current;
      if (!g.active) return;
      g.active = false;
      const now = timeStamp > 0 ? timeStamp : typeof performance !== "undefined" ? performance.now() : Date.now();
      const velocity = now - g.lastTime > 90 ? 0 : g.velocityPxPerMs;
      setDragVisual(null);

      if (g.startedCollapsed && g.latchedCollapsed) {
        if (velocity > 0.65 && g.lastRaw > 18) {
          commitState(g.preDragWidth, false, "glide");
          return;
        }
        commitState(g.preDragWidth, true, "settle");
        return;
      }
      if (g.latchedCollapsed) {
        commitState(g.preDragWidth, true, "glide");
        return;
      }
      if (velocity < -0.75 && g.lastRaw < SIDEBAR_MIN_WIDTH - 12) {
        commitState(g.preDragWidth, true, "glide");
        return;
      }
      commitState(stateRef.current.baseWidth, false, g.hadOvershoot ? "settle" : "magnet");
    },
    [commitState],
  );

  const cancelDrag = useCallback(() => {
    const g = gestureRef.current;
    if (!g.active) return;
    g.active = false;
    setDragVisual(null);
    commitState(stateRef.current.baseWidth, g.latchedCollapsed, "settle");
  }, [commitState]);

  return useMemo(
    () => ({
      collapsed,
      baseWidth,
      dragVisual,
      motionMode,
      collapse,
      expand,
      toggle,
      stepBy,
      jumpToMin,
      jumpToMax,
      beginDrag,
      moveDrag,
      endDrag,
      cancelDrag,
      hydrate,
    }),
    [baseWidth, beginDrag, cancelDrag, collapse, collapsed, dragVisual, endDrag, expand, hydrate, jumpToMax, jumpToMin, motionMode, moveDrag, stepBy, toggle],
  );
}
