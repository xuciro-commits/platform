import { existsSync, mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, type Page, type Request, type Route, test } from "@playwright/test";
import type { Api } from "../src/host";
import { hostJSON } from "./package-release";
import { buildReceivingGovernancePackage } from "./receiving-exception-fixtures";
import { property, restartHost, signIn, submit } from "./support";

test.use({ locale: "zh-CN" });

const decimal = (value: unknown) => Number(typeof value === "object" && value !== null && "value" in value ? value.value : value);

async function modelQueue(page: Page) {
  const { token, tenant } = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
  const headers = { authorization: `Bearer ${token}`, "platform-tenant": tenant };
  const opened = await page.request.post("/mcp", { headers, data: {
    jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-06-18", clientInfo: { name: "receiving-gate", version: "1" } },
  } });
  expect(opened.ok()).toBe(true);
  const session = opened.headers()["mcp-session-id"];
  expect(session).toBeTruthy();
  const called = await page.request.post("/mcp", { headers: { ...headers, "Mcp-Session-Id": session }, data: {
    jsonrpc: "2.0", id: 2, method: "tools/call", params: { name: "list_my_work", arguments: {} },
  } });
  expect(called.ok()).toBe(true);
  const { result } = await called.json();
  expect(result?.isError).toBe(false);
  return result.structuredContent.items as { target: string; reason?: string; due?: string }[];
}

test("Receiving exception: discover, verify, change the rule, hand off to finance and recover the original result", async ({ page }) => {
  test.setTimeout(300_000);
  const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
  const serverDir = join(repoRoot, "capabilities/server");
  const prebuiltPkg = resolve(repoRoot, ".build/field15/pkg");
  const screenshotDir = process.env.PLATFORM_VERIFY_SCREENSHOT_DIR || "";
  if (screenshotDir) mkdirSync(screenshotDir, { recursive: true });
  const snap = async (name: string) => {
    if (screenshotDir) {
      await page.screenshot({ path: join(screenshotDir, name), fullPage: true });
    }
  };
  const ws = mkdtempSync(join(tmpdir(), "xirang-receiving-gate-"));

  try {
    const env = { ...process.env, GOTOOLCHAIN: "auto" };
    const pkg = buildReceivingGovernancePackage(ws, serverDir, env, existsSync(prebuiltPkg) ? prebuiltPkg : undefined);

    await test.step("0. Install clean-room receiving-governance@0.1.0 and seed clerk, supervisor, and finance roles", async () => {
      await signIn(page, "admin-1 · blank");
      await page.goto("/delivery/marketplace");
      await page.getByRole("button", { name: /^(更多操作|More actions)$/ }).click();
      await page.getByRole("menuitem", { name: /^(从地址或文件安装|Install from URL or file)$/ }).click();
      const wizard = page.getByRole("dialog", { name: /(从地址或文件安装|Install from URL or file)/ });
      await wizard.locator('input[type="file"]').setInputFiles({
        name: "receiving-governance-0.1.0.json",
        mimeType: "application/json",
        buffer: pkg.bytes,
      });
      await wizard.getByRole("textbox", { name: /(预期 SHA-256|Expected SHA-256)/ }).fill(pkg.sha256);
      await wizard.getByRole("button", { name: /^(读取并校验|Inspect package)$/ }).click();
      await expect(wizard.getByText("receiving-governance · 0.1.0", { exact: true })).toBeVisible({ timeout: 60_000 });
      const addBtn = wizard.getByRole("button", { name: /^(加入本地库|安装依赖并继续|Add to library|Install dependencies and continue)$/ });
      await expect(addBtn).toBeEnabled({ timeout: 60_000 });
      await addBtn.click();
      const continueBtn = wizard.getByRole("button", { name: /^(继续|Continue)$/ });
      await expect(continueBtn).toBeEnabled({ timeout: 60_000 });
      await continueBtn.click();
      const installBtn = wizard.getByRole("button", { name: /^(安装包|Install package)$/ });
      await expect(installBtn).toBeEnabled({ timeout: 30_000 });
      await installBtn.click();
      await expect(wizard).toBeHidden({ timeout: 120_000 });
      const accessDialog = page.getByRole("dialog", { name: /(谁可以使用|Who can use it)/ });
      if (await accessDialog.isVisible().catch(() => false)) {
        await accessDialog.getByRole("button", { name: /^(暂时跳过|Skip for now)$/ }).click();
        await expect(accessDialog).toHaveCount(0);
      }

      await submit(page, "platform.member.grant", "platform.member", "user-1", { app: "receiving", role: "clerk" });
      await submit(page, "platform.member.grant", "platform.member", "manager-1", { app: "receiving", role: "supervisor" });

      await signIn(page, "manager-1 · blank");
      await submit(page, "receiving.policy.create", "receiving.policy", "POL-STD-2026", {
        title: "标准来料异常放行规则",
        maxdirectamount: 100000.00,
        maxvariancepct: 8.00,
        financesignoffnote: "超10万元或偏差超8%须财务会签",
      });

      await signIn(page, "user-1 · blank");
      await submit(page, "receiving.receipt.create", "receiving.receipt", "RCV-202612-01", {
        title: "RCV-202612-01 · 主轴合金锻件批次",
        material: "42CrMoA 主轴合金锻件",
        supplier: "华东精锻供应",
        holdreason: "weightvariance",
        holddetail: "地磅复核实测正偏差 5.20%，冻结待核验",
        variancepct: 5.20,
        batchamount: 85000.00,
        policy: "POL-STD-2026",
        owner: "manager-1",
        dueon: "2026-12-18",
      });
    });

    await test.step("1. The home queue leads with the business reason and opens the workbench in one click", async () => {
      await signIn(page, "manager-1 · blank");
      await page.goto("/home/overview");
      await expect(page.getByRole("heading", { name: "待我处理" })).toBeVisible();
      const row = page.getByRole("row").filter({ hasText: "RCV-202612-01 · 主轴合金锻件批次" });
      await expect(row.getByText("异常冻结待放行")).toBeVisible();
      await expect(row.getByText("地磅复核实测正偏差 5.20%，冻结待核验", { exact: true })).toBeVisible();
      await expect(row.getByText("华东精锻供应")).toHaveCount(0);
      await expect(row.getByRole("button", { name: "核验放行入库" })).toBeVisible();
      await expect(page.getByRole("button", { name: "工作设置" })).toHaveCount(0);
      await snap("01-supervisor-home-workdesk-zh.png");
      await page.setViewportSize({ width: 560, height: 780 });
      await expect(row.getByText("地磅复核实测正偏差 5.20%，冻结待核验", { exact: true })).toBeInViewport();
      await expect(row.getByRole("button", { name: "核验放行入库" })).toBeInViewport();
      await snap("01b-supervisor-home-workdesk-narrow-zh.png");
      await page.setViewportSize({ width: 1280, height: 720 });

      const shared = await hostJSON<Api.InboxListPage>(page, "/v1/inbox/items?tab=todo");
      expect(shared.items.find((item) => item.record?.id === "RCV-202612-01")).toMatchObject({
        body: "地磅复核实测正偏差 5.20%，冻结待核验",
        record: { due: "2026-12-18" },
      });
      expect((await modelQueue(page)).find((item) => item.target === "receiving.receipt/RCV-202612-01")).toMatchObject({
        reason: "地磅复核实测正偏差 5.20%，冻结待核验", due: "2026-12-18",
      });
      await page.getByRole("link", { name: /来料异常收货单.*处理台/ }).click();
      await expect(page.getByRole("radio", { name: "处理台", exact: true })).toBeChecked();
      await expect(page.getByRole("button", { name: "工作设置" })).toHaveCount(0);
      await expect(page.getByRole("button", { name: "只看待我处理" })).toHaveAttribute("aria-pressed", "true");
      await expect(page.getByRole("button", { name: "核验放行入库" }).first()).toBeVisible();
      await snap("02-receiving-workbench-zh.png");
    });

    await test.step("Act 2 (手边直办、职责隔离与越权双层拦截): Clerk has zero todo items, cannot release, and the supervisor can only edit business settings; Supervisor releases Batch 1 right from home overview", async () => {
      await signIn(page, "user-1 · blank");
      const clerkInbox = await hostJSON<Api.InboxListPage>(page, "/v1/inbox/items?tab=todo");
      expect(clerkInbox.items.some((item) => item.record?.id === "RCV-202612-01")).toBe(false);
      await page.goto("/home/overview");
      await expect(page.getByText("RCV-202612-01 · 主轴合金锻件批次")).toHaveCount(0);
      await expect(page.getByRole("button", { name: "核验放行入库" })).toHaveCount(0);
      await page.goto("/receiving/receiving.receipt");
      await expect(page.getByRole("button", { name: "核验放行入库" })).toHaveCount(0);
      await expect(page.getByRole("button", { name: "工作设置" })).toHaveCount(0);

      expect((await modelQueue(page)).some((item) => item.target === "receiving.receipt/RCV-202612-01")).toBe(false);
      const clerkCatalog = await hostJSON<Api.Action[]>(page, "/v1/actions");
      expect(clerkCatalog.some((a) => a.schema === "receiving.receipt.directrelease")).toBe(false);

      await signIn(page, "manager-1 · blank");
      await page.goto("/home/overview");
      await page.getByRole("button", { name: "核验放行入库" }).first().click();
      const releaseDialog = page.getByRole("dialog", { name: "核验放行入库" });
      await expect(releaseDialog).toBeVisible();
      await releaseDialog.getByRole("textbox", { name: /核验放行依据/ }).fill("三坐标抽检合格，过磅误差属木托增重，准予入库");
      await releaseDialog.getByRole("button", { name: "核验放行入库", exact: true }).click();
      await expect(releaseDialog).toBeHidden();
      await expect(page.getByRole("row").filter({ hasText: "RCV-202612-01 · 主轴合金锻件批次" })).toHaveCount(0);
      await page.getByRole("link", { name: "查看结果" }).click();
      await expect(page.getByRole("heading", { level: 1, name: "RCV-202612-01 · 主轴合金锻件批次" })).toBeVisible();

      const batch1 = await hostJSON<Api.RecordView>(page, "/v1/records/receiving.receipt/RCV-202612-01");
      expect(batch1.values).toMatchObject({
        state: "released",
        appliedrule: "标准来料异常放行规则",
        releasebasis: "三坐标抽检合格，过磅误差属木托增重，准予入库",
        releasedby: "manager-1",
      });
      expect(decimal(batch1.values?.appliedlimit)).toBe(100000);
      expect(decimal(batch1.values?.appliedmaxvar)).toBe(8);
      await page.goto("/receiving/receiving.receipt?focus=mine");
      await expect(page.getByText("当前没有待你处理的事项。")).toBeVisible();
      await expect(page.getByRole("button", { name: "只看待我处理" })).toHaveAttribute("aria-pressed", "true");
    });

    await test.step("3. Supervisor saves both thresholds as one version in the declared app settings", async () => {
      const catalog = await hostJSON<Api.Action[]>(page, "/v1/actions");
      expect(catalog.some((a) => a.schema === "receiving.policy.edit")).toBe(true);
      expect(catalog.some((a) => a.schema === "work.inbox.policy.save" || a.schema === "work.approval.policy.save")).toBe(false);
      const readRule = () => hostJSON<Api.RecordView>(page, "/v1/records/receiving.policy/POL-STD-2026");
      const previous = await readRule();
      await page.goto("/receiving/receiving.receipt");
      await page.getByRole("link", { name: "规则与放行门槛", exact: true }).click();
      await page.getByRole("button", { name: /编辑.*标准来料异常放行规则/ }).click();
      const editor = page.getByRole("dialog", { name: /编辑.*标准来料异常放行规则/ });
      const field = (name: RegExp) => editor.getByRole("textbox", { name }).or(editor.getByRole("spinbutton", { name })).first();
      const setAmount = async (name: RegExp, value: string, display: RegExp) => {
        const control = field(name);
        await control.click();
        await control.press("ControlOrMeta+A");
        await control.pressSequentially(value);
        await control.press("Tab");
        await expect(control).toHaveValue(display);
      };
      await setAmount(/主管直批金额上限/, "50000", /^50[ ,]?000(?:\.0+)?$/);
      await setAmount(/免会签偏差上限/, "3", /^3(?:\.0+)?$/);
      await field(/超限放行要求/).fill("超5万元或偏差超3%须财务会签");
      await snap("03-supervisor-self-service-rules-zh.png");
      await editor.getByRole("button", { name: "保存", exact: true }).click();
      await expect(editor).toBeHidden();
      const accepted = await readRule();
      expect(decimal(accepted.values?.maxdirectamount)).toBe(50000);
      expect(decimal(accepted.values?.maxvariancepct)).toBe(3);
      expect((accepted.record as {revision: number}).revision).toBe((previous.record as {revision: number}).revision + 1);
    });

    await test.step("Act 4 (新单新规、单据顶部直批与旧账原貌): Batch 2 surfaces executable escalation & inline approval banner right on the document, while Batch 1 preserves its original 100,000 snapshot across replay", async () => {
      await signIn(page, "user-1 · blank");
      await submit(page, "receiving.receipt.create", "receiving.receipt", "RCV-202612-02", {
        title: "RCV-202612-02 · 第二批主轴合金锻件",
        material: "42CrMoA 主轴合金锻件",
        supplier: "华东精锻供应",
        holdreason: "weightvariance",
        holddetail: "同规格第二批实测正偏差 5.20%，金额 85,000 元",
        variancepct: 5.20,
        batchamount: 85000.00,
        policy: "POL-STD-2026",
        owner: "manager-1",
        dueon: "2026-12-19",
      });

      await signIn(page, "admin-1 · blank");
      await submit(page, "platform.member.grant", "platform.member", "user-1", { app: "receiving", role: "finance" });
      await signIn(page, "manager-1 · blank");
      await page.goto("/home/overview");
      const record = await hostJSON<Api.RecordView>(page, "/v1/records/receiving.receipt/RCV-202612-02");
      expect(record.actions?.find((a) => a.schema === "receiving.receipt.directrelease")?.allowed).toBe(false);
      const escalateBtn = page.getByRole("button", { name: "提交超限财务会签" }).first();
      await expect(escalateBtn).toBeVisible();
      await escalateBtn.click();
      const escDlg = page.getByRole("dialog", { name: "提交超限财务会签" });
      await escDlg.getByRole("textbox", { name: /核验放行依据/ }).fill("批次金额8.5万超新规5万直批上限，提请财务会签");
      await escDlg.getByRole("button", { name: "提交超限财务会签", exact: true }).click();
      await expect(escDlg).toBeHidden();
      await expect(page.getByRole("region", { name: "通知" }).getByText(/^已送审:/)).toBeVisible();
      await page.getByRole("link", { name: "查看进度" }).click();
      await expect(page.getByRole("heading", { level: 1, name: "RCV-202612-02 · 第二批主轴合金锻件" })).toBeVisible();

      const pendingView = await hostJSON<Api.RecordView>(page, "/v1/records/receiving.receipt/RCV-202612-02");
      expect(pendingView.values?.state).toBe("pendingfinance");

      await signIn(page, "user-1 · blank");
      await page.goto("/home/overview");
      await expect(page.getByRole("heading", { name: "待我处理" })).toBeVisible();
      await expect(page.getByText("RCV-202612-02 · 第二批主轴合金锻件")).toBeVisible();
      await expect(page.getByText("等待批准").first()).toBeVisible();
      await snap("05-finance-cosign-workdesk-zh.png");

      const scoped = await hostJSON<Api.InboxListPage>(page, "/v1/inbox/items?tab=todo&object=receiving.receipt");
      expect(scoped.items.some((item) => item.intent === "approval")).toBe(true);
      await page.getByRole("link", { name: "RCV-202612-02 · 第二批主轴合金锻件" }).click();
      await expect(page.getByText(/等待批准/)).toBeVisible();
      await page.getByRole("button", { name: "批准" }).first().click();
      const approveDlg = page.getByRole("dialog").filter({ has: page.getByRole("heading", { name: "批准", exact: true }) });
      await expect(approveDlg).toBeVisible();
      await approveDlg.getByRole("textbox", { name: "审批备注" }).fill("财务核对合同与质检单无误，同意超限会签放行");
      await approveDlg.getByRole("button", { name: "批准", exact: true }).click();
      await expect(approveDlg).toBeHidden();

      await expect.poll(async () => {
        const b2 = await hostJSON<Api.RecordView>(page, "/v1/records/receiving.receipt/RCV-202612-02");
        return `${b2.values?.state}|${decimal(b2.values?.appliedlimit)}|${decimal(b2.values?.appliedmaxvar)}`;
      }).toBe("released|50000|3");

      if (process.env.PLATFORM_TRUNK_CONTROL_PORT) {
        await restartHost("replay");
      }

      await signIn(page, "manager-1 · blank");
      await page.goto("/receiving/receiving.receipt/RCV-202612-01");
      await expect(page.getByRole("heading", { level: 1, name: "RCV-202612-01 · 主轴合金锻件批次" })).toBeVisible();
      await expect(page.getByText("已放行入库").first()).toBeVisible();
      await expect(property(page, "放行时适用规则快照")).toContainText("标准来料异常放行规则");
      await expect(property(page, "放行时直批上限快照(元)")).toContainText(/100,?000/);
      await expect(property(page, "放行时偏差上限快照(%)")).toContainText("8");
      await expect(property(page, "核验放行依据")).toContainText("三坐标抽检合格，过磅误差属木托增重，准予入库");
      await snap("06-batch1-historical-snapshot-zh.png");
    });

    await test.step("5. Object work comes from the complete queue, keeps cursor order and does not reopen the catalog", async () => {
      const type = "receiving.receipt";
      const create = (i: number) => submit(page, "receiving.receipt.create", type, `RCV-FOCUS-${i}`, {
        title: `独立待办样本 ${String(i).padStart(2, "0")}`,
        material: "42CrMoA 主轴合金锻件",
        supplier: "华东精锻供应",
        holdreason: "weightvariance",
        holddetail: "复称记录待仓库主管核对",
        variancepct: 2.5,
        batchamount: 40000,
        policy: "POL-STD-2026",
        owner: "manager-1",
        dueon: `2027-01-${String(i + 1).padStart(2, "0")}`,
      });
      for (let i = 0; i < 103; i += 8) {
        await Promise.all(Array.from({ length: Math.min(8, 103 - i) }, (_, j) => submit(page, "work.task.create", "work.task", `T-OTHER-${i + j}`, {
          title: `其他类型的待办 ${i + j}`, ref: "receiving.policy/POL-STD-2026", assignee: "manager-1", due: "2026-12-17T09:00:00+08:00",
        })));
      }
      for (let i = 0; i < 17; i += 8) await Promise.all(Array.from({ length: Math.min(8, 17 - i) }, (_, j) => create(i + j)));
      const global = await hostJSON<Api.InboxListPage>(page, "/v1/inbox/items?tab=todo&limit=100");
      expect(global.items.length).toBe(100);
      expect(global.items.some((item) => item.record?.type === type)).toBe(false);
      const objectPath = "/receiving/receiving.receipt";
      const domain = JSON.stringify([["id", "=", "RCV-202612-01"]]);
      await page.goto(`${objectPath}?${new URLSearchParams({ domain })}`);
      const toggle = page.getByRole("button", { name: "只看待我处理" });
      await expect(page.getByRole("link", { name: "RCV-202612-01 · 主轴合金锻件批次" })).toBeVisible();
      const listReads: string[] = [];
      const logListRead = (request: Request) => {
        if (new URL(request.url()).pathname === "/v1/records/receiving.receipt") listReads.push(request.url());
      };
      page.on("request", logListRead);
      await toggle.click();
      await expect(toggle).toHaveAttribute("aria-pressed", "true");
      const work = page.getByRole("table").filter({ has: page.getByRole("columnheader", { name: "为什么要处理" }) });
      await expect(work.getByRole("row")).toHaveCount(17);
      await expect(work.getByRole("link", { name: "独立待办样本 00" })).toBeVisible();
      await expect(work.getByRole("link", { name: "独立待办样本 16" })).toHaveCount(0);
      await expect(work.getByText(/其他类型的待办/)).toHaveCount(0);
      await expect(work.getByRole("link", { name: /RCV-202612-01/ })).toHaveCount(0);
      await page.getByRole("button", { name: "加载更多" }).click();
      await expect(work.getByRole("link", { name: "独立待办样本 16" })).toBeVisible();
      await expect(work.getByRole("row")).toHaveCount(18);
      expect(listReads).toEqual([]);
      page.off("request", logListRead);
      await snap("07-scoped-queue-zh.png");
      await toggle.click();
      await expect(toggle).toHaveAttribute("aria-pressed", "false");
      await expect(page.getByRole("link", { name: "RCV-202612-01 · 主轴合金锻件批次" })).toBeVisible();

      await page.emulateMedia({ colorScheme: "dark" });
      await page.setViewportSize({ width: 390, height: 844 });
      await page.goto(objectPath + "?focus=mine");
      const firstMobileDuty = page.getByRole("row").filter({ has: page.getByRole("link", { name: "独立待办样本 00" }) });
      await expect(firstMobileDuty.getByRole("button", { name: "核验放行入库" })).toBeInViewport();
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
      await snap("08-scoped-queue-narrow-dark-zh.png");
      await page.emulateMedia({ colorScheme: "light" });
      await page.setViewportSize({ width: 1280, height: 720 });

      await signIn(page, "user-1 · blank");
      await page.goto(objectPath + "?focus=mine");
      await expect(page.getByText("当前没有待你处理的事项。")).toBeVisible();
      await expect(toggle).toHaveAttribute("aria-pressed", "true");
      await expect(page.getByRole("button", { name: "核验放行入库" })).toHaveCount(0);

      const fault = async (route: Route) => {
        if (new URL(route.request().url()).searchParams.get("object") === type) await route.fulfill({ status: 503, json: { message: "Temporary read failure" } });
        else await route.continue();
      };
      await page.route("**/v1/inbox/items?**", fault);
      await page.reload();
      await expect(page.getByText("暂时无法读取你的待办")).toBeVisible();
      await expect(page.getByText("当前没有待你处理的事项。")).toHaveCount(0);
      await page.unroute("**/v1/inbox/items?**", fault);
      await page.getByRole("button", { name: "重试" }).click();
      await expect(page.getByText("当前没有待你处理的事项。")).toBeVisible();
    });
  } finally {
    rmSync(ws, { recursive: true, force: true });
  }
});
