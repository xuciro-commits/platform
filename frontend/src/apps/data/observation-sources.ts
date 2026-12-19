import { createElement } from "react";
import { ObservationTelemetryPanel } from "../../pages/ObservationTelemetryPanel";
import { recordList } from "../../pages/RecordList";

export default recordList({
  type: "build.observation",
  project: true,
  title: "Observation sources",
  about: "An observation source reads summaries of external time series and applies the declared decisions.",
  panels: [
    {
      value: "telemetry",
      label: "Live telemetry",
      render: ({ id, values }) => createElement(ObservationTelemetryPanel, { id, values }),
    },
  ],
});
