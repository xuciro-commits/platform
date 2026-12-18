import { Button } from "@astryxdesign/core/Button";
import { InfoTip } from "@astryxdesign/core/InfoTip";
import { HStack } from "@astryxdesign/core/Layout";
import { MoreMenu } from "@astryxdesign/core/MoreMenu";
import { useToast } from "@astryxdesign/core/Toast";
import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { HostRefusal, type Api, type Read, reasonOf, request, reread, send, useRead, useReads, useSession } from "../host";
import { currentSession, requireSession } from "../host/session";
import { t } from "../i18n";
import { usePath } from "../router";
import { isDangerAction, recordSteps, stepIntent, useAct } from "./act";
import type { Described, Step, Values } from "./describe";
import type { RowActionSignal } from "./listModel";
import { QuickCompleteToggle, resolveQuickCompletion } from "./quickComplete";

type Choice = { key: string; action: Api.Action; verdict: Api.RecordAction; step?: Step };

const nonForwardSchema = /(?:^|[._-])(?:archive|unarchive|reopen|restore|cancel|void|clone|duplicate)(?:$|[._-])/i;
const closedStateKey = /^(?:archived|cancelled|canceled|closed|rejected|voided)$/i;

export function offers(described: Described, row: Values, decisions?: Api.RecordAction[]) {
  const { current, offered, more } = recordSteps(described, row, decisions);
  const choices: Choice[] = [
    ...offered.map(({ step, verdict }) => ({ key: "step:" + step.transition.name, action: step.action, verdict, step })),
    ...more.map(({ action, verdict }) => ({ key: "action:" + action.schema, action, verdict })),
  ];
  return { current, choices: choices.filter(({ action }) => action.target === described.type && !action.confirmationOnly) };
}

export function isForwardChoice(described: Described, current: string, choice: Choice): boolean {
  if (choice.action.schema === described.edit?.schema) return false;
  if (isDangerAction(choice.action) || nonForwardSchema.test(choice.action.schema)) return false;
  if (choice.step && described.lifecycle) {
    const to = choice.step.transition.to[0] ?? "";
    if (closedStateKey.test(to)) return false;
    const states = described.lifecycle.states;
    const fromIdx = states.findIndex((s) => s.name === current);
    const toIdx = states.findIndex((s) => s.name === to);
    if (toIdx === 0 && fromIdx > 0) return false;
  }
  return true;
}

function orderedChoices(described: Described, choices: Choice[]) {
  const declared = (described.entity.view as { inbox?: { next?: unknown } } | undefined)?.inbox?.next;
  if (!Array.isArray(declared)) return [];
  return declared.flatMap((name) => {
    if (typeof name !== "string" || !name) return [];
    return choices.find(({ step, action }) => action.schema !== described.edit?.schema &&
      (step?.transition.name === name || action.schema === described.type + "." + name)) ?? [];
  });
}

export function pickLead(described: Described, current: string, choices: Choice[]) {
  const allowed = choices.filter((choice) => choice.verdict.allowed);
  const declared = orderedChoices(described, allowed)[0];
  if (declared) return declared;
  const forward = allowed.filter((choice) => isForwardChoice(described, current, choice));
  return forward.length === 1 ? forward[0] : undefined;
}

export function pickBlocked(described: Described, current: string, choices: Choice[]) {
  const refused = choices.filter((choice) => !choice.verdict.allowed && Boolean(choice.verdict.reason));
  const declared = orderedChoices(described, refused)[0];
  if (declared) return declared;
  const forward = refused.filter((choice) => isForwardChoice(described, current, choice));
  return forward.length === 1 ? forward[0] : undefined;
}

type PendingApproval = { id: string; revision: number; title: string; target: string; action: Api.Action };

export function useRecordListActions(described: Described | undefined, read: Read<Api.RecordPage>, enabled: boolean) {
  const act = useAct(described);
  const approvalAct = useAct();
  const toast = useToast();
  const session = useSession();
  const path = usePath();
  const opening = useRef(false);
  const [checking, check] = useState(false);
  const todoRead = useRead<Api.InboxListPage>(session && enabled && described ? "/v1/inbox/items?" + new URLSearchParams({ tab: "todo", limit: "100", object: described.type }) : null);
  const catalogRead = useRead<Api.Action[]>(session && enabled && described ? "/v1/actions" : null);

  const approvalIds = useMemo(() => {
    if (todoRead.status !== "ready") return [];
    return todoRead.data.items.flatMap((item) =>
      item.open && item.task?.ref?.startsWith("work.approval/") ? [item.task.ref.slice("work.approval/".length)] : [],
    );
  }, [todoRead]);

  const approvalReads = useReads<Api.RecordView>(
    approvalIds.map((id) => `/v1/records/work.approval/${encodeURIComponent(id)}`),
  );

  const approvalsByTarget = useMemo(() => {
    const map = new Map<string, PendingApproval>();
    if (!described || approvalReads.status !== "ready" || catalogRead.status !== "ready") return map;
    const approveAction = catalogRead.data.find((candidate) => candidate.schema === "work.approval.approve");
    if (!approveAction) return map;
    approvalReads.data.forEach((view, idx) => {
      const approvalId = approvalIds[idx];
      const values = view.values ?? {};
      const target = typeof values.target === "string" ? values.target : "";
      const revision = (view.record as { revision?: number } | null)?.revision ?? 0;
      const canApprove = view.actions?.some((entry) => entry.schema === approveAction.schema && entry.allowed);
      if (approvalId && target.startsWith(described.type + "/") && revision > 0 && canApprove) {
        map.set(target.slice(described.type.length + 1), {
          id: approvalId,
          revision,
          title: String(values.title ?? t("Approval")),
          target,
          action: approveAction,
        });
      }
    });
    return map;
  }, [described, approvalReads, approvalIds, catalogRead]);

  const todoRecordIds = useMemo(() => {
    const ids = new Set<string>();
    if (!described || todoRead.status !== "ready") return ids;
    const prefix = described.type + "/";
    for (const item of todoRead.data.items) {
      if (!item.open) continue;
      if (item.record?.type === described.type && item.record.id) ids.add(item.record.id);
      else if (item.ref?.startsWith(prefix)) ids.add(item.ref.slice(prefix.length));
    }
    for (const id of approvalsByTarget.keys()) ids.add(id);
    return ids;
  }, [described, todoRead, approvalsByTarget]);

  const scope = useRef<{ path: string; type?: string; read: Read<Api.RecordPage> }>(undefined);
  useLayoutEffect(() => {
    scope.current = { path, type: described?.type, read };
    return () => { scope.current = undefined; };
  }, [path, described?.type, read]);

  const refusal = (reason: string) => {
    if (reason && currentSession() === session && scope.current?.path === path) toast({ body: reason, type: "error" });
  };

  function canEditCell(row: Values, key: string) {
    if (!session || !described || read.status !== "ready" || typeof row.id !== "string") return false;
    const action = described.edit;
    const field = described.field(key);
    return Boolean(action && !action.needsApproval && !action.confirmationOnly &&
      field && !field.markings && !field.personal && !field.read?.length && !field.write?.length && described.shows(field, row) &&
      !read.data.liveRestricted?.[row.id]?.includes(key) && read.data.actions?.[row.id]?.some(v => v.schema === action.schema && v.allowed) &&
      !action.payload.some(input => input.name !== key && input.required));
  }

  function rowSignal(row: Values): RowActionSignal | undefined {
    if (!session || !described || read.status !== "ready" || typeof row.id !== "string" || !row.id) return undefined;
    const id = row.id;
    const state = described.state(row);
    const tone = String(state?.tone ?? "");
    const decisions = read.data.actions?.[id];
    const { current, choices } = offers(described, row, decisions);
    const lead = pickLead(described, current, choices);
    const approval = approvalsByTarget.get(id);
    const inTodo = todoRecordIds.has(id);
    const blocked = inTodo && !lead ? pickBlocked(described, current, choices) : undefined;
    const urgency = approval ? 25 : inTodo ? 18 : tone === "danger" ? 3 : tone === "warning" ? 2 : tone === "info" ? 1 : 0;
    const needsMe = Boolean(approval || inTodo);
    const primaryLabel = approval ? t(approval.action.title) : lead ? t(lead.step?.transition.title ?? lead.action.title) : undefined;
    return {
      urgency,
      needsMe,
      blockedReason: blocked?.verdict.reason,
      primaryLabel,
    };
  }

  function ensureVisible(type: string, id: string) {
    requireSession(session);
    const latest = scope.current;
    if (!latest || latest.path !== path || latest.type !== type || latest.read.status !== "ready"
      || !latest.read.data.records.some(raw => (raw as Values).id === id)) {
      throw new Error(t("This action is no longer available."));
    }
  }

  async function verdictFor(type: string, id: string, revision: number, key: string, schema: string) {
    if (!described) throw new Error(t("This action is no longer available."));
    ensureVisible(type, id);
    const fresh = await request<Api.RecordView>(`/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(id)}`, {
      cache: "no-store", headers: { "Cache-Control": "no-cache" },
    });
    ensureVisible(type, id);
    if ((fresh.record as { revision?: number } | null)?.revision !== revision) {
      reread();
      throw new Error(t("This action is no longer available."));
    }
    const eligible = offers(described, fresh.values ?? {}, fresh.actions).choices.find(choice =>
      choice.key === key && choice.action.schema === schema);
    if (!eligible?.verdict.allowed) {
      reread();
      throw new Error(eligible?.verdict.reason || t("This action is no longer available."));
    }
    return eligible.verdict;
  }

  function runChoice(row: Values, current: string, choice: Choice, onDone?: () => void) {
    if (!described || opening.current) return;
    const id = String(row.id);
    const revision = Number(row.revision);
    const type = described.type;
    const record = { id, revision, name: described.name(row, id) };
    opening.current = true;
    check(true);
    void (async () => {
      try {
        const preflight = () => verdictFor(type, id, revision, choice.key, choice.action.schema);
        const verdict = await preflight();
        const callbacks = { onRefused: refusal, onDone: choice.action.needsApproval ? undefined : onDone };
        const intent = choice.step ? stepIntent(described, choice.step, current, record, callbacks) : {
          action: choice.action, ...record, ...callbacks, label: t(choice.action.title), danger: isDangerAction(choice.action), reversible: Boolean(choice.action.reverse),
        };
        act.run({
          ...intent,
          confirm: true,
          prefill: verdict.inputs,
          perform: async (payload) => {
            await preflight();
            ensureVisible(type, id);
            try {
              return await send(choice.action, id, payload, revision);
            } catch (problem) {
              if (problem instanceof HostRefusal && (problem.status === 409 || problem.reasonCode === "stale_revision")) reread();
              throw problem;
            }
          },
        });
      } catch (problem) {
        refusal(reasonOf(problem));
      } finally {
        opening.current = false;
        check(false);
      }
    })();
  }

  function runApproval(approval: PendingApproval, onDone?: () => void) {
    if (opening.current) return;
    opening.current = true;
    check(true);
    void (async () => {
      try {
        requireSession(session);
        const fresh = await request<Api.RecordView>(`/v1/records/work.approval/${encodeURIComponent(approval.id)}`, {
          cache: "no-store", headers: { "Cache-Control": "no-cache" },
        });
        const freshRev = (fresh.record as { revision?: number } | null)?.revision ?? 0;
        const allowed = fresh.actions?.some((entry) => entry.schema === approval.action.schema && entry.allowed);
        if (!allowed || freshRev < 1) {
          reread();
          throw new Error(t("This action is no longer available."));
        }
        approvalAct.run({
          action: approval.action,
          id: approval.id,
          revision: freshRev,
          label: t(approval.action.title),
          name: approval.title,
          reversible: Boolean(approval.action.reverse),
          danger: isDangerAction(approval.action),
          onRefused: refusal,
          onDone: () => {
            reread();
            onDone?.();
          },
        });
      } catch (problem) {
        refusal(reasonOf(problem));
      } finally {
        opening.current = false;
        check(false);
      }
    })();
  }

  function primaryAction(row: Values, onDone?: () => void) {
    if (!session || !described || read.status !== "ready") return null;
    const id = row.id;
    const revision = row.revision;
    if (typeof id !== "string" || !id || typeof revision !== "number" || !Number.isSafeInteger(revision) || revision < 1) return null;
    const approval = approvalsByTarget.get(id);
    if (approval) {
      return (
        <Button
          size="sm"
          variant="secondary"
          label={t(approval.action.title)}
          isDisabled={act.busy || approvalAct.busy || checking}
          onClick={() => runApproval(approval, onDone)}
        />
      );
    }
    const decisions = read.data.actions?.[id];
    const { current, choices } = offers(described, row, decisions);
    const lead = pickLead(described, current, choices);
    const blocked = todoRecordIds.has(id) && !lead ? pickBlocked(described, current, choices) : undefined;
    const signal = rowSignal(row);
    const showLead = Boolean(lead && signal?.needsMe);
    if (!showLead && !blocked) return null;
    const blockedTitle = blocked ? t(blocked.step?.transition.title ?? blocked.action.title) : "";
    return (
      <HStack gap={1} vAlign="center">
        {showLead && lead && (
          <Button
            size="sm"
            variant="secondary"
            label={t(lead.step?.transition.title ?? lead.action.title)}
            isDisabled={act.busy || approvalAct.busy || checking}
            onClick={() => runChoice(row, current, lead, onDone)}
          />
        )}
        {!showLead && blocked?.verdict.reason && (
          <InfoTip label={`${t("Why unavailable")} · ${blockedTitle}`} content={blocked.verdict.reason} />
        )}
      </HStack>
    );
  }

  function actions(row: Values, onDone?: () => void, open?: () => void) {
    if (!session || !described || read.status !== "ready") return null;
    const id = row.id;
    const revision = row.revision;
    if (typeof id !== "string" || !id || typeof revision !== "number" || !Number.isSafeInteger(revision) || revision < 1) return null;
    const type = described.type;
    const decisions = read.data.actions?.[id];
    const { current, choices } = offers(described, row, decisions);
    const items = choices.filter(({ verdict }) => verdict.allowed).map((choice) => ({
      id: choice.key,
      label: t(choice.step?.transition.title ?? choice.action.title),
      isDisabled: act.busy || approvalAct.busy || checking,
      onClick: () => runChoice(row, current, choice, onDone),
    }));
    const edit = described.edit;
    if (open && edit && !edit.confirmationOnly && decisions?.some(v => v.schema === edit.schema && v.allowed)) {
      items.push({
        id: "edit-record", label: t("Edit record"), isDisabled: act.busy || approvalAct.busy || checking, onClick: async () => {
          try { ensureVisible(type, id); open(); } catch (problem) { refusal(reasonOf(problem)); }
        },
      });
    }
    const handSide = primaryAction(row, onDone);
    const menu = items.length > 0 ? <MoreMenu label={t("More actions")} items={items} size="sm" alignment="end" /> : null;
    if (!handSide && !menu) return null;
    if (!handSide) return menu;
    return (
      <HStack gap={1} vAlign="center" hAlign="end">
        {handSide}
        {menu}
      </HStack>
    );
  }

  function quickToggle(row: Values) {
    if (!session || !described || read.status !== "ready") return undefined;
    const id = typeof row.id === "string" ? row.id : "";
    const revision = typeof row.revision === "number" ? row.revision : 0;
    if (!id || revision < 1) return undefined;
    const spec = resolveQuickCompletion(described, row, read.data.actions?.[id]);
    if (!spec) return undefined;
    return { done: spec.done, node: <QuickCompleteToggle spec={spec} id={id} revision={revision} /> };
  }

  return {
    actions,
    primaryAction,
    quickToggle,
    rowSignal,
    canEditCell,
    dialog: (
      <>
        {act.element}
        {approvalAct.element}
      </>
    ),
  };
}
