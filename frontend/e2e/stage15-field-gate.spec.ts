import { execFile } from "node:child_process";
import { createServer } from "node:net";
import { promisify } from "node:util";
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync, mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test, type Page } from "@playwright/test";
import { hostJSON, sessionHeaders } from "./package-release";
import { restartHost, signIn, submit } from "./support";

const id = "DOCK-27";
const pallet = "P-06";
const station = "Z-DOCK-01";

async function capture(page: Page, type: string, action: string, principal: string, revision: number, offline: () => Promise<void>) {
  const work = mkdtempSync(join(tmpdir(), "field-"));
  const bin = join(work, "meridian");
  const pending = join(work, "pending");
  const job = join(work, "job.json");
  const scale = createServer(socket => {
    socket.on("error", () => socket.destroy());
    let request = "";
    socket.on("data", data => {
      request += data.toString();
      if (request.length < 4) return;
      if (request === "SI\r\n") socket.write("S S   50.000 kg\r\n");
      else socket.destroy();
      request = "";
    });
  });
  await new Promise<void>(resolve => scale.listen(0, "127.0.0.1", resolve));
  try {
    const run = promisify(execFile);
    await run("go", ["build", "-o", bin, "./cmd/meridian"], {
      cwd: fileURLToPath(new URL("../../capabilities/field/", import.meta.url)), env: { ...process.env, CGO_ENABLED: "0" },
    });
    const addr = scale.address();
    if (!addr || typeof addr === "string") throw Error("no scale endpoint");
    const fromUs = Date.now() * 1000;
    const slot = { station, purpose: "net" };
    const measurement = { contract: "measure.mass/1", unit: "g", min: "0", max: "100000" };
    const env = { ...process.env, MERIDIAN_TOKEN: (await sessionHeaders(page)).Authorization.slice(7) };
    const host = "http://127.0.0.1:" + process.env.PLATFORM_TRUNK_HOST_PORT;
    const need = { ...measurement, maxStep: "10", holdUs: 100_000, maxGapUs: 2_000_000 };
    const binding = { ...measurement, slot, source: "A/out", step: "5" };
    const reader = { protocol: "sics", endpoint: "tcp://127.0.0.1:" + addr.port, pollMs: 10 };
    const profile = join(work, "station.json");
    const prepare = () => run(bin, ["prepare", "-station", profile, "-host", host, "-tenant", "blank"], { env });
    if (type === "inventory.dockvisit") {
      writeFileSync(profile, JSON.stringify({
        durationMs: 30_000, binding, need, reader, type, action,
        state: "weighing", scanField: "pallet", stationField: "activezone", bindingType: "inventory.weighpoint",
      }));
      const prepared = (await prepare()).stdout;
      expect(JSON.parse(prepared)).toMatchObject({
        operation: { id }, binding: { id: 7, generation: "boot-4" }, target: { principal, revision, scan: pallet },
      });
      expect(prepared).not.toContain(env.MERIDIAN_TOKEN);
      writeFileSync(job, prepared);
    } else {
      writeFileSync(job, JSON.stringify({
        durationMs: 30_000, operation: { id, slot, need },
        binding: { ...binding, id: 7, generation: "boot-4", fromUs },
        target: { tenant: "blank", principal, type, action, revision, scan: pallet, scanField: "pallet" }, reader,
      }));
    }
    const wrong = run(bin, ["capture", "-job", job, "-pending", pending]);
    wrong.child.stdin!.end("wrong-pallet\n");
    await expect(wrong).rejects.toThrow(/scanned identity/);
    const preview = type === "fieldtrial.measurement";
    if (preview) {
      await page.goto("/fieldtrial/" + type);
      await expect(page.getByText("Live stream", { exact: true })).toBeVisible();
    }
    const observationArgs = preview ? ["-observe", "livenet", "-tenant", "blank", "-host", host] : [];
    const capture = run(bin, ["capture", "-job", job, "-pending", pending, ...observationArgs], { env });
    capture.child.stdin!.end(pallet + "\n");
    const output = await capture;
    expect(output.stderr).toBe("");
    expect(JSON.parse(output.stdout)).toMatchObject({ state: "captured", last: { value: "50000" } });
    if (preview) {
      const inspector = page.getByRole("complementary", {name: "Spatial subjects"});
      await expect(inspector.getByText("50000 g", {exact: true})).toBeVisible();
      await expect(inspector.getByText("Reading stable", {exact: true})).toBeVisible();
      await hostJSON(page, "/v1/observations/build/livenet/samples", {
        samples: [{ device: "A/out", value: "49995", at: new Date().toISOString(), quality: "uncertain", reason: "collecting" }],
      });
      await expect(inspector.getByText("49995 g", {exact: true})).toBeVisible();
      await expect(inspector.getByText("Reading changing", {exact: true})).toBeVisible();
      await expect(inspector.getByText("Reading stable", {exact: true})).toHaveCount(0);
      await expect(inspector.getByText("Telemetry gap", { exact: true })).toBeVisible();
      await expect(inspector.getByText("49995 g", { exact: true })).toHaveCount(0);
      const before = await hostJSON<{record: { revision: number }}>(page, "/v1/records/" + type + "/" + id);
      expect(before.record.revision).toBe(revision);
    }
    expect(readdirSync(pending)).toHaveLength(1);
    const sync = (origin: string) => run(bin, ["sync", "-pending", pending, "-tenant", "blank", "-host", origin], { env });
    await expect(sync("http://127.0.0.1:1")).rejects.toThrow();
    expect(readdirSync(pending)).toHaveLength(1);
    const path = join(pending, readdirSync(pending)[0]);
    const saved = readFileSync(path);
    await offline();
    const denied = { ...env, MERIDIAN_TOKEN: "invalid-test-token" };
    await expect(run(bin, ["sync", "-pending", pending, "-tenant", "blank", "-host", host], {env: denied})).rejects.toThrow();
    expect(readFileSync(path)).toEqual(saved);
    if (type === "inventory.dockvisit") await expect(prepare()).rejects.toThrow(/exactly one/);
    const watching = run(bin, ["sync", "-watch", "-pending", pending, "-tenant", "blank", "-host", host], { env, timeout: 20_000 });
    try {
      await expect.poll(() => readdirSync(pending)).toHaveLength(0);
    } finally {
      watching.child.kill("SIGINT");
    }
    const first = await watching;
    expect(readdirSync(pending)).toHaveLength(0);
    // Simulate a lost acceptance response, including a new client process.
    writeFileSync(path, saved);
    expect((await sync(host)).stdout).toEqual(first.stdout);
    expect(readdirSync(pending)).toHaveLength(0);
    const label = run(bin, ["label"]);
    label.child.stdin!.end(id + "\n");
    expect((await label).stdout).toContain("^FD" + id + "^FS");
  } finally {
    scale.close();
    rmSync(work, { recursive: true, force: true });
  }
}

test("Meridian: standalone Go acquisition resends one measurement through the authorized host", async ({ page }) => {
  await signIn(page, "admin-1 · blank");
  await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "build", role: "builder" });
  const project = "fieldtrial";
  const type = project + ".measurement";
  await submit(page, "build.app.create", "build.app", project, { name: project, title: "Measurement trial" }, 0);
  await submit(page, "build.object.create", "build.object", "MEASUREMENT", {
    project, name: "measurement", title: "Measurement", plural: "Measurements", display: "pallet",
    view: { version: 1, layout: "plan", plan: { zoneField: "station" } },
    fields: [
      ...["pallet", "binding", "station", "source", "proof"].map(name => ({name, title: name, type: "text"})),
      {name: "capturedat", title: "Captured at", type: "datetime"},
      {name: "net", title: "Mass", type: "quantity", dimension: "mass"},
    ],
  });
  await submit(page, "build.object.publish", "build.object", "MEASUREMENT", {});
  await submit(page, "build.connection.create", "build.connection", "FIELD-RING", {
    project, name: "fieldring", title: "Field display", kind: "http", address: "https://telemetry.platform.internal",
  });
  await submit(page, "build.connection.check", "build.connection", "FIELD-RING", {});
  await submit(page, "build.observation.create", "build.observation", "FIELD-LIVE", {
    project, name: "livenet", title: "Live measurement", connection: "FIELD-RING", object: type, deviceField: "source",
    signal: "net", unit: "g", path: "/internal/net", windowSeconds: 60, expectedRetentionSeconds: 600, expectedGranularitySeconds: 1, roles: ["*"],
  });
  await submit(page, "build.observation.publish", "build.observation", "FIELD-LIVE", {});
  await submit(page, "build.app.edit", "build.app", project, {
    pages: [type], groups: [{id: "field", title: "Field", pages: [type]}],
  });
  await submit(page, "build.app.publish", "build.app", project, {});
  const created = await submit(page, type + ".create", type, id, { pallet, source: "A/out", station });
  await capture(page, type, "edit", "admin-1", created.record.revision, async () => {
    const origin = "http://127.0.0.1:" + process.env.PLATFORM_TRUNK_HOST_PORT;
    const stream = await fetch(origin + "/v1/observations/stream?app=build&name=livenet&records=" + id, {
      headers: await sessionHeaders(page), signal: AbortSignal.timeout(15_000),
    });
    expect(stream.status).toBe(200);
    const reader = stream.body!.getReader();
    expect((await reader.read()).done).toBe(false);
    await restartHost("replay");
    expect((await reader.read()).done).toBe(true);
    await expect(page.getByText("Live stream", { exact: true })).toBeVisible();
  });
  const result = await hostJSON<{ record: {proof: string} }>(page, "/v1/records/" + type + "/" + id);
  expect(JSON.parse(result.record.proof)).toMatchObject({ state: "captured", last: { value: "50000" } });
});

const packages = process.env.FIELD_PACKAGES;
if (packages) test("Meridian: physical receipt, independent verification, posting and handover survive replay", async ({ page }) => {
  test.setTimeout(300_000);
  await signIn(page, "admin-1 · blank");
  for (const id of ["uom", "item-master", "gl-contract", "stock-contract", "inventory"]) {
    const bytes = readFileSync(join(packages, id + ".json"));
    const { version } = JSON.parse(bytes.toString());
    const { digest } = await hostJSON<{ digest: string }>(page, "/v1/packages/inspect", {
      contentBase64: bytes.toString("base64"), expectedSha256: createHash("sha256").update(bytes).digest("hex"),
    });
    const added = await submit(page, "platform.package.import", "platform.package", id, { id, digest }, 0);
    await submit(page, "platform.package.install", "platform.package", id, { id, version }, added.record.revision);
    await expect.poll(async () => (await hostJSON<{ready:boolean}>(page, "/v1/packages/" + id + "/readiness?version=" + version)).ready, {timeout:60_000}).toBe(true);
  }
  for (const [member, app, role] of [["admin-1","uom","user"],["admin-1","item","user"],["admin-1","inventory","keeper"],["user-1","inventory","meter"]]) {
    await submit(page, "platform.member.grant", "platform.member", member, { app, role });
  }
  const type = "inventory.dockvisit";
  const action = (name: string, data: Record<string, unknown>) => submit(page, type + "." + name, type, id, data);
  const kg = (amount: string) => ({ amount, unit: "kg" });
  const point = "WP-1";
  const bind = async (key: string, source: string, binding: string) => {
    await submit(page, "inventory.weighpoint.create", "inventory.weighpoint", key, { station, source, binding, operatorid: "user-1", referenceg: 1000 });
    await submit(page, "inventory.weighpoint.verify", "inventory.weighpoint", key, { zerog: 0, testg: 1000 });
  };
  await bind(point, "A/out", "7:boot-4");
  await action("create", { title: pallet, warehouse: "MAIN", declaredmass: kg("50") });
  await action("assignzone", { zone: station });
  await action("manualverify", { reason: "Receiving dock" });
  const post = { on: "2026-12-15", clearingmass: kg("50"), receivedmass: kg("50") };
  await expect(action("postunload", post)).rejects.toThrow();
  const started = await action("beginweigh", { pallet, point });
  await signIn(page, "user-1 · blank");
  await capture(page, type, "weigh", "user-1", started.record.revision, async () => {
    await signIn(page, "admin-1 · blank");
    await submit(page, "inventory.weighpoint.retire", "inventory.weighpoint", point, {});
    await bind("WP-2", "B/out", "8:boot-1");
  });
  await signIn(page, "admin-1 · blank");
  const measured = await hostJSON<{record: {state:string; binding:string; proof:string}}>(page, "/v1/records/" + type + "/" + id);
  expect(measured.record).toMatchObject({state: "weighed", binding: "7:boot-4"});
  expect(JSON.parse(measured.record.proof)).toMatchObject({ binding: {source: "A/out"}, last: {value:"50000"} });
  await action("checkmass", { gross: kg("55"), tare: kg("5") });
  await action("postunload", post);
  await expect(action("postunload", post)).rejects.toThrow();
  await action("handover", {labelcode:id});
  await restartHost("replay");
  const record = await hostJSON<{record: {state: string; labelcode:string}}>(page, "/v1/records/" + type + "/" + id);
  expect(record.record).toMatchObject({state:"handedover", labelcode:id});
  await page.goto("/inventory/" + type + "/" + id);
  await expect(page.getByText(pallet, {exact:true}).first()).toBeVisible();
});
