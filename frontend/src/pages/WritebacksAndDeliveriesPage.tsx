import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { useState } from "react";
import type { Api, DeliveryLedgerEntry } from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import { useGutter } from "./frame";
import { listPage } from "./ListEntry";
import { recordList } from "./RecordList";

const WritebacksRecordList = recordList({
  type: "build.writeback",
  project: true,
  title: "Writebacks",
  about: "A writeback sends an accepted action to an external system through a connection, in order and with automatic retries.",
});

const DeliveriesLedgerList = listPage<DeliveryLedgerEntry[], DeliveryLedgerEntry>({
  title: "Outbound deliveries",
  about: "Ordered webhook and event deliveries dispatched to external subscribers and internal integration handlers.",
  read: "/v1/deliveries",
  rows: (answer) => answer,
  id: (row) => row.id ?? `${row.at}-${row.subscriber}-${row.action}-${row.target}`,
  columns: [
    { key: "action", header: "Action", kind: "code", text: (row) => row.action },
    { key: "subscriber", header: "Subscriber", width: 140, kind: "code", text: (row) => row.subscriber },
    { key: "outcome", header: "Outcome", width: 120, text: (row) => t(row.outcome), value: (row) => row.outcome, dot: (row) => (row.outcome === "ok" ? "success" : "error") },
    { key: "attempt", header: "Attempts", width: 100, kind: "number", text: (row) => String(row.attempt), value: (row) => row.attempt },
    { key: "target", header: "Target", kind: "code", text: (row) => row.target },
    { key: "at", header: "When", width: 150, kind: "time", text: (row) => row.at },
  ],
  groups: [
    { key: "outcome", label: "Outcome", of: (row) => t(row.outcome) },
    { key: "subscriber", label: "Subscriber", of: (row) => row.subscriber },
  ],
});

type EndpointItem = { id: string; url?: string; address?: string; app?: string; state?: string; events?: string[] };

const SubscriberEndpointsList = listPage<EndpointItem[], EndpointItem>({
  title: "Subscriber endpoints",
  about: "Registered external HTTP endpoints receiving workspace domain events, effects and notifications.",
  read: "/v1/endpoints",
  rows: (answer) => answer,
  id: (ep) => ep.id,
  columns: [
    { key: "id", header: "Endpoint", kind: "code", text: (ep) => ep.id },
    { key: "url", header: "Address", kind: "code", text: (ep) => ep.url || ep.address || "" },
    { key: "events", header: "Subscribed events", text: (ep) => (ep.events ?? []).join(", ") },
  ],
  createLabel: "Add endpoint",
  actions: {
    create: "platform.endpoint.add",
    row: () => [{ schema: "platform.endpoint.remove" }],
  },
});

export function WritebacksAndDeliveriesPage() {
  const [tab, setTab] = useState<"writebacks" | "deliveries" | "endpoints">("writebacks");
  const gutter = useGutter();
  if (usePath().split("/")[3]) return <WritebacksRecordList />;
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "writebacks" | "deliveries" | "endpoints")}>
          <SegmentedControlItem value="writebacks" label={t("Writebacks")} />
          <SegmentedControlItem value="deliveries" label={t("Delivery logs")} />
          <SegmentedControlItem value="endpoints" label={t("Subscriber endpoints")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "writebacks" ? <WritebacksRecordList /> : tab === "deliveries" ? <DeliveriesLedgerList /> : <SubscriberEndpointsList />}
      </StackItem>
    </VStack>
  );
}
