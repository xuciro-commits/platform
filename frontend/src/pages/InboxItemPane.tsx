import { Button } from "@astryxdesign/core/Button";
import { DropdownMenu } from "@astryxdesign/core/DropdownMenu";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { Toolbar } from "@astryxdesign/core/Toolbar";
import {
  ArchiveBoxIcon,
  ArrowLeftIcon,
  ArrowUturnLeftIcon,
  CheckIcon,
  ClockIcon,
  EnvelopeIcon,
  EnvelopeOpenIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import { useEffect, useRef } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import { navigate } from "../router";
import { useRecordHref } from "../recordRoutes";
import { EntityAvatar, PersonLabel, ResolvedPersonAvatar, StatusValue, TemporalValue } from "../semantic";
import { useGutter } from "./frame";
import {
  type InboxIdentityValue,
  type InboxItem,
  directWork,
  inboxItemKey,
  kindOf,
  requiresDecision,
  snoozeChoices,
  type useInboxActions,
} from "./inbox";
import { InboxApprovalSection } from "./InboxApprovalSection";
import { InboxBatchProposalSection } from "./InboxBatchProposalCard";
import { InboxQuestionSection } from "./InboxQuestionCard";
import { RelatedRecord } from "./InboxRelatedRecord";
import { motionStyles } from "./motion";
import { AccessRequestDecisionCard } from "./rebac/AccessRequestDecisionCard";
import { todayISO, useMemberDirectoryMap, useUnitChoices } from "./rebac/shared";

const MESSAGE_MEASURE = 680;

type InboxActions = ReturnType<typeof useInboxActions>;

export function InboxIdentity({ identity }: { identity: InboxIdentityValue }) {
  if (identity.person) return <ResolvedPersonAvatar {...identity.person} size="sm" />;
  if (identity.icon) return <Icon icon={identity.icon} size="md" label={identity.name} />;
  return <EntityAvatar name={identity.name} size="sm" />;
}

function InboxAccessRequestSection({ requestId }: { requestId: string }) {
  const requests = useRead<Api.AccessRequest[]>("/v1/access-requests");
  const apps = useRead<Api.AppInfo[]>("/v1/apps");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const { nameOf: memberName } = useMemberDirectoryMap();
  const { unitName } = useUnitChoices();
  if (requests.status !== "ready") return null;
  const found = requests.data.find((candidate) => candidate.id === requestId);
  if (!found) return null;
  const appTitle = (id?: string) => (apps.status === "ready" ? apps.data.find((entry) => entry.id === id)?.title ?? id ?? "" : id ?? "");
  return (
    <AccessRequestDecisionCard
      request={found}
      appTitle={appTitle}
      unitLabel={unitName}
      memberName={memberName}
      today={todayISO()}
      actions={catalog.status === "ready" ? catalog.data : []}
    />
  );
}

export function InboxItemPane({
  item,
  identity,
  actions,
  onClose,
  isFullWidth,
}: {
  item: InboxItem;
  identity: InboxIdentityValue;
  actions: InboxActions;
  onClose: () => void;
  isFullWidth: boolean;
}) {
  const task = item.task;
  const gutter = useGutter();
  const { unitName } = useUnitChoices();
  const route = task?.dispatch;
  const routeView = item.intent === "routing" || item.intent === "available";
  const canToggleUnread = actions.canTriage && (!routeView && (item.kind === "notification" || Boolean(item.note) || directWork(item)));
  const unreadButton = canToggleUnread ? (
    <IconButton
      variant="ghost"
      size="sm"
      label={item.unread ? t("Mark as read") : t("Mark as unread")}
      tooltip={item.unread ? t("Mark as read") : t("Mark as unread")}
      icon={<Icon icon={item.unread ? EnvelopeOpenIcon : EnvelopeIcon} size="sm" />}
      onClick={() => void actions.setUnread(item, !item.unread)}
    />
  ) : null;

  const snoozeItems = [
    ...snoozeChoices().map((choice) => ({
      label: t(choice.label),
      onClick: () => void actions.setSnooze(item, choice.until, choice.label),
    })),
    ...(item.snoozedUntil
      ? [
          {
            label: t("Unsnooze"),
            onClick: () => void actions.setSnooze(item, ""),
          },
        ]
      : []),
  ];

  const snoozeButton = actions.canTriage && !routeView ? (
    <DropdownMenu
      hasChevron={false}
      placement="below"
      alignment="end"
      items={snoozeItems}
      renderTrigger={(props) => (
        <IconButton {...props} variant="ghost" size="sm" label={t("Snooze")} tooltip={t("Snooze")} icon={<Icon icon={ClockIcon} size="sm" />} />
      )}
    />
  ) : null;

  const archiveButton = actions.canTriage ? (
    <IconButton
      variant="ghost"
      size="sm"
      label={item.archived ? t("Restore") : t("Archive")}
      tooltip={item.archived ? t("Restore") : t("Archive")}
      icon={<Icon icon={item.archived ? ArrowUturnLeftIcon : ArchiveBoxIcon} size="sm" />}
      onClick={() => void actions.setArchived(item, !item.archived)}
    />
  ) : null;

  const triageControls = (
    <HStack gap={1} vAlign="center">
      {unreadButton}
      {snoozeButton}
      {archiveButton}
      {!isFullWidth && <IconButton variant="ghost" size="sm" label={t("Close")} tooltip={t("Close")} icon={<Icon icon={XMarkIcon} size="sm" />} onClick={onClose} />}
    </HStack>
  );

  const accessRequestId = task?.ref === "read:access-requests" && task.key?.startsWith("access:") ? task.key.slice(7) : undefined;
  const questionId = task?.ref?.startsWith("work.question/") ? task.ref.slice("work.question/".length) : undefined;
  const approvalId = task?.ref?.startsWith("work.approval/") ? task.ref.slice("work.approval/".length) : undefined;
  const proposalParts = task?.ref?.startsWith("read:proposal:") ? task.ref.slice("read:proposal:".length).split(":") : undefined;
  const proposalEngine = proposalParts?.[0];
  const proposalCallId = proposalParts && proposalParts.length > 1 ? proposalParts.slice(1).join(":") : undefined;
  const record =
    !approvalId &&
    item.ref &&
    !item.ref.startsWith("work.task/") &&
    !item.ref.startsWith("work.question/") &&
    !item.ref.startsWith("read:")
      ? item.ref
      : undefined;
  const recordHref = useRecordHref(true);

  return (
    <VStack key={inboxItemKey(item)} height="100%" xstyle={motionStyles.tabEnter}>
      <VStack paddingBlockStart={gutter} paddingInline={isFullWidth ? 0 : gutter}>
        <Toolbar
          label={t("Item")}
          startContent={
            isFullWidth ? (
              <Button label={t("Inbox")} variant="ghost" icon={<Icon icon={ArrowLeftIcon} size="sm" />} onClick={onClose} />
            ) : (
              <Heading level={2} maxLines={2} hasTruncateTooltip>
                {item.title}
              </Heading>
            )
          }
          endContent={triageControls}
        />
      </VStack>
      <StackItem size="fill">
        <VStack paddingInline={isFullWidth ? 0 : gutter} paddingBlockEnd={gutter} gap={4} isScrollable height="100%">
          {isFullWidth && (
            <Heading level={2} maxLines={2}>
              {item.title}
            </Heading>
          )}
          <HStack gap={2} vAlign="center">
            <InboxIdentity identity={identity} />
            <StackItem size="fill">
              <VStack gap={0.5}>
                <Text weight="semibold">{identity.name}</Text>
                <HStack gap={2} vAlign="center">
                  {identity.name !== identity.app && (
                    <Text type="supporting" color="secondary">
                      {identity.app}
                    </Text>
                  )}
                  <TemporalValue value={item.at} size="sm" surface="detail" color="secondary" />
                </HStack>
              </VStack>
            </StackItem>
          </HStack>
          <HStack gap={2} vAlign="center" wrap="wrap">
            <Token size="sm" label={kindOf(item)} />
            {task && (
              <StatusValue
                appearance="pill"
                tone={task.state === "open" ? "info" : task.state === "done" ? "success" : "neutral"}
                label={t(task.state === "open" ? "Open" : task.state === "done" ? "Done" : "Canceled")}
              />
            )}
            {item.archived && <StatusValue appearance="pill" tone="neutral" label={t("Archived")} />}
          </HStack>
          {(item.occurrences ?? 0) > 1 && (
            <Text color="secondary">
              {t("Occurrences")}: {item.occurrences}
            </Text>
          )}
          {item.body && (
            <VStack maxWidth={MESSAGE_MEASURE}>
              <Text>{item.body}</Text>
            </VStack>
          )}
          {item.contextBody && item.contextBody !== item.body && (
            <VStack gap={1} maxWidth={MESSAGE_MEASURE}>
              <Text weight="semibold">{t("Task details")}</Text>
              <Text>{item.contextBody}</Text>
            </VStack>
          )}
          <MetadataList>
            {route && (
              <>
                <MetadataListItem label={t("Delivery mode")}>
                  <Text type="body">{t(item.delivery === "direct" ? "Personal inbox and bell" : item.delivery === "pool"
                    ? "Visible to eligible staff; no group alert" : item.delivery === "claimed"
                      ? "Taken from the team queue" : "Not delivered")}</Text>
                </MetadataListItem>
                {route.role && <MetadataListItem label={t("Queue")}>
                  <Text type="body">{route.unit ? `${unitName(route.unit)} · ${t(route.role)}` : t(route.role)}</Text>
                </MetadataListItem>}
                {route.cause && <MetadataListItem label={t("Originating action")}><Text type="body">{route.cause}</Text></MetadataListItem>}
                {item.routeReason && <MetadataListItem label={t("Why it is blocked")}><Text type="body">{item.routeReason}</Text></MetadataListItem>}
              </>
            )}
            {record && (
              <MetadataListItem label={t("Record")}>
                <RelatedRecord reference={record} withheld={item.note?.withheld || item.task?.withheld} />
              </MetadataListItem>
            )}
            {task?.assignee && (
              <MetadataListItem label={t("Assignee")}>
                <PersonLabel name={task.assignee} />
              </MetadataListItem>
            )}
            {item.record?.due && (
              <MetadataListItem label={t("Due")}>
                <TemporalValue value={item.record.due} kind={item.record.due.length === 10 ? "date" : "datetime"} size="md" surface="detail" />
              </MetadataListItem>
            )}
            {task?.due && (
              <MetadataListItem label={t("Due")}>
                <TemporalValue value={task.due} kind={task.due.length === 10 ? "date" : "datetime"} size="md" surface="detail" />
              </MetadataListItem>
            )}
            {item.snoozedUntil && (
              <MetadataListItem label={t("Snoozed until")}>
                <TemporalValue value={item.snoozedUntil} kind="datetime" size="md" surface="detail" />
              </MetadataListItem>
            )}
            {task?.answer && (
              <MetadataListItem label={t("Answer")}>
                <Text type="body">{task.answerTitles?.[task.answers?.indexOf(task.answer) ?? -1] ?? task.answer}</Text>
              </MetadataListItem>
            )}
          </MetadataList>
          {item.record && recordHref && (
            <HStack gap={2}>
              <Button label={t("Open full page")} variant="primary" href={recordHref(item.record.type, item.record.id)} />
            </HStack>
          )}
          {accessRequestId && <InboxAccessRequestSection requestId={accessRequestId} />}
          {questionId && <InboxQuestionSection questionId={questionId} />}
          {approvalId && <InboxApprovalSection id={approvalId} />}
          {proposalEngine && proposalCallId && <InboxBatchProposalSection engine={proposalEngine} callId={proposalCallId} />}
          {item.intent === "available" && actions.canTake && (
            <HStack gap={2} wrap="wrap">
              <Button label={t("Take ownership")} variant="primary" isDisabled={actions.taking}
                onClick={async () => {
                  if (await actions.takeWork(item)) void navigate("/home/inbox/todo?focus=" + encodeURIComponent(inboxItemKey(item)));
                }} />
            </HStack>
          )}
          {task?.state === "open" && !task.dispatch && !requiresDecision(item) && (
            <HStack gap={2} wrap="wrap">
              {task.answers?.length ? (
                task.answers.map((answer, index) => (
                  <Button
                    key={answer}
                    label={t(task.answerTitles?.[index] ?? answer)}
                    variant={index === 0 ? "primary" : "secondary"}
                    onClick={() => void actions.runTaskAction(item, "work.task.complete", { answer })}
                  />
                ))
              ) : (
                <Button
                  label={t("Done")}
                  variant="primary"
                  icon={<Icon icon={CheckIcon} size="sm" />}
                  onClick={() => void actions.runTaskAction(item, "work.task.complete")}
                />
              )}
              {!task.assignee && <Button label={t("Take")} variant="secondary" onClick={() => void actions.runTaskAction(item, "work.task.claim")} />}
            </HStack>
          )}
          {task && !task.dispatch && task.state !== "open" && !requiresDecision(item) && actions.canReopenTask && (
            <HStack gap={2} wrap="wrap">
              <Button
                label={t("Reopen")}
                variant="secondary"
                icon={<Icon icon={ArrowUturnLeftIcon} size="sm" />}
                onClick={() => void actions.runTaskAction(item, "work.task.reopen")}
              />
            </HStack>
          )}
        </VStack>
      </StackItem>
    </VStack>
  );
}
