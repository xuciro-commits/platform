import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useMemo, useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { InviteMemberDialog } from "./InviteMemberDialog";
import { MemberRoles } from "./MemberRoles";
import { roleTitle } from "./rebac/shared";

function memberLabel(member: Api.MemberView) {
  const email = member.profile?.email || member.subjects.find((s) => s.startsWith("user:"))?.slice(5) || "";
  const title = member.profile?.displayName || email || member.id;
  return { title, email };
}

function rolesSummary(member: Api.MemberView) {
  return Object.entries(member.roles ?? {})
    .filter(([, role]) => Boolean(role))
    .map(([app, role]) => `${t(app)}: ${roleTitle(role)}`)
    .join(", ");
}

export function WorkspaceMembersSettings() {
  const toast = useToast();
  const members = useRead<Api.MemberView[]>("/v1/members");
  const inviteLinks = useRead<Api.InviteLinkView[]>("/v1/invite-links");
  const catalog = useRead<Api.Action[]>("/v1/actions");

  const [inviting, setInviting] = useState(false);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [removing, setRemoving] = useState<Api.MemberView | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const actions = catalog.status === "ready" ? catalog.data : [];
  const inviteAction = actions.find((a) => a.schema === "platform.member.invite");
  const sendInviteAction = actions.find((a) => a.schema === "platform.member.invite.send");
  const revokeInviteAction = actions.find((a) => a.schema === "platform.member.invite.revoke");
  const revokeLinkAction = actions.find((a) => a.schema === "platform.invite.link.revoke");
  const suspendAction = actions.find((a) => a.schema === "platform.member.suspend");
  const resumeAction = actions.find((a) => a.schema === "platform.member.resume");
  const offboardAction = actions.find((a) => a.schema === "platform.member.offboard");

  const activeMembers = useMemo(
    () => (members.status === "ready" ? members.data.filter((m) => m.status !== "invited" && m.status !== "left") : []),
    [members],
  );
  const pendingInvitations = useMemo(
    () => (members.status === "ready" ? members.data.filter((m) => m.status === "invited") : []),
    [members],
  );
  const activeLinks = useMemo(
    () => (inviteLinks.status === "ready" ? inviteLinks.data.filter((item) => item.state === "active" && !item.expired) : []),
    [inviteLinks],
  );

  const selectedMember = activeMembers.find((m) => m.id === selectedId) ?? null;

  const runAction = async (action: Api.Action | undefined, targetId: string, payload: Record<string, unknown>, doneMsg: string) => {
    if (!action || busy) return;
    setBusy(true);
    setFailure("");
    try {
      await send(action, targetId, payload);
      reread();
      toast({ body: doneMsg });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const confirmRemove = async () => {
    if (!removing || !offboardAction || busy) return;
    const target = removing;
    setBusy(true);
    setFailure("");
    try {
      await send(offboardAction, target.id, {});
      setRemoving(null);
      if (selectedId === target.id) setSelectedId(null);
      reread();
      toast({ body: t("Member removed.") });
    } catch (problem) {
      setRemoving(null);
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const copyLink = async (token: string) => {
    try {
      await navigator.clipboard?.writeText(`${location.origin}/signup?invite=${encodeURIComponent(token)}`);
    } catch {
      return;
    }
    toast({ body: t("Invite link copied.") });
  };

  if (members.status === "loading") {
    return (
      <VStack gap={3}>
        {[0, 1, 2].map((index) => <Skeleton key={index} height={52} index={index} />)}
      </VStack>
    );
  }

  if (members.status === "error" || members.status === "refused") {
    return <Banner status="error" title={t("This list could not be loaded")} description={members.reason} />;
  }

  return (
    <VStack gap={4}>
      <HStack gap={3} vAlign="center" wrap="wrap">
        <StackItem size="fill">
          <Text type="supporting" color="secondary">
            {t("Manage workspace members, assign roles, and send or revoke invitations.")}
          </Text>
        </StackItem>
        {inviteAction && (
          <Button label={t("Invite colleague")} variant="primary" size="sm" onClick={() => setInviting(true)} />
        )}
      </HStack>

      {failure && <Banner status="error" title={t("Not saved")} description={failure} />}

      <Card padding={4}>
        <VStack gap={3}>
          <List header={t("Members")} hasDividers>
            {activeMembers.map((member) => {
              const { title, email } = memberLabel(member);
              const summary = rolesSummary(member) || t("No role");
              const isManaging = selectedId === member.id;
              return (
                <ListItem
                  key={member.id}
                  label={title}
                  description={[email && email !== title ? email : "", summary].filter(Boolean).join(" · ")}
                  endContent={
                    <HStack gap={1.5} vAlign="center" wrap="wrap">
                      {member.status === "suspended" && <Token size="sm" color="orange" label={t("Suspended")} />}
                      <Button
                        label={isManaging ? t("Hide roles") : t("Manage roles")}
                        variant="secondary"
                        size="sm"
                        onClick={() => { setFailure(""); setSelectedId(isManaging ? null : member.id); }}
                      />
                      {member.status === "suspended" && resumeAction && (
                        <Button
                          label={t("Resume member")}
                          variant="secondary"
                          size="sm"
                          isDisabled={busy}
                          onClick={() => void runAction(resumeAction, member.id, {}, t("Member resumed."))}
                        />
                      )}
                      {member.status !== "suspended" && suspendAction && (
                        <Button
                          label={t("Suspend member")}
                          variant="ghost"
                          size="sm"
                          isDisabled={busy}
                          onClick={() => void runAction(suspendAction, member.id, {}, t("Member suspended."))}
                        />
                      )}
                      {offboardAction && (
                        <Button
                          label={t("Remove member")}
                          variant="ghost"
                          size="sm"
                          isDisabled={busy}
                          onClick={() => { setFailure(""); setRemoving(member); }}
                        />
                      )}
                    </HStack>
                  }
                />
              );
            })}
          </List>

          {selectedMember && (
            <Card padding={4}>
              <VStack gap={3}>
                <Text weight="semibold">{memberLabel(selectedMember).title}</Text>
                <MemberRoles member={selectedMember} />
              </VStack>
            </Card>
          )}
        </VStack>
      </Card>

      {pendingInvitations.length > 0 && (
        <Card padding={4}>
          <List header={t("Pending invitations")} hasDividers>
            {pendingInvitations.map((member) => {
              const { title, email } = memberLabel(member);
              const summary = rolesSummary(member) || t("No role");
              const expiry = member.invitation?.expires ? new Date(member.invitation.expires).toLocaleDateString() : "";
              return (
                <ListItem
                  key={member.id}
                  label={email || title}
                  description={[summary, expiry ? t("Until {date}").replace("{date}", expiry) : ""].filter(Boolean).join(" · ")}
                  endContent={
                    <HStack gap={1.5} vAlign="center">
                      {sendInviteAction && (
                        <Button
                          label={t("Send invitation")}
                          variant="secondary"
                          size="sm"
                          isDisabled={busy}
                          onClick={() => void runAction(sendInviteAction, member.id, {}, t("Colleague invited."))}
                        />
                      )}
                      {revokeInviteAction && (
                        <Button
                          label={t("Revoke invitation")}
                          variant="secondary"
                          size="sm"
                          isDisabled={busy}
                          onClick={() => void runAction(revokeInviteAction, member.id, {}, t("Invitation revoked."))}
                        />
                      )}
                    </HStack>
                  }
                />
              );
            })}
          </List>
        </Card>
      )}

      {activeLinks.length > 0 && (
        <Card padding={4}>
          <List header={t("Active invite links")} hasDividers>
            {activeLinks.map((item) => {
              const summary = (item.grants ?? []).map((g) => `${t(g.app)}: ${roleTitle(g.role)}`).join(", ") || t("No role");
              const expiry = new Date(item.expires).toLocaleDateString();
              return (
                <ListItem
                  key={item.id}
                  label={item.label || summary}
                  description={`${summary} · ${t("Until {date}").replace("{date}", expiry)}`}
                  endContent={
                    <HStack gap={1.5} vAlign="center">
                      {item.token && (
                        <Button label={t("Copy link")} variant="secondary" size="sm" onClick={() => void copyLink(item.token!)} />
                      )}
                      {revokeLinkAction && (
                        <Button
                          label={t("Revoke link")}
                          variant="secondary"
                          size="sm"
                          isDisabled={busy}
                          onClick={() => void runAction(revokeLinkAction, item.id, {}, t("Invite link revoked."))}
                        />
                      )}
                    </HStack>
                  }
                />
              );
            })}
          </List>
        </Card>
      )}

      {inviting && <InviteMemberDialog onClose={() => setInviting(false)} />}

      {removing && (
        <AlertDialog
          isOpen
          title={`${t("Remove member")}: ${memberLabel(removing).title}`}
          description={t("Removing a member ends their access and sessions while keeping workspace history.")}
          cancelLabel={t("Cancel")}
          actionLabel={t("Remove member")}
          actionVariant="destructive"
          isActionLoading={busy}
          onOpenChange={(open) => { if (!open && !busy) setRemoving(null); }}
          onAction={() => void confirmRemove()}
        />
      )}
    </VStack>
  );
}
