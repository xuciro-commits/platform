import { Button } from "@astryxdesign/core/Button";
import { createElement } from "react";
import type { Api } from "../../host";
import { t } from "../../i18n";
import { canvasPage } from "../../pages/CanvasEntry";

const kinds: Record<string, string> = {
  connection: "Connection",
  source: "Data source",
  dataset: "Dataset",
  pipeline: "Pipeline",
  writeback: "Writeback",
  object: "Object type",
};
const statuses: Record<string, { label: string; tone: "success" | "warning" | "error" | "neutral" }> = {
  current: { label: "Current", tone: "success" },
  "never-run": { label: "Never run", tone: "neutral" },
  stale: { label: "Stale", tone: "warning" },
  failed: { label: "Failed", tone: "error" },
};

export default canvasPage<Api.Lineage>({
  title: "Lineage",
  about: "Lineage shows how data flows from connections and sources through datasets and pipelines into objects.",
  read: "/v1/lineage",
  emptyActions: createElement(Button, { label: t("Open connections"), variant: "primary", href: "/data/connections" }),
  graph: (answer, recordHref) => ({
    nodes: answer.nodes.filter((node) => node.kind !== "object" || answer.edges.some((edge) => edge.to === node.id || edge.from === node.id)).map((node) => ({
      id: node.id,
      title: node.title || node.name,
      kind: t(kinds[node.kind] ?? node.kind),
      status: { label: t(statuses[node.status]?.label ?? node.status), tone: statuses[node.status]?.tone ?? "neutral" },
      href: node.record && node.canOpen ? recordHref(`build.${node.kind}`, node.record) : undefined,
    })),
    edges: answer.edges.map((edge) => ({ id: edge.id, from: edge.from, to: edge.to, stale: edge.stale })),
  }),
});
