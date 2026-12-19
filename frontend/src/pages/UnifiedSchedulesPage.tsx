import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { useState } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import { useGutter } from "./frame";
import { listPage } from "./ListEntry";
import { recordList } from "./RecordList";

const ScheduleMonitorList = listPage<Api.PipelineSchedule[], Api.PipelineSchedule>({
  title: "Schedules",
  about: "Schedules that run pipeline builds, with when each runs next and the build it last started.",
  read: "/v1/schedules",
  rows: (answer) => answer,
  id: (schedule) => schedule.id,
  link: (schedule, recordHref) => recordHref("build.schedule", schedule.id),
  columns: [
    { key: "title", header: "Schedule", text: (schedule) => schedule.title || schedule.name },
    { key: "state", header: "State", width: 120, text: (schedule) => (schedule.enabled ? t("Enabled") : t("Disabled")), value: (schedule) => schedule.enabled, dot: (schedule) => (schedule.enabled ? "success" : "neutral") },
    { key: "every", header: "Every", width: 110, kind: "code", text: (schedule) => schedule.every },
    { key: "pipeline", header: "Pipeline", kind: "code", text: (schedule) => schedule.pipeline },
    { key: "next", header: "Next run", width: 150, kind: "time", text: (schedule) => (schedule.enabled ? schedule.nextDue ?? "" : "") },
    { key: "last", header: "Last run", width: 150, kind: "time", text: (schedule) => schedule.lastRun ?? "" },
  ],
});

const ScheduleDefinitionsList = recordList({
  type: "build.schedule",
  project: true,
  title: "Schedule definitions",
  about: "Author and configure recurring time plans that trigger pipeline builds.",
});

export function UnifiedSchedulesPage() {
  const [tab, setTab] = useState<"monitor" | "definitions">("monitor");
  const gutter = useGutter();
  if (usePath().split("/")[3]) return <ScheduleDefinitionsList />;
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "monitor" | "definitions")}>
          <SegmentedControlItem value="monitor" label={t("Live schedule monitor")} />
          <SegmentedControlItem value="definitions" label={t("Schedule definitions")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "monitor" ? <ScheduleMonitorList /> : <ScheduleDefinitionsList />}
      </StackItem>
    </VStack>
  );
}
