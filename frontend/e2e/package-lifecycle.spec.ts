import { expect, test, type Page } from "@playwright/test";
import { addToLibrary } from "./package-inputs";
import { sha } from "./saas";
import { signIn, edit, open, property, metadata, submit } from "./support";

const titleField = { name: "title", title: "Title", type: "text", required: true, search: true };

async function sessionHeaders(page: Page) {
  return page.evaluate(() => {
    const { token, tenant } = JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string };
    return { Authorization: "Bearer " + token, "Platform-Tenant": tenant };
  });
}

async function hostJSON<T>(page: Page, path: string, data?: unknown, extraHeaders?: Record<string, string>): Promise<T> {
  const headers = { ...(await sessionHeaders(page)), ...extraHeaders };
  const response = data === undefined ? await page.request.get(path, { headers }) : await page.request.post(path, { headers, data });
  expect(response.status(), path + " " + await response.text()).toBe(200);
  return response.json() as Promise<T>;
}

async function readFrozenPackage(page: Page, product: string, version: string) {
  const id = product + "@" + version;
  const answer = await hostJSON<{ record: { descriptor: { id: string; version: string } } }>(page, "/v1/records/build.productversion/" + encodeURIComponent(id));
  expect(answer.record.descriptor).toMatchObject({ id: product, version });
  return Buffer.from(JSON.stringify(answer.record.descriptor));
}

async function saveProductVersion(page: Page, product: string, version: string, drafts: { kind: string; id: string }[]) {
  const preview = await hostJSON<{ candidateId: string; diagnostic?: string }>(page, "/v1/releases/preview", { drafts });
  expect(preview.diagnostic ?? "").toBe("");
  expect(preview.candidateId).toBeTruthy();
  const id = product + "@" + version;
  await hostJSON(page, "/v1/releases/candidates", { drafts, candidateId: preview.candidateId, key: id });
  await submit(page, "build.productversion.create", "build.productversion", id, { product, version, candidate: preview.candidateId }, 0);
  return readFrozenPackage(page, product, version);
}

async function frozenPackage(page: Page, project: string, title: string, itemTitle: string) {
  const type = `${project}.item`;
  const version = `${project}@0.1.0`;
  await submit(page, "build.app.create", "build.app", project, { name: project, title }, 0);
  await submit(page, "build.object.create", "build.object", type, { name: "item", project, title: itemTitle, plural: `${itemTitle}s`, display: "title", fields: [titleField] }, 0);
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
  return readFrozenPackage(page, project, "0.1.0");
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

test("delivery: reviewed packages install and upgrade with the buyer's data and extensions", async ({ page }) => {
  test.setTimeout(120_000);
  const app = "directoryexample";
  const item = app + ".item";
  const service = "receiptdesk";
  const receipt = service + ".receipt";
  const contract = "directory.receipt";
  const supplement = "directoryaddon";
  const v1 = "0.1.0";
  const v2 = "0.1.1";
  const catalogPath = "/v1/package-catalogs/blank/catalog.json";

  const createExtension = async (project: string, title: string, noteTitle: string) => {
    const type = project + ".memo";
    await submit(page, "build.app.create", "build.app", project, { name: project, title, extends: { app: "build", kind: "app", name: app } }, 0);
    await submit(page, "build.object.create", "build.object", type, {
      name: "memo", project, title, plural: title + "s", extends: item, display: "note",
      fields: [{ name: "base", title: "Directory item", type: "reference", ref: item, required: true }, { name: "note", title: noteTitle, type: "text" }],
    }, 0);
    return type;
  };
  const upload = (product: string, version: string, bytes: Buffer) =>
    hostJSON(page, "/v1/packages/listings", { package: product, version, sha256: sha(bytes), contentBase64: bytes.toString("base64") },
      { "Idempotency-Key": "listing-" + product + "-" + version });
  const approve = (product: string, version: string) =>
    submit(page, "platform.packagelisting.approve", "platform.packagelisting", product + "@" + version, {});

  await signIn(page, "builder-1 · acceptance");
  const bytes = await frozenPackage(page, app, "Directory example", "Directory item");
  const digest = sha(bytes);
  const id = encodeURIComponent(app + "@" + v1);
  await submit(page, "build.app.create", "build.app", service, { name: service, title: "Receipt desk" }, 0);
  await submit(page, "build.contract.create", "build.contract", contract, {
    project: service, name: contract, major: 1, title: "Directory receipt",
    actions: [{ name: "acknowledge", title: "Acknowledge", payload: [{ name: "title", type: "string", required: true, description: "Title" }] }],
  }, 0);
  await submit(page, "build.object.create", "build.object", receipt, {
    project: service, name: "receipt", title: "Receipt", plural: "Receipts", display: "title", fields: [titleField],
    protocols: [{ name: contract, version: 1, actions: { acknowledge: "create" } }],
  }, 0);
  await submit(page, "build.product.create", "build.product", service, {
    name: service, title: "Receipt desk", project: service,
    roots: [{ app: "build", kind: "contract", name: contract }, { app: "build", kind: "object", name: receipt }],
  }, 0);
  const capability = await saveProductVersion(page, service, v1, [{ kind: "contract", id: contract }, { kind: "object", id: receipt }]);

  const extension = await createExtension(supplement, "Directory supplement", "Delivery note");
  const mark = extension + ".mark";
  await submit(page, "build.actiontype.create", "build.actiontype", mark, {
    name: mark, object: extension, definition: {
      name: "mark", title: "Set delivery note", from: [],
      inputs: [{ name: "note", title: "Delivery note", type: "text", required: true }],
      transaction: { subject: extension, steps: [{ name: "mark", kind: "update", target: { type: extension, id: "$subject" }, changes: [{ field: "note", from: "note" }] }] },
    },
  }, 0);
  await submit(page, "build.actiontype.publish", "build.actiontype", mark, {}, 1);
  await submit(page, "build.product.create", "build.product", supplement, {
    name: supplement, title: "Directory supplement", project: supplement, requires: [app + "@^0.1.0"],
    roots: [{ app: "build", kind: "object", name: extension }],
  }, 0);
  const extensionBytes = await saveProductVersion(page, supplement, v1, [{ kind: "object", id: extension }]);

  await signIn(page, "admin-1 · blank");
  await submit(page, "platform.setting.set", "platform.setting", "platform/packageDirectory", { value: "true" });
  await signIn(page, "manager-1 · blank");
  await upload(app, v1, bytes);
  await upload(service, v1, capability);
  await upload(supplement, v1, extensionBytes);
  const pendingCatalog = await page.request.get(catalogPath);
  expect(await pendingCatalog.json()).toMatchObject({ version: 1, packages: [] });

  await signIn(page, "admin-1 · blank");
  const reviewed = await page.request.get(`/v1/packages/listings/${id}/artifact`, { headers: await sessionHeaders(page) });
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
  await approve(service, v1);
  await approve(supplement, v1);

  await signIn(page, "admin-1 · library");
  await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "build", role: "builder" });
  await open(page, "Delivery", "Marketplace");
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Manage library", exact: true }).click();
  const library = page.getByRole("dialog", { name: "Manage library" });
  await library.getByRole("textbox", { name: /Library URL/ }).fill(new URL(catalogPath, page.url()).href);
  await library.getByRole("textbox", { name: /Library name/ }).fill("Reviewed products");
  await library.getByRole("button", { name: "Add library", exact: true }).click();
  await expect(library.getByText("3 packages", { exact: true })).toBeVisible({ timeout: 20_000 });
  await library.getByRole("button", { name: "Close", exact: true }).last().click();

  const install = async (kind: string, product: string, version: string, file: Buffer, upgrade = false) => {
    await page.goto("/delivery/marketplace?kind=" + kind);
    const listed = page.getByRole("listitem").filter({ hasText: "Reviewed products" }).filter({ hasText: product + " · " + version });
    const action = upgrade ? "Upgrade" : "Install";
    await listed.getByRole("button", { name: action, exact: true }).click();
    const inspect = page.getByRole("dialog", { name: /Install from URL or file/ });
    await expect(inspect.getByText(sha(file), { exact: true })).toBeVisible();
    await addToLibrary(inspect);
    await inspect.getByRole("button", { name: "Continue", exact: true }).click();
    await inspect.getByRole("button", { name: action + " package", exact: true }).click();
    await expect(inspect).toBeHidden();
    await expect(page).toHaveURL(/\/delivery\/installations$/);
    if (!upgrade) {
      const access = page.getByRole("dialog", { name: "Who can use it", exact: true });
      await access.getByRole("button", { name: "Skip for now", exact: true }).click();
      await expect(access).toBeHidden();
    }
  };
  await test.step("install the three kinds from the reviewed directory", async () => {
    await install("application", app, v1, bytes);
    await install("capability", service, v1, capability);
    await install("extension", supplement, v1, extensionBytes);
  });
  for (const scope of [app, service, supplement]) {
    await submit(page, "platform.member.grant", "platform.member", "user-1", { app: scope, role: "user" });
  }
  await page.goto("/admin/capabilities/" + encodeURIComponent(contract + "/1"));
  await page.getByRole("button", { name: /^Enable / }).click();
  await expect(page.getByText(/^Currently provided by /)).toBeVisible();

  await signIn(page, "user-1 · library");
  await open(page, "Directory example", "Directory items");
  await page.getByRole("button", { name: "New", exact: true }).click();
  const create = page.getByRole("dialog");
  await create.getByRole("textbox", { name: /^Title\b/ }).fill("Buyer's parcel");
  await create.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Buyer's parcel", exact: true })).toBeVisible();
  const recordURL = page.url();
  const setDeliveryNote = async (value: string) => {
    await page.getByRole("button", { name: "More actions", exact: true }).click();
    await page.getByRole("menuitem", { name: "Set delivery note", exact: true }).click();
    const action = page.getByRole("dialog", { name: "Set delivery note", exact: true });
    await action.getByRole("textbox", { name: /^Delivery note\b/ }).fill(value);
    await action.getByRole("button", { name: "Set delivery note", exact: true }).click();
    await expect(action).toBeHidden();
    await expect(property(page, "Delivery note")).toHaveText(value);
  };
  await setDeliveryNote("Keep upright");
  await hostJSON(page, "/v1/protocols/" + contract + "/1/acknowledge/buyer-receipt", { title: "Parcel received" }, { "Idempotency-Key": "buyer-receipt" });
  const receiptPath = "/v1/records/" + receipt + "/buyer-receipt";
  expect(await hostJSON(page, receiptPath)).toMatchObject({ record: { title: "Parcel received" } });
  const buyer = await hostJSON<{ tenantId: string }>(page, "/v1/me");

  await signIn(page, "admin-1 · library");
  const own = await createExtension("buyeraddon", "Buyer supplement", "Buyer note");
  await submit(page, "build.object.publish", "build.object", own, {}, 1);
  await submit(page, "platform.member.grant", "platform.member", "user-1", { app: "buyeraddon", role: "user" });
  const editNote = async (value: string) => {
    await edit(page, "Buyer note");
    const input = page.getByRole("textbox", { name: "Buyer note", exact: true });
    await input.fill(value);
    await input.press("Enter");
    await expect(property(page, "Buyer note")).toHaveText(value);
  };
  await signIn(page, "user-1 · library");
  await page.goto(recordURL);
  await editNote("Leave at reception");

  await test.step("approve and install an upgrade after the buyer has recorded work", async () => {
    await signIn(page, "builder-1 · acceptance");
    await submit(page, "build.object.edit", "build.object", item, { fields: [titleField, { name: "handling", title: "Handling code", type: "text" }] });
    const upgraded = await saveProductVersion(page, app, v2, [{ kind: "app", id: app }, { kind: "object", id: item }]);
    await signIn(page, "manager-1 · blank");
    await upload(app, v2, upgraded);
    const pendingUpgrade = await page.request.get(catalogPath).then((response) => response.json());
    expect(pendingUpgrade.packages).not.toContainEqual(expect.objectContaining({ id: app, version: v2 }));
    await signIn(page, "admin-1 · blank");
    await test.step("record a simulated order for the approved version and reconcile both shares", async () => {
      const project = "simulatedsales";
      const order = project + ".order";
      const listing = "platform.packagelisting";
      const listingField = (kind: string, field: string) => ({ op: "path", kind, args: [{ kind: "reference", ref: "listing" }], path: [field] });
      const approvedOnly = "Only approved listings can be ordered";
      await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "build", role: "builder" });
      await submit(page, "build.app.create", "build.app", project, { name: project, title: "Simulated sales" }, 0);
      await submit(page, "build.object.create", "build.object", order, {
        project, name: "order", title: "Simulated order", plural: "Simulated orders", display: "title",
        fields: [
          titleField,
          { name: "buyer", title: "Buyer workspace", type: "text", required: true },
          { name: "listing", title: "Reviewed listing", type: "reference", ref: listing, required: true },
          { name: "version", title: "Purchased version", type: "text", readOnly: true },
          { name: "sha256", title: "Purchased SHA-256", type: "text", readOnly: true },
          { name: "publisher", title: "Publisher", type: "text", readOnly: true },
          { name: "total", title: "Total (USD cents)", type: "integer", required: true },
          { name: "platformshare", title: "Platform share (USD cents)", type: "integer", formulaExpr: {
            op: "round", kind: "integer", args: [{ op: "/", kind: "decimal", args: [{ kind: "integer", ref: "total" }, { kind: "integer", lit: { value: 5 } }] }],
          } },
          { name: "publishershare", title: "Publisher share (USD cents)", type: "integer", formulaExpr: {
            op: "-", kind: "integer", args: [{ kind: "integer", ref: "total" }, { kind: "integer", ref: "platformshare" }],
          } },
        ],
        createTransaction: {
          subject: order, message: approvedOnly,
          guard: { op: "=", kind: "boolean", args: [listingField("text", "state"), { kind: "text", lit: { value: "approved" } }] },
          steps: [{ name: "capturelisting", kind: "update", target: { type: order, id: "$subject" }, changes: [
            { field: "version", expr: listingField("text", "version") },
            { field: "sha256", expr: listingField("text", "sha256") },
            { field: "publisher", expr: listingField("text", "applicant") },
          ] }],
        },
      }, 0);
      await submit(page, "build.object.publish", "build.object", order, {}, 1);

      const orderId = "simulated-001";
      const title = "Simulated order 001";
      const approved = app + "@" + v1;
      const amount = { title, buyer: buyer.tenantId, total: 12_508 };
      await expect(submit(page, order + ".create", order, orderId, { ...amount, listing: app + "@" + v2 }, 0)).rejects.toThrow(approvedOnly);
      await submit(page, order + ".create", order, orderId, { ...amount, listing: approved }, 0);
      const view = await hostJSON<{ record: { publishershare: number; platformshare: number } }>(page, `/v1/records/${order}/${orderId}`);
      expect(view.record).toMatchObject({ ...amount, listing: approved, version: v1, sha256: digest, publisher: "manager-1", publishershare: 10_006, platformshare: 2_502 });
      expect(view.record.publishershare + view.record.platformshare).toBe(amount.total);

      await page.goto(`/ontology/objects/${order}/${orderId}`);
      await expect(page.getByRole("heading", { name: title, exact: true })).toBeVisible();
      await expect(property(page, "Purchased version")).toHaveText(v1);
      await expect(property(page, "Publisher")).toHaveText("manager-1");
      await expect(property(page, "Total (USD cents)")).toHaveText("12,508");
      await expect(property(page, "Publisher share (USD cents)")).toHaveText("10,006");
      await expect(property(page, "Platform share (USD cents)")).toHaveText("2,502");
    });
    await approve(app, v2);
    await signIn(page, "admin-1 · library");
    await hostJSON(page, "/v1/packages/libraries/refresh", {});
    await install("application", app, v2, upgraded, true);
    await expect(page.getByRole("listitem").filter({ hasText: "Directory example" })).toContainText(v2 + " · active");
  });
  await signIn(page, "user-1 · library");
  await page.goto(recordURL);
  await expect(page.getByRole("heading", { name: "Buyer's parcel", exact: true })).toBeVisible();
  await expect(property(page, "Delivery note")).toHaveText("Keep upright");
  await expect(property(page, "Buyer note")).toHaveText("Leave at reception");
  await edit(page, "Handling code");
  const handling = page.getByRole("textbox", { name: "Handling code", exact: true });
  await handling.fill("FRAGILE");
  await handling.press("Enter");
  await expect(property(page, "Handling code")).toHaveText("FRAGILE");
  await setDeliveryNote("Ready to dispatch");
  await editNote("Hand to reception");
  expect(await hostJSON(page, receiptPath)).toMatchObject({ record: { title: "Parcel received" } });
});
});
