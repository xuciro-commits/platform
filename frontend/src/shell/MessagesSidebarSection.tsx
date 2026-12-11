import { Badge } from "@astryxdesign/core/Badge";
import { Divider } from "@astryxdesign/core/Divider";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { SideNavItem, SideNavSection } from "@astryxdesign/core/SideNav";
import { HStack, Stack, VStack } from "@astryxdesign/core/Stack";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import {
  BookmarkIcon,
  HashtagIcon,
  PlusIcon,
  SparklesIcon,
  UserIcon,
  UsersIcon,
} from "@heroicons/react/24/outline";
import { useMemo } from "react";
import { t } from "../i18n";
import { channelItemIcon, sidebarGroupIcon } from "../pages/channelIcons";
import type { MessagesSidebarView } from "../pages/messagesModel";
import { navigate } from "../router";
import { orderSidebarItems, sidebarOrderStyles, type useSidebarOrder } from "./useSidebarOrder";

type OrderController = ReturnType<typeof useSidebarOrder>;

type Props = {
  sidebar: MessagesSidebarView | undefined;
  activeChannel: string;
  order: OrderController;
  resolveOpenKey: (scope: string, activeKey: string, defaultOpenKey: string, validKeys: string[]) => string;
  setAccordionItem: (scope: string, targetKey: string, nextCollapsed: boolean) => void;
};

export function MessagesSidebarSection({ sidebar, activeChannel, order, resolveOpenKey, setAccordionItem }: Props) {
  const { orderMap, activeDrag, containerRef, slotRef, startDrag, preventNativeDrag } = order;
  const joinedChannels = useMemo(
    () => (sidebar ? sidebar.channels.filter((ch) => ch.joined || ch.kind === "open") : []),
    [sidebar],
  );
  const starredChannels = orderSidebarItems(joinedChannels.filter((ch) => ch.pinned), (ch) => ch.id, orderMap["msg:starred"]);
  const regularChannels = orderSidebarItems(joinedChannels.filter((ch) => !ch.pinned && !ch.group), (ch) => ch.id, orderMap["msg:channels"]);
  const groupedChannels = useMemo(() => {
    const map = new Map<string, typeof joinedChannels>();
    for (const ch of joinedChannels) {
      if (ch.pinned || !ch.group) continue;
      const list = map.get(ch.group) ?? [];
      list.push(ch);
      map.set(ch.group, list);
    }
    return [...map.entries()];
  }, [joinedChannels]);
  const directs = orderSidebarItems(sidebar ? sidebar.directs : [], (dm) => dm.channelId, orderMap["msg:directs"]);

  const msgGroupKeys = [
    ...(starredChannels.length > 0 ? ["msg:starred"] : []),
    ...groupedChannels.map(([groupName]) => `msg:custom:${groupName}`),
    "msg:channels",
    "msg:directs",
  ];
  const matchedCustomGroup = groupedChannels.find(([, list]) => list.some((ch) => ch.id === activeChannel));
  const activeMsgGroup = starredChannels.some((ch) => ch.id === activeChannel)
    ? "msg:starred"
    : matchedCustomGroup
      ? `msg:custom:${matchedCustomGroup[0]}`
      : directs.some((dm) => dm.channelId === activeChannel)
        ? "msg:directs"
        : activeChannel
          ? "msg:channels"
          : "";
  const openMsgGroupKey = resolveOpenKey("messages", activeMsgGroup, "msg:channels", msgGroupKeys);

  return (
    <>
      <Divider />
      <SideNavSection title={t("Channels")} isHeaderHidden>
        <VStack gap={0.5}>
          {starredChannels.length > 0 && (
            <SideNavItem
              size="sm"
              label={t("Starred")}
              icon={BookmarkIcon}
              collapsible={{
                isCollapsed: openMsgGroupKey !== "msg:starred",
                onCollapsedChange: (next) => setAccordionItem("messages", "msg:starred", next),
              }}
            >
              <VStack gap={0.5} data-nav-child="true" ref={containerRef("msg:starred")} xstyle={sidebarOrderStyles.container}>
                {starredChannels.map((ch) => {
                  const ids = starredChannels.map((entry) => entry.id);
                  const isDragging = activeDrag?.scope === "msg:starred" && activeDrag.id === ch.id;
                  return (
                    <Stack
                      key={ch.id}
                      ref={slotRef("msg:starred", ch.id)}
                      xstyle={[sidebarOrderStyles.slot, isDragging && sidebarOrderStyles.draggingSlot]}
                      onDragStart={preventNativeDrag}
                      onPointerDown={(event) => startDrag(event, "msg:starred", ch.id, ids)}
                    >
                      <SideNavItem
                        size="sm"
                        label={ch.name}
                        icon={channelItemIcon(ch.id, ch.kind)}
                        selectedIcon={channelItemIcon(ch.id, ch.kind, { selected: true })}
                        href={`/messages/channels?channel=${encodeURIComponent(ch.id)}`}
                        isSelected={activeChannel === ch.id}
                        endContent={ch.unreadCount > 0 ? <Badge variant="neutral" label={String(ch.unreadCount)} /> : undefined}
                      />
                    </Stack>
                  );
                })}
              </VStack>
            </SideNavItem>
          )}

          {groupedChannels.map(([groupName, rawGroupItems]) => {
            const scope = `msg:custom:${groupName}`;
            const groupItems = orderSidebarItems(rawGroupItems, (ch) => ch.id, orderMap[scope]);
            const ids = groupItems.map((ch) => ch.id);
            const customCollapsed = openMsgGroupKey !== scope;
            const GroupIcon = sidebarGroupIcon(groupName, groupItems, customCollapsed);
            return (
              <SideNavItem
                key={scope}
                size="sm"
                label={groupName}
                icon={GroupIcon}
                collapsible={{
                  isCollapsed: customCollapsed,
                  onCollapsedChange: (next) => setAccordionItem("messages", scope, next),
                }}
              >
                <VStack gap={0.5} data-nav-child="true" ref={containerRef(scope)} xstyle={sidebarOrderStyles.container}>
                  {groupItems.map((ch) => {
                    const isDragging = activeDrag?.scope === scope && activeDrag.id === ch.id;
                    return (
                      <Stack
                        key={ch.id}
                        ref={slotRef("msg:custom:" + groupName, ch.id)}
                        xstyle={[sidebarOrderStyles.slot, isDragging && sidebarOrderStyles.draggingSlot]}
                        onDragStart={preventNativeDrag}
                        onPointerDown={(event) => startDrag(event, scope, ch.id, ids)}
                      >
                        <SideNavItem
                          size="sm"
                          label={ch.name}
                          icon={channelItemIcon(ch.id, ch.kind, { insideGroup: true })}
                          selectedIcon={channelItemIcon(ch.id, ch.kind, { insideGroup: true, selected: true })}
                          href={`/messages/channels?channel=${encodeURIComponent(ch.id)}`}
                          isSelected={activeChannel === ch.id}
                          endContent={ch.unreadCount > 0 ? <Badge variant="neutral" label={String(ch.unreadCount)} /> : undefined}
                        />
                      </Stack>
                    );
                  })}
                </VStack>
              </SideNavItem>
            );
          })}

          <SideNavItem
            size="sm"
            label={t("Channels")}
            icon={HashtagIcon}
            collapsible={{
              isCollapsed: openMsgGroupKey !== "msg:channels",
              onCollapsedChange: (next) => setAccordionItem("messages", "msg:channels", next),
            }}
            actions={
              <Stack data-nav-action="true">
                <IconButton
                  variant="ghost"
                  size="sm"
                  label={t("New channel")}
                  tooltip={t("New channel")}
                  icon={<Icon icon={PlusIcon} size="sm" />}
                  onClick={() => void navigate("/messages/channels?create=channel")}
                />
              </Stack>
            }
          >
            <VStack gap={0.5} data-nav-child="true" ref={containerRef("msg:channels")} xstyle={sidebarOrderStyles.container}>
              {regularChannels.map((ch) => {
                const ids = regularChannels.map((entry) => entry.id);
                const isDragging = activeDrag?.scope === "msg:channels" && activeDrag.id === ch.id;
                return (
                  <Stack
                    key={ch.id}
                    ref={slotRef("msg:channels", ch.id)}
                    xstyle={[sidebarOrderStyles.slot, isDragging && sidebarOrderStyles.draggingSlot]}
                    onDragStart={preventNativeDrag}
                    onPointerDown={(event) => startDrag(event, "msg:channels", ch.id, ids)}
                  >
                    <SideNavItem
                      size="sm"
                      label={ch.name}
                      icon={channelItemIcon(ch.id, ch.kind)}
                      selectedIcon={channelItemIcon(ch.id, ch.kind, { selected: true })}
                      href={`/messages/channels?channel=${encodeURIComponent(ch.id)}`}
                      isSelected={activeChannel === ch.id}
                      endContent={ch.unreadCount > 0 ? <Badge variant="neutral" label={String(ch.unreadCount)} /> : undefined}
                    />
                  </Stack>
                );
              })}
            </VStack>
          </SideNavItem>

          <SideNavItem
            size="sm"
            label={t("Direct messages")}
            icon={UserIcon}
            collapsible={{
              isCollapsed: openMsgGroupKey !== "msg:directs",
              onCollapsedChange: (next) => setAccordionItem("messages", "msg:directs", next),
            }}
            actions={
              <Stack data-nav-action="true">
                <IconButton
                  variant="ghost"
                  size="sm"
                  label={t("New direct message")}
                  tooltip={t("New direct message")}
                  icon={<Icon icon={PlusIcon} size="sm" />}
                  onClick={() => void navigate("/messages/channels?create=direct")}
                />
              </Stack>
            }
          >
            <VStack gap={0.5} data-nav-child="true" ref={containerRef("msg:directs")} xstyle={sidebarOrderStyles.container}>
              {directs.map((dm) => {
                const ids = directs.map((entry) => entry.channelId);
                const isDragging = activeDrag?.scope === "msg:directs" && activeDrag.id === dm.channelId;
                const dmIcon = dm.isGroup ? UsersIcon : dm.agent ? SparklesIcon : UserIcon;
                return (
                  <Stack
                    key={dm.channelId}
                    ref={slotRef("msg:directs", dm.channelId)}
                    xstyle={[sidebarOrderStyles.slot, isDragging && sidebarOrderStyles.draggingSlot]}
                    onDragStart={preventNativeDrag}
                    onPointerDown={(event) => startDrag(event, "msg:directs", dm.channelId, ids)}
                  >
                    <SideNavItem
                      size="sm"
                      label={dm.name}
                      icon={dmIcon}
                      href={`/messages/channels?channel=${encodeURIComponent(dm.channelId)}`}
                      isSelected={activeChannel === dm.channelId}
                      endContent={
                        <HStack gap={1} vAlign="center">
                          {dm.online && !dm.isGroup && <StatusDot variant="success" label={t("Online")} />}
                          {dm.unreadCount > 0 ? <Badge variant="neutral" label={String(dm.unreadCount)} /> : undefined}
                        </HStack>
                      }
                    />
                  </Stack>
                );
              })}
            </VStack>
          </SideNavItem>
        </VStack>
      </SideNavSection>
    </>
  );
}
