#!/usr/bin/env node
// 息壤 · Xirang 能力覆盖率、协议闭环与孤儿代码常态化体检脚本
import { execFileSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, extname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../", import.meta.url));
const args = process.argv.slice(2);
const asJson = args.includes("--json");
const opt = (name, def) => {
  const idx = args.indexOf(name);
  return idx >= 0 && args[idx + 1] ? args[idx + 1] : def;
};

function findPackagesRepo() {
  const explicit = opt("--packages-repo", process.env.PACKAGES_REPO || "");
  if (explicit && existsSync(join(explicit, "packages"))) return resolve(explicit);
  const sibling = resolve(root, "../platform-packages");
  if (existsSync(join(sibling, "packages"))) return sibling;
  const cacheDir = join(root, ".build/package-cache");
  if (existsSync(cacheDir)) {
    const sources = readdirSync(cacheDir)
      .filter((n) => n.startsWith("source-") && existsSync(join(cacheDir, n, "packages")))
      .sort();
    if (sources.length > 0) return join(cacheDir, sources.at(-1));
  }
  return null;
}

function countLines(text) {
  if (!text) return 0;
  return text.endsWith("\n") ? text.split("\n").length - 1 : text.split("\n").length;
}

function walkFiles(dir, filter) {
  const out = [];
  if (!existsSync(dir)) return out;
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === "node_modules" || entry.name === "dist" || entry.name === ".git") continue;
      out.push(...walkFiles(full, filter));
    } else if (entry.isFile() && (!filter || filter(full))) {
      out.push(full);
    }
  }
  return out;
}

// 1. Host PlatformVersion
const pkgVerSrc = readFileSync(join(root, "capabilities/server/services/devops/descriptor/package_version.go"), "utf8");
const hostPlatformVersion = pkgVerSrc.match(/const\s+PlatformVersion\s*=\s*"([^"]+)"/)?.[1] || "unknown";

// 2. Go production files, LOC, and unreachable Go package reachability from cmd/*
const serverDir = join(root, "capabilities/server");
const voiceDir = join(root, "capabilities/voice");
const goProdFiles = [
  ...walkFiles(serverDir, (f) => f.endsWith(".go") && !f.endsWith("_test.go")),
  ...walkFiles(voiceDir, (f) => f.endsWith(".go") && !f.endsWith("_test.go")),
];
let goProdLines = 0;
for (const f of goProdFiles) goProdLines += countLines(readFileSync(f, "utf8"));

let orphanGoPackages = [];
let totalGoPackages = 0;
try {
  const allPkgs = execFileSync("go", ["list", "./..."], { cwd: serverDir, encoding: "utf8" })
    .trim()
    .split("\n")
    .filter(Boolean);
  totalGoPackages = allPkgs.length;
  const cmdDeps = execFileSync("go", ["list", "-deps", "./cmd/..."], { cwd: serverDir, encoding: "utf8" })
    .trim()
    .split("\n")
    .filter((p) => p.startsWith("platformserver/") || p.startsWith("platformkernel/"));
  const reachable = new Set(cmdDeps);
  orphanGoPackages = allPkgs.filter((p) => !reachable.has(p));
} catch {
  orphanGoPackages = [];
}

// 3. Frontend TS/TSX modules, LOC, and reachability from main.tsx
const feSrcDir = join(root, "frontend/src");
const feFiles = walkFiles(
  feSrcDir,
  (f) => /\.(ts|tsx)$/.test(f) && !/\.(test|spec)\.(ts|tsx)$/.test(f) && !f.endsWith(".d.ts"),
).sort();
let feLines = 0;
for (const f of feFiles) feLines += countLines(readFileSync(f, "utf8"));

function resolveTsImport(fromFile, spec) {
  if (!spec.startsWith(".")) return null;
  const base = resolve(dirname(fromFile), spec);
  const candidates = [
    base,
    base + ".ts",
    base + ".tsx",
    join(base, "index.ts"),
    join(base, "index.tsx"),
  ];
  for (const c of candidates) {
    if (existsSync(c) && statSync(c).isFile()) return c;
  }
  return null;
}

const feSet = new Set(feFiles);
const feVisited = new Set();
const entryFile = join(feSrcDir, "main.tsx");
const appRoutes = walkFiles(join(feSrcDir, "apps"), (f) => /\.(ts|tsx)$/.test(f));
const queue = [...(existsSync(entryFile) ? [entryFile] : []), ...appRoutes];
while (queue.length > 0) {
  const cur = queue.shift();
  if (!cur || feVisited.has(cur) || !feSet.has(cur)) continue;
  feVisited.add(cur);
  const text = readFileSync(cur, "utf8");
  const specs = [
    ...text.matchAll(/(?:import|export)\s+(?:type\s+)?(?:[\s\S]*?\s+from\s+)?["']([^"']+)["']/g),
    ...text.matchAll(/import\(\s*["']([^"']+)["']\s*\)/g),
  ];
  for (const m of specs) {
    const target = resolveTsImport(cur, m[1]);
    if (target && !feVisited.has(target)) queue.push(target);
  }
}
const GENERATED_EXTERNAL_SDK = new Set(["frontend/src/host/gen/enterprise-sdk.ts", "frontend/src/pages/publicTheme.ts"]);
const feUnreachable = feFiles
  .filter((f) => !feVisited.has(f))
  .map((f) => relative(root, f).replaceAll("\\", "/"));
const feOrphanCode = feUnreachable.filter((rel) => !GENERATED_EXTERNAL_SDK.has(rel));
const feGeneratedExternal = feUnreachable.filter((rel) => GENERATED_EXTERNAL_SDK.has(rel));

// 4. Purity check (zero coupling from platform -> business package types)
const pkgRepo = findPackagesRepo();
const TEST_FIXTURE_PACKAGES = new Set([
  "application.production-provider",
  "connectortrial",
  "connectortrial-contract",
]);

const ALL_ASSET_KINDS = [
  "property-type", "value-type", "link-type", "object-type-group",
  "object", "action", "page", "app", "query", "flow",
  "function", "compute", "agent",
  "connection", "source", "listener", "writeback", "dataset", "mediaset",
  "schedule", "pipeline", "matching", "observation",
  "sample-set", "test-plan", "evaluation-set",
  "interface", "protocol", "product", "contract", "implementation",
];

const BUILTIN_PROVIDERS = new Map([
  ["document.render/1", ["platform:files (内置 PDF 渲染服务)"]],
]);
const KERNEL_DECLARED_CONTRACTS = [
  "document.render/1",
  "messaging.bridge/1",
  "push.delivery/1",
];

const assetCounts = Object.fromEntries(ALL_ASSET_KINDS.map((k) => [k, 0]));
const primitiveCounts = {
  quantityFields: 0,
  decimalFields: 0,
  moneyFields: 0,
  doubleEntryPostLegs: 0,
  ledgerReverseBy: 0,
  batchProposalTables: 0,
  observations: 0,
  subjectBindings: 0,
  connections: 0,
  planViews: 0,
  printViews: 0,
};

const officialPackages = [];
const contractPackages = [];
const appPackages = [];
const minPlatformStamped = [];
const contractsMap = new Map();
for (const c of KERNEL_DECLARED_CONTRACTS) {
  contractsMap.set(c, {
    contract: c,
    declaredBy: ["platform:kernel"],
    providers: [...(BUILTIN_PROVIDERS.get(c) || [])],
    requires: [],
    optional: [],
  });
}
const ensureContract = (c) => {
  if (!contractsMap.has(c)) {
    contractsMap.set(c, {
      contract: c,
      declaredBy: [],
      providers: [...(BUILTIN_PROVIDERS.get(c) || [])],
      requires: [],
      optional: [],
    });
  }
  return contractsMap.get(c);
};

let pinnedPlatformLock = "n/a";
if (pkgRepo) {
  const lockPath = join(pkgRepo, "platform.lock");
  if (existsSync(lockPath)) pinnedPlatformLock = readFileSync(lockPath, "utf8").trim();

  const pkgsDir = join(pkgRepo, "packages");
  const pkgNames = readdirSync(pkgsDir)
    .filter((n) => !TEST_FIXTURE_PACKAGES.has(n) && existsSync(join(pkgsDir, n, "package.yaml")))
    .sort();

  for (const pkgName of pkgNames) {
    const dir = join(pkgsDir, pkgName);
    const manifestRaw = readFileSync(join(dir, "package.yaml"), "utf8");
    const lockFile = join(dir, "package.lock.json");
    const lockJson = existsSync(lockFile) ? JSON.parse(readFileSync(lockFile, "utf8")) : { assets: {} };
    const version = manifestRaw.match(/^version:\s*["']?([^\s"'#]+)["']?/m)?.[1] || lockJson.version || "0.0.0";
    const minPlat = manifestRaw.match(/^minPlatformVersion:\s*["']?([^\s"'#]+)["']?/m)?.[1] || "";

    officialPackages.push({ id: pkgName, version, minPlatformVersion: minPlat });
    if (minPlat) minPlatformStamped.push(`${pkgName}@${version} (>= ${minPlat})`);

    let hasApp = false;
    let hasObject = false;
    for (const key of Object.keys(lockJson.assets || {})) {
      const slash = key.indexOf("/");
      const kind = slash > 0 ? key.slice(0, slash) : key;
      if (assetCounts[kind] !== undefined) assetCounts[kind] += 1;
      else assetCounts[kind] = 1;
      if (kind === "app") hasApp = true;
      if (kind === "object") hasObject = true;
      if (kind === "contract") {
        const rawName = key.slice(slash + 1);
        const nameMajor = rawName.includes("@") ? rawName.replace("@", "/") : `${rawName}/1`;
        ensureContract(nameMajor).declaredBy.push(pkgName);
      }
    }
    if (hasApp || hasObject) appPackages.push(pkgName);
    else contractPackages.push(pkgName);

    // Parse contracts block from package.yaml (requires / optional)
    const contractsBlock = manifestRaw.match(/^contracts:\s*\n((?:[ \t]+.*\n?)*)/m)?.[1] || "";
    const parseList = (field) => {
      const inline = contractsBlock.match(new RegExp(`^[ \\t]+${field}:\\s*\\[([^\\]]*)\\]`, "m"));
      if (inline) {
        return inline[1]
          .split(",")
          .map((s) => s.trim().replace(/^["']|["']$/g, ""))
          .filter(Boolean);
      }
      const multi = contractsBlock.match(new RegExp(`^[ \\t]+${field}:\\s*\\n((?:[ \\t]+-[ \\t]+.*\\n?)*)`, "m"));
      if (multi) {
        return [...multi[1].matchAll(/^[ \t]+-[ \t]+["']?([^\s"'#]+)["']?/gm)].map((m) => m[1]);
      }
      return [];
    };
    for (const req of parseList("requires")) ensureContract(req).requires.push(pkgName);
    for (const optC of parseList("optional")) ensureContract(optC).optional.push(pkgName);

    // Scan YAML sources for protocol providers and Stage 12-13 primitives
    const yamlFiles = walkFiles(dir, (f) => f.endsWith(".yaml"));
    for (const yf of yamlFiles) {
      const rel = relative(dir, yf).replaceAll("\\", "/");
      if (rel === "package.yaml" || rel === "seed.yaml" || rel === "try.yaml" || rel.startsWith("locales/") || rel.startsWith("data/")) {
        continue;
      }
      const txt = readFileSync(yf, "utf8");

      const trimmed = txt.trimStart();
      const doc = trimmed.startsWith("{") ? (() => { try { return JSON.parse(txt); } catch { return null; } })() : null;

      if (rel.startsWith("objects/") && rel.endsWith("/object.yaml")) {
        if (doc) {
          for (const f of doc.fields || []) {
            if (f.type === "quantity") primitiveCounts.quantityFields += 1;
            else if (f.type === "decimal") primitiveCounts.decimalFields += 1;
            else if (f.type === "money") primitiveCounts.moneyFields += 1;
          }
          if (doc.view?.layout === "plan") primitiveCounts.planViews += 1;
          if (doc.view?.print) primitiveCounts.printViews += 1;
          const allProtos = [
            ...(doc.protocols || []),
            ...((doc.balances || []).flatMap((b) => b.protocols || [])),
          ];
          for (const pr of allProtos) {
            if (pr?.name && pr?.version) {
              const entry = ensureContract(`${pr.name}/${pr.version}`);
              if (!entry.providers.includes(pkgName)) entry.providers.push(pkgName);
            }
          }
        } else {
          primitiveCounts.quantityFields += [...txt.matchAll(/["']?type["']?\s*:\s*["']?quantity["']?\b/g)].length;
          primitiveCounts.decimalFields += [...txt.matchAll(/["']?type["']?\s*:\s*["']?decimal["']?\b/g)].length;
          primitiveCounts.moneyFields += [...txt.matchAll(/["']?type["']?\s*:\s*["']?money["']?\b/g)].length;
          if (/["']?layout["']?\s*:\s*["']?plan["']?\b/.test(txt)) primitiveCounts.planViews += 1;
          if (/^\s+["']?print["']?\s*:\s*$/m.test(txt) || /["']?print["']?\s*:\s*\{/.test(txt)) primitiveCounts.printViews += 1;

          const protoParts = txt.split(/^\s*["']?protocols["']?\s*:/m).slice(1);
          for (const protoSection of protoParts) {
            for (const pm of protoSection.matchAll(/["']?name["']?\s*:\s*["']?([a-z0-9._-]+)["']?[,\s\n]+[\s\S]{0,160}?["']?version["']?\s*:\s*(\d+)/g)) {
              const cid = `${pm[1]}/${pm[2]}`;
              const entry = ensureContract(cid);
              if (!entry.providers.includes(pkgName)) entry.providers.push(pkgName);
            }
          }
        }
      }

      if (rel.includes("/actions/") || rel.endsWith("/object.yaml")) {
        if (doc) {
          const countSteps = (steps) => {
            for (const st of steps || []) {
              if (Array.isArray(st?.post?.legs) && st.post.legs.length > 0) primitiveCounts.doubleEntryPostLegs += 1;
              if (typeof st?.post?.reverseBy === "string" && st.post.reverseBy) primitiveCounts.ledgerReverseBy += 1;
              if (st?.forEach?.steps) countSteps(st.forEach.steps);
            }
          };
          countSteps(doc.transaction?.steps);
          countSteps(doc.createTransaction?.steps);
          for (const act of doc.actions || []) {
            if (act && typeof act === "object") countSteps(act.transaction?.steps);
          }
        } else {
          primitiveCounts.doubleEntryPostLegs += [...txt.matchAll(/^\s+["']?legs["']?\s*:\s*(?:\[|$)/gm)].length;
          primitiveCounts.ledgerReverseBy += [...txt.matchAll(/["']?reverseBy["']?\s*:\s*["']?[a-z0-9]+["']?/g)].length;
        }
      }

      if (rel.startsWith("functions/compute/")) {
        if (doc ? (doc.proposal === true || JSON.stringify(doc).includes("edit-proposal/v1")) : (/["']?proposal["']?\s*:\s*true\b/.test(txt) || /edit-proposal\/v1/.test(txt))) {
          primitiveCounts.batchProposalTables += 1;
        }
      }

      if (rel.startsWith("integrations/connections/")) {
        primitiveCounts.connections += 1;
      }

      if (rel.startsWith("integrations/observations/")) {
        primitiveCounts.observations += 1;
        if (doc ? Boolean(doc.subjectBinding) : /["']?subjectBinding["']?\s*:/.test(txt)) {
          primitiveCounts.subjectBindings += 1;
        }
      }

      if (rel.startsWith("implementations/")) {
        const cid = doc?.contract || txt.match(/^["']?contract["']?\s*:\s*["']?([a-z0-9._-]+\/\d+)["']?/m)?.[1];
        if (cid) {
          const entry = ensureContract(cid);
          if (!entry.providers.includes(pkgName)) entry.providers.push(pkgName);
        }
      }
    }
  }
}

// Check purity collisions status
let unclassifiedCoupling = 0;
const purityReportPath = join(root, ".build/purity/purity-candidates.json");
try {
  execFileSync(process.execPath, [join(root, "scripts/check-purity.mjs")], { cwd: root, stdio: "ignore" });
  unclassifiedCoupling = 0;
} catch {
  if (existsSync(purityReportPath)) {
    unclassifiedCoupling = JSON.parse(readFileSync(purityReportPath, "utf8")).length;
  } else {
    unclassifiedCoupling = -1;
  }
}

const protocolRows = [...contractsMap.values()]
  .sort((a, b) => a.contract.localeCompare(b.contract))
  .map((row) => {
    const consumers = [...new Set([...row.requires, ...row.optional])];
    let status = "已闭环";
    if (row.providers.length === 0 && consumers.length > 0) status = "半孤儿（缺提供方）";
    else if (row.providers.length === 0 && consumers.length === 0) status = "悬空契约（缺连接器包）";
    else if (row.providers.length > 0 && consumers.length === 0 && !row.providers[0].startsWith("platform:")) {
      status = "单侧提供（待消费方接入）";
    }
    return { ...row, consumers, status };
  });

const usedAssetKinds = Object.entries(assetCounts)
  .filter(([, c]) => c > 0)
  .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
const unusedAssetKinds = Object.entries(assetCounts)
  .filter(([, c]) => c === 0)
  .map(([k]) => k);

const report = {
  hostPlatformVersion,
  packagesRepo: pkgRepo,
  pinnedPlatformLock,
  couplingAndHygiene: {
    goProductionFiles: goProdFiles.length,
    goProductionLines: goProdLines,
    unclassifiedBusinessCouplingHits: unclassifiedCoupling,
    totalGoPackages,
    orphanGoPackages,
    frontendModules: feFiles.length,
    frontendLines: feLines,
    orphanFrontendModules: feOrphanCode,
    generatedExternalSdkModules: feGeneratedExternal,
  },
  packagesSummary: {
    totalOfficialPackages: officialPackages.length,
    appAndMasterDataPackages: appPackages.length,
    pureContractPackages: contractPackages.length,
    minPlatformVersionCount: minPlatformStamped.length,
    minPlatformVersionPackages: minPlatformStamped,
  },
  protocols: protocolRows,
  assetKinds: {
    declaredTotal: ALL_ASSET_KINDS.length,
    usedCount: usedAssetKinds.length,
    used: Object.fromEntries(usedAssetKinds),
    unused: unusedAssetKinds,
  },
  stage12And13Primitives: primitiveCounts,
};

if (asJson) {
  console.log(JSON.stringify(report, null, 2));
  process.exit(0);
}

console.log(`\n息壤 · Xirang 能力覆盖率与孤儿代码体检报告`);
console.log(`========================================================================`);
console.log(`宿主底座版本 (PlatformVersion) : v${hostPlatformVersion}`);
console.log(`业务包仓库锁 (platform.lock)   : ${pinnedPlatformLock} (${pkgRepo || "未找到本地包仓"})`);

console.log(`\n一、单向零耦合与孤儿代码卫生`);
console.log(`  - Go 生产代码       : ${goProdFiles.length} 个文件 / ${goProdLines.toLocaleString()} 行`);
console.log(`  - 业务包硬编码耦合  : ${unclassifiedCoupling} 处`);
console.log(`  - Go 不可达孤儿包   : ${orphanGoPackages.length} 个 (总计 ${totalGoPackages} 个包)`);
console.log(`  - 前端 TS/TSX 模块  : ${feFiles.length} 个模块 / ${feLines.toLocaleString()} 行`);
console.log(`  - 前端真孤儿组件    : ${feOrphanCode.length} 个${feOrphanCode.length ? " -> " + feOrphanCode.join(", ") : ""}`);
if (feGeneratedExternal.length) {
  console.log(`  - 外部契约生成产物  : ${feGeneratedExternal.join(", ")} (make contract 守护)`);
}

console.log(`\n二、产品包盘子与最低底座版本契约 (minPlatformVersion)`);
console.log(`  - 正式产品包总数    : ${officialPackages.length} 个（应用/主数据包 ${appPackages.length} 个 + 纯契约包 ${contractPackages.length} 个）`);
console.log(`  - 已声明版本下限包  : ${minPlatformStamped.length} / ${officialPackages.length} 个`);
if (minPlatformStamped.length) {
  console.log(`    ${minPlatformStamped.join(", ")}`);
}

console.log(`\n三、协议契约闭环矩阵（共 ${protocolRows.length} 项）`);
for (const p of protocolRows) {
  const prov = p.providers.length ? p.providers.join(",") : "无";
  const cons = p.consumers.length ? p.consumers.join(",") : "内置全局/待接入";
  console.log(`  - ${p.contract.padEnd(22)} [${p.status}]  提供方: ${prov} | 消费方: ${cons}`);
}

console.log(`\n四、资产种类使用率（已用 ${usedAssetKinds.length} / ${ALL_ASSET_KINDS.length} 类）`);
console.log(`  - 已用资产 : ${usedAssetKinds.map(([k, c]) => `${k}(${c})`).join(", ")}`);
console.log(`  - 闲置资产 : ${unusedAssetKinds.join(", ")}`);

console.log(`\n五、阶段 12–13 核心原语在业务包中的真实落地数`);
console.log(`  - quantity 物理量纲字段       : ${primitiveCounts.quantityFields} 个（对比裸 decimal ${primitiveCounts.decimalFields} 个 / money ${primitiveCounts.moneyFields} 个）`);
console.log(`  - post.legs 复式守恒记账步骤  : ${primitiveCounts.doubleEntryPostLegs} 处（整组红字冲正 reverseBy: ${primitiveCounts.ledgerReverseBy} 处）`);
console.log(`  - proposal:true 批量提案规则表: ${primitiveCounts.batchProposalTables} 张`);
console.log(`  - connection 外部/环形连接    : ${primitiveCounts.connections} 个`);
console.log(`  - observation 实时观测源      : ${primitiveCounts.observations} 个（时态 SubjectBinding: ${primitiveCounts.subjectBindings} 个）`);
console.log(`  - view.plan 2D 空间平面视图   : ${primitiveCounts.planViews} 张（view.print 正式打印版式: ${primitiveCounts.printViews} 张）\n`);
