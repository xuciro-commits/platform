import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";

const MANIFEST_YAML = `id: receiving-governance
version: "0.1.0"
minPlatformVersion: "0.6.0"
authorityDomain: receiving
title: Incoming Exception Governance
namespace: receiving
description: Manufacturing incoming material exception hold, configurable release thresholds, multi-role finance co-sign and immutable release snapshots.
listing:
  icon: shield-check
  industries: [manufacturing]
  domains: [inventory, quality]
  keywords: [receiving, quality, exception, approval, release]
  stage: preview
  source: {ecosystem: platform, app: receiving-governance, relation: original}
roots:
  - {app: build, kind: app, name: receiving}
artifact: receiving-governance.json
`;

const POLICY_OBJECT_YAML = `namespace: receiving
authorityDomain: receiving
name: policy
title: Release rule
plural: Release rules
icon: adjustments-horizontal
display: title
fields:
  - {name: title, title: Rule name, type: text, required: true, search: true, sourceType: user-input}
  - {name: maxdirectamount, title: Direct release limit, type: decimal, required: true}
  - {name: maxvariancepct, title: Direct variance limit (%), type: decimal, required: true}
  - {name: financesignoffnote, title: Co-sign requirement, type: text, required: true, sourceType: user-input}
access:
  - {role: clerk, read: all}
  - {role: finance, read: all}
  - {role: supervisor, read: all, create: true, edit: true}
view:
  version: 1
  layout: table
  columns: [title, maxdirectamount, maxvariancepct, financesignoffnote]
  sort: [{sortKey: title, direction: ascending}]
  group: none
  lanes: ""
  filters: []
  search: ""
`;

const RECEIPT_OBJECT_YAML = `namespace: receiving
authorityDomain: receiving
name: receipt
title: Exception receipt
plural: Exception receipts
icon: clipboard-document-check
display: title
fields:
  - {name: title, title: Batch reference, type: text, required: true, search: true, sourceType: user-input, group: Exception}
  - {name: material, title: Material, type: text, required: true, search: true, sourceType: user-input, group: Exception}
  - {name: supplier, title: Supplier, type: text, required: true, sourceType: user-input, group: Exception}
  - {name: holdreason, title: Blocking reason, type: choice, required: true, choices: "weightvariance:Weight variance exceeded,qualityhold:Inspection deviation,damagedpack:Packaging damage", group: Exception}
  - {name: holddetail, title: Exception details, type: text, required: true, sourceType: user-input, group: Exception}
  - {name: variancepct, title: Measured variance (%), type: decimal, required: true, group: Exception}
  - {name: batchamount, title: Batch amount, type: decimal, required: true, group: Exception}
  - {name: policy, title: Active release rule, type: reference, ref: receiving.policy, required: true, group: Governance}
  - {name: owner, title: Responsible supervisor, type: member, required: true, group: Governance}
  - {name: dueon, title: Action due date, type: date, required: true, group: Governance}
  - {name: appliedrule, title: Accepted rule snapshot, type: text, readOnly: true, group: Release Snapshot}
  - {name: appliedlimit, title: Accepted amount limit snapshot, type: decimal, readOnly: true, group: Release Snapshot}
  - {name: appliedmaxvar, title: Accepted variance limit snapshot (%), type: decimal, readOnly: true, group: Release Snapshot}
  - {name: releasebasis, title: Release basis, type: text, readOnly: true, group: Release Snapshot}
  - {name: releasedby, title: Released by, type: member, readOnly: true, group: Release Snapshot}
  - {name: releasedon, title: Released on, type: date, readOnly: true, group: Release Snapshot}
states:
  - {name: onhold, title: Held from stock, tone: warning}
  - {name: pendingfinance, title: Pending finance co-sign, tone: warning}
  - {name: released, title: Released to stock, tone: success}
  - {name: rejected, title: Returned to supplier, tone: danger}
scope:
  owner: owner
access:
  - {role: clerk, read: all, create: true}
  - {role: supervisor, read: all, create: true, edit: true}
  - {role: finance, read: all}
actions:
  - name: directrelease
    title: Verify and release
    roles: [supervisor]
    from: [onhold]
    inputs:
      - {name: basis, title: Release basis, type: text, required: true, sourceType: user-input}
    transaction:
      guard: "batchamount <= policy.maxdirectamount and variancepct <= policy.maxvariancepct"
      message: Exceeds direct supervisor threshold; submit for finance co-sign
      steps:
        - target: $subject
          set:
            state: "'released'"
            appliedrule: policy.title
            appliedlimit: policy.maxdirectamount
            appliedmaxvar: policy.maxvariancepct
            releasebasis: input.basis
            releasedby: "me()"
            releasedon: "today()"
  - name: escalatefinance
    title: Submit for finance co-sign
    roles: [supervisor]
    from: [onhold]
    inputs:
      - {name: basis, title: Release basis, type: text, required: true, sourceType: user-input}
    approval:
      pending: pendingfinance
      rejected: onhold
      levels:
        - {title: Finance co-sign, role: finance}
    transaction:
      guard: "batchamount > policy.maxdirectamount or variancepct > policy.maxvariancepct"
      message: Within direct threshold; supervisor can release directly
      steps:
        - target: $subject
          set:
            state: "'released'"
            appliedrule: policy.title
            appliedlimit: policy.maxdirectamount
            appliedmaxvar: policy.maxvariancepct
            releasebasis: input.basis
            releasedby: "me()"
            releasedon: "today()"
  - name: rejectreturn
    title: Reject and return
    roles: [supervisor]
    from: [onhold]
    inputs:
      - {name: basis, title: Release basis, type: text, required: true, sourceType: user-input}
    transaction:
      steps:
        - target: $subject
          set:
            state: "'rejected'"
            releasebasis: input.basis
            releasedby: "me()"
            releasedon: "today()"
view:
  version: 1
  layout: table
  columns: [title, holdreason, variancepct, batchamount, owner, dueon, state, appliedrule, appliedlimit, releasebasis, releasedby]
  sort: [{sortKey: dueon, direction: ascending}]
  group: none
  lanes: state
  dates: dueon
  filters: []
  search: ""
  inbox:
    member: owner
    reason: holddetail
    next: [directrelease, escalatefinance]
    immediate: true
    due: dueon
    open:
      state: [onhold]
  reports:
    - {name: holds_by_reason, title: Holds by reason, group: state, subGroup: holdreason, measure: count}
`;

const APP_YAML = `name: receiving
title: Receiving Governance
icon: shield-check
pages: [receiving.receipt, receiving.policy]
resources:
  - {app: build, kind: object, name: receiving.receipt}
  - {app: build, kind: object, name: receiving.policy}
groups:
  - id: operations
    title: Receiving Operations
    pages: [receiving.receipt]
  - id: rules
    title: Rules and thresholds
    layout: settings
    pages: [receiving.policy]
dashboard:
  - {title: Held batches, kind: metric, object: receiving.receipt, domain: [[state, "=", onhold]]}
  - {title: Pending finance co-sign, kind: metric, object: receiving.receipt, domain: [[state, "=", pendingfinance]]}
  - {title: Released batches, kind: metric, object: receiving.receipt, domain: [[state, "=", released]]}
  - {title: Batches by stage, kind: bar, object: receiving.receipt, group: state}
`;

const LOCALES_ZH_YAML = `"Incoming Exception Governance": "制造来料异常收货"
"Manufacturing incoming material exception hold, configurable release thresholds, multi-role finance co-sign and immutable release snapshots.": "制造现场异常来料卡控、仓库主管自助调整放行门槛、超限财务会签与历史放行快照追溯。"
"Receiving Governance": "异常收货"
"Receiving Operations": "异常收货处置"
"Rules and thresholds": "规则与放行门槛"
"Release rule": "异常放行规则"
"Release rules": "异常放行规则"
"Rule name": "规则名称"
"Direct release limit": "主管直批金额上限(元)"
"Direct variance limit (%)": "免会签偏差上限(%)"
"Co-sign requirement": "超限放行要求"
"Exception receipt": "来料异常收货单"
"Exception receipts": "来料异常收货单"
"Exception": "来料异常信息"
"Governance": "当前责任与适用规则"
"Release Snapshot": "放行确认依据快照"
"Batch reference": "收货批次"
"Material": "物料名称"
"Supplier": "供应商"
"Blocking reason": "不能入库原因"
"Weight variance exceeded": "称重偏差超差"
"Inspection deviation": "质检指标待复核"
"Packaging damage": "外包装破损"
"Exception details": "现场异常说明"
"Measured variance (%)": "实测偏差(%)"
"Batch amount": "批次金额(元)"
"Active release rule": "适用放行规则"
"Responsible supervisor": "当前放行责任人"
"Action due date": "应处置日期"
"Accepted rule snapshot": "放行时适用规则快照"
"Accepted amount limit snapshot": "放行时直批上限快照(元)"
"Accepted variance limit snapshot (%)": "放行时偏差上限快照(%)"
"Release basis": "核验放行依据"
"Released by": "放行签字人"
"Released on": "放行确认日期"
"Held from stock": "异常冻结待放行"
"Pending finance co-sign": "待财务会签"
"Released to stock": "已放行入库"
"Returned to supplier": "已退回供应商"
"Verify and release": "核验放行入库"
"Submit for finance co-sign": "提交超限财务会签"
"Finance co-sign": "财务会签审批"
"Reject and return": "判定退货拒收"
"Exceeds direct supervisor threshold; submit for finance co-sign": "超出当前主管直批门槛，须提交财务会签放行"
"Within direct threshold; supervisor can release directly": "未超主管直批门槛，主管可直接核验放行"
"Holds by reason": "异常原因分布"
"Held batches": "冻结待放行批次"
"Released batches": "已放行入库批次"
"Batches by stage": "各状态批次分布"
"clerk": "收货仓管员"
"supervisor": "仓库主管"
"finance": "财务主管"
`;

export function buildReceivingGovernancePackage(ws: string, serverDir: string, env: NodeJS.ProcessEnv, prebuiltPkgBin?: string) {
  const pkgDir = join(ws, "receiving-governance");
  const writePkg = (rel: string, content: string) => {
    const full = join(pkgDir, rel);
    mkdirSync(join(full, ".."), { recursive: true });
    writeFileSync(full, content, "utf8");
  };
  const resolvedPrebuilt = prebuiltPkgBin ? resolve(prebuiltPkgBin) : "";
  let pkgBin = resolvedPrebuilt && existsSync(resolvedPrebuilt) ? resolvedPrebuilt : resolve(ws, "pkg-cli");
  if (!existsSync(pkgBin)) {
    execFileSync("go", ["build", "-o", pkgBin, "./cmd/pkg"], { cwd: resolve(serverDir), env, stdio: "pipe" });
  }
  writePkg("package.yaml", MANIFEST_YAML);
  writePkg("objects/policy/object.yaml", POLICY_OBJECT_YAML);
  writePkg("objects/receipt/object.yaml", RECEIPT_OBJECT_YAML);
  writePkg("applications/receiving.yaml", APP_YAML);
  writePkg("locales/zh-CN.yaml", LOCALES_ZH_YAML);

  execFileSync(pkgBin, ["lock", pkgDir], { cwd: serverDir, env, stdio: "pipe" });
  execFileSync(pkgBin, ["check", "-install=false", pkgDir], { cwd: serverDir, env, stdio: "pipe" });
  const outPath = join(ws, "receiving-governance.json");
  execFileSync(pkgBin, ["build", "-o", outPath, pkgDir], { cwd: serverDir, env, stdio: "pipe" });
  const bytes = readFileSync(outPath);
  const sha256 = createHash("sha256").update(bytes).digest("hex");
  return { bytes, sha256, pkgDir, outPath };
}
