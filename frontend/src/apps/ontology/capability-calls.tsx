import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { useState } from "react";
import { t } from "../../i18n";
import { useGutter } from "../../pages/frame";
import { recordList } from "../../pages/RecordList";
import { CapabilityInvokePlayground } from "../../pages/StudioUnifiedPages";
import { usePath } from "../../router";

const CallsHistoryList = recordList({
  type: "build.capabilitycall",
  title: "Capability calls",
  about: "Each call an application made through a capability that a connector serves: what was sent, and what the connector answered.",
});

function CapabilityCallsHub() {
  const [tab, setTab] = useState<"history" | "playground">("history");
  const gutter = useGutter();
  const detail = Boolean(usePath().split("/")[3]);
  if (detail) return <CallsHistoryList />;
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Mode")} value={tab} onChange={(next) => setTab(next as "history" | "playground")}>
          <SegmentedControlItem value="history" label={t("Call ledger")} />
          <SegmentedControlItem value="playground" label={t("Invoke playground")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "history" ? <CallsHistoryList /> : <CapabilityInvokePlayground />}
      </StackItem>
    </VStack>
  );
}

const Entry = Object.assign(CapabilityCallsHub, { recordType: "build.capabilitycall" });

export default Entry;
