import { useEffect, useState, useSyncExternalStore } from "react";

export type Appearance = "system" | "light" | "dark";
export type AccentTone = "indigo" | "blue" | "violet" | "teal" | "rose" | "slate";

const ACCENT_STORAGE_KEY = "platform:accent";
const VALID_ACCENTS = new Set<AccentTone>(["indigo", "blue", "violet", "teal", "rose", "slate"]);

function readStoredAccent(): AccentTone {
  if (typeof window === "undefined") return "indigo";
  try {
    const raw = localStorage.getItem(ACCENT_STORAGE_KEY);
    if (raw && VALID_ACCENTS.has(raw as AccentTone)) return raw as AccentTone;
  } catch {
    return "indigo";
  }
  return "indigo";
}

function applyRootAccent(accent: AccentTone) {
  if (typeof document === "undefined") return;
  if (accent === "indigo") {
    delete document.documentElement.dataset.accent;
  } else {
    document.documentElement.dataset.accent = accent;
  }
}

const listeners = new Set<() => void>();
let current: Appearance = "system";
let currentAccent: AccentTone = readStoredAccent();
applyRootAccent(currentAccent);

export function setAppearance(theme: string | undefined) {
  const next: Appearance = theme === "light" || theme === "dark" ? theme : "system";
  if (next === current) return;
  current = next;
  listeners.forEach((notify) => notify());
}

export function setAccentTone(accent: string | undefined) {
  const next: AccentTone = accent && VALID_ACCENTS.has(accent as AccentTone) ? (accent as AccentTone) : "indigo";
  applyRootAccent(next);
  if (typeof window !== "undefined") {
    try {
      localStorage.setItem(ACCENT_STORAGE_KEY, next);
    } catch {
      currentAccent = next;
    }
  }
  if (next === currentAccent) return;
  currentAccent = next;
  listeners.forEach((notify) => notify());
}

export function useAppearance() {
  return useSyncExternalStore((notify) => {
    listeners.add(notify);
    return () => listeners.delete(notify);
  }, () => current);
}

export function useAccentTone() {
  return useSyncExternalStore((notify) => {
    listeners.add(notify);
    return () => listeners.delete(notify);
  }, () => currentAccent);
}

export function useIsDark() {
  const mode = useAppearance();
  const [systemDark, setSystemDark] = useState(() =>
    typeof window !== "undefined" && window.matchMedia("(prefers-color-scheme: dark)").matches,
  );
  useEffect(() => {
    if (typeof window === "undefined") return;
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const update = () => setSystemDark(media.matches);
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);
  return mode === "dark" || (mode === "system" && systemDark);
}
