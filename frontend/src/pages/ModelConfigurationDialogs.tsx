import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { HStack, Layout, LayoutContent, LayoutFooter, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { Text } from "@astryxdesign/core/Text";
import { useState } from "react";
import { type Api, reread, send, useRead } from "../host";
import { t } from "../i18n";
import { ActionDialog } from "./ActionDialog";

type DialogProps = { onClose: () => void };

export function AddModelProviderDialog({ onClose }: DialogProps) {
  const actions = useRead<Api.Action[]>("/v1/actions");
  const vendors = useRead<Api.Vendor[]>("/v1/ai/vendors");
  const action = actions.status === "ready" ? actions.data.find(({ schema }) => schema === "ai.provider.add") : undefined;
  if (!action) return null;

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
      onDone={onClose}
      perform={async ({ providerId, ...values }) => { await send(action, String(providerId).trim(), values); }}
    />
  );
}

export function EnableModelDialog({ onClose }: DialogProps) {
  const actions = useRead<Api.Action[]>("/v1/actions");
  const action = actions.status === "ready" ? actions.data.find(({ schema }) => schema === "ai.model.enable") : undefined;
  const providers = useRead<Api.Provider[]>("/v1/ai-providers");
  const enabled = useRead<Api.Model[]>("/v1/ai-models");
  const [provider, setProvider] = useState("");
  const [modelId, setModelId] = useState("");
  const [chosen, setChosen] = useState<Api.CatalogModel>();
  const catalog = useRead<Api.CatalogModel[]>(provider ? `/v1/ai/providers/${encodeURIComponent(provider)}/models?refresh=true` : null);
  if (!action) return null;

  if (chosen) {
    const payload = action.payload.filter((field) => field.name === "access" || field.name === "dailyTokens").map((field) =>
      field.name === "access"
        ? { ...field, choices: ["everyone", "users"], label: "Access", description: "" }
        : { ...field, label: "Daily tokens" },
    );
    return (
      <ActionDialog action={{ ...action, payload }} id={`${provider}/${chosen.id}`} heading={t("Enable model")}
        confirm={t("Enable model")} fixed={{ capabilities: chosen.capabilities }} initial={{ access: "everyone" }}
        onClose={onClose} onDone={onClose} />
    );
  }

  const providerOptions = providers.status === "ready" ? providers.data.map(({ id }) => ({ value: id, label: id })) : [];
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
          {failure && <Banner status="error" title={t("Could not load")} description={failure} />}
          {providers.status === "ready" && providerOptions.length === 0 && <Text type="supporting">{t("Add an AI provider to browse its models.")}</Text>}
          <FormLayout>
            <Selector label={t("Provider")} options={providerOptions} value={provider} isDisabled={!providerOptions.length}
              onChange={(value) => { setProvider(value); setModelId(""); }} />
            {provider && <Selector label={t("Model")} options={models.map(({ id, name }) => ({
              value: id, label: name && name !== id ? `${name} · ${id}` : id,
            }))} value={modelId} onChange={setModelId} hasSearch isDisabled={!models.length}
              description={catalog.status === "loading" ? t("Loading…") : catalog.status === "ready" && models.length === 0 ? t("No more models to enable.") : undefined} />}
          </FormLayout>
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
