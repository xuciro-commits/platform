import { execFile } from "node:child_process";
import { createServer as proxyServer } from "node:http";
import { createServer, type Socket } from "node:net";
import { promisify } from "node:util";
import { createHash, randomUUID } from "node:crypto";
import { readFileSync, writeFileSync, mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test, type Page } from "@playwright/test";
import { hostJSON, sessionHeaders } from "./package-release";
import { restartHost, signIn, submit } from "./support";

const run = promisify(execFile);
const fieldDir = fileURLToPath(new URL("../../capabilities/field/", import.meta.url));
let bin: string;
let partnerBin: string;
test.beforeAll(async () => {
  bin = join(process.env.PLATFORM_TRUNK_WORK!, "meridian");
  partnerBin = join(process.env.PLATFORM_TRUNK_WORK!, "field-partner");
  const env = { ...process.env, CGO_ENABLED: "0" };
  await Promise.all([
    run("go", ["build", "-o", bin, "./cmd/meridian"], { cwd: fieldDir, env }),
    run("go", ["build", "-o", partnerBin, "./cmd/field-partner"], { cwd: fieldDir, env }),
  ]);
});

async function issueFieldDaemonCode(page: Page, binding: string) {
  const tokenId = randomUUID();
  const scopes = binding.startsWith("endpoint:")
    ? ["field.execution.take", "field." + binding, "field.execution.rejectjob", "field.execution.result", "field.execution.scan"]
    : ["field.measurement.capture", "field.binding:" + binding, "field.incident.create", "field.incident.recoverlink"];
  await submit(page, "platform.token.issue", "platform.token", tokenId, { label: "Meridian · " + binding, scopes }, 0);
  const res = await hostJSON<{ code: string }>(page, `/v1/field/pair/${tokenId}/${encodeURIComponent(binding)}`, {});
  return res.code;
}

async function revokeFieldDaemonTokens(page: Page, binding: string) {
  const list = await hostJSON<{ records: { id: string; label: string; archived?: boolean }[] }>(page, "/v1/records/platform.token?limit=100");
  for (const tok of list.records) {
    if (!tok.archived && tok.label === "Meridian · " + binding) {
      await submit(page, "platform.token.revoke", "platform.token", tok.id, {});
    }
  }
}

const id = "DOCK-27";
const pallet = "P-06";
const station = "Z-DOCK-01";

async function capture(page: Page, type: string, revision: number, offline: () => Promise<void>) {
  const work = mkdtempSync(join(tmpdir(), "field-"));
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
    writeFileSync(job, JSON.stringify({
      durationMs: 30_000, operation: { id, slot, need },
      binding: { ...binding, id: 7, generation: "boot-4", fromUs },
      target: { tenant: "blank", scan: pallet }, reader,
    }));
    const wrong = run(bin, ["capture", "-job", job]);
    wrong.child.stdin!.end("wrong-pallet\n");
    await expect(wrong).rejects.toThrow(/scanned identity/);
    await page.goto("/fieldtrial/" + type);
    await expect(page.getByText("Live stream", { exact: true })).toBeVisible();
    const observationArgs = ["-observe", "livenet", "-tenant", "blank", "-host", host];
    const capture = run(bin, ["capture", "-job", job, ...observationArgs], { env });
    capture.child.stdin!.end(pallet + "\n");
    const output = await capture;
    expect(output.stderr).toBe("");
    expect(JSON.parse(output.stdout)).toMatchObject({ state: "captured", last: { value: "50000" } });
    const inspector = page.getByRole("complementary", { name: "Spatial subjects" });
    await expect(inspector.getByText("50000 g", { exact: true })).toBeVisible();
    await expect(inspector.getByText("Reading stable", { exact: true })).toBeVisible();
    await hostJSON(page, "/v1/observations/build/livenet/samples", {
      samples: [{ device: "A/out", value: "49995", at: new Date().toISOString(), quality: "uncertain", reason: "collecting" }],
    });
    await expect(inspector.getByText("49995 g", { exact: true })).toBeVisible();
    await expect(inspector.getByText("Reading changing", { exact: true })).toBeVisible();
    await expect(inspector.getByText("Reading stable", { exact: true })).toHaveCount(0);
    await expect(inspector.getByText("Telemetry gap", { exact: true })).toBeVisible();
    await expect(inspector.getByText("49995 g", { exact: true })).toHaveCount(0);
    const before = await hostJSON<{ record: { revision: number } }>(page, "/v1/records/" + type + "/" + id);
    expect(before.record.revision).toBe(revision);
    await offline();
    const label = run(bin, ["label"]);
    label.child.stdin!.end(id + "\n");
    expect((await label).stdout).toContain("^FD" + id + "^FS");
  } finally {
    scale.close();
    rmSync(work, { recursive: true, force: true });
  }
}

test("Meridian: standalone Go capture displays live values without altering the business record", async ({ page }) => {
  await signIn(page, "admin-1 · blank");
  await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "build", role: "builder" });
  const project = "fieldtrial";
  const type = project + ".measurement";
  await submit(page, "build.app.create", "build.app", project, { name: project, title: "Measurement trial" }, 0);
  await submit(page, "build.object.create", "build.object", "MEASUREMENT", {
    project, name: "measurement", title: "Measurement", plural: "Measurements", display: "pallet",
    view: { version: 1, layout: "plan", plan: { zoneField: "station" } },
    fields: [
      ...["pallet", "station", "source"].map(name => ({ name, title: name, type: "text" })),
      { name: "net", title: "Mass", type: "quantity", dimension: "mass" },
    ],
  });
  await submit(page, "build.object.publish", "build.object", "MEASUREMENT", {});
  await submit(page, "build.connection.create", "build.connection", "FIELD-RING", {
    project, name: "trialring", title: "Field display", kind: "http", address: "https://telemetry.platform.internal",
  });
  await submit(page, "build.connection.check", "build.connection", "FIELD-RING", {});
  await submit(page, "build.observation.create", "build.observation", "FIELD-LIVE", {
    project, name: "livenet", title: "Live measurement", connection: "FIELD-RING", object: type, deviceField: "source",
    signal: "net", unit: "g", path: "/internal/net", windowSeconds: 60, expectedRetentionSeconds: 600, expectedGranularitySeconds: 1, roles: ["*"],
  });
  await submit(page, "build.observation.publish", "build.observation", "FIELD-LIVE", {});
  await submit(page, "build.app.edit", "build.app", project, {
    pages: [type], groups: [{ id: "field", title: "Field", pages: [type] }],
  });
  await submit(page, "build.app.publish", "build.app", project, {});
  const created = await submit(page, type + ".create", type, id, { pallet, source: "A/out", station });
  await capture(page, type, created.record.revision, async () => {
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
  const result = await hostJSON<{ record: { revision: number } }>(page, "/v1/records/" + type + "/" + id);
  expect(result.record.revision).toBe(created.record.revision);
});

const packages = process.env.FIELD_PACKAGES;
if (packages) test("Meridian: physical receipt, independent verification, posting and handover survive replay", async ({ page }) => {
  test.setTimeout(300_000);
  await signIn(page, "admin-1 · blank");
  for (const id of ["uom", "item-master", "gl-contract", "stock-contract", "field-contract", "field", "inventory"]) {
    const bytes = readFileSync(join(packages, id + ".json"));
    const { version } = JSON.parse(bytes.toString());
    const { digest } = await hostJSON<{ digest: string }>(page, "/v1/packages/inspect", {
      contentBase64: bytes.toString("base64"), expectedSha256: createHash("sha256").update(bytes).digest("hex"),
    });
    const added = await submit(page, "platform.package.import", "platform.package", id, { id, digest }, 0);
    await submit(page, "platform.package.install", "platform.package", id, { id, version }, added.record.revision);
    await expect.poll(async () => (await hostJSON<{ ready: boolean }>(page, "/v1/packages/" + id + "/readiness?version=" + version)).ready, { timeout: 60_000 }).toBe(true);
  }
  for (const [member, app, role] of [["admin-1", "uom", "user"], ["admin-1", "item", "user"], ["admin-1", "inventory", "keeper"], ["admin-1", "field", "keeper"], ["user-1", "field", "meter"], ["manager-1", "field", "actuator"], ["admin-1", "build", "builder"]]) {
    await submit(page, "platform.member.grant", "platform.member", member, { app, role });
  }
  for (const contract of ["measure.mass/1", "label.print/1", "field.alert/1", "field.execute/1"]) {
    await submit(page, "platform.protocol.bind", "platform.protocol", contract, { provider: "build" });
  }
  const connections = await hostJSON<{ records: { name: string; id: string }[] }>(page, "/v1/records/build.connection");
  const ring = connections.records.find(c => c.name === "fieldring")!;
  await submit(page, "build.connection.configure", "build.connection", ring.id, { address: "https://telemetry.platform.internal" });
  await submit(page, "build.connection.check", "build.connection", ring.id, {});
  await expect.poll(async () => (await hostJSON<{ record: { state: string } }>(page, "/v1/records/build.connection/" + ring.id)).record.state).toBe("ready");
  const type = "inventory.dockvisit";
  const action = (name: string, data: Record<string, unknown>) => submit(page, type + "." + name, type, id, data);
  const kg = (amount: string) => ({ amount, unit: "kg" });
  const point = "WP-1";
  const bind = async (key: string, source: string) => {
    await submit(page, "field.binding.create", "field.binding", key, { station, source, operatorid: "user-1", referenceg: 1000 });
    await submit(page, "field.binding.verify", "field.binding", key, { zerog: 0, testg: 1000 });
  };
  await submit(page, "field.station.create", "field.station", station, { title: "Dock A", team: "Dock crew", urgent: true, owner: "user-1", lead: "admin-1" });
  await bind(point, "A/out");
  await action("create", { title: pallet, warehouse: "MAIN", declaredmass: kg("50") });
  await action("assignzone", { zone: station });
  await action("manualverify", { reason: "Receiving dock" });
  const post = { on: "2026-12-15", clearingmass: kg("50"), receivedmass: kg("50") };
  await expect(action("postunload", post)).rejects.toThrow();
  const jobs = () => hostJSON<{ records: { id: string; state: string; work: string; binding: string }[] }>(page, "/v1/records/field.measurement?limit=10");
  await expect.poll(async () => (await jobs()).records, { timeout: 15000 }).toHaveLength(1);
  const task = (await jobs()).records[0];
  expect(task).toMatchObject({ state: "waiting", work: "inventory.dockvisit/" + id });
  await signIn(page, "user-1 · blank");
  const code = await issueFieldDaemonCode(page, point);
  const work = mkdtempSync(join(tmpdir(), "paired-"));
  const pending = join(work, "pending");
  let online = true;
  let weight = "0.000";
  let connectionsOpened = 0;
  let lastPoll: string[] = [];
  const scale = createServer(socket => {
    connectionsOpened++;
    socket.on("error", () => socket.destroy());
    let request = "";
    socket.on("data", data => {
      request += data.toString();
      if (request === "SI\r\n") {
        socket.write("S S   " + weight + " kg\r\n");
        request = "";
      }
    });
  });
  const origin = "http://127.0.0.1:" + process.env.PLATFORM_TRUNK_HOST_PORT;
  const proxy = proxyServer(async (req, res) => {
    if (!online) { res.writeHead(503).end(); return; }
    const body: Buffer[] = [];
    for await (const part of req) body.push(part);
    const reply = await fetch(origin + req.url, {
      method: "POST", body: Buffer.concat(body),
      headers: { Authorization: req.headers.authorization ?? "", "Platform-Tenant": "blank", "Content-Type": "application/json" },
    });
    const response = await reply.text();
    if (reply.ok && JSON.parse(Buffer.concat(body).toString()).kind === "poll") {
      lastPoll = (JSON.parse(response).jobs ?? []).map((job: { scan: string }) => job.scan);
    }
    res.writeHead(reply.status).end(response);
  });
  await new Promise<void>(resolve => scale.listen(0, "127.0.0.1", resolve));
  await new Promise<void>(resolve => proxy.listen(0, "127.0.0.1", resolve));
  try {
    const local = proxy.address(), addr = scale.address();
    if (!local || typeof local === "string" || !addr || typeof addr === "string") throw Error("no instrument endpoint");
    const start = () => run(bin, ["serve", "-home", work, "-host", "http://127.0.0.1:" + local.port, "-tenant", "blank", "-endpoint", "tcp://127.0.0.1:" + addr.port], { timeout: 50000 });
    let daemon = start();
    daemon.child.stdin!.write(code + "\n");
    let exit = daemon.then(result => result.stderr, error => String(error.stderr));
    try {
      await page.goto("/field/field.station");
      const inspector = page.getByRole("complementary", { name: "Spatial subjects" });
      await expect(inspector.getByText("0 g", { exact: true })).toBeVisible({ timeout: 7000 });
      await expect(inspector.getByText("Reading stable", { exact: true })).toBeVisible();
      expect((await page.request.post("/v1/field/claim", { data: { tenant: "blank", code } })).status()).toBe(403);
      const instant = new Date().toISOString();
      await expect(submit(page, "field.measurement.capture", "field.measurement", task.id, {
        scan: pallet, binding: point, started: instant, captured: instant, firstseq: 10, lastseq: 11, mass: kg("50"),
      })).rejects.toThrow(/Verify the assigned instrument/);
      daemon.child.stdin!.write("unknown\n");
      online = false;
      daemon.child.stdin!.write(pallet + "\n");
      weight = "50.000";
      await expect.poll(() => readdirSync(pending).filter(name => name.startsWith("field-"))).toHaveLength(1);
      const path = join(pending, readdirSync(pending).find(name => name.startsWith("field-"))!);
      const saved = readFileSync(path);
      expect(JSON.parse(saved.toString()).result.last.value).toBe("50000");
      await signIn(page, "admin-1 · blank");
      await action("edit", { remark: "Trailer 09" });
      expect((await jobs()).records[0].state).toBe("waiting");
      expect(connectionsOpened).toBe(1);
      daemon.child.kill("SIGKILL");
      await exit;
      expect(readFileSync(path)).toEqual(saved);
      online = true;
      daemon = start();
      exit = daemon.then(result => result.stderr, error => String(error.stderr));
      await expect.poll(() => readdirSync(pending), { timeout: 9000 }).toHaveLength(0);
      writeFileSync(path, saved);
      await expect.poll(() => readdirSync(pending)).toHaveLength(0);
      await page.goto("/field/field.station");
      await expect(inspector.getByText("50000 g", { exact: true })).toBeVisible();
      await expect.poll(() => lastPoll).toEqual([]);
      weight = "0.000";
      await expect(inspector.getByText("0 g", { exact: true })).toBeVisible();
      await expect(inspector.getByText("Reading stable", { exact: true })).toBeVisible();
      await submit(page, "field.measurement.create", "field.measurement", "LATE", { station, scan: "P-07", work: "second-load" }, 0);
      await expect.poll(() => lastPoll).toEqual(["P-07"]);
      online = false;
      daemon.child.stdin!.write("P-07\n");
      weight = "40.000";
      await expect.poll(() => readdirSync(pending).filter(name => name.startsWith("field-"))).toHaveLength(1);
      await submit(page, "field.binding.retire", "field.binding", point, {});
      await bind("WP-2", "B/out");
      online = true;
      await expect.poll(() => readdirSync(pending), { timeout: 9000 }).toHaveLength(0);
      expect((await jobs()).records.find(job => job.id === "LATE")).toMatchObject({ state: "captured", binding: point });
      await expect(inspector.getByText("0 g", { exact: true })).toHaveCount(0);
      expect(await exit).toContain("channel access denied");
      expect(connectionsOpened).toBe(2);
      const old = JSON.parse(readFileSync(join(work, "link.json"), "utf8"));
      const retired = await fetch(origin + "/v1/field/channel", { method: "POST", headers: { "Platform-Tenant": "blank", Authorization: "Bearer " + old.Token, "Content-Type": "application/json" }, body: JSON.stringify({ kind: "incident", job: task.id, reason: "interrupted", captured: Date.now() * 1000 }) });
      expect(retired.ok).toBe(false);
      writeFileSync(path, saved);
      await run(bin, ["sync", "-home", work]);
      expect(readdirSync(pending)).toHaveLength(0);
      await signIn(page, "user-1 · blank");
      await revokeFieldDaemonTokens(page, point);
      const nextCode = await issueFieldDaemonCode(page, "WP-2");
      await signIn(page, "admin-1 · blank");
      writeFileSync(path, saved);
      await expect(run(bin, ["sync", "-home", work])).rejects.toThrow(/access denied/);
      expect(readFileSync(path)).toEqual(saved);
      await exerciseRecovery(page, join(work, "replacement"), nextCode);
    } finally {
      daemon.child.kill("SIGINT");
      const errors = await exit;
      if (!errors.includes("channel access denied")) console.log(errors.slice(-500));
    }
  } finally {
    proxy.close();
    scale.close();
    rmSync(work, { recursive: true, force: true });
  }
  expect((await jobs()).records.find(job => job.id === task.id)).toMatchObject({ state: "captured", binding: point });
  await action("checkmass", { gross: kg("55"), tare: kg("5") });
  await action("postunload", post);
  await expect(action("postunload", post)).rejects.toThrow();
  await action("requestlabel", {});
  await expect.poll(async () => (await hostJSON<{ records: { code: string }[] }>(page, "/v1/records/field.label")).records[0]?.code).toBe(id);
  await expect(action("handover", { labelcode: id })).rejects.toThrow();
  const serial = await executeStation(page);
  await expect(action("handover", { labelcode: id })).rejects.toThrow();
  await action("handover", { labelcode: serial });
  await expect(action("handover", { labelcode: serial })).rejects.toThrow();
  const manual = "DOCK-28";
  await submit(page, type + ".create", type, manual, { title: pallet, warehouse: "MAIN", declaredmass: kg("50") }, 0);
  await submit(page, type + ".assignzone", type, manual, { zone: station });
  await submit(page, type + ".manualverify", type, manual, { reason: "Receiving dock" });
  const secondJob = async () => (await jobs()).records.find(row => row.work === "inventory.dockvisit/" + manual);
  await expect.poll(async () => (await secondJob())?.state).toBe("waiting");
  await submit(page, type + ".reviewmass", type, manual, { gross: kg("55"), tare: kg("5"), massreason: "Checked on spare scale" });
  await expect.poll(async () => (await secondJob())?.state).toBe("closed");
  const reviewId = (await secondJob())!.id;
  await signIn(page, "user-1 · blank");
  await submit(page, "field.incident.create", "field.incident", "DIFFERENCE", {
    reason: "variance", binding: "WP-2", job: reviewId, occurred: new Date().toISOString(),
  }, 0);
  await signIn(page, "admin-1 · blank");
  const postManual = (mass: string) => submit(page, type + ".postunload", type, manual, { ...post, clearingmass: kg(mass), receivedmass: kg(mass) });
  await expect(postManual("50")).rejects.toThrow(/outstanding measurement/);
  await signIn(page, "user-1 · blank");
  await page.goto("/field/field.incident/DIFFERENCE");
  await expect(page.getByText("variance", { exact: true }).first()).toBeVisible();
  await resolveIncident(page, "DIFFERENCE", "SECOND-PHOTO");
  await expect(postManual("50")).rejects.toThrow(/outstanding measurement/);
  await submit(page, type + ".reviewmass", type, manual, { gross: kg("54"), tare: kg("5"), massreason: "Supervisor confirmed 49 kg" });
  await postManual("49");
  await restartHost("replay");
  const record = await hostJSON<{ record: { state: string; labelcode: string } }>(page, "/v1/records/" + type + "/" + id);
  expect(record.record).toMatchObject({ state: "handedover", labelcode: serial });
  await page.goto("/inventory/" + type + "/" + id);
  await expect(page.getByText(pallet, { exact: true }).first()).toBeVisible();
});

async function exerciseRecovery(page: Page, home: string, code: string) {
  const sql = async (query: string) => (await run("docker", [...JSON.parse(process.env.TRUNK_FIELD_PSQL!), query], { timeout: 10000 })).stdout.trim();
  const pending = join(home, "pending");

  const incidents = async () => (await hostJSON<{ records: { id: string; reason: string; state: string; owner: string; due: string; job: string }[] }>(page, "/v1/records/field.incident")).records;
  const job = async (key: string) => (await hostJSON<{ record: { state: string; mass?: { amount: string }; firstseq: number; lastseq: number } }>(page, "/v1/records/field.measurement/" + key)).record;
  const origin = "http://127.0.0.1:" + process.env.PLATFORM_TRUNK_HOST_PORT;
  let hz = 10, grams = 0, seq = 0, connected = true, active: Socket | undefined;
  const source = createServer(socket => {
    if (!connected) { socket.destroy(); return; }
    active = socket;
    socket.on("error", () => socket.destroy());
    socket.once("data", handshake => {
      if (handshake.toString() !== "meridian/1 measure.mass/1 g B/out WP-2\n") { socket.destroy(); return; }
      let at = Date.now() * 1000;
      const timer = setInterval(() => {
        const now = Date.now() * 1000;
        let chunk = "";
        for (; at <= now; at += 1_000_000 / hz) chunk += (++seq) + "," + at + "," + grams + ",g\n";
        if (chunk) socket.write(chunk);
      }, 4);
      socket.on("close", () => clearInterval(timer));
    });
  });
  await new Promise<void>(resolve => source.listen(0, "127.0.0.1", resolve));
  const addr = source.address();
  if (!addr || typeof addr === "string") throw Error("missing driver port");
  const start = () => {
    const proc = run(bin, ["serve", "-host", origin, "-tenant", "blank", "-home", home, "-protocol", "driver/1", "-endpoint", "tcp://127.0.0.1:" + addr.port], { timeout: 90000 });
    const exit = proc.then(r => r.stderr, e => String(e.stderr));
    let armed = 0;
    proc.child.stdout!.on("data", line => { if (String(line).includes("armed WP-2")) armed++; });
    return { proc, exit, armed: () => armed };
  };
  for (const key of ["POWER", "HZ10", "HZ100", "HZ1000"]) {
    await submit(page, "field.measurement.create", "field.measurement", key, { station, work: "stress/" + key, scan: key }, 0);
  }
  let daemon = start();
  daemon.proc.child.stdin!.write(code + "\n");
  const scan = (key: string) => daemon.proc.child.stdin!.write(key + "\n");
  const inspector = page.getByRole("complementary", { name: "Spatial subjects" });
  let arms = 0;
  const empty = async () => {
    grams = 0;
    await expect.poll(daemon.armed).toBe(++arms);
    await expect(inspector.getByText("0 g", { exact: true })).toBeVisible();
    await expect(inspector.getByText("Reading stable", { exact: true })).toBeVisible();
  };
  try {
    await page.goto("/field/field.station");
    await empty();
    scan("POWER");
    await expect.poll(() => readdirSync(pending).filter(name => name.startsWith("active-"))).toHaveLength(1);
    daemon.proc.child.kill("SIGKILL");
    await daemon.exit;
    daemon = start();
    arms = 0;
    await expect.poll(async () => (await incidents()).length, { timeout: 9000 }).toBe(1);
    const issue = (await incidents())[0];
    expect(issue).toMatchObject({ state: "open", owner: "user-1", reason: "interrupted", job: "POWER" });
    expect((await job("POWER")).state).toBe("waiting");
    const inbox = async () => (await hostJSON<{ items?: { title: string; ref?: string }[] }>(page, "/v1/inbox/items?tab=notifications&limit=50")).items ?? [];
    await expect.poll(async () => (await inbox()).filter(i => i.title.startsWith("Field incident overdue") && i.ref === "field.incident/" + issue.id).length, { timeout: 6000 }).toBe(1);
    await empty();
    for (const rate of [10, 100, 1000]) {
      hz = rate;
      const key = "HZ" + rate;
      const before = await sql("select max(seq) from journal where tenant='blank'");
      expect(before).toMatch(/^\d+$/);
      const start = performance.now();
      scan(key);
      grams = 50000;
      await expect.poll(async () => (await job(key)).state, { intervals: [50, 100], timeout: 9000 }).toBe("captured");
      const elapsed = performance.now() - start;
      const result = await job(key);
      expect(result.mass?.amount).toBe("50000");
      const points = Number(result.lastseq) - Number(result.firstseq) + 1;
      expect(points).toBe(1 + rate * 0.3);
      const rows = await sql("select kind,octet_length(body::text) from journal where tenant='blank' and seq>" + before);
      console.log("Meridian", rate, "Hz", points, "stable samples", elapsed.toFixed(1), "ms scan to visible", rows);
      expect(rows).toMatch(/^accepted-result\|[1-9]\d*$/);
      await empty();
    }
    connected = false;
    active?.destroy();
    await expect.poll(async () => (await incidents()).length, { timeout: 9000 }).toBe(2);
    connected = true;
    await expect.poll(async () => (await incidents()).find(i => i.reason === "disconnected")?.state, { timeout: 9000 }).toBe("closed");
    expect((await incidents()).find(i => i.id === issue.id)?.state).toBe("open");
    await signIn(page, "user-1 · blank");
    await expect.poll(async () => (await inbox()).some(i => i.title.startsWith("Field incident") && i.ref === "field.incident/" + issue.id)).toBe(true);
    await page.goto("/field/field.incident");
    await expect(page.getByText("interrupted", { exact: true }).first()).toBeVisible();
    await resolveIncident(page, issue.id, "POWER-PHOTO");
    expect((await incidents()).find(i => i.id === issue.id)?.state).toBe("closed");
  } finally {
    daemon.proc.child.kill("SIGINT");
    const stderr = await daemon.exit;
    if (stderr) console.log(stderr.slice(-550));
    active?.destroy();
    source.close();
  }
}

async function resolveIncident(page: Page, issueId: string, file: string) {
  const uploaded = await page.request.post("/v1/files?name=scale.png", {
    headers: { ...await sessionHeaders(page), "Content-Type": "image/png" }, data: await page.screenshot(),
  });
  expect(uploaded.status()).toBe(200);
  await submit(page, "files.file.attach", "files.file", file, { ...await uploaded.json(), target: "field.incident/" + issueId }, 0);
  await submit(page, "field.incident.inspect", "field.incident", issueId, { photo: file, repeated: { amount: "49", unit: "kg" } });
  await expect(submit(page, "field.incident.verify", "field.incident", issueId, { resolution: "self" })).rejects.toThrow();
  await signIn(page, "admin-1 · blank");
  await submit(page, "field.incident.verify", "field.incident", issueId, { resolution: "Reweighed on the spare scale" });
}

async function executeStation(page: Page) {
  const endpoint = "OUTPUT";
  await submit(page, "field.endpoint.create", "field.endpoint", endpoint, { station, operatorid: "manager-1", device: "Port7", capability: "label.print/1" }, 0);
  const operations = async () => (await hostJSON<{ records: { id: string; work: string; state: string; serial: string; reason: string }[] }>(page, "/v1/records/field.execution")).records;
  const operation = async (work: string) => (await operations()).find(o => o.work === work);
  const waitFor = async (work: string, state: string) => expect.poll(async () => (await operation(work))?.state, { timeout: 8000 }).toBe(state);
  await waitFor(id, "requested");
  for (const work of ["BUSY", "LOCKED", "LOST", "LATE", "OTHER", "REFUSE", "LOCK2", "RACE", "RACE2", "EXPIRED", "SUSPENDED"]) {
    await submit(page, "field.execution.create", "field.execution", work, { station, work, capability: "label.print/1" }, 0);
  }
  await signIn(page, "manager-1 · blank");
  const code = await issueFieldDaemonCode(page, "endpoint:" + endpoint);
  const home = mkdtempSync(join(tmpdir(), "actuator-"));
  const mode = join(home, "permit");
  const emitted: string[] = [];
  let tag = "", ready = false, refuse = false;
  const dispatch = async (work: string) => {
    const row = await operation(work);
    const runs = await hostJSON<{ records: { id: string; subject: string; state: string; revision: number }[] }>(page, "/v1/records/build.dispatch");
    return runs.records.find(x => x.subject === "field.execution/" + row?.id);
  };
  const bridge = createServer(socket => {
    socket.on("error", () => socket.destroy());
    let buffer = "";
    socket.on("data", chunk => {
      buffer += chunk.toString();
      while (buffer.includes("\n")) {
        const end = buffer.indexOf("\n");
        const frame = JSON.parse(buffer.slice(0, end));
        buffer = buffer.slice(end + 1);
        if (frame.prepare) {
          socket.write(JSON.stringify({ state: refuse ? "locked" : "ready", serial: frame.prepare }) + "\n");
          continue;
        }
        const { serial, work, source, capability, expires } = frame.execute;
        if (source !== "Port7" || capability !== "label.print/1" || Date.now() * 1000 >= expires || readFileSync(mode, "utf8") !== "ready") { socket.destroy(); return; }
        const bytes = Buffer.from(frame.body, "base64").toString();
        if (!bytes.includes("^FD" + serial + "^FS")) { socket.destroy(); return; }
        emitted.push(work);
        if (work === "LOST") { socket.destroy(); return; }
        if (work === id) tag = serial;
        socket.end(JSON.stringify({ state: "done", serial: work === "LATE" ? tag : serial }) + "\n");
      }
    });
  });
  await new Promise<void>(resolve => bridge.listen(0, "127.0.0.1", resolve));
  const addr = bridge.address();
  if (!addr || typeof addr === "string") throw Error("missing output controller");
  const start = () => {
    const proc = run(bin, ["execute", "-home", home, "-tenant", "blank", "-host", "http://127.0.0.1:" + process.env.PLATFORM_TRUNK_HOST_PORT,
      "-endpoint", "tcp://127.0.0.1:" + addr.port, "-protocol", "zpl", "-interlock", mode], { timeout: 60000 });
    proc.child.stdout!.on("data", data => { if (String(data).includes("paired")) ready = true; });
    const exit = proc.then(r => r.stderr, e => String(e.stderr));
    let diagnostics = "";
    proc.child.stderr!.on("data", data => diagnostics += String(data));
    return { proc, exit, diagnostics: () => diagnostics };
  };
  try {
    writeFileSync(mode, "locked");
    let terminal = start();
    const send = (value: string) => terminal.proc.child.stdin!.write(value + "\n");
    try {
      send(code);
      await expect.poll(() => ready).toBe(true);
      await expect(submit(page, "field.execution.take", "field.execution", "LOCKED", { endpoint, serial: "spoof" })).rejects.toThrow(/paired device channel/);
      await signIn(page, "admin-1 · blank");
      send("LOCKED");
      send("LOCK2");
      await waitFor("LOCK2", "void");
      await waitFor("LOCKED", "void");
      writeFileSync(mode, "busy");
      send("BUSY");
      await waitFor("BUSY", "void");
      writeFileSync(mode, "ready");
      refuse = true;
      send("REFUSE");
      await waitFor("REFUSE", "void");
      refuse = false;
      send(id);
      await waitFor(id, "done");
      expect(tag).toMatch(/^XR-[A-Z2-7]{20}$/);
      expect(emitted).toEqual([id]);
      await expect(submit(page, "inventory.dockvisit.handover", "inventory.dockvisit", id, { labelcode: tag })).rejects.toThrow();
      send(tag);
      await waitFor(id, "scanned");
      send("LOST");
      await expect.poll(() => emitted).toEqual([id, "LOST"]);
      await waitFor("LOST", "unknown");
      terminal.proc.child.kill("SIGKILL");
      await terminal.exit;
      terminal = start();
      send("OTHER");
      await waitFor("OTHER", "void");
      send("LOST");
      await expect.poll(terminal.diagnostics).toContain("not dispatched LOST");
      await restartHost("replay");
      expect((await operation("LOST"))?.state).toBe("unknown");
      expect(emitted).toEqual([id, "LOST"]);
      await expect.poll(async () => (await dispatch(id))?.state, { timeout: 9000 }).toBe("completed");
      await expect.poll(async () => (await dispatch("REFUSE"))?.state).toBe("cancelled");
      const uncertain = (await dispatch("LOST"))!;
      expect(uncertain.state).toBe("unknown");
      for (const outcome of ["retry", "retarget", "cancel", "complete"]) {
        await expect(submit(page, "build.dispatch.review", "build.dispatch", uncertain.id, { outcome, reason: "Not verified", target: "other" }, uncertain.revision)).rejects.toThrow();
      }
      await expect(async () => {
        await submit(page, "field.execution.inspect", "field.execution", "LOST", { found: true, serial: (await operation("LOST"))!.serial, reason: "Checked the physical item" });
      }).toPass({ timeout: 8500 });
      await waitFor("LOST", "done");
      send("LATE");
      await expect.poll(() => emitted).toEqual([id, "LOST", "LATE"]);
      await expect.poll(terminal.diagnostics).toContain("unknown LATE");
      await waitFor("LATE", "unknown");
      await expect.poll(async () => (await dispatch("LOST"))?.state, { timeout: 8000 }).toBe("completed");
      await expect(async () => {
        await submit(page, "field.execution.inspect", "field.execution", "LATE", { found: false, reason: "No item on the output tray" });
      }).toPass({ timeout: 8500 });
      await waitFor("LATE", "void");
      await expect.poll(async () => (await dispatch("LATE"))?.state).toBe("cancelled");
      const grant = JSON.parse(readFileSync(join(home, "link.json"), "utf8"));
      const channel = async (body: Record<string, unknown>) => fetch("http://127.0.0.1:" + process.env.PLATFORM_TRUNK_HOST_PORT + "/v1/field/channel", {
        method: "POST", headers: { Authorization: "Bearer " + grant.Token, "Platform-Tenant": "blank", "Content-Type": "application/json" }, body: JSON.stringify(body),
      });
      const release = (scan: string, age = 0) => channel({ kind: "take", scan, captured: (Date.now() - age) * 1000 });
      await release("EXPIRED", 6000);
      await waitFor("EXPIRED", "void");
      await submit(page, "field.endpoint.hold", "field.endpoint", endpoint, {});
      await release("SUSPENDED");
      await waitFor("SUSPENDED", "void");
      await submit(page, "field.endpoint.enable", "field.endpoint", endpoint, {});
      const pair = await Promise.all([release("RACE"), release("RACE2")]);
      const grants = await Promise.all(pair.map(async r => r.ok ? (await r.json()).serial : null));
      expect(grants.filter(Boolean)).toHaveLength(1);
      const [winner, loser] = grants[0] ? ["RACE", "RACE2"] : ["RACE2", "RACE"];
      await waitFor(winner, "unknown");
      await waitFor(loser, "void");
      expect((await release(winner)).ok).toBe(false);
      expect((await channel({ kind: "result", scan: winner, serial: tag, value: "done", reason: "late" })).ok).toBe(false);
      expect((await channel({ kind: "scan", scan: tag, serial: (await operation("LOST"))!.serial })).ok).toBe(false);
      expect(emitted).toEqual([id, "LOST", "LATE"]);
      return tag;
    } finally {
      terminal.proc.child.kill("SIGINT");
      const errors = await terminal.exit;
      if (!tag) console.log(errors.slice(-450));
    }
  } finally {
    bridge.close();
    rmSync(home, { recursive: true, force: true });
  }
}

if (packages) test("Meridian 15.5: partner second-brand station, shadow reconciliation, swap, clone and handover with zero platform or package edits", async ({ page }) => {
  test.setTimeout(300_000);
  const sql = async (query: string) => (await run("docker", [...JSON.parse(process.env.TRUNK_FIELD_PSQL!), query], { timeout: 10000 })).stdout.trim();
  const origin = "http://127.0.0.1:" + process.env.PLATFORM_TRUNK_HOST_PORT;
  const kg = (amount: string) => ({ amount, unit: "kg" });
  const workRoot = mkdtempSync(join(tmpdir(), "meridian-15-5-"));

  const selfTestOut = JSON.parse((await run(partnerBin, ["selftest"])).stdout);
  expect(selfTestOut).toMatchObject({ firmwareGate: true, rollbackGate: true });
  expect(selfTestOut.checks).toHaveLength(4);

  let sbiFirmware = "Minebea-Combics,FW 2.1.0";
  let sbiReading = "N +      0.00 kg";
  const sbiScale = createServer(socket => {
    socket.on("error", () => socket.destroy());
    let buf = "";
    socket.on("data", chunk => {
      buf += chunk.toString();
      while (buf.includes("\n")) {
        const idx = buf.indexOf("\n");
        const cmd = buf.slice(0, idx + 1);
        buf = buf.slice(idx + 1);
        if (cmd === "\x1bx9_\r\n") socket.write(sbiFirmware + "\r\n");
        else if (cmd === "\x1bP\r\n") socket.write(sbiReading + "\r\n");
        else socket.destroy();
      }
    });
  });

  let tsplStatus = "00";
  let tsplAckMode: "normal" | "drop" | "late" = "normal";
  let tsplLateSerial = "XR-OLDLATESERIAL00001";
  const tsplPrinted: string[] = [];
  const tsplPrinter = createServer(socket => {
    socket.on("error", () => socket.destroy());
    let buf = "";
    let barcode = "";
    socket.on("data", chunk => {
      buf += chunk.toString();
      while (buf.includes("\n")) {
        const idx = buf.indexOf("\n");
        const line = buf.slice(0, idx + 1);
        buf = buf.slice(idx + 1);
        if (line === "~!T\r\n") socket.write("TSC-TTP247,FW V7.32\r\n");
        else if (line === "~!S\r\n") socket.write(tsplStatus + "\r\n");
        else if (line.startsWith("BARCODE ")) {
          const parts = line.trim().split("\"");
          barcode = parts[parts.length - 2] ?? "";
        } else if (line.startsWith("PRINT ")) {
          tsplPrinted.push(barcode);
          if (tsplAckMode === "drop") { socket.destroy(); return; }
          socket.write("OK " + (tsplAckMode === "late" ? tsplLateSerial : barcode) + "\r\n");
        }
      }
    });
  });

  let dropNextCaptureAck = false;
  let captureDeliveries = 0;
  const proxy = proxyServer(async (req, res) => {
    const chunks: Buffer[] = [];
    for await (const part of req) chunks.push(part);
    const raw = Buffer.concat(chunks);
    const parsed = raw.length ? JSON.parse(raw.toString()) : {};
    if (parsed.kind === "measure.mass/1") captureDeliveries++;
    const reply = await fetch(origin + req.url, {
      method: "POST",
      body: raw,
      headers: { Authorization: req.headers.authorization ?? "", "Platform-Tenant": "blank", "Content-Type": "application/json" },
    });
    const text = await reply.text();
    if (reply.ok && parsed.kind === "measure.mass/1" && dropNextCaptureAck) {
      dropNextCaptureAck = false;
      res.destroy();
      return;
    }
    res.writeHead(reply.status).end(text);
  });

  await Promise.all([
    new Promise<void>(r => sbiScale.listen(0, "127.0.0.1", r)),
    new Promise<void>(r => tsplPrinter.listen(0, "127.0.0.1", r)),
    new Promise<void>(r => proxy.listen(0, "127.0.0.1", r)),
  ]);

  const children: { kill: () => void }[] = [];
  const startPartner = async (args: string[]) => {
    const proc = run(partnerBin, args, { timeout: 120_000 });
    const settled = proc.then(() => "", e => String(e));
    children.push({ kill: () => { proc.child.kill("SIGINT"); void settled; } });
    const addr = await new Promise<string>((resolve, reject) => {
      let out = "";
      proc.child.stdout!.on("data", d => {
        out += String(d);
        const m = out.match(/listening (\S+)/);
        if (m) resolve(m[1]);
      });
      proc.then(() => reject(new Error("partner exited early")), e => reject(e));
    });
    return { proc, endpoint: "tcp://" + addr };
  };

  try {
    const sbiAddr = sbiScale.address(), tsplAddr = tsplPrinter.address(), proxyAddr = proxy.address();
    if (!sbiAddr || typeof sbiAddr === "string" || !tsplAddr || typeof tsplAddr === "string" || !proxyAddr || typeof proxyAddr === "string") {
      throw new Error("missing simulated second-brand endpoints");
    }
    const sbiUpstream = "tcp://127.0.0.1:" + sbiAddr.port;
    const tsplUpstream = "tcp://127.0.0.1:" + tsplAddr.port;
    const proxyOrigin = "http://127.0.0.1:" + proxyAddr.port;

    const stateDir = join(workRoot, "partner-state");
    const profilePath = join(workRoot, "sbi-profile.json");
    const writeProfile = (pollMs: number) => writeFileSync(profilePath, JSON.stringify({
      role: "sbi", brand: "Minebea-Intec", source: "B2/scale", listen: "127.0.0.1:0",
      upstream: sbiUpstream, scaleUnit: "kg", pollMs, minFirmware: "2.2.0", maxFirmware: "3.0.0",
    }));
    writeProfile(15);
    await expect(run(partnerBin, ["activate", "-state", stateDir, "-profile", profilePath])).rejects.toThrow(/outside certified range/);
    sbiFirmware = "Minebea-Combics,FW 2.4.1";
    await run(partnerBin, ["activate", "-state", stateDir, "-profile", profilePath]);
    writeProfile(20);
    sbiFirmware = "Minebea-Combics,FW 3.1.0";
    await expect(run(partnerBin, ["activate", "-state", stateDir, "-profile", profilePath])).rejects.toThrow(/outside certified range/);
    sbiFirmware = "Minebea-Combics,FW 2.5.0";
    await run(partnerBin, ["activate", "-state", stateDir, "-profile", profilePath]);
    const rolled = JSON.parse((await run(partnerBin, ["rollback", "-state", stateDir])).stdout);
    expect(rolled).toMatchObject({ rolledBack: true, pollMs: 15, firmware: "2.5.0" });

    const sbiPartner1 = await startPartner(["sbi", "-upstream", sbiUpstream, "-source", "B2/scale", "-poll-ms", "15"]);
    const tsplPartner = await startPartner(["tspl", "-upstream", tsplUpstream, "-source", "B2/printer"]);

    const seqBeforeShadow = await sql("select max(seq) from journal where tenant='blank'");
    const shadowDir = join(workRoot, "shadow");
    const manualFile = join(workRoot, "manual.jsonl");
    writeFileSync(manualFile, [
      JSON.stringify({ scan: "P-SH-OK", netG: 1_000_000 }),
      JSON.stringify({ scan: "P-SH-VAR", netG: 1_000_000 }),
      JSON.stringify({ scan: "P-SH-DYN", netG: 1_000_000 }),
      JSON.stringify({ scan: "P-SH-MISS", netG: 500_000 }),
    ].join("\n") + "\n");
    await expect(run(bin, [
      "shadow", "-host", origin, "-station", "Z-DOCK-02", "-source", "B2/scale",
      "-model", "Minebea-Combics", "-firmware", "2.5.0", "-operator", "user-1", "-endpoint", sbiPartner1.endpoint,
    ])).rejects.toThrow(/forbids production/);

    const shadowFrames = ["N +   1000.00 kg", "N +    980.00 kg", "N +   1000.00   ", "N +    250.00 kg"];
    let shadowStep = -1;
    const shadowScanner = createServer(sock => {
      const scans = ["P-SH-OK", "P-SH-VAR", "P-SH-DYN", "P-SH-EXTRA"];
      let idx = 0;
      const pushNext = () => {
        if (idx >= scans.length) { sock.end(); return; }
        shadowStep = idx;
        sbiReading = shadowFrames[idx];
        sock.write(scans[idx++] + "\n");
        setTimeout(pushNext, 260);
      };
      pushNext();
    });
    await new Promise<void>(r => shadowScanner.listen(0, "127.0.0.1", r));
    try {
      const scAddr = shadowScanner.address();
      if (!scAddr || typeof scAddr === "string") throw new Error("no shadow scanner");
      const shadowOut = JSON.parse((await run(bin, [
        "shadow", "-home", shadowDir, "-station", "Z-DOCK-02", "-source", "B2/scale",
        "-model", "Minebea-Combics", "-firmware", "2.5.0", "-operator", "user-1",
        "-protocol", "driver/1", "-endpoint", sbiPartner1.endpoint,
        "-scanner", "tcp://127.0.0.1:" + scAddr.port,
        "-hold-ms", "80", "-gap-ms", "400", "-window-ms", "180", "-manual", manualFile,
      ])).stdout);
      expect(shadowStep).toBe(3);
      expect(shadowOut).toMatchObject({
        shadow: true, simulation: false, station: "Z-DOCK-02",
        matched: 1, variance: 1, rejected: 1, falsePositive: 1, missed: 1,
      });
      expect(shadowOut.medianHz).toBeGreaterThan(20);
      expect(await sql("select max(seq) from journal where tenant='blank'")).toBe(seqBeforeShadow);
    } finally {
      shadowScanner.close();
    }

    sbiReading = "N +      0.00 kg";
    const station2 = "Z-DOCK-02";
    const onboardingStart = performance.now();
    await signIn(page, "admin-1 · blank");
    await submit(page, "inventory.zone.create", "inventory.zone", station2, {
      title: station2, warehouse: "MAIN", frame: "warehouse-floor", minx: 30, miny: 0, maxx: 42, maxy: 10,
    }, 0);
    await submit(page, "field.station.create", "field.station", station2, {
      title: "Dock B · Second Brand", team: "Dock B crew", urgent: true, owner: "user-1", lead: "admin-1",
    }, 0);
    await submit(page, "field.binding.create", "field.binding", "SBI-1", {
      station: station2, source: "B2/scale", operatorid: "user-1", referenceg: 1000,
    }, 0);
    await submit(page, "field.binding.verify", "field.binding", "SBI-1", { zerog: 0, testg: 1000 });
    await submit(page, "field.endpoint.create", "field.endpoint", "TSPL-1", {
      station: station2, operatorid: "manager-1", device: "B2/printer", capability: "label.print/1",
    }, 0);

    await signIn(page, "user-1 · blank");
    const sbiCode1 = await issueFieldDaemonCode(page, "SBI-1");
    const sbiHome1 = join(workRoot, "sbi-1");
    const sbiDaemon1 = run(bin, [
      "serve", "-home", sbiHome1, "-host", proxyOrigin, "-tenant", "blank",
      "-protocol", "driver/1", "-endpoint", sbiPartner1.endpoint,
    ], { timeout: 120_000 });
    void sbiDaemon1.catch(() => "");
    children.push({ kill: () => sbiDaemon1.child.kill("SIGINT") });
    let sbi1Armed = 0;
    sbiDaemon1.child.stdout!.on("data", d => { if (String(d).includes("armed SBI-1")) sbi1Armed++; });
    sbiDaemon1.child.stdin!.write(sbiCode1 + "\n");

    await signIn(page, "manager-1 · blank");
    const tsplCode = await issueFieldDaemonCode(page, "endpoint:TSPL-1");
    const tsplHome = join(workRoot, "tspl-1");
    const interlockFile = join(workRoot, "interlock-b2");
    writeFileSync(interlockFile, "ready");
    let tsplPaired = false;
    let tsplStderr = "";
    const startTSPLActuator = () => {
      const proc = run(bin, [
        "execute", "-home", tsplHome, "-host", origin, "-tenant", "blank",
        "-protocol", "driver/1", "-endpoint", tsplPartner.endpoint, "-interlock", interlockFile,
      ], { timeout: 120_000 });
      proc.child.stdout!.on("data", d => { if (String(d).includes("paired")) tsplPaired = true; });
      proc.child.stderr!.on("data", d => { tsplStderr += String(d); });
      void proc.catch(() => "");
      return proc;
    };
    let tsplActuator = startTSPLActuator();
    children.push({ kill: () => tsplActuator.child.kill("SIGINT") });
    tsplActuator.child.stdin!.write(tsplCode + "\n");
    await expect.poll(() => sbi1Armed, { timeout: 10_000 }).toBeGreaterThanOrEqual(1);
    await expect.poll(() => tsplPaired, { timeout: 10_000 }).toBe(true);
    const onboardingMs = performance.now() - onboardingStart;
    expect(onboardingMs).toBeLessThan(300_000);

    await signIn(page, "admin-1 · blank");
    const visit1 = "DOCK-201";
    await submit(page, "inventory.dockvisit.create", "inventory.dockvisit", visit1, {
      title: "P-201", warehouse: "MAIN", declaredmass: kg("1000"),
    }, 0);
    await submit(page, "inventory.dockvisit.assignzone", "inventory.dockvisit", visit1, { zone: station2 });
    await submit(page, "inventory.dockvisit.manualverify", "inventory.dockvisit", visit1, { reason: "Second-brand dock arrival" });

    const findJob = async (workRef: string) =>
      (await hostJSON<{ records: { id: string; state: string; work: string; binding: string; mass?: { amount: string } }[] }>(
        page, "/v1/records/field.measurement?limit=50",
      )).records.find(r => r.work === workRef);
    await expect.poll(async () => (await findJob("inventory.dockvisit/" + visit1))?.state, { timeout: 10_000 }).toBe("waiting");
    const job201 = (await findJob("inventory.dockvisit/" + visit1))!;

    await page.goto("/field/field.station");
    const inspector = page.getByRole("complementary", { name: "Spatial subjects" });
    await expect(inspector.getByText("0 g", { exact: true }).first()).toBeVisible({ timeout: 8_000 });

    sbiDaemon1.child.stdin!.write("P-201\n");
    sbiReading = "N +   1000.00   ";
    await expect(inspector.getByText("1000000 g", { exact: true })).toBeVisible({ timeout: 8_000 });
    await expect(inspector.getByText("Reading changing", { exact: true })).toBeVisible();
    await new Promise(r => setTimeout(r, 450));
    expect((await findJob("inventory.dockvisit/" + visit1))?.state).toBe("waiting");

    const seqBeforeCapture = await sql("select max(seq) from journal where tenant='blank'");
    dropNextCaptureAck = true;
    captureDeliveries = 0;
    sbiReading = "N +   1000.00 kg";
    await expect.poll(() => captureDeliveries, { timeout: 10_000 }).toBeGreaterThanOrEqual(2);
    await expect.poll(() => readdirSync(join(sbiHome1, "pending")), { timeout: 10_000 }).toHaveLength(0);
    expect(await findJob("inventory.dockvisit/" + visit1)).toMatchObject({
      state: "captured", binding: "SBI-1", mass: { amount: "1000000" },
    });
    const captureJournalCount = await sql(
      `select count(*) from journal where tenant='blank' and seq>${seqBeforeCapture} and kind='accepted-result' and body::text like '%"${job201.id}"%'`,
    );
    expect(captureJournalCount).toBe("1");

    await submit(page, "inventory.dockvisit.checkmass", "inventory.dockvisit", visit1, { gross: kg("1020"), tare: kg("20") });
    const post201 = { on: "2026-12-17", clearingmass: kg("1000"), receivedmass: kg("1000") };
    await submit(page, "inventory.dockvisit.postunload", "inventory.dockvisit", visit1, post201);
    await expect(submit(page, "inventory.dockvisit.postunload", "inventory.dockvisit", visit1, post201)).rejects.toThrow();
    await submit(page, "inventory.dockvisit.requestlabel", "inventory.dockvisit", visit1, {});

    for (const extra of ["TSPL-HEAD", "TSPL-LOST", "TSPL-LATE"]) {
      await submit(page, "field.execution.create", "field.execution", extra, {
        station: station2, work: extra, capability: "label.print/1",
      }, 0);
    }
    const execState = async (work: string) =>
      (await hostJSON<{ records: { id: string; work: string; state: string; serial: string }[] }>(
        page, "/v1/records/field.execution?limit=50",
      )).records.find(r => r.work === work);
    await expect.poll(async () => (await execState(visit1))?.state, { timeout: 8_000 }).toBe("requested");

    tsplStatus = "01";
    tsplActuator.child.stdin!.write("TSPL-HEAD\n");
    await expect.poll(async () => (await execState("TSPL-HEAD"))?.state, { timeout: 8_000 }).toBe("void");
    expect(tsplPrinted).toHaveLength(0);

    tsplStatus = "00";
    tsplAckMode = "drop";
    tsplActuator.child.stdin!.write("TSPL-LOST\n");
    await expect.poll(async () => (await execState("TSPL-LOST"))?.state, { timeout: 8_000 }).toBe("unknown");
    expect(tsplPrinted).toHaveLength(1);
    const lostSerial = (await execState("TSPL-LOST"))!.serial;
    tsplActuator.child.kill("SIGKILL");
    await tsplActuator.catch(() => "");
    tsplAckMode = "normal";
    tsplActuator = startTSPLActuator();
    children.push({ kill: () => tsplActuator.child.kill("SIGINT") });
    tsplActuator.child.stdin!.write("TSPL-LOST\n");
    await expect.poll(() => tsplStderr).toContain("not dispatched TSPL-LOST");
    expect(tsplPrinted).toHaveLength(1);
    await expect(async () => {
      await submit(page, "field.execution.inspect", "field.execution", "TSPL-LOST", {
        found: true, serial: lostSerial, reason: "Verified physical TSPL2 label on tray",
      });
    }).toPass({ timeout: 8_500 });
    await expect.poll(async () => (await execState("TSPL-LOST"))?.state).toBe("done");

    tsplAckMode = "late";
    tsplLateSerial = lostSerial;
    tsplActuator.child.stdin!.write("TSPL-LATE\n");
    await expect.poll(async () => (await execState("TSPL-LATE"))?.state, { timeout: 8_000 }).toBe("unknown");
    await expect(async () => {
      await submit(page, "field.execution.inspect", "field.execution", "TSPL-LATE", {
        found: false, reason: "Late foreign receipt rejected; no label printed for TSPL-LATE",
      });
    }).toPass({ timeout: 8_500 });
    await expect.poll(async () => (await execState("TSPL-LATE"))?.state).toBe("void");

    tsplAckMode = "normal";
    tsplActuator.child.stdin!.write(visit1 + "\n");
    await expect.poll(async () => (await execState(visit1))?.state, { timeout: 8_000 }).toBe("done");
    const label201 = (await execState(visit1))!.serial;
    expect(label201).toMatch(/^XR-[A-Z2-7]{20}$/);
    tsplActuator.child.stdin!.write(label201 + "\n");
    await expect.poll(async () => (await execState(visit1))?.state, { timeout: 8_000 }).toBe("scanned");
    await submit(page, "inventory.dockvisit.handover", "inventory.dockvisit", visit1, { labelcode: label201 });

    for (const bnd of ["BND-BEFORE", "BND-EXACT", "BND-AFTER"]) {
      await submit(page, "field.measurement.create", "field.measurement", bnd, {
        station: station2, work: "boundary/" + bnd, scan: bnd,
      }, 0);
    }
    await new Promise(r => setTimeout(r, 500));

    const swapStart = performance.now();
    sbiDaemon1.child.kill("SIGINT");
    await sbiDaemon1.catch(() => "");
    await submit(page, "field.binding.retire", "field.binding", "SBI-1", {});
    const toMicrosCeil = (iso: string) => {
      const [head, frac = ""] = iso.replace(/Z$/, "").split(".");
      const bump = Number(frac.slice(6).padEnd(3, "0")) > 0 ? 1 : 0;
      return Date.parse(head + "Z") * 1000 + Number(frac.padEnd(6, "0").slice(0, 6)) + bump;
    };
    const retired1 = (await hostJSON<{ record: { validfrom: string; validuntil: string } }>(page, "/v1/records/field.binding/SBI-1")).record;
    const untilUS = toMicrosCeil(retired1.validuntil);

    await submit(page, "field.binding.create", "field.binding", "SBI-2", {
      station: station2, source: "B2/scale-2", operatorid: "user-1", referenceg: 1000,
    }, 0);
    await submit(page, "field.binding.verify", "field.binding", "SBI-2", { zerog: 0, testg: 1000 });
    const active2 = (await hostJSON<{ record: { validfrom: string } }>(page, "/v1/records/field.binding/SBI-2")).record;
    const from2US = toMicrosCeil(active2.validfrom);

    sbiReading = "N +      0.00 kg";
    const sbiPartner2 = await startPartner(["sbi", "-upstream", sbiUpstream, "-source", "B2/scale-2", "-poll-ms", "15"]);
    await signIn(page, "user-1 · blank");
    const sbiCode2 = await issueFieldDaemonCode(page, "SBI-2");
    const sbiHome2 = join(workRoot, "sbi-2");
    const sbiDaemon2 = run(bin, [
      "serve", "-home", sbiHome2, "-host", origin, "-tenant", "blank",
      "-protocol", "driver/1", "-endpoint", sbiPartner2.endpoint,
    ], { timeout: 120_000 });
    void sbiDaemon2.catch(() => "");
    children.push({ kill: () => sbiDaemon2.child.kill("SIGINT") });
    let sbi2Armed = 0;
    sbiDaemon2.child.stdout!.on("data", d => { if (String(d).includes("armed SBI-2")) sbi2Armed++; });
    sbiDaemon2.child.stdin!.write(sbiCode2 + "\n");
    await expect.poll(() => sbi2Armed, { timeout: 10_000 }).toBeGreaterThanOrEqual(1);
    const swapMs = performance.now() - swapStart;
    expect(swapMs).toBeLessThan(120_000);

    const link1 = JSON.parse(readFileSync(join(sbiHome1, "link.json"), "utf8"));
    const link2 = JSON.parse(readFileSync(join(sbiHome2, "link.json"), "utf8"));
    const postCapture = (token: string, job: string, scan: string, started: number, captured: number) =>
      fetch(origin + "/v1/field/channel", {
        method: "POST",
        headers: { Authorization: "Bearer " + token, "Platform-Tenant": "blank", "Content-Type": "application/json" },
        body: JSON.stringify({ kind: "measure.mass/1", job, scan, first: 1, last: 20, started, captured, value: "1000000" }),
      });

    expect((await postCapture(link1.Token, "BND-BEFORE", "BND-BEFORE", untilUS - 400_000, untilUS - 50_000)).ok).toBe(true);
    expect((await postCapture(link1.Token, "BND-EXACT", "BND-EXACT", untilUS - 350_000, untilUS)).ok).toBe(false);
    await new Promise(r => setTimeout(r, 450));
    expect((await postCapture(link2.Token, "BND-EXACT", "BND-EXACT", from2US, from2US + 350_000)).ok).toBe(true);
    expect((await postCapture(link2.Token, "BND-AFTER", "BND-AFTER", from2US + 50_000, from2US + 400_000)).ok).toBe(true);

    await signIn(page, "admin-1 · blank");
    const measRecord = async (k: string) =>
      (await hostJSON<{ record: { state: string; binding: string } }>(page, "/v1/records/field.measurement/" + k)).record;
    expect(await measRecord("BND-BEFORE")).toMatchObject({ state: "captured", binding: "SBI-1" });
    expect(await measRecord("BND-EXACT")).toMatchObject({ state: "captured", binding: "SBI-2" });
    expect(await measRecord("BND-AFTER")).toMatchObject({ state: "captured", binding: "SBI-2" });

    const visit2 = "DOCK-202";
    await submit(page, "inventory.dockvisit.create", "inventory.dockvisit", visit2, {
      title: "P-202", warehouse: "MAIN", declaredmass: kg("1000"),
    }, 0);
    await submit(page, "inventory.dockvisit.assignzone", "inventory.dockvisit", visit2, { zone: station2 });
    await submit(page, "inventory.dockvisit.manualverify", "inventory.dockvisit", visit2, { reason: "Replacement SBI-2 weighment" });
    await expect.poll(async () => (await findJob("inventory.dockvisit/" + visit2))?.state, { timeout: 10_000 }).toBe("waiting");
    await new Promise(r => setTimeout(r, 1100));
    sbiDaemon2.child.stdin!.write("P-202\n");
    sbiReading = "N +   1000.00 kg";
    await expect.poll(async () => (await findJob("inventory.dockvisit/" + visit2))?.state, { timeout: 10_000 }).toBe("captured");
    const job202 = (await findJob("inventory.dockvisit/" + visit2))!;
    expect(job202.binding).toBe("SBI-2");

    await submit(page, "inventory.dockvisit.checkmass", "inventory.dockvisit", visit2, { gross: kg("1020"), tare: kg("20") });
    await signIn(page, "user-1 · blank");
    await submit(page, "field.incident.create", "field.incident", "INC-980", {
      reason: "variance", binding: "SBI-2", job: job202.id, occurred: new Date().toISOString(),
    }, 0);
    const uploaded = await page.request.post("/v1/files?name=reweigh-980.png", {
      headers: { ...(await sessionHeaders(page)), "Content-Type": "image/png" },
      data: await page.screenshot(),
    });
    expect(uploaded.status()).toBe(200);
    await submit(page, "files.file.attach", "files.file", "PHOTO-980", { ...(await uploaded.json()), target: "field.incident/INC-980" }, 0);
    await submit(page, "field.incident.inspect", "field.incident", "INC-980", { photo: "PHOTO-980", repeated: kg("980") });
    await signIn(page, "admin-1 · blank");
    await submit(page, "field.incident.verify", "field.incident", "INC-980", { resolution: "Confirmed 980.00 kg net (-20.00 kg moisture loss)" });

    await expect(submit(page, "inventory.dockvisit.postunload", "inventory.dockvisit", visit2, post201)).rejects.toThrow(/outstanding measurement/);
    await expect(submit(page, "inventory.dockvisit.reviewmass", "inventory.dockvisit", visit2, {
      gross: kg("1020"), tare: kg("20"), massreason: "Attempt stale 1000 kg override",
    })).rejects.toThrow(/outstanding measurement/);
    await submit(page, "inventory.dockvisit.reviewmass", "inventory.dockvisit", visit2, {
      gross: kg("1000"), tare: kg("20"), massreason: "Adopted supervisor-verified 980.00 kg reweigh",
    });
    await submit(page, "inventory.dockvisit.postunload", "inventory.dockvisit", visit2, {
      on: "2026-12-17", clearingmass: kg("980"), receivedmass: kg("980"),
    });

    sbiReading = "N +      0.00 kg";
    const station3 = "Z-DOCK-03";
    const cloneStart = performance.now();
    await submit(page, "inventory.zone.create", "inventory.zone", station3, {
      title: station3, warehouse: "MAIN", frame: "warehouse-floor", minx: 45, miny: 0, maxx: 57, maxy: 10,
    }, 0);
    await submit(page, "field.station.create", "field.station", station3, {
      title: "Dock C · Cloned Station", team: "Dock C crew", urgent: false, owner: "user-1", lead: "admin-1",
    }, 0);
    await submit(page, "field.binding.create", "field.binding", "SBI-3", {
      station: station3, source: "B3/scale", operatorid: "user-1", referenceg: 1000,
    }, 0);
    await submit(page, "field.binding.verify", "field.binding", "SBI-3", { zerog: 0, testg: 1000 });
    const sbiPartner3 = await startPartner(["sbi", "-upstream", sbiUpstream, "-source", "B3/scale", "-poll-ms", "15"]);
    await signIn(page, "user-1 · blank");
    const sbiCode3 = await issueFieldDaemonCode(page, "SBI-3");
    const sbiDaemon3 = run(bin, [
      "serve", "-home", join(workRoot, "sbi-3"), "-host", origin, "-tenant", "blank",
      "-protocol", "driver/1", "-endpoint", sbiPartner3.endpoint,
    ], { timeout: 120_000 });
    void sbiDaemon3.catch(() => "");
    children.push({ kill: () => sbiDaemon3.child.kill("SIGINT") });
    let sbi3Armed = 0;
    sbiDaemon3.child.stdout!.on("data", d => { if (String(d).includes("armed SBI-3")) sbi3Armed++; });
    sbiDaemon3.child.stdin!.write(sbiCode3 + "\n");
    await expect.poll(() => sbi3Armed, { timeout: 10_000 }).toBeGreaterThanOrEqual(1);
    const cloneMs = performance.now() - cloneStart;
    expect(cloneMs).toBeLessThan(60_000);

    await signIn(page, "admin-1 · blank");
    await restartHost("replay");
    const final201 = (await hostJSON<{ record: { state: string; labelcode: string; acceptedmass: { amount: string } } }>(
      page, "/v1/records/inventory.dockvisit/" + visit1,
    )).record;
    const final202 = (await hostJSON<{ record: { state: string; acceptedmass: { amount: string } } }>(
      page, "/v1/records/inventory.dockvisit/" + visit2,
    )).record;
    expect(final201).toMatchObject({ state: "handedover", labelcode: label201, acceptedmass: { amount: "1000" } });
    expect(final202).toMatchObject({ state: "unloaded", acceptedmass: { amount: "980" } });
  } finally {
    for (const c of children) { try { c.kill(); } catch {} }
    proxy.close();
    sbiScale.close();
    tsplPrinter.close();
    rmSync(workRoot, { recursive: true, force: true });
  }
});

if (packages) test("Meridian 15.6: native Data/Logic/Operations IoT devices, multi-printer FIFO dispatches, 1-to-many process automation, MES station interlock and AGV putaway", async ({ page }) => {
  test.setTimeout(240_000);
  const sql = async (query: string) => (await run("docker", [...JSON.parse(process.env.TRUNK_FIELD_PSQL!), query], { timeout: 10000 })).stdout.trim();

  // 1. Personal avatar menu no longer hides platform-level devices; legacy ?settings=field redirects cleanly to /data/devices.
  await signIn(page, "admin-1 · blank");
  await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "build", role: "builder" });
  await page.goto("/inventory/inventory.dockvisit?settings=field");
  await expect(page).toHaveURL(/\/data\/devices$/);
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Field devices", exact: true })).toHaveCount(0);
  await page.keyboard.press("Escape");

  // Register shared printers, warehouse scale and environmental sensor under Data -> Devices; verify multi-printer FIFO dispatches & native 1-to-many process automation.
  await submit(page, "build.device.create", "build.device", "DEV-ASSY-PRT", {
    name: "printerassy01", title: "Assembly Line Printer 01", area: "Assembly Line 1", category: "printer", protocol: "ipp",
  }, 0);
  await submit(page, "build.device.create", "build.device", "DEV-QC-PRT", {
    name: "printerqc01", title: "QC Label Printer 01", area: "QC Lab", category: "printer", protocol: "tspl2",
  }, 0);
  await submit(page, "build.device.create", "build.device", "DEV-WH-SCALE", {
    name: "scalewh01", title: "Warehouse Scale 01", area: "Receiving Dock", category: "meter", protocol: "sbi",
    dimension: "mass", unit: "kg",
  }, 0);
  await submit(page, "build.device.create", "build.device", "DEV-ASSY-ENV", {
    name: "sensorenv01", title: "Assembly Temp Sensor 01", area: "Assembly Line 1", category: "sensor", protocol: "mqtt_http",
    dimension: "temperature", unit: "C",
  }, 0);
  await submit(page, "build.device.enqueue", "build.device", "DEV-ASSY-PRT", {
    devices: ["DEV-ASSY-PRT", "DEV-QC-PRT"], kind: "document", title: "Customer Demand #301", copies: 1,
  });
  await submit(page, "build.process.create", "build.process", "AUTO-ENV-ALERT", {
    name: "envoverheatalert", title: "Assembly Overheat Multi-Dispatch", kind: "automation", object: "build.device", repeat: true,
    trigger: {
      op: "and", kind: "boolean", args: [
        { op: "=", kind: "boolean", args: [{ kind: "json", ref: "subject.name" }, { kind: "json", lit: { value: "sensorenv01" } }] },
        { op: ">", kind: "boolean", args: [{ kind: "json", ref: "subject.lastNumericValue" }, { kind: "json", lit: { value: 35 } }] },
      ],
    },
    steps: [{
      name: "fanoutalert", kind: "action", act: "build.device.enqueue",
      target: { source: "literal", value: "DEV-ASSY-PRT" },
      inputs: {
        devices: { source: "literal", value: ["DEV-ASSY-PRT", "DEV-QC-PRT"] },
        kind: { source: "literal", value: "document" },
        title: { source: "literal", value: "Assembly High Temp Alert" },
      },
    }],
  }, 0);
  await submit(page, "build.process.publish", "build.process", "AUTO-ENV-ALERT", {});
  const sigAns = await hostJSON<{ sampleSeq: number }>(page, "/v1/devices/DEV-ASSY-ENV/ingest", { value: "38.2", unit: "C", stable: true });
  expect(sigAns.sampleSeq).toBe(1);
  await expect.poll(async () => {
    const pageData = await hostJSON<{ records: { device?: string; title?: string }[] }>(page, "/v1/records/build.dispatch?limit=50");
    return pageData.records.filter(r => r.title === "Assembly High Temp Alert").length;
  }, { timeout: 10_000 }).toBe(2);

  await page.reload();
  await expect(page.getByText("Assembly Line Printer 01", { exact: true }).first()).toBeVisible();
  await page.goto("/operations/dispatches");
  await expect(page.getByText("Customer Demand #301", { exact: false }).first()).toBeVisible();
  await page.goto("/ontology/automations");
  await expect(page.getByText("Assembly Overheat Multi-Dispatch", { exact: true }).first()).toBeVisible();

  // 2. Install discrete-manufacturing & bind station.pass/1 + material.move/1.
  const dmBytes = readFileSync(join(packages, "discrete-manufacturing.json"));
  const { version: dmVersion } = JSON.parse(dmBytes.toString());
  const { digest: dmDigest } = await hostJSON<{ digest: string }>(page, "/v1/packages/inspect", {
    contentBase64: dmBytes.toString("base64"), expectedSha256: createHash("sha256").update(dmBytes).digest("hex"),
  });
  const dmAdded = await submit(page, "platform.package.import", "platform.package", "discrete-manufacturing", {
    id: "discrete-manufacturing", digest: dmDigest,
  }, 0);
  await submit(page, "platform.package.install", "platform.package", "discrete-manufacturing", {
    id: "discrete-manufacturing", version: dmVersion,
  }, dmAdded.record.revision);
  await expect.poll(
    async () => (await hostJSON<{ ready: boolean }>(page, "/v1/packages/discrete-manufacturing/readiness?version=" + dmVersion)).ready,
    { timeout: 60_000 },
  ).toBe(true);

  for (const [member, app, role] of [
    ["admin-1", "discretemfg", "supervisor"],
    ["admin-1", "discretemfg", "planner"],
    ["admin-1", "field", "operator"],
  ]) {
    await submit(page, "platform.member.grant", "platform.member", member, { app, role });
  }
  for (const contract of ["station.pass/1", "material.move/1"]) {
    await submit(page, "platform.protocol.bind", "platform.protocol", contract, { provider: "build" });
  }

  // 3. MES Station Pass-Through & Torque Interlock.
  const mesStation = "Z-LINE-01";
  await submit(page, "field.station.create", "field.station", mesStation, {
    title: "Assembly Torque Station 01", team: "Line 1 crew", urgent: true, owner: "user-1", lead: "admin-1",
  }, 0);
  await submit(page, "discretemfg.workcenter.create", "discretemfg.workcenter", "WC-ASSY-01", {
    title: "Servo Drive Torque Cell 01", code: "WC-ASSY-01", dailyhours: 16,
  }, 0);
  await submit(page, "discretemfg.bom.create", "discretemfg.bom", "BOM-DRIVE-01", {
    title: "Servo Drive Assembly BOM", productcode: "FG-SERVO-01", componentcode: "MAT-ROTOR-01",
    baseqty: 1, setupallowance: 0, scraprate: 0,
  }, 0);
  await submit(page, "discretemfg.bom.activate", "discretemfg.bom", "BOM-DRIVE-01", {});
  await submit(page, "discretemfg.workorder.create", "discretemfg.workorder", "WO-MES-01", {
    title: "Servo Drive Lot 2026-12", bom: "BOM-DRIVE-01", workcenter: "WC-ASSY-01",
    orderqty: 1, scraprate: 0, prioritytier: "expedite", ordersource: "direct",
  }, 0);
  await submit(page, "discretemfg.workorder.schedule", "discretemfg.workorder", "WO-MES-01", {
    workcenter: "WC-ASSY-01", scheduleddate: "2026-12-18",
  });
  await submit(page, "discretemfg.workorder.armstation", "discretemfg.workorder", "WO-MES-01", {
    station: mesStation, serial: "SN-DRV-0001",
  });

  const passId = "PASS-WO-MES-01";
  await expect.poll(
    async () => (await hostJSON<{ record?: { state: string } }>(page, "/v1/records/field.stationpass/" + passId).catch(() => ({ record: undefined }))).record?.state,
    { timeout: 10_000 },
  ).toBe("waiting");
  await expect(submit(page, "discretemfg.workorder.complete", "discretemfg.workorder", "WO-MES-01", {})).rejects.toThrow(/interlock must pass/);
  await submit(page, "field.stationpass.check", "field.stationpass", passId, {
    scan: "SN-DRV-0001", passed: false, metric: "11.1 N·m", reason: "Torque below 12.0 N·m spec",
  });
  expect((await hostJSON<{ record: { state: string } }>(page, "/v1/records/field.stationpass/" + passId)).record.state).toBe("interlocked");
  await submit(page, "field.stationpass.check", "field.stationpass", passId, {
    scan: "SN-DRV-0001", passed: true, metric: "12.6 N·m", reason: "Re-torqued within spec",
  });
  await submit(page, "discretemfg.workorder.complete", "discretemfg.workorder", "WO-MES-01", {});
  expect((await hostJSON<{ record: { state: string } }>(page, "/v1/records/discretemfg.workorder/WO-MES-01")).record.state).toBe("completed");

  // 4. External RCS HTTP integration + live AGV 2D floor pose + conserved storage-zone putaway.
  const rcsTasks: { path: string; body: string }[] = [];
  const rcsServer = proxyServer(async (req, res) => {
    const chunks: Buffer[] = [];
    for await (const chunk of req) chunks.push(chunk);
    const body = Buffer.concat(chunks).toString();
    if (req.method === "POST" && req.url === "/rcs/tasks") {
      rcsTasks.push({ path: req.url, body });
      res.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify({ accepted: true, taskId: "RCS-9001" }));
      return;
    }
    res.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify({ status: "ok" }));
  });
  await new Promise<void>(r => rcsServer.listen(0, "127.0.0.1", r));

  try {
    const rcsAddr = rcsServer.address();
    if (!rcsAddr || typeof rcsAddr === "string") throw new Error("missing mock RCS server port");
    const connections = await hostJSON<{ records: { name: string; id: string }[] }>(page, "/v1/records/build.connection");
    const rcsConn = connections.records.find(c => c.name === "rcsbridge")!;
    await submit(page, "build.connection.configure", "build.connection", rcsConn.id, {
      address: "http://127.0.0.1:" + rcsAddr.port, allowPrivate: true,
    });
    await submit(page, "build.connection.check", "build.connection", rcsConn.id, {});
    await expect.poll(
      async () => (await hostJSON<{ record: { state: string } }>(page, "/v1/records/build.connection/" + rcsConn.id)).record.state,
      { timeout: 10_000 },
    ).toBe("ready");

    const storageZone = "Z-STORAGE-A1";
    await submit(page, "inventory.zone.create", "inventory.zone", storageZone, {
      title: storageZone, warehouse: "MAIN", frame: "warehouse-floor", minx: 60, miny: 0, maxx: 75, maxy: 12,
    }, 0);
    await submit(page, "inventory.dockvisit.requestputaway", "inventory.dockvisit", "DOCK-201", {
      targetzone: storageZone,
    });

    const moveId = "MOVE-DOCK-201";
    await expect.poll(
      async () => (await hostJSON<{ record?: { state: string } }>(page, "/v1/records/field.transport/" + moveId).catch(() => ({ record: undefined }))).record?.state,
      { timeout: 10_000 },
    ).toBe("requested");
    await submit(page, "field.transport.dispatchrcs", "field.transport", moveId, { agv: "AGV-01" });
    await expect.poll(() => rcsTasks.length, { timeout: 10_000 }).toBe(1);

    const seqBeforePose = await sql("select max(seq) from journal where tenant='blank'");
    await hostJSON(page, "/v1/observations/build/agvpose/samples", {
      samples: [{
        device: "AGV-01",
        at: new Date().toISOString(),
        receivedAt: new Date().toISOString(),
        value: { frame: "warehouse-floor", x: 48.5, y: 6.0, accuracy: 0.2 },
      }],
    });
    expect(await sql("select max(seq) from journal where tenant='blank'")).toBe(seqBeforePose);

    await submit(page, "field.transport.confirmarrival", "field.transport", moveId, {
      carrier: "P-201", tozone: storageZone, receipt: "RCS-9001",
    });
    await submit(page, "inventory.dockvisit.completeputaway", "inventory.dockvisit", "DOCK-201", {
      on: "2026-12-18",
    });

    await restartHost("replay");
    const putawayVisit = (await hostJSON<{ record: { state: string; targetzone: string } }>(page, "/v1/records/inventory.dockvisit/DOCK-201")).record;
    expect(putawayVisit).toMatchObject({ state: "putaway", targetzone: storageZone });
  } finally {
    rcsServer.close();
  }
});
