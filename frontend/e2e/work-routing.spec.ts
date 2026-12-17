import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, type Page, test } from "@playwright/test";
import type { Api } from "../src/host";
import { hostJSON } from "./package-release";
import { restartHost, signIn, submit } from "./support";
import { buildWorkRoutingPackage } from "./work-routing-fixtures";

test.use({ locale: "zh-CN" });

const queue = (page: Page, tab: string) => hostJSON<Api.InboxListPage>(page, "/v1/inbox/items?tab=" + tab);
const bell = (page: Page) => hostJSON<Api.InboxSummary>(page, "/v1/inbox/summary");

test("Work routing: private delivery, shared claiming, rejected workflow, business completion and restart", async ({ page, browser }) => {
  test.setTimeout(240_000);
  const server = fileURLToPath(new URL("../../capabilities/server", import.meta.url));
  const scratch = mkdtempSync(join(tmpdir(), "xirang-routing-"));
  const other = await browser.newPage({ locale: "zh-CN", baseURL: page.context().pages()[0].url().startsWith("http") ? new URL(page.url()).origin : test.info().project.use.baseURL });
  try {
    const pkg = buildWorkRoutingPackage(scratch, server);
    expect(() => buildWorkRoutingPackage(scratch, server, true)).toThrow(/must close duty/);
    await signIn(page, "admin-1 · blank");
    await page.goto("/delivery/marketplace");
    await page.getByRole("button", { name: /^(更多操作|More actions)$/ }).click();
    await page.getByRole("menuitem", { name: /^(从网址或文件安装|从地址或文件安装|Install from URL or file)$/ }).click();
    const wizard = page.getByRole("dialog", { name: /(从网址或文件安装|从地址或文件安装|Install from URL or file)/ });
    await wizard.locator('input[type="file"]').setInputFiles({ name: "work-routing-check.json", mimeType: "application/json", buffer: pkg.bytes });
    await wizard.getByRole("textbox", { name: /(预期 SHA-256|Expected SHA-256)/ }).fill(pkg.sha256);
    await wizard.getByRole("button", { name: /^(检查软件包|读取并校验|Inspect package)$/ }).click();
    const addBtn = wizard.getByRole("button", { name: /^(添加到库|加入本地库|安装依赖并继续|Add to library|Install dependencies and continue)$/ });
    await expect(addBtn).toBeEnabled({ timeout: 60_000 });
    await addBtn.click();
    const contBtn = wizard.getByRole("button", { name: /^(继续|Continue)$/ });
    await expect(contBtn).toBeEnabled({ timeout: 60_000 });
    await contBtn.click();
    const installBtn = wizard.getByRole("button", { name: /^(安装软件包|安装包|Install package)$/ });
    await expect(installBtn).toBeEnabled({ timeout: 30_000 });
    await installBtn.click();
    await expect(wizard).toBeHidden({ timeout: 120_000 });
    const access = page.getByRole("dialog", { name: /(谁可以使用|Who can use it)/ });
    if (await access.isVisible().catch(() => false)) {
      await access.getByRole("button", { name: /^(暂时跳过|Skip for now)$/ }).click();
      await expect(access).toHaveCount(0);
    }
    const grant = (id: string, role: string) => submit(page, "platform.member.grant", "platform.member", id, { app: "workrouting", role });
    for (const [id, role] of [["admin-1", "dispatcher"], ["manager-1", "operator"], ["user-1", "operator"], ["user-1", "reviewer"]]) {
      await grant(id, role);
    }
    const stage = async (type: string, id: string, owner = "") => {
      const typ = "workrouting." + type;
      await submit(page, typ + ".create", typ, id, { title: id, ...(owner ? { owner } : {}) });
      await submit(page, typ + ".send", typ, id, {});
    };
    await stage("quality", "QC-DELIVERED", "user-1");
    await stage("quality", "QC-BLOCKED", "manager-1");
    await stage("production", "WO-SHARED");
    await stage("boarding", "HR-NO-ROLE");

    await test.step("Admin inspects delivery without being copied on work", async () => {
      expect((await queue(page, "todo")).items.filter((item) => item.ref?.startsWith("workrouting."))).toHaveLength(0);
      const rows = (await queue(page, "routing")).items;
      expect(rows.map(({ ref, delivery }) => [ref, delivery]).sort()).toEqual([
        ["workrouting.boarding/HR-NO-ROLE", "blocked"], ["workrouting.production/WO-SHARED", "pool"],
        ["workrouting.quality/QC-BLOCKED", "blocked"], ["workrouting.quality/QC-DELIVERED", "direct"],
      ]);
      await page.goto("/home/inbox/routing");
      await expect(page.getByRole("heading", { name: "任务去向" })).toBeVisible();
      await expect(page.getByText("分派受阻", { exact: true }).first()).toBeVisible();
    });

    await test.step("One direct bell entry and no team blast; two staff try to take the same duty", async () => {
      await signIn(page, "user-1 · blank");
      await signIn(other, "manager-1 · blank");
      expect((await bell(page)).unread).toBe(1);
      expect((await bell(other)).unread).toBe(0);
      const privateItems = (await queue(page, "todo")).items;
      expect(privateItems.map((item) => item.ref)).toContain("workrouting.quality/QC-DELIVERED");
      expect(privateItems.map((item) => item.ref)).not.toContain("workrouting.production/WO-SHARED");
      const [u, m] = await Promise.all([queue(page, "available"), queue(other, "available")]);
      expect(u.items.map((item) => item.ref)).toEqual(["workrouting.production/WO-SHARED"]);
      expect(m.items[0].task?.id).toBe(u.items[0].task?.id);
      const task = u.items[0].task!;
      const responses = await Promise.allSettled([
        submit(page, "work.inbox.take", "work.inboxstate", "user-1", { task: task.id, observed: task.changed.change }),
        submit(other, "work.inbox.take", "work.inboxstate", "manager-1", { task: task.id, observed: task.changed.change }),
      ]);
      expect(responses.filter((v) => v.status === "fulfilled")).toHaveLength(1);
      const worker = responses[0].status === "fulfilled" ? page : other;
      const loser = worker === page ? other : page;
      expect((await queue(loser, "available")).items).toEqual([]);
      expect((await queue(loser, "todo")).items.some((item) => item.ref === "workrouting.production/WO-SHARED")).toBe(false);
      expect((await queue(worker, "todo")).items.find((item) => item.ref === "workrouting.production/WO-SHARED")?.delivery).toBe("claimed");
      const before = await hostJSON<Api.RecordView>(worker, "/v1/records/workrouting.production/WO-SHARED");
      expect(before.values?.state).toBe("pending");
      await submit(worker, "workrouting.production.finish", "workrouting.production", "WO-SHARED", {});
      expect((await queue(worker, "todo")).items.some((item) => item.ref === "workrouting.production/WO-SHARED")).toBe(false);
    });

    await test.step("Restart preserves what was delivered; role configuration recovers blocked work", async () => {
      await restartHost("replay");
      expect((await bell(page)).unread).toBe(1);
      await submit(page, "work.inbox.triage", "work.inboxstate", "user-1", { markAllRead: true });
      expect((await bell(page)).unread).toBe(0);
      expect((await queue(page, "todo")).items.some((item) => item.ref === "workrouting.quality/QC-DELIVERED")).toBe(true);
      await signIn(other, "admin-1 · blank");
      await submit(other, "platform.member.grant", "platform.member", "user-1", { app: "workrouting", role: "hr" });
      await page.goto("/home/inbox/available");
      await expect(page.getByRole("heading", { name: "可领取" })).toBeVisible();
      await expect(page.getByRole("button", { name: "领取下一件" })).toBeEnabled();
      await page.getByRole("button", { name: "领取下一件" }).click();
      await expect(page).toHaveURL(/\/home\/inbox\/todo$/);
      expect((await queue(page, "todo")).items.find((item) => item.ref === "workrouting.boarding/HR-NO-ROLE")?.delivery).toBe("claimed");
      await submit(page, "workrouting.boarding.finish", "workrouting.boarding", "HR-NO-ROLE", {});
      const routed = (await queue(other, "routing")).items;
      expect(routed.some((item) => item.ref === "workrouting.boarding/HR-NO-ROLE")).toBe(false);
    });
  } finally {
    await other.close();
    rmSync(scratch, { recursive: true, force: true });
  }
});
