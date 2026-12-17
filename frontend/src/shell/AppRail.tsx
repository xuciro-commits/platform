import { useAppShellMobile } from "@astryxdesign/core/AppShell";
import { Badge } from "@astryxdesign/core/Badge";
import { Button } from "@astryxdesign/core/Button";
import { Divider } from "@astryxdesign/core/Divider";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { Kbd } from "@astryxdesign/core/Kbd";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars, radiusVars } from "@astryxdesign/core/theme/tokens.stylex";
import { Tooltip } from "@astryxdesign/core/Tooltip";
import { ChatBubbleLeftRightIcon, MagnifyingGlassIcon, SparklesIcon } from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { Fragment, type ReactElement, type ReactNode, useState } from "react";
import { type App, pathOf, type RailGroup } from "../apps";
import { useCommandSearch } from "../commandScope";
import { t } from "../i18n";
import { AssistantPanel } from "../pages/AssistantPanel";
import { useMessagesSummary } from "../pages/messagesModel";
import { motionStyles } from "../pages/motion";
import { type CategoricalHue, EntityAvatar, resolveAppHue } from "../semantic";
import { BellPopover } from "./BellPopover";
import { MemberMenu } from "./MemberMenu";
import { PRODUCT_MAJOR_VERSION } from "./useAppRailDrawer";

const styles = stylex.create({
  rail: {
    width: "100%",
    backgroundColor: colorVars["--color-background-body"],
  },
  middle: { minHeight: 0, scrollbarWidth: "none" },
  dividerWrap: { width: "100%", paddingInline: 4, paddingBlock: 2 },
  anchor: { position: "relative" },
  anchorFull: { position: "relative", width: "100%" },
  unread: { position: "absolute", insetBlockStart: 0, insetInlineEnd: 0, pointerEvents: "none" },
  trailing: { position: "absolute", insetBlock: 0, insetInlineEnd: 8, pointerEvents: "none" },
  expandedButton: { justifyContent: "flex-start", paddingInline: 8 },
  expandedAvatarButton: { justifyContent: "flex-start", paddingInlineStart: 4, paddingInlineEnd: 8 },
  expandedButtonWithTrailing: { paddingInlineEnd: 44 },
  expandedButtonWithKbd: { paddingInlineEnd: 52 },
  appTile: (hue: CategoricalHue, active: boolean) => ({
    width: 22,
    height: 22,
    borderRadius: radiusVars["--radius-inner"],
    flexShrink: 0,
    backgroundColor: active ? `var(--color-background-${hue})` : colorVars["--color-background-surface"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: active ? `var(--color-border-${hue})` : colorVars["--color-border"],
    color: active ? `var(--color-icon-${hue})` : colorVars["--color-text-secondary"],
  }),
  appTileGlyph: {
    lineHeight: 1,
    userSelect: "none",
  },
});

const middle: RailGroup[] = ["installed", "build", "run"];

function AppTile({ id, label, active }: { id: string; label: string; active?: boolean }) {
  const hue = resolveAppHue(id);
  const glyph = [...label.trim()][0]?.toUpperCase() ?? "•";
  return (
    <HStack hAlign="center" vAlign="center" aria-hidden="true" xstyle={styles.appTile(hue, Boolean(active))}>
      <Text type="supporting" weight="semibold" xstyle={styles.appTileGlyph}>
        {glyph}
      </Text>
    </HStack>
  );
}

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
  expanded,
  apps,
  onExpand,
}: {
  current: App;
  compact?: boolean;
  expanded?: boolean;
  apps: App[];
  onExpand?: () => void;
}) {
  const searchScope = useCommandSearch();
  const messagesSummary = useMessagesSummary();
  const unreadMessages = messagesSummary.unreadChannels + messagesSummary.unreadDirect + messagesSummary.unreadMentions;
  const urgentMessages = messagesSummary.unreadMentions + messagesSummary.unreadDirect;
  const { closeMobileNav } = useAppShellMobile();
  const [asking, setAsking] = useState(false);

  const search = expanded && !compact ? (
    <VStack xstyle={styles.anchorFull}>
      <Button
        width="100%"
        label={t("Search")}
        variant="ghost"
        icon={<Icon icon={MagnifyingGlassIcon} />}
        onClick={() => searchScope?.openSearch()}
        xstyle={[styles.expandedButton, styles.expandedButtonWithKbd]}
      />
      <HStack vAlign="center" xstyle={styles.trailing}>
        <Kbd keys="mod+k" />
      </HStack>
    </VStack>
  ) : (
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

  const assistant = (
    <>
      {expanded && !compact ? (
        <Button
          width="100%"
          label={t("Assistant")}
          variant={asking ? "secondary" : "ghost"}
          icon={<Icon icon={SparklesIcon} color={asking ? "accent" : undefined} />}
          onClick={() => setAsking(!asking)}
          xstyle={styles.expandedButton}
        />
      ) : (
        <Tip label={t("Assistant")} below={compact}>
          <IconButton
            label={t("Assistant")}
            variant={asking ? "secondary" : "ghost"}
            icon={<Icon icon={SparklesIcon} color={asking ? "accent" : undefined} />}
            onClick={() => {
              if (compact) closeMobileNav();
              setAsking(!asking);
            }}
          />
        </Tip>
      )}
      <AssistantPanel isOpen={asking} onOpenChange={setAsking} />
    </>
  );

  const notifications = <BellPopover compact={compact} expanded={expanded} onNavigate={compact ? closeMobileNav : undefined} />;
  const member = <MemberMenu compact={compact} expanded={expanded} />;

  if (compact) {
    return (
      <HStack gap={1} vAlign="center">
        <VStack xstyle={styles.anchor}>
          <Tip label={unreadMessages > 0 ? `${t("Messages")} (${unreadMessages})` : t("Messages")} below>
            <IconButton
              label={t("Messages")}
              variant={current.id === "messages" ? "secondary" : "ghost"}
              icon={<Icon icon={ChatBubbleLeftRightIcon} color={current.id === "messages" ? "accent" : undefined} />}
              href="/messages/unreads"
              onClick={closeMobileNav}
            />
          </Tip>
          {unreadMessages > 0 && (
            <StatusDot
              variant={urgentMessages > 0 ? "accent" : "neutral"}
              label={t("Unread")}
              xstyle={[styles.unread, motionStyles.popEnter]}
            />
          )}
        </VStack>
        {search}
        {assistant}
        {notifications}
        {member}
      </HStack>
    );
  }

  const link = (app: App, icon: ReactNode) => {
    const isMessages = app.id === "messages";
    const active = app.id === current.id;
    if (expanded) {
      return (
        <VStack key={app.id} xstyle={styles.anchorFull}>
          <Button
            width="100%"
            label={t(app.label)}
            variant={active ? "secondary" : "ghost"}
            icon={app.badge ? undefined : icon}
            href={pathOf(app)}
            onClick={onExpand}
            aria-current={active ? "page" : undefined}
            xstyle={[
              app.badge ? styles.expandedAvatarButton : styles.expandedButton,
              isMessages && unreadMessages > 0 && styles.expandedButtonWithTrailing,
            ]}
          >
            {app.badge ? (
              <HStack gap={2} vAlign="center">
                {icon}
                <Text type="body" weight={active ? "medium" : undefined} maxLines={1}>{t(app.label)}</Text>
              </HStack>
            ) : undefined}
          </Button>
          {isMessages && unreadMessages > 0 && (
            <HStack gap={1} vAlign="center" xstyle={styles.trailing}>
              {urgentMessages > 0 && <StatusDot variant="accent" label={t("Unread")} />}
              <Badge variant="neutral" label={String(unreadMessages)} />
            </HStack>
          )}
        </VStack>
      );
    }
    const tipLabel = isMessages && unreadMessages > 0 ? `${t(app.label)} (${unreadMessages})` : t(app.label);
    const btn = (
      <Tip key={app.id} label={tipLabel}>
        <IconButton
          label={t(app.label)}
          variant={active ? "secondary" : "ghost"}
          icon={icon}
          href={pathOf(app)}
          onClick={onExpand}
          aria-current={active ? "page" : undefined}
        />
      </Tip>
    );
    if (!isMessages) return btn;
    return (
      <VStack key={app.id} xstyle={styles.anchor}>
        {btn}
        {unreadMessages > 0 && (
          <StatusDot
            variant={urgentMessages > 0 ? "accent" : "neutral"}
            label={t("Unread")}
            xstyle={[styles.unread, motionStyles.popEnter]}
          />
        )}
      </VStack>
    );
  };

  const of = (group: RailGroup) =>
    apps
      .filter((app) => app.group === group)
      .map((app) => {
        const active = app.id === current.id;
        return link(
          app,
          app.badge
            ? <AppTile id={app.id} label={t(app.label)} active={active} />
            : <Icon icon={app.icon} color={active ? "accent" : undefined} />,
        );
      });
  const groups = middle.map(of).filter((links) => links.length);

  const logo = expanded ? (
    <Button
      width="100%"
      label={t("Xirang")}
      variant="ghost"
      href="/home/overview"
      onClick={onExpand}
      xstyle={styles.expandedAvatarButton}
    >
      <HStack gap={2} vAlign="center">
        <EntityAvatar src="/media/logo.svg" name={t("Xirang")} size="sm" shape="rounded" />
        <HStack gap={1.5} vAlign="center">
          <Text type="body" weight="semibold" maxLines={1}>{t("Xirang")}</Text>
          <Text type="supporting" color="secondary">{PRODUCT_MAJOR_VERSION}</Text>
        </HStack>
      </HStack>
    </Button>
  ) : (
    <Tip label={`${t("Xirang")} ${PRODUCT_MAJOR_VERSION}`}>
      <IconButton
        label={t("Xirang")}
        variant="ghost"
        href="/home/overview"
        onClick={onExpand}
        icon={<EntityAvatar src="/media/logo.svg" name={t("Xirang")} size="sm" shape="rounded" />}
      />
    </Tip>
  );

  return (
    <VStack padding={2} paddingBlockStart={3} gap={3} hAlign="stretch" height="100%" xstyle={styles.rail}>
      <VStack gap={3} hAlign="stretch">
        {logo}
        <VStack gap={1} hAlign="stretch">
          {of("start")}
          {search}
          {assistant}
        </VStack>
      </VStack>
      <StackItem size="fill">
        <VStack gap={3} hAlign="stretch" isScrollable height="100%" xstyle={styles.middle}>
          {groups.map((links, index) => (
            <Fragment key={index}>
              <HStack xstyle={styles.dividerWrap}>
                <Divider />
              </HStack>
              <VStack gap={1} hAlign="stretch">
                {links}
              </VStack>
            </Fragment>
          ))}
        </VStack>
      </StackItem>
      <VStack gap={2} hAlign="stretch">
        <HStack xstyle={styles.dividerWrap}>
          <Divider />
        </HStack>
        <VStack gap={1} hAlign="stretch">
          {notifications}
          {of("manage")}
          {member}
        </VStack>
      </VStack>
    </VStack>
  );
}
