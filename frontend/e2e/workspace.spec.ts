import { readFileSync } from "node:fs";
import { gunzipSync, gzipSync } from "node:zlib";
import { type Locator, expect, test } from "@playwright/test";
import type { Api } from "../src/host";
import { input } from "./package-inputs";
import { createWorkspace, serveCatalog, sha, startSecondHost, verifyByMailbox } from "./saas";
import { signIn, open, submit } from "./support";

test.describe.serial("workspace and admin", () => {
test("legacy links: open records and mapped views, and explain unavailable views", async ({ page }) => {
  await signIn(page);
  const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
  const response = await page.request.get("/v1/resources", {
    headers: { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant },
  });
  expect(response.ok()).toBeTruthy();
  const directory: Api.ResourceDirectory = await response.json();
  const resource = directory.resources.find((entry) => entry.type === "build.object" && entry.draft === "sales.opportunity");
  expect(resource?.id).toMatch(/^ri\./);

  await page.goto("/#/objects/sales.opportunity/OPP-001");
  await expect(page).toHaveURL("/ontology/objects/sales.opportunity/OPP-001");
  await expect(page.getByRole("heading", { level: 1, name: "冲压线改造" })).toBeVisible();

  await page.goto(`/#/object-type/${resource!.id}`);
  await expect(page).toHaveURL("/ontology/object-types/sales.opportunity");
  await expect(page.getByRole("heading", { level: 1, name: "Opportunity", exact: true })).toBeVisible();

  await page.goto("/#/dataset");
  await expect(page).toHaveURL("/data/datasets");
  await expect(page.getByRole("heading", { level: 1, name: "Datasets", exact: true })).toBeVisible();

  await page.goto("/#/apps");
  await expect(page).toHaveURL("/delivery/marketplace");
  await expect(page.getByRole("heading", { level: 1, name: "Marketplace", exact: true })).toBeVisible();

  await page.goto("/#/demo");
  await expect(page).toHaveURL("/home/overview");
  const notifications = page.getByRole("region", { name: "Notifications", exact: true });
  await expect(notifications.getByText("This legacy link has no corresponding page in the new frontend.", { exact: true })).toBeVisible();
});


test("mobile: the navigation drawer contains the application controls", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await signIn(page);
  await page.getByRole("button", { name: "Open navigation" }).click();
  const drawer = page.getByRole("dialog");
  await expect(drawer.getByRole("button", { name: "Search", exact: true })).toBeVisible();
  await expect(drawer.getByRole("button", { name: "Notifications", exact: true })).toBeVisible();
  await drawer.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Sign out", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Welcome back", exact: true })).toBeVisible();
});


test("restricted fields: a reader sees the field label and no amount", async ({ page }) => {
  await signIn(page, "user-1 · acceptance");
  await page.goto("/ontology/objects/sales.opportunity/OPP-001");
  await expect(page.getByRole("heading", { level: 1, name: "冲压线改造" })).toBeVisible();
  await expect(page.getByText("Amount", { exact: true })).toBeVisible();
  await expect(page.getByText("Cannot view", { exact: true })).toBeVisible();
  await expect(page.getByRole("spinbutton", { name: "Amount", exact: true })).toHaveCount(0);
  await expect(page.getByText("184,000", { exact: true })).toHaveCount(0);
});


test("member menu: language and appearance live in settings, sign out returns to sign-in", async ({ page }) => {
  await signIn(page, "builder-1 · acceptance");
  const settings = async (menu: string, item: string) => {
    await page.getByRole("button", { name: menu, exact: true }).click();
    await page.getByRole("menuitem", { name: item, exact: true }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();
    return dialog;
  };
  const close = async (dialog: Locator) => {
    await dialog.getByRole("button", { name: /^(Close|关闭)$/ }).first().click();
    await expect(dialog).toBeHidden();
  };

  let dialog = await settings("Account", "Settings");
  await dialog.getByRole("combobox", { name: "Language", exact: true }).click();
  await page.getByRole("option", { name: /中文/ }).click();
  await close(dialog);
  await expect(page.getByRole("button", { name: "搜索", exact: true }).first()).toBeVisible();
  await page.reload();
  await expect(page.getByRole("button", { name: "账户", exact: true })).toBeVisible();

  dialog = await settings("账户", "偏好");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    dialog.getByText("深色", { exact: true }).click(),
  ]);
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  await close(dialog);
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");

  dialog = await settings("账户", "偏好");
  await dialog.getByText("跟随系统", { exact: true }).click();
  await close(dialog);
  dialog = await settings("账户", "设置");
  await dialog.getByRole("combobox", { name: "语言", exact: true }).click();
  await page.getByRole("option", { name: "租户默认", exact: true }).click();
  await close(dialog);
  await expect(page.getByRole("button", { name: "Account", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Sign out", exact: true }).click();
  await expect(page.getByRole("button", { name: "admin-1", exact: true })).toBeVisible();
});


test("vocabulary: a workspace translation wins over the shipped one and reverts", async ({ page }) => {
  await signIn(page);
  await open(page, "Admin", "Language and vocabulary");
  await page.getByRole("textbox", { name: "Search this list" }).fill("Opportunity");
  await page.getByRole("textbox", { name: "Search this list" }).press("Enter");
  const row = page.getByRole("row").filter({ hasText: "Types and fields" }).filter({ has: page.getByRole("cell", { name: "Opportunity", exact: true }) });
  await expect(row).toContainText("Missing");
  await row.getByRole("cell").nth(1).click();
  await row.getByRole("cell").nth(1).click();
  await row.getByRole("textbox").fill("商机");
  await row.getByRole("textbox").press("Enter");
  await expect(row).toContainText("商机");
  await expect(row).toContainText("Overridden");
  await expect(row).toContainText("This workspace");
  await row.getByRole("cell", { name: "Opportunity", exact: true }).click();
  await page.getByRole("button", { name: "Revert to the shipped translation", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Revert to the shipped translation", exact: true }).click();
  await expect(row).toContainText("Missing");

  const started = page.waitForEvent("download");
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Export as CSV", exact: true }).click();
  const exported = readFileSync((await (await started).path())!, "utf8");
  expect(exported).toContain("Opportunity");
  expect(exported).not.toContain("Budget approved");

  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Import", exact: true }).click();
  const wizard = page.getByRole("dialog", { name: "Import · Language and vocabulary", exact: true });
  await wizard.locator('input[type="file"]').setInputFiles({
    name: "words.csv",
    mimeType: "text/csv",
    buffer: Buffer.from("Text,Translation\nOpportunity,销售商机\n,缺失原文\n", "utf8"),
  });
  await expect(wizard.getByText("2 records", { exact: true })).toBeVisible();
  await wizard.getByRole("button", { name: "Continue", exact: true }).click();
  await wizard.getByRole("button", { name: "Continue", exact: true }).click();
  await expect(wizard.getByText("1 can be imported · 1 need fixing", { exact: true })).toBeVisible();
  await wizard.getByRole("textbox", { name: "Text · Row 2", exact: true }).fill("Customer");
  await wizard.getByRole("button", { name: "Check", exact: true }).click();
  await expect(wizard.getByText("2 can be imported · 0 need fixing", { exact: true })).toBeVisible();
  await wizard.getByRole("button", { name: "Import 2", exact: true }).click();
  await expect(wizard.getByText("2 records imported", { exact: true })).toBeVisible();
  await wizard.getByRole("button", { name: "Done", exact: true }).click();
  await expect(wizard).toBeHidden();
  await expect(row).toContainText("销售商机");
  await expect(row).toContainText("Overridden");
  await row.getByRole("cell", { name: "Opportunity", exact: true }).click();
  await page.getByRole("button", { name: "Revert to the shipped translation", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Revert to the shipped translation", exact: true }).click();
  await expect(row).toContainText("Missing");
});


test("tenants: switching keeps the entry and replaces what the page shows", async ({ page }) => {
  await signIn(page);
  await open(page, "Ontology", "Object types");
  const opportunity = page.getByRole("row").filter({ has: page.getByRole("cell", { name: "sales.opportunity", exact: true }) });
  await expect(opportunity).toBeVisible();
  const tenant = async (from: string, to: string) => {
    await page.getByRole("navigation", { name: "Primary navigation" }).getByRole("button", { name: from, exact: true }).click();
    await page.getByRole("group", { name: "Switch workspace" }).getByRole("menuitem", { name: to }).click();
  };

  await tenant("星河科技", "远山实业");
  await expect(page).toHaveURL(/\/ontology\/object-types$/);
  await expect(page.getByRole("navigation", { name: "Primary navigation" }).getByRole("button", { name: "远山实业", exact: true })).toBeVisible();
  await expect(opportunity).toHaveCount(0);

  await tenant("远山实业", "星河科技");
  await expect(opportunity).toBeVisible();
});

test("tenants: a host administrator creates a workspace from the switcher", async ({ page }) => {
  await signIn(page);
  const id = `ws-${Date.now().toString(36)}`;
  await page.getByRole("navigation", { name: "Primary navigation" }).getByRole("button", { name: "星河科技", exact: true }).click();
  await page.getByRole("menuitem", { name: "New workspace", exact: true }).click();
  await expect(page).toHaveURL(/\/host\/tenants$/);
  await page.getByRole("button", { name: "New workspace", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "New workspace" });
  await dialog.getByLabel("Workspace ID").fill("1bad");
  await expect(dialog.getByRole("button", { name: "Create", exact: true })).toBeDisabled();
  await dialog.getByLabel("Workspace ID").fill(id);
  await dialog.getByLabel("Name").fill("Bluestone trial");
  await dialog.getByLabel("First administrator").fill("dana@example.com");
  await dialog.getByRole("button", { name: "Create", exact: true }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole("heading", { level: 3, name: id, exact: true })).toBeVisible();
});


test("tenants: add existing accounts in bulk and invite new users independently", async ({ page }) => {
  await signIn(page);
  const tag = Date.now().toString(36);
  const people = ["alpha", "beta"].map((name) => ({ id: `cross-${name}-${tag}`, email: `${name}-${tag}@example.com`, name: `Cross ${name} ${tag}` }));
  const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
  for (const person of people) {
    await submit(page, "platform.member.add", "platform.member", person.id, { subject: `user:${person.email}` });
    await submit(page, "platform.profile.update", "platform.profile", person.id, { displayName: person.name, email: person.email });
    await submit(page, "platform.member.grant", "platform.member", person.id, { app: "build", role: "builder" });
  }
  const directory = async (tenant: string) => {
    const response = await page.request.get("/v1/members", { headers: { authorization: `Bearer ${session.token}`, "platform-tenant": tenant } });
    expect(response.ok()).toBeTruthy();
    return await response.json() as Api.MemberView[];
  };
  await page.getByRole("navigation", { name: "Primary navigation" }).getByRole("button", { name: "星河科技", exact: true }).click();
  await page.getByRole("group", { name: "Switch workspace" }).getByRole("menuitem", { name: "远山实业" }).click();
  await page.goto("/admin/members");
  await page.getByRole("button", { name: "Add existing accounts", exact: true }).click();
  const add = page.getByRole("dialog", { name: "Add existing accounts" });
  await add.getByRole("combobox", { name: "Source workspace" }).click();
  await page.getByRole("option", { name: "星河科技", exact: true }).click();
  await add.getByRole("textbox", { name: "Search accounts" }).fill(tag);
  for (const person of people) await add.getByRole("checkbox", { name: `${person.name} · ${person.email}` }).check();
  await add.getByRole("button", { name: "Add accounts", exact: true }).click();
  await expect(add).toBeHidden({ timeout: 30_000 });
  const after = await directory("publisher");
  for (const person of people) {
    const copied = after.find((member) => member.subjects.includes(`user:${person.email}`));
    expect(copied?.profile.displayName).toBe(person.name);
    expect(copied?.roles).toEqual({});
    expect(copied?.status || "active").toBe("active");
    const original = (await directory("acceptance")).find((member) => member.id === person.id);
    expect(original?.roles.build).toBe("builder");
  }
  await page.getByRole("button", { name: "Add existing accounts", exact: true }).click();
  await add.getByRole("textbox", { name: /^Email/ }).fill(people[0].email);
  await expect(add.getByRole("button", { name: "Add accounts", exact: true })).toBeDisabled();
  await add.getByRole("button", { name: "Cancel", exact: true }).click();
  await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
  const invite = page.getByRole("dialog", { name: "Invite colleague" });
  const invitedEmail = `invite-${tag}@example.com`;
  await invite.getByRole("textbox", { name: /^Customer account/ }).fill(invitedEmail);
  await invite.getByRole("combobox", { name: "Application", exact: true }).click();
  await page.getByRole("option", { name: "None", exact: true }).click();
  await invite.getByRole("button", { name: "Invite", exact: true }).click();
  await expect(invite).toBeHidden({ timeout: 30_000 });
  const invited = (await directory("publisher")).find((member) => member.subjects.includes(`user:${invitedEmail}`));
  expect(invited?.status).toBe("invited");
  expect(invited?.roles).toEqual({});
});

test("sign-in: a work account signs in by password or single sign-on and lands where it was", async ({ page }) => {
  await page.route("**/v1/sign-in", (route) => route.fulfill({ json: { issuer: new URL("/auth/v1/", page.url()).href, client: "platform-web" } }));
  await page.route("**/auth/v1/oidc/token", (route) => {
    const form = new URLSearchParams(route.request().postData() ?? "");
    const refused = form.get("grant_type") === "password" ? form.get("password") !== "right" : !form.get("code_verifier") || form.get("code") !== "granted";
    return route.fulfill(refused ? { status: 400, json: { error: "invalid_grant" } } : { json: { access_token: "admin", token_type: "Bearer" } });
  });
  await page.route("**/auth/v1/oidc/authorize?*", (route) => {
    const asked = new URL(route.request().url()).searchParams;
    return route.fulfill({ status: 302, headers: { location: `${asked.get("redirect_uri")}?code=granted&state=${asked.get("state")}` } });
  });
  const objectTypes = page.getByRole("heading", { name: "Object types", exact: true });

  await page.goto("/ontology/object-types");
  await page.getByRole("textbox", { name: "Email" }).fill("admin@platform.test");
  await page.getByLabel("Password").fill("wrong");
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(page.getByText("The email or password is not right.").first()).toBeVisible();
  await page.getByLabel("Password").fill("right");
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(objectTypes).toBeVisible();
  await expect(page).toHaveURL(/\/ontology\/object-types$/);

  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Sign out", exact: true }).click();
  await page.goto("/#/object-type");
  await page.getByRole("button", { name: "Continue with single sign-on", exact: true }).click();
  await expect(objectTypes).toBeVisible();
  await expect(page).toHaveURL(/\/ontology\/object-types$/);
});


test("settings: the profile is edited in place and the member menu follows", async ({ page }) => {
  await signIn(page, "user-1 · acceptance");
  const openSettings = async () => {
    await page.getByRole("button", { name: "Account", exact: true }).click();
    await page.getByRole("menuitem", { name: "Profile", exact: true }).click();
    return page.getByRole("dialog", { name: "Settings" });
  };
  let settings = await openSettings();
  const name = settings.getByRole("textbox", { name: "Display name", exact: true });
  const before = await name.inputValue();
  await name.fill("Dana W.");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    name.press("Enter"),
  ]);
  await settings.getByRole("navigation", { name: "Settings sections" }).getByText("Login & security", { exact: true }).click();
  await expect(settings.getByText("This session", { exact: true })).toBeVisible();
  await expect(settings.getByRole("button", { name: "Sign out others", exact: true })).toBeDisabled();
  await settings.getByRole("button", { name: "Close", exact: true }).click();

  await page.getByRole("button", { name: "Account", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: /Dana W\./ })).toBeVisible();
  await page.keyboard.press("Escape");

  settings = await openSettings();
  await settings.getByRole("textbox", { name: "Display name", exact: true }).fill(before);
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    settings.getByRole("textbox", { name: "Display name", exact: true }).press("Enter"),
  ]);
  await settings.getByRole("button", { name: "Close", exact: true }).click();
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: new RegExp(before || "user-1") })).toBeVisible();
});


test("entries: record types open as lists and dropped entries are gone from the menu", async ({ page }) => {
  await signIn(page);
  for (const [app, entry] of [["Logic", "Automations"], ["Apps", "Object views"], ["AI", "Evaluations"]]) {
    await open(page, app, entry);
    await expect(page.getByRole("heading", { level: 1, name: entry, exact: true })).toBeVisible();
  }
  const menu = page.getByRole("navigation", { name: "Primary navigation" });
  await page.getByRole("link", { name: "Home" }).click();
  await expect(menu.getByRole("link", { name: "Recent", exact: true })).toHaveCount(0);
  await page.getByRole("link", { name: "Apps" }).click();
  await expect(menu.getByRole("link", { name: "Templates", exact: true })).toHaveCount(0);
  await page.getByRole("link", { name: "Delivery", exact: true }).click();
  await expect(page).toHaveURL(/\/delivery\/marketplace$/);
  await expect(page.getByRole("heading", { level: 1, name: "Marketplace", exact: true })).toBeVisible();
  await page.getByRole("link", { name: "Admin", exact: true }).click();
  await expect(page).toHaveURL(/\/admin\/members$/);
  await expect(page.getByRole("heading", { level: 1, name: "Members", exact: true })).toBeVisible();
});


test("reads: knowledge search, audit pagination and marking lifecycle", async ({ page }) => {
  await signIn(page);
  const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
  const headers = { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant };
  const initial = await page.request.get("/v1/audit?limit=101", { headers });
  expect(initial.ok()).toBeTruthy();
  const audit = await initial.json() as Api.AuditPage;
  for (let index = audit.entries.length; index < 101; index += 1) {
    expect((await page.request.get("/v1/audit?limit=1", { headers })).ok()).toBeTruthy();
  }

  const main = page.getByRole("main");
  await open(page, "AI", "Knowledge");
  const knowledgeSearch = main.getByRole("textbox", { name: "Search this list", exact: true });
  await knowledgeSearch.fill("retrofit");
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/knowledge?q=retrofit") && response.ok()),
    knowledgeSearch.press("Enter"),
  ]);
  await expect(main.getByRole("table").or(main.getByText("No matches")).first()).toBeVisible();

  await open(page, "Operations", "Audit");
  await expect(page.getByText("100+", { exact: true })).toBeVisible();
  await page.getByRole("region", { name: "Records" }).evaluate((node) => node.scrollTo(0, node.scrollHeight));
  await expect(page.getByText("100+", { exact: true })).toHaveCount(0);
  await expect.poll(async () => Number.parseInt((await page.getByRole("group", { name: "Filter", exact: true }).getByText(/^\d+\+?$/).textContent()) ?? "", 10)).toBeGreaterThan(100);

  await open(page, "Admin", "Markings");
  await page.getByRole("button", { name: "New", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("textbox", { name: /^Marking title/ }).fill("Trunk marking");
  await dialog.getByRole("button", { name: "Save marking", exact: true }).click();
  await expect(dialog).toHaveCount(0);
  const markingRow = main.getByRole("row").filter({ hasText: "Trunk marking" });
  await markingRow.getByRole("button", { name: "Archive", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Archive", exact: true }).click();
  await expect(main.getByRole("row").filter({ hasText: "Trunk marking" })).toContainText("Archived");
});


test("teams: create a team with two members, open it and remove it", async ({ page }) => {
  await signIn(page);
  await open(page, "Admin", "Teams");
  await page.getByRole("button", { name: "New", exact: true }).first().click();
  const form = page.getByRole("dialog");
  await form.getByRole("textbox", { name: /^Team name/ }).fill("Trunk review team");
  const members = form.getByRole("button", { name: /^Members/ });
  await members.click();
  const options = page.getByRole("listbox");
  await options.getByRole("option", { name: /韩奥/ }).click();
  await options.getByRole("option", { name: /田雪/ }).click();
  await page.keyboard.press("Escape");
  await form.getByRole("button", { name: "Save team", exact: true }).click();
  await expect(form).toBeHidden();

  const team = page.getByRole("row").filter({ hasText: "Trunk review team" });
  await expect(team).toContainText("韩奥");
  await expect(team).toContainText("田雪");
  await team.getByRole("button", { name: "Edit", exact: true }).click();
  await expect(form).toBeVisible();
  await form.getByRole("button", { name: "Cancel", exact: true }).click();
  await team.getByRole("button", { name: "Remove", exact: true }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Remove", exact: true }).click();
  await expect(team).toHaveCount(0);
});


test("trees: the organization rolls people up its units and a trace opens to its steps", async ({ page }) => {
  await signIn(page);
  const main = page.getByRole("main");
  await open(page, "Admin", "Organization");
  await expect(main.getByRole("row").filter({ hasText: "Acme Industries" })).toContainText("14");
  const sales = main.getByRole("row").filter({ hasText: /^Sales\s*department/ });
  await expect(sales).toContainText("8");
  await expect(main.getByRole("row").filter({ hasText: "Sales North" })).toHaveCount(0);
  await sales.click();
  await page.keyboard.press("ArrowRight");
  await expect(main.getByRole("row").filter({ hasText: "Sales North" })).toContainText("3");
  await page.getByRole("radio", { name: "Sites" }).click();
  await expect(main.getByRole("row").filter({ hasText: /^Operations/ })).toContainText("6");

  await open(page, "Operations", "Traces");
  const traces = main.getByRole("row").filter({ hasText: /^GET / });
  await expect(traces.first()).toBeVisible();
  const before = await main.getByRole("row").count();
  await traces.first().click();
  await page.keyboard.press("ArrowRight");
  await expect.poll(() => main.getByRole("row").count()).toBeGreaterThan(before);
  await expect(main.getByRole("row").filter({ hasText: "Request completed" }).first()).toBeVisible();
});


test("dashboards: metrics and health show their blocks", async ({ page }) => {
  await signIn(page);
  const main = page.getByRole("main");

  await open(page, "Operations", "Metrics");
  await expect(main.getByRole("heading", { level: 1, name: "Metrics", exact: true })).toBeVisible();
  await expect(main.getByRole("heading", { name: "Requests", exact: true })).toBeVisible();

  await open(page, "Operations", "Health");
  await expect(main.getByRole("heading", { level: 1, name: "Health", exact: true })).toBeVisible();
  await expect(main.getByRole("heading", { name: "Failed work", exact: true })).toBeVisible();
  await expect(main.getByRole("heading", { name: "Readiness", exact: true })).toBeVisible();
});


test("settings: an app's setting changes in place and survives a reload", async ({ page }) => {
  await signIn(page);
  await open(page, "Admin", "Settings");
  await expect(page.getByRole("heading", { level: 1, name: "Settings", exact: true })).toBeVisible();
  await page.getByRole("main").getByRole("button", { name: "Agent Studio", exact: true }).click();
  await expect(page.getByRole("heading", { level: 2, name: "Agent Studio", exact: true })).toBeVisible();
  const days = page.getByRole("textbox", { name: "Days transcripts are kept" });
  const saved = () => page.waitForResponse((response) => response.url().endsWith("/v1/submissions"));
  await expect(days).not.toHaveValue("");
  const before = await days.inputValue();
  await days.fill("45");
  await Promise.all([saved(), days.press("Enter")]);
  await page.reload();
  await page.getByRole("main").getByRole("button", { name: "Agent Studio", exact: true }).click();
  await expect(days).toHaveValue("45");
  await days.fill(before);
  await Promise.all([saved(), days.press("Enter")]);
});


test("tokens and AI: issue a token shown once, revoke it, set and remove an AI limit, and read AI usage", async ({ page }) => {
  await signIn(page);
  await open(page, "Admin", "Personal tokens");
  await page.getByRole("button", { name: "Issue token" }).first().click();
  const issue = page.getByRole("dialog", { name: "Issue personal token" });
  await issue.getByRole("textbox", { name: "Name" }).fill("Nightly export");
  await issue.getByRole("button", { name: "Create" }).click();
  const shown = page.getByRole("dialog", { name: "Issue personal token" });
  await expect(shown.getByText("Copy it now")).toBeVisible();
  await expect(shown.getByText(/^pat_/)).toBeVisible();
  await shown.getByRole("button", { name: "Done" }).click();
  const token = page.getByRole("row", { name: /Nightly export/ });
  await token.click();
  await page.getByRole("button", { name: "Revoke personal token" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Revoke personal token" }).click();
  await expect(token).toHaveCount(0);

  await open(page, "Admin", "AI limits");
  await page.getByRole("button", { name: "Set limit" }).first().click();
  const limit = page.getByRole("dialog", { name: "Set AI limit" });
  await limit.getByRole("combobox", { name: "Member" }).click();
  await page.getByRole("option", { name: /王丹/ }).click();
  await limit.getByRole("spinbutton", { name: "Tokens a day" }).fill("50000");
  await limit.getByRole("button", { name: "Create" }).click();
  const row = page.getByRole("row", { name: /50000/ });
  await expect(row).toBeVisible();
  await row.click();
  await page.getByRole("button", { name: "Remove AI limit" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Remove AI limit" }).click();
  await expect(row).toHaveCount(0);

  await open(page, "Admin", "AI usage");
  await expect(page.getByRole("heading", { level: 1, name: "AI usage", exact: true })).toBeVisible();
});

test("menu: representative entries from data, operations and administration open their pages", async ({ page }) => {
  await signIn(page);
  for (const [app, entry] of [["Data", "Datasets"], ["Operations", "Health"], ["Admin", "Members"]]) {
    await open(page, app, entry);
    await expect(page.getByRole("heading", { level: 1, name: entry, exact: true })).toBeVisible();
  }
});

});


test("people: a person gets a sign-in account and shows what an application attaches to them", async ({ page }) => {
  await signIn(page);
  const suffix = Date.now().toString(36);
  const person = `Trunk Person ${suffix}`;
  const object = `profile${suffix}`;
  await submit(page, "enterprise.element.add", "enterprise.element", `person-${suffix}`, { stereotype: "ActualPerson", name: person });
  await submit(page, "build.object.create", "build.object", `PROFILE-${suffix}`, {
    project: "sales", name: object, title: "Staff profile", plural: "Staff profiles", extends: "enterprise.element", display: "skill",
    fields: [
      { name: "base", title: "Person", type: "reference", ref: "enterprise.element", stereotype: "ActualPerson", required: true },
      { name: "skill", title: "Main skill", type: "text", search: true },
    ],
    access: [{ role: "user", read: "all", create: true, edit: true }],
  });
  await submit(page, "build.object.publish", "build.object", `PROFILE-${suffix}`, {});
  await submit(page, `sales.${object}.create`, `sales.${object}`, "P1", { base: `person-${suffix}`, skill: "Welding" });

  const main = page.getByRole("main");
  await open(page, "Admin", "People");
  await main.getByRole("row").filter({ hasText: person }).getByRole("link", { name: person }).click();
  await expect(page.getByRole("heading", { level: 1, name: person })).toBeVisible();
  await expect(main.getByRole("heading", { name: "Staff profile" })).toBeVisible();
  await expect(main.getByText("Welding", { exact: true })).toBeVisible();

  await main.getByRole("combobox", { name: "Account that signs in as this person" }).click();
  await page.getByRole("option", { name: /系统管理员/ }).click();
  await main.getByRole("button", { name: "Link account", exact: true }).click();
  await expect(main.getByRole("button", { name: "Unlink account", exact: true })).toBeVisible();

  await open(page, "Admin", "People");
  await expect(main.getByRole("row").filter({ hasText: person })).toContainText("系统管理员");
});


test("capabilities: binding a capability contract makes dependent entries appear and unbinding hides them", async ({ page }) => {
  await signIn(page);
  const suffix = Date.now().toString(36);
  const contractName = `trunkcall.${suffix}`;
  const contractId = `${contractName}/1`;
  const secondContract = contractName + "/2";
  const providerObj = `phone${suffix}`;
  const callerObj = `caller${suffix}`;
  const callerType = `sales.${callerObj}`;

  await submit(page, "build.object.create", "build.object", `PHONE-${suffix}`, {
    project: "sales",
    name: providerObj,
    title: "Trunk Phone",
    plural: "Trunk Phones",
    display: "number",
    fields: [{ name: "number", title: "Number", type: "text", required: true }],
    protocols: [{ name: contractName, version: 1, actions: { dial: "edit" } }],
    access: [{ role: "user", read: "all", create: true, edit: true }],
  });
  await submit(page, "build.object.publish", "build.object", `PHONE-${suffix}`, {});

  const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
  const headers = { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant };
  const protoResp = await page.request.get("/v1/protocols", { headers });
  expect(protoResp.ok()).toBeTruthy();
  const protoList = (await protoResp.json()) as Api.ProtocolInfo[];
  const seeded = protoList.find((entry) => entry.id === contractId);
  const dialPayload = seeded?.contract?.Actions?.[0]?.payload ?? [];

  await submit(page, "build.contract.create", "build.contract", `CONTRACT-${suffix}`, {
    project: "sales",
    name: contractName,
    major: 1,
    title: `Trunk Call ${suffix}`,
    description: "Capability contract created by trunk verification.",
    actions: [{ name: "dial", title: "Dial", payload: dialPayload }],
  });
  await submit(page, "build.contract.publish", "build.contract", `CONTRACT-${suffix}`, {});

  await submit(page, "build.object.create", "build.object", "PHONE2-" + suffix, {
    project: "sales", name: "phone2" + suffix, title: "Trunk Phone V2", plural: "Trunk Phones V2", display: "number",
    fields: [{ name: "number", title: "Number", type: "text", required: true }],
    protocols: [{ name: contractName, version: 2, actions: { dial: "edit" } }],
    access: [{ role: "user", read: "all", create: true, edit: true }],
  });
  await submit(page, "build.object.publish", "build.object", "PHONE2-" + suffix, {});
  await submit(page, "build.contract.create", "build.contract", "CONTRACT2-" + suffix, {
    project: "sales", name: contractName, major: 2, title: "Trunk Call " + suffix,
    actions: [{ name: "dial", title: "Dial", payload: dialPayload }],
  });
  await submit(page, "build.contract.publish", "build.contract", "CONTRACT2-" + suffix, {});

  await submit(page, "build.object.create", "build.object", `CALLER-${suffix}`, {
    project: "sales",
    name: callerObj,
    title: "Trunk Caller",
    plural: "Trunk Callers",
    display: "title",
    fields: [
      { name: "title", title: "Title", type: "text", required: true, search: true },
      { name: "note", title: "Note", type: "text" },
    ],
    states: [{ name: "open", title: "Open", tone: "info" }],
    access: [{ role: "user", read: "all", create: true, edit: true }],
  });
  await submit(page, "build.actiontype.create", "build.actiontype", `DIAL-${suffix}`, {
    project: "sales",
    name: `${callerType}.placecall`,
    object: callerType,
    definition: {
      name: "placecall",
      title: "Place call",
      from: ["open"],
      roles: ["builder"],
      uses: [`${contractId}#dial`],
      transaction: {
        subject: callerType,
        steps: [
          {
            name: "mark",
            kind: "update",
            target: { type: callerType, id: "$subject" },
            changes: [{ field: "note", expr: { kind: "text", lit: { value: "dialed" } } }],
          },
        ],
      },
    },
  });
  await submit(page, "build.actiontype.publish", "build.actiontype", `DIAL-${suffix}`, {});
  await submit(page, "build.object.publish", "build.object", `CALLER-${suffix}`, {});
  await submit(page, `${callerType}.create`, callerType, "CALL-1", { title: `Lead ${suffix}` });

  const main = page.getByRole("main");
  await open(page, "Admin", "Capabilities");
  const row = main.getByRole("row").filter({ hasText: contractId });
  const row2 = main.getByRole("row").filter({ hasText: secondContract });
  await expect(row2).toContainText("Not enabled");
  await expect(row).toContainText("Not enabled");

  await page.goto(`/ontology/objects/${encodeURIComponent(callerType)}/CALL-1`);
  await expect(page.getByRole("heading", { level: 1, name: `Lead ${suffix}` })).toBeVisible();
  await expect(page.getByRole("button", { name: "Place call", exact: true })).toHaveCount(0);

  await open(page, "Admin", "Capabilities");
  await row.getByRole("link", { name: `Trunk Call ${suffix}`, exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: `Trunk Call ${suffix} · v1`, exact: true })).toBeVisible();
  await expect(main.getByText("This capability is not enabled yet", { exact: true })).toBeVisible();
  await main.getByRole("button", { name: "Enable Build", exact: true }).click();
  await expect(main.getByText(/Currently provided by Build/)).toBeVisible();

  await page.goto("/admin/capabilities/" + encodeURIComponent(secondContract));
  await expect(page.getByRole("heading", { level: 1, name: "Trunk Call " + suffix + " · v2", exact: true })).toBeVisible();
  await main.getByRole("button", { name: "Enable Build", exact: true }).click();
  await expect(main.getByText(/Currently provided by Build/)).toBeVisible();
  await page.goto(`/ontology/objects/${encodeURIComponent(callerType)}/CALL-1`);
  await expect(page.getByRole("button", { name: "Place call", exact: true })).toBeVisible();

  await page.goto(`/admin/capabilities/${encodeURIComponent(contractId)}`);
  await main.getByRole("button", { name: "Disable", exact: true }).click();
  const confirm = page.getByRole("alertdialog");
  await expect(confirm).toBeVisible();
  await confirm.getByRole("button", { name: "Disable", exact: true }).click();
  await expect(main.getByText("This capability is not enabled yet", { exact: true })).toBeVisible();
  await page.goto("/admin/capabilities/" + encodeURIComponent(secondContract));
  await expect(main.getByText(/Currently provided by Build/)).toBeVisible();

  await page.goto(`/ontology/objects/${encodeURIComponent(callerType)}/CALL-1`);
  await expect(page.getByRole("heading", { level: 1, name: `Lead ${suffix}` })).toBeVisible();
  await expect(page.getByRole("button", { name: "Place call", exact: true })).toHaveCount(0);
});


test("navigation: two-level collapsible groups, note page, deep link, and role pruning", async ({ page }) => {
  await signIn(page);
  await submit(page, "build.app.create", "build.app", "APP-OPSGUIDE", {
    name: "opsguide",
    title: "Ops Guide",
    pages: [],
    groups: [
      {
        id: "daily",
        title: "Daily",
        entries: [
          { kind: "note", id: "welcome", title: "Start here", body: "Welcome to the operations guide." },
        ],
        groups: [
          {
            id: "guides",
            title: "Guides",
            collapsed: true,
            entries: [
              { kind: "note", id: "sop", title: "Standard checklist", body: "Check every item before dispatch." },
            ],
          },
          {
            id: "admin-only",
            title: "Admin only",
            roles: ["builder"],
            entries: [
              { kind: "note", id: "builder-sop", title: "Builder guide", body: "Only builders see this." },
            ],
          },
        ],
      },
    ],
  });
  await submit(page, "build.app.publish", "build.app", "APP-OPSGUIDE", {}, 1);

  await page.goto("/opsguide/welcome");
  await expect(page.getByRole("heading", { level: 1, name: "Start here" })).toBeVisible();
  await expect(page.getByText("Welcome to the operations guide.")).toBeVisible();

  const nav = page.getByRole("navigation", { name: "Primary navigation" });
  await expect(nav.getByRole("button", { name: "Guides", exact: true })).toBeVisible();
  await expect(nav.getByRole("button", { name: "Admin only", exact: true })).toBeVisible();
  await expect(nav.getByRole("link", { name: "Standard checklist" })).toHaveCount(0);

  await page.goto("/opsguide/sop");
  await expect(page.getByRole("heading", { level: 1, name: "Standard checklist" })).toBeVisible();
  await expect(page.getByText("Check every item before dispatch.")).toBeVisible();
  await expect(nav.getByRole("link", { name: "Standard checklist" })).toBeVisible();

  await page.goto("/opsguide/welcome");
  await expect(nav.getByRole("link", { name: "Standard checklist" })).toHaveCount(0);
  await nav.getByRole("button", { name: "Guides", exact: true }).click();
  await expect(nav.getByRole("link", { name: "Standard checklist" })).toBeVisible();
  await page.reload();
  await expect(nav.getByRole("link", { name: "Standard checklist" })).toBeVisible();

  await signIn(page, "user-1 · acceptance");
  await page.goto("/opsguide/welcome");
  await expect(page.getByRole("heading", { level: 1, name: "Start here" })).toBeVisible();
  await expect(nav.getByRole("button", { name: "Guides", exact: true })).toBeVisible();
  await expect(nav.getByRole("button", { name: "Admin only", exact: true })).toHaveCount(0);
});


test("workspace settings: manage members, roles and invitations, and protect the last administrator", async ({ browser }) => {
  const ctx = await browser.newContext();
  const page = await ctx.newPage();
  try {
    const tag = Date.now().toString(36);
    const adminEmail = `selfadmin-${tag}@example.test`;
    const wsId = `self-${tag}`;

    await page.goto("/signup");
    await page.getByRole("textbox", { name: "Work email", exact: true }).fill(adminEmail);
    await page.getByRole("button", { name: "Send verification code", exact: true }).click();
    await expect(page.getByRole("textbox", { name: "Verification code", exact: true })).toBeVisible();
    const mailRes = await page.request.get(`/v1/dev/mailbox?to=${encodeURIComponent(adminEmail)}`);
    expect(mailRes.ok()).toBe(true);
    const letters = (await mailRes.json()) as { text: string }[];
    const code = letters.at(-1)!.text.match(/\b(\d{6})\b/)![1];
    await page.getByRole("textbox", { name: "Verification code", exact: true }).fill(code);
    await page.getByRole("button", { name: "Verify and continue", exact: true }).click();

    await expect(page.getByRole("heading", { level: 1, name: "Create workspace", exact: true })).toBeVisible();
    await page.getByRole("textbox", { name: /^Workspace name/ }).fill("自管工作区");
    await page.getByRole("textbox", { name: "Workspace URL", exact: true }).fill(wsId);
    await page.getByRole("combobox", { name: "Default language", exact: true }).click();
    await page.getByRole("option", { name: "English", exact: true }).click();
    await page.getByRole("button", { name: "Continue", exact: true }).click();
    await page.getByRole("radio", { name: /^Blank workspace/ }).click();
    await page.getByRole("button", { name: "Continue", exact: true }).click();
    await page.getByRole("button", { name: "Create workspace", exact: true }).click();

    await expect(page.getByRole("link", { name: "Admin", exact: true })).toBeVisible({ timeout: 30_000 });
    await open(page, "Admin", "Settings");
    await page.getByRole("main").getByRole("button", { name: "Members & invitations", exact: true }).click();
    await expect(page.getByRole("heading", { level: 2, name: "Members & invitations", exact: true })).toBeVisible();

    await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
    const inviteDialog = page.getByRole("dialog", { name: "Invite colleague" });
    const colleagueEmail = `colleague-${tag}@example.test`;
    await inviteDialog.getByRole("textbox", { name: /^Customer account/ }).fill(colleagueEmail);
    await inviteDialog.getByRole("combobox", { name: "Application", exact: true }).click();
    await page.getByRole("option", { name: "None", exact: true }).click();
    await inviteDialog.getByRole("button", { name: "Invite", exact: true }).click();
    await expect(inviteDialog).toBeHidden({ timeout: 30_000 });

    await expect(page.getByText(colleagueEmail)).toBeVisible();
    await page.getByRole("button", { name: "Revoke invitation", exact: true }).click();
    await expect(page.getByText(colleagueEmail)).toHaveCount(0);

    await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
    await expect(inviteDialog).toBeVisible();
    await inviteDialog.getByRole("radio", { name: "Invite link", exact: true }).click();
    await inviteDialog.getByRole("textbox", { name: /^Link note/ }).fill("Settings link");
    await inviteDialog.getByRole("button", { name: "Create invite link", exact: true }).click();
    await expect(inviteDialog.getByRole("textbox", { name: "Invite link URL", exact: true })).toHaveValue(/\/signup\?invite=inv_/);
    await inviteDialog.getByRole("button", { name: "Close", exact: true }).first().click();

    await expect(page.getByText("Settings link", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Revoke link", exact: true }).click();
    await expect(page.getByText("Settings link", { exact: true })).toHaveCount(0);

    await page.getByRole("button", { name: "Manage roles", exact: true }).first().click();
    await page.getByRole("button", { name: "Revoke", exact: true }).first().click();
    await expect(page.getByText("A workspace must retain an administrator.").first()).toBeVisible();

    await page.getByRole("button", { name: "Remove member", exact: true }).first().click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Remove member", exact: true }).click();
    await expect(page.getByText("A workspace must retain an administrator.").first()).toBeVisible();

    const session = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
    await submit(page, "platform.member.add", "platform.member", `helper-${tag}`, { subject: `user:helper-${tag}@example.test` });
    await page.reload();
    await page.getByRole("main").getByRole("button", { name: "Members & invitations", exact: true }).click();
    const helperRow = page.getByRole("listitem").filter({ hasText: `helper-${tag}` });
    await expect(helperRow).toBeVisible();
    await helperRow.getByRole("button", { name: "Manage roles", exact: true }).click();
    await page.getByRole("combobox", { name: "Application", exact: true }).click();
    await page.getByRole("option", { name: "Build", exact: true }).click();
    await page.getByRole("button", { name: "Grant role", exact: true }).click();
    await expect(page.getByText(/Build ·/)).toBeVisible();
    await helperRow.getByRole("button", { name: "Remove member", exact: true }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Remove member", exact: true }).click();
    await expect(helperRow).toHaveCount(0);
    expect(session.tenant).toBe(wsId);
  } finally {
    await ctx.close();
  }
});

test("workspace portability: export workspace archive and import onto a second host with identical records, history and ledger balances", async ({ browser, baseURL }) => {
  test.setTimeout(120_000);
  const ctxA = await browser.newContext({ acceptDownloads: true });
  const pageA = await ctxA.newPage();
  let hostB: Awaited<ReturnType<typeof startSecondHost>> | null = null;
  try {
    const tag = Date.now().toString(36);
    const adminEmail = `portable-${tag}@example.test`;
    const wsId = `move-${tag}`;
    const crm = input("crm");
    const catalog = await serveCatalog("Portable test catalog", [
      { id: "crm", title: "CRM", kind: "application", stage: "preview", industries: ["general"], capabilities: ["sales"] },
      { id: "geo", title: "Places", kind: "master-data", stage: "preview", industries: ["general"], capabilities: ["operations"] },
      { id: "party", title: "Business partners", kind: "master-data", stage: "preview", industries: ["general"], capabilities: ["sales"] },
    ]);
    await pageA.goto(`/signup?library=${encodeURIComponent(catalog.url)}`);
    await verifyByMailbox(pageA, adminEmail);
    await createWorkspace(pageA, "Moved Workspace", wsId, new RegExp(`^CRM · ${crm.version}`), sha(crm.bytes));
    catalog.close();

    const meA = await pageA.evaluate(async () => {
      const session = JSON.parse(sessionStorage.getItem("platform:session")!);
      const res = await fetch("/v1/me", { headers: { Authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant } });
      return res.json() as Promise<{ principalId: string }>;
    });
    await submit(pageA, "platform.member.grant", "platform.member", meA.principalId, { app: "build", role: "builder" });
    await submit(pageA, "build.app.create", "build.app", "books", { name: "books", title: "Books" });
    await submit(pageA, "build.object.create", "build.object", "NOTEOBJ", {
      project: "books", name: "note", title: "Note",
      fields: [{ name: "title", title: "Title", type: "text", required: true }],
    });
    await submit(pageA, "build.object.publish", "build.object", "NOTEOBJ", {});
    await submit(pageA, "books.note.create", "books.note", "N-1", { title: "Draft v1" });
    await submit(pageA, "books.note.edit", "books.note", "N-1", { title: "Portable v2" }, 1);

    await submit(pageA, "build.object.create", "build.object", "LEDGEROBJ", {
      project: "books", name: "entry", title: "Entry", ledger: true,
      fields: [
        { name: "bucket", title: "Bucket", type: "text", required: true },
        { name: "qty", title: "Quantity", type: "integer", required: true },
      ],
      balances: [{ name: "balance", title: "Balance", keys: ["bucket"], measures: ["qty"] }],
    });
    await submit(pageA, "build.object.publish", "build.object", "LEDGEROBJ", {});
    await submit(pageA, "books.entry.create", "books.entry", "E-1", { bucket: "MAIN", qty: 40 });
    await submit(pageA, "books.entry.create", "books.entry", "E-2", { bucket: "MAIN", qty: -12 });

    await open(pageA, "Admin", "Settings");
    await pageA.getByRole("main").getByRole("button", { name: "Portability & lifecycle", exact: true }).click();
    await expect(pageA.getByRole("heading", { level: 2, name: "Portability & lifecycle", exact: true })).toBeVisible();
    const downloadPromise = pageA.waitForEvent("download");
    await pageA.getByRole("button", { name: "Export workspace", exact: true }).click();
    const download = await downloadPromise;
    const archivePath = await download.path();
    expect(archivePath).toBeTruthy();
    const archiveBytes = readFileSync(archivePath!);

    hostB = await startSecondHost(baseURL!);
    const ctxB = await browser.newContext({ baseURL: hostB.baseURL });
    const pageB = await ctxB.newPage();
    try {
      await pageB.goto("/signup");
      await verifyByMailbox(pageB, adminEmail, async () => {
        await expect.poll(() => hostB!.letters.length).toBeGreaterThan(0);
        return hostB!.letters.at(-1)!.match(/\b(\d{6})\b/)![1];
      });

      await expect(pageB.getByRole("button", { name: "Import workspace", exact: true })).toBeVisible();
      await pageB.getByRole("button", { name: "Import workspace", exact: true }).click();
      const importDialog = pageB.getByRole("dialog", { name: "Import workspace" });
      await expect(importDialog).toBeVisible();

      const unpacked = JSON.parse(gunzipSync(archiveBytes).toString("utf8")) as { manifestSha256: string; manifest: unknown };
      const tamperedBytes = gzipSync(Buffer.from(JSON.stringify({ ...unpacked, manifestSha256: "0".repeat(64) }), "utf8"));
      await importDialog.locator('input[type="file"]').setInputFiles({ name: `${wsId}-tampered.workspace.gz`, mimeType: "application/gzip", buffer: tamperedBytes });
      await importDialog.getByRole("button", { name: "Import workspace", exact: true }).click();
      await expect(importDialog.getByText(/manifest|sha256|checksum/i).first()).toBeVisible();

      await importDialog.locator('input[type="file"]').setInputFiles({ name: `${wsId}.workspace.gz`, mimeType: "application/gzip", buffer: archiveBytes });
      await importDialog.getByRole("button", { name: "Import workspace", exact: true }).click();
      await expect(pageB.getByRole("link", { name: "CRM", exact: true }).first()).toBeVisible({ timeout: 30_000 });

      const sessionB = await pageB.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
      expect(sessionB.tenant).toBe(wsId);

      const noteRes = await pageB.request.get(`${hostB.api}/v1/records/books.note/N-1`, {
        headers: { Authorization: `Bearer ${sessionB.token}`, "Platform-Tenant": wsId },
      });
      expect(noteRes.ok()).toBe(true);
      const noteJson = (await noteRes.json()) as { record: { title: string; revision: number }; history?: unknown[] };
      expect(noteJson.record.title).toBe("Portable v2");
      expect(noteJson.record.revision).toBe(2);

      const balRes = await pageB.request.get(`${hostB.api}/v1/records/books.entry.balance`, {
        headers: { Authorization: `Bearer ${sessionB.token}`, "Platform-Tenant": wsId },
      });
      expect(balRes.ok()).toBe(true);
      const balJson = (await balRes.json()) as { records: { bucket: string; qty: number }[] };
      expect(balJson.records).toEqual([expect.objectContaining({ bucket: "MAIN", qty: 28 })]);
    } finally {
      await ctxB.close();
    }
  } finally {
    await ctxA.close();
    await hostB?.stop();
  }
});

test("workspace deletion and restore: delete into 30-day grace period blocking sign-in and writes, then restore with data intact", async ({ page }) => {
  const tag = Date.now().toString(36).slice(-5);
  const adminEmail = `grace-${tag}@example.test`;
  const wsId = `grace-${tag}`;
  const wsName = "Grace Demo Workspace";

  const codeRes = await page.request.post("/v1/auth/email/code", {
    headers: { "content-type": "application/json" },
    data: { email: adminEmail },
  });
  expect(codeRes.ok()).toBe(true);
  const mailRes = await page.request.get(`/v1/dev/mailbox?to=${encodeURIComponent(adminEmail)}`);
  expect(mailRes.ok()).toBe(true);
  const code = ((await mailRes.json()) as { text: string }[]).at(-1)!.text.match(/\b(\d{6})\b/)![1];
  const verifyRes = await page.request.post("/v1/auth/email/verify", {
    headers: { "content-type": "application/json" },
    data: { email: adminEmail, code },
  });
  expect(verifyRes.ok()).toBe(true);
  const verified = (await verifyRes.json()) as { token: string };

  const createRes = await page.request.post("/v1/auth/workspaces", {
    headers: { authorization: `Bearer ${verified.token}`, "content-type": "application/json" },
    data: { id: wsId, name: wsName },
  });
  expect(createRes.status()).toBe(201);

  const authHeaders = { authorization: `Bearer ${verified.token}`, "platform-tenant": wsId, "content-type": "application/json" };
  const meRes = await page.request.get("/v1/me", { headers: authHeaders });
  expect(meRes.ok()).toBe(true);
  const me = (await meRes.json()) as { principalId: string };

  await page.goto("/");
  await page.evaluate(({ token, tenant }) => {
    sessionStorage.setItem("platform:session", JSON.stringify({ token, tenant }));
  }, { token: verified.token, tenant: wsId });
  await page.goto("/home/overview");
  await submit(page, "platform.member.grant", "platform.member", me.principalId, { app: "build", role: "builder" });
  await submit(page, "build.app.create", "build.app", "G-1", { name: "graceapp", title: "Grace Keep" });
  await open(page, "Admin", "Settings");
  await page.getByRole("main").getByRole("button", { name: "Portability & lifecycle", exact: true }).click();
  await expect(page.getByRole("heading", { level: 2, name: "Portability & lifecycle", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Delete workspace", exact: true }).click();
  const dlg = page.getByRole("dialog");
  await expect(dlg).toBeVisible();
  await dlg.getByRole("button", { name: "Delete workspace", exact: true }).click();

  await expect(page.getByRole("heading", { name: "Your workspaces" })).toBeVisible();
  await expect(page.getByText("Deleted workspaces")).toBeVisible();
  await expect(page.getByText(wsName)).toBeVisible();

  const blockedRes = await page.request.get("/v1/records/build.app/G-1", { headers: authHeaders });
  expect(blockedRes.status()).toBe(503);
  expect(await blockedRes.text()).toContain("TENANT_DELETED");

  await page.getByRole("button", { name: "Restore workspace", exact: true }).first().click();
  await expect(page.getByRole("navigation", { name: "Primary navigation" })).toBeVisible();

  const restoredRes = await page.request.get("/v1/records/build.app/G-1", { headers: authHeaders });
  expect(restoredRes.ok()).toBe(true);
  expect(await restoredRes.text()).toContain("Grace Keep");
});


test("multi-app shell and command palette: 11 active business apps and 80+ object types fold two-level menus, rank recent items, and reach entries or create within three keystrokes", async ({ page }) => {
  test.setTimeout(180_000);
  await page.setViewportSize({ width: 1280, height: 720 });
  const tag = Date.now().toString(36).slice(-5);
  const email = `shell11-${tag}@example.test`;
  const wsId = `shell11-${tag}`;

  const codeRes = await page.request.post("/v1/auth/email/code", {
    headers: { "content-type": "application/json" },
    data: { email },
  });
  expect(codeRes.ok()).toBe(true);
  const mailRes = await page.request.get(`/v1/dev/mailbox?to=${encodeURIComponent(email)}`);
  const code = ((await mailRes.json()) as { text: string }[]).at(-1)!.text.match(/\b(\d{6})\b/)![1];
  const verifyRes = await page.request.post("/v1/auth/email/verify", {
    headers: { "content-type": "application/json" },
    data: { email, code },
  });
  const verified = (await verifyRes.json()) as { token: string };
  const createRes = await page.request.post("/v1/auth/workspaces", {
    headers: { authorization: `Bearer ${verified.token}`, "content-type": "application/json" },
    data: { id: wsId, name: "Eleven Suite Desk" },
  });
  expect(createRes.status()).toBe(201);
  const headers = { authorization: `Bearer ${verified.token}`, "platform-tenant": wsId, "content-type": "application/json" };
  const me = (await (await page.request.get("/v1/me", { headers })).json()) as { principalId: string };

  await page.goto("/");
  await page.evaluate(({ token, tenant }) => {
    sessionStorage.setItem("platform:session", JSON.stringify({ token, tenant }));
  }, { token: verified.token, tenant: wsId });
  await page.goto("/home/overview");
  await submit(page, "platform.member.grant", "platform.member", me.principalId, { app: "build", role: "builder" });

  const suite = [
    { id: "crmx", title: "CRM Suite", count: 8 },
    { id: "salesx", title: "Sales Suite", count: 8, quote: true },
    { id: "purchx", title: "Purchasing Suite", count: 8, quote: true },
    { id: "invx", title: "Inventory Suite", count: 8 },
    { id: "qualx", title: "Quality Suite", count: 8 },
    { id: "mfgx", title: "Manufacturing Suite", count: 8 },
    { id: "acctx", title: "Accounting Suite", count: 8, extraOps: true },
    { id: "hrx", title: "HR Suite", count: 7 },
    { id: "assetsx", title: "Assets Suite", count: 7 },
    { id: "projx", title: "Projects Suite", count: 6 },
    { id: "deskx", title: "Helpdesk Suite", count: 6, subgroup: true },
  ];

  await page.evaluate(async (specs) => {
    const session = JSON.parse(sessionStorage.getItem("platform:session")!);
    const hdrs = { Authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant, "Content-Type": "application/json" };
    const [catalog, identity, declarations] = await Promise.all([
      fetch("/v1/actions", { headers: hdrs }).then((r) => r.json()),
      fetch("/v1/me", { headers: hdrs }).then((r) => r.json()),
      fetch("/v1/declarations", { headers: hdrs }).then((r) => r.json()),
    ]);
    const actionMap = new Map<string, { schemaVersion: { family: string; version: string } }>(
      catalog.map((a: { schema: string; schemaVersion: { family: string; version: string } }) => [a.schema, a]),
    );
    const authMap = new Map<string, string>(
      declarations.map((d: { dataClass: string; authorityId: string }) => [d.dataClass, d.authorityId]),
    );
    const sendSub = async (schema: string, targetType: string, targetId: string, payload: Record<string, unknown>) => {
      const action = actionMap.get(schema)!;
      const bytes = new TextEncoder().encode(JSON.stringify(payload));
      const encoded = btoa(String.fromCharCode(...bytes));
      const res = await fetch("/v1/submissions", {
        method: "POST",
        headers: { ...hdrs, "Platform-Schema-Version": action.schemaVersion.version },
        body: JSON.stringify({
          tenantId: identity.tenantId,
          principalId: identity.principalId,
          authority: authMap.get(targetType) ?? "build",
          target: { type: targetType, id: targetId },
          schema: { name: schema, version: action.schemaVersion.family },
          idempotencyKey: crypto.randomUUID(),
          payload: encoded,
        }),
      });
      if (!res.ok) throw new Error(`${schema} ${targetId}: ${res.status} ${await res.text()}`);
    };

    for (const spec of specs) {
      await sendSub("build.app.create", "build.app", spec.id, { name: spec.id, title: spec.title });
      const types: string[] = [];
      for (let i = 1; i <= spec.count; i += 1) {
        const objName = spec.quote && i === 1 ? "quote"
          : spec.subgroup && i === 1 ? "ticket"
          : spec.subgroup && i === 2 ? "auditlog"
          : `obj${i}`;
        const objTitle = spec.id === "salesx" && objName === "quote" ? "Sales Quotation"
          : spec.id === "purchx" && objName === "quote" ? "Purchasing Quotation"
          : spec.subgroup && objName === "ticket" ? "Support Ticket"
          : spec.subgroup && objName === "auditlog" ? "Ticket Audit Log"
          : `${spec.title} Record ${i}`;
        const fullType = `${spec.id}.${objName}`;
        types.push(fullType);
        await sendSub("build.object.create", "build.object", fullType, {
          name: objName,
          project: spec.id,
          title: objTitle,
          plural: `${objTitle}s`,
          display: "title",
          fields: [{ name: "title", title: "Title", type: "text", required: true, search: true }],
        });
        await sendSub("build.object.publish", "build.object", fullType, {});
      }
      const groups = spec.extraOps
        ? [
            { id: "overview", title: "Overview", pages: types.slice(0, 4) },
            { id: "additional", title: "Additional operations", pages: types.slice(4) },
          ]
        : spec.subgroup
          ? [
              {
                id: "overview",
                title: "Overview",
                pages: [types[0], ...types.slice(2)],
                groups: [{ id: "audit-sub", title: "Archive & audit", collapsed: true, pages: [types[1]] }],
              },
            ]
          : [{ id: "overview", title: "Overview", pages: types }];
      await sendSub("build.app.edit", "build.app", spec.id, { pages: types, groups });
      await sendSub("build.app.publish", "build.app", spec.id, {});
    }
  }, suite);

  const entities = (await (await page.request.get("/v1/entities", { headers })).json()) as { type: string }[];
  expect(entities.length).toBeGreaterThanOrEqual(80);

  await submit(page, "work.view.save", "work.view", "VIEW-ESC", {
    title: "Escalated field tickets",
    entity: "deskx.ticket",
    state: JSON.stringify({ version: 1, layout: "table", columns: ["title"], filters: [], sort: [], group: "none", search: "urgent" }),
  });

  await page.goto("/crmx/crmx.obj1");
  const searchBtn = page.getByRole("button", { name: "Search", exact: true });
  const accountBtn = page.getByRole("button", { name: "Account", exact: true });
  await expect(searchBtn).toBeVisible();
  await expect(accountBtn).toBeVisible();
  for (const spec of suite) {
    await expect(page.getByRole("link", { name: spec.title, exact: true })).toHaveCount(1);
  }
  const searchBox = await searchBtn.boundingBox();
  const accountBox = await accountBtn.boundingBox();
  expect(searchBox!.y).toBeGreaterThanOrEqual(0);
  expect(accountBox!.y + accountBox!.height).toBeLessThanOrEqual(720);

  await page.goto("/acctx/acctx.obj1");
  const nav = page.getByRole("navigation", { name: "Primary navigation" });
  const overviewGroup = nav.getByRole("button", { name: "Overview", exact: true });
  const expandAdditional = nav.getByRole("button", { name: "Additional operations", exact: true });
  await expect(overviewGroup).toHaveAttribute("aria-expanded", "true");
  await expect(expandAdditional).toHaveAttribute("aria-expanded", "false");
  await expect(nav.getByRole("link", { name: "Accounting Suite Record 5s", exact: true })).toHaveCount(0);

  await overviewGroup.click();
  await expect(overviewGroup).toHaveAttribute("aria-expanded", "false");
  await expect(nav.getByRole("link", { name: "Accounting Suite Record 1s", exact: true })).toHaveCount(0);
  await overviewGroup.click();
  await expect(overviewGroup).toHaveAttribute("aria-expanded", "true");
  await expect(nav.getByRole("link", { name: "Accounting Suite Record 1s", exact: true })).toBeVisible();

  await expandAdditional.click();
  await expect(expandAdditional).toHaveAttribute("aria-expanded", "true");
  await expect(overviewGroup).toHaveAttribute("aria-expanded", "false");
  await expect(nav.getByRole("link", { name: "Accounting Suite Record 5s", exact: true })).toBeVisible();
  await expect(nav.getByRole("link", { name: "Accounting Suite Record 1s", exact: true })).toHaveCount(0);

  await overviewGroup.click();
  await expect(overviewGroup).toHaveAttribute("aria-expanded", "true");
  await expect(expandAdditional).toHaveAttribute("aria-expanded", "false");
  await expect(nav.getByRole("link", { name: "Accounting Suite Record 1s", exact: true })).toBeVisible();

  const item1 = nav.getByRole("link", { name: "Accounting Suite Record 1s", exact: true });
  const item3 = nav.getByRole("link", { name: "Accounting Suite Record 3s", exact: true });
  const box1 = (await item1.boundingBox())!;
  const box3 = (await item3.boundingBox())!;
  expect(box1.y).toBeLessThan(box3.y);
  await page.mouse.move(box3.x + box3.width / 2, box3.y + box3.height / 2);
  await page.mouse.down();
  await page.mouse.move(box3.x + box3.width / 2, box1.y - 6, { steps: 10 });
  await page.mouse.up();
  await expect.poll(async () => {
    const b1 = await item1.boundingBox();
    const b3 = await item3.boundingBox();
    return b1 && b3 ? b3.y < b1.y : false;
  }).toBe(true);

  await overviewGroup.click();
  await expect(overviewGroup).toHaveAttribute("aria-expanded", "false");
  await expect(expandAdditional).toHaveAttribute("aria-expanded", "false");
  await expect.poll(async () => {
    const oBox = await overviewGroup.boundingBox();
    const aBox = await expandAdditional.boundingBox();
    return oBox && aBox ? aBox.y - (oBox.y + oBox.height) : 999;
  }).toBeLessThan(12);
  const overviewBoxBefore = (await overviewGroup.boundingBox())!;
  const addBoxBefore = (await expandAdditional.boundingBox())!;
  expect(overviewBoxBefore.y).toBeLessThan(addBoxBefore.y);
  await page.mouse.move(addBoxBefore.x + addBoxBefore.width / 2, addBoxBefore.y + addBoxBefore.height / 2);
  await page.mouse.down();
  await page.mouse.move(addBoxBefore.x + addBoxBefore.width / 2, overviewBoxBefore.y - 8, { steps: 12 });
  await page.mouse.up();
  await expect.poll(async () => {
    const oBox = await overviewGroup.boundingBox();
    const aBox = await expandAdditional.boundingBox();
    return oBox && aBox ? aBox.y < oBox.y : false;
  }).toBe(true);

  await expandAdditional.click();
  await expect(nav.getByRole("link", { name: "Accounting Suite Record 5s", exact: true })).toBeVisible();
  await page.reload();
  await expect(nav.getByRole("link", { name: "Accounting Suite Record 5s", exact: true })).toBeVisible();
  expect((await expandAdditional.boundingBox())!.y).toBeLessThan((await overviewGroup.boundingBox())!.y);
  await overviewGroup.click();
  await expect(item1).toBeVisible();
  expect((await item3.boundingBox())!.y).toBeLessThan((await item1.boundingBox())!.y);

  await page.goto("/deskx/deskx.ticket");
  await expect(nav.getByRole("button", { name: "Archive & audit", exact: true })).toBeVisible();
  await expect(nav.getByRole("link", { name: "Ticket Audit Logs", exact: true })).toHaveCount(0);
  await page.goto("/deskx/deskx.auditlog");
  await expect(nav.getByRole("link", { name: "Ticket Audit Logs", exact: true })).toBeVisible();

  await page.goto("/salesx/salesx.quote");
  await expect(page.getByRole("heading", { level: 1, name: "Sales Quotations", exact: true })).toBeVisible();
  await page.goto("/deskx/deskx.ticket");
  await expect(page.getByRole("heading", { level: 1, name: "Support Tickets", exact: true })).toBeVisible();
  await page.goto("/home/overview");
  await expect(page.getByRole("heading", { level: 1, name: "Overview", exact: true })).toBeVisible();

  const palette = page.getByRole("dialog", { name: "Command palette" });
  const input = palette.getByRole("combobox", { name: "Search", exact: true });

  await page.keyboard.press("ControlOrMeta+K");
  await expect(palette.getByRole("group", { name: "Recent" }).getByRole("option", { name: "Support Tickets", exact: true })).toBeVisible();
  await input.press("Enter");
  await expect(page).toHaveURL(/\/deskx\/deskx\.ticket$/);

  await page.goto("/home/overview");
  await page.keyboard.press("ControlOrMeta+K");
  await expect(palette.getByRole("group", { name: "Recent" }).getByRole("option", { name: "Sales Quotations", exact: true })).toBeVisible();
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/salesx\/salesx\.quote$/);

  await page.goto("/home/overview");
  await page.keyboard.press("ControlOrMeta+K");
  await input.fill("Quotation");
  await expect(palette.getByRole("option", { name: "Sales Quotations", exact: true })).toBeVisible();
  await input.press("Enter");
  await expect(page).toHaveURL(/\/salesx\/salesx\.quote$/);

  await page.keyboard.press("ControlOrMeta+K");
  await input.fill("Escalated field");
  await expect(palette.getByRole("option", { name: "Escalated field tickets", exact: true })).toBeVisible();
  await input.press("Enter");
  await expect(page).toHaveURL(/\/deskx\/deskx\.ticket\?.*saved=VIEW-ESC/);

  await page.keyboard.press("ControlOrMeta+K");
  await input.fill("+");
  await expect(palette.getByRole("option", { name: /support ticket/i }).first()).toBeVisible();
  await input.press("Enter");
  const createTicketDialog = page.getByRole("dialog", { name: /support ticket/i });
  await expect(createTicketDialog.getByRole("textbox", { name: /^Title/ })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(createTicketDialog).toBeHidden();

  await page.goto("/home/overview");
  await page.keyboard.press("ControlOrMeta+K");
  await input.fill("+Sales Quotation");
  await expect(palette.getByRole("option", { name: /sales quotation/i }).first()).toBeVisible();
  await input.press("Enter");
  await expect(page).toHaveURL(/\/salesx\/salesx\.quote$/);
  const createQuoteDialog = page.getByRole("dialog", { name: /sales quotation/i });
  await createQuoteDialog.getByRole("textbox", { name: /^Title/ }).fill("Q-THREE-KEYS");
  await createQuoteDialog.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Q-THREE-KEYS", exact: true })).toBeVisible();
});


test("console walkthrough: delivery, admin, operations and builders guide empty states, confirm actions and avoid abrupt page jumps", async ({ page }) => {
  test.setTimeout(120_000);
  const tag = Date.now().toString(36).slice(-5);
  const email = `walk-${tag}@example.test`;
  const wsId = `walk-${tag}`;

  const codeRes = await page.request.post("/v1/auth/email/code", {
    headers: { "content-type": "application/json" },
    data: { email },
  });
  expect(codeRes.ok()).toBe(true);
  const mailRes = await page.request.get(`/v1/dev/mailbox?to=${encodeURIComponent(email)}`);
  const code = ((await mailRes.json()) as { text: string }[]).at(-1)!.text.match(/\b(\d{6})\b/)![1];
  const verifyRes = await page.request.post("/v1/auth/email/verify", {
    headers: { "content-type": "application/json" },
    data: { email, code },
  });
  const verified = (await verifyRes.json()) as { token: string };
  const createRes = await page.request.post("/v1/auth/workspaces", {
    headers: { authorization: `Bearer ${verified.token}`, "content-type": "application/json" },
    data: { id: wsId, name: "Walkthrough Workspace" },
  });
  expect(createRes.status()).toBe(201);
  const headers = { authorization: `Bearer ${verified.token}`, "platform-tenant": wsId, "content-type": "application/json" };
  const me = (await (await page.request.get("/v1/me", { headers })).json()) as { principalId: string };

  await page.goto("/");
  await page.evaluate(({ token, tenant }) => {
    sessionStorage.setItem("platform:session", JSON.stringify({ token, tenant }));
  }, { token: verified.token, tenant: wsId });
  await page.goto("/home/overview");
  await submit(page, "platform.member.grant", "platform.member", me.principalId, { app: "build", role: "builder" });

  const notifications = page.getByRole("region", { name: "Notifications", exact: true });
  const main = page.getByRole("main");

  await page.goto("/delivery/installations");
  await expect(page.getByRole("button", { name: "Refresh", exact: true })).toBeVisible();
  await expect(main.getByRole("heading", { level: 2, name: "Nothing is installed.", exact: true })).toBeVisible();
  await main.getByRole("link", { name: "Explore marketplace", exact: true }).click();
  await expect(page).toHaveURL(/\/delivery\/marketplace$/);

  const lib = await serveCatalog("Walkthrough library", []);
  try {
    await page.getByRole("button", { name: "Manage library", exact: true }).first().click();
    const libDialog = page.getByRole("dialog", { name: "Manage library" });
    await libDialog.getByRole("textbox", { name: /^Library URL/ }).fill(lib.url);
    await libDialog.getByRole("textbox", { name: /^Library URL/ }).press("Enter");
    await expect(notifications.getByText("Library added.", { exact: true })).toBeVisible();
    await libDialog.getByRole("button", { name: "Refresh", exact: true }).first().click();
    await expect(notifications.getByText("Libraries synced.", { exact: true })).toBeVisible();
    await libDialog.getByRole("button", { name: "Close", exact: true }).last().click();
    await expect(libDialog).toBeHidden();
  } finally {
    lib.close();
  }

  await page.getByRole("textbox", { name: "Search", exact: true }).fill("zz-no-such-package");
  await expect(main.getByRole("heading", { level: 2, name: "No matches", exact: true })).toBeVisible();
  await main.getByRole("button", { name: "Clear all", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "Search", exact: true })).toHaveValue("");

  await page.goto("/admin/master-data");
  await expect(main.getByRole("link", { name: "Browse marketplace", exact: true })).toHaveAttribute("href", "/delivery/marketplace?kind=master-data");

  await page.goto("/admin/models");
  await page.getByRole("button", { name: "Enable model", exact: true }).first().click();
  const chooseModel = page.getByRole("dialog", { name: "Choose a model" });
  await expect(chooseModel.getByRole("heading", { name: "No AI providers configured", exact: true })).toBeVisible();
  await chooseModel.getByRole("button", { name: "Add AI provider", exact: true }).click();
  const addProvider = page.getByRole("dialog", { name: "Add AI provider" });
  await expect(addProvider).toBeVisible();
  await addProvider.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(addProvider).toBeHidden();

  await page.goto("/operations/health");
  await expect(page.getByRole("button", { name: "Refresh", exact: true })).toBeVisible();
  await expect(main.getByText("No queued work", { exact: true })).toBeVisible();
  await expect(main.getByText("All circuit breakers closed", { exact: true })).toBeVisible();

  await page.goto("/operations/traces");
  await page.getByRole("textbox", { name: "Search this list", exact: true }).fill("zz-no-such-trace");
  await expect(main.getByRole("heading", { level: 2, name: "No matches", exact: true })).toBeVisible();
  await main.getByRole("button", { name: "Clear", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "Search this list", exact: true })).toHaveValue("");

  await page.goto("/data/lineage");
  await expect(page.getByRole("button", { name: "Refresh", exact: true })).toBeVisible();
  await expect(main.getByRole("link", { name: "Open connections", exact: true })).toHaveAttribute("href", "/data/connections");

  await page.goto("/ontology/object-types");
  await expect(page.getByRole("radio", { name: "Business resources", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "New", exact: true }).click();
  await expect(page).toHaveURL(/\/ontology\/object-types$/);
  const creator = page.getByRole("dialog");
  await expect(creator.getByRole("heading", { name: "No projects yet", exact: true })).toBeVisible();
  await creator.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(creator).toBeHidden();
  await expect(page).toHaveURL(/\/ontology\/object-types$/);
  await expect(page.getByRole("radio", { name: "Business resources", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "New", exact: true }).click();
  await creator.getByRole("button", { name: "New project", exact: true }).click();
  const projectDialog = page.getByRole("dialog", { name: "New project" });
  await projectDialog.getByRole("textbox", { name: /^API name/ }).fill("walkmod");
  await projectDialog.getByRole("textbox", { name: /^Name/ }).fill("Walk Module");
  await projectDialog.getByRole("button", { name: "Create", exact: true }).click();
  await expect(projectDialog).toBeHidden();
  await expect(creator.getByRole("textbox", { name: /^API name/ })).toBeVisible();
  await creator.getByRole("textbox", { name: /^API name/ }).fill("walkticket");
  await creator.getByRole("textbox", { name: /^Name/ }).fill("Walk ticket");
  await creator.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Walk ticket", exact: true })).toBeVisible();

  const createTransition = page.getByRole("button", { name: "Create transition", exact: true });
  await expect(createTransition).toBeDisabled();
  await createTransition.hover({ force: true });
  await expect(page.getByRole("tooltip")).toContainText("Add at least two states before creating a transition.");

  const addField = page.getByRole("button", { name: "Add field", exact: true });
  await expect(addField).toBeEnabled();
  await addField.click();
  const fieldDialog = page.getByRole("dialog");
  await fieldDialog.getByRole("combobox", { name: /^Type/ }).click();
  await page.getByRole("option", { name: "reference", exact: true }).click();
  await fieldDialog.getByRole("combobox", { name: /^Refers to/ }).click();
  await expect(page.getByRole("listbox").getByRole("option").first()).toBeVisible();
  await page.keyboard.press("Escape");
  await fieldDialog.getByRole("button", { name: "Cancel", exact: true }).click();

  await page.goto("/apps/modules");
  await main.getByRole("link", { name: "Walk Module", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Walk Module", exact: true })).toBeVisible();

  await signIn(page);
  await open(page, "Admin", "Settings");
  await page.getByRole("main").getByRole("button", { name: "Agent Studio", exact: true }).click();
  await expect(page).toHaveURL(/\/admin\/settings\?section=agent$/);
  await page.reload();
  await expect(page.getByRole("heading", { level: 2, name: "Agent Studio", exact: true })).toBeVisible();
  const days = page.getByRole("textbox", { name: "Days transcripts are kept" });
  const before = await days.inputValue();
  const nextVal = before === "44" ? "45" : "44";
  await days.fill(nextVal);
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    days.press("Enter"),
  ]);
  await expect(notifications.getByText("Setting updated.", { exact: true })).toBeVisible();
  await days.fill(before);
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith("/v1/submissions") && response.ok()),
    days.press("Enter"),
  ]);
});
