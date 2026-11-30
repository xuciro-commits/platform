import { expect, test } from "@playwright/test";
import { input } from "./package-inputs";
import { createWorkspace, serveCatalog, sha, verifyByMailbox } from "./saas";

test.describe.serial("stranger onboarding", () => {
  test("signup: a stranger lands on an empty host, creates a workspace with CRM, invites two colleagues by email and link, and both see CRM under ten minutes", async ({ browser, page }) => {
    test.setTimeout(240_000);
    const startedAt = Date.now();
    const crm = input("crm");
    const catalog = await serveCatalog("Official packages", [
      { id: "assets", title: "Assets", kind: "application", stage: "test", industries: ["general"], capabilities: ["accounting"] },
      { id: "crm", title: "CRM", kind: "application", stage: "preview", industries: ["general"], capabilities: ["sales"] },
      { id: "geo", title: "Places", kind: "master-data", stage: "preview", industries: ["general"], capabilities: ["operations"] },
      { id: "party", title: "Business partners", kind: "master-data", stage: "preview", industries: ["general"], capabilities: ["sales"] },
      { id: "projects", title: "Projects", kind: "application", stage: "preview", industries: ["professional-services"], capabilities: ["projects"] },
    ]);
    const catalogUrl = catalog.url;

    const context1 = await browser.newContext();
    const context2 = await browser.newContext();
    try {
      await page.goto("/");
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      await page.goto(`/signup?library=${encodeURIComponent(catalogUrl)}`);

      await verifyByMailbox(page, "founder@chenxing.test");

      await createWorkspace(page, "晨星科技", "chenxing", new RegExp(`^CRM · ${crm.version}`), sha(crm.bytes));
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
      catalog.close();
    }
  });
});
