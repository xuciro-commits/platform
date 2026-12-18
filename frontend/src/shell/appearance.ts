import { useEffect, useState, useSyncExternalStore } from "react";
import { defaultThemeSlug, type ThemeSlug } from "../astryx-themes";
import { scheduleProfilePreference } from "./shellPreferences";

export type Appearance = "system" | "light" | "dark";
export type StyleThemeSlug = ThemeSlug;
export type AccentTone = "theme" | "indigo" | "blue" | "violet" | "teal" | "rose" | "slate";

export const STYLE_THEMES: readonly {
  slug: StyleThemeSlug;
  label: string;
  subtitle: string;
}[] = [
  { slug: "neutral", label: "Neutral", subtitle: "Balanced slate & indigo" },
  { slug: "stone", label: "Stone", subtitle: "Warm limestone & clay" },
  { slug: "matcha", label: "Matcha", subtitle: "Botanical celadon & pine" },
  { slug: "butter", label: "Butter", subtitle: "Sunlit vellum & cobalt" },
  { slug: "chocolate", label: "Chocolate", subtitle: "Roasted walnut & serif" },
  { slug: "gothic", label: "Gothic", subtitle: "Obsidian steel & ice" },
  { slug: "y2k", label: "Y2K", subtitle: "Cosmic quartz & periwinkle" },
];

const STYLE_THEME_STORAGE_KEY = "platform:style-theme";
const ACCENT_STORAGE_KEY = "platform:accent-override";
const VALID_THEMES = new Set<StyleThemeSlug>(STYLE_THEMES.map((item) => item.slug));
const VALID_ACCENTS = new Set<AccentTone>(["theme", "indigo", "blue", "violet", "teal", "rose", "slate"]);

function readStoredStyleTheme(): StyleThemeSlug {
  if (typeof window === "undefined") return defaultThemeSlug;
  try {
    const raw = localStorage.getItem(STYLE_THEME_STORAGE_KEY);
    if (raw && VALID_THEMES.has(raw as StyleThemeSlug)) return raw as StyleThemeSlug;
  } catch {
    return defaultThemeSlug;
  }
  return defaultThemeSlug;
}

function readStoredAccent(): AccentTone {
  if (typeof window === "undefined") return "theme";
  try {
    const raw = localStorage.getItem(ACCENT_STORAGE_KEY);
    if (raw && VALID_ACCENTS.has(raw as AccentTone)) return raw as AccentTone;
  } catch {
    return "theme";
  }
  return "theme";
}

function applyRootAccent(accent: AccentTone) {
  if (typeof document === "undefined") return;
  if (accent === "theme") {
    delete document.documentElement.dataset.accent;
  } else {
    document.documentElement.dataset.accent = accent;
  }
}

const listeners = new Set<() => void>();
let current: Appearance = "system";
let currentStyleTheme: StyleThemeSlug = readStoredStyleTheme();
let currentAccent: AccentTone = readStoredAccent();
applyRootAccent(currentAccent);

export function setAppearance(theme: string | undefined) {
  const next: Appearance = theme === "light" || theme === "dark" ? theme : "system";
  if (next === current) return;
  current = next;
  listeners.forEach((notify) => notify());
}

function applyStyleThemeValue(slug: string | undefined, persistRemote: boolean) {
  const next: StyleThemeSlug = slug && VALID_THEMES.has(slug as StyleThemeSlug) ? (slug as StyleThemeSlug) : defaultThemeSlug;
  if (typeof window !== "undefined") {
    try {
      localStorage.setItem(STYLE_THEME_STORAGE_KEY, next);
    } catch {
      currentStyleTheme = next;
    }
  }
  if (persistRemote) scheduleProfilePreference({ styleTheme: next });
  if (next === currentStyleTheme) return;
  currentStyleTheme = next;
  listeners.forEach((notify) => notify());
}

export function setStyleTheme(slug: string | undefined) {
  applyStyleThemeValue(slug, true);
}

export function hydrateStyleTheme(slug: string | undefined) {
  if (!slug || !VALID_THEMES.has(slug as StyleThemeSlug)) return;
  applyStyleThemeValue(slug, false);
}

function applyAccentValue(accent: string | undefined, persistRemote: boolean) {
  const next: AccentTone = accent && VALID_ACCENTS.has(accent as AccentTone) ? (accent as AccentTone) : "theme";
  applyRootAccent(next);
  if (typeof window !== "undefined") {
    try {
      localStorage.setItem(ACCENT_STORAGE_KEY, next);
    } catch {
      currentAccent = next;
    }
  }
  if (persistRemote) scheduleProfilePreference({ accentTone: next });
  if (next === currentAccent) return;
  currentAccent = next;
  listeners.forEach((notify) => notify());
}

export function setAccentTone(accent: string | undefined) {
  applyAccentValue(accent, true);
}

export function hydrateAccentTone(accent: string | undefined) {
  if (!accent || !VALID_ACCENTS.has(accent as AccentTone)) return;
  applyAccentValue(accent, false);
}

export function useAppearance() {
  return useSyncExternalStore((notify) => {
    listeners.add(notify);
    return () => listeners.delete(notify);
  }, () => current);
}

export function useStyleTheme() {
  return useSyncExternalStore((notify) => {
    listeners.add(notify);
    return () => listeners.delete(notify);
  }, () => currentStyleTheme);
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
