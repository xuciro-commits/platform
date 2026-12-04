import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, LayoutPanel, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Switch } from "@astryxdesign/core/Switch";
import { Heading } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Toolbar } from "@astryxdesign/core/Toolbar";
import { ArchiveBoxIcon, ArrowLeftIcon, ChartBarIcon, ChevronRightIcon, Cog6ToothIcon, HashtagIcon, ListBulletIcon, PencilSquareIcon, PowerIcon, UsersIcon } from "@heroicons/react/24/outline";
import { useState } from "react";
import { type Api, reread, useRead, reasonOf, send } from "../host";
import { t } from "../i18n";
import { navigate, usePath, useSearch } from "../router";
import { PageTitle, useGutter } from "./frame";
import { controlWidth, type IconComponent, row, SettingsCard, SettingsRow, TextSetting } from "./SettingsRows";
import { WorkspaceLifecycleSettings } from "./WorkspaceLifecycleSettings";
import { WorkspaceMembersSettings } from "./WorkspaceMembersSettings";
import { WorkspaceUsage } from "./WorkspaceUsage";

const USAGE_GROUP = "__usage__";
const MEMBERS_GROUP = "__members__";
const LIFECYCLE_GROUP = "__lifecycle__";

export type SettingItem = { name: string; title: string; description?: string; type: string; value: string; choices?: string[] };
export type SettingsGroup = { id: string; label: string; settings: SettingItem[] };
export type SettingsDefinition<Answer> = {
  title: string;
  about: string;
  read: string;
  usageRead?: string;
  membersManage?: boolean;
  lifecycleManage?: boolean;
  groups: (answer: Answer) => SettingsGroup[];
  action: string;
  target: (group: string, setting: string) => string;
};

const icons: Record<string, IconComponent> = { boolean: PowerIcon, choice: ListBulletIcon, integer: HashtagIcon };

function Control({ setting, onCommit, isDisabled }: { setting: SettingItem; onCommit: (value: string) => void; isDisabled?: boolean }) {
  if (setting.type === "boolean") return <Switch label={setting.title} isLabelHidden value={setting.value === "true"} isDisabled={isDisabled} onChange={(on) => onCommit(String(on))} />;
  if (setting.choices?.length) {
    return <Selector label={setting.title} isLabelHidden size="sm" width={controlWidth} value={setting.value} isDisabled={isDisabled} options={setting.choices.map((choice) => ({ value: choice, label: t(choice) }))} onChange={onCommit} />;
  }
  return <TextSetting label={setting.title} value={setting.value} isDisabled={isDisabled} onCommit={onCommit} />;
}

export function settingsPage<Answer>(definition: SettingsDefinition<Answer>) {
  return function SettingsEntry() {
    const read = useRead<Answer>(definition.read);
    const catalog = useRead<Api.Action[]>("/v1/actions");
    const toast = useToast();
    const narrow = useMediaQuery("(max-width: 768px)");
    const gutter = useGutter();
    const currentPath = usePath();
    const currentSearch = useSearch();
    const defaultGroup = definition.usageRead ? USAGE_GROUP : definition.membersManage ? MEMBERS_GROUP : definition.lifecycleManage ? LIFECYCLE_GROUP : "";
    const sectionParam = new URLSearchParams(currentSearch).get("section") ?? "";
    const chosen = sectionParam === "usage" ? USAGE_GROUP : sectionParam === "members" ? MEMBERS_GROUP : sectionParam === "lifecycle" ? LIFECYCLE_GROUP : sectionParam || defaultGroup;
    const [detail, setDetail] = useState(Boolean(sectionParam));
    const groups = read.status === "ready" ? definition.groups(read.data) : [];
    const showingUsage = Boolean(definition.usageRead) && (chosen === USAGE_GROUP || (!chosen && !definition.membersManage && groups.length === 0));
    const showingMembers = Boolean(definition.membersManage) && chosen === MEMBERS_GROUP;
    const showingLifecycle = Boolean(definition.lifecycleManage) && chosen === LIFECYCLE_GROUP;
    const showingBuiltin = showingUsage || showingMembers || showingLifecycle;
    const group = showingBuiltin ? undefined : (groups.find((candidate) => candidate.id === chosen) ?? groups[0]);
    const action = catalog.status === "ready" ? catalog.data.find((candidate) => candidate.schema === definition.action) : undefined;
    const commit = (setting: string) => async (value: string) => {
      if (!action || !group) return;
      try {
        await send(action, definition.target(group.id, setting), { value });
        reread();
        toast({ body: t("Setting updated.") });
      } catch (problem) {
        toast({ body: reasonOf(problem), type: "error" });
      }
    };
    const choose = (id: string) => {
      setDetail(true);
      const next = new URLSearchParams(currentSearch);
      const slug = id === USAGE_GROUP ? "usage" : id === MEMBERS_GROUP ? "members" : id === LIFECYCLE_GROUP ? "lifecycle" : id;
      if (!slug || id === defaultGroup) next.delete("section");
      else next.set("section", slug);
      void navigate(currentPath + (next.size ? `?${next}` : ""), null, true);
    };

    const nav = (
      <VStack gap={4} padding={gutter}>
        <PageTitle title={t(definition.title)} />
        <List density="spacious" aria-label={t("Apps")}>
          {definition.usageRead && (
            <ListItem
              key={USAGE_GROUP}
              label={t("Usage & quotas")}
              startContent={<Icon icon={ChartBarIcon} />}
              endContent={narrow ? <Icon icon={ChevronRightIcon} size="sm" color="secondary" /> : undefined}
              isSelected={!narrow && showingUsage}
              onClick={() => choose(USAGE_GROUP)}
            />
          )}
          {definition.membersManage && (
            <ListItem
              key={MEMBERS_GROUP}
              label={t("Members & invitations")}
              startContent={<Icon icon={UsersIcon} />}
              endContent={narrow ? <Icon icon={ChevronRightIcon} size="sm" color="secondary" /> : undefined}
              isSelected={!narrow && showingMembers}
              onClick={() => choose(MEMBERS_GROUP)}
            />
          )}
          {definition.lifecycleManage && (
            <ListItem
              key={LIFECYCLE_GROUP}
              label={t("Portability & lifecycle")}
              startContent={<Icon icon={ArchiveBoxIcon} />}
              endContent={narrow ? <Icon icon={ChevronRightIcon} size="sm" color="secondary" /> : undefined}
              isSelected={!narrow && showingLifecycle}
              onClick={() => choose(LIFECYCLE_GROUP)}
            />
          )}
          {groups.map((candidate) => (
            <ListItem
              key={candidate.id}
              label={t(candidate.label)}
              startContent={<Icon icon={Cog6ToothIcon} />}
              endContent={narrow ? <Icon icon={ChevronRightIcon} size="sm" color="secondary" /> : undefined}
              isSelected={!narrow && !showingBuiltin && candidate.id === group?.id}
              onClick={() => choose(candidate.id)}
            />
          ))}
        </List>
      </VStack>
    );

    const activeHeading = showingUsage ? t("Usage & quotas") : showingMembers ? t("Members & invitations") : showingLifecycle ? t("Portability & lifecycle") : group ? t(group.label) : "";
    const body = (showingBuiltin || group) && (
      <VStack gap={4} xstyle={row.panel}>
        {narrow ? (
          <Toolbar
            label={activeHeading}
            gap={2}
            startContent={
              <>
                <Button label={t("Back")} variant="ghost" size="sm" isIconOnly icon={<Icon icon={ArrowLeftIcon} size="sm" />} onClick={() => setDetail(false)} />
                <Heading level={2}>{activeHeading}</Heading>
              </>
            }
          />
        ) : (
          <HStack minHeight={36} vAlign="center">
            <Heading level={2}>{activeHeading}</Heading>
          </HStack>
        )}
        {showingUsage && definition.usageRead ? (
          <WorkspaceUsage readPath={definition.usageRead} />
        ) : showingMembers ? (
          <WorkspaceMembersSettings />
        ) : showingLifecycle ? (
          <WorkspaceLifecycleSettings />
        ) : group ? (
          <SettingsCard>
            {group.settings.map((setting) => (
              <SettingsRow
                key={`${group.id}/${setting.name}`}
                title={setting.title}
                description={setting.description || undefined}
                icon={icons[setting.type] ?? PencilSquareIcon}
                control={<Control setting={setting} isDisabled={!action} onCommit={commit(setting.name)} />}
              />
            ))}
          </SettingsCard>
        ) : null}
      </VStack>
    );

    if (read.status !== "ready" && !showingBuiltin) {
      return (
        <Layout height="fill" content={
          <LayoutContent role="main" padding={gutter} label={t(definition.title)}>
            <VStack gap={4}>
              <PageTitle title={t(definition.title)} />
              {read.status === "loading" && [0, 1, 2, 3].map((index) => <Skeleton key={index} height={48} index={index} />)}
              {read.status === "error" && <Banner status="error" title={t("This list could not be loaded")} description={read.reason || t("Reload the page to try again.")} endContent={<Button label={t("Retry")} variant="ghost" size="sm" onClick={reread} />} />}
              {read.status === "refused" && <EmptyState headingLevel={2} title={t("You cannot see this list")} description={read.reason || t("Ask an administrator of this workspace for access.")} />}
            </VStack>
          </LayoutContent>
        } />
      );
    }
    if (!group && !showingBuiltin) {
      return (
        <Layout height="fill" content={
          <LayoutContent role="main" padding={gutter} label={t(definition.title)}>
            <VStack gap={4}>
              <PageTitle title={t(definition.title)} />
              <EmptyState headingLevel={2} title={t("Nothing here yet")} description={t(definition.about)} />
            </VStack>
          </LayoutContent>
        } />
      );
    }
    if (narrow && !detail) {
      return <Layout height="fill" content={<LayoutContent role="main" padding={0} label={t(definition.title)}>{nav}</LayoutContent>} />;
    }
    return (
      <Layout
        height="fill"
        contentWidth={1560}
        start={narrow ? undefined : <LayoutPanel hasDivider padding={0}>{nav}</LayoutPanel>}
        content={
          <LayoutContent role="main" padding={gutter} label={t(definition.title)}>
            {body}
          </LayoutContent>
        }
      />
    );
  };
}
