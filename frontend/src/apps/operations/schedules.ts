import type { Api } from "../../host";
import { t } from "../../i18n";
import { listPage } from "../../pages/ListEntry";

export default listPage<Api.PipelineSchedule[], Api.PipelineSchedule>({
  title: "Schedules",
  about: "Schedules that run pipeline builds, with when each runs next and the build it last started. Change a schedule on its record.",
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
    { key: "build", header: "Last build", width: 160, kind: "code", hiddenByDefault: true, text: (schedule) => schedule.lastBuild ?? "" },
  ],
});
