import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Drawer, DrawerHeader } from "@astryxdesign/core/Drawer";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { colorVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import {
  type Api,
  createStudioBranch,
  reasonOf,
  reread,
  sendStudioBuilderChat,
  simulateSandboxAction,
  useRead,
} from "../host";
import { t } from "../i18n";
import { navigate } from "../router";

const styles = stylex.create({
  bar: {
    backgroundColor: colorVars["--color-background-muted"],
    borderBlockEndWidth: 1,
    borderBlockEndStyle: "solid",
    borderBlockEndColor: colorVars["--color-border"],
    paddingInline: spacingVars["--spacing-4"],
    paddingBlock: spacingVars["--spacing-1-5"],
  },
});

const ACTIVE_BRANCH_KEY = "platform:studio-branch";

export function readActiveStudioBranch(): string {
  try {
    return sessionStorage.getItem(ACTIVE_BRANCH_KEY) ?? "";
  } catch {
    return "";
  }
}

export function StudioBranchBar() {
  const toast = useToast();
  const branches = useRead<Api.BranchDetail[]>("/v1/branches");
  const activeRelease = useRead<{ id?: string }>("/v1/releases/active");
  const actions = useRead<Api.Action[]>("/v1/actions");
  const members = useRead<Api.MemberOption[]>("/v1/member-directory");

  const [branch, setBranch] = useState(readActiveStudioBranch);
  const [creatingBranch, setCreatingBranch] = useState(false);
  const [branchName, setBranchName] = useState("");
  const [branchTitle, setBranchTitle] = useState("");
  const [busy, setBusy] = useState(false);

  const [simOpen, setSimOpen] = useState(false);
  const [simSchema, setSimSchema] = useState("");
  const [simObject, setSimObject] = useState("");
  const [simRecordId, setSimRecordId] = useState("");
  const [simAsMember, setSimAsMember] = useState("");
  const [simPayload, setSimPayload] = useState("{}");
  const [simResult, setSimResult] = useState("");

  const [copilotOpen, setCopilotOpen] = useState(false);
  const [copilotPrompt, setCopilotPrompt] = useState("");
  const [copilotHistory, setCopilotHistory] = useState<{ role: string; content: string }[]>([]);

  const branchRows = branches.status === "ready" ? branches.data.filter((b) => b.state === "open" || b.state === "proposed") : [];
  const chooseBranch = (next: string) => {
    setBranch(next);
    try {
      if (next) sessionStorage.setItem(ACTIVE_BRANCH_KEY, next);
      else sessionStorage.removeItem(ACTIVE_BRANCH_KEY);
    } catch {}
  };

  const handleCreateBranch = async () => {
    if (!branchName.trim() || busy) return;
    setBusy(true);
    try {
      const created = await createStudioBranch({
        name: branchName.trim(),
        title: branchTitle.trim() || branchName.trim(),
      });
      reread();
      chooseBranch(created.id);
      setCreatingBranch(false);
      setBranchName("");
      setBranchTitle("");
      toast({ body: t("Branch created.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };

  const handleSimulate = async () => {
    if (!simSchema || !simRecordId.trim() || busy) return;
    setBusy(true);
    setSimResult("");
    try {
      const act = actions.status === "ready" ? actions.data.find((a) => a.schema === simSchema) : undefined;
      const objectType = simObject.trim() || String((act as { target?: string; object?: string } | undefined)?.target ?? (act as { object?: string } | undefined)?.object ?? "");
      const payload = simPayload.trim() ? (JSON.parse(simPayload) as Record<string, unknown>) : {};
      const out = await simulateSandboxAction(
        {
          schema: { name: simSchema },
          target: { object: objectType, id: simRecordId.trim() },
          payload,
        },
        { as: simAsMember || undefined, branch: branch || undefined },
      );
      setSimResult(JSON.stringify(out, null, 2));
    } catch (problem) {
      setSimResult(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const handleCopilotSend = async () => {
    if (!copilotPrompt.trim() || busy) return;
    const nextHistory = [...copilotHistory, { role: "user", content: copilotPrompt.trim() }];
    setCopilotHistory(nextHistory);
    setCopilotPrompt("");
    setBusy(true);
    try {
      const ans = await sendStudioBuilderChat({ messages: nextHistory });
      const reply = ans.message?.content || ans.text || ans.reply || JSON.stringify(ans);
      setCopilotHistory([...nextHistory, { role: "assistant", content: reply }]);
    } catch (problem) {
      setCopilotHistory([...nextHistory, { role: "assistant", content: reasonOf(problem) }]);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <HStack gap={2} vAlign="center" wrap="wrap" xstyle={styles.bar}>
        <Token label={t("Studio")} color="purple" size="sm" />
        <Selector
          label={t("Branch")}
          isLabelHidden
          size="sm"
          value={branch}
          onChange={chooseBranch}
          options={[
            { value: "", label: t("Main line (live)") },
            ...branchRows.map((b) => ({ value: b.id, label: `${b.title || b.name} (${b.changes})` })),
          ]}
        />
        <Button label={t("New branch")} variant="ghost" size="sm" onClick={() => setCreatingBranch(true)} />
        {branch && (
          <Button label={t("Review & merge")} variant="secondary" size="sm" onClick={() => void navigate("/ontology/branches")} />
        )}
        <StackItem size="fill" />
        {activeRelease.status === "ready" && activeRelease.data.id && (
          <Text type="supporting" color="secondary">{`${t("Release")}: ${activeRelease.data.id.slice(0, 12)}`}</Text>
        )}
        <Button label={t("Sandbox simulate")} variant="secondary" size="sm" onClick={() => setSimOpen(true)} />
        <Button label={t("Builder Copilot")} variant="secondary" size="sm" onClick={() => setCopilotOpen(true)} />
      </HStack>

      {creatingBranch && (
        <Dialog isOpen onOpenChange={(open) => !open && setCreatingBranch(false)} width={520} purpose="form">
          <Layout
            padding={4}
            header={<DialogHeader title={t("New branch")} onOpenChange={(open) => !open && setCreatingBranch(false)} />}
            content={
              <LayoutContent>
                <FormLayout>
                  <TextInput label={t("Branch slug")} isRequired value={branchName} onChange={setBranchName} placeholder={t("feat-approval-v2")} />
                  <TextInput label={t("Title")} value={branchTitle} onChange={setBranchTitle} placeholder={t("Approval rule upgrade")} />
                </FormLayout>
              </LayoutContent>
            }
            footer={
              <LayoutFooter>
                <HStack gap={2} justify="end">
                  <Button label={t("Cancel")} variant="secondary" onClick={() => setCreatingBranch(false)} />
                  <Button label={t("Create branch")} variant="primary" isLoading={busy} isDisabled={!branchName.trim()} onClick={() => void handleCreateBranch()} />
                </HStack>
              </LayoutFooter>
            }
          />
        </Dialog>
      )}

      {simOpen && (
        <Dialog isOpen onOpenChange={(open) => !open && setSimOpen(false)} width={680} purpose="form">
          <Layout
            padding={4}
            header={<DialogHeader title={t("Dry-run sandbox simulation")} onOpenChange={(open) => !open && setSimOpen(false)} />}
            content={
              <LayoutContent>
                <VStack gap={3}>
                  <Banner
                    status="info"
                    title={t("Zero-side-effect private world")}
                    description={t("Executes the action against staged definitions and current records without writing to the ledger or firing external webhooks.")}
                  />
                  <FormLayout>
                    <Selector
                      label={t("Action schema")}
                      isRequired
                      hasSearch
                      value={simSchema}
                      onChange={setSimSchema}
                      options={actions.status === "ready" ? actions.data.map((a) => ({ value: a.schema, label: `${t(a.title)} · ${a.schema}` })) : []}
                    />
                    <TextInput label={t("Target object type (optional override)")} value={simObject} onChange={setSimObject} placeholder={t("build.object")} />
                    <TextInput label={t("Target record ID")} isRequired value={simRecordId} onChange={setSimRecordId} placeholder={t("Record ID")} />
                    <Selector
                      label={t("Simulate as member")}
                      hasSearch
                      value={simAsMember}
                      onChange={setSimAsMember}
                      options={[
                        { value: "", label: t("Myself") },
                        ...(members.status === "ready" ? members.data.map((m) => ({ value: m.id, label: m.name })) : []),
                      ]}
                    />
                    <TextArea label={t("Submission payload (JSON)")} rows={3} value={simPayload} onChange={setSimPayload} />
                  </FormLayout>
                  {simResult && <CodeBlock code={simResult} language="json" title={t("Simulation trace")} hasCopyButton />}
                </VStack>
              </LayoutContent>
            }
            footer={
              <LayoutFooter>
                <HStack gap={2} justify="end">
                  <Button label={t("Close")} variant="secondary" onClick={() => setSimOpen(false)} />
                  <Button label={t("Run simulation")} variant="primary" isLoading={busy} isDisabled={!simSchema || !simRecordId.trim()} onClick={() => void handleSimulate()} />
                </HStack>
              </LayoutFooter>
            }
          />
        </Dialog>
      )}

      {copilotOpen && (
        <Drawer isOpen onOpenChange={(open) => !open && setCopilotOpen(false)} width={460} label={t("Builder Copilot")}>
          <Layout
            height="fill"
            padding={4}
            header={<DrawerHeader title={t("Builder Copilot")} onOpenChange={(open) => !open && setCopilotOpen(false)} />}
            content={
              <LayoutContent isScrollable>
                <VStack gap={3}>
                  {copilotHistory.length === 0 && (
                    <Text type="supporting" color="secondary">
                      {t("Ask Builder Copilot to design object schemas, write CEL conditions, diagnose workflow rules or draft Go compute solvers.")}
                    </Text>
                  )}
                  {copilotHistory.map((turn, idx) => (
                    <VStack key={idx} gap={1}>
                      <Token label={turn.role === "user" ? t("You") : t("Builder Copilot")} color={turn.role === "user" ? "gray" : "purple"} size="sm" />
                      <Text type="body">{turn.content}</Text>
                    </VStack>
                  ))}
                </VStack>
              </LayoutContent>
            }
            footer={
              <LayoutFooter>
                <VStack gap={2}>
                  <TextArea label={t("Prompt")} isLabelHidden rows={3} value={copilotPrompt} onChange={setCopilotPrompt} placeholder={t("Describe what you are building…")} />
                  <HStack justify="end">
                    <Button label={t("Ask Copilot")} variant="primary" size="sm" isLoading={busy} isDisabled={!copilotPrompt.trim()} onClick={() => void handleCopilotSend()} />
                  </HStack>
                </VStack>
              </LayoutFooter>
            }
          />
        </Drawer>
      )}
    </>
  );
}
