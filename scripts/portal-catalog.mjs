import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { compareVersions } from "../frontend/src/pages/packageMarket.ts";

const repoRoot = fileURLToPath(new URL("../", import.meta.url));
const source = JSON.parse(readFileSync(process.argv[2], "utf8"));
const seed = new URL("./portal-seed.json", import.meta.url);
const portal = JSON.parse(readFileSync(seed, "utf8"));
const { asset, page, section, sectionitem } = Object.fromEntries(portal.types.map((type) => [type.name, type]));
const market = section.records.find((row) => row.sourceref === "packages");
const parent = page.records.find((row) => row.id === market.page);
const latest = new Map();
for (const entry of source.packages) {
  const previous = latest.get(entry.id);
  if (!previous || compareVersions(entry.version, previous.version) > 0) latest.set(entry.id, entry);
}

asset.records = asset.records.filter((row) => !row.id.startsWith("AST-PKG-"));
page.records = page.records.filter((row) => !row.id.startsWith("PAGE-PKG-"));
section.records = section.records.filter((row) => !row.id.startsWith("SEC-PKG-"));
sectionitem.records = sectionitem.records.filter((row) => row.section !== market.id && !row.id.startsWith("ITM-PKG-"));

const root = dirname(process.argv[2]);
const covers = new URL("../frontend/public/media/portal/packages/", import.meta.url);
mkdirSync(covers, { recursive: true });
const scratch = mkdtempSync(join(tmpdir(), "portal-catalog-"));

function sha256File(file) {
  return "sha256:" + createHash("sha256").update(readFileSync(file)).digest("hex");
}

let pkgBin = process.env.PKG || (existsSync("/tmp/portal-upgrade/pkg") ? "/tmp/portal-upgrade/pkg" : "");
function ensurePkgBin() {
  if (pkgBin && existsSync(pkgBin)) return pkgBin;
  const out = join(scratch, "pkg");
  execFileSync("go", ["build", "-o", out, "./cmd/pkg"], {
    cwd: join(repoRoot, "capabilities/server"),
    env: { ...process.env, GOTOOLCHAIN: process.env.GOTOOLCHAIN === "local" ? "auto" : (process.env.GOTOOLCHAIN || "auto") },
    stdio: ["ignore", "pipe", "inherit"],
  });
  pkgBin = out;
  return pkgBin;
}

function loadCompiledPackage(id, pkgDir, expectedDigest) {
  const candidates = [
    join(homedir(), ".local/share/platform-8496/pkgs", `${id}.json`),
    join(homedir(), ".cache/platform-packages/baselines", encodeURIComponent(id), `${id}.json`),
  ];
  for (const file of candidates) {
    if (existsSync(file) && sha256File(file) === expectedDigest) {
      return JSON.parse(readFileSync(file, "utf8"));
    }
  }
  const compiled = join(scratch, `${id}.json`);
  execFileSync(ensurePkgBin(), ["build", "-o", compiled, pkgDir], { stdio: ["ignore", "pipe", "inherit"] });
  return JSON.parse(readFileSync(compiled, "utf8"));
}

function tr(zhMap, text) {
  if (!text) return "";
  return zhMap?.[text] ?? text;
}

try {
  const releaseUrlTemplate = "https://github.com/xuciro-commits/platform-packages/releases/download/{id}/v{version}/";
  const pkgsRoot = join(root, "packages");
  if (existsSync(pkgsRoot)) {
    for (const dirent of readdirSync(pkgsRoot, { withFileTypes: true })) {
      if (!dirent.isDirectory()) continue;
      const dir = join(pkgsRoot, dirent.name);
      const manifestPath = join(dir, "package.yaml");
      const lockPath = join(dir, "package.lock.json");
      if (!existsSync(manifestPath) || !existsSync(lockPath)) continue;
      const rawYaml = readFileSync(manifestPath, "utf8");
      const fixtureOnly = /^    app: fixtures\s*$/m.test(rawYaml) || /^  source: \{[^\n]*\bapp: fixtures(?:,|\s*\})/m.test(rawYaml);
      if (fixtureOnly) continue;
      const lock = JSON.parse(readFileSync(lockPath, "utf8"));
      const existing = latest.get(dirent.name);
      if (!existing || existing.version !== lock.version || existing.sha256 !== lock.artifact) {
        const singleCat = join(scratch, `${dirent.name}.catalog.json`);
        execFileSync(
          ensurePkgBin(),
          ["catalog", "-o", singleCat, "-title", source.title || "Platform packages", "-url", releaseUrlTemplate, dir],
          { stdio: ["ignore", "pipe", "inherit"] },
        );
        const generated = JSON.parse(readFileSync(singleCat, "utf8")).packages?.[0];
        if (generated) {
          if (!generated.listing?.cover && existsSync(join(dir, "assets", "cover.avif"))) {
            generated.listing = { ...(generated.listing ?? {}), cover: `packages/${dirent.name}/assets/cover.avif` };
          }
          latest.set(generated.id, generated);
        }
      }
    }
  }
  const orderedPackages = [...latest.values()].sort((a, b) => a.id.localeCompare(b.id));
  let position = 0;
  for (const { id, version, title, description, kind, locales, listing, url, sha256 } of orderedPackages) {
    const zh = locales?.["zh-CN"];
    const slug = "package-" + id;
    const pageId = "PAGE-PKG-" + id;
    const names = { title, titlezh: zh?.title ?? title };
    const summaryzh = zh?.description ?? description;
    const href = "/site/" + slug;
    const pkgDir = join(root, "packages", id);
    const lock = JSON.parse(readFileSync(join(pkgDir, "package.lock.json"), "utf8"));
    if (lock.artifact !== sha256 || lock.version !== version) {
      throw new Error("Catalog and package lock disagree for " + id);
    }

    const compiled = loadCompiledPackage(id, pkgDir, lock.artifact);
    const zhMap = compiled.languages?.["zh-CN"] ?? {};
    const manifestYaml = readFileSync(join(pkgDir, "package.yaml"), "utf8").trim();
    const minPlatform = compiled.minPlatformVersion || "0.6.0";

    const assets = compiled.blueprint?.assets ?? [];
    const objects = assets.filter((a) => a.ref?.kind === "object").map((a) => a.body);
    const contracts = assets.filter((a) => a.ref?.kind === "contract").map((a) => a.body);
    const flows = assets.filter((a) => a.ref?.kind === "flow").map((a) => a.body);
    const appBody = assets.find((a) => a.ref?.kind === "app")?.body;

    const totalActions = objects.reduce((sum, obj) => sum + (obj.actions?.length ?? 0), 0);
    const totalContractOps = contracts.reduce((sum, c) => sum + (c.actions?.length ?? 0), 0);
    const roles = [...new Set(objects.flatMap((obj) => (obj.access ?? []).map((acc) => acc.role).filter(Boolean)))].sort();

    const provides = compiled.contracts?.provides ?? contracts.map((c) => `${c.name}/${c.major ?? 1}`);
    const consumes = [...(compiled.contracts?.requires ?? []), ...(compiled.contracts?.optional ?? [])];
    const allProtocols = [...new Set([...provides, ...consumes])];

    const coverSource = listing?.cover
      ? join(root, listing.cover)
      : existsSync(join(pkgDir, "assets", "cover.avif"))
        ? join(pkgDir, "assets", "cover.avif")
        : "";
    const picture = coverSource ? "AST-PKG-" + id : undefined;
    if (picture) {
      copyFileSync(coverSource, new URL(id + ".avif", covers));
      asset.records.push({
        id: picture,
        track: "photo",
        title,
        alt: title,
        altzh: names.titlezh,
        filepath: "/media/portal/packages/" + id + ".avif",
      });
    }

    const iconName = listing?.icon ?? appBody?.icon;
    const statsEn = objects.length
      ? `${objects.length} objects · ${totalActions} governed actions${allProtocols.length ? " · " + allProtocols.slice(0, 2).join(", ") : ""}`
      : `${contracts.length} protocol${contracts.length === 1 ? "" : "s"} · ${totalContractOps} operations`;
    const statsZh = objects.length
      ? `${objects.length} 个业务对象 · ${totalActions} 项受控动作${allProtocols.length ? " · " + allProtocols.slice(0, 2).join(", ") : ""}`
      : `${contracts.length} 项能力协议 · ${totalContractOps} 个协议动作`;

    sectionitem.records.push({
      id: "ITM-PKG-" + id,
      section: market.id,
      rowposition: ++position,
      ...names,
      description,
      descriptionzh: summaryzh,
      col2: statsEn,
      col2zh: statsZh,
      href,
      asset: picture,
      badge: kind,
      badgezh: kind,
      value: version,
      valuezh: version,
      sourceref: iconName,
    });

    page.records.push({
      id: pageId,
      site: parent.site,
      slug,
      ...names,
      summary: description,
      summaryzh,
      createdAs: parent.createdAs,
      transitions: parent.transitions,
    });

    const kindLabelEn =
      kind === "capability" || kind === "contract"
        ? "Capability Contract"
        : kind === "master-data" || kind === "foundation"
          ? "Master-Data Foundation"
          : kind === "extension"
            ? "Sidecar Extension"
            : "Application Package";
    const kindLabelZh =
      kind === "capability" || kind === "contract"
        ? "跨包能力契约"
        : kind === "master-data" || kind === "foundation"
          ? "企业主数据底座"
          : kind === "extension"
            ? "旁路业务扩展"
            : "声明式业务应用";

    section.records.push({
      id: "SEC-PKG-" + id,
      page: pageId,
      rowposition: 10,
      sectionkind: "hero",
      ...names,
      asset: picture,
      eyebrow: `v${version} · ${kindLabelEn}`,
      eyebrowzh: `v${version} · ${kindLabelZh}`,
      body: description,
      bodyzh: summaryzh,
      ctaprimarylabel: "Download package",
      ctaprimarylabelzh: "下载产品包",
      ctaprimaryhref: url,
      ctasecondarylabel: "All packages",
      ctasecondarylabelzh: "全部产品包",
      ctasecondaryhref: "/site/" + parent.slug,
    });

    const requirements = (lock.requires ?? []).map((ref) => latest.get(ref.split("@")[0])).filter(Boolean);
    const heroMetrics = [
      objects.length
        ? {
            badge: "DOMAIN OBJECTS",
            badgezh: "领域对象规模",
            value: String(objects.length),
            title: `Namespace ${compiled.namespace}.*`,
            titlezh: `独立命名空间 ${compiled.namespace}.*`,
            description: "Declarative schema, typed constraints, and multi-layout views.",
            descriptionzh: "纯声明式结构、类型化约束与多视图同源投射。",
          }
        : {
            badge: "CAPABILITY CONTRACTS",
            badgezh: "能力协议数量",
            value: String(contracts.length),
            title: provides.join(", ") || id,
            titlezh: provides.join("、") || id,
            description: "Zero-storage interface boundary decoupling provider and caller.",
            descriptionzh: "零存储协议边界，彻底解耦跨包调用方与实现方。",
          },
      objects.length
        ? {
            badge: "GOVERNED EXECUTION",
            badgezh: "受控状态与动作",
            value: String(totalActions + flows.length),
            title: flows.length ? `${totalActions} actions · ${flows.length} flows` : `${totalActions} transactional actions`,
            titlezh: flows.length ? `${totalActions} 项动作 · ${flows.length} 条自动化流` : `${totalActions} 项单车道事务动作`,
            description: "Validated through D5 single-point authorization and journaled.",
            descriptionzh: "经 D5 单点授权裁决并写入不可篡改的因果账本。",
          }
        : {
            badge: "PROTOCOL OPERATIONS",
            badgezh: "协议标准动作",
            value: String(totalContractOps),
            title: totalContractOps ? "Typed request & reversal payloads" : "Read-only authority projection",
            titlezh: totalContractOps ? "强类型请求载荷与冲正语义" : "跨包只读权威状态投射",
            description: "Swappable across package, connector, WASM, or managed process.",
            descriptionzh: "支持声明式包、连接器、WASM 与受管进程热插拔。",
          },
      {
        badge: "PROTOCOL TOPOLOGY",
        badgezh: "跨包协议拓扑",
        value: allProtocols.length ? String(allProtocols.length) : "0",
        title: provides.length
          ? `Provides ${provides[0]}`
          : consumes.length
            ? `Consumes ${consumes[0]}`
            : "Self-contained authority",
        titlezh: provides.length
          ? `提供 ${provides[0]}`
          : consumes.length
            ? `消费 ${consumes[0]}`
            : "零外部耦合独立权威域",
        description: allProtocols.length ? allProtocols.join(" · ") : "No external runtime contract binding required.",
        descriptionzh: allProtocols.length ? allProtocols.join(" · ") : "无需绑定外部运行时协议即可独立闭环运行。",
      },
      {
        badge: "DEPENDENCIES",
        badgezh: "依赖与内核基线",
        value: String(requirements.length),
        title: `Xirang >= v${minPlatform}`,
        titlezh: `内核基线 >= v${minPlatform}`,
        description: requirements.length
          ? requirements.map((r) => r.title).slice(0, 3).join(", ") + (requirements.length > 3 ? ` +${requirements.length - 3}` : "")
          : "Zero prerequisite packages; installs directly.",
        descriptionzh: requirements.length
          ? requirements.map((r) => r.locales?.["zh-CN"]?.title ?? r.title).slice(0, 3).join("、") + (requirements.length > 3 ? ` 等 ${requirements.length} 项` : "")
          : "零前置产品包依赖，可直接独立安装。",
      },
    ];
    heroMetrics.forEach((metric, idx) => {
      sectionitem.records.push({
        id: `ITM-PKG-HERO-${id}-${idx + 1}`,
        section: "SEC-PKG-" + id,
        rowposition: (idx + 1) * 10,
        ...metric,
        valuezh: metric.valuezh ?? metric.value,
      });
    });

    const objSectionId = "SEC-PKG-OBJ-" + id;
    if (objects.length > 0) {
      section.records.push({
        id: objSectionId,
        page: pageId,
        rowposition: 20,
        sectionkind: "feature_grid",
        eyebrow: "DOMAIN MODEL & LIFECYCLES",
        eyebrowzh: "领域模型与受控状态机",
        title: "Core Business Objects & Transactional Actions",
        titlezh: "核心业务对象与事务动作清单",
        body: `Inspect the primary objects declared inside \`${compiled.namespace}.*\`. Every field constraint, lifecycle transition, and role scope is compiled straight into the single-lane kernel and projected identically to UI, REST, and MCP.`,
        bodyzh: `以下提取自 \`${compiled.namespace}.*\` 命名空间的核心声明式对象。所有字段约束、状态流转与角色范围均由内核单车道统一编译裁决，自动同源投射为工作台视图、REST 接口与受控 MCP 工具。`,
      });
      const scoredObjects = [...objects].sort((a, b) => {
        const aAux = a.name.startsWith("erp_") ? 1 : 0;
        const bAux = b.name.startsWith("erp_") ? 1 : 0;
        if (aAux !== bAux) return aAux - bAux;
        const aScore = (a.actions?.length ?? 0) * 4 + (a.states?.length ?? 0) * 3 + (a.fields?.length ?? 0);
        const bScore = (b.actions?.length ?? 0) * 4 + (b.states?.length ?? 0) * 3 + (b.fields?.length ?? 0);
        return bScore - aScore || a.name.localeCompare(b.name);
      });
      scoredObjects.slice(0, 6).forEach((obj, idx) => {
        const titleEn = obj.title || obj.name;
        const titleZh = tr(zhMap, titleEn);
        const fieldCount = obj.fields?.length ?? 0;
        const statesEn = (obj.states ?? []).map((s) => s.title || s.name);
        const statesZh = statesEn.map((s) => tr(zhMap, s));
        const actionsEn = (obj.actions ?? []).map((a) => (typeof a === "object" ? a.title || a.name : String(a)));
        const actionsZh = actionsEn.map((a) => tr(zhMap, a));
        const rawDesc = obj.description || "";
        const sampleFieldsEn = (obj.fields ?? []).slice(0, 5).map((f) => f.title || f.name);
        const sampleFieldsZh = sampleFieldsEn.map((f) => tr(zhMap, f));
        const descEn = rawDesc || `Key attributes: ${sampleFieldsEn.join(", ")}.`;
        const descZh = (rawDesc && zhMap[rawDesc]) ? zhMap[rawDesc] : `关键业务属性：${sampleFieldsZh.join("、")}。`;
        sectionitem.records.push({
          id: `ITM-PKG-OBJ-${id}-${idx + 1}`,
          section: objSectionId,
          rowposition: (idx + 1) * 10,
          sourceref: obj.icon || iconName,
          badge: `${obj.namespace}.${obj.name}`,
          badgezh: `${obj.namespace}.${obj.name}`,
          value: `${fieldCount} fields`,
          valuezh: `${fieldCount} 个字段`,
          title: titleEn,
          titlezh: titleZh,
          description: descEn,
          descriptionzh: descZh,
          ...(statesEn.length
            ? {
                col2: `Lifecycle: ${statesEn.join(" → ")}`,
                col2zh: `状态流转：${statesZh.join(" → ")}`,
              }
            : {}),
          ...(actionsEn.length
            ? {
                col3: `Actions: ${actionsEn.slice(0, 4).join(" · ")}`,
                col3zh: `受控动作：${actionsZh.slice(0, 4).join(" · ")}`,
              }
            : {}),
        });
      });
    } else if (contracts.length > 0) {
      section.records.push({
        id: objSectionId,
        page: pageId,
        rowposition: 20,
        sectionkind: "feature_grid",
        eyebrow: "CAPABILITY PROTOCOL SPECIFICATION",
        eyebrowzh: "跨包能力协议规范",
        title: "Protocol Interfaces & Typed Payloads",
        titlezh: "协议接口契约与强类型载荷",
        body: "Capability contract packages hold zero persistent tables. They define stable protocol operations so domain packages can collaborate without importing each other's internal schema.",
        bodyzh: "能力契约包自身不持有任何业务表，仅定义稳定的跨包协议动作与强类型载荷，让上下游领域包在不耦合彼此内部表结构的前提下安全协同。",
      });
      contracts.forEach((c, idx) => {
        const protoId = `${c.name}/${c.major ?? 1}`;
        const cTitleEn = c.title ? `${protoId} — ${c.title}` : protoId;
        const cTitleZh = c.title ? `${protoId} — ${tr(zhMap, c.title)}` : protoId;
        const cDescEn = c.description || "Cross-package capability protocol boundary.";
        const cDescZh = tr(zhMap, cDescEn);
        const opsEn = (c.actions ?? []).map((a) => a.title || a.name);
        const opsZh = opsEn.map((a) => tr(zhMap, a));
        const payloadSample = (c.actions?.[0]?.payload ?? []).slice(0, 5).map((p) => p.name);
        sectionitem.records.push({
          id: `ITM-PKG-OBJ-${id}-${idx + 1}`,
          section: objSectionId,
          rowposition: (idx + 1) * 10,
          sourceref: iconName,
          badge: "CONTRACT",
          badgezh: "能力契约",
          value: opsEn.length ? `${opsEn.length} operations` : "Read projection",
          valuezh: opsEn.length ? `${opsEn.length} 个动作` : "只读权威投射",
          title: cTitleEn,
          titlezh: cTitleZh,
          description: cDescEn,
          descriptionzh: cDescZh,
          ...(opsEn.length
            ? {
                col2: `Operations: ${opsEn.join(" · ")}`,
                col2zh: `协议动作：${opsZh.join(" · ")}`,
              }
            : {}),
          ...(payloadSample.length
            ? {
                col3: `Payload fields: ${payloadSample.join(", ")}`,
                col3zh: `核心载荷字段：${payloadSample.join(", ")}`,
              }
            : {}),
        });
      });
    }

    const specSectionId = "SEC-PKG-SPEC-" + id;
    section.records.push({
      id: specSectionId,
      page: pageId,
      rowposition: 30,
      sectionkind: "code_showcase",
      eyebrow: "DECLARATIVE MANIFEST & GOVERNANCE",
      eyebrowzh: "声明式清单与治理边界",
      title: "Pure Declarative Package. Zero Arbitrary Business Scripts.",
      titlezh: "纯声明式制品，零随意脚本与无损升级保障",
      body: "Every Xirang package ships as a deterministically compiled, SHA-256 locked declarative artifact. Custom fields and companion objects attach via upgrade-safe sidecar `extends` without forking upstream source.",
      bodyzh: "每个官方产品包均编译为具备 SHA-256 哈希锁的纯声明式制品。企业个性化字段与附属台账通过旁路 `extends` 挂载，上游版本升级零分叉、零冲突。",
      codetitle: `packages/${id}/package.yaml`,
      codetitlezh: `packages/${id}/package.yaml`,
      codelanguage: "yaml",
      code: manifestYaml,
    });

    const specItems = [
      {
        badge: "ROLE & SCOPE BOUNDARY",
        badgezh: "角色权限与行级范围",
        value: roles.length ? `${roles.length} roles` : "Protocol-only",
        valuezh: roles.length ? `${roles.length} 类内置角色` : "纯协议边界",
        title: roles.length ? `Roles: ${roles.join(", ")}` : "Caller-authority permission enforcement",
        titlezh: roles.length ? `内置角色：${roles.join("、")}` : "沿用调用方与实现方单点授权裁决",
        description: "Enforced identically across Workspace UI, REST submissions, and delegated AI agents (D5).",
        descriptionzh: "在工作台界面、REST 提交与受托 AI 智能体（D5）间共享同一套单点权限裁决。",
      },
      {
        badge: "CAPABILITY WIRING",
        badgezh: "跨包能力协议装配",
        value: allProtocols.length ? `${allProtocols.length} bindings` : "Standalone",
        valuezh: allProtocols.length ? `${allProtocols.length} 项协议连接` : "独立闭环",
        title: provides.length
          ? `Implements ${provides.join(", ")}`
          : consumes.length
            ? `Binds ${consumes.join(", ")}`
            : "Zero cross-package table coupling",
        titlezh: provides.length
          ? `实现协议：${provides.join("、")}`
          : consumes.length
            ? `消费协议：${consumes.join("、")}`
            : "零跨包数据库直连耦合",
        description: consumes.length
          ? `Optional/required contracts (${consumes.join(", ")}) can be bound or hot-swapped in Admin → Capabilities.`
          : "Communicates across authority boundaries strictly through versioned capability contracts.",
        descriptionzh: consumes.length
          ? `可在「管理 → 能力连接器」中按需绑定或热切换 ${consumes.join("、")} 的实现提供方。`
          : "严格遵循单包单权威域原则，杜绝跨包私有表直连。",
      },
      {
        badge: "REPRODUCIBLE ARTIFACT",
        badgezh: "可复现制品与无损演进",
        value: `v${version} · ${Object.keys(lock.assets ?? {}).length} assets`,
        valuezh: `v${version} · ${Object.keys(lock.assets ?? {}).length} 项资源`,
        title: "Verified by pkg diff & reversible demo seed",
        titlezh: "通过 pkg diff 兼容性门禁与可逆演示数据校验",
        description: "Schema compatibility against published baselines and scripted end-to-end `try.yaml` journeys are verified before release.",
        descriptionzh: "每次发版均通过已发布基线的结构演进校验（pkg diff）与端到端业务流演练（try.yaml）。",
      },
    ];
    specItems.forEach((item, idx) => {
      sectionitem.records.push({
        id: `ITM-PKG-SPEC-${id}-${idx + 1}`,
        section: specSectionId,
        rowposition: (idx + 1) * 10,
        ...item,
      });
    });

    const links = (localized) =>
      requirements
        .map((entry) => {
          const label = localized ? entry.locales?.["zh-CN"]?.title ?? entry.title : entry.title;
          return "[" + label + "](/site/package-" + entry.id + ")";
        })
        .join(localized ? "、" : ", ");
    const guide = "/docs/packages/clean-room-packages";
    const protoGuide = "/docs/packages/capability-protocols";
    const protocolNoteEn = allProtocols.length
      ? `\n\n**Capability binding:** After installation, review \`${allProtocols.join("`, `")}\` in **Admin → Capabilities** (see [Capability Protocols](${protoGuide})).`
      : "";
    const protocolNoteZh = allProtocols.length
      ? `\n\n**能力连接器装配：** 安装完成后，可在工作区「管理 → 能力连接器」中核对或切换 \`${allProtocols.join("`、`")}\` 的协议绑定（详见[跨包能力协议文档](${protoGuide})）。`
      : "";

    section.records.push({
      id: "SEC-PKG-SETUP-" + id,
      page: pageId,
      rowposition: 40,
      sectionkind: "feature_grid",
      eyebrow: "INSTALLATION & ROLLOUT",
      eyebrowzh: "安装与上线指引",
      title: "Before you install",
      titlezh: "安装前准备",
      body:
        (requirements.length ? "**Required packages:** " + links(false) + ".\n\n" : "**Required packages:** None — installs standalone.\n\n") +
        "Review the [Clean-Room Package Guide](" +
        guide +
        "), preview the schema diff in your workspace Marketplace, and optionally load the reversible demo seed to inspect views before production use." +
        protocolNoteEn,
      bodyzh:
        (requirements.length ? "**前置依赖产品包：** 需要先安装 " + links(true) + "。\n\n" : "**前置依赖产品包：** 无前置包依赖，可直接独立安装。\n\n") +
        "建议先阅读[净室声明式产品包指南](" +
        guide +
        ")，在工作区「应用市场」预览结构变更差异后再执行启用；支持一键加载或随时一键卸载内置演示数据。" +
        protocolNoteZh,
    });
  }
} finally {
  rmSync(scratch, { recursive: true, force: true });
}

writeFileSync(seed, JSON.stringify(portal, null, 2) + "\n");
