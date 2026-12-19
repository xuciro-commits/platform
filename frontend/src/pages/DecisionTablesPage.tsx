import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { recordList } from "./RecordList";

type ColDef = { name: string; type?: string; label?: string };
type ValuesMap = Record<string, unknown>;
type MatrixRow = { when?: ValuesMap; then?: ValuesMap };

function DecisionMatrixPanel({ id, values, record }: { id: string; values: ValuesMap; record: ValuesMap }) {
  const toast = useToast();
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const inputs: ColDef[] = Array.isArray(values.inputs)
    ? (values.inputs as ColDef[]).map((c) => (typeof c === "string" ? { name: c } : c))
    : [];
  const outputs: ColDef[] = Array.isArray(values.outputs)
    ? (values.outputs as ColDef[]).map((c) => (typeof c === "string" ? { name: c } : c))
    : [];
  const initialRows: MatrixRow[] = Array.isArray(values.rows) ? (values.rows as MatrixRow[]) : [];

  const [rows, setRows] = useState<MatrixRow[]>(initialRows);
  const [newInCol, setNewInCol] = useState("");
  const [newOutCol, setNewOutCol] = useState("");
  const [inCols, setInCols] = useState<ColDef[]>(inputs);
  const [outCols, setOutCols] = useState<ColDef[]>(outputs);
  const [saving, setSaving] = useState(false);

  const editAction = catalog.status === "ready"
    ? catalog.data.find((a) => a.schema === "build.table.edit" || a.schema === "build.table.save")
    : undefined;

  const updateCell = (rowIndex: number, side: "when" | "then", colName: string, nextVal: string) => {
    setRows((prev) =>
      prev.map((row, idx) =>
        idx === rowIndex
          ? { ...row, [side]: { ...(row[side] ?? {}), [colName]: nextVal } }
          : row,
      ),
    );
  };

  const addRow = () => setRows((prev) => [...prev, { when: {}, then: {} }]);
  const removeRow = (idx: number) => setRows((prev) => prev.filter((_, i) => i !== idx));

  const saveMatrix = async () => {
    if (!editAction || saving) return;
    setSaving(true);
    try {
      await send(
        editAction,
        id,
        { inputs: inCols, outputs: outCols, rows },
        Number(record.revision ?? 0),
      );
      reread();
      toast({ body: t("Decision matrix saved.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setSaving(false);
    }
  };

  return (
    <VStack gap={4}>
      <Card padding={4}>
        <VStack gap={4}>
          <HStack justify="between" vAlign="center" wrap="wrap">
            <VStack gap={0.5}>
              <Heading level={3}>{t("2D decision rule matrix")}</Heading>
              <Text type="supporting" color="secondary">
                {t("Top-down first-match evaluation: define condition columns (WHEN) and resulting output columns (THEN).")}
              </Text>
            </VStack>
            <HStack gap={2}>
              <Button label={t("Add rule row")} variant="secondary" size="sm" onClick={addRow} />
              {editAction && (
                <Button label={t("Save matrix")} variant="primary" size="sm" isLoading={saving} onClick={() => void saveMatrix()} />
              )}
            </HStack>
          </HStack>

          <HStack gap={2} wrap="wrap" vAlign="end">
            <TextInput label={t("Add input column")} value={newInCol} onChange={setNewInCol} placeholder={t("creditScore")} />
            <Button
              label={t("Add WHEN")}
              variant="secondary"
              size="sm"
              isDisabled={!newInCol.trim()}
              onClick={() => {
                setInCols((prev) => [...prev, { name: newInCol.trim(), type: "string" }]);
                setNewInCol("");
              }}
            />
            <TextInput label={t("Add output column")} value={newOutCol} onChange={setNewOutCol} placeholder={t("tier")} />
            <Button
              label={t("Add THEN")}
              variant="secondary"
              size="sm"
              isDisabled={!newOutCol.trim()}
              onClick={() => {
                setOutCols((prev) => [...prev, { name: newOutCol.trim(), type: "string" }]);
                setNewOutCol("");
              }}
            />
          </HStack>

          {inCols.length === 0 && outCols.length === 0 ? (
            <EmptyState
              isCompact
              headingLevel={4}
              title={t("No matrix columns defined yet")}
              description={t("Add at least one WHEN condition column and one THEN output column above to author rules.")}
            />
          ) : (
            <VStack gap={2}>
              {rows.map((row, idx) => (
                <Card key={idx} padding={3}>
                  <VStack gap={2}>
                    <HStack justify="between" vAlign="center">
                      <Token label={`${t("Rule")} #${idx + 1}`} color="blue" size="sm" />
                      <Button label={t("Remove")} variant="ghost" size="sm" onClick={() => removeRow(idx)} />
                    </HStack>
                    <HStack gap={2} wrap="wrap">
                      {inCols.map((col) => (
                        <StackItem key={`in-${col.name}`} size="fill">
                          <TextInput
                            label={`WHEN · ${col.label || col.name}`}
                            value={String(row.when?.[col.name] ?? "")}
                            onChange={(v) => updateCell(idx, "when", col.name, v)}
                            placeholder="*"
                          />
                        </StackItem>
                      ))}
                      {outCols.map((col) => (
                        <StackItem key={`out-${col.name}`} size="fill">
                          <TextInput
                            label={`THEN · ${col.label || col.name}`}
                            value={String(row.then?.[col.name] ?? "")}
                            onChange={(v) => updateCell(idx, "then", col.name, v)}
                          />
                        </StackItem>
                      ))}
                    </HStack>
                  </VStack>
                </Card>
              ))}
            </VStack>
          )}
        </VStack>
      </Card>
    </VStack>
  );
}

export const DecisionTablesPage = recordList({
  type: "build.table",
  project: true,
  title: "Decision tables",
  about: "A 2D decision table maps business input conditions to deterministic outputs or action proposals without custom code.",
  panels: [
    {
      value: "matrix",
      label: "Rule matrix",
      render: ({ id, values, record }) => <DecisionMatrixPanel id={id} values={values} record={record} />,
    },
  ],
});
