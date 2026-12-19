import { Button } from "@astryxdesign/core/Button";
import { useMemo } from "react";
import { t } from "../i18n";
import { usePath } from "../router";
import { ontologyCatalog } from "./OntologyCatalog";
import { Records } from "./RecordList";

type Declared = { title: string; about: string };
export function objectBrowser(declared: Declared) {
  const TypeIndex = ontologyCatalog({ ...declared, kind: "object", instances: true });
  return function ObjectBrowserEntry() {
    const [, app, entry, type, id] = usePath().split("/");
    const base = `/${app}/${entry}`;
    const decodedType = decodeURIComponent(type ?? "");
    const records = useMemo(
      () => ({
        type: decodedType,
        about: "No records of this object type have been created in this workspace yet.",
      }),
      [decodedType],
    );
    if (!type) return <TypeIndex />;
    return (
      <Records
        key={type}
        declared={records}
        listPath={`${base}/${type}`}
        id={id}
        back={{ href: base, label: declared.title }}
        primaryExtra={
          <Button
            label={t("Object schema")}
            variant="secondary"
            href={`/ontology/object-types/${encodeURIComponent(decodedType)}`}
          />
        }
      />
    );
  };
}
