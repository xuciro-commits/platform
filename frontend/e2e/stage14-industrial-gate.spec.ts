import { execFileSync, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { once } from "node:events";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "@playwright/test";
import type { Api } from "../src/host";
import { hostJSON } from "./package-release";
import { WASM_SOLVER_GO_SOURCE, buildFlagshipIndustrialReleases, unixJSON } from "./stage14-industrial-fixtures";
import { edit, property, signIn, submit } from "./support";

test("Stage 14 industrial gate: clean-room discrete manufacturing package delivers exact decimal BOM, sandboxed dispatch canvas, WASM finite-capacity solver, customer extension, and v1->v2 in-flight migration", async ({ page }) => {
  test.setTimeout(360_000);
  const gateStarted = performance.now();
  const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
  const serverDir = join(repoRoot, "capabilities/server");
  const ws = mkdtempSync(join(tmpdir(), "xirang-s14-gate-"));

  try {
    const env = { ...process.env, GOTOOLCHAIN: "auto" };
    const { v1, v2 } = buildFlagshipIndustrialReleases(ws, serverDir, env);

    const openReviewWizard = async (fileName: string, pkg: { bytes: Buffer; sha256: string }, version: string) => {
      await page.goto("/admin/marketplace");
      await page.getByRole("button", { name: "More actions", exact: true }).click();
      await page.getByRole("menuitem", { name: "Install from URL or file", exact: true }).click();
      const wizard = page.getByRole("dialog", { name: /Install from URL or file/ });
      await wizard.locator('input[type="file"]').setInputFiles({ name: fileName, mimeType: "application/json", buffer: pkg.bytes });
      await wizard.getByRole("textbox", { name: "Expected SHA-256", exact: true }).fill(pkg.sha256);
      await wizard.getByRole("button", { name: "Inspect package", exact: true }).click();
      await expect(wizard.getByText(`discrete-manufacturing · ${version}`, { exact: true })).toBeVisible({ timeout: 60_000 });
      const addBtn = wizard.getByRole("button", { name: /^(Add to library|Install dependencies and continue)$/ });
      await expect(addBtn).toBeEnabled({ timeout: 60_000 });
      await addBtn.click();
      await expect(wizard.getByRole("button", { name: "Continue", exact: true })).toBeEnabled({ timeout: 60_000 });
      return wizard;
    };

    await test.step("1. Install clean-room discrete-manufacturing@0.1.0 with SHA-256 verification and verify exact decimal BOM & scrap math", async () => {
      await signIn(page, "admin-1 · blank");
      const wiz = await openReviewWizard("discrete-manufacturing-0.1.0.json", v1, "0.1.0");
      await wiz.getByRole("button", { name: "Continue", exact: true }).click();
      const installBtn = wiz.getByRole("button", { name: "Install package", exact: true });
      await expect(installBtn).toBeEnabled({ timeout: 30_000 });
      await installBtn.click();
      await expect(wiz).toBeHidden({ timeout: 120_000 });
      const access = page.getByRole("dialog", { name: "Who can use it" });
      if (await access.isVisible().catch(() => false)) {
        await access.getByRole("button", { name: "Skip for now", exact: true }).click();
        await expect(access).toHaveCount(0);
      }

      await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "build", role: "builder" });
      await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "discretemfg", role: "planner" });
      await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "discretemfg", role: "supervisor" });
      await submit(page, "platform.member.grant", "platform.member", "user-1", { app: "discretemfg", role: "planner" });
      await submit(page, "platform.member.grant", "platform.member", "manager-1", { app: "discretemfg", role: "supervisor" });

      await submit(page, "discretemfg.workcenter.create", "discretemfg.workcenter", "WC-CNC-01", { title: "Five-Axis Machining Center 01", code: "WC-CNC-01", dailyhours: 16 });
      await submit(page, "discretemfg.workcenter.create", "discretemfg.workcenter", "WC-CNC-02", { title: "Five-Axis Machining Center 02", code: "WC-CNC-02", dailyhours: 16 });

      await submit(page, "discretemfg.bom.create", "discretemfg.bom", "BOM-SPINDLE-A", {
        title: "Precision Spindle Housing BOM",
        productcode: "FG-SPINDLE-A",
        componentcode: "MAT-TI64-BILLET",
        baseqty: 0.1,
        setupallowance: 0.2,
        scraprate: 0,
      });
      await submit(page, "discretemfg.bom.activate", "discretemfg.bom", "BOM-SPINDLE-A", {});
      const bomA = await hostJSON<Api.RecordView>(page, "/v1/records/discretemfg.bom/BOM-SPINDLE-A");
      expect(String((bomA.record as Record<string, unknown>).unitgrossqty)).toBe("0.3");

      await submit(page, "discretemfg.bom.create", "discretemfg.bom", "BOM-IMPELLER-B", {
        title: "Titanium Impeller BOM",
        productcode: "FG-IMPELLER-B",
        componentcode: "MAT-TI64-FORGING",
        baseqty: 3.1,
        setupallowance: 0.025,
        scraprate: 0.04,
      });
      await submit(page, "discretemfg.bom.activate", "discretemfg.bom", "BOM-IMPELLER-B", {});
      const bomB = await hostJSON<Api.RecordView>(page, "/v1/records/discretemfg.bom/BOM-IMPELLER-B");
      expect(String((bomB.record as Record<string, unknown>).unitgrossqty)).toBe("3.25");

      await submit(page, "discretemfg.workorder.create", "discretemfg.workorder", "WO-S14-01", {
        title: "Spindle Housing Lot 01",
        bom: "BOM-SPINDLE-A",
        workcenter: "WC-CNC-01",
        orderqty: 10,
        oldscrappct: 5,
        urgent: true,
        ordersource: "legacyfax",
        legacynote: "5-axis spindle roughing",
      });
      await submit(page, "discretemfg.workorder.create", "discretemfg.workorder", "WO-S14-02", {
        title: "Titanium Impeller Lot 02",
        bom: "BOM-IMPELLER-B",
        workcenter: "WC-CNC-01",
        orderqty: 8,
        oldscrappct: 10,
        urgent: false,
        ordersource: "direct",
        legacynote: "impeller finish pass",
      });
      await submit(page, "discretemfg.secretnote.create", "discretemfg.secretnote", "SEC-S14-01", {
        title: "Spindle Margin Floor",
        marginfloor: 0.285,
      });

      const wo1 = await hostJSON<Api.RecordView>(page, "/v1/records/discretemfg.workorder/WO-S14-01");
      const wo2 = await hostJSON<Api.RecordView>(page, "/v1/records/discretemfg.workorder/WO-S14-02");
      expect(String((wo1.record as Record<string, unknown>).bomunitqty)).toBe("0.3");
      expect(String((wo1.record as Record<string, unknown>).grossmaterialqty)).toBe("3.15");
      expect(String((wo2.record as Record<string, unknown>).bomunitqty)).toBe("3.25");
      expect(String((wo2.record as Record<string, unknown>).grossmaterialqty)).toBe("28.6");
    });

    await test.step("2. Verify digest-locked sandboxed Dispatch Canvas custom view, CSP/bridge isolation, authorized action, and stale-revision enrichment", async () => {
      await page.goto("/discretemfg/dispatch-board");
      const canvasFrame = page.frameLocator('iframe[sandbox="allow-scripts"][data-custom-surface="canvas"]');
      await expect(canvasFrame.locator("#s14-canvas-meta")).toContainText(
        "surface=canvas|origin=null|pkg=discrete-manufacturing|recordId=|count=2",
        { timeout: 30_000 },
      );
      await expect(canvasFrame.locator('[data-wo-id="WO-S14-01"]')).toContainText("gross=3.15");
      await expect(canvasFrame.locator('[data-wo-id="WO-S14-02"]')).toContainText("gross=28.6");

      await canvasFrame.locator("#btn-s14-probe").click();
      await expect(canvasFrame.locator("#s14-canvas-status")).toHaveText(
        "parent=blocked|net=blocked|act=UNDECLARED_ACTION|secret=POLICY_DENIED|centers=2",
        { timeout: 15_000 },
      );

      await canvasFrame.locator("#btn-s14-schedule-wo1").click();
      await expect(canvasFrame.locator("#s14-canvas-status")).toHaveText("dispatched:accepted", { timeout: 15_000 });

      await canvasFrame.locator("#btn-s14-stale-wo2").click();
      await expect(canvasFrame.locator("#s14-canvas-status")).toHaveText("stale=STALE_REVISION:rev=1", { timeout: 15_000 });

      await page.goto("/discretemfg/discretemfg.workorder/WO-S14-01");
      await expect(page.getByRole("heading", { level: 1, name: "Spindle Housing Lot 01", exact: true })).toBeVisible();
      await page.getByRole("navigation", { name: "Tabs" }).getByRole("link", { name: "Dispatch Canvas", exact: true }).click();
      const recordFrame = page.frameLocator('iframe[sandbox="allow-scripts"][data-custom-surface="record"]');
      await expect(recordFrame.locator("#s14-canvas-meta")).toContainText("surface=record|origin=null|pkg=discrete-manufacturing|recordId=WO-S14-01|count=1", { timeout: 30_000 });
    });

    await test.step("3. Run WASIp1 finite-capacity solver inside isolated wazero wasm-worker and commit batch proposal via Inbox review", async () => {
      const wasmSrcDir = join(ws, "wasm-solver");
      mkdirSync(wasmSrcDir, { recursive: true });
      writeFileSync(join(wasmSrcDir, "go.mod"), "module xirang/s14solver\n\ngo 1.24\n", "utf8");
      writeFileSync(join(wasmSrcDir, "main.go"), WASM_SOLVER_GO_SOURCE, "utf8");
      const wasmPath = join(wasmSrcDir, "solver.wasm");
      execFileSync("go", ["build", "-trimpath", "-ldflags=-s -w", "-o", wasmPath, "."], {
        cwd: wasmSrcDir,
        env: { ...env, CGO_ENABLED: "0", GOOS: "wasip1", GOARCH: "wasm" },
        stdio: "pipe",
      });
      const wasmBytes = readFileSync(wasmPath);
      const wasmDigest = createHash("sha256").update(wasmBytes).digest("hex");

      const workerBin = join(ws, "wasm-worker");
      execFileSync("go", ["build", "-o", workerBin, "./cmd/wasm-worker"], { cwd: serverDir, env, stdio: "pipe" });
      const sockPath = join(tmpdir(), `s14w-${Date.now().toString(36)}.sock`);
      const workerProc = spawn(workerBin, ["-socket", sockPath, "-concurrency", "2"], { cwd: serverDir, env, stdio: "pipe" });
      try {
        const deadline = Date.now() + 15_000;
        while (Date.now() < deadline) {
          if (existsSync(sockPath)) {
            const health = await unixJSON<string>(sockPath, "GET", "/healthz").catch(() => null);
            if (health?.status === 200) break;
          }
          await new Promise((r) => setTimeout(r, 100));
        }

        const solverInput = {
          baseDate: "2026-12-01",
          centers: [
            { id: "WC-CNC-01", dailyHoursMilli: 16000 },
            { id: "WC-CNC-02", dailyHoursMilli: 16000 },
          ],
          orders: [
            { id: "WO-S14-01", revision: 2, hoursMilli: 12500, urgent: true },
            { id: "WO-S14-02", revision: 1, hoursMilli: 11000, urgent: false },
          ],
        };

        const tampered = await unixJSON<{ error?: string }>(sockPath, "POST", "/execute", {
          abi: "platform-wasip1-json/v1",
          module: wasmBytes.toString("base64"),
          digest: "0".repeat(64),
          input: solverInput,
          limits: { timeoutMillis: 3000, memoryPages: 256, maxInputBytes: 65536, maxOutputBytes: 16384 },
        });
        expect(tampered.data.error).toContain("invalid worker module");

        const solved = await unixJSON<{
          output?: { assignedCount: number; maxLoadMilli: number; proposal: { kind: string; edits: Array<{ id: string }> } };
          error?: string;
        }>(sockPath, "POST", "/execute", {
          abi: "platform-wasip1-json/v1",
          module: wasmBytes.toString("base64"),
          digest: wasmDigest,
          input: solverInput,
          limits: { timeoutMillis: 3000, memoryPages: 256, maxInputBytes: 65536, maxOutputBytes: 16384 },
        });
        expect(solved.data.error ?? "").toBe("");
        const decoded = solved.data.output!;
        expect(decoded.assignedCount).toBe(2);
        expect(decoded.maxLoadMilli).toBe(12500);
        expect(decoded.proposal.kind).toBe("edit-proposal/v1");
        expect(decoded.proposal.edits.map((e) => e.id)).toEqual(["WO-S14-01", "WO-S14-02"]);
      } finally {
        if (workerProc.exitCode === null) {
          const stopped = once(workerProc, "exit");
          workerProc.kill("SIGTERM");
          await Promise.race([stopped, new Promise((r) => setTimeout(r, 3000))]);
        }
        rmSync(sockPath, { force: true });
      }

      const inv1 = await hostJSON<Api.CapabilityResult>(page, "/v1/capabilities/invoke", {
        ref: { app: "build", kind: "compute", name: "capacitatedsolver" },
        key: "s14-solve-conflict",
        inputs: { scenario: "shift-balance-r2", wo1rev: 2 },
      });
      await expect.poll(async () => {
        const inbox = await hostJSON<Api.InboxListPage>(page, "/v1/inbox/items?tab=todo&limit=20");
        return inbox.items.some((item) => item.task?.ref === `read:proposal:compute:${inv1.call}` && item.task?.state === "open");
      }, { timeout: 20_000 }).toBe(true);

      await submit(page, "discretemfg.workorder.edit", "discretemfg.workorder", "WO-S14-01", { legacynote: "5-axis spindle roughing + CMM check" });

      await page.goto("/home/inbox/todo");
      const conflictRow = page.getByRole("row", { name: /Review batch proposal: Finite-Capacity Schedule Solver/ }).first();
      await expect(conflictRow).toBeVisible();
      await conflictRow.click();
      const pane1 = page.getByRole("complementary", { name: "Item" });
      await expect(pane1.getByText("Revision conflict detected")).toBeVisible();
      await expect(pane1.getByText("rev 2 → 3")).toBeVisible();
      await pane1.getByRole("button", { name: "Reject proposal", exact: true }).click();
      await expect(page.getByText("Batch proposal rejected.").first()).toBeVisible();

      const inv2 = await hostJSON<Api.CapabilityResult>(page, "/v1/capabilities/invoke", {
        ref: { app: "build", kind: "compute", name: "capacitatedsolver" },
        key: "s14-solve-apply",
        inputs: { scenario: "shift-balance-r3", wo1rev: 3 },
      });
      await expect.poll(async () => {
        const inbox = await hostJSON<Api.InboxListPage>(page, "/v1/inbox/items?tab=todo&limit=20");
        return inbox.items.some((item) => item.task?.ref === `read:proposal:compute:${inv2.call}` && item.task?.state === "open");
      }, { timeout: 20_000 }).toBe(true);

      await page.goto("/home/inbox/todo");
      const applyRow = page.getByRole("row", { name: /Review batch proposal: Finite-Capacity Schedule Solver/ }).first();
      await expect(applyRow).toBeVisible();
      await applyRow.click();
      const pane2 = page.getByRole("complementary", { name: "Item" });
      await expect(pane2.getByText("2 actions")).toBeVisible();
      await expect(pane2.getByText("Revision conflict detected")).toHaveCount(0);
      await pane2.getByRole("button", { name: "Approve and apply", exact: true }).click();
      await expect(page.getByText("Batch proposal applied.").first()).toBeVisible();

      const wo2After = await hostJSON<Api.RecordView>(page, "/v1/records/discretemfg.workorder/WO-S14-02");
      expect(wo2After.values).toMatchObject({ state: "scheduled", workcenter: "WC-CNC-02", scheduleddate: "2026-12-21" });
    });

    await test.step("4. Customize installed package via customer Studio Extension (extends discretemfg.workorder) and populate customer fixture data", async () => {
      await page.goto("/ontology/modules");
      await page.getByRole("button", { name: "New", exact: true }).click();
      const projectDialog = page.getByRole("dialog", { name: "New project", exact: true });
      await projectDialog.getByRole("radio", { name: "Extension", exact: true }).click();
      await projectDialog.getByRole("combobox", { name: /^Target application/ }).click();
      await page.getByRole("option", { name: "Discrete Manufacturing", exact: true }).click();
      await projectDialog.getByRole("textbox", { name: /^API name/ }).fill("jinggongext");
      await projectDialog.getByRole("textbox", { name: /^Name/ }).fill("Jinggong Shopfloor Extension");
      await projectDialog.getByRole("button", { name: "Create", exact: true }).click();
      await expect(page.getByRole("heading", { level: 1, name: "Jinggong Shopfloor Extension", exact: true })).toBeVisible();

      await page.getByRole("button", { name: "Extend an object", exact: true }).click();
      const extendDialog = page.getByRole("dialog", { name: "Extend an object", exact: true });
      await extendDialog.getByRole("combobox", { name: /^Extends/ }).click();
      await page.getByRole("option", { name: "Work Center · discretemfg.workcenter", exact: true }).click();
      await extendDialog.getByRole("textbox", { name: /^API name/ }).fill("fixturecard");
      await extendDialog.getByRole("textbox", { name: /^Name/ }).fill("Fixture Card");
      await extendDialog.getByRole("button", { name: "Create", exact: true }).click();
      await expect(page.getByRole("heading", { level: 1, name: "Fixture Card", exact: true })).toBeVisible();

      const fieldDialog = page.getByRole("dialog");
      for (const [fname, flabel] of [["fixturecode", "Fixture Code"], ["calibrationcert", "Calibration Cert"]] as const) {
        await page.getByRole("button", { name: "Add field", exact: true }).click();
        await fieldDialog.getByRole("textbox", { name: /^Name/ }).fill(fname);
        await fieldDialog.getByRole("textbox", { name: /^Label/ }).fill(flabel);
        await fieldDialog.getByRole("combobox", { name: /^Type/ }).click();
        await page.getByRole("option", { name: "text", exact: true }).click();
        await fieldDialog.getByRole("button", { name: "Save", exact: true }).click();
        await expect(fieldDialog).toBeHidden();
      }

      await page.getByRole("button", { name: "Publish", exact: true }).click();
      const publishDialog = page.getByRole("dialog", { name: /Publish/ });
      await expect(publishDialog.getByRole("button", { name: "Publish", exact: true })).toBeEnabled({ timeout: 30_000 });
      await publishDialog.getByRole("button", { name: "Publish", exact: true }).click();
      await expect(publishDialog).toBeHidden();

      await page.goto("/discretemfg/discretemfg.workcenter/WC-CNC-01");
      await edit(page, "Fixture Code");
      const fixInput = page.getByRole("textbox", { name: "Fixture Code", exact: true });
      await fixInput.fill("FIX-5AX-88");
      await fixInput.press("Enter");
      await expect(property(page, "Fixture Code")).toContainText("FIX-5AX-88");

      await edit(page, "Calibration Cert");
      const certInput = page.getByRole("textbox", { name: "Calibration Cert", exact: true });
      await certInput.fill("CAL-JG-202612");
      await certInput.press("Enter");
      await expect(property(page, "Calibration Cert")).toContainText("CAL-JG-202612");
    });

    await test.step("5. Upgrade v0.1.0 -> v0.2.0 carrying queued orders, in-flight approval, and customer extension fields", async () => {
      await submit(page, "discretemfg.workorder.create", "discretemfg.workorder", "WO-S14-04", {
        title: "Rush Fax Spindle Lot 04",
        bom: "BOM-SPINDLE-A",
        workcenter: "WC-CNC-02",
        orderqty: 4,
        oldscrappct: 5,
        urgent: true,
        ordersource: "legacyfax",
        legacynote: "rush fax spindle",
      });
      await submit(page, "discretemfg.workorder.queue", "discretemfg.workorder", "WO-S14-04", {});

      await signIn(page, "user-1 · blank");
      await submit(page, "discretemfg.workorder.create", "discretemfg.workorder", "WO-S14-03", {
        title: "Turbine Housing Lot 03",
        bom: "BOM-SPINDLE-A",
        workcenter: "WC-CNC-01",
        orderqty: 6,
        oldscrappct: 12,
        urgent: false,
        ordersource: "partner",
        legacynote: "turbine housing lot",
      });
      await submit(page, "discretemfg.workorder.legacyrelease", "discretemfg.workorder", "WO-S14-03", {});

      await signIn(page, "admin-1 · blank");
      const upgWiz = await openReviewWizard("discrete-manufacturing-0.2.0.json", v2, "0.2.0");
      await expect(upgWiz.getByRole("heading", { name: "Business migration plan", exact: true })).toBeVisible();
      await expect(upgWiz).toContainText("0.1.0 → 0.2.0");
      await expect(upgWiz).toContainText("State: queued → scheduled");
      await expect(upgWiz).toContainText("State: pendingrelease → awaitingdispatch");
      await expect(upgWiz).toContainText("ordersource: legacyfax → edi");
      await expect(upgWiz).toContainText("approval · discretemfg.workorder.legacyrelease → discretemfg.workorder.dispatch");
      await expect(upgWiz).toContainText("rebind · 1");

      await upgWiz.getByRole("button", { name: "Continue", exact: true }).click();
      const upgradeBtn = upgWiz.getByRole("button", { name: "Upgrade package", exact: true });
      await expect(upgradeBtn).toBeEnabled({ timeout: 30_000 });
      await upgradeBtn.click();
      await expect(upgWiz).toBeHidden({ timeout: 120_000 });

      await page.goto("/discretemfg/discretemfg.workorder/WO-S14-04");
      await expect(page.getByRole("heading", { level: 1, name: "Rush Fax Spindle Lot 04", exact: true })).toBeVisible();
      await expect(page.getByText("Scheduled", { exact: true }).first()).toBeVisible();
      await expect(property(page, "Routing Note")).toContainText("rush fax spindle");
      await expect(property(page, "Scrap Rate")).toContainText("0.05");
      await expect(property(page, "Priority Tier")).toContainText("Expedite");
      await expect(property(page, "Order Source")).toContainText("EDI");
      await expect(property(page, "Gross Material Qty")).toContainText("1.26");

      await page.goto("/discretemfg/discretemfg.workcenter/WC-CNC-01");
      await expect(property(page, "Fixture Code")).toContainText("FIX-5AX-88");
      await expect(property(page, "Calibration Cert")).toContainText("CAL-JG-202612");

      await page.goto("/discretemfg/discretemfg.workorder/WO-S14-01");
      await expect(property(page, "Routing Note")).toContainText("5-axis spindle roughing + CMM check");

      await signIn(page, "manager-1 · blank");
      const approvalID = await page.evaluate(async () => {
        const session = JSON.parse(sessionStorage.getItem("platform:session")!);
        const res = await fetch("/v1/records/work.approval?limit=10", {
          headers: { Authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant },
        });
        const body = (await res.json()) as { records?: Array<{ id: string; action?: string; state?: string }> };
        const hit = (body.records ?? []).find((r) => r.state === "pending" && r.action === "discretemfg.workorder.dispatch");
        if (!hit) throw new Error("missing rebound pending approval: " + JSON.stringify(body));
        return hit.id;
      });
      await submit(page, "work.approval.approve", "work.approval", approvalID, { note: "Approved under v0.2.0 dispatch governance" });

      await page.goto("/discretemfg/discretemfg.workorder/WO-S14-03");
      await expect(page.getByRole("heading", { level: 1, name: "Turbine Housing Lot 03", exact: true })).toBeVisible();
      await expect(property(page, "Scrap Rate")).toContainText("0.12");
      await expect(property(page, "Priority Tier")).toContainText("Standard");
      await expect(page.getByText("Scheduled", { exact: true }).first()).toBeVisible();

      await signIn(page, "admin-1 · blank");
      await page.goto("/discretemfg/dispatch-board");
      const v2Canvas = page.frameLocator('iframe[sandbox="allow-scripts"][data-custom-surface="canvas"]');
      await expect(v2Canvas.locator("#s14-canvas-meta")).toContainText("surface=canvas|origin=null|pkg=discrete-manufacturing|recordId=|count=4", { timeout: 30_000 });
    });

    const elapsedSec = Number(((performance.now() - gateStarted) / 1000).toFixed(2));
    expect(elapsedSec).toBeLessThan(600);
  } finally {
    rmSync(ws, { recursive: true, force: true });
  }
});
