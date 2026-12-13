import { defineTheme, type TokenValue } from "@astryxdesign/core/theme";

const ink = "light-dark(#15110C, #DFE2E5)";
const brand: Record<string, TokenValue> = {
  "--color-brand": "light-dark(#225BFF, #3D87FF)",
  "--color-cover": "light-dark(#F8F4ED, #111112)",
};

export const publicTheme = defineTheme({
  name: "platform-public",
  tokens: {
    ...brand,
    "--color-accent": ink,
    "--color-text-primary": ink,
    "--color-text-accent": ink,
    "--color-icon-accent": ink,
    "--color-icon-primary": ink,
    "--color-on-accent": "light-dark(#FFFFFF, #15110C)",
  },
  components: { button: { base: { borderRadius: "var(--radius-full)" } } },
});
