import type { ThemeDefinition } from "@astryxdesign/core/theme";

export type ThemeSlug =
  | "neutral"
  | "stone"
  | "matcha"
  | "butter"
  | "chocolate"
  | "gothic"
  | "y2k";

export declare const themes: Record<ThemeSlug, ThemeDefinition>;
export declare const defaultThemeSlug: ThemeSlug;
