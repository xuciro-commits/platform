import { createElement } from "react";
import type { Api } from "../../host";
import { t } from "../../i18n";
import { listPage } from "../../pages/ListEntry";
import { WorkspaceAlertRulesDialog } from "../../pages/WorkspaceAlertRulesDialog";

function signalText(alert: Api.MonitoringAlert) {
  if (alert.source !== "incident") return "";
  if (alert.unit === "status") return t("Failed");
  const unit = alert.unit === "percent" ? "%" : alert.unit ? ` ${alert.unit}` : "";
  if (alert.value == null && alert.threshold == null) return "";
  return `${alert.value ?? 0}${unit} / ${alert.threshold ?? 0}${unit}`;
}

function severityLabel(alert: Api.MonitoringAlert) {
  if (alert.severity === "critical") return t("Critical");
  if (alert.severity === "warning") return t("Warning");
  return t("Rule");
}

function sourceLabel(alert: Api.MonitoringAlert) {
  return alert.source === "incident" ? t("Live incident") : t("Automation rule");
}

export default listPage<Api.MonitoringAlert[], Api.MonitoringAlert>({
  title: "Alerts",
  about: "An alert tells the holders of a role when something needs a person: a failed run, a stuck queue, a refused change.",
  read: "/v1/monitoring/alerts",
  rows: (answer) => answer,
  id: (alert) => alert.id,
  secondaryCreate: {
    schema: "monitoring.alertrule.set",
    label: "Alert rules",
    creator: ({ onClose }) => createElement(WorkspaceAlertRulesDialog, { onClose }),
  },
  columns: [
    { key: "title", header: "Alert", text: (alert) => t(alert.title) },
    {
      key: "severity",
      header: "Severity",
      width: 120,
      text: severityLabel,
      value: (alert) => alert.severity ?? "info",
      dot: (alert) => (alert.severity === "critical" ? "error" : alert.severity === "warning" ? "warning" : "neutral"),
    },
    {
      key: "source",
      header: "Source",
      width: 140,
      text: sourceLabel,
      value: (alert) => alert.source ?? "automation",
    },
    { key: "signal", header: "Signal", width: 140, text: signalText },
    { key: "message", header: "Message", text: (alert) => alert.message },
    { key: "role", header: "Role", width: 140, kind: "code", text: (alert) => alert.role },
    { key: "object", header: "Object", width: 160, kind: "code", text: (alert) => alert.object ?? "" },
    { key: "opened", header: "Opened", width: 140, kind: "time", text: (alert) => alert.openedAt ?? "" },
    { key: "repeat", header: "Repeats", width: 96, boolean: true, text: (alert) => (alert.repeat ? t("Yes") : "") },
  ],
  groups: [
    { key: "source", label: "Source", of: sourceLabel },
    { key: "severity", label: "Severity", of: severityLabel },
    { key: "role", label: "Role", of: (alert) => alert.role },
  ],
});
