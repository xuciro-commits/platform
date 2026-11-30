import type { Api } from "../../host";
import { listPage } from "../../pages/ListEntry";

export default listPage<Api.Limit[], Api.Limit>({
  title: "AI limits",
  about: "A limit caps what one member, agent or app may call: tokens a day and calls a minute, in place of the defaults in the AI settings.",
  read: "/v1/ai-limits",
  rows: (answer) => answer,
  id: (limit) => limit.member,
  columns: [
    { key: "member", header: "Member", kind: "member", text: (limit) => limit.member },
    { key: "daily", header: "Tokens a day", width: 140, kind: "number", text: (limit) => (limit.dailyTokens ? String(limit.dailyTokens) : ""), value: (limit) => limit.dailyTokens ?? 0 },
    { key: "minute", header: "Calls a minute", width: 140, kind: "number", text: (limit) => (limit.perMinute ? String(limit.perMinute) : ""), value: (limit) => limit.perMinute ?? 0 },
  ],
  createLabel: "Set limit",
  actions: {
    create: "ai.limit.set",
    target: { name: "member", label: "Member", type: "member", required: true, description: "The member, agent or app the limit applies to" },
    row: (limit) => [
      { schema: "ai.limit.set", label: "Change", initial: { dailyTokens: limit.dailyTokens, perMinute: limit.perMinute } },
      { schema: "ai.limit.remove" },
    ],
  },
});
