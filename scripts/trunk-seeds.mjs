import { availableParallelism, totalmem } from "node:os";
const SCENARIOS = {
  runtime: {
    signup: { tenants: [], seed: [] },
    "saas-gate": { tenants: [], seed: [] },
    "data-ai-gate": { tenants: [], seed: [] },
    "stage12-gate": { tenants: [], seed: [] },
    "stage13-gate": { tenants: [], seed: [] },
    records: { tenants: ["acceptance"] },
    gantt: { tenants: ["acceptance"] },
    workspace: { tenants: ["acceptance", "publisher"], seed: ["acceptance"] },
    operations: { tenants: ["acceptance", "publisher"], seed: ["acceptance"] },
    builder: { tenants: ["acceptance"] },
    "i18n-grouping": { tenants: ["acceptance", "phone"] },
    messages: { tenants: ["acceptance"] },
  },
  business: {
    crm: { tenants: ["crm"] },
    "crm-records": { tenants: ["acceptance"], acceptanceCrm: true },
    "smart-view": { tenants: ["acceptance"], acceptanceCrm: true },
    phone: { tenants: ["phone"] },
    connector: { tenants: ["acceptance"] },
    data: { tenants: ["acceptance"] },
    agents: { tenants: ["crm", "acceptance"] },
  },
  delivery: {
    "ecosystem-gate": { tenants: [], seed: [] },
    "stage9-gate": { tenants: [], seed: [] },
    "package-extension": { tenants: ["acceptance"], acceptanceCrm: true },
    "package-lifecycle": { tenants: ["acceptance", "blank"], seed: ["acceptance"] },
    official: { tenants: ["official"] },
    marketplace: { tenants: ["blank"] },
    "erp-marketplace": { tenants: ["blank"] },
    "erp-gate": { tenants: ["blank"] },
    "package-upgrade": { tenants: ["upgrade"] },
    "party-upgrade": { tenants: ["party-upgrade"] },
    "package-library": { tenants: ["library"] },
    "package-apps": { tenants: ["publisher"] },
    "custom-views": { tenants: ["blank"] },
    "stage14-industrial-gate": { tenants: ["blank"], seed: [] },
    "stage15-field-gate": { tenants: ["blank"], seed: [] },
    "receiving-exception-gate": { tenants: ["blank"], seed: [] },
    "work-routing": { tenants: ["blank"], seed: [] },
    portal: { tenants: ["acceptance"] },
  },
  security: {
    rebac: { tenants: ["acceptance", "rebac", "crm"] },
    "tenant-security": { tenants: ["audit-a"], seed: [] },
  },
};
export const securityAPIPlan = { specs: [], tenants: ["audit-a", "audit-b", "library"], seed: [], acceptanceCrm: false, cache: false };
export const layers = Object.fromEntries(Object.entries(SCENARIOS).map(([layer, specs]) => [layer, Object.keys(specs)]));
const specsByName = Object.assign({}, ...Object.values(SCENARIOS));
export function seedPlan(args, interactive = false) {
  if (interactive) return { specs: [], tenants: ["acceptance"], seed: ["acceptance"], acceptanceCrm: true, cache: true };
  const named = [...new Set(args.map(arg => arg.match(/(?:^|\/)([a-z0-9-]+)\.spec\.ts(?::\d+)*$/)?.[1]).filter(Boolean))];
  for (const name of named) if (!Object.hasOwn(specsByName, name)) throw Error("No scenario assigned to spec " + name);
  const specs = named.length ? named : Object.keys(specsByName);
  const entries = specs.map(name => specsByName[name]);
  const tenants = [...new Set(entries.flatMap(entry => entry.tenants))].sort();
  const seed = [...new Set(entries.flatMap(entry => entry.seed ?? entry.tenants))].sort();
  return { specs, tenants, seed, acceptanceCrm: entries.some(entry => entry.acceptanceCrm), cache: seed.length > 0 };
}

export function countOption(name, fallback, max, env = process.env) {
  const raw = env[name] ?? String(fallback);
  const value = Number(raw);
  if (!Number.isSafeInteger(value) || value < 1 || value > max) throw Error(name + " must be an integer from 1 to " + max);
  return value;
}

export function specSelectors(args, spec) {
  const name = arg => arg.match(/(?:^|\/)([a-z0-9-]+)\.spec\.ts(?::\d+)*$/)?.[1];
  const selectors = args.filter(arg => name(arg) === spec);
  return [...args.filter(arg => !name(arg)), ...(selectors.length ? selectors : [spec + ".spec.ts"])];
}

export function playwrightSelectors(args) {
  return args.map(arg => {
    const match = arg.match(/(?:^|\/)([a-z0-9-]+)\.spec\.ts((?::\d+)*)$/);
    return match ? "/" + match[1] + "\\.spec\\.ts$" + match[2] : arg;
  });
}

export const SPEC_WEIGHT_SECONDS = {
  "erp-marketplace": 366,
  records: 270,
  workspace: 246,
  crm: 224,
  official: 210,
  "data-ai-gate": 155,
  "erp-gate": 238,
  marketplace: 121,
  agents: 101,
  rebac: 96,
  "package-apps": 93,
  "package-lifecycle": 93,
  builder: 92,
  "package-upgrade": 86,
  "ecosystem-gate": 85,
  "stage14-industrial-gate": 45,
  "crm-records": 80,
  "saas-gate": 75,
  "stage12-gate": 55,
  "stage13-gate": 45,
  phone: 70,
  connector: 69,
  "i18n-grouping": 68,
  messages: 65,
  data: 64,
  "party-upgrade": 47,
  "custom-views": 45,
  signup: 43,
  "package-extension": 40,
  operations: 36,
  portal: 55,
  gantt: 25,
  "tenant-security": 20,
  "package-library": 18,
};

export function orderSpecsByWeight(specs) {
  if (specs.length <= 1) return [...specs];
  return [...specs].sort((a, b) => (SPEC_WEIGHT_SECONDS[b] ?? 60) - (SPEC_WEIGHT_SECONDS[a] ?? 60) || a.localeCompare(b));
}

export function defaultTrunkJobs(specCount, cores = availableParallelism(), memBytes = totalmem()) {
  if (specCount <= 0) return 0;
  const memGiB = memBytes / (1024 ** 3);
  const cap = Math.max(3, Math.min(4, Math.floor(cores / 3), Math.floor(memGiB / 8)));
  return Math.max(1, Math.min(specCount, cap));
}
