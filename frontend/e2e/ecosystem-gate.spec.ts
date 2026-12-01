import { expect, test, type Page } from "@playwright/test";
import { addToLibrary } from "./package-inputs";
import { frozenPackage, hostJSON, saveProductVersion, sessionHeaders, titleField } from "./package-release";
import { screencast, sha, verifyByMailbox } from "./saas";
import { edit, open, property, submit } from "./support";

type Actor = { tenantId: string; principalId: string; session: string };

async function readActor(page: Page): Promise<Actor> {
  await expect(page.getByRole("button", { name: "Account", exact: true })).toBeVisible();
  const identity = await hostJSON<Omit<Actor, "session"> & { hostAdmin?: boolean }>(page, "/v1/me");
  expect(identity.hostAdmin ?? false).toBe(false);
  return { ...identity, session: await page.evaluate(() => sessionStorage.getItem("platform:session")!) };
}

async function switchActor(page: Page, actor: Actor) {
  await page.evaluate(session => sessionStorage.setItem("platform:session", session), actor.session);
  await page.goto("/home/overview");
  await expect(page.getByRole("button", { name: "Account", exact: true })).toBeVisible();
}

async function emailLogin(page: Page, email: string) {
  await page.evaluate(() => sessionStorage.removeItem("platform:session"));
  await page.goto("/signup");
  await verifyByMailbox(page, email);
}

async function blankWorkspace(page: Page, email: string, name: string, id: string) {
  await emailLogin(page, email);
  await expect(page.getByRole("heading", { level: 1, name: "Create workspace", exact: true })).toBeVisible();
  await page.getByRole("textbox", { name: /^Workspace name/ }).fill(name);
  await page.getByRole("textbox", { name: "Workspace URL", exact: true }).fill(id);
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await page.getByRole("radio", { name: "Blank workspace", exact: true }).click();
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await page.getByRole("button", { name: "Create workspace", exact: true }).click();
  const actor = await readActor(page);
  expect(actor.tenantId).toBe(id);
  return actor;
}

async function inviteActor(page: Page, email: string, workspace: string) {
  await page.goto("/admin/members");
  await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
  const invite = page.getByRole("dialog", { name: "Invite colleague" });
  await invite.getByRole("textbox", { name: /^Customer account/ }).fill(email);
  await invite.getByRole("button", { name: "Invite", exact: true }).click();
  await expect(invite).toBeHidden();
  await emailLogin(page, email);
  await page.getByRole("button", { name: "Accept invitation to " + workspace, exact: true }).click();
  return readActor(page);
}

const approvedOnly = "Only approved listings can be ordered";

async function publishSimulatedOrder(page: Page) {
  const project = "simulatedsales";
  const order = project + ".order";
  const listing = "platform.packagelisting";
  const listingField = (kind: string, field: string) => ({ op: "path", kind, args: [{ kind: "reference", ref: "listing" }], path: [field] });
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
  return order;
}

test("ecosystem stage 7 gate: publish, review, install, upgrade and reconcile from an empty host", async ({ page }) => {
  test.setTimeout(240_000);
  const started = performance.now();
  const stopRecording = await screencast(page, process.env.ECOSYSTEM_GATE_VIDEO_OUT);
  const steps: { name: string; seconds: number }[] = [];
  const done = (name: string) => steps.push({ name, seconds: Number(((performance.now() - started) / 1000).toFixed(1)) });
  const app = "directoryexample";
  const item = app + ".item";
  const service = "receiptdesk";
  const receipt = service + ".receipt";
  const contract = "directory.receipt";
  const supplement = "directoryaddon";
  const v1 = "0.1.0";
  const v2 = "0.1.1";
  const catalogPath = "/v1/package-catalogs/ecosystem-directory/catalog.json";
  const publisherEmail = "publisher@ecosystem.test";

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

  try {
    const health = await page.request.get("/healthz");
    expect(health.ok()).toBe(true);
    expect(await health.json()).toMatchObject({ status: "ok", tenants: 0, quarantined: 0 });
    await page.goto("/");

    const publisher = await blankWorkspace(page, publisherEmail, "示例发行商", "ecosystem-publisher");
    await submit(page, "platform.member.grant", "platform.member", publisher.principalId, { app: "build", role: "builder" });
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

    const directory = await blankWorkspace(page, "reviewer@ecosystem.test", "生态审核目录", "ecosystem-directory");
    await submit(page, "platform.setting.set", "platform.setting", "platform/packageDirectory", { value: "true" });
    const applicant = await inviteActor(page, publisherEmail, "生态审核目录");
    expect(applicant.tenantId).toBe(directory.tenantId);
    expect(applicant.principalId).not.toBe(directory.principalId);
    expect(await hostJSON<{ tenants: { id: string }[] }>(page, "/v1/me"))
      .toMatchObject({ tenants: expect.arrayContaining([{ id: publisher.tenantId, name: "示例发行商" }]) });
    await upload(app, v1, bytes);
    await upload(service, v1, capability);
    await upload(supplement, v1, extensionBytes);
    const pendingCatalog = await page.request.get(catalogPath);
    expect(await pendingCatalog.json()).toMatchObject({ version: 1, packages: [] });

    await switchActor(page, directory);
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
    done("publish and review");

    const buyerAdmin = await blankWorkspace(page, "buyer@ecosystem.test", "生态采购方", "ecosystem-buyer");
    const buyerMember = await inviteActor(page, "operator@ecosystem.test", "生态采购方");
    expect(buyerMember.tenantId).toBe(buyerAdmin.tenantId);
    expect(buyerMember.principalId).not.toBe(buyerAdmin.principalId);
    await switchActor(page, buyerAdmin);
    await submit(page, "platform.member.grant", "platform.member", buyerAdmin.principalId, { app: "build", role: "builder" });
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
      await submit(page, "platform.member.grant", "platform.member", buyerMember.principalId, { app: scope, role: "user" });
    }
    await page.goto("/admin/capabilities/" + encodeURIComponent(contract + "/1"));
    await page.getByRole("button", { name: /^Enable / }).click();
    await expect(page.getByText(/^Currently provided by /)).toBeVisible();

    await switchActor(page, buyerMember);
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

    await switchActor(page, buyerAdmin);
    const own = await createExtension("buyeraddon", "Buyer supplement", "Buyer note");
    await submit(page, "build.object.publish", "build.object", own, {}, 1);
    await submit(page, "platform.member.grant", "platform.member", buyerMember.principalId, { app: "buyeraddon", role: "user" });
    const editNote = async (value: string) => {
      await edit(page, "Buyer note");
      const input = page.getByRole("textbox", { name: "Buyer note", exact: true });
      await input.fill(value);
      await input.press("Enter");
      await expect(property(page, "Buyer note")).toHaveText(value);
    };
    await switchActor(page, buyerMember);
    await page.goto(recordURL);
    await editNote("Leave at reception");
    done("install and use");

    const orderId = "simulated-001";
    const title = "Simulated order 001";
    const amount = { title, buyer: buyerMember.tenantId, total: 12_508 };

    const order = await test.step("approve and install an upgrade after the buyer has recorded work", async () => {
      await switchActor(page, publisher);
      await submit(page, "build.object.edit", "build.object", item, { fields: [titleField, { name: "handling", title: "Handling code", type: "text" }] });
      const upgraded = await saveProductVersion(page, app, v2, [{ kind: "app", id: app }, { kind: "object", id: item }]);
      await switchActor(page, applicant);
      await upload(app, v2, upgraded);
      const pendingUpgrade = await page.request.get(catalogPath).then((response) => response.json());
      expect(pendingUpgrade.packages).not.toContainEqual(expect.objectContaining({ id: app, version: v2 }));
      await switchActor(page, directory);
      await submit(page, "platform.member.grant", "platform.member", directory.principalId, { app: "build", role: "builder" });
      const order = await publishSimulatedOrder(page);
      await expect(submit(page, order + ".create", order, orderId, { ...amount, listing: app + "@" + v2 }, 0)).rejects.toThrow(approvedOnly);
      await approve(app, v2);
      await switchActor(page, buyerAdmin);
      await hostJSON(page, "/v1/packages/libraries/refresh", {});
      await install("application", app, v2, upgraded, true);
      await expect(page.getByRole("listitem").filter({ hasText: "Directory example" })).toContainText(v2 + " · active");
      return order;
    });
    await switchActor(page, buyerMember);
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
    done("upgrade and preserve buyer work");

    await test.step("reconcile a simulated order against the original approved version", async () => {
      await switchActor(page, directory);
      const approved = app + "@" + v1;
      await submit(page, order + ".create", order, orderId, { ...amount, listing: approved }, 0);
      const view = await hostJSON<{ record: { publishershare: number; platformshare: number } }>(page, `/v1/records/${order}/${orderId}`);
      expect(view.record).toMatchObject({ ...amount, listing: approved, version: v1, sha256: digest, publisher: applicant.principalId, publishershare: 10_006, platformshare: 2_502 });
      expect(view.record.publishershare + view.record.platformshare).toBe(amount.total);

      await page.goto(`/ontology/objects/${order}/${orderId}`);
      await expect(page.getByRole("heading", { name: title, exact: true })).toBeVisible();
      await expect(property(page, "Buyer workspace")).toHaveText(buyerMember.tenantId);
      await expect(property(page, "Purchased version")).toHaveText(v1);
      await expect(property(page, "Publisher")).toHaveText(applicant.principalId);
      await expect(property(page, "Total (USD cents)")).toHaveText("12,508");
      await expect(property(page, "Publisher share (USD cents)")).toHaveText("10,006");
      await expect(property(page, "Platform share (USD cents)")).toHaveText("2,502");
    });
    done("reconcile the approved order");
    const elapsed = (performance.now() - started) / 1000;
    expect(elapsed).toBeLessThan(600);
    console.log("ECOSYSTEM_GATE", JSON.stringify({ elapsedSec: Number(elapsed.toFixed(1)), steps, frames: await stopRecording() }));
  } finally {
    await stopRecording();
  }
});
