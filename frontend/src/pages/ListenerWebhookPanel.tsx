import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { MetadataList, MetadataListItem } from "@astryxdesign/core/MetadataList";
import { VStack } from "@astryxdesign/core/Layout";
import { Heading, Text } from "@astryxdesign/core/Text";
import { useSession } from "../host";
import { t } from "../i18n";

export function ListenerWebhookPanel({ id, values }: { id: string; values: Record<string, unknown> }) {
  const session = useSession();
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  const tenant = session?.tenant || "acceptance";
  const pathSlug = String(values.path || values.name || id);
  const fullUrl = `${origin}/v1/listeners/${encodeURIComponent(pathSlug)}`;
  const curlSnippet = `curl -X POST "${fullUrl}" \
  -H "X-Platform-Tenant: ${tenant}" \
  -H "X-Listener-Secret: YOUR_LISTENER_SECRET" \
  -H "Content-Type: application/json" \
  -d '{"id":"evt-001","status":"completed"}'`;

  return (
    <Card padding={4}>
      <VStack gap={3}>
        <Heading level={3}>{t("Inbound webhook ingress")}</Heading>
        <MetadataList columns="single" label={{ position: "start", width: 160 }}>
          <MetadataListItem label={t("Webhook URL")}>
            <Text type="code">{fullUrl}</Text>
          </MetadataListItem>
        </MetadataList>
        <CodeBlock code={curlSnippet} language="bash" title={t("Sample webhook delivery")} hasCopyButton />
      </VStack>
    </Card>
  );
}
