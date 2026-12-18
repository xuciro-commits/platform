import { Badge } from "@astryxdesign/core/Badge";
import { Divider } from "@astryxdesign/core/Divider";
import { DropdownMenu } from "@astryxdesign/core/DropdownMenu";
import { type IconType } from "@astryxdesign/core/Icon";
import { HStack, Stack, StackItem, VStack } from "@astryxdesign/core/Stack";
import { SideNav, SideNavItem, SideNavSection } from "@astryxdesign/core/SideNav";
import { colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import {
  AdjustmentsHorizontalIcon,
  ArchiveBoxIcon,
  BanknotesIcon,
  BookOpenIcon,
  BookmarkSquareIcon,
  BriefcaseIcon,
  BuildingLibraryIcon,
  BuildingOffice2Icon,
  BuildingStorefrontIcon,
  CalculatorIcon,
  CalendarDaysIcon,
  ChartBarIcon,
  ClipboardDocumentCheckIcon,
  Cog6ToothIcon,
  CubeIcon,
  FolderIcon,
  FolderOpenIcon,
  GlobeAltIcon,
  IdentificationIcon,
  LifebuoyIcon,
  MapIcon,
  MegaphoneIcon,
  ReceiptPercentIcon,
  ScaleIcon,
  ServerStackIcon,
  ShieldCheckIcon,
  ShoppingBagIcon,
  Squares2X2Icon,
  TagIcon,
  TruckIcon,
  UserGroupIcon,
  WrenchScrewdriverIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useEffect, useMemo, useState } from "react";
import { type App, type NavItem, type NavSection, pathOf, sectionItems } from "../apps";
import { type Api, useRead } from "../host";
import { t } from "../i18n";
import type { MessagesSidebarView, MessagesSummaryView } from "../pages/messagesModel";
import { navigate, useSearch } from "../router";
import { AppQuickHubsSection } from "./AppQuickHubsSection";
import { MessagesSidebarSection } from "./MessagesSidebarSection";
import { isNavPreferenceRecent, scheduleNavPreference } from "./shellPreferences";
import { SidebarToggleButton } from "./sidebarControl";
import { TenantSwitcher } from "./TenantSwitcher";
import { useAppSidebarDemo } from "./useAppSidebarDemo";
import { orderSidebarItems, sidebarOrderStyles, useSidebarOrder } from "./useSidebarOrder";

type Preference = { entity?: string; surface?: string; pinned?: string[] };
type NavPreferenceRecord = { id: string; app: string; collapsed?: string; order?: string; favorites?: string };
type ToggleEntry = { collapsed: boolean; route: string };
type ToggleMap = Record<string, ToggleEntry>;

const styles = stylex.create({
  sidebar: {
    width: "100%",
    backgroundColor: colorVars["--color-background-body"],
  },
});

function readToggle(storageKey: string): ToggleMap {
  if (!storageKey) return {};
  try {
    const raw = localStorage.getItem(storageKey);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    return parsed && typeof parsed === "object" ? (parsed as ToggleMap) : {};
  } catch {
    return {};
  }
}

function keyOfSection(section: NavSection): string {
  return section.id || section.title || section.items[0]?.id || "main";
}

const DOMAIN_SECTION_ICONS: ReadonlyArray<readonly [RegExp, IconType]> = [
  [/(?:^|[._\s/-])(?:territor(?:y|ies)|regions?)(?:$|[._\s/-])/, MapIcon],
  [/(?:^|[._\s/-])(?:campaigns?|email_campaigns?|sms_center|sms_logs?|email_groups?|marketing|outreach)(?:$|[._\s/-])/, MegaphoneIcon],
  [/(?:^|[._\s/-])(?:pos|pos_profiles?|pos_invoices?|retail|stores?)(?:$|[._\s/-])/, BuildingStorefrontIcon],
  [/(?:^|[._\s/-])(?:banking|bank_accounts?|bank_clearances?|treasury)(?:$|[._\s/-])/, BuildingLibraryIcon],
  [/(?:^|[._\s/-])(?:sales_tax_templates?|purchase_tax_templates?|item_tax_templates?|tax_rules?|tax_withholding_categories|taxes|taxation)(?:$|[._\s/-])/, ReceiptPercentIcon],
  [/(?:^|[._\s/-])(?:budgets?|cost_center_allocations?|monthly_distributions?|erp_asset_capitalizations?|erp_asset_value_adjustments?|erp_depreciation_schedules?)(?:$|[._\s/-])/, CalculatorIcon],
  [/(?:^|[._\s/-])(?:quotecomparisons?|bom_comparison_tools?|authorization_rules?)(?:$|[._\s/-])/, ScaleIcon],
  [/(?:^|[._\s/-])(?:journallines?|books?|stockbooks?|layers?|stock_ledger|articles?|cannedreplies|knowledge)(?:$|[._\s/-])/, BookOpenIcon],
  [/(?:^|[._\s/-])(?:serials?|batches|serial_batch_bundles?|code_lists?|common_codes?)(?:$|[._\s/-])/, TagIcon],
  [/(?:^|[._\s/-])(?:pick_lists?|packing_slips?|subcontracting_orders?|subcontracting_receipts?|subcontracting)(?:$|[._\s/-])/, TruckIcon],
  [/(?:^|[._\s/-])(?:meetings?|holiday_lists?|leaves?|attendances?)(?:$|[._\s/-])/, CalendarDaysIcon],
  [/(?:^|[._\s/-])(?:products?|items?|item_groups?|item_attributes?|brands?|price_lists?|itemprices?|supplierprices?|catalogs?|competitors?)(?:$|[._\s/-])/, CubeIcon],
  [/(?:^|[._\s/-])(?:activities|activity|erp_contracts?|contracts?|erp_appointments?|appointments?|erp_communications?|communications?|pipeline)(?:$|[._\s/-])/, BriefcaseIcon],
  [/(?:^|[._\s/-])(?:maintenance|maintenance_schedules?|maintenance_visits?|erp_maintenance_schedules?|erp_maintenance_visits?|erp_warranty_claims?|warranty_claims?|erp_asset_repairs?|tickets?)(?:$|[._\s/-])/, LifebuoyIcon],
  [/(?:^|[._\s/-])(?:companies|branches|suppliers?|suppliergroups?|workstations?|plant_floors?)(?:$|[._\s/-])/, BuildingOffice2Icon],
  [/(?:^|[._\s/-])(?:customers?|customer_groups?|accounts?|leads?|erp_prospects?|prospects?)(?:$|[._\s/-])/, UserGroupIcon],
  [/(?:^|[._\s/-])(?:invoices?|journals?|ledgers?|payment_entries|payments?|claims?)(?:$|[._\s/-])/, BanknotesIcon],
  [/(?:^|[._\s/-])(?:warehouses?|movements?|counts?|erp_project_wise_stock_tracking)(?:$|[._\s/-])/, ArchiveBoxIcon],
  [/(?:^|[._\s/-])(?:requisitions?|plannedrequisitions?|rfqs?|purchasing)(?:$|[._\s/-])/, ShoppingBagIcon],
  [/(?:^|[._\s/-])(?:boms?|bom_creators?|bom_update_tools?|workorders?|routings?|operations?|downtime_entries)(?:$|[._\s/-])/, WrenchScrewdriverIcon],
  [/(?:^|[._\s/-])(?:projects?|tasks?|timelogs?|erp_project_templates?|supplier_scorecards?)(?:$|[._\s/-])/, ClipboardDocumentCheckIcon],
  [/(?:^|[._\s/-])(?:inspections?|inspectiontemplates?|nonconformances?|erp_service_level_agreements?)(?:$|[._\s/-])/, ShieldCheckIcon],
  [/(?:^|[._\s/-])(?:employees?|departments?|onboardings?|separations?)(?:$|[._\s/-])/, IdentificationIcon],
  [/(?:^|[._\s/-])(?:assets?)(?:$|[._\s/-])/, ServerStackIcon],
];

function stripNamespace(token: string | undefined): string {
  if (!token) return "";
  const idx = token.indexOf(".");
  return idx >= 0 ? token.slice(idx + 1) : token;
}

function stripHrefSlug(href: string | undefined): string {
  if (!href) return "";
  const last = href.split("/").filter(Boolean).at(-1) ?? "";
  return stripNamespace(last);
}

function folderIconOf(rawTitle: string, collapsed: boolean, items: NavItem[] = []): IconType {
  const lower = rawTitle.trim().toLowerCase();
  const translated = t(rawTitle);
  if (
    lower === "overview" ||
    lower === "workspace" ||
    translated === t("Overview") ||
    translated === t("Workspace") ||
    items.some((entry) => entry.kind === "dashboard" || entry.id === "dashboard")
  ) {
    return Squares2X2Icon;
  }
  if (
    lower === "reports" ||
    translated === t("Reports") ||
    (items.length > 0 && items.every((entry) => entry.kind === "report"))
  ) {
    return ChartBarIcon;
  }
  if (lower.includes("setting") || translated.includes(t("Settings"))) {
    return Cog6ToothIcon;
  }
  const localTokens = items
    .map((entry) => `${stripNamespace(entry.id)} ${stripNamespace(entry.object)} ${stripHrefSlug(entry.href)}`)
    .join(" ")
    .toLowerCase();
  if (
    /(?:\bpolicy\b|\bconfig\b)/.test(lower) ||
    (items.length > 0 &&
      items.every((entry) =>
        /(?:^|[._-])(?:settings?|configs?|polic(?:y|ies)|global_defaults)(?:$|[._-])/.test(
          `${stripNamespace(entry.id)} ${stripNamespace(entry.object)}`.toLowerCase(),
        ),
      ))
  ) {
    return AdjustmentsHorizontalIcon;
  }
  const combinedTokens = `${lower} ${localTokens}`;
  for (const [pattern, icon] of DOMAIN_SECTION_ICONS) {
    if (pattern.test(combinedTokens)) return icon;
  }
  if (items[0]?.icon) return items[0].icon;
  return collapsed ? FolderIcon : FolderOpenIcon;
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
  const principalId = me.status === "ready" ? me.data.principalId : "";
  const navPrefId = principalId ? `${principalId}@${app.id}` : "";
  const navPrefDomain = navPrefId ? encodeURIComponent(JSON.stringify([["id", "=", navPrefId]])) : "";
  const navPrefRead = useRead<Api.RecordPage>(navPrefId ? `/v1/records/work.navpreference?domain=${navPrefDomain}&limit=1` : null);
  const navPrefRecord = navPrefRead.status === "ready" ? (navPrefRead.data.records[0] as NavPreferenceRecord | undefined) : undefined;
  const navRecent = isNavPreferenceRecent(principalId, app.id);
  const toggleStorageKey = me.status === "ready" ? `platform:nav-collapsed:${me.data.tenantId}:${me.data.principalId}:${app.id}` : "";
  const orderKey = me.status === "ready" ? `platform:nav-order:v2:${me.data.tenantId}:${me.data.principalId}:${app.id}` : "";
  const activeRouteKey = `${app.id}:${item?.id ?? ""}:${activeChannel}:${selected ?? ""}`;

  const [revision, setRevision] = useState(0);
  const [memoryToggle, setMemoryToggle] = useState<ToggleMap>({});
  const storedToggle = useMemo(() => readToggle(toggleStorageKey), [toggleStorageKey, revision]);

  useEffect(() => {
    if (!toggleStorageKey || !navPrefRecord?.collapsed || isNavPreferenceRecent(principalId, app.id)) return;
    try {
      const parsed = JSON.parse(navPrefRecord.collapsed) as unknown;
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return;
      const remoteMap = parsed as ToggleMap;
      if (JSON.stringify(remoteMap) === JSON.stringify(readToggle(toggleStorageKey))) return;
      localStorage.setItem(toggleStorageKey, JSON.stringify(remoteMap));
      setMemoryToggle(remoteMap);
      setRevision((value) => value + 1);
    } catch {
      return;
    }
  }, [app.id, navPrefRecord?.collapsed, principalId, toggleStorageKey]);

  const resolveToggleCollapsed = (key: string, containsActive: boolean, defaultCollapsed: boolean): boolean => {
    const entry = memoryToggle[key] ?? storedToggle[key];
    if (entry && typeof entry.collapsed === "boolean") {
      if (entry.route === activeRouteKey) return entry.collapsed;
      return containsActive ? false : entry.collapsed;
    }
    return containsActive ? false : defaultCollapsed;
  };

  const setToggleCollapsed = (key: string, nextCollapsed: boolean) => {
    const nextEntry: ToggleEntry = { collapsed: nextCollapsed, route: activeRouteKey };
    setMemoryToggle((previous) => {
      const merged = { ...storedToggle, ...previous, [key]: nextEntry };
      if (principalId) scheduleNavPreference(principalId, app.id, { collapsed: JSON.stringify(merged) });
      return { ...previous, [key]: nextEntry };
    });
    if (toggleStorageKey) {
      try {
        const updated = { ...readToggle(toggleStorageKey), [key]: nextEntry };
        localStorage.setItem(toggleStorageKey, JSON.stringify(updated));
      } catch {
        setRevision((value) => value + 1);
        return;
      }
    }
    setRevision((value) => value + 1);
  };

  const order = useSidebarOrder(
    orderKey,
    !navRecent ? navPrefRecord?.order : undefined,
    (nextMap) => {
      if (principalId) scheduleNavPreference(principalId, app.id, { order: JSON.stringify(nextMap) });
    },
  );
  const { orderMap, activeDrag, containerRef, slotRef, startDrag, preventNativeDrag } = order;

  const { footer, dialogs } = useAppSidebarDemo(app);
  const pinned = preferences.status === "ready"
    ? new Set((preferences.data.records as Preference[]).find((entry) => entry.entity === object && !entry.surface)?.pinned ?? [])
    : new Set<string>();
  const saved = views.status === "ready"
    ? [...(views.data.records as Api.SavedView[])].sort((left, right) => Number(pinned.has(right.id)) - Number(pinned.has(left.id)))
    : [];

  const header = onCollapse ? (
    <HStack gap={1} vAlign="center" minHeight={32} paddingBlockStart={1}>
      <StackItem size="fill">
        <TenantSwitcher />
      </StackItem>
      <SidebarToggleButton mode="collapse" onPress={onCollapse} />
    </HStack>
  ) : inDrawer ? undefined : (
    <DropdownMenu
      button={{ label: t(app.label), variant: "ghost", width: "100%" }}
      items={apps.map((candidate) => ({ label: t(candidate.label), onClick: () => navigate(pathOf(candidate)) }))}
    />
  );

  const totalUnreads = msgSummary.status === "ready"
    ? msgSummary.data.unreadChannels + msgSummary.data.unreadDirect + msgSummary.data.unreadMentions
    : 0;

  const orderedSections = orderSidebarItems(app.sections, keyOfSection, orderMap.sections);
  const sectionIds = orderedSections.map(keyOfSection);
  const orderedSaved = orderSidebarItems(saved, (view) => view.id, orderMap[`saved:${object ?? ""}`]);
  const savedIds = orderedSaved.map((view) => view.id);

  const sectionFoldable = (section: NavSection) => Boolean(section.title) && (app.sections.length > 1 || Boolean(section.collapsed));
  const defaultOpenSection = orderedSections.find(
    (section) => sectionFoldable(section) && !section.collapsed && !(app.group === "installed" && section.title === "Additional operations"),
  );
  const defaultOpenSectionKey = defaultOpenSection ? keyOfSection(defaultOpenSection) : "";

  const activeToggleKeys = useMemo(() => {
    const keys: string[] = [];
    for (const section of orderedSections) {
      const sKey = keyOfSection(section);
      if (sectionFoldable(section) && sectionItems(section).some((entry) => entry.id === item?.id)) {
        keys.push(`section:${sKey}`);
      }
      for (const group of section.groups ?? []) {
        if (group.items.some((entry) => entry.id === item?.id)) {
          keys.push(`group:${sKey}:${group.id}`);
        }
      }
    }
    return keys;
  }, [app.sections.length, item?.id, orderedSections]);

  useEffect(() => {
    if (activeToggleKeys.length === 0) return;
    const base = toggleStorageKey ? readToggle(toggleStorageKey) : {};
    const patch: ToggleMap = {};
    for (const key of activeToggleKeys) {
      const current = memoryToggle[key] ?? base[key];
      if (!current || (current.collapsed && current.route !== activeRouteKey)) {
        patch[key] = { collapsed: false, route: activeRouteKey };
      }
    }
    if (Object.keys(patch).length === 0) return;
    setMemoryToggle((previous) => ({ ...previous, ...patch }));
    if (toggleStorageKey) {
      try {
        localStorage.setItem(toggleStorageKey, JSON.stringify({ ...base, ...patch }));
      } catch {
        setRevision((value) => value + 1);
        return;
      }
    }
    setRevision((value) => value + 1);
  }, [activeRouteKey, activeToggleKeys, memoryToggle, toggleStorageKey]);

  const renderEntry = (entry: NavItem, scope: string, ids: string[]) => {
    const isChannelDirectory = isMessagesApp && entry.id === "channels";
    const itemSelected = entry.id === item?.id && (!isChannelDirectory || !activeChannel);
    const unreadBadge = isMessagesApp && entry.id === "unreads" && totalUnreads > 0
      ? <Badge variant="neutral" label={String(totalUnreads)} />
      : undefined;
    const isDragging = activeDrag?.scope === scope && activeDrag.id === entry.id;
    return (
      <Stack
        key={entry.id}
        ref={slotRef(scope, entry.id)}
        xstyle={[sidebarOrderStyles.slot, isDragging && sidebarOrderStyles.draggingSlot]}
        onDragStart={preventNativeDrag}
        onPointerDown={(event) => startDrag(event, scope, entry.id, ids)}
      >
        <SideNavItem
          size="sm"
          label={t(entry.label)}
          icon={entry.icon}
          href={pathOf(app, entry)}
          isSelected={itemSelected}
          endContent={unreadBadge}
        />
      </Stack>
    );
  };

  return (
    <>
      <SideNav aria-label={t("Primary navigation")} header={header} footer={footer} xstyle={onCollapse ? styles.sidebar : undefined}>
        <SideNavSection title={t(app.label)} isHeaderHidden>
          <VStack gap={0.5} ref={containerRef("sections")} xstyle={sidebarOrderStyles.container}>
            {orderedSections.map((section) => {
              const sKey = keyOfSection(section);
              const canFold = sectionFoldable(section);
              const sectionContainsActive = sectionItems(section).some((entry) => entry.id === item?.id);
              const defaultSectionCollapsed = Boolean(section.collapsed) || (app.group === "installed" && sKey !== defaultOpenSectionKey);
              const sectionCollapsed = canFold && resolveToggleCollapsed(`section:${sKey}`, sectionContainsActive, defaultSectionCollapsed);
              const itemsScope = `items:${sKey}`;
              const orderedItems = orderSidebarItems(section.items, (entry) => entry.id, orderMap[itemsScope]);
              const itemIds = orderedItems.map((entry) => entry.id);
              const groupsScope = `groups:${sKey}`;
              const orderedGroups = orderSidebarItems(section.groups ?? [], (group) => group.id, orderMap[groupsScope]);
              const groupIds = orderedGroups.map((group) => group.id);
              const defaultOpenSubGroup = orderedGroups.find((group) => !group.collapsed);
              const isSectionDragging = activeDrag?.scope === "sections" && activeDrag.id === sKey;

              const renderGroups = orderedGroups.length > 0 && (
                <VStack gap={0.5} ref={containerRef(groupsScope)} xstyle={sidebarOrderStyles.container}>
                  {orderedGroups.map((group) => {
                    const groupToggleKey = `group:${sKey}:${group.id}`;
                    const groupContainsActive = group.items.some((entry) => entry.id === item?.id);
                    const defaultGroupCollapsed = Boolean(group.collapsed) || group.id !== (defaultOpenSubGroup?.id ?? "");
                    const groupCollapsed = resolveToggleCollapsed(groupToggleKey, groupContainsActive, defaultGroupCollapsed);
                    const subScope = `group-items:${group.id}`;
                    const subItems = orderSidebarItems(group.items, (entry) => entry.id, orderMap[subScope]);
                    const subIds = subItems.map((entry) => entry.id);
                    const isGroupDragging = activeDrag?.scope === groupsScope && activeDrag.id === group.id;
                    return (
                      <VStack
                        key={group.id}
                        ref={slotRef(groupsScope, group.id)}
                        xstyle={[sidebarOrderStyles.slot, isGroupDragging && sidebarOrderStyles.draggingSlot]}
                        onDragStart={preventNativeDrag}
                        onPointerDown={(event) => startDrag(event, groupsScope, group.id, groupIds)}
                      >
                        <SideNavItem
                          size="sm"
                          label={t(group.title)}
                          icon={folderIconOf(group.title, groupCollapsed, group.items)}
                          collapsible={{
                            isCollapsed: groupCollapsed,
                            onCollapsedChange: (next) => setToggleCollapsed(groupToggleKey, next),
                          }}
                        >
                          <VStack gap={0.5} data-nav-child="true" ref={containerRef(subScope)} xstyle={sidebarOrderStyles.container}>
                            {subItems.map((entry) => renderEntry(entry, subScope, subIds))}
                          </VStack>
                        </SideNavItem>
                      </VStack>
                    );
                  })}
                </VStack>
              );

              if (!canFold) {
                return (
                  <VStack
                    key={sKey}
                    gap={0.5}
                    ref={slotRef("sections", sKey)}
                    xstyle={[sidebarOrderStyles.slot, isSectionDragging && sidebarOrderStyles.draggingSlot]}
                    onDragStart={preventNativeDrag}
                    onPointerDown={(event) => startDrag(event, "sections", sKey, sectionIds)}
                  >
                    {orderedItems.length > 0 && (
                      <VStack
                        gap={0.5}
                        data-nav-child={orderedItems.length > 1 ? "true" : undefined}
                        ref={containerRef(itemsScope)}
                        xstyle={sidebarOrderStyles.container}
                      >
                        {orderedItems.map((entry) => renderEntry(entry, itemsScope, itemIds))}
                      </VStack>
                    )}
                    {renderGroups}
                  </VStack>
                );
              }

              return (
                <VStack
                  key={sKey}
                  ref={slotRef("sections", sKey)}
                  xstyle={[sidebarOrderStyles.slot, isSectionDragging && sidebarOrderStyles.draggingSlot]}
                  onDragStart={preventNativeDrag}
                  onPointerDown={(event) => startDrag(event, "sections", sKey, sectionIds)}
                >
                  <SideNavItem
                    size="sm"
                    label={t(section.title)}
                    icon={folderIconOf(section.title, sectionCollapsed, section.items)}
                    collapsible={{
                      isCollapsed: sectionCollapsed,
                      onCollapsedChange: (next) => setToggleCollapsed(`section:${sKey}`, next),
                    }}
                  >
                    <VStack gap={0.5} data-nav-child="true">
                      {orderedItems.length > 0 && (
                        <VStack gap={0.5} ref={containerRef(itemsScope)} xstyle={sidebarOrderStyles.container}>
                          {orderedItems.map((entry) => renderEntry(entry, itemsScope, itemIds))}
                        </VStack>
                      )}
                      {renderGroups}
                    </VStack>
                  </SideNavItem>
                </VStack>
              );
            })}
          </VStack>
        </SideNavSection>

        {!isMessagesApp && (
          <AppQuickHubsSection
            app={app}
            tenantId={me.status === "ready" ? me.data.tenantId : ""}
            principalId={principalId}
            remoteFavorites={navPrefRecord?.favorites}
          />
        )}

        {isMessagesApp && (
          <MessagesSidebarSection
            sidebar={msgSidebar.status === "ready" ? msgSidebar.data : undefined}
            activeChannel={activeChannel}
            order={order}
            resolveToggleCollapsed={resolveToggleCollapsed}
            setToggleCollapsed={setToggleCollapsed}
          />
        )}

        {app.id === "portal" && (
          <>
            <Divider />
            <SideNavSection title={t("Public endpoints")}>
              <VStack gap={0.5}>
                <SideNavItem size="sm" label={t("Open public site")} icon={GlobeAltIcon} href="/welcome" />
                <SideNavItem size="sm" label={t("Open public docs")} icon={BookOpenIcon} href="/docs" />
              </VStack>
            </SideNavSection>
          </>
        )}

        {object && listPath && orderedSaved.length > 0 && (
          <>
            <Divider />
            <SideNavSection title={t("Saved views")}>
              <VStack gap={0.5} ref={containerRef(`saved:${object}`)} xstyle={sidebarOrderStyles.container}>
                {orderedSaved.map((view) => {
                  const scope = `saved:${object}`;
                  const isDragging = activeDrag?.scope === scope && activeDrag.id === view.id;
                  return (
                    <Stack
                      key={view.id}
                      ref={slotRef(scope, view.id)}
                      xstyle={[sidebarOrderStyles.slot, isDragging && sidebarOrderStyles.draggingSlot]}
                      onDragStart={preventNativeDrag}
                      onPointerDown={(event) => startDrag(event, scope, view.id, savedIds)}
                    >
                      <SideNavItem
                        size="sm"
                        label={view.title}
                        icon={BookmarkSquareIcon}
                        href={`${listPath}?view=${encodeURIComponent(view.state)}&saved=${encodeURIComponent(view.id)}`}
                        isSelected={view.id === selected}
                      />
                    </Stack>
                  );
                })}
              </VStack>
            </SideNavSection>
          </>
        )}
      </SideNav>
      {dialogs}
    </>
  );
}
