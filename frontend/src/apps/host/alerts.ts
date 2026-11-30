import type { Api } from "../../host";
import { t } from "../../i18n";
import { listPage } from "../../pages/ListEntry";

export default listPage<Api.HostOverview, Api.OperationalAlert>({
  title: "Host alerts",
  about: "Open operational alerts across every workspace on this host: a slow lane, a failed backup, low disk. They close by themselves when the cause recovers.",
  read: "/v1/host/overview",
  rows: (answer) => answer.alerts ?? [],
  id: (alert) => `${alert.tenant}:${alert.id}`,
  columns: [
    { key: "title", header: "Alert", text: (alert) => t(alert.title) },
    { key: "tenant", header: "Tenant", width: 140, kind: "code", text: (alert) => alert.tenant },
    { key: "severity", header: "Severity", width: 120, text: (alert) => (alert.severity === "critical" ? t("Critical") : t("Warning")), value: (alert) => alert.severity, dot: (alert) => (alert.severity === "critical" ? "error" : "warning") },
    { key: "message", header: "Message", text: (alert) => alert.message },
    { key: "opened", header: "Opened", width: 150, kind: "time", text: (alert) => alert.openedAt },
  ],
  groups: [{ key: "tenant", label: "Tenant", of: (alert) => alert.tenant }],
});
