import { Button } from "@astryxdesign/core/Button";
import { InfoTip } from "@astryxdesign/core/InfoTip";
import { HStack } from "@astryxdesign/core/Layout";
import { useToast } from "@astryxdesign/core/Toast";
import { useState } from "react";
import { HostRefusal, type Api, reasonOf, request, reread, send, useSession } from "../host";
import { requireSession } from "../host/session";
import { t } from "../i18n";
import { isDangerAction, stepIntent, useAct } from "./act";
import type { Described } from "./describe";
import { offers, pickBlocked, pickLead } from "./recordListActions";

export function trimSentenceEnd(text: string): string {
  return text.trim().replace(/[。.;；，,]+$/g, "");
}

export function ApprovalRowActions({
  approvalId,
  itemTitle,
  view,
  catalog,
  resultHref,
  onFailure,
}: {
  approvalId: string;
  itemTitle: string;
  view: Api.RecordView;
  catalog: Api.Action[];
  resultHref?: string;
  onFailure: (msg: string) => void;
}) {
  const session = useSession();
  const runner = useAct();
  const [checking, setChecking] = useState(false);
  const revision = (view.record as { revision?: number } | null)?.revision ?? 0;
  const values = view.values ?? {};
  const decisions = catalog.filter(
    (action) => (action.schema === "work.approval.approve" || action.schema === "work.approval.reject") && view.actions?.some((entry) => entry.schema === action.schema && entry.allowed),
  );
  if (decisions.length === 0) return null;

  const trigger = async (action: Api.Action) => {
    if (!session || checking) return;
    setChecking(true);
    onFailure("");
    try {
      requireSession(session);
      const fresh = await request<Api.RecordView>(`/v1/records/work.approval/${encodeURIComponent(approvalId)}`, {
        cache: "no-store",
        headers: { "Cache-Control": "no-cache" },
      });
      const freshRev = (fresh.record as { revision?: number } | null)?.revision ?? 0;
      const allowed = fresh.actions?.some((entry) => entry.schema === action.schema && entry.allowed);
      if (freshRev !== revision || !allowed) {
        reread();
        throw new Error(t("This action is no longer available."));
      }
      runner.run({
        action,
        id: approvalId,
        revision,
        label: t(action.title),
        name: String(values.title ?? itemTitle),
        reversible: Boolean(action.reverse),
        danger: isDangerAction(action),
        resultHref,
        onRefused: onFailure,
        onDone: reread,
        perform: async (payload) => {
          requireSession(session);
          const verify = await request<Api.RecordView>(`/v1/records/work.approval/${encodeURIComponent(approvalId)}`, {
            cache: "no-store",
            headers: { "Cache-Control": "no-cache" },
          });
          if (((verify.record as { revision?: number } | null)?.revision ?? 0) !== revision ||
            !verify.actions?.some((entry) => entry.schema === action.schema && entry.allowed)) {
            reread();
            throw new Error(t("This action is no longer available."));
          }
          return send(action, approvalId, payload, revision);
        },
      });
    } catch (problem) {
      onFailure(reasonOf(problem));
    } finally {
      setChecking(false);
    }
  };

  return (
    <HStack gap={1} hAlign="end" vAlign="center">
      {decisions.map((action) => (
        <Button
          key={action.schema}
          size="sm"
          variant={action.schema === "work.approval.approve" ? "secondary" : "ghost"}
          label={t(action.title)}
          isDisabled={runner.busy || checking}
          onClick={() => void trigger(action)}
        />
      ))}
      {runner.element}
    </HStack>
  );
}

export function RecordTodoActions({
  described,
  id,
  view,
  resultHref,
  allowedActions,
}: {
  described: Described;
  id: string;
  view: Api.RecordView;
  resultHref: string;
  allowedActions?: readonly string[];
}) {
  const session = useSession();
  const toast = useToast();
  const act = useAct(described);
  const [checking, setChecking] = useState(false);
  const revision = (view.record as { revision?: number } | null)?.revision ?? 0;
  const values = view.values ?? {};
  const title = described.name(values, id);
  const { current, choices: all } = offers(described, values, view.actions);
  const choices = allowedActions ? all.filter((choice) => allowedActions.includes(choice.action.schema)) : all;
  const lead = pickLead(described, current, choices);
  const blocked = !lead ? pickBlocked(described, current, choices) : undefined;

  const triggerLead = async () => {
    if (!lead || !session || checking || revision < 1) return;
    setChecking(true);
    try {
      requireSession(session);
      const fresh = await request<Api.RecordView>(`/v1/records/${encodeURIComponent(described.type)}/${encodeURIComponent(id)}`, {
        cache: "no-store",
        headers: { "Cache-Control": "no-cache" },
      });
      const freshRevision = (fresh.record as { revision?: number } | null)?.revision ?? 0;
      if (freshRevision !== revision) {
        reread();
        throw new Error(t("This action is no longer available."));
      }
      const eligible = offers(described, fresh.values ?? {}, fresh.actions).choices.find(
        (c) => c.key === lead.key && c.action.schema === lead.action.schema,
      );
      if (!eligible?.verdict.allowed) {
        reread();
        throw new Error(eligible?.verdict.reason || t("This action is no longer available."));
      }
      const record = { id, revision, name: title };
      const callbacks = {
        onRefused: (msg: string) => { if (msg) toast({ body: msg, type: "error" }); },
        onDone: reread,
      };
      const intent = lead.step
        ? stepIntent(described, lead.step, current, record, callbacks)
        : {
            action: lead.action,
            ...record,
            ...callbacks,
            label: t(lead.action.title),
            danger: isDangerAction(lead.action),
            reversible: Boolean(lead.action.reverse),
          };
      act.run({
        ...intent,
        confirm: true,
        resultHref,
        prefill: eligible.verdict.inputs,
        perform: async (payload) => {
          requireSession(session);
          const verify = await request<Api.RecordView>(`/v1/records/${encodeURIComponent(described.type)}/${encodeURIComponent(id)}`, {
            cache: "no-store",
            headers: { "Cache-Control": "no-cache" },
          });
          if ((verify.record as { revision?: number } | null)?.revision !== revision) {
            reread();
            throw new Error(t("This action is no longer available."));
          }
          try {
            return await send(lead.action, id, payload, revision);
          } catch (problem) {
            if (problem instanceof HostRefusal && (problem.status === 409 || problem.reasonCode === "stale_revision")) reread();
            throw problem;
          }
        },
      });
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setChecking(false);
    }
  };

  if (!lead && !blocked?.verdict.reason) return <Button size="sm" variant="ghost" label={t("Open record")} href={resultHref} />;
  return (
    <HStack gap={1} hAlign="end" vAlign="center">
      {lead && (
        <Button
          size="sm"
          variant="secondary"
          label={t(lead.step?.transition.title ?? lead.action.title)}
          isDisabled={act.busy || checking}
          onClick={() => void triggerLead()}
        />
      )}
      {!lead && blocked?.verdict.reason && (
        <InfoTip
          label={`${t("Why unavailable")} · ${t(blocked.step?.transition.title ?? blocked.action.title)}`}
          content={blocked.verdict.reason}
        />
      )}
      {act.element}
    </HStack>
  );
}
