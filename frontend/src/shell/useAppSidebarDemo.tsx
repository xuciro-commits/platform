import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { Icon } from "@astryxdesign/core/Icon";
import { VStack } from "@astryxdesign/core/Stack";
import { useToast } from "@astryxdesign/core/Toast";
import { ArrowDownTrayIcon, TrashIcon } from "@heroicons/react/24/outline";
import { useState } from "react";
import type { App } from "../apps";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";

export function useAppSidebarDemo(app: App) {
  const catalog = useRead<Api.Action[]>(app.packageId && (app.hasDemo || app.canLoadDemo) ? "/v1/actions" : null);
  const clearDemo = catalog.status === "ready" ? catalog.data.find((action) => action.schema === "platform.package.clear-demo") : undefined;
  const loadDemo = catalog.status === "ready" ? catalog.data.find((action) => action.schema === "platform.package.load-demo") : undefined;
  const [confirmClear, setConfirmClear] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [confirmLoad, setConfirmLoad] = useState(false);
  const [loadingDemo, setLoadingDemo] = useState(false);
  const toast = useToast();

  const runClearDemo = async () => {
    if (!clearDemo || !app.packageId) return;
    setClearing(true);
    try {
      await send(clearDemo, app.packageId, { id: app.packageId });
      reread();
      setConfirmClear(false);
      toast({ body: t("Demo data cleared") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setClearing(false);
    }
  };

  const runLoadDemo = async () => {
    if (!loadDemo || !app.packageId) return;
    setLoadingDemo(true);
    try {
      await send(loadDemo, app.packageId, { id: app.packageId });
      reread();
      setConfirmLoad(false);
      toast({ body: t("Demo data loaded") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setLoadingDemo(false);
    }
  };

  const showLoadDemo = Boolean(app.packageId && app.canLoadDemo && loadDemo);
  const showClearDemo = Boolean(app.packageId && app.hasDemo && clearDemo);
  const footer = showLoadDemo || showClearDemo ? (
    <VStack gap={1} padding={2}>
      <Divider />
      {showLoadDemo && (
        <Button
          label={t("Load demo data")}
          icon={<Icon icon={ArrowDownTrayIcon} size="sm" />}
          variant="ghost"
          size="sm"
          width="100%"
          onClick={() => setConfirmLoad(true)}
        />
      )}
      {showClearDemo && (
        <Button
          label={t("Clear demo data")}
          icon={<Icon icon={TrashIcon} size="sm" />}
          variant="ghost"
          size="sm"
          width="100%"
          onClick={() => setConfirmClear(true)}
        />
      )}
    </VStack>
  ) : undefined;

  const dialogs = (
    <>
      {confirmLoad && (
        <AlertDialog
          isOpen
          onOpenChange={(open) => !open && !loadingDemo && setConfirmLoad(false)}
          title={t("Load demo data for {app}?").replace("{app}", t(app.label))}
          description={t("This loads the sample records shipped with this app. Existing records you created stay untouched.")}
          cancelLabel={t("Cancel")}
          actionLabel={t("Load demo data")}
          isActionLoading={loadingDemo}
          onAction={() => void runLoadDemo()}
        />
      )}
      {confirmClear && (
        <AlertDialog
          isOpen
          onOpenChange={(open) => !open && !clearing && setConfirmClear(false)}
          title={t("Clear demo data for {app}?").replace("{app}", t(app.label))}
          description={t("This archives the sample records installed with this app. Your settings, reference data, and any records you created stay.")}
          cancelLabel={t("Cancel")}
          actionLabel={t("Clear demo data")}
          actionVariant="destructive"
          isActionLoading={clearing}
          onAction={() => void runClearDemo()}
        />
      )}
    </>
  );

  return { footer, dialogs };
}
