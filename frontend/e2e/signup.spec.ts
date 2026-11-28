import { createHash } from "node:crypto";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { expect, test } from "@playwright/test";
import { input } from "./package-inputs";

test.describe.serial("stranger onboarding", () => {
  test("signup: a stranger lands on an empty host, verifies by email code, creates a workspace with preselected CRM, and opens CRM", async ({ page }) => {
    test.setTimeout(180_000);
    const crm = input("crm");
    const party = input("party");
    const geo = input("geo");
    const projects = input("projects");
    const assets = input("assets");
    const sha = (bytes: Buffer) => "sha256:" + createHash("sha256").update(bytes).digest("hex");

    const catalog = JSON.stringify({
      version: 1,
      title: "Official packages",
      packages: [
        { id: "assets", version: assets.version, title: "Assets", kind: "application", url: "./assets.json", sha256: sha(assets.bytes), listing: { stage: "test", industries: ["general"], capabilities: ["accounting"] } },
        { id: "crm", version: crm.version, title: "CRM", kind: "application", url: "./crm.json", sha256: sha(crm.bytes), listing: { stage: "preview", industries: ["general"], capabilities: ["sales"] } },
        { id: "geo", version: geo.version, title: "Places", kind: "master-data", url: "./geo.json", sha256: sha(geo.bytes), listing: { stage: "preview", industries: ["general"], capabilities: ["operations"] } },
        { id: "party", version: party.version, title: "Business partners", kind: "master-data", url: "./party.json", sha256: sha(party.bytes), listing: { stage: "preview", industries: ["general"], capabilities: ["sales"] } },
        { id: "projects", version: projects.version, title: "Projects", kind: "application", url: "./projects.json", sha256: sha(projects.bytes), listing: { stage: "preview", industries: ["professional-services"], capabilities: ["projects"] } },
      ],
    });

    const server = createServer((req, res) => {
      if (req.url === "/catalog.json") res.writeHead(200, { "content-type": "application/json" }).end(catalog);
      else if (req.url === "/crm.json") res.writeHead(200, { "content-type": "application/json" }).end(crm.bytes);
      else if (req.url === "/party.json") res.writeHead(200, { "content-type": "application/json" }).end(party.bytes);
      else if (req.url === "/geo.json") res.writeHead(200, { "content-type": "application/json" }).end(geo.bytes);
      else if (req.url === "/projects.json") res.writeHead(200, { "content-type": "application/json" }).end(projects.bytes);
      else if (req.url === "/assets.json") res.writeHead(200, { "content-type": "application/json" }).end(assets.bytes);
      else res.writeHead(404).end();
    });
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
    const catalogUrl = `http://127.0.0.1:${(server.address() as AddressInfo).port}/catalog.json`;

    try {
      await page.goto("/");
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      await page.goto(`/signup?library=${encodeURIComponent(catalogUrl)}`);

      const founderEmail = "founder@chenxing.test";
      await page.getByRole("textbox", { name: "Work email", exact: true }).fill(founderEmail);
      await page.getByRole("button", { name: "Send verification code", exact: true }).click();
      await expect(page.getByRole("textbox", { name: "Verification code", exact: true })).toBeVisible();

      const mailboxRes = await page.request.get(`/v1/dev/mailbox?to=${encodeURIComponent(founderEmail)}`);
      expect(mailboxRes.ok()).toBe(true);
      const letters = (await mailboxRes.json()) as { text: string }[];
      expect(letters.length).toBeGreaterThan(0);
      const codeMatch = letters.at(-1)?.text.match(/\b(\d{6})\b/);
      expect(codeMatch?.[1]).toBeTruthy();

      await page.getByRole("textbox", { name: "Verification code", exact: true }).fill(codeMatch![1]);
      await page.getByRole("button", { name: "Verify and continue", exact: true }).click();

      await expect(page.getByRole("heading", { level: 1, name: "Create workspace", exact: true })).toBeVisible();
      await page.getByRole("textbox", { name: /^Workspace name/ }).fill("晨星科技");
      await page.getByRole("textbox", { name: "Workspace URL", exact: true }).fill("chenxing");
      await page.getByRole("combobox", { name: "Default language", exact: true }).click();
      await page.getByRole("option", { name: "English", exact: true }).click();
      await page.getByRole("button", { name: "Continue", exact: true }).click();

      const crmRadio = page.getByRole("radio", { name: new RegExp(`^CRM · ${crm.version}`) });
      await expect(crmRadio).toBeChecked();
      await page.getByRole("button", { name: "Continue", exact: true }).click();

      await expect(page.getByText(sha(crm.bytes), { exact: true })).toBeVisible({ timeout: 30_000 });
      await expect(page.getByText(/salesmanager/)).toBeVisible();
      await expect(page.getByText(/party ·/)).toBeVisible();

      await page.getByRole("button", { name: "Create workspace", exact: true }).click();
      await expect(page.getByRole("link", { name: "CRM", exact: true }).first()).toBeVisible({ timeout: 60_000 });
      await page.getByRole("link", { name: "CRM", exact: true }).first().click();
      await expect(page.getByRole("navigation", { name: "Primary navigation" }).getByRole("link", { name: "Deals", exact: true })).toBeVisible();
    } finally {
      server.close();
    }
  });
});
