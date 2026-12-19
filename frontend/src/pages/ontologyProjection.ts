import type { Api } from "../host";

type Translate = (text: string) => string;
const identityTranslate: Translate = (text) => text;

export type CatalogScope = "business" | "platform" | "all";
export type ObjectMemberRef = { app: string; type: string; title: string };

export type CatalogProjectedRow = {
  id: string;
  ref: Api.AssetRef;
  title: string;
  description?: string;
  namespace: string;
  project: string;
  source: string;
  package: string;
  state: string;
  version: string;
  updated: string;
  href?: string;
  definition?: Api.Definition;
  canOpen: boolean;
  access: string;
  target?: string;
  sourceObject?: string;
  field?: string;
  inverse?: string;
  relationKind?: string;
  dataType?: string;
  baseType?: string;
  constraint?: string;
  fieldSignature?: string;
  objectCount?: number;
  memberSummary?: string;
  relatedObjects?: ObjectMemberRef[];
  promoteInitial?: Record<string, unknown>;
};

export const PROJECTED_ONTOLOGY_KINDS = new Set([
  "link-type",
  "interface",
  "property-type",
  "value-type",
  "object-type-group",
]);

const VALID_PROPERTY_TYPES = new Set(["text", "longtext", "integer", "decimal", "float", "date", "datetime", "boolean", "attachment"]);
const DEADLINE_NAMES = new Set(["due", "duedate", "targetdate", "plannedend"]);
const ASSIGNEE_NAMES = new Set(["owner", "assignee"]);
const AMOUNT_NAMES = new Set(["amount", "total", "grandtotal", "nettotal"]);
const CANONICAL_PROPERTY_TITLES: Record<string, string> = {
  title: "Title",
  code: "Code",
  name: "Name",
  description: "Description",
  remarks: "Remarks",
  quantity: "Quantity",
  amount: "Amount",
  owner: "Owner",
  assignee: "Assignee",
  duedate: "Due date",
  startdate: "Start date",
  enddate: "End date",
};

const asciiSlug = (text: string) => text.toLowerCase().replace(/[^a-z0-9]+/g, "").slice(0, 40);
const slugOf = (text: string) => asciiSlug(text) || "item";
const objectNamespace = (typeName: string, fallbackApp: string) => (typeName.includes(".") ? typeName.split(".")[0] : fallbackApp);

function matchesScope(def: Api.Definition, scope: CatalogScope) {
  const isPlatform = def.source === "code" || def.managedBy === "platform";
  return scope === "all" || (scope === "platform" ? isPlatform : !isPlatform);
}

function dominantText(counts: Map<string, number>, fallback: string) {
  let best = fallback;
  let max = -1;
  for (const [label, count] of counts.entries()) {
    if (label && count > max) {
      best = label;
      max = count;
    }
  }
  return best;
}

function sourceLabelFor(defs: Api.Definition[]) {
  const hasCode = defs.some((d) => d.source === "code" || d.managedBy === "platform");
  const hasBiz = defs.some((d) => d.source !== "code" && d.managedBy !== "platform");
  return hasCode && !hasBiz ? "Platform definition" : "Derived projection";
}

const memberRefsOf = (defs: Api.Definition[]): ObjectMemberRef[] =>
  defs.map((d) => ({ app: d.ref.app, type: d.ref.name, title: d.entity?.title || d.ref.name }));

export function deriveRelationships(rows: CatalogProjectedRow[]): CatalogProjectedRow[] {
  const explicit = new Set(
    rows.flatMap((row) =>
      row.definition?.linkType?.via
        ? [JSON.stringify([row.definition.linkType.child.name, row.definition.linkType.via, row.definition.linkType.parent.name])]
        : [],
    ),
  );
  return rows
    .filter((row) => row.ref.kind === "object")
    .flatMap((row) =>
      (row.definition?.entity?.fields ?? []).flatMap((field) => {
        if ((field.type !== "reference" && field.type !== "references") || !field.ref) return [];
        if (explicit.has(JSON.stringify([row.ref.name, field.name, field.ref]))) return [];
        return [
          {
            ...row,
            id: JSON.stringify([row.id, field.name]),
            title: field.title,
            href: undefined,
            definition: undefined,
            access: "Read-only definition",
            relationKind: "Reference field",
            sourceObject: row.ref.name,
            target: field.ref,
            field: field.name,
            inverse: field.inverse,
            ref: { ...row.ref, name: `${row.ref.name}.${field.name}` },
            state: "published",
            version: "",
            updated: "",
            relatedObjects: [
              { app: row.ref.app, type: row.ref.name, title: row.definition?.entity?.title || row.title },
              { app: row.ref.app, type: field.ref, title: field.ref },
            ],
          },
        ];
      }),
    );
}

type InterfaceSpec = {
  slug: string;
  title: string;
  description: string;
  signature: string;
  fields: { name: string; title: string; type: string }[];
  matches: (entity: Api.EntityInfo) => boolean;
};

const STRUCTURAL_INTERFACES: InterfaceSpec[] = [
  {
    slug: "stateful",
    title: "Stateful lifecycle",
    description: "Operational records governed by a multi-state lifecycle transition machine.",
    signature: "state: choice",
    fields: [{ name: "state", title: "State", type: "choice" }],
    matches: (e) => (e.lifecycle?.states?.length ?? 0) >= 2 && e.fields.some((f) => f.name === "state"),
  },
  {
    slug: "coded",
    title: "Coded master record",
    description: "Master or reference objects identified by a business code.",
    signature: "code: text",
    fields: [{ name: "code", title: "Code", type: "text" }],
    matches: (e) => e.fields.some((f) => f.name === "code" && f.type === "text"),
  },
  {
    slug: "titled",
    title: "Titled entity",
    description: "Objects carrying a primary human-readable title field.",
    signature: "title: text",
    fields: [{ name: "title", title: "Title", type: "text" }],
    matches: (e) => e.fields.some((f) => f.name === "title" && f.type === "text"),
  },
  {
    slug: "named",
    title: "Named definition",
    description: "Definitions and assets addressed by a canonical machine name.",
    signature: "name: text",
    fields: [{ name: "name", title: "Name", type: "text" }],
    matches: (e) => e.fields.some((f) => f.name === "name" && f.type === "text"),
  },
  {
    slug: "described",
    title: "Described entity",
    description: "Entities carrying structured long-form descriptions.",
    signature: "description: longtext",
    fields: [{ name: "description", title: "Description", type: "longtext" }],
    matches: (e) => e.fields.some((f) => f.name === "description" && f.type === "longtext"),
  },
  {
    slug: "remarked",
    title: "Audited remarks",
    description: "Operational documents retaining free-text audit remarks.",
    signature: "remarks: longtext",
    fields: [{ name: "remarks", title: "Remarks", type: "longtext" }],
    matches: (e) => e.fields.some((f) => f.name === "remarks" && f.type === "longtext"),
  },
  {
    slug: "quantified",
    title: "Quantified line",
    description: "Line records tracking decimal operational quantities.",
    signature: "quantity: decimal",
    fields: [{ name: "quantity", title: "Quantity", type: "decimal" }],
    matches: (e) => e.fields.some((f) => f.name === "quantity" && f.type === "decimal"),
  },
  {
    slug: "detailline",
    title: "Document detail line",
    description: "Ordered line-item rows embedded inside a parent transaction.",
    signature: "idx: integer",
    fields: [{ name: "idx", title: "Index", type: "integer" }],
    matches: (e) => e.fields.some((f) => f.name === "idx" && f.type === "integer"),
  },
  {
    slug: "hierarchical",
    title: "Hierarchical tree",
    description: "Self-referential tree nodes supporting parent-child rollups.",
    signature: "parent: reference(self)",
    fields: [{ name: "parent", title: "Parent", type: "reference" }],
    matches: (e) => e.fields.some((f) => f.name === "parent" && f.type === "reference" && f.ref === e.type),
  },
  {
    slug: "assignable",
    title: "Assignable work item",
    description: "Work records routed to an owner or assignee member.",
    signature: "owner | assignee: member",
    fields: [{ name: "owner", title: "Owner", type: "member" }],
    matches: (e) => e.fields.some((f) => ASSIGNEE_NAMES.has(f.name) && f.type === "member"),
  },
  {
    slug: "scheduled",
    title: "Scheduled deadline",
    description: "Time-bounded items tracked against a due or target date.",
    signature: "due | duedate: date",
    fields: [{ name: "duedate", title: "Due date", type: "date" }],
    matches: (e) => e.fields.some((f) => DEADLINE_NAMES.has(f.name) && (f.type === "date" || f.type === "datetime")),
  },
  {
    slug: "monetary",
    title: "Multi-currency monetary",
    description: "Financial documents carrying currency and monetary totals.",
    signature: "currency: choice · amount: money",
    fields: [
      { name: "currency", title: "Currency", type: "choice" },
      { name: "amount", title: "Amount", type: "decimal" },
    ],
    matches: (e) =>
      e.fields.some((f) => f.name === "currency" && f.type === "choice") &&
      e.fields.some((f) => AMOUNT_NAMES.has(f.name) && (f.type === "money" || f.type === "decimal")),
  },
  {
    slug: "measured",
    title: "Physical quantity",
    description: "Records carrying unit-bound physical quantity dimensions.",
    signature: "value: quantity(dimension)",
    fields: [{ name: "quantity", title: "Quantity", type: "text" }],
    matches: (e) => e.fields.some((f) => f.type === "quantity"),
  },
  {
    slug: "ledger",
    title: "Immutable ledger",
    description: "Append-only accounting or stock ledger entries with balance invariants.",
    signature: "ledger: append-only",
    fields: [{ name: "book", title: "Book", type: "text" }],
    matches: (e) => Boolean(e.ledger),
  },
];

export function enrichExplicitRow(row: CatalogProjectedRow, objectDefs: Api.Definition[], t: Translate = identityTranslate): CatalogProjectedRow {
  const def = row.definition;
  if (!def) return row;
  if (def.interface) {
    const reqFields = def.interface.fields ?? [];
    const matched = objectDefs.filter((od) =>
      od.entity && reqFields.every((wf) => od.entity!.fields.some((f) => f.name === wf.name && f.type === wf.type)),
    );
    return {
      ...row,
      description: def.interface.description,
      fieldSignature: reqFields.map((f) => `${f.name}: ${f.type}`).join(" · "),
      objectCount: matched.length,
      relatedObjects: memberRefsOf(matched),
    };
  }
  if (def.propertyType) {
    const pt = def.propertyType;
    const matched = objectDefs.filter((od) => od.entity?.fields.some((f) => f.name === pt.name && f.type === pt.type));
    return { ...row, description: pt.description, dataType: pt.type, objectCount: matched.length, relatedObjects: memberRefsOf(matched) };
  }
  if (def.valueType) {
    const vt = def.valueType as { name: string; base?: string; description?: string; pattern?: string };
    const matched = objectDefs.filter((od) => od.entity?.fields.some((f) => f.name === vt.name));
    return {
      ...row,
      description: vt.description,
      baseType: vt.base,
      constraint: vt.pattern || vt.description || "",
      objectCount: matched.length,
      relatedObjects: memberRefsOf(matched),
    };
  }
  if (def.objectTypeGroup) {
    const grp = def.objectTypeGroup;
    const byName = new Map(objectDefs.map((od) => [od.ref.name, od]));
    const members = (grp.members ?? []).map((m) => ({ app: m.app, type: m.name, title: byName.get(m.name)?.entity?.title || m.name }));
    return {
      ...row,
      description: grp.description,
      objectCount: members.length,
      memberSummary: members.slice(0, 5).map((m) => t(m.title)).join(", "),
      relatedObjects: members,
    };
  }
  return row;
}

export function deriveInterfaces(explicitRows: CatalogProjectedRow[], objectDefs: Api.Definition[], scope: CatalogScope, t: Translate = identityTranslate): CatalogProjectedRow[] {
  const explicitNames = new Set(explicitRows.map((r) => r.ref.name));
  const scopedObjects = objectDefs.filter((d) => Boolean(d.entity) && matchesScope(d, scope));
  return STRUCTURAL_INTERFACES.flatMap((spec): CatalogProjectedRow[] => {
    const apiName = `build.${spec.slug}`;
    if (explicitNames.has(apiName)) return [];
    const matched = scopedObjects.filter((d) => spec.matches(d.entity!));
    if (matched.length === 0) return [];
    const namespaces = new Set(matched.map((d) => objectNamespace(d.ref.name, d.ref.app)));
    return [
      {
        id: `derived:interface:${apiName}`,
        ref: { app: "build", kind: "interface", name: apiName },
        title: spec.title,
        description: spec.description,
        namespace: namespaces.size === 1 ? [...namespaces][0] : t("Cross-domain"),
        project: "",
        source: sourceLabelFor(matched),
        package: "",
        state: "published",
        version: "1",
        updated: "",
        canOpen: false,
        access: "Read-only definition",
        fieldSignature: spec.signature,
        objectCount: matched.length,
        relatedObjects: memberRefsOf(matched),
        promoteInitial: {
          name: apiName,
          title: t(spec.title),
          description: t(spec.description),
          fields: spec.fields.map((f) => ({ name: f.name, title: t(f.title), type: f.type })),
        },
      },
    ];
  }).sort((a, b) => (b.objectCount ?? 0) - (a.objectCount ?? 0));
}

export function deriveSharedProperties(explicitRows: CatalogProjectedRow[], objectDefs: Api.Definition[], scope: CatalogScope, t: Translate = identityTranslate): CatalogProjectedRow[] {
  const explicitNames = new Set(explicitRows.map((r) => r.ref.name));
  const scopedObjects = objectDefs.filter((d) => Boolean(d.entity) && matchesScope(d, scope));
  const buckets = new Map<string, { name: string; type: string; titles: Map<string, number>; defs: Api.Definition[]; namespaces: Set<string>; packages: Set<string> }>();
  for (const def of scopedObjects) {
    for (const field of def.entity!.fields ?? []) {
      if (field.type === "reference" || field.type === "references" || field.type === "choice" || field.ref) continue;
      const key = `${field.name}:${field.type}`;
      let bucket = buckets.get(key);
      if (!bucket) {
        bucket = { name: field.name, type: field.type, titles: new Map(), defs: [], namespaces: new Set(), packages: new Set() };
        buckets.set(key, bucket);
      }
      bucket.titles.set(field.title, (bucket.titles.get(field.title) ?? 0) + 1);
      bucket.defs.push(def);
      bucket.namespaces.add(objectNamespace(def.ref.name, def.ref.app));
      if (def.managedBy && def.managedBy !== "platform") bucket.packages.add(def.managedBy);
    }
  }
  return [...buckets.values()]
    .filter((b) => b.defs.length >= 2 && !explicitNames.has(b.name))
    .sort((a, b) => b.defs.length - a.defs.length)
    .map((b): CatalogProjectedRow => {
      const bestTitle = (b.namespaces.size > 1 && CANONICAL_PROPERTY_TITLES[b.name]) || dominantText(b.titles, b.name);
      return {
        id: `derived:property:${b.name}:${b.type}`,
        ref: { app: "build", kind: "property-type", name: b.name },
        title: bestTitle,
        description: `${t(bestTitle)} (${b.type})`,
        namespace: b.namespaces.size === 1 ? [...b.namespaces][0] : t("Cross-domain"),
        project: "",
        source: sourceLabelFor(b.defs),
        package: b.packages.size === 1 ? [...b.packages][0] : "",
        state: "published",
        version: "1",
        updated: "",
        canOpen: false,
        access: "Read-only definition",
        dataType: b.type,
        objectCount: b.defs.length,
        relatedObjects: memberRefsOf(b.defs),
        promoteInitial: VALID_PROPERTY_TYPES.has(b.type)
          ? { name: slugOf(b.name), title: t(bestTitle), description: `${t(bestTitle)} (${b.type})`, type: b.type }
          : undefined,
      };
    });
}

export function deriveValueTypes(explicitRows: CatalogProjectedRow[], objectDefs: Api.Definition[], scope: CatalogScope, t: Translate = identityTranslate): CatalogProjectedRow[] {
  const explicitNames = new Set(explicitRows.map((r) => r.ref.name));
  const scopedObjects = objectDefs.filter((d) => Boolean(d.entity) && matchesScope(d, scope));
  const buckets = new Map<string, { apiName: string; titles: Map<string, number>; baseType: string; promoteBase: string; constraint: string; defs: Map<string, Api.Definition>; namespaces: Set<string>; packages: Set<string> }>();
  const recordHit = (sig: string, apiName: string, title: string, baseType: string, promoteBase: string, constraint: string, def: Api.Definition) => {
    let bucket = buckets.get(sig);
    if (!bucket) {
      bucket = { apiName, titles: new Map(), baseType, promoteBase, constraint, defs: new Map(), namespaces: new Set(), packages: new Set() };
      buckets.set(sig, bucket);
    }
    bucket.titles.set(title, (bucket.titles.get(title) ?? 0) + 1);
    bucket.defs.set(def.ref.name, def);
    bucket.namespaces.add(objectNamespace(def.ref.name, def.ref.app));
    if (def.managedBy && def.managedBy !== "platform") bucket.packages.add(def.managedBy);
  };
  for (const def of scopedObjects) {
    const entity = def.entity!;
    for (const field of entity.fields ?? []) {
      if (field.type === "choice" && (field.choices?.length ?? 0) >= 2) {
        const sortedChoices = [...(field.choices ?? [])].sort();
        const isLifecycleState = field.name === (entity.lifecycle?.field ?? "state");
        const sig = isLifecycleState ? `state:${sortedChoices.join("|")}` : `choice:${field.name}:${sortedChoices.join("|")}`;
        const labels = (field.choiceTitles?.length === field.choices?.length ? field.choiceTitles : field.choices) ?? [];
        const preview = labels.slice(0, 6).map((c) => t(c)).join(" / ") + (labels.length > 6 ? ` (+${labels.length - 6})` : "");
        const apiName = isLifecycleState ? `state.${sortedChoices.slice(0, 3).map(slugOf).join("-")}` : field.name;
        recordHit(sig, apiName, field.title, "choice", "text", preview, def);
      } else if (field.type === "quantity") {
        const dim = field.dimension || "unit";
        recordHit(`quantity:${dim}:${field.unitRef || ""}`, `quantity.${slugOf(dim)}`, field.title, "quantity", "decimal", [dim, field.unitRef].filter(Boolean).join(" · "), def);
      } else if (field.type === "money") {
        recordHit("money:minor", "money", "Monetary amount", "money", "decimal", t("Currency-bound minor-unit amount"), def);
      }
    }
  }
  return [...buckets.values()]
    .filter((b) => !explicitNames.has(b.apiName))
    .sort((a, b) => b.defs.size - a.defs.size)
    .map((b): CatalogProjectedRow => {
      const defs = [...b.defs.values()];
      const bestTitle = dominantText(b.titles, b.apiName);
      return {
        id: `derived:valuetype:${b.apiName}:${b.constraint}`,
        ref: { app: "build", kind: "value-type", name: b.apiName },
        title: bestTitle,
        description: b.constraint,
        namespace: b.namespaces.size === 1 ? [...b.namespaces][0] : t("Cross-domain"),
        project: "",
        source: sourceLabelFor(defs),
        package: b.packages.size === 1 ? [...b.packages][0] : "",
        state: "published",
        version: "1",
        updated: "",
        canOpen: false,
        access: "Read-only definition",
        baseType: b.baseType,
        constraint: b.constraint,
        objectCount: defs.length,
        relatedObjects: memberRefsOf(defs),
        promoteInitial: { name: slugOf(b.apiName), title: t(bestTitle), description: b.constraint, base: b.promoteBase },
      };
    });
}

export function deriveObjectTypeGroups(
  explicitRows: CatalogProjectedRow[],
  objectDefs: Api.Definition[],
  appViews: Api.ApplicationView[],
  scope: CatalogScope,
  t: Translate = identityTranslate,
): CatalogProjectedRow[] {
  const explicitNames = new Set(explicitRows.map((r) => r.ref.name));
  const byType = new Map(objectDefs.filter((d) => Boolean(d.entity)).map((d) => [d.ref.name, d]));
  const out: CatalogProjectedRow[] = [];
  if (scope === "business" || scope === "all") {
    for (const view of appViews) {
      const appId = view.name || view.app;
      if (appId === "build") continue;
      const usedSlugs = new Set<string>();
      (view.menu ?? []).forEach((grp, idx) => {
        const memberTypes = new Set<string>();
        let firstPageSlug = "";
        for (const page of [...(grp.entries ?? []), ...(grp.groups ?? []).flatMap((s) => s.entries ?? [])]) {
          if (page.object && (!page.kind || page.kind === "page") && byType.has(page.object)) {
            memberTypes.add(page.object);
            if (!firstPageSlug) firstPageSlug = asciiSlug(page.name || page.object.split(".").pop() || "");
          }
        }
        if (memberTypes.size === 0) return;
        const appPrefix = asciiSlug(appId);
        let rawSlug = asciiSlug(grp.id || "") || asciiSlug(grp.title || "") || firstPageSlug || `group${idx + 1}`;
        if (appPrefix && rawSlug.startsWith(appPrefix) && rawSlug.length > appPrefix.length) {
          rawSlug = rawSlug.slice(appPrefix.length);
        }
        let groupSlug = rawSlug;
        let suffix = 2;
        while (usedSlugs.has(groupSlug)) groupSlug = `${rawSlug}${suffix++}`;
        usedSlugs.add(groupSlug);
        const apiName = `${appId}.${groupSlug}`;
        if (explicitNames.has(apiName)) return;
        const members = [...memberTypes].map((type) => {
          const def = byType.get(type)!;
          return { app: def.ref.app, type, title: def.entity?.title || type };
        });
        out.push({
          id: `derived:group:${apiName}:${idx}`,
          ref: { app: "build", kind: "object-type-group", name: apiName },
          title: grp.title || view.title,
          description: `${t(view.title)} · ${t(grp.title || view.title)}`,
          namespace: appId,
          project: t(view.title),
          source: view.package ? "Package definition" : "Derived projection",
          package: view.package ?? "",
          state: "published",
          version: "1",
          updated: "",
          canOpen: false,
          access: "Read-only definition",
          objectCount: members.length,
          memberSummary: members.slice(0, 5).map((m) => t(m.title)).join(", "),
          relatedObjects: members,
          promoteInitial: { name: slugOf(`${appId}${groupSlug}`), title: t(grp.title || view.title), description: `${t(view.title)} · ${t(grp.title || view.title)}` },
        });
      });
    }
  }
  if (scope === "platform" || scope === "all") {
    const codeGroups = new Map<string, Api.Definition[]>();
    for (const def of objectDefs) {
      if (!def.entity || (def.source !== "code" && def.managedBy !== "platform")) continue;
      const ns = objectNamespace(def.ref.name, def.ref.app);
      codeGroups.set(ns, [...(codeGroups.get(ns) ?? []), def]);
    }
    for (const [ns, defs] of [...codeGroups.entries()].sort((a, b) => b[1].length - a[1].length)) {
      const apiName = `platform.${ns}`;
      if (explicitNames.has(apiName)) continue;
      const members = memberRefsOf(defs);
      out.push({
        id: `derived:platform-group:${ns}`,
        ref: { app: "build", kind: "object-type-group", name: apiName },
        title: `${ns} · ${t("Platform kernel objects")}`,
        description: t("Platform kernel objects"),
        namespace: ns,
        project: t("Platform"),
        source: "Platform definition",
        package: "",
        state: "published",
        version: "1",
        updated: "",
        canOpen: false,
        access: "Read-only definition",
        objectCount: members.length,
        memberSummary: members.slice(0, 5).map((m) => t(m.title)).join(", "),
        relatedObjects: members,
      });
    }
  }
  return out;
}
