#!/usr/bin/env node
import http from "node:http";
import https from "node:https";
import os from "node:os";
import { createGunzip } from "node:zlib";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { performance } from "node:perf_hooks";
import { Worker, isMainThread, parentPort, workerData } from "node:worker_threads";
import { coreSuite, packageInput, seedPackageRequest } from "./package-fixtures.mjs";

const base = new URL(process.env.PLATFORM_LOAD_BASE ?? "http://127.0.0.1:20296");
const tenant = process.env.PLATFORM_LOAD_TENANT;
const directory = resolve(process.env.PLATFORM_LOAD_OUTPUT ?? ".build/load/latest");
const users = (process.env.PLATFORM_LOAD_USERS ?? "500,1000,5000").split(",").map(Number);
const rows = Number(process.env.PLATFORM_LOAD_ROWS ?? 10000);
const duration = Number(process.env.PLATFORM_LOAD_DURATION ?? 60);
const interval = Number(process.env.PLATFORM_LOAD_INTERVAL ?? 30);
const requestTimeout = Number(process.env.PLATFORM_LOAD_TIMEOUT ?? 30000);
const withCoreSuite = process.env.PLATFORM_LOAD_CORE_SUITE === "1";
const maxListP99Ms = process.env.PLATFORM_LOAD_LIST_P99_MAX_MS ? Number(process.env.PLATFORM_LOAD_LIST_P99_MAX_MS) : null;
const databaseLabel = process.env.PLATFORM_LOAD_DATABASE_LABEL ?? "isolated PostgreSQL after restart";
if (!tenant || !users.length || users.some(n => !Number.isInteger(n) || n < 1 || n > 5000) || !Number.isInteger(rows) || rows < 2 || rows > 100000 || !Number.isFinite(duration) || duration <= 0 || !Number.isFinite(interval) || interval <= 0) {
  throw Error("Set PLATFORM_LOAD_TENANT and valid users (1–5000), rows (2–100000), duration and interval");
}
await mkdir(directory, { recursive: true });
const transport = base.protocol === "https:" ? https : http;
const agent = new transport.Agent({ keepAlive: true, maxSockets: 256, maxFreeSockets: 32 });
const fixturePath = join(directory, "fixture.json");
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
const userSubject = i => `load${String(i + 1).padStart(5, "0")}`;
const rowID = i => `r${String(i).padStart(6, "0")}`;
const epoch = () => performance.timeOrigin + performance.now();
let measured;
let administrator;
let schemas = new Map();
let sequence = 0;
let editBase = 2;

function request(path, subject = "loadadmin", body, extraHeaders = {}, recordMeasurement = true, timeoutOverride = requestTimeout) {
  const started = performance.now();
  const data = body === undefined ? undefined : JSON.stringify(body);
  return new Promise((resolve, reject) => {
    const headers = { Authorization: `Bearer ${subject}`, "Platform-Tenant": tenant, "Accept-Language": "en", "Accept-Encoding": "gzip", ...extraHeaders };
    if (data !== undefined) Object.assign(headers, { "Content-Type": "application/json", "Content-Length": Buffer.byteLength(data) });
    const req = transport.request(new URL(path, base), { method: data === undefined ? "GET" : "POST", headers, agent }, res => {
      const chunks = [], body = res.headers["content-encoding"] === "gzip" ? res.pipe(createGunzip()) : res;
      body.on("data", chunk => chunks.push(chunk));
      body.on("error", reject);
      body.on("end", () => {
        const elapsed = performance.now() - started;
        if (measured && recordMeasurement) {
          measured.http.latencies.push(elapsed);
          measured.http.statuses[res.statusCode] = (measured.http.statuses[res.statusCode] ?? 0) + 1;
        }
        const raw = Buffer.concat(chunks).toString();
        let value;
        try { value = JSON.parse(raw); } catch { reject(Error(`${path}: HTTP ${res.statusCode}, invalid JSON`)); return; }
        if (res.statusCode < 200 || res.statusCode >= 300 || value.error) {
          reject(Error(`${path}: HTTP ${res.statusCode}: ${JSON.stringify(value.error ?? value).slice(0, 400)}`));
          return;
        }
        resolve(value);
      });
    });
    req.setTimeout(timeoutOverride, () => req.destroy(Error(`request timeout on ${path} after ${timeoutOverride}ms`)));
    req.on("error", error => {
      if (measured && recordMeasurement) measured.http.errors[error.code ?? error.message] = (measured.http.errors[error.code ?? error.message] ?? 0) + 1;
      reject(error);
    });
    req.end(data);
  });
}

async function submit(type, id, action, payload, revision, recordMeasurement = true, subject = "loadadmin", timeoutOverride = requestTimeout) {
  const name = `${type}.${action}`;
  if (revision === undefined) revision = action === "create" ? 0 : (await request(`/v1/records/${type}/${encodeURIComponent(id)}`, "loadadmin", undefined, {}, recordMeasurement, timeoutOverride)).record.revision;
  const version = schemas.get(name);
  const submission = {
    tenantId: tenant, principalId: subject === "loadadmin" ? administrator.principalId : subject, authority: type.startsWith("platform.") ? "platform" : "build", target: { type, id },
    schema: { name, version: version?.family ?? 1 },
    idempotencyKey: `load-${Date.now()}-${sequence++}`, payload: Buffer.from(JSON.stringify(payload)).toString("base64"),
  };
  if (revision !== null) submission.expectedRevision = revision;
  const result = await request("/v1/submissions", subject, submission, version ? { "Platform-Schema-Version": version.version } : {}, recordMeasurement, timeoutOverride);
  if (!result.record?.changeId) throw Error(`${name}: missing accepted change`);
  return result;
}

async function installCoreSuite() {
  schemas = new Map((await request("/v1/actions")).map(action => [action.schema, action.schemaVersion]));
  for (const name of coreSuite) {
    const pkgStart = performance.now();
    const entry = packageInput(name);
    const req = seedPackageRequest(name);
    const inspected = await request("/v1/packages/inspect", "loadadmin", req, {}, false, 120000);
    if (!inspected?.digest) throw Error(`inspect ${entry.id}: missing digest`);
    let revision = 0;
    try {
      const existing = await request(`/v1/records/platform.package/${encodeURIComponent(entry.id)}`, "loadadmin", undefined, {}, false, 120000);
      revision = existing?.record?.revision ?? 0;
    } catch {}
    const imported = await submit("platform.package", entry.id, "import", { id: entry.id, digest: inspected.digest }, revision, false, "loadadmin", 120000);
    await submit("platform.package", entry.id, "install", { id: entry.id, version: entry.version }, imported.record.revision, false, "loadadmin", 120000);
    const deadline = performance.now() + 180000;
    for (;;) {
      const readiness = await request(`/v1/packages/${encodeURIComponent(entry.id)}/readiness?version=${encodeURIComponent(entry.version)}`, "loadadmin", undefined, {}, false, 120000);
      if (readiness?.ready) break;
      if (performance.now() > deadline) throw Error(`package ${entry.id}@${entry.version} did not become ready`);
      await delay(150);
    }
    process.stdout.write(`Installed ${entry.id}@${entry.version} in ${((performance.now() - pkgStart) / 1000).toFixed(2)}s\n`);
  }
  schemas = new Map((await request("/v1/actions")).map(action => [action.schema, action.schemaVersion]));
  const grants = [
    ["geo", "user"], ["party", "user"], ["uom", "user"], ["item", "steward"],
    ["crm", "salesmanager"], ["sales", "manager"], ["purchasing", "manager"], ["inventory", "keeper"],
    ["quality", "manager"], ["manufacturing", "manager"], ["accounting", "manager"], ["hr", "hradmin"],
    ["assets", "custodian"], ["projects", "manager"], ["helpdesk", "supervisor"], ["helpdesk", "agent"],
  ];
  for (const [app, role] of grants) {
    await submit("platform.member", administrator.principalId, "grant", { app, role }, null, false, "loadadmin", 120000);
  }
  for (const contract of ["stock.post/1", "stock.reserve/1", "stock.close/1", "stock.balance/1", "gl.post/1", "demand.plan/1", "supply.order/1", "supply.requisition/1"]) {
    await submit("platform.protocol", contract, "bind", { provider: "build" }, null, false, "loadadmin", 120000);
  }
}

async function seed() {
  administrator = await request("/v1/me");
  if (withCoreSuite) await installCoreSuite();
  const project = "loadproject", object = `${project}.loaditem`, draftID = "LOADOBJECT";
  await submit("build.app", project, "create", { name: project, title: "Load verification" });
  await submit("platform.project", project, "save", { title: "Load verification", members: [{ member: administrator.principalId, role: "owner" }] }, 0);
  const parts = Array.from({ length: Math.ceil(rows / 5000) }, (_, index) => ({ dataset: `LOADDATA${index}`, pipeline: `LOADPIPE${index}`, index }));
  for (const part of parts) {
    await submit("build.dataset", part.dataset, "create", { name: `loaddata${part.index}`, title: `Load data ${part.index}`, key: "id", keep: 1, project });
    await submit("build.pipeline", part.pipeline, "create", { name: `loadpipe${part.index}`, title: `Load pipeline ${part.index}`, input: part.dataset, outputObject: object, project });
  }
  await submit("build.object", draftID, "create", {
    name: "loaditem", title: "Load item", project,
    fields: [{ name: "note", title: "Note", type: "text" }, { name: "value", title: "Value", type: "integer" }, { name: "group", title: "Group", type: "text" }],
    access: [{ role: "user", read: "all", edit: true }],
    datasources: parts.map(part => ({ kind: "pipeline", source: part.pipeline, key: "id", columns: ["note", "value", "group"].map(name => ({ column: name, attribute: name })) })),
  });
  const drafts = [{ kind: "object", id: draftID }, ...parts.flatMap(part => [{ kind: "dataset", id: part.dataset }, { kind: "pipeline", id: part.pipeline }])];
  const preview = await request("/v1/releases/preview", "loadadmin", { drafts });
  if (preview.diagnostic || !preview.candidateId) throw Error(`release preview: ${preview.diagnostic ?? "missing candidate"}`);
  await request("/v1/releases/candidates", "loadadmin", { drafts, candidateId: preview.candidateId, key: "load-candidate" });
  await request("/v1/releases/active", "loadadmin", { candidateId: preview.candidateId, key: "load-activate" });
  schemas = new Map((await request("/v1/actions")).map(action => [action.schema, action.schemaVersion]));
  for (const part of parts) {
    const values = Array.from({ length: Math.min(5000, rows - part.index * 5000) }, (_, n) => {
      const i = part.index * 5000 + n;
      return { id: rowID(i), note: `Row ${i}`, value: i, group: `Group ${i % 20}` };
    });
    await submit("build.dataset", part.dataset, "load", { rows: values });
    await submit("build.pipeline", part.pipeline, "run", {});
    const batchStart = performance.now();
    const deadline = batchStart + 600000;
    for (;;) {
      const pipeline = (await request(`/v1/records/build.pipeline/${part.pipeline}`)).record;
      if (pipeline.last?.error || pipeline.last?.failed) throw Error(`pipeline failed for runner ${pipeline.runner}: ${JSON.stringify(pipeline.last)}`);
      if (pipeline.last && !pipeline.requested && !pipeline.last.execution?.pending && pipeline.last.written === values.length) break;
      if (performance.now() > deadline) throw Error(`pipeline did not settle: ${JSON.stringify(pipeline.last)}`);
      await delay(250);
    }
    process.stdout.write(`Seeded ${Math.min(rows, (part.index + 1) * 5000)}/${rows} accepted rows in ${((performance.now() - batchStart) / 1000).toFixed(1)}s\n`);
  }
  const list = await request(`/v1/records/${object}?limit=25`);
  if (list.total !== rows || !list.records?.length) throw Error(`seed total ${list.total}, expected ${rows}`);
  const entities = await request("/v1/entities", "loadadmin", undefined, {}, false);
  const packages = withCoreSuite ? await request("/v1/packages", "loadadmin", undefined, {}, false) : [];
  const installedPackages = Array.isArray(packages) ? packages.filter(pkg => pkg.installed?.version && pkg.installed.state !== "retired").length : 0;
  if (withCoreSuite && installedPackages < coreSuite.length) {
    throw Error(`installed packages ${installedPackages}, expected at least ${coreSuite.length}`);
  }
  const fixture = {
    tenant, object, rows, first: rowID(0), edit: rowID(1), release: preview.candidateId,
    corePackages: installedPackages, entityTypes: Array.isArray(entities) ? entities.length : 0,
    seededAt: new Date().toISOString(),
  };
  await writeFile(fixturePath, JSON.stringify(fixture, null, 2));
}

function distribution(values) {
  const sorted = [...values].sort((a, b) => a - b);
  const at = fraction => sorted.length ? Math.round(sorted[Math.min(sorted.length - 1, Math.ceil(sorted.length * fraction) - 1)] * 100) / 100 : null;
  return { count: sorted.length, p50Ms: at(0.5), p95Ms: at(0.95), p99Ms: at(0.99), maxMs: at(1) };
}

function connect(index, fixture, stage) {
  const started = performance.now();
  const query = `/v1/records/${fixture.object}?limit=25`;
  return new Promise((resolve, reject) => {
    let ready = false, ended = false, buffer = "";
    const req = transport.get(new URL(`/v1/changes?watch=${encodeURIComponent(JSON.stringify([query]))}`, base), {
      agent: false, headers: { Authorization: `Bearer ${userSubject(index)}`, "Platform-Tenant": tenant, "Accept-Language": "en", "Accept-Encoding": "gzip" },
    }, response => {
      if (response.statusCode !== 200) { req.destroy(Error(`SSE HTTP ${response.statusCode}`)); return; }
      const body = response.headers["content-encoding"] === "gzip" ? response.pipe(createGunzip()) : response;
      body.setEncoding("utf8");
      body.on("data", chunk => {
        buffer += chunk;
        for (let end; (end = buffer.indexOf("\n\n")) >= 0;) {
          const event = buffer.slice(0, end);
          buffer = buffer.slice(end + 2);
          if (!event.startsWith("event: snapshot\n")) continue;
          let frame;
          try { frame = JSON.parse(event.slice(event.indexOf("data: ") + 6)); } catch { req.destroy(Error("invalid SSE JSON")); return; }
          stage.frames++;
          for (const result of frame.results ?? []) {
            if (result.status !== 200 || result.body?.total !== fixture.rows || !result.body.records?.length) {
              req.destroy(Error(`SSE result ${result.status}, total ${result.body?.total}`)); return;
            }
            if (!ready) {
              ready = true;
              clearTimeout(timer);
              stage.handshakes.push(performance.now() - started);
              stage.ready++;
              resolve();
            }
            if (stage.probe && !stage.notifications.has(index) && result.body.records.some(record => record.note === stage.probe.note)) {
              stage.notifications.set(index, epoch() - stage.probe.startedEpoch);
            }
          }
        }
      });
      body.on("end", () => fail(Error("SSE ended")));
      body.on("error", fail);
    });
    function fail(error) {
      if (ended || stage.stopping) return;
      ended = true;
      clearTimeout(timer);
      stage.streamErrors[error.code ?? error.message] = (stage.streamErrors[error.code ?? error.message] ?? 0) + 1;
      if (!ready) reject(error);
    }
    const timer = setTimeout(() => req.destroy(Error("SSE first frame timeout")), Number(process.env.PLATFORM_LOAD_CONNECT_TIMEOUT ?? 120000));
    req.on("error", fail);
    stage.streams.push(req);
  });
}

function follow() {
  const { fixture, indexes, parallel } = workerData;
  const stage = { ready: 0, streams: [], streamErrors: {}, handshakes: [], frames: 0, notifications: new Map() };
  parentPort.on("message", message => {
    if (message.type === "probe") stage.probe = message;
    if (message.type !== "stop") return;
    stage.stopping = true;
    stage.streams.forEach(stream => stream.destroy());
    parentPort.postMessage({ type: "stopped", frames: stage.frames, notifications: [...stage.notifications.values()], streamErrors: stage.streamErrors });
  });
  let next = 0;
  Promise.all(Array.from({ length: parallel }, async () => {
    while (next < indexes.length) {
      const i = indexes[next++];
      try { await connect(i, fixture, stage); } catch {}
    }
  })).then(() => parentPort.postMessage({ type: "connected", ready: stage.ready, handshakes: stage.handshakes }));
}

function answer(worker, type) {
  return new Promise((resolve, reject) => {
    const onMessage = message => {
      if (message.type !== type) return;
      worker.off("message", onMessage);
      resolve(message);
    };
    worker.on("message", onMessage);
    worker.once("error", reject);
  });
}

async function stopFollowers(workers) {
  const stopped = await Promise.all(workers.map(worker => {
    const done = answer(worker, "stopped");
    worker.postMessage({ type: "stop" });
    return done;
  }));
  await Promise.all(workers.map(worker => worker.terminate()));
  return {
    frames: stopped.reduce((sum, part) => sum + part.frames, 0),
    notifications: stopped.flatMap(part => part.notifications),
    streamErrors: stopped.reduce((all, part) => {
      for (const [key, n] of Object.entries(part.streamErrors)) all[key] = (all[key] ?? 0) + n;
      return all;
    }, {}),
  };
}

async function runStage(count, fixture) {
  const stage = { users: count, http: { latencies: [], statuses: {}, errors: {} }, operations: [], failures: {}, kinds: {} };
  const connectedAt = performance.now();
  const followers = Math.min(Number(process.env.PLATFORM_LOAD_FOLLOWERS ?? 4), count);
  const workers = Array.from({ length: followers }, (_, w) => new Worker(new URL(import.meta.url), {
    workerData: { fixture, indexes: Array.from({ length: count }, (_, i) => i).filter(i => i % followers === w), parallel: Math.ceil(Math.min(25, count) / followers) },
  }));
  const connected = await Promise.all(workers.map(worker => answer(worker, "connected")));
  stage.ready = connected.reduce((sum, part) => sum + part.ready, 0);
  stage.handshakes = connected.flatMap(part => part.handshakes);
  stage.connectionMs = performance.now() - connectedAt;
  process.stdout.write(`${count} users: ${stage.ready} SSE ready in ${(stage.connectionMs / 1000).toFixed(1)}s\n`);
  if (stage.ready !== count) {
    const { streamErrors } = await stopFollowers(workers);
    return { users: count, ready: stage.ready, connectionMs: stage.connectionMs, streamErrors, failed: true };
  }
  measured = stage;
  const started = performance.now(), pending = new Set();
  let operation = 0;
  const issue = () => {
    const n = operation++, member = n % count, kind = n % 20 < 16 ? "list" : n % 20 < 19 ? "record" : "edit";
    const begin = performance.now();
    const perform = kind === "edit"
      ? submit(fixture.object, rowID((editBase + Math.floor(n / 20)) % fixture.rows), "edit", { note: `Edited ${count}-${n}` }, 1, true, userSubject(member))
      : request(kind === "list" ? `/v1/records/${fixture.object}?limit=25` : `/v1/records/${fixture.object}/${rowID(member % rows)}`, userSubject(member));
    const result = perform.then(value => {
      if (kind === "list" && (value.total !== fixture.rows || value.records.length !== 25 && fixture.rows >= 25)) throw Error("incorrect list window");
    }).catch(error => { stage.failures[error.message] = (stage.failures[error.message] ?? 0) + 1; }).finally(() => {
      const elapsed = performance.now() - begin;
      stage.operations.push(elapsed);
      (stage.kinds[kind] ??= []).push(elapsed);
      pending.delete(result);
    });
    pending.add(result);
  };
  const probeAt = started + duration * 500;
  let probe;
  const deadline = started + duration * 1000;
  while (performance.now() < deadline) {
    const now = performance.now();
    while (started + operation * interval * 1000 / count <= now) issue();
    if (!probe && now >= probeAt) {
      stage.probe = { type: "probe", note: `Probe ${count}-${Date.now()}`, started: performance.now(), startedEpoch: epoch() };
      workers.forEach(worker => worker.postMessage(stage.probe));
      probe = submit(fixture.object, fixture.first, "edit", { note: stage.probe.note }, undefined, false).then(() => { stage.probe.acceptedMs = performance.now() - stage.probe.started; }).catch(error => { stage.probe.error = error.message; });
    }
    await delay(20);
  }
  await Promise.all([...pending, probe]);
  editBase += Math.ceil(operation / 20);
  const elapsed = performance.now() - started;
  measured = undefined;
  const { frames, notifications, streamErrors } = await stopFollowers(workers);
  const result = {
    users: count, ready: stage.ready, connectionMs: stage.connectionMs, handshake: distribution(stage.handshakes), streamErrors,
    durationSeconds: duration, elapsedSeconds: elapsed / 1000, targetOpsPerSecond: count / interval,
    completedOpsPerSecond: stage.operations.length / (elapsed / 1000), operations: distribution(stage.operations),
    kinds: Object.fromEntries(Object.entries(stage.kinds).map(([kind, latencies]) => [kind, distribution(latencies)])), operationErrors: stage.failures,
    http: { ...distribution(stage.http.latencies), statuses: stage.http.statuses, transportErrors: stage.http.errors },
    notifications: { frames, received: notifications.length, expected: count, probeAcceptedMs: stage.probe?.acceptedMs, probeError: stage.probe?.error, ...distribution(notifications) },
  };
  result.failed = Object.keys(stage.failures).length > 0 || Object.keys(streamErrors).length > 0 || !!stage.probe?.error || notifications.length !== count
    || result.kinds.list.p95Ms > 1000 || result.kinds.record.p95Ms > 1000 || result.notifications.p95Ms > 2000
    || (maxListP99Ms !== null && Number.isFinite(maxListP99Ms) && result.kinds.list.p99Ms > maxListP99Ms);
  process.stdout.write(`${count} users: ${result.completedOpsPerSecond.toFixed(1)} ops/s, p95 ${result.operations.p95Ms}ms, errors ${Object.values(stage.failures).reduce((a, b) => a + b, 0)}, update ${notifications.length}/${count}\n`);
  return result;
}

async function submissionCounters() {
  const response = await fetch(new URL("/metrics", base));
  if (!response.ok) throw Error(`Metrics returned HTTP ${response.status}`);
  const text = await response.text();
  const count = kind => {
    const match = text.match(new RegExp(`^platform_submission_${kind}_total ([0-9]+)$`, "m"));
    if (!match) throw Error(`Missing submission counter: ${kind}`);
    return Number(match[1]);
  };
  return { retries: count("retries"), fallbacks: count("fallbacks") };
}

async function saturatedWrites(fixture, concurrency) {
  const workers = await Promise.all(Array.from({ length: concurrency }, async (_, worker) => {
    const id = `sat-${concurrency}-${worker}`;
    const { record } = await submit(fixture.object, id, "create", { note: "Load" }, 0);
    return { id, revision: record.revision };
  }));
  console.log(`Starting saturated writes c=${concurrency}`);
  const latencies = [], errors = {};
  let failures = 0;
  const before = await submissionCounters();
  const startedAt = new Date().toISOString();
  const started = performance.now(), deadline = started + 30_000;
  await Promise.all(workers.map(async worker => {
    while (performance.now() < deadline && !failures) {
      const begin = performance.now();
      try {
        const { record } = await submit(fixture.object, worker.id, "edit", { note: `Edit ${worker.revision}` }, worker.revision);
        if (record.revision !== worker.revision + 1) throw Error("Unexpected write revision");
        worker.revision = record.revision;
        latencies.push(performance.now() - begin);
      } catch (error) {
        failures++;
        errors[error.message] = (errors[error.message] ?? 0) + 1;
      }
    }
  }));
  const seconds = (performance.now() - started) / 1000;
  const after = await submissionCounters(), attempts = latencies.length + failures;
  const retries = after.retries - before.retries, fallbacks = after.fallbacks - before.fallbacks;
  return { concurrency, startedAt, seconds, retries, fallbacks, retriesPerWrite: retries / attempts, fallbackRatio: fallbacks / attempts, errorRate: failures / attempts, writesPerSecond: latencies.length / seconds, ...distribution(latencies), failures, errors };
}

async function restoredFixture() {
  const fixture = JSON.parse(await readFile(fixturePath, "utf8"));
  administrator = await request("/v1/me");
  schemas = new Map((await request("/v1/actions")).map(action => [action.schema, action.schemaVersion]));
  if (fixture.corePackages > 0) {
    const packages = await request("/v1/packages", "loadadmin", undefined, {}, false);
    const readyCount = Array.isArray(packages) ? packages.filter(pkg => pkg.installed?.version && pkg.installed.state !== "retired").length : 0;
    if (readyCount < fixture.corePackages) throw Error(`restart ready packages ${readyCount}, expected ${fixture.corePackages}`);
    const entities = await request("/v1/entities", "loadadmin", undefined, {}, false);
    if (Array.isArray(entities) && entities.length < fixture.entityTypes) {
      throw Error(`restart entities ${entities.length}, expected ${fixture.entityTypes}`);
    }
  }
  const restored = await request(`/v1/records/${fixture.object}?limit=25`, userSubject(0));
  if (restored.total !== fixture.rows) throw Error(`restart total ${restored.total}, expected ${fixture.rows}`);
  return fixture;
}

if (!isMainThread) follow();
else try {
  if (process.argv.includes("--seed")) await seed();
  else if (process.argv.includes("--warm")) {
    const fixture = await restoredFixture();
    await request("/v1/apps", userSubject(0));
    await request(`/v1/records/${fixture.object}/${fixture.first}`, userSubject(0));
    const current = (await request(`/v1/records/${fixture.object}/${fixture.edit}`, userSubject(0))).record;
    await submit(fixture.object, fixture.edit, "edit", { note: current.note }, current.revision, false, userSubject(0));
  }
  else if (process.argv.includes("--run") && process.env.PLATFORM_LOAD_MODE === "writes") {
    const fixture = await restoredFixture();
    const stages = [];
    for (const concurrency of [1, 4, 16, 64]) {
      const stage = await saturatedWrites(fixture, concurrency);
      stages.push(stage);
      await writeFile(join(directory, "results.json"), JSON.stringify({ tenant, object: fixture.object, stages }, null, 2));
      console.log(JSON.stringify(stage));
      if (stage.failures) throw Error("Saturated write failed");
    }
  } else if (process.argv.includes("--run")) {
    const fixture = await restoredFixture();
    const result = {
      at: new Date().toISOString(), base: base.origin, fixture,
      hardware: { platform: os.platform(), release: os.release(), arch: os.arch(), cpus: os.cpus().length, cpu: os.cpus()[0]?.model, totalMemoryBytes: os.totalmem(), node: process.version },
      profile: { users, configuredMembers: Math.max(...users) + 1, corePackages: fixture.corePackages ?? 0, entityTypes: fixture.entityTypes ?? 0, durationSeconds: duration, secondsPerUserOperation: interval, listPercent: 80, recordPercent: 15, editPercent: 5, listLimit: 25, requestTimeoutMs: requestTimeout, maxListP99Ms, distinctMembers: true, database: databaseLabel },
      boundaries: ["One loopback host and one tenant; client and server share this machine", "Development bearer subjects exclude external OIDC latency", "Each business edit uses a distinct member and record; admin performs seed and endpoint fixture operations", "Latency includes HTTP response parsing; no browser/render measurements", "Notification probe is an extra write, excluded from business operation and HTTP statistics", "Notification probe starts before its accepted write and ends when each client sees that value", "Endpoint baselines run after SSE connections close; member.add includes complete preparation, commit and publication", "Online users describe open SSE connections; throughput is measured separately", "SSE followers run in worker threads so frame parsing does not delay request timing"], stages: [],
    };
    for (const count of users) {
      result.stages.push(await runStage(count, fixture));
      await writeFile(join(directory, "results.json"), JSON.stringify(result, null, 2));
      if (result.stages.at(-1).failed) break;
      await delay(500);
    }
    result.endpoints = [];
    for (const endpoint of [{ name: "/v1/apps", concurrency: 1, requests: 100 }, { name: "/v1/apps", concurrency: 8, requests: 100 }, { name: "platform.member.add", concurrency: 1, requests: 50 }]) {
      process.stdout.write(`Starting ${endpoint.name} c=${endpoint.concurrency}, ${endpoint.requests} requests\n`);
      const stats = { http: { latencies: [], statuses: {}, errors: {} } }, errors = {};
      let next = 0;
      measured = stats;
      const started = performance.now();
      await Promise.all(Array.from({ length: endpoint.concurrency }, async () => {
        while (next < endpoint.requests) {
          const index = next++;
          try {
            if (endpoint.name === "/v1/apps") await request(endpoint.name);
            else await submit("platform.member", `bench${index}`, "add", { subject: `user:loadbench${index}@example.test` }, 0);
          } catch (error) { errors[error.message] = (errors[error.message] ?? 0) + 1; }
        }
      }));
      const elapsedSeconds = (performance.now() - started) / 1000;
      measured = undefined;
      const summary = { ...endpoint, elapsedSeconds, requestsPerSecond: endpoint.requests / elapsedSeconds, ...distribution(stats.http.latencies), statuses: stats.http.statuses, transportErrors: stats.http.errors, errors };
      result.endpoints.push(summary);
      await writeFile(join(directory, "results.json"), JSON.stringify(result, null, 2));
      process.stdout.write(`${endpoint.name} c=${endpoint.concurrency}: ${summary.requestsPerSecond.toFixed(1)} req/s, p95 ${summary.p95Ms}ms, errors ${Object.values(errors).reduce((a, b) => a + b, 0)}\n`);
    }
    if (result.stages.some(stage => stage.failed)) process.exitCode = 1;
    if (result.endpoints.some(endpoint => Object.keys(endpoint.errors).length)) process.exitCode = 1;
  } else throw Error("Use --seed or --run");
} finally { agent.destroy(); }
