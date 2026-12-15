import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "@playwright/test";
import { open, property, edit, signIn, submit } from "./support";
import { input, installInput } from "./package-inputs";

test.describe.serial("upgrade tenant", () => {
test("upgrade tenant: install the official CRM release from a freshly downloaded file with SHA-256", async ({ page }) => {
  test.setTimeout(240_000);
  await signIn(page, "admin-1 · upgrade");
  await installInput(page, "crm", "Install package", true);
  const access = page.getByRole("dialog", { name: "Who can use it" });
  await expect(access).toBeVisible();
  await access.getByRole("button", { name: "Skip for now", exact: true }).click();
  await expect(access).toHaveCount(0);
  await open(page, "Delivery", "Installations");
  const crm = page.getByRole("listitem").filter({ hasText: /^CRM/ });
  await expect(crm).toContainText("active");
  await expect(crm).toContainText(input("crm").version);
});

test("upgrade tenant: CRM upgrades to the next authoritative version and the lead keeps its values", async ({ page }) => {
  test.setTimeout(180_000);
  await signIn(page, "admin-1 · upgrade");
  await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "crm", role: "salesrep" });
  await page.goto("/crm/crm.lead");
  await page.getByRole("button", { name: "New", exact: true }).click();
  const lead = page.getByRole("dialog");
  await lead.getByRole("textbox", { name: "Full name" }).fill("周宁");
  await lead.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "周宁", exact: true })).toBeVisible();
  const record = page.url();
  await edit(page, "Email");
  const email = page.getByRole("textbox", { name: "Email", exact: true });
  await email.fill("zhou.ning@example.com");
  await email.press("Enter");
  await expect(property(page, "Email")).toContainText("zhou.ning@example.com");
  await installInput(page, "crm-next", "Upgrade package");
  await page.goto("/delivery/installations");
  const access = page.getByRole("dialog", { name: "Who can use it" });
  await expect(access).toContainText("Existing role holders keep their access.");
  await access.getByRole("button", { name: "Skip for now", exact: true }).click();
  await expect(access).toHaveCount(0);
  await page.reload();
  await expect(page.getByRole("link", { name: "CRM", exact: true }).first()).toBeVisible();
  await expect(access).toHaveCount(0);
  await expect(page.getByRole("listitem").filter({ hasText: /^CRM/ })).toContainText(input("crm-next").version);
  await page.goto(record);
  await expect(property(page, "Email")).toContainText("zhou.ning@example.com");
});

test("upgrade tenant: governed package business migration previews impact, transforms live records and rebinds in-flight approvals", async ({ page }) => {
  test.setTimeout(240_000);
  const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
  const serverDir = join(repoRoot, "capabilities/server");
  const ws = mkdtempSync(join(tmpdir(), "xirang-pkg-mig-e2e-"));
  try {
    const pkgDir = join(ws, "shopmig");
    const writeFile = (rel: string, content: string) => {
      const full = join(pkgDir, rel);
      mkdirSync(join(full, ".."), { recursive: true });
      writeFileSync(full, content, "utf8");
    };
    const buildArtifact = (outName: string) => {
      const env = { ...process.env, GOTOOLCHAIN: "auto" };
      execFileSync("go", ["run", "./cmd/pkg", "lock", pkgDir], { cwd: serverDir, env, stdio: "pipe" });
      const outPath = join(ws, outName);
      execFileSync("go", ["run", "./cmd/pkg", "build", "-o", outPath, pkgDir], { cwd: serverDir, env, stdio: "pipe" });
      const bytes = readFileSync(outPath);
      const sha256 = "sha256:" + createHash("sha256").update(bytes).digest("hex");
      return { bytes, sha256 };
    };

    // 1. Author shopmig@0.1.0
    writeFile("package.yaml", "id: shopmig\nversion: 0.1.0\ntitle: Shopfloor Migration\nnamespace: shopmig\nartifact: shopmig.json\nroots:\n  - {app: build, kind: app, name: shopmig}\n");
    writeFile("applications/shopmig.yaml", "name: shopmig\ntitle: Shopfloor Migration\npages:\n  - shopmig.workorder\n");
    writeFile("objects/workorder/object.yaml", `namespace: shopmig
name: workorder
title: Work Order
plural: Work Orders
fields:
  - {name: title, title: Title, type: text, required: true, search: true, sourceType: user-input}
  - {name: legacynote, title: Legacy Note, type: text, sourceType: user-input}
  - {name: oldscrappct, title: Old Scrap Percent, type: integer, required: true, sourceType: user-input}
  - {name: urgent, title: Urgent, type: boolean, sourceType: user-input}
  - {name: channel, title: Channel, type: choice, choices: "direct:Direct,partner:Partner,legacyfax:Fax", required: true, sourceType: user-input}
states:
  - {name: draft, title: Draft}
  - {name: queued, title: Queued}
  - {name: pendingrelease, title: Pending Release}
  - {name: completed, title: Completed}
access:
  - {role: operator, read: all, create: true, edit: true}
  - {role: supervisor, read: all, create: true, edit: true}
actions:
  - name: queue
    title: Queue
    roles: [operator]
    from: [draft]
    transaction:
      steps:
        - target: $subject
          set:
            state: "'queued'"
  - name: legacyrelease
    title: Legacy Release
    roles: [operator]
    from: [draft]
    approval:
      pending: pendingrelease
      levels:
        - {title: Supervisor, role: supervisor}
    transaction:
      steps:
        - target: $subject
          set:
            state: "'queued'"
`);
    writeFile("locales/zh-CN.yaml", `"Shopfloor Migration": "车间迁移验证"
"Work Order": "工单"
"Work Orders": "工单"
"Title": "标题"
"Legacy Note": "旧版备注"
"Old Scrap Percent": "旧版损耗百分比"
"Urgent": "加急"
"Channel": "渠道"
"Direct": "直营"
"Partner": "伙伴"
"Fax": "传真"
"Draft": "草稿"
"Queued": "排队中"
"Pending Release": "待下达审批"
"Completed": "已完工"
"Queue": "入队"
"Legacy Release": "旧版下达"
"Supervisor": "主管"
"operator": "操作员"
"supervisor": "车间主管"
`);
    const v1 = buildArtifact("shopmig-0.1.0.json");
    writeFileSync(join(ws, "shopmig.json"), v1.bytes);

    // 2. Author shopmig@0.2.0 with governed migrations.yaml
    writeFile("package.yaml", "id: shopmig\nversion: 0.2.0\ntitle: Shopfloor Migration\nnamespace: shopmig\nartifact: shopmig.json\nroots:\n  - {app: build, kind: app, name: shopmig}\n");
    writeFile("objects/workorder/object.yaml", `namespace: shopmig
name: workorder
title: Work Order
plural: Work Orders
fields:
  - {name: title, title: Title, type: text, required: true, search: true, sourceType: user-input}
  - {name: operatornote, title: Operator Note, type: text, sourceType: user-input}
  - {name: scraprate, title: Scrap Rate, type: decimal, required: true, sourceType: user-input}
  - {name: prioritytier, title: Priority Tier, type: choice, choices: "standard:Standard,expedite:Expedite", required: true, sourceType: user-input}
  - {name: channel, title: Channel, type: choice, choices: "direct:Direct,partner:Partner", required: true, sourceType: user-input}
states:
  - {name: draft, title: Draft}
  - {name: scheduled, title: Scheduled}
  - {name: awaitingdispatch, title: Awaiting Dispatch}
  - {name: completed, title: Completed}
access:
  - {role: operator, read: all, create: true, edit: true}
  - {role: supervisor, read: all, create: true, edit: true}
actions:
  - name: schedule
    title: Schedule
    roles: [operator]
    from: [draft]
    transaction:
      steps:
        - target: $subject
          set:
            state: "'scheduled'"
  - name: dispatch
    title: Dispatch
    roles: [operator]
    from: [draft]
    approval:
      pending: awaitingdispatch
      levels:
        - {title: Supervisor, role: supervisor}
    transaction:
      steps:
        - target: $subject
          set:
            state: "'scheduled'"
`);
    writeFile("migrations.yaml", `migrations:
  - from: 0.1.0
    to: 0.2.0
    title: Upgrade work orders to v0.2.0 dispatch model
    objects:
      - object: workorder
        renameFields:
          legacynote: operatornote
        fields:
          - field: scraprate
            expr: "oldscrappct * 0.01"
          - field: prioritytier
            expr: "if(coalesce(urgent, false), 'expedite', 'standard')"
        dropFields: [oldscrappct, urgent]
        states:
          queued: scheduled
          pendingrelease: awaitingdispatch
        choices:
          channel:
            legacyfax: direct
    work:
      - kind: approval
        from: workorder.legacyrelease
        policy: rebind
        to: workorder.dispatch
        reason: Rebind pending release approvals to dispatch
`);
    writeFile("locales/zh-CN.yaml", `"Shopfloor Migration": "车间迁移验证"
"Work Order": "工单"
"Work Orders": "工单"
"Title": "标题"
"Operator Note": "作业备注"
"Scrap Rate": "损耗率"
"Priority Tier": "优先级档位"
"Standard": "标准"
"Expedite": "加急特批"
"Channel": "渠道"
"Direct": "直营"
"Partner": "伙伴"
"Draft": "草稿"
"Scheduled": "已排程"
"Awaiting Dispatch": "待派工审批"
"Completed": "已完工"
"Schedule": "排程"
"Dispatch": "派工"
"Supervisor": "主管"
"operator": "操作员"
"supervisor": "车间主管"
"Upgrade work orders to v0.2.0 dispatch model": "升级工单至 v0.2.0 派工模型"
"Rebind pending release approvals to dispatch": "将在途下达审批改绑至新版派工审批"
`);
    const v2 = buildArtifact("shopmig-0.2.0.json");

    const openReviewStep = async (fileName: string, pkg: { bytes: Buffer; sha256: string }, version: string) => {
      await page.goto("/delivery/marketplace");
      await page.getByRole("button", { name: "More actions", exact: true }).click();
      await page.getByRole("menuitem", { name: "Install from URL or file", exact: true }).click();
      const wizard = page.getByRole("dialog", { name: /Install from URL or file/ });
      await wizard.locator('input[type="file"]').setInputFiles({ name: fileName, mimeType: "application/json", buffer: pkg.bytes });
      await wizard.getByRole("textbox", { name: "Expected SHA-256", exact: true }).fill(pkg.sha256);
      await wizard.getByRole("button", { name: "Inspect package", exact: true }).click();
      await expect(wizard.getByText(`shopmig · ${version}`, { exact: true })).toBeVisible({ timeout: 60_000 });
      const addBtn = wizard.getByRole("button", { name: /^(Add to library|Install dependencies and continue)$/ });
      await expect(addBtn).toBeEnabled({ timeout: 60_000 });
      await addBtn.click();
      const contBtn = wizard.getByRole("button", { name: "Continue", exact: true });
      await expect(contBtn).toBeEnabled({ timeout: 60_000 });
      return wizard;
    };

    // 3. Install shopmig@0.1.0 via browser wizard and seed live records + in-flight approval
    await signIn(page, "admin-1 · upgrade");
    const installWiz = await openReviewStep("shopmig-0.1.0.json", v1, "0.1.0");
    await installWiz.getByRole("button", { name: "Continue", exact: true }).click();
    const installBtn = installWiz.getByRole("button", { name: "Install package", exact: true });
    await expect(installBtn).toBeEnabled({ timeout: 30_000 });
    await installBtn.click();
    await expect(installWiz).toBeHidden({ timeout: 120_000 });
    const access1 = page.getByRole("dialog", { name: "Who can use it" });
    await expect(access1).toBeVisible();
    await access1.getByRole("button", { name: "Skip for now", exact: true }).click();
    await expect(access1).toHaveCount(0);

    await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "shopmig", role: "operator" });
    await submit(page, "platform.member.grant", "platform.member", "user-1", { app: "shopmig", role: "operator" });
    await submit(page, "platform.member.grant", "platform.member", "manager-1", { app: "shopmig", role: "supervisor" });

    await submit(page, "shopmig.workorder.create", "shopmig.workorder", "WO-E2E-1", {
      title: "Spindle Lot A",
      legacynote: "rush floor",
      oldscrappct: 5,
      urgent: true,
      channel: "legacyfax",
    });
    await submit(page, "shopmig.workorder.queue", "shopmig.workorder", "WO-E2E-1", {});

    await signIn(page, "user-1 · upgrade");
    await submit(page, "shopmig.workorder.create", "shopmig.workorder", "WO-E2E-2", {
      title: "Turbine Batch B",
      legacynote: "precision line",
      oldscrappct: 12,
      urgent: false,
      channel: "partner",
    });
    await submit(page, "shopmig.workorder.legacyrelease", "shopmig.workorder", "WO-E2E-2", {});

    // 4. Open Upgrade Review (Step 2) for shopmig@0.2.0 and assert Business Migration Plan UI!
    await signIn(page, "admin-1 · upgrade");
    const upgWiz = await openReviewStep("shopmig-0.2.0.json", v2, "0.2.0");
    await expect(upgWiz.getByRole("heading", { name: "Business migration plan", exact: true })).toBeVisible();
    await expect(upgWiz).toContainText("0.1.0 → 0.2.0");
    await expect(upgWiz).toContainText("State: queued → scheduled");
    await expect(upgWiz).toContainText("State: pendingrelease → awaitingdispatch");
    await expect(upgWiz).toContainText("channel: legacyfax → direct");
    await expect(upgWiz).toContainText("approval · shopmig.workorder.legacyrelease → shopmig.workorder.dispatch");
    await expect(upgWiz).toContainText("rebind · 1");

    await upgWiz.getByRole("button", { name: "Continue", exact: true }).click();
    const upgradeBtn = upgWiz.getByRole("button", { name: "Upgrade package", exact: true });
    await expect(upgradeBtn).toBeEnabled({ timeout: 30_000 });
    await upgradeBtn.click();
    await expect(upgWiz).toBeHidden({ timeout: 120_000 });
    await page.goto("/delivery/installations");
    const access2 = page.getByRole("dialog", { name: "Who can use it" });
    if (await access2.isVisible().catch(() => false)) {
      await access2.getByRole("button", { name: "Skip for now", exact: true }).click();
      await expect(access2).toHaveCount(0);
    }

    // 5. Inspect migrated WO-E2E-1 in UI
    await page.goto("/shopmig/shopmig.workorder/WO-E2E-1");
    await expect(page.getByRole("heading", { level: 1, name: "Spindle Lot A", exact: true })).toBeVisible();
    await expect(property(page, "Operator Note")).toContainText("rush floor");
    await expect(property(page, "Scrap Rate")).toContainText("0.05");
    await expect(property(page, "Priority Tier")).toContainText("Expedite");
    await expect(property(page, "Channel")).toContainText("Direct");

    // 6. Approve rebound in-flight approval as manager-1 and verify WO-E2E-2 reaches Scheduled!
    await signIn(page, "manager-1 · upgrade");
    const approvalID = await page.evaluate(async () => {
      const session = JSON.parse(sessionStorage.getItem("platform:session")!);
      const res = await fetch("/v1/records/work.approval?limit=10", {
        headers: { Authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant },
      });
      const body = await res.json() as { records?: Array<{ id: string; action?: string; state?: string }> };
      const hit = (body.records ?? []).find((r) => r.state === "pending" && r.action === "shopmig.workorder.dispatch");
      if (!hit) throw new Error("missing rebound pending approval: " + JSON.stringify(body));
      return hit.id;
    });
    await submit(page, "work.approval.approve", "work.approval", approvalID, { note: "Approved after v0.2.0 upgrade" });

    await page.goto("/shopmig/shopmig.workorder/WO-E2E-2");
    await expect(page.getByRole("heading", { level: 1, name: "Turbine Batch B", exact: true })).toBeVisible();
    await expect(property(page, "Operator Note")).toContainText("precision line");
    await expect(property(page, "Scrap Rate")).toContainText("0.12");
    await expect(property(page, "Priority Tier")).toContainText("Standard");
    await expect(page.getByText("Scheduled", { exact: true }).first()).toBeVisible();
  } finally {
    rmSync(ws, { recursive: true, force: true });
  }
});

});
