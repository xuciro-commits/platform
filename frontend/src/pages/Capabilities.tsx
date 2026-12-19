import { AlertDialog } from "@astryxdesign/core/AlertDialog";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, LayoutHeader, VStack } from "@astryxdesign/core/Layout";
import { Link } from "@astryxdesign/core/Link";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { RadioList, RadioListItem } from "@astryxdesign/core/RadioList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { ChevronDownIcon } from "@heroicons/react/24/outline";
import { useEffect, useMemo, useState } from "react";
import { apps, pathOf } from "../apps";
import { type Api, reread, useRead, reasonOf, send } from "../host";
import { t } from "../i18n";
import { useAct } from "./act";
import { ConnectorSetupCard, type ConnectorSetupRecord } from "./ConnectorSetupCard";
import { PageTitle, useGutter } from "./frame";
import { ListView } from "./ListPage";
import { motionStyles } from "./motion";
import type { Dot } from "./Transitions";

const bindSchema = "platform.protocol.bind";

function useAppDirectory() {
  const applications = useRead<Api.ApplicationView[]>("/v1/applications");
  const entities = useRead<Api.EntityInfo[]>("/v1/entities");
  return useMemo(() => {
    const names = new Map<string, string>([["build", t("Build")]]);
    const links = new Map<string, string>();
    for (const app of apps) {
      names.set(app.id, t(app.label));
      links.set(app.id, pathOf(app));
    }
    if (applications.status === "ready") {
      for (const view of applications.data) {
        const key = view.name || view.app;
        const firstEntry = view.menu?.flatMap((group) => group.entries).find((entry) => entry.object);
        const href = key ? (view.dashboard?.length ? `/${key}/dashboard` : firstEntry ? `/${key}/${firstEntry.name}` : undefined) : undefined;
        if (view.name) {
          names.set(view.name, view.title || view.name);
          if (href) links.set(view.name, href);
        }
        if (view.app && (!view.name || view.name === view.app)) {
          names.set(view.app, view.title || view.app);
          if (href) links.set(view.app, href);
        }
      }
    }
    const types = new Map<string, string>();
    if (entities.status === "ready") for (const entity of entities.data) types.set(entity.type, entity.title || entity.type);
    const nameOf = (id: string) => {
      const [app, type] = id.split("@");
      if (!type) return names.get(id) ?? id;
      return t("{implementation} in {app}").replace("{implementation}", types.get(type) ?? type).replace("{app}", names.get(app) ?? app);
    };
    return {
      nameOf,
      hrefOf: (id: string) => links.get(id.split("@")[0]),
    };
  }, [applications, entities]);
}

type CapabilityCallRecord = { id?: string; protocol?: string; implementation?: string; action?: string; state?: string; effect?: string; detail?: string };

function statusOf(protocol: Api.ProtocolInfo, nameOf: (id: string) => string): { label: string; dot: Dot } {
  const connector = protocol.implementations?.find((candidate) => candidate.id === protocol.bound);
  if (protocol.bound) return { label: `${t("Active")}: ${connector?.title || nameOf(protocol.bound)}`, dot: "success" };
  if (protocol.providers.length === 0 && !(protocol.implementations?.length)) return { label: t("No providers installed"), dot: "neutral" };
  if (protocol.declared) return { label: t("Not enabled — entries hidden"), dot: "warning" };
  return { label: t("Automatic"), dot: "accent" };
}

function healthOf(
  protocol: Api.ProtocolInfo,
  calls: CapabilityCallRecord[],
  setups: ConnectorSetupRecord[],
  credentials: Api.CredentialInfo[],
): { label: string; dot: Dot } {
  if (!protocol.bound) return { label: "", dot: "neutral" };
  const setup = setups.find((row) => row.implementation === protocol.bound);
  if (setup?.secret) {
    const cred = credentials.find((item) => item.id === setup.secret);
    if (cred && cred.state !== "active") return { label: t("Credential disabled"), dot: "red" };
  }
  const recent = calls.filter((call) => call.protocol === protocol.id && call.implementation === protocol.bound);
  if (recent.length === 0) return { label: t("No recent calls"), dot: "neutral" };
  const latest = recent[0];
  const failedCount = recent.slice(0, 5).filter((call) => call.state === "failed").length;
  if (latest.state === "failed" || failedCount >= 2) return { label: t("Recent failures"), dot: "red" };
  if (latest.state === "unknown") return { label: t("Outcome unknown"), dot: "warning" };
  if (latest.state === "answered") return { label: t("Healthy"), dot: "success" };
  return { label: t("In flight"), dot: "accent" };
}

export function CapabilitiesList() {
  const protocols = useRead<Api.ProtocolInfo[]>("/v1/protocols");
  const calls = useRead<Api.RecordPage>("/v1/records/build.capabilitycall?limit=100&sort=-updatedAt");
  const setups = useRead<Api.RecordPage>("/v1/records/build.connectorsetup?limit=200");
  const credentials = useRead<Api.CredentialCatalog>("/v1/credentials");
  const { nameOf } = useAppDirectory();
  const callRows = calls.status === "ready" ? (calls.data.records as CapabilityCallRecord[]) : [];
  const setupRows = setups.status === "ready" ? (setups.data.records as ConnectorSetupRecord[]) : [];
  const credRows = credentials.status === "ready" ? credentials.data.credentials : [];
  const empty = protocols.status === "ready" && protocols.data.length === 0;
  return (
    <ListView
      read={protocols}
      primary={empty ? <Button label={t("Browse marketplace")} variant="primary" href="/admin/marketplace?kind=capability" /> : undefined}
      definition={{
        title: "Capabilities",
        about: "Manage shared capabilities for this workspace. Choose a provider to enable its features across connected applications.",
        rows: (items) => [...items].sort((a, b) => a.id.localeCompare(b.id, undefined, { numeric: true })),
        id: (item) => item.id,
        link: (item) => `/admin/capabilities/${encodeURIComponent(item.id)}`,
        columns: [
          { key: "title", header: "Capability", text: (item) => t(item.title || item.id) },
          { key: "contract", header: "Contract", width: 220, text: (item) => item.id },
          {
            key: "status",
            header: "Status",
            width: 220,
            text: (item) => statusOf(item, nameOf).label,
            dot: (item) => statusOf(item, nameOf).dot,
          },
          {
            key: "health",
            header: "Health",
            width: 170,
            text: (item) => healthOf(item, callRows, setupRows, credRows).label,
            dot: (item) => healthOf(item, callRows, setupRows, credRows).dot,
          },
          {
            key: "consumers",
            header: "Used by",
            width: 220,
            text: (item) => (item.consumers.length ? item.consumers.map(nameOf).join(", ") : t("None")),
          },
        ],
      }}
    />
  );
}

export function CapabilityPage({ id }: { id: string }) {
  const gutter = useGutter();
  const protocols = useRead<Api.ProtocolInfo[]>("/v1/protocols");
  const actions = useRead<Api.Action[]>("/v1/actions");
  const calls = useRead<Api.RecordPage>(`/v1/records/build.capabilitycall?limit=100&domain=${encodeURIComponent(JSON.stringify([["protocol", "=", id], ["state", "=", "unknown"]]))}`);
  const act = useAct();
  const setups = useRead<Api.RecordPage>("/v1/records/build.connectorsetup?limit=200");
  const credentials = useRead<Api.CredentialCatalog>("/v1/credentials");
  const { nameOf, hrefOf } = useAppDirectory();
  const toast = useToast();
  const protocol = protocols.status === "ready" ? protocols.data.find((candidate) => candidate.id === id) : undefined;
  const bindAction = actions.status === "ready" ? actions.data.find((action) => action.schema === bindSchema) : undefined;
  const [selected, setSelected] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirmUnbind, setConfirmUnbind] = useState(false);
  const [showTechnical, setShowTechnical] = useState(false);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    if (!protocol) return;
    setSelected(protocol.bound || protocol.providers[0] || "");
  }, [protocol?.id, protocol?.bound, protocol?.providers.join(",")]);

  if (protocols.status === "loading") {
    return (
      <VStack gap={3} padding={gutter}>
        <Skeleton height={40} />
        <Skeleton height={180} />
      </VStack>
    );
  }
  if (!protocol) {
    return (
      <EmptyState
        headingLevel={1}
        title={t("Capability not found")}
        description={protocols.status === "ready" ? t("This capability is not installed in this workspace.") : protocols.reason}
        actions={<Button label={t("Back to capabilities")} variant="secondary" href="/admin/capabilities" />}
      />
    );
  }

  const chosen = selected && protocol.providers.includes(selected) ? selected : protocol.bound || protocol.providers[0] || "";
  const singleProvider = protocol.providers.length === 1 ? protocol.providers[0] : undefined;
  const consumerNames = protocol.consumers.map(nameOf).join(", ");
  const title = protocol.title ? `${t(protocol.title)} · v${protocol.id.split("/").pop()}` : protocol.id;
  const connectors = protocol.implementations ?? [];
  const setupRows = setups.status === "ready" ? (setups.data.records as ConnectorSetupRecord[]) : [];
  const pendingCalls = calls.status === "ready" ? (calls.data.records as CapabilityCallRecord[]).filter((call) => call.protocol === id && call.state === "unknown" && call.effect) : [];
  const retryAction = actions.status === "ready" ? actions.data.find((action) => action.schema === "platform.effect.retry") : undefined;
  const resolveAction = actions.status === "ready" ? actions.data.find((action) => action.schema === "platform.effect.resolve") : undefined;
  const labelOf = (targetId: string) => connectors.find((connector) => connector.id === targetId)?.title || nameOf(targetId);

  const runBind = async (provider: string) => {
    if (!bindAction) return;
    setBusy(true);
    setFailure("");
    try {
      await send(bindAction, protocol.id, { provider });
      reread();
      setConfirmUnbind(false);
      toast({
        body: provider
          ? t("Enabled {provider} for {capability}").replace("{provider}", labelOf(provider)).replace("{capability}", title)
          : t("Disabled {capability}").replace("{capability}", title),
      });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const contractActions = protocol.contract?.Actions ?? [];
  const reads = protocol.contract?.Reads ?? protocol.reads ?? [];
  const events = protocol.contract?.Events ?? protocol.events ?? [];
  const unboundWarning = Boolean(protocol.declared && !protocol.bound);

  return (
    <>
      <Layout
        height="fill"
        contentWidth={1600}
        header={
          <LayoutHeader padding={0} hasDivider>
            <VStack gap={2} padding={gutter} paddingBlockStart={3} paddingBlockEnd={4}>
              <PageTitle title={title} back={{ href: "/admin/capabilities", label: t("Capabilities") }}>
                <HStack gap={3} vAlign="center" wrap="wrap">
                  <Token label={statusOf(protocol, nameOf).label} color={protocol.bound ? "green" : unboundWarning ? "orange" : "gray"} size="sm" />
                </HStack>
              </PageTitle>
              {protocol.description && <Text type="body" color="secondary">{protocol.description}</Text>}
            </VStack>
          </LayoutHeader>
        }
        content={
          <LayoutContent padding={gutter}>
            <VStack gap={6}>
              {unboundWarning && (
                <VStack xstyle={motionStyles.bannerEnter}>
                  <Banner
                    status="warning"
                    title={t("This capability is not enabled yet")}
                    description={consumerNames
                      ? t("Features in {apps} that rely on this capability stay hidden until you enable a provider.").replace("{apps}", consumerNames)
                      : t("Entries that depend on this capability stay hidden until you enable a provider.")}
                  />
                </VStack>
              )}
              {failure && <VStack xstyle={[motionStyles.bannerEnter, motionStyles.shakeError]}><Banner status="error" title={t("Not saved")} description={failure} /></VStack>}

              <VStack gap={3}>
                <HStack gap={3} vAlign="center" hAlign="between" wrap="wrap">
                  <Heading level={2}>{t("Provider")}</Heading>
                  {protocol.bound && bindAction && (
                    <Button label={t("Disable")} variant="secondary" size="sm" isDisabled={busy} onClick={() => setConfirmUnbind(true)} />
                  )}
                </HStack>
                {protocol.bound ? (
                  <Text type="body">{t("Currently provided by {provider}.").replace("{provider}", labelOf(protocol.bound))}</Text>
                ) : (
                  <Text type="supporting" color="secondary">{t("No provider is enabled yet.")}</Text>
                )}
                {protocol.providers.length === 0 && connectors.length === 0 ? (
                  <VStack gap={2}>
                    <Text type="supporting" color="secondary">{t("No providers are installed for this capability yet.")}</Text>
                    <HStack>
                      <Link href="/admin/marketplace?kind=capability">{t("Browse marketplace")}</Link>
                    </HStack>
                  </VStack>
                ) : singleProvider && !protocol.bound ? (
                  <Card padding={4}>
                    <VStack gap={3}>
                      <Text type="body">
                        {consumerNames
                          ? t("Only one provider is installed: {provider}. Enable it to turn on related features in {apps}.").replace("{provider}", nameOf(singleProvider)).replace("{apps}", consumerNames)
                          : t("Only one provider is installed: {provider}. Enable it to activate this capability.").replace("{provider}", nameOf(singleProvider))}
                      </Text>
                      {bindAction && (
                        <HStack gap={2}>
                          <Button
                            label={t("Enable {provider}").replace("{provider}", nameOf(singleProvider))}
                            variant="primary"
                            isLoading={busy}
                            onClick={() => void runBind(singleProvider)}
                          />
                        </HStack>
                      )}
                    </VStack>
                  </Card>
                ) : protocol.providers.length > 1 ? (
                  <VStack gap={3}>
                    <RadioList
                      label={t("Available providers")}
                      value={chosen}
                      onChange={setSelected}
                      isDisabled={!bindAction || busy}
                    >
                      {protocol.providers.map((provider) => (
                        <RadioListItem
                          key={provider}
                          value={provider}
                          label={nameOf(provider)}
                          description={provider !== nameOf(provider) ? provider : undefined}
                        />
                      ))}
                    </RadioList>
                    {bindAction && (
                      <HStack gap={2}>
                        <Button
                          label={protocol.bound ? t("Switch provider") : t("Enable provider")}
                          variant="primary"
                          isLoading={busy}
                          isDisabled={!chosen || chosen === (protocol.bound ?? "")}
                          onClick={() => void runBind(chosen)}
                        />
                      </HStack>
                    )}
                  </VStack>
                ) : null}
              </VStack>

              {connectors.length > 0 && (
                <VStack gap={3}>
                  <HStack gap={3} vAlign="center" hAlign="between" wrap="wrap">
                    <Heading level={2}>{t("Connectors")}</Heading>
                    <Link href="/ontology/contracts?surface=setups">{t("Connector setups")}</Link>
                  </HStack>
                  {connectors.map((connector) => (
                    <ConnectorSetupCard
                      key={connector.id}
                      connector={connector}
                      setup={setupRows.find((row) => row.implementation === connector.id)}
                      credentials={credentials.status === "ready" ? credentials.data.credentials : []}
                      managedAvailable={credentials.status === "ready" && credentials.data.managedAvailable}
                      actions={actions.status === "ready" ? actions.data : []}
                      active={protocol.bound === connector.id}
                      busy={busy}
                      canBind={Boolean(bindAction)}
                      onEnable={() => void runBind(connector.id)}
                    />
                  ))}
                </VStack>
              )}

              {connectors.length > 0 && (
                <VStack gap={3}>
                  <HStack gap={3} vAlign="center" hAlign="between" wrap="wrap">
                    <Heading level={2}>{t("Capability calls")}</Heading>
                    <Link href="/ontology/contracts?surface=calls">{t("View all calls")}</Link>
                  </HStack>
                  {pendingCalls.length === 0 ? (
                    <Text type="supporting" color="secondary">{t("No calls with an unknown outcome.")}</Text>
                  ) : pendingCalls.map((call) => (
                    <Card key={call.id} padding={3}>
                      <VStack gap={2}>
                        <HStack gap={2} vAlign="center" wrap="wrap">
                          <Link href={`/ontology/capability-calls/${encodeURIComponent(call.id || "")}`}>{call.action} · {call.id}</Link>
                          <Token label={t("Outcome unknown")} color="orange" size="sm" />
                        </HStack>
                        {call.detail && <Text type="supporting" color="secondary">{call.detail}</Text>}
                        <HStack gap={2} wrap="wrap">
                          {retryAction && <Button label={t("Retry call")} variant="secondary" size="sm" isDisabled={act.busy} onClick={() => act.run({
                            action: retryAction, id: call.effect!, name: call.action || title, label: t("Retry call"),
                            consequence: t("The provider may already have acted. Retry sends the original request with the same idempotency key."),
                            danger: true, reversible: false, onRefused: setFailure, onDone: reread,
                          })} />}
                          {resolveAction && <Button label={t("Mark failed")} variant="secondary" size="sm" isDisabled={act.busy} onClick={() => act.run({
                            action: resolveAction, id: call.effect!, name: call.action || title, label: t("Mark failed"),
                            fixed: { outcome: "rejected" }, only: ["reason"], danger: true, reversible: false, onRefused: setFailure, onDone: reread,
                          })} />}
                        </HStack>
                      </VStack>
                    </Card>
                  ))}
                </VStack>
              )}
              <VStack gap={3}>
                <Heading level={2}>{t("Used by")}</Heading>
                {protocol.consumers.length > 0 ? (
                  <HStack gap={3} wrap="wrap" vAlign="center">
                    {protocol.consumers.map((consumer) => {
                      const target = hrefOf(consumer);
                      return target ? (
                        <Link key={consumer} href={target}>{nameOf(consumer)}</Link>
                      ) : (
                        <Token key={consumer} label={nameOf(consumer)} size="sm" />
                      );
                    })}
                  </HStack>
                ) : (
                  <Text type="supporting" color="secondary">{t("No applications use this capability yet.")}</Text>
                )}
              </VStack>

              <VStack gap={3}>
                <HStack hAlign="start">
                  <Button
                    icon={<HStack xstyle={[motionStyles.chevron, showTechnical && motionStyles.chevronOpen]}><Icon icon={ChevronDownIcon} size="sm" /></HStack>}
                    label={showTechnical ? t("Hide technical details") : t("Show technical details")}
                    variant="ghost"
                    size="sm"
                    onClick={() => setShowTechnical((open) => !open)}
                  />
                </HStack>
                <VStack
                  ref={(node) => { if (node) node.inert = !showTechnical; }}
                  aria-hidden={!showTechnical || undefined}
                  xstyle={[motionStyles.collapseGrid, showTechnical && motionStyles.collapseOpen]}
                >
                  <VStack xstyle={motionStyles.collapseInner}>
                    <MetadataList>
                      <MetadataListItem label={t("Contract")}>
                        <Text type="code" color="secondary">{protocol.id}</Text>
                      </MetadataListItem>
                      <MetadataListItem label={t("Actions")}>
                        {contractActions.length > 0 ? (
                          <VStack gap={1}>
                            {contractActions.map((action) => (
                              <Text key={action.schema} type="body">
                                {action.title ? `${action.title} (${action.schema})` : action.schema}
                              </Text>
                            ))}
                          </VStack>
                        ) : protocol.actions.length > 0 ? (
                          <Text type="code">{protocol.actions.join(", ")}</Text>
                        ) : (
                          <Text type="supporting" color="secondary">{t("None")}</Text>
                        )}
                      </MetadataListItem>
                      <MetadataListItem label={t("Reads")}>
                        {reads.length > 0 ? (
                          <Text type="code">{reads.join(", ")}</Text>
                        ) : (
                          <Text type="supporting" color="secondary">{t("None")}</Text>
                        )}
                      </MetadataListItem>
                      <MetadataListItem label={t("Events")}>
                        {events.length > 0 ? (
                          <VStack gap={1}>
                            {events.map((event) => (
                              <Text key={event.name} type="body">
                                {event.title ? `${event.title} (${event.name})` : event.name}
                              </Text>
                            ))}
                          </VStack>
                        ) : (
                          <Text type="supporting" color="secondary">{t("None")}</Text>
                        )}
                      </MetadataListItem>
                    </MetadataList>
                  </VStack>
                </VStack>
              </VStack>
            </VStack>
          </LayoutContent>
        }
      />
      {act.element}
      <AlertDialog
        isOpen={confirmUnbind}
        title={t("Disable {capability}?").replace("{capability}", title)}
        description={consumerNames
          ? t("Features in {apps} that depend on this capability will be hidden until enabled again. Existing data is not deleted.").replace("{apps}", consumerNames)
          : t("Entries in applications that depend on this capability will be hidden until enabled again. Existing data is not deleted.")}
        cancelLabel={t("Cancel")}
        actionLabel={t("Disable")}
        actionVariant="destructive"
        isActionLoading={busy}
        onOpenChange={(open) => !open && !busy && setConfirmUnbind(false)}
        onAction={() => void runBind("")}
      />
    </>
  );
}
