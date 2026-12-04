import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { useToast } from "@astryxdesign/core/Toast";
import { useEffect, useState } from "react";
import { type Api, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { ActionDialog } from "./ActionDialog";

type DialogProps = { onClose: () => void; onCreated?: (id: string) => void };

export function AddModelProviderDialog({ onClose, onCreated }: DialogProps) {
  const toast = useToast();
  const actions = useRead<Api.Action[]>("/v1/actions");
  const vendors = useRead<Api.Vendor[]>("/v1/ai/vendors");
  const action = actions.status === "ready" ? actions.data.find(({ schema }) => schema === "ai.provider.add") : undefined;
  if (!action) return null;

  let createdProviderId = "";
  const id: Api.Field = { name: "providerId", label: "Provider ID", type: "string", required: true, description: "" };
  const payload = [id, ...action.payload.map((field) => {
    switch (field.name) {
      case "kind":
        return { ...field, label: "Provider type", description: "", choices: ["local", "compatible", "vendor"] };
      case "baseUrl":
        return { ...field, label: "Base URL", description: "Include the API path, such as /v1." };
      case "vendor":
        return { ...field, label: "Provider", description: "", choices: vendors.status === "ready" ? vendors.data.map((vendor) => vendor.id) : undefined };
      case "secret":
        return { ...field, label: "Credential reference", description: "Use an existing credential name." };
      default:
        return field;
    }
  })];
  return (
    <ActionDialog
      action={{ ...action, payload }}
      heading={t("Add AI provider")}
      confirm={t("Add AI provider")}
      initial={{ kind: "local" }}
      onClose={onClose}
      onDone={() => {
        toast({ body: t("AI provider added.") });
        if (onCreated) onCreated(createdProviderId);
        else onClose();
      }}
      perform={async ({ providerId, ...values }) => {
        createdProviderId = String(providerId).trim();
        await send(action, createdProviderId, values);
      }}
    />
  );
}

export function EnableModelDialog({ onClose }: { onClose: () => void }) {
  const toast = useToast();
  const actions = useRead<Api.Action[]>("/v1/actions");
  const action = actions.status === "ready" ? actions.data.find(({ schema }) => schema === "ai.model.enable") : undefined;
  const canAddProvider = actions.status === "ready" && actions.data.some(({ schema }) => schema === "ai.provider.add");
  const providers = useRead<Api.Provider[]>("/v1/ai-providers");
  const enabled = useRead<Api.Model[]>("/v1/ai-models");
  const [provider, setProvider] = useState("");
  const [modelId, setModelId] = useState("");
  const [chosen, setChosen] = useState<Api.CatalogModel>();
  const [addingProvider, setAddingProvider] = useState(false);
  const catalog = useRead<Api.CatalogModel[]>(provider ? `/v1/ai/providers/${encodeURIComponent(provider)}/models?refresh=true` : null);
  const providerOptions = providers.status === "ready" ? providers.data.map(({ id }) => ({ value: id, label: id })) : [];

  useEffect(() => {
    if (!provider && providerOptions.length === 1) setProvider(providerOptions[0].value);
  }, [provider, providerOptions]);

  if (!action) return null;

  if (addingProvider) {
    return (
      <AddModelProviderDialog
        onClose={onClose}
        onCreated={(id) => {
          setAddingProvider(false);
          setProvider(id);
          reread();
        }}
      />
    );
  }

  if (chosen) {
    const payload = action.payload.filter((field) => field.name === "access" || field.name === "dailyTokens").map((field) =>
      field.name === "access"
        ? { ...field, choices: ["everyone", "users"], label: "Access", description: "" }
        : { ...field, label: "Daily tokens" },
    );
    return (
      <ActionDialog
        action={{ ...action, payload }}
        id={`${provider}/${chosen.id}`}
        heading={t("Enable model")}
        confirm={t("Enable model")}
        fixed={{ capabilities: chosen.capabilities }}
        initial={{ access: "everyone" }}
        onClose={onClose}
        onDone={() => {
          toast({ body: t("Model enabled.") });
          onClose();
        }}
      />
    );
  }

  const enabledIds = new Set(enabled.status === "ready" ? enabled.data.filter((model) => model.provider === provider).map((model) => model.model) : []);
  const models = catalog.status === "ready" ? catalog.data.filter(({ id }) => !enabledIds.has(id)) : [];
  const selected = models.find(({ id }) => id === modelId);
  const failure = providers.status === "error" || providers.status === "refused" ? providers.reason
    : catalog.status === "error" || catalog.status === "refused" ? catalog.reason : "";

  return (
    <Dialog isOpen onOpenChange={onClose} width={480} purpose="form">
      <Layout
        header={<DialogHeader title={t("Choose a model")} onOpenChange={onClose} />}
        content={<LayoutContent><VStack gap={4}>
          {failure && <Banner status="error" title={t("Could not load")} description={failure} endContent={<Button label={t("Retry")} variant="ghost" size="sm" onClick={reread} />} />}
          {providers.status === "loading" && <Skeleton height={72} />}
          {providers.status === "ready" && providerOptions.length === 0 ? (
            <EmptyState
              isCompact
              headingLevel={3}
              title={t("No AI providers configured")}
              description={t("Add an AI provider to browse its models.")}
              actions={canAddProvider ? <Button label={t("Add AI provider")} variant="primary" onClick={() => setAddingProvider(true)} /> : undefined}
            />
          ) : (
            <FormLayout>
              <Selector label={t("Provider")} options={providerOptions} value={provider} isDisabled={!providerOptions.length}
                onChange={(value) => { setProvider(value); setModelId(""); }} />
              {provider && <Selector label={t("Model")} options={models.map(({ id, name }) => ({
                value: id, label: name && name !== id ? `${name} · ${id}` : id,
              }))} value={modelId} onChange={setModelId} hasSearch isDisabled={!models.length}
                description={catalog.status === "loading" ? t("Loading…") : catalog.status === "ready" && models.length === 0 ? t("No more models to enable.") : undefined} />}
            </FormLayout>
          )}
        </VStack></LayoutContent>}
        footer={<LayoutFooter><HStack gap={2} hAlign="end" wrap="wrap">
          {provider && <Button label={t("Refresh")} variant="ghost" isDisabled={catalog.status === "loading"} onClick={reread} />}
          <Button label={t("Cancel")} variant="secondary" onClick={onClose} />
          <Button label={t("Continue")} variant="primary" isDisabled={!selected} onClick={() => setChosen(selected)} />
        </HStack></LayoutFooter>}
      />
    </Dialog>
  );
}
