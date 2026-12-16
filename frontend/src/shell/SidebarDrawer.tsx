import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Stack } from "@astryxdesign/core/Stack";
import { borderVars, colorVars, radiusVars, shadowVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import {
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
  useEffect,
  useRef,
  useState,
} from "react";
import { t } from "../i18n";
import { ResizeGripIcon } from "./sidebarIcon";
import {
  type AppRailDrawerController,
  RAIL_COLLAPSED_WIDTH,
  RAIL_EXPANDED_WIDTH,
  useAppRailDrawer,
} from "./useAppRailDrawer";
import {
  SIDEBAR_MAX_WIDTH,
  type SidebarDrawerController,
  useSidebarDrawer,
} from "./useSidebarDrawer";

export {
  type AppRailDrawerController,
  type SidebarDrawerController,
  useAppRailDrawer,
  useSidebarDrawer,
};

const KEY_STEP_PX = 12;
const KEY_LARGE_STEP_PX = 48;
const HANDLE_MARGIN_Y = 36;

const styles = stylex.create({
  stage: {
    position: "relative",
    flexShrink: 0,
    height: "100%",
    overflow: "hidden",
    backgroundColor: colorVars["--color-background-body"],
    willChange: "width",
  },
  stageGlide: {
    transitionProperty: "width",
    transitionDuration: "280ms",
    transitionTimingFunction: "var(--ease-apple-out)",
    "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  },
  stageSettle: {
    transitionProperty: "width",
    transitionDuration: "240ms",
    transitionTimingFunction: "var(--ease-spring)",
    "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  },
  stageMagnet: {
    transitionProperty: "width",
    transitionDuration: "95ms",
    transitionTimingFunction: "var(--ease-apple)",
    "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  },
  stageTrack: {
    transitionDuration: "0s",
  },
  stageTensionShadow: {
    boxShadow: "inset -12px 0 18px -14px var(--color-shadow)",
  },
  stageSize: (w: number) => ({
    width: w,
  }),
  surface: {
    height: "100%",
    flexShrink: 0,
    willChange: "transform, opacity",
  },
  surfaceGlide: {
    transitionProperty: "transform, opacity",
    transitionDuration: "280ms",
    transitionTimingFunction: "var(--ease-apple-out)",
    "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  },
  surfaceSettle: {
    transitionProperty: "transform, opacity",
    transitionDuration: "240ms",
    transitionTimingFunction: "var(--ease-spring)",
    "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  },
  surfaceTrack: {
    transitionDuration: "0s",
  },
  surfaceOpenRest: (w: number) => ({
    width: w,
    minWidth: w,
    transform: "translate3d(0, 0, 0)",
    opacity: 1,
  }),
  surfaceClosedRest: (w: number) => ({
    width: w,
    minWidth: w,
    transform: "translate3d(-26%, 0, 0)",
    opacity: 0,
    pointerEvents: "none",
  }),
  surfaceLive: (w: number, offsetX: number, opacity: number) => ({
    width: w,
    minWidth: w,
    transform: `translate3d(${offsetX}px, 0, 0)`,
    opacity,
  }),
  sash: {
    position: "relative",
    zIndex: 3,
    flexShrink: 0,
    height: "100%",
    width: 1,
    backgroundColor: colorVars["--color-border"],
    cursor: "col-resize",
    touchAction: "none",
    userSelect: "none",
    outline: "none",
    transitionProperty: "background-color",
    transitionDuration: "140ms",
    transitionTimingFunction: "var(--ease-apple)",
  },
  sashCollapsedRest: {
    width: 0,
    backgroundColor: "transparent",
  },
  sashHover: {
    backgroundColor: colorVars["--color-border-emphasized"],
  },
  sashActive: {
    backgroundColor: colorVars["--color-accent"],
  },
  hitZone: {
    position: "absolute",
    insetBlock: 0,
    insetInlineStart: -7,
    width: 15,
    cursor: "col-resize",
    touchAction: "none",
    userSelect: "none",
  },
  hitZoneRailWhenSidebarCollapsed: {
    insetInlineStart: -7,
    width: 12,
  },
  hitZoneSidebarCollapsed: {
    insetInlineStart: 5,
    width: 9,
  },
  floatingHandle: {
    position: "absolute",
    insetInlineStart: "50%",
    width: 22,
    height: 34,
    borderRadius: radiusVars["--radius-full"],
    backgroundColor: colorVars["--color-background-surface"],
    borderStyle: "solid",
    borderWidth: borderVars["--border-width"],
    borderColor: colorVars["--color-border-emphasized"],
    color: colorVars["--color-text-secondary"],
    boxShadow: shadowVars["--shadow-med"],
    pointerEvents: "none",
    transitionProperty: "opacity, transform, background-color, border-color, color, box-shadow",
    transitionDuration: "140ms",
    transitionTimingFunction: "var(--ease-spring)",
    "@media (prefers-reduced-motion: reduce)": { transitionDuration: "0.01ms" },
  },
  floatingHandleRest: {
    opacity: 0,
  },
  floatingHandleHover: {
    opacity: 1,
    color: colorVars["--color-text-primary"],
  },
  floatingHandleActive: {
    opacity: 1,
    backgroundColor: colorVars["--color-accent"],
    borderColor: colorVars["--color-accent"],
    color: colorVars["--color-on-accent"],
  },
  floatingHandleMagnet: {
    boxShadow: shadowVars["--shadow-high"],
  },
  floatingHandlePose: (yPx: number | null, shiftX: number, scale: number) => ({
    insetBlockStart: yPx === null ? "50%" : yPx,
    transform: `translate3d(calc(-50% + ${shiftX}px), -50%, 0) scale(${scale})`,
  }),
});

function clearBodyCursor() {
  if (typeof document === "undefined") return;
  document.body.style.cursor = "";
  document.body.style.userSelect = "";
}

function setBodyCursor() {
  if (typeof document === "undefined") return;
  document.body.style.cursor = "col-resize";
  document.body.style.userSelect = "none";
}

function clampHandleY(element: HTMLElement, clientY: number): number {
  const rect = element.getBoundingClientRect();
  if (rect.height <= HANDLE_MARGIN_Y * 2) return Math.round(rect.height / 2);
  return Math.round(Math.max(HANDLE_MARGIN_Y, Math.min(rect.height - HANDLE_MARGIN_Y, clientY - rect.top)));
}

function FloatingSashGrip({
  visible,
  active,
  magnetized,
  pointerY,
  shiftX,
}: {
  visible: boolean;
  active: boolean;
  magnetized?: boolean;
  pointerY: number | null;
  shiftX: number;
}) {
  const scale = active ? 1.05 : visible ? 1 : 0.84;
  return (
    <HStack
      aria-hidden="true"
      vAlign="center"
      hAlign="center"
      xstyle={[
        styles.floatingHandle,
        !visible && !active && styles.floatingHandleRest,
        visible && !active && styles.floatingHandleHover,
        active && styles.floatingHandleActive,
        magnetized && styles.floatingHandleMagnet,
        styles.floatingHandlePose(pointerY, shiftX, scale),
      ]}
    >
      <Icon icon={ResizeGripIcon} size="sm" />
    </HStack>
  );
}

export function AppRailDrawer({
  controller,
  children,
}: {
  controller: AppRailDrawerController;
  children: ReactNode;
}) {
  const { shownWidth, dragging } = controller;
  return (
    <Stack
      xstyle={[
        styles.stage,
        dragging ? styles.stageTrack : styles.stageGlide,
        styles.stageSize(shownWidth),
      ]}
    >
      {children}
    </Stack>
  );
}

export function AppRailResizeSash({
  controller,
  sidebarCollapsed,
}: {
  controller: AppRailDrawerController;
  sidebarCollapsed?: boolean;
}) {
  const { shownWidth } = controller;
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [pointerY, setPointerY] = useState<number | null>(null);
  const pointerIdRef = useRef<number | null>(null);

  useEffect(() => () => clearBodyCursor(), []);

  const handlePointerDown = (event: ReactPointerEvent<HTMLElement>) => {
    if (event.button !== 0) return;
    event.preventDefault();
    event.stopPropagation();
    pointerIdRef.current = event.pointerId;
    event.currentTarget.setPointerCapture(event.pointerId);
    setPointerY(clampHandleY(event.currentTarget, event.clientY));
    setDragging(true);
    setBodyCursor();
    controller.beginDrag(event.clientX);
  };

  const handlePointerMove = (event: ReactPointerEvent<HTMLElement>) => {
    setPointerY(clampHandleY(event.currentTarget, event.clientY));
    if (pointerIdRef.current !== event.pointerId) return;
    controller.moveDrag(event.clientX, event.timeStamp);
  };

  const finishPointer = (event: ReactPointerEvent<HTMLElement>, cancelled: boolean) => {
    if (pointerIdRef.current !== event.pointerId) return;
    pointerIdRef.current = null;
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    setDragging(false);
    clearBodyCursor();
    if (cancelled) controller.cancelDrag();
    else controller.endDrag(event.timeStamp);
  };

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === "ArrowLeft" || event.key === "Home") {
      event.preventDefault();
      controller.collapse();
    } else if (event.key === "ArrowRight" || event.key === "End") {
      event.preventDefault();
      controller.expand();
    } else if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      controller.toggle();
    }
  };

  const showFloating = hovered || focused || dragging;

  return (
    <Stack
      role="separator"
      tabIndex={0}
      aria-orientation="vertical"
      aria-label={t("Resize application rail")}
      aria-valuemin={RAIL_COLLAPSED_WIDTH}
      aria-valuemax={RAIL_EXPANDED_WIDTH}
      aria-valuenow={Math.max(RAIL_COLLAPSED_WIDTH, Math.min(RAIL_EXPANDED_WIDTH, shownWidth))}
      onFocus={() => {
        setFocused(true);
        if (!hovered) setPointerY(null);
      }}
      onBlur={() => setFocused(false)}
      onPointerEnter={(event) => {
        setHovered(true);
        setPointerY(clampHandleY(event.currentTarget, event.clientY));
      }}
      onPointerLeave={() => {
        if (!dragging) setHovered(false);
      }}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={(event) => finishPointer(event, false)}
      onPointerCancel={(event) => finishPointer(event, true)}
      onLostPointerCapture={(event) => finishPointer(event, true)}
      onDoubleClick={() => controller.toggle()}
      onKeyDown={handleKeyDown}
      xstyle={[
        styles.sash,
        (hovered || focused) && !dragging && styles.sashHover,
        dragging && styles.sashActive,
      ]}
    >
      <Stack xstyle={[styles.hitZone, sidebarCollapsed && styles.hitZoneRailWhenSidebarCollapsed]} />
      <FloatingSashGrip
        visible={showFloating}
        active={dragging}
        pointerY={hovered || dragging ? pointerY : null}
        shiftX={0}
      />
    </Stack>
  );
}

export function SidebarDrawer({
  controller,
  children,
}: {
  controller: SidebarDrawerController;
  children: ReactNode;
}) {
  const { collapsed, baseWidth, dragVisual, motionMode } = controller;
  const shownWidth = dragVisual ? dragVisual.shownWidth : collapsed ? 0 : baseWidth;
  const surfaceWidth = dragVisual ? dragVisual.surfaceWidth : baseWidth;
  const tension = dragVisual?.tension ?? 0;
  const isConcealed = collapsed && shownWidth === 0;

  const stageMotion =
    motionMode === "track"
      ? styles.stageTrack
      : motionMode === "settle"
        ? styles.stageSettle
        : motionMode === "magnet"
          ? styles.stageMagnet
          : styles.stageGlide;

  const surfaceMotion =
    motionMode === "track" && !(dragVisual && dragVisual.gliding)
      ? styles.surfaceTrack
      : motionMode === "settle"
        ? styles.surfaceSettle
        : styles.surfaceGlide;

  const surfacePose =
    dragVisual && !dragVisual.gliding
      ? styles.surfaceLive(surfaceWidth, dragVisual.offsetX, dragVisual.opacity)
      : collapsed
        ? styles.surfaceClosedRest(surfaceWidth)
        : styles.surfaceOpenRest(surfaceWidth);

  return (
    <Stack
      ref={(node) => {
        if (node) node.inert = isConcealed;
      }}
      aria-hidden={isConcealed || undefined}
      xstyle={[
        styles.stage,
        stageMotion,
        styles.stageSize(shownWidth),
        tension > 0.08 && styles.stageTensionShadow,
      ]}
    >
      <Stack xstyle={[styles.surface, surfaceMotion, surfacePose]}>
        {children}
      </Stack>
    </Stack>
  );
}

export function SidebarResizeSash({ controller }: { controller: SidebarDrawerController }) {
  const { collapsed, baseWidth, dragVisual } = controller;
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [pointerY, setPointerY] = useState<number | null>(null);
  const pointerIdRef = useRef<number | null>(null);

  useEffect(() => () => clearBodyCursor(), []);

  const shownWidth = dragVisual ? dragVisual.shownWidth : collapsed ? 0 : baseWidth;
  const isVisuallyCollapsed = collapsed && shownWidth === 0;
  const tension = dragVisual?.tension ?? 0;
  const magnetized = Boolean(dragVisual?.magnetized);
  const shiftX = isVisuallyCollapsed ? 9 : 0;

  const handlePointerDown = (event: ReactPointerEvent<HTMLElement>) => {
    if (event.button !== 0) return;
    event.preventDefault();
    event.stopPropagation();
    pointerIdRef.current = event.pointerId;
    event.currentTarget.setPointerCapture(event.pointerId);
    setPointerY(clampHandleY(event.currentTarget, event.clientY));
    setDragging(true);
    setBodyCursor();
    controller.beginDrag(event.clientX);
  };

  const handlePointerMove = (event: ReactPointerEvent<HTMLElement>) => {
    setPointerY(clampHandleY(event.currentTarget, event.clientY));
    if (pointerIdRef.current !== event.pointerId) return;
    controller.moveDrag(event.clientX, event.timeStamp);
  };

  const finishPointer = (event: ReactPointerEvent<HTMLElement>, cancelled: boolean) => {
    if (pointerIdRef.current !== event.pointerId) return;
    pointerIdRef.current = null;
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    setDragging(false);
    clearBodyCursor();
    if (cancelled) controller.cancelDrag();
    else controller.endDrag(event.timeStamp);
  };

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    const step = event.shiftKey ? KEY_LARGE_STEP_PX : KEY_STEP_PX;
    if (event.key === "ArrowLeft") {
      event.preventDefault();
      controller.stepBy(-step);
    } else if (event.key === "ArrowRight") {
      event.preventDefault();
      controller.stepBy(step);
    } else if (event.key === "Home") {
      event.preventDefault();
      controller.jumpToMin();
    } else if (event.key === "End") {
      event.preventDefault();
      controller.jumpToMax();
    } else if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      controller.toggle();
    }
  };

  const showFloating = hovered || focused || dragging;

  return (
    <Stack
      role="separator"
      tabIndex={0}
      aria-orientation="vertical"
      aria-label={t("Resize navigation sidebar")}
      aria-valuemin={0}
      aria-valuemax={SIDEBAR_MAX_WIDTH}
      aria-valuenow={collapsed ? 0 : Math.max(0, Math.min(SIDEBAR_MAX_WIDTH, shownWidth))}
      onFocus={() => {
        setFocused(true);
        if (!hovered) setPointerY(null);
      }}
      onBlur={() => setFocused(false)}
      onPointerEnter={(event) => {
        setHovered(true);
        setPointerY(clampHandleY(event.currentTarget, event.clientY));
      }}
      onPointerLeave={() => {
        if (!dragging) setHovered(false);
      }}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={(event) => finishPointer(event, false)}
      onPointerCancel={(event) => finishPointer(event, true)}
      onLostPointerCapture={(event) => finishPointer(event, true)}
      onDoubleClick={() => controller.toggle()}
      onKeyDown={handleKeyDown}
      xstyle={[
        styles.sash,
        isVisuallyCollapsed && styles.sashCollapsedRest,
        !isVisuallyCollapsed && (hovered || focused) && !dragging && styles.sashHover,
        (dragging || tension > 0.5) && styles.sashActive,
      ]}
    >
      <Stack xstyle={[styles.hitZone, isVisuallyCollapsed && styles.hitZoneSidebarCollapsed]} />
      <FloatingSashGrip
        visible={showFloating}
        active={dragging}
        magnetized={magnetized}
        pointerY={hovered || dragging ? pointerY : null}
        shiftX={shiftX}
      />
    </Stack>
  );
}
