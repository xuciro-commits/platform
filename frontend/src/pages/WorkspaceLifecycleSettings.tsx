import { Button } from "@astryxdesign/core/Button";
import { useToast } from "@astryxdesign/core/Toast";
import { ArrowDownTrayIcon } from "@heroicons/react/24/outline";
import { useState } from "react";
import { reasonOf, requestBlob, useSession } from "../host";
import { t } from "../i18n";
import { SettingsCard, SettingsRow } from "./SettingsRows";

export function WorkspaceLifecycleSettings() {
  const session = useSession();
  const toast = useToast();
  const [exporting, setExporting] = useState(false);

  const exportWorkspace = async () => {
    if (!session || exporting) return;
    setExporting(true);
    try {
      const archive = await requestBlob("/v1/workspace/export");
      const url = URL.createObjectURL(archive);
      const link = document.createElement("a");
      link.href = url;
      link.download = `${session.tenant}.workspace.gz`;
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setExporting(false);
    }
  };

  return (
    <SettingsCard>
      <SettingsRow
        title={t("Export workspace")}
        description={t("Download the accepted history, the packages it uses and a SHA-256 manifest. Credentials are left out; connections must be authorized again after import.")}
        icon={ArrowDownTrayIcon}
        control={<Button label={t("Export workspace")} variant="secondary" size="sm" isLoading={exporting} onClick={() => void exportWorkspace()} />}
      />
    </SettingsCard>
  );
}
