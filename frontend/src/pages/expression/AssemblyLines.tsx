import { Banner } from "@astryxdesign/core/Banner";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { pixel, proportional, Table, type TableColumn, useTableTreeData, useTableTreeState } from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { CubeIcon, ExclamationTriangleIcon, Square3Stack3DIcon } from "@heroicons/react/24/outline";
import { useMemo } from "react";
import type { Api } from "../../host";
import { t } from "../../i18n";
import { SemanticValue } from "../../semantic";
import type { Described } from "../describe";
import { LineMetric } from "./LineMetric";
import { columnMinWidth, type Line } from "../recordLinesModel";
import { type AssemblyBinding, type AssemblyNode, projectAssembly } from "./assembly";

type Props = {
  binding: AssemblyBinding;
  child: Described;
  id: string;
  partial: boolean;
  rows: Line[];
  withheld: ReadonlyMap<string, string[]>;
  refs?: Api.RecordSetResult["refs"];
};

function issueText(issue: AssemblyNode["issue"]) {
  if (issue === "cycle") return t("Circular relationship");
  if (issue === "missing") return t("Parent not in visible records");
  if (issue === "restricted") return t("Cannot view");
  if (issue === "duplicate") return t("Duplicate row number");
  return t("Invalid row number");
}

export function AssemblyLines({ binding, child, id, rows, withheld, refs, partial: incomplete }: Props) {
  const { component, quantity, owner } = binding;
  const { roots, detached, partial, expanded } = useMemo(() => projectAssembly(owner, id, rows, withheld), [owner, id, rows, withheld]);
  const { visibleData, treeConfig } = useTableTreeState({ data: roots, idKey: "id", defaultExpandedIds: expanded, indent: "lg" });
  const name = (node: AssemblyNode) => withheld.get(node.id)?.includes(component.name) ? undefined : refs?.[component.name]?.[String(node.row[component.name])];
  const tree = useTableTreeData({ ...treeConfig, hasExpandAllControl: true, getRowLabel: node => name(node) ?? "" });
  const columns: TableColumn<AssemblyNode>[] = [
    {
      key: component.name, header: t(component.title), width: proportional(1, { minWidth: columnMinWidth(component, 0) }),
      renderCell: node => {
        const hidden = withheld.get(node.id);
        const assembly = !hidden?.includes("isexpandable") && node.row.isexpandable === true;
        return (
          <HStack vAlign="center" gap={2} wrap="wrap">
            <Icon icon={assembly ? Square3Stack3DIcon : CubeIcon} color={assembly ? "accent" : "secondary"} size="sm" label={assembly ? t("Sub-assembly") : undefined} />
            {hidden?.includes(component.name) ? <Text type="supporting">{t("Cannot view")}</Text>
              : <SemanticValue field={component} value={node.row[component.name]} name={name(node)} size="md" surface="cell" />}
            {node.number != null && <Text type="supporting" color="secondary">{"#" + node.number}</Text>}
            {node.issue && <Text type="supporting">{issueText(node.issue)}</Text>}
          </HStack>
        );
      },
    },
    {
      key: quantity.name, header: t(quantity.title), align: "end", width: pixel(columnMinWidth(quantity, 1)),
      renderCell: node => withheld.get(node.id)?.includes(quantity.name) ? <Text type="supporting">{t("Cannot view")}</Text>
        : <LineMetric child={child} row={node.row} owner={owner} field={quantity} />,
    },
  ];
  return (
    <VStack gap={2}>
      {(partial || incomplete) && <Banner status="warning" title={t("Some rows are unavailable")} />}
      {roots.length > 0 && <Table aria-label={t(child.plural)} data={visibleData} idKey="id" columns={columns} plugins={{ tree }} density="compact" hasHover />}
      {detached.length > 0 && (
        <>
          <HStack vAlign="center" gap={2}>
            <Icon icon={ExclamationTriangleIcon} size="sm" color="warning" />
            <Text weight="medium">{t("Rows outside the assembly")}</Text>
          </HStack>
          <Table aria-label={t("Rows outside the assembly")} data={detached} idKey="id" columns={columns} density="compact" hasHover />
        </>
      )}
    </VStack>
  );
}
