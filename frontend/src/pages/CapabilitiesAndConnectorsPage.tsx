import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { useState } from "react";
import type { Api } from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import { CapabilitiesList, CapabilityPage } from "./Capabilities";
import { useGutter } from "./frame";
import { listPage } from "./ListEntry";

const RuntimeConnectorsList = listPage<Api.ConnectorView[], Api.ConnectorView>({
  title: "Runtime connectors",
  about: "Built-in and registered runtime data connectors, their heartbeat health and inbound/outbound data classes.",
  read: "/v1/connectors",
  rows: (answer) => answer,
  id: (item) => item.id,
  columns: [
    { key: "id", header: "Connector", kind: "code", text: (item) => item.id },
    {
      key: "state",
      header: "State",
      width: 120,
      text: (item) => (item.disabled ? t("Disabled") : t("Enabled")),
      value: (item) => !item.disabled,
      dot: (item) => (item.disabled ? "neutral" : "success"),
    },
    {
      key: "health",
      header: "Health",
      width: 130,
      text: (item) => t(item.health || "ok"),
      dot: (item) => (item.health === "failing" || item.lastError ? "error" : "success"),
    },
    { key: "direction", header: "Direction", width: 130, text: (item) => t(item.direction) },
    { key: "classes", header: "Data classes", text: (item) => (item.dataClasses ?? []).join(", ") },
    { key: "seen", header: "Last seen", width: 150, kind: "time", text: (item) => item.lastSeen ?? "" },
    { key: "error", header: "Last error", hiddenByDefault: true, text: (item) => item.lastError?.error ?? "" },
  ],
  actions: {
    row: (item) => [
      item.disabled
        ? { schema: "platform.connector.enable", label: "Enable" }
        : { schema: "platform.connector.disable", label: "Disable" },
    ],
  },
});

export function CapabilitiesAndConnectorsPage() {
  const id = usePath().split("/").slice(3).join("/");
  const [tab, setTab] = useState<"protocols" | "connectors">("protocols");
  const gutter = useGutter();
  if (id) return <CapabilityPage id={decodeURIComponent(id)} />;
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "protocols" | "connectors")}>
          <SegmentedControlItem value="protocols" label={t("Capability protocols")} />
          <SegmentedControlItem value="connectors" label={t("Runtime connectors")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "protocols" ? <CapabilitiesList /> : <RuntimeConnectorsList />}
      </StackItem>
    </VStack>
  );
}
