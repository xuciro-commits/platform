import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { ArrowDownTrayIcon, ArrowPathIcon, TrashIcon } from "@heroicons/react/24/outline";
import { useState } from "react";
import { type Api, reasonOf, request, requestBlob, reread, restoreDeletedWorkspace, startSession, useRead, useSession } from "../host";
import { t } from "../i18n";
import { navigate } from "../router";
import { SettingsCard, SettingsRow } from "./SettingsRows";

export function WorkspaceLifecycleSettings() {
  const session = useSession();
  const toast = useToast();
  const identity = useRead<Api.IdentityEntry>("/v1/auth/me");
  const [exporting, setExporting] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [reason, setReason] = useState("");
  const [deleting, setDeleting] = useState(false);
  const [restoringId, setRestoringId] = useState("");
  const [failure, setFailure] = useState("");

  const recoverable = identity.status === "ready" ? (identity.data.recoverable ?? []) : [];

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
      toast({ body: t("Workspace archive downloaded.") });
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setExporting(false);
    }
  };

  const deleteWorkspace = async () => {
    if (!session || deleting) return;
    setDeleting(true);
    setFailure("");
    try {
      await request<Api.WorkspaceLifecycleAnswer>("/v1/workspace/delete", {
        body: reason.trim() ? { reason: reason.trim() } : {},
      });
      setConfirmDelete(false);
      toast({ body: t("Workspace {id} entered the 30-day grace period.").replace("{id}", session.tenant) });
      startSession({ token: session.token, tenant: "" });
      navigate("/");
    } catch (problem) {
      setFailure(reasonOf(problem));
      setDeleting(false);
    }
  };

  const handleRestore = async (tenantId: string) => {
    if (restoringId) return;
    setRestoringId(tenantId);
    try {
      await restoreDeletedWorkspace(tenantId);
      reread();
      toast({ body: t("Workspace {id} restored.").replace("{id}", tenantId) });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setRestoringId("");
    }
  };

  return (
    <VStack gap={4}>
      <SettingsCard>
        <SettingsRow
          title={t("Export workspace")}
          description={t("Download the accepted history, the packages it uses and a SHA-256 manifest. Credentials are left out; connections must be authorized again after import.")}
          icon={ArrowDownTrayIcon}
          control={<Button label={t("Export workspace")} variant="secondary" size="sm" isLoading={exporting} onClick={() => void exportWorkspace()} />}
        />
        <SettingsRow
          title={t("Delete workspace")}
          description={t("Enter a 30-day grace period. Sign-in and writes stop immediately while data is preserved; a workspace administrator or host operator can restore it within 30 days.")}
          icon={TrashIcon}
          control={<Button label={t("Delete workspace")} variant="destructive" size="sm" onClick={() => { setFailure(""); setReason(""); setConfirmDelete(true); }} />}
        />
      </SettingsCard>

      <SettingsCard title={t("Deleted workspaces (30-day grace period)")}>
        {recoverable.length === 0 ? (
          <SettingsRow
            title={t("No deleted workspaces pending recovery")}
            description={t("Any workspace you administer that enters the 30-day deletion grace period can be restored here or from the workspace switcher.")}
            icon={ArrowPathIcon}
          />
        ) : (
          recoverable.map((ws) => (
            <SettingsRow
              key={ws.id}
              title={ws.name || ws.id}
              description={ws.graceUntil ? t("Grace period ends {date}").replace("{date}", ws.graceUntil.slice(0, 10)) : ws.id}
              icon={ArrowPathIcon}
              control={
                <Button
                  label={t("Restore workspace")}
                  variant="primary"
                  size="sm"
                  isLoading={restoringId === ws.id}
                  onClick={() => void handleRestore(ws.id)}
                />
              }
            />
          ))
        )}
      </SettingsCard>

      {confirmDelete && session && (
        <Dialog isOpen onOpenChange={(open) => !open && !deleting && setConfirmDelete(false)} width={480} purpose="form">
          <Layout
            height="fill"
            padding={4}
            header={<DialogHeader title={t("Delete workspace")} onOpenChange={(open) => !open && !deleting && setConfirmDelete(false)} />}
            content={
              <LayoutContent>
                <VStack gap={4}>
                  <Text type="supporting" color="secondary">
                    {t("Deleting {id} stops sign-in and writes immediately while keeping all accepted data for 30 days. A workspace administrator or host operator can restore it before the grace period ends.").replace("{id}", session.tenant)}
                  </Text>
                  {failure && <Banner status="error" title={t("Delete failed")} description={failure} />}
                  <FormLayout defaultOptionality="optional">
                    <TextInput label={t("Reason")} value={reason} onChange={setReason} placeholder={t("Optional reason recorded in audit")} />
                  </FormLayout>
                </VStack>
              </LayoutContent>
            }
            footer={
              <LayoutFooter>
                <HStack gap={2} vAlign="center">
                  <StackItem size="fill" />
                  <Button label={t("Cancel")} variant="secondary" isDisabled={deleting} onClick={() => setConfirmDelete(false)} />
                  <Button label={t("Delete workspace")} variant="destructive" isLoading={deleting} onClick={() => void deleteWorkspace()} />
                </HStack>
              </LayoutFooter>
            }
          />
        </Dialog>
      )}
    </VStack>
  );
}
