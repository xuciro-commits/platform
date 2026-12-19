import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { useToast } from "@astryxdesign/core/Toast";
import { useState } from "react";
import { type Api, reasonOf, reread, triggerReleaseEvaluation, useRead } from "../host";
import { t } from "../i18n";
import { usePath } from "../router";
import { useGutter } from "./frame";
import { recordList } from "./RecordList";

const EvaluationsRecordList = recordList({
  type: "agent.evaluation",
  title: "Evaluations",
  about: "An evaluation runs an agent or function test plan over declared cases against a saved release candidate and keeps the report.",
});

type NamedRow = { id: string; name?: string; title?: string };

export function EvaluationsAndRunnerPage() {
  const gutter = useGutter();
  const toast = useToast();
  const detail = Boolean(usePath().split("/")[3]);
  const [open, setOpen] = useState(false);
  const candidates = useRead<Api.ReleasePage>(open ? "/v1/releases/candidates" : null);
  const plans = useRead<Api.RecordPage>(open ? "/v1/records/build.testplan?limit=100" : null);
  const agents = useRead<Api.RecordPage>(open ? "/v1/records/agent.delegation?limit=100" : null);

  const [candidateId, setCandidateId] = useState("");
  const [mode, setMode] = useState<"plan" | "agent">("plan");
  const [planId, setPlanId] = useState("");
  const [agentName, setAgentName] = useState("");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  if (detail) return <EvaluationsRecordList />;

  const candidateRows = candidates.status === "ready" ? (candidates.data.candidates ?? []) : [];
  const planRows = plans.status === "ready" ? (plans.data.records as NamedRow[]) : [];
  const agentRows = agents.status === "ready" ? (agents.data.records as NamedRow[]) : [];

  const handleRun = async () => {
    const targetCandidate = candidateId || candidateRows[0]?.id || "";
    const targetPlan = mode === "plan" ? (planId || planRows[0]?.id || "") : "";
    const targetAgent = mode === "agent" ? (agentName || agentRows[0]?.name || agentRows[0]?.id || "") : "";
    if (!targetCandidate || (!targetPlan && !targetAgent) || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const started = await triggerReleaseEvaluation({
        candidateId: targetCandidate,
        planId: targetPlan || undefined,
        agent: targetAgent || undefined,
        key: `eval-${Date.now()}`,
      });
      reread();
      setOpen(false);
      toast({ body: `${t("Release evaluation started")}: ${started.id}` });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <StackItem size="fill" />
        <Button label={t("Run candidate evaluation")} variant="secondary" size="sm" onClick={() => setOpen(true)} />
      </HStack>
      <StackItem size="fill">
        <EvaluationsRecordList />
      </StackItem>

      {open && (
        <Dialog isOpen onOpenChange={(next) => !next && !busy && setOpen(false)} width={560} purpose="form">
          <Layout
            padding={4}
            header={<DialogHeader title={t("Run candidate evaluation")} onOpenChange={(next) => !next && !busy && setOpen(false)} />}
            content={
              <LayoutContent>
                <VStack gap={3}>
                  {failure && <Banner status="error" title={t("Not done")} description={failure} />}
                  <FormLayout>
                    <Selector
                      label={t("Saved release candidate")}
                      value={candidateId || candidateRows[0]?.id || ""}
                      onChange={setCandidateId}
                      options={candidateRows.map((c) => ({
                        value: c.id,
                        label: `${c.title || c.id.slice(0, 12)} (${c.id.slice(0, 12)})`,
                      }))}
                    />
                    <Selector
                      label={t("Evaluator kind")}
                      value={mode}
                      onChange={(next) => setMode(next as "plan" | "agent")}
                      options={[
                        { value: "plan", label: t("Test plan") },
                        { value: "agent", label: t("Agent delegation") },
                      ]}
                    />
                    {mode === "plan" ? (
                      <Selector
                        label={t("Test plan")}
                        value={planId || planRows[0]?.id || ""}
                        onChange={setPlanId}
                        options={planRows.map((p) => ({ value: p.id, label: p.title || p.name || p.id }))}
                      />
                    ) : (
                      <Selector
                        label={t("Agent delegation")}
                        value={agentName || agentRows[0]?.name || agentRows[0]?.id || ""}
                        onChange={setAgentName}
                        options={agentRows.map((a) => ({ value: a.name || a.id, label: a.title || a.name || a.id }))}
                      />
                    )}
                  </FormLayout>
                </VStack>
              </LayoutContent>
            }
            footer={
              <LayoutFooter>
                <HStack gap={2} justify="end">
                  <Button label={t("Cancel")} variant="secondary" onClick={() => setOpen(false)} />
                  <Button
                    label={t("Start evaluation")}
                    variant="primary"
                    isLoading={busy}
                    isDisabled={candidateRows.length === 0 || (mode === "plan" ? planRows.length === 0 : agentRows.length === 0)}
                    onClick={() => void handleRun()}
                  />
                </HStack>
              </LayoutFooter>
            }
          />
        </Dialog>
      )}
    </VStack>
  );
}
