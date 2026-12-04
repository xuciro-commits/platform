import { expect, test } from "@playwright/test";
import { coreSuite } from "../../scripts/package-fixtures.mjs";
import { input, installPackageDirect } from "./package-inputs";
import { hostJSON } from "./package-release";
import { createBlankWorkspace, verifyByMailbox } from "./saas";
import { submit } from "./support";

test("Stage 9: a new workspace installs the core suite and takes a CRM lead through production", async ({ page }) => {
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

  for (const [app, role] of [["geo", "user"], ["party", "user"], ["uom", "user"], ["item", "steward"]]) {
    await submit(page, "platform.member.grant", "platform.member", actor.principalId, { app, role });
  }
  for (const contract of ["stock.post/1", "stock.reserve/1", "stock.close/1", "stock.balance/1", "gl.post/1", "demand.plan/1", "supply.order/1", "supply.requisition/1"]) {
    await submit(page, "platform.protocol.bind", "platform.protocol", contract, { provider: "build" });
  }

  const read = async (type: string, id: string) => (await hostJSON<{ record: Record<string, unknown> }>(page, `/v1/records/${type}/${encodeURIComponent(id)}`)).record;
  const now = Date.now();
  const date = (days: number) => new Date(now + days * 86_400_000).toISOString().slice(0, 10);
  const due = date(14);
  const order = await test.step("Convert a lead and quote the same customer", async () => {
    await submit(page, "crm.lead.create", "crm.lead", "S9-LEAD", {
      fullname: "林宁", company: "云帆装备", email: "lin@yunfan.test", budget: { amount: 1000, currency: "CNY" },
    });
    await submit(page, "crm.lead.convert", "crm.lead", "S9-LEAD", { expectedclose: due, nextstep: "发送报价", nextstepdue: date(2) });
    const lead = await read("crm.lead", "S9-LEAD");
    expect(lead).toMatchObject({ state: "converted", deal: expect.any(String) });
    const deal = await read("crm.deal", String(lead.deal));
    expect(deal).toMatchObject({ lead: "S9-LEAD", account: expect.any(String) });
    const account = await read("crm.account", String(deal.account));
    await submit(page, "sales.customer.create", "sales.customer", "S9-CUSTOMER", { base: account.base, customerkind: "company" });
    await submit(page, "sales.customer.activate", "sales.customer", "S9-CUSTOMER", {});
    expect(await read("sales.customer", "S9-CUSTOMER")).toMatchObject({ state: "active", base: account.base, title: "云帆装备" });

    await submit(page, "inventory.warehouse.create", "inventory.warehouse", "MAIN", { title: "Main warehouse", code: "MAIN" });
    await submit(page, "item.category.create", "item.category", "S9-CATEGORY", { title: "Assembly items", code: "ASSEMBLY", valuation: "moving_average" });
    await submit(page, "item.master.create", "item.master", "S9-ASSEMBLY", { title: "Servo assembly", code: "S9-ASSEMBLY", kind: "goods", unit: "pcs", category: "S9-CATEGORY" });
    await submit(page, "sales.quotation.create", "sales.quotation", "S9-QUOTE", { title: "云帆装备伺服组件报价", customer: "S9-CUSTOMER", validuntil: due });
    await page.goto("/sales/sales.quotation/S9-QUOTE");
    const add = page.getByRole("button", { name: "Add a row", exact: true });
    await expect(add).toBeVisible();
    await add.focus();
    await add.evaluate((element) => {
      const clipboardData = new DataTransfer();
      clipboardData.setData("text/plain", "S9-ASSEMBLY\t\t2\t200\nS9-ASSEMBLY\t\t3\t200");
      element.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true }));
    });
    const lines = page.getByRole("table", { name: "Sales quotation lines", exact: true });
    await expect(lines.getByRole("button", { name: "Remove row", exact: true })).toHaveCount(2);
    await page.keyboard.press("Meta+Enter");
    await expect(lines.getByRole("row").filter({ hasText: "Servo assembly" })).toHaveCount(2);
    expect(await read("sales.quotation", "S9-QUOTE")).toMatchObject({ linecount: 2, total: 1000 });
    await submit(page, "sales.quotation.issue", "sales.quotation", "S9-QUOTE", {});
    await submit(page, "sales.quotation.makeorder", "sales.quotation", "S9-QUOTE", { deliverydate: due });
    const quote = await read("sales.quotation", "S9-QUOTE");
    expect(quote).toMatchObject({ state: "converted", order: expect.any(String) });
    const order = await read("sales.order", String(quote.order));
    expect(order).toMatchObject({ quotation: "S9-QUOTE", customer: "S9-CUSTOMER", linecount: 2, totalquantity: 5, total: 1000 });
    return String(quote.order);
  });

  await test.step("Plan the shortage, receive inspected material and finish production", async () => {
    await submit(page, "item.master.create", "item.master", "S9-STEEL", { title: "Alloy shaft", code: "S9-STEEL", kind: "material", unit: "pcs", category: "S9-CATEGORY" });
    await submit(page, "manufacturing.bom.create", "manufacturing.bom", "S9-BOM", { title: "Servo assembly BOM", product: "S9-ASSEMBLY", versioncode: "1.0" });
    await submit(page, "manufacturing.bomline.create", "manufacturing.bomline", "S9-BOM-LINE", { bom: "S9-BOM", component: "S9-STEEL", quantity: 2, scraprate: 0 });
    await submit(page, "manufacturing.bom.activate", "manufacturing.bom", "S9-BOM", {});
    await submit(page, "sales.order.confirm", "sales.order", order, {});
    await expect.poll(async () => (await read("sales.order", order)).shortage).toMatch(/short by/);
    await submit(page, "manufacturing.mrprun.create", "manufacturing.mrprun", "S9-MRP", { title: "Servo assembly net requirements" });
    await submit(page, "manufacturing.mrprun.execute", "manufacturing.mrprun", "S9-MRP", {});
    await expect.poll(async () => (await read("manufacturing.mrprun", "S9-MRP")).state).toBe("completed");
    expect(await read("manufacturing.plannedrequisition", "PREQ-00001")).toMatchObject({ material: "S9-STEEL", quantity: 10, sourceid: order });
    expect(await read("manufacturing.plannedworkorder", "PWO-00001")).toMatchObject({ material: "S9-ASSEMBLY", quantity: 5, sourceid: order });
    await submit(page, "manufacturing.plannedrequisition.confirm", "manufacturing.plannedrequisition", "PREQ-00001", {});
    const requisition = "REQ-MRP-PREQ-00001";
    await expect.poll(async () => (await read("manufacturing.plannedrequisition", "PREQ-00001")).generatedid).toBe(requisition);
    await submit(page, "purchasing.requisition.submit", "purchasing.requisition", requisition, {});
    await submit(page, "purchasing.requisition.approve", "purchasing.requisition", requisition, {});

    await submit(page, "party.organization.create", "party.organization", "S9-SUPPLIER-ORG", { name: "海岸金属" });
    await submit(page, "purchasing.supplier.create", "purchasing.supplier", "S9-SUPPLIER", { base: "S9-SUPPLIER-ORG", supplierkind: "company" });
    await submit(page, "purchasing.supplier.qualify", "purchasing.supplier", "S9-SUPPLIER", {});
    await submit(page, "purchasing.rfq.create", "purchasing.rfq", "S9-RFQ", { title: "Alloy shaft quotation request", request: requisition, supplier: "S9-SUPPLIER", deadline: due });
    await submit(page, "purchasing.rfq.open", "purchasing.rfq", "S9-RFQ", {});
    await submit(page, "purchasing.quotation.create", "purchasing.quotation", "S9-PURCHASE-QUOTE", { title: "Alloy shaft supplier quotation", rfq: "S9-RFQ", quantity: 10, unitprice: 10, currency: "CNY", quotedon: date(-1), validuntil: due });
    await submit(page, "purchasing.quotation.record", "purchasing.quotation", "S9-PURCHASE-QUOTE", {});
    await submit(page, "purchasing.quotation.makeorder", "purchasing.quotation", "S9-PURCHASE-QUOTE", { title: "Alloy shaft purchase order", quantity: 10, expectedon: due });
    const purchaseQuote = await read("purchasing.quotation", "S9-PURCHASE-QUOTE");
    const purchaseOrder = String(purchaseQuote.draftorder);
    await submit(page, "purchasing.order.approve", "purchasing.order", purchaseOrder, {});
    const orderedOn = String((await read("sales.order", order)).orderedon);
    const receipt = "S9-RECEIPT";
    await submit(page, "purchasing.receipt.create", "purchasing.receipt", receipt, { title: receipt, order: purchaseOrder, supplier: "S9-SUPPLIER", warehouse: "MAIN", receivedon: orderedOn });
    await submit(page, "purchasing.receiptline.create", "purchasing.receiptline", "S9-RECEIPT-LINE", { receipt, orderline: purchaseQuote.draftorderline, material: "S9-STEEL", warehouse: "MAIN", quantity: 10, unitprice: 10 });
    await submit(page, "quality.inspectiontemplate.create", "quality.inspectiontemplate", "S9-QC-TEMPLATE", { title: "Incoming alloy shaft", code: "SHAFT", versioncode: 1 });
    await submit(page, "quality.criterion.create", "quality.criterion", "S9-QC-VISUAL", { template: "S9-QC-TEMPLATE", title: "Surface finish", method: "visual", instructions: "Confirm the shaft has no visible cracks." });
    await submit(page, "quality.inspectiontemplate.activate", "quality.inspectiontemplate", "S9-QC-TEMPLATE", {});
    await submit(page, "quality.inspection.create", "quality.inspection", "S9-INSPECTION", { title: "Alloy shaft receiving inspection", template: "S9-QC-TEMPLATE", material: "S9-STEEL", direction: "incoming", source: receipt, samplecount: 1 });
    await submit(page, "quality.reading.create", "quality.reading", "S9-QC-READING", { inspection: "S9-INSPECTION", criterion: "S9-QC-VISUAL", sampleindex: 1, visualresult: "pass" });
    await submit(page, "quality.inspection.review", "quality.inspection", "S9-INSPECTION", {});
    expect(await read("quality.inspection", "S9-INSPECTION")).toMatchObject({ source: receipt, material: "S9-STEEL", state: "accepted" });
    await submit(page, "purchasing.receipt.post", "purchasing.receipt", receipt, {});
    await expect.poll(async () => (await read("purchasing.receipt", receipt)).state).toBe("posted");

    await submit(page, "manufacturing.plannedworkorder.confirm", "manufacturing.plannedworkorder", "PWO-00001", { bom: "S9-BOM", warehouse: "MAIN" });
    const workOrder = String((await read("manufacturing.plannedworkorder", "PWO-00001")).generatedworkorder);
    await submit(page, "manufacturing.workorder.release", "manufacturing.workorder", workOrder, {});
    await submit(page, "manufacturing.workorder.issue", "manufacturing.workorder", workOrder, { on: orderedOn });
    await expect.poll(async () => Number((await read("manufacturing.workorder", workOrder)).totalcost)).toBe(100);
    await submit(page, "manufacturing.workorder.complete", "manufacturing.workorder", workOrder, { on: orderedOn });
    await expect.poll(async () => (await read("manufacturing.workorder", workOrder)).state).toBe("completed");
    await submit(page, "sales.order.confirm", "sales.order", order, {});
    await expect.poll(async () => (await read("sales.order", order)).state).toBe("confirmed");
  });
  console.log(`Stage 9 lead through production in ${((performance.now() - started) / 1000).toFixed(1)}s`);
});
