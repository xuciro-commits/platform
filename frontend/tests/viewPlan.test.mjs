import { deepStrictEqual as same, equal, doesNotMatch, match } from "node:assert/strict";
import { test } from "node:test";
import { compileView, composeRequest, firstBlock, kinds, maxBlocks, planState, recordBlock, restorePlan, slots } from "../src/host/viewPlan.ts";

const fields = [
  { name: "subject", title: "Subject", type: "text", example: "NeverSend" },
  { name: "stage", title: "Stage", type: "choice", choices: ["NeverSend"] },
  { name: "owner", title: "Owner", type: "member" },
  { name: "customer", title: "Customer", type: "reference", ref: "test.customer" },
  { name: "due", title: "Due", type: "datetime" },
  { name: "cost", title: "Cost", type: "money" },
];
const plan = [["board", "stage", "owner", "customer", "cost", "due"], ["records", "owner", "due"]];
const blocks = plan.map(([kind, ...fields]) => ({ kind, fields }));
const effective = { model: "fixture", options: { maxTokens: 1024 }, capabilities: { tools: true } };
const selection = { resolvedDefault: "fixture", options: { maxTokens: 720 }, models: [{ effective }] };
const tool = composeRequest(selection, "test.case", fields, "", plan, { display: "subject", lifecycle: "stage" });
const plain = composeRequest({ resolvedDefault: "fixture" }, "test.case", fields, "  Show my work  ", plan);
const compile = (content, body = plain) => compileView({ content }, body, fields);
const call = { id: "1", name: "compose_view", arguments: { blocks } };

test("use the generation binding and its smallest declared ceiling", () => {
  equal(tool.model, "@generation");
  equal(tool.maxTokens, 720);
  equal(plain.maxTokens, 1536);
  equal(plain.tools, undefined);
  const smaller = { ...effective, capabilities: { tools: false, outputTokens: 480 } };
  const capped = composeRequest({ ...selection, models: [{ effective: smaller }] }, "test.case", fields, "");
  equal(capped.maxTokens, 480);
  equal(capped.tools, undefined);
  equal(JSON.parse(plain.messages[1].content).request, "Show my work");
});

test("describe real field roles and only components with bindable slots", () => {
  const context = JSON.parse(tool.messages[1].content);
  same(context.current, blocks);
  same(context.fields[0], ["subject", "text", "Subject", "display"]);
  same(context.fields[1], ["stage", "choice", "Stage", "dimension", "lifecycle"]);
  match(context.fields[4].join(), /time/);
  same(tool.tools[0].properties.blocks.items.properties.kind.enum, kinds);
  for (const kind of kinds) {
    const block = firstBlock(kind, fields);
    equal(block.length, slots(kind).length + 1);
    const compiled = compile(JSON.stringify({ blocks: [block] }));
    same(compiled[0], block);
    equal(compiled.length, recordBlock(kind) ? 1 : 2);
    okRecordTarget(compiled);
  }
  const one = composeRequest(selection, "test.case", fields.slice(0, 1), "");
  same(one.tools[0].properties.blocks.items.properties.kind.enum, ["cards", "coverage", "records"]);
  doesNotMatch(one.messages[0].content, /board |timeline |matrix /);
});

test("never send gated metadata, sample values or stale bindings", () => {
  const restricted = [{ personal: "id" }, { read: ["team"] }, { aiInput: false }, { markings: {} }]
    .map((rule, i) => ({ ...rule, name: "hidden" + i, type: "text", title: "NeverSend" }));
  const source = [...fields, ...restricted];
  const body = composeRequest(selection, "test.case", source, "", [["records", "hidden0"]]);
  doesNotMatch(JSON.stringify(body), /NeverSend|hidden/);
  for (const f of restricted) {
    const content = JSON.stringify({ blocks: [plan[0], ["records", f.name]] });
    equal(compileView({ content }, body, source), "unsupported");
  }
});

test("tool, text and original saved layouts converge on the same plan", () => {
  same(compileView({ content: "", toolCalls: [call] }, tool, fields), plan);
  same(compileView({ toolCalls: [{ ...call, arguments: JSON.stringify({ blocks }) }] }, tool, fields), plan);
  same(compile(JSON.stringify({ title: "Suggested", blocks: plan }), tool), plan);
  same(compile("Proposed:\n```json\n" + JSON.stringify({ blocks }) + "\n```"), plan);
  same(compile(JSON.stringify(plan)), plan);
  const repaired = compile('{"blocks":[{"type":"bars","field":"stage"}]}');
  same(repaired[0], ["bars", "stage"]);
  okRecordTarget(repaired);
  const original = [["board", "stage", "owner"], ["records", "owner"]];
  const saved = planState(original, fields);
  same(restorePlan(saved, fields), original);
  equal(restorePlan(saved, fields.filter(f => f.name !== "owner")), undefined);
  equal(restorePlan(saved, fields.map(f => f.name === "owner" ? { ...f, type: "text" } : f)), undefined);
});

function okRecordTarget(compiled) {
  equal(compiled.some(([kind]) => recordBlock(kind)), true);
  for (const [, ...keys] of compiled) equal(keys.every(key => fields.some(f => f.name === key)), true);
}

test("a valid layout of filters gets one native record target without exceeding the budget", () => {
  const filters = fields.flatMap(f => f.type === "choice" ? [["bars", f.name], ["coverage", f.name]] : [["coverage", f.name]]);
  filters.push(["matrix", "stage", "owner"]);
  equal(filters.length, maxBlocks);
  const compiled = compile(JSON.stringify({ blocks: filters }));
  same(compiled.slice(0, -1), filters.slice(0, -1));
  equal(compiled.length, maxBlocks);
  equal(compiled.at(-1)[0], "records");
  same(restorePlan(planState(filters, fields), fields), filters);
});

test("distinguish empty, cut off and malformed output without inventing a fallback", () => {
  equal(compile(" "), "empty");
  equal(compileView({ content: "", usage: { output: 720 } }, tool, fields), "incomplete");
  equal(compile('{"blocks":[["bars","stage"]]'), "incomplete");
  equal(compile("not JSON"), "invalid");
  equal(compile('{"blocks":[]}'), "invalid");
  equal(compile(JSON.stringify({ blocks: plan, action: "save" })), "invalid");
  equal(compile(JSON.stringify({ blocks: [{ ...blocks[0], url: "external" }] })), "invalid");
  equal(compile(JSON.stringify(Array(maxBlocks + 1).fill(plan[0]))), "invalid");
  for (const invalid of [["matrix", "owner", "owner"], ["bars", "due"], ["timeline", "stage"], ["unknown", "owner"], ["records", "missing"], plan[0]]) {
    equal(compile(JSON.stringify({ blocks: [plan[0], invalid] })), "unsupported");
  }
});

test("reject unsolicited, foreign, or multiple calls even with a valid text answer", () => {
  const content = JSON.stringify({ blocks: plan });
  equal(compileView({ content, toolCalls: [call] }, plain, fields), "invalid");
  equal(compileView({ content, toolCalls: [{ ...call, name: "update" }] }, tool, fields), "invalid");
  equal(compileView({ content, toolCalls: [call, call] }, tool, fields), "invalid");
});
