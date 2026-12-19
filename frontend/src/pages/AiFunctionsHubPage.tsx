import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { useState } from "react";
import { t } from "../i18n";
import { usePath } from "../router";
import { useGutter } from "./frame";
import { recordList } from "./RecordList";

const AiFunctionsRecordList = recordList({
  type: "build.function",
  project: true,
  title: "AI functions",
  about: "Typed AI functions with structured output schemas, object bindings and human-in-the-loop proposal policies.",
});

const AiFunctionCallsList = recordList({
  type: "build.function-call",
  title: "AI proposals & calls",
  about: "Review typed AI function outputs, inspect source revisions and adopt approved action proposals into the business ledger.",
});

export function AiFunctionsHubPage() {
  const [tab, setTab] = useState<"functions" | "calls">("functions");
  const gutter = useGutter();
  if (usePath().split("/")[3]) return <AiFunctionsRecordList />;
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Surface")} value={tab} onChange={(next) => setTab(next as "functions" | "calls")}>
          <SegmentedControlItem value="functions" label={t("AI functions")} />
          <SegmentedControlItem value="calls" label={t("Call reviews & adoption")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "functions" ? <AiFunctionsRecordList /> : <AiFunctionCallsList />}
      </StackItem>
    </VStack>
  );
}
