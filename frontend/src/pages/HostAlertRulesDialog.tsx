import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Switch } from "@astryxdesign/core/Switch";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { useState } from "react";
import { type Api, reasonOf, reread, request, useRead } from "../host";
import { t } from "../i18n";

function RuleRow({ tenant, rule }: { tenant: string; rule: Api.AlertRule }) {
  const toast = useToast();
  const [threshold, setThreshold] = useState(String(rule.threshold));
  const [busy, setBusy] = useState(false);

  const save = async (nextThreshold: number, nextEnabled: boolean) => {
    if (busy || Number.isNaN(nextThreshold) || nextThreshold < 0) return;
    setBusy(true);
    try {
      await request<Api.AlertRule[]>(`/v1/host/tenants/${encodeURIComponent(tenant)}/alert-rules`, {
        body: { id: rule.id, threshold: nextThreshold, enabled: nextEnabled, reason: "console rule update" },
      });
      reread();
      toast({ body: t("Alert rule {id} updated.").replace("{id}", rule.id) });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card padding={3}>
      <HStack gap={3} vAlign="center" hAlign="between" wrap="wrap">
        <VStack gap={1}>
          <HStack gap={2} vAlign="center">
            <Text weight="semibold">{t(rule.title)}</Text>
            <Badge variant="neutral" label={rule.unit} />
          </HStack>
          <Text type="supporting" color="secondary">{rule.id}</Text>
        </VStack>
        <HStack gap={2} vAlign="center">
          <TextInput
            label={t("Threshold for {id}").replace("{id}", rule.id)}
            isLabelHidden
            value={threshold}
            onChange={setThreshold}
          />
          <Button
            label={t("Save {id}").replace("{id}", rule.id)}
            variant="secondary"
            size="sm"
            isLoading={busy}
            onClick={() => void save(Number(threshold), rule.enabled)}
          />
          <Switch
            label={t("Enable {id}").replace("{id}", rule.id)}
            isLabelHidden
            value={rule.enabled}
            onChange={(on) => void save(Number(threshold), on)}
          />
        </HStack>
      </HStack>
    </Card>
  );
}

export function HostAlertRulesDialog({ tenant, onClose }: { tenant: string; onClose: () => void }) {
  const read = useRead<Api.AlertRule[]>(`/v1/host/tenants/${encodeURIComponent(tenant)}/alert-rules`);

  return (
    <Dialog isOpen onOpenChange={(open) => !open && onClose()} width={640} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Alert rules for {id}").replace("{id}", tenant)} onOpenChange={(open) => !open && onClose()} />}
        content={
          <LayoutContent>
            <VStack gap={3}>
              <Text type="supporting" color="secondary">
                {t("Alert rules are stored as workspace data. Triggered alerts surface in the console, Operations → Alerts and administrator notifications, and close automatically on recovery.")}
              </Text>
              {read.status === "loading" && [0, 1, 2, 3].map((index) => <Skeleton key={index} height={64} index={index} />)}
              {read.status === "error" && <Banner status="error" title={t("Alert rules could not be loaded")} description={read.reason || t("Reload the page to try again.")} />}
              {read.status === "ready" && read.data.map((rule) => (
                <RuleRow key={rule.id} tenant={tenant} rule={rule} />
              ))}
            </VStack>
          </LayoutContent>
        }
        footer={
          <LayoutFooter>
            <HStack gap={2} vAlign="center">
              <StackItem size="fill" />
              <Button label={t("Close")} variant="secondary" onClick={onClose} />
            </HStack>
          </LayoutFooter>
        }
      />
    </Dialog>
  );
}
