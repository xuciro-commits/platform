import { readFileSync } from "node:fs";
import { type Page, expect, test } from "@playwright/test";
import type { Api } from "../src/host";
import { input } from "./package-inputs";
import { createWorkspace, mailboxCode, screencast, serveCatalog, sha, startSecondHost, verifyByMailbox } from "./saas";
import { open, submit } from "./support";

const call = (page: Page, path: string, init: { method?: string; body?: unknown; tenant?: string } = {}) =>
  page.evaluate(async ({ path, init }) => {
    const session = JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string };
    const started = performance.now();
    const res = await fetch(path, {
      method: init.method ?? "GET",
      cache: "no-store",
      headers: { Authorization: `Bearer ${session.token}`, "Platform-Tenant": init.tenant ?? session.tenant, "Content-Type": "application/json" },
      body: init.body === undefined ? undefined : JSON.stringify(init.body),
    });
    const text = await res.text();
    return { status: res.status, text, ms: performance.now() - started };
  }, { path, init });

async function median(page: Page, tenant?: string) {
  await call(page, "/v1/me", { tenant });
  const samples: number[] = [];
  for (let i = 0; i < 9; i++) samples.push((await call(page, "/v1/me", { tenant })).ms);
  return samples.sort((a, b) => a - b)[4];
}

async function emailSession(page: Page, email: string, workspace?: { id: string; name: string }) {
  expect((await page.request.post("/v1/auth/email/code", { data: { email } })).ok()).toBe(true);
  const verified = await page.request.post("/v1/auth/email/verify", { data: { email, code: await mailboxCode(page, email) } });
  expect(verified.ok()).toBe(true);
  const { token } = (await verified.json()) as { token: string };
  if (workspace) {
    const created = await page.request.post("/v1/auth/workspaces", { headers: { authorization: `Bearer ${token}` }, data: workspace });
    expect(created.status()).toBe(201);
  }
  await page.goto("/");
  await page.evaluate(({ token, tenant }) => sessionStorage.setItem("platform:session", JSON.stringify({ token, tenant })), { token, tenant: workspace?.id ?? "" });
  await page.goto("/home/overview");
}

test("SaaS stage 5 gate: a stranger becomes a team, quotas ask before they refuse, the workspace moves hosts, and the operator isolates an abusive tenant", async ({ browser, page, baseURL }) => {
  test.setTimeout(600_000);
  const started = performance.now();
  const steps: { step: number; seconds: number }[] = [];
  const done = (step: number) => steps.push({ step, seconds: Number(((performance.now() - started) / 1000).toFixed(1)) });
  const stopRecording = await screencast(page, process.env.SAAS_GATE_VIDEO_OUT);
  const crm = input("crm");
  const catalog = await serveCatalog("Official packages", [
    { id: "crm", title: "CRM", kind: "application", stage: "preview", industries: ["general"], capabilities: ["sales"] },
    { id: "geo", title: "Places", kind: "master-data", stage: "preview", industries: ["general"], capabilities: ["operations"] },
    { id: "party", title: "Business partners", kind: "master-data", stage: "preview", industries: ["general"], capabilities: ["sales"] },
  ]);
  const colleagues = [await browser.newContext(), await browser.newContext()];
  const ops = await browser.newContext();
  const founderDownloads = await browser.newContext({ acceptDownloads: true });
  let hostB: Awaited<ReturnType<typeof startSecondHost>> | null = null;
  try {
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.goto(`/signup?library=${encodeURIComponent(catalog.url)}`);
    await verifyByMailbox(page, "founder@chenxing.test");
    await createWorkspace(page, "晨星科技", "chenxing", new RegExp(`^CRM · ${crm.version}`), sha(crm.bytes));
    await page.goto("/admin/members");
    await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
    const invite = page.getByRole("dialog", { name: "Invite colleague" });
    await invite.getByRole("textbox", { name: /^Customer account/ }).fill("colleague1@chenxing.test");
    await invite.getByRole("button", { name: "Invite", exact: true }).click();
    await expect(invite).toBeHidden({ timeout: 30_000 });
    await page.getByRole("button", { name: "Invite colleague", exact: true }).click();
    await invite.getByRole("radio", { name: "Invite link", exact: true }).click();
    await invite.getByRole("textbox", { name: /^Link note/ }).fill("Sales colleagues");
    await invite.getByRole("button", { name: "Create invite link", exact: true }).click();
    const link = await invite.getByRole("textbox", { name: "Invite link URL", exact: true }).inputValue();
    expect(link).toContain("/signup?invite=inv_");
    await invite.getByRole("button", { name: "Close", exact: true }).first().click();
    for (const [index, entry] of [["colleague1@chenxing.test", "/signup"], ["colleague2@chenxing.test", link]].entries()) {
      const colleague = await colleagues[index].newPage();
      await colleague.goto(entry[1]);
      await verifyByMailbox(colleague, entry[0]);
      await colleague.getByRole("button", { name: "Accept invitation to 晨星科技", exact: true }).click();
      await colleague.getByRole("link", { name: "CRM", exact: true }).first().click();
      await expect(colleague.getByRole("navigation", { name: "Primary navigation" }).getByRole("link", { name: "Deals", exact: true })).toBeVisible({ timeout: 30_000 });
    }
    expect((performance.now() - started) / 1000).toBeLessThan(600);
    done(1);

    const operator = await ops.newPage();
    await emailSession(operator, "operator@host.test", { id: "ops", name: "宿主运营" });
    const records = async () => (JSON.parse((await call(page, "/v1/monitoring/usage")).text) as Api.TenantUsage).metrics.find((metric) => metric.kind === "records")!.used;
    const assign = async (body: Record<string, unknown>) => {
      const assigned = await call(operator, "/v1/host/tenants/chenxing/quota", { method: "POST", body: { reason: "gate: trial limits", ...body } });
      expect(assigned.status, assigned.text).toBe(200);
    };
    const soft = (await records()) + 1;
    await assign({ plan: "starter", quota: { records: { soft, hard: soft * 10 } } });
    await submit(page, "crm.lead.create", "crm.lead", "gate-lead-1", { fullname: "林子航" }, 0);
    await assign({ plan: "starter", quota: { records: { soft: 1, hard: 2 } } });
    await open(page, "Admin", "Settings");
    await expect(page.getByRole("heading", { level: 2, name: "Usage & quotas", exact: true })).toBeVisible();
    await expect(page.getByRole("progressbar", { name: "Active records", exact: true })).toBeVisible();
    await page.goto("/home/inbox");
    await expect(page.getByText("Workspace record usage crossed the soft limit").first()).toBeVisible({ timeout: 30_000 });
    await page.goto("/crm/crm.lead");
    await page.getByRole("button", { name: "New", exact: true }).click();
    const form = page.getByRole("dialog");
    await form.getByRole("textbox", { name: "Full name" }).fill("超额线索");
    await form.getByRole("button", { name: "Create", exact: true }).click();
    await expect(form.getByText(/Workspace record quota reached/)).toBeVisible();
    await form.getByRole("button", { name: "Cancel", exact: true }).click();
    await assign({ plan: "team" });
    await submit(page, "crm.lead.create", "crm.lead", "gate-lead-2", { fullname: "周若溪" }, 0);
    expect((await call(page, "/v1/records/crm.lead/gate-lead-1")).status).toBe(200);
    done(2);

    const exporter = await founderDownloads.newPage();
    await exporter.goto("/");
    await exporter.evaluate((session) => sessionStorage.setItem("platform:session", session), await page.evaluate(() => sessionStorage.getItem("platform:session")!));
    await exporter.goto("/home/overview");
    await open(exporter, "Admin", "Settings");
    await exporter.getByRole("main").getByRole("button", { name: "Portability & lifecycle", exact: true }).click();
    const download = exporter.waitForEvent("download");
    await exporter.getByRole("button", { name: "Export workspace", exact: true }).click();
    const archive = readFileSync((await (await download).path())!);
    const leadsA = (await call(page, "/v1/records/crm.lead")).text;
    const historyA = (await call(page, "/v1/records/crm.lead/gate-lead-1")).text;

    hostB = await startSecondHost(baseURL!);
    const movedContext = await browser.newContext({ baseURL: hostB.baseURL });
    const moved = await movedContext.newPage();
    await moved.goto("/signup");
    await verifyByMailbox(moved, "founder@chenxing.test", async () => {
      await expect.poll(() => hostB!.letters.length).toBeGreaterThan(0);
      return hostB!.letters.at(-1)!.match(/\b(\d{6})\b/)![1];
    });
    await moved.getByRole("button", { name: "Import workspace", exact: true }).click();
    const importer = moved.getByRole("dialog", { name: "Import workspace" });
    await importer.locator('input[type="file"]').setInputFiles({ name: "chenxing.workspace.gz", mimeType: "application/gzip", buffer: archive });
    await importer.getByRole("button", { name: "Import workspace", exact: true }).click();
    await expect(moved.getByRole("link", { name: "CRM", exact: true }).first()).toBeVisible({ timeout: 30_000 });
    expect((await call(moved, "/v1/records/crm.lead")).text).toBe(leadsA);
    expect((await call(moved, "/v1/records/crm.lead/gate-lead-1")).text).toBe(historyA);
    await movedContext.close();

    await open(exporter, "Admin", "Settings");
    await exporter.getByRole("main").getByRole("button", { name: "Portability & lifecycle", exact: true }).click();
    await exporter.getByRole("button", { name: "Delete workspace", exact: true }).click();
    await exporter.getByRole("dialog").getByRole("button", { name: "Delete workspace", exact: true }).click();
    await expect(exporter.getByText("Deleted workspaces")).toBeVisible();
    expect((await call(page, "/v1/records/crm.lead/gate-lead-1")).status).toBe(503);
    await exporter.getByRole("button", { name: "Restore workspace", exact: true }).first().click();
    await expect(exporter.getByRole("navigation", { name: "Primary navigation" })).toBeVisible();
    expect((await call(page, "/v1/records/crm.lead/gate-lead-1")).text).toBe(historyA);
    done(3);

    const abuser = await (await browser.newContext()).newPage();
    await emailSession(abuser, "abuser@spam.test", { id: "spam", name: "Spam Co" });
    const before = await median(page);
    await open(operator, "Host", "Tenants");
    for (const tenant of ["chenxing", "spam", "ops"]) await expect(operator.getByRole("heading", { level: 3, name: tenant, exact: true })).toBeVisible();
    await operator.getByRole("button", { name: "Suspend spam", exact: true }).click();
    const suspend = operator.getByRole("dialog");
    await suspend.getByRole("textbox", { name: "Reason", exact: true }).fill("abuse: bulk spam signups");
    await suspend.getByRole("button", { name: "Suspend workspace", exact: true }).click();
    await expect(operator.getByRole("button", { name: "Resume spam", exact: true })).toBeVisible();
    const flood = Promise.all(Array.from({ length: 16 }, () => call(abuser, "/v1/me")));
    const during = await median(page);
    expect((await flood).every((answer) => answer.status === 503)).toBe(true);
    expect(during).toBeLessThanOrEqual(Math.max(before * 3 + 15, 35));
    await submit(page, "crm.lead.edit", "crm.lead", "gate-lead-1", { fullname: "林子航（已联系）" }, 1);
    await operator.getByRole("button", { name: "Alert rules chenxing", exact: true }).click();
    const rules = operator.getByRole("dialog");
    await rules.getByRole("textbox", { name: "Threshold for lane-hold", exact: true }).fill("0.1");
    await rules.getByRole("button", { name: "Save lane-hold", exact: true }).click();
    await rules.getByRole("button", { name: "Close", exact: true }).first().click();
    await expect(operator.getByText(/Tenant chenxing lane held [\d.]+ ms \(threshold 0\.1 ms\)/).first()).toBeVisible({ timeout: 30_000 });
    done(4);

    await operator.getByRole("button", { name: "Backup chenxing", exact: true }).click();
    await expect(operator.getByText(/Backup OK/).first()).toBeVisible();
    done(5);

    const elapsed = (performance.now() - started) / 1000;
    expect(elapsed).toBeLessThan(600);
    console.log("SAAS_GATE", JSON.stringify({ elapsedSec: Number(elapsed.toFixed(1)), steps, latencyMs: { before, during }, frames: await stopRecording() }));
  } finally {
    await stopRecording();
    catalog.close();
    await hostB?.stop();
    for (const context of [...colleagues, ops, founderDownloads]) await context.close();
  }
});
