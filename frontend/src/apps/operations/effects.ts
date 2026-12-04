import type { Api } from "../../host";
import { t } from "../../i18n";
import type { RowAction } from "../../pages/ListEntry";
import { listPage } from "../../pages/ListEntry";

const states: Record<string, { label: () => string; dot: "success" | "warning" | "error" | "neutral" }> = {
  pending: { label: () => t("Queued"), dot: "neutral" },
  retrying: { label: () => t("Retrying"), dot: "warning" },
  held: { label: () => t("Held for approval"), dot: "warning" },
  unknown: { label: () => t("Outcome unknown"), dot: "warning" },
  delivered: { label: () => t("Delivered"), dot: "success" },
  compensated: { label: () => t("Compensated"), dot: "success" },
  failed: { label: () => t("Failed"), dot: "error" },
  rejected: { label: () => t("Rejected"), dot: "error" },
  discarded: { label: () => t("Discarded"), dot: "neutral" },
};
const stateOf = (effect: Api.Effect) => states[effect.state]?.label() ?? effect.state;

function offers(effect: Api.Effect): RowAction[] {
  switch (effect.state) {
    case "held": return [{ schema: "platform.effect.approve" }, { schema: "platform.effect.discard" }];
    case "unknown": return [{ schema: "platform.effect.resolve" }];
    case "failed":
    case "rejected": return [{ schema: "platform.effect.retry" }];
    case "pending": return effect.endpoint === "platform/operation" ? [{ schema: "platform.effect.discard" }] : [{ schema: "platform.effect.send" }, { schema: "platform.effect.discard" }];
    case "retrying": return [{ schema: "platform.effect.discard" }];
    default: return [];
  }
}

export default listPage<Api.Effect[], Api.Effect>({
  title: "Effects",
  about: "An effect is a message the workspace sends outside after a change is accepted: a webhook, a mail, a call to a connected system. Held ones wait for a person; unknown ones need checked evidence.",
  read: "/v1/effects",
  rows: (answer) => answer,
  id: (effect) => effect.id,
  columns: [
    { key: "event", header: "Event", kind: "code", text: (effect) => effect.event },
    { key: "state", header: "State", width: 130, text: stateOf, value: (effect) => effect.state, dot: (effect) => states[effect.state]?.dot ?? "neutral" },
    { key: "endpoint", header: "Endpoint", width: 160, kind: "code", text: (effect) => effect.endpoint },
    { key: "target", header: "Target", kind: "code", text: (effect) => effect.target },
    { key: "attempts", header: "Attempts", width: 100, kind: "number", text: (effect) => String(effect.attempts), value: (effect) => effect.attempts },
    { key: "at", header: "Caused", width: 140, kind: "time", text: (effect) => effect.at },
    { key: "due", header: "Next attempt", width: 140, kind: "time", hiddenByDefault: true, text: (effect) => effect.due ?? "" },
    { key: "error", header: "Error", hiddenByDefault: true, text: (effect) => effect.publicMessage ?? effect.error ?? "" },
  ],
  groups: [
    { key: "state", label: "State", of: stateOf },
    { key: "endpoint", label: "Endpoint", of: (effect) => effect.endpoint },
  ],
  actions: { row: offers },
});
