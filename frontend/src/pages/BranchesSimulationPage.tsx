import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutHeader, LayoutPanel, StackItem, VStack } from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import {
  type Api,
  closeStudioBranch,
  createStudioBranch,
  mergeStudioBranch,
  proposeStudioBranch,
  reasonOf,
  rebaseStudioBranch,
  recheckStudioBranch,
  request,
  reread,
  reviewStudioBranch,
  useRead,
  withdrawStudioBranch,
} from "../host";
import { dateText, t } from "../i18n";
import { PageTitle, useGutter } from "./frame";

export function BranchesSimulationPage() {
  const gutter = useGutter();
  const toast = useToast();
  const branches = useRead<Api.BranchDetail[]>("/v1/branches");
  const [selectedId, setSelectedId] = useState("");
  const [newSlug, setNewSlug] = useState("");
  const [busy, setBusy] = useState(false);
  const [diffOutput, setDiffOutput] = useState("");

  const rows = branches.status === "ready" ? branches.data : [];
  const active = rows.find((b) => b.id === selectedId) ?? rows[0];

  type BranchActionResult = Promise<unknown>;
  async function runBranchOp(fn: { (): BranchActionResult }, okMsg: string) {
    if (busy) return;
    setBusy(true);
    try {
      const ans = await fn();
      reread();
      if (ans && typeof ans === "object") setDiffOutput(JSON.stringify(ans, null, 2));
      toast({ body: okMsg });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };

  const inspectDiff = async (id: string) => {
    setBusy(true);
    try {
      const diff = await request<Record<string, unknown>>(`/v1/branches/${encodeURIComponent(id)}/diff`);
      setDiffOutput(JSON.stringify(diff, null, 2));
    } catch (problem) {
      setDiffOutput(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <PageTitle
            title={t("Branches & simulation")}
            actions={
              <HStack gap={2} vAlign="center">
                <TextInput label={t("New branch")} isLabelHidden value={newSlug} onChange={setNewSlug} placeholder={t("feat-branch-name")} />
                <Button
                  label={t("Create branch")}
                  variant="primary"
                  size="sm"
                  isLoading={busy}
                  isDisabled={!newSlug.trim()}
                  onClick={() =>
                    void runBranchOp(async () => {
                      const created = await createStudioBranch({ name: newSlug.trim(), title: newSlug.trim() });
                      setNewSlug("");
                      setSelectedId(created.id);
                      return created;
                    }, t("Branch created."))
                  }
                />
              </HStack>
            }
          >
            <Text type="body" color="secondary">
              {t("Author isolated schema overlays, inspect 3-way diffs against main, run staged compiler checks, review proposals and merge atomically.")}
            </Text>
          </PageTitle>
        </LayoutHeader>
      }
      start={
        rows.length > 0 ? (
          <LayoutPanel width={300} hasDivider padding={3}>
            <List density="compact" aria-label={t("Branches")}>
              {rows.map((b) => (
                <ListItem
                  key={b.id}
                  label={b.title || b.name}
                  description={`${t(b.state)} · ${b.changes} ${t("Changes")}`}
                  isSelected={active?.id === b.id}
                  onClick={() => {
                    setSelectedId(b.id);
                    setDiffOutput("");
                  }}
                />
              ))}
            </List>
          </LayoutPanel>
        ) : undefined
      }
      content={
        <LayoutContent padding={gutter} role="main">
          {branches.status === "loading" && <Skeleton height={160} />}
          {branches.status === "error" && (
            <Banner status="error" title={t("This list could not be loaded")} description={branches.reason} />
          )}
          {branches.status === "ready" && rows.length === 0 && (
            <EmptyState
              headingLevel={2}
              title={t("No active branches")}
              description={t("Open a metadata branch to stage ontology, workflow or solver edits safely without touching live business traffic.")}
            />
          )}
          {active && (
            <VStack gap={4}>
              <Card padding={4}>
                <VStack gap={4}>
                  <HStack justify="between" vAlign="center" wrap="wrap">
                    <HStack gap={2} vAlign="center">
                      <Heading level={3}>{active.title || active.name}</Heading>
                      <Token
                        label={t(active.state)}
                        color={active.state === "merged" ? "green" : active.state === "proposed" ? "orange" : active.state === "open" ? "blue" : "gray"}
                        size="sm"
                      />
                    </HStack>
                    <HStack gap={2} wrap="wrap">
                      <Button label={t("3-way diff")} variant="secondary" size="sm" isLoading={busy} onClick={() => void inspectDiff(active.id)} />
                      <Button
                        label={t("Staged check")}
                        variant="secondary"
                        size="sm"
                        isLoading={busy}
                        onClick={() => void runBranchOp(() => recheckStudioBranch(active.id), t("Staged check recorded."))}
                      />
                      {active.state === "open" && (
                        <>
                          <Button
                            label={t("Rebase")}
                            variant="secondary"
                            size="sm"
                            isLoading={busy}
                            onClick={() => void runBranchOp(() => rebaseStudioBranch(active.id), t("Branch rebased onto main."))}
                          />
                          <Button
                            label={t("Propose merge")}
                            variant="primary"
                            size="sm"
                            isLoading={busy}
                            onClick={() => void runBranchOp(() => proposeStudioBranch(active.id, { title: active.title || active.name }), t("Merge proposal opened."))}
                          />
                        </>
                      )}
                      {active.state === "proposed" && (
                        <>
                          <Button
                            label={t("Approve")}
                            variant="secondary"
                            size="sm"
                            isLoading={busy}
                            onClick={() => void runBranchOp(() => reviewStudioBranch(active.id, { decision: "approved" }), t("Proposal approved."))}
                          />
                          <Button
                            label={t("Withdraw")}
                            variant="ghost"
                            size="sm"
                            isLoading={busy}
                            onClick={() => void runBranchOp(() => withdrawStudioBranch(active.id), t("Proposal returned to editing."))}
                          />
                          <Button
                            label={t("Merge to main")}
                            variant="primary"
                            size="sm"
                            isLoading={busy}
                            onClick={() => void runBranchOp(() => mergeStudioBranch(active.id), t("Branch merged and release candidate sealed."))}
                          />
                        </>
                      )}
                      {(active.state === "open" || active.state === "proposed") && (
                        <Button
                          label={t("Close branch")}
                          variant="ghost"
                          size="sm"
                          isLoading={busy}
                          onClick={() => void runBranchOp(() => closeStudioBranch(active.id), t("Branch closed."))}
                        />
                      )}
                    </HStack>
                  </HStack>

                  <MetadataList columns="single" label={{ position: "start", width: 160 }}>
                    <MetadataListItem label={t("Changes")}>
                      <Text type="body">{String(active.changes)}</Text>
                    </MetadataListItem>
                    <MetadataListItem label={t("Updated")}>
                      <Text type="body">{active.changed?.at ? dateText(active.changed.at) : ""}</Text>
                    </MetadataListItem>
                    <MetadataListItem label={t("Changed resources")}>
                      <Text type="code">
                        {active.resources.map((r) => `${r.type}/${r.id}`).join(", ") || t("None")}
                      </Text>
                    </MetadataListItem>
                  </MetadataList>
                </VStack>
              </Card>

              {diffOutput && (
                <StackItem size="fill">
                  <CodeBlock code={diffOutput} language="json" title={t("Branch diff & check diagnostics")} hasCopyButton />
                </StackItem>
              )}
            </VStack>
          )}
        </LayoutContent>
      }
    />
  );
}
