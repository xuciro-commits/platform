import { type Page, expect, test } from "@playwright/test";
import type { Api } from "../src/host";
import { signIn, open, property, metadata, edit, expectRevision, searchDropdown, submit } from "./support";

test.describe.serial("opportunities and records", () => {
test("records: open a list, open a record, change a field in place", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Opportunities" })).toBeVisible();
  const retrofit = page.getByRole("row", { name: /冲压线改造/ });
  await expect(retrofit.getByText("Negotiation", { exact: true })).toBeVisible();
  await expect(retrofit.getByRole("cell", { name: /王丹/ }).getByText("王丹", { exact: true })).toBeVisible();
  await expect(retrofit.getByText("184,000", { exact: true })).toBeVisible();
  await expect(retrofit.getByLabel("Negotiation")).toBeVisible();
  await expect(retrofit.getByRole("img", { name: "Yes" })).toBeVisible();
  await expect(retrofit.getByText("$1,250.00 USD", { exact: true })).toBeVisible();

  await page.getByRole("link", { name: "冲压线改造" }).click();
  await expect(property(page, "Stage")).toContainText("Negotiation");
  await expect(page.getByRole("heading", { level: 1, name: "冲压线改造" })).toBeVisible();

  await expect(page.getByRole("heading", { level: 3, name: "Commercial" })).toBeVisible();
  await expect(page.getByRole("heading", { level: 3, name: "Follow-up" })).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Loss reason" })).toHaveCount(0);
  await expect(page.getByRole("switch", { name: "Budget approved" })).toBeChecked();
  await expect(property(page, "Proposed deposit")).toContainText("1,250.00");
  await expect(property(page, "Owner")).toContainText("王丹");

  await expect(property(page, "Next step")).toHaveText("发送修订后的条款");
  await edit(page, "Next step");
  const next = page.getByRole("textbox", { name: "Next step" });
  await next.fill("Call the plant manager");
  await next.press("Enter");
  await expectRevision(page, 2);

  await page.reload();
  await expect(property(page, "Next step")).toHaveText("Call the plant manager");

  await edit(page, "Owner");
  await searchDropdown(page, page, "Owner", "韩奥");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    page.getByRole("option", { name: /韩奥/ }).click(),
  ]);
  await expectRevision(page, 3);
  await page.reload();
  await expect(property(page, "Owner")).toContainText("韩奥");
});


test("cells: a list cell edits in place with the input its type asks for", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  const row = page.getByRole("row", { name: /会员数据集成/ });
  await row.getByText("Lost", { exact: true }).click();
  await expect(page.getByRole("dialog", { name: "Details" })).toHaveCount(0);
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    page.getByRole("option", { name: "Qualifying", exact: true }).click(),
  ]);
  await expect(row.getByText("Qualifying", { exact: true })).toBeVisible();
  await page.reload();
  const saved = page.getByRole("row", { name: /会员数据集成/ });
  await expect(saved.getByText("Qualifying", { exact: true })).toBeVisible();
  await saved.getByText("Qualifying", { exact: true }).click();
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    page.getByRole("option", { name: "Lost", exact: true }).click(),
  ]);
  await expect(saved.getByText("Lost", { exact: true })).toBeVisible();
});


test("sections: a field shows only when its condition holds", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "车队追踪上线" }).click();
  const reason = property(page, "Loss reason").or(page.getByRole("textbox", { name: "Loss reason" }));
  await expect(reason).toHaveCount(0);

  await edit(page, "Stage");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    page.getByRole("option", { name: "Lost", exact: true }).click(),
  ]);
  await expect(reason.first()).toBeVisible();
  await expect(property(page, "Stage")).toHaveText("Lost");

  await edit(page, "Stage");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    page.getByRole("option", { name: "Proposal", exact: true }).click(),
  ]);
  await expect(reason).toHaveCount(0);
});


test("submit: an answer lost on the way is retried and accepted once", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "仓库扫码枪" }).click();
  await expectRevision(page, 1);

  let dropped = false;
  await page.route("**/v1/submissions", async (route) => {
    if (dropped) return route.continue();
    dropped = true;
    await route.fetch();
    await route.abort("connectionreset");
  });
  await edit(page, "Next step");
  const next = page.getByRole("textbox", { name: "Next step" });
  await next.fill("Book the site visit");
  await next.press("Enter");
  await expectRevision(page, 2);
  expect(dropped).toBe(true);

  await page.unrouteAll({ behavior: "ignoreErrors" });
  await page.reload();
  await expect(property(page, "Next step")).toHaveText("Book the site visit");
  await expectRevision(page, 2);
});


test("actions: archive from the record menu, then undo from the notice", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "标签打印线" }).click();

  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: /^Archive/ }).click();
  await expect(page.getByRole("alertdialog")).toHaveCount(0);
  const undo = page.getByRole("button", { name: "Undo" });
  await expect(undo).toBeVisible();
  await expect(page.getByText("Archived", { exact: true })).toBeVisible();
  await undo.click();
  await expect(page.getByText("Archived", { exact: true })).toHaveCount(0);

  await page.getByRole("link", { name: "Opportunities" }).click();
  await expect(page.getByRole("link", { name: "标签打印线" })).toBeVisible();
});


test("conflict: the second writer sees both values and chooses", async ({ browser }) => {
  const pages = await Promise.all([browser.newPage(), browser.newPage()]);
  for (const page of pages) {
    await signIn(page);
    await open(page, "Ontology", "Objects");
    await page.getByRole("link", { name: "Opportunities" }).click();
    await page.getByRole("link", { name: "门店补货试点" }).click();
    await expect(property(page, "Next step")).toHaveText("商定试点门店");
  }
  const [first, second] = pages;

  await edit(first, "Next step");
  await first.getByRole("textbox", { name: "Next step" }).fill("Pilot in four stores");
  await first.getByRole("textbox", { name: "Next step" }).press("Enter");
  await expectRevision(first, 2);

  await edit(second, "Owner");
  await searchDropdown(second, second, "Owner", "韩奥");
  await second.getByRole("option", { name: /韩奥/ }).click();
  await expectRevision(second, 3);
  await expect(second.getByRole("dialog")).toHaveCount(0);

  await edit(second, "Next step");
  await second.getByRole("textbox", { name: "Next step" }).fill("Pilot in two stores");
  await edit(first, "Next step");
  await first.getByRole("textbox", { name: "Next step" }).fill("Pilot in six stores");
  await first.getByRole("textbox", { name: "Next step" }).press("Enter");
  await expectRevision(first, 4);
  await expect(second.getByText("This record has new changes", { exact: true })).toBeVisible();
  await expect(second.getByRole("textbox", { name: "Next step" })).toHaveValue("Pilot in two stores");
  await second.getByRole("textbox", { name: "Next step" }).press("Enter");
  const choice = second.getByRole("dialog");
  await expect(choice).toContainText("Pilot in six stores");
  await expect(choice).toContainText("Pilot in two stores");
  await choice.getByRole("button", { name: "Use mine" }).click();
  await expectRevision(second, 5);

  await expect(property(first, "Next step")).toHaveText("Pilot in two stores");
  await Promise.all(pages.map((page) => page.close()));
});


test("leave: a typed value is kept when the user walks away without Enter", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "熔炉监测" }).click();
  await edit(page, "Next step");
  await page.getByRole("textbox", { name: "Next step" }).fill("Book the site walk");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    page.getByRole("link", { name: "Opportunities" }).click(),
  ]);
  await expect(page.getByRole("heading", { level: 1, name: "Opportunities" })).toBeVisible();
  await page.reload();
  await page.getByRole("link", { name: "熔炉监测" }).click();
  await expect(property(page, "Next step")).toHaveText("Book the site walk");
});


test("shape: every record page has the same header, tabs and rail", async ({ page }) => {
  await signIn(page);
  const visit = async (app: string, entry: string, list: string | null, record: string) => {
    await open(page, app, entry);
    if (list) await page.getByRole("link", { name: list }).click();
    await page.getByRole("link", { name: record, exact: true }).click();
    await expect(page.getByRole("heading", { level: 1, name: record })).toBeVisible();
    await expect(page.getByRole("link", { name: "Details", exact: true })).toBeVisible();
    await expect(page.getByRole("link", { name: "Activity", exact: true })).toBeVisible();
    await expect(page.getByRole("complementary").getByRole("heading", { level: 3, name: "Record" })).toBeVisible();
  };
  await visit("Ontology", "Objects", "Opportunities", "冲压线改造");
  await page.route("**/v1/records/sales.opportunity/OPP-001/sections/history", async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 500));
    await route.continue();
  });
  await page.getByRole("link", { name: "Activity" }).click();
  await expect(page).toHaveURL(/\/activity(?:\?|$)/);
  const earlier = page.getByRole("button", { name: "2 earlier changes", exact: true });
  await expect(earlier).toBeVisible();
  await earlier.click();
  await expect(page.getByRole("listitem", { name: "Subject: 冲压线改造" })).toBeVisible();
  await visit("Ontology", "Objects", "Customers", "北风工具");
  await visit("Ontology", "Object types", null, "Opportunity");
});


test("batch: retries a stale row without submitting a successful row again", async ({ page, context }) => {
  await page.route("**/v1/changes", (route) => route.abort());
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  for (const name of ["支持合同续约", "季节性备货计划"]) {
    await page.getByRole("row", { name: new RegExp(name) }).getByRole("checkbox").check();
  }
  const editing = await context.newPage();
  const href = await page.getByRole("link", { name: "季节性备货计划" }).getAttribute("href");
  await signIn(editing);
  await editing.goto(href!);
  await edit(editing, "Next step");
  const next = editing.getByRole("textbox", { name: "Next step" });
  await next.fill("Check seasonal targets");
  await next.press("Enter");
  await expectRevision(editing, 2);
  await editing.close();

  const archived: string[] = [];
  page.on("request", (request) => {
    const body = request.url().endsWith("/v1/submissions") && request.postDataJSON();
    if (body && body.schema.name === "sales.opportunity.archive") archived.push(body.target.id);
  });
  await page.getByRole("button", { name: "Archive opportunity", exact: true }).click();
  await expect(page.getByText("支持合同续约: Done", { exact: true })).toBeVisible();
  await expect(page.getByText(/季节性备货计划:.*changed/)).toBeVisible();
  expect(archived).toHaveLength(2);
  const failed = decodeURIComponent(new URL(href!, "http://local").pathname.split("/").at(-1)!);
  expect(archived).toContain(failed);
  await page.getByRole("button", { name: "Retry failed rows", exact: true }).click();
  await expect(page.getByText("季节性备货计划: Done", { exact: true })).toBeVisible();
  expect(archived).toHaveLength(3);
  expect(archived[2]).toBe(failed);
});


test("leave: a refused inline edit asks whether to stay or discard", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "车队追踪上线" }).click();
  await edit(page, "Subject");
  const subject = page.getByRole("textbox", { name: "Subject" });
  await subject.fill("");
  const refused = page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.status() >= 400);
  await page.getByRole("link", { name: "Opportunities" }).click();
  await refused;
  const confirm = page.getByRole("alertdialog");
  await expect(confirm).toBeVisible();
  await confirm.getByRole("button", { name: "Stay", exact: true }).click();
  await expect(subject).toHaveValue("");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await confirm.getByRole("button", { name: "Discard", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Opportunities" })).toBeVisible();
  await page.getByRole("link", { name: "车队追踪上线" }).click();
  await expect(property(page, "Subject")).toHaveText("车队追踪上线");
  await page.getByRole("link", { name: "Activity", exact: true }).click();
  await expect(page.getByText("Refused", { exact: true }).first()).toBeVisible();
});


test("reference: click to edit with full-catalog dropdown search, hover card expand to dialog and collapse", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "冲压线改造" }).click();
  await property(page, "Customer").click();
  await expect(page.getByRole("dialog", { name: "北风工具" })).toHaveCount(0);
  await searchDropdown(page, page, "Customer", "哈特");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    page.getByRole("option", { name: /哈特曼/ }).click(),
  ]);
  await expect(property(page, "Customer").getByText("哈特曼制造", { exact: true })).toBeVisible();
  await page.reload();
  const customerField = property(page, "Customer");
  const customer = customerField.getByText("哈特曼制造", { exact: true });
  await expect(customer).toBeVisible();
  await customer.hover();
  await expect(customerField.getByRole("heading", { name: "哈特曼制造", exact: true })).toBeVisible();
  await customerField.getByRole("button", { name: "Expand details", exact: true }).click();
  const expanded = page.getByRole("dialog", { name: "哈特曼制造" });
  await expect(expanded.getByRole("heading", { level: 2, name: "哈特曼制造", exact: true })).toBeVisible();
  await expanded.getByRole("button", { name: "Collapse details", exact: true }).click();
  await expect(expanded).toBeHidden();
  await expect(customerField.getByRole("button", { name: "Expand details", exact: true })).toBeVisible();
  await customerField.getByRole("button", { name: "Expand details", exact: true }).click();
  await expect(expanded).toBeVisible();
  await expanded.getByRole("link", { name: "Open full page", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "哈特曼制造", exact: true })).toBeVisible();
});


test("lines: add and edit a child row from its parent record", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "冲压线改造" }).click();
  await page.getByRole("button", { name: "Add a row" }).click();
  const table = page.getByRole("table", { name: "Opportunity lines" });
  await table.getByRole("textbox", { name: "Product" }).fill("Press 200t");
  await table.getByRole("textbox", { name: "Product" }).press("Tab");
  await table.getByRole("spinbutton", { name: "Quantity" }).fill("2");
  await table.getByRole("spinbutton", { name: "Quantity" }).press("Tab");
  await table.getByRole("spinbutton", { name: "Unit price" }).fill("1000");
  await Promise.all([
    page.waitForResponse((response) => response.url().includes("/v1/import/") && !response.url().includes("preview=true") && response.ok()),
    table.getByRole("spinbutton", { name: "Unit price" }).press("Meta+Enter"),
  ]);
  await expect(property(table, "Product")).toHaveText("Press 200t");
  await page.reload();
  await expect(property(table, "Quantity")).toHaveText("2");
  await expect(table.getByRole("row", { name: /Totals/ })).toContainText("1,000");
  await edit(table, "Quantity");
  const quantity = table.getByRole("spinbutton", { name: "Quantity" });
  await quantity.fill("3");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    quantity.press("Enter"),
  ]);
  await expect(table.getByRole("row", { name: /Totals/ })).toContainText("3");
  await page.reload();
  await expect(property(table, "Quantity")).toHaveText("3");
  await table.getByRole("button", { name: "Archive row" }).click();
  await expect(property(table, "Product")).toHaveCount(0);
});


test("lines: paste 50 rows with two errors, fix and submit by keyboard", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "冲压线改造" }).click();
  const add = page.getByRole("button", { name: "Add a row" });
  await add.focus();
  const lines = Array.from({ length: 50 }, (_, index) => {
    const num = index + 1;
    const qty = num === 10 ? "badqty" : "2";
    const price = num === 35 ? "badprice" : "100";
    return `Item ${String(num).padStart(2, "0")}\t${qty}\t${price}`;
  }).join("\n") + "\n";
  await add.evaluate((element, text) => {
    const dt = new DataTransfer();
    dt.setData("text/plain", text);
    element.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  }, lines);
  const table = page.getByRole("table", { name: "Opportunity lines" });
  await expect(table.getByRole("row")).toHaveCount(51);
  await Promise.all([
    page.waitForResponse((response) => response.url().includes("/v1/import/") && response.url().includes("preview=true") && response.ok()),
    page.keyboard.press("Meta+Enter"),
  ]);
  await expect(page.getByText("2 cells need fixing")).toBeVisible();
  const badInputs = table.locator("[aria-invalid=\"true\"]");
  await expect(badInputs).toHaveCount(2);
  await page.keyboard.type("2");
  await Promise.all([
    page.waitForResponse((response) => response.url().includes("/v1/import/") && response.url().includes("preview=true") && response.ok()),
    page.keyboard.press("Meta+Enter"),
  ]);
  await expect(page.getByText("1 cells need fixing")).toBeVisible();
  await expect(badInputs).toHaveCount(1);
  await page.keyboard.type("100");
  await Promise.all([
    page.waitForResponse((response) => response.url().includes("/v1/import/") && !response.url().includes("preview=true") && response.ok()),
    page.keyboard.press("Meta+Enter"),
  ]);
  await expect(table.getByRole("row", { name: /Totals/ })).toContainText("100");
  await page.reload();
  await expect(table.getByRole("row")).toHaveCount(52);
  await expect(table.getByRole("row", { name: /Totals/ })).toContainText("100");
});


test("activity: a comment and an inline change appear in one timeline", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "仓库扫码枪" }).click();
  await edit(page, "Next step");
  const next = page.getByRole("textbox", { name: "Next step" });
  const before = await next.inputValue();
  await next.fill("Confirm scanner quantities");
  await next.press("Enter");
  await page.getByRole("link", { name: "Activity", exact: true }).click();
  await page.getByRole("textbox", { name: "Write a comment" }).fill("I asked the warehouse lead.");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    page.getByRole("button", { name: "Post comment" }).click(),
  ]);
  await expect(page.getByRole("textbox", { name: "Write a comment" })).toHaveValue("");
  const comment = page.getByText("I asked the warehouse lead.", { exact: true });
  const change = page.getByRole("listitem", { name: `Next step: ${before} → Confirm scanner quantities`, exact: true });
  await expect(comment).toBeVisible();
  await expect(change).toBeVisible();
  expect((await comment.boundingBox())!.y).toBeLessThan((await change.boundingBox())!.y);
  const following = page.getByRole("switch", { name: "Follow" });
  await expect(following).toBeChecked();
  await following.click();
  await expect(following).not.toBeChecked();

  const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
  const mcpHeaders = { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant, "content-type": "application/json" };
  const initResp = await page.request.post("/mcp", {
    headers: mcpHeaders,
    data: { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-06-18", clientInfo: { name: "claude-code", version: "2.1.311" } } },
  });
  expect(initResp.ok()).toBeTruthy();
  const mcpSession = initResp.headers()["mcp-session-id"];
  const callResp = await page.request.post("/mcp", {
    headers: { ...mcpHeaders, "Mcp-Session-Id": mcpSession },
    data: {
      jsonrpc: "2.0",
      id: 2,
      method: "tools/call",
      params: {
        name: "sales_opportunity_edit",
        arguments: { target: "OPP-004", payload: { next: "AI verified delivery schedule" } },
        _meta: {
          model: "claude-sonnet-4-6",
          event: "evt-scan-7",
          run: "turn-12",
          usage: { input: 1240, output: 185, cached: 600, cost: 0.0065 },
        },
      },
    },
  });
  expect(callResp.ok()).toBeTruthy();
  expect(((await callResp.json()) as { result?: { isError?: boolean } }).result?.isError).toBe(false);

  await page.reload();
  await page.getByRole("link", { name: "Activity", exact: true }).click();
  await expect(page.getByRole("listitem", { name: "Next step: Confirm scanner quantities → AI verified delivery schedule", exact: true })).toBeVisible();
  await expect(page.getByRole("main").last().getByText("AI", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Provenance", exact: true }).click();
  await expect(page.getByText(/claude-code.*2\.1\.311/)).toBeVisible();
  await expect(page.getByText("sales_opportunity_edit", { exact: true })).toBeVisible();
  await expect(page.getByText("claude-sonnet-4-6", { exact: true })).toBeVisible();
  await expect(page.getByText("evt-scan-7", { exact: true })).toBeVisible();
  await expect(page.getByText("turn-12", { exact: true })).toBeVisible();
  await expect(page.getByText(/1,240.*185/)).toBeVisible();
});


test("links and files: navigate to related records and attach a downloadable file", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Customers" }).click();
  await page.getByRole("link", { name: "北风工具" }).click();
  await page.getByRole("link", { name: "Links", exact: true }).click();
  await expect(page).toHaveURL(/\/links(?:\?|$)/);
  await expect(page.getByRole("link", { name: "备件框架协议" })).toBeVisible();
  await page.getByRole("link", { name: "View all", exact: true }).click();
  await expect(page).toHaveURL(/sales.opportunity\?domain=/);
  await expect(page.getByRole("link", { name: "备件框架协议" })).toBeVisible();
  await expect(page.getByRole("link", { name: "仓库扫码枪" })).toHaveCount(0);
  await page.getByRole("link", { name: "备件框架协议" }).click();
  await page.getByRole("navigation", { name: "Tabs" }).getByRole("link", { name: "Files", exact: true }).click();
  await expect(page).toHaveURL(/\/files(?:\?|$)/);
  await page.locator('input[type="file"]').setInputFiles({
    name: "schedule.txt", mimeType: "text/plain", buffer: Buffer.from("Lead time: 6 weeks"),
  });
  await expect(page.getByText("schedule.txt", { exact: true })).toBeVisible();
  const started = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download", exact: true }).click();
  const download = await started;
  expect(download.suggestedFilename()).toBe("schedule.txt");
  expect(await download.failure()).toBeNull();
  await page.getByRole("button", { name: "Preview", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "schedule.txt" }).getByText("Lead time: 6 weeks")).toBeVisible();
  await page.keyboard.press("Escape");
  const pdf = "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n";
  await page.locator('input[type="file"]').setInputFiles({ name: "brief.pdf", mimeType: "application/pdf", buffer: Buffer.from(pdf) });
  await page.getByRole("listitem").filter({ hasText: "brief.pdf" }).getByRole("button", { name: "Preview", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "brief.pdf" }).getByRole("document", { name: "brief.pdf" }).locator("canvas")).toHaveCount(1);
  await page.keyboard.press("Escape");
});


test("keyboard: create and edit an opportunity without using a pointer", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  const tabTo = async (target: ReturnType<Page["getByRole"]>) => {
    await expect(target).toBeVisible();
    for (let index = 0; index < 60 && !await target.evaluate((element) => document.activeElement === element); index++) {
      await page.keyboard.press("Tab");
    }
    await expect(target).toBeFocused();
  };
  await tabTo(page.getByRole("button", { name: "New", exact: true }));
  await page.keyboard.press("Enter");
  const form = page.getByRole("dialog");
  await tabTo(form.getByRole("textbox", { name: "Subject" }));
  await page.keyboard.insertText("Keyboard renewal");
  await tabTo(form.getByRole("button", { name: "Create", exact: true }));
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { level: 1, name: "Keyboard renewal" })).toBeVisible();
  await tabTo(page.getByRole("button", { name: "Edit Customer", exact: true }));
  await page.keyboard.press("Enter");
  await expect(page.getByRole("textbox", { name: "Search options" })).toBeFocused();
  await page.keyboard.insertText("北风");
  await expect(page.getByRole("option", { name: /北风工具/ })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(property(page, "Customer").getByText("北风工具", { exact: true })).toBeVisible();
  await tabTo(page.getByRole("button", { name: "Edit Next step", exact: true }));
  await page.keyboard.press("Enter");
  await expect(page.getByRole("textbox", { name: "Next step" })).toBeFocused();
  await page.keyboard.insertText("Confirm renewal scope");
  await page.keyboard.press("Enter");
  await expectRevision(page, 3);
  await tabTo(page.getByRole("link", { name: "Details", exact: true }));
  await page.keyboard.press("?");
  const keys = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await expect(keys).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(keys).toBeHidden();
  await page.reload();
  await expect(property(page, "Next step")).toHaveText("Confirm renewal scope");
});


test("views: filters, order and visible columns survive refresh and return", async ({ page }) => {
  const recordRequests: URLSearchParams[] = [];
  page.on("request", (request) => {
    const url = new URL(request.url());
    if (url.pathname === "/v1/records/sales.opportunity" && url.searchParams.has("actions")) recordRequests.push(url.searchParams);
  });
  await signIn(page);
  await page.goto("/ontology/objects/sales.opportunity");
  await expect(page.getByRole("heading", { level: 1, name: "Opportunities" })).toBeVisible();
  await expect(page.getByRole("group", { name: "Filter", exact: true }).getByText(/^\d+$/, { exact: true })).toBeVisible();
  expect(recordRequests.at(-1)?.get("limit")).toBe("100");
  expect(recordRequests.at(-1)?.get("actions")).toBe("1");

  await page.getByRole("radio", { name: "Board" }).click();
  await expect(page).toHaveURL(/view=/);
  await page.getByRole("radio", { name: "Table" }).click();
  await page.getByRole("button", { name: "View options", exact: true }).click();
  await page.getByRole("button", { name: "Remove Next step", exact: true }).click();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("columnheader", { name: "Next step", exact: true })).toHaveCount(0);

  const at = new URL(page.url());
  const view = JSON.parse(at.searchParams.get("view")!);
  view.filters = [{ field: "stage", operator: "is", value: { type: "enum", value: "Proposal" } }];
  view.sort = [{ sortKey: "amount", direction: "descending" }];
  view.search = "";
  at.searchParams.set("view", JSON.stringify(view));
  await page.goto(at.toString());
  await page.reload();
  await expect.poll(() => recordRequests.at(-1)?.get("domain")).toContain("proposal");
  expect(recordRequests.at(-1)?.get("sort")).toBe("-amount");
  const rows = page.getByRole("table").locator("tbody tr").filter({ has: page.getByRole("link") });
  await expect(rows.first()).toContainText("机器人工作站集成");
  await page.getByRole("link", { name: "机器人工作站集成" }).click();
  await page.getByRole("link", { name: "Opportunities", exact: true }).click();
  await expect(page).toHaveURL(/view=/);
  await expect(rows.first()).toContainText("机器人工作站集成");
  await expect(page.getByRole("columnheader", { name: "Next step", exact: true })).toHaveCount(0);
});


test("list: metadata controls default columns, layout and empty states", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Object types");
  await page.getByRole("button", { name: "Manage definitions" }).click();
  const apiName = page.getByRole("columnheader", { name: "API name", exact: true });
  await expect(apiName).toBeVisible();
  await expect(page.getByRole("columnheader", { name: "Plural", exact: true })).toHaveCount(0);
  await apiName.getByRole("button").click();
  await expect(apiName).toHaveAttribute("aria-sort", "ascending");
  await page.getByRole("button", { name: "View options", exact: true }).click();
  await expect(page.getByRole("button", { name: "Add Plural", exact: true })).toBeVisible();
  await page.keyboard.press("Escape");

  const search = page.getByRole("textbox", { name: "Search this list" });
  await search.fill("No object matches this phrase");
  await search.press("Enter");
  await expect(page.getByRole("heading", { name: "No matches", exact: true })).toBeVisible();
  await page.getByRole("main", { name: "Object types", exact: true }).getByRole("button", { name: "Clear all", exact: true }).click();
  await expect(apiName).toBeVisible();

  await page.route("**/v1/records/build.object?*", (route) => route.fulfill({ json: { records: [], total: 0 } }));
  await page.reload();
  await expect(page.getByRole("heading", { name: "Nothing here yet", exact: true })).toBeVisible();
  await expect(page.getByRole("main", { name: "Object types", exact: true }).getByRole("button", { name: "New", exact: true })).toBeVisible();
  await page.unroute("**/v1/records/build.object?*");

  await page.goto("/ontology/objects/sales.opportunity");
  await page.getByRole("radio", { name: "Board" }).click();
  await expect(page.getByRole("region", { name: "Proposal", exact: true })).toBeVisible();
  await expect(page.getByText(/Amount · Total ·/).first()).toBeVisible();
  await page.getByRole("radio", { name: "Table" }).click();

  await open(page, "Operations", "Logs");
  await expect(page.getByRole("table")).toBeVisible();
  await expect(page.getByRole("radio", { name: "Board" })).toHaveCount(0);
  await expect(page.getByRole("table").getByRole("checkbox")).toHaveCount(0);
});


test("views: ten thousand rows stay windowed and load at the scroll edge", { tag: "@performance" }, async ({ page }) => {
  const offsets: number[] = [];
  await page.route("**/v1/records/sales.opportunity?*", async (route) => {
    const url = new URL(route.request().url());
    const offset = Number(url.searchParams.get("offset") ?? 0);
    const limit = Number(url.searchParams.get("limit") ?? 100);
    offsets.push(offset);
    const records = Array.from({ length: limit }, (_, index) => {
      const ordinal = offset + index + 1;
      return {
        id: `GEN-${String(ordinal).padStart(4, "0")}`,
        revision: 1,
        subject: `Generated opportunity ${String(ordinal).padStart(4, "0")}`,
        stage: "proposal",
        customer: null,
        amount: ordinal,
        budgetapproved: false,
        deposit: null,
        next: "",
        closing: "2027-01-01",
        changed: { at: "2026-11-18T00:00:00Z" },
      };
    });
    await route.fulfill({ json: { records, total: 10000, actions: {}, refs: {}, formats: {} } });
  });
  await signIn(page);
  await page.goto("/ontology/objects/sales.opportunity");
  const resultCount = page;
  await expect(resultCount.getByText("10000", { exact: true })).toBeVisible();
  const table = page.getByRole("table");
  const scroller = page.getByRole("region", { name: "Records" });
  await expect(scroller).toBeVisible();
  expect(await table.locator("tbody tr").count()).toBeLessThan(100);

  await scroller.evaluate((element) => element.scrollTo({ top: element.scrollHeight }));
  await expect.poll(() => offsets.includes(100)).toBe(true);
  await scroller.evaluate((element) => element.scrollTo({ top: element.scrollHeight }));
  const secondPage = page.getByRole("link", { name: "Generated opportunity 0199" });
  await expect(secondPage).toBeVisible();
  await secondPage.click();
  await expect(page).toHaveURL(/sales\.opportunity\/GEN-0199/);
  await page.goBack();
  await expect(page.getByRole("link", { name: "Generated opportunity 0199" })).toBeVisible();
  await page.getByRole("radio", { name: "Board" }).click();
  const previousOffset = offsets.at(-1);
  const more = page.getByRole("button", { name: "Load more" }).first();
  await expect(more).toBeVisible();
  await more.click();
  await expect.poll(() => offsets.at(-1)).not.toBe(previousOffset);
  await page.getByRole("radio", { name: "Table" }).click();
});


test("views: save, pin and reopen a filtered view from the sidebar", async ({ page }) => {
  const view = {
    version: 1,
    layout: "table",
    columns: ["subject", "stage", "customer", "amount", "budgetapproved", "deposit", "next", "closing"],
    sort: [],
    filters: [{ field: "stage", operator: "is", value: { type: "enum", value: "Proposal" } }],
    search: "",
    group: "none",
    lanes: "",
  };
  await signIn(page);
  const preference = page.waitForResponse((response) => {
    const url = decodeURIComponent(response.url());
    return url.includes("/v1/records/work.viewpreference") && url.includes("admin-1@sales.opportunity");
  });
  await page.goto(`/ontology/objects/sales.opportunity?view=${encodeURIComponent(JSON.stringify(view))}`);
  expect((await preference).status()).toBe(200);
  await expect(page.getByRole("link", { name: "机器人工作站集成" })).toBeVisible();

  await page.getByRole("button", { name: "Create saved view", exact: true }).click();
  const create = page.getByRole("dialog");
  await expect(create).toContainText("Stage is Proposal");
  await create.getByRole("textbox", { name: "View name" }).fill("My proposals");
  await create.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page).toHaveURL(/saved=/);

  const sidebar = page.getByRole("navigation", { name: "Primary navigation" });
  await expect(sidebar.getByRole("link", { name: "My proposals" })).toBeVisible();
  await page.getByRole("button", { name: "Saved views", exact: true }).click();
  await expect(page.getByRole("button", { name: "My proposals", exact: true })).toHaveAttribute("aria-pressed", "true");
  const search = page.getByRole("textbox", { name: "Search this list" });
  await search.fill("机器人");
  await search.press("Enter");
  await expect(page.getByText("Unsaved view changes")).toBeVisible();
  await page.getByRole("button", { name: "Reset view", exact: true }).click();
  await expect(search).toHaveValue("");
  await expect(page.getByText("Unsaved view changes")).toHaveCount(0);
  await search.fill("机器人");
  await search.press("Enter");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("Unsaved view changes")).toHaveCount(0);
  await page.getByRole("button", { name: "Edit saved view", exact: true }).click();
  const edit = page.getByRole("dialog");
  await edit.getByRole("checkbox", { name: "Pin to the top", exact: true }).check();
  await edit.getByRole("button", { name: "Save", exact: true }).click();
  await expect(edit).toHaveCount(0);
  await page.getByRole("button", { name: "Edit saved view", exact: true }).click();
  await expect(page.getByRole("dialog").getByRole("checkbox", { name: "Pin to the top", exact: true })).toBeChecked();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "All", exact: true }).click();
  await expect(page).not.toHaveURL(/saved=/);

  await sidebar.getByRole("link", { name: "My proposals" }).click();
  await expect(page).toHaveURL(/saved=/);
  await expect(page.getByRole("link", { name: "机器人工作站集成" })).toBeVisible();
  await page.reload();
  await expect(page.getByRole("link", { name: "机器人工作站集成" })).toBeVisible();
});


test("views: a published type opens with its declared default view", async ({ page }) => {
  const requests: URLSearchParams[] = [];
  page.on("request", (request) => {
    const url = new URL(request.url());
    if (url.pathname === "/v1/records/sales.customer") requests.push(url.searchParams);
  });
  await signIn(page);
  await page.goto("/ontology/objects/sales.customer");
  await expect(page.getByRole("columnheader", { name: "Company", exact: true })).toBeVisible();
  await expect(page.getByRole("columnheader", { name: "Region", exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "View options", exact: true }).click();
  await page.getByRole("button", { name: "Grouping", exact: true }).click();
  await expect(page.getByRole("radiogroup", { name: "Primary group", exact: true }).getByRole("radio", { name: "Region", exact: true })).toBeChecked();
  await page.keyboard.press("Escape");
  await expect.poll(() => requests.at(-1)?.get("sort")).toBe("company");
  const rows = page.getByRole("table").locator("tbody tr").filter({ has: page.getByRole("link") });
  await expect(rows.nth(1)).toContainText("子午诊所");
  await expect(rows.filter({ hasText: "桤木医疗器械" })).toHaveCount(1);
  await expect(page.getByRole("row", { name: /^Collapse group Europe/ })).toBeVisible();
  await expect(page.getByRole("row", { name: /^Collapse group North America/ })).toBeVisible();
});


test("files: an attachment field stores a media set item on the record", async ({ page }) => {
  await signIn(page);
  await page.goto("/ontology/objects/sales.opportunity/OPP-001");
  await page.getByRole("button", { name: /^Show empty fields/ }).click();
  await expect(page.getByText("Brief", { exact: true })).toBeVisible();
  await page.locator('input[type="file"]').setInputFiles({
    name: "brief.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("Opportunity brief"),
  });
  await expect(page.getByText("brief.txt", { exact: true })).toBeVisible();
  const readAttachment = () => page.evaluate(async () => {
    const session = JSON.parse(sessionStorage.getItem("platform:session") ?? "{}") as { token: string; tenant: string };
    const response = await fetch("/v1/records/sales.opportunity/OPP-001", {
      headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
    });
    const answer = await response.json() as { values?: { brief?: { mediaSet?: string; item?: string } } };
    return answer.values?.brief;
  });
  await expect.poll(async () => (await readAttachment())?.mediaSet).toMatch(/^MEDIA-/);
  const attachment = await readAttachment();
  expect(attachment?.mediaSet).toMatch(/^MEDIA-/);
  expect(attachment?.item).toMatch(/^[0-9a-f]{64}$/);
  await page.reload();
  await expect(page.getByText("brief.txt", { exact: true })).toBeVisible();
});


test("list: one bar searches and filters, identities are quiet and references open their record", async ({ page }) => {
  await signIn(page);
  await page.goto("/ontology/objects");
  const identity = page.getByRole("cell", { name: "sales.opportunity", exact: true });
  await expect(identity.locator('[data-type="code"]')).toBeVisible();
  await page.goto("/ontology/objects/sales.opportunity");
  const table = page.getByRole("table");
  await expect(table.getByText("北风工具", { exact: true }).first()).toBeVisible();
  const bar = page.getByRole("textbox", { name: "Search this list" });
  await bar.fill("冲压");
  await bar.press("Enter");
  await expect(page).toHaveURL(new RegExp(encodeURIComponent('"search":"冲压"')));
  const found = table.locator("tbody tr").filter({ has: page.getByRole("link") });
  await expect(found).toHaveCount(1);
  const customerCell = found.locator("td").nth(3);
  const name = ((await customerCell.textContent()) ?? "").trim();
  await customerCell.getByText(name, { exact: true }).hover();
  await page.getByRole("group").filter({ has: page.getByRole("heading", { level: 4, name, exact: true }) }).getByRole("button", { name: "Expand details", exact: true }).click();
  const expanded = page.getByRole("dialog", { name });
  await expect(expanded.getByRole("heading", { level: 2, name, exact: true })).toBeVisible();
  await expanded.getByRole("link", { name: "Open full page", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name, exact: true })).toBeVisible();
});


test("files: an attachment waits for its project before offering file selection", async ({ page }) => {
  await signIn(page);
  const requested = Promise.withResolvers<void>();
  const ready = Promise.withResolvers<void>();
  await page.route("**/v1/records/build.app?limit=200", async (route) => {
    requested.resolve();
    await ready.promise;
    await route.continue();
  });
  await page.goto("/ontology/objects/sales.opportunity/OPP-003");
  await page.getByRole("button", { name: /^Show empty fields/ }).click();
  await requested.promise;
  const input = page.locator('input[type="file"]');
  try {
    await expect(page.getByText("Brief", { exact: true })).toBeVisible();
    await expect(input).toHaveCount(0);
  } finally {
    ready.resolve();
  }
  await expect(input).toBeEnabled();
});


test("inbox: work assigned on a record is finished from the inbox", async ({ page }) => {
  await signIn(page);
  await page.goto("/ontology/objects/sales.opportunity/OPP-002");
  await page.getByRole("button", { name: "Assign work", exact: true }).click();
  const assign = page.getByRole("dialog");
  await assign.getByRole("textbox", { name: /^Title/ }).fill("Call the plant manager");
  await assign.getByRole("textbox", { name: "Assignee", exact: true }).fill("admin-1");
  await assign.getByRole("button", { name: "Create", exact: true }).click();
  await expect(assign).toHaveCount(0);

  await page.getByRole("button", { name: "Notifications", exact: true }).click();
  const bellPopover = page.getByRole("dialog", { name: "Notifications" });
  await expect(bellPopover).toBeVisible();
  await bellPopover.getByRole("radio", { name: "To do", exact: true }).click();
  await expect(bellPopover.getByText("Call the plant manager")).toBeVisible();
  await bellPopover.getByRole("button", { name: "Inbox", exact: true }).click();
  await expect(page).toHaveURL(/\/home\/inbox/);
  await page.getByRole("link", { name: /To do/ }).click();
  await page.getByRole("row", { name: /Call the plant manager/ }).click();
  const pane = page.getByRole("complementary", { name: "Item" });
  await expect(pane.getByRole("heading", { name: "Call the plant manager" })).toBeVisible();
  await expect(page.getByRole("row", { name: /Call the plant manager/ }).locator(".astryx-avatar")).toHaveCount(1);
  await expect(pane.getByRole("link", { name: "备件框架协议" })).toBeVisible();
  await pane.getByRole("button", { name: "Done", exact: true }).click();
  await page.getByRole("link", { name: /Closed/ }).click();
  await expect(page.getByRole("row", { name: /Call the plant manager/ })).toBeVisible();
  await page.getByRole("row", { name: /Call the plant manager/ }).click();
  await expect(pane.getByRole("button", { name: "Reopen", exact: true })).toBeVisible();

  const suffix = Date.now().toString(36);
  const askObj = `asknotice${suffix}`;
  const askType = `sales.${askObj}`;
  await submit(page, "build.object.create", "build.object", `ASK-${suffix}`, {
    project: "sales",
    name: askObj,
    title: "Customer notice",
    plural: "Customer notices",
    display: "title",
    fields: [
      { name: "title", title: "Title", type: "text", required: true, search: true },
      { name: "sentmessage", title: "Sent message", type: "text" },
    ],
    states: [{ name: "open", title: "Open", tone: "info" }],
    access: [{ role: "user", read: "all", create: true, edit: true, archive: true }],
    ask: { archive: "Removes this notice from active lists." },
    actionTypes: [{ ref: { app: "build", kind: "action", name: `${askType}.send` } }],
  });
  await submit(page, "build.actiontype.create", "build.actiontype", `ASK-SEND-${suffix}`, {
    project: "sales",
    name: `${askType}.send`,
    object: askType,
    definition: {
      name: "send",
      title: "Send customer notice",
      from: ["open"],
      ask: "Sends an outbound notice to the customer.",
      inputs: [{ name: "message", title: "Message", type: "text", required: true }],
      transaction: {
        subject: askType,
        steps: [{
          name: "write",
          kind: "update",
          target: { type: askType, id: "$subject" },
          changes: [{ field: "sentmessage", expr: { kind: "text", ref: "input.message" } }],
        }],
      },
    },
  });
  await submit(page, "build.actiontype.publish", "build.actiontype", `ASK-SEND-${suffix}`, {});
  await submit(page, "build.object.publish", "build.object", `ASK-${suffix}`, {});
  await submit(page, `${askType}.create`, askType, "N-1", { title: "Order #88" });

  const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string; principalId?: string });
  const meResp = await page.request.get("/v1/me", { headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant } });
  const me = await meResp.json() as { principalId: string };
  const actionsResp = await page.request.get("/v1/actions", { headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant } });
  const allActions = await actionsResp.json() as Api.Action[];
  const sendAction = allActions.find((entry) => entry.schema === `${askType}.send`);
  const aiHeaders: Record<string, string> = {
    authorization: `Bearer ${session.token}`,
    "platform-tenant": session.tenant,
    "Platform-AI-Caller": JSON.stringify({ kind: "mcp", name: "claude-code", tool: `${askType}.send` }),
  };
  if (sendAction?.schemaVersion?.version) aiHeaders["Platform-Schema-Version"] = sendAction.schemaVersion.version;
  const aiRes = await page.request.post("/v1/submissions", {
    headers: aiHeaders,
    data: {
      tenantId: session.tenant,
      principalId: me.principalId,
      authority: "build",
      idempotencyKey: `ask-e2e-${suffix}`,
      target: { type: askType, id: "N-1" },
      schema: { name: `${askType}.send`, version: 1 },
      payload: Buffer.from(JSON.stringify({ message: "Confirm delivery window" })).toString("base64"),
    },
  });
  expect(aiRes.ok()).toBeTruthy();

  const beforeRec = await (await page.request.get(`/v1/records/${encodeURIComponent(askType)}/N-1`, {
    headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
  })).json() as Api.RecordView;
  expect(beforeRec.values?.sentmessage ?? "").toBe("");

  await page.goto("/home/inbox");
  const askRow = page.getByRole("row", { name: /Send customer notice/ });
  await expect(askRow).toBeVisible();
  await expect(askRow).toContainText("claude-code");
  const questionTask = await askRow.getAttribute("data-inbox-row");
  expect(questionTask).toMatch(/^question:/);
  // Simulate a question outside the loaded page, using the real authorized
  // detail read rather than a mocked approval or action.
  await page.route("**/v1/inbox/items?*", async (route) => {
    const query = new URL(route.request().url()).searchParams;
    if (query.has("item")) return route.continue();
    const response = await route.fetch();
    const result = await response.json() as Api.InboxListPage;
    await route.fulfill({ response, json: { ...result, items: result.items.filter((item) => item.id !== questionTask) } });
  });
  await page.goto("/home/inbox?question=" + encodeURIComponent(questionTask!.slice("question:".length)));

  await expect(pane.getByText("Question", { exact: true })).toBeVisible();
  await expect(pane.getByText("Sends an outbound notice to the customer.", { exact: true })).toBeVisible();
  await expect(pane.getByText("Confirm delivery window", { exact: true })).toBeVisible();
  await pane.getByRole("button", { name: "Approve", exact: true }).click();
  await expect(page.getByText("Question approved.", { exact: true }).first()).toBeVisible();
  await page.unrouteAll({ behavior: "ignoreErrors" });

  await page.getByRole("link", { name: /Closed/ }).click();
  await expect(page.getByRole("row", { name: /Send customer notice/ })).toBeVisible();

  const afterRec = await (await page.request.get(`/v1/records/${encodeURIComponent(askType)}/N-1`, {
    headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
  })).json() as Api.RecordView;
  expect(afterRec.values?.sentmessage).toBe("Confirm delivery window");
});


test("inbox: business approval uses the authorized approval action, not task completion", async ({ page, browser, baseURL }) => {
  await signIn(page);
  const suffix = Date.now().toString(36);
  const name = "review" + suffix;
  const type = "sales." + name;
  const objectId = "REVIEW-" + suffix;
  const title = "Review purchase request";
  await submit(page, "build.object.create", "build.object", objectId, {
    project: "sales", name, title: "Purchase request", plural: "Purchase requests", display: "title",
    fields: [{ name: "title", title: "Title", type: "text", required: true, search: true }],
    states: [{ name: "draft", title: "Draft" }, { name: "pending", title: "Pending" }, { name: "approved", title: "Approved" }],
    access: [{ role: "user", read: "all", create: true, edit: true, archive: true }],
    actionTypes: [{ ref: { app: "build", kind: "action", name: type + ".submit" } }],
  });
  await submit(page, "build.actiontype.create", "build.actiontype", objectId + "-action", {
    project: "sales", name: type + ".submit", object: type,
    definition: { name: "submit", title, from: ["draft"],
      approval: { pending: "pending", levels: [{ title: "Builder", role: "builder" }] },
      transaction: { subject: type, steps: [{ name: "approve", kind: "update", target: { type, id: "$subject" }, changes: [{ field: "state", expr: { kind: "choice", lit: { value: "approved" } } }] }] },
    },
  });
  await submit(page, "build.actiontype.publish", "build.actiontype", objectId + "-action", {});
  await submit(page, "build.object.publish", "build.object", objectId, {});
  const requester = await browser.newPage({ baseURL });
  try {
    await signIn(requester, "user-1 · acceptance");
    await submit(requester, type + ".create", type, "REQUEST-1", { title: "Purchase request for equipment" });
    await submit(requester, type + ".submit", type, "REQUEST-1", {});
    await page.goto("/home/inbox/todo");
    const row = page.getByRole("row", { name: /Review purchase request/ });
    await expect(row).toBeVisible();
    await row.click();
    const pane = page.getByRole("complementary", { name: "Item" });
    await expect(pane.getByRole("button", { name: "Done", exact: true })).toHaveCount(0);
    await expect(pane.getByRole("button", { name: "Reject", exact: true })).toBeVisible();
    await pane.getByRole("button", { name: "Approve", exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Approve", exact: true }).click();
    await expect(row).toHaveCount(0);
    await requester.goto("/ontology/objects/" + type + "/REQUEST-1");
    await expect(requester.getByText("Approved", { exact: true }).first()).toBeVisible();
  } finally { await requester.close(); }
});

test("record fields: rendering, focus, accessible date and aligned labels", async ({ page }) => {
  await signIn(page);
  await page.goto("/ontology/objects/sales.opportunity/OPP-001");
  const showEmpty = page.getByRole("button", { name: /^Show empty fields/ });
  if (await showEmpty.isVisible()) await showEmpty.click();
  const brief = page.getByText("Brief", { exact: true });
  const customer = page.getByText("Customer", { exact: true });
  const amountLabel = page.getByText("Amount", { exact: true });
  await expect(brief).toBeVisible();
  await expect(customer).toBeVisible();
  await expect(amountLabel).toBeVisible();
  const briefBox = await brief.boundingBox();
  const customerBox = await customer.boundingBox();
  const amountBox = await amountLabel.boundingBox();
  expect(briefBox).not.toBeNull();
  expect(customerBox).not.toBeNull();
  expect(amountBox).not.toBeNull();
  expect(customerBox?.x).toBe(amountBox?.x);
  expect(briefBox?.x).toBe(customerBox?.x);

  await expect(property(page, "Amount")).toHaveText("184,000");
  await edit(page, "Amount");
  const amount = page.getByRole("spinbutton", { name: "Amount", exact: true });
  await expect(amount).toBeFocused();
  await expect(amount).toHaveValue("184000");
  await amount.press("Escape");
  await expect(property(page, "Amount")).toHaveText("184,000");

  await edit(page, "Expected close");
  const date = page.getByRole("combobox", { name: "Expected close", exact: true });
  await expect(date).toBeVisible();
  await expect(date).toHaveAttribute("aria-label", "Expected close");
  await date.press("Escape");

  const commercial = page.getByRole("heading", { name: "Commercial", exact: true }).locator("..");
  const labels = ["Amount", "Budget approved", "Proposed deposit", "Expected close"]
    .map((name) => commercial.getByText(name, { exact: true }));
  for (const label of labels) await expect(label).toBeVisible();
  const boxes = await Promise.all(labels.map((label) => label.boundingBox()));
  for (const box of boxes) expect(box?.x).toBe(boxes[0]!.x);
});


test("list: chips filter on the host, a row opens its details and selection opens the bottom bar", async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  const requests: URLSearchParams[] = [];
  page.on("request", (request) => {
    const url = new URL(request.url());
    if (url.pathname === "/v1/records/sales.opportunity") requests.push(url.searchParams);
  });
  await signIn(page);
  await page.goto("/ontology/objects/sales.opportunity");
  const header = page;
  await header.getByRole("combobox", { name: "Stage filter", exact: true }).click();
  await page.getByRole("option", { name: "Proposal", exact: true }).click();
  await page.keyboard.press("Escape");
  await expect.poll(() => requests.filter((params) => params.has("actions")).at(-1)?.get("domain")).toContain("proposal");
  const rows = page.getByRole("table").locator("tbody tr").filter({ has: page.getByRole("link") });
  await expect(rows).toHaveCount(5);
  await expect(header.getByText(/^5 \/ [1-9]\d*$/).filter({ hasNotText: "5 / 5" })).toBeVisible();

  const targetRow = rows.filter({ hasText: "机器人工作站集成" });
  await targetRow.hover();
  await targetRow.getByRole("button", { name: "Open side peek", exact: true }).click();
  const details = page.getByRole("dialog", { name: "Details" });
  await expect(details.getByRole("heading", { level: 2, name: "机器人工作站集成" })).toBeVisible();
  await expect(details.getByText("红隼机器人").first()).toBeVisible();
  await expect(details.getByRole("link", { name: "Expand to full page", exact: true })).toBeVisible();
  await expect(page).toHaveURL(/sales\.opportunity\?/);
  await page.keyboard.press("Escape");
  await expect(details).toBeHidden();

  await rows.first().getByRole("checkbox").check();
  const batch = page.getByRole("region", { name: "Batch actions" });
  await expect(batch.getByText("1 selected")).toBeVisible();
  await expect(header.getByRole("textbox", { name: "Search this list" })).toBeVisible();
  await batch.getByRole("button", { name: "Clear selection", exact: true }).click();
  await header.getByRole("button", { name: "Clear all", exact: true }).click();
  await expect.poll(() => rows.count()).toBeGreaterThan(5);

  const unapproved = { version: 1, layout: "table", columns: ["subject", "budgetapproved"], sort: [], filters: [{ field: "budgetapproved", operator: "is_false", value: { type: "empty" } }], search: "", group: "none", lanes: "" };
  await page.goto(`/ontology/objects/sales.opportunity?view=${encodeURIComponent(JSON.stringify(unapproved))}`);
  await expect.poll(() => requests.filter((params) => params.has("actions")).at(-1)?.get("domain")).toBe(JSON.stringify([["budgetapproved", "!=", true]]));
  await expect.poll(() => rows.count()).toBeGreaterThan(5);
  await expect(rows.filter({ hasText: "冲压线改造" })).toHaveCount(0);
});



test("inbox: cursor pages and bounded DOM for a large notification stream", async ({ page }) => {
  await signIn(page);
  const requested: number[] = [];
  const oldReads: string[] = [];
  page.on("request", (request) => {
    const path = new URL(request.url()).pathname;
    if (path === "/v1/notifications" || path === "/v1/inbox" || path === "/v1/records/monitoring.alert/lane-hold") oldReads.push(path);
  });
  const total = 100_000;
  await page.route("**/v1/inbox/items?*", async (route) => {
    const query = new URL(route.request().url()).searchParams;
    const offset = Number(query.get("cursor") || 0);
    const limit = Number(query.get("limit"));
    requested.push(offset);
    expect(limit).toBe(40);
    const items = Array.from({ length: Math.min(limit, total - offset) }, (_, index) => {
      const n = offset + index;
      return { id: "scale-" + n, kind: "notification", title: "Notice " + n, body: "Example", from: "monitoring", at: new Date(2026, 0, 1, 0, 0, -n).toISOString(), unread: false, open: true, ...(n === 0 ? { ref: "monitoring.alert/lane-hold", occurrences: 1000 } : {}) };
    });
    await route.fulfill({ json: { items, nextCursor: offset + limit < total ? String(offset + limit) : undefined, unread: {} } });
  });
  await page.goto("/home/inbox");
  const rows = page.locator("[data-inbox-row]");
  await expect(rows.first()).toBeVisible();
  await expect(page.getByRole("complementary", { name: "Item" }).getByText("Occurrences: 1000")).toBeVisible();
  await expect(page.getByRole("complementary", { name: "Item" }).getByRole("link", { name: "Alerts" })).toHaveAttribute("href", "/operations/alerts");
  expect(requested).toEqual([0]);
  expect(await rows.count()).toBeLessThanOrEqual(60);
  const region = page.getByRole("region", { name: "Records", exact: true });
  for (let offset = 40; offset <= 120; offset += 40) {
    await region.evaluate((node) => { node.scrollTop = node.scrollHeight; });
    await expect.poll(() => requested.includes(offset)).toBe(true);
    await expect.poll(() => rows.count()).toBeGreaterThan(0);
    expect(await rows.count()).toBeLessThanOrEqual(60);
  }
  expect(oldReads).toEqual([]);
  await page.setViewportSize({ width: 760, height: 780 });
  await expect(rows.first()).toBeVisible();
  expect(await rows.count()).toBeLessThanOrEqual(60);
});

test("inbox: a comment mention opens the referenced record from the Mentions tab", async ({ page, browser, baseURL }) => {
  const author = await browser.newPage({ baseURL });
  await signIn(author, "user-1 · acceptance");
  const record = "/ontology/objects/sales.opportunity/OPP-002";
  await author.goto(`${record}/activity`);
  const message = "@admin-1 Please review the spare parts agreement.";
  const input = author.getByRole("textbox", { name: "Write a comment" });
  await input.fill("@王");
  const suggestions = author.getByRole("list", { name: "Mention a member", exact: true });
  await expect(suggestions).toBeVisible();
  await suggestions.getByRole("button", { name: /王丹/ }).click();
  await expect(suggestions).toHaveCount(0);
  await expect(input).toHaveValue("@admin-1 ");
  await input.pressSequentially("Please review the spare parts agreement.");
  await Promise.all([
    author.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    author.getByRole("button", { name: "Post comment" }).click(),
  ]);
  await expect(input).toHaveValue("");
  await expect(author.getByText(message, { exact: true })).toBeVisible();
  await author.close();

  await page.setViewportSize({ width: 1024, height: 768 });
  await signIn(page);
  await page.goto("/home/inbox");
  await page.getByRole("link", { name: /^Mentions \d+ unread$/ }).click();
  const mention = page.getByRole("row", { name: /Please review the spare parts agreement/ });
  await expect(mention).toBeVisible();
  await expect(mention).toContainText("田雪");
  await expect(mention.locator(".astryx-avatar")).toHaveCount(1);
  await mention.click();
  await expect(page.getByText(message, { exact: true })).toBeVisible();
  const link = page.getByRole("link", { name: "备件框架协议", exact: true });
  await expect(link).toHaveAttribute("href", record);
  await page.getByRole("button", { name: "Inbox", exact: true }).click();
  await page.getByRole("link", { name: /^Notifications/ }).click();
  await expect(mention).toBeVisible();
});


test("command palette: open a record and the inbox with the keyboard", async ({ page }) => {
  await signIn(page);
  const palette = page.getByRole("dialog", { name: "Command palette" });
  const search = palette.getByRole("combobox", { name: "Search", exact: true });

  await page.keyboard.press("ControlOrMeta+K");
  await search.fill("冲压线改造");
  await expect(palette.getByRole("group", { name: "Objects" }).getByRole("option", { name: "冲压线改造" })).toBeVisible();
  await search.press("Enter");
  await expect(page).toHaveURL(/\/ontology\/objects\/sales\.opportunity\/OPP-001$/);
  await expect(page.getByRole("heading", { name: "冲压线改造", exact: true })).toBeVisible();

  await page.keyboard.press("ControlOrMeta+K");
  await expect(palette.getByRole("group", { name: "Recent" }).getByRole("option", { name: "冲压线改造" })).toBeVisible();
  await search.fill("> Archive");
  await expect(palette.getByRole("group", { name: "Commands" }).getByRole("option", { name: "Archive opportunity", exact: true })).toBeVisible();
  await search.press("Enter");
  await expect(page.getByText("Archived", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Undo", exact: true }).click();
  await expect(page.getByText("Archived", { exact: true })).toHaveCount(0);

  await page.keyboard.press("ControlOrMeta+K");
  await search.fill("Opportunity");
  await expect(palette.getByRole("group", { name: "Objects" }).getByRole("option", { name: "冲压线改造" })).toBeVisible();
  await palette.getByRole("group", { name: "Resources" }).getByRole("option", { name: "Opportunity", exact: true }).click();
  await expect(page).toHaveURL(/\/ontology\/object-types\/sales\.opportunity$/);
  await expect(page.getByRole("heading", { name: "Opportunity", exact: true })).toBeVisible();

  await page.keyboard.press("ControlOrMeta+K");
  await search.fill("Inbox");
  await expect(palette.getByRole("option", { name: "Inbox", exact: true })).toBeVisible();
  await search.press("Enter");
  await expect(page).toHaveURL(/\/home\/inbox$/);
  await expect(page.getByRole("heading", { name: "Inbox", exact: true })).toBeVisible();
});

});


test("print: open opportunity print view, check lines and restricted fields, capture A4 print media", async ({ page }, testInfo) => {
  await signIn(page);
  await open(page, "Ontology", "Objects");
  await page.getByRole("link", { name: "Opportunities" }).click();
  await page.getByRole("link", { name: "冲压线改造" }).click();
  const add = page.getByRole("button", { name: "Add a row" });
  await add.focus();
  await add.evaluate((element, text) => {
    const dt = new DataTransfer();
    dt.setData("text/plain", text);
    element.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  }, "Die Set A\t2\t500\nDie Set B\t3\t800\n");
  await Promise.all([
    page.waitForResponse((response) => response.url().includes("/v1/import/") && !response.url().includes("preview=true") && response.ok()),
    page.keyboard.press("Meta+Enter"),
  ]);
  const linesTable = page.getByRole("table", { name: "Opportunity lines" });
  await expect(linesTable.getByText("Die Set B")).toBeVisible();
  const expectedRows = await linesTable.getByRole("row").count();
  expect(expectedRows).toBeGreaterThanOrEqual(4);
  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Print" }).click();
  await expect(page).toHaveURL(/\/print$/);
  await expect(page.getByRole("heading", { level: 1, name: "冲压线改造" })).toBeVisible();
  await expect(page.getByAltText("Record QR code")).toBeVisible();
  await expect(page.getByText("Cannot view")).toHaveCount(0);
  const printTable = page.getByRole("table", { name: "Opportunity lines" });
  await expect(printTable.getByRole("row")).toHaveCount(expectedRows);
  await page.setViewportSize({ width: 794, height: 1123 });
  await page.emulateMedia({ media: "print" });
  await expect(page.getByRole("button", { name: "Print" })).toBeHidden();
  const a4 = await page.screenshot({ fullPage: true });
  expect(a4.byteLength).toBeGreaterThan(1000);
  await testInfo.attach("opportunity-a4-print.png", { body: a4, contentType: "image/png" });
});


test("lines heavy entry and A4 print: pure keyboard Tab entry with inline reference search-and-create, 35-row high-precision TSV paste, real-time host totals, and multi-page A4 repeating headers", async ({ page }, testInfo) => {
  await signIn(page);

  await submit(page, "build.object.create", "build.object", "sales.catalogitem", {
    name: "catalogitem",
    project: "sales",
    title: "Catalog item",
    plural: "Catalog items",
    display: "name",
    fields: [
      { name: "name", title: "Item name", type: "text", required: true, search: true },
    ],
  });
  await submit(page, "build.object.publish", "build.object", "sales.catalogitem", {}, 1);
  await submit(page, "sales.catalogitem.create", "sales.catalogitem", "CAT-001", { name: "Linear Guide G4" });

  await submit(page, "build.object.create", "build.object", "sales.quotedoc", {
    name: "quotedoc",
    project: "sales",
    title: "Quote sheet",
    plural: "Quote sheets",
    display: "title",
    fields: [
      { name: "title", title: "Quote title", type: "text", required: true, search: true },
      { name: "customer", title: "Customer", type: "reference", ref: "sales.customer", group: "Commercial" },
    ],
    states: [{ name: "open", title: "Open", tone: "info" }],
  });
  await submit(page, "build.object.publish", "build.object", "sales.quotedoc", {}, 1);

  await submit(page, "build.object.create", "build.object", "sales.quoteline", {
    name: "quoteline",
    project: "sales",
    title: "Quote line",
    plural: "Quote lines",
    fields: [
      { name: "item", title: "Item", type: "reference", ref: "sales.catalogitem", required: true, search: true },
      { name: "quantity", title: "Quantity", type: "decimal", required: true },
      { name: "unitprice", title: "Unit price", type: "decimal", required: true },
      { name: "fee", title: "Handling fee", type: "money" },
      {
        name: "linetotal",
        title: "Line total",
        type: "decimal",
        formulaExpr: {
          op: "*",
          kind: "decimal",
          args: [
            { op: "", kind: "decimal", ref: "quantity" },
            { op: "", kind: "decimal", ref: "unitprice" },
          ],
        },
      },
      { name: "quote", title: "Quote", type: "reference", ref: "sales.quotedoc", inverse: "lines", required: true },
    ],
  });
  await submit(page, "build.object.publish", "build.object", "sales.quoteline", {}, 1);

  const quoteSets = [
    {
      name: "lines",
      from: "lines",
      direction: "inverse",
      object: "sales.quoteline",
      order: [{ expr: { op: "", kind: "text", ref: "id" } }],
      limit: 200,
    },
  ];
  await submit(page, "build.object.edit", "build.object", "sales.quotedoc", {
    sets: quoteSets,
    fields: [
      { name: "title", title: "Quote title", type: "text", required: true, search: true },
      { name: "customer", title: "Customer", type: "reference", ref: "sales.customer", group: "Commercial" },
    ],
  }, 2);
  await submit(page, "build.object.publish", "build.object", "sales.quotedoc", {}, 3);

  await submit(page, "sales.quotedoc.create", "sales.quotedoc", "QTE-HEAVY-01", {
    title: "Precision Line Retrofit Quote",
    customer: "CUS-001",
  });

  await page.goto("/ontology/objects/sales.quotedoc/QTE-HEAVY-01");
  await expect(page.getByRole("heading", { level: 1, name: "Precision Line Retrofit Quote" })).toBeVisible();
  await expect(page.getByRole("heading", { level: 4, name: "No rows yet" })).toBeVisible();

  const addButton = page.getByRole("button", { name: "Add a row" });
  await addButton.focus();
  await page.keyboard.press("Enter");

  const table = page.getByRole("table", { name: "Quote lines" });
  const itemSearch = page.getByRole("textbox", { name: "Search options" });
  await expect(itemSearch).toBeFocused();
  await itemSearch.fill("Servo Spindle H6");
  await expect(page.getByRole("option", { name: "Linear Guide G4" })).toHaveCount(0);
  await expect(page.getByRole("option", { name: "New Catalog item…" })).toBeVisible();
  await itemSearch.press("Enter");

  const createDialog = page.getByRole("dialog");
  const itemNameInput = createDialog.getByRole("textbox", { name: "Item name" });
  await expect(itemNameInput).toHaveValue("Servo Spindle H6");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    itemNameInput.press("Enter"),
  ]);
  await expect(createDialog).toHaveCount(0);
  await expect(table.getByText("Servo Spindle H6", { exact: true })).toBeVisible();

  await page.keyboard.press("Tab");
  const row1Qty = table.getByRole("spinbutton", { name: "Quantity" });
  await expect(row1Qty).toBeFocused();
  await row1Qty.fill("2");
  await row1Qty.press("Tab");

  const row1Price = table.getByRole("spinbutton", { name: "Unit price" });
  await expect(row1Price).toBeFocused();
  await row1Price.fill("12.345678");
  await row1Price.press("Tab");

  const row1Fee = table.getByRole("spinbutton", { name: "Handling fee" });
  await expect(row1Fee).toBeFocused();
  await row1Fee.fill("15.5");
  await row1Fee.press("Tab");

  const row2Search = page.getByRole("textbox", { name: "Search options" });
  await expect(row2Search).toBeFocused();
  await row2Search.fill("Linear Guide G4");
  await expect(page.getByRole("option", { name: "Servo Spindle H6" })).toHaveCount(0);
  await expect(page.getByRole("option", { name: "Linear Guide G4" })).toBeVisible();
  await row2Search.press("Enter");

  await page.keyboard.press("Tab");
  const row2Qty = table.getByRole("spinbutton", { name: "Quantity" });
  await expect(row2Qty).toBeFocused();
  await row2Qty.fill("4.5");
  await row2Qty.press("Tab");

  const row2Price = table.getByRole("spinbutton", { name: "Unit price" });
  await expect(row2Price).toBeFocused();
  await row2Price.fill("20.125");
  await row2Price.press("Tab");

  const row2Fee = table.getByRole("spinbutton", { name: "Handling fee" });
  await expect(row2Fee).toBeFocused();
  await row2Fee.fill("4.5");

  await expect(page.getByText("2 Pending rows")).toBeVisible();
  await Promise.all([
    page.waitForResponse((response) => response.url().includes("/v1/import/") && !response.url().includes("preview=true") && response.ok()),
    row2Fee.press("Meta+Enter"),
  ]);

  await expect(table.getByText("12.345678", { exact: true })).toBeVisible();
  await expect(table.getByText("24.691356", { exact: true })).toBeVisible();

  const headerAligns = await table.locator("thead th").evaluateAll((cells) =>
    cells.slice(0, 5).map((cell) => getComputedStyle(cell).textAlign),
  );
  expect(["left", "start"]).toContain(headerAligns[0]);
  for (const align of headerAligns.slice(1)) {
    expect(["right", "end"]).toContain(align);
  }
  for (const [wider, narrower] of [["12.345678", "20.125"], ["$15.50 USD", "$4.50 USD"], ["90.5625", "24.691356"]]) {
    const [boxA, boxB] = await Promise.all([
      table.getByText(wider, { exact: true }).boundingBox(),
      table.getByText(narrower, { exact: true }).boundingBox(),
    ]);
    expect(boxA).not.toBeNull();
    expect(boxB).not.toBeNull();
    expect(Math.abs((boxA!.x + boxA!.width) - (boxB!.x + boxB!.width))).toBeLessThanOrEqual(1.5);
  }

  const totalsRow = table.getByRole("row", { name: /Totals/ });
  await expect(totalsRow).toContainText("6.5");
  await expect(totalsRow).toContainText("32.470678");
  await expect(totalsRow).toContainText("20.00");
  await expect(totalsRow).toContainText("115.253856");

  const secondSavedRow = table.locator("tbody tr").filter({ hasText: "Linear Guide G4" });
  await edit(secondSavedRow, "Quantity");
  const editQty = secondSavedRow.getByRole("spinbutton", { name: "Quantity" });
  await editQty.fill("6.5");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    editQty.press("Enter"),
  ]);
  await expect(totalsRow).toContainText("8.5");
  await expect(totalsRow).toContainText("155.503856");

  await addButton.focus();
  const pastedTsv = [
    "Item\tQuantity\tUnit price\tHandling fee",
    ...Array.from({ length: 35 }, (_, idx) =>
      `${idx % 2 === 0 ? "Linear Guide G4" : "Servo Spindle H6"}\t1.25\t10.5\t1.00`,
    ),
  ].join("\n") + "\n";
  await addButton.evaluate((element, text) => {
    const dt = new DataTransfer();
    dt.setData("text/plain", text);
    element.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  }, pastedTsv);

  await expect(page.getByText("35 Pending rows")).toBeVisible();
  await Promise.all([
    page.waitForResponse((response) => response.url().includes("/v1/import/") && !response.url().includes("preview=true") && response.ok()),
    page.keyboard.press("Meta+Enter"),
  ]);

  await expect(table.getByRole("row")).toHaveCount(39);
  await expect(totalsRow).toContainText("52.25");
  await expect(totalsRow).toContainText("55.00");
  await expect(totalsRow).toContainText("614.878856");

  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Print" }).click();
  await expect(page).toHaveURL(/\/print$/);
  const printTable = page.getByRole("table", { name: "Quote lines" });
  await expect(printTable.getByRole("row")).toHaveCount(39);

  const pdfBytes = await page.pdf({ format: "A4", printBackground: true });
  expect(pdfBytes.byteLength).toBeGreaterThan(5000);
  await testInfo.attach("quote-lines-a4.pdf", { body: pdfBytes, contentType: "application/pdf" });

  const pdfjs = await import("pdfjs-dist/legacy/build/pdf.mjs");
  const pdf = await pdfjs.getDocument({ data: new Uint8Array(pdfBytes) }).promise;
  expect(pdf.numPages).toBeGreaterThanOrEqual(2);

  const pageTexts: string[] = [];
  for (let p = 1; p <= pdf.numPages; p += 1) {
    const pdfPage = await pdf.getPage(p);
    const textContent = await pdfPage.getTextContent();
    const joined = textContent.items
      .map((item) => ("str" in item ? item.str : ""))
      .join(" ");
    pageTexts.push(joined);
  }

  for (const col of ["Item", "Quantity", "Unit price", "Handling fee", "Line total"]) {
    expect(pageTexts[0]).toContain(col);
    expect(pageTexts[1]).toContain(col);
  }
  expect(pageTexts[0]).not.toContain("Totals");
  expect(pageTexts[pageTexts.length - 1]).toContain("Totals");
  expect(pageTexts[pageTexts.length - 1]).toContain("614.878856");
});

test("input semantics: dynamic reference selects a real record and changing its type clears the former identity", async ({ page }) => {
  await signIn(page);
  const type = "sales.inputaudit";
  await submit(page, "build.object.create", "build.object", type, {
    name: "inputaudit", project: "sales", title: "Input audit", plural: "Input audits", display: "title",
    fields: [
      { name: "title", title: "Audit title", type: "text", required: true },
      { name: "sourcekind", title: "Source kind", type: "choice", choices: "sales.opportunity:Opportunity,sales.customer:Customer", required: true },
      { name: "sourceid", title: "Source record", type: "text", refType: "sourcekind" },
    ],
  });
  await submit(page, "build.object.publish", "build.object", type, {}, 1);
  await page.goto("/ontology/objects/" + type);
  await page.getByRole("button", { name: "New", exact: true }).click();
  const form = page.getByRole("dialog");
  await form.getByRole("textbox", { name: "Audit title" }).fill("Input audit 1");
  await form.getByRole("combobox", { name: "Source kind" }).click();
  await page.getByRole("option", { name: "Opportunity", exact: true }).click();
  await form.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Input audit 1" })).toBeVisible();
  await expectRevision(page, 1);
  await edit(page, "Source record");
  await searchDropdown(page, page, "Source record", "冲压线改造");
  await page.getByRole("option", { name: /冲压线改造/ }).click();
  await expectRevision(page, 2);
  await expect(property(page, "Source record")).toContainText("冲压线改造");
  await edit(page, "Source kind");
  await page.getByRole("option", { name: "Customer", exact: true }).click();
  await expectRevision(page, 3);
  const saved = await page.evaluate(async (typ) => {
    const s = JSON.parse(sessionStorage.getItem("platform:session")!);
    const id = decodeURIComponent(location.pathname.split("/").at(-1)!);
    const response = await fetch("/v1/records/" + typ + "/" + encodeURIComponent(id), { headers: { Authorization: "Bearer " + s.token, "Platform-Tenant": s.tenant } });
    return (await response.json()).record;
  }, type);
  expect(saved.sourcekind).toBe("sales.customer");
  expect(saved.sourceid ?? "").toBe("");
});

test("ontology catalog: nested grouping scroll keeps timestamps lightweight and fetches only object definitions", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", error => errors.push(error.message));
  page.on("console", message => {
    if (message.type() === "error" && message.text().includes("Maximum update depth exceeded")) errors.push(message.text());
  });
  await signIn(page);
  await page.route("**/v1/resources", async route => {
    const response = await route.fetch();
    const directory = await response.json();
    const source = directory.resources.find((resource: Api.ResourceEntry) => resource.ref.kind === "object" && resource.changed?.at && !resource.archived);
    expect(source).toBeTruthy();
    const resources = Array.from({ length: 320 }, (_, i) => ({
      ...source,
      ref: { ...source.ref, name: `zz${String(Math.floor(i / 19)).padStart(2, "0")}.item${String(i).padStart(3, "0")}` },
      title: `Window test ${i}`, project: `test-project-${i % 3}`, draft: "",
    }));
    await route.fulfill({ response, json: { ...directory, resources: [...directory.resources, ...resources] } });
  });
  const view = {version: 1, layout: "table", columns: ["title","name","namespace","project","source","owner","properties","state","version","updated"], sort: [], filters: [], search: "", group: "namespace", subGroup: "project", lanes: "", dates: "", until: "", after: "", scale: "day", month: "", density: "balanced", stickyStart: "none", stickyEnd: "none"};
  const definitions = page.waitForResponse(response => new URL(response.url()).pathname === "/v1/definitions" && new URL(response.url()).searchParams.get("kind") === "object");
  await page.goto("/ontology/object-types?scope=all&view=" + encodeURIComponent(JSON.stringify(view)));
  const response = await definitions;
  expect(response.ok()).toBeTruthy();
  const body = await response.json();
  expect(body.length).toBeGreaterThan(0);
  expect(body.every((definition: {ref: {kind: string}}) => definition.ref.kind === "object")).toBeTruthy();
  const region = page.getByRole("region", {name: "Records"});
  await expect(region).toBeVisible();
  const stamp = region.locator("time").first();
  await expect(stamp).toBeVisible();
  await expect(stamp).toHaveAttribute("title", /.+/);
  await expect(region.locator("time[tabindex]")).toHaveCount(0);
  await stamp.hover();
  for (let i = 0; i < 36; i++) {
    await region.evaluate((node, step) => { node.scrollTop = (node.scrollHeight - node.clientHeight) * (step % 10) / 9; }, i);
    await page.waitForTimeout(65);
    expect(await region.locator("tbody tr").count()).toBeGreaterThan(0);
  }
  await region.evaluate(node => { node.scrollTop = node.scrollHeight; });
  await expect(region.getByText("Window test 319", { exact: true })).toBeVisible();
  expect(await region.locator("tbody tr").count()).toBeLessThan(100);
  expect(errors).toEqual([]);
});

test("preferences: theme profile, table column drag resize, inspector field pinning and hide-empty persist in PostgreSQL across reload", async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  await signIn(page);
  await page.goto("/ontology/objects/sales.opportunity");
  await expect(page.getByRole("heading", { level: 1, name: "Opportunities" })).toBeVisible();

  const waitSubmission = (schemaName: string) =>
    page.waitForResponse((response) => {
      if (!response.url().endsWith("/v1/submissions") || !response.ok()) return false;
      try {
        const post = response.request().postDataJSON() as { schema?: { name?: string } };
        return post?.schema?.name === schemaName;
      } catch {
        return false;
      }
    }, { timeout: 12000 });

  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Settings", exact: true }).click();
  await page.getByRole("dialog", { name: "Settings" }).getByRole("navigation", { name: "Settings sections" }).getByText("Appearance", { exact: true }).click();
  const themeGroup = page.getByRole("radiogroup", { name: "Interface theme", exact: true });
  await expect(themeGroup).toBeVisible();
  const profileSaved = waitSubmission("platform.profile.update");
  await themeGroup.getByText("Matcha", { exact: true }).click();
  await profileSaved;
  await page.keyboard.press("Escape");

  const approvedHeader = page.locator('th[data-column-key="budgetapproved"]');
  await expect(approvedHeader).toBeVisible();
  const beforeBox = await approvedHeader.boundingBox();
  expect(beforeBox).not.toBeNull();
  const handleBox = await approvedHeader.locator("[data-resize-handle]").boundingBox();
  expect(handleBox).not.toBeNull();

  const surfaceSaved = waitSubmission("work.viewpreference.set");
  const startX = handleBox!.x + handleBox!.width / 2;
  const startY = handleBox!.y + Math.min(14, handleBox!.height / 2);
  await page.mouse.move(startX, startY);
  await page.mouse.down();
  await page.mouse.move(startX + 84, startY, { steps: 6 });
  await page.mouse.up();
  await surfaceSaved;

  const resizedBox = await approvedHeader.boundingBox();
  expect(resizedBox).not.toBeNull();
  expect(resizedBox!.width).toBeGreaterThanOrEqual(beforeBox!.width + 70);

  const row = page.getByRole("table").locator("tbody tr").filter({ hasText: "仓库扫码枪" });
  await row.hover();
  await row.getByRole("button", { name: "Open side peek", exact: true }).click();
  const details = page.getByRole("dialog", { name: "Details" });
  await expect(details.getByRole("heading", { level: 2, name: "仓库扫码枪" })).toBeVisible();
  await expect(details.getByRole("button", { name: /^Show empty fields/ })).toBeVisible();

  const inspectorSaved = waitSubmission("work.viewpreference.set");
  await property(details, "Stage").hover();
  await details.getByRole("button", { name: "Pin field Stage", exact: true }).click();
  await expect(details.getByRole("button", { name: /^More properties · \d+$/ })).toBeVisible();
  await details.getByRole("button", { name: /^More properties · \d+$/ }).click();
  await expect(details.getByRole("button", { name: "Collapse more properties", exact: true })).toBeVisible();
  await property(details, "Amount").hover();
  await details.getByRole("button", { name: "Pin field Amount", exact: true }).click();
  await expect(details.getByRole("button", { name: "Unpin field Amount", exact: true })).toBeVisible();
  await details.getByRole("button", { name: "Collapse more properties", exact: true }).click();
  await details.getByRole("button", { name: "Hide empty", exact: true }).click();
  await inspectorSaved;

  await expect(details.getByRole("button", { name: "Unpin field Stage", exact: true })).toBeVisible();
  await expect(details.getByRole("button", { name: "Unpin field Amount", exact: true })).toBeVisible();
  await expect(details.getByRole("button", { name: /^More properties · \d+$/ })).toBeVisible();

  await page.evaluate(() => localStorage.clear());
  await page.reload();
  await expect(page.getByRole("heading", { level: 1, name: "Opportunities" })).toBeVisible();
  await expect.poll(() => page.evaluate(() => localStorage.getItem("platform:style-theme"))).toBe("matcha");
  await expect.poll(async () => (await approvedHeader.boundingBox())?.width ?? 0).toBeGreaterThanOrEqual(beforeBox!.width + 70);

  const reloadedRow = page.getByRole("table").locator("tbody tr").filter({ hasText: "仓库扫码枪" });
  await reloadedRow.hover();
  await reloadedRow.getByRole("button", { name: "Open side peek", exact: true }).click();
  await expect(details.getByRole("heading", { level: 2, name: "仓库扫码枪" })).toBeVisible();
  await expect(details.getByRole("button", { name: "Unpin field Stage", exact: true })).toBeVisible();
  await expect(details.getByRole("button", { name: "Unpin field Amount", exact: true })).toBeVisible();
  await expect(details.getByRole("button", { name: "Hide empty", exact: true })).toHaveAttribute("aria-pressed", "true");
  const moreBtn = details.getByRole("button", { name: /^More properties · \d+$/ });
  await expect(moreBtn).toBeVisible();
  await moreBtn.click();
  await expect(property(details, "Customer")).toBeVisible();
  await expect(details.locator("label").filter({ hasText: /^Brief$/ })).toHaveCount(0);

  const resetInspector = waitSubmission("work.viewpreference.set");
  await details.getByRole("button", { name: "Reset to default", exact: true }).click();
  await resetInspector;
  await expect(details.getByRole("button", { name: /^More properties · \d+$/ })).toHaveCount(0);
  await page.keyboard.press("Escape");

  const resetSurface = waitSubmission("work.viewpreference.set");
  await page.getByRole("button", { name: "Reset to default", exact: true }).click();
  await resetSurface;
  await expect.poll(async () => Math.abs(((await approvedHeader.boundingBox())?.width ?? 0) - beforeBox!.width)).toBeLessThanOrEqual(4);

  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Settings", exact: true }).click();
  await page.getByRole("dialog", { name: "Settings" }).getByRole("navigation", { name: "Settings sections" }).getByText("Appearance", { exact: true }).click();
  const restoreTheme = waitSubmission("platform.profile.update");
  await page.getByRole("radiogroup", { name: "Interface theme", exact: true }).getByText("Neutral", { exact: true }).click();
  await restoreTheme;
  await page.keyboard.press("Escape");
});
