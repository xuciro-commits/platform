import { colorVars, radiusVars, shadowVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { type DragEvent, type PointerEvent as ReactPointerEvent, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { motionEases, motionTimings, prefersReducedMotion } from "../pages/motion";

export type OrderMap = Record<string, string[]>;
export type ActiveNavDrag = { scope: string; id: string } | null;

type ClaimedPointerEvent = PointerEvent & { __navClaimed?: boolean };

type DragSession = {
  scope: string;
  id: string;
  pointerY: number;
  grabOffsetY: number;
  draggedHeight: number;
  slotTop: number;
  translateY: number;
  liveIds: string[];
  initialIds: string[];
};

const dragThreshold = 5;

export const sidebarOrderStyles = stylex.create({
  container: {
    position: "relative",
  },
  slot: {
    position: "relative",
    userSelect: "none",
  },
  draggingSlot: {
    zIndex: 20,
    borderRadius: radiusVars["--radius-element"],
    backgroundColor: colorVars["--color-background-surface"],
    boxShadow: shadowVars["--shadow-med"],
  },
});

function readOrderMap(storageKey: string): OrderMap {
  if (!storageKey) return {};
  try {
    const raw = localStorage.getItem(storageKey);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    return parsed && typeof parsed === "object" ? (parsed as OrderMap) : {};
  } catch {
    return {};
  }
}

function writeOrderMap(storageKey: string, map: OrderMap) {
  if (!storageKey) return;
  try {
    localStorage.setItem(storageKey, JSON.stringify(map));
  } catch {
    return;
  }
}

export function orderSidebarItems<T>(items: T[], getId: (item: T) => string, saved?: string[]): T[] {
  if (!saved || saved.length === 0 || items.length < 2) return items;
  const byId = new Map(items.map((item) => [getId(item), item]));
  const knownSet = new Set(saved.filter((id) => byId.has(id)));
  if (knownSet.size === 0) return items;
  const result: T[] = [];
  for (const id of saved) {
    if (byId.has(id)) result.push(byId.get(id) as T);
  }
  for (let i = 0; i < items.length; i += 1) {
    const item = items[i];
    const id = getId(item);
    if (knownSet.has(id)) continue;
    let insertAfterId: string | undefined;
    for (let j = i - 1; j >= 0; j -= 1) {
      const prevId = getId(items[j]);
      if (knownSet.has(prevId)) {
        insertAfterId = prevId;
        break;
      }
    }
    if (!insertAfterId) {
      result.unshift(item);
    } else {
      const anchorIdx = result.findIndex((x) => getId(x) === insertAfterId);
      result.splice(anchorIdx + 1, 0, item);
    }
    knownSet.add(id);
  }
  return result;
}

function findScrollParent(start: HTMLElement | null): HTMLElement | null {
  let node = start?.parentElement ?? null;
  while (node) {
    if (node.scrollHeight > node.clientHeight && /auto|scroll/.test(getComputedStyle(node).overflowY)) {
      return node;
    }
    node = node.parentElement;
  }
  return null;
}

function edgeScrollDelta(pointerY: number, top: number, bottom: number): number {
  const zone = 40;
  if (pointerY < top || pointerY > bottom) return 0;
  if (pointerY < top + zone) return -Math.min(12, (top + zone - pointerY) * 0.3);
  if (pointerY > bottom - zone) return Math.min(12, (pointerY - (bottom - zone)) * 0.3);
  return 0;
}

export function useSidebarOrder(
  storageKey: string,
  remoteOrderJson?: string,
  onPersist?: (next: OrderMap) => void,
) {
  const [orderMap, setOrderMap] = useState<OrderMap>(() => readOrderMap(storageKey));
  const [activeDrag, setActiveDrag] = useState<ActiveNavDrag>(null);
  const orderMapRef = useRef(orderMap);
  orderMapRef.current = orderMap;
  const onPersistRef = useRef(onPersist);
  onPersistRef.current = onPersist;

  useEffect(() => {
    const next = readOrderMap(storageKey);
    orderMapRef.current = next;
    setOrderMap(next);
  }, [storageKey]);

  useEffect(() => {
    if (!remoteOrderJson || sessionRef.current) return;
    try {
      const parsed = JSON.parse(remoteOrderJson) as unknown;
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return;
      const next = parsed as OrderMap;
      if (JSON.stringify(next) === JSON.stringify(orderMapRef.current)) return;
      orderMapRef.current = next;
      setOrderMap(next);
      writeOrderMap(storageKey, next);
    } catch {
      return;
    }
  }, [remoteOrderJson, storageKey]);

  const containersRef = useRef(new Map<string, HTMLElement>());
  const slotsRef = useRef(new Map<string, Map<string, HTMLElement>>());
  const animationsRef = useRef(new Map<HTMLElement, Animation>());
  const settleRef = useRef<Animation | null>(null);
  const teardownRef = useRef<(() => void) | null>(null);
  const sessionRef = useRef<DragSession | null>(null);
  const beforeVisualTopsRef = useRef<{ scope: string; draggedId: string; tops: Map<string, number> } | null>(null);

  useLayoutEffect(() => {
    const snapshot = beforeVisualTopsRef.current;
    beforeVisualTopsRef.current = null;
    if (!snapshot) return;
    const scopeMap = slotsRef.current.get(snapshot.scope);
    if (!scopeMap) return;
    const reduced = prefersReducedMotion();
    const session = sessionRef.current;

    for (const [id, node] of scopeMap) {
      const running = animationsRef.current.get(node);
      if (running) {
        running.cancel();
        animationsRef.current.delete(node);
      }
      if (id === snapshot.draggedId && session && session.scope === snapshot.scope) {
        node.style.transform = "none";
        const newSlotTop = node.getBoundingClientRect().top;
        session.slotTop = newSlotTop;
        session.translateY = session.pointerY - session.grabOffsetY - newSlotTop;
        node.style.transform = `translate3d(0, ${session.translateY}px, 0)`;
        continue;
      }
      const previousTop = snapshot.tops.get(id);
      if (previousTop === undefined || reduced) continue;
      const nextTop = node.getBoundingClientRect().top;
      const delta = previousTop - nextTop;
      if (Math.abs(delta) < 0.75) continue;
      const anim = node.animate(
        [{ transform: `translate3d(0, ${delta}px, 0)` }, { transform: "translate3d(0, 0, 0)" }],
        { duration: motionTimings.slot, easing: motionEases.slot },
      );
      animationsRef.current.set(node, anim);
      anim.addEventListener("finish", () => {
        if (animationsRef.current.get(node) === anim) animationsRef.current.delete(node);
      }, { once: true });
    }
  }, [orderMap]);

  useEffect(() => () => {
    teardownRef.current?.();
    settleRef.current?.cancel();
    animationsRef.current.forEach((anim) => anim.cancel());
  }, []);

  const containerRef = useCallback((scope: string) => (element: HTMLElement | null) => {
    if (element) containersRef.current.set(scope, element);
    else containersRef.current.delete(scope);
  }, []);

  const slotRef = useCallback((scope: string, id: string) => (element: HTMLElement | null) => {
    let map = slotsRef.current.get(scope);
    if (element) {
      if (!map) {
        map = new Map<string, HTMLElement>();
        slotsRef.current.set(scope, map);
      }
      map.set(id, element);
    } else if (map) {
      map.delete(id);
      if (map.size === 0) slotsRef.current.delete(scope);
    }
  }, []);

  const preventNativeDrag = useCallback((event: DragEvent) => {
    event.preventDefault();
  }, []);

  const startDrag = useCallback((event: ReactPointerEvent, scope: string, id: string, currentIds: string[]) => {
    if (event.button !== 0 || !event.isPrimary) return;
    if (settleRef.current) {
      settleRef.current.cancel();
      settleRef.current = null;
    }
    const targetNode = event.target as HTMLElement | null;
    if (!targetNode || targetNode.closest('[data-nav-action="true"]')) return;
    const native = event.nativeEvent as ClaimedPointerEvent;
    if (native.__navClaimed) return;
    if (scope === "sections" && targetNode.closest('[data-nav-child="true"]')) return;
    native.__navClaimed = true;
    if (currentIds.length < 2) return;

    const scopeMap = slotsRef.current.get(scope);
    const draggedNode = scopeMap?.get(id);
    if (!draggedNode) return;

    const startX = event.clientX;
    const startY = event.clientY;
    const prevUserSelect = document.body.style.userSelect;
    const prevCursor = document.body.style.cursor;
    let started = false;
    let frame = 0;
    let pointerY = startY;
    let unblockTimer = 0;
    const scroller = findScrollParent(draggedNode);

    const blockClick = (clickEvent: MouseEvent) => {
      clickEvent.preventDefault();
      clickEvent.stopPropagation();
      window.removeEventListener("click", blockClick, true);
      if (unblockTimer) window.clearTimeout(unblockTimer);
    };

    const snapshotVisualTops = (draggedId: string) => {
      const map = slotsRef.current.get(scope);
      const tops = new Map<string, number>();
      if (map) {
        for (const [sid, snode] of map) {
          tops.set(sid, snode.getBoundingClientRect().top);
        }
      }
      beforeVisualTopsRef.current = { scope, draggedId, tops };
    };

    const step = () => {
      frame = 0;
      const session = sessionRef.current;
      const container = containersRef.current.get(scope);
      const map = slotsRef.current.get(scope);
      const node = map?.get(id);
      if (!session || !node) return;
      session.pointerY = pointerY;

      let scrolled = false;
      if (scroller) {
        const sRect = scroller.getBoundingClientRect();
        const delta = edgeScrollDelta(pointerY, sRect.top, sRect.bottom);
        if (delta !== 0) {
          const beforeScroll = scroller.scrollTop;
          scroller.scrollTop += delta;
          const actual = scroller.scrollTop - beforeScroll;
          if (actual !== 0) {
            session.slotTop -= actual;
            scrolled = true;
          }
        }
      }

      const containerTop = container ? container.getBoundingClientRect().top : 0;
      const desiredTop = pointerY - session.grabOffsetY;
      const desiredBottom = desiredTop + session.draggedHeight;
      const idx = session.liveIds.indexOf(id);

      let targetIdx = idx;
      if (idx > 0) {
        const prevId = session.liveIds[idx - 1];
        const prevNode = map?.get(prevId);
        if (prevNode) {
          const prevTop = container ? containerTop + prevNode.offsetTop : prevNode.getBoundingClientRect().top;
          const prevMid = prevTop + prevNode.offsetHeight * 0.5;
          if (desiredTop < prevMid) targetIdx = idx - 1;
        }
      }
      if (targetIdx === idx && idx >= 0 && idx < session.liveIds.length - 1) {
        const nextId = session.liveIds[idx + 1];
        const nextNode = map?.get(nextId);
        if (nextNode) {
          const nextTop = container ? containerTop + nextNode.offsetTop : nextNode.getBoundingClientRect().top;
          const nextMid = nextTop + nextNode.offsetHeight * 0.5;
          if (desiredBottom > nextMid) targetIdx = idx + 1;
        }
      }

      if (targetIdx !== idx && idx >= 0) {
        const nextIds = [...session.liveIds];
        nextIds.splice(idx, 1);
        nextIds.splice(targetIdx, 0, id);
        session.liveIds = nextIds;
        snapshotVisualTops(id);
        const updatedMap = { ...orderMapRef.current, [scope]: nextIds };
        orderMapRef.current = updatedMap;
        setOrderMap(updatedMap);
      } else {
        if (container) {
          session.slotTop = containerTop + node.offsetTop;
        }
        session.translateY = pointerY - session.grabOffsetY - session.slotTop;
        node.style.transform = `translate3d(0, ${session.translateY}px, 0)`;
      }

      if (scrolled) {
        frame = requestAnimationFrame(step);
      }
    };

    const cleanupListeners = () => {
      if (frame) cancelAnimationFrame(frame);
      frame = 0;
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onCancel);
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("blur", onCancel);
      document.body.style.userSelect = prevUserSelect;
      document.body.style.cursor = prevCursor;
      teardownRef.current = null;
    };

    const finishDrag = (commit: boolean) => {
      const session = sessionRef.current;
      cleanupListeners();
      if (!started || !session) {
        sessionRef.current = null;
        return;
      }
      unblockTimer = window.setTimeout(() => {
        window.removeEventListener("click", blockClick, true);
      }, 0);

      const map = slotsRef.current.get(scope);
      const node = map?.get(id);
      sessionRef.current = null;

      if (!commit) {
        snapshotVisualTops("");
        const reverted = { ...orderMapRef.current, [scope]: session.initialIds };
        orderMapRef.current = reverted;
        setOrderMap(reverted);
        if (node) node.style.transform = "";
        setActiveDrag(null);
        return;
      }

      const finalMap = { ...orderMapRef.current, [scope]: session.liveIds };
      orderMapRef.current = finalMap;
      writeOrderMap(storageKey, finalMap);
      onPersistRef.current?.(finalMap);

      if (!node || prefersReducedMotion() || Math.abs(session.translateY) < 0.75) {
        if (node) node.style.transform = "";
        setActiveDrag(null);
        return;
      }

      const fromTransform = `translate3d(0, ${session.translateY}px, 0)`;
      node.style.transform = "";
      const anim = node.animate(
        [{ transform: fromTransform }, { transform: "translate3d(0, 0, 0)" }],
        { duration: motionTimings.snappy, easing: motionEases.apple },
      );
      settleRef.current = anim;
      const done = () => {
        if (settleRef.current === anim) settleRef.current = null;
        setActiveDrag(null);
      };
      anim.addEventListener("finish", done, { once: true });
      anim.addEventListener("cancel", done, { once: true });
    };

    const onMove = (moveEvent: PointerEvent) => {
      pointerY = moveEvent.clientY;
      if (!started) {
        const dx = Math.abs(moveEvent.clientX - startX);
        const dy = Math.abs(pointerY - startY);
        if (dy < dragThreshold || dx > dy * 1.5) return;
        started = true;
        window.addEventListener("click", blockClick, true);
        document.body.style.userSelect = "none";
        document.body.style.cursor = "grabbing";
        window.getSelection()?.removeAllRanges();
        const rect = draggedNode.getBoundingClientRect();
        sessionRef.current = {
          scope,
          id,
          pointerY,
          grabOffsetY: startY - rect.top,
          draggedHeight: rect.height,
          slotTop: rect.top,
          translateY: 0,
          liveIds: [...currentIds],
          initialIds: [...currentIds],
        };
        setActiveDrag({ scope, id });
      }
      if (!frame) frame = requestAnimationFrame(step);
    };

    const onUp = (upEvent: PointerEvent) => {
      pointerY = upEvent.clientY;
      finishDrag(true);
    };

    const onCancel = () => {
      finishDrag(false);
    };

    const onKeyDown = (keyEvent: KeyboardEvent) => {
      if (keyEvent.key === "Escape" && started) {
        keyEvent.preventDefault();
        finishDrag(false);
      }
    };

    teardownRef.current = () => finishDrag(false);
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onCancel);
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("blur", onCancel);
  }, [storageKey]);

  return useMemo(() => ({
    orderMap,
    activeDrag,
    containerRef,
    slotRef,
    startDrag,
    preventNativeDrag,
  }), [orderMap, activeDrag, containerRef, slotRef, startDrag, preventNativeDrag]);
}
