import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { useState } from "react";
import { evaluateObservation, ingestObservationSamples, readObservation, reasonOf } from "../host";
import { t } from "../i18n";

export function ObservationTelemetryPanel({ id, values }: { id: string; values: Record<string, unknown> }) {
  const toast = useToast();
  const [recordId, setRecordId] = useState("");
  const [deviceId, setDeviceId] = useState("");
  const [sampleVal, setSampleVal] = useState("");
  const [output, setOutput] = useState("");
  const [busy, setBusy] = useState(false);

  const name = String(values.name || id);
  const app = String(values.namespace || "build");

  const handleRead = async () => {
    setBusy(true);
    try {
      const now = new Date();
      const since = new Date(now.getTime() - 3600 * 1000).toISOString();
      const res = await readObservation(app, name, {
        record: recordId.trim(),
        since,
        until: now.toISOString(),
        mode: "summary",
      });
      setOutput(JSON.stringify(res, null, 2));
    } catch (problem) {
      setOutput(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const handleSample = async () => {
    if (!sampleVal.trim()) return;
    setBusy(true);
    try {
      const num = Number(sampleVal);
      const res = await ingestObservationSamples(app, name, {
        samples: [{
          device: deviceId.trim() || recordId.trim() || name,
          value: Number.isFinite(num) ? num : sampleVal.trim(),
          at: new Date().toISOString(),
        }],
      });
      setOutput(JSON.stringify(res, null, 2));
      setSampleVal("");
      toast({ body: t("Telemetry sample written to memory ring.") });
    } catch (problem) {
      setOutput(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const handleEvaluate = async () => {
    setBusy(true);
    try {
      const res = await evaluateObservation(app, name, {
        record: recordId.trim(),
        until: new Date().toISOString(),
        key: `eval-${Date.now()}`,
      });
      setOutput(JSON.stringify(res, null, 2));
    } catch (problem) {
      setOutput(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <VStack gap={4}>
      <Banner
        status="info"
        title={t("Out-of-lane high-frequency telemetry ring")}
        description={t("Read real-time window summaries, inject test samples into the zero-journal memory ring or dry-run decision rules.")}
      />
      <Card padding={4}>
        <VStack gap={4}>
          <Heading level={3}>{t("Live telemetry & decision probe")}</Heading>
          <FormLayout>
            <TextInput label={t("Bound business record ID")} value={recordId} onChange={setRecordId} placeholder={t("Record ID")} />
            <TextInput label={t("Source device ID")} value={deviceId} onChange={setDeviceId} placeholder={t("Device ID")} />
            <TextInput label={t("Test sample value")} value={sampleVal} onChange={setSampleVal} placeholder={t("75.2")} />
          </FormLayout>
          <HStack gap={2} justify="end">
            <Button label={t("Inject sample")} variant="secondary" isLoading={busy} isDisabled={!sampleVal.trim()} onClick={() => void handleSample()} />
            <Button label={t("Evaluate decision rule")} variant="secondary" isLoading={busy} onClick={() => void handleEvaluate()} />
            <Button label={t("Read window summary")} variant="primary" isLoading={busy} onClick={() => void handleRead()} />
          </HStack>
          {output && (
            <VStack gap={2}>
              <Text type="supporting" color="secondary">{t("Telemetry probe response")}</Text>
              <CodeBlock code={output} language="json" hasCopyButton />
            </VStack>
          )}
        </VStack>
      </Card>
    </VStack>
  );
}
