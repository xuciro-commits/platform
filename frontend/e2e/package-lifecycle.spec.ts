import { expect, test, type Page } from "@playwright/test";
import { addToLibrary } from "./package-inputs";
import { sha } from "./saas";
import { signIn, open, property, metadata, submit } from "./support";

async function frozenPackage(page: Page, project: string, title: string, itemTitle: string) {
  const type = `${project}.item`;
  const version = `${project}@0.1.0`;
  await submit(page, "build.app.create", "build.app", project, { name: project, title }, 0);
  await submit(page, "build.object.create", "build.object", type, { name: "item", project, title: itemTitle, plural: `${itemTitle}s`, display: "title", fields: [{ name: "title", title: "Title", type: "text", required: true, search: true }] }, 0);
  await submit(page, "build.object.publish", "build.object", type, {}, 1);
  await submit(page, "build.app.edit", "build.app", project, { pages: [type], groups: [{ title: "Workspace", pages: [type] }] }, 1);
  await submit(page, "build.app.publish", "build.app", project, {}, 2);
  await page.goto("/delivery/versions");
  await page.getByRole("button", { name: "New", exact: true }).first().click();
  const release = page.getByRole("dialog", { name: "Publish product version", exact: true });
  await release.getByRole("combobox", { name: "Product" }).click();
  await page.getByRole("option", { name: `${title} · Create product`, exact: true }).click();
  await expect(release.getByRole("textbox", { name: "Version" })).toHaveValue("0.1.0");
  await release.getByRole("button", { name: "Publish product version", exact: true }).click();
  await expect(page).toHaveURL((url) => url.pathname.endsWith(`/${encodeURIComponent(version)}`));
  const descriptor = await page.evaluate(async (version) => {
    const { token, tenant } = JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string };
    const response = await fetch(`/v1/records/build.productversion/${encodeURIComponent(version)}`, {
      headers: { authorization: `Bearer ${token}`, "platform-tenant": tenant },
    });
    if (!response.ok) throw new Error(`Cannot read the frozen version: HTTP ${response.status}`);
    const read = await response.json() as { record: { descriptor: { id: string; version: string } } };
    return read.record.descriptor;
  }, version);
  expect(descriptor).toMatchObject({ id: project, version: "0.1.0" });
  return Buffer.from(JSON.stringify(descriptor));
}

test.describe.serial("package lifecycle", () => {
test("delivery: install a contributed app and run its state transition", async ({ page }) => {
  await signIn(page);
  await open(page, "Delivery", "Marketplace");
  await expect(page.getByRole("listitem").filter({ hasText: "application.production-provider · 0.1.5" })).toBeVisible();
  const provider = page.getByRole("listitem").filter({ hasText: "application.production-provider · 0.1.5" });
  await provider.getByRole("button", { name: "Install", exact: true }).click();
  const review = page.getByRole("dialog", { name: /Review and install/ });
  await expect(review).toContainText("application.production-provider");
  const install = review.getByRole("button", { name: "Install package", exact: true });
  await expect(install).toBeEnabled({ timeout: 30_000 });
  await install.click();
  await expect(page).toHaveURL(/\/delivery\/installations$/, { timeout: 30_000 });
  const installed = page.getByRole("listitem").filter({ hasText: "Production batch provider" });
  await expect(installed).toContainText("0.1.5");

  await page.reload();
  await page.getByRole("link", { name: "Production order provider", exact: true }).click();
  await page.getByRole("navigation", { name: "Primary navigation" }).getByRole("link", { name: "Production orders", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Production orders", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "New", exact: true }).click();
  const order = page.getByRole("dialog");
  await order.getByRole("textbox", { name: /^Order number/ }).fill("GATE-1");
  await order.getByRole("textbox", { name: /^Product/ }).fill("Gate valve");
  await order.getByRole("spinbutton", { name: /^Ordered quantity/ }).fill("12");
  await order.getByRole("spinbutton", { name: /^Unit production cost/ }).fill("40");
  await page.keyboard.press("Tab");
  await order.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "GATE-1", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Start upstream production", exact: true }).click();
  const contributed = page.getByRole("dialog", { name: "Start upstream production", exact: true });
  await contributed.getByRole("textbox", { name: /^Shop order/ }).fill("WO-GATE-1");
  await contributed.getByRole("button", { name: "Start upstream production", exact: true }).click();
  await expect(contributed).toBeHidden();
  await expect(page.getByText("Running", { exact: true }).first()).toBeVisible();
});

test("delivery: shared records respect roles, survive retirement and reinstall", async ({ page, browser }) => {
  await signIn(page);
  await submit(page, "build.batchproviderorder.create", "build.batchproviderorder", "PO-1042", { number: "PO-1042", product: "Precision gearbox", quantity: 25, unitcost: 180 }, 0);
  await submit(page, "build.batchproviderorder.setshoporder", "build.batchproviderorder", "PO-1042", { shoporder: "WO-1042" }, 1);
  await page.goto("/productionprovider/batchproviderorder");
  const entry = page.getByRole("link", { name: "PO-1042", exact: true });
  const appRecord = new URL((await entry.getAttribute("href"))!, page.url());
  const recordURL = `/ontology/objects/build.batchproviderorder/${appRecord.pathname.split("/").at(-1)}`;
  const schema = "build.batchproviderorder.setshoporder";
  const member = await browser.newPage();
  await signIn(member, "builder-1 · acceptance");
  await member.goto(appRecord.href);
  await expect(member.getByRole("heading", { name: "PO-1042", exact: true })).toBeVisible();
  await expect(property(member, "First shop order")).toHaveText("WO-1042");
  await member.getByRole("button", { name: "More actions" }).click();
  await member.getByRole("menuitem", { name: "Set shop order", exact: true }).click();
  const action = member.getByRole("dialog", { name: "Set shop order", exact: true });
  await action.getByRole("textbox", { name: /^Shop order/ }).fill("WO-1043");
  const submitted = member.waitForRequest((request) => request.url().endsWith("/v1/submissions") && request.postDataJSON().schema.name === schema);
  await action.getByRole("button", { name: "Set shop order", exact: true }).click();
  const sent = await submitted;
  await expect(action).toBeHidden();
  await expect(property(member, "First shop order")).toHaveText("WO-1043");
  const historyURL = await member.getByRole("link", { name: "Activity", exact: true }).getAttribute("href");
  expect(new URL(historyURL!, member.url()).pathname).toBe(`${appRecord.pathname}/activity`);

  const direct = (actor: Page) => actor.evaluate(async ({ submission, version }) => {
    const session = JSON.parse(sessionStorage.getItem("platform:session")!);
    const headers = { authorization: `Bearer ${session.token}`, "platform-tenant": session.tenant };
    const identity = await (await fetch("/v1/me", { headers })).json();
    const response = await fetch("/v1/submissions", {
      method: "POST",
      headers: { ...headers, "content-type": "application/json", "platform-schema-version": version },
      body: JSON.stringify({
        tenantId: identity.tenantId,
        principalId: identity.principalId,
        authority: submission.authority,
        target: submission.target,
        schema: submission.schema,
        idempotencyKey: crypto.randomUUID(),
        payload: btoa(JSON.stringify({ shoporder: "WO-DENIED" })),
      }),
    });
    return (await response.json()).error as { code: string; message: string };
  }, { submission: sent.postDataJSON(), version: sent.headers()["platform-schema-version"] });

  await member.getByRole("button", { name: "Account", exact: true }).click();
  await member.getByRole("menuitem", { name: "Sign out", exact: true }).click();
  await signIn(member, "user-1 · acceptance");
  await member.goto(recordURL);
  await expect(member.getByRole("heading", { name: "PO-1042", exact: true })).toBeVisible();
  await expect(member.getByText("WO-1043", { exact: true })).toBeVisible();
  await expect(member.getByRole("button", { name: "Start upstream production", exact: true })).toBeEnabled();
  const menu = member.getByRole("button", { name: "More actions" });
  if (await menu.isVisible()) await menu.click();
  await expect(member.getByRole("menuitem", { name: "Set shop order", exact: true })).toHaveCount(0);
  expect((await direct(member)).code).toBe("ERROR_CODE_POLICY_DENIED");

  await open(page, "Delivery", "Installations");
  const installation = page.getByRole("listitem").filter({ hasText: "Production batch provider" });
  const manage = installation.getByRole("button", { name: "Manage installation", exact: true });
  await manage.click();
  const review = page.getByRole("dialog", { name: /Manage installation/ });
  const retained = metadata(review, "Business records retained");
  await expect(retained).toHaveText(/^[1-9]\d*$/);
  const kept = await retained.innerText();
  const markUninstall = review.getByRole("button", { name: "Mark for uninstall", exact: true });
  await expect(markUninstall).toBeEnabled({ timeout: 30_000 });
  await markUninstall.click();
  await expect(review).toBeHidden({ timeout: 30_000 });
  await expect(installation).toContainText("draining");
  await manage.click();
  const retireBtn = review.getByRole("button", { name: "Retire package", exact: true });
  await expect(retireBtn).toBeEnabled({ timeout: 30_000 });
  await retireBtn.click();
  await expect(review).toBeHidden({ timeout: 30_000 });
  await expect(installation).toContainText("retired");
  await expect(page.getByRole("link", { name: "Production order provider", exact: true })).toHaveCount(0);
  expect(await direct(page)).toMatchObject({ code: "ERROR_CODE_POLICY_DENIED", message: expect.stringContaining("The package contribution is retired") });
  await manage.click();
  await expect(retained).toHaveText(kept);
  await page.goto(appRecord.href);
  await expect(property(page, "First shop order")).toHaveText("WO-1043");
  const retiredMenu = page.getByRole("button", { name: "More actions" });
  if (await retiredMenu.isVisible()) await retiredMenu.click();
  await expect(page.getByRole("menuitem", { name: "Set shop order", exact: true })).toHaveCount(0);

  await member.goto(appRecord.href);
  await expect(member).toHaveURL((url) => url.pathname === recordURL);
  await expect(member.getByText("WO-1043", { exact: true })).toBeVisible();
  await expect(member.getByRole("button", { name: "Start upstream production", exact: true })).toHaveCount(0);
  if (await menu.isVisible()) await menu.click();
  await expect(member.getByRole("menuitem", { name: "Start upstream production", exact: true })).toHaveCount(0);
  await expect(member.getByRole("link", { name: "Production order provider", exact: true })).toHaveCount(0);
  await member.goto(historyURL!);
  await expect(member).toHaveURL((url) => url.pathname === `${recordURL}/activity`);
  await expect(member.getByRole("listitem", { name: /First shop order: .*WO-1043/ })).toBeVisible();
  await member.close();

  await page.goto("/delivery/installations");
  await installation.getByRole("button", { name: "Reinstall", exact: true }).click();
  const reinstall = page.getByRole("dialog", { name: /Review and install/ });
  await expect(reinstall.getByText("Installation scope", { exact: true })).toBeVisible();
  const reinstallBtn = reinstall.getByRole("button", { name: "Reinstall package", exact: true });
  await expect(reinstallBtn).toBeEnabled({ timeout: 30_000 });
  await reinstallBtn.click();
  await expect(reinstall).toBeHidden({ timeout: 60_000 });
  await expect(installation).toContainText("0.1.5");
  await expect(page.getByRole("link", { name: "Production order provider", exact: true })).toBeVisible();
  await page.goto(appRecord.href);
  await expect(property(page, "First shop order")).toHaveText("WO-1043");
  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Set shop order", exact: true }).click();
  const after = page.getByRole("dialog", { name: "Set shop order", exact: true });
  await after.getByRole("textbox", { name: /^Shop order/ }).fill("WO-1044");
  await after.getByRole("button", { name: "Set shop order", exact: true }).click();
  await expect(after).toBeHidden();
  await page.reload();
  await expect(property(page, "First shop order")).toHaveText("WO-1044");
});

test("delivery: a builder publishes a version and installs it beside the source and in another workspace", async ({ page }) => {
  await signIn(page);
  const packageFile = await frozenPackage(page, "releaseexample", "Release example", "Release item");
  await submit(page, "releaseexample.item.create", "releaseexample.item", "source-item", { title: "Source only" }, 0);
  await page.goto("/delivery/marketplace");
  await page.getByRole("listitem").filter({ hasText: "releaseexample · 0.1.0" }).getByRole("button", { name: "Install", exact: true }).click();
  const review = page.getByRole("dialog", { name: /Review and install/ });
  const name = review.getByRole("textbox", { name: "Project API name" });
  await expect(name).toHaveValue("releaseexample");
  const install = review.getByRole("button", { name: "Install package", exact: true });
  await expect(install).toBeEnabled({ timeout: 30_000 });
  await install.click();
  await expect(review.getByText("A project named releaseexample already exists; install under another name")).toBeVisible();
  await name.fill("releasecopy");
  await expect(install).toBeEnabled({ timeout: 30_000 });
  await install.click();
  await expect(review).toBeHidden({ timeout: 60_000 });
  const access = page.getByRole("dialog", { name: "Who can use it" });
  await expect(access.getByRole("combobox", { name: "Role in Release example", exact: true })).toBeVisible();
  await access.getByRole("button", { name: "Grant access", exact: true }).click();
  await expect(access).toBeHidden();
  await page.goto("/ontology/objects/releasecopy.item");
  await expect(page.getByRole("heading", { name: "Release items", exact: true })).toBeVisible();
  await expect(page.getByText("Source only", { exact: true })).toHaveCount(0);
  await page.goto("/ontology/objects/releaseexample.item");
  await expect(page.getByText("Source only", { exact: true })).toBeVisible();

  await signIn(page, "admin-1 · blank");
  await submit(page, "platform.member.grant", "platform.member", "manager-1", { app: "platform", role: "admin" });
  await signIn(page, "manager-1 · blank");
  await page.goto("/delivery/marketplace");
  await expect(page.getByRole("listitem").filter({ hasText: "releaseexample · 0.1.0" })).toHaveCount(0);
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Install from URL or file", exact: true }).click();
  const wizard = page.getByRole("dialog", { name: /Install from URL or file/ });
  const digest = sha(packageFile);
  await wizard.locator('input[type="file"]').setInputFiles({ name: "releaseexample.json", mimeType: "application/json", buffer: packageFile });
  await wizard.getByRole("textbox", { name: "Expected SHA-256", exact: true }).fill(digest);
  await wizard.getByRole("button", { name: "Inspect package", exact: true }).click();
  await expect(wizard.getByText("releaseexample · 0.1.0", { exact: true })).toBeVisible();
  await expect(wizard.getByText(digest, { exact: true })).toBeVisible();
  await addToLibrary(wizard);
  await wizard.getByRole("button", { name: "Continue", exact: true }).click();
  await wizard.getByRole("button", { name: "Install package", exact: true }).click();
  await expect(wizard).toBeHidden({ timeout: 60_000 });
  const recipientAccess = page.getByRole("dialog", { name: "Who can use it" });
  await recipientAccess.getByRole("button", { name: "Grant access", exact: true }).click();
  await expect(recipientAccess).toBeHidden();
  await page.goto("/ontology/objects/releaseexample.item");
  await expect(page.getByRole("heading", { name: "Release items", exact: true })).toBeVisible();
  await expect(page.getByText("Source only", { exact: true })).toHaveCount(0);
  await submit(page, "releaseexample.item.create", "releaseexample.item", "recipient-item", { title: "Recipient only" }, 0);
  await page.reload();
  await expect(page.getByText("Recipient only", { exact: true })).toBeVisible();

  await signIn(page);
  await page.goto("/ontology/objects/releaseexample.item");
  await expect(page.getByText("Source only", { exact: true })).toBeVisible();
  await expect(page.getByText("Recipient only", { exact: true })).toHaveCount(0);
});

test("delivery: a directory administrator reviews a frozen version for another workspace", async ({ page }) => {
  await signIn(page, "builder-1 · acceptance");
  const bytes = await frozenPackage(page, "directoryexample", "Directory example", "Directory item");
  const digest = sha(bytes);
  const id = encodeURIComponent("directoryexample@0.1.0");
  const headers = () => page.evaluate(() => {
    const { token, tenant } = JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string };
    return { Authorization: `Bearer ${token}`, "Platform-Tenant": tenant };
  });
  await signIn(page, "admin-1 · blank");
  await submit(page, "platform.setting.set", "platform.setting", "platform/packageDirectory", { value: "true" });

  await signIn(page, "user-1 · blank");
  const upload = await page.request.post("/v1/packages/listings", {
    headers: { ...(await headers()), "Idempotency-Key": "listing-directoryexample-0.1.0" },
    data: { package: "directoryexample", version: "0.1.0", sha256: digest, contentBase64: bytes.toString("base64") },
  });
  expect(upload.status(), await upload.text()).toBe(200);
  const catalogPath = "/v1/package-catalogs/blank/catalog.json";
  const pendingCatalog = await page.request.get(catalogPath);
  expect(await pendingCatalog.json()).toMatchObject({ version: 1, packages: [] });

  await signIn(page, "admin-1 · blank");
  const reviewed = await page.request.get(`/v1/packages/listings/${id}/artifact`, { headers: await headers() });
  expect(reviewed.status()).toBe(200);
  expect(await reviewed.body()).toEqual(bytes);
  await page.goto(`/ontology/objects/platform.packagelisting/${id}`);
  await expect(page.getByRole("heading", { name: "Directory example", exact: true })).toBeVisible();
  await expect(property(page, "Version")).toHaveText("0.1.0");
  await expect(property(page, "SHA-256")).toHaveText(digest);
  await page.getByRole("button", { name: "Approve listing", exact: true }).click();
  const approval = page.getByRole("dialog", { name: "Approve listing", exact: true });
  await approval.getByRole("textbox", { name: "Review note" }).fill("The submitted version and digest match");
  await approval.getByRole("button", { name: "Approve listing", exact: true }).click();
  await expect(approval).toBeHidden();
  await expect(page.getByText("Approved", { exact: true }).first()).toBeVisible();

  await signIn(page, "admin-1 · library");
  await open(page, "Delivery", "Marketplace");
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Manage library", exact: true }).click();
  const library = page.getByRole("dialog", { name: "Manage library" });
  await library.getByRole("textbox", { name: /Library URL/ }).fill(new URL(catalogPath, page.url()).href);
  await library.getByRole("textbox", { name: /Library name/ }).fill("Reviewed products");
  await library.getByRole("button", { name: "Add library", exact: true }).click();
  await expect(library.getByText("1 packages", { exact: true })).toBeVisible({ timeout: 20_000 });
  await library.getByRole("button", { name: "Close", exact: true }).last().click();
  const listed = page.getByRole("listitem").filter({ hasText: "directoryexample · 0.1.0" });
  await expect(listed).toContainText("Reviewed products");
  await listed.getByRole("button", { name: "Install", exact: true }).click();
  const inspect = page.getByRole("dialog", { name: /Install from URL or file/ });
  await expect(inspect.getByText(digest, { exact: true })).toBeVisible({ timeout: 20_000 });
  await expect(inspect.getByRole("button", { name: "Add to library", exact: true })).toBeEnabled();
});
});
