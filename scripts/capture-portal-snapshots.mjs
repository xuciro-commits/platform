#!/usr/bin/env node
import { mkdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const outDir = join(root, "frontend/public/media/snapshots");
const baseURL = process.env.PLATFORM_SNAPSHOT_URL ?? ["http:", "", "127.0.0.1:8495"].join("/");

const targets = [
  { id: "portal-home", path: "/welcome", selector: "main" },
  { id: "portal-docs", path: "/docs/architecture/overview", selector: "main" },
  { id: "workspace-ontology", path: "/ontology/objects", seat: "admin-1", selector: "main" },
];

const locales = [
  { key: "zh", lang: "zh-CN" },
  { key: "en", lang: "en" },
];

const themes = ["light", "dark"];

const { chromium } = await import(join(root, "frontend/node_modules/@playwright/test/index.mjs"));

mkdirSync(outDir, { recursive: true });
const browser = await chromium.launch({ headless: true, channel: "chrome" });

try {
  for (const target of targets) {
    for (const locale of locales) {
      for (const theme of themes) {
        const context = await browser.newContext({
          locale: locale.lang,
          colorScheme: theme,
          viewport: { width: 1440, height: 900 },
          deviceScaleFactor: 2,
        });
        const page = await context.newPage();
        await page.addInitScript(({ lang, appearance }) => {
          localStorage.setItem("platform:language", lang);
          localStorage.setItem("platform:appearance", appearance);
        }, { lang: locale.lang, appearance: theme });

        if (target.seat) {
          await page.goto(`${baseURL}/`);
          const seatBtn = page.getByRole("button", { name: target.seat, exact: true });
          if (await seatBtn.count()) {
            await seatBtn.click();
            await page.waitForURL("**/home/**");
          }
        }

        await page.goto(`${baseURL}${target.path}`, { waitUntil: "networkidle" });
        const file = join(outDir, `${target.id}.${locale.key}.${theme}.png`);
        const locator = page.locator(target.selector).first();
        if (await locator.count()) {
          await locator.screenshot({ path: file });
        } else {
          await page.screenshot({ path: file });
        }
        console.log(`captured ${file}`);
        await context.close();
      }
    }
  }
} finally {
  await browser.close();
}
