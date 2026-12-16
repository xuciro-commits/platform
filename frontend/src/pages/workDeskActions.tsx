import { Button } from "@astryxdesign/core/Button";
import { InfoTip } from "@astryxdesign/core/InfoTip";
import { HStack } from "@astryxdesign/core/Layout";
import { useToast } from "@astryxdesign/core/Toast";
import { useState } from "react";
import { HostRefusal, type Api, reasonOf, request, reread, send, useSession } from "../host";
import { requireSession } from "../host/session";
import { t } from "../i18n";
import { isDangerAction, recordSteps, stepIntent, useAct } from "./act";
import type { Described, Step } from "./describe";
import { isForwardChoice } from "./recordListActions";
import { plain, present } from "./values";

export type Choice = { key: string; action: Api.Action; verdict: Api.RecordAction; step?: Step };
type RawValues = Record<string, unknown>;
type RefLabels = Record<string, Record<string, string>>;

const toneOrder = ["success", "info", "neutral", "warning", "danger"];
const noisyFieldName = /^(?:email|phone|mobile|tel|fax|website|url|avatar|logo|icon|position|idx|seq)$/i;

export function offers(described: Described, row: RawValues, decisions?: Api.RecordAction[]): { current: string; choices: Choice[] } {
  const { current, offered, more } = recordSteps(described, row, decisions);
  const choices: Choice[] = [
    ...offered.map(({ step, verdict }) => ({ key: "step:" + step.transition.name, action: step.action, verdict, step })),
    ...more.map(({ action, verdict }) => ({ key: "action:" + action.schema, action, verdict })),
  ];
  return { current, choices: choices.filter(({ action }) => action.target === described.type && !action.confirmationOnly) };
}

export function pickLead(described: Described, current: string, choices: Choice[]) {
  const allowed = choices.filter((choice) => choice.verdict.allowed && isForwardChoice(described, current, choice));
  return allowed.reduce<Choice | undefined>((best, entry) => {
    if (!best) return entry;
    const rankOf = (item: Choice) => {
      if (!item.step) return 10;
      const to = item.step.transition.to[0];
      const tone = described.lifecycle?.states.find((s) => s.name === to)?.tone ?? "neutral";
      const idx = toneOrder.indexOf(tone);
      return idx < 0 ? 5 : idx;
    };
    return rankOf(entry) < rankOf(best) ? entry : best;
  }, undefined);
}

export function pickBlocked(described: Described, current: string, choices: Choice[]) {
  return choices.find(
    (choice) =>
      !choice.verdict.allowed &&
      Boolean(choice.verdict.reason) &&
      isForwardChoice(described, current, choice) &&
      (!choice.step || !current || choice.step.transition.from.includes(current)),
  );
}

export function trimSentenceEnd(text: string): string {
  return text.trim().replace(/[。.;；，,]+$/g, "");
}

export function summarizeRecord(described: Described, row: RawValues, refs?: RefLabels): string {
  const skip = new Set(["id", "revision", "changed", "created", described.entity.display, described.lifecycle?.field ?? ""]);
  const parts: string[] = [];
  for (const field of described.entity.fields) {
    if (parts.length >= 4 || skip.has(field.name) || field.type === "attachment" || field.type === "boolean") continue;
    if (noisyFieldName.test(field.name)) continue;
    if (field.type === "integer" && parts.length >= 2 && /count$/i.test(field.name)) continue;
    const raw = plain(row[field.name]);
    if (raw == null || raw === "" || raw === false) continue;
    const text = (field.type === "reference" || field.type === "member")
      ? (refs?.[field.name]?.[String(raw)] ?? "")
      : present(field, row[field.name]);
    const clean = trimSentenceEnd(text);
    if (clean) parts.push(`${t(field.title)}: ${clean}`);
  }
  return parts.join(" · ");
}

export function ApprovalRowActions({
  approvalId,
  itemTitle,
  view,
  catalog,
  onFailure,
}: {
  approvalId: string;
  itemTitle: string;
  view: Api.RecordView;
  catalog: Api.Action[];
  onFailure: (msg: string) => void;
}) {
  const session = useSession();
  const runner = useAct();
  const [checking, setChecking] = useState(false);
  const revision = (view.record as { revision?: number } | null)?.revision ?? 0;
  const values = view.values ?? {};
  const decisions = catalog.filter(
    (action) => action.target === "work.approval" && !action.new && view.actions?.some((entry) => entry.schema === action.schema && entry.allowed),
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
        onRefused: onFailure,
        onDone: reread,
        perform: async (payload) => {
          requireSession(session);
          const verify = await request<Api.RecordView>(`/v1/records/work.approval/${encodeURIComponent(approvalId)}`, {
            cache: "no-store",
            headers: { "Cache-Control": "no-cache" },
          });
          if (((verify.record as { revision?: number } | null)?.revision ?? 0) !== revision) {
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
}: {
  described: Described;
  id: string;
  view: Api.RecordView;
}) {
  const session = useSession();
  const toast = useToast();
  const act = useAct(described);
  const [checking, setChecking] = useState(false);
  const revision = (view.record as { revision?: number } | null)?.revision ?? 0;
  const values = view.values ?? {};
  const title = described.name(values, id);
  const { current, choices } = offers(described, values, view.actions);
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

  if (!lead && !blocked?.verdict.reason) return null;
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
