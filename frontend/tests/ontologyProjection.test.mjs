import { deepStrictEqual as same, equal, ok } from "node:assert/strict";
import { test } from "node:test";
import {
  deriveInterfaces,
  deriveObjectTypeGroups,
  deriveRelationships,
  deriveSharedProperties,
  deriveValueTypes,
  enrichExplicitRow,
} from "../src/pages/ontologyProjection.ts";

const sampleObjects = [
  {
    ref: { app: "sales", kind: "object", name: "sales.order" },
    source: "tenant",
    managedBy: "sales",
    state: "published",
    entity: {
      type: "sales.order",
      title: "Sales order",
      lifecycle: { field: "state", initial: "draft", states: [{ name: "draft", title: "Draft" }, { name: "confirmed", title: "Confirmed" }] },
      fields: [
        { name: "code", title: "Code", type: "text" },
        { name: "title", title: "Title", type: "text" },
        { name: "state", title: "State", type: "choice", choices: ["draft", "confirmed"], choiceTitles: ["Draft", "Confirmed"] },
        { name: "currency", title: "Currency", type: "choice", choices: ["CNY", "USD"] },
        { name: "amount", title: "Amount", type: "money" },
        { name: "owner", title: "Owner", type: "member" },
        { name: "duedate", title: "Due date", type: "date" },
        { name: "remarks", title: "Remarks", type: "longtext" },
        { name: "customer", title: "Customer", type: "reference", ref: "sales.customer" },
      ],
    },
  },
  {
    ref: { app: "purchase", kind: "object", name: "purchase.order" },
    source: "tenant",
    managedBy: "purchase",
    state: "published",
    entity: {
      type: "purchase.order",
      title: "Purchase order",
      lifecycle: { field: "state", initial: "draft", states: [{ name: "draft", title: "Draft" }, { name: "confirmed", title: "Confirmed" }] },
      fields: [
        { name: "code", title: "Code", type: "text" },
        { name: "title", title: "Title", type: "text" },
        { name: "state", title: "State", type: "choice", choices: ["draft", "confirmed"], choiceTitles: ["Draft", "Confirmed"] },
        { name: "currency", title: "Currency", type: "choice", choices: ["CNY", "USD"] },
        { name: "amount", title: "Amount", type: "money" },
        { name: "weight", title: "Net weight", type: "quantity", dimension: "mass", unitRef: "uom.kg" },
        { name: "remarks", title: "Remarks", type: "longtext" },
      ],
    },
  },
  {
    ref: { app: "platform", kind: "object", name: "agent.run" },
    source: "code",
    managedBy: "platform",
    state: "published",
    entity: {
      type: "agent.run",
      title: "Agent run",
      fields: [
        { name: "title", title: "Title", type: "text" },
        { name: "description", title: "Description", type: "longtext" },
      ],
    },
  },
];

const sampleApps = [
  {
    app: "sales",
    name: "sales",
    title: "Sales",
    package: "sales",
    menu: [
      {
        id: "orders",
        title: "Orders",
        entries: [{ name: "orders", title: "Sales orders", kind: "page", object: "sales.order" }],
      },
    ],
  },
];

test("projects structural interfaces, shared properties, value types and object-type groups with scope isolation", () => {
  const interfaces = deriveInterfaces([], sampleObjects, "business");
  ok(interfaces.some((r) => r.ref.name === "build.stateful" && r.objectCount === 2));
  ok(interfaces.some((r) => r.ref.name === "build.monetary" && r.objectCount === 2));
  ok(interfaces.every((r) => !r.relatedObjects?.some((m) => m.type === "agent.run")));

  const props = deriveSharedProperties([], sampleObjects, "business");
  const codeProp = props.find((r) => r.ref.name === "code");
  ok(codeProp);
  equal(codeProp.objectCount, 2);
  equal(codeProp.dataType, "text");
  same(codeProp.promoteInitial?.type, "text");

  const values = deriveValueTypes([], sampleObjects, "business");
  ok(values.some((r) => r.baseType === "choice" && r.objectCount === 2));
  ok(values.some((r) => r.baseType === "quantity" && r.ref.name === "quantity.mass"));
  ok(values.some((r) => r.baseType === "money" && r.objectCount === 2));

  const bizGroups = deriveObjectTypeGroups([], sampleObjects, sampleApps, "business");
  equal(bizGroups.length, 1);
  equal(bizGroups[0].ref.name, "sales.orders");
  equal(bizGroups[0].objectCount, 1);

  const platformGroups = deriveObjectTypeGroups([], sampleObjects, sampleApps, "platform");
  equal(platformGroups.length, 1);
  equal(platformGroups[0].ref.name, "platform.agent");
});

test("explicit definitions suppress matching projections and enrich implementation counts", () => {
  const explicitRow = {
    id: "explicit:build.coded",
    ref: { app: "build", kind: "interface", name: "build.coded" },
    title: "Coded",
    namespace: "build",
    project: "",
    source: "Workspace definition",
    package: "",
    state: "published",
    version: "1",
    updated: "",
    canOpen: true,
    access: "Editable definition",
    definition: {
      ref: { app: "build", kind: "interface", name: "build.coded" },
      source: "tenant",
      state: "published",
      interface: {
        name: "build.coded",
        title: "Coded",
        description: "Explicit code contract",
        fields: [{ name: "code", title: "Code", type: "text" }],
      },
    },
  };
  const enriched = enrichExplicitRow(explicitRow, sampleObjects);
  equal(enriched.objectCount, 2);
  equal(enriched.fieldSignature, "code: text");

  const derived = deriveInterfaces([enriched], sampleObjects, "business");
  ok(!derived.some((r) => r.ref.name === "build.coded"));

  const objRows = sampleObjects.slice(0, 1).map((d) => ({
    id: d.ref.name,
    ref: d.ref,
    title: d.entity.title,
    namespace: "sales",
    project: "Sales",
    source: "Package definition",
    package: "sales",
    state: "published",
    version: "1",
    updated: "",
    canOpen: true,
    access: "Read-only definition",
    definition: d,
  }));
  const rels = deriveRelationships(objRows);
  equal(rels.length, 1);
  equal(rels[0].sourceObject, "sales.order");
  equal(rels[0].target, "sales.customer");
});
