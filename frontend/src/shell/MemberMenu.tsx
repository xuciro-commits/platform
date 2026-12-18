import { Button } from "@astryxdesign/core/Button";
import {
  DropdownMenu,
  DropdownMenuDivider,
  DropdownMenuItem,
  DropdownMenuSubMenu,
} from "@astryxdesign/core/DropdownMenu";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Text } from "@astryxdesign/core/Text";
import { borderVars, colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import { Tooltip } from "@astryxdesign/core/Tooltip";
import {
  ArrowRightStartOnRectangleIcon,
  CheckIcon,
  Cog6ToothIcon,
  ComputerDesktopIcon,
  MoonIcon,
  PaintBrushIcon,
  PlusIcon,
  ScaleIcon,
  SunIcon,
  SwatchIcon,
  UserCircleIcon,
} from "@heroicons/react/24/outline";
import * as stylex from "@stylexjs/stylex";
import { useState, useSyncExternalStore } from "react";
import { endSession, switchAccount, useAccounts, useSession } from "../host";
import { t } from "../i18n";
import { PersonAvatar } from "../semantic";
import { useAccount } from "./account";
import { AddAccountDialog } from "./AddAccountDialog";
import { setAppearance, setStyleTheme, STYLE_THEMES, type StyleThemeSlug, useAppearance, useIsDark, useStyleTheme } from "./appearance";
import { SettingsDialog, type SettingsPanelId } from "./settings/SettingsDialog";

const styles = stylex.create({
  expandedButton: { justifyContent: "flex-start", paddingInlineStart: 4, paddingInlineEnd: 8 },
  swatchOuter: {
    width: 14,
    height: 14,
    borderRadius: "50%",
    backgroundColor: colorVars["--color-background-body"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border-emphasized"],
    flexShrink: 0,
  },
  swatchInner: {
    width: 7,
    height: 7,
    borderRadius: "50%",
    backgroundColor: colorVars["--color-accent"],
  },
});

let openPanel: SettingsPanelId | null = null;
const panelListeners = new Set<() => void>();

export function openSettingsPanel(next: SettingsPanelId | null) {
  openPanel = next;
  panelListeners.forEach((notify) => notify());
}

const setOpenPanel = openSettingsPanel;

function subscribePanel(notify: () => void) {
  panelListeners.add(notify);
  return () => {
    panelListeners.delete(notify);
  };
}

function ThemeMiniSwatch({ slug, mode }: { slug: StyleThemeSlug; mode: "light" | "dark" }) {
  return (
    <HStack
      data-theme-preview={slug}
      data-preview-mode={mode}
      hAlign="center"
      vAlign="center"
      aria-hidden="true"
      xstyle={styles.swatchOuter}
    >
      <HStack xstyle={styles.swatchInner} />
    </HStack>
  );
}

export function MemberMenu({ compact, expanded }: { compact?: boolean; expanded?: boolean }) {
  const session = useSession();
  const accounts = useAccounts();
  const settingsPanel = useSyncExternalStore(subscribePanel, () => openPanel);
  const setSettingsPanel = setOpenPanel;
  const [adding, setAdding] = useState(false);
  const account = useAccount();
  const { me: data, name } = account;
  const appearance = useAppearance();
  const styleTheme = useStyleTheme();
  const isDark = useIsDark();
  const previewMode = isDark ? "dark" : "light";
  const email = data?.account.effective.email || data?.account.email || data?.principalId || "";
  const subtitle = data?.tenant.name || data?.tenantId || email;
  const avatar = (data?.account as { avatar?: string; effective?: { avatar?: string } } | undefined)?.avatar
    || (data?.account as { effective?: { avatar?: string } } | undefined)?.effective?.avatar;

  const chooseMode = (next: "light" | "dark" | "system") => {
    setAppearance(next);
    if (account.canSave) account.save({ theme: next });
  };

  return (
    <>
      <DropdownMenu
        hasChevron={false}
        placement={compact ? "below" : "end"}
        alignment={compact ? "end" : "start"}
        menuWidth={240}
        menuMaxHeight={480}
        renderTrigger={(props) =>
          expanded && !compact ? (
            <Button
              {...props}
              width="100%"
              label={t("Account")}
              variant="ghost"
              xstyle={styles.expandedButton}
            >
              <HStack gap={2} vAlign="center">
                <PersonAvatar name={name} id={data?.principalId} avatar={avatar} size="sm" />
                <Text type="body" maxLines={1}>{name || t("Account")}</Text>
              </HStack>
            </Button>
          ) : (
            <Tooltip content={name || t("Account")} placement={compact ? "below" : "end"}>
              <IconButton {...props} label={t("Account")} variant="ghost" icon={<PersonAvatar name={name} id={data?.principalId} avatar={avatar} size="sm" />} />
            </Tooltip>
          )
        }
      >
        <DropdownMenuSubMenu
          label={
            <HStack gap={2} vAlign="center">
              <PersonAvatar name={name} id={data?.principalId} avatar={avatar} size="sm" />
              <VStack gap={0}>
                <Text type="body" weight="semibold" maxLines={1}>{name || t("Account")}</Text>
                {subtitle && <Text type="supporting" color="secondary" maxLines={1}>{subtitle}</Text>}
              </VStack>
            </HStack>
          }
        >
          {email && (
            <DropdownMenuItem icon={UserCircleIcon} label={email} isDisabled />
          )}
          {accounts.map((entry) => {
            const active = entry.token === session?.token;
            const label = entry.name || entry.id;
            return (
              <DropdownMenuItem
                key={entry.token}
                label={
                  <HStack gap={2} vAlign="center">
                    <PersonAvatar name={label} id={entry.id} size="sm" />
                    <VStack gap={0}>
                      <Text type="body" weight={active ? "medium" : "normal"} maxLines={1}>{label}</Text>
                      {entry.tenantName && <Text type="supporting" color="secondary" maxLines={1}>{entry.tenantName}</Text>}
                    </VStack>
                  </HStack>
                }
                endContent={active ? <Icon icon={CheckIcon} size="sm" /> : undefined}
                onClick={() => switchAccount(entry.token, entry.tenant)}
              />
            );
          })}
          <DropdownMenuDivider />
          <DropdownMenuItem icon={PlusIcon} label={t("Add account")} onClick={() => setAdding(true)} />
        </DropdownMenuSubMenu>
        <DropdownMenuDivider />
        <DropdownMenuItem icon={UserCircleIcon} label={t("Profile")} onClick={() => setSettingsPanel("profile")} />
        <DropdownMenuSubMenu icon={SwatchIcon} label={t("Theme")}>
          {STYLE_THEMES.map((item) => {
            const active = item.slug === styleTheme;
            return (
              <DropdownMenuItem
                key={item.slug}
                label={
                  <HStack gap={2} vAlign="center">
                    <ThemeMiniSwatch slug={item.slug} mode={previewMode} />
                    <Text type="body" weight={active ? "medium" : "normal"} maxLines={1}>
                      {t(item.label)}
                    </Text>
                  </HStack>
                }
                endContent={active ? <Icon icon={CheckIcon} size="sm" /> : undefined}
                onClick={() => setStyleTheme(item.slug)}
              />
            );
          })}
          <DropdownMenuDivider />
          <DropdownMenuItem
            icon={SunIcon}
            label={t("Light")}
            endContent={appearance === "light" ? <Icon icon={CheckIcon} size="sm" /> : undefined}
            onClick={() => chooseMode("light")}
          />
          <DropdownMenuItem
            icon={MoonIcon}
            label={t("Dark")}
            endContent={appearance === "dark" ? <Icon icon={CheckIcon} size="sm" /> : undefined}
            onClick={() => chooseMode("dark")}
          />
          <DropdownMenuItem
            icon={ComputerDesktopIcon}
            label={t("Match system")}
            endContent={appearance === "system" ? <Icon icon={CheckIcon} size="sm" /> : undefined}
            onClick={() => chooseMode("system")}
          />
        </DropdownMenuSubMenu>
        <DropdownMenuItem icon={ScaleIcon} label={t("Field devices")} onClick={() => setSettingsPanel("field")} />
        <DropdownMenuItem icon={PaintBrushIcon} label={t("Preferences")} onClick={() => setSettingsPanel("appearance")} />
        <DropdownMenuItem icon={Cog6ToothIcon} label={t("Settings")} onClick={() => setSettingsPanel("language")} />
        <DropdownMenuDivider />
        <DropdownMenuItem icon={ArrowRightStartOnRectangleIcon} label={t("Sign out")} onClick={endSession} />
      </DropdownMenu>
      {settingsPanel && <SettingsDialog initialPanel={settingsPanel} onPanel={setSettingsPanel} onClose={() => setSettingsPanel(null)} />}
      {adding && <AddAccountDialog onClose={() => setAdding(false)} />}
    </>
  );
}
