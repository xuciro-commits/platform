import type { Api } from "./contract";
import { request } from "./request";
import { canCompose, compileView } from "./viewPlan";
import { t } from "../i18n";

export async function generateView(body: Api.ChatRequest, fields: Api.FieldInfo[], signal: AbortSignal) {
  if (!fields.some(canCompose)) throw new Error(t("No available fields"));
  const answer = await request<Api.ChatAnswer>("/v1/ai/chat", { body, signal });
  const result = compileView(answer, body, fields);
  switch (result) {
    case "empty": throw new Error(t("The model returned no content. Your layout is unchanged."));
    case "incomplete": throw new Error(t("The model response was incomplete. Your layout is unchanged."));
    case "invalid": throw new Error(t("The model returned an invalid layout. Your layout is unchanged."));
    case "unsupported": throw new Error(t("The model used unavailable fields or unsupported blocks. Your layout is unchanged."));
    default: return result;
  }
}
