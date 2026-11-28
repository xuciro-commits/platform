import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { useMemo, useState } from "react";
import { type Api, reread, useRead, reasonOf, send } from "../host";
import { t } from "../i18n";
import { currentSession, requireSession } from "../host/session";
import { roleTitle } from "./rebac/shared";

function normalizeAccount(raw: string): { subject: string; email: string; slug: string } {
  const trimmed = raw.trim();
  if (!trimmed) return { subject: "", email: "", slug: "" };
  const subject = trimmed.startsWith("user:") || trimmed.startsWith("client:") ? trimmed : `user:${trimmed}`;
  const identity = subject.replace(/^(?:user|client):/, "").trim();
  const email = subject.startsWith("user:") && identity.includes("@") ? identity : "";
  const local = (email ? email.split("@")[0] : identity).toLowerCase().replace(/[^a-z0-9._-]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 40);
  const slug = local || "member";
  return { subject, email, slug };
}

function inviteUrl(token: string) {
  return `${location.origin}/signup?invite=${encodeURIComponent(token)}`;
}

export function InviteMemberDialog({ onClose }: { onClose: () => void }) {
  const toast = useToast();
  const members = useRead<Api.MemberView[]>("/v1/members");
  const apps = useRead<Api.AppInfo[]>("/v1/apps");
  const permissions = useRead<Api.AppPermissions[]>("/v1/permissions");
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const applications = useRead<Api.ApplicationView[]>("/v1/applications");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const inviteLinks = useRead<Api.InviteLinkView[]>("/v1/invite-links");

  const [method, setMethod] = useState<"email" | "link">("email");
  const [account, setAccount] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [linkNote, setLinkNote] = useState("");
  const [expiresDays, setExpiresDays] = useState("7");
  const [selectedApp, setSelectedApp] = useState<string | null>(null);
  const [selectedRole, setSelectedRole] = useState("");
  const [accessMode, setAccessMode] = useState<"edit" | "readonly">("edit");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const [created, setCreated] = useState("");

  const grantableApps = useMemo(() => {
    const out = new Map<string, { id: string; title: string; roles: string[] }>();
    if (apps.status === "ready") {
      for (const entry of apps.data) {
        const roles = entry.roles.filter((role) => role !== "*");
        if (roles.length > 0) out.set(entry.id, { id: entry.id, title: entry.title || entry.id, roles });
      }
    }
    if (permissions.status === "ready") {
      for (const entry of permissions.data) {
        if (out.has(entry.app)) continue;
        const roles = entry.roles.map((item) => item.role).filter((role) => role !== "*");
        if (roles.length > 0) out.set(entry.app, { id: entry.app, title: entry.title || entry.app, roles });
      }
    }
    return [...out.values()];
  }, [apps, permissions]);

  const defaultApp = useMemo(() => {
    const installed = new Set(applications.status === "ready" ? applications.data.map((view) => view.app || view.name) : []);
    const fromInstalled = grantableApps.find((entry) => installed.has(entry.id))?.id;
    if (fromInstalled) return fromInstalled;
    const system = new Set(["platform", "build", "work", "files", "monitoring", "ai", "agent", "relations", "enterprise", "flow", "data"]);
    return grantableApps.find((entry) => !system.has(entry.id))?.id ?? "";
  }, [applications, grantableApps]);

  const chosenApp = selectedApp === null ? defaultApp : (selectedApp === "" || grantableApps.some((entry) => entry.id === selectedApp) ? selectedApp : defaultApp);
  const availableRoles = useMemo(
    () => grantableApps.find((entry) => entry.id === chosenApp)?.roles ?? [],
    [grantableApps, chosenApp],
  );
  const chosenRole = availableRoles.includes(selectedRole) ? selectedRole : availableRoles[0] ?? "";

  const actions = catalog.status === "ready" ? catalog.data : [];
  const inviteAction = actions.find((action) => action.schema === "platform.member.invite");
  const sendAction = actions.find((action) => action.schema === "platform.member.invite.send");
  const profileAction = actions.find((action) => action.schema === "platform.profile.update");
  const grantAction = actions.find((action) => action.schema === "platform.member.grant");
  const policyAction = actions.find((action) => action.schema === "platform.policy.save");
  const createLinkAction = actions.find((action) => action.schema === "platform.invite.link.create");
  const revokeLinkAction = actions.find((action) => action.schema === "platform.invite.link.revoke");

  const parsed = normalizeAccount(account);
  const metadataReady = apps.status === "ready" && permissions.status === "ready" && applications.status === "ready" && entities.status === "ready";
  const canInvite = !busy && !created && metadataReady && Boolean(inviteAction && sendAction && parsed.email) && members.status === "ready" && !members.data.some((member) => member.status !== "left" && member.subjects.includes(parsed.subject));
  const canCreateLink = !busy && metadataReady && Boolean(createLinkAction);

  const uniqueMemberId = () => {
    const taken = new Set((members.status === "ready" ? members.data : []).map((member) => member.id));
    if (!taken.has(parsed.slug)) return parsed.slug;
    let suffix = 2;
    while (taken.has(`${parsed.slug}-${suffix}`)) suffix += 1;
    return `${parsed.slug}-${suffix}`;
  };

  const dependencyUserSpaces = (space: string): string[] => {
    if (entities.status !== "ready") return [];
    const needed = new Set<string>();
    for (const entity of entities.data) {
      if (!entity.type.startsWith(`${space}.`)) continue;
      if (entity.extends?.includes(".")) needed.add(entity.extends.split(".")[0]);
      for (const field of entity.fields) {
        if (field.ref?.includes(".")) needed.add(field.ref.split(".")[0]);
      }
    }
    needed.delete(space);
    return [...needed].filter((dep) => grantableApps.some((app) => app.id === dep && app.roles.includes("user")));
  };

  const appWriteSchemas = (space: string): string[] => {
    const schemas = new Set<string>();
    if (permissions.status === "ready") {
      const entry = permissions.data.find((item) => item.app === space);
      for (const role of entry?.roles ?? []) {
        for (const act of role.actions) schemas.add(act.id);
      }
    }
    for (const action of actions) {
      if (action.target.startsWith(`${space}.`)) schemas.add(action.schema);
    }
    return [...schemas];
  };

  const invite = async () => {
    if (!canInvite || !inviteAction || !sendAction) return;
    const session = currentSession();
    setBusy(true);
    setFailure("");
    try {
      const memberId = uniqueMemberId();
      await send(inviteAction, memberId, { subject: parsed.subject, agent: parsed.subject.startsWith("client:") });
      setCreated(memberId);
      requireSession(session);
      if (profileAction && (displayName.trim() || parsed.email)) {
        await send(profileAction, memberId, {
          displayName: displayName.trim() || memberId,
          ...(parsed.email ? { email: parsed.email } : {}),
        });
      }
      requireSession(session);
      if (grantAction && chosenApp && chosenRole) {
        await send(grantAction, memberId, { app: chosenApp, role: chosenRole });
        for (const dep of dependencyUserSpaces(chosenApp)) {
          requireSession(session);
          await send(grantAction, memberId, { app: dep, role: "user" });
        }
        requireSession(session);
        if (accessMode === "readonly" && policyAction) {
          const schemas = appWriteSchemas(chosenApp);
          await Promise.all(schemas.map((schema, index) => {
            const polId = `ro-${memberId}-${chosenApp}-${index + 1}`.replace(/[^a-z0-9-]+/g, "-").slice(0, 48);
            return send(policyAction, polId, {
              title: `${t("Read-only")} · ${memberId}`,
              effect: "deny",
              permission: schema,
              where: { member: memberId },
            });
          }));
        }
      }
      requireSession(session);
      await send(sendAction, memberId, { expiresInDays: Number(expiresDays) || 7 });
      reread();
      toast({ body: t("Colleague invited.") });
      onClose();
    } catch (problem) {
      setFailure(reasonOf(problem));
      reread();
      setBusy(false);
    }
  };

  const createLink = async () => {
    if (!canCreateLink || !createLinkAction) return;
    setBusy(true);
    setFailure("");
    try {
      const grants: Api.InviteLinkGrant[] = [];
      if (chosenApp && chosenRole) {
        grants.push({ app: chosenApp, role: chosenRole });
        for (const dep of dependencyUserSpaces(chosenApp)) {
          grants.push({ app: dep, role: "user" });
        }
      }
      const id = `link-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
      await send(createLinkAction, id, {
        label: linkNote.trim(),
        grants,
        expiresInDays: Number(expiresDays) || 7,
      });
      setLinkNote("");
      reread();
      toast({ body: t("Invite link created.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const revokeLink = async (id: string) => {
    if (!revokeLinkAction || busy) return;
    setBusy(true);
    setFailure("");
    try {
      await send(revokeLinkAction, id, {});
      reread();
      toast({ body: t("Invite link revoked.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const copyLink = async (token: string) => {
    try {
      await navigator.clipboard?.writeText(inviteUrl(token));
    } catch {
      return;
    }
    toast({ body: t("Invite link copied.") });
  };

  const activeLinks = useMemo(
    () => (inviteLinks.status === "ready" ? inviteLinks.data.filter((item) => item.state === "active" && !item.expired && Boolean(item.token)) : []),
    [inviteLinks],
  );
  const latestLink = activeLinks[0];

  const appOptions = [
    { value: "", label: t("None") },
    ...grantableApps.map((entry) => ({ value: entry.id, label: t(entry.title) })),
  ];

  const expiryOptions = [
    { value: "1", label: t("1 day") },
    { value: "7", label: t("7 days") },
    { value: "14", label: t("14 days") },
    { value: "30", label: t("30 days") },
  ];

  return (
    <Dialog isOpen onOpenChange={(open) => !open && onClose()} width={580} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Invite colleague")} onOpenChange={(open) => !open && onClose()} />}
        content={
          <LayoutContent>
            <VStack gap={4}>
              <SegmentedControl
                label={t("Invitation method")}
                value={method}
                onChange={(next) => { setMethod(next as "email" | "link"); setFailure(""); }}
              >
                <SegmentedControlItem value="email" label={t("By email")} />
                <SegmentedControlItem value="link" label={t("Invite link")} />
              </SegmentedControl>
              <Text type="supporting" color="secondary">
                {method === "email"
                  ? t("Enter the colleague's account email and choose their application role.")
                  : t("Create a shareable sign-up link carrying preselected roles and an expiration window.")}
              </Text>
              {failure && <Banner status="error" title={t("Not saved")} description={failure} />}
              {created && failure && <Banner status="warning" title={t("Member created; finish profile and access in Members.")} />}
              {method === "email" && members.status === "ready" && parsed.subject && members.data.some((member) => member.status !== "left" && member.subjects.includes(parsed.subject)) && !created && (
                <Banner status="warning" title={t("This account is already a member of this workspace.")} />
              )}
              <FormLayout defaultOptionality="optional">
                {method === "email" ? (
                  <>
                    <TextInput
                      label={t("Customer account")}
                      placeholder={t("Email")}
                      isRequired
                      value={account}
                      onChange={setAccount}
                    />
                    <TextInput
                      label={t("Display name")}
                      value={displayName}
                      onChange={setDisplayName}
                    />
                  </>
                ) : (
                  <TextInput
                    label={t("Link note")}
                    placeholder={t("Team or department")}
                    value={linkNote}
                    onChange={setLinkNote}
                  />
                )}
                <Selector
                  label={t("Application")}
                  value={chosenApp}
                  options={appOptions}
                  onChange={(value) => setSelectedApp(value)}
                />
                {chosenApp !== "" && (
                  <Selector
                    label={t("Role")}
                    value={chosenRole}
                    options={availableRoles.map((role) => ({ value: role, label: roleTitle(role) }))}
                    onChange={setSelectedRole}
                  />
                )}
                <Selector
                  label={t("Expires in")}
                  value={expiresDays}
                  options={expiryOptions}
                  onChange={setExpiresDays}
                />
                {method === "email" && chosenApp !== "" && policyAction && (
                  <VStack gap={1.5}>
                    <Text type="body" weight="semibold" size="sm">{t("Access level")}</Text>
                    <SegmentedControl
                      label={t("Access level")}
                      value={accessMode}
                      onChange={(value) => setAccessMode(value as "edit" | "readonly")}
                    >
                      <SegmentedControlItem value="edit" label={t("Can edit")} />
                      <SegmentedControlItem value="readonly" label={t("Read-only")} />
                    </SegmentedControl>
                  </VStack>
                )}
              </FormLayout>
              {method === "link" && (
                <VStack gap={3}>
                  <HStack gap={2}>
                    <Button label={t("Create invite link")} variant="primary" isDisabled={!canCreateLink} isLoading={busy} onClick={() => void createLink()} />
                  </HStack>
                  {latestLink?.token && (
                    <HStack gap={2} vAlign="end">
                      <StackItem size="fill">
                        <TextInput
                          label={t("Invite link URL")}
                          isReadOnly
                          value={inviteUrl(latestLink.token)}
                          onChange={() => {}}
                        />
                      </StackItem>
                      <Button label={t("Copy link")} variant="secondary" onClick={() => void copyLink(latestLink.token!)} />
                    </HStack>
                  )}
                  {activeLinks.length > 0 && (
                    <List header={t("Active invite links")} hasDividers>
                      {activeLinks.map((item) => {
                        const rolesSummary = (item.grants ?? []).map((g) => `${t(g.app)}: ${roleTitle(g.role)}`).join(", ") || t("No role");
                        const expiryText = new Date(item.expires).toLocaleDateString();
                        return (
                          <ListItem
                            key={item.id}
                            label={item.label || rolesSummary}
                            description={`${rolesSummary} · ${t("Until {date}").replace("{date}", expiryText)}`}
                            endContent={
                              <HStack gap={1.5} vAlign="center">
                                {item.token && (
                                  <Button label={t("Copy link")} variant="secondary" size="sm" onClick={() => void copyLink(item.token!)} />
                                )}
                                {revokeLinkAction && (
                                  <Button label={t("Revoke link")} variant="secondary" size="sm" isDisabled={busy} onClick={() => void revokeLink(item.id)} />
                                )}
                              </HStack>
                            }
                          />
                        );
                      })}
                    </List>
                  )}
                </VStack>
              )}
            </VStack>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} vAlign="center">
              <StackItem size="fill" />
              {method === "email" ? (
                <>
                  <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
                  <Button label={t("Invite")} variant="primary" isDisabled={!canInvite} isLoading={busy} onClick={() => void invite()} />
                </>
              ) : (
                <Button label={t("Close")} variant="secondary" onClick={onClose} />
              )}
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
