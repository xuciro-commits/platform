import { createHash } from "node:crypto";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { expect, test } from "@playwright/test";
import { open, signIn } from "./support";
import { input } from "./package-inputs";

test.describe.serial("library tenant", () => {

test("library tenant: a remote catalog lists its package beside the built-in index, filters by its listing, and its entry installs after the digest is checked", async ({ page }) => {
  const { bytes, version } = input("production-provider");
  const sha256 = "sha256:" + createHash("sha256").update(bytes).digest("hex");
  const oldBytes = JSON.stringify({ ...JSON.parse(bytes.toString()), version: "0.0.1" });
  const oldSha256 = "sha256:" + createHash("sha256").update(oldBytes).digest("hex");
  const catalog = JSON.stringify({ version: 1, title: "Acme packages", packages: [
    { id: "application.production-provider", version, title: "Acme production", description: "CRM from the Acme library", url: "./crm.json", sha256,
      listing: { icon: "cube", cover: "./cover.svg", industries: ["general"], capabilities: ["sales"], keywords: ["pipeline"], stage: "preview", source: { ecosystem: "frappe", app: "crm", relation: "redesign" } } },
    { id: "application.production-provider", version: "0.0.1", title: "Acme production historical", url: "./old.json", sha256: oldSha256, listing: { cover: "./cover.svg", stage: "preview" } },
    { id: "acme.demo", version: "1.0.0", title: "Acme demo", url: "./crm.json", sha256, listing: { capabilities: ["hr"], stage: "test" } },
    { id: "acme.demo", version: "0.9.0", title: "Acme demo", url: "./crm.json", sha256, listing: { capabilities: ["hr"], stage: "preview" } },
  ] });
  const server = createServer((request, response) => {
    if (request.url === "/catalog.json") response.writeHead(200, { "content-type": "application/json" }).end(catalog);
    else if (request.url === "/cover.svg") response.writeHead(200, { "content-type": "image/svg+xml" }).end('<svg xmlns="http://www.w3.org/2000/svg" width="160" height="120"><rect width="160" height="120" fill="#336699"/></svg>');
    else if (request.url === "/old.json") response.writeHead(200, { "content-type": "application/json" }).end(oldBytes);
    else if (request.url === "/crm.json") response.writeHead(200, { "content-type": "application/json" }).end(bytes);
    else response.writeHead(404).end();
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const address = `http://127.0.0.1:${(server.address() as AddressInfo).port}/catalog.json`;
  try {
    await signIn(page, "admin-1 · library");
    await open(page, "Delivery", "Marketplace");
    await page.getByRole("button", { name: "Manage library", exact: true }).first().click();
    const manager = page.getByRole("dialog", { name: "Manage library" });
    await expect(manager.getByText("Official", { exact: true })).toBeVisible();
    await expect(manager.getByRole("button", { name: "Add official library", exact: true })).toHaveCount(0);
    await expect(manager.getByRole("button", { name: "Remove", exact: true })).toHaveCount(0);
    await manager.getByRole("textbox", { name: /Library URL/ }).fill(address);
    await manager.getByRole("textbox", { name: /Library name/ }).fill("Acme packages");
    await manager.getByRole("button", { name: "Add library", exact: true }).click();
    await expect(manager.getByText("4 packages", { exact: true })).toBeVisible({ timeout: 20_000 });
    await expect(manager.getByRole("button", { name: "Remove", exact: true })).toHaveCount(1);
    await manager.getByRole("button", { name: "Close", exact: true }).last().click();

    const remote = page.getByRole("listitem").filter({ hasText: "Acme production" });
    await expect(remote).toContainText("Acme packages");
    await expect.poll(() => remote.evaluate((el, url) => Array.from(el.querySelectorAll("*")).some(child => getComputedStyle(child).backgroundImage.includes(url)), address.replace("catalog.json", "cover.svg"))).toBe(true);
    await expect(remote).toContainText(`application.production-provider · ${version}`);
    await expect(page.getByRole("listitem").filter({ hasText: /^CRM/ }).filter({ hasText: /crm · / })).toBeVisible();
    await expect(remote).toContainText("Preview");
    await expect(remote).toContainText("Redesigned after crm");
    const demo = page.getByRole("listitem").filter({ hasText: "Acme demo" });
    await expect(demo).toBeVisible();
    await expect(demo).toContainText("Test");
    await expect(demo).toContainText("acme.demo · 1.0.0");
    const choose = async (filter: string, option: string) => {
      await page.getByRole("combobox", { name: filter, exact: true }).click();
      await page.getByRole("option", { name: option, exact: true }).click();
    };
    await choose("Stage filter", "Test packages");
    await expect(demo).toBeVisible();
    await expect(remote).toHaveCount(0);
    await choose("Stage filter", "All stages");
    await choose("Domain filter", "Sales");
    await expect(remote).toBeVisible();
    await expect(demo).toHaveCount(0);
    await expect(remote).toBeVisible();
    await choose("Domain filter", "All domains");
    await choose("Stage filter", "Stable packages");
    await expect(remote).toHaveCount(0);
    await expect(demo).toHaveCount(0);
    await choose("Stage filter", "Preview packages");
    await expect(demo).toContainText("acme.demo · 0.9.0");
    await expect(demo).toContainText("Preview");
    await page.getByRole("textbox", { name: "Search", exact: true }).fill("pipeline");
    await expect(remote).toBeVisible();
    await page.getByRole("textbox", { name: "Search", exact: true }).fill("");

    await remote.getByRole("button", { name: "Install", exact: true }).click();
    const wizard = page.getByRole("dialog", { name: /Install from URL or file/ });
    await expect(wizard.getByText(address.replace("catalog.json", "crm.json"), { exact: true })).toBeVisible({ timeout: 20_000 });
    await expect(wizard.getByText(sha256, { exact: true })).toBeVisible();
    await wizard.getByRole("button", { name: "Add to library", exact: true }).click();
    await expect(wizard.getByRole("textbox", { name: /Project API name/ })).toHaveCount(0);
    await wizard.getByRole("button", { name: "Continue", exact: true }).click();
    await wizard.getByRole("button", { name: "Install package", exact: true }).click();
    await expect(wizard).toBeHidden({ timeout: 30_000 });
    await open(page, "Delivery", "Installations");
    await expect(page.getByRole("listitem").filter({ hasText: "Production batch provider" })).toContainText(version);
    await open(page, "Delivery", "Marketplace");
    const installedCard = page.getByRole("listitem").filter({ hasText: "Production batch provider" }).filter({ hasText: `application.production-provider · ${version}` });
    await expect(page.getByRole("listitem").filter({ hasText: /application\.production-provider · / })).toHaveCount(1);
    await expect(installedCard.getByRole("button", { name: "Manage", exact: true })).toBeVisible();
    await expect.poll(() => installedCard.evaluate((el, url) => Array.from(el.querySelectorAll("*")).some(child => getComputedStyle(child).backgroundImage.includes(url)), address.replace("catalog.json", "cover.svg"))).toBe(true);
    await installedCard.getByRole("button", { name: "Manage", exact: true }).click();
    const review = page.getByRole("dialog", { name: /Manage installation/ });
    await review.getByRole("combobox", { name: "Version", exact: true }).click();
    await page.getByRole("option", { name: /^0\.0\.1 · Acme packages/ }).click();
    await expect(wizard.getByText(address.replace("catalog.json", "old.json"), { exact: true })).toBeVisible({ timeout: 20_000 });
    await expect(wizard.getByText(oldSha256, { exact: true })).toBeVisible();
    await expect(wizard.getByRole("button", { name: "Add to library", exact: true })).toBeVisible();

  } finally {
    server.close();
  }
});
});
