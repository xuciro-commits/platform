import type { Api } from "../host";
import { t } from "../i18n";
import { navigate } from "../router";
import { CreateChannelDialog, InviteChannelMembersDialog, NewDirectDialog } from "./ChannelDialogs";
import {
  AttachFileToRecordDialog,
  CreatePollDialog,
  MessageToRecordDialog,
  MessageToTodoDialog,
  ScheduleMessageDialog,
} from "./MessageActionDialogs";
import type {
  AsyncDone,
  DirectNavItem,
  MessageAttachment,
  MessageItemView,
  ObjectCardItem,
} from "./messagesModel";

export function ConversationActionModals({
  channelId,
  channelName,
  participants,
  tenantId,
  principalId,
  entities,
  actions,
  allRefs,
  cards,
  pollOpen,
  scheduleInitial,
  inviteOpen,
  todoSeed,
  recordSeed,
  attachSeed,
  onClosePoll,
  onCloseSchedule,
  onCloseInvite,
  onCloseTodo,
  onCloseRecord,
  onCloseAttach,
  onRunAction,
  onPostFollowUp,
  onToast,
}: {
  channelId: string;
  channelName?: string;
  participants: string[];
  tenantId: string;
  principalId: string;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  allRefs: string[];
  cards?: Record<string, ObjectCardItem>;
  pollOpen: boolean;
  scheduleInitial: string | null;
  inviteOpen: boolean;
  todoSeed: MessageItemView | null;
  recordSeed: MessageItemView | null;
  attachSeed: MessageAttachment | null;
  onClosePoll: () => void;
  onCloseSchedule: () => void;
  onCloseInvite: () => void;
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
      {scheduleInitial !== null && (
        <ScheduleMessageDialog
          initialBody={scheduleInitial}
          onClose={onCloseSchedule}
          onSubmit={async ({ body, sendAt }) => {
            await onRunAction("work.scheduledmessage.create", `SMSG-${crypto.randomUUID()}`, { channel: channelId, body, sendAt }, 0);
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
