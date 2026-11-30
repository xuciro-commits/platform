import type { Api } from "../../host";
import { listPage } from "../../pages/ListEntry";

const bytes = (value: number) => (value >= 2 ** 30 ? `${+(value / 2 ** 30).toFixed(1)} GiB` : `${+(value / 2 ** 20).toFixed(1)} MiB`);
const limits = (pair?: { soft?: number; hard?: number }, shown: (value: number) => string = String) =>
  (pair ? [pair.soft, pair.hard].map((value) => (value ? shown(value) : "—")).join(" / ") : "");

export default listPage<Api.QuotaPlan[], Api.QuotaPlan>({
  title: "Plans",
  about: "A plan sets each workspace's soft and hard limits. Crossing a soft limit asks the administrator; a hard limit refuses new writes. Assign a plan from Tenants.",
  read: "/v1/host/plans",
  rows: (answer) => answer,
  id: (plan) => plan.id,
  columns: [
    { key: "title", header: "Plan", text: (plan) => plan.title },
    { key: "id", header: "ID", width: 120, kind: "code", text: (plan) => plan.id },
    { key: "records", header: "Records", width: 150, kind: "code", text: (plan) => limits(plan.quota.records) },
    { key: "storage", header: "Storage", width: 170, kind: "code", text: (plan) => limits(plan.quota.storageBytes, bytes) },
    { key: "writes", header: "Writes a day", width: 150, kind: "code", text: (plan) => limits(plan.quota.dailyWrites) },
    { key: "ai", header: "AI tokens", width: 170, kind: "code", text: (plan) => limits(plan.quota.aiTokens) },
    { key: "description", header: "Description", hiddenByDefault: true, text: (plan) => plan.description ?? "" },
  ],
});
