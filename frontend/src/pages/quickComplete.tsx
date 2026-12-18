import { Icon } from "@astryxdesign/core/Icon";
import { IconButton } from "@astryxdesign/core/IconButton";
import { HStack } from "@astryxdesign/core/Layout";
import { useToast } from "@astryxdesign/core/Toast";
import { colorVars } from "@astryxdesign/core/theme/tokens.stylex";
import { CheckCircleIcon } from "@heroicons/react/24/outline";
import { CheckCircleIcon as CheckCircleSolidIcon } from "@heroicons/react/24/solid";
import * as stylex from "@stylexjs/stylex";
import { useState } from "react";
import { type Api, reasonOf, request, reread, send } from "../host";
import { t } from "../i18n";
import { isDangerAction } from "./act";
import type { Described, Values } from "./describe";
import { enterable } from "./fieldRules";

const DONE_STATES = new Set(["done", "completed", "resolved"]);
const COMPLETE_VERB_RE = /(?:^|[._-])(?:complete|resolve|finish)(?:$|[._-])/i;
const REOPEN_VERB_RE = /(?:^|[._-])(?:reopen|uncomplete)(?:$|[._-])/i;

const styles = stylex.create({
  slot: {
    flexShrink: 0,
  },
  idleIcon: {
    color: colorVars["--color-text-secondary"],
    opacity: 0.72,
  },
});

export type QuickCompletionSpec = {
  done: boolean;
  action: Api.Action;
  label: string;
};

export function resolveQuickCompletion(
  described: Described | undefined,
  row: Values,
  decisions?: Api.RecordAction[],
): QuickCompletionSpec | undefined {
  const lifecycle = described?.lifecycle;
  if (!described || !lifecycle || lifecycle.states.length < 2) return undefined;
  const hasReopenTransition = described.steps.some(({ transition }) => REOPEN_VERB_RE.test(transition.schema));
  const hasCompleteTransition = described.steps.some(
    ({ transition }) => COMPLETE_VERB_RE.test(transition.schema) && transition.to.some((s) => DONE_STATES.has(s)),
  );
  if (!hasCompleteTransition && !hasReopenTransition) return undefined;

  const current = String(row[lifecycle.field] ?? "");
  const isDone = DONE_STATES.has(current);

  const canRun = (action: Api.Action) => {
    if (action.needsApproval || action.confirmationOnly || action.ask || isDangerAction(action)) return false;
    if (action.payload.some((param) => param.required && enterable(param))) return false;
    if (decisions) return decisions.some((d) => d.schema === action.schema && d.allowed);
    return true;
  };

  if (!isDone) {
    for (const { transition, action } of described.steps) {
      if (!transition.from.includes(current)) continue;
      if (!transition.to.some((target) => DONE_STATES.has(target)) || !COMPLETE_VERB_RE.test(transition.schema)) continue;
      if (canRun(action)) {
        return { done: false, action, label: t(action.title || "Mark complete") };
      }
    }
    return undefined;
  }

  for (const { transition, action } of described.steps) {
    if (!transition.from.includes(current) || !REOPEN_VERB_RE.test(transition.schema)) continue;
    if (canRun(action)) {
      return { done: true, action, label: t(action.title || "Reopen") };
    }
  }
  return undefined;
}

export function QuickCompleteToggle({
  spec,
  id,
  revision,
}: {
  spec: QuickCompletionSpec;
  id: string;
  revision?: number;
}) {
  const toast = useToast();
  const [busy, setBusy] = useState(false);

  const handleToggle = async () => {
    if (busy || !id) return;
    setBusy(true);
    try {
      let effectiveRevision = revision;
      if (!effectiveRevision || effectiveRevision < 1) {
        const current = await request<Api.RecordView>(
          `/v1/records/${spec.action.target}/${encodeURIComponent(id)}`,
        );
        effectiveRevision = (current.record as { revision?: number } | undefined)?.revision ?? 1;
      }
      await send(spec.action, id, {}, effectiveRevision);
      reread();
    } catch (problem) {
      toast({ body: reasonOf(problem), type: "error" });
    } finally {
      setBusy(false);
    }
  };

  return (
    <HStack
      xstyle={styles.slot}
      onClick={(event) => event.stopPropagation()}
      onPointerDown={(event) => event.stopPropagation()}
    >
      <IconButton
        variant="ghost"
        size="sm"
        label={spec.label}
        tooltip={spec.label}
        isDisabled={busy}
        icon={
          spec.done ? (
            <Icon icon={CheckCircleSolidIcon} size="sm" color="success" />
          ) : (
            <HStack xstyle={styles.idleIcon}>
              <Icon icon={CheckCircleIcon} size="sm" />
            </HStack>
          )
        }
        onClick={(event) => {
          event.stopPropagation();
          void handleToggle();
        }}
      />
    </HStack>
  );
}
