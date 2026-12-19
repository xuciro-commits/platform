import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import {
  type Api,
  reasonOf,
  reread,
  retryQuarantinedTenantRecovery,
  send,
  useRead,
  verifyRecordLedgerChain,
} from "../host";
import { t } from "../i18n";
import { PageTitle, useGutter } from "./frame";

type WorkItemRow = { id: string; app?: string; kind?: string; state?: string; error?: string; target?: string };

export function RecoveryChainPage() {
  const gutter = useGutter();
  const toast = useToast();
  const [tab, setTab] = useState<"chain" | "recovery">("chain");
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  const health = useRead<Api.TenantHealth>("/v1/health");
  const workQueue = useRead<WorkItemRow[]>("/v1/work");
  const catalog = useRead<Api.Action[]>("/v1/actions");

  const [chainType, setChainType] = useState("");
  const [chainId, setChainId] = useState("");
  const [chainOutput, setChainOutput] = useState("");
  const [busy, setBusy] = useState(false);

  const retryWorkAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "platform.work.retry") : undefined;
  const workRows = workQueue.status === "ready" && Array.isArray(workQueue.data) ? workQueue.data : [];

  const handleVerifyChain = async () => {
    if (!chainType || !chainId.trim() || busy) return;
    setBusy(true);
    try {
      const res = await verifyRecordLedgerChain(chainType, chainId.trim());
      setChainOutput(JSON.stringify(res, null, 2));
    } catch (problem) {
      setChainOutput(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const handleTenantRecovery = async () => {
    setBusy(true);
    try {
      await retryQuarantinedTenantRecovery();
      reread();
      toast({ body: t("Recovery check completed.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };

  const handleRetryWork = async (id: string) => {
    if (!retryWorkAction || busy) return;
    setBusy(true);
    try {
      await send(retryWorkAction, id, {});
      reread();
      toast({ body: t("Queued work retried.") });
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
              title={t("Recovery & ledger chain")}
              actions={
                <Button label={t("Retry journal recovery")} variant="secondary" size="sm" isLoading={busy} onClick={() => void handleTenantRecovery()} />
              }
            >
              <Text type="body" color="secondary">
                {t("Verify cryptographic record decision chains (/v1/chain), retry failed background work and recover quarantined lanes.")}
              </Text>
            </PageTitle>
            <HStack gap={2} vAlign="center">
              <SegmentedControl size="sm" label={t("Section")} value={tab} onChange={(next) => setTab(next as "chain" | "recovery")}>
                <SegmentedControlItem value="chain" label={t("Ledger chain verifier")} />
                <SegmentedControlItem value="recovery" label={`${t("Work recovery queue")} (${workRows.length})`} />
              </SegmentedControl>
              <StackItem size="fill" />
              {health.status === "ready" && (
                <Token label={`${t("Workspace")}: ${t(health.data.status)}`} color={health.data.status === "ok" || health.data.status === "ready" ? "green" : "orange"} size="sm" />
              )}
            </HStack>
          </VStack>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {tab === "chain" ? (
            <Card padding={4}>
              <VStack gap={4}>
                <Heading level={3}>{t("Verify record causal decision & effect chain")}</Heading>
                <FormLayout>
                  <Selector
                    label={t("Object type")}
                    hasSearch
                    value={chainType}
                    onChange={setChainType}
                    options={entities.status === "ready" ? entities.data.map((e) => ({ value: e.type, label: `${e.title || e.type} · ${e.type}` })) : []}
                  />
                  <TextInput label={t("Record ID")} value={chainId} onChange={setChainId} placeholder={t("Enter record ID…")} />
                </FormLayout>
                <HStack justify="end">
                  <Button label={t("Verify chain")} variant="primary" isLoading={busy} isDisabled={!chainType || !chainId.trim()} onClick={() => void handleVerifyChain()} />
                </HStack>
                {chainOutput && <CodeBlock code={chainOutput} language="json" title={t("Causal ledger chain")} hasCopyButton />}
              </VStack>
            </Card>
          ) : (
            <VStack gap={4}>
              {workQueue.status === "error" && <Banner status="error" title={t("This list could not be loaded")} description={workQueue.reason} />}
              {workRows.length === 0 ? (
                <EmptyState
                  headingLevel={2}
                  title={t("No stalled background work")}
                  description={t("All durable background jobs and lane workers are healthy.")}
                />
              ) : (
                <Card padding={0}>
                  <List hasDividers aria-label={t("Work recovery queue")}>
                    {workRows.map((item) => (
                      <ListItem
                        key={item.id}
                        label={item.target || item.id}
                        description={[item.app, item.kind, item.error].filter(Boolean).join(" · ")}
                        endContent={
                          <HStack gap={2} vAlign="center">
                            {item.state && <Token label={t(item.state)} color={item.state === "failed" ? "red" : "blue"} size="sm" />}
                            {retryWorkAction && (
                              <Button label={t("Retry")} variant="secondary" size="sm" isLoading={busy} onClick={() => void handleRetryWork(item.id)} />
                            )}
                          </HStack>
                        }
                      />
                    ))}
                  </List>
                </Card>
              )}
            </VStack>
          )}
        </LayoutContent>
      }
    />
  );
}
