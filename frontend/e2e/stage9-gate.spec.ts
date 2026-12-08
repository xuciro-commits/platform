import { expect, test } from "@playwright/test";
import { coreSuite } from "../../scripts/package-fixtures.mjs";
import { input, installPackageDirect } from "./package-inputs";
import { hostJSON } from "./package-release";
import { createBlankWorkspace, screencast, startSmtpSink, verifyByMailbox } from "./saas";
import { open, submit } from "./support";

const decodeQ = (raw: string) =>
  raw.replace(/=\?utf-8\?q\?([^?]+)\?=/gi, (_, body: string) => {
    const bytes: number[] = [];
    for (let i = 0; i < body.length; i += 1) {
      if (body[i] === "_") bytes.push(0x20);
      else if (body[i] === "=" && /^[0-9a-f]{2}$/i.test(body.slice(i + 1, i + 3))) {
        bytes.push(Number.parseInt(body.slice(i + 1, i + 3), 16));
        i += 2;
      } else bytes.push(body.charCodeAt(i));
    }
    return Buffer.from(bytes).toString("utf8");
  });

test("Stage 9: a blank workspace installs the core suite and completes CRM, MRP, QC, production, GL close and support triage under ten minutes", async ({ page, browser }) => {
  test.setTimeout(600_000);
  const started = performance.now();
  const stopRecording = await screencast(page, process.env.STAGE9_GATE_VIDEO_OUT);
  const mail = await startSmtpSink();
  const colleagueContext = await browser.newContext();

  try {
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
      ["helpdesk", "agent"],
    ];
    for (const [app, role] of roles) {
      await submit(page, "platform.member.grant", "platform.member", actor.principalId, { app, role });
    }

    await page.goto("/delivery/installations");
    await expect(page.getByRole("heading", { level: 1, name: "Installations", exact: true })).toBeVisible();
    for (const title of ["CRM", "Sales", "Purchasing", "Inventory", "Quality management", "Manufacturing", "Accounting", "HR", "Assets", "Projects", "Helpdesk"]) {
      await expect(page.getByRole("link", { name: title, exact: true }).first()).toBeVisible();
    }
    const suiteReadySec = Number(((performance.now() - started) / 1000).toFixed(1));
    console.log(`Stage 9 workspace with ${coreSuite.length} ready packages in ${suiteReadySec}s`);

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

    const { order, partyBase } = await test.step("Convert a lead and quote the same customer", async () => {
      await submit(page, "crm.lead.create", "crm.lead", "S9-LEAD", {
        fullname: "林宁", company: "云帆装备", email: "lin@yunfan.test", owner: actor.principalId, budget: { amount: 1000, currency: "CNY" },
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
      const createdOrder = await read("sales.order", String(quote.order));
      expect(createdOrder).toMatchObject({ quotation: "S9-QUOTE", customer: "S9-CUSTOMER", linecount: 2, totalquantity: 5, total: 1000 });
      return { order: String(quote.order), partyBase: String(account.base) };
    });

    const { purchaseOrder, purchaseOrderLine, receipt, receiptLine, orderedOn } = await test.step("Plan the shortage, receive inspected material and finish production", async () => {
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
      const createdPo = String(purchaseQuote.draftorder);
      await submit(page, "purchasing.order.approve", "purchasing.order", createdPo, {});
      const orderDate = String((await read("sales.order", order)).orderedon);
      const receiptId = "S9-RECEIPT";
      const receiptLineId = "S9-RECEIPT-LINE";
      await submit(page, "purchasing.receipt.create", "purchasing.receipt", receiptId, { title: receiptId, order: createdPo, supplier: "S9-SUPPLIER", warehouse: "MAIN", receivedon: orderDate });
      await submit(page, "purchasing.receiptline.create", "purchasing.receiptline", receiptLineId, { receipt: receiptId, orderline: purchaseQuote.draftorderline, material: "S9-STEEL", warehouse: "MAIN", quantity: 10, unitprice: 10 });
      await submit(page, "quality.inspectiontemplate.create", "quality.inspectiontemplate", "S9-QC-TEMPLATE", { title: "Incoming alloy shaft", code: "SHAFT", versioncode: 1 });
      await submit(page, "quality.criterion.create", "quality.criterion", "S9-QC-VISUAL", { template: "S9-QC-TEMPLATE", title: "Surface finish", method: "visual", instructions: "Confirm the shaft has no visible cracks." });
      await submit(page, "quality.inspectiontemplate.activate", "quality.inspectiontemplate", "S9-QC-TEMPLATE", {});
      await submit(page, "quality.inspection.create", "quality.inspection", "S9-INSPECTION", { title: "Alloy shaft receiving inspection", template: "S9-QC-TEMPLATE", material: "S9-STEEL", direction: "incoming", source: receiptId, samplecount: 1 });
      await submit(page, "quality.reading.create", "quality.reading", "S9-QC-READING", { inspection: "S9-INSPECTION", criterion: "S9-QC-VISUAL", sampleindex: 1, visualresult: "pass" });
      await submit(page, "quality.inspection.review", "quality.inspection", "S9-INSPECTION", {});
      expect(await read("quality.inspection", "S9-INSPECTION")).toMatchObject({ source: receiptId, material: "S9-STEEL", state: "accepted" });
      await submit(page, "purchasing.receipt.post", "purchasing.receipt", receiptId, {});
      await expect.poll(async () => (await read("purchasing.receipt", receiptId)).state).toBe("posted");

      await submit(page, "manufacturing.plannedworkorder.confirm", "manufacturing.plannedworkorder", "PWO-00001", { bom: "S9-BOM", warehouse: "MAIN" });
      const workOrder = String((await read("manufacturing.plannedworkorder", "PWO-00001")).generatedworkorder);
      await submit(page, "manufacturing.workorder.release", "manufacturing.workorder", workOrder, {});
      await submit(page, "manufacturing.workorder.issue", "manufacturing.workorder", workOrder, { on: orderDate });
      await expect.poll(async () => Number((await read("manufacturing.workorder", workOrder)).totalcost)).toBe(100);
      await submit(page, "manufacturing.workorder.complete", "manufacturing.workorder", workOrder, { on: orderDate });
      await expect.poll(async () => (await read("manufacturing.workorder", workOrder)).state).toBe("completed");
      await submit(page, "sales.order.confirm", "sales.order", order, {});
      await expect.poll(async () => (await read("sales.order", order)).state).toBe("confirmed");
      return {
        purchaseOrder: createdPo,
        purchaseOrderLine: String(purchaseQuote.draftorderline),
        receipt: receiptId,
        receiptLine: receiptLineId,
        orderedOn: orderDate,
      };
    });

    await test.step("Reconcile AR, AP, GR/IR clearing and enforce period close guards", async () => {
      const orderLines = (await hostJSON<{ records: Record<string, unknown>[] }>(page, `/v1/record-sets/sales.order/${encodeURIComponent(order)}/lines`)).records;
      expect(orderLines).toHaveLength(2);

      await submit(page, "sales.delivery.create", "sales.delivery", "S9-DELIVERY", {
        title: "S9-DELIVERY", order, customer: "S9-CUSTOMER", warehouse: "MAIN", postedon: orderedOn, currency: "CNY",
      });
      for (const [idx, line] of orderLines.entries()) {
        await submit(page, "sales.deliveryline.create", "sales.deliveryline", `S9-DL-${idx + 1}`, {
          delivery: "S9-DELIVERY", orderline: String(line.id), material: "S9-ASSEMBLY", quantity: Number(line.quantity), unitprice: Number(line.unitprice),
        });
      }
      await submit(page, "sales.delivery.post", "sales.delivery", "S9-DELIVERY", {});
      await expect.poll(async () => Number((await read("sales.delivery", "S9-DELIVERY")).totalcost)).toBe(100);
      await submit(page, "sales.delivery.queuegl", "sales.delivery", "S9-DELIVERY", {});

      await submit(page, "sales.invoice.create", "sales.invoice", "S9-SINV", {
        title: "S9-SINV", order, delivery: "S9-DELIVERY", customer: "S9-CUSTOMER", postedon: orderedOn, duedate: due, currency: "CNY",
      });
      for (const [idx, line] of orderLines.entries()) {
        await submit(page, "sales.invoiceline.create", "sales.invoiceline", `S9-SIL-${idx + 1}`, {
          invoice: "S9-SINV", orderline: String(line.id), deliveryline: `S9-DL-${idx + 1}`, material: "S9-ASSEMBLY", quantity: Number(line.quantity), unitprice: Number(line.unitprice), taxrate: 13,
        });
      }
      await submit(page, "sales.invoice.post", "sales.invoice", "S9-SINV", {});
      expect(await read("sales.invoice", "S9-SINV")).toMatchObject({ state: "posted", revenueamount: 1000, taxamount: 130, receivableamount: 1130 });

      await submit(page, "platform.protocol.bind", "platform.protocol", "gl.post/1", { provider: "build", paused: true });
      await submit(page, "purchasing.purchase_invoice.create", "purchasing.purchase_invoice", "S9-PINV", {
        title: "S9-PINV", supplier: "S9-SUPPLIER", order: purchaseOrder, receipt, postedon: orderedOn, duedate: due, currency: "CNY",
      });
      await submit(page, "purchasing.invoiceline.create", "purchasing.invoiceline", "S9-PINV-LINE", {
        invoice: "S9-PINV", orderline: purchaseOrderLine, receiptline: receiptLine, material: "S9-STEEL", quantity: 10, unitprice: 10, taxrate: 13,
      });
      await submit(page, "purchasing.purchase_invoice.post", "purchasing.purchase_invoice", "S9-PINV", {});
      expect(await read("purchasing.purchase_invoice", "S9-PINV")).toMatchObject({ state: "posted", expenseamount: 100, taxamount: 13, payableamount: 113 });

      const period = orderedOn.slice(0, 7);
      await expect.poll(async () => Number((await read("accounting.book", "DEFAULT")).inflightcount)).toBe(1);
      await expect(submit(page, "accounting.period.closeperiod", "accounting.period", period, {})).rejects.toThrow(/inflight=1/);

      await submit(page, "platform.protocol.bind", "platform.protocol", "gl.post/1", { provider: "build", paused: false });
      await expect.poll(async () => {
        const book = await read("accounting.book", "DEFAULT");
        return {
          sub: Number(book.subledgervalue),
          gl: Number(book.glinventorybalance),
          diff: Number(book.reconciliationdiff),
          inflight: Number(book.inflightcount),
          tb: Number(book.trialbalancediff),
        };
      }).toEqual({ sub: 0, gl: 0, diff: 0, inflight: 0, tb: 0 });

      expect(await read("accounting.account", "ACC-1122")).toMatchObject({ debitbalance: 1130, netbalance: 1130 });
      expect(await read("accounting.account", "ACC-2201")).toMatchObject({ creditbalance: 113, netbalance: -113 });
      expect(await read("accounting.account", "ACC-2202")).toMatchObject({ debitbalance: 100, creditbalance: 100, netbalance: 0 });

      const [yearStr, monthStr] = period.split("-");
      const periodEnd = new Date(Date.UTC(Number(yearStr), Number(monthStr), 0)).toISOString().slice(0, 10);
      await page.goto("/accounting/accounting.journalline?view=" + encodeURIComponent(JSON.stringify({
        version: 1, layout: "summary", columns: ["on", "title", "account", "debit", "credit", "net", "journal", "sourceid"], group: "account", measure: "sum:net", dates: "on", from: `${period}-01`, to: periodEnd,
      })));
      const tb = page.getByRole("table", { name: "Summary", exact: true });
      await expect(tb).toBeVisible();
      await expect(tb.getByRole("row").filter({ hasText: "Accounts Receivable" })).toContainText(/1,?130/);
      await expect(tb.getByRole("row").filter({ hasText: "Accounts Payable" })).toContainText("-113");
      await expect(tb.getByRole("row").filter({ hasText: "Input Tax Receivable" })).toContainText("13");
      await expect(tb.getByRole("row").filter({ hasText: "Cost of Goods Sold" })).toContainText("100");
      await expect(tb.getByRole("row").filter({ hasText: "Sales Revenue" })).toContainText(/-1,?000/);
      await expect(tb.getByRole("row").filter({ hasText: "Output Tax Payable" })).toContainText("-130");

      await submit(page, "accounting.period.closeperiod", "accounting.period", period, {});
      await page.goto(`/accounting/accounting.period/${period}`);
      await expect(page.getByText("Closed", { exact: true }).first()).toBeVisible();

      await submit(page, "purchasing.receipt.create", "purchasing.receipt", "S9-RECEIPT-CLOSED", {
        title: "S9-RECEIPT-CLOSED", supplier: "S9-SUPPLIER", warehouse: "MAIN", receivedon: orderedOn,
      });
      await submit(page, "purchasing.receiptline.create", "purchasing.receiptline", "S9-RL-CLOSED", {
        receipt: "S9-RECEIPT-CLOSED", material: "S9-STEEL", warehouse: "MAIN", quantity: 1, unitprice: 10,
      });
      await submit(page, "purchasing.receipt.post", "purchasing.receipt", "S9-RECEIPT-CLOSED", {});
      await expect.poll(async () => (await read("purchasing.receipt", "S9-RECEIPT-CLOSED")).state).toBe("rejected");
      await page.goto("/purchasing/purchasing.receipt/S9-RECEIPT-CLOSED");
      await expect(page.getByText(/ledger is closed before/).first()).toBeVisible();
    });

    await test.step("Submit a same-customer support ticket, verify assignment, keyboard triage and consolidated digest", async () => {
      await submit(page, "platform.endpoint.add", "platform.endpoint", "S9-MAIL-DIGEST", {
        kind: "email",
        url: `smtp://127.0.0.1:${mail.port}`,
        from: "noreply@haiyue.test",
        notifications: ["relations"],
        allowPrivate: true,
      });
      await submit(page, "platform.profile.update", "platform.profile", actor.principalId, {
        displayName: "海岳管理员",
        email: "founder@haiyue.test",
        language: "en",
        timezone: "UTC",
        inApp: true,
        mail: true,
        digest: "hourly",
      });

      await submit(page, "helpdesk.customer.create", "helpdesk.customer", "S9-HD-CUSTOMER", {
        base: partyBase, tier: "enterprise",
      });
      expect(await read("helpdesk.customer", "S9-HD-CUSTOMER")).toMatchObject({ base: partyBase, title: "云帆装备" });
      await submit(page, "helpdesk.ticket.create", "helpdesk.ticket", "S9-TICKET", {
        subject: "伺服组件现场调试咨询",
        customer: "S9-HD-CUSTOMER",
        description: "同一客户订单交付后申请现场参数联调支持。",
      });
      await expect.poll(async () => (await read("helpdesk.ticket", "S9-TICKET")).owner).toBe(actor.principalId);

      await page.goto("/admin/members");
      await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
      const invite = page.getByRole("dialog", { name: "Invite colleague" });
      await invite.getByRole("textbox", { name: /^Customer account/ }).fill("support@haiyue.test");
      await invite.getByRole("button", { name: "Invite", exact: true }).click();
      await expect(invite).toBeHidden();

      const colleague = await colleagueContext.newPage();
      await colleague.goto("/signup");
      await verifyByMailbox(colleague, "support@haiyue.test");
      await colleague.getByRole("button", { name: "Accept invitation to 海岳精工", exact: true }).click();
      await expect(colleague.getByRole("button", { name: "Account", exact: true })).toBeVisible();
      const colleagueActor = await hostJSON<{ principalId: string }>(colleague, "/v1/me");
      await submit(page, "platform.member.grant", "platform.member", colleagueActor.principalId, { app: "helpdesk", role: "supervisor" });

      await submit(colleague, "platform.comment.add", "platform.comment", "S9-CMT-1", {
        target: "helpdesk.ticket/S9-TICKET", text: `First triage check @${actor.principalId}`,
      });
      await page.waitForTimeout(25);
      await submit(colleague, "platform.comment.add", "platform.comment", "S9-CMT-2", {
        target: "helpdesk.ticket/S9-TICKET", text: `Second archive check @${actor.principalId}`,
      });
      await page.waitForTimeout(25);
      await submit(colleague, "platform.comment.add", "platform.comment", "S9-CMT-3", {
        target: "helpdesk.ticket/S9-TICKET", text: `Customer servo commissioning follow-up @${actor.principalId}`,
      });

      const effectsBefore = await hostJSON<{ id: string; event: string; state: string }[]>(page, "/v1/effects");
      expect(effectsBefore.filter((item) => item.event === "platform/notification-digest" && item.state === "pending")).toHaveLength(1);

      await page.goto("/home/inbox");
      await expect(page.getByText("伺服组件现场调试咨询").first()).toBeVisible();
      await page.getByRole("link", { name: /^Mentions 3 unread$/ }).click();
      const pane = page.getByRole("complementary", { name: "Item" });
      await expect(pane.getByText("Customer servo commissioning follow-up").first()).toBeVisible();

      await page.keyboard.press("j");
      await expect(pane.getByText("Second archive check").first()).toBeVisible();
      await page.keyboard.press("e");
      await expect(page.getByRole("row").filter({ hasText: "Second archive check" })).toHaveCount(0);

      await page.keyboard.press("j");
      await expect(pane.getByText("First triage check").first()).toBeVisible();
      await expect(pane.getByRole("button", { name: "Mark as unread", exact: true })).toBeVisible();
      await page.keyboard.press("k");
      await expect(pane.getByText("Customer servo commissioning follow-up").first()).toBeVisible();
      await expect(pane.getByRole("button", { name: "Mark as unread", exact: true })).toBeVisible();
      await page.keyboard.press("u");
      await expect(pane.getByRole("button", { name: "Mark as read", exact: true })).toBeVisible();
      await expect(page.getByRole("link", { name: /^Mentions 1 unread$/ })).toBeVisible();

      await open(page, "Operations", "Effects");
      const digestRow = page.getByRole("row").filter({ hasText: "platform/notification-digest" }).first();
      await expect(digestRow).toBeVisible();
      await digestRow.click();
      await page.getByRole("button", { name: "Send effect now", exact: true }).click();
      await page.getByRole("alertdialog").getByRole("button", { name: "Send effect now", exact: true }).click();
      await expect(page.getByText("Done: Send effect now", { exact: false }).first()).toBeVisible();

      await expect.poll(() => mail.letters.length).toBe(1);
      const decoded = decodeQ(mail.letters[0]);
      expect(decoded).toContain("Subject: Unread notifications digest (1) — haiyue");
      expect(decoded).toContain("Customer servo commissioning follow-up");
      expect(decoded).toContain("About: helpdesk.ticket/S9-TICKET");
      expect(decoded).not.toContain("First triage check");
      expect(decoded).not.toContain("Second archive check");
    });

    const elapsedSec = Number(((performance.now() - started) / 1000).toFixed(1));
    expect(elapsedSec).toBeLessThan(600);
    const frames = await stopRecording();
    console.log("STAGE9_GATE", JSON.stringify({ workspace, packages: coreSuite.length, suiteReadySec, elapsedSec, frames }));
  } finally {
    await stopRecording();
    await colleagueContext.close();
    await mail.close();
  }
});
