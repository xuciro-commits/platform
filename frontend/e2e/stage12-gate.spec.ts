import { expect, test } from "@playwright/test";
import type { Api } from "../src/host";
import { hostJSON, sessionHeaders } from "./package-release";
import { createBlankWorkspace, verifyByMailbox } from "./saas";
import { open, submit } from "./support";

test("Stage 12: empty host delivers document.render/1 PDF quotes in webchat, posts cross-unit conserved double-entry ledgers, and reviews >16 KiB solver batch proposals in Inbox", async ({ browser, page }) => {
  test.setTimeout(120_000);
  const started = performance.now();
  const workspace = "stage12";
  const project = "s12";

  await page.goto("/signup");
  await verifyByMailbox(page, "founder@stage12.test");
  await createBlankWorkspace(page, "星河智造", workspace);
  const actor = await hostJSON<{ tenantId: string; principalId: string }>(page, "/v1/me");
  expect(actor.tenantId).toBe(workspace);

  await submit(page, "platform.member.grant", "platform.member", actor.principalId, { app: "build", role: "builder" });
  await submit(page, "platform.protocol.bind", "platform.protocol", "document.render/1", { provider: "files" });
  await submit(page, "build.app.create", "build.app", project, { name: project, title: "Stage 12 Manufacturing" }, 0);

  const unitType = `${project}.unit`;
  const quoteType = `${project}.quote`;
  const voucherType = `${project}.voucher`;
  const movType = `${project}.movement`;
  const woType = `${project}.workorder`;
  const resType = `${project}.reservation`;

  await test.step("Wave 1: customer webchat inquiry receives official document.render/1 PDF quote with inline preview", async () => {
    await submit(page, "build.object.create", "build.object", "S12-UNIT", {
      project,
      name: "unit",
      title: "Unit",
      plural: "Units",
      display: "title",
      fields: [
        { name: "title", title: "Title", type: "text", required: true, search: true },
        { name: "dimension", title: "Dimension", type: "text", required: true },
        { name: "baseunit", title: "Base unit", type: "text", required: true },
        { name: "factornum", title: "Factor numerator", type: "text", required: true },
        { name: "factorden", title: "Factor denominator", type: "text", required: true },
      ],
    });
    await submit(page, "build.object.publish", "build.object", "S12-UNIT", {});

    for (const [id, title, num, den] of [
      ["kg", "Kilogram", "1", "1"],
      ["box", "Box (10kg)", "10", "1"],
      ["bag", "Bag (2.5kg)", "5", "2"],
      ["g", "Gram", "1", "1000"],
    ] as const) {
      await submit(page, `${unitType}.create`, unitType, id, {
        title,
        dimension: "mass",
        baseunit: "kg",
        factornum: num,
        factorden: den,
      });
    }

    await submit(page, "build.object.create", "build.object", "S12-QUOTE", {
      project,
      name: "quote",
      title: "Quotation",
      plural: "Quotations",
      display: "title",
      view: {
        version: 1,
        print: {
          title: "星河特种合金型材正式报价单",
          fields: ["title", "customer", "quantity", "total"],
        },
      },
      fields: [
        { name: "title", title: "Title", type: "text", required: true, search: true },
        { name: "customer", title: "Customer", type: "text", required: true, search: true },
        { name: "quantity", title: "Quantity", type: "quantity", dimension: "mass", unitRef: unitType, required: true },
        { name: "total", title: "Total", type: "money", required: true },
      ],
    });
    await submit(page, "build.object.publish", "build.object", "S12-QUOTE", {});
    await submit(page, `${quoteType}.create`, quoteType, "Q-1001", {
      title: "星河特种合金型材正式报价单",
      customer: "云帆装备",
      quantity: { amount: "5", unit: "box" },
      total: { amount: 50000, currency: "CNY" },
    });

    const visitorContext = await browser.newContext();
    const visitorPage = await visitorContext.newPage();
    try {
      await visitorPage.goto(`/webchat?tenant=${workspace}`);
      await expect(visitorPage.getByText("Start a live support conversation")).toBeVisible();
      await visitorPage.getByRole("textbox", { name: "Your name" }).fill("林宁");
      await visitorPage.getByRole("textbox", { name: "Company or organization" }).fill("云帆装备");
      await visitorPage.getByRole("textbox", { name: "How can we help?" }).fill("请发送星河特种合金型材正式报价单 PDF");
      await visitorPage.getByRole("button", { name: "Start live chat", exact: true }).click();
      await expect(visitorPage.getByText("请发送星河特种合金型材正式报价单 PDF")).toBeVisible();
      await visitorPage.getByRole("button", { name: "Talk to human", exact: true }).click();
      await expect(visitorPage.getByText("Connecting human specialist…").first()).toBeVisible();

      await open(page, "Messages", "Service operations");
      await page.getByRole("button", { name: "Refresh", exact: true }).click();
      await expect(page.getByText("1 Waiting for specialist").first()).toBeVisible();
      await page.getByRole("button", { name: "Open conversation" }).first().click();
      await expect(page).toHaveURL(/channel=/);

      const channelId = new URL(page.url()).searchParams.get("channel")!;
      expect(channelId).toBeTruthy();

      const headers = await sessionHeaders(page);
      const renderRes = await page.request.post("/v1/protocols/document.render/1/render/PDF-S12-Q1001", {
        headers: { ...headers, "Idempotency-Key": "stage12-quote-pdf-1" },
        data: {
          target: `${quoteType}/Q-1001`,
          title: "星河特种合金型材正式报价单",
          channel: channelId,
          body: "请查收正式盖章版 PDF 报价单。",
        },
      });
      expect(renderRes.ok()).toBeTruthy();

      const visitorPdfBtn = visitorPage.getByRole("button", { name: /\.pdf \(/ }).first();
      await expect(visitorPdfBtn).toBeVisible({ timeout: 15_000 });
      await visitorPdfBtn.click();
      const visitorPdfCanvas = visitorPage.getByRole("dialog").locator("canvas[aria-label='Page 1']");
      await expect(visitorPdfCanvas).toBeVisible({ timeout: 15_000 });
      await expect.poll(async () => visitorPdfCanvas.evaluate((el: HTMLCanvasElement) => el.width)).toBeGreaterThan(0);
      await visitorPage.keyboard.press("Escape");
    } finally {
      await visitorContext.close();
    }
  });

  await test.step("Waves 2 & 3: cross-unit (box/bag/g -> kg) conserved double-entry inbound and ledger posting", async () => {
    await submit(page, "build.object.create", "build.object", "S12-VOUCHER", {
      project,
      name: "voucher",
      title: "Posting voucher",
      plural: "Posting vouchers",
      display: "title",
      states: [
        { name: "draft", title: "Draft", tone: "info" },
        { name: "posted", title: "Posted", tone: "success" },
        { name: "voided", title: "Voided", tone: "danger" },
      ],
      fields: [
        { name: "title", title: "Title", type: "text", required: true },
        { name: "item", title: "Item", type: "text", required: true },
      ],
      actionTypes: [{ ref: { app: "build", kind: "action", name: `${voucherType}.postinbound` } }],
    });

    await submit(page, "build.object.create", "build.object", "S12-MOVEMENT", {
      project,
      name: "movement",
      title: "Dual-unit ledger movement",
      plural: "Dual-unit ledger movements",
      ledger: true,
      closedBefore: "2026-10-01",
      fields: [
        { name: "voucher", title: "Voucher", type: "reference", ref: voucherType, required: true },
        { name: "node", title: "Account or warehouse", type: "text", required: true },
        { name: "item", title: "Item", type: "text", required: true },
        { name: "qty", title: "Quantity", type: "quantity", dimension: "mass", unitRef: unitType, required: true },
        { name: "amt", title: "Amount", type: "money", required: true },
      ],
      balances: [{
        name: "pool",
        title: "Pool balance",
        keys: ["node", "item"],
        measures: ["qty", "amt"],
      }],
    });
    await submit(page, "build.object.publish", "build.object", "S12-MOVEMENT", {});

    await submit(page, "build.actiontype.create", "build.actiontype", "S12-ACT-POST", {
      project,
      name: `${voucherType}.postinbound`,
      object: voucherType,
      definition: {
        name: "postinbound",
        title: "Post conserved inbound",
        from: ["draft"],
        inputs: [
          { name: "on", title: "Posting date", type: "date", required: true },
          { name: "clearqty", title: "Clearing quantity", type: "quantity", dimension: "mass", unitRef: unitType, required: true },
          { name: "whqty", title: "Warehouse quantity", type: "quantity", dimension: "mass", unitRef: unitType, required: true },
          { name: "amt", title: "Amount", type: "money", required: true },
        ],
        transaction: {
          subject: voucherType,
          steps: [
            {
              name: "doubleentry",
              kind: "post",
              target: { type: movType },
              post: {
                on: { op: "", kind: "date", ref: "input.on" },
                conserve: ["qty", "amt"],
                legs: [
                  {
                    name: "clearing",
                    direction: "credit",
                    changes: [
                      { field: "voucher", from: "$subject" },
                      { field: "node", from: "=GR-IR-CLEARING" },
                      { field: "item", expr: { op: "", kind: "text", ref: "item" } },
                      { field: "qty", from: "clearqty" },
                      { field: "amt", from: "amt" },
                    ],
                  },
                  {
                    name: "warehouse",
                    direction: "debit",
                    changes: [
                      { field: "voucher", from: "$subject" },
                      { field: "node", from: "=WH-ALLOY" },
                      { field: "item", expr: { op: "", kind: "text", ref: "item" } },
                      { field: "qty", from: "whqty" },
                      { field: "amt", from: "amt" },
                    ],
                  },
                ],
              },
            },
            {
              name: "markposted",
              kind: "update",
              target: { type: voucherType, id: "$subject" },
              changes: [{ field: "state", from: "=posted" }],
            },
          ],
        },
      },
    });
    await submit(page, "build.actiontype.publish", "build.actiontype", "S12-ACT-POST", {});
    await submit(page, "build.object.publish", "build.object", "S12-VOUCHER", {});

    await submit(page, `${voucherType}.create`, voucherType, "V-101", { title: "Alloy Ingot Receipt #101", item: "ALLOY-7075" });
    await expect(
      submit(page, `${voucherType}.postinbound`, voucherType, "V-101", {
        on: "2026-10-08",
        clearqty: { amount: "50000", unit: "g" },
        whqty: { amount: "4", unit: "box" },
        amt: { amount: 50000, currency: "CNY" },
      }),
    ).rejects.toThrow(/unbalanced/);

    await submit(page, `${voucherType}.postinbound`, voucherType, "V-101", {
      on: "2026-10-08",
      clearqty: { amount: "50000", unit: "g" },
      whqty: { amount: "5", unit: "box" },
      amt: { amount: 50000, currency: "CNY" },
    });

    const pools = await hostJSON<{ records: Record<string, unknown>[] }>(page, `/v1/records/${movType}.pool`);
    const whPool = pools.records.find((row) => row.node === "WH-ALLOY") as { qty: { baseAmount: string; baseUnit: string }; amt: { amount: number } };
    const clrPool = pools.records.find((row) => row.node === "GR-IR-CLEARING") as { qty: { baseAmount: string }; amt: { amount: number } };
    expect(whPool.qty).toMatchObject({ baseAmount: "50", baseUnit: "kg" });
    expect(whPool.amt.amount).toBe(50000);
    expect(Number(whPool.qty.baseAmount) + Number(clrPool.qty.baseAmount)).toBe(0);
    expect(whPool.amt.amount + clrPool.amt.amount).toBe(0);
  });

  await test.step("Wave 4: >16 KiB isolated solver batch proposal, Inbox RecordComparison review, RevisionGuard drift guard, and atomic landing", async () => {
    await submit(page, "build.object.create", "build.object", "S12-WO", {
      project,
      name: "workorder",
      title: "Work Order",
      plural: "Work Orders",
      display: "title",
      states: [
        { name: "draft", title: "Draft", tone: "info" },
        { name: "scheduled", title: "Scheduled", tone: "success" },
      ],
      fields: [
        { name: "title", title: "Title", type: "text", required: true, search: true },
        { name: "machine", title: "Machine", type: "text", required: true },
        { name: "qty", title: "Quantity", type: "quantity", dimension: "mass", unitRef: unitType, required: true },
        { name: "due", title: "Due date", type: "date", required: true },
        { name: "note", title: "Schedule note", type: "longtext" },
      ],
      actionTypes: [{ ref: { app: "build", kind: "action", name: `${woType}.schedule` } }],
    });

    await submit(page, "build.actiontype.create", "build.actiontype", "S12-ACT-SCHED", {
      project,
      name: `${woType}.schedule`,
      object: woType,
      definition: {
        name: "schedule",
        title: "Schedule work order",
        from: ["draft"],
        inputs: [
          { name: "machine", title: "Machine", type: "text", required: true },
          { name: "due", title: "Due date", type: "date", required: true },
        ],
        transaction: {
          subject: woType,
          steps: [{
            name: "upd",
            kind: "update",
            target: { type: woType, id: "$subject" },
            changes: [
              { field: "state", from: "=scheduled" },
              { field: "machine", from: "machine" },
              { field: "due", from: "due" },
            ],
          }],
        },
      },
    });
    await submit(page, "build.actiontype.publish", "build.actiontype", "S12-ACT-SCHED", {});
    await submit(page, "build.object.publish", "build.object", "S12-WO", {});

    await submit(page, "build.object.create", "build.object", "S12-RES", {
      project,
      name: "reservation",
      title: "Material reservation",
      plural: "Material reservations",
      ledger: true,
      fields: [
        { name: "bucket", title: "Bucket", type: "text", required: true },
        { name: "order", title: "Order", type: "reference", ref: woType, required: true },
        { name: "qty", title: "Quantity", type: "quantity", dimension: "mass", unitRef: unitType, required: true },
      ],
      balances: [{
        name: "hold",
        title: "Hold balance",
        keys: ["bucket"],
        measures: ["qty"],
      }],
    });
    await submit(page, "build.object.publish", "build.object", "S12-RES", {});

    await submit(page, `${woType}.create`, woType, "WO-1", {
      title: "Extrusion Lot A",
      machine: "M-01",
      qty: { amount: "5", unit: "box" },
      due: "2026-10-12",
    });
    await submit(page, `${woType}.create`, woType, "WO-2", {
      title: "Extrusion Lot B",
      machine: "M-01",
      qty: { amount: "8", unit: "bag" },
      due: "2026-10-14",
    });
    await submit(page, `${woType}.schedule`, woType, "WO-2", { machine: "M-01", due: "2026-10-14" });
    await submit(page, `${resType}.create`, resType, "RES-1", {
      bucket: "ALLOY-7075",
      order: "WO-1",
      qty: { amount: "10", unit: "kg" },
      on: "2026-10-08",
    });

    const buildLargeProposal = (prefix: string, wo1Revision: number) => {
      const pad = "finite-capacity-gantt-slot-verified;".repeat(28);
      const edits: Array<{ schema: string; type: string; id: string; payload: string; revision: number }> = [];
      for (let i = 1; i <= 14; i += 1) {
        edits.push({
          schema: `${woType}.create`,
          type: woType,
          id: `${prefix}-WO-${String(i).padStart(2, "0")}`,
          payload: JSON.stringify({
            title: `Planned Order ${prefix}-${String(i).padStart(2, "0")}`,
            machine: `M-0${(i % 3) + 1}`,
            qty: { amount: "2", unit: "box" },
            due: "2026-10-20",
            note: pad,
          }),
          revision: 0,
        });
      }
      edits.push(
        {
          schema: `${resType}.create`,
          type: resType,
          id: `${prefix}-RES-NEW`,
          payload: JSON.stringify({ bucket: "ALLOY-7075", order: "WO-2", qty: { amount: "15000", unit: "g" }, on: "2026-10-09" }),
          revision: 0,
        },
        {
          schema: `${woType}.schedule`,
          type: woType,
          id: "WO-1",
          payload: JSON.stringify({ machine: "M-02", due: "2026-10-15" }),
          revision: wo1Revision,
        },
        {
          schema: `${woType}.edit`,
          type: woType,
          id: "WO-2",
          payload: JSON.stringify({ machine: "M-03", due: "2026-10-18" }),
          revision: 2,
        },
        {
          schema: `${resType}.reverse`,
          type: resType,
          id: "RES-1",
          payload: JSON.stringify({ on: "2026-10-09" }),
          revision: 1,
        },
      );
      const raw = JSON.stringify({ kind: "edit-proposal/v1", edits });
      expect(raw.length).toBeGreaterThan(16 * 1024);
      return raw;
    };

    await submit(page, "build.table.create", "build.table", "S12-SOLVER", {
      project,
      name: "capacitatedsolver",
      title: "Capacitated MRP Solver",
      proposal: true,
      inputs: [{ name: "prefix", type: "text" }, { name: "rev", type: "number" }],
      outputs: [{ name: "proposal", type: "text" }],
      rows: [
        { when: ["B1", "1"], then: [buildLargeProposal("B1", 1)] },
        { when: ["B2", "2"], then: [buildLargeProposal("B2", 2)] },
      ],
    });
    await submit(page, "build.table.publish", "build.table", "S12-SOLVER", {});

    const inv1 = await hostJSON<Api.CapabilityResult>(page, "/v1/capabilities/invoke", {
      ref: { app: "build", kind: "compute", name: "capacitatedsolver" },
      key: "stage12-solve-1",
      inputs: { prefix: "B1", rev: 1 },
    });
    expect(inv1.call).toBeTruthy();

    await expect.poll(async () => {
      const pageData = await hostJSON<Api.InboxListPage>(page, "/v1/inbox/items?tab=todo&limit=20");
      return pageData.items.some((item) => item.task?.ref === `read:proposal:compute:${inv1.call}` && item.task?.state === "open");
    }, { timeout: 20_000 }).toBe(true);

    await submit(page, `${woType}.edit`, woType, "WO-1", { note: "Manual planner slot override" });

    await page.goto("/home/inbox/todo");
    const firstRow = page.getByRole("row", { name: /Review batch proposal: Capacitated MRP Solver/ }).first();
    await expect(firstRow).toBeVisible();
    await firstRow.click();
    const pane = page.getByRole("complementary", { name: "Item" });
    await expect(pane.getByText("Batch proposal", { exact: true }).first()).toBeVisible();
    await expect(pane.getByText("Externalized payload")).toBeVisible();
    await expect(pane.getByText("Revision conflict detected")).toBeVisible();
    await expect(pane.getByText("rev 1 → 2")).toBeVisible();
    await expect(pane.getByText("Red-ink reversal").first()).toBeVisible();

    await pane.getByRole("button", { name: "Reject proposal", exact: true }).click();
    await expect(page.getByText("Batch proposal rejected.").first()).toBeVisible();

    const inv2 = await hostJSON<Api.CapabilityResult>(page, "/v1/capabilities/invoke", {
      ref: { app: "build", kind: "compute", name: "capacitatedsolver" },
      key: "stage12-solve-2",
      inputs: { prefix: "B2", rev: 2 },
    });
    expect(inv2.call).toBeTruthy();

    await expect.poll(async () => {
      const pageData = await hostJSON<Api.InboxListPage>(page, "/v1/inbox/items?tab=todo&limit=20");
      return pageData.items.some((item) => item.task?.ref === `read:proposal:compute:${inv2.call}` && item.task?.state === "open");
    }, { timeout: 20_000 }).toBe(true);

    await page.goto("/home/inbox/todo");
    const secondRow = page.getByRole("row", { name: /Review batch proposal: Capacitated MRP Solver/ }).first();
    await expect(secondRow).toBeVisible();
    await secondRow.click();
    const secondPane = page.getByRole("complementary", { name: "Item" });
    await expect(secondPane.getByText("18 actions")).toBeVisible();
    await expect(secondPane.getByText("Revision conflict detected")).toHaveCount(0);

    await secondPane.getByRole("button", { name: "Approve and apply", exact: true }).click();
    await expect(page.getByText("Batch proposal applied.").first()).toBeVisible();

    const wo1 = await hostJSON<Api.RecordView>(page, `/v1/records/${woType}/WO-1`);
    expect(wo1.values).toMatchObject({ state: "scheduled", machine: "M-02", due: "2026-10-15" });
    const createdWo = await hostJSON<Api.RecordView>(page, `/v1/records/${woType}/B2-WO-14`);
    expect(createdWo.values).toMatchObject({ title: "Planned Order B2-14" });
    const holds = await hostJSON<{ records: Array<{ bucket: string; qty: { baseAmount: string; baseUnit: string } }> }>(page, `/v1/records/${resType}.hold`);
    expect(holds.records).toHaveLength(1);
    expect(holds.records[0].qty).toMatchObject({ baseAmount: "15", baseUnit: "kg" });
  });

  const elapsedSec = Number(((performance.now() - started) / 1000).toFixed(1));
  expect(elapsedSec).toBeLessThan(60);
});
