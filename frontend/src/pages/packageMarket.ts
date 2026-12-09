import type { Api } from "../host";

export function isOfficialPackageOrigin(origin?: string): boolean {
  if (!origin || origin === "local-file") return false;
  try {
    const parsed = new URL(origin);
    return parsed.protocol === "https:"
      && (parsed.hostname === "github.com" || parsed.hostname.endsWith(".githubusercontent.com"))
      && parsed.pathname.startsWith("/xuciro-commits/platform-packages/");
  } catch {
    return false;
  }
}

export function compareVersions(left: string, right: string) {
  const a = left.split(/[^0-9]+/).filter(Boolean).map(Number);
  const b = right.split(/[^0-9]+/).filter(Boolean).map(Number);
  for (let index = 0; index < Math.max(a.length, b.length); index++) {
    const diff = (a[index] ?? 0) - (b[index] ?? 0);
    if (diff !== 0) return diff;
  }
  return left.localeCompare(right);
}

export function packageInstallIntent(view?: Api.PackageView): { schema: string; label: string } | undefined {
  if (!view) return undefined;
  if (view.installed && view.installed.state !== "retired" && view.installed.version === view.descriptor.version) return undefined;
  if (view.rollback) return { schema: "platform.package.rollback", label: "Roll back package" };
  if (view.update) return { schema: "platform.package.upgrade", label: "Upgrade package" };
  if (view.downgrade) return { schema: "platform.package.downgrade", label: "Downgrade package" };
  return { schema: "platform.package.install", label: view.installed?.state === "retired" && view.installed.version === view.descriptor.version ? "Reinstall package" : "Install package" };
}

type Local = { key: string; id: string; version: string; view: Api.PackageView; entry?: Api.PackageCatalogEntry; source: string };
type Remote = { key: string; id: string; version: string; entry: Api.PackageCatalogEntry; library: Api.PackageLibraryView; source: string };
export type MarketVersion = Local | Remote;
export type MarketProduct = { id: string; versions: MarketVersion[]; installed?: Api.InstalledPackage; cover?: string };
export type MarketStatus = "available" | "updates" | "installed";
export type MarketFilters = { source: string; kind: string; industry: string; domain: string; stage: string; query: string };
export type VersionSelection = { value: string; options: { value: string; label: string }[]; onChange: (key: string) => void };

export function localVersion(v: MarketVersion): v is Local { return "view" in v; }

export function marketProducts(rows: Api.PackageView[], libraries: Api.PackageLibraryView[]): MarketProduct[] {
  const products = new Map<string, MarketProduct>();
  const get = (id: string) => {
    let p = products.get(id);
    if (!p) { p = { id, versions: [] }; products.set(id, p); }
    return p;
  };
  const catalog = libraries.flatMap(library => (library.entries ?? []).map(entry => ({ entry, library })));
  for (const { entry, library } of catalog) {
    if (library.builtin && isOfficialPackageOrigin(entry.url) && entry.listing?.cover) {
      get(entry.id).cover ??= entry.listing.cover;
    }
  }
  for (const view of rows) {
    const { id, version } = view.descriptor;
    const p = get(id);
    const matching = catalog.find(({ entry }) => entry.id === id && entry.version === version && entry.url === view.origin);
    const source = view.source === "imported" && isOfficialPackageOrigin(view.origin) ? "official" : view.source;
    p.versions.push({ id, version, view, entry: matching?.entry, source, key: JSON.stringify(["local", id, version]) });
    if (view.installed) p.installed = view.installed;
    p.cover ??= matching?.entry.listing?.cover;
  }
  for (const { entry, library } of catalog) {
    const { id, version, url, sha256 } = entry;
    const p = get(id);
    const key = JSON.stringify(["remote", library.id, id, version, url, sha256]);
    if (p.versions.some(v => v.key === key)) continue;
    p.versions.push({ key, id, version, entry, library, source: library.builtin ? "official" : "third-party" });
  }
  return [...products.values()].filter(p => p.versions.length).sort((a, b) => a.id.localeCompare(b.id));
}

export function matchesMarketVersion(v: MarketVersion, f: MarketFilters): boolean {
  const descriptor = localVersion(v) ? v.view.descriptor : v.entry;
  const listing = v.entry?.listing;
  const kind = localVersion(v) ? v.view.kind : v.entry.kind;
  if (f.source !== "all" && v.source !== f.source) return false;
  if (f.kind !== "all" && kind !== f.kind) return false;
  if (f.stage !== "all" && listing?.stage !== f.stage) return false;
  if (f.industry !== "all" && !listing?.industries?.includes(f.industry)) return false;
  if (f.domain !== "all" && !(listing?.domains ?? listing?.capabilities)?.includes(f.domain)) return false;
  const search = [descriptor.id, descriptor.version, descriptor.title, descriptor.description, v.entry?.locales?.["zh-CN"]?.title, v.entry?.locales?.["zh-CN"]?.description, ...(listing?.keywords ?? []), ...(!localVersion(v) ? [v.library.title] : [])].filter(Boolean).join(" ").toLowerCase();
  return search.includes(f.query.trim().toLowerCase());
}

export function activeInstallation(p: MarketProduct) {
  return p.installed?.state !== "retired" ? p.installed : undefined;
}

export function orderedMarketVersions(versions: MarketVersion[]): MarketVersion[] {
  return [...versions].sort((a,b) => compareVersions(b.version,a.version) || Number(localVersion(b))-Number(localVersion(a)) || Number(b.source === "official")-Number(a.source === "official") || a.key.localeCompare(b.key));
}

function upgradeCandidates(p: MarketProduct, versions: MarketVersion[], installedVersion: string) {
  return versions.filter(v => compareVersions(v.version, installedVersion) > 0
    && (localVersion(v) ? v.view.update : !p.versions.some(other => localVersion(other) && other.version === v.version)));
}

export function marketStatus(p: MarketProduct, matches: MarketVersion[]): MarketStatus {
  const installed = activeInstallation(p);
  if (!installed) return "available";
  return upgradeCandidates(p, matches, installed.version).length ? "updates" : "installed";
}

export function marketRepresentative(p: MarketProduct, matches: MarketVersion[], manage = false): MarketVersion | undefined {
  const installed = activeInstallation(p);
  const current = installed && p.versions.find(v => localVersion(v) && v.version === installed.version);
  if (installed) {
    if (!manage && marketStatus(p,matches) === "updates") {
      return orderedMarketVersions(upgradeCandidates(p, matches, installed.version))[0];
    }
    return current;
  }
  return orderedMarketVersions(matches)[0];
}
