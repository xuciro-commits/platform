import { execFile } from "node:child_process";
import { createServer as proxyServer } from "node:http";
import { createServer, type Socket } from "node:net";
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

async function capture(page: Page, type: string, revision: number, offline: () => Promise<void>) {
  const work = mkdtempSync(join(tmpdir(), "field-"));
  const bin = join(work, "meridian");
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
      ...["pallet", "binding", "station", "source", "proof"].map(name => ({name, title: name, type: "text"})),
      {name: "capturedat", title: "Captured at", type: "datetime"},
      {name: "net", title: "Mass", type: "quantity", dimension: "mass"},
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
    pages: [type], groups: [{id: "field", title: "Field", pages: [type]}],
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
  const result = await hostJSON<{ record: {revision: number} }>(page, "/v1/records/" + type + "/" + id);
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
    await expect.poll(async () => (await hostJSON<{ready:boolean}>(page, "/v1/packages/" + id + "/readiness?version=" + version)).ready, {timeout:60_000}).toBe(true);
  }
  for (const [member, app, role] of [["admin-1","uom","user"],["admin-1","item","user"],["admin-1","inventory","keeper"],["admin-1","field","keeper"],["user-1","field","meter"],["manager-1","field","actuator"],["admin-1","build","builder"]]) {
    await submit(page, "platform.member.grant", "platform.member", member, { app, role });
  }
  for (const contract of ["measure.mass/1","label.print/1","field.alert/1","field.execute/1"]) {
    await submit(page, "platform.protocol.bind", "platform.protocol", contract, { provider: "build" });
  }
  const connections = await hostJSON<{records:{name:string;id:string}[]}>(page,"/v1/records/build.connection");
  const ring = connections.records.find(c=>c.name==="fieldring")!;
  await submit(page,"build.connection.configure","build.connection",ring.id,{ address:"https://telemetry.platform.internal" });
  await submit(page,"build.connection.check","build.connection",ring.id,{});
  await expect.poll(async()=> (await hostJSON<{record:{state:string}}>(page,"/v1/records/build.connection/"+ring.id)).record.state).toBe("ready");
  const type = "inventory.dockvisit";
  const action = (name: string, data: Record<string, unknown>) => submit(page, type + "." + name, type, id, data);
  const kg = (amount: string) => ({ amount, unit: "kg" });
  const point = "WP-1";
  const bind = async (key: string, source: string) => {
    await submit(page, "field.binding.create", "field.binding", key, { station, source, operatorid: "user-1", referenceg: 1000 });
    await submit(page, "field.binding.verify", "field.binding", key, { zerog: 0, testg: 1000 });
  };
  await submit(page, "field.station.create", "field.station", station, { title: "Dock A", team: "Dock crew", urgent:true, owner: "user-1", lead: "admin-1" });
  await bind(point, "A/out");
  await action("create", { title: pallet, warehouse: "MAIN", declaredmass: kg("50") });
  await action("assignzone", { zone: station });
  await action("manualverify", { reason: "Receiving dock" });
  const post = { on: "2026-12-15", clearingmass: kg("50"), receivedmass: kg("50") };
  await expect(action("postunload", post)).rejects.toThrow();
  const jobs = () => hostJSON<{records:{id:string;state:string;work:string;binding:string}[]}>(page, "/v1/records/field.measurement?limit=10");
  await expect.poll(async () => (await jobs()).records, {timeout:15000}).toHaveLength(1);
  const task = (await jobs()).records[0];
  expect(task).toMatchObject({state:"waiting",work:"inventory.dockvisit/"+id});
  await signIn(page,"user-1 · blank");
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Settings", exact: true }).click();
  await page.getByRole("navigation", {name:"Settings sections"}).getByText("Field devices", {exact:true}).click();
  await page.getByRole("button",{name:"Generate pairing code"}).click({timeout:5000});
  const code=await page.getByText(/^[A-Z2-7]{12}$/).innerText({timeout:5000});
  const work = mkdtempSync(join(tmpdir(), "paired-"));
  const bin = join(work, "meridian");
  const pending = join(work, "pending");
  const run = promisify(execFile);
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
      method:"POST", body: Buffer.concat(body),
      headers:{Authorization:req.headers.authorization ?? "", "Platform-Tenant":"blank", "Content-Type":"application/json"},
    });
    const response = await reply.text();
    if (reply.ok && JSON.parse(Buffer.concat(body).toString()).kind === "poll") {
      lastPoll = (JSON.parse(response).jobs ?? []).map((job: {scan:string}) => job.scan);
    }
    res.writeHead(reply.status).end(response);
  });
  await new Promise<void>(resolve => scale.listen(0, "127.0.0.1", resolve));
  await new Promise<void>(resolve => proxy.listen(0, "127.0.0.1", resolve));
  try {
    await run("go", ["build", "-o", bin, "./cmd/meridian"], {
      cwd:fileURLToPath(new URL("../../capabilities/field/",import.meta.url)),env:{...process.env, CGO_ENABLED:"0"},
    });
    const local = proxy.address(), addr = scale.address();
    if (!local || typeof local === "string" || !addr || typeof addr === "string") throw Error("no instrument endpoint");
    const start = () => run(bin,["serve","-home",work,"-host","http://127.0.0.1:"+local.port,"-tenant","blank","-endpoint","tcp://127.0.0.1:"+addr.port],{timeout:50000});
    let daemon = start();
    daemon.child.stdin!.write(code+"\n");
    let exit = daemon.then(result=>result.stderr, error=>String(error.stderr));
    try {
      await page.goto("/field/field.station");
      const inspector = page.getByRole("complementary",{name:"Spatial subjects"});
      await expect(inspector.getByText("0 g",{exact:true})).toBeVisible({timeout:7000});
      await expect(inspector.getByText("Reading stable",{exact:true})).toBeVisible();
      expect((await page.request.post("/v1/field/claim",{data:{tenant:"blank",code}})).status()).toBe(403);
      const instant = new Date().toISOString();
      await expect(submit(page,"field.measurement.capture","field.measurement",task.id,{
        scan:pallet,binding:point,started:instant,captured:instant,firstseq:10,lastseq:11,mass:kg("50"),
      })).rejects.toThrow(/Verify the assigned instrument/);
      daemon.child.stdin!.write("unknown\n");
      online=false;
      daemon.child.stdin!.write(pallet+"\n");
      weight="50.000";
      await expect.poll(()=>readdirSync(pending).filter(name=>name.startsWith("field-"))).toHaveLength(1);
      const path = join(pending,readdirSync(pending).find(name=>name.startsWith("field-"))!);
      const saved = readFileSync(path);
      expect(JSON.parse(saved.toString()).result.last.value).toBe("50000");
      await signIn(page,"admin-1 · blank");
      await action("edit",{remark:"Trailer 09"});
      expect((await jobs()).records[0].state).toBe("waiting");
      expect(connectionsOpened).toBe(1);
      daemon.child.kill("SIGKILL");
      await exit;
      expect(readFileSync(path)).toEqual(saved);
      online=true;
      daemon=start();
      exit=daemon.then(result=>result.stderr,error=>String(error.stderr));
      await expect.poll(()=>readdirSync(pending),{timeout:9000}).toHaveLength(0);
      writeFileSync(path,saved);
      await expect.poll(()=>readdirSync(pending)).toHaveLength(0);
      await page.goto("/field/field.station");
      await expect(inspector.getByText("50000 g",{exact:true})).toBeVisible();
      await expect.poll(()=>lastPoll).toEqual([]);
      weight="0.000";
      await expect(inspector.getByText("0 g",{exact:true})).toBeVisible();
      await expect(inspector.getByText("Reading stable",{exact:true})).toBeVisible();
      await submit(page,"field.measurement.create","field.measurement","LATE",{station,scan:"P-07",work:"second-load"},0);
      await expect.poll(()=>lastPoll).toEqual(["P-07"]);
      online=false;
      daemon.child.stdin!.write("P-07\n");
      weight="40.000";
      await expect.poll(()=>readdirSync(pending).filter(name=>name.startsWith("field-"))).toHaveLength(1);
      await submit(page,"field.binding.retire","field.binding",point,{});
      await bind("WP-2","B/out");
      online=true;
      await expect.poll(()=>readdirSync(pending),{timeout:9000}).toHaveLength(0);
      expect((await jobs()).records.find(job=>job.id==="LATE")).toMatchObject({state:"captured",binding:point});
      await expect(inspector.getByText("0 g",{exact:true})).toHaveCount(0);
      expect(await exit).toContain("channel access denied");
      expect(connectionsOpened).toBe(2);
      const old = JSON.parse(readFileSync(join(work,"link.json"),"utf8"));
      const retired=await fetch(origin+"/v1/field/channel",{method:"POST",headers:{"Platform-Tenant":"blank",Authorization:"Bearer "+old.Token,"Content-Type":"application/json"},body:JSON.stringify({kind:"incident",job:task.id,reason:"interrupted",captured:Date.now()*1000})});
      expect(retired.ok).toBe(false);
      writeFileSync(path,saved);
      await run(bin,["sync","-home",work]);
      expect(readdirSync(pending)).toHaveLength(0);
      await signIn(page,"user-1 · blank");
      await page.getByRole("button", { name: "Account", exact: true }).click();
      await page.getByRole("menuitem", { name: "Settings", exact: true }).click();
      await page.getByRole("navigation", {name:"Settings sections"}).getByText("Field devices", {exact:true}).click();
      await page.getByRole("button",{name:"Revoke",exact:true}).click();
      await expect(page.getByText("Meridian · "+point,{exact:true})).toHaveCount(0);
      await page.getByRole("button",{name:"Generate pairing code"}).click();
      const nextCode = await page.getByText(/^[A-Z2-7]{12}$/).innerText({timeout:5000});
      await signIn(page,"admin-1 · blank");
      writeFileSync(path,saved);
      await expect(run(bin,["sync","-home",work])).rejects.toThrow(/access denied/);
      expect(readFileSync(path)).toEqual(saved);
      await exerciseRecovery(page,bin,join(work,"replacement"),nextCode);
    } finally {
      daemon.child.kill("SIGINT");
      const errors = await exit;
      if (!errors.includes("channel access denied")) console.log(errors.slice(-500));
    }
  } finally {
    proxy.close();
    scale.close();
    rmSync(work,{recursive:true,force:true});
  }
  expect((await jobs()).records.find(job=>job.id===task.id)).toMatchObject({state:"captured",binding:point});
  await action("checkmass", { gross: kg("55"), tare: kg("5") });
  await action("postunload", post);
  await expect(action("postunload", post)).rejects.toThrow();
  await action("requestlabel",{});
  await expect.poll(async () => (await hostJSON<{records:{code:string}[]}>(page,"/v1/records/field.label")).records[0]?.code).toBe(id);
  await expect(action("handover",{labelcode:id})).rejects.toThrow();
  const serial=await executeStation(page);
  await expect(action("handover",{labelcode:id})).rejects.toThrow();
  await action("handover",{labelcode:serial});
  await expect(action("handover",{labelcode:serial})).rejects.toThrow();
  const manual = "DOCK-28";
  await submit(page,type+".create",type,manual,{title:pallet,warehouse:"MAIN",declaredmass:kg("50")},0);
  await submit(page,type+".assignzone",type,manual,{zone:station});
  await submit(page,type+".manualverify",type,manual,{reason:"Receiving dock"});
  const secondJob = async () => (await jobs()).records.find(row=>row.work==="inventory.dockvisit/"+manual);
  await expect.poll(async ()=>(await secondJob())?.state).toBe("waiting");
  await submit(page,type+".reviewmass",type,manual,{gross:kg("55"),tare:kg("5"),massreason:"Checked on spare scale"});
  await expect.poll(async ()=>(await secondJob())?.state).toBe("closed");
  const reviewId = (await secondJob())!.id;
  await signIn(page,"user-1 · blank");
  await submit(page,"field.incident.create","field.incident","DIFFERENCE",{
    reason:"variance",binding:"WP-2",job:reviewId,occurred:new Date().toISOString(),
  },0);
  await signIn(page,"admin-1 · blank");
  const postManual = (mass:string)=>submit(page,type+".postunload",type,manual,{...post,clearingmass:kg(mass),receivedmass:kg(mass)});
  await expect(postManual("50")).rejects.toThrow(/outstanding measurement/);
  await signIn(page,"user-1 · blank");
  await page.goto("/field/field.incident/DIFFERENCE");
  await expect(page.getByText("variance",{exact:true}).first()).toBeVisible();
  await resolveIncident(page,"DIFFERENCE","SECOND-PHOTO");
  await expect(postManual("50")).rejects.toThrow(/outstanding measurement/);
  await submit(page,type+".reviewmass",type,manual,{gross:kg("54"),tare:kg("5"),massreason:"Supervisor confirmed 49 kg"});
  await postManual("49");
  await restartHost("replay");
  const record = await hostJSON<{record: {state: string; labelcode:string}}>(page, "/v1/records/" + type + "/" + id);
  expect(record.record).toMatchObject({state:"handedover", labelcode:serial});
  await page.goto("/inventory/" + type + "/" + id);
  await expect(page.getByText(pallet, {exact:true}).first()).toBeVisible();
});

async function exerciseRecovery(page: Page, bin: string, home: string, code: string) {
  const run = promisify(execFile);
  const sql = async (query: string) => (await run("docker", [...JSON.parse(process.env.TRUNK_FIELD_PSQL!),query],{timeout:10000})).stdout.trim();
  const pending = join(home,"pending");
  const names = () => readdirSync(pending);
  const files = (prefix:string) => names().filter(name=>name.startsWith(prefix));
  const incidents = async () => (await hostJSON<{records:{id:string;reason:string;state:string;owner:string;due:string;job:string}[]}>(page,"/v1/records/field.incident")).records;
  const job = async (key:string) => (await hostJSON<{record:{state:string;mass?:{amount:string};firstseq:number;lastseq:number}}>(page,"/v1/records/field.measurement/"+key)).record;
  const origin = "http://127.0.0.1:"+process.env.PLATFORM_TRUNK_HOST_PORT;
  let hz=10, grams=0, seq=0, connected=true, active: Socket | undefined;
  const source = createServer(socket=>{
    if(!connected){socket.destroy();return;}
    active=socket;
    socket.on("error",()=>socket.destroy());
    socket.once("data",handshake=>{
      if(handshake.toString()!=="meridian/1 measure.mass/1 g B/out WP-2\n"){socket.destroy();return;}
      let at=Date.now()*1000;
      const timer=setInterval(()=>{
        const now=Date.now()*1000;
        let chunk="";
        for(;at<=now;at+=1_000_000/hz) chunk+=(++seq)+","+at+","+grams+",g\n";
        if(chunk) socket.write(chunk);
      },4);
      socket.on("close",()=>clearInterval(timer));
    });
  });
  await new Promise<void>(resolve=>source.listen(0,"127.0.0.1",resolve));
  const addr=source.address();
  if(!addr||typeof addr==="string")throw Error("missing driver port");
  const start=()=>{
    const proc=run(bin,["serve","-host",origin,"-tenant","blank","-home",home,"-protocol","driver/1","-endpoint","tcp://127.0.0.1:"+addr.port],{timeout:90000});
    const exit=proc.then(r=>r.stderr,e=>String(e.stderr));
    let armed=0;
    proc.child.stdout!.on("data",line=>{if(String(line).includes("armed WP-2"))armed++;});
    return {proc,exit,armed:()=>armed};
  };
  for(const key of ["POWER","HZ10","HZ100","HZ1000"]){
    await submit(page,"field.measurement.create","field.measurement",key,{station,work:"stress/"+key,scan:key},0);
  }
  let daemon=start();
  daemon.proc.child.stdin!.write(code+"\n");
  const scan=(key:string)=>daemon.proc.child.stdin!.write(key+"\n");
  const inspector=page.getByRole("complementary",{name:"Spatial subjects"});
  let arms=0;
  const empty=async()=>{
    grams=0;
    await expect.poll(daemon.armed).toBe(++arms);
    await expect(inspector.getByText("0 g",{exact:true})).toBeVisible();
    await expect(inspector.getByText("Reading stable",{exact:true})).toBeVisible();
  };
  try {
    await page.goto("/field/field.station");
    await empty();
    scan("POWER");
    await expect.poll(()=>files("active-")).toHaveLength(1);
    daemon.proc.child.kill("SIGKILL");
    await daemon.exit;
    daemon=start();
    arms=0;
    await expect.poll(async()=> (await incidents()).length,{timeout:9000}).toBe(1);
    const issue=(await incidents())[0];
    expect(issue).toMatchObject({state:"open",owner:"user-1",reason:"interrupted",job:"POWER"});
    expect((await job("POWER")).state).toBe("waiting");
    const inbox = async () => (await hostJSON<{items?:{title:string;ref?:string}[]}>(page,"/v1/inbox/items?tab=notifications&limit=50")).items??[];
    await expect.poll(async()=> (await inbox()).filter(i=>i.title.startsWith("Field incident overdue") && i.ref==="field.incident/"+issue.id).length,{timeout:6000}).toBe(1);
    await empty();
    for(const rate of [10,100,1000]){
      hz=rate;
      const key="HZ"+rate;
      const before=await sql("select max(seq) from journal where tenant='blank'");
      expect(before).toMatch(/^\d+$/);
      const start=performance.now();
      scan(key);
      grams=50000;
      await expect.poll(async()=> (await job(key)).state,{intervals:[50,100],timeout:9000}).toBe("captured");
      const elapsed=performance.now()-start;
      const result=await job(key);
      expect(result.mass?.amount).toBe("50000");
      const points=Number(result.lastseq)-Number(result.firstseq)+1;
      expect(points).toBe(1+rate*0.3);
      const rows=await sql("select kind,octet_length(body::text) from journal where tenant='blank' and seq>"+before);
      console.log("Meridian",rate,"Hz",points,"stable samples",elapsed.toFixed(1),"ms scan to visible",rows);
      expect(rows).toMatch(/^accepted-result\|[1-9]\d*$/);
      await empty();
    }
    connected=false;
    active?.destroy();
    await expect.poll(async()=> (await incidents()).length,{timeout:9000}).toBe(2);
    connected=true;
    await expect.poll(async()=> (await incidents()).find(i=>i.reason==="disconnected")?.state,{timeout:9000}).toBe("closed");
    expect((await incidents()).find(i=>i.id===issue.id)?.state).toBe("open");
    await signIn(page,"user-1 · blank");
    await expect.poll(async()=> (await inbox()).some(i=>i.title.startsWith("Field incident") && i.ref==="field.incident/"+issue.id)).toBe(true);
    await page.goto("/field/field.incident");
    await expect(page.getByText("interrupted",{exact:true}).first()).toBeVisible();
    await resolveIncident(page,issue.id,"POWER-PHOTO");
    expect((await incidents()).find(i=>i.id===issue.id)?.state).toBe("closed");
  } finally {
    daemon.proc.child.kill("SIGINT");
    const stderr=await daemon.exit;
    if(stderr) console.log(stderr.slice(-550));
    active?.destroy();
    source.close();
  }
}

async function resolveIncident(page: Page, issueId: string, file: string) {
    const uploaded=await page.request.post("/v1/files?name=scale.png",{
      headers:{...await sessionHeaders(page),"Content-Type":"image/png"},data:await page.screenshot(),
    });
    expect(uploaded.status()).toBe(200);
    await submit(page,"files.file.attach","files.file",file,{...await uploaded.json(),target:"field.incident/"+issueId},0);
    await submit(page,"field.incident.inspect","field.incident",issueId,{photo:file,repeated:{amount:"49",unit:"kg"}});
    await expect(submit(page,"field.incident.verify","field.incident",issueId,{resolution:"self"})).rejects.toThrow();
    await signIn(page,"admin-1 · blank");
    await submit(page,"field.incident.verify","field.incident",issueId,{resolution:"Reweighed on the spare scale"});
}

async function executeStation(page: Page) {
  const endpoint = "OUTPUT";
  await submit(page,"field.endpoint.create","field.endpoint",endpoint,{station,operatorid:"manager-1",device:"Port7",capability:"label.print/1"},0);
  const operations=async()=> (await hostJSON<{records:{id:string;work:string;state:string;serial:string;reason:string}[]}>(page,"/v1/records/field.execution")).records;
  const operation=async(work:string)=>(await operations()).find(o=>o.work===work);
  const waitFor=async(work:string,state:string)=>expect.poll(async()=>(await operation(work))?.state,{timeout:8000}).toBe(state);
  await waitFor(id,"requested");
  for(const work of ["BUSY","LOCKED","LOST","LATE","OTHER","REFUSE","LOCK2","RACE","RACE2","EXPIRED","SUSPENDED"]){
    await submit(page,"field.execution.create","field.execution",work,{station,work,capability:"label.print/1"},0);
  }
  await signIn(page,"manager-1 · blank");
  await page.getByRole("button",{name:"Account",exact:true}).click();
  await page.getByRole("menuitem",{name:"Settings",exact:true}).click();
  await page.getByRole("navigation",{name:"Settings sections"}).getByText("Field devices",{exact:true}).click();
  await page.getByRole("button",{name:"Generate pairing code"}).click({timeout:5000});
  const code=await page.getByText(/^[A-Z2-7]{12}$/).innerText({timeout:5000});
  const home=mkdtempSync(join(tmpdir(),"actuator-"));
  const mode=join(home,"permit"), bin=join(home,"meridian");
  const run=promisify(execFile);
  const emitted:string[]=[];
  let tag="",ready=false, refuse=false;
  const dispatch=async(work:string)=>{
    const row=await operation(work);
    const runs=await hostJSON<{records:{id:string;subject:string;state:string;revision:number}[]}>(page,"/v1/records/build.dispatch");
    return runs.records.find(x=>x.subject==="field.execution/"+row?.id);
  };
  const bridge=createServer(socket=>{
    socket.on("error",()=>socket.destroy());
    let buffer="";
    socket.on("data",chunk=>{
      buffer+=chunk.toString();
      while(buffer.includes("\n")){
        const end=buffer.indexOf("\n");
        const frame=JSON.parse(buffer.slice(0,end));
        buffer=buffer.slice(end+1);
        if(frame.prepare){
          socket.write(JSON.stringify({state:refuse?"locked":"ready",serial:frame.prepare})+"\n");
          continue;
        }
        const {serial,work,source,capability,expires}=frame.execute;
        if(source!=="Port7"||capability!=="label.print/1"||Date.now()*1000>=expires||readFileSync(mode,"utf8")!=="ready"){socket.destroy();return;}
        const bytes=Buffer.from(frame.body,"base64").toString();
        if(!bytes.includes("^FD"+serial+"^FS")){socket.destroy();return;}
        emitted.push(work);
        if(work==="LOST"){socket.destroy();return;}
        if(work===id)tag=serial;
        socket.end(JSON.stringify({state:"done",serial:work==="LATE"?tag:serial})+"\n");
      }
    });
  });
  await new Promise<void>(resolve=>bridge.listen(0,"127.0.0.1",resolve));
  const addr=bridge.address();
  if(!addr||typeof addr==="string")throw Error("missing output controller");
  const start=()=>{
    const proc=run(bin,["execute","-home",home,"-tenant","blank","-host","http://127.0.0.1:"+process.env.PLATFORM_TRUNK_HOST_PORT,
      "-endpoint","tcp://127.0.0.1:"+addr.port,"-protocol","zpl","-interlock",mode],{timeout:60000});
    proc.child.stdout!.on("data",data=>{if(String(data).includes("paired"))ready=true;});
    const exit=proc.then(r=>r.stderr,e=>String(e.stderr));
    let diagnostics="";
    proc.child.stderr!.on("data",data=>diagnostics+=String(data));
    return {proc,exit,diagnostics:()=>diagnostics};
  };
  try {
    await run("go",["build","-o",bin,"./cmd/meridian"],{cwd:fileURLToPath(new URL("../../capabilities/field/",import.meta.url)),env:{...process.env,CGO_ENABLED:"0"}});
    writeFileSync(mode,"locked");
    let terminal=start();
    const send=(value:string)=>terminal.proc.child.stdin!.write(value+"\n");
    try{
      send(code);
      await expect.poll(()=>ready).toBe(true);
      await expect(submit(page,"field.execution.take","field.execution","LOCKED",{endpoint,serial:"spoof"})).rejects.toThrow(/paired device channel/);
      await signIn(page,"admin-1 · blank");
      send("LOCKED");
      send("LOCK2");
      await waitFor("LOCK2","void");
      await waitFor("LOCKED","void");
      writeFileSync(mode,"busy");
      send("BUSY");
      await waitFor("BUSY","void");
      writeFileSync(mode,"ready");
      refuse=true;
      send("REFUSE");
      await waitFor("REFUSE","void");
      refuse=false;
      send(id);
      await waitFor(id,"done");
      expect(tag).toMatch(/^XR-[A-Z2-7]{20}$/);
      expect(emitted).toEqual([id]);
      await expect(submit(page,"inventory.dockvisit.handover","inventory.dockvisit",id,{labelcode:tag})).rejects.toThrow();
      send(tag);
      await waitFor(id,"scanned");
      send("LOST");
      await expect.poll(()=>emitted).toEqual([id,"LOST"]);
      await waitFor("LOST","unknown");
      terminal.proc.child.kill("SIGKILL");
      await terminal.exit;
      terminal=start();
      send("OTHER");
      await waitFor("OTHER","void");
      send("LOST");
      await expect.poll(terminal.diagnostics).toContain("not dispatched LOST");
      await restartHost("replay");
      expect((await operation("LOST"))?.state).toBe("unknown");
      expect(emitted).toEqual([id,"LOST"]);
      await expect.poll(async()=> (await dispatch(id))?.state,{timeout:9000}).toBe("completed");
      await expect.poll(async()=> (await dispatch("REFUSE"))?.state).toBe("cancelled");
      const uncertain=(await dispatch("LOST"))!;
      expect(uncertain.state).toBe("unknown");
      for(const outcome of ["retry","retarget","cancel","complete"]){
        await expect(submit(page,"build.dispatch.review","build.dispatch",uncertain.id,{outcome,reason:"Not verified",target:"other"},uncertain.revision)).rejects.toThrow();
      }
      await expect(async()=>{
        await submit(page,"field.execution.inspect","field.execution","LOST",{found:true,serial:(await operation("LOST"))!.serial,reason:"Checked the physical item"});
      }).toPass({timeout:8500});
      await waitFor("LOST","done");
      send("LATE");
      await expect.poll(()=>emitted).toEqual([id,"LOST","LATE"]);
      await expect.poll(terminal.diagnostics).toContain("unknown LATE");
      await waitFor("LATE","unknown");
      await expect.poll(async()=> (await dispatch("LOST"))?.state,{timeout:8000}).toBe("completed");
      await expect(async()=>{
        await submit(page,"field.execution.inspect","field.execution","LATE",{found:false,reason:"No item on the output tray"});
      }).toPass({timeout:8500});
      await waitFor("LATE","void");
      await expect.poll(async()=> (await dispatch("LATE"))?.state).toBe("cancelled");
      const grant=JSON.parse(readFileSync(join(home,"link.json"),"utf8"));
      const channel=async (body:Record<string,unknown>)=>fetch("http://127.0.0.1:"+process.env.PLATFORM_TRUNK_HOST_PORT+"/v1/field/channel",{
        method:"POST",headers:{Authorization:"Bearer "+grant.Token,"Platform-Tenant":"blank","Content-Type":"application/json"},body:JSON.stringify(body),
      });
      const release=(scan:string,age=0)=>channel({kind:"take",scan,captured:(Date.now()-age)*1000});
      await release("EXPIRED",6000);
      await waitFor("EXPIRED","void");
      await submit(page,"field.endpoint.hold","field.endpoint",endpoint,{});
      await release("SUSPENDED");
      await waitFor("SUSPENDED","void");
      await submit(page,"field.endpoint.enable","field.endpoint",endpoint,{});
      const pair=await Promise.all([release("RACE"),release("RACE2")]);
      const grants=await Promise.all(pair.map(async r=>r.ok?(await r.json()).serial:null));
      expect(grants.filter(Boolean)).toHaveLength(1);
      const [winner,loser]=grants[0]?["RACE","RACE2"]:["RACE2","RACE"];
      await waitFor(winner,"unknown");
      await waitFor(loser,"void");
      expect((await release(winner)).ok).toBe(false);
      expect((await channel({kind:"result",scan:winner,serial:tag,value:"done",reason:"late"})).ok).toBe(false);
      expect((await channel({kind:"scan",scan:tag,serial:(await operation("LOST"))!.serial})).ok).toBe(false);
      expect(emitted).toEqual([id,"LOST","LATE"]);
      return tag;
    } finally {
      terminal.proc.child.kill("SIGINT");
      const errors=await terminal.exit;
      if(!tag) console.log(errors.slice(-450));
    }
  } finally {
    bridge.close();
    rmSync(home,{recursive:true,force:true});
  }
}
