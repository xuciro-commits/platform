import { Banner } from "@astryxdesign/core/Banner";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { pixel, proportional, Table, type TableColumn } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import * as stylex from "@stylexjs/stylex";
import type { Api } from "../../host";
import { t } from "../../i18n";
import { SemanticValue } from "../../semantic";
import type { Described } from "../describe";
import type { Line } from "../recordLinesModel";
import { LineMetric } from "./LineMetric";
import { ProportionBar } from "./primitives";
import { projectSteps, type StepBinding } from "./steps";

const styles = stylex.create({ metric: { minWidth: 80 } });

type Props = {
  binding: StepBinding;
  child: Described;
  id: string;
  partial: boolean;
  rows: Line[];
  withheld: ReadonlyMap<string, string[]>;
  refs?: Api.RecordSetResult["refs"];
};

export function StepLines({ binding, child, id, rows, withheld, refs, partial }: Props) {
  const { position, operation, station, minutes, notes, owner } = binding;
  const { ordered, longest, partial: skipped } = projectSteps(binding, id, rows, withheld);
  type Step = typeof ordered[number];
  const unavailable = <Text type="supporting" color="secondary">{t("Cannot view")}</Text>;
  const reference = (field: Api.FieldInfo, step: Step) => step.hidden.includes(field.name) ? unavailable : (
    <SemanticValue field={field} value={step.row[field.name]} name={refs?.[field.name]?.[String(step.row[field.name])]} size="md" surface="cell" />
  );
  const metric = (field: Api.FieldInfo, step: Step) => step.hidden.includes(field.name) ? unavailable : (
    <LineMetric child={child} field={field} owner={owner} row={step.row} />
  );
  const columns: TableColumn<Step>[] = [
    { key: position.name, header: t(position.title), width: pixel(112), align: "end", renderCell: step => metric(position, step) },
    {
      key: operation.name, header: t(operation.title), width: proportional(1, { minWidth: 160 }),
      renderCell: step => (
        <VStack gap={1}>
          {reference(operation, step)}
          {notes && !step.hidden.includes(notes.name) && typeof step.row[notes.name] === "string" && (
            <Text type="supporting" color="secondary" maxLines={2}>{String(step.row[notes.name])}</Text>
          )}
        </VStack>
      ),
    },
    { key: station.name, header: t(station.title), width: proportional(1, { minWidth: 128 }), renderCell: step => reference(station, step) },
    {
      key: minutes.name, header: t(minutes.title), width: proportional(1.4, { minWidth: 208 }), align: "end",
      renderCell: step => (
        <HStack gap={2} vAlign="center">
          <StackItem size="fill">
            {step.duration && <ProportionBar ratio={step.duration / longest} tone="info" size="md" />}
          </StackItem>
          <VStack xstyle={styles.metric}>{metric(minutes, step)}</VStack>
        </HStack>
      ),
    },
  ];
  return (
    <VStack gap={2}>
      {(partial || skipped) && <Banner status="warning" title={t("Some rows are unavailable")} />}
      <Text type="supporting" color="secondary">{t("Time compared with the longest visible step")}</Text>
      <Table aria-label={t(child.plural)} data={ordered} idKey="id" columns={columns} hasHover />
    </VStack>
  );
}
