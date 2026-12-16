import { MoreMenu } from "@astryxdesign/core/MoreMenu";
import { useToast } from "@astryxdesign/core/Toast";
import { useLayoutEffect, useRef, useState } from "react";
import { HostRefusal, type Api, type Read, reasonOf, request, reread, send, useSession } from "../host";
import { currentSession, requireSession } from "../host/session";
import { t } from "../i18n";
import { usePath } from "../router";
import { isDangerAction, recordSteps, stepIntent, useAct } from "./act";
import type { Described, Step, Values } from "./describe";

function offersFor(described: Described, row: Values, decisions?: Api.RecordAction[]) {
  const { current, offered, more } = recordSteps(described, row, decisions);
  const choices: { key: string; action: Api.Action; verdict: Api.RecordAction; step?: Step }[] = [
    ...offered.map(({ step, verdict }) => ({ key: "step:" + step.transition.name, action: step.action, verdict, step })),
    ...more.map(({ action, verdict }) => ({ key: "action:" + action.schema, action, verdict })),
  ];
  return { current, choices: choices.filter(({ action }) => action.target === described.type && !action.confirmationOnly) };
}

export function useRecordListActions(described: Described | undefined, read: Read<Api.RecordPage>) {
  const act = useAct(described);
  const toast = useToast();
  const session = useSession();
  const path = usePath();
  const opening = useRef(false);
  const [checking, check] = useState(false);
  const scope = useRef<{ path: string; type?: string; read: Read<Api.RecordPage> }>(undefined);
  useLayoutEffect(() => {
    scope.current = { path, type: described?.type, read };
    return () => { scope.current = undefined; };
  }, [path, described?.type, read]);

  function canEditCell(row: Values, key: string) {
    if (!session || !described || read.status !== "ready" || typeof row.id !== "string") return false;
    const action = described.edit;
    const field = described.field(key);
    return Boolean(action && !action.needsApproval && !action.confirmationOnly &&
      field && !field.markings && !field.personal && !field.read?.length && !field.write?.length && described.shows(field, row) &&
      !read.data.liveRestricted?.[row.id]?.includes(key) && read.data.actions?.[row.id]?.some(v => v.schema === action.schema && v.allowed) &&
      !action.payload.some(input => input.name !== key && input.required));
  }

  function actions(row: Values, onDone?: () => void, open?: () => void) {
    if (!session || !described || read.status !== "ready") return null;
    const id = row.id;
    const revision = row.revision;
    if (typeof id !== "string" || !id || typeof revision !== "number" || !Number.isSafeInteger(revision) || revision < 1) return null;
    const type = described.type;
    const decisions = read.data.actions?.[id];
    const { current, choices } = offersFor(described, row, decisions);
    const refusal = (reason: string) => {
      if (reason && currentSession() === session && scope.current?.path === path) toast({ body: reason, type: "error" });
    };
    const ensureVisible = () => {
      requireSession(session);
      const latest = scope.current;
      if (!latest || latest.path !== path || latest.type !== type || latest.read.status !== "ready"
        || !latest.read.data.records.some(raw => (raw as Values).id === id)) {
        throw new Error(t("This action is no longer available."));
      }
    };
    const verdictFor = async (key: string, schema: string) => {
      ensureVisible();
      const fresh = await request<Api.RecordView>(`/v1/records/${encodeURIComponent(type)}/${encodeURIComponent(id)}`, {
        cache: "no-store", headers: { "Cache-Control": "no-cache" },
      });
      ensureVisible();
      if ((fresh.record as { revision?: number } | null)?.revision !== revision) {
        reread();
        throw new Error(t("This action is no longer available."));
      }
      const eligible = offersFor(described, fresh.values ?? {}, fresh.actions).choices.find(choice =>
        choice.key === key && choice.action.schema === schema);
      if (!eligible?.verdict.allowed) {
        reread();
        throw new Error(eligible?.verdict.reason || t("This action is no longer available."));
      }
      return eligible.verdict;
    };
    const record = { id, revision, name: described.name(row, id) };
    const items = choices.filter(({ verdict }) => verdict.allowed).map(({ key, action, step }) => ({
      id: key,
      label: t(step?.transition.title ?? action.title),
      isDisabled: act.busy || checking,
      onClick: async () => {
        if (opening.current) return;
        opening.current = true;
        check(true);
        try {
          const preflight = () => verdictFor(key, action.schema);
          const verdict = await preflight();
          const callbacks = { onRefused: refusal, onDone: action.needsApproval ? undefined : onDone };
          const intent = step ? stepIntent(described, step, current, record, callbacks) : {
            action, ...record, ...callbacks, label: t(action.title), danger: isDangerAction(action), reversible: Boolean(action.reverse),
          };
          act.run({
            ...intent,
            confirm: true,
            prefill: verdict.inputs,
            perform: async (payload) => {
              await preflight();
              ensureVisible();
              try {
                return await send(action, id, payload, revision);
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
      },
    }));
    const edit = described.edit;
    if (open && edit && !edit.confirmationOnly && decisions?.some(v => v.schema === edit.schema && v.allowed)) {
      items.push({
        id: "edit-record", label: t("Edit record"), isDisabled: act.busy || checking, onClick: async () => {
          try { ensureVisible(); open(); } catch (problem) { refusal(reasonOf(problem)); }
        },
      });
    }
    return items.length > 0 ? <MoreMenu label={t("More actions")} items={items} size="sm" alignment="end" /> : null;
  }

  return { actions, canEditCell, dialog: act.element };
}
