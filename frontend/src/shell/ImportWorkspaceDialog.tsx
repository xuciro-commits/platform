import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FileInput } from "@astryxdesign/core/FileInput";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { useState } from "react";
import { importWorkspace, reasonOf, startSession, useSession } from "../host";
import { t } from "../i18n";
import { navigate } from "../router";

export function ImportWorkspaceDialog({ onClose }: { onClose: () => void }) {
  const session = useSession();
  const [archive, setArchive] = useState<File | null>(null);
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    if (!session || !archive || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const imported = await importWorkspace(archive);
      startSession({ token: session.token, tenant: imported.id });
      navigate("/home/overview");
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  const close = (open: boolean) => {
    if (!open && !busy) onClose();
  };

  return (
    <Dialog isOpen onOpenChange={close} purpose="form" width={480} aria-label={t("Import workspace")}>
      <VStack gap={4} hAlign="stretch">
        <DialogHeader title={t("Import workspace")} onOpenChange={close} />
        <Text type="supporting" color="secondary">
          {t("Upload a workspace exported from another host. Its history is replayed and checked against the export; connections must be authorized again.")}
        </Text>
        <FileInput
          label={t("Workspace export")}
          accept=".gz,application/gzip"
          maxSize={128 * 1024 * 1024}
          value={archive}
          onChange={(files) => {
            setArchive(files instanceof File ? files : null);
            setFailure("");
          }}
          isDisabled={busy}
          status={failure ? { type: "error", message: failure } : undefined}
        />
        <HStack gap={2} hAlign="end">
          <Button label={t("Cancel")} variant="secondary" isDisabled={busy} onClick={onClose} />
          <Button label={t("Import workspace")} variant="primary" isLoading={busy} isDisabled={!archive} onClick={() => void submit()} />
        </HStack>
      </VStack>
    </Dialog>
  );
}
