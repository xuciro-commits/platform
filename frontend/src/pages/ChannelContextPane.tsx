import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { DrawerHeader } from "@astryxdesign/core/Drawer";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Switch } from "@astryxdesign/core/Switch";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { PencilSquareIcon, UserMinusIcon } from "@heroicons/react/24/outline";
import { useMemo, useState } from "react";
import { t } from "../i18n";
import { formatMentionsText, isAgentIdentity, PersonAvatar, resolveBuiltinIdentityName } from "../semantic";
import { AttachmentGallery } from "./AttachmentGallery";
import {
  type AsyncDone,
  type ChannelMemberPref,
  isGroupDirectChannel,
  type MessageItemView,
  type MessageStreamView,
  toPlatformAttachment,
} from "./messagesModel";

export function ChannelContextPane({
  view,
  pref,
  principalId,
  onClose,
  onUpdatePreference,
  onEditClick,
  onInviteClick,
  onRemoveMember,
  onLeaveChannel,
  onArchiveChannel,
}: {
  view: MessageStreamView;
  pref?: ChannelMemberPref;
  principalId: string;
  onClose: () => void;
  onUpdatePreference: (patch: { muted?: boolean; pinned?: boolean; group?: string }) => AsyncDone;
  onEditClick?: () => void;
  onInviteClick?: () => void;
  onRemoveMember?: (memberId: string) => AsyncDone;
  onLeaveChannel?: () => void;
  onArchiveChannel?: () => void;
}) {
  const [tab, setTab] = useState("details");
  const [groupDraft, setGroupDraft] = useState(pref?.group ?? "");
  const [removingMemberId, setRemovingMemberId] = useState<string | null>(null);
  const [removingBusy, setRemovingBusy] = useState(false);

  const pinnedMessages: MessageItemView[] = view.messages.filter((item) => item.pinned && !item.retractedAt);
  const sharedPlatformFiles = useMemo(
    () =>
      view.messages.flatMap((item) =>
        item.retractedAt ? [] : (item.attachments ?? []).map((att, idx) => toPlatformAttachment(att, idx)),
      ),
    [view.messages],
  );
  const members = view.channel.participants ?? [];
  const people = view.people ?? {};
  const isGroupDirect = isGroupDirectChannel(view.channel);
  const isEditableSurface =
    !view.channel.archived &&
    view.channel.kind !== "self" &&
    (view.channel.kind !== "direct" || isGroupDirect);
  const canManageMembers =
    !view.channel.archived &&
    view.channel.kind !== "self" &&
    view.channel.kind !== "open" &&
    (view.channel.kind !== "direct" || isGroupDirect);
  const isOwner = pref?.role === "owner";

  const confirmRemoveMember = async () => {
    if (!removingMemberId || !onRemoveMember || removingBusy) return;
    setRemovingBusy(true);
    try {
      await onRemoveMember(removingMemberId);
      setRemovingMemberId(null);
    } finally {
      setRemovingBusy(false);
    }
  };

  const removingMemberName = removingMemberId ? (people[removingMemberId] ?? removingMemberId) : "";

  return (
    <>
      <Layout
        height="fill"
        padding={4}
        header={<DrawerHeader title={view.channel.name} onOpenChange={(open) => !open && onClose()} />}
        content={
          <LayoutContent isScrollable>
            <VStack gap={4}>
              <SegmentedControl size="sm" label={t("Channel details")} value={tab} onChange={setTab}>
                <SegmentedControlItem value="details" label={t("Details")} />
                <SegmentedControlItem value="pins" label={t("Pinned")} />
                <SegmentedControlItem value="files" label={t("Files")} />
              </SegmentedControl>

              {tab === "details" && (
                <VStack gap={4}>
                  {onEditClick && isEditableSurface && (
                    <HStack hAlign="between" vAlign="center">
                      <Text weight="medium">{isGroupDirect ? t("Group conversation") : t("Channel details")}</Text>
                      <Button
                        size="sm"
                        variant="secondary"
                        icon={<Icon icon={PencilSquareIcon} size="sm" />}
                        label={isGroupDirect ? t("Edit group conversation") : t("Edit channel")}
                        onClick={onEditClick}
                      />
                    </HStack>
                  )}

                  {view.channel.description && (
                    <Card padding={3}>
                      <Text type="body">{view.channel.description}</Text>
                    </Card>
                  )}
                  {view.channel.orgUnit && (
                    <Text type="supporting" color="secondary">
                      {`${t("Synced with organization unit")}: ${view.channel.orgUnit}`}
                    </Text>
                  )}
                  <VStack gap={2}>
                    <Switch
                      label={t("Pin to top")}
                      value={Boolean(pref?.pinned)}
                      onChange={(next) => void onUpdatePreference({ pinned: next })}
                    />
                    <Switch
                      label={t("Mute notifications")}
                      value={Boolean(pref?.muted)}
                      onChange={(next) => void onUpdatePreference({ muted: next })}
                    />
                    {view.channel.kind !== "direct" && view.channel.kind !== "self" && (
                      <HStack gap={2} vAlign="end">
                        <TextInput
                          label={t("Sidebar group")}
                          value={groupDraft}
                          onChange={setGroupDraft}
                        />
                        <Button
                          size="sm"
                          variant="secondary"
                          label={t("Save")}
                          onClick={() => void onUpdatePreference({ group: groupDraft.trim() })}
                        />
                      </HStack>
                    )}
                  </VStack>

                  <VStack gap={2}>
                    <HStack hAlign="between" vAlign="center">
                      <Text weight="medium">{`${t("Members")} (${members.length})`}</Text>
                      {onInviteClick && !view.channel.archived && view.channel.kind !== "self" && (view.channel.kind !== "direct" || isGroupDirect) && (
                        <Button size="sm" variant="secondary" label={t("Invite members")} onClick={onInviteClick} />
                      )}
                    </HStack>
                    {members.length > 0 && (
                      <List density="compact">
                        {members.map((memberId) => {
                          const name = people[memberId] ?? resolveBuiltinIdentityName(memberId) ?? memberId;
                          const isAgent = isAgentIdentity(memberId);
                          const removable = Boolean(onRemoveMember && isOwner && canManageMembers && memberId !== principalId);
                          return (
                            <ListItem
                              key={memberId}
                              label={name}
                              startContent={<PersonAvatar id={memberId} name={name} agent={isAgent} size="xs" />}
                              endContent={
                                <HStack gap={1} vAlign="center">
                                  {isAgent && <Token size="sm" color="purple" label={t("AI")} />}
                                  {memberId === principalId && isOwner && <Token size="sm" label={t("Owner")} />}
                                  {removable && (
                                    <IconButton
                                      size="sm"
                                      variant="ghost"
                                      label={t("Remove member")}
                                      tooltip={t("Remove member")}
                                      icon={<Icon icon={UserMinusIcon} size="sm" />}
                                      onClick={() => setRemovingMemberId(memberId)}
                                    />
                                  )}
                                </HStack>
                              }
                            />
                          );
                        })}
                      </List>
                    )}
                  </VStack>

                  <HStack gap={2} wrap="wrap">
                    {onLeaveChannel && canManageMembers && (
                      <Button size="sm" variant="secondary" label={isGroupDirect ? t("Leave group") : t("Leave channel")} onClick={onLeaveChannel} />
                    )}
                    {onArchiveChannel && isOwner && view.channel.kind !== "self" && view.channel.kind !== "direct" && (
                      <Button size="sm" variant="destructive" label={t("Archive channel")} onClick={onArchiveChannel} />
                    )}
                  </HStack>
                </VStack>
              )}

              {tab === "pins" && (
                pinnedMessages.length === 0 ? (
                  <EmptyState headingLevel={3} title={t("No pinned messages")} description={t("Pin key decisions or records so everyone in the channel can find them.")} />
                ) : (
                  <VStack gap={2}>
                    {pinnedMessages.map((msg) => (
                      <Card key={msg.id} padding={3}>
                        <VStack gap={1}>
                          <Text weight="medium">{people[msg.by] ?? msg.by}</Text>
                          <Text type="supporting">{formatMentionsText(msg.body, people)}</Text>
                        </VStack>
                      </Card>
                    ))}
                  </VStack>
                )
              )}

              {tab === "files" && (
                sharedPlatformFiles.length === 0 ? (
                  <EmptyState headingLevel={3} title={t("No shared files")} description={t("Files uploaded in this conversation appear here.")} />
                ) : (
                  <AttachmentGallery items={sharedPlatformFiles} scale="md" />
                )
              )}
            </VStack>
          </LayoutContent>
        }
      />

      {removingMemberId && (
        <AlertDialog
          isOpen
          title={t("Remove member?")}
          description={t("Remove {name} from this conversation?").replace("{name}", removingMemberName)}
          cancelLabel={t("Cancel")}
          actionLabel={t("Remove member")}
          actionVariant="destructive"
          onOpenChange={(open) => !open && !removingBusy && setRemovingMemberId(null)}
          onAction={() => void confirmRemoveMember()}
        />
      )}
    </>
  );
}
