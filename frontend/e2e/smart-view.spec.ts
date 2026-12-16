import { expect, type Page, test } from "@playwright/test";
import { installPackageDirect } from "./package-inputs";
import { hostJSON, sessionHeaders } from "./package-release";
import { signIn, submit } from "./support";

const address = "/crm/crm.account?view=" + encodeURIComponent(JSON.stringify({
  version: 1, layout: "smart", columns: ["title", "relationship", "territory", "pipeline", "wonrevenue", "owner"],
  sort: [{ direction: "ascending", sortKey: "title" }], filters: [], search: "", group: "none", subGroup: "none",
  lanes: "relationship", dates: "", until: "", after: "", scale: "day", month: "", density: "balanced", stickyStart: "none", stickyEnd: "none",
}));

async function fixtureLayout(page: Page, blocks: { kind: string; fields: string[] }[]) {
  await page.route("**/v1/ai/model-selection?purpose=generation", route => route.fulfill({ json: {
    resolvedDefault: "layout-fixture", models: [{ effective: { model: "layout-fixture", capabilities: { tools: true } } }],
  } }));
  await page.route("**/v1/ai/chat", route => route.fulfill({ json: {
    content: "", toolCalls: [{ name: "compose_view", id: "layout", arguments: { blocks } }],
  } }));
}

test("generated draft can opt into real record operations and save only the layout", async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 1480, height: 980 });
  const name = "Northwind Precision Manufacturing";
  const answer = await hostJSON<{ records: { id: string; title: string }[] }>(page, "/v1/records/crm.account");
  const account = answer.records.find(record => record.title === name)!;
  const read = () => hostJSON<{ record: { revision: number }; values: { relationship: string } }>(
    page, "/v1/records/crm.account/" + encodeURIComponent(account.id),
  );
  const before = await read();
  await fixtureLayout(page, [{ kind: "bars", fields: ["relationship"] }]);
  await page.goto(address);
  const panel = page.getByRole("region", { name: "Smart view" });
  const body = panel.getByRole("tabpanel");
  await panel.getByRole("button", { name: "New smart view" }).click();
  await body.getByRole("button", { name: "Suggest a view" }).click();
  await expect(body.getByText("AI preview", { exact: true })).toBeVisible();
  const table = body.getByRole("table", { name: "Records", exact: true });
  const row = table.getByRole("row").filter({ hasText: name });
  const editRelationship = row.getByRole("button", { name: "Edit Relationship", exact: true });
  const actions = row.getByRole("button", { name: "More actions", exact: true });
  await expect(row).toBeVisible();
  await expect(editRelationship).toHaveCount(0);
  await expect(actions).toHaveCount(0);
  expect((await read()).record.revision).toBe(before.record.revision);

  const tryDraft = body.getByRole("button", { name: "Try with live records" });
  await tryDraft.click();
  await expect(body.getByText("Working with live records")).toBeVisible();
  await expect(tryDraft).toHaveAttribute("aria-pressed", "true");
  await actions.click();
  await expect(page.getByRole("menuitem", { name: "Edit record", exact: true })).toBeVisible();
  await page.keyboard.press("Escape");
  await editRelationship.press("Enter");
  const next = before.values.relationship === "partner" ? "prospect" : "partner";
  await page.getByRole("option", { name: next === "partner" ? "Partner" : "Prospect", exact: true }).click();
  await expect.poll(async () => (await read()).values.relationship).toBe(next);
  await expect(row).toContainText(next === "partner" ? "Partner" : "Prospect");
  await tryDraft.click();
  await expect(editRelationship).toHaveCount(0);
  await expect(actions).toHaveCount(0);
  await body.getByRole("textbox", { name: "View name" }).fill("Customer relationship desk");
  await body.getByRole("button", { name: "Save as new tab" }).click();
  const saved = panel.getByRole("tab", { name: "Customer relationship desk", exact: true });
  await expect(saved).toHaveAttribute("aria-selected", "true");
  await expect(editRelationship).toHaveCount(1);
  expect((await read()).record.revision).toBe(before.record.revision + 1);
  await page.reload();
  await saved.click();
  await expect(editRelationship).toHaveCount(1);
  await expect(row).toContainText(next === "partner" ? "Partner" : "Prospect");
  await submit(page, "crm.account.edit", "crm.account", account.id,
    { relationship: before.values.relationship }, before.record.revision + 1);
  const view = (await hostJSON<{ id: string; title: string; revision: number }[]>(page, "/v1/views"))
    .find(candidate => candidate.title === "Customer relationship desk")!;
  await submit(page, "work.view.remove", "work.view", view.id, {}, view.revision);
});

test("built-in smart lenses stay stable; opt-in generation saves independently named personal tabs", async ({ page }, testInfo) => {
  await signIn(page);
  const requests: { model: string; messages: { role: string; content: string }[]; tools: { name: string }[]; maxTokens: number }[] = [];
  const blocks = [
    ["coverage", "owner"], ["bars", "relationship"], ["map", "relationship", "territory", "pipeline"],
    ["board", "relationship", "territory", "pipeline"], ["records", "relationship", "territory", "pipeline", "owner"],
  ];
  let release!: () => void;
  const held = new Promise<void>(resolve => { release = resolve; });
  await page.route("**/v1/ai/model-selection?purpose=generation", route => route.fulfill({ json: {
    resolvedDefault: "layout-fixture",
    models: [{ effective: { model: "layout-fixture", capabilities: { tools: true }, options: { maxTokens: 920 } } }],
  } }));
  await page.route("**/v1/ai/chat", async route => {
    requests.push(route.request().postDataJSON());
    const n = requests.length;
    if (n === 1) {
      await held;
      const args = { blocks: blocks.map(([kind, ...fields]) => ({ kind, fields })) };
      return route.fulfill({ json: { content: "", toolCalls: [{ name: "compose_view", id: "layout", arguments: args }], usage: {} } });
    }
    return route.fulfill({ json: { content: JSON.stringify({ blocks: [["records", "nonexistent"]] }), usage: {} } });
  });
  await page.setViewportSize({ width: 1536, height: 1000 });
  // Take the native list and board as the oracle, not a second copy of the field formatter.
  await page.goto("/crm/crm.account");
  const account = "Northwind Precision Manufacturing";
  const nativeRow = page.getByRole("row").filter({ hasText: account });
  const territory = { name: "Asia Pacific", exact: true };
  const nativeRef = nativeRow.getByRole("link", territory);
  await expect(nativeRef).toHaveAttribute("href", /crm\.territory\/apac$/);
  const href = (await nativeRef.getAttribute("href"))!;
  const pipeline = nativeRow.getByText(/^\$[1-9][\d,.]+ USD$/).first();
  await expect(pipeline).toBeVisible();
  const money = await pipeline.innerText();
  await page.getByRole("radio", { name: "Board", exact: true }).click();
  const lane = page.getByRole("region", { name: "Customer", exact: true });
  await expect(lane.getByRole("heading", { name: account })).toBeVisible();
  await expect(lane.getByRole("link", territory)).toHaveAttribute("href", href);
  await expect(lane.getByText(money, { exact: true })).toBeVisible();
  await page.goto(address);
  const panel = page.getByRole("region", { name: "Smart view" });
  const tab = (name: string) => panel.getByRole("tab", { name, exact: true });
  const body = panel.getByRole("tabpanel");
  const nodes = panel.locator(".react-flow__node");
  await expect(tab("Overview")).toHaveAttribute("aria-selected", "true");
  await tab("Records").click();
  const smartRow = body.getByRole("row").filter({ hasText: account });
  await expect(smartRow.getByRole("link", territory)).toHaveAttribute("href", href);
  await expect(smartRow.getByText(money, { exact: true })).toBeVisible();
  await tab("Count matrix").click();
  const intersection = body.getByRole("table", { name: "Count matrix" }).getByRole("button").first();
  await intersection.click();
  await expect(intersection).toHaveAttribute("aria-pressed", "true");
  await expect(body.getByRole("table", { name: "Records", exact: true })).toHaveCount(1);
  await intersection.click();
  await expect(intersection).toHaveAttribute("aria-pressed", "false");
  await expect(body.getByRole("table", { name: "Records", exact: true })).toHaveCount(0);
  await tab("Relationship map").click();
  await expect(nodes.first()).toBeVisible();
  expect(requests).toHaveLength(0);
  const boxes = await nodes.evaluateAll(list => list.map(el => {
    const { x, y, width, height } = el.getBoundingClientRect();
    return { x, y, width, height };
  }));
  expect(boxes.length).toBeGreaterThan(1);
  for (const a of boxes) {
    expect(a.height).toBeGreaterThanOrEqual(72);
    for (const b of boxes) {
      if (a === b) continue;
      expect(a.x + a.width <= b.x || a.y + a.height <= b.y || b.x + b.width <= a.x || b.y + b.height <= a.y).toBeTruthy();
    }
  }
  await page.screenshot({ path: testInfo.outputPath("built-in-map.png") });
  await nodes.first().click();
  await expect(body.getByRole("button", { name: "Clear selection" })).toBeVisible();
  await body.getByRole("button", { name: "Clear selection" }).click();
  await panel.getByRole("button", { name: "New smart view" }).click();
  await expect(tab("New view draft")).toHaveAttribute("aria-selected", "true");
  expect(requests).toHaveLength(0);
  await body.getByRole("button", { name: "Suggest a view" }).click();
  await expect(body.getByText("Composing view…")).toBeVisible();
  await expect(tab("Relationship map")).toBeVisible();
  release();
  await expect(body.getByText("AI preview", { exact: true })).toBeVisible();
  expect(requests).toHaveLength(1);
  const request = requests[0];
  const context = JSON.parse(request.messages[1].content);
  expect(request.model).toBe("@generation");
  expect(request.maxTokens).toBe(920);
  expect(request.tools.map(tool => tool.name)).toEqual(["compose_view"]);
  expect(Object.keys(context).sort()).toEqual(["current", "entity", "fields"]);
  expect(context.entity).toBe("crm.account");
  expect(context.fields.length).toBeLessThanOrEqual(36);
  expect(request.messages.map(m => m.content).join("")).not.toMatch(/C-1001|Northwind|245000|demo-account/i);
  await expect(body.getByText("Field coverage", { exact: true })).toBeVisible();
  await expect(body.getByText("Flow board", { exact: true })).toBeVisible();
  await expect(smartRow.getByRole("link", territory)).toHaveAttribute("href", href);
  await expect(smartRow.getByText(money, { exact: true })).toBeVisible();
  await expect(lane.getByRole("heading", { name: account })).toBeVisible();
  await expect(lane.getByRole("link", territory)).toHaveAttribute("href", href);
  await expect(lane.getByText(money, { exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("generated-preview.png") });
  const pickCustomer = body.getByRole("button", { name: "Customer", exact: true });
  await pickCustomer.click();
  await expect(pickCustomer).toHaveAttribute("aria-pressed", "true");
  await expect(body.getByText("Selected records · 1 / 3", { exact: true })).toBeVisible();
  await expect(body.getByRole("table", { name: "Records", exact: true })).toHaveCount(1);
  await expect(smartRow).toBeVisible();
  await expect(body.getByText("Harborline Logistics", { exact: true })).toHaveCount(0);
  await expect(body.getByRole("button", { name: "More actions", exact: true })).toHaveCount(0);
  await pickCustomer.click();
  await expect(pickCustomer).toHaveAttribute("aria-pressed", "false");
  expect(requests).toHaveLength(1);
  await body.getByRole("button", { name: "Edit layout" }).click();
  await expect(body.getByText("Layout order", { exact: true }).filter({ visible: true })).toBeVisible();
  await body.getByRole("button", { name: "Add block", exact: true }).click();
  await expect(body.getByText("Compare counts across two fields.", { exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("editor.png") });
  await body.getByRole("button", { name: "Preview full view", exact: true }).click();
  await body.getByRole("textbox", { name: "Describe the view" }).fill("Show more detail");
  await body.getByRole("button", { name: "Apply with AI" }).click();
  await expect(body.getByText(/model used unavailable fields or unsupported blocks/i)).toBeVisible();
  await expect(nodes.first()).toBeVisible();
  await expect(smartRow.getByRole("link", territory)).toHaveAttribute("href", href);
  await expect(body.getByRole("textbox", { name: "Describe the view" })).toHaveValue("Show more detail");
  expect(JSON.parse(requests[1].messages[1].content).request).toBe("Show more detail");
  await body.getByRole("textbox", { name: "View name" }).fill("Customers by relationship");
  await body.getByRole("button", { name: "Save as new tab" }).click();
  await expect(tab("Customers by relationship")).toHaveAttribute("aria-selected", "true");
  await expect(body.getByText("Saved for me")).toBeVisible();
  await tab("Count matrix").click();
  await panel.getByRole("button", { name: "New smart view" }).click();
  await body.getByRole("textbox", { name: "View name" }).fill("Territory review");
  await body.getByRole("button", { name: "Save as new tab" }).click();
  await expect(tab("Territory review")).toHaveAttribute("aria-selected", "true");
  await expect(tab("Customers by relationship")).toBeVisible();
  const personal = (await hostJSON<{ id: string; title: string; state: string; entity: string }[]>(page, "/v1/views"))
    .filter(view => view.entity === "crm.account" && view.id.startsWith("smart:"));
  expect(new Set(personal.map(view => view.id)).size).toBe(2);
  expect(JSON.parse(personal.find(v => v.title === "Customers by relationship")!.state).blocks).toEqual(blocks);
  expect(JSON.parse(personal.find(v => v.title === "Territory review")!.state).blocks).toEqual([["matrix", expect.any(String), expect.any(String)]]);
  await page.unroute("**/v1/ai/model-selection?purpose=generation");
  await page.route("**/v1/ai/model-selection?purpose=generation", route => route.fulfill({ json: {} }));
  await page.reload();
  await expect(tab("Overview")).toHaveAttribute("aria-selected", "true");
  await expect(tab("Territory review")).toBeVisible();
  await tab("Customers by relationship").click();
  await expect(body.getByText("Saved for me")).toBeVisible();
  await body.getByRole("button", { name: "Customize view" }).click();
  await expect(body.getByText(/No default AI model/)).toBeVisible();
  await expect(nodes.first()).toBeVisible();
  expect(requests).toHaveLength(2);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(nodes.first()).toBeHidden();
  await expect(body.getByText("Relationship map", { exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("personal-mobile.png") });
});
test("Helpdesk: the package's inbox opens a usable workbench and saves a personal copy without a model", async ({ page, browser }, testInfo) => {
  test.setTimeout(120_000);
  await signIn(page);
  await installPackageDirect(page, "helpdesk");
  const { principalId } = await hostJSON<{ principalId: string }>(page, "/v1/me");
  await submit(page, "platform.member.grant", "platform.member", principalId, { app: "helpdesk", role: "supervisor" });
  let calls = 0;
  await page.route("**/v1/ai/model-selection?purpose=generation", route => route.fulfill({ json: { models: [] } }));
  await page.route("**/v1/ai/chat", route => { calls++; return route.abort(); });
  await page.setViewportSize({ width: 1728, height: 1120 });
  await page.goto("/helpdesk/helpdesk.ticket");
  const subject = "SSO sign-in fails after quarterly certificate rotation";
  const escalated = page.getByRole("region", { name: "Escalated", exact: true });
  await expect(escalated.getByRole("heading", { name: subject })).toBeVisible();
  await page.getByRole("radio", { name: "Smart", exact: true }).click();
  const panel = page.getByRole("region", { name: "Smart view" });
  const body = panel.getByRole("tabpanel");
  const builtin = panel.getByRole("tab", { name: "Workbench", exact: true });
  const personal = panel.getByRole("tab", { name: "My service desk", exact: true });
  await builtin.click();
  await expect(escalated.getByRole("heading", { name: subject })).toBeVisible();
  const ticket = body.getByRole("row").filter({ hasText: subject });
  await expect(ticket).toContainText("Urgent");
  await expect(ticket).toContainText("Tier 2 engineering");
  await expect(ticket).toContainText("Met");
  await expect(body.getByRole("textbox", { name: "Describe the view" })).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath("helpdesk-workbench.png") });
  const filter = (name: string) => body.getByRole("button", { name, exact: true });
  const queue = filter("Technical support");
  const records = body.getByRole("table", { name: "Records", exact: true });
  const top = await queue.evaluate(el => el.getBoundingClientRect().top);
  const audio = filter("Sound effects");
  await expect(audio).toHaveAttribute("aria-pressed", "false");
  await audio.click();
  await expect(audio).toHaveAttribute("aria-pressed", "true");
  await queue.click();
  await expect(queue).toHaveAttribute("aria-pressed", "true");
  expect(await queue.evaluate(el => el.getBoundingClientRect().top)).toBeCloseTo(top, 0);
  await expect(body.getByText("Selected records · 2 / 5", { exact: true })).toBeVisible();
  await expect(records).toHaveCount(1);
  await expect(records.getByRole("row")).toHaveCount(3);
  await expect(body.getByRole("heading", { name: subject })).toHaveCount(0);
  await expect(ticket).toHaveCount(0);
  await expect(filter("Urgent")).toBeDisabled();
  await filter("High").press("Enter");
  await expect(body.getByText("Selected records · 1 / 5", { exact: true })).toBeVisible();
  await expect(records.getByRole("row")).toHaveCount(2);
  await expect(records).toContainText("Webhook retry");
  await expect(body.getByRole("heading", { name: /Webhook retry/ })).toHaveCount(1);
  await page.screenshot({ path: testInfo.outputPath("helpdesk-intersection.png"), animations: "disabled" });
  await filter("High").press("Escape");
  await expect(queue).toHaveAttribute("aria-pressed", "false");
  await expect(ticket).toBeVisible();
  await filter("Has value").click();
  await expect(body.getByText("Selected records · 5 / 5")).toBeVisible();
  await filter("Clear selection").click();
  await filter("Stage · Escalated").click();
  await expect(body.getByText("Selected records · 1 / 5")).toBeVisible();
  await expect(ticket).toBeVisible();
  await escalated.getByRole("button", { name: "More actions", exact: true }).click();
  await expect(page.getByRole("menuitem").first()).toBeVisible();
  await page.keyboard.press("Escape");
  await filter("Clear selection").click();
  await panel.getByRole("button", { name: "New smart view" }).click();
  await expect(body.getByText(/No default AI model/)).toBeVisible();
  await expect(ticket).toContainText("Tier 2 engineering");
  await body.getByRole("textbox", { name: "View name" }).fill("My service desk");
  await body.getByRole("button", { name: "Save as new tab" }).click();
  await expect(personal).toHaveAttribute("aria-selected", "true");
  await audio.click();
  await expect(audio).toHaveAttribute("aria-pressed", "false");
  await page.reload();
  await expect(builtin).toBeVisible();
  await personal.click();
  await expect(ticket).toContainText("Urgent");
  await expect(escalated.getByRole("heading", { name: subject })).toBeVisible();
  await expect(body.getByText("Saved for me")).toBeVisible();
  await queue.click();
  await expect(ticket).toHaveCount(0);
  await filter("Clear selection").click();
  await expect(ticket).toBeVisible();
  expect(calls).toBe(0);
  const zh = await browser.newPage({ locale: "zh-CN", colorScheme: "dark", reducedMotion: "reduce", viewport: { width: 1680, height: 1080 } });
  try {
    await signIn(zh);
    await zh.goto("/helpdesk/helpdesk.ticket");
    await zh.getByRole("radio", { name: /^智能视图$|^Smart$/ }).click();
    const panel = zh.getByRole("region", { name: /^智能视图$|^Smart view$/ });
    await panel.getByRole("tab", { name: /^处理台$|^Workbench$/ }).click();
    await expect(panel.getByRole("table")).toBeVisible();
    await expect(panel.getByRole("heading", { name: subject })).toBeVisible();
    await expect(zh.locator("html")).toHaveAttribute("lang", "zh-CN");
    const ink = () => panel.getByRole("tab").first().evaluate(el => getComputedStyle(el).color);
    const darkInk = await ink();
    await zh.screenshot({ path: testInfo.outputPath("desk-dark.png"), animations: "disabled" });
    await zh.emulateMedia({ colorScheme: "light" });
    await expect.poll(ink).not.toBe(darkInk);
    await zh.screenshot({ path: testInfo.outputPath("desk-light.png"), animations: "disabled" });
    await zh.setViewportSize({ width: 390, height: 844 });
    await expect(panel.getByRole("table")).toBeVisible();
    await zh.screenshot({ path: testInfo.outputPath("desk-mobile.png"), animations: "disabled" });
    await panel.getByRole("radio", { name: "优先级", exact: true }).click();
    await panel.getByRole("button", { name: "Urgent", exact: true }).click();
    await expect(panel.getByText("已筛选 · 1 / 5")).toBeVisible();
    expect(await zh.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    await zh.setViewportSize({ width: 1536, height: 950 });
    await zh.goto(address);
    await panel.getByRole("tab", { name: /^关系图谱$|^Relationship map$/ }).click();
    await expect(panel.locator(".react-flow__node").first()).toBeVisible();
    await zh.screenshot({ path: testInfo.outputPath("accounts-map.png"), animations: "disabled" });
  } finally {
    await zh.close();
  }
});
test("Deals: the built-in record table keeps the native account link, stage and currency", async ({ page }, testInfo) => {
  await signIn(page);
  await page.setViewportSize({ width: 1536, height: 1000 });
  await page.goto("/crm/crm.deal");
  await page.getByRole("radio", { name: "Table", exact: true }).click();
  const row = page.getByRole("row").filter({ hasText: "Northwind Regional CRM Expansion" });
  const account = row.getByRole("link", { name: "Northwind Precision Manufacturing", exact: true });
  await expect(account).toHaveAttribute("href", /crm\.account\/demo-account-1$/);
  const link = (await account.getAttribute("href"))!;
  const amount = row.getByText("$245,000.00 USD", { exact: true });
  await expect(amount).toBeVisible();
  await expect(row).toContainText("Negotiation");
  await page.getByRole("radio", { name: "Smart", exact: true }).click();
  const panel = page.getByRole("region", { name: "Smart view" });
  await expect(panel.getByRole("tab", { name: "Overview", exact: true })).toHaveAttribute("aria-selected", "true");
  await expect(account).toHaveAttribute("href", link);
  await expect(amount).toBeVisible();
  await expect(row).toContainText("Negotiation");
  await expect(panel.getByRole("row").filter({ hasText: "Northwind Regional CRM Expansion" })).toHaveCount(1);
  await page.screenshot({ path: testInfo.outputPath("deals-semantic-table.png") });
});
test("Sorting reloads records without replacing the current lens or draft; Enter opens that row", async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 1536, height: 1000 });
  await page.route("**/v1/ai/model-selection?purpose=generation", route => route.fulfill({ json: { models: [] } }));
  await page.goto(address);
  const account = "Northwind Precision Manufacturing";
  const panel = page.getByRole("region", { name: "Smart view" });
  const tab = (name: string) => panel.getByRole("tab", { name, exact: true });
  const body = panel.getByRole("tabpanel");
  await tab("Records").click();
  const smartRow = body.getByRole("row").filter({ hasText: account });
  const pipelineHeader = body.getByRole("columnheader", { name: "Open pipeline", exact: true });
  await pipelineHeader.getByRole("button").click();
  await expect(pipelineHeader).toHaveAttribute("aria-sort", "ascending");
  await expect(tab("Records")).toHaveAttribute("aria-selected", "true");
  await smartRow.press("Enter");
  await expect(smartRow).toHaveAttribute("aria-current", "true");
  const detail = page.getByRole("dialog", { name: "Details", exact: true });
  await expect(detail.getByRole("heading", { name: account })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(detail).toBeHidden();
  await panel.getByRole("button", { name: "New smart view" }).click();
  const name = body.getByRole("textbox", { name: "View name" });
  await name.fill("Unfinished customer view");
  await pipelineHeader.getByRole("button").click();
  await expect(pipelineHeader).toHaveAttribute("aria-sort", "descending");
  await expect(tab("New view draft")).toHaveAttribute("aria-selected", "true");
  await expect(name).toHaveValue("Unfinished customer view");
});
const mfg = (shortName: string) => "manufacturing." + shortName;
const mfgId = { product: "SV-FG-BOT", subassembly: "SV-SUB-ARM", axle: "SV-SERVO", part: "SV-MAT-ROD", primary: "SV-BOM-FG", empty: "SV-BOM-EMPTY", design: "SV-DESIGN", neighbor: "SV-NEIGHBOR" };
const mfgName = { product: "Collaborative robot", subassembly: "Robot arm module", axle: "Servo drive", part: "Alloy shaft", primary: "Robot production BOM", empty: "Robot BOM without components", design: "Robot assembly design", neighbor: "Separate assembly design" };

async function seedManufacturing(page: Page) {
  await signIn(page);
  const seeded = await page.request.get("/v1/records/manufacturing.bom_creator_line/SV-OTHER-REUSED", { headers: await sessionHeaders(page) });
  if (seeded.ok()) return;
  for (const pkg of ["uom-next", "item-master", "stock-contract", "gl-contract", "plan-contract", "manufacturing"]) {
    await installPackageDirect(page, pkg);
  }
  for (const [member, app, role] of [
    ["admin-1", "uom", "user"], ["admin-1", "item", "steward"], ["admin-1", "manufacturing", "manager"],
    ["user-1", "uom", "user"], ["user-1", "item", "user"], ["user-1", "manufacturing", "reader"],
  ]) {
    await submit(page, "platform.member.grant", "platform.member", member, { app, role });
  }
  for (const [key, kind] of [["product", "goods"], ["subassembly", "goods"], ["axle", "goods"], ["part", "material"]] as const) {
    await submit(page, "item.master.create", "item.master", mfgId[key], { title: mfgName[key], code: mfgId[key], kind, unit: "pcs" });
  }
  for (const [key, versioncode] of [["primary", "1.0"], ["empty", "2.0"]] as const) {
    await submit(page, mfg("bom.create"), mfg("bom"), mfgId[key], { title: mfgName[key], product: mfgId.product, versioncode });
  }
  await submit(page, mfg("bomline.create"), mfg("bomline"), "SV-BOM-FG-LINE", { bom: mfgId.primary, component: mfgId.subassembly, quantity: 2, scraprate: 0 });
  for (const key of ["design", "neighbor"] as const) {
    await submit(page, mfg("bom_creator.create"), mfg("bom_creator"), mfgId[key], {
      title: mfgName[key], product: mfgId.product, quantity: 1, versioncode: "3.0", costbasis: "valuationrate", currency: "CNY",
    });
  }
  for (const [parent, id, idx, parentrow, component, quantity, unitrate, isexpandable] of [
    // IDs and insertion order deliberately disagree with idx.
    [mfgId.design, "SV-DESIGN-A", 30, 20, mfgId.part, 3, 2.25, false],
    [mfgId.design, "SV-DESIGN-B", 10, 0, mfgId.subassembly, 2, 0, true],
    [mfgId.design, "SV-DESIGN-C", 20, 10, mfgId.axle, 1, 0, true],
    [mfgId.design, "SV-DESIGN-MISSING", 40, 99, mfgId.part, 4, 1, false],
    [mfgId.neighbor, "SV-OTHER-PARENT", 99, 0, mfgId.part, 7, 1, true],
    [mfgId.neighbor, "SV-OTHER-REUSED", 10, 99, mfgId.subassembly, 11, 1, false],
  ] as const) {
    await submit(page, mfg("bom_creator_line.create"), mfg("bom_creator_line"), id, { parent, idx, parentrow, component, quantity, unitrate, isexpandable });
  }
}
test("Manufacturing: Smart Records uses the real BOM action, approval, and revision", async ({ page, browser }, testInfo) => {
  test.setTimeout(180_000);
  await seedManufacturing(page);
  const type = mfg("bom");
  const path = "/manufacturing/" + type;
  const readBOM = async (id: string, actor = page) =>
    hostJSON<{ record: { state: string; revision: number; remarks?: string }; actions?: { schema: string; allowed: boolean; reason?: string }[] }>(actor, "/v1/records/" + type + "/" + id);
  const activate = "Activate BOM";
  const before = await readBOM(mfgId.primary);
  expect(before.record.state).toBe("draft");
  expect(before.actions?.find(action => action.schema === mfg("bom.activate"))?.allowed).toBe(true);

  const reader = await browser.newPage();
  const competing = await browser.newPage();
  try {
    await signIn(reader, "user-1 · acceptance");
    const readerView = await readBOM(mfgId.primary, reader);
    expect(readerView.actions?.some(action => action.schema === mfg("bom.activate") && action.allowed) ?? false).toBe(false);
    await reader.goto(path);
    await reader.getByRole("radio", { name: "Smart", exact: true }).click();
    const restrictedPanel = reader.getByRole("region", { name: "Smart view" });
    await restrictedPanel.getByRole("tab", { name: "Records", exact: true }).click();
    const restricted = restrictedPanel.getByRole("row").filter({ hasText: mfgName.primary });
    await expect(restricted).toBeVisible();
    await expect(restricted.getByRole("button", { name: "More actions", exact: true })).toHaveCount(0);

    await signIn(competing);
    const calls: { expectedRevision: number; target: { type: string; id: string } }[] = [];
    page.on("request", request => {
      const body = request.url().endsWith("/v1/submissions") && request.postDataJSON();
      if (body && body.schema.name === mfg("bom.activate")) calls.push(body);
    });
    await page.setViewportSize({ width: 1580, height: 1000 });
    await page.goto(path);
    await page.getByRole("radio", { name: "Smart", exact: true }).click();
    const panel = page.getByRole("region", { name: "Smart view" });
    const records = panel.getByRole("tab", { name: "Records", exact: true });
    await records.click();
    const row = panel.getByRole("row").filter({ hasText: mfgName.primary });
    const empty = panel.getByRole("row").filter({ hasText: mfgName.empty });
    await panel.getByRole("button", { name: "New smart view", exact: true }).click();
    await expect(row).toBeVisible();
    await expect(row.getByRole("button", { name: "More actions", exact: true })).toHaveCount(0);
    await panel.getByRole("button", { name: "Discard draft", exact: true }).click();
    await expect(records).toHaveAttribute("aria-selected", "true");
    await expect(empty).toBeVisible();
    const emptyBOM = await readBOM(mfgId.empty);
    expect(emptyBOM.actions?.find(action => action.schema === mfg("bom.activate"))?.allowed).toBe(false);
    await empty.getByRole("button", { name: "More actions", exact: true }).click();
    await expect(page.getByRole("menuitem", { name: activate, exact: true })).toHaveCount(0);
    await page.keyboard.press("Escape");
    const confirm = page.getByRole("alertdialog");
    const open = async () => {
      await row.getByRole("button", { name: "More actions", exact: true }).click();
      await page.getByRole("menuitem", { name: activate, exact: true }).click();
      await expect(confirm).toContainText(mfgName.primary);
    };

    await open();
    expect(calls).toHaveLength(0);
    await confirm.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(confirm).toBeHidden();
    expect((await readBOM(mfgId.primary)).record).toMatchObject({ revision: before.record.revision, state: "draft" });

    await open();
    await submit(competing, mfg("bom.edit"), type, mfgId.primary, { remarks: "A second session updated the drawing note." }, before.record.revision);
    await confirm.getByRole("button", { name: activate, exact: true }).click();
    await expect(confirm).toBeHidden();
    await expect(page.getByRole("region", { name: "Notifications" }).getByText("This action is no longer available.", { exact: true })).toBeVisible();
    expect(calls).toHaveLength(0);
    expect((await readBOM(mfgId.primary)).record).toMatchObject({ revision: before.record.revision + 1, state: "draft" });
    await expect(records).toHaveAttribute("aria-selected", "true");

    // The host accepts this transition only after we load its current revision.
    await fixtureLayout(page, [{ kind: "records", fields: ["state", "remarks"] }]);
    await page.reload();
    await records.click();
    await panel.getByRole("button", { name: "New smart view", exact: true }).click();
    const task = panel.getByRole("tabpanel");
    await task.getByRole("button", { name: "Suggest a view" }).click();
    await expect(task.getByText("AI preview", { exact: true })).toBeVisible();
    await expect(row.getByRole("button", { name: "More actions", exact: true })).toHaveCount(0);
    await task.getByRole("button", { name: "Try with live records" }).click();
    await open();
    await page.screenshot({ path: testInfo.outputPath("manufacturing-confirm-activate.png"), animations: "disabled" });
    await confirm.getByRole("button", { name: activate, exact: true }).click();
    await expect.poll(async () => (await readBOM(mfgId.primary)).record.state).toBe("active");
    expect((await readBOM(mfgId.primary)).record.revision).toBe(before.record.revision + 2);
    expect(calls[0]).toMatchObject({ expectedRevision: before.record.revision + 1, target: { type, id: mfgId.primary } });
    await expect(row).toContainText("Active");
    await expect(panel.getByRole("tab", { name: "New view draft" })).toHaveAttribute("aria-selected", "true");
  } finally {
    await reader.close();
    await competing.close();
  }
});
test("Manufacturing: assembly structure scopes parent rows to one design and edits the real line", async ({ page, browser }, testInfo) => {
  test.setTimeout(180_000);
  await seedManufacturing(page);
  const creator = mfg("bom_creator");
  const line = mfg("bom_creator_line");
  const path = "/manufacturing/" + creator + "/" + mfgId.design;
  const entities = await hostJSON<{ type: string; display: string; fields: { name: string; type: string; ref?: string; inverse?: string }[];
    constraints?: { kind: string; fields: string[] }[] }[]>(page, "/v1/entities");
  const shape = entities.find(entity => entity.type === line);
  expect(shape).toMatchObject({ display: "component",
    fields: expect.arrayContaining([
      expect.objectContaining({ name: "parent", type: "reference", ref: creator, inverse: "items" }),
      expect.objectContaining({ name: "idx", type: "integer" }), expect.objectContaining({ name: "parentrow", type: "integer" }),
    ]),
    constraints: expect.arrayContaining([expect.objectContaining({ kind: "unique", fields: ["parent", "idx"] })]),
  });
  const before = await hostJSON<{ partial: boolean; records: { id: string; idx: number; parentrow?: number; parent: string }[] }>(page,
    "/v1/record-sets/" + creator + "/" + mfgId.design + "/items");
  expect(before.partial).toBe(false);
  expect(before.records.map(row => row.parent)).toEqual(Array(4).fill(mfgId.design));
  expect(before.records.map(row => [row.idx, row.parentrow ?? 0]).sort((a, b) => a[0] - b[0])).toEqual([[10, 0], [20, 10], [30, 20], [40, 99]]);
  const readLine = (actor = page) => hostJSON<{ record: { revision: number; quantity: number | string; linecost: number | string }; actions?: { schema: string; allowed: boolean }[] }>(
    actor, "/v1/records/" + line + "/SV-DESIGN-A");
  const original = await readLine();
  expect(original.actions?.find(action => action.schema === line + ".edit")?.allowed).toBe(true);
  await page.setViewportSize({ width: 1680, height: 1120 });
  await page.goto(path);
  const main = page.getByRole("main");
  const assembly = main.getByRole("radio", { name: "Assembly structure", exact: true });
  const list = main.getByRole("radio", { name: "Line items", exact: true });
  await expect(assembly).toBeChecked();

  const table = main.getByRole("table", { name: "BOM creator components", exact: true });
  const row = (text: string) => table.getByRole("row").filter({ hasText: text });
  const root = row(mfgName.subassembly);
  const subassembly = row(mfgName.axle);
  const leaf = row(mfgName.part);
  await expect(root).toBeVisible();
  await expect(subassembly).toBeVisible();
  await expect(leaf).toBeVisible();
  await expect(root).toHaveAttribute("aria-level", "1");
  await expect(subassembly).toHaveAttribute("aria-level", "2");
  await expect(leaf).toHaveAttribute("aria-level", "3");
  const y = async (locator: typeof root) => (await locator.boundingBox())!.y;
  expect(await y(root)).toBeLessThan(await y(subassembly));
  expect(await y(subassembly)).toBeLessThan(await y(leaf));
  await expect(root.getByRole("link", { name: mfgName.subassembly, exact: true })).toHaveAttribute("href", /item\.master\/SV-SUB-ARM$/);
  // The foreign design's idx=99 cannot satisfy the missing parent in this one.
  await expect(table.getByText("7", { exact: true })).toHaveCount(0);
  await expect(table.getByText("11", { exact: true })).toHaveCount(0);
  const detached = main.getByRole("table", { name: "Rows outside the assembly", exact: true });
  await expect(detached.getByText("Parent not in visible records", { exact: true })).toBeVisible();
  await expect(detached.getByText("#40", { exact: true })).toBeVisible();
  await root.getByRole("button", { name: /Collapse/ }).click();
  await expect(subassembly).toBeHidden();
  await expect(leaf).toBeHidden();
  await root.getByRole("button", { name: /Expand/ }).click();
  await expect(leaf).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath("manufacturing-assembly.png"), animations: "disabled" });

  await leaf.getByRole("button", { name: "Edit Quantity per batch", exact: true }).click();
  const quantity = leaf.getByRole("spinbutton", { name: "Quantity per batch", exact: true })
    .or(leaf.getByRole("textbox", { name: "Quantity per batch", exact: true }));
  await quantity.fill("3.5");
  await quantity.press("Enter");
  await expect.poll(async () => String((await readLine()).record.quantity)).toBe("3.5");
  expect((await readLine()).record.revision).toBe(original.record.revision + 1);
  expect(Number((await readLine()).record.linecost)).toBe(7.88);
  await expect(assembly).toBeChecked();
  await expect(row(mfgName.part).filter({ has: page.getByText("3.5", { exact: true }) })).toBeVisible();

  const competing = await browser.newPage();
  try {
    await signIn(competing);
    await page.bringToFront();
    await leaf.getByRole("button", { name: "Edit Quantity per batch", exact: true }).click();
    await quantity.fill("4.5");
    await submit(competing, line + ".edit", line, "SV-DESIGN-A", { quantity: 5.5 }, original.record.revision + 1);
    await quantity.press("Enter");
    const conflict = page.getByRole("dialog").filter({ has: page.getByRole("heading", { name: "Someone saved this first", exact: true }) });
    await expect(conflict).toBeVisible();
    await expect(conflict.getByText("4.5", { exact: true })).toBeVisible();
    await expect(conflict.getByText("5.5", { exact: true })).toBeVisible();
    expect(String((await readLine()).record.quantity)).toBe("5.5");
    await conflict.getByRole("button", { name: "Keep saved", exact: true }).click();
    await expect(conflict).toBeHidden();
    expect((await readLine()).record.revision).toBe(original.record.revision + 2);
    await expect(leaf.getByText("5.5", { exact: true })).toBeVisible();
  } finally {
    await competing.close();
  }

  await list.click();
  await expect(list).toBeChecked();
  await expect(table.getByText("5.5", { exact: true })).toBeVisible();

  const reader = await browser.newPage();
  try {
    await signIn(reader, "user-1 · acceptance");
    expect((await readLine(reader)).actions?.some(action => action.schema === line + ".edit" && action.allowed) ?? false).toBe(false);
    await reader.goto(path);
    const tree = reader.getByRole("table", { name: "BOM creator components", exact: true });
    await expect(tree.getByRole("row").filter({ hasText: mfgName.axle })).toBeVisible();
    await expect(tree.getByRole("button", { name: "Edit Quantity per batch", exact: true })).toHaveCount(0);
  } finally {
    await reader.close();
  }
});
test("Routing: display step time in declared order and edit the real draft", async ({ page }, info) => {
  test.setTimeout(180_000);
  await seedManufacturing(page);
  await submit(page, mfg("routing.create"), mfg("routing"), "SV-ROUTE", { title: "Robot assembly process", product: mfgId.product });
  for (const [idx, title, time] of [[30, "Inspect", 9], [10, "Cut", 12], [20, "Assemble", 24]] as const) {
    const workstation = "SV-WS-" + idx, operation = "SV-OP-" + idx;
    await submit(page, mfg("workstation.create"), mfg("workstation"), workstation, { title: title + " station", code: workstation, hourlyrate: 90, capacity: 2 });
    await submit(page, mfg("operation.create"), mfg("operation"), operation, { title, workstation, stdminutes: time });
    await submit(page, mfg("routingstep.create"), mfg("routingstep"), "SV-STEP-" + idx, { parent: "SV-ROUTE", idx, operation, workstation, timeminutes: time, notes: "Robot " + title });
  }
  await page.setViewportSize({ width: 1560, height: 1040 });
  await page.goto("/manufacturing/manufacturing.routing/SV-ROUTE");
  await expect(page.getByRole("radio", { name: "Step times" })).toBeChecked();
  const table = page.getByRole("table", { name: "Routing steps", exact: true });
  await expect(table.getByRole("row")).toHaveText([/.*/, /Cut/, /Assemble/, /Inspect/]);
  const middle = table.getByRole("row").filter({ hasText: "Assemble" });
  await middle.getByRole("button", { name: "Edit Operation minutes" }).click();
  const editor = middle.getByRole("spinbutton").or(middle.getByRole("textbox"));
  await editor.fill("18.5");
  await editor.press("Enter");
  await expect.poll(async () => String((await hostJSON<{ record: { timeminutes: number } }>(page, "/v1/records/manufacturing.routingstep/SV-STEP-20")).record.timeminutes)).toBe("18.5");
  await expect(middle.getByText("18.5", { exact: true })).toBeVisible();
  await expect(page.getByText("39.5", { exact: true })).toBeVisible();
  await page.screenshot({ path: info.outputPath("route.png"), animations: "disabled" });
  await page.getByRole("radio", { name: "Line items" }).click();
  await expect(table.getByText("18.5", { exact: true })).toBeVisible();
});
