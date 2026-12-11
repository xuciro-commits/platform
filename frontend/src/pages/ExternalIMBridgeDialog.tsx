import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { FormLayout } from "@astryxdesign/core/FormLayout";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { SegmentedControl, SegmentedControlItem } from "@astryxdesign/core/SegmentedControl";
import { Switch } from "@astryxdesign/core/Switch";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { ArrowPathIcon, ClipboardDocumentIcon, SparklesIcon } from "@heroicons/react/24/outline";
import { useEffect, useMemo, useState } from "react";
import {
  type Api,
  reasonOf,
  reread,
  simulateExternalIMBridge,
  updateExternalIMBridge,
  useRead,
} from "../host";
import { t } from "../i18n";
import { navigate } from "../router";
import { TemporalValue } from "../semantic";
import { channelKindIcon } from "./channelIcons";

export type ExternalIMProvider = "wecom" | "feishu" | "dingtalk" | "webhook";

export function externalChannelProvider(channelId: string): ExternalIMProvider | null {
  if (channelId.startsWith("EXT-WECOM-")) return "wecom";
  if (channelId.startsWith("EXT-FEISHU-")) return "feishu";
  if (channelId.startsWith("EXT-DINGTALK-")) return "dingtalk";
  if (channelId.startsWith("EXT-")) return "webhook";
  return null;
}

export function externalProviderLabel(provider: ExternalIMProvider): string {
  switch (provider) {
    case "wecom":
      return t("WeCom");
    case "feishu":
      return t("Feishu");
    case "dingtalk":
      return t("DingTalk");
    default:
      return t("Generic webhook");
  }
}

export function ExternalIMBridgeDialog({
  initialProvider,
  initialExternalRoomId,
  onClose,
}: {
  initialProvider?: ExternalIMProvider | null;
  initialExternalRoomId?: string;
  onClose: () => void;
}) {
  const toast = useToast();
  const overview = useRead<Api.ExternalBridgeOverview>("/v1/ai/im-bridges");
  const [provider, setProvider] = useState<ExternalIMProvider>(initialProvider ?? "wecom");
  const [outboundDraft, setOutboundDraft] = useState("");
  const [outboundDirty, setOutboundDirty] = useState(false);
  const [simRoomId, setSimRoomId] = useState(initialExternalRoomId ?? "");
  const [simName, setSimName] = useState("");
  const [simOrg, setSimOrg] = useState("");
  const [simContact, setSimContact] = useState("");
  const [simBody, setSimBody] = useState("");
  const [simChannelId, setSimChannelId] = useState("");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");

  const currentConfig = useMemo(() => {
    if (overview.status !== "ready") return undefined;
    return overview.data.bridges.find((item) => item.provider === provider);
  }, [overview, provider]);

  useEffect(() => {
    setOutboundDraft(currentConfig?.outboundUrl ?? "");
    setOutboundDirty(false);
  }, [currentConfig?.outboundUrl, provider]);

  const providerDeliveries = useMemo(() => {
    if (overview.status !== "ready") return [];
    return (overview.data.deliveries ?? []).filter((d) => d.provider === provider).slice(0, 5);
  }, [overview, provider]);

  const fullWebhookUrl = useMemo(() => {
    if (!currentConfig?.webhookPath) return "";
    return `${window.location.origin}${currentConfig.webhookPath}`;
  }, [currentConfig?.webhookPath]);

  const copyText = async (value: string, notice: string) => {
    if (!value) return;
    try {
      await navigator.clipboard.writeText(value);
      toast({ body: notice });
    } catch {
      return;
    }
  };

  const applyPatch = async (patch: Api.ExternalBridgeUpdateRequest, notice?: string) => {
    if (busy) return;
    setBusy(true);
    setFailure("");
    try {
      await updateExternalIMBridge(provider, patch);
      reread();
      setOutboundDirty(false);
      if (notice) toast({ body: notice });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  const prefillSample = () => {
    setSimName(t("Sample visitor name"));
    setSimOrg(t("Sample visitor company"));
    setSimContact("13800138001");
    setSimRoomId((prev) => prev || `${provider}-cust-01`);
    setSimBody(t("Sample visitor question"));
  };

  const handleSimulate = async () => {
    if (!simBody.trim() || busy) return;
    setBusy(true);
    setFailure("");
    try {
      const ans = await simulateExternalIMBridge(provider, {
        externalRoomId: simRoomId.trim() || undefined,
        senderName: simName.trim() || t("Visitor"),
        organization: simOrg.trim() || undefined,
        contact: simContact.trim() || undefined,
        body: simBody.trim(),
      });
      setSimChannelId(ans.channelId);
      setSimBody("");
      reread();
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog isOpen onOpenChange={onClose} width={640} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("External IM bridges")} onOpenChange={onClose} />}
        content={
          <LayoutContent isScrollable>
            <VStack gap={4}>
              <Text type="supporting" color="secondary">
                {t("Connect WeCom, Feishu, or DingTalk in one step to share zero-second CRM hydration, knowledge search, human takeover, and automatic timeline summaries.")}
              </Text>

              <SegmentedControl
                size="sm"
                label={t("External IM bridges")}
                value={provider}
                onChange={(next) => {
                  setProvider(next as ExternalIMProvider);
                  setSimChannelId("");
                  setFailure("");
                }}
              >
                <SegmentedControlItem value="wecom" icon={<Icon icon={channelKindIcon("wecom")} size="sm" />} label={t("WeCom")} />
                <SegmentedControlItem value="feishu" icon={<Icon icon={channelKindIcon("feishu")} size="sm" />} label={t("Feishu")} />
                <SegmentedControlItem value="dingtalk" icon={<Icon icon={channelKindIcon("dingtalk")} size="sm" />} label={t("DingTalk")} />
                <SegmentedControlItem value="webhook" icon={<Icon icon={channelKindIcon("webhook")} size="sm" />} label={t("Generic webhook")} />
              </SegmentedControl>

              {failure && <Banner status="error" title={t("Not done")} description={failure} />}
              {(overview.status === "error" || overview.status === "refused") && (
                <Banner status="error" title={t("Not done")} description={overview.reason} />
              )}

              {currentConfig && (
                <>
                  <Card padding={3}>
                    <VStack gap={3}>
                      <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                        <Switch
                          label={t("Enable bridge")}
                          value={currentConfig.enabled}
                          isDisabled={busy}
                          onChange={(enabled) => void applyPatch({ enabled })}
                        />
                        <HStack gap={1.5} vAlign="center">
                          <Token
                            size="sm"
                            color={currentConfig.enabled ? "green" : undefined}
                            label={`${currentConfig.activeRooms} ${t("active rooms")}`}
                          />
                          <SegmentedControl
                            size="sm"
                            label={t("Dialogue control")}
                            value={currentConfig.defaultController}
                            onChange={(ctrl) => void applyPatch({ defaultController: ctrl })}
                          >
                            <SegmentedControlItem value="ai" label={t("AI auto-reply")} />
                            <SegmentedControlItem value="human" label={t("Human · AI copilot")} />
                          </SegmentedControl>
                        </HStack>
                      </HStack>

                      <MetadataList>
                        <MetadataListItem label={t("Callback URL")}>
                          <HStack gap={2} vAlign="center" wrap="wrap">
                            <Text type="code" maxLines={1}>{fullWebhookUrl}</Text>
                            <Button
                              size="sm"
                              variant="secondary"
                              icon={<Icon icon={ClipboardDocumentIcon} size="sm" />}
                              label={t("Copy URL")}
                              onClick={() => void copyText(fullWebhookUrl, t("Callback URL copied"))}
                            />
                          </HStack>
                        </MetadataListItem>
                        <MetadataListItem label={t("Verification token")}>
                          <HStack gap={2} vAlign="center" wrap="wrap">
                            <Text type="code">{currentConfig.verifyToken}</Text>
                            <Button
                              size="sm"
                              variant="secondary"
                              icon={<Icon icon={ClipboardDocumentIcon} size="sm" />}
                              label={t("Copy token")}
                              onClick={() => void copyText(currentConfig.verifyToken, t("Verification token copied"))}
                            />
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={<Icon icon={ArrowPathIcon} size="sm" />}
                              label={t("Rotate token")}
                              isDisabled={busy}
                              onClick={() => void applyPatch({ rotateToken: true }, t("Verification token rotated"))}
                            />
                          </HStack>
                        </MetadataListItem>
                      </MetadataList>

                      <HStack gap={2} vAlign="end">
                        <StackItem size="fill">
                          <TextInput
                            label={t("Outbound webhook URL")}
                            placeholder={t("Optional bot or customer service reply webhook URL")}
                            value={outboundDraft}
                            onChange={(val) => {
                              setOutboundDraft(val);
                              setOutboundDirty(true);
                            }}
                          />
                        </StackItem>
                        <Button
                          size="sm"
                          variant="secondary"
                          label={t("Save changes")}
                          isLoading={busy}
                          isDisabled={!outboundDirty}
                          onClick={() => void applyPatch({ outboundUrl: outboundDraft }, t("Saved"))}
                        />
                      </HStack>
                    </VStack>
                  </Card>

                  <Card padding={3}>
                    <VStack gap={3}>
                      <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
                        <Text weight="semibold">{t("Simulate inbound message")}</Text>
                        <Button
                          size="sm"
                          variant="secondary"
                          icon={<Icon icon={SparklesIcon} size="sm" />}
                          label={t("Prefill demo customer")}
                          onClick={prefillSample}
                        />
                      </HStack>
                      {simChannelId && (
                        <Banner
                          status="success"
                          title={t("Inbound message routed to Conversation Runtime")}
                          description={
                            <HStack gap={2} vAlign="center" wrap="wrap">
                              <Text type="code">{simChannelId}</Text>
                              <Button
                                size="sm"
                                variant="secondary"
                                label={t("Open conversation")}
                                onClick={() => {
                                  onClose();
                                  void navigate(`/messages/channels?channel=${encodeURIComponent(simChannelId)}`);
                                }}
                              />
                            </HStack>
                          }
                        />
                      )}
                      <FormLayout defaultOptionality="optional">
                        <HStack gap={2}>
                          <StackItem size="fill">
                            <TextInput label={t("Your name")} value={simName} onChange={setSimName} />
                          </StackItem>
                          <StackItem size="fill">
                            <TextInput label={t("Company or organization")} value={simOrg} onChange={setSimOrg} />
                          </StackItem>
                        </HStack>
                        <HStack gap={2}>
                          <StackItem size="fill">
                            <TextInput label={t("Contact number or email")} value={simContact} onChange={setSimContact} />
                          </StackItem>
                          <StackItem size="fill">
                            <TextInput label={t("External room ID")} value={simRoomId} onChange={setSimRoomId} />
                          </StackItem>
                        </HStack>
                        <TextArea
                          label={t("How can we help?")}
                          rows={2}
                          value={simBody}
                          onChange={setSimBody}
                        />
                      </FormLayout>
                      <HStack hAlign="end">
                        <Button
                          size="sm"
                          variant="primary"
                          label={t("Send test message")}
                          isLoading={busy}
                          isDisabled={!simBody.trim() || !currentConfig.enabled}
                          onClick={() => void handleSimulate()}
                        />
                      </HStack>
                    </VStack>
                  </Card>

                  {providerDeliveries.length > 0 && (
                    <Card padding={3}>
                      <VStack gap={2}>
                        <Text weight="semibold">{t("Outbound deliveries")}</Text>
                        {providerDeliveries.map((d) => (
                          <HStack key={d.id} gap={2} vAlign="start" hAlign="between">
                            <VStack gap={0.5}>
                              <HStack gap={1.5} vAlign="center" wrap="wrap">
                                <Token
                                  size="sm"
                                  color={d.status === "delivered" ? "green" : d.status === "failed" ? "red" : "blue"}
                                  label={
                                    d.status === "delivered"
                                      ? t("Delivered")
                                      : d.status === "failed"
                                        ? t("Delivery failed")
                                        : t("Recorded")
                                  }
                                />
                                <Token size="sm" label={d.role === "ai" ? t("AI") : d.speaker} />
                                <Text type="code" color="secondary">{d.channelId}</Text>
                              </HStack>
                              <Text type="supporting" maxLines={2}>{d.body}</Text>
                            </VStack>
                            <TemporalValue value={d.at} kind="datetime" mode="relative" size="xs" surface="inline" />
                          </HStack>
                        ))}
                      </VStack>
                    </Card>
                  )}
                </>
              )}
            </VStack>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack hAlign="end">
              <Button variant="secondary" label={t("Done")} onClick={onClose} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
