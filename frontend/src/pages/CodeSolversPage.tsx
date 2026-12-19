import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import {
  type Api,
  compileBranchResource,
  generateComputeCodeSdk,
  reasonOf,
  reread,
  send,
  useRead,
} from "../host";
import { t } from "../i18n";
import { recordList } from "./RecordList";
import { readActiveStudioBranch } from "./StudioBranchBar";

type ValuesMap = Record<string, unknown>;
function CodeSolverPanel({ id, values, record }: { id: string; values: ValuesMap; record: ValuesMap }) {
  const toast = useToast();
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const [source, setSource] = useState(() => String(values.source ?? ""));
  const [sdkCode, setSdkCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const editAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "build.code.edit" || a.schema === "build.code.save") : undefined;
  const compileAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "build.code.compile") : undefined;

  const handleGenerateSdk = async () => {
    setBusy(true);
    setFailure("");
    try {
      const res = await generateComputeCodeSdk({
        input: values.input ?? { type: "object", properties: {} },
        output: values.output ?? { type: "object", properties: {} },
        abi: String(values.abi || "wasi_snapshot_preview1"),
      });
      setSdkCode(res.source);
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const handleSaveSource = async () => {
    if (!editAction || busy) return;
    setBusy(true);
    setFailure("");
    try {
      await send(editAction, id, { source }, Number(record.revision ?? 0));
      reread();
      toast({ body: t("Solver source saved.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const handleCompile = async () => {
    if (busy) return;
    setBusy(true);
    setFailure("");
    try {
      const branch = readActiveStudioBranch();
      if (branch) {
        await compileBranchResource(branch, "build.code", id);
      } else if (compileAction) {
        await send(compileAction, id, {}, Number(record.revision ?? 0));
      }
      reread();
      toast({ body: t("WASM solver compiled and content-addressed.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <VStack gap={4}>
      {failure && <Banner status="error" title={t("Compilation or SDK error")} description={failure} />}
      <Card padding={4}>
        <VStack gap={4}>
          <HStack justify="between" vAlign="center" wrap="wrap">
            <VStack gap={0.5}>
              <HStack gap={2} vAlign="center">
                <Heading level={3}>{t("Sandboxed Go / TinyGo WASM solver")}</Heading>
                <Token label={String(values.language || "go")} color="blue" size="sm" />
                {Boolean(values.builtABI) && <Token label={t("Compiled WASM")} color="green" size="sm" />}
              </HStack>
              <Text type="supporting" color="secondary">
                {t("Deterministic compute functions execute in isolated WebAssembly memory with bounded CPU/memory limits.")}
              </Text>
            </VStack>
            <HStack gap={2}>
              <Button label={t("Generate Go SDK")} variant="secondary" size="sm" isLoading={busy} onClick={() => void handleGenerateSdk()} />
              {editAction && (
                <Button label={t("Save source")} variant="secondary" size="sm" isLoading={busy} onClick={() => void handleSaveSource()} />
              )}
              <Button label={t("Compile WASM")} variant="primary" size="sm" isLoading={busy} onClick={() => void handleCompile()} />
            </HStack>
          </HStack>

          <TextArea
            label={t("Go solver source code")}
            rows={14}
            value={source}
            onChange={setSource}
          />

          {sdkCode && (
            <CodeBlock code={sdkCode} language="go" title={t("Generated input/output ABI wrapper")} hasLineNumbers hasCopyButton />
          )}
        </VStack>
      </Card>
    </VStack>
  );
}

export const CodeSolversPage = recordList({
  type: "build.code",
  project: true,
  title: "Code functions & solvers",
  about: "Deterministic Go/WebAssembly compute functions and mathematical solvers invoked by actions, pipelines and automations.",
  panels: [
    {
      value: "workbench",
      label: "WASM workbench",
      render: ({ id, values, record }) => <CodeSolverPanel id={id} values={values} record={record} />,
    },
  ],
});
