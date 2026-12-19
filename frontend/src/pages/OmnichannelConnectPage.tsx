import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Grid } from "@astryxdesign/core/Grid";
import { HStack, Layout, LayoutContent, LayoutHeader, StackItem, VStack } from "@astryxdesign/core/Layout";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Heading, Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { useState } from "react";
import { type Api, useRead, useSession } from "../host";
import { t } from "../i18n";
import { ExternalIMBridgeDialog, type ExternalIMProvider, externalProviderLabel } from "./ExternalIMBridgeDialog";
import { PageTitle, useGutter } from "./frame";

const PROVIDERS: ExternalIMProvider[] = ["wecom", "feishu", "dingtalk", "webhook"];

export function OmnichannelConnectPage() {
  const gutter = useGutter();
  const session = useSession();
  const overview = useRead<Api.ExternalBridgeOverview>("/v1/ai/im-bridges");
  const [activeProvider, setActiveProvider] = useState<ExternalIMProvider | null>(null);

  const tenant = session?.tenant || "default";
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  const webchatUrl = `${origin}/webchat?tenant=${encodeURIComponent(tenant)}`;
  const tag = "iframe";
  const embedCode = `<${tag} src="${webchatUrl}" width="400" height="640" frameborder="0" allow="microphone"></${tag}>`;

  return (
    <Layout
      height="fill"
      header={
        <LayoutHeader padding={gutter} hasDivider>
          <PageTitle
            title={t("WebChat & IM bridges")}
            actions={
              <HStack gap={2} vAlign="center">
                <Button label={t("Open visitor WebChat")} variant="secondary" size="sm" href={`/webchat?tenant=${encodeURIComponent(tenant)}`} />
                <Button label={t("Configure IM bridge")} variant="primary" size="sm" onClick={() => setActiveProvider("wecom")} />
              </HStack>
            }
          >
            <Text type="body" color="secondary">
              {t("Connect external customer touchpoints — embedded visitor WebChat, WeCom, Feishu, DingTalk and custom webhooks — directly into your unified service channels.")}
            </Text>
          </PageTitle>
        </LayoutHeader>
      }
      content={
        <LayoutContent padding={gutter} role="main">
          <VStack gap={5}>
            <Card padding={4}>
              <VStack gap={3}>
                <HStack justify="between" vAlign="center">
                  <VStack gap={0.5}>
                    <Heading level={3}>{t("Embedded visitor WebChat")}</Heading>
                    <Text type="supporting" color="secondary">
                      {t("Visitors can start live AI-assisted and human-handoff conversations without signing in.")}
                    </Text>
                  </VStack>
                  <Token label={t("Ready")} color="green" size="sm" />
                </HStack>
                <MetadataList columns="single" label={{ position: "start", width: 160 }}>
                  <MetadataListItem label={t("Portal URL")}>
                    <Text type="code">{webchatUrl}</Text>
                  </MetadataListItem>
                </MetadataList>
                <CodeBlock code={embedCode} language="html" title={t("Website embed snippet")} hasCopyButton />
              </VStack>
            </Card>

            <VStack gap={3}>
              <Heading level={3}>{t("External IM bridges")}</Heading>
              {overview.status === "loading" && <Skeleton height={160} />}
              {overview.status === "error" && (
                <Banner status="error" title={t("This list could not be loaded")} description={overview.reason} />
              )}
              <Grid columns={2} gap={3}>
                {PROVIDERS.map((provider) => {
                  const cfg = overview.status === "ready"
                    ? overview.data.bridges.find((item) => item.provider === provider)
                    : undefined;
                  const enabled = Boolean(cfg?.enabled);
                  return (
                    <Card key={provider} padding={4}>
                      <VStack gap={3}>
                        <HStack justify="between" vAlign="center">
                          <Heading level={4}>{externalProviderLabel(provider)}</Heading>
                          <Token
                            label={enabled ? t("Enabled") : t("Not configured")}
                            color={enabled ? "green" : "gray"}
                            size="sm"
                          />
                        </HStack>
                        <Text type="supporting" color="secondary">
                          {cfg?.webhookPath ? `${origin}${cfg.webhookPath}` : t("Bidirectional webhook ingress, AI routing and agent reply bridge.")}
                        </Text>
                        <HStack justify="end">
                          <Button
                            label={t("Configure & simulate")}
                            variant="secondary"
                            size="sm"
                            onClick={() => setActiveProvider(provider)}
                          />
                        </HStack>
                      </VStack>
                    </Card>
                  );
                })}
              </Grid>
            </VStack>
          </VStack>

          {activeProvider && (
            <ExternalIMBridgeDialog
              initialProvider={activeProvider}
              onClose={() => setActiveProvider(null)}
            />
          )}
        </LayoutContent>
      }
    />
  );
}
