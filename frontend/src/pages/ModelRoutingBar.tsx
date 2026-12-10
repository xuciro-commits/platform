import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { HStack, StackItem, VStack } from "@astryxdesign/core/Layout";
import { Selector } from "@astryxdesign/core/Selector";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import { Text } from "@astryxdesign/core/Text";
import { useToast } from "@astryxdesign/core/Toast";
import { Token } from "@astryxdesign/core/Token";
import { borderVars, colorVars, radiusVars, spacingVars } from "@astryxdesign/core/theme/tokens.stylex";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type Api, reasonOf, reread, send, useRead } from "../host";
import { t } from "../i18n";

const styles = stylex.create({
  grid: {
    display: "grid",
    gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))",
    gap: spacingVars["--spacing-3"],
  },
  slotCard: {
    padding: spacingVars["--spacing-3"],
    borderRadius: radiusVars["--radius-element"],
    borderWidth: borderVars["--border-width"],
    borderStyle: "solid",
    borderColor: colorVars["--color-border"],
    backgroundColor: colorVars["--color-background-body"],
  },
});

const INHERIT_VALUE = "__inherit__";

function layerColor(layer: string): "blue" | "purple" | "green" | undefined {
  if (layer === "L0") return "green";
  if (layer === "L1") return "blue";
  if (layer === "L2") return "purple";
  return undefined;
}

export function ModelRoutingBar() {
  const toast = useToast();
  const routing = useRead<Api.AIRoutingMatrix>("/v1/ai/routing");
  const actions = useRead<Api.Action[]>("/v1/actions");
  const [busySlot, setBusySlot] = useState("");
  const [failure, setFailure] = useState("");

  if (routing.status !== "ready") return null;
  const setAction = actions.status === "ready" ? actions.data.find((a) => a.schema === "platform.setting.set") : undefined;
  const slots = routing.data.slots ?? [];
  if (slots.length === 0) return null;

  const updateSlot = async (settingId: string, nextValue: string) => {
    if (!setAction || busySlot) return;
    setBusySlot(settingId);
    setFailure("");
    try {
      const clean = nextValue === INHERIT_VALUE ? "" : nextValue;
      await send(setAction, settingId, { value: clean });
      reread();
      toast({ body: t("Model routing updated.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusySlot("");
    }
  };

  const missingRecommended = slots.some(
    (s) =>
      !s.effective &&
      s.compatible.length > 0 &&
      (s.slot === "generation" || s.slot === "voice-live-asr" || s.slot === "voice-tts"),
  );

  const autoAssign = async () => {
    if (!setAction || busySlot) return;
    setBusySlot("__auto__");
    setFailure("");
    try {
      for (const s of slots) {
        if (s.configured || s.compatible.length === 0) continue;
        if (s.slot === "generation" || s.slot === "voice-live-asr" || s.slot === "voice-tts") {
          await send(setAction, s.setting, { value: s.compatible[0] });
        }
        if (s.slot === "fallback" && s.compatible.length > 1) {
          await send(setAction, s.setting, { value: s.compatible[1] });
        }
      }
      reread();
      toast({ body: t("Recommended model routing applied.") });
    } catch (problem) {
      setFailure(reasonOf(problem));
    } finally {
      setBusySlot("");
    }
  };

  return (
    <Card padding={3}>
      <VStack gap={3}>
        <HStack gap={2} vAlign="center" hAlign="between" wrap="wrap">
          <VStack gap={0.5}>
            <HStack gap={1.5} vAlign="center">
              <Text type="body" weight="semibold">{t("Tiered AI orchestration")}</Text>
              <Token size="sm" color={routing.data.ready ? "green" : undefined} label={routing.data.ready ? t("Ready") : t("Needs default model")} />
            </HStack>
            <Text type="supporting" color="secondary">
              {t("Bind models by responsibility tier: L0 voice media, L1 zero-thinking gatekeeper, L2 execution & failover, and L3 post-session proofreading.")}
            </Text>
          </VStack>
          {setAction && missingRecommended && (
            <Button
              size="sm"
              variant="primary"
              label={t("Auto-assign recommended slots")}
              isLoading={busySlot === "__auto__"}
              onClick={() => void autoAssign()}
            />
          )}
        </HStack>

        {failure && <Banner status="error" title={t("Not saved")} description={failure} />}

        <VStack xstyle={styles.grid}>
          {slots.map((slot) => {
            const canInherit = slot.slot === "conversation-router" || slot.slot === "voice-post-asr" || slot.slot === "voice-summary" || slot.slot === "fallback" || slot.slot === "voice-tts";
            const inheritLabel =
              slot.slot === "conversation-router" || slot.slot === "voice-summary"
                ? t("Inherit L2 brain")
                : slot.slot === "voice-post-asr"
                  ? t("Inherit L0 live ASR")
                  : t("None");
            const options = [
              ...(canInherit ? [{ value: INHERIT_VALUE, label: slot.inherited && slot.effective ? `${inheritLabel} (${slot.effective})` : inheritLabel }] : []),
              ...slot.compatible.map((m) => ({ value: m, label: m })),
            ];
            const currentVal = slot.configured || (canInherit ? INHERIT_VALUE : "");
            return (
              <VStack key={slot.slot} gap={2} xstyle={styles.slotCard}>
                <HStack gap={1.5} vAlign="center" hAlign="between">
                  <HStack gap={1.5} vAlign="center">
                    <Token size="sm" color={layerColor(slot.layer)} label={slot.layer} />
                    <Text type="body" weight="medium">{slot.title}</Text>
                  </HStack>
                  {slot.effective && (
                    <HStack gap={1} vAlign="center">
                      <StatusDot
                        variant={slot.providerOnline ? "success" : "warning"}
                        label={slot.providerOnline ? t("Online") : t("Degraded")}
                      />
                    </HStack>
                  )}
                </HStack>
                <Text type="supporting" color="secondary" maxLines={2}>{slot.description}</Text>
                {setAction ? (
                  <StackItem>
                    <Selector
                      label={slot.title}
                      isLabelHidden
                      options={options}
                      value={currentVal}
                      placeholder={slot.compatible.length === 0 ? t("Enable a compatible model below") : t("Choose a model")}
                      isDisabled={Boolean(busySlot) || (slot.compatible.length === 0 && !slot.configured)}
                      onChange={(val) => void updateSlot(slot.setting, val)}
                    />
                  </StackItem>
                ) : (
                  <Text type="code" color="secondary">{slot.effective || t("Not configured")}</Text>
                )}
                {slot.policy && <Text type="supporting" color="secondary">{slot.policy}</Text>}
              </VStack>
            );
          })}
        </VStack>
      </VStack>
    </Card>
  );
}
