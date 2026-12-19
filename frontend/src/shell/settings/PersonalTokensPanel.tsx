import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { EmptyState } from "@astryxdesign/core/EmptyState";
import { Icon } from "@astryxdesign/core/Icon";
import { HStack, VStack } from "@astryxdesign/core/Layout";
import { Skeleton } from "@astryxdesign/core/Skeleton";
import { Text } from "@astryxdesign/core/Text";
import { Token } from "@astryxdesign/core/Token";
import { useToast } from "@astryxdesign/core/Toast";
import { FingerPrintIcon, PlusIcon, TrashIcon } from "@heroicons/react/24/outline";
import { useState } from "react";
import { type Api, reasonOf, request, reread, send, useRead } from "../../host";
import { dateText, t } from "../../i18n";
import { ActionDialog } from "../../pages/ActionDialog";
import { RevealDialog } from "../../pages/RevealDialog";
import { SettingsCard, SettingsRow } from "../../pages/SettingsRows";

export function PersonalTokensPanel() {
  const toast = useToast();
  const tokens = useRead<Api.TokenView[]>("/v1/tokens");
  const catalog = useRead<Api.Action[]>("/v1/actions");
  const [creating, setCreating] = useState(false);
  const [revealed, setRevealed] = useState("");
  const [busyId, setBusyId] = useState("");

  const issueAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "platform.token.issue") : undefined;
  const revokeAction = catalog.status === "ready" ? catalog.data.find((a) => a.schema === "platform.token.revoke") : undefined;

  const handleIssued = async (id: string) => {
    setCreating(false);
    reread();
    try {
      const res = await request<{ secret?: string }>(`/v1/tokens/${encodeURIComponent(id)}/secret`);
      if (res.secret) setRevealed(res.secret);
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    }
  };

  const handleRevoke = async (id: string) => {
    if (!revokeAction || busyId) return;
    setBusyId(id);
    try {
      await send(revokeAction, id, {});
      reread();
      toast({ body: t("Personal token revoked.") });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusyId("");
    }
  };

  return (
    <VStack gap={4}>
      <HStack gap={2} align="center" justify="between">
        <Text type="supporting" color="secondary">
          {t("A personal token lets a CLI, MCP client or integration script act as you within selected permissions.")}
        </Text>
        {issueAction && (
          <Button
            label={t("Issue token")}
            variant="primary"
            size="sm"
            icon={<Icon icon={PlusIcon} size="sm" />}
            onClick={() => setCreating(true)}
          />
        )}
      </HStack>

      {tokens.status === "loading" && <Skeleton height={96} />}
      {tokens.status === "error" && (
        <Banner status="error" title={t("This list could not be loaded")} description={tokens.reason} />
      )}
      {tokens.status === "ready" && tokens.data.length === 0 && (
        <EmptyState
          isCompact
          headingLevel={3}
          title={t("No personal tokens yet")}
          description={t("Issue a token to authenticate scripts, API clients or MCP tools without sharing your password.")}
        />
      )}
      {tokens.status === "ready" && tokens.data.length > 0 && (
        <SettingsCard title={t("Personal tokens")}>
          {tokens.data.map((tok) => {
            const scopeLabel = tok.scopes.length > 0 ? tok.scopes.join(", ") : t("Everything you may do");
            const timeMeta = [
              `${t("Issued")}: ${dateText(tok.issued)}`,
              tok.until ? `${t("Until")}: ${tok.until}` : "",
              tok.lastUsed ? `${t("Last used")}: ${dateText(tok.lastUsed)}` : "",
            ].filter(Boolean).join(" · ");
            return (
              <SettingsRow
                key={tok.id}
                title={tok.label}
                icon={FingerPrintIcon}
                description={`${scopeLabel} · ${timeMeta}`}
                control={
                  <HStack gap={2} align="center">
                    <Token
                      label={tok.expired ? t("Expired") : t("Active")}
                      color={tok.expired ? "gray" : "green"}
                      size="sm"
                    />
                    {revokeAction && !tok.expired && (
                      <Button
                        label={t("Revoke")}
                        variant="ghost"
                        size="sm"
                        icon={<Icon icon={TrashIcon} size="sm" />}
                        isLoading={busyId === tok.id}
                        onClick={() => void handleRevoke(tok.id)}
                      />
                    )}
                  </HStack>
                }
              />
            );
          })}
        </SettingsCard>
      )}

      {creating && issueAction && (
        <ActionDialog
          action={issueAction}
          heading={t("Issue token")}
          confirm={t("Issue token")}
          id={`tok-${crypto.randomUUID().slice(0, 8)}`}
          onClose={() => setCreating(false)}
          onDone={(id) => void handleIssued(id)}
        />
      )}

      {revealed && (
        <RevealDialog
          title={t("Personal token")}
          secret={revealed}
          onClose={() => setRevealed("")}
        />
      )}
    </VStack>
  );
}
