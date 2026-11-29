import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Center } from "@astryxdesign/core/Center";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { useState } from "react";
import { type Api, endSession, reasonOf, request, startSession, useRead, useSession } from "../host";
import { t } from "../i18n";
import { navigate, usePath, useSearch } from "../router";
import { ImportWorkspaceDialog } from "./ImportWorkspaceDialog";
import { OnboardingWizard } from "./OnboardingWizard";

export function WorkspaceEntry() {
  const session = useSession();
  const path = usePath();
  const search = useSearch();
  const inviteToken = new URLSearchParams(search).get("invite") ?? "";
  const identity = useRead<Api.IdentityEntry>("/v1/auth/me");
  const linkPreview = useRead<Api.InviteLinkPreview>(inviteToken ? `/v1/auth/invite-links/${encodeURIComponent(inviteToken)}` : null);
  const [creating, setCreating] = useState(false);
  const [importing, setImporting] = useState(false);
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);

  const enter = (tenant: string) => {
    if (!session) return;
    startSession({ token: session.token, tenant });
    navigate("/home/overview");
  };

  const accept = async (tenant: string) => {
    if (busy) return;
    setBusy(true);
    setFailure("");
    try {
      const workspace = await request<Api.MeTenant>(`/v1/auth/invitations/${encodeURIComponent(tenant)}/accept`, { body: {} });
      enter(workspace.id);
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const acceptLink = async () => {
    if (busy || !inviteToken) return;
    setBusy(true);
    setFailure("");
    try {
      const workspace = await request<Api.MeTenant>(`/v1/auth/invite-links/${encodeURIComponent(inviteToken)}/accept`, { body: {} });
      enter(workspace.id);
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const restore = async (tenant: string) => {
    if (busy) return;
    setBusy(true);
    setFailure("");
    try {
      const workspace = await request<Api.MeTenant>(`/v1/auth/workspaces/${encodeURIComponent(tenant)}/restore`, { body: {} });
      enter(workspace.id);
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  if (identity.status === "ready") {
    const email = identity.data.subject.replace(/^user:/, "");
    const hasChoices = identity.data.workspaces.length > 0 || identity.data.invitations.length > 0 || (identity.data.recoverable?.length ?? 0) > 0 || Boolean(inviteToken);
    if (path === "/onboarding" || creating || (!hasChoices && identity.data.canCreate)) {
      return <OnboardingWizard email={email} onCancel={hasChoices ? () => { setCreating(false); if (path === "/onboarding") navigate("/"); } : undefined} />;
    }
  }

  return (
    <Center axis="both" minHeight="100dvh" padding={6}>
      <Card width="100%" maxWidth={480} padding={5}>
        <VStack gap={4} hAlign="stretch">
          <Text type="display-1" as="h1">{t("Your workspaces")}</Text>
          {identity.status === "loading" && <Text type="supporting">{t("Loading…")}</Text>}
          {(identity.status === "error" || identity.status === "refused") && <Banner status="error" title={identity.reason} />}
          {identity.status === "ready" && (
            <>
              <Text type="supporting" color="secondary">{identity.data.subject.replace(/^user:/, "")}</Text>
              {inviteToken && linkPreview.status === "ready" && (
                <Button
                  label={t("Accept invitation to {workspace}").replace("{workspace}", linkPreview.data.workspace.name || linkPreview.data.workspace.id)}
                  variant="primary"
                  isDisabled={busy}
                  isLoading={busy}
                  onClick={() => void acceptLink()}
                />
              )}
              {inviteToken && (linkPreview.status === "error" || linkPreview.status === "refused") && (
                <Banner status="error" title={t("The invitation is not available.")} />
              )}
              {identity.data.invitations.map((invitation) => (
                <Button key={invitation.id} label={t("Accept invitation to {workspace}").replace("{workspace}", invitation.name || invitation.id)} variant="primary" isDisabled={busy} onClick={() => void accept(invitation.id)} />
              ))}
              {identity.data.workspaces.map((workspace) => (
                <Button key={workspace.id} label={workspace.name || workspace.id} variant="secondary" isDisabled={busy} onClick={() => enter(workspace.id)} />
              ))}
              {(identity.data.recoverable?.length ?? 0) > 0 && (
                <VStack gap={2} hAlign="stretch">
                  <Text type="supporting" weight="semibold">{t("Deleted workspaces")}</Text>
                  {identity.data.recoverable?.map((workspace) => (
                    <HStack key={workspace.id} gap={2} vAlign="center" hAlign="between">
                      <VStack gap={0}>
                        <Text type="body">{workspace.name || workspace.id}</Text>
                        <Text type="supporting" color="secondary">
                          {t("Grace period ends {date}").replace("{date}", workspace.graceUntil.slice(0, 10))}
                        </Text>
                      </VStack>
                      <Button label={t("Restore workspace")} variant="secondary" size="sm" isDisabled={busy} onClick={() => void restore(workspace.id)} />
                    </HStack>
                  ))}
                </VStack>
              )}
              {!identity.data.workspaces.length && !inviteToken && <Text type="body">{t("You do not belong to a workspace yet.")}</Text>}
              {identity.data.canCreate && (
                <>
                  <Button label={t("Create workspace")} variant="primary" isDisabled={busy} onClick={() => setCreating(true)} />
                  <Button label={t("Import workspace")} variant="secondary" isDisabled={busy} onClick={() => setImporting(true)} />
                </>
              )}
              {!identity.data.canCreate && !identity.data.workspaces.length && !inviteToken && (
                <Text type="supporting">{t("Ask your workspace administrator for an invitation.")}</Text>
              )}
            </>
          )}
          {failure && <Banner status="error" title={failure} />}
          <HStack hAlign="end"><Button label={t("Sign out")} variant="secondary" isDisabled={busy} onClick={endSession} /></HStack>
        </VStack>
      </Card>
      {importing && <ImportWorkspaceDialog onClose={() => setImporting(false)} />}
    </Center>
  );
}
