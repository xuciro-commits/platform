import { useAppShellMobile } from "@astryxdesign/core/AppShell";
import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { Kbd } from "@astryxdesign/core/Kbd";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Tooltip } from "@astryxdesign/core/Tooltip";
import { createContext, type ReactNode, useCallback, useContext, useLayoutEffect, useMemo, useState } from "react";
import { t } from "../i18n";
import { motionStyles } from "../pages/motion";
import { SidebarPanelIcon } from "./sidebarIcon";

type SidebarControlValue = {
  collapsed: boolean;
  hasInlineHeader: boolean;
  collapse: () => void;
  expand: () => void;
  toggle: () => void;
  claimHeader: () => () => void;
};

const SidebarControlContext = createContext<SidebarControlValue | null>(null);

export function SidebarControlProvider({
  collapsed,
  collapse,
  expand,
  toggle,
  children,
}: {
  collapsed: boolean;
  collapse: () => void;
  expand: () => void;
  toggle: () => void;
  children: ReactNode;
}) {
  const [headerClaims, setHeaderClaims] = useState(0);
  const claimHeader = useCallback(() => {
    setHeaderClaims((count) => count + 1);
    return () => setHeaderClaims((count) => Math.max(0, count - 1));
  }, []);
  const value = useMemo<SidebarControlValue>(
    () => ({
      collapsed,
      hasInlineHeader: headerClaims > 0,
      collapse,
      expand,
      toggle,
      claimHeader,
    }),
    [claimHeader, collapse, collapsed, expand, headerClaims, toggle],
  );
  return <SidebarControlContext value={value}>{children}</SidebarControlContext>;
}

export function useSidebarControl() {
  return useContext(SidebarControlContext);
}

export function useSidebarHeaderSlot(): boolean {
  const control = useContext(SidebarControlContext);
  const { isMobile } = useAppShellMobile();
  const claimHeader = control?.claimHeader;
  useLayoutEffect(() => (claimHeader ? claimHeader() : undefined), [claimHeader]);
  return Boolean(control && control.collapsed && !isMobile);
}

export function SidebarToggleButton({
  mode,
  onPress,
}: {
  mode: "collapse" | "expand";
  onPress?: () => void;
}) {
  const control = useContext(SidebarControlContext);
  const label = mode === "collapse" ? t("Hide sidebar") : t("Show sidebar");
  const handleClick = onPress ?? (mode === "collapse" ? control?.collapse : control?.expand);
  const button = (
    <Tooltip content={<HStack gap={2} vAlign="center">{label}<Kbd keys="mod+b" /></HStack>} placement="end">
      <IconButton
        label={label}
        variant="ghost"
        size="sm"
        icon={<Icon icon={SidebarPanelIcon} />}
        onClick={handleClick}
      />
    </Tooltip>
  );
  if (mode === "expand") {
    return <VStack xstyle={motionStyles.sidebarRelayEnter}>{button}</VStack>;
  }
  return button;
}
