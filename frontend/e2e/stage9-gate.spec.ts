import { expect, test } from "@playwright/test";
import { coreSuite } from "../../scripts/package-fixtures.mjs";
import { input, installPackageDirect } from "./package-inputs";
import { hostJSON } from "./package-release";
import { createBlankWorkspace, verifyByMailbox } from "./saas";
import { submit } from "./support";

test("Stage 9: a new workspace opens with the complete official core suite", async ({ page }) => {
  test.setTimeout(600_000);
  const started = performance.now();
  const workspace = "haiyue";
  await page.goto("/signup");
  await verifyByMailbox(page, "founder@haiyue.test");
  await createBlankWorkspace(page, "海岳精工", workspace);
  const actor = await hostJSON<{ tenantId: string; principalId: string }>(page, "/v1/me");
  expect(actor.tenantId).toBe(workspace);

  for (const name of coreSuite) {
    const { id, version } = input(name);
    await test.step(`Install ${id}@${version}`, async () => {
      const installStarted = performance.now();
      await installPackageDirect(page, name);
      console.log(`Installed ${id}@${version} in ${((performance.now() - installStarted) / 1000).toFixed(1)}s`);
    });
  }

  const roles = [
    ["crm", "salesmanager"],
    ["sales", "manager"],
    ["purchasing", "manager"],
    ["inventory", "keeper"],
    ["quality", "manager"],
    ["manufacturing", "manager"],
    ["accounting", "manager"],
    ["hr", "hradmin"],
    ["assets", "custodian"],
    ["projects", "manager"],
    ["helpdesk", "supervisor"],
  ];
  for (const [app, role] of roles) {
    await submit(page, "platform.member.grant", "platform.member", actor.principalId, { app, role });
  }

  await page.goto("/delivery/installations");
  await expect(page.getByRole("heading", { level: 1, name: "Installations", exact: true })).toBeVisible();
  for (const title of ["CRM", "Sales", "Purchasing", "Inventory", "Quality management", "Manufacturing", "Accounting", "HR", "Assets", "Projects", "Helpdesk"]) {
    await expect(page.getByRole("link", { name: title, exact: true }).first()).toBeVisible();
  }
  console.log(`Stage 9 workspace with ${coreSuite.length} ready packages in ${((performance.now() - started) / 1000).toFixed(1)}s`);
});
