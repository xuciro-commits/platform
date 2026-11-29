#!/usr/bin/env node
import http from "node:http";
import https from "node:https";
import { execFileSync } from "node:child_process";
import { createGunzip } from "node:zlib";
import { mkdir, readdir, readFile, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { performance } from "node:perf_hooks";

const base = new URL(process.env.PLATFORM_LOAD_BASE ?? "http://127.0.0.1:20296");
const tenant = process.env.PLATFORM_LOAD_TENANT ?? "loadtenant";
const outDir = resolve(process.env.PLATFORM_LOAD_OUTPUT ?? ".build/load/stage5");
const transport = base.protocol === "https:" ? https : http;
const agent = new transport.Agent({ keepAlive: true, maxSockets: 256, maxFreeSockets: 64 });
const delay = ms => new Promise(r => setTimeout(r, ms));
const userSubject = i => `load${String(i + 1).padStart(5, "0")}`;
const rowID = i => `r${String(i).padStart(6, "0")}`;

await mkdir(outDir, { recursive: true });

let seqCounter = 0;

function rawCall(method, path, subject = "loadadmin", body = undefined, contentType = "application/json", extraHeaders = {}, timeoutMs = 120000) {
  const started = performance.now();
  const payload = body === undefined ? undefined : (Buffer.isBuffer(body) ? body : Buffer.from(typeof body === "string" ? body : JSON.stringify(body)));
  return new Promise((resolvePromise, reject) => {
    const headers = { Authorization: `Bearer ${subject}`, "Platform-Tenant": tenant, "Accept-Language": "en", "Accept-Encoding": "gzip", ...extraHeaders };
    if (payload !== undefined) Object.assign(headers, { "Content-Type": contentType, "Content-Length": payload.length });
    const req = transport.request(new URL(path, base), { method, headers, agent }, res => {
      const chunks = [];
      const stream = res.headers["content-encoding"] === "gzip" ? res.pipe(createGunzip()) : res;
      stream.on("data", c => chunks.push(c));
      stream.on("error", reject);
      stream.on("end", () => {
        const elapsedMs = performance.now() - started;
        const text = Buffer.concat(chunks).toString("utf8");
        let parsed = null;
        try { parsed = JSON.parse(text); } catch {}
        resolvePromise({ status: res.statusCode ?? 0, value: parsed, raw: text, elapsedMs });
      });
    });
    req.setTimeout(timeoutMs, () => req.destroy(Error(`timeout after ${timeoutMs}ms on ${path}`)));
    req.on("error", reject);
    req.end(payload);
  });
}

async function api(path, subject = "loadadmin", body = undefined, extraHeaders = {}, timeoutMs = 120000) {
  const res = await rawCall(body === undefined ? "GET" : "POST", path, subject, body, "application/json", extraHeaders, timeoutMs);
  if (res.status < 200 || res.status >= 300 || res.value?.error) {
    const err = Error(`${path}: HTTP ${res.status}: ${JSON.stringify(res.value?.error ?? res.raw).slice(0, 300)}`);
    err.status = res.status;
    err.body = res.value;
    throw err;
  }
  return res;
}

function distribution(values) {
  const sorted = [...values].sort((a, b) => a - b);
  const pick = p => sorted.length ? Math.round(sorted[Math.min(sorted.length - 1, Math.max(0, Math.ceil(sorted.length * p) - 1))] * 100) / 100 : null;
  return { count: sorted.length, p50Ms: pick(0.5), p95Ms: pick(0.95), p99Ms: pick(0.99), maxMs: pick(1) };
}

function median(nums) {
  const valid = nums.filter(v => typeof v === "number" && Number.isFinite(v)).sort((a, b) => a - b);
  if (!valid.length) return null;
  const mid = Math.floor(valid.length / 2);
  return valid.length % 2 ? valid[mid] : Math.round(((valid[mid - 1] + valid[mid]) / 2) * 100) / 100;
}

async function loadContext() {
  const me = (await api("/v1/me")).value;
  const actions = (await api("/v1/actions")).value;
  const schemas = new Map(actions.map(a => [a.schema, a.schemaVersion]));
  return { principalId: me.principalId, schemas };
}

async function submitAction(ctx, type, id, action, payload, expectedRevision, subject = "loadadmin", keyPrefix = "s5") {
  const schemaName = `${type}.${action}`;
  const ver = ctx.schemas.get(schemaName);
  const sub = {
    tenantId: tenant,
    principalId: subject === "loadadmin" ? ctx.principalId : subject,
    authority: type.startsWith("platform.") ? "platform" : "build",
    target: { type, id },
    schema: { name: schemaName, version: ver?.family ?? 1 },
    expectedRevision,
    idempotencyKey: `${keyPrefix}-${Date.now()}-${seqCounter++}`,
    payload: Buffer.from(JSON.stringify(payload)).toString("base64"),
  };
  const extra = ver?.version ? { "Platform-Schema-Version": ver.version } : {};
  return rawCall("POST", "/v1/submissions", subject, sub, "application/json", extra, 60000);
}

async function submitStrict(ctx, type, id, action, payload, expectedRevision, subject = "loadadmin", keyPrefix = "s5") {
  const res = await submitAction(ctx, type, id, action, payload, expectedRevision, subject, keyPrefix);
  if (res.status < 200 || res.status >= 300 || res.value?.error) {
    throw Error(`${type}.${action}(${id}): HTTP ${res.status}: ${JSON.stringify(res.value?.error ?? res.raw).slice(0, 300)}`);
  }
  return res;
}

async function seedDataset(rowsCount) {
  let ctx = await loadContext();
  const project = "loadproject", object = `${project}.loaditem`, draftID = "LOADOBJECT";
  await submitStrict(ctx, "build.app", project, "create", { name: project, title: "Stage5 Load" }, 0);
  await submitStrict(ctx, "platform.project", project, "save", { title: "Stage5 Load", members: [{ member: ctx.principalId, role: "owner" }] }, 0);
  await submitStrict(ctx, "build.object", draftID, "create", {
    name: "loaditem", title: "Load item", project,
    fields: [{ name: "note", title: "Note", type: "text" }, { name: "value", title: "Value", type: "integer" }, { name: "group", title: "Group", type: "text" }],
    access: [{ role: "user", "read": "all", create: true, edit: true }],
  }, 0);
  const drafts = [{ kind: "object", id: draftID }];
  const preview = (await api("/v1/releases/preview", "loadadmin", { drafts })).value;
  if (preview.diagnostic || !preview.candidateId) throw Error(`preview failed: ${preview.diagnostic}`);
  await api("/v1/releases/candidates", "loadadmin", { drafts, candidateId: preview.candidateId, key: "s5-cand" });
  await api("/v1/releases/active", "loadadmin", { candidateId: preview.candidateId, key: "s5-act" });
  const chunkSize = 5000;
  for (let start = 0; start < rowsCount; start += chunkSize) {
    const count = Math.min(chunkSize, rowsCount - start);
    const lines = ["id,note,value,group"];
    for (let n = 0; n < count; n++) {
      const i = start + n;
      lines.push(`${rowID(i)},Row ${i},${i},Group ${i % 20}`);
    }
    const res = await rawCall("POST", `/v1/import/${encodeURIComponent(object)}`, "loadadmin", Buffer.from(lines.join("\n") + "\n"), "text/csv", {}, 300000);
    if (res.status !== 200 || !Array.isArray(res.value) || res.value.filter(r => r.outcome === "ok").length !== count) {
      throw Error(`seed import HTTP ${res.status}: ${res.raw.slice(0, 300)}`);
    }
    process.stdout.write(`seeded ${start + count}/${rowsCount} rows\n`);
  }
  const list = (await api(`/v1/records/${object}?limit=25`)).value;
  if (list.total !== rowsCount) throw Error(`seed total=${list.total}, expected ${rowsCount}`);
  const fixture = { tenant, object, rows: rowsCount, first: rowID(0), edit: rowID(1) };
  await writeFile(join(outDir, "fixture.json"), JSON.stringify(fixture, null, 2));
  process.stdout.write(`seeded ${rowsCount} rows into ${object}\n`);
}

function connectSSE(index, object, stage) {
  const started = performance.now();
  const query = `/v1/records/${object}?limit=25`;
  return new Promise((resolvePromise, reject) => {
    let ready = false, ended = false, buffer = "";
    const req = transport.get(new URL(`/v1/changes?watch=${encodeURIComponent(JSON.stringify([query]))}`, base), {
      agent: false,
      headers: { Authorization: `Bearer ${userSubject(index)}`, "Platform-Tenant": tenant, "Accept-Language": "en", "Accept-Encoding": "gzip" },
    }, res => {
      if (res.statusCode !== 200) { req.destroy(Error(`SSE HTTP ${res.statusCode}`)); return; }
      const stream = res.headers["content-encoding"] === "gzip" ? res.pipe(createGunzip()) : res;
      stream.setEncoding("utf8");
      stream.on("data", chunk => {
        buffer += chunk;
        for (let end; (end = buffer.indexOf("\n\n")) >= 0;) {
          const ev = buffer.slice(0, end);
          buffer = buffer.slice(end + 2);
          if (!ev.startsWith("event: snapshot\n")) continue;
          let frame;
          try { frame = JSON.parse(ev.slice(ev.indexOf("data: ") + 6)); } catch { continue; }
          stage.frames++;
          for (const item of frame.results ?? []) {
            if (item.status !== 200 || !item.body?.records?.length) continue;
            if (!ready) {
              ready = true;
              clearTimeout(timer);
              stage.handshakes.push(performance.now() - started);
              stage.ready++;
              resolvePromise();
            }
            if (stage.probe && !stage.notifications.has(index) && item.body.records.some(r => r.note === stage.probe.note)) {
              stage.notifications.set(index, performance.now() - stage.probe.started);
            }
          }
        }
      });
      stream.on("end", () => onFail(Error("SSE ended")));
      stream.on("error", onFail);
    });
    function onFail(err) {
      if (ended || stage.stopping) return;
      ended = true;
      clearTimeout(timer);
      stage.errors[err.code ?? err.message] = (stage.errors[err.code ?? err.message] ?? 0) + 1;
      if (!ready) reject(err);
    }
    const timer = setTimeout(() => req.destroy(Error("SSE connect timeout")), 120000);
    req.on("error", onFail);
    stage.streams.push(req);
  });
}

async function runOnlineStage(count, durationSec, intervalSec, fixture, ctx, withImport, editOffset) {
  const stage = { users: count, ready: 0, streams: [], errors: {}, handshakes: [], frames: 0, notifications: new Map(), kinds: { list: [], record: [], edit: [] }, failures: 0 };
  let next = 0;
  const connectStart = performance.now();
  await Promise.all(Array.from({ length: Math.min(32, count) }, async () => {
    while (next < count) {
      const idx = next++;
      try { await connectSSE(idx, fixture.object, stage); } catch {}
    }
  }));
  stage.connectMs = Math.round(performance.now() - connectStart);
  if (stage.ready !== count) {
    stage.stopping = true;
    stage.streams.forEach(s => s.destroy());
    throw Error(`SSE ready ${stage.ready}/${count}: ${JSON.stringify(stage.errors)}`);
  }
  const started = performance.now();
  const deadline = started + durationSec * 1000;
  const probeAt = started + durationSec * 450;
  const pending = new Set();
  let op = 0, probeTask = null, importTask = null;
  if (withImport) {
    const tag = `bg-${Date.now()}`;
    const csv = ["id,note,value,group", ...Array.from({ length: 400 }, (_, i) => `zbg-${tag}-${String(i).padStart(4, "0")},BG ${i},${i},Group ${i % 20}`)].join("\n") + "\n";
    importTask = rawCall("POST", `/v1/import/${encodeURIComponent(fixture.object)}`, "loadadmin", Buffer.from(csv), "text/csv", {}, 180000);
  }
  const issue = () => {
    const n = op++, member = n % count;
    const kind = n % 20 < 16 ? "list" : n % 20 < 19 ? "record" : "edit";
    const t0 = performance.now();
    const task = (kind === "edit"
      ? (async () => {
          const targetId = rowID(100 + ((editOffset + Math.floor(n / 20)) % (fixture.rows - 200)));
          const cur = await api(`/v1/records/${fixture.object}/${targetId}`, userSubject(member));
          const ans = await submitAction(ctx, fixture.object, targetId, "edit", { note: `E-${count}-${n}` }, cur.value.record.revision, userSubject(member), "online");
          if (ans.status >= 300 || ans.value?.error) throw Error(`edit HTTP ${ans.status}`);
        })()
      : api(kind === "list" ? `/v1/records/${fixture.object}?limit=25` : `/v1/records/${fixture.object}/${rowID(member % fixture.rows)}`, userSubject(member))
    ).then(() => {
      stage.kinds[kind].push(performance.now() - t0);
    }).catch(() => {
      stage.failures++;
    }).finally(() => pending.delete(task));
    pending.add(task);
  };
  while (performance.now() < deadline) {
    const now = performance.now();
    while (started + op * intervalSec * 1000 / count <= now) issue();
    if (!probeTask && now >= probeAt) {
      const note = `Probe-${count}-${Date.now()}`;
      stage.probe = { note, started: performance.now() };
      probeTask = (async () => {
        const cur = await api(`/v1/records/${fixture.object}/${fixture.first}`);
        await submitAction(ctx, fixture.object, fixture.first, "edit", { note }, cur.value.record.revision, "loadadmin", "probe");
      })();
    }
    await delay(20);
  }
  await Promise.all([...pending, probeTask, importTask].filter(Boolean));
  const waitDeadline = performance.now() + 10000;
  while (stage.notifications.size < count && performance.now() < waitDeadline) await delay(50);
  stage.stopping = true;
  stage.streams.forEach(s => s.destroy());
  return {
    users: count,
    ready: stage.ready,
    connectMs: stage.connectMs,
    failures: stage.failures,
    list: distribution(stage.kinds.list),
    record: distribution(stage.kinds.record),
    edit: distribution(stage.kinds.edit),
    ssePush: { received: stage.notifications.size, expected: count, ...distribution([...stage.notifications.values()]) },
  };
}

async function heapInuseMB(_binaryPath, pprofUrl, passes = 1) {
  let out = "";
  for (let i = 0; i < passes; i++) {
    const res = await rawCall("GET", pprofUrl.replace(base.origin, "") + "&debug=1", "loadadmin", undefined, "application/json", {}, 60000);
    out = res.raw;
  }
  const m = out.match(/#\s*HeapAlloc\s*=\s*(\d+)/);
  if (!m) return null;
  return Math.round((parseInt(m[1], 10) / (1024 * 1024)) * 100) / 100;
}

function rssMB(pid) {
  if (!pid) return null;
  const raw = execFileSync("ps", ["-o", "rss=", "-p", String(pid)], { encoding: "utf8" }).trim();
  return Math.round((parseInt(raw, 10) / 1024) * 10) / 10;
}

async function runMemoryCheck(serverPid, binaryPath) {
  const fixture = JSON.parse(await readFile(join(outDir, "fixture.json"), "utf8"));
  const pprofHeap = `${base.origin}/debug/pprof/heap?gc=1`;
  const baselineHeapMB = await heapInuseMB(binaryPath, pprofHeap, 2);
  const baselineRssMB = rssMB(serverPid);
  const stages = {};
  let peakRssMB = baselineRssMB ?? 0;
  const activeStage = { users: 5000, ready: 0, streams: [], errors: {}, handshakes: [], frames: 0, notifications: new Map() };
  let connected = 0;
  for (const target of [500, 1000, 5000]) {
    let next = connected;
    await Promise.all(Array.from({ length: 32 }, async () => {
      while (next < target) {
        const idx = next++;
        await connectSSE(idx, fixture.object, activeStage);
      }
    }));
    connected = target;
    await delay(500);
    const hMB = await heapInuseMB(binaryPath, pprofHeap, 1);
    const rMB = rssMB(serverPid);
    if (rMB && rMB > peakRssMB) peakRssMB = rMB;
    stages[target] = { connectedHeapMB: hMB, rssMB: rMB };
  }
  activeStage.stopping = true;
  activeStage.streams.forEach(s => s.destroy());
  await delay(1500);
  const afterDisconnectHeapMB = await heapInuseMB(binaryPath, pprofHeap, 2);
  const afterDisconnectRssMB = rssMB(serverPid);
  const ratio = baselineHeapMB ? Math.round((afterDisconnectHeapMB / baselineHeapMB) * 100) / 100 : null;
  const report = { baselineHeapMB, baselineRssMB, stages, peakRssMB, afterDisconnectHeapMB, afterDisconnectRssMB, postDisconnectRatio: ratio };
  await writeFile(join(outDir, "memory.json"), JSON.stringify(report, null, 2));
  process.stdout.write(`memory: ${JSON.stringify(report)}\n`);
}

async function runImportRound(round, size) {
  const fixture = JSON.parse(await readFile(join(outDir, "fixture.json"), "utf8"));
  const ctx = await loadContext();
  if (round === 1) {
    const warmCsv = ["id,note,value,group", ...Array.from({ length: 200 }, (_, i) => `zwarm-${i},Warm ${i},${i},Group 0`)].join("\n") + "\n";
    await rawCall("POST", `/v1/import/${encodeURIComponent(fixture.object)}`, "loadadmin", Buffer.from(warmCsv), "text/csv", {}, 120000);
  }
  const tag = `r${round}-${Date.now()}`;
  const csv = ["id,note,value,group", ...Array.from({ length: size }, (_, i) => `zimp-${tag}-${String(i).padStart(6, "0")},Import ${i},${i},Group ${i % 20}`)].join("\n") + "\n";
  let running = true;
  const readLat = [], editLat = [];
  const reader = (async () => {
    while (running) {
      const t0 = performance.now();
      try { await api(`/v1/records/${fixture.object}?limit=25`); if (running) readLat.push(performance.now() - t0); } catch {}
      await delay(150);
    }
  })();
  const editor = (async () => {
    while (running) {
      const t0 = performance.now();
      try {
        const cur = await api(`/v1/records/${fixture.object}/${fixture.edit}`);
        const ans = await submitAction(ctx, fixture.object, fixture.edit, "edit", { note: `imp-probe-${Date.now()}` }, cur.value.record.revision, "loadadmin", "impprobe");
        if (ans.status === 200 && running) editLat.push(performance.now() - t0);
      } catch {}
      await delay(200);
    }
  })();
  const started = performance.now();
  const res = await rawCall("POST", `/v1/import/${encodeURIComponent(fixture.object)}`, "loadadmin", Buffer.from(csv), "text/csv", {}, 600000);
  const elapsedSec = (performance.now() - started) / 1000;
  running = false;
  await Promise.all([reader, editor]);
  if (res.status !== 200 || !Array.isArray(res.value)) throw Error(`import failed HTTP ${res.status}: ${res.raw.slice(0, 300)}`);
  const okCount = res.value.filter(r => r.outcome === "ok").length;
  if (okCount !== size) throw Error(`import ok=${okCount}, expected ${size}`);
  const out = {
    round, rows: size,
    elapsedSeconds: Math.round(elapsedSec * 100) / 100,
    rowsPerSecond: Math.round((size / elapsedSec) * 10) / 10,
    msPerRow: Math.round(((elapsedSec * 1000) / size) * 1000) / 1000,
    concurrentRead: distribution(readLat),
    concurrentEdit: distribution(editLat),
  };
  await writeFile(join(outDir, `import-round-${round}.json`), JSON.stringify(out, null, 2));
  process.stdout.write(`import round ${round}: ${out.elapsedSeconds}s, ${out.rowsPerSecond} rows/s\n`);
}

async function runSaturation(round, concurrency, durationSec) {
  const fixture = JSON.parse(await readFile(join(outDir, "fixture.json"), "utf8"));
  const ctx = await loadContext();
  const revisions = new Map();
  const poolSize = Math.max(256, concurrency * 4);
  for (let i = 0; i < poolSize; i++) {
    const id = rowID(200 + i);
    const cur = await api(`/v1/records/${fixture.object}/${id}`);
    revisions.set(id, cur.value.record.revision);
  }
  const latencies = [];
  let accepted = 0, retries = 0, errors = 0, running = true;
  const started = performance.now();
  const deadline = started + durationSec * 1000;
  const workers = Array.from({ length: concurrency }, async (_, w) => {
    let step = 0;
    while (running && performance.now() < deadline) {
      const slot = w + (step % 4) * concurrency;
      const id = rowID(200 + (slot % poolSize));
      step++;
      const t0 = performance.now();
      let rev = revisions.get(id) ?? 1;
      let res = await submitAction(ctx, fixture.object, id, "edit", { note: `sat-${concurrency}-${w}-${step}` }, rev, userSubject(w % 500), "sat");
      if (res.status === 409) {
        retries++;
        const latest = await api(`/v1/records/${fixture.object}/${id}`);
        rev = latest.value.record.revision;
        res = await submitAction(ctx, fixture.object, id, "edit", { note: `sat-${concurrency}-${w}-${step}-r` }, rev, userSubject(w % 500), "sat");
      }
      const elapsed = performance.now() - t0;
      if (res.status === 200 && res.value?.record?.changeId) {
        accepted++;
        revisions.set(id, res.value.record.revision ?? (rev + 1));
        latencies.push(elapsed);
      } else {
        errors++;
      }
    }
  });
  await Promise.all(workers);
  running = false;
  const elapsedSec = (performance.now() - started) / 1000;
  let laneAlert = false, laneMaxHeldMs = 0;
  try {
    const ov = (await api("/v1/host/overview", "loadadmin")).value;
    const tView = (ov.tenants ?? []).find(t => t.id === tenant);
    laneMaxHeldMs = tView?.laneHeldMs ?? 0;
    laneAlert = (tView?.alerts ?? []).some(a => a.kind === "lane-hold" && a.state === "open") || !!tView?.laneSlowHold;
  } catch {}
  const totalAttempts = accepted + errors;
  const out = {
    round, concurrency, durationSeconds: Math.round(elapsedSec * 100) / 100,
    accepted, retries, errors,
    retryRatePct: totalAttempts ? Math.round((retries / (totalAttempts + retries)) * 10000) / 100 : 0,
    errorRatePct: totalAttempts ? Math.round((errors / totalAttempts) * 10000) / 100 : 0,
    opsPerSecond: Math.round((accepted / elapsedSec) * 10) / 10,
    latency: distribution(latencies),
    laneMaxHeldMs, laneAlertTriggered: laneAlert,
  };
  await writeFile(join(outDir, `sat-c${concurrency}-round-${round}.json`), JSON.stringify(out, null, 2));
  process.stdout.write(`sat c=${concurrency} r=${round}: ${out.opsPerSecond} ops/s, p50=${out.latency.p50Ms}ms, p95=${out.latency.p95Ms}ms, err=${out.errorRatePct}%, laneAlert=${laneAlert}\n`);
}


async function seedBulk(startIdx, totalRows) {
  const object = "loadproject.loaditem";
  const chunkSize = 5000;
  for (let off = 0; off < totalRows; off += chunkSize) {
    const count = Math.min(chunkSize, totalRows - off);
    const lines = ["id,note,value,group"];
    for (let n = 0; n < count; n++) {
      const i = startIdx + off + n;
      lines.push(`r${String(i).padStart(6, "0")},Row ${i},${i},Group ${i % 20}`);
    }
    const res = await rawCall("POST", `/v1/import/${encodeURIComponent(object)}`, "loadadmin", Buffer.from(lines.join("\n") + "\n"), "text/csv", {}, 300000);
    if (res.status !== 200) throw Error(`bulk import HTTP ${res.status}: ${res.raw.slice(0, 200)}`);
  }
  process.stdout.write(`bulk seeded ${totalRows} rows starting at ${startIdx}\n`);
}

async function runMemberBench(scaleLabel, opsPerRound) {
  const ctx = await loadContext();
  await submitStrict(ctx, "platform.member", `mwarm${scaleLabel}`, "add", { subject: `user:mwarm-${scaleLabel}@example.com` }, 0);
  const rounds = [];
  for (let r = 1; r <= 3; r++) {
    const lat = [];
    const tStart = performance.now();
    for (let i = 0; i < opsPerRound; i++) {
      const id = `mb${scaleLabel}r${r}i${i}`;
      const t0 = performance.now();
      await submitStrict(ctx, "platform.member", id, "add", { subject: `user:${id}@example.com` }, 0);
      lat.push(performance.now() - t0);
    }
    const sec = (performance.now() - tStart) / 1000;
    rounds.push({ round: r, opsPerSecond: Math.round((opsPerRound / sec) * 100) / 100, ...distribution(lat) });
  }
  const out = {
    members: Number(scaleLabel),
    rounds,
    medianOpsPerSecond: median(rounds.map(x => x.opsPerSecond)),
    medianP50Ms: median(rounds.map(x => x.p50Ms)),
    medianP95Ms: median(rounds.map(x => x.p95Ms)),
  };
  await writeFile(join(outDir, `member-${scaleLabel}.json`), JSON.stringify(out, null, 2));
  process.stdout.write(`member ${scaleLabel}: ${out.medianOpsPerSecond} ops/s, p50=${out.medianP50Ms}ms, p95=${out.medianP95Ms}ms\n`);
}

async function runRowScaleBench(label) {
  const ctx = await loadContext();
  const object = "loadproject.loaditem";
  await api(`/v1/records/${object}?limit=25`);
  await api(`/v1/records/${object}/${rowID(10)}`);
  const rounds = [];
  for (let r = 1; r <= 3; r++) {
    const recLat = [], listLat = [], writeLat = [];
    for (let i = 0; i < 40; i++) {
      const t0 = performance.now();
      await api(`/v1/records/${object}/${rowID(10 + i)}`);
      recLat.push(performance.now() - t0);
    }
    for (let i = 0; i < 40; i++) {
      const t0 = performance.now();
      await api(`/v1/records/${object}?limit=25`);
      listLat.push(performance.now() - t0);
    }
    let rev = (await api(`/v1/records/${object}/${rowID(5)}`)).value.record.revision;
    for (let i = 0; i < 25; i++) {
      const t0 = performance.now();
      const ans = await submitStrict(ctx, object, rowID(5), "edit", { note: `scale-${label}-${r}-${i}` }, rev);
      rev = ans.value.record.revision ?? (rev + 1);
      writeLat.push(performance.now() - t0);
    }
    const impCount = 400;
    const csv = ["id,note,value,group", ...Array.from({ length: impCount }, (_, i) => `zsc-${label}-${r}-${String(i).padStart(4, "0")},Scale ${i},${i},Group ${i % 20}`)].join("\n") + "\n";
    const tImp = performance.now();
    const impRes = await rawCall("POST", `/v1/import/${encodeURIComponent(object)}`, "loadadmin", Buffer.from(csv), "text/csv", {}, 300000);
    if (impRes.status !== 200) throw Error(`scale import HTTP ${impRes.status}`);
    const impMsPerRow = Math.round(((performance.now() - tImp) / impCount) * 1000) / 1000;
    rounds.push({ round: r, recordP50Ms: distribution(recLat).p50Ms, listP50Ms: distribution(listLat).p50Ms, writeP50Ms: distribution(writeLat).p50Ms, importMsPerRow: impMsPerRow });
  }
  const out = {
    label,
    recordP50Ms: median(rounds.map(x => x.recordP50Ms)),
    listP50Ms: median(rounds.map(x => x.listP50Ms)),
    writeP50Ms: median(rounds.map(x => x.writeP50Ms)),
    importMsPerRow: median(rounds.map(x => x.importMsPerRow)),
    rounds,
  };
  await writeFile(join(outDir, `row-scale-${label}.json`), JSON.stringify(out, null, 2));
  process.stdout.write(`row-scale ${label}: rec=${out.recordP50Ms}ms, list=${out.listP50Ms}ms, write=${out.writeP50Ms}ms, imp=${out.importMsPerRow}ms/row\n`);
}

const args = process.argv.slice(2);
const flagVal = (name, def) => {
  const i = args.indexOf(name);
  return i >= 0 && args[i + 1] ? args[i + 1] : def;
};

try {
  if (args.includes("--seed-online")) {
    await seedDataset(Number(flagVal("--rows", process.env.PLATFORM_LOAD_ROWS ?? "10000")));
  } else if (args.includes("--online-round")) {
    const round = Number(flagVal("--online-round", "1"));
    const dur = Number(flagVal("--duration", process.env.PLATFORM_LOAD_DURATION ?? "15"));
    const interval = Number(flagVal("--interval", process.env.PLATFORM_LOAD_INTERVAL ?? "30"));
    const fixture = JSON.parse(await readFile(join(outDir, "fixture.json"), "utf8"));
    const ctx = await loadContext();
    if (round === 1) await runOnlineStage(100, 5, 10, fixture, ctx, false, 0);
    const tiers = [];
    let offset = round * 1500;
    for (const count of [500, 1000, 5000]) {
      const res = await runOnlineStage(count, dur, interval, fixture, ctx, count === 5000, offset);
      offset += 400;
      tiers.push(res);
      process.stdout.write(`online r=${round} u=${count}: list p50/p99=${res.list.p50Ms}/${res.list.p99Ms}ms, rec p50/p95=${res.record.p50Ms}/${res.record.p95Ms}ms, edit p95/p99=${res.edit.p95Ms}/${res.edit.p99Ms}ms, sse p95=${res.ssePush.p95Ms}ms (${res.ssePush.received}/${count})\n`);
      await delay(500);
    }
    await writeFile(join(outDir, `online-round-${round}.json`), JSON.stringify({ round, tiers }, null, 2));
  } else if (args.includes("--memory-check")) {
    await runMemoryCheck(Number(flagVal("--pid", "0")), flagVal("--binary", ".build/host/platform-server"));
  } else if (args.includes("--import-round")) {
    await runImportRound(Number(flagVal("--import-round", "1")), Number(flagVal("--size", "10000")));
  } else if (args.includes("--saturation-round")) {
    await runSaturation(Number(flagVal("--saturation-round", "1")), Number(flagVal("--concurrency", "1")), Number(flagVal("--duration", "30")));
  } else if (args.includes("--seed-bulk")) {
    await seedBulk(Number(flagVal("--from", "0")), Number(flagVal("--count", "5000")));
  } else if (args.includes("--member-bench")) {
    await runMemberBench(flagVal("--scale", "5000"), Number(flagVal("--count", "15")));
  } else if (args.includes("--row-scale-bench")) {
    await runRowScaleBench(flagVal("--label", "1k"));
  } else if (args.includes("--summarize")) {
    const files = await readdir(outDir);
    const readJson = async name => JSON.parse(await readFile(join(outDir, name), "utf8"));
    const impRounds = await Promise.all(files.filter(f => /^import-round-\d+\.json$/.test(f)).sort().map(readJson));
    const onlineRounds = await Promise.all(files.filter(f => /^online-round-\d+\.json$/.test(f)).sort().map(readJson));
    const summary = {
      import10k: impRounds.length ? {
        rounds: impRounds.length,
        medianElapsedSeconds: median(impRounds.map(r => r.elapsedSeconds)),
        medianRowsPerSecond: median(impRounds.map(r => r.rowsPerSecond)),
        medianMsPerRow: median(impRounds.map(r => r.msPerRow)),
        concurrentReadP95Ms: median(impRounds.map(r => r.concurrentRead?.p95Ms)),
        concurrentEditP95Ms: median(impRounds.map(r => r.concurrentEdit?.p95Ms)),
      } : null,
      online: [500, 1000, 5000].map(u => {
        const stages = onlineRounds.map(r => r.tiers.find(t => t.users === u)).filter(Boolean);
        return stages.length ? {
          users: u,
          rounds: stages.length,
          recordP50Ms: median(stages.map(s => s.record.p50Ms)),
          recordP95Ms: median(stages.map(s => s.record.p95Ms)),
          listP50Ms: median(stages.map(s => s.list.p50Ms)),
          listP95Ms: median(stages.map(s => s.list.p95Ms)),
          listP99Ms: median(stages.map(s => s.list.p99Ms)),
          editP50Ms: median(stages.map(s => s.edit.p50Ms)),
          editP95Ms: median(stages.map(s => s.edit.p95Ms)),
          editP99Ms: median(stages.map(s => s.edit.p99Ms)),
          ssePushP50Ms: median(stages.map(s => s.ssePush.p50Ms)),
          ssePushP95Ms: median(stages.map(s => s.ssePush.p95Ms)),
          allDelivered: stages.every(s => s.ssePush.received === u),
        } : null;
      }).filter(Boolean),
      saturation: await Promise.all([1, 4, 16, 64].map(async c => {
        const satFiles = files.filter(f => new RegExp(`^sat-c${c}-round-\\d+\\.json$`).test(f)).sort();
        const rounds = await Promise.all(satFiles.map(readJson));
        return rounds.length ? {
          concurrency: c,
          rounds: rounds.length,
          opsPerSecond: median(rounds.map(r => r.opsPerSecond)),
          p50Ms: median(rounds.map(r => r.latency.p50Ms)),
          p95Ms: median(rounds.map(r => r.latency.p95Ms)),
          p99Ms: median(rounds.map(r => r.latency.p99Ms)),
          retryRatePct: median(rounds.map(r => r.retryRatePct)),
          errorRatePct: median(rounds.map(r => r.errorRatePct)),
          laneAlertTriggered: rounds.some(r => r.laneAlertTriggered),
        } : null;
      })).then(a => a.filter(Boolean)),
      memory: files.includes("memory.json") ? await readJson("memory.json") : null,
      extra: files.includes("scale-and-recovery.json") ? await readJson("scale-and-recovery.json") : null,
    };
    await writeFile(join(outDir, "summary.json"), JSON.stringify(summary, null, 2));
    process.stdout.write(JSON.stringify(summary, null, 2) + "\n");
  } else {
    throw Error("Unknown mode");
  }
} finally {
  agent.destroy();
}
