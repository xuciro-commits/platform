import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Table } from "@astryxdesign/core/Table";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useMemo, useState } from "react";
import { type Api, reasonOf, request, reread, useRead } from "../host";
import { formatTenantNumber } from "../semantic";
import { t } from "../i18n";
import type { Values } from "./describe";

type Row = Record<string, unknown>;
type TableRow = { id: number; row: Row };
const shownRows = 100;

function cell(value: unknown): string {
  if (value == null) return "";
  if (Array.isArray(value)) return value.map(cell).join(", ");
  if (typeof value === "object") return "…";
  return String(value);
}

export function DataRows({ label, rows, total }: { label: string; rows: Row[]; total?: number }) {
  const columns = useMemo(() => {
    const keys: string[] = [];
    for (const row of rows.slice(0, shownRows)) for (const key of Object.keys(row)) if (!keys.includes(key)) keys.push(key);
    return keys.map((key) => ({ key, header: key, renderCell: ({ row }: TableRow) => <Text type="body">{cell(row[key])}</Text> }));
  }, [rows]);
  const data = useMemo(() => rows.slice(0, shownRows).map((row, id) => ({ id, row })), [rows]);
  const count = total ?? rows.length;
  if (!rows.length) return <EmptyState headingLevel={3} title={t("No rows")} description={t("Nothing has been read into this yet.")} />;
  return (
    <VStack gap={2}>
      <Table aria-label={label} data={data} columns={columns} idKey="id" density="compact" dividers="rows" />
      <Text type="supporting" color="secondary">
        {(count > data.length ? t("Showing {shown} of {total} rows") : t("{total} rows"))
          .replace("{shown}", formatTenantNumber(data.length)).replace("{total}", formatTenantNumber(count))}
      </Text>
    </VStack>
  );
}

type Version = { id: string; version: number; rows: number; at: string; type: string; data?: Row[] };

export function DatasetRows({ id }: { id: string }) {
  const query = new URLSearchParams({ limit: "20", sort: "-version", domain: JSON.stringify([["dataset", "=", id]]) });
  const versions = useRead<Api.RecordPage>(`/v1/records/build.datasetversion?${query}`);
  const [chosen, setChosen] = useState("");
  const list = versions.status === "ready" ? versions.data.records as Version[] : [];
  const current = list.find((version) => version.id === chosen) ?? list[0];
  if (versions.status === "loading") return <Skeleton height={120} />;
  if (versions.status !== "ready") return <Banner status="error" title={t("The versions could not be read")} description={versions.reason} endContent={<Button label={t("Retry")} variant="ghost" size="sm" onClick={reread} />} />;
  if (!current) return <EmptyState headingLevel={3} title={t("No versions yet")} description={t("A load from a source or a pipeline run makes the first version.")} />;
  return (
    <VStack gap={4}>
      <HStack gap={3} vAlign="end">
        <Selector
          label={t("Version")}
          value={current.id}
          onChange={(next) => setChosen(next ?? "")}
          options={list.map((version) => ({
            value: version.id,
            label: t("Version {n}").replace("{n}", String(version.version)),
            description: t("{total} rows").replace("{total}", formatTenantNumber(version.rows)),
          }))}
        />
      </HStack>
      <DataRows label={t("Rows of version {n}").replace("{n}", String(current.version))} rows={Array.isArray(current.data) ? current.data : []} total={current.rows} />
    </VStack>
  );
}

export function SourcePreview({ id }: { id: string }) {
  const sample = useRead<Api.SourcePreview>(`/v1/sources/${encodeURIComponent(id)}/preview`);
  if (sample.status === "loading") return <Skeleton height={120} />;
  if (sample.status !== "ready") return <Banner status="error" title={t("The preview did not run")} description={t(sample.reason)} endContent={<Button label={t("Retry")} variant="ghost" size="sm" onClick={reread} />} />;
  if (!sample.data.rows.length) return <EmptyState headingLevel={3} title={t("No rows")} description={t("Check the source configuration or refresh to sample rows again.")} actions={<Button label={t("Refresh")} variant="secondary" size="sm" onClick={reread} />} />;
  return <DataRows label={t("Preview rows")} rows={sample.data.rows} />;
}

export function PipelinePreview({ record }: { record: Values }) {
  const [answer, setAnswer] = useState<Api.PipelinePreview>();
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    setFailure("");
    try {
      setAnswer(await request<Api.PipelinePreview>("/v1/pipelines/preview", { body: { pipeline: record } }));
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };
  return (
    <VStack gap={4}>
      <HStack gap={3} vAlign="center">
        <Button label={t("Preview")} variant="primary" isLoading={busy} onClick={() => void run()} />
        <Text type="supporting" color="secondary">{t("Runs the steps on a sample of the input without saving anything.")}</Text>
      </HStack>
      {failure && <Banner status="error" title={t("The preview did not run")} description={failure} endContent={<Button label={t("Retry")} variant="ghost" size="sm" isDisabled={busy} onClick={() => void run()} />} />}
      {!answer && !failure && !busy && (
        <EmptyState isCompact headingLevel={3} title={t("Ready to preview")} description={t("Run a preview to inspect a sample of transformed rows before saving.")} />
      )}
      {answer && (
        <VStack gap={3}>
          <Heading level={3}>
            {t("Input version {n}, {sampled} of {total} rows sampled")
              .replace("{n}", String(answer.inputVersion)).replace("{sampled}", formatTenantNumber(answer.sampledRows)).replace("{total}", formatTenantNumber(answer.inputRows))}
          </Heading>
          {answer.quarantine.length > 0 && (
            <Banner status="warning" title={t("{n} rows failed an expectation").replace("{n}", formatTenantNumber(answer.quarantine.length))} />
          )}
          <DataRows label={t("Preview rows")} rows={answer.rows} />
        </VStack>
      )}
    </VStack>
  );
}
