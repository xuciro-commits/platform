import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { compareVersions } from "../frontend/src/pages/packageMarket.ts";

const source = JSON.parse(readFileSync(process.argv[2], "utf8"));
const seed = new URL("./portal-seed.json", import.meta.url);
const portal = JSON.parse(readFileSync(seed, "utf8"));
const { asset, page, section, sectionitem } = Object.fromEntries(portal.types.map(type => [type.name, type]));
const market = section.records.find(row => row.sectionkind === "catalog");
const parent = page.records.find(row => row.id === market.page);
const latest = new Map();
for (const entry of source.packages) {
  const previous = latest.get(entry.id);
  if (!previous || compareVersions(entry.version, previous.version) > 0) latest.set(entry.id, entry);
}
asset.records = asset.records.filter(row => !row.id.startsWith("AST-PKG-"));
page.records = page.records.filter(row => !row.id.startsWith("PAGE-PKG-"));
section.records = section.records.filter(row => !row.id.startsWith("SEC-PKG-"));
sectionitem.records = sectionitem.records.filter(row => row.section !== market.id);

const root = dirname(process.argv[2]);
const covers = new URL("../frontend/public/media/portal/packages/", import.meta.url);
mkdirSync(covers, { recursive: true });
let position = 0;
for (const { id, version, title, description, kind, locales, listing, url, sha256 } of latest.values()) {
  const zh = locales?.["zh-CN"];
  const slug = "package-" + id;
  const pageId = "PAGE-PKG-" + id;
  const names = { title, titlezh: zh?.title ?? title };
  const summaryzh = zh?.description ?? description;
  const href = "/site/" + slug;
  const lock = JSON.parse(readFileSync(join(root, "packages", id, "package.lock.json"), "utf8"));
  if (lock.artifact !== sha256 || lock.version !== version) throw new Error("Catalog and package lock disagree for " + id);
  const picture = listing?.cover ? "AST-PKG-" + id : undefined;
  if (picture) {
    copyFileSync(join(root, listing.cover), new URL(id + ".avif", covers));
    asset.records.push({ id: picture, track: "photo", title, alt: title, altzh: names.titlezh, filepath: "/media/portal/packages/" + id + ".avif" });
  }
  sectionitem.records.push({
    id: "ITM-PKG-" + id, section: market.id, rowposition: ++position, ...names,
    description, descriptionzh: summaryzh, href, asset: picture, badge: kind, value: version, sourceref: listing?.icon,
  });
  page.records.push({
    id: pageId, site: parent.site, slug, ...names, summary: description, summaryzh,
    createdAs: parent.createdAs, transitions: parent.transitions,
  });
  section.records.push({
    id: "SEC-PKG-" + id, page: pageId, rowposition: 10, sectionkind: "hero", ...names,
    asset: picture, eyebrow: "v" + version, body: description, bodyzh: summaryzh,
    ctaprimarylabel: "Download package", ctaprimarylabelzh: "下载产品包", ctaprimaryhref: url,
    ctasecondarylabel: "All packages", ctasecondarylabelzh: "全部产品包", ctasecondaryhref: "/site/" + parent.slug,
  });
  const requirements = (lock.requires ?? []).map(ref => latest.get(ref.split("@")[0]));
  const links = localized => requirements.map(entry => {
    const label = localized ? entry.locales?.["zh-CN"]?.title ?? entry.title : entry.title;
    return "[" + label + "](/site/package-" + entry.id + ")";
  }).join(localized ? "、" : ", ");
  const guide = "/docs/packages/clean-room-packages";
  section.records.push({
    id: "SEC-PKG-SETUP-" + id, page: pageId, rowposition: 20, sectionkind: "markdown",
    title: "Before you install", titlezh: "安装前准备",
    body: (requirements.length ? "Required packages: " + links(false) + ".\n\n" : "") +
      "Review the [package guide](" + guide + "), then check the changes in your workspace before installing.",
    bodyzh: (requirements.length ? "需要先安装" + links(true) + "。\n\n" : "") +
      "阅读[产品包指南](" + guide + ")，在工作区预览变更后再安装。",
  });
}
writeFileSync(seed, JSON.stringify(portal, null, 2) + "\n");
