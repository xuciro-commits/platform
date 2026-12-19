import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import {
  aggregateObjectSetRecords,
  type Api,
  countObjectSetRecords,
  loadObjectSetRecords,
  reasonOf,
  useRead,
} from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import { useGutter } from "./frame";
import { recordList } from "./RecordList";

const SavedQueriesList = recordList({
  type: "build.query",
  project: true,
  title: "Object sets & queries",
  about: "A named object set declares reusable filters, interface projections and sorts that pages, actions and agents query consistently.",
});

function ObjectSetPlayground() {
  const gutter = useGutter();
  if (usePath().split("/")[3]) return <SavedQueriesList />;
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const [objectType, setObjectType] = useState("");
  const [groupField, setGroupField] = useState("");
  const [measureOp, setMeasureOp] = useState("count");
  const [measureField, setMeasureField] = useState("");
  const [busy, setBusy] = useState(false);
  const [countVal, setCountVal] = useState<number | null>(null);
  const [resultText, setResultText] = useState("");

  const chosenEntity = entities.status === "ready" ? entities.data.find((e) => e.type === objectType) : undefined;
  const setSpec = { base: objectType };

  const runCount = async () => {
    if (!objectType) return;
    setBusy(true);
    try {
      const ans = await countObjectSetRecords(setSpec);
      setCountVal(ans.count);
      setResultText(JSON.stringify(ans, null, 2));
    } catch (problem) {
      setResultText(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const runLoad = async () => {
    if (!objectType) return;
    setBusy(true);
    try {
      const ans = await loadObjectSetRecords({ set: setSpec, limit: 20 });
      setCountVal(ans.total);
      setResultText(JSON.stringify(ans.records, null, 2));
    } catch (problem) {
      setResultText(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const runAggregate = async () => {
    if (!objectType) return;
    setBusy(true);
    try {
      const ans = await aggregateObjectSetRecords({
        set: setSpec,
        groups: groupField.trim() ? [groupField.trim()] : undefined,
        measures: [{ op: measureOp, field: measureField.trim() || undefined, as: "value" }],
      });
      setResultText(JSON.stringify(ans, null, 2));
    } catch (problem) {
      setResultText(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <VStack padding={gutter} gap={4}>
      <Card padding={4}>
        <VStack gap={4}>
          <HStack justify="between" vAlign="center">
            <VStack gap={0.5}>
              <Heading level={3}>{t("Composable object-set & OLAP explorer")}</Heading>
              <Text type="supporting" color="secondary">
                {t("Run live count, bounded record load and multi-dimensional aggregations directly over /v1/object-sets.")}
              </Text>
            </VStack>
            {countVal !== null && <Token label={`${countVal} ${t("Records")}`} color="blue" size="sm" />}
          </HStack>
          <FormLayout>
            <Selector
              label={t("Base object type")}
              hasSearch
              value={objectType}
              onChange={(next) => {
                setObjectType(next);
                setGroupField("");
                setMeasureField("");
              }}
              options={entities.status === "ready" ? entities.data.map((e) => ({ value: e.type, label: `${e.title || e.type} · ${e.type}` })) : []}
            />
            <Selector
              label={t("Group by field (optional)")}
              hasSearch
              value={groupField}
              onChange={setGroupField}
              options={[
                { value: "", label: t("None") },
                ...(chosenEntity?.fields.map((f) => ({ value: f.name, label: `${f.title || f.name} (${f.name})` })) ?? []),
              ]}
            />
            <Selector
              label={t("Aggregation measure")}
              value={measureOp}
              onChange={setMeasureOp}
              options={[
                { value: "count", label: t("Count") },
                { value: "sum", label: t("Sum") },
                { value: "avg", label: t("Average") },
                { value: "min", label: t("Minimum") },
                { value: "max", label: t("Maximum") },
              ]}
            />
            {measureOp !== "count" && (
              <TextInput label={t("Measure numeric field")} value={measureField} onChange={setMeasureField} placeholder={t("amount")} />
            )}
          </FormLayout>
          <HStack gap={2} justify="end">
            <Button label={t("Count")} variant="secondary" isLoading={busy} isDisabled={!objectType} onClick={() => void runCount()} />
            <Button label={t("Load sample (20)")} variant="secondary" isLoading={busy} isDisabled={!objectType} onClick={() => void runLoad()} />
            <Button label={t("Aggregate")} variant="primary" isLoading={busy} isDisabled={!objectType} onClick={() => void runAggregate()} />
          </HStack>
          {resultText && <CodeBlock code={resultText} language="json" title={t("Object-set result")} hasCopyButton />}
        </VStack>
      </Card>
    </VStack>
  );
}

export function ObjectSetsQueryPage() {
  const [tab, setTab] = useState<"saved" | "explorer">("saved");
  const gutter = useGutter();
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Mode")} value={tab} onChange={(next) => setTab(next as "saved" | "explorer")}>
          <SegmentedControlItem value="saved" label={t("Named object sets")} />
          <SegmentedControlItem value="explorer" label={t("Live query & aggregation")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "saved" ? <SavedQueriesList /> : <ObjectSetPlayground />}
      </StackItem>
    </VStack>
  );
}
