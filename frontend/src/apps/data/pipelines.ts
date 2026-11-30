import { createElement } from "react";
import { PipelinePreview } from "../../pages/DataRows";
import { recordList } from "../../pages/RecordList";

export default recordList({
  type: "build.pipeline",
  project: true,
  title: "Pipelines",
  about: "A pipeline is a set of declared steps from a dataset to a dataset or an object type.",
  panels: [{ value: "trial", label: "Preview", render: ({ record }) => createElement(PipelinePreview, { record }) }],
});
