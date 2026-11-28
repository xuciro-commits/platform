import { createHash } from "node:crypto";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { type Page, expect, test } from "@playwright/test";
import { input } from "./package-inputs";

async function verifyByMailbox(page: Page, email: string) {
  await page.getByRole("textbox", { name: "Work email", exact: true }).fill(email);
  await page.getByRole("button", { name: "Send verification code", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "Verification code", exact: true })).toBeVisible();
  const mailboxRes = await page.request.get(`/v1/dev/mailbox?to=${encodeURIComponent(email)}`);
  expect(mailboxRes.ok()).toBe(true);
  const letters = (await mailboxRes.json()) as { text: string }[];
  expect(letters.length).toBeGreaterThan(0);
  const codeMatch = letters.at(-1)?.text.match(/\b(\d{6})\b/);
  expect(codeMatch?.[1]).toBeTruthy();
  await page.getByRole("textbox", { name: "Verification code", exact: true }).fill(codeMatch![1]);
  await page.getByRole("button", { name: "Verify and continue", exact: true }).click();
}

test.describe.serial("stranger onboarding", () => {
  test("signup: a stranger lands on an empty host, creates a workspace with CRM, invites two colleagues by email and link, and both see CRM under ten minutes", async ({ browser, page }) => {
    test.setTimeout(240_000);
    const startedAt = Date.now();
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

    const context1 = await browser.newContext();
    const context2 = await browser.newContext();
    try {
      await page.goto("/");
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      await page.goto(`/signup?library=${encodeURIComponent(catalogUrl)}`);

      await verifyByMailbox(page, "founder@chenxing.test");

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

      await page.goto("/admin/members");
      await expect(page.getByRole("heading", { level: 1, name: "Members", exact: true })).toBeVisible();

      await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
      const inviteDialog = page.getByRole("dialog", { name: "Invite colleague" });
      await inviteDialog.getByRole("textbox", { name: /^Customer account/ }).fill("revoked@chenxing.test");
      await inviteDialog.getByRole("button", { name: "Invite", exact: true }).click();
      await expect(inviteDialog).toBeHidden({ timeout: 30_000 });
      await page.getByRole("row").filter({ hasText: "revoked" }).click();
      await page.getByRole("button", { name: "Revoke invitation", exact: true }).click();
      await expect(page.getByRole("button", { name: "Revoke invitation", exact: true })).toHaveCount(0);

      await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
      await expect(inviteDialog).toBeVisible();
      await inviteDialog.getByRole("textbox", { name: /^Customer account/ }).fill("colleague1@chenxing.test");
      await inviteDialog.getByRole("button", { name: "Invite", exact: true }).click();
      await expect(inviteDialog).toBeHidden({ timeout: 30_000 });

      await expect.poll(async () => {
        const res = await page.request.get("/v1/dev/mailbox?to=colleague1%40chenxing.test");
        if (!res.ok()) return 0;
        return ((await res.json()) as { text: string }[]).length;
      }).toBeGreaterThan(0);

      await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
      await expect(inviteDialog).toBeVisible();
      await inviteDialog.getByRole("radio", { name: "Invite link", exact: true }).click();
      await inviteDialog.getByRole("textbox", { name: /^Link note/ }).fill("Temporary link");
      await inviteDialog.getByRole("button", { name: "Create invite link", exact: true }).click();
      const linkUrlBox = inviteDialog.getByRole("textbox", { name: "Invite link URL", exact: true });
      await expect(linkUrlBox).toHaveValue(/\/signup\?invite=inv_/);
      const revokedUrl = await linkUrlBox.inputValue();
      await inviteDialog.getByRole("button", { name: "Revoke link", exact: true }).first().click();

      await inviteDialog.getByRole("textbox", { name: /^Link note/ }).fill("Sales colleagues");
      await inviteDialog.getByRole("button", { name: "Create invite link", exact: true }).click();
      await expect(linkUrlBox).not.toHaveValue(revokedUrl);
      const activeInviteUrl = await linkUrlBox.inputValue();
      expect(activeInviteUrl).toContain("/signup?invite=inv_");
      await inviteDialog.getByRole("button", { name: "Close", exact: true }).first().click();

      const colleague1 = await context1.newPage();
      await colleague1.goto("/signup");
      await verifyByMailbox(colleague1, "colleague1@chenxing.test");
      await colleague1.getByRole("button", { name: "Accept invitation to 晨星科技", exact: true }).click();
      await expect(colleague1.getByRole("link", { name: "CRM", exact: true }).first()).toBeVisible({ timeout: 30_000 });
      await colleague1.getByRole("link", { name: "CRM", exact: true }).first().click();
      await expect(colleague1.getByRole("navigation", { name: "Primary navigation" }).getByRole("link", { name: "Deals", exact: true })).toBeVisible();

      const colleague2 = await context2.newPage();
      await colleague2.goto(revokedUrl);
      await expect(colleague2.getByText("The invitation is not available.")).toBeVisible();

      await colleague2.goto(activeInviteUrl);
      await expect(colleague2.getByText(/晨星科技/)).toBeVisible();
      await verifyByMailbox(colleague2, "colleague2@chenxing.test");
      await colleague2.getByRole("button", { name: "Accept invitation to 晨星科技", exact: true }).click();
      await expect(colleague2.getByRole("link", { name: "CRM", exact: true }).first()).toBeVisible({ timeout: 30_000 });
      await colleague2.getByRole("link", { name: "CRM", exact: true }).first().click();
      await expect(colleague2.getByRole("navigation", { name: "Primary navigation" }).getByRole("link", { name: "Deals", exact: true })).toBeVisible();

      const elapsedMs = Date.now() - startedAt;
      console.log(`[signup-elapsed-ms] ${elapsedMs}`);
      expect(elapsedMs).toBeLessThan(10 * 60 * 1000);
    } finally {
      await context1.close();
      await context2.close();
      server.close();
    }
  });
});
