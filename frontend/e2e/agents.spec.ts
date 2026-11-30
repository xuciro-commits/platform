import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { type Page, expect, test } from "@playwright/test";
import { signIn, submit } from "./support";

type Call = { id: string; type: "function"; function: { name: string; arguments: string } };
type Message = { role: string; content: string; tool_calls?: Call[]; tool_call_id?: string };
type Deal = { id: string; title: string; link: string; amount: { amount: number; currency?: string } };
type Result = { records?: Omit<Deal, "link">[]; links?: Record<string, string> };

const today = new Date().toISOString().slice(0, 10);
const monthStart = `${today.slice(0, 8)}01`;
const title = `助手验收大单 ${Date.now().toString(36)}`;
let model: Server;
let base = "";

function deals(messages: Message[]): Deal[] {
  return messages.filter((message) => message.role === "tool").flatMap((message) => {
    const result = JSON.parse(message.content) as Result;
    return (result.records ?? []).map((record) => ({ ...record, link: result.links?.[record.id] ?? "" }));
  });
}

function call(name: string, args: unknown): Message {
  return { role: "assistant", content: "", tool_calls: [{ id: `call-${name}-${Date.now()}`, type: "function", function: { name, arguments: JSON.stringify(args) } }] };
}

type Request = { messages: Message[]; tools: { function: { name: string; description: string } }[] };

function problems({ messages, tools }: Request): string[] {
  const names = tools.map((tool) => tool.function.name);
  const queried = messages.some((message) => message.tool_calls?.some((call) => call.function.name.startsWith("query_")));
  const prompt = messages[0]?.content ?? "";
  return [
    !prompt.includes(`Today is ${today}.`) && "the prompt does not say today's date",
    !prompt.includes("/crm/dashboard") && "the prompt does not name the member's page",
    !tools.find((tool) => tool.function.name === "query_crm_deal")?.function.description.includes("amount in hundredths") && "the deal query does not state the money unit",
    !queried && names.some((name) => !name.startsWith("query_")) && "action tools were offered before any query",
    queried && !names.includes("crm_deal_edit") && "the deal edit tool was not offered after querying deals",
  ].filter((problem): problem is string => Boolean(problem));
}

function script(messages: Message[]): Message {
  const last = messages[messages.length - 1];
  const question = [...messages].reverse().find((message) => message.role === "user")?.content ?? "";
  const change = question.match(/改成 (\d+)/);
  if (change && last.role === "user") {
    const deal = deals(messages).at(-1)!;
    return call("crm_deal_edit", { target: deal.id, payload: { amount: { amount: Number(change[1]) * 100, currency: deal.amount.currency } } });
  }
  if (change) {
    const result = JSON.parse(last.content) as { status?: string; error?: string };
    return { role: "assistant", content: result.status === "accepted" ? "已改好。" : `没有改成：${result.error ?? result.status}` };
  }
  if (last.role === "user") return call("query_crm_deal", { domain: [["state", "=", "won"], ["closedate", ">=", monthStart]], sort: ["-amount"], limit: 1 });
  const deal = deals(messages).at(-1);
  return { role: "assistant", content: deal ? `本月赢单金额最多的是 [${deal.title}](${deal.link})。` : "本月还没有赢单。" };
}

test.beforeAll(async () => {
  model = createServer((request, response) => {
    let body = "";
    request.on("data", (chunk) => (body += chunk));
    request.on("end", () => {
      const request = JSON.parse(body) as Request;
      const wrong = problems(request);
      const message = wrong.length ? { role: "assistant", content: `Request problems: ${wrong.join("; ")}` } : script(request.messages);
      response.writeHead(200, { "Content-Type": "application/json" });
      response.end(JSON.stringify({
        model: "assistant",
        choices: [{ finish_reason: message.tool_calls ? "tool_calls" : "stop", message }],
        usage: { prompt_tokens: 120, completion_tokens: 24 },
      }));
    });
  });
  await new Promise<void>((resolve) => model.listen(Number(process.env.PLATFORM_TRUNK_MODEL_PORT), "127.0.0.1", resolve));
  base = `http://127.0.0.1:${(model.address() as AddressInfo).port}/v1`;
});

test.afterAll(() => new Promise<void>((resolve) => model.close(() => resolve())));

async function ask(page: Page, text: string) {
  const assistant = page.getByRole("dialog", { name: "Assistant" });
  await assistant.getByRole("textbox").fill(text);
  await assistant.getByRole("textbox").press("Enter");
  return assistant;
}

test("assistant: a member asks who won the most this month, gets a record link, and a change runs only after confirming", async ({ page }) => {
  await signIn(page, "admin-1 · crm");
  const id = `e2e-assistant-${Date.now().toString(36)}`;
  await submit(page, "crm.deal.create", "crm.deal", id, { title, account: "demo-account-1", amount: { amount: 99_000_000, currency: "USD" }, expectedclose: today, nextstep: "Kick-off", nextstepdue: today });
  await submit(page, "crm.deal.win", "crm.deal", id, { closedate: today });
  await submit(page, "platform.member.grant", "platform.member", "admin-1", { app: "ai", role: "admin" });
  await submit(page, "ai.provider.add", "ai.provider", "script", { kind: "local", baseUrl: base, wire: "openai" });
  await submit(page, "ai.model.enable", "ai.model", "script/assistant", { access: "everyone" });
  await submit(page, "platform.setting.set", "platform.setting", "ai/app-model", { value: "script/assistant" });

  await page.goto("/crm/dashboard");
  await page.getByRole("button", { name: "Assistant", exact: true }).first().click();
  const assistant = await ask(page, "本月赢单金额最多的是谁");
  const link = assistant.getByRole("link", { name: title });
  await expect(link).toBeVisible();
  await expect(link).toHaveAttribute("href", new RegExp(`/crm/crm\\.deal/${id}$`));

  await ask(page, "把它的金额改成 120000");
  await expect(assistant.getByText("This change runs only after you confirm it.")).toBeVisible();
  await expect(assistant.getByRole("term").filter({ hasText: "Amount" })).toBeVisible();
  await assistant.getByRole("button", { name: "Confirm", exact: true }).click();
  await expect(assistant.getByText("已改好。")).toBeVisible();

  await link.click();
  await expect(page.getByRole("heading", { level: 1, name: title })).toBeVisible();
  await expect(page.getByRole("group", { name: "Amount", exact: true })).toContainText("120,000");
  await page.getByRole("link", { name: "Activity", exact: true }).click();
  await page.getByRole("button", { name: "Provenance" }).click();
  await expect(page.getByText(/Assistant · assistant/)).toBeVisible();
  await expect(page.getByText("crm_deal_edit", { exact: true })).toBeVisible();
  await expect(page.getByText("script/assistant", { exact: true })).toBeVisible();
});

async function rpc(page: Page, headers: Record<string, string>, method: string, params: Record<string, unknown>) {
  const response = await page.request.post("/mcp", { headers, data: { jsonrpc: "2.0", id: Date.now(), method, params } });
  expect(response.ok()).toBeTruthy();
  return { body: await response.json() as { result: Record<string, unknown> }, session: response.headers()["mcp-session-id"] };
}

test("builder agent: an MCP client with a builder's token builds a type and submits it; a person approves the publish and the type takes records", async ({ page }) => {
  await signIn(page);
  const suffix = Date.now().toString(36);
  const draft = `SERVICE-${suffix}`;
  const name = `ticket${suffix}`;
  await submit(page, "platform.token.issue", "platform.token", `mcp-${suffix}`, { label: "MCP builder" });
  const own = await page.evaluate(() => JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string });
  const minted = await page.request.get(`/v1/tokens/mcp-${suffix}/secret`, { headers: { authorization: `Bearer ${own.token}`, "platform-tenant": own.tenant } });
  const { secret } = await minted.json() as { secret: string };
  expect(secret).toMatch(/^pat_/);
  const headers = { authorization: `Bearer ${secret}`, "platform-tenant": own.tenant, "content-type": "application/json" };
  const opened = await rpc(page, headers, "initialize", { protocolVersion: "2025-06-18", clientInfo: { name: "builder-agent", version: "1" } });
  const withSession = { ...headers, "Mcp-Session-Id": opened.session };
  const call = async (tool: string, args: Record<string, unknown>) => (await rpc(page, withSession, "tools/call", { name: tool, arguments: args })).body.result.structuredContent as Record<string, unknown>;

  const listed = (await rpc(page, withSession, "tools/list", {})).body.result.tools as { name: string; "x-platform-risk"?: string }[];
  expect(listed.find((tool) => tool.name === "build_object_create")?.["x-platform-risk"]).toBe("direct");
  expect(listed.find((tool) => tool.name === "build_object_edit")?.["x-platform-risk"]).toBe("direct");
  expect(listed.find((tool) => tool.name === "build_object_publish")?.["x-platform-risk"]).toBe("ask");

  const title = { name: "title", title: "Title", type: "text", required: true, search: true };
  expect((await call("build_object_create", { target: draft, payload: { project: "sales", name, title: "服务工单", plural: "服务工单", display: "title", fields: [title] } })).status).toBe("accepted");
  expect((await call("build_object_edit", { target: draft, payload: { fields: [title, { name: "customer", title: "Customer", type: "text" }, { name: "due", title: "Due", type: "date" }] } })).status).toBe("accepted");
  const asked = await call("build_object_publish", { target: draft });
  expect(asked.status).toBe("pending_approval");

  await page.goto(`/ontology/object-types/${draft}`);
  await expect(page.getByRole("heading", { level: 1, name: "服务工单" })).toBeVisible();
  await expect(page.getByText("Draft", { exact: true })).toBeVisible();

  const question = new URL(String(asked.link));
  await page.goto(question.pathname + question.search);
  await expect(page.getByText("Publishing changes what the whole workspace runs; a person approves it.", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Approve", exact: true }).click();
  await expect(page.getByText("Question approved.", { exact: true }).first()).toBeVisible();

  await page.goto(`/ontology/object-types/${draft}`);
  await expect(page.getByText("Published", { exact: true })).toBeVisible();
  await page.getByRole("link", { name: "Open records" }).click();
  await page.getByRole("button", { name: "New" }).click();
  const form = page.getByRole("dialog");
  await form.getByRole("textbox", { name: "Title" }).fill("空调不制冷");
  await form.getByRole("button", { name: "Create" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "空调不制冷" })).toBeVisible();
});
