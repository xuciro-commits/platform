import type { Api } from "../../host";
import { listPage } from "../../pages/ListEntry";

export default listPage<Api.AIUsage, Api.Total>({
  title: "AI usage",
  about: "Model calls by day, member and model: how many, how many failed, the tokens they used and what they cost.",
  read: "/v1/ai-usage",
  rows: (answer) => answer.totals,
  id: (total) => `${total.day}/${total.member}/${total.model}`,
  columns: [
    { key: "day", header: "Day", width: 120, kind: "date", text: (total) => total.day },
    { key: "member", header: "Member", width: 160, kind: "member", text: (total) => total.member },
    { key: "model", header: "Model", kind: "code", text: (total) => total.model },
    { key: "calls", header: "Calls", width: 90, kind: "number", text: (total) => String(total.calls), value: (total) => total.calls },
    { key: "failed", header: "Failed", width: 90, kind: "number", text: (total) => String(total.failed), value: (total) => total.failed },
    { key: "input", header: "Input tokens", width: 120, kind: "number", text: (total) => String(total.input), value: (total) => total.input },
    { key: "output", header: "Output tokens", width: 120, kind: "number", text: (total) => String(total.output), value: (total) => total.output },
    { key: "cost", header: "Cost", width: 100, kind: "number", text: (total) => total.cost.toFixed(4), value: (total) => total.cost },
  ],
  groups: [
    { key: "member", label: "Member", of: (total) => total.member },
    { key: "model", label: "Model", of: (total) => total.model },
  ],
  export: "ai-usage",
});
