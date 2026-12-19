import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { useState } from "react";
import type { Api, LogPolicyItem } from "../host";
import { t } from "../i18n";
import { useGutter } from "./frame";
import { listPage } from "./ListEntry";
import { recordList } from "./RecordList";
import type { Dot } from "./Transitions";

const levels = ["debug", "info", "warn", "error"];
const sources = ["request", "submit", "run", "worker", "data", "app"];
const dots: Record<string, Dot> = { debug: "neutral", info: "accent", warn: "warning", error: "error" };
const read = "/v1/monitoring/logs?limit=50";
const formatLogMessage = (message: string) => {
  const statusMatch = /^Request completed with status (\d+)$/.exec(message);
  if (statusMatch) return `${t("Request completed with status")} ${statusMatch[1]}`;
  return t(message);
};

const OperationalLogsList = listPage<Api.ObservationPage, Api.Observation>({
  title: "Logs",
  about: "A log entry is one thing the platform observed: a request, a submission, a run or a worker step.",
  read,
  rows: (answer) => answer.entries,
  more: (answer) => (answer.hasMore && answer.nextCursor ? `${read}&cursor=${encodeURIComponent(answer.nextCursor)}` : undefined),
  id: (entry) => entry.id,
  columns: [
    { key: "message", header: "Message", text: (entry) => formatLogMessage(entry.message) },
    { key: "level", header: "Level", width: 110, kind: "enum", choices: levels, text: (entry) => t(entry.level), value: (entry) => entry.level, dot: (entry) => dots[entry.level] },
    { key: "source", header: "Source", width: 110, kind: "enum", choices: sources, text: (entry) => t(entry.source), value: (entry) => entry.source },
    { key: "at", header: "When", width: 140, kind: "time", text: (entry) => entry.at },
    { key: "member", header: "Member", width: 140, kind: "member", text: (entry) => entry.member ?? "" },
    { key: "route", header: "Route", width: 220, kind: "code", text: (entry) => entry.route ?? "" },
  ],
  groups: [
    { key: "level", label: "Level", of: (entry) => t(entry.level), order: levels.map((level) => t(level)) },
    { key: "source", label: "Source", of: (entry) => t(entry.source) },
  ],
});

const RetentionPoliciesList = listPage<LogPolicyItem[], LogPolicyItem>({
  title: "Log retention policies",
  about: "Effective minimum log level and retention horizon (in days) enforced per application owner.",
  read: "/v1/monitoring/log-policies",
  rows: (answer) => answer,
  id: (item) => item.app,
  columns: [
    { key: "app", header: "App", text: (item) => t(item.app) },
    { key: "level", header: "Minimum level", width: 140, text: (item) => t(item.level), dot: (item) => dots[item.level] ?? "neutral" },
    { key: "days", header: "Retention days", width: 160, kind: "number", text: (item) => String(item.retentionDays), value: (item) => item.retentionDays },
  ],
});

const SavedMonitoringViewsList = recordList({
  type: "monitoring.view",
  title: "Saved monitoring views",
  about: "Saved filter presets for runs, logs and traces across your operational dashboards.",
});

export function LogsAndPoliciesPage() {
  const [tab, setTab] = useState<"logs" | "policies" | "views">("logs");
  const gutter = useGutter();
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "logs" | "policies" | "views")}>
          <SegmentedControlItem value="logs" label={t("Operational logs")} />
          <SegmentedControlItem value="policies" label={t("Retention policies")} />
          <SegmentedControlItem value="views" label={t("Saved views")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "logs" ? <OperationalLogsList /> : tab === "policies" ? <RetentionPoliciesList /> : <SavedMonitoringViewsList />}
      </StackItem>
    </VStack>
  );
}
