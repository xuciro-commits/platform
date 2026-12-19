import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Selector } from "@astryxdesign/core/Selector";
import { Heading, Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useState } from "react";
import {
  type Api,
  checkProcessDefinition,
  invokeTypedCapability,
  previewRelationMigrationPlan,
  reasonOf,
  reread,
  useRead,
} from "../host";
import { t } from "../i18n";
import { usePath, useSearch } from "../router";
import { ProjectCreator } from "./ExtensionCreator";
import { useGutter } from "./frame";
import { recordList } from "./RecordList";
import { ReleaseDialog } from "./ReleaseDialog";
import { resourceList } from "./ResourceList";
import { readActiveStudioBranch } from "./StudioBranchBar";

const ProjectsRecordList = recordList({
  type: "build.app",
  title: "Projects",
  about: "A project holds the resources of one application or extension: its pages, object types, workflows and access roles.",
  creator: ProjectCreator,
});

const ModulesResourceList = resourceList({
  kind: "app",
  title: "Modules",
  about: "Published and draft application modules across this workspace.",
});

export function StudioProjectsModulesPage() {
  const [tab, setTab] = useState<"apps" | "modules">("apps");
  const detail = Boolean(usePath().split("/")[3]);
  if (detail) return <ProjectsRecordList />;
  const [releasing, setReleasing] = useState(false);
  const gutter = useGutter();
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("View")} value={tab} onChange={(next) => setTab(next as "apps" | "modules")}>
          <SegmentedControlItem value="apps" label={t("Projects")} />
          <SegmentedControlItem value="modules" label={t("Application modules")} />
        </SegmentedControl>
        <StackItem size="fill" />
        <Button label={t("Publish release")} variant="secondary" size="sm" onClick={() => setReleasing(true)} />
      </HStack>
      <StackItem size="fill">
        {tab === "apps" ? <ProjectsRecordList /> : <ModulesResourceList />}
      </StackItem>
      {releasing && (
        <ReleaseDialog
          onClose={() => setReleasing(false)}
          onDone={() => {
            setReleasing(false);
            reread();
          }}
        />
      )}
    </VStack>
  );
}

const ProductsList = recordList({
  type: "build.product",
  project: true,
  title: "Products",
  about: "A product packages a project's closure of object types, actions, workflows and views for versioned release.",
});

const ProductVersionsList = recordList({
  type: "build.productversion",
  project: true,
  title: "Versions",
  about: "An immutable sealed release artifact of a product ready for installation or promotion.",
  creator: ReleaseDialog,
});

export function StudioProductsReleasesPage() {
  const initialSurface = new URLSearchParams(useSearch()).get("surface");
  const [tab, setTab] = useState<"products" | "versions">(initialSurface === "versions" ? "versions" : "products");
  const detail = Boolean(usePath().split("/")[3]);
  if (detail) return tab === "versions" ? <ProductVersionsList /> : <ProductsList />;
  const [releasing, setReleasing] = useState(false);
  const gutter = useGutter();
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("View")} value={tab} onChange={(next) => setTab(next as "products" | "versions")}>
          <SegmentedControlItem value="products" label={t("Products")} />
          <SegmentedControlItem value="versions" label={t("Sealed versions")} />
        </SegmentedControl>
        <StackItem size="fill" />
        <Button label={t("Cut new version")} variant="primary" size="sm" onClick={() => setReleasing(true)} />
      </HStack>
      <StackItem size="fill">
        {tab === "products" ? <ProductsList /> : <ProductVersionsList />}
      </StackItem>
      {releasing && (
        <ReleaseDialog
          onClose={() => setReleasing(false)}
          onDone={() => {
            setReleasing(false);
            setTab("versions");
            reread();
          }}
        />
      )}
    </VStack>
  );
}

const TestPlansList = recordList({
  type: "build.testplan",
  project: true,
  title: "Test plans",
  about: "Automated simulation test plans verifying candidate definitions against synthetic sample sets and actor roles.",
});

const SampleSetsList = recordList({
  type: "build.sample-set",
  project: true,
  title: "Sample sets",
  about: "Reusable synthetic record fixtures consumed by candidate simulations and release evaluations.",
});

export function StudioTestPlansSamplesPage() {
  const initialSurface = new URLSearchParams(useSearch()).get("surface");
  const [tab, setTab] = useState<"plans" | "samples">(initialSurface === "samples" ? "samples" : "plans");
  const detail = Boolean(usePath().split("/")[3]);
  if (detail) return tab === "samples" ? <SampleSetsList /> : <TestPlansList />;
  const gutter = useGutter();
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <SegmentedControl size="sm" label={t("View")} value={tab} onChange={(next) => setTab(next as "plans" | "samples")}>
          <SegmentedControlItem value="plans" label={t("Test plans")} />
          <SegmentedControlItem value="samples" label={t("Sample sets")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "plans" ? <TestPlansList /> : <SampleSetsList />}
      </StackItem>
    </VStack>
  );
}

const ContractsList = recordList({
  type: "build.contract",
  project: true,
  title: "Capability contracts",
  about: "A capability contract is the versioned interface of a capability: its actions, reads and events. Objects implement it, and the tenant chooses which implementation serves it.",
});

const ImplementationsList = recordList({
  type: "build.implementation",
  project: true,
  title: "Capability implementations",
  about: "A capability implementation is a connector that serves a capability contract by calling a third-party service over https. It lists the addresses it may call and the credential it needs; the tenant binds it after it passes the contract's tests.",
});

const ConnectorSetupsList = recordList({
  type: "build.connectorsetup",
  title: "Connector setups",
  about: "A connector setup gives one capability implementation this workspace's address and credential and runs the contract's tests against it. A connector can be enabled for its capability only after its tests pass with the current setup.",
});

const CapabilityCallsList = recordList({
  type: "build.capabilitycall",
  title: "Capability calls",
  about: "Each call an application made through a capability that a connector serves: what was sent, and what the connector answered.",
});

type CapabilitySurface = "contracts" | "implementations" | "setups" | "calls" | "playground";

export function StudioCapabilitiesHubPage() {
  const initial = new URLSearchParams(useSearch()).get("surface");
  const valid: CapabilitySurface =
    initial === "implementations" || initial === "setups" || initial === "calls" || initial === "playground"
      ? initial
      : "contracts";
  const [tab, setTab] = useState<CapabilitySurface>(valid);
  const detail = Boolean(usePath().split("/")[3]);
  const gutter = useGutter();
  if (detail) return <ContractsList />;
  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center" wrap="wrap">
        <SegmentedControl size="sm" label={t("View")} value={tab} onChange={(next) => setTab(next as CapabilitySurface)}>
          <SegmentedControlItem value="contracts" label={t("Capability contracts")} />
          <SegmentedControlItem value="implementations" label={t("Capability implementations")} />
          <SegmentedControlItem value="setups" label={t("Connector setups")} />
          <SegmentedControlItem value="calls" label={t("Call ledger")} />
          <SegmentedControlItem value="playground" label={t("Invoke playground")} />
        </SegmentedControl>
        <StackItem size="fill" />
      </HStack>
      <StackItem size="fill">
        {tab === "contracts" ? (
          <ContractsList />
        ) : tab === "implementations" ? (
          <ImplementationsList />
        ) : tab === "setups" ? (
          <ConnectorSetupsList />
        ) : tab === "calls" ? (
          <CapabilityCallsList />
        ) : (
          <CapabilityInvokePlayground />
        )}
      </StackItem>
    </VStack>
  );
}

export function RelationMigrationPanel({ id, values }: { id: string; values: Record<string, unknown> }) {
  const [preview, setPreview] = useState("");
  const [busy, setBusy] = useState(false);

  const runPreview = async () => {
    setBusy(true);
    try {
      const res = await previewRelationMigrationPlan({
        app: String(values.namespace || "build"),
        kind: "link-type",
        name: String(values.name || id),
      });
      setPreview(JSON.stringify(res, null, 2));
    } catch (problem) {
      setPreview(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card padding={4}>
      <VStack gap={3}>
        <HStack justify="between" vAlign="center">
          <VStack gap={0.5}>
            <Heading level={3}>{t("Relation storage migration preview")}</Heading>
            <Text type="supporting" color="secondary">
              {t("Dry-run migrating legacy links to owned link-type storage before executing build.linktype.migrate.")}
            </Text>
          </VStack>
          <Button label={t("Preview migration")} variant="primary" size="sm" isLoading={busy} onClick={() => void runPreview()} />
        </HStack>
        {preview && <CodeBlock code={preview} language="json" hasCopyButton />}
      </VStack>
    </Card>
  );
}

export function ProcessDiagnosticsPanel({ values }: { values: Record<string, unknown> }) {
  const [report, setReport] = useState("");
  const [busy, setBusy] = useState(false);

  const runCheck = async () => {
    setBusy(true);
    try {
      const ans = await checkProcessDefinition(values, readActiveStudioBranch() || undefined);
      setReport(JSON.stringify(ans, null, 2));
    } catch (problem) {
      setReport(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card padding={4}>
      <VStack gap={3}>
        <HStack justify="between" vAlign="center">
          <VStack gap={0.5}>
            <Heading level={3}>{t("Workflow compiler diagnostics")}</Heading>
            <Text type="supporting" color="secondary">
              {t("Validate step graph reachability, trigger expressions and action schemas without executing the automation.")}
            </Text>
          </VStack>
          <Button label={t("Validate workflow")} variant="primary" size="sm" isLoading={busy} onClick={() => void runCheck()} />
        </HStack>
        {report && <CodeBlock code={report} language="json" hasCopyButton />}
      </VStack>
    </Card>
  );
}

function CapabilityInvokePlayground() {
  const gutter = useGutter();
  const capabilities = useRead<Api.CapabilityDescriptor[]>("/v1/capabilities");
  const [picked, setPicked] = useState("");
  const [targetId, setTargetId] = useState("");
  const [payloadText, setPayloadText] = useState("{}");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState("");

  const items = capabilities.status === "ready" ? capabilities.data : [];
  const chosen = items.find((c) => `${c.ref.app}/${c.ref.kind}/${c.ref.name}` === picked) ?? items[0];

  const handleInvoke = async () => {
    if (!chosen || busy) return;
    setBusy(true);
    setResult("");
    try {
      const input = payloadText.trim() ? (JSON.parse(payloadText) as Record<string, unknown>) : {};
      const ans = await invokeTypedCapability({
        app: chosen.ref.app,
        kind: chosen.ref.kind,
        name: chosen.ref.name,
        target: targetId.trim() || undefined,
        input,
      });
      setResult(JSON.stringify(ans, null, 2));
    } catch (problem) {
      setResult(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <VStack padding={gutter} gap={4}>
      <Banner
        status="info"
        title={t("Typed capability invocation workbench")}
        description={t("Route a typed call directly to its canonical query, action, AI function or WASM compute owner via POST /v1/capabilities/invoke.")}
      />
      <Card padding={4}>
        <VStack gap={4}>
          <FormLayout>
            <Selector
              label={t("Installed capability")}
              hasSearch
              value={chosen ? `${chosen.ref.app}/${chosen.ref.kind}/${chosen.ref.name}` : ""}
              onChange={setPicked}
              options={items.map((c) => ({
                value: `${c.ref.app}/${c.ref.kind}/${c.ref.name}`,
                label: `${c.title || c.ref.name} (${c.ref.app} · ${c.ref.kind})`,
              }))}
            />
            <TextInput label={t("Target record ID (if applicable)")} value={targetId} onChange={setTargetId} placeholder={t("Optional target ID")} />
            <TextArea label={t("Typed input (JSON)")} rows={4} value={payloadText} onChange={setPayloadText} />
          </FormLayout>
          <HStack justify="end">
            <Button label={t("Invoke capability")} variant="primary" isLoading={busy} isDisabled={!chosen} onClick={() => void handleInvoke()} />
          </HStack>
          {result && <CodeBlock code={result} language="json" title={t("Capability response")} hasCopyButton />}
        </VStack>
      </Card>
    </VStack>
  );
}
