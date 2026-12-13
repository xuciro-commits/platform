import { Button } from "@astryxdesign/core/Button";
import { Icon } from "@astryxdesign/core/Icon";
import { SparklesIcon } from "@heroicons/react/24/outline";
import { lazy, Suspense, useState } from "react";
import { type Api, compositionFor } from "../host";
import { t } from "../i18n";

const ContentComposer = lazy(() => import("./ContentComposer"));

export function DraftButton({ entity, entities, actions, listPath, id }: {
  entity: Api.EntityInfo; entities: Api.EntityInfo[]; actions: Api.Action[]; listPath: string; id?: string;
}) {
  const [open, setOpen] = useState(false);
  const schema = compositionFor(entity, entities);
  if (!schema) return null;
  return (
    <>
      <Button label={id ? t("Revise with AI") : t("Draft with AI")} variant="secondary"
        icon={<Icon icon={SparklesIcon} size="sm" />} onClick={() => setOpen(true)} />
      {open && <Suspense fallback={null}>
        <ContentComposer schema={schema} actions={actions} listPath={listPath} id={id} close={() => setOpen(false)} />
      </Suspense>}
    </>
  );
}
