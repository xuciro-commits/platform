import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { CodeBlock } from "@astryxdesign/core/CodeBlock";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Heading } from "@astryxdesign/core/Text";
import { useState } from "react";
import { useSession } from "../../host";
import { t } from "../../i18n";
import { DevicePairingPanel } from "../../pages/DeviceWidgets";
import { useGutter } from "../../pages/frame";
import { recordList } from "../../pages/RecordList";
import { usePath } from "../../router";

const DevicesRecordList = recordList({
  type: "build.device",
  title: "Devices",
  about: "Shared IoT and physical endpoints connected to this workspace: metering terminals, standby printers, environmental or station sensors, and shopfloor actuators.",
  fields: ["title", "name", "category", "area", "protocol", "lastValue", "state"],
  panels: [
    {
      value: "pairing",
      label: "Pairing & diagnostics",
      render: ({ id, values }) => <DevicePairingPanel id={id} values={values} />,
    },
  ],
});

function DevicesHubPage() {
  const gutter = useGutter();
  const session = useSession();
  const detail = Boolean(usePath().split("/")[3]);
  const [protocolOpen, setProtocolOpen] = useState(false);

  if (detail) return <DevicesRecordList />;

  const origin = typeof window !== "undefined" ? window.location.origin : "";
  const tenant = session?.tenant || "acceptance";
  const claimSample = `curl -X POST "${origin}/v1/devices/claim" \\
  -H "Content-Type: application/json" \\
  -d '{"code":"PAIRING_CODE"}'`;
  const channelSample = `curl -X POST "${origin}/v1/devices/channel" \\
  -H "Authorization: Bearer DEVICE_TOKEN" \\
  -H "X-Platform-Tenant: ${tenant}" \\
  -H "Content-Type: application/json" \\
  -d '{"kind":"signal","value":"42.5","unit":"C","stable":true}'`;

  return (
    <VStack height="100%" gap={0}>
      <HStack paddingInline={gutter} paddingBlockStart={3} gap={2} vAlign="center">
        <StackItem size="fill" />
        <Button label={t("Dispatch queue")} variant="secondary" size="sm" href="/operations/dispatches" />
        <Button label={t("Edge channel protocol")} variant="secondary" size="sm" onClick={() => setProtocolOpen(true)} />
      </HStack>
      <StackItem size="fill">
        <DevicesRecordList />
      </StackItem>

      {protocolOpen && (
        <Dialog isOpen onOpenChange={(next) => !next && setProtocolOpen(false)} width={640}>
          <Layout
            padding={4}
            header={<DialogHeader title={t("Edge channel protocol")} onOpenChange={(next) => !next && setProtocolOpen(false)} />}
            content={
              <LayoutContent>
                <VStack gap={3}>
                  <Card padding={3}>
                    <VStack gap={2}>
                      <Heading level={3}>{t("1. Exchange 3-minute pairing code for independent device token")}</Heading>
                      <CodeBlock code={claimSample} language="bash" hasCopyButton />
                    </VStack>
                  </Card>
                  <Card padding={3}>
                    <VStack gap={2}>
                      <Heading level={3}>{t("2. Poll FIFO standby dispatches & report high-frequency telemetry")}</Heading>
                      <CodeBlock code={channelSample} language="bash" hasCopyButton />
                    </VStack>
                  </Card>
                </VStack>
              </LayoutContent>
            }
            footer={
              <LayoutFooter>
                <HStack justify="end">
                  <Button label={t("Close")} variant="secondary" onClick={() => setProtocolOpen(false)} />
                </HStack>
              </LayoutFooter>
            }
          />
        </Dialog>
      )}
    </VStack>
  );
}

const Entry = Object.assign(DevicesHubPage, { recordType: "build.device" });

export default Entry;
