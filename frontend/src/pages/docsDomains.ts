import type { OfficialPackageDocs, PublicPortalArticleView, PublicPortalDocSpaceView, PublicPortalDocTreeItem } from "../host/portal";
import { t } from "../i18n";

export const docDomains = [
  { id: "company", label: "Company" },
  { id: "platform", label: "Xirang" },
  { id: "applications", label: "Business applications", kind: "application" },
  { id: "master-data", label: "Master data", kind: "master-data" },
  { id: "capabilities", label: "Capability interfaces", kind: "capability" },
] as const;
export type DocDomain = typeof docDomains[number]["id"];

export type DocGroup = {
  id: string;
  title: string;
  articles: PublicPortalDocTreeItem[];
};
export function packageSpace(pkg: OfficialPackageDocs) { return "package-" + pkg.id; }
export function packageTitle(pkg: OfficialPackageDocs, locale: string) {
  return locale.startsWith("zh") ? pkg.titleZh || pkg.title : pkg.title;
}
export function packageDescription(pkg: OfficialPackageDocs, locale: string) {
  return locale.startsWith("zh") ? pkg.descriptionZh || pkg.description : pkg.description;
}
export function domainPackages(domain: DocDomain, packages: OfficialPackageDocs[]) {
  const entry = docDomains.find(d => d.id === domain);
  return entry && "kind" in entry ? packages.filter(p => p.kind === entry.kind) : [];
}
export function domainFor(space: string, packages: OfficialPackageDocs[]): DocDomain {
  const domain = docDomains.find(d => d.id === space);
  if (domain) return domain.id;
  if (space.startsWith("company-") || space === "corporate") return "company";
  const pkg = packages.find(p => packageSpace(p) === space);
  return docDomains.find(d => "kind" in d && d.kind === pkg?.kind)?.id ?? "platform";
}
export function flattenDocs(nodes: PublicPortalDocTreeItem[]): PublicPortalDocTreeItem[] {
  return nodes.flatMap(n => [n, ...flattenDocs(n.children ?? [])]);
}
export function docHref(node: PublicPortalDocTreeItem) {
  return "/docs/" + encodeURIComponent(node.spaceSlug) + "/" + encodeURIComponent(node.slug);
}
const platformGroups = [
  ["Getting started", ["overview"]],
  ["Business modeling", ["ontology-and-views","stage12-quantity-unit-algebra","business-twin-and-spatial"]],
  ["Building and extending applications", ["clean-room-packages","capability-protocols","erp-and-operations-suite","same-origin-portal"]],
  ["AI and security", ["agent-delegation-and-mcp","single-authorization-d5","security-hardening-and-compliance"]],
  ["Architecture", ["eight-decisions","single-lane-kernel","deterministic-pdf-k77"]],
  ["Deployment and operations", ["self-hosting"]],
] as const;

function packageNodes(pkg: OfficialPackageDocs): PublicPortalDocTreeItem[] {
  const labels: Record<string,string> = {overview:"Introduction",guide:"User guide",changelog:"Changelog"};
  return pkg.docs.map(doc => ({
    id: pkg.id + ":" + doc.slug, spaceSlug: packageSpace(pkg), slug: doc.slug, title: t(labels[doc.slug] ?? doc.slug),
  }));
}
export function groupsFor(domain: DocDomain, spaces: PublicPortalDocSpaceView[], pkg?: OfficialPackageDocs): DocGroup[] {
  if (pkg) {
    const nodes = packageNodes(pkg);
    return [
      {id:"package-use",title:t("Getting started"),articles:nodes.filter(n=>n.slug!=="changelog")},
      {id:"package-version",title:t("Release information"),articles:nodes.filter(n=>n.slug==="changelog")},
    ].filter(g=>g.articles.length);
  }
  const relevant = spaces.filter(s => (s.slug === "company" || s.slug.startsWith("company-") || s.slug === "corporate") === (domain === "company"));
  if (domain === "company") return relevant.map(s=>({id:s.id,title:s.title,articles:s.articles}));
  if (domain !== "platform") return [];
  const all = relevant.flatMap(s=>flattenDocs(s.articles)).map(n=>({...n,children:undefined}));
  const groups = platformGroups.map(([label, slugs],i)=>({
    id:"platform-"+i,title:t(label),
    articles:slugs.flatMap(slug=>all.filter(n=>n.slug===slug)),
  })).filter(g=>g.articles.length);
  const assigned = new Set(groups.flatMap(g=>g.articles.map(n=>n.id)));
  const rest = all.filter(n=>!assigned.has(n.id));
  if (rest.length) groups.push({id:"platform-more",title:t("More documentation"),articles:rest});
  return groups;
}
export function packageArticle(pkg: OfficialPackageDocs, slug: string, locale: string): PublicPortalArticleView | undefined {
  const doc = pkg.docs.find(d => d.slug === slug);
  const node = packageNodes(pkg).find(n => n.slug === slug);
  if (!doc || !node) return undefined;
  return {
    tenantId: "", id: node.id, spaceId: packageSpace(pkg), spaceSlug: node.spaceSlug,
    spaceTitle: packageTitle(pkg,locale), slug, title: node.title,
    summary: slug === "overview" ? packageDescription(pkg,locale) : undefined,
    body: doc.body, refDeclaration: pkg.id+"@"+pkg.version, updatedAt:pkg.updatedAt,
  };
}
