import type { Api } from "../host";
import { t } from "../i18n";
import { navigate } from "../router";
import { CreateChannelDialog, EditChannelDialog, InviteChannelMembersDialog, NewDirectDialog } from "./ChannelDialogs";
import { ForwardMessageDialog, ScheduledMessagesDialog, ScheduleMessageDialog } from "./ForwardAndScheduleDialogs";
import {
  AttachFileToRecordDialog,
  CreatePollDialog,
  MessageToRecordDialog,
  MessageToTodoDialog,
} from "./MessageActionDialogs";
import type {
  AsyncDone,
  ChannelNavItem,
  DirectNavItem,
  MessageAttachment,
  MessageItemView,
  ObjectCardItem,
  ScheduledMessageView,
} from "./messagesModel";

export type ScheduleDraftSeed = {
  body: string;
  refs: string[];
  attachments: MessageAttachment[];
};

export function ConversationActionModals({
  channelId,
  channelName,
  channelDescription,
  channelOrgUnit,
  isGroupDirect,
  isChannelOwner,
  participants,
  people,
  channels,
  directs,
  selfChannelId,
  scheduled,
  tenantId,
  principalId,
  entities,
  actions,
  allRefs,
  cards,
  pollOpen,
  scheduleSeed,
  scheduledListOpen,
  editChannelOpen,
  inviteOpen,
  forwardSeed,
  todoSeed,
  recordSeed,
  attachSeed,
  onClosePoll,
  onCloseSchedule,
  onScheduledCreated,
  onCloseScheduledList,
  onRestoreScheduledDraft,
  onCloseEditChannel,
  onCloseInvite,
  onCloseForward,
  onCloseTodo,
  onCloseRecord,
  onCloseAttach,
  onRunAction,
  onPostFollowUp,
  onToast,
}: {
  channelId: string;
  channelName?: string;
  channelDescription?: string;
  channelOrgUnit?: string;
  isGroupDirect?: boolean;
  isChannelOwner?: boolean;
  participants: string[];
  people?: Record<string, string>;
  channels: ChannelNavItem[];
  directs: DirectNavItem[];
  selfChannelId: string;
  scheduled: ScheduledMessageView[];
  tenantId: string;
  principalId: string;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  allRefs: string[];
  cards?: Record<string, ObjectCardItem>;
  pollOpen: boolean;
  scheduleSeed: ScheduleDraftSeed | null;
  scheduledListOpen: boolean;
  editChannelOpen: boolean;
  inviteOpen: boolean;
  forwardSeed: MessageItemView | null;
  todoSeed: MessageItemView | null;
  recordSeed: MessageItemView | null;
  attachSeed: MessageAttachment | null;
  onClosePoll: () => void;
  onCloseSchedule: () => void;
  onScheduledCreated: () => void;
  onCloseScheduledList: () => void;
  onRestoreScheduledDraft: (item: ScheduledMessageView) => AsyncDone;
  onCloseEditChannel: () => void;
  onCloseInvite: () => void;
  onCloseForward: () => void;
  onCloseTodo: () => void;
  onCloseRecord: () => void;
  onCloseAttach: () => void;
  onRunAction: (schema: string, targetId: string, payload: Record<string, unknown>, revision?: number) => AsyncDone;
  onPostFollowUp: (payload: {
    body: string;
    replyTo?: string;
    threadRoot?: string;
    refs: string[];
    attachments: MessageAttachment[];
    clientBatchId: string;
  }) => void;
  onToast: (message: string) => void;
}) {
  return (
    <>
      {pollOpen && (
        <CreatePollDialog
          onClose={onClosePoll}
          onSubmit={async (pollPayload) => {
            await onRunAction("work.poll.create", `POLL-${crypto.randomUUID()}`, { channel: channelId, ...pollPayload }, 0);
          }}
        />
      )}
      {scheduleSeed !== null && (
        <ScheduleMessageDialog
          initialBody={scheduleSeed.body}
          initialRefs={scheduleSeed.refs}
          initialAttachments={scheduleSeed.attachments}
          entities={entities}
          actions={actions}
          cards={cards}
          onClose={onCloseSchedule}
          onSubmit={async ({ body, refs, attachments, sendAt }) => {
            await onRunAction(
              "work.scheduledmessage.create",
              `SMSG-${crypto.randomUUID()}`,
              { channel: channelId, body, refs, attachments, sendAt },
              0,
            );
            onScheduledCreated();
            onToast(t("Message scheduled"));
          }}
        />
      )}
      {scheduledListOpen && (
        <ScheduledMessagesDialog
          items={scheduled}
          people={people}
          entities={entities}
          actions={actions}
          cards={cards}
          onClose={onCloseScheduledList}
          onCancelItem={async (id) => {
            await onRunAction("work.scheduledmessage.cancel", id, {});
            onToast(t("Scheduled message canceled"));
          }}
          onRestoreToDraft={onRestoreScheduledDraft}
        />
      )}
      {editChannelOpen && (
        <EditChannelDialog
          initialName={channelName ?? ""}
          initialDescription={channelDescription}
          initialOrgUnit={channelOrgUnit}
          isGroupDirect={isGroupDirect}
          canEditOrgUnit={isChannelOwner}
          onClose={onCloseEditChannel}
          onSave={async (patch) => {
            await onRunAction("work.channel.edit", channelId, patch);
            onToast(t("Saved"));
          }}
        />
      )}
      {inviteOpen && (
        <InviteChannelMembersDialog
          channelId={channelId}
          existingMembers={participants}
          onClose={onCloseInvite}
          onDone={onCloseInvite}
        />
      )}
      {forwardSeed && (
        <ForwardMessageDialog
          message={forwardSeed}
          people={people}
          channels={channels}
          directs={directs}
          selfChannelId={selfChannelId}
          principalId={principalId}
          onClose={onCloseForward}
          onForward={async ({ destination, createDirectPeer, comment }) => {
            if (createDirectPeer) {
              await onRunAction(
                "work.channel.create",
                destination,
                { name: createDirectPeer, kind: "direct", participants: [createDirectPeer] },
                0,
              );
            }
            await onRunAction(
              "work.message.forward",
              `MSG-${crypto.randomUUID()}`,
              { sourceMessageId: forwardSeed.id, channel: destination, comment },
              0,
            );
            onToast(t("Message forwarded"));
          }}
        />
      )}
      {todoSeed && (
        <MessageToTodoDialog
          message={todoSeed}
          channelName={channelName}
          principalId={principalId}
          entities={entities}
          actions={actions}
          cards={cards}
          onClose={onCloseTodo}
          onCreated={(taskId) => {
            const origin = todoSeed;
            onCloseTodo();
            onToast(t("To-do created"));
            onPostFollowUp({
              body: t("Created to-do from message"),
              replyTo: origin.threadRoot ? undefined : origin.id,
              threadRoot: origin.threadRoot || undefined,
              refs: [`work.task/${taskId}`],
              attachments: [],
              clientBatchId: crypto.randomUUID(),
            });
          }}
        />
      )}
      {recordSeed && (
        <MessageToRecordDialog
          message={recordSeed}
          entities={entities}
          actions={actions}
          onClose={onCloseRecord}
          onCreated={(createdType, createdId) => {
            const origin = recordSeed;
            onCloseRecord();
            onPostFollowUp({
              body: t("Created record from message"),
              replyTo: origin.threadRoot ? undefined : origin.id,
              threadRoot: origin.threadRoot || undefined,
              refs: [`${createdType}/${createdId}`],
              attachments: [],
              clientBatchId: crypto.randomUUID(),
            });
          }}
        />
      )}
      {attachSeed && (
        <AttachFileToRecordDialog
          attachment={attachSeed}
          entities={entities}
          actions={actions}
          channelRefs={allRefs}
          channelCards={cards}
          tenantId={tenantId}
          principalId={principalId}
          onClose={onCloseAttach}
          onAttached={(target) => {
            onCloseAttach();
            onPostFollowUp({
              body: t("Attached file to record"),
              refs: [target],
              attachments: [],
              clientBatchId: crypto.randomUUID(),
            });
          }}
        />
      )}
    </>
  );
}

export function ConversationModalHost({
  modal,
  directs,
  principalId,
  onClose,
}: {
  modal: "channel" | "direct" | null;
  directs: DirectNavItem[];
  principalId: string;
  onClose: () => void;
}) {
  if (modal === "channel") {
    return (
      <CreateChannelDialog
        onClose={onClose}
        onCreated={(id) => {
          onClose();
          void navigate(`/messages/channels?channel=${encodeURIComponent(id)}`);
        }}
      />
    );
  }
  if (modal === "direct") {
    return (
      <NewDirectDialog
        existingDirects={directs}
        principalId={principalId}
        onClose={onClose}
        onOpened={(id) => {
          onClose();
          void navigate(`/messages/channels?channel=${encodeURIComponent(id)}`);
        }}
      />
    );
  }
  return null;
}
