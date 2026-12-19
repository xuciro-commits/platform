import { createElement } from "react";
import { ontologyCatalog } from "../../pages/OntologyCatalog";
import { RelationMigrationPanel } from "../../pages/StudioUnifiedPages";

export default ontologyCatalog({
  kind: "link-type",
  title: "Link types",
  about: "A link type is a relationship between two object types.",
  author: {
    type: "build.linktype",
    project: true,
    title: "Link types",
    about: "A link type is a relationship between two object types.",
    panels: [
      {
        value: "migration",
        label: "Migration preview",
        render: ({ id, values }) => createElement(RelationMigrationPanel, { id, values }),
      },
    ],
  },
});
