import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useState } from "react";
import { type Api, type PersonalReadEntry, type PersonalReadPageView, reasonOf, request, useRead } from "../host";
import { t } from "../i18n";
import { useGutter } from "./frame";
import { listPage } from "./ListEntry";

const auditRead = "/v1/audit?limit=100";

const DecisionAuditList = listPage<Api.AuditPage, Api.AuditEntry>({
  title: "Audit",
  about: "The audit trail records who did what, in which app, to which target, and when.",
  read: auditRead,
  rows: (answer) => answer.entries,
  more: (answer) => (answer.hasMore && answer.nextCursor ? `${auditRead}&cursor=${encodeURIComponent(answer.nextCursor)}` : undefined),
  id: (entry) => entry.id ?? `${entry.at} ${entry.member} ${entry.action}`,
  columns: [
    { key: "action", header: "Action", kind: "code", text: (entry) => entry.action },
    { key: "member", header: "Member", width: 160, kind: "member", text: (entry) => entry.member },
    { key: "app", header: "App", width: 120, text: (entry) => t(entry.app) },
    { key: "target", header: "Target", kind: "code", text: (entry) => entry.target ?? "" },
    { key: "at", header: "When", width: 140, kind: "time", text: (entry) => entry.at },
  ],
  groups: [
    { key: "app", label: "App", of: (entry) => t(entry.app) },
    { key: "action", label: "Action", of: (entry) => entry.action },
    { key: "member", label: "Member", of: (entry) => entry.member },
  ],
});

const personalRead = "/v1/personal-reads?limit=100";

const PersonalDataReadsList = listPage<PersonalReadPageView, PersonalReadEntry>({
  title: "Personal data reads",
  about: "Immutable compliance log recording every read of sensitive personal data fields across members and applications.",
  read: personalRead,
  rows: (answer) => answer.entries ?? [],
  more: (answer) => (answer.hasMore && answer.nextCursor ? `${personalRead}&cursor=${encodeURIComponent(answer.nextCursor)}` : undefined),
  id: (entry) => entry.id ?? `${entry.at}-${entry.member}-${entry.target ?? ""}`,
  columns: [
    { key: "member", header: "Reader", width: 160, kind: "member", text: (entry) => entry.member },
    { key: "type", header: "Record type", width: 160, kind: "code", text: (entry) => entry.type ?? "" },
    { key: "target", header: "Record ID", kind: "code", text: (entry) => entry.target ?? "" },
    { key: "fields", header: "Accessed fields", text: (entry) => (entry.fields ?? []).join(", ") },
    { key: "at", header: "When", width: 150, kind: "time", text: (entry) => entry.at },
  ],
});

function BusinessRefusalInspector() {
  const gutter = useGutter();
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const [recordType, setRecordType] = useState("");
  const [recordId, setRecordId] = useState("");
  const [output, setOutput] = useState("");
  const [busy, setBusy] = useState(false);

  const handleInspect = async () => {
    if (!recordType || !recordId.trim()) return;
    setBusy(true);
    try {
      const res = await request<Record<string, unknown>>(
        `/v1/business-refusals?type=${encodeURIComponent(recordType)}&id=${encodeURIComponent(recordId.trim())}`,
      );
      setOutput(JSON.stringify(res, null, 2));
    } catch (problem) {
      setOutput(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <VStack padding={gutter} gap={4}>
      <Card padding={4}>
        <VStack gap={4}>
          <VStack gap={0.5}>
            <Heading level={3}>{t("Durable business refusal & correction evidence")}</Heading>
            <Text type="supporting" color="secondary">
              {t("Inspect rejected submissions and correction lineage retained against any original business record.")}
            </Text>
          </VStack>
          <FormLayout>
            <Selector
              label={t("Record type")}
              hasSearch
              value={recordType}
              onChange={setRecordType}
              options={entities.status === "ready" ? entities.data.map((e) => ({ value: e.type, label: `${e.title || e.type} · ${e.type}` })) : []}
            />
            <TextInput label={t("Record ID")} value={recordId} onChange={setRecordId} placeholder={t("Enter record ID…")} />
          </FormLayout>
          <HStack justify="end">
            <Button label={t("Inspect refusals")} variant="primary" isLoading={busy} isDisabled={!recordType || !recordId.trim()} onClick={() => void handleInspect()} />
          </HStack>
          {output && <CodeBlock code={output} language="json" hasCopyButton />}
        </VStack>
      </Card>
    </VStack>
  );
}

export function ComplianceAuditPage() {
  const [tab, setTab] = useState<"audit" | "privacy" | "refusals">("audit");
  const gutter = useGutter();
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("Audit category")} value={tab} onChange={(next) => setTab(next as "audit" | "privacy" | "refusals")}>
          <SegmentedControlItem value="audit" label={t("Security & action audit")} />
          <SegmentedControlItem value="privacy" label={t("Personal data reads")} />
          <SegmentedControlItem value="refusals" label={t("Business refusals")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "audit" ? <DecisionAuditList /> : tab === "privacy" ? <PersonalDataReadsList /> : <BusinessRefusalInspector />}
      </StackItem>
    </VStack>
  );
}
