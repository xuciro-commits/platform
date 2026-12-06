import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { DrawerHeader } from "@astryxdesign/core/Drawer";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Switch } from "@astryxdesign/core/Switch";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useState } from "react";
import { t } from "../i18n";
import { PersonAvatar } from "../semantic";
import { MediaPreview } from "./MediaPreview";
import type { AsyncDone, ChannelMemberPref, MessageAttachment, MessageItemView, MessageStreamView } from "./messagesModel";

export function ChannelContextPane({
  view,
  pref,
  onClose,
  onUpdatePreference,
  onInviteClick,
  onLeaveChannel,
  onArchiveChannel,
}: {
  view: MessageStreamView;
  pref?: ChannelMemberPref;
  onClose: () => void;
  onUpdatePreference: (patch: { muted?: boolean; pinned?: boolean; group?: string }) => AsyncDone;
  onInviteClick?: () => void;
  onLeaveChannel?: () => void;
  onArchiveChannel?: () => void;
}) {
  const [tab, setTab] = useState("details");
  const [groupDraft, setGroupDraft] = useState(pref?.group ?? "");
  const [previewFile, setPreviewFile] = useState<MessageAttachment | null>(null);

  const pinnedMessages: MessageItemView[] = view.messages.filter((item) => item.pinned && !item.retractedAt);
  const sharedFiles: MessageAttachment[] = view.messages.flatMap((item) => (item.retractedAt ? [] : item.attachments ?? []));
  const members = view.channel.participants ?? [];
  const people = view.people ?? {};

  return (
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
                </VStack>

                <VStack gap={2}>
                  <HStack hAlign="between" vAlign="center">
                    <Text weight="medium">{`${t("Members")} (${members.length})`}</Text>
                    {onInviteClick && view.channel.kind !== "direct" && view.channel.kind !== "self" && (
                      <Button size="sm" variant="secondary" label={t("Invite members")} onClick={onInviteClick} />
                    )}
                  </HStack>
                  {members.length > 0 && (
                    <List density="compact">
                      {members.map((memberId) => {
                        const name = people[memberId] ?? memberId;
                        return (
                          <ListItem
                            key={memberId}
                            label={name}
                            startContent={<PersonAvatar id={memberId} name={name} size="xs" />}
                          />
                        );
                      })}
                    </List>
                  )}
                </VStack>

                <HStack gap={2} wrap="wrap">
                  {onLeaveChannel && view.channel.kind !== "open" && view.channel.kind !== "self" && view.channel.kind !== "direct" && (
                    <Button size="sm" variant="secondary" label={t("Leave channel")} onClick={onLeaveChannel} />
                  )}
                  {onArchiveChannel && pref?.role === "owner" && view.channel.kind !== "self" && view.channel.kind !== "direct" && (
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
                        <Text type="supporting">{msg.body ?? ""}</Text>
                      </VStack>
                    </Card>
                  ))}
                </VStack>
              )
            )}

            {tab === "files" && (
              sharedFiles.length === 0 ? (
                <EmptyState headingLevel={3} title={t("No shared files")} description={t("Files uploaded in this conversation appear here.")} />
              ) : (
                <List density="compact">
                  {sharedFiles.map((att, idx) => (
                    <ListItem
                      key={`${att.name}-${idx}`}
                      label={att.name}
                      onClick={() => setPreviewFile(att)}
                    />
                  ))}
                </List>
              )
            )}

            {previewFile && (previewFile.id || previewFile.item || previewFile.hash) && (
              <MediaPreview
                media={{
                  name: previewFile.name,
                  contentType: previewFile.mime,
                  path: `/v1/files/${encodeURIComponent(previewFile.id || previewFile.item || previewFile.hash || "")}`,
                }}
                onClose={() => setPreviewFile(null)}
                onFailure={() => undefined}
              />
            )}
          </VStack>
        </LayoutContent>
      }
    />
  );
}
