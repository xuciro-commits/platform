import { expect, test } from "@playwright/test";
import type { Api } from "../src/host";
import { hostJSON } from "./package-release";
import { createBlankWorkspace, verifyByMailbox } from "./saas";
import { submit } from "./support";

test("Stage 13: empty host spatial twin PlanView enforces single-zone contention, honest reservation vs presence, boundary uncertainty & gap manual verification, and bi-temporal tracker rebinding without cancelled resurrection", async ({ page }, testInfo) => {
  test.setTimeout(120_000);
  const started = performance.now();
  const workspace = "stage13";
  const project = "s13";

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/signup");
  await verifyByMailbox(page, "founder@stage13.test");
  await createBlankWorkspace(page, "空间孪生验收", workspace);

  const actor = await hostJSON<{ tenantId: string; principalId: string }>(page, "/v1/me");
  expect(actor.tenantId).toBe(workspace);

  await submit(page, "platform.member.grant", "platform.member", actor.principalId, { app: "build", role: "builder" });
  await submit(page, "platform.member.grant", "platform.member", actor.principalId, { app: "build", role: "integrator" });
  await submit(page, "build.app.create", "build.app", project, { name: project, title: "Spatial Twin" }, 0);

  const zoneType = `${project}.zone`;
  const visitType = `${project}.visit`;
  const bindingType = `${project}.binding`;
  const schematicType = `${project}.slotitem`;

  await submit(page, "build.object.create", "build.object", "S13-ZONE", {
    project,
    name: "zone",
    title: "Zone",
    plural: "Zones",
    display: "title",
    fields: [
      { name: "title", title: "Title", type: "text", required: true, search: true },
      { name: "frame", title: "Frame", type: "text", required: true },
      { name: "minx", title: "Min X", type: "decimal", required: true },
      { name: "miny", title: "Min Y", type: "decimal", required: true },
      { name: "maxx", title: "Max X", type: "decimal", required: true },
      { name: "maxy", title: "Max Y", type: "decimal", required: true },
    ],
  });
  await submit(page, "build.object.publish", "build.object", "S13-ZONE", {});

  await submit(page, `${zoneType}.create`, zoneType, "Z-01", {
    title: "Zone Alpha",
    frame: "floor-1",
    minx: 0,
    miny: 0,
    maxx: 10,
    maxy: 10,
  });
  await submit(page, `${zoneType}.create`, zoneType, "Z-02", {
    title: "Zone Bravo",
    frame: "floor-1",
    minx: 14,
    miny: 0,
    maxx: 24,
    maxy: 10,
  });
  await submit(page, `${zoneType}.create`, zoneType, "Z-03", {
    title: "Zone Gamma",
    frame: "floor-1",
    minx: 0,
    miny: 14,
    maxx: 10,
    maxy: 24,
  });

  await submit(page, "build.object.create", "build.object", "S13-VISIT", {
    project,
    name: "visit",
    title: "Spatial Assignment",
    plural: "Spatial Assignments",
    display: "title",
    view: {
      version: 1,
      layout: "plan",
      plan: {
        zoneField: "zone",
        frame: "floor-1",
      },
    },
    states: [
      { name: "scheduled", title: "Scheduled", tone: "info" },
      { name: "assigned", title: "Assigned", tone: "warning" },
      { name: "arrived", title: "Arrived", tone: "success" },
      { name: "cancelled", title: "Cancelled", tone: "neutral" },
    ],
    fields: [
      { name: "title", title: "Title", type: "text", required: true, search: true },
      { name: "zone", title: "Zone", type: "reference", ref: zoneType },
      { name: "activezone", title: "Active zone lock", type: "reference", ref: zoneType },
      { name: "reason", title: "Verification reason", type: "text" },
    ],
    constraints: [
      {
        name: "active_zone_exclusive",
        kind: "unique",
        fields: ["activezone"],
        message: "Zone already holds an active assignment",
      },
    ],
  });

  await submit(page, "build.actiontype.create", "build.actiontype", "S13-ACT-ASSIGN", {
    project,
    name: `${visitType}.assignzone`,
    object: visitType,
    definition: {
      name: "assignzone",
      title: "Assign zone",
      from: ["scheduled"],
      inputs: [{ name: "zone", title: "Zone", type: "reference", ref: zoneType, required: true }],
      transaction: {
        subject: visitType,
        steps: [{
          name: "lock",
          kind: "update",
          target: { type: visitType, id: "$subject" },
          changes: [
            { field: "state", from: "=assigned" },
            { field: "zone", from: "zone" },
            { field: "activezone", from: "zone" },
          ],
        }],
      },
    },
  });
  await submit(page, "build.actiontype.publish", "build.actiontype", "S13-ACT-ASSIGN", {});

  await submit(page, "build.actiontype.create", "build.actiontype", "S13-ACT-AUTO", {
    project,
    name: `${visitType}.autoarrive`,
    object: visitType,
    definition: {
      name: "autoarrive",
      title: "Confirm arrival automatically",
      from: ["assigned"],
      inputs: [],
      transaction: {
        subject: visitType,
        steps: [{
          name: "confirm",
          kind: "update",
          target: { type: visitType, id: "$subject" },
          changes: [{ field: "state", from: "=arrived" }],
        }],
      },
    },
  });
  await submit(page, "build.actiontype.publish", "build.actiontype", "S13-ACT-AUTO", {});

  await submit(page, "build.actiontype.create", "build.actiontype", "S13-ACT-MANUAL", {
    project,
    name: `${visitType}.manualverify`,
    object: visitType,
    definition: {
      name: "manualverify",
      title: "Manual verify arrival",
      from: ["assigned"],
      inputs: [{ name: "reason", title: "Verification reason", type: "text", required: true }],
      transaction: {
        subject: visitType,
        steps: [{
          name: "verify",
          kind: "update",
          target: { type: visitType, id: "$subject" },
          changes: [
            { field: "state", from: "=arrived" },
            { field: "reason", from: "reason" },
          ],
        }],
      },
    },
  });
  await submit(page, "build.actiontype.publish", "build.actiontype", "S13-ACT-MANUAL", {});

  await submit(page, "build.actiontype.create", "build.actiontype", "S13-ACT-CANCEL", {
    project,
    name: `${visitType}.cancelvisit`,
    object: visitType,
    definition: {
      name: "cancelvisit",
      title: "Cancel assignment",
      from: ["scheduled", "assigned"],
      inputs: [],
      transaction: {
        subject: visitType,
        steps: [{
          name: "cancel",
          kind: "update",
          target: { type: visitType, id: "$subject" },
          changes: [
            { field: "state", from: "=cancelled" },
            { field: "activezone", from: "=" },
          ],
        }],
      },
    },
  });
  await submit(page, "build.actiontype.publish", "build.actiontype", "S13-ACT-CANCEL", {});
  await submit(page, "build.object.edit", "build.object", "S13-VISIT", {
    actionTypes: [
      { ref: { app: "build", kind: "action", name: `${visitType}.assignzone` } },
      { ref: { app: "build", kind: "action", name: `${visitType}.autoarrive` } },
      { ref: { app: "build", kind: "action", name: `${visitType}.manualverify` } },
      { ref: { app: "build", kind: "action", name: `${visitType}.cancelvisit` } },
    ],
  });
  await submit(page, "build.object.publish", "build.object", "S13-VISIT", {});

  await submit(page, "build.object.create", "build.object", "S13-BINDING", {
    project,
    name: "binding",
    title: "Device Binding",
    plural: "Device Bindings",
    display: "device",
    fields: [
      { name: "subject", title: "Subject", type: "reference", ref: visitType, required: true },
      { name: "device", title: "Device", type: "text", required: true, search: true },
      { name: "validfrom", title: "Valid from", type: "datetime", required: true },
      { name: "validuntil", title: "Valid until", type: "datetime" },
    ],
  });
  await submit(page, "build.object.publish", "build.object", "S13-BINDING", {});

  await submit(page, "build.connection.create", "build.connection", "CONN-RING", {
    project,
    name: "internalring",
    title: "Internal Telemetry Ring",
    kind: "http",
    address: "https://telemetry.platform.internal",
  });
  await submit(page, "build.connection.check", "build.connection", "CONN-RING", {});

  await submit(page, "build.observation.create", "build.observation", "OBS-ZONEPOSE", {
    project,
    name: "zonepose",
    title: "Floorplan pose containment",
    connection: "CONN-RING",
    object: visitType,
    subjectBinding: {
      object: { app: "build", kind: "object", name: bindingType },
      subjectField: "subject",
      deviceField: "device",
      validFromField: "validfrom",
      validUntilField: "validuntil",
    },
    signal: "pose",
    unit: "m",
    path: "/internal/pose",
    windowSeconds: 60,
    expectedRetentionSeconds: 86400,
    expectedGranularitySeconds: 5,
    roles: ["*"],
    intervals: {
      valueKind: "pose",
      fence: { frame: "floor-1", minX: 0, minY: 0, maxX: 10, maxY: 24 },
      when: {
        op: "=",
        kind: "boolean",
        args: [
          { op: "", kind: "boolean", ref: "sample.inside" },
          { op: "", kind: "boolean", lit: { value: true } },
        ],
      },
      maxGapSeconds: 35,
      latePolicy: "correct",
      latenessSeconds: 60,
      maxIntervals: 32,
    },
    decision: {
      mode: "intervals",
      when: {
        op: ">",
        kind: "boolean",
        args: [
          { op: "", kind: "integer", ref: "intervals.count" },
          { op: "", kind: "integer", lit: { value: 0 } },
        ],
      },
      action: { app: "build", kind: "action", name: `${visitType}.autoarrive` },
      inputs: {},
    },
  });
  await submit(page, "build.observation.publish", "build.observation", "OBS-ZONEPOSE", {});

  await submit(page, "build.object.create", "build.object", "S13-SCHEMATIC", {
    project,
    name: "slotitem",
    title: "Schematic Item",
    plural: "Schematic Items",
    display: "title",
    view: {
      version: 1,
      layout: "plan",
      plan: { zoneField: "area" },
    },
    fields: [
      { name: "title", title: "Title", type: "text", required: true, search: true },
      { name: "area", title: "Area", type: "text", required: true },
    ],
  });
  await submit(page, "build.object.publish", "build.object", "S13-SCHEMATIC", {});
  await submit(page, `${schematicType}.create`, schematicType, "SCH-1", { title: "Grid Subject One", area: "Sector-A" });

  await submit(page, "build.app.edit", "build.app", project, {
    pages: [visitType, zoneType, schematicType],
    groups: [{ id: "ops", title: "Spatial Operations", pages: [visitType, zoneType, schematicType] }],
  });
  await submit(page, "build.app.publish", "build.app", project, {});

  const ingestSamples = async (samples: Api.ObservationSampleInput[]) => {
    const ans = await hostJSON<Api.ObservationIngestAnswer>(page, "/v1/observations/build/zonepose/samples", { samples });
    expect(ans.accepted).toBe(samples.length);
  };

  let winnerId = "VIS-1";
  let winnerTitle = "Subject Alpha";
  let loserId = "VIS-2";
  let loserTitle = "Subject Bravo";

  await test.step("Group 1: concurrent zone assignment contention rejects double-occupancy atomically", async () => {
    await submit(page, `${visitType}.create`, visitType, "VIS-1", { title: "Subject Alpha" });
    await submit(page, `${visitType}.create`, visitType, "VIS-2", { title: "Subject Bravo" });

    const outcomes = await Promise.allSettled([
      submit(page, `${visitType}.assignzone`, visitType, "VIS-1", { zone: "Z-01" }),
      submit(page, `${visitType}.assignzone`, visitType, "VIS-2", { zone: "Z-01" }),
    ]);
    const succeeded = outcomes.filter((o) => o.status === "fulfilled");
    const failed = outcomes.filter((o): o is PromiseRejectedResult => o.status === "rejected");
    expect(succeeded).toHaveLength(1);
    expect(failed).toHaveLength(1);
    expect(String(failed[0].reason)).toMatch(/Zone already holds an active assignment|unique/i);

    if (outcomes[1].status === "fulfilled") {
      winnerId = "VIS-2";
      winnerTitle = "Subject Bravo";
      loserId = "VIS-1";
      loserTitle = "Subject Alpha";
    }
  });

  await test.step("Group 2: assigned no-show stays Reserved (never Confirmed) and misplaced telemetry flags Zone discrepancy", async () => {
    await page.goto(`/${project}/${visitType}`);
    await expect(page.getByRole("heading", { level: 1, name: "Spatial Assignments", exact: true })).toBeVisible();

    const floorplan = page.getByRole("region", { name: "Spatial floorplan" });
    const inspector = page.getByRole("complementary", { name: "Spatial subjects" });
    const zoneAlpha = floorplan.getByRole("group", { name: "Zone Zone Alpha" });

    await expect(zoneAlpha.getByText("Reserved · Awaiting arrival")).toBeVisible();
    await expect(zoneAlpha.getByText(`${winnerTitle} · Awaiting arrival`)).toBeVisible();
    await expect(zoneAlpha.getByText("Confirmed presence")).toHaveCount(0);

    const bindStart = new Date(Date.now() - 180_000).toISOString();
    await submit(page, `${bindingType}.create`, bindingType, "BIND-WIN", {
      subject: winnerId,
      device: "TAG-01",
      validfrom: bindStart,
    });

    await expect(page.getByText("Live stream")).toBeVisible({ timeout: 10_000 });

    // Event time must increase. A late packet cannot advance the 35-second gap clock.
    const misplacedAt = new Date(Date.now() - 31_000).toISOString();
    await ingestSamples([
      {
        device: "TAG-01",
        at: misplacedAt,
        receivedAt: misplacedAt,
        value: { frame: "floor-1", x: 19.0, y: 5.0, accuracy: 0.5 },
      },
    ]);

    await expect(inspector.getByText("Zone discrepancy")).toBeVisible({ timeout: 10_000 });
    await expect(inspector.getByText("Observed in: Zone Bravo")).toBeVisible();
  });

  await test.step("Group 3: boundary-straddling accuracy circle & telemetry gap block auto-decision and require reason-backed manual verification", async () => {
    const inspector = page.getByRole("complementary", { name: "Spatial subjects" });

    const agedSampleIso = new Date(Date.now() - 29_000).toISOString();
    await ingestSamples([
      {
        device: "TAG-01",
        at: agedSampleIso,
        receivedAt: new Date().toISOString(),
        value: { frame: "floor-1", x: 9.6, y: 5.0, accuracy: 1.0 },
      },
    ]);

    await expect(inspector.getByText("Boundary uncertain")).toBeVisible({ timeout: 10_000 });
    await expect(inspector.getByText("Automated confirmation is blocked until telemetry is unambiguous.")).toBeVisible();

    await inspector.getByRole("button", { name: "Auto-evaluate" }).first().click();
    await expect(page.getByText("Verification blocked")).toBeVisible();

    const stillAssigned = await hostJSON<Api.RecordView>(page, `/v1/records/${visitType}/${winnerId}`);
    expect(stillAssigned.values).toMatchObject({ state: "assigned" });

    await expect(inspector.getByText("Telemetry gap")).toBeVisible({ timeout: 10_000 });

    await inspector.getByRole("button", { name: "Manual verify" }).first().click();
    const verifyDialog = page.getByRole("dialog");
    await expect(verifyDialog).toBeVisible();
    const confirmBtn = verifyDialog.getByRole("button", { name: "Confirm manual verification", exact: true });
    await expect(confirmBtn).toBeDisabled();

    await verifyDialog.getByRole("textbox", { name: /Verification reason/ }).fill("Line-of-sight physical verification at Zone Alpha");
    await expect(confirmBtn).toBeEnabled();
    await confirmBtn.click();
    await expect(verifyDialog).toBeHidden();

    await expect(inspector.getByText("Confirmed presence").first()).toBeVisible();
    await expect(inspector.getByText("Verified reason: Line-of-sight physical verification at Zone Alpha")).toBeVisible();

    const verifiedRec = await hostJSON<Api.RecordView>(page, `/v1/records/${visitType}/${winnerId}`);
    expect(verifiedRec.values).toMatchObject({
      state: "arrived",
      reason: "Line-of-sight physical verification at Zone Alpha",
    });
  });

  await test.step("Group 4: tracker rebinding, cancelled late-packet immunity, Known then vs Full evidence bi-temporal replay, schematic fallback & zh-CN UI", async () => {
    const cutoffMs = Date.now() - 120_000;
    const isoAt = (offsetSec: number) => new Date(cutoffMs + offsetSec * 1000).toISOString().replace(/\.\d{3}Z$/, "Z");
    const cutoffIso = isoAt(0);

    await submit(page, `${visitType}.assignzone`, visitType, loserId, { zone: "Z-02" });
    await submit(page, `${bindingType}.create`, bindingType, "BIND-CANCEL-OLD", {
      subject: loserId,
      device: "TAG-02",
      validfrom: isoAt(-60),
      validuntil: isoAt(-20),
    });
    await submit(page, `${visitType}.cancelvisit`, visitType, loserId, {});

    await submit(page, `${visitType}.create`, visitType, "VIS-REPLAY", { title: "Subject Replay" });
    await submit(page, `${visitType}.assignzone`, visitType, "VIS-REPLAY", { zone: "Z-03" });

    await submit(page, `${bindingType}.create`, bindingType, "BIND-REP-1", {
      subject: "VIS-REPLAY",
      device: "TAG-03",
      validfrom: isoAt(-65),
      validuntil: isoAt(-20),
    });
    await submit(page, `${bindingType}.create`, bindingType, "BIND-REP-2", {
      subject: "VIS-REPLAY",
      device: "TAG-02",
      validfrom: isoAt(-20),
    });

    await ingestSamples([
      {
        device: "TAG-02",
        at: isoAt(-35),
        receivedAt: isoAt(15),
        value: { frame: "floor-1", x: 19.0, y: 5.0, accuracy: 0.4 },
      },
      {
        device: "TAG-03",
        at: isoAt(-60),
        receivedAt: isoAt(-59),
        value: { frame: "floor-1", x: 5.0, y: 19.0, accuracy: 0.4 },
      },
      {
        device: "TAG-03",
        at: isoAt(-38),
        receivedAt: isoAt(-37),
        value: { frame: "floor-1", x: 5.1, y: 19.0, accuracy: 0.4 },
      },
      {
        device: "TAG-02",
        at: isoAt(-10),
        receivedAt: isoAt(12),
        value: { frame: "floor-1", x: 5.2, y: 19.1, accuracy: 0.4 },
      },
    ]);

    await page.reload();
    const floorplan = page.getByRole("region", { name: "Spatial floorplan" });
    const inspector = page.getByRole("complementary", { name: "Spatial subjects" });

    await expect(floorplan.getByRole("button", { name: new RegExp(loserTitle) })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Cancelled (1)" })).toBeVisible();

    await page.getByRole("radio", { name: "Known then" }).click();
    const cutoffBox = page.getByRole("textbox", { name: "Cutoff time (UTC)" });
    await cutoffBox.fill(cutoffIso);
    await page.getByRole("button", { name: "Apply cutoff", exact: true }).click();

    await expect(inspector.getByText("Subject Replay")).toBeVisible();
    await expect(inspector.getByText("Telemetry gap").first()).toBeVisible();

    await page.getByRole("radio", { name: "Full evidence" }).click();
    await expect(inspector.getByText("Device: TAG-03 → TAG-02")).toBeVisible();
    const zoneGamma = floorplan.getByRole("group", { name: "Zone Zone Gamma" });
    await expect(zoneGamma.getByText("Confirmed presence")).toBeVisible();

    const wsDir = process.env.GEMINI_WORKSPACE_DIR;
    await page.screenshot({ path: wsDir ? `${wsDir}/stage13-plan-en.png` : testInfo.outputPath("stage13-plan-en.png"), fullPage: false });

    await page.goto(`/${project}/${schematicType}`);
    await expect(page.getByText("Schematic grid")).toBeVisible();

    await page.goto(`/${project}/${visitType}`);
    await page.getByRole("button", { name: "Account", exact: true }).click();
    await page.getByRole("menuitem", { name: "Settings", exact: true }).click();
    const settingsDialog = page.getByRole("dialog");
    await settingsDialog.getByRole("combobox", { name: "Language", exact: true }).click();
    await page.getByRole("option", { name: /中文/ }).click();
    await settingsDialog.getByRole("button", { name: /^(Close|关闭)$/ }).first().click();

    await expect(page.getByRole("region", { name: "空间平面图" })).toBeVisible();
    await expect(page.getByRole("complementary", { name: "空间主体" })).toBeVisible();
    await expect(page.getByRole("radio", { name: "当时所知" })).toBeVisible();
    await expect(page.getByRole("radio", { name: "事后全量" })).toBeVisible();
    await page.getByRole("radio", { name: "事后全量" }).click();
    const zhCutoffBox = page.getByRole("textbox", { name: "截止时刻（UTC）" });
    await zhCutoffBox.fill(cutoffIso);
    await page.getByRole("button", { name: "应用截止", exact: true }).click();
    await expect(page.getByText("设备: TAG-03 → TAG-02")).toBeVisible();
    await page.screenshot({ path: wsDir ? `${wsDir}/stage13-plan-zh.png` : testInfo.outputPath("stage13-plan-zh.png"), fullPage: false });
  });

  const elapsedSec = Number(((performance.now() - started) / 1000).toFixed(1));
  expect(elapsedSec).toBeLessThan(60);
});
