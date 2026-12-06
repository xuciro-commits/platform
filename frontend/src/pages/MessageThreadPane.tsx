import { Banner } from "@astryxdesign/core/Banner";
import { Divider } from "@astryxdesign/core/Divider";
import { DrawerHeader } from "@astryxdesign/core/Drawer";
import { Layout, LayoutContent, LayoutFooter, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { useMemo } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import { MessageComposer } from "./MessageComposer";
import { MessageRow } from "./MessageRow";
import { type AsyncDone,
  type MessageAttachment,
  type MessageItemView,
  useMessageStream,
  useObjectCards,
} from "./messagesModel";

export function MessageThreadPane({
  channelId,
  threadRootId,
  rootFallback,
  principalId,
  entities,
  actions,
  onClose,
  onSend,
  onReact,
  onEdit,
  onRetract,
  onCreateRecordFromMessage,
  onAttachFileToRecord,
  onVotePoll,
  onPeekRecord,
}: {
  channelId: string;
  threadRootId: string;
  rootFallback?: MessageItemView;
  principalId: string;
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  onClose: () => void;
  onSend: (payload: {
    body: string;
    replyTo?: string;
    threadRoot?: string;
    refs: string[];
    attachments: MessageAttachment[];
    clientBatchId: string;
  }) => AsyncDone;
  onReact: (messageId: string, emoji: string) => void;
  onEdit: (messageId: string, body: string) => AsyncDone;
  onRetract: (messageId: string) => void;
  onCreateRecordFromMessage: (message: MessageItemView) => void;
  onAttachFileToRecord: (attachment: MessageAttachment) => void;
  onVotePoll: (pollId: string, choices: string[]) => void;
  onPeekRecord: (type: string, id: string, name?: string) => void;
}) {
  const stream = useMessageStream(channelId, { thread: threadRootId, limit: 100 });
  const items = stream.status === "ready" ? stream.data.messages : [];
  const root = items.find((item) => item.id === threadRootId) ?? rootFallback;
  const replies = items.filter((item) => item.id !== threadRootId);
  const people = stream.status === "ready" ? stream.data.people ?? {} : {};
  const polls = stream.status === "ready" ? stream.data.polls ?? {} : {};

  const allRefs = useMemo(() => {
    const list: string[] = [];
    if (root?.refs) list.push(...root.refs);
    for (const entry of replies) if (entry.refs) list.push(...entry.refs);
    return list;
  }, [root, replies]);

  const cardsRead = useObjectCards(allRefs);
  const cards = cardsRead.status === "ready" ? cardsRead.data.cards : undefined;

  return (
    <Layout
      height="fill"
      padding={4}
      header={<DrawerHeader title={t("Thread")} onOpenChange={(open) => !open && onClose()} />}
      content={
        <LayoutContent isScrollable>
          <VStack gap={3}>
            {stream.status === "loading" && !root && (
              <VStack gap={2}>
                <Skeleton height={32} index={0} />
                <Skeleton height={32} index={1} />
              </VStack>
            )}
            {(stream.status === "error" || stream.status === "refused") && (
              <Banner status="error" title={t("Thread could not be loaded")} description={stream.reason} />
            )}
            {root && (
              <MessageRow
                message={root}
                principalId={principalId}
                people={people}
                poll={root.pollId ? polls[root.pollId] : undefined}
                cards={cards}
                cardsLoading={cardsRead.status === "loading"}
                entities={entities}
                actions={actions}
                hideThreadButton
                onReplyInline={() => undefined}
                onReact={onReact}
                onEdit={onEdit}
                onRetract={onRetract}
                onCreateRecordFromMessage={onCreateRecordFromMessage}
                onAttachFileToRecord={onAttachFileToRecord}
                onVotePoll={onVotePoll}
                onPeekRecord={onPeekRecord}
              />
            )}
            <Divider />
            {replies.length === 0 ? (
              <Text type="supporting" color="secondary">{t("No replies yet.")}</Text>
            ) : (
              <VStack gap={1}>
                {replies.map((reply) => (
                  <MessageRow
                    key={reply.id}
                    message={reply}
                    principalId={principalId}
                    people={people}
                    poll={reply.pollId ? polls[reply.pollId] : undefined}
                    cards={cards}
                    cardsLoading={cardsRead.status === "loading"}
                    entities={entities}
                    actions={actions}
                    hideThreadButton
                    onReplyInline={() => undefined}
                    onReact={onReact}
                    onEdit={onEdit}
                    onRetract={onRetract}
                    onCreateRecordFromMessage={onCreateRecordFromMessage}
                    onAttachFileToRecord={onAttachFileToRecord}
                    onVotePoll={onVotePoll}
                    onPeekRecord={onPeekRecord}
                  />
                ))}
              </VStack>
            )}
          </VStack>
        </LayoutContent>
      }
      footer={
        <LayoutFooter>
          <MessageComposer
            scopeKey={`${channelId}:thread:${threadRootId}`}
            channelId={channelId}
            threadRoot={threadRootId}
            onSend={onSend}
          />
        </LayoutFooter>
      }
    />
  );
}
