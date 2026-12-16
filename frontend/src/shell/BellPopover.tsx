import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { Item } from "@astryxdesign/core/Item";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Popover } from "@astryxdesign/core/Popover";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Tooltip } from "@astryxdesign/core/Tooltip";
import { BellIcon, CheckIcon, Cog6ToothIcon, ExclamationTriangleIcon, InboxIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import {
  type InboxIdentityValue,
  type InboxItem,
  inboxItemKey,
  kindOf,
  useInboxActions,
  useInboxIdentity,
  useInboxSummaryData,
} from "../pages/inbox";
import { motionStyles } from "../pages/motion";
import { navigate } from "../router";
import { EntityAvatar, ResolvedPersonAvatar, TemporalValue } from "../semantic";
import { openSettingsPanel } from "./MemberMenu";

const styles = stylex.create({
  anchor: { position: "relative" },
  anchorFull: { position: "relative", width: "100%" },
  unread: { position: "absolute", insetBlockStart: 0, insetInlineEnd: 0, pointerEvents: "none" },
  trailing: { position: "absolute", insetBlock: 0, insetInlineEnd: 8, pointerEvents: "none" },
  expandedButton: { justifyContent: "flex-start", paddingInline: 8 },
  expandedButtonWithTrailing: { paddingInlineEnd: 44 },
  feed: { maxHeight: 340, overflowY: "auto" },
});

type Scope = "unread" | "todo" | "all";

function PreviewAvatar({ identity }: { identity: InboxIdentityValue }) {
  if (identity.person) return <ResolvedPersonAvatar {...identity.person} size="sm" />;
  if (identity.icon) return <Icon icon={identity.icon} size="md" label={identity.name} />;
  return <EntityAvatar name={identity.name} size="sm" />;
}

function previewPath(scope: Scope) {
  if (scope === "todo") return "/v1/inbox/items?tab=todo&limit=8";
  if (scope === "unread") return "/v1/inbox/items?tab=all&unread=1&limit=8";
  return "/v1/inbox/items?tab=all&limit=8";
}

export function BellPopover({
  compact,
  expanded,
  onNavigate,
}: {
  compact?: boolean;
  expanded?: boolean;
  onNavigate?: () => void;
}) {
  const summary = useInboxSummaryData();
  const [isOpen, setIsOpen] = useState(false);
  const [scope, setScope] = useState<Scope>("unread");
  const read = useRead<Api.InboxListPage>(isOpen ? previewPath(scope) : null);
  const identityOf = useInboxIdentity();
  const actions = useInboxActions();

  const unread = summary.unread;
  const bellTip = unread ? `${t("Notifications")} (${unread})` : t("Notifications");
  const items = (read.status === "ready" ? read.data.items : []) as InboxItem[];

  const openInboxItem = (item: InboxItem) => {
    setIsOpen(false);
    onNavigate?.();
    const targetTab = item.intent === "alert" ? "/home/inbox/alerts" : item.kind !== "notification" ? "/home/inbox/todo" : "/home/inbox";
    void navigate(`${targetTab}?focus=${encodeURIComponent(inboxItemKey(item))}`);
  };

  const openDestination = (href: string) => {
    setIsOpen(false);
    onNavigate?.();
    void navigate(href);
  };

  const content = (
    <VStack gap={0}>
      <VStack padding={3} gap={2}>
        <HStack gap={2} vAlign="center" hAlign="between">
          <HStack gap={2} vAlign="center">
            <Heading level={3}>{t("Notifications")}</Heading>
            {unread > 0 && <Badge variant="neutral" label={String(unread)} />}
          </HStack>
          <HStack gap={1} vAlign="center">
            <IconButton
              variant="ghost"
              size="sm"
              label={t("Mark all as read")}
              tooltip={t("Mark all as read")}
              icon={<Icon icon={CheckIcon} size="sm" />}
              isDisabled={unread === 0 || !actions.canTriage}
              onClick={() => void actions.markAllRead()}
            />
            <IconButton
              variant="ghost"
              size="sm"
              label={t("Notification settings")}
              tooltip={t("Notification settings")}
              icon={<Icon icon={Cog6ToothIcon} size="sm" />}
              onClick={() => {
                setIsOpen(false);
                onNavigate?.();
                openSettingsPanel("notifications");
              }}
            />
          </HStack>
        </HStack>
        <SegmentedControl label={t("Notifications")} size="sm" layout="fill" value={scope} onChange={(next) => setScope(next as Scope)}>
          <SegmentedControlItem value="unread" label={t("Unread")} />
          <SegmentedControlItem value="todo" label={t("To do")} />
          <SegmentedControlItem value="all" label={t("All")} />
        </SegmentedControl>
      </VStack>
      <Divider />
      <VStack padding={1} gap={0.5} xstyle={styles.feed}>
        {read.status === "loading" &&
          [0, 1, 2].map((index) => (
            <VStack key={index} padding={1}>
              <Skeleton height={44} index={index} />
            </VStack>
          ))}
        {read.status === "ready" && items.length === 0 && (
          <VStack padding={4}>
            <EmptyState
              title={t("You are all caught up")}
              description={scope === "todo" ? t("No open tasks or approvals waiting on you.") : t("No unread notifications.")}
            />
          </VStack>
        )}
        {read.status === "ready" &&
          items.map((item) => {
            const identity = identityOf(item);
            return (
              <Item
                key={inboxItemKey(item)}
                density="balanced"
                align="first-line"
                startContent={<PreviewAvatar identity={identity} />}
                label={<Text weight={item.unread ? "semibold" : "normal"} maxLines={1}>{item.title}</Text>}
                description={
                  <Text type="supporting" color="secondary" maxLines={1}>
                    {`${identity.name} · ${kindOf(item)}${item.body ? " — " + item.body : ""}`}
                  </Text>
                }
                endContent={
                  <HStack gap={1} vAlign="center">
                    <TemporalValue value={item.at} mode="compact" surface="cell" size="sm" />
                    {item.unread && <StatusDot variant="accent" label={t("Unread")} />}
                  </HStack>
                }
                onClick={() => openInboxItem(item)}
              />
            );
          })}
      </VStack>
      <Divider />
      <HStack padding={2} gap={1} vAlign="center" hAlign="between">
        <Button
          label={t("Inbox")}
          variant="ghost"
          size="sm"
          icon={<Icon icon={InboxIcon} size="sm" />}
          onClick={() => openDestination("/home/inbox")}
        />
        <StackItem size="fill" />
        {summary.alerts > 0 && (
          <Button
            label={t("Alerts ({count})").replace("{count}", String(summary.alerts))}
            variant="ghost"
            size="sm"
            icon={<Icon icon={ExclamationTriangleIcon} size="sm" />}
            onClick={() => openDestination("/operations/alerts")}
          />
        )}
      </HStack>
    </VStack>
  );

  return (
    <Popover
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      placement={compact ? "below" : "end"}
      alignment={compact ? "end" : "start"}
      presentation="adaptive"
      width={380}
      padding={0}
      label={t("Notifications")}
      content={content}
    >
      {expanded && !compact ? (
        <VStack xstyle={styles.anchorFull}>
          <Button
            width="100%"
            label={t("Notifications")}
            variant={isOpen ? "secondary" : "ghost"}
            icon={<Icon icon={BellIcon} />}
            xstyle={[styles.expandedButton, unread > 0 && styles.expandedButtonWithTrailing]}
          />
          {unread > 0 && (
            <HStack gap={1} vAlign="center" xstyle={styles.trailing}>
              {summary.alerts > 0 && <StatusDot variant="error" label={t("Unread")} />}
              <Badge variant="neutral" label={String(unread)} />
            </HStack>
          )}
        </VStack>
      ) : (
        <VStack xstyle={styles.anchor}>
          <Tooltip content={bellTip} placement={compact ? "below" : "end"}>
            <IconButton label={t("Notifications")} variant={isOpen ? "secondary" : "ghost"} icon={<Icon icon={BellIcon} />} />
          </Tooltip>
          {unread > 0 && (
            <StatusDot
              variant={summary.alerts > 0 ? "error" : "accent"}
              label={t("Unread")}
              xstyle={[styles.unread, motionStyles.popEnter]}
            />
          )}
        </VStack>
      )}
    </Popover>
  );
}
