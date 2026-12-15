// Rebuild the public docs projection from the official catalog's published tags.
// The package repository owns the content; no portal article copies are maintained.
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const source = resolve(process.argv[2] ?? resolve(root, "../platform-packages"));
const catalog = JSON.parse(readFileSync(resolve(source, "catalog.json"), "utf8"));
const latest = new Map();
const compare = (a,b) => a.localeCompare(b, "en", { numeric: true });
for (const entry of catalog.packages) {
  if (!latest.has(entry.id) || compare(entry.version, latest.get(entry.id).version) > 0) latest.set(entry.id, entry);
}
const git = (...args) => execFileSync("git", ["-C", source, ...args], { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
const packages = [...latest.values()].sort((a,b) => a.id.localeCompare(b.id)).map(entry => {
  const tag = entry.id + "/v" + entry.version;
  const commit = git("rev-parse", tag + "^{commit}").trim();
  const prefix = "packages/" + entry.id + "/";
  const files = new Set(git("ls-tree", "-r", "--name-only", commit, "--", prefix).trim().split("\n"));
  const docs = [["overview","README.md"],["guide","docs/guide.md"],["changelog","CHANGELOG.md"]]
    .filter(([,path]) => files.has(prefix + path))
    .map(([slug,path]) => ({
      slug, body: git("show", commit + ":" + prefix + path),
      source: "https://github.com/xuciro-commits/platform-packages/blob/" + commit + "/" + prefix + path,
    }));
  return { id: entry.id, version: entry.version, kind: entry.kind, title: entry.title, titleZh: entry.locales?.["zh-CN"]?.title, description: entry.description, descriptionZh: entry.locales?.["zh-CN"]?.description, updatedAt: git("show", "-s", "--format=%cI", commit).trim(), docs };
});
writeFileSync(resolve(root, "frontend/public/package-docs.json"), JSON.stringify(packages, null, 2) + "\n");
console.log(packages.length + " released packages, " + packages.reduce((n,p) => n+p.docs.length,0) + " source documents");
