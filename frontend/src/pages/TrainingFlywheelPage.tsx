import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import { type AiTrainingOverview, type Api, exportTrainingDataset, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { ActionDialog } from "./ActionDialog";
import { PageTitle, useGutter } from "./frame";

export function TrainingFlywheelPage() {
  const gutter = useGutter();
  const toast = useToast();
  const [tab, setTab] = useState<"candidates" | "policies" | "export">("candidates");
  const training = useRead<AiTrainingOverview>("/v1/ai-training");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const [settingPolicy, setSettingPolicy] = useState(false);
  const [exportOutput, setExportOutput] = useState("");
  const [busy, setBusy] = useState(false);

  const findAction = (schema: string) =>
    catalog.status === "ready" ? catalog.data.find((a) => a.schema === schema) : undefined;

  const setPolicyAction = findAction("ai.training-policy.set");
  const reviewCandidateAction = findAction("ai.training-candidate.review");
  const revokeCandidateAction = findAction("ai.training-candidate.revoke");

  const policies = training.status === "ready" ? (training.data.policies ?? []) : [];
  const candidates = training.status === "ready" ? (training.data.candidates ?? []) : [];

  const handleExport = async (format: "sft" | "dpo") => {
    setBusy(true);
    try {
      const data = await exportTrainingDataset(format);
      setExportOutput(JSON.stringify(data, null, 2));
      setTab("export");
      toast({ body: t("Training dataset exported.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };

  const handleCandidateOp = async (act: Api.Action | undefined, id: string, payload: Record<string, unknown>) => {
    if (!act || busy) return;
    setBusy(true);
    try {
      await send(act, id, payload);
      reread();
      toast({ body: t("Training candidate updated.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <VStack gap={3}>
            <PageTitle
              title={t("Training flywheel")}
              actions={
                <HStack gap={2} vAlign="center">
                  {setPolicyAction && (
                    <Button label={t("Set training policy")} variant="secondary" size="sm" onClick={() => setSettingPolicy(true)} />
                  )}
                  <Button label={t("Export SFT")} variant="secondary" size="sm" isLoading={busy} onClick={() => void handleExport("sft")} />
                  <Button label={t("Export DPO")} variant="primary" size="sm" isLoading={busy} onClick={() => void handleExport("dpo")} />
                </HStack>
              }
            >
              <Text type="body" color="secondary">
                {t("Turn human-reviewed AI function amendments and approvals into governed SFT / DPO fine-tuning datasets.")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center">
              <SegmentedControl size="sm" label={t("Section")} value={tab} onChange={(next) => setTab(next as "candidates" | "policies" | "export")}>
                <SegmentedControlItem value="candidates" label={`${t("Training candidates")} (${candidates.length})`} />
                <SegmentedControlItem value="policies" label={`${t("Data policies")} (${policies.length})`} />
                <SegmentedControlItem value="export" label={t("Export preview")} />
              </SegmentedControl>
              <StackItem size="fill" />
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {training.status === "loading" && <Skeleton height={160} />}
          {training.status === "error" && (
            <Banner status="error" title={t("This list could not be loaded")} description={training.reason} />
          )}

          {tab === "candidates" && training.status === "ready" && (
            candidates.length === 0 ? (
              <EmptyState
                headingLevel={2}
                title={t("No training candidates queued")}
                description={t("Enable a training policy on an AI function or object type so human-reviewed outputs populate the fine-tuning flywheel.")}
              />
            ) : (
              <Card padding={0}>
                <List hasDividers aria-label={t("Training candidates")}>
                  {candidates.map((cand, idx) => {
                    const id = String(cand.id ?? idx);
                    const state = String(cand.state ?? "pending");
                    return (
                      <ListItem
                        key={id}
                        label={String(cand.function ?? cand.source ?? id)}
                        description={String(cand.summary ?? id)}
                        endContent={
                          <HStack gap={2} vAlign="center">
                            <Token label={t(state)} color={state === "approved" ? "green" : "blue"} size="sm" />
                            {reviewCandidateAction && state !== "approved" && (
                              <Button
                                label={t("Approve")}
                                variant="secondary"
                                size="sm"
                                isLoading={busy}
                                onClick={() => void handleCandidateOp(reviewCandidateAction, id, { decision: "approved" })}
                              />
                            )}
                            {revokeCandidateAction && (
                              <Button
                                label={t("Revoke")}
                                variant="ghost"
                                size="sm"
                                isLoading={busy}
                                onClick={() => void handleCandidateOp(revokeCandidateAction, id, {})}
                              />
                            )}
                          </HStack>
                        }
                      />
                    );
                  })}
                </List>
              </Card>
            )
          )}

          {tab === "policies" && training.status === "ready" && (
            policies.length === 0 ? (
              <EmptyState
                headingLevel={2}
                title={t("No training data policies configured")}
                description={t("Declare which fields and functions are authorized for SFT and DPO dataset capture.")}
                actions={setPolicyAction ? <Button label={t("Set training policy")} variant="primary" onClick={() => setSettingPolicy(true)} /> : undefined}
              />
            ) : (
              <Card padding={0}>
                <List hasDividers aria-label={t("Data policies")}>
                  {policies.map((pol, idx) => (
                    <ListItem
                      key={String(pol.id ?? idx)}
                      label={String(pol.target ?? pol.object ?? pol.id ?? idx)}
                      description={JSON.stringify(pol)}
                      endContent={<Token label={t("Active")} color="green" size="sm" />}
                    />
                  ))}
                </List>
              </Card>
            )
          )}

          {tab === "export" && (
            exportOutput ? (
              <CodeBlock code={exportOutput} language="json" title={t("Qualified SFT / DPO dataset")} hasCopyButton />
            ) : (
              <EmptyState
                headingLevel={2}
                title={t("Choose an export format")}
                description={t("Click Export SFT or Export DPO in the header to generate a fixed dataset snapshot.")}
              />
            )
          )}

          {settingPolicy && setPolicyAction && (
            <ActionDialog
              action={setPolicyAction}
              heading={t("Set training policy")}
              confirm={t("Set training policy")}
              id={`policy-${crypto.randomUUID().slice(0, 6)}`}
              onClose={() => setSettingPolicy(false)}
              onDone={() => {
                setSettingPolicy(false);
                reread();
              }}
            />
          )}
        </LayoutContent>
      }
    />
  );
}
