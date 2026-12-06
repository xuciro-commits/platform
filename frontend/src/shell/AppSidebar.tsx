import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { DropdownMenu } from "@astryxdesign/core/DropdownMenu";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { Kbd } from "@astryxdesign/core/Kbd";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SideNav, SideNavItem, SideNavSection } from "@astryxdesign/core/SideNav";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import { useToast } from "@astryxdesign/core/Toast";
import { Tooltip } from "@astryxdesign/core/Tooltip";
import {
  BookmarkSquareIcon,
  ChevronDoubleLeftIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  FolderIcon,
  HashtagIcon,
  LockClosedIcon,
  PlusIcon,
  SparklesIcon,
  TrashIcon,
  UserIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useMemo, useState } from "react";
import { type App, type NavItem, pathOf, sectionItems } from "../apps";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import type { MessagesSidebarView, MessagesSummaryView } from "../pages/messagesModel";
import { navigate, useSearch } from "../router";
import { TenantSwitcher } from "./TenantSwitcher";

type Preference = { entity: string; pinned?: string[] };

const styles = stylex.create({
  sidebar: { backgroundColor: colorVars["--color-background-body"] },
});

function readCollapsed(storageKey: string): Record<string, boolean> {
  if (!storageKey) return {};
  try {
    const raw = localStorage.getItem(storageKey);
    return raw ? (JSON.parse(raw) as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

export function AppSidebar({ app, item, apps, object, listPath, onCollapse, inDrawer }: { app: App; item?: NavItem; apps: App[]; object?: string; listPath?: string; onCollapse?: () => void; inDrawer?: boolean }) {
  const search = useSearch();
  const params = useMemo(() => new URLSearchParams(search), [search]);
  const selected = params.get("saved");
  const activeChannel = params.get("channel") ?? "";
  const isMessagesApp = app.id === "messages";
  const msgSummary = useRead<MessagesSummaryView>(isMessagesApp ? "/v1/messages/summary" : null);
  const msgSidebar = useRead<MessagesSidebarView>(isMessagesApp ? "/v1/messages/sidebar" : null);

  const domain = object ? encodeURIComponent(JSON.stringify([["entity", "=", object]])) : "";
  const views = useRead<Api.RecordPage>(object ? `/v1/records/work.view?domain=${domain}&limit=200` : null);
  const preferences = useRead<Api.RecordPage>(object ? "/v1/records/work.viewpreference?limit=200" : null);
  const me = useRead<Api.MeView>("/v1/me");
  const storageKey = me.status === "ready" ? `platform:nav-collapsed:${me.data.tenantId}:${me.data.principalId}:${app.id}` : "";
  const [revision, setRevision] = useState(0);
  const collapsedMap = useMemo(() => readCollapsed(storageKey), [storageKey, revision]);
  const setGroupCollapsed = (groupId: string, next: boolean) => {
    if (storageKey) {
      try {
        const updated = { ...readCollapsed(storageKey), [groupId]: next };
        localStorage.setItem(storageKey, JSON.stringify(updated));
      } catch {
        setRevision((value) => value + 1);
        return;
      }
    }
    setRevision((value) => value + 1);
  };
  const catalog = useRead<Api.Action[]>(app.packageId && app.hasDemo ? "/v1/actions" : null);
  const clearDemo = catalog.status === "ready" ? catalog.data.find((action) => action.schema === "platform.package.clear-demo") : undefined;
  const [confirmClear, setConfirmClear] = useState(false);
  const [clearing, setClearing] = useState(false);
  const toast = useToast();
  const pinned = preferences.status === "ready"
    ? new Set((preferences.data.records as Preference[]).find((entry) => entry.entity === object)?.pinned ?? [])
    : new Set<string>();
  const saved = views.status === "ready"
    ? [...(views.data.records as Api.SavedView[])].sort((left, right) => Number(pinned.has(right.id)) - Number(pinned.has(left.id)))
    : [];
  const runClearDemo = async () => {
    if (!clearDemo || !app.packageId) return;
    setClearing(true);
    try {
      await send(clearDemo, app.packageId, { id: app.packageId });
      reread();
      setConfirmClear(false);
      toast({ body: t("Demo data cleared") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setClearing(false);
    }
  };
  const header = onCollapse ? (
    <HStack gap={1} vAlign="center" minHeight={32} paddingBlockStart={1}>
      <StackItem size="fill">
        <TenantSwitcher />
      </StackItem>
      <Tooltip content={<HStack gap={2} vAlign="center">{t("Hide sidebar")}<Kbd keys="mod+b" /></HStack>} placement="end">
        <IconButton label={t("Hide sidebar")} variant="ghost" size="sm" icon={<Icon icon={ChevronDoubleLeftIcon} />} onClick={onCollapse} />
      </Tooltip>
    </HStack>
  ) : inDrawer ? undefined : (
    <DropdownMenu
      button={{ label: t(app.label), variant: "ghost", width: "100%" }}
      items={apps.map((candidate) => ({ label: t(candidate.label), onClick: () => navigate(pathOf(candidate)) }))}
    />
  );
  const footer = app.packageId && app.hasDemo && clearDemo ? (
    <VStack gap={1} padding={2}>
      <Divider />
      <Button
        label={t("Clear demo data")}
        icon={<Icon icon={TrashIcon} size="sm" />}
        variant="ghost"
        size="sm"
        width="100%"
        onClick={() => setConfirmClear(true)}
      />
    </VStack>
  ) : undefined;

  const joinedChannels = msgSidebar.status === "ready" ? msgSidebar.data.channels.filter((ch) => ch.joined || ch.kind === "open") : [];
  const starredChannels = joinedChannels.filter((ch) => ch.pinned);
  const regularChannels = joinedChannels.filter((ch) => !ch.pinned && !ch.group);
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
  const directs = msgSidebar.status === "ready" ? msgSidebar.data.directs : [];
  const totalUnreads = msgSummary.status === "ready"
    ? msgSummary.data.unreadChannels + msgSummary.data.unreadDirect + msgSummary.data.unreadMentions
    : 0;

  return (
    <>
      <SideNav aria-label={t("Primary navigation")} header={header} footer={footer} xstyle={onCollapse && styles.sidebar}>
        {app.sections.map((section) => {
          const sectionKey = `section:${section.id ?? section.title}`;
          const canFold = Boolean(section.title) && (app.sections.length > 1 || Boolean(section.collapsed));
          const defaultFolded = Boolean(section.collapsed) || (app.group === "installed" && section.title === "Additional operations");
          const sectionActive = sectionItems(section).some((entry) => entry.id === item?.id);
          const sectionCollapsed = canFold && !sectionActive && (collapsedMap[sectionKey] ?? defaultFolded);
          const sectionTitle = section.title ? t(section.title) : "";
          const sectionToggle = canFold ? (
            <IconButton
              variant="ghost"
              size="sm"
              aria-expanded={!sectionCollapsed}
              label={t(sectionCollapsed ? "Expand {section}" : "Collapse {section}").replace("{section}", sectionTitle)}
              icon={<Icon icon={sectionCollapsed ? ChevronRightIcon : ChevronDownIcon} size="sm" />}
              onClick={() => setGroupCollapsed(sectionKey, !sectionCollapsed)}
            />
          ) : undefined;
          return (
            <SideNavSection key={section.id ?? section.title} title={sectionTitle} endContent={sectionToggle}>
              {!sectionCollapsed && section.items.map((entry) => {
                const isChannelDirectory = isMessagesApp && entry.id === "channels";
                const itemSelected = entry.id === item?.id && (!isChannelDirectory || !activeChannel);
                const unreadBadge = isMessagesApp && entry.id === "unreads" && totalUnreads > 0
                  ? <Badge variant="neutral" label={String(totalUnreads)} />
                  : undefined;
                return (
                  <SideNavItem
                    key={entry.id}
                    label={t(entry.label)}
                    icon={entry.icon}
                    href={pathOf(app, entry)}
                    isSelected={itemSelected}
                    endContent={unreadBadge}
                  />
                );
              })}
              {!sectionCollapsed && (section.groups ?? []).map((group) => {
                const containsActive = group.items.some((entry) => entry.id === item?.id);
                const isCollapsed = containsActive ? false : (collapsedMap[group.id] ?? Boolean(group.collapsed));
                return (
                  <SideNavItem
                    key={group.id}
                    label={t(group.title)}
                    icon={FolderIcon}
                    collapsible={{ isCollapsed, onCollapsedChange: (next) => setGroupCollapsed(group.id, next) }}
                  >
                    {group.items.map((entry) => (
                      <SideNavItem
                        key={entry.id}
                        label={t(entry.label)}
                        icon={entry.icon}
                        href={pathOf(app, entry)}
                        isSelected={entry.id === item?.id}
                      />
                    ))}
                  </SideNavItem>
                );
              })}
            </SideNavSection>
          );
        })}

        {isMessagesApp && starredChannels.length > 0 && (
          <SideNavSection title={t("Starred")}>
            {starredChannels.map((ch) => (
              <SideNavItem
                key={ch.id}
                label={ch.name}
                icon={ch.kind === "private" ? LockClosedIcon : HashtagIcon}
                href={`/messages/channels?channel=${encodeURIComponent(ch.id)}`}
                isSelected={activeChannel === ch.id}
                endContent={ch.unreadCount > 0 ? <Badge variant="neutral" label={String(ch.unreadCount)} /> : undefined}
              />
            ))}
          </SideNavSection>
        )}

        {isMessagesApp && groupedChannels.map(([groupName, groupItems]) => (
          <SideNavSection key={`custom:${groupName}`} title={groupName}>
            {groupItems.map((ch) => (
              <SideNavItem
                key={ch.id}
                label={ch.name}
                icon={ch.kind === "private" ? LockClosedIcon : HashtagIcon}
                href={`/messages/channels?channel=${encodeURIComponent(ch.id)}`}
                isSelected={activeChannel === ch.id}
                endContent={ch.unreadCount > 0 ? <Badge variant="neutral" label={String(ch.unreadCount)} /> : undefined}
              />
            ))}
          </SideNavSection>
        ))}

        {isMessagesApp && (
          <SideNavSection
            title={t("Channels")}
            endContent={
              <IconButton
                variant="ghost"
                size="sm"
                label={t("New channel")}
                tooltip={t("New channel")}
                icon={<Icon icon={PlusIcon} size="sm" />}
                onClick={() => void navigate("/messages/channels?create=channel")}
              />
            }
          >
            {regularChannels.map((ch) => (
              <SideNavItem
                key={ch.id}
                label={ch.name}
                icon={ch.kind === "private" ? LockClosedIcon : HashtagIcon}
                href={`/messages/channels?channel=${encodeURIComponent(ch.id)}`}
                isSelected={activeChannel === ch.id}
                endContent={ch.unreadCount > 0 ? <Badge variant="neutral" label={String(ch.unreadCount)} /> : undefined}
              />
            ))}
          </SideNavSection>
        )}

        {isMessagesApp && (
          <SideNavSection
            title={t("Direct messages")}
            endContent={
              <IconButton
                variant="ghost"
                size="sm"
                label={t("New direct message")}
                tooltip={t("New direct message")}
                icon={<Icon icon={PlusIcon} size="sm" />}
                onClick={() => void navigate("/messages/channels?create=direct")}
              />
            }
          >
            {directs.map((dm) => (
              <SideNavItem
                key={dm.channelId}
                label={dm.name}
                icon={dm.agent ? SparklesIcon : UserIcon}
                href={`/messages/channels?channel=${encodeURIComponent(dm.channelId)}`}
                isSelected={activeChannel === dm.channelId}
                endContent={
                  <HStack gap={1} vAlign="center">
                    {dm.online && <StatusDot variant="success" label={t("Online")} />}
                    {dm.unreadCount > 0 && <Badge variant="neutral" label={String(dm.unreadCount)} />}
                  </HStack>
                }
              />
            ))}
          </SideNavSection>
        )}

        {object && listPath && saved.length > 0 && (
          <SideNavSection title={t("Saved views")}>
            {saved.map((view) => (
              <SideNavItem
                key={view.id}
                label={view.title}
                icon={BookmarkSquareIcon}
                href={`${listPath}?view=${encodeURIComponent(view.state)}&saved=${encodeURIComponent(view.id)}`}
                isSelected={view.id === selected}
              />
            ))}
          </SideNavSection>
        )}
      </SideNav>
      {confirmClear && (
        <AlertDialog
          isOpen
          onOpenChange={(open) => !open && !clearing && setConfirmClear(false)}
          title={t("Clear demo data for {app}?").replace("{app}", t(app.label))}
          description={t("This archives the sample records installed with this app. Your settings, reference data, and any records you created stay.")}
          cancelLabel={t("Cancel")}
          actionLabel={t("Clear demo data")}
          actionVariant="destructive"
          isActionLoading={clearing}
          onAction={() => void runClearDemo()}
        />
      )}
    </>
  );
}
