import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { useState } from "react";
import { t } from "../i18n";
import { usePath } from "../router";
import { useGutter } from "./frame";
import { recordList } from "./RecordList";

const FlowInstancesList = recordList({
  type: "flow.instance",
  title: "Workflow instances",
  about: "Live and completed workflow executions across your published process definitions.",
});

const FlowDeadLettersList = recordList({
  type: "flow.dead-letter",
  title: "Dead-letter queue",
  about: "Failed workflow action or protocol letters retained for operator inspection and replay.",
});

const FlowOutputsList = recordList({
  type: "flow.output",
  title: "Workflow outputs",
  about: "Materialized step outputs produced by completed workflow instances.",
});

export function WorkflowsDeadLetterPage() {
  const [tab, setTab] = useState<"instances" | "deadletters" | "outputs">("instances");
  const gutter = useGutter();
  if (usePath().split("/")[3]) return <FlowInstancesList />;
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "instances" | "deadletters" | "outputs")}>
          <SegmentedControlItem value="instances" label={t("Workflow instances")} />
          <SegmentedControlItem value="deadletters" label={t("Dead-letter queue")} />
          <SegmentedControlItem value="outputs" label={t("Workflow outputs")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "instances" ? <FlowInstancesList /> : tab === "deadletters" ? <FlowDeadLettersList /> : <FlowOutputsList />}
      </StackItem>
    </VStack>
  );
}
