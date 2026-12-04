import { Badge } from "@astryxdesign/core/Badge";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { HStack, Layout, LayoutContent, LayoutFooter, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Switch } from "@astryxdesign/core/Switch";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { useToast } from "@astryxdesign/core/Toast";
import { useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";

function WorkspaceRuleRow({ rule, action }: { rule: Api.AlertRule; action?: Api.Action }) {
  const toast = useToast();
  const [threshold, setThreshold] = useState(String(rule.threshold));
  const [windowSeconds, setWindowSeconds] = useState(String(rule.windowSeconds ?? 0));
  const [busy, setBusy] = useState(false);
  const parsedThreshold = Number(threshold);
  const parsedWindow = Number(windowSeconds);
  const invalid = threshold.trim() === "" || Number.isNaN(parsedThreshold) || parsedThreshold < 0
    || ((rule.windowSeconds ?? 0) > 0 && (windowSeconds.trim() === "" || Number.isNaN(parsedWindow) || parsedWindow < 0));

  const save = async (nextThreshold: number, nextWindow: number, nextEnabled: boolean) => {
    if (!action || busy || Number.isNaN(nextThreshold) || nextThreshold < 0 || Number.isNaN(nextWindow) || nextWindow < 0) {
      return;
    }
    setBusy(true);
    try {
      await send(action, rule.id, {
        kind: rule.kind,
        title: rule.title,
        threshold: nextThreshold,
        unit: rule.unit,
        windowSeconds: Math.trunc(nextWindow),
        enabled: nextEnabled,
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
          <Text type="supporting" color="secondary">
            {rule.id}
          </Text>
        </VStack>
        <HStack gap={2} vAlign="center" wrap="wrap">
          <TextInput
            size="sm"
            width={96}
            label={t("Threshold for {id}").replace("{id}", rule.id)}
            isLabelHidden
            value={threshold}
            status={threshold.trim() === "" || Number.isNaN(parsedThreshold) || parsedThreshold < 0 ? { type: "error" } : undefined}
            isDisabled={!action || busy}
            onChange={setThreshold}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !event.nativeEvent.isComposing && !invalid) {
                event.preventDefault();
                void save(parsedThreshold, parsedWindow, rule.enabled);
              }
            }}
          />
          {(rule.windowSeconds ?? 0) > 0 && (
            <TextInput
              size="sm"
              width={96}
              label={t("Window (s)")}
              isLabelHidden
              value={windowSeconds}
              status={windowSeconds.trim() === "" || Number.isNaN(parsedWindow) || parsedWindow < 0 ? { type: "error" } : undefined}
              isDisabled={!action || busy}
              onChange={setWindowSeconds}
              onKeyDown={(event) => {
                if (event.key === "Enter" && !event.nativeEvent.isComposing && !invalid) {
                  event.preventDefault();
                  void save(parsedThreshold, parsedWindow, rule.enabled);
                }
              }}
            />
          )}
          <Button
            label={t("Save {id}").replace("{id}", rule.id)}
            variant="secondary"
            size="sm"
            isLoading={busy}
            isDisabled={!action || invalid}
            onClick={() => void save(parsedThreshold, parsedWindow, rule.enabled)}
          />
          <Switch
            label={t("Enable {id}").replace("{id}", rule.id)}
            isLabelHidden
            value={rule.enabled}
            isDisabled={!action || busy}
            onChange={(on) => void save(Number(threshold), Number(windowSeconds), on)}
          />
        </HStack>
      </HStack>
    </Card>
  );
}

export function WorkspaceAlertRulesDialog({ onClose }: { onClose: () => void }) {
  const read = useRead<Api.AlertRule[]>("/v1/monitoring/alert-rules");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const action = catalog.status === "ready" ? catalog.data.find((candidate) => candidate.schema === "monitoring.alertrule.set") : undefined;

  return (
    <Dialog isOpen onOpenChange={(open) => !open && onClose()} width={680} purpose="form">
      <Layout
        height="fill"
        padding={4}
        header={<DialogHeader title={t("Alert rules")} onOpenChange={(open) => !open && onClose()} />}
        content={
          <LayoutContent>
            <VStack gap={3}>
              <Text type="supporting" color="secondary">
                {t("Alert rules are stored as workspace data. Triggered alerts surface in the console, Operations → Alerts and administrator notifications, and close automatically on recovery.")}
              </Text>
              {read.status === "loading" && [0, 1, 2, 3].map((index) => <Skeleton key={index} height={64} index={index} />)}
              {(read.status === "error" || read.status === "refused") && (
                <Banner status="error" title={t("Alert rules could not be loaded")} description={read.reason || t("Reload the page to try again.")} endContent={<Button label={t("Retry")} variant="ghost" size="sm" onClick={reread} />} />
              )}
              {read.status === "ready" && read.data.length === 0 && (
                <EmptyState isCompact headingLevel={3} title={t("Nothing here yet")} />
              )}
              {read.status === "ready" &&
                read.data.map((rule) => <WorkspaceRuleRow key={rule.id} rule={rule} action={action} />)}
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
