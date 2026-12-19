import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { createElement, useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../../host";
import { t } from "../../i18n";
import { DatasetRows } from "../../pages/DataRows";
import { recordList } from "../../pages/RecordList";

type ValuesMap = Record<string, unknown>;
function DatasetProjectionPanel({ id, values, record }: { id: string; values: ValuesMap; record: ValuesMap }) {
  const toast = useToast();
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const [busy, setBusy] = useState(false);
  const projectAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "build.dataset.projected") : undefined;
  const hasProjections = Array.isArray(values.projections) && values.projections.length > 0;

  const handleProject = async () => {
    if (!projectAction || busy) return;
    setBusy(true);
    try {
      await send(projectAction, id, {}, Number(record.revision ?? 0));
      reread();
      toast({ body: t("Analytical projection refreshed.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card padding={4}>
      <VStack gap={3}>
        <HStack justify="between" vAlign="center">
          <VStack gap={0.5}>
            <Heading level={3}>{t("Governed analytical projection (K90)")}</Heading>
            <Text type="supporting" color="secondary">
              {t("Retain columnar analytical projections for sub-second OLAP queries over high-volume dataset versions.")}
            </Text>
          </VStack>
          <HStack gap={2} vAlign="center">
            <Token label={hasProjections ? t("Projected") : t("Row store")} color={hasProjections ? "green" : "gray"} size="sm" />
            {projectAction && (
              <Button label={t("Retain projection")} variant="primary" size="sm" isLoading={busy} onClick={() => void handleProject()} />
            )}
          </HStack>
        </HStack>
      </VStack>
    </Card>
  );
}

export default recordList({
  type: "build.dataset",
  project: true,
  title: "Datasets",
  about: "A dataset holds rows as they came from a source or a pipeline, one version per load.",
  panels: [
    { value: "rows", label: "Rows", render: ({ id }) => createElement(DatasetRows, { id }) },
    { value: "projection", label: "Analytical projection", render: ({ id, values, record }) => createElement(DatasetProjectionPanel, { id, values, record }) },
  ],
});
