import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { useContainerReveal, useMediaQuery } from "@astryxdesign/core/hooks";
import type { UseContainerRevealReturn } from "@astryxdesign/core/hooks";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, Layout, LayoutContent, LayoutHeader, LayoutPanel, StackItem, VStack } from "@astryxdesign/core/Layout";
import { ResizeHandle, useResizable } from "@astryxdesign/core/Resizable";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Tab, TabList } from "@astryxdesign/core/TabList";
import { Table, pixel, proportional, useTableRowStatus } from "@astryxdesign/core/Table";
import type { TableColumn, TablePlugin } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { ToggleButton } from "@astryxdesign/core/ToggleButton";
import { Token } from "@astryxdesign/core/Token";
import { VisuallyHidden } from "@astryxdesign/core/VisuallyHidden";
import {
  ArchiveBoxIcon,
  ArrowPathIcon,
  ArrowUturnLeftIcon,
  CheckIcon,
  Cog6ToothIcon,
  EnvelopeIcon,
  EnvelopeOpenIcon,
  MagnifyingGlassIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { type Api, reread, useRead } from "../host";
import { t } from "../i18n";
import { navigate, usePath, useSearch } from "../router";
import { PersonLabel, TemporalValue } from "../semantic";
import { useIsDark } from "../shell/appearance";
import { openSettingsPanel } from "../shell/MemberMenu";
import { PageTitle, useGutter } from "./frame";
import {
  type InboxItem,
  type InboxTab,
  directWork,
  inboxItemKey,
  inboxTabs,
  kindOf,
  requiresDecision,
  snoozeChoices,
  useInbox,
  useInboxActions,
  useInboxIdentity,
  useInboxSummary,
} from "./inbox";
import { InboxIdentity, InboxItemPane } from "./InboxItemPane";
import { useListWindow } from "./ListWindow";
import { motionStyles } from "./motion";

const base = "/home/inbox";
const HOVER_INTENT_MS = 90;
const SINGLE_SURFACE_BELOW = 900;
const STACK_ROWS_BELOW = 560;
const PANE_DEFAULT_SHARE = 0.55;
const PANE_MIN_WIDTH = 400;
const LIST_MIN_WIDTH = 320;
const OPEN_CELL_STYLE = { backgroundColor: "var(--color-accent-muted)" };

const styles = stylex.create({
  claimCell: { flexBasis: "100%", flexShrink: 0 },
  clip: { overflow: "hidden" },
  searchField: { width: 220 },
  emptyArtwork: (dark: boolean) => ({
    width: 240,
    aspectRatio: "16 / 10",
    backgroundImage: "url(/media/anatomy/inbox-empty." + (dark ? "dark" : "light") + ".svg)",
    backgroundPosition: "center",
    backgroundSize: "contain",
    backgroundRepeat: "no-repeat",
  }),
});

const INTERACTIVE_WITHIN_ROW = 'button, input, a, label, dialog, [role="checkbox"], [role="button"], [role="menuitem"]';

function isRowItself(event: { target: EventTarget | null; currentTarget: EventTarget | null }) {
  const control = (event.target as HTMLElement | null)?.closest(INTERACTIVE_WITHIN_ROW);
  const row = event.currentTarget as HTMLElement;
  return !control || control === row || !row.contains(control);
}

function useSurfaceWidth() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const node = ref.current;
    if (!node) return;
    const { paddingInlineStart, paddingInlineEnd } = getComputedStyle(node);
    setWidth(node.offsetWidth - parseFloat(paddingInlineStart) - parseFloat(paddingInlineEnd));
    const observer = new ResizeObserver((entries) => entries[0] && setWidth(entries[0].contentRect.width));
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  return [ref, width] as const;
}

type InboxActions = ReturnType<typeof useInboxActions>;

function ReceivedCell({
  item,
  reveal,
  actions,
  isOverlaid,
}: {
  item: InboxItem;
  reveal: UseContainerRevealReturn;
  actions: InboxActions;
  isOverlaid: boolean;
}) {
  const canDone = item.kind === "task" && item.open && !item.task?.dispatch && !item.task?.answers?.length && !requiresDecision(item);
  const canToggleRead = actions.canTriage && (item.kind === "notification" || directWork(item));
  const canArchive = actions.canTriage && (item.kind === "notification" || item.kind === "record" || !item.open);
  const hasQuickActions = canDone || canToggleRead || canArchive;

  return (
    <HStack gap={1} vAlign="center" hAlign="end" height={28}>
      {hasQuickActions && (
        <HStack {...reveal.getContentRevealProps()} xstyle={isOverlaid ? styles.claimCell : undefined} gap={0.5} vAlign="center" hAlign="end">
          {canDone && (
            <IconButton
              variant="ghost"
              size="sm"
              label={`${t("Done")} — ${item.title}`}
              tooltip={t("Done")}
              icon={<Icon icon={CheckIcon} size="sm" />}
              onClick={() => void actions.runTaskAction(item, "work.task.complete")}
            />
          )}
          {canToggleRead && (
            <IconButton
              variant="ghost"
              size="sm"
              label={`${item.unread ? t("Mark as read") : t("Mark as unread")} — ${item.title}`}
              tooltip={item.unread ? t("Mark as read") : t("Mark as unread")}
              icon={<Icon icon={item.unread ? EnvelopeOpenIcon : EnvelopeIcon} size="sm" />}
              onClick={() => void actions.setUnread(item, !item.unread)}
            />
          )}
          {canArchive && (
            <IconButton
              variant="ghost"
              size="sm"
              label={`${item.archived ? t("Restore") : t("Archive")} — ${item.title}`}
              tooltip={item.archived ? t("Restore") : t("Archive")}
              icon={<Icon icon={item.archived ? ArrowUturnLeftIcon : ArchiveBoxIcon} size="sm" />}
              onClick={() => void actions.setArchived(item, !item.archived)}
            />
          )}
        </HStack>
      )}
      <StackItem size="fill">
        <HStack {...(isOverlaid || !hasQuickActions ? {} : reveal.getContentRevealProps({ isRevealInverted: true }))} xstyle={styles.clip} hAlign="end">
          <TemporalValue value={item.at} mode="compact" surface="cell" size="sm" weight={item.unread ? "semibold" : "normal"} />
        </HStack>
      </StackItem>
    </HStack>
  );
}

export function InboxPage() {
  const asked = usePath().slice(base.length + 1) as InboxTab;
  const tab = inboxTabs.some((candidate) => candidate.value === asked) ? asked : "all";
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [searchDraft, setSearchDraft] = useState("");
  const [query, setQuery] = useState("");
  const inbox = useInbox(tab, { unreadOnly: tab !== "available" && tab !== "routing" && unreadOnly, query });
  const unreadCount = useInboxSummary();
  const identityOf = useInboxIdentity();
  const gutter = useGutter();
  const dark = useIsDark();
  const actions = useInboxActions();
  const me = useRead<Api.MeView>("/v1/me");
  const canRoute = me.status === "ready" && me.data.apps.some((entry) => (entry.id === "platform" || entry.id === "work") && entry.role === "admin");
  const dispatchTab = tab === "available" || tab === "routing";
  const [chosenId, setChosenId] = useState<string | null | undefined>(undefined);
  const visible = inbox.items;
  const unread = inbox.unread;
  const { first, last, plugin: windowing } = useListWindow<InboxItem>({
    count: visible.length,
    density: "balanced",
    scrollKey: `inbox-scroll:${tab}:${unreadOnly ? "1" : "0"}:${query}`,
    ready: inbox.status,
    page: inbox.page,
  });
  const reveal = useContainerReveal();
  const [surfaceRef, surfaceWidth] = useSurfaceWidth();
  const [listRef, listWidth] = useSurfaceWidth();
  const isSingleSurface = 0 < surfaceWidth && surfaceWidth < SINGLE_SURFACE_BELOW;
  const isStacked = 0 < listWidth && listWidth < STACK_ROWS_BELOW;
  const isTouch = useMediaQuery("(hover: none)");

  const searchParams = new URLSearchParams(useSearch());
  const askedQuestion = searchParams.get("question");
  const focusedKey = searchParams.get("focus");
  const focusedMatch = focusedKey ? visible.find((item) => inboxItemKey(item) === focusedKey)?.id : undefined;
  const askedItemId = askedQuestion ? visible.find((item) => item.task?.ref === "work.question/" + askedQuestion)?.id : undefined;
  const directTargetKey =
    askedQuestion && chosenId === undefined && !askedItemId
      ? "task:question:" + askedQuestion
      : focusedKey && chosenId === undefined && !focusedMatch
        ? focusedKey
        : "";
  const direct = useRead<Api.InboxListPage>(directTargetKey ? "/v1/inbox/items?" + new URLSearchParams({ item: directTargetKey }) : null);
  const directItem = direct.status === "ready" ? (direct.data.items[0] as InboxItem | undefined) : undefined;
  const openId =
    chosenId === null
      ? null
      : chosenId !== undefined && visible.some((item) => item.id === chosenId)
        ? chosenId
        : focusedMatch ??
          askedItemId ??
          (directTargetKey ? directItem?.id ?? null : isSingleSurface ? null : (visible[0]?.id ?? null));
  const opened = visible.find((item) => item.id === openId) ?? (directItem?.id === openId ? directItem : null);
  const isPaneFullWidth = isSingleSurface && opened != null;
  const autoReadKey = useRef<string | null>(null);
  useEffect(() => {
    if (!opened) return;
    const key = inboxItemKey(opened);
    if (autoReadKey.current === key) return;
    autoReadKey.current = key;
    if (opened.unread) void actions.setUnread(opened, false, true);
  }, [opened, actions]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      const target = event.target as HTMLElement | null;
      if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable || target.closest('[role="dialog"]'))) {
        return;
      }
      if ((event.key === "j" || event.key === "k") && visible.length > 0) {
        event.preventDefault();
        const currentIndex = visible.findIndex((item) => item.id === openId);
        const nextIndex =
          event.key === "j"
            ? Math.min(visible.length - 1, currentIndex < 0 ? 0 : currentIndex + 1)
            : Math.max(0, currentIndex <= 0 ? 0 : currentIndex - 1);
        const nextItem = visible[nextIndex];
        if (nextItem) setChosenId(nextItem.id);
        return;
      }
      if (!opened || !actions.canTriage) return;
      if (event.key === "u" && (opened.kind === "notification" || opened.note || directWork(opened))) {
        event.preventDefault();
        void actions.setUnread(opened, !opened.unread);
      } else if (event.key === "e") {
        event.preventDefault();
        void actions.setArchived(opened, !opened.archived);
      } else if (event.key === "h") {
        event.preventDefault();
        const tomorrow = snoozeChoices()[1];
        if (tomorrow) void actions.setSnooze(opened, tomorrow.until, tomorrow.label);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [visible, openId, opened, actions]);

  const moved = useRef(false);
  const placing = useRef(false);
  const pane = useResizable({
    defaultSize: "55%",
    minSize: PANE_MIN_WIDTH,
    maxSize: surfaceWidth > 0 ? Math.max(PANE_MIN_WIDTH, surfaceWidth - LIST_MIN_WIDTH) : undefined,
    onSizeChange: useCallback(() => {
      if (!placing.current) moved.current = true;
    }, []),
  });
  const { resize } = pane;
  useLayoutEffect(() => {
    if (moved.current || surfaceWidth <= 0) return;
    placing.current = true;
    resize(Math.round(surfaceWidth * PANE_DEFAULT_SHARE));
    placing.current = false;
  }, [surfaceWidth, resize]);

  const rowStatus = useTableRowStatus<InboxItem>({
    getStatus: useCallback((item: InboxItem) => (item.unread ? { color: "accent" as const, label: t("Unread") } : null), []),
  });

  const rows: TablePlugin<InboxItem> = useMemo(
    () => ({
      transformBodyRow: (props, item) => {
        const container = reveal.getContainerProps({ hoverDelay: HOVER_INTENT_MS });
        return {
          ...props,
          htmlProps: {
            ...props.htmlProps,
            "data-inbox-row": item.id,
            className: [props.htmlProps.className, container.className].filter(Boolean).join(" "),
            style: { ...props.htmlProps.style, ...container.style },
            tabIndex: 0,
            "aria-current": item.id === openId ? true : undefined,
            onClick: (event) => isRowItself(event) && setChosenId(item.id),
            onKeyDown: (event) => {
              if ((event.key !== "Enter" && event.key !== " ") || !isRowItself(event)) return;
              event.preventDefault();
              setChosenId(item.id);
            },
          },
        };
      },
      transformBodyCell: (props, _column, item) =>
        item.id === openId ? { ...props, htmlProps: { ...props.htmlProps, style: { ...props.htmlProps.style, ...OPEN_CELL_STYLE } } } : props,
    }),
    [reveal, openId],
  );

  const received: TableColumn<InboxItem> = {
    key: "at",
    header: t("Received"),
    width: pixel(isTouch ? 140 : 128),
    align: "end",
    renderCell: (item) => <ReceivedCell item={item} reveal={reveal} actions={actions} isOverlaid={!isTouch} />,
  };

  const columns: TableColumn<InboxItem>[] = isStacked
    ? [
        {
          key: "title",
          header: t("Item"),
          width: proportional(1, { minWidth: 160 }),
          renderCell: (item) => (
            <HStack gap={2} vAlign="center">
              <InboxIdentity identity={identityOf(item)} />
              <StackItem size="fill">
                <VStack gap={0.5}>
                  <Text maxLines={1} weight={item.unread ? "semibold" : "normal"}>
                    {item.title}
                  </Text>
                  <Text maxLines={1} color="secondary">
                    {identityOf(item).name}
                    {item.routeReason || item.body ? " · " + (item.routeReason || item.body) : ""}
                  </Text>
                </VStack>
              </StackItem>
            </HStack>
          ),
        },
        received,
      ]
    : [
        {
          key: "from",
          header: t(tab === "routing" ? "Who gets it" : "From"),
          width: pixel(170),
          renderCell: (item) => tab === "routing" ? (
            item.task?.assignee ? <PersonLabel name={item.task.assignee} /> :
              <Text maxLines={2}>{item.task?.dispatch?.role || t("No recipient")}</Text>
          ) : (
            <HStack gap={2} vAlign="center">
              <InboxIdentity identity={identityOf(item)} />
              <Text maxLines={1}>{identityOf(item).name}</Text>
            </HStack>
          ),
        },
        {
          key: "title",
          header: t("Subject"),
          width: proportional(3),
          renderCell: (item) => (
            <HStack gap={2} vAlign="center">
              <StackItem size="static">
                <Text maxLines={1} weight={item.unread ? "semibold" : "normal"}>
                  {item.title}
                </Text>
              </StackItem>
              {(item.routeReason || item.body) && (
                <StackItem size="fill">
                  <Text maxLines={1} color="secondary">
                    · {item.routeReason || item.body}
                  </Text>
                </StackItem>
              )}
            </HStack>
          ),
        },
        {
          key: "kind",
          header: t("Kind"),
          width: pixel(130),
          renderCell: (item) => <Token size="sm" label={kindOf(item)} />,
        },
        received,
      ];

  const hasReadNotices = visible.some((item) => item.kind === "notification" && !item.unread && !item.archived);
  const closePane = () => {
    setChosenId(null);
    if (askedQuestion || focusedKey) void navigate(tab === "all" ? base : `${base}/${tab}`, null, true);
  };

  return (
    <Layout
      ref={surfaceRef}
      height="fill"
      header={
        <LayoutHeader hasDivider={isPaneFullWidth} padding={0}>
          <VStack gap={0}>
            <VStack padding={gutter} paddingBlockStart={3} paddingBlockEnd={2}>
              <PageTitle
                title={t(tab === "available" ? "Available work" : tab === "routing" ? "Work routing" : "Inbox")}
                actions={
                  <HStack gap={1.5} vAlign="center" wrap="wrap">
                    <VStack xstyle={styles.searchField}>
                      <TextInput
                        type="search"
                        size="sm"
                        label={t("Search inbox")}
                        isLabelHidden
                        placeholder={t("Search inbox")}
                        startIcon={MagnifyingGlassIcon}
                        value={searchDraft}
                        onChange={(next) => {
                          setSearchDraft(next);
                          if (next === "") setQuery("");
                        }}
                        onKeyDown={(event) => {
                          if (event.key === "Enter") setQuery(searchDraft);
                        }}
                      />
                    </VStack>
                    {!dispatchTab && <ToggleButton size="sm" label={t("Unread only")} isPressed={unreadOnly} onPressedChange={setUnreadOnly} />}
                    {tab === "available" && actions.canTake && (
                      <Button size="sm" variant="primary" label={t("Take next")} isDisabled={actions.taking || inbox.status !== "ready" || !visible.length}
                        onClick={async () => { if (await actions.takeWork()) void navigate(`${base}/todo`); }} />
                    )}
                    {actions.canTriage && hasReadNotices && tab !== "closed" && (
                      <Button
                        label={t("Archive read")}
                        variant="ghost"
                        size="sm"
                        icon={<Icon icon={ArchiveBoxIcon} size="sm" />}
                        onClick={() => void actions.archiveAllRead()}
                      />
                    )}
                    {!dispatchTab && actions.canTriage && (
                      <Button
                        label={t("Mark all as read")}
                        variant="secondary"
                        size="sm"
                        icon={<Icon icon={CheckIcon} size="sm" />}
                        isDisabled={unreadCount === 0}
                        onClick={() => void actions.markAllRead()}
                      />
                    )}
                    <IconButton
                      label={t("Notification settings")}
                      tooltip={t("Notification settings")}
                      variant="ghost"
                      size="sm"
                      icon={<Icon icon={Cog6ToothIcon} size="sm" />}
                      onClick={() => openSettingsPanel("notifications")}
                    />
                    <IconButton
                      label={t("Refresh")}
                      tooltip={t("Refresh")}
                      variant="ghost"
                      size="sm"
                      icon={<Icon icon={ArrowPathIcon} size="sm" />}
                      onClick={reread}
                    />
                  </HStack>
                }
              >
                <Text type="supporting">
                  {tab === "available" ? t("Take the first eligible item by deadline, or choose one below.")
                    : tab === "routing" ? t("See who gets each duty, how it reaches them, and what is blocked.")
                    : `${unreadCount} ${t("unread")}`}
                </Text>
              </PageTitle>
            </VStack>
            {!isPaneFullWidth && (
              <VStack paddingInline={gutter}>
                <TabList hasDivider value={tab} onChange={() => undefined}>
                  {inboxTabs.filter((option) => option.value !== "routing" || canRoute || tab === "routing").map((option) => (
                    <Tab
                      key={option.value}
                      value={option.value}
                      label={t(option.label)}
                      href={option.value === "all" ? base : `${base}/${option.value}`}
                      endContent={
                        unread[option.value] ? (
                          <Badge
                            variant="neutral"
                            label={
                              <>
                                {unread[option.value]}
                                <VisuallyHidden> {t("unread")}</VisuallyHidden>
                              </>
                            }
                          />
                        ) : undefined
                      }
                    />
                  ))}
                </TabList>
              </VStack>
            )}
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent role="main" ref={listRef} padding={gutter} isScrollable={isPaneFullWidth}>
          {actions.failure && (
            <VStack xstyle={motionStyles.bannerEnter}>
              <Banner status="error" title={t("Not done")} description={actions.failure} />
            </VStack>
          )}
          {inbox.status === "loading" && (
            <VStack gap={2}>
              {[0, 1, 2, 3].map((index) => (
                <Skeleton key={index} height={36} index={index} />
              ))}
            </VStack>
          )}
          {(inbox.status === "error" || inbox.status === "refused") && (
            <Banner status="error" title={t("The inbox could not be loaded")} description={inbox.reason || t("Reload the page to try again.")} />
          )}
          {askedQuestion && chosenId === undefined && (direct.status === "refused" || direct.status === "error") && (
            <Banner status="error" title={t("Question could not be loaded")} description={direct.reason || t("Reload the page to try again.")} />
          )}
          {inbox.status === "ready" &&
            (isPaneFullWidth && opened ? (
              <InboxItemPane item={opened} identity={identityOf(opened)} actions={actions} onClose={closePane} isFullWidth />
            ) : visible.length === 0 ? (
              <VStack padding={6} hAlign="center" gap={3} xstyle={motionStyles.fadeEnter}>
                <Card variant="transparent" padding={0} xstyle={styles.emptyArtwork(dark)} />
                <EmptyState
                  title={unreadOnly || query ? t("No matches") : t("Nothing here")}
                  description={
                    unreadOnly || query
                      ? t("Clear the search or unread filter to see other items.")
                      : tab === "available" ? t("There is no unclaimed work for your roles right now.")
                        : tab === "routing" ? t("There are no open routed duties you can inspect.")
                        : t("Work assigned to you and notifications about your records arrive here.")
                  }
                />
                {(unreadOnly || query) && (
                  <Button
                    label={t("Clear all")}
                    variant="secondary"
                    size="sm"
                    onClick={() => {
                      setUnreadOnly(false);
                      setSearchDraft("");
                      setQuery("");
                    }}
                  />
                )}
              </VStack>
            ) : (
              <Table
                data={visible.slice(first, last)}
                columns={columns}
                idKey="id"
                rowIndexStart={first + 1}
                plugins={{ rowStatus, rows, windowing }}
                density="balanced"
                dividers="none"
                hasHover
                textOverflow="truncate"
              />
            ))}
        </LayoutContent>
      }
      end={
        isSingleSurface || !opened ? undefined : (
          <>
            <ResizeHandle direction="horizontal" isReversed hasDivider pillPlacement="end" resizable={pane.props} label={t("Resize the reading pane")} />
            <LayoutPanel resizable={pane.props} padding={0} role="complementary" label={t("Item")}>
              <InboxItemPane item={opened} identity={identityOf(opened)} actions={actions} onClose={closePane} isFullWidth={false} />
            </LayoutPanel>
          </>
        )
      }
    />
  );
}
