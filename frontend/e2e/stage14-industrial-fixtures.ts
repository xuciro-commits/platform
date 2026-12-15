import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { request as httpRequest } from "node:http";
import { join } from "node:path";

export const WASM_SOLVER_GO_SOURCE = `//go:build wasip1

package main

import ("encoding/json"; "fmt"; "io"; "os"; "sort")

type solveOrder struct { ID string \`json:"id"\`; Revision int \`json:"revision"\`; HoursMilli int64 \`json:"hoursMilli"\`; Urgent bool \`json:"urgent"\` }
type solveCenter struct { ID string \`json:"id"\`; DailyHoursMilli int64 \`json:"dailyHoursMilli"\` }
type solveInput struct { BaseDate string \`json:"baseDate"\`; Centers []solveCenter \`json:"centers"\`; Orders []solveOrder \`json:"orders"\` }
type proposalEdit struct { Schema string \`json:"schema"\`; Type string \`json:"type"\`; ID string \`json:"id"\`; Payload string \`json:"payload"\`; Revision int \`json:"revision"\` }
func emit(v any) { raw, _ := json.Marshal(v); _, _ = os.Stdout.Write(raw) }

func main() {
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	if err != nil { emit(map[string]any{"ok": false, "error": map[string]any{"code": "INVALID_INPUT", "message": err.Error()}}); return }
	var in solveInput
	if err := json.Unmarshal(raw, &in); err != nil || len(in.Centers) == 0 || len(in.Orders) == 0 {
		emit(map[string]any{"ok": false, "error": map[string]any{"code": "INVALID_INPUT", "message": "centers and orders required"}})
		return
	}
	orders := append([]solveOrder(nil), in.Orders...)
	sort.SliceStable(orders, func(i, j int) bool {
		if orders[i].Urgent != orders[j].Urgent { return orders[i].Urgent }
		if orders[i].HoursMilli != orders[j].HoursMilli { return orders[i].HoursMilli > orders[j].HoursMilli }
		return orders[i].ID < orders[j].ID
	})
	loads, edits := make([]int64, len(in.Centers)), make([]proposalEdit, 0, len(orders))
	for idx, ord := range orders {
		best := 0
		for c := 1; c < len(in.Centers); c++ { if loads[c] < loads[best] { best = c } }
		loads[best] += ord.HoursMilli
		dayOffset := int(loads[best] / max(in.Centers[best].DailyHoursMilli, 1))
		date := fmt.Sprintf("%s%02d", in.BaseDate[:8], 20+min(dayOffset+idx, 8))
		payload, _ := json.Marshal(map[string]any{"workcenter": in.Centers[best].ID, "scheduleddate": date})
		edits = append(edits, proposalEdit{Schema: "discretemfg.workorder.schedule", Type: "discretemfg.workorder", ID: ord.ID, Payload: string(payload), Revision: ord.Revision})
	}
	var maxLoad int64
	for _, l := range loads { if l > maxLoad { maxLoad = l } }
	emit(map[string]any{"ok": true, "value": map[string]any{"proposal": map[string]any{"kind": "edit-proposal/v1", "edits": edits}, "assignedCount": len(edits), "maxLoadMilli": maxLoad}})
}
`;

export function unixJSON<T>(socketPath: string, method: string, path: string, body?: unknown): Promise<{ status: number; data: T }> {
  return new Promise((resolve, reject) => {
    const payload = body === undefined ? undefined : Buffer.from(JSON.stringify(body), "utf8");
    const req = httpRequest(
      {
        socketPath,
        path,
        method,
        headers: payload ? { "Content-Type": "application/json", "Content-Length": payload.length } : undefined,
      },
      (res) => {
        const chunks: Buffer[] = [];
        res.on("data", (c) => chunks.push(Buffer.from(c)));
        res.on("end", () => {
          const text = Buffer.concat(chunks).toString("utf8");
          try {
            resolve({ status: res.statusCode ?? 0, data: (text === "ok" ? ("ok" as unknown) : JSON.parse(text)) as T });
          } catch (err) {
            reject(new Error(`invalid JSON from wasm-worker (${res.statusCode}): ${text} (${String(err)})`));
          }
        });
      },
    );
    req.on("error", reject);
    if (payload) req.write(payload);
    req.end();
  });
}

const WORKCENTER_YAML = `namespace: discretemfg
authorityDomain: discretemfg
name: workcenter
title: Work Center
plural: Work Centers
export: true
display: title
fields:
  - {name: title, title: Title, type: text, required: true, search: true, sourceType: user-input}
  - {name: code, title: Center Code, type: text, required: true, search: true, sourceType: user-input}
  - {name: dailyhours, title: Daily Capacity Hours, type: decimal, required: true}
constraints:
  - {name: unique_center_code, kind: unique, fields: [code], message: Center code must be unique}
states:
  - {name: active, title: Active}
  - {name: maintenance, title: Maintenance}
access:
  - {role: planner, read: all, create: true, edit: true}
  - {role: supervisor, read: all, create: true, edit: true}
actions:
  - name: holdmaintenance
    title: Hold Maintenance
    roles: [supervisor]
    from: [active]
    transaction:
      steps:
        - {target: $subject, set: {state: "'maintenance'"}}
  - name: restoreactive
    title: Restore Active
    roles: [supervisor]
    from: [maintenance]
    transaction:
      steps:
        - {target: $subject, set: {state: "'active'"}}
`;

const BOM_YAML = `namespace: discretemfg
authorityDomain: discretemfg
name: bom
title: Bill of Materials
plural: Bills of Materials
export: true
display: title
fields:
  - {name: title, title: Title, type: text, required: true, search: true, sourceType: user-input}
  - {name: productcode, title: Product Code, type: text, required: true, search: true, sourceType: user-input}
  - {name: componentcode, title: Component Code, type: text, required: true, search: true, sourceType: user-input}
  - {name: baseqty, title: Base Component Qty, type: decimal, required: true}
  - {name: setupallowance, title: Setup Allowance, type: decimal, required: true}
  - {name: scraprate, title: BOM Scrap Rate, type: decimal, required: true}
  - {name: unitgrossqty, title: Unit Gross Qty, type: decimal, readOnly: true, formula: "(baseqty + setupallowance) * (1 + scraprate)"}
states:
  - {name: draft, title: Draft}
  - {name: released, title: Released}
access:
  - {role: planner, read: all, create: true, edit: true}
  - {role: supervisor, read: all, create: true, edit: true}
actions:
  - name: activate
    title: Activate BOM
    roles: [planner, supervisor]
    from: [draft]
    transaction:
      steps:
        - {target: $subject, set: {state: "'released'"}}
`;

const SECRET_NOTE_YAML = `namespace: discretemfg
authorityDomain: discretemfg
name: secretnote
title: Internal Costing Note
plural: Internal Costing Notes
display: title
fields:
  - {name: title, title: Title, type: text, required: true, search: true, sourceType: user-input}
  - {name: marginfloor, title: Margin Floor, type: decimal, required: true}
access:
  - {role: supervisor, read: all, create: true, edit: true}
`;

const APP_YAML = `name: discretemfg
title: Discrete Manufacturing
icon: cpu-chip
pages: [discretemfg.workorder, discretemfg.bom, discretemfg.workcenter, discretemfg.secretnote]
resources:
  - {app: build, kind: object, name: discretemfg.workorder}
  - {app: build, kind: object, name: discretemfg.bom}
  - {app: build, kind: object, name: discretemfg.workcenter}
  - {app: build, kind: object, name: discretemfg.secretnote}
  - {app: build, kind: compute, name: capacitatedsolver}
groups:
  - id: scheduling
    title: Scheduling & Execution
    pages: [discretemfg.workorder, discretemfg.bom, discretemfg.workcenter]
    entries:
      - {kind: canvas, id: dispatch-board, title: Dispatch Canvas, view: dispatch-canvas, object: workorder}
  - id: governance
    title: Costing Governance
    pages: [discretemfg.secretnote]
`;

const VIEW_YAML = `name: dispatch-canvas
title: Dispatch Canvas
description: Finite-capacity shopfloor Gantt and dispatch custom view
surfaces: [list, record, canvas]
object: workorder
reads: [workorder, workcenter, bom]
actions: [workorder.schedule]
module: dispatch-canvas.js
`;

const VIEW_JS = `const root = document.getElementById("xirang-view-root");
let probeState = "idle";
function render(ctx) {
  if (!root || !ctx) return;
  root.innerHTML = "";
  const rows = Array.isArray(ctx.records) ? ctx.records : (ctx.record ? [ctx.record] : []);
  const meta = document.createElement("div");
  meta.id = "s14-canvas-meta";
  meta.textContent = ["surface=" + ctx.surface, "origin=" + window.origin, "pkg=" + ctx.packageId, "recordId=" + (ctx.recordId || ""), "count=" + rows.length].join("|");
  root.appendChild(meta);

  const status = document.createElement("div");
  status.id = "s14-canvas-status";
  status.textContent = probeState;
  root.appendChild(status);
  const setStatus = (v) => {
    probeState = v;
    const cur = document.getElementById("s14-canvas-status");
    if (cur) cur.textContent = v;
  };

  const lanes = document.createElement("div");
  lanes.id = "s14-gantt-lanes";
  for (const row of rows) {
    const item = document.createElement("div");
    item.dataset.woId = String(row.id || "");
    item.textContent = [String(row.id || ""), String(row.title || ""), "center=" + String(row.workcenter || ""), "state=" + String(row.state || ""), "gross=" + String(row.grossmaterialqty ?? "")].join(" · ");
    lanes.appendChild(item);
  }
  root.appendChild(lanes);

  const probeBtn = document.createElement("button");
  probeBtn.id = "btn-s14-probe";
  probeBtn.textContent = "Verify sandbox isolation";
  probeBtn.onclick = async () => {
    const out = [];
    try { const p = window.parent.document; out.push("parent=" + (p ? "leaked" : "blocked")); } catch { out.push("parent=blocked"); }
    try { await fetch("https://example.com/exfil"); out.push("net=leaked"); } catch { out.push("net=blocked"); }
    try { await window.XirangView.act({ schema: ctx.namespace + ".workorder.cancel", id: "WO-S14-01", payload: {} }); out.push("act=leaked"); } catch (e) { out.push("act=" + ((e && e.code) || "blocked")); }
    try { await window.XirangView.readRecords({ type: ctx.namespace + ".secretnote" }); out.push("secret=leaked"); } catch (e) { out.push("secret=" + ((e && e.code) || "blocked")); }
    const wcs = await window.XirangView.readRecords({ type: ctx.namespace + ".workcenter" });
    out.push("centers=" + ((wcs && wcs.records && wcs.records.length) || 0));
    setStatus(out.join("|"));
  };
  root.appendChild(probeBtn);

  const dispatchBtn = document.createElement("button");
  dispatchBtn.id = "btn-s14-schedule-wo1";
  dispatchBtn.textContent = "Dispatch WO-S14-01";
  dispatchBtn.onclick = async () => {
    try {
      const res = await window.XirangView.act({
        schema: ctx.namespace + ".workorder.schedule",
        id: "WO-S14-01",
        payload: { workcenter: "WC-CNC-02", scheduleddate: "2026-12-18" }
      });
      setStatus("dispatched:" + ((res && res.status) || "ok"));
    } catch (e) {
      setStatus("err:" + ((e && e.code) || e.message));
    }
  };
  root.appendChild(dispatchBtn);

  const staleBtn = document.createElement("button");
  staleBtn.id = "btn-s14-stale-wo2";
  staleBtn.textContent = "Probe stale revision";
  staleBtn.onclick = async () => {
    try {
      await window.XirangView.act({
        schema: ctx.namespace + ".workorder.schedule",
        id: "WO-S14-02",
        payload: { workcenter: "WC-CNC-01", scheduleddate: "2026-12-19" },
        expectedRevision: 999
      });
      setStatus("stale=unexpected-ok");
    } catch (e) {
      setStatus("stale=" + ((e && e.code) || "err") + ":rev=" + ((e && e.currentRevision) || 0));
    }
  };
  root.appendChild(staleBtn);
}
window.XirangView.onContext(render);
`;

const SOLVER_YAML = `name: capacitatedsolver
title: Finite-Capacity Schedule Solver
description: Generates an Inbox-reviewed edit-proposal/v1 batch schedule balancing CNC work centers across exact decimal lots.
proposal: true
roles: [planner, supervisor]
inputs:
  - {name: scenario, title: Scenario, type: text}
  - {name: wo1rev, title: Work Order Revision, type: number}
outputs:
  - {name: proposal, type: text}
rows:
  - when: ["shift-balance-r2", "2"]
    then:
      - '{"kind":"edit-proposal/v1","edits":[{"schema":"discretemfg.workorder.schedule","type":"discretemfg.workorder","id":"WO-S14-01","payload":"{\\"workcenter\\":\\"WC-CNC-01\\",\\"scheduleddate\\":\\"2026-12-20\\"}","revision":2},{"schema":"discretemfg.workorder.schedule","type":"discretemfg.workorder","id":"WO-S14-02","payload":"{\\"workcenter\\":\\"WC-CNC-02\\",\\"scheduleddate\\":\\"2026-12-21\\"}","revision":1}]}'
  - when: ["shift-balance-r3", "3"]
    then:
      - '{"kind":"edit-proposal/v1","edits":[{"schema":"discretemfg.workorder.schedule","type":"discretemfg.workorder","id":"WO-S14-01","payload":"{\\"workcenter\\":\\"WC-CNC-01\\",\\"scheduleddate\\":\\"2026-12-20\\"}","revision":3},{"schema":"discretemfg.workorder.schedule","type":"discretemfg.workorder","id":"WO-S14-02","payload":"{\\"workcenter\\":\\"WC-CNC-02\\",\\"scheduleddate\\":\\"2026-12-21\\"}","revision":1}]}'
  - when: ["*", "*"]
    then:
      - '{"kind":"edit-proposal/v1","edits":[{"schema":"discretemfg.workorder.schedule","type":"discretemfg.workorder","id":"WO-S14-02","payload":"{\\"workcenter\\":\\"WC-CNC-02\\",\\"scheduleddate\\":\\"2026-12-21\\"}","revision":1}]}'
`;

const LOCALES_ZH_YAML = `"Discrete Manufacturing": "离散精密制造"
"Precision discrete manufacturing with exact decimal bills of materials, finite-capacity scheduling canvas, solver batch proposals and governed in-flight work order upgrades.": "面向离散精密制造的精确十进制物料清单、有限产能专业排程画布、求解器批量提案与受治理在途工单升级套件。"
"Scheduling & Execution": "排程与车间执行"
"Costing Governance": "成本治理"
"Dispatch Canvas": "有限产能派工画布"
"Finite-capacity shopfloor Gantt and dispatch custom view": "有限产能车间甘特与交互式派工专业视图"
"Work Center": "工作中心"
"Work Centers": "工作中心"
"Center Code": "中心编码"
"Daily Capacity Hours": "日产能工时"
"Center code must be unique": "工作中心编码必须唯一"
"Active": "启用"
"Maintenance": "维保停机"
"Hold Maintenance": "进入维保"
"Restore Active": "恢复启用"
"Bill of Materials": "物料清单"
"Bills of Materials": "物料清单"
"Product Code": "成品编码"
"Component Code": "子件编码"
"Base Component Qty": "单件基准用量"
"Setup Allowance": "调机损耗余量"
"BOM Scrap Rate": "清单损耗率"
"Unit Gross Qty": "单件毛需求量"
"Draft": "草稿"
"Released": "已放行"
"Activate BOM": "启用物料清单"
"Work Order": "生产工单"
"Work Orders": "生产工单"
"Title": "标题"
"Order Quantity": "工单数量"
"Snapshot Unit Qty": "快照单件毛耗"
"Old Scrap Percent": "旧版损耗百分比"
"Scrap Rate": "工序损耗率"
"Gross Material Qty": "总物料毛需求"
"Urgent": "加急"
"Priority Tier": "优先级档位"
"Standard": "标准排程"
"Expedite": "加急插单"
"Order Source": "订单来源"
"Direct": "直签订单"
"EDI": "电子数据交换"
"Partner": "生态伙伴"
"Fax": "传真录单"
"Scheduled Date": "排程日期"
"Legacy Note": "旧版车间备注"
"Routing Note": "工艺排程备注"
"Queued": "排队候产"
"Pending Release": "待下达审批"
"Scheduled": "已排程"
"Awaiting Dispatch": "待派工审批"
"Completed": "已完工"
"Cancelled": "已取消"
"Queue Order": "工单入队"
"Legacy Release": "旧版下达申请"
"Schedule Order": "排程派工"
"Dispatch Order": "正式派工申请"
"Shopfloor Supervisor": "车间主管"
"Complete Order": "报工完工"
"Cancel Order": "取消工单"
"Internal Costing Note": "内部成本备忘"
"Internal Costing Notes": "内部成本备忘"
"Margin Floor": "毛利底线"
"Finite-Capacity Schedule Solver": "有限产能排程求解器"
"Generates an Inbox-reviewed edit-proposal/v1 batch schedule balancing CNC work centers across exact decimal lots.": "基于精确十进制批量在多台数控工作中心间均衡负载，生成进入收件箱审阅的批量排程提案。"
"Scenario": "排程场景"
"Work Order Revision": "工单版本号"
"Upgrade discrete work orders to v0.2.0 exact scrap and dispatch governance": "升级离散工单至 v0.2.0 精确损耗率与受治理派工模型"
"Rebind pending shopfloor release approvals to v0.2.0 dispatch governance": "将在途车间下达审批无损改绑至 v0.2.0 派工审批"
"planner": "生产计划员"
"supervisor": "车间主管"
`;

const WORKORDER_V1_YAML = `namespace: discretemfg
authorityDomain: discretemfg
name: workorder
title: Work Order
plural: Work Orders
export: true
display: title
fields:
  - {name: title, title: Title, type: text, required: true, search: true, sourceType: user-input}
  - {name: bom, title: Bill of Materials, type: reference, ref: discretemfg.bom, required: true}
  - {name: workcenter, title: Work Center, type: reference, ref: discretemfg.workcenter, required: true}
  - {name: orderqty, title: Order Quantity, type: decimal, required: true}
  - {name: bomunitqty, title: Snapshot Unit Qty, type: decimal, readOnly: true, from: "bom.unitgrossqty"}
  - {name: oldscrappct, title: Old Scrap Percent, type: integer, required: true}
  - {name: grossmaterialqty, title: Gross Material Qty, type: decimal, readOnly: true, live: "orderqty * bomunitqty * (1 + oldscrappct * 0.01)"}
  - {name: urgent, title: Urgent, type: boolean}
  - {name: ordersource, title: Order Source, type: choice, choices: "direct:Direct,edi:EDI,partner:Partner,legacyfax:Fax", required: true}
  - {name: scheduleddate, title: Scheduled Date, type: date}
  - {name: legacynote, title: Legacy Note, type: text, sourceType: user-input}
states:
  - {name: draft, title: Draft}
  - {name: queued, title: Queued}
  - {name: scheduled, title: Scheduled}
  - {name: pendingrelease, title: Pending Release}
  - {name: completed, title: Completed}
  - {name: cancelled, title: Cancelled}
access:
  - {role: planner, read: all, create: true, edit: true}
  - {role: supervisor, read: all, create: true, edit: true}
actions:
  - name: queue
    title: Queue Order
    roles: [planner]
    from: [draft]
    transaction:
      steps:
        - {target: $subject, set: {state: "'queued'"}}
  - name: schedule
    title: Schedule Order
    roles: [planner, supervisor]
    from: [draft, queued, scheduled]
    inputs:
      - {name: workcenter, title: Work Center, type: reference, ref: discretemfg.workcenter, required: true}
      - {name: scheduleddate, title: Scheduled Date, type: date, required: true}
    transaction:
      steps:
        - {target: $subject, set: {state: "'scheduled'", workcenter: input.workcenter, scheduleddate: input.scheduleddate}}
  - name: legacyrelease
    title: Legacy Release
    roles: [planner]
    from: [draft]
    approval:
      pending: pendingrelease
      levels:
        - {title: Shopfloor Supervisor, role: supervisor}
    transaction:
      steps:
        - {target: $subject, set: {state: "'queued'"}}
  - name: complete
    title: Complete Order
    roles: [supervisor]
    from: [scheduled]
    transaction:
      steps:
        - {target: $subject, set: {state: "'completed'"}}
  - name: cancel
    title: Cancel Order
    roles: [supervisor]
    from: [draft, queued, scheduled]
    transaction:
      steps:
        - {target: $subject, set: {state: "'cancelled'"}}
`;

const WORKORDER_V2_YAML = `namespace: discretemfg
authorityDomain: discretemfg
name: workorder
title: Work Order
plural: Work Orders
export: true
display: title
fields:
  - {name: title, title: Title, type: text, required: true, search: true, sourceType: user-input}
  - {name: bom, title: Bill of Materials, type: reference, ref: discretemfg.bom, required: true}
  - {name: workcenter, title: Work Center, type: reference, ref: discretemfg.workcenter, required: true}
  - {name: orderqty, title: Order Quantity, type: decimal, required: true}
  - {name: bomunitqty, title: Snapshot Unit Qty, type: decimal, readOnly: true, from: "bom.unitgrossqty"}
  - {name: scraprate, title: Scrap Rate, type: decimal, required: true}
  - {name: grossmaterialqty, title: Gross Material Qty, type: decimal, readOnly: true, live: "orderqty * bomunitqty * (1 + scraprate)"}
  - {name: prioritytier, title: Priority Tier, type: choice, choices: "standard:Standard,expedite:Expedite", required: true}
  - {name: ordersource, title: Order Source, type: choice, choices: "direct:Direct,edi:EDI,partner:Partner", required: true}
  - {name: scheduleddate, title: Scheduled Date, type: date}
  - {name: routingnote, title: Routing Note, type: text, sourceType: user-input}
states:
  - {name: draft, title: Draft}
  - {name: scheduled, title: Scheduled}
  - {name: awaitingdispatch, title: Awaiting Dispatch}
  - {name: completed, title: Completed}
  - {name: cancelled, title: Cancelled}
access:
  - {role: planner, read: all, create: true, edit: true}
  - {role: supervisor, read: all, create: true, edit: true}
actions:
  - name: schedule
    title: Schedule Order
    roles: [planner, supervisor]
    from: [draft, scheduled]
    inputs:
      - {name: workcenter, title: Work Center, type: reference, ref: discretemfg.workcenter, required: true}
      - {name: scheduleddate, title: Scheduled Date, type: date, required: true}
    transaction:
      steps:
        - {target: $subject, set: {state: "'scheduled'", workcenter: input.workcenter, scheduleddate: input.scheduleddate}}
  - name: dispatch
    title: Dispatch Order
    roles: [planner]
    from: [draft]
    approval:
      pending: awaitingdispatch
      levels:
        - {title: Shopfloor Supervisor, role: supervisor}
    transaction:
      steps:
        - {target: $subject, set: {state: "'scheduled'"}}
  - name: complete
    title: Complete Order
    roles: [supervisor]
    from: [scheduled]
    transaction:
      steps:
        - {target: $subject, set: {state: "'completed'"}}
  - name: cancel
    title: Cancel Order
    roles: [supervisor]
    from: [draft, scheduled]
    transaction:
      steps:
        - {target: $subject, set: {state: "'cancelled'"}}
`;

const MIGRATIONS_V2_YAML = `migrations:
  - from: 0.1.0
    to: 0.2.0
    title: Upgrade discrete work orders to v0.2.0 exact scrap and dispatch governance
    objects:
      - object: workorder
        renameFields:
          legacynote: routingnote
        fields:
          - {field: scraprate, expr: "oldscrappct * 0.01"}
          - {field: prioritytier, expr: "if(coalesce(urgent, false), 'expedite', 'standard')"}
        dropFields: [oldscrappct, urgent]
        states: {queued: scheduled, pendingrelease: awaitingdispatch}
        choices:
          ordersource: {legacyfax: edi}
    work:
      - kind: approval
        from: workorder.legacyrelease
        policy: rebind
        to: workorder.dispatch
        reason: Rebind pending shopfloor release approvals to v0.2.0 dispatch governance
`;

function manifestYAML(version: string): string {
  return `id: discrete-manufacturing
version: "${version}"
minPlatformVersion: "0.6.0"
authorityDomain: discretemfg
title: Discrete Manufacturing
namespace: discretemfg
description: Precision discrete manufacturing with exact decimal bills of materials, finite-capacity scheduling canvas, solver batch proposals and governed in-flight work order upgrades.
listing:
  icon: cpu-chip
  industries: [manufacturing]
  domains: [production]
  keywords: [manufacturing, bom, scheduling, gantt, solver, work-order]
  stage: preview
  source: {ecosystem: platform, app: discrete-manufacturing, relation: original}
roots:
  - {app: build, kind: app, name: discretemfg}
  - {app: build, kind: compute, name: capacitatedsolver}
artifact: discrete-manufacturing.json
`;
}

export function buildFlagshipIndustrialReleases(ws: string, serverDir: string, env: NodeJS.ProcessEnv) {
  const pkgDir = join(ws, "discrete-manufacturing");
  const writePkg = (rel: string, content: string) => {
    const full = join(pkgDir, rel);
    mkdirSync(join(full, ".."), { recursive: true });
    writeFileSync(full, content, "utf8");
  };
  const pkgBin = join(ws, "pkg-cli");
  execFileSync("go", ["build", "-o", pkgBin, "./cmd/pkg"], { cwd: serverDir, env, stdio: "pipe" });
  const compileRelease = (outName: string) => {
    execFileSync(pkgBin, ["lock", pkgDir], { cwd: serverDir, env, stdio: "pipe" });
    execFileSync(pkgBin, ["check", "-install=false", pkgDir], { cwd: serverDir, env, stdio: "pipe" });
    const outPath = join(ws, outName);
    execFileSync(pkgBin, ["build", "-o", outPath, pkgDir], { cwd: serverDir, env, stdio: "pipe" });
    const bytes = readFileSync(outPath);
    const sha256 = "sha256:" + createHash("sha256").update(bytes).digest("hex");
    return { bytes, sha256 };
  };

  writePkg("package.yaml", manifestYAML("0.1.0"));
  writePkg("objects/workcenter/object.yaml", WORKCENTER_YAML);
  writePkg("objects/bom/object.yaml", BOM_YAML);
  writePkg("objects/secretnote/object.yaml", SECRET_NOTE_YAML);
  writePkg("objects/workorder/object.yaml", WORKORDER_V1_YAML);
  writePkg("applications/discretemfg.yaml", APP_YAML);
  writePkg("views/dispatch-canvas.yaml", VIEW_YAML);
  writePkg("views/dispatch-canvas.js", VIEW_JS);
  writePkg("functions/compute/capacitatedsolver.yaml", SOLVER_YAML);
  writePkg("locales/zh-CN.yaml", LOCALES_ZH_YAML);
  const v1 = compileRelease("discrete-manufacturing-0.1.0.json");
  writeFileSync(join(ws, "discrete-manufacturing.json"), v1.bytes);

  writePkg("package.yaml", manifestYAML("0.2.0"));
  writePkg("objects/workorder/object.yaml", WORKORDER_V2_YAML);
  writePkg("migrations.yaml", MIGRATIONS_V2_YAML);
  const v2 = compileRelease("discrete-manufacturing-0.2.0.json");

  return { v1, v2 };
}
