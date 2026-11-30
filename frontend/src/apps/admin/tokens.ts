import type { Api } from "../../host";
import { t } from "../../i18n";
import { listPage } from "../../pages/ListEntry";

export default listPage<Api.TokenView[], Api.TokenView>({
  title: "Personal tokens",
  about: "A personal token lets a script or integration act as you, within the permissions you name, until a day. Its secret is shown once.",
  read: "/v1/tokens",
  rows: (answer) => answer,
  id: (token) => token.id,
  columns: [
    { key: "label", header: "Token", text: (token) => token.label },
    { key: "state", header: "State", width: 120, text: (token) => (token.expired ? t("Expired") : t("Active")), value: (token) => (token.expired ? "expired" : "active"), dot: (token) => (token.expired ? "neutral" : "success") },
    { key: "scopes", header: "Permissions", kind: "code", text: (token) => token.scopes.join(", ") || t("Everything you may do") },
    { key: "until", header: "Until", width: 140, kind: "date", text: (token) => token.until ?? "" },
    { key: "issued", header: "Issued", width: 140, kind: "time", text: (token) => token.issued },
    { key: "used", header: "Last used", width: 140, kind: "time", text: (token) => token.lastUsed ?? "" },
  ],
  createLabel: "Issue token",
  actions: {
    create: "platform.token.issue",
    reveal: (id) => `/v1/tokens/${encodeURIComponent(id)}/secret`,
    row: () => [{ schema: "platform.token.revoke" }],
  },
});
