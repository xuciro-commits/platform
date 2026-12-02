import { execFileSync } from "node:child_process";
import { type Locator, type Page, expect, test } from "@playwright/test";
import { metadata, open, property, signIn, submit } from "./support";

const legacy = process.env.TRUNK_LEGACY_DATABASE ?? "";
const legacySQL = (query: string) => execFileSync("docker", [...JSON.parse(process.env.TRUNK_LEGACY_PSQL ?? "[]") as string[], query], { encoding: "utf8" });

async function create(page: Page, name: string, title: string, kind?: string) {
  await page.getByRole("button", { name: "New", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("combobox", { name: "Project" }).click();
  await page.getByRole("option").first().click();
  await dialog.getByRole("textbox", { name: "Name" }).fill(name);
  await dialog.getByRole("textbox", { name: "Title" }).fill(title);
  if (kind) {
    await dialog.getByRole("combobox", { name: "Kind" }).click();
    await page.getByRole("option", { name: kind, exact: true }).click();
  }
  await dialog.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: title })).toBeVisible();
}

async function type(page: Page, field: string, value: string) {
  const box = page.getByRole("textbox", { name: field, exact: true });
  if (!await box.isVisible()) await property(page, field).click();
  await box.fill(value);
  await page.keyboard.press("Enter");
  await expect(property(page, field)).toContainText(value);
}

const saved = (page: Page) => page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok());

async function pick(page: Page, field: string, option: string | RegExp, trigger?: Locator) {
  const list = page.getByRole("listbox", { name: field, exact: true });
  await (trigger ?? property(page, field)).click();
  if (!await list.waitFor({ timeout: 1_000 }).then(() => true, () => false)) await page.getByRole("combobox", { name: field, exact: true }).click();
  await Promise.all([saved(page), list.getByRole("option", { name: option }).first().click()]);
  await expect(list).toBeHidden();
}

async function act(page: Page, action: string) {
  const button = page.getByRole("button", { name: action, exact: true });
  const more = page.getByRole("button", { name: "More actions", exact: true }).first();
  await expect(button.or(more).first()).toBeVisible();
  if (await button.isVisible()) await button.click();
  else {
    await more.click();
    await page.getByRole("menuitem", { name: action, exact: true }).click();
  }
  const confirm = page.getByRole("alertdialog").getByRole("button", { name: action, exact: true });
  if (await confirm.waitFor({ timeout: 1_000 }).then(() => true, () => false)) await confirm.click();
  await expect(page.getByText(`Done: ${action}`, { exact: false }).first()).toBeVisible();
}

async function ran(page: Page, title: string, text: string) {
  await open(page, "Operations", "Runs");
  await expect(async () => {
    await page.reload();
    await expect(page.getByRole("row").filter({ hasText: title }).filter({ hasText: text }).first()).toBeVisible({ timeout: 1_000 });
  }).toPass({ timeout: 30_000 });
}
const pulled = (page: Page, rows: string) => ran(page, "旧客户", rows);

test("data: a legacy PostgreSQL table becomes customers, and an external change follows on the next pull", async ({ page }) => {
  expect(legacy, "the data scenario provides a legacy database").not.toBe("");
  await signIn(page);
  await open(page, "Data", "Connections");
  await create(page, "legacycrm", "旧 CRM 数据库", "postgres");
  await type(page, "Address", legacy);
  await Promise.all([saved(page), page.getByRole("switch", { name: "Private address" }).click()]);
  await act(page, "Check");
  await expect(async () => {
    await page.reload();
    await expect(page.getByText("Ready", { exact: true }).first()).toBeVisible({ timeout: 1_000 });
  }).toPass({ timeout: 30_000 });

  await open(page, "Data", "Sources");
  await create(page, "legacycustomers", "旧客户");
  await pick(page, "Profile", "table");
  await property(page, "Connection").click();
  await page.getByRole("combobox", { name: "Connection", exact: true }).fill("旧 CRM");
  await Promise.all([saved(page), page.getByRole("option", { name: /旧 CRM 数据库/ }).first().click()]);
  await pick(page, "Source entity", "crm.customers");
  await pick(page, "Target object", /sales\.customer/);
  await pick(page, "Row ID", /^code/);
  await pick(page, "Incremental column", /^updated_at/);
  for (const [index, [from, to]] of [["company_name", "Company"], ["city", "City"], ["contact_name", "Contact"], ["headcount", "Employees"]].entries()) {
    await page.getByRole("button", { name: "Add a row" }).click();
    await pick(page, "From", new RegExp(`^${from} `), page.getByRole("button", { name: /^From / }).nth(index));
    await pick(page, "To", to, page.getByRole("button", { name: /^To / }).nth(index));
  }
  await page.reload();
  await page.getByRole("link", { name: "Preview", exact: true }).click();
  const preview = page.getByRole("table", { name: "Preview rows" });
  await expect(preview.getByRole("row")).toHaveCount(4);
  await expect(preview.getByText("东华精密", { exact: true })).toBeVisible();
  await page.getByRole("link", { name: "Details", exact: true }).click();
  await act(page, "Publish");
  await act(page, "Pull now");
  await pulled(page, "3 read · 3 created · 0 updated · 0 failed · 0 archived");

  await page.goto("/ontology/objects/sales.customer/C-1001");
  await expect(page.getByRole("heading", { level: 1, name: "东华精密" })).toBeVisible();
  await expect(property(page, "City")).toContainText("苏州");

  legacySQL("update crm.customers set city = '无锡', updated_at = now() where code = 'C-1001'");
  await open(page, "Data", "Sources");
  await page.getByRole("link", { name: "旧客户" }).first().click();
  await act(page, "Pull now");
  await pulled(page, "1 read · 0 created · 1 updated · 0 failed · 0 archived");
  await page.goto("/ontology/objects/sales.customer/C-1001");
  await expect(property(page, "City")).toContainText("无锡");

  await open(page, "Data", "Lineage");
  await expect(page.getByRole("img", { name: "旧 CRM 数据库 → 旧客户" })).toBeAttached();
  await expect(page.getByRole("img", { name: "旧客户 → Customer" })).toBeAttached();
  await page.getByRole("link", { name: "旧 CRM 数据库" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "旧 CRM 数据库" })).toBeVisible();

  legacySQL("insert into crm.customers (code, company_name, city, contact_name, headcount, relationship) select 'P-' || lpad(i::text, 2, '0'), 'Preview ' || i, '苏州', 'Sample', 1, 'prospect' from generate_series(1, 25) i");
  await open(page, "Data", "Sources");
  await page.getByRole("link", { name: "旧客户" }).first().click();
  await page.getByRole("link", { name: "Preview", exact: true }).click();
  await expect(preview.getByRole("row")).toHaveCount(21);
  await expect(preview.getByText("无锡", { exact: true })).toBeVisible();
  await expect(preview.getByText("Preview 25", { exact: true })).toHaveCount(0);
  const sourceID = new URL(page.url()).pathname.split("/").at(-2)!;
  await signIn(page, "user-1");
  const denied = await page.evaluate(async (id) => {
    const session = JSON.parse(sessionStorage.getItem("platform:session")!);
    const response = await fetch(`/v1/sources/${id}/preview`, { headers: { Authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant } });
    return response.status;
  }, sourceID);
  expect(denied).toBe(403);
});

test("data: a dataset's versions show their rows, and a pipeline previews and runs from one version to the next", async ({ page }) => {
  await signIn(page);
  const customers = [
    { code: "C-1001", company: "东华精密", city: "苏州" },
    { code: "C-1002", company: "北辰物流", city: "天津" },
    { code: "C-1003", company: "南山食品", city: "广州" },
  ];
  await submit(page, "build.dataset.create", "build.dataset", "sales.customerset", { project: "sales", name: "customerset", title: "客户集", key: "code" });
  await submit(page, "build.dataset.create", "build.dataset", "sales.suzhouset", { project: "sales", name: "suzhouset", title: "苏州客户集", key: "code" });
  await submit(page, "build.dataset.load", "build.dataset", "sales.customerset", { rows: customers.slice(0, 2) });
  await submit(page, "build.dataset.load", "build.dataset", "sales.customerset", { rows: customers });

  await open(page, "Data", "Datasets");
  await page.getByRole("link", { name: "客户集", exact: true }).first().click();
  await page.getByRole("link", { name: "Rows", exact: true }).click();
  const rows = page.getByRole("table", { name: "Rows of version 2" });
  await expect(rows.getByRole("row")).toHaveCount(4);
  await page.getByRole("combobox", { name: "Version" }).click();
  await page.getByRole("option", { name: /Version 1/ }).click();
  await expect(page.getByRole("table", { name: "Rows of version 1" }).getByRole("row")).toHaveCount(3);

  await submit(page, "build.pipeline.create", "build.pipeline", "sales.suzhou", {
    project: "sales", name: "suzhou", title: "苏州客户", input: "sales.customerset", outputDataset: "sales.suzhouset", key: "code",
    steps: [{ kind: "filter", column: "city", op: "=", value: "苏州" }],
  });
  await open(page, "Data", "Pipelines");
  await page.getByRole("link", { name: "苏州客户", exact: true }).first().click();
  await page.getByRole("link", { name: "Preview", exact: true }).click();
  await page.getByRole("button", { name: "Preview", exact: true }).click();
  await expect(page.getByRole("heading", { name: /Input version 2, 3 of 3 rows sampled/ })).toBeVisible();
  await expect(page.getByRole("table", { name: "Preview rows" }).getByRole("row")).toHaveCount(2);
  await expect(page.getByRole("table", { name: "Preview rows" })).toContainText("东华精密");

  await page.getByRole("link", { name: "Details", exact: true }).click();
  await act(page, "Publish");
  await expect(metadata(page, "Updated")).toContainText("app:build");
  await act(page, "Run now");
  await ran(page, "苏州客户", "v2 → v1");
});
