import { existsSync, mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "@playwright/test";
import type { Api } from "../src/host";
import { hostJSON } from "./package-release";
import { buildReceivingGovernancePackage } from "./receiving-exception-fixtures";
import { property, restartHost, signIn, submit } from "./support";

test.use({ locale: "zh-CN" });

test("Receiving exception 4-act closed loop: workdesk push, 1-click workbench, permission refusal, self-service Chinese rule change, finance co-sign, and immutable historical snapshot", async ({ page }) => {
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
      await page.getByRole("menuitem", { name: /^(从网址或文件安装|Install from URL or file)$/ }).click();
      const wizard = page.getByRole("dialog", { name: /(从网址或文件安装|Install from URL or file)/ });
      await wizard.locator('input[type="file"]').setInputFiles({
        name: "receiving-governance-0.1.0.json",
        mimeType: "application/json",
        buffer: pkg.bytes,
      });
      await wizard.getByRole("textbox", { name: /(预期 SHA-256|Expected SHA-256)/ }).fill(pkg.sha256);
      await wizard.getByRole("button", { name: /^(检查软件包|Inspect package)$/ }).click();
      await expect(wizard.getByText("receiving-governance · 0.1.0", { exact: true })).toBeVisible({ timeout: 60_000 });
      const addBtn = wizard.getByRole("button", { name: /^(添加到库|安装依赖并继续|Add to library|Install dependencies and continue)$/ });
      await expect(addBtn).toBeEnabled({ timeout: 60_000 });
      await addBtn.click();
      const continueBtn = wizard.getByRole("button", { name: /^(继续|Continue)$/ });
      await expect(continueBtn).toBeEnabled({ timeout: 60_000 });
      await continueBtn.click();
      const installBtn = wizard.getByRole("button", { name: /^(安装软件包|Install package)$/ });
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
      await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "receiving", role: "finance" });
      await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "build", role: "builder" });

      await signIn(page, "manager-1 · blank");
      await submit(page, "receiving.policy.create", "receiving.policy", "POL-STD-2026", {
        title: "标准来料异常放行规则",
        maxdirectamount: "100000.00",
        maxvariancepct: "8.00",
        financesignoffnote: "超10万元或偏差超8%须财务会签",
      });

      await signIn(page, "user-1 · blank");
      await submit(page, "receiving.receipt.create", "receiving.receipt", "RCV-202612-01", {
        title: "RCV-202612-01 · 主轴合金锻件批次",
        material: "42CrMoA 主轴合金锻件",
        supplier: "华东精锻供应",
        holdreason: "weightvariance",
        holddetail: "地磅复核实测正偏差 5.20%，冻结待核验",
        variancepct: "5.20",
        batchamount: "85000.00",
        policy: "POL-STD-2026",
        owner: "manager-1",
        dueon: "2026-12-18",
      });
    });

    await test.step("Act 1 (发现与归因 + 顶部第一视图处理台直达): Warehouse Supervisor sees blocked batch on home overview and sees floated row action + first-position 处理台 on list", async () => {
      await signIn(page, "manager-1 · blank");
      await page.goto("/home/overview");
      await expect(page.getByRole("heading", { name: "待我处理" })).toBeVisible();
      await expect(page.getByText("RCV-202612-01 · 主轴合金锻件批次")).toBeVisible();
      await expect(page.getByText("异常冻结待放行").first()).toBeVisible();
      await expect(page.getByText(/不能入库原因: 称重偏差超差/)).toBeVisible();
      await expect(page.getByText(/地磅复核实测正偏差 5\.20%，冻结待核验/)).toBeVisible();
      await expect(page.getByRole("button", { name: "核验放行入库" }).first()).toBeVisible();
      await snap("01-supervisor-home-workdesk-zh.png");

      await page.goto("/receiving/receiving.receipt");
      await expect(page.getByRole("button", { name: "规则与待办" })).toBeVisible();
      await expect(page.getByRole("button", { name: "只看待我处理" })).toBeVisible();
      await expect(page.getByRole("button", { name: "核验放行入库" }).first()).toBeVisible();
      const workbenchRadio = page.getByRole("radio", { name: "处理台", exact: true });
      await expect(workbenchRadio).toBeVisible();
      await workbenchRadio.click();
      await expect(workbenchRadio).toBeChecked();
      await expect(page.getByRole("button", { name: "核验放行入库" }).first()).toBeVisible();
      await snap("02-receiving-workbench-zh.png");
    });

    await test.step("Act 2 (手边直办、职责隔离与越权双层拦截): Clerk has zero todo items, sees no 规则与待办 or release button, and is blocked in API; Supervisor releases Batch 1 right from home overview", async () => {
      await signIn(page, "user-1 · blank");
      const clerkInbox = await hostJSON<{ items?: Array<{ id?: string; recordId?: string }> }>(page, "/v1/inbox/items?tab=todo");
      expect((clerkInbox.items ?? []).filter((item) => item.recordId === "RCV-202612-01")).toHaveLength(0);
      await page.goto("/home/overview");
      await expect(page.getByText("RCV-202612-01 · 主轴合金锻件批次")).toHaveCount(0);
      await expect(page.getByRole("button", { name: "核验放行入库" })).toHaveCount(0);
      await page.goto("/receiving/receiving.receipt");
      await expect(page.getByRole("button", { name: "核验放行入库" })).toHaveCount(0);
      await expect(page.getByRole("button", { name: "规则与待办" })).toHaveCount(0);

      let denied = false;
      try {
        await submit(page, "receiving.receipt.directrelease", "receiving.receipt", "RCV-202612-01", { basis: "仓管越权尝试放行" });
      } catch {
        denied = true;
      }
      expect(denied).toBe(true);

      await signIn(page, "manager-1 · blank");
      await page.goto("/home/overview");
      await page.getByRole("button", { name: "核验放行入库" }).first().click();
      const releaseDialog = page.getByRole("dialog", { name: "核验放行入库" });
      await expect(releaseDialog).toBeVisible();
      await releaseDialog.getByRole("textbox", { name: /核验放行依据/ }).fill("三坐标抽检合格，过磅误差属木托增重，准予入库");
      await releaseDialog.getByRole("button", { name: "核验放行入库", exact: true }).click();
      await expect(releaseDialog).toBeHidden();

      const batch1 = await hostJSON<Api.RecordView>(page, "/v1/records/receiving.receipt/RCV-202612-01");
      expect(batch1.values).toMatchObject({
        state: "released",
        appliedrule: "标准来料异常放行规则",
        releasebasis: "三坐标抽检合格，过磅误差属木托增重，准予入库",
        releasedby: "manager-1",
      });
      expect(Number(batch1.values?.appliedlimit)).toBe(100000);
      expect(Number(batch1.values?.appliedmaxvar)).toBe(8);
    });

    await test.step("Act 3 (原位规则与待办弹窗自助改规 + Studio 零代码规则弹窗核验): Warehouse Supervisor tightens threshold right from 规则与待办 on receipt list without leaving the object", async () => {
      await page.goto("/receiving/receiving.receipt");
      await page.getByRole("button", { name: "规则与待办" }).click();
      const govDlg = page.getByRole("dialog", { name: /来料异常收货单 · 规则与待办/ });
      await expect(govDlg).toBeVisible();
      await expect(govDlg.getByRole("tab", { name: "规则与放行门槛", selected: true })).toBeVisible();
      await expect(govDlg.getByRole("tab", { name: "待办推送" })).toBeVisible();
      await expect(govDlg.getByRole("tab", { name: "流转与会签" })).toBeVisible();

      const editLimitBtn = govDlg.getByRole("button", { name: /主管直批金额上限/ }).first();
      await expect(editLimitBtn).toBeVisible();
      await editLimitBtn.press("Enter");
      const limitInput = govDlg.getByRole("textbox", { name: /主管直批金额上限/ }).or(govDlg.getByRole("spinbutton", { name: /主管直批金额上限/ })).first();
      await limitInput.fill("50000.00");
      await limitInput.press("Enter");

      const editVarBtn = govDlg.getByRole("button", { name: /免会签偏差上限/ }).first();
      await expect(editVarBtn).toBeVisible();
      await editVarBtn.press("Enter");
      const varInput = govDlg.getByRole("textbox", { name: /免会签偏差上限/ }).or(govDlg.getByRole("spinbutton", { name: /免会签偏差上限/ })).first();
      await varInput.fill("3.00");
      await varInput.press("Enter");

      await expect.poll(async () => {
        const pol = await hostJSON<Api.RecordView>(page, "/v1/records/receiving.policy/POL-STD-2026");
        return `${Number(pol.values?.maxdirectamount)}|${Number(pol.values?.maxvariancepct)}`;
      }).toBe("50000|3");
      await snap("03-supervisor-self-service-rules-zh.png");
      await govDlg.getByRole("button", { name: "关闭", exact: true }).click();
      await expect(govDlg).toBeHidden();

      await signIn(page, "admin-1 · blank");
      await page.goto("/home/projects");
      await page.getByRole("button", { name: /^(新建|New)$/ }).click();
      const projDlg = page.getByRole("dialog", { name: /(新建项目|New project)/ });
      await projDlg.getByRole("radio", { name: /^(扩展|Extension)$/ }).click();
      await projDlg.getByRole("combobox", { name: /(目标应用|Target application)/ }).click();
      await page.getByRole("option", { name: "异常收货", exact: true }).click();
      await projDlg.getByRole("textbox", { name: /(API 名称|API name)/ }).fill("receivingcustomrule");
      await projDlg.getByRole("textbox", { name: /^(名称|Name)/ }).fill("制造二厂放行扩展");
      await projDlg.getByRole("button", { name: /^(创建|Create)$/ }).click();
      await expect(page.getByRole("heading", { level: 1, name: "制造二厂放行扩展" })).toBeVisible();

      await page.getByRole("button", { name: /^(扩展对象|Extend an object)$/ }).click();
      const extDlg = page.getByRole("dialog", { name: /(扩展对象|Extend an object)/ });
      await extDlg.getByRole("combobox", { name: /^(扩展|Extends)/ }).click();
      await page.getByRole("option", { name: /来料异常收货单 · receiving\.receipt/ }).click();
      await extDlg.getByRole("textbox", { name: /(API 名称|API name)/ }).fill("qualitygate");
      await extDlg.getByRole("textbox", { name: /^(名称|Name)/ }).fill("二厂质检加签");
      await extDlg.getByRole("button", { name: /^(创建|Create)$/ }).click();
      await expect(page.getByRole("heading", { level: 1, name: "二厂质检加签" })).toBeVisible();

      await page.getByRole("button", { name: /^(添加字段|Add field)$/ }).click();
      const fldDlg = page.getByRole("dialog");
      await fldDlg.getByRole("textbox", { name: /^(名称|Name)/ }).fill("qualityremark");
      await fldDlg.getByRole("textbox", { name: /^(标签|Label)/ }).fill("二厂复检意见");
      await fldDlg.getByRole("combobox", { name: /^(类型|Type)/ }).click();
      await page.getByRole("option", { name: /^(文本|text)$/i }).first().click();
      await fldDlg.getByRole("button", { name: /^(保存|Save)$/ }).click();
      await expect(fldDlg).toBeHidden();

      await page.getByRole("button", { name: /^(创建动作|Create action)$/ }).click();
      const actDlg = page.getByRole("dialog", { name: /(创建动作|Create action)/ });
      await actDlg.getByRole("textbox", { name: /(显示标题|显示名称|What people call it)/ }).fill("登记高额批次复检");
      await actDlg.getByRole("combobox", { name: /(可用条件|Available when)/ }).click();
      await page.getByRole("option", { name: "来料异常收货单 · 批次金额(元)", exact: true }).click();
      await actDlg.getByRole("combobox", { name: /(比较方式|Operator)/ }).click();
      await page.getByRole("option", { name: "大于", exact: true }).click();
      await actDlg.getByRole("textbox", { name: /(阈值|Threshold)/ }).fill("50000");
      await snap("04-studio-chinese-condition-builder-zh.png");
      await actDlg.getByRole("button", { name: /^(保存|Save)$/ }).click();
      await expect(actDlg).toBeHidden();
    });

    await test.step("Act 4 (新单新规、单据顶部直批与旧账原貌): Batch 2 surfaces executable escalation & inline approval banner right on the document, while Batch 1 preserves its original 100,000 snapshot across replay", async () => {
      await signIn(page, "user-1 · blank");
      await submit(page, "receiving.receipt.create", "receiving.receipt", "RCV-202612-02", {
        title: "RCV-202612-02 · 第二批主轴合金锻件",
        material: "42CrMoA 主轴合金锻件",
        supplier: "华东精锻供应",
        holdreason: "weightvariance",
        holddetail: "同规格第二批实测正偏差 5.20%，金额 85,000 元",
        variancepct: "5.20",
        batchamount: "85000.00",
        policy: "POL-STD-2026",
        owner: "manager-1",
        dueon: "2026-12-19",
      });

      await signIn(page, "manager-1 · blank");
      await page.goto("/receiving/receiving.receipt/RCV-202612-02");
      await expect(page.getByText(/为什么不可用 · 核验放行入库/)).toBeVisible();
      const escalateBtn = page.getByRole("button", { name: "提交超限财务会签" }).first();
      await expect(escalateBtn).toBeVisible();
      await escalateBtn.click();
      const escDlg = page.getByRole("dialog", { name: "提交超限财务会签" });
      await escDlg.getByRole("textbox", { name: /核验放行依据/ }).fill("批次金额8.5万超新规5万直批上限，提请财务会签");
      await escDlg.getByRole("button", { name: "提交超限财务会签", exact: true }).click();
      await expect(escDlg).toBeHidden();

      const pendingView = await hostJSON<Api.RecordView>(page, "/v1/records/receiving.receipt/RCV-202612-02");
      expect(pendingView.values?.state).toBe("pendingfinance");

      await signIn(page, "admin-1 · blank");
      await page.goto("/home/overview");
      await expect(page.getByRole("heading", { name: "待我处理" })).toBeVisible();
      await expect(page.getByText("RCV-202612-02 · 第二批主轴合金锻件")).toBeVisible();
      await expect(page.getByText("等待批准").first()).toBeVisible();
      await snap("05-finance-cosign-workdesk-zh.png");

      await page.goto("/receiving/receiving.receipt/RCV-202612-02");
      await expect(page.getByText(/等待批准/)).toBeVisible();
      await page.getByRole("button", { name: "批准" }).first().click();
      const approveDlg = page.getByRole("dialog", { name: /批准/ });
      if (await approveDlg.isVisible().catch(() => false)) {
        const noteInput = approveDlg.getByRole("textbox").first();
        if (await noteInput.isVisible().catch(() => false)) {
          await noteInput.fill("财务核对合同与质检单无误，同意超限会签放行");
        }
        await approveDlg.getByRole("button", { name: "批准", exact: true }).click();
        await expect(approveDlg).toBeHidden();
      }

      await expect.poll(async () => {
        const b2 = await hostJSON<Api.RecordView>(page, "/v1/records/receiving.receipt/RCV-202612-02");
        return `${b2.values?.state}|${Number(b2.values?.appliedlimit)}|${Number(b2.values?.appliedmaxvar)}`;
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
  } finally {
    rmSync(ws, { recursive: true, force: true });
  }
});
