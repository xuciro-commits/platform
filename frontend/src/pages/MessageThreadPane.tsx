import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { DrawerHeader } from "@astryxdesign/core/Drawer";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { CheckIcon, PencilSquareIcon, TagIcon, XMarkIcon } from "@heroicons/react/24/outline";
import { useEffect, useMemo, useState } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import { MessageComposer } from "./MessageComposer";
import { MessageRow } from "./MessageRow";
import {
  type AsyncDone,
  type MessageAttachment,
  type MessageItemView,
  resolveThreadTopic,
  useMessageStream,
  useObjectCards,
} from "./messagesModel";

export function MessageThreadPane({
  channelId,
  threadRootId,
  rootFallback,
  autoEditTopic,
  tenantId,
  principalId,
  channelParticipants = [],
  entities,
  actions,
  onClose,
  onUpdateTopic,
  onSend,
  onReact,
  onEdit,
  onRetract,
  onForwardMessage,
  onSaveMessage,
  onCreateTodoFromMessage,
  onCreateRecordFromMessage,
  onAttachFileToRecord,
  onVotePoll,
  onPeekRecord,
}: {
  channelId: string;
  threadRootId: string;
  rootFallback?: MessageItemView;
  autoEditTopic?: boolean;
  tenantId?: string;
  principalId: string;
  channelParticipants?: string[];
  entities: Api.EntityInfo[];
  actions: Api.Action[];
  onClose: () => void;
  onUpdateTopic?: (rootMessageId: string, topic: string) => AsyncDone;
  onSend: (payload: {
    body: string;
    replyTo?: string;
    threadRoot?: string;
    refs: string[];
    mentions?: string[];
    attachments: MessageAttachment[];
    clientBatchId: string;
  }) => AsyncDone;
  onReact: (messageId: string, emoji: string) => void;
  onEdit: (messageId: string, body: string) => AsyncDone;
  onRetract: (messageId: string) => void;
  onForwardMessage?: (message: MessageItemView) => void;
  onSaveMessage?: (message: MessageItemView) => void;
  onCreateTodoFromMessage?: (message: MessageItemView) => void;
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

  const currentTopic = resolveThreadTopic(root);
  const [editingTopic, setEditingTopic] = useState(Boolean(autoEditTopic));
  const [topicDraft, setTopicDraft] = useState(currentTopic);
  const [savingTopic, setSavingTopic] = useState(false);
  const [replyTarget, setReplyTarget] = useState<MessageItemView | null>(null);

  useEffect(() => {
    setTopicDraft(currentTopic);
  }, [currentTopic, threadRootId]);

  useEffect(() => {
    if (autoEditTopic) {
      setEditingTopic(true);
    }
  }, [autoEditTopic, threadRootId]);

  const allRefs = useMemo(() => {
    const list: string[] = [];
    if (root?.refs) list.push(...root.refs);
    for (const entry of replies) if (entry.refs) list.push(...entry.refs);
    return list;
  }, [root, replies]);

  const cardsRead = useObjectCards(allRefs);
  const cards = cardsRead.status === "ready" ? cardsRead.data.cards : undefined;

  const commitTopic = async () => {
    if (!onUpdateTopic || savingTopic) return;
    setSavingTopic(true);
    try {
      await onUpdateTopic(threadRootId, topicDraft.trim());
      setEditingTopic(false);
    } finally {
      setSavingTopic(false);
    }
  };

  return (
    <Layout
      height="fill"
      padding={4}
      header={<DrawerHeader title={currentTopic || t("Thread")} onOpenChange={(open) => !open && onClose()} />}
      content={
        <LayoutContent isScrollable>
          <VStack gap={3}>
            {onUpdateTopic && (
              editingTopic ? (
                <HStack gap={1.5} vAlign="end">
                  <StackItem size="fill">
                    <TextInput
                      label={t("Thread title")}
                      placeholder={t("Summarize what this thread is about…")}
                      hasAutoFocus
                      value={topicDraft}
                      isDisabled={savingTopic}
                      onChange={setTopicDraft}
                      onKeyDown={(event) => {
                        if (event.key === "Enter") {
                          event.preventDefault();
                          void commitTopic();
                        } else if (event.key === "Escape") {
                          event.preventDefault();
                          setTopicDraft(currentTopic);
                          setEditingTopic(false);
                        }
                      }}
                    />
                  </StackItem>
                  <IconButton
                    size="sm"
                    variant="secondary"
                    label={t("Save")}
                    isLoading={savingTopic}
                    icon={<Icon icon={CheckIcon} size="sm" />}
                    onClick={() => void commitTopic()}
                  />
                  <IconButton
                    size="sm"
                    variant="ghost"
                    label={t("Cancel")}
                    icon={<Icon icon={XMarkIcon} size="sm" />}
                    onClick={() => {
                      setTopicDraft(currentTopic);
                      setEditingTopic(false);
                    }}
                  />
                </HStack>
              ) : (
                <HStack gap={1.5} vAlign="center" hAlign="between">
                  <HStack gap={1.5} vAlign="center">
                    <Icon icon={TagIcon} size="sm" color="secondary" />
                    <Text type="supporting" weight={currentTopic ? "medium" : "normal"} color={currentTopic ? "primary" : "secondary"}>
                      {currentTopic || t("No thread title yet")}
                    </Text>
                  </HStack>
                  <Button
                    size="sm"
                    variant="ghost"
                    icon={<Icon icon={PencilSquareIcon} size="sm" />}
                    label={currentTopic ? t("Edit thread title") : t("Set thread title")}
                    onClick={() => {
                      setTopicDraft(currentTopic);
                      setEditingTopic(true);
                    }}
                  />
                </HStack>
              )
            )}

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
                onReplyInline={(target) => setReplyTarget(target)}
                onReact={onReact}
                onEdit={onEdit}
                onRetract={onRetract}
                onForwardMessage={onForwardMessage}
                onSaveMessage={onSaveMessage}
                onCreateTodoFromMessage={onCreateTodoFromMessage}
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
                    onReplyInline={(target) => setReplyTarget(target)}
                    onReact={onReact}
                    onEdit={onEdit}
                    onRetract={onRetract}
                    onForwardMessage={onForwardMessage}
                    onSaveMessage={onSaveMessage}
                    onCreateTodoFromMessage={onCreateTodoFromMessage}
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
            replyTo={replyTarget}
            replyAuthorName={replyTarget ? (people[replyTarget.by] ?? replyTarget.by) : undefined}
            people={people}
            entities={entities}
            actions={actions}
            channelRefs={allRefs}
            channelCards={cards}
            channelParticipants={channelParticipants}
            tenantId={tenantId}
            principalId={principalId}
            onClearReply={() => setReplyTarget(null)}
            onSend={onSend}
          />
        </LayoutFooter>
      }
    />
  );
}
