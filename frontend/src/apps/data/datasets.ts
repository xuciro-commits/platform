import { createElement } from "react";
import { DatasetRows } from "../../pages/DataRows";
import { recordList } from "../../pages/RecordList";

export default recordList({
  type: "build.dataset",
  project: true,
  title: "Datasets",
  about: "A dataset holds rows as they came from a source or a pipeline, one version per load.",
  panels: [{ value: "rows", label: "Rows", render: ({ id }) => createElement(DatasetRows, { id }) }],
});
