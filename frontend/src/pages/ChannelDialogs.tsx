import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter } from "@astryxdesign/core/Layout";
import { MultiSelector } from "@astryxdesign/core/MultiSelector";
import { Selector } from "@astryxdesign/core/Selector";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useMemo, useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { PersonAvatar } from "../semantic";
import {
  type AsyncDone,
  type ChannelKind,
  directChannelIdFor,
  type DirectNavItem,
  useCommunicableDirectory,
} from "./messagesModel";

export function CreateChannelDialog({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: (channelId: string) => void;
}) {
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const communicable = useCommunicableDirectory();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [kind, setKind] = useState<ChannelKind>("public");
  const [orgUnit, setOrgUnit] = useState("");
  const [participants, setParticipants] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const createAction = catalog.status === "ready" ? catalog.data.find((entry) => entry.schema === "work.channel.create") : undefined;
  const memberOptions = useMemo(
    () =>
      communicable.map((m) => ({
        value: m.id,
        label: m.name,
        description: m.agent ? t("AI Agent") : undefined,
        icon: <PersonAvatar id={m.id} name={m.name} avatar={m.avatar} agent={m.agent} size="xs" />,
      })),
    [communicable],
  );

  const submit = async () => {
    const trimmed = name.trim();
    if (!trimmed || !createAction || busy) return;
    setBusy(true);
    setFailure("");
    const targetId = `CH-${crypto.randomUUID()}`;
    try {
      const accepted = await send(
        createAction,
        targetId,
        {
          name: trimmed,
          description: description.trim(),
          kind,
          orgUnit: orgUnit.trim(),
          participants: kind === "open" ? [] : participants,
        },
        0,
      );
      reread();
      onCreated(accepted.id || targetId);
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={onClose} width={520} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("New channel")} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              <TextInput
                label={t("Channel name")}
                placeholder={t("e.g. procurement-approvals")}
                isRequired
                hasAutoFocus
                value={name}
                onChange={setName}
              />
              <Selector
                label={t("Visibility")}
                isRequired
                value={kind}
                onChange={(next) => setKind((next || "public") as ChannelKind)}
                options={[
                  { value: "public", label: t("Public channel"), description: t("Anyone in the workspace can browse and join") },
                  { value: "private", label: t("Private channel"), description: t("Only invited members can view and post") },
                  { value: "open", label: t("Workspace-wide channel"), description: t("Every active member joins automatically") },
                ]}
              />
              <TextArea
                label={t("Channel description")}
                rows={3}
                value={description}
                onChange={setDescription}
              />
              {kind !== "open" && (
                <MultiSelector
                  label={t("Initial members")}
                  options={memberOptions}
                  value={participants}
                  onChange={(next) => setParticipants(Array.isArray(next) ? (next as string[]) : [])}
                  hasSearch
                  placeholder={t("Select…")}
                  searchPlaceholder={t("Search")}
                />
              )}
              <TextInput
                label={t("Organization unit")}
                placeholder={t("Optional department ID for automatic membership")}
                value={orgUnit}
                onChange={setOrgUnit}
              />
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
              <Button
                label={t("Create")}
                variant="primary"
                isDisabled={!name.trim() || !createAction || busy}
                isLoading={busy}
                onClick={() => void submit()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

export function EditChannelDialog({
  initialName,
  initialDescription,
  initialOrgUnit,
  isGroupDirect,
  canEditOrgUnit,
  onClose,
  onSave,
}: {
  initialName: string;
  initialDescription?: string;
  initialOrgUnit?: string;
  isGroupDirect?: boolean;
  canEditOrgUnit?: boolean;
  onClose: () => void;
  onSave: (patch: { name: string; description: string; orgUnit?: string }) => AsyncDone;
}) {
  const [name, setName] = useState(initialName);
  const [description, setDescription] = useState(initialDescription ?? "");
  const [orgUnit, setOrgUnit] = useState(initialOrgUnit ?? "");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const submit = async () => {
    const trimmed = name.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const patch: { name: string; description: string; orgUnit?: string } = {
        name: trimmed,
        description: description.trim(),
      };
      if (canEditOrgUnit && !isGroupDirect) {
        patch.orgUnit = orgUnit.trim();
      }
      await onSave(patch);
      onClose();
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  const title = isGroupDirect ? t("Edit group conversation") : t("Edit channel");
  const nameLabel = isGroupDirect ? t("Group conversation name") : t("Channel name");

  return (
    <Dialog isOpen onOpenChange={onClose} width={480} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={title} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              <TextInput
                label={nameLabel}
                isRequired
                hasAutoFocus
                value={name}
                onChange={setName}
              />
              <TextArea
                label={t("Channel description")}
                rows={3}
                value={description}
                onChange={setDescription}
              />
              {canEditOrgUnit && !isGroupDirect && (
                <TextInput
                  label={t("Organization unit")}
                  placeholder={t("Optional department ID for automatic membership")}
                  value={orgUnit}
                  onChange={setOrgUnit}
                />
              )}
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
              <Button
                label={t("Save changes")}
                variant="primary"
                isDisabled={!name.trim() || busy}
                isLoading={busy}
                onClick={() => void submit()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

export function NewDirectDialog({
  existingDirects,
  principalId,
  onClose,
  onOpened,
}: {
  existingDirects: DirectNavItem[];
  principalId: string;
  onClose: () => void;
  onOpened: (channelId: string) => void;
}) {
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const communicable = useCommunicableDirectory([principalId]);
  const [selected, setSelected] = useState<string[]>([]);
  const [groupTitle, setGroupTitle] = useState("");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const createAction = catalog.status === "ready" ? catalog.data.find((entry) => entry.schema === "work.channel.create") : undefined;
  const options = useMemo(
    () =>
      communicable.map((m) => ({
        value: m.id,
        label: m.name,
        description: m.agent ? t("AI Agent") : undefined,
        icon: <PersonAvatar id={m.id} name={m.name} avatar={m.avatar} agent={m.agent} size="xs" />,
      })),
    [communicable],
  );

  const submit = async () => {
    if (selected.length === 0 || busy) return;
    if (selected.length === 1) {
      const existing = existingDirects.find((item) => !item.isGroup && item.memberId === selected[0]);
      if (existing) {
        onOpened(existing.channelId);
        return;
      }
    } else if (!groupTitle.trim()) {
      const expected = [...new Set([...selected, principalId])].filter(Boolean).sort().join("|");
      const existingGroup = existingDirects.find(
        (item) => item.isGroup && (item.participants ?? []).slice().sort().join("|") === expected,
      );
      if (existingGroup) {
        onOpened(existingGroup.channelId);
        return;
      }
    }
    if (!createAction) return;
    setBusy(true);
    setFailure("");
    const isOneOnOne = selected.length === 1;
    const targetId = isOneOnOne ? directChannelIdFor(principalId, selected[0]) : `GDM-${crypto.randomUUID()}`;
    const fallbackName = selected
      .map((id) => options.find((opt) => opt.value === id)?.label ?? id)
      .join(", ");
    try {
      const accepted = await send(
        createAction,
        targetId,
        {
          name: isOneOnOne ? fallbackName : groupTitle.trim() || fallbackName,
          kind: "direct",
          participants: selected,
        },
        0,
      );
      reread();
      onOpened(accepted.id || targetId);
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={onClose} width={480} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("New direct message")} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              <MultiSelector
                label={t("Members")}
                isRequired
                options={options}
                value={selected}
                onChange={(next) => setSelected(Array.isArray(next) ? (next as string[]) : [])}
                hasSearch
                placeholder={t("Select…")}
                searchPlaceholder={t("Search")}
              />
              {selected.length > 1 && (
                <TextInput
                  label={t("Group conversation name")}
                  placeholder={t("Optional custom name for this group")}
                  value={groupTitle}
                  onChange={setGroupTitle}
                />
              )}
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
              <Button
                label={t("Start conversation")}
                variant="primary"
                isDisabled={selected.length === 0 || !createAction || busy}
                isLoading={busy}
                onClick={() => void submit()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}

export function InviteChannelMembersDialog({
  channelId,
  existingMembers,
  onClose,
  onDone,
}: {
  channelId: string;
  existingMembers: string[];
  onClose: () => void;
  onDone: () => void;
}) {
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const communicable = useCommunicableDirectory(existingMembers);
  const [selected, setSelected] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const inviteAction = catalog.status === "ready" ? catalog.data.find((entry) => entry.schema === "work.channel.invite") : undefined;
  const options = useMemo(
    () =>
      communicable.map((m) => ({
        value: m.id,
        label: m.name,
        description: m.agent ? t("AI Agent") : undefined,
        icon: <PersonAvatar id={m.id} name={m.name} avatar={m.avatar} agent={m.agent} size="xs" />,
      })),
    [communicable],
  );

  const submit = async () => {
    if (!inviteAction || selected.length === 0 || busy) return;
    setBusy(true);
    setFailure("");
    try {
      await send(inviteAction, channelId, { members: selected });
      reread();
      onDone();
    } catch (problem) {
      setFailure(reasonOf(problem));
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={onClose} width={460} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Invite members")} onOpenChange={onClose} />}
        content={
          <LayoutContent>
            <FormLayout defaultOptionality="optional">
              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              <MultiSelector
                label={t("Members")}
                isRequired
                options={options}
                value={selected}
                onChange={(next) => setSelected(Array.isArray(next) ? (next as string[]) : [])}
                hasSearch
                placeholder={t("Select…")}
                searchPlaceholder={t("Search")}
              />
            </FormLayout>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} hAlign="end">
              <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
              <Button
                label={t("Invite")}
                variant="primary"
                isDisabled={!inviteAction || selected.length === 0 || busy}
                isLoading={busy}
                onClick={() => void submit()}
              />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
