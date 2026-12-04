import { useAppShellMobile } from "@astryxdesign/core/AppShell";
import { Divider } from "@astryxdesign/core/Divider";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { Kbd } from "@astryxdesign/core/Kbd";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import { Tooltip } from "@astryxdesign/core/Tooltip";
import { ChevronDoubleRightIcon, MagnifyingGlassIcon, SparklesIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { Fragment, type ReactElement, type ReactNode, useState } from "react";
import { type App, pathOf, type RailGroup } from "../apps";
import { useCommandSearch } from "../commandScope";
import { t } from "../i18n";
import { AssistantPanel } from "../pages/AssistantPanel";
import { motionStyles } from "../pages/motion";
import { EntityAvatar } from "../semantic";
import { BellPopover } from "./BellPopover";
import { MemberMenu } from "./MemberMenu";

const styles = stylex.create({
  rail: { backgroundColor: colorVars["--color-background-body"] },
  middle: { minHeight: 0, scrollbarWidth: "none" },
});

const middle: RailGroup[] = ["installed", "build", "run"];

function Tip({ label, keys, below, children }: { label: string; keys?: string; below?: boolean; children: ReactElement }) {
  const content = keys ? (
    <HStack gap={2} vAlign="center">
      {label}
      <Kbd keys={keys} />
    </HStack>
  ) : (
    label
  );
  return (
    <Tooltip content={content} placement={below ? "below" : "end"}>
      {children}
    </Tooltip>
  );
}

export function AppRail({
  current,
  compact,
  apps,
  collapsed,
  onExpand,
}: {
  current: App;
  compact?: boolean;
  apps: App[];
  collapsed?: boolean;
  onExpand?: () => void;
}) {
  const searchScope = useCommandSearch();
  const { closeMobileNav } = useAppShellMobile();
  const search = (
    <Tip label={t("Search")} keys="mod+k" below={compact}>
      <IconButton
        label={t("Search")}
        variant="ghost"
        icon={<Icon icon={MagnifyingGlassIcon} />}
        onClick={() => {
          if (compact) closeMobileNav();
          searchScope?.openSearch();
        }}
      />
    </Tip>
  );
  const [asking, setAsking] = useState(false);
  const assistant = (
    <>
      <Tip label={t("Assistant")} below={compact}>
        <IconButton
          label={t("Assistant")}
          variant={asking ? "secondary" : "ghost"}
          icon={<Icon icon={SparklesIcon} />}
          onClick={() => {
            if (compact) closeMobileNav();
            setAsking(!asking);
          }}
        />
      </Tip>
      <AssistantPanel isOpen={asking} onOpenChange={setAsking} />
    </>
  );
  const notifications = <BellPopover compact={compact} onNavigate={compact ? closeMobileNav : undefined} />;
  const member = <MemberMenu compact={compact} />;
  if (compact) {
    return (
      <HStack gap={1} vAlign="center">
        {search}
        {assistant}
        {notifications}
        {member}
      </HStack>
    );
  }
  const link = (app: App, icon: ReactNode) => (
    <Tip key={app.id} label={t(app.label)}>
      <IconButton
        label={t(app.label)}
        variant={app.id === current.id ? "secondary" : "ghost"}
        icon={icon}
        href={pathOf(app)}
        onClick={onExpand}
        aria-current={app.id === current.id ? "page" : undefined}
      />
    </Tip>
  );
  const of = (group: RailGroup) =>
    apps
      .filter((app) => app.group === group && app.surface !== "master-data")
      .map((app) =>
        link(app, app.badge ? <EntityAvatar name={t(app.label)} size="sm" shape="square" /> : <Icon icon={app.icon} />),
      );
  const groups = middle.map(of).filter((links) => links.length);
  const logo = (
    <Tip label={t("Platform")}>
      <IconButton
        label={t("Platform")}
        variant="ghost"
        href="/home/overview"
        onClick={onExpand}
        icon={<EntityAvatar src="/media/logo.svg" name={t("Platform")} size="sm" shape="rounded" />}
      />
    </Tip>
  );
  return (
    <VStack padding={2} paddingBlockStart={3} gap={2} hAlign="center" height="100%" xstyle={styles.rail}>
      <VStack gap={3} hAlign="center">
        {logo}
        <VStack gap={1} hAlign="center">
          {of("start")}
          {search}
          {assistant}
        </VStack>
      </VStack>
      <StackItem size="fill">
        <VStack gap={1} hAlign="center" isScrollable height="100%" xstyle={styles.middle}>
          {groups.map((links, index) => (
            <Fragment key={index}>
              <Divider />
              {links}
            </Fragment>
          ))}
        </VStack>
      </StackItem>
      <VStack gap={1} hAlign="center">
        {collapsed && (
          <VStack xstyle={motionStyles.popEnter}>
            <Tip label={t("Show sidebar")} keys="mod+b">
              <IconButton label={t("Show sidebar")} variant="ghost" icon={<Icon icon={ChevronDoubleRightIcon} />} onClick={onExpand} />
            </Tip>
          </VStack>
        )}
        {notifications}
        {of("manage")}
        {member}
      </VStack>
    </VStack>
  );
}
