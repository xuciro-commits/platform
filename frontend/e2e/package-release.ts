import { expect, type Page } from "@playwright/test";
import { submit } from "./support";

export const titleField = { name: "title", title: "Title", type: "text", required: true, search: true };

export async function sessionHeaders(page: Page) {
  return page.evaluate(() => {
    const { token, tenant } = JSON.parse(sessionStorage.getItem("platform:session")!) as { token: string; tenant: string };
    return { Authorization: "Bearer " + token, "Platform-Tenant": tenant };
  });
}

export async function hostJSON<T>(page: Page, path: string, data?: unknown, extraHeaders?: Record<string, string>): Promise<T> {
  const headers = { ...(await sessionHeaders(page)), ...extraHeaders };
  const response = data === undefined ? await page.request.get(path, { headers }) : await page.request.post(path, { headers, data });
  expect(response.status(), path + " " + await response.text()).toBe(200);
  return response.json() as Promise<T>;
}

async function readFrozenPackage(page: Page, product: string, version: string) {
  const id = product + "@" + version;
  const answer = await hostJSON<{ record: { descriptor: { id: string; version: string } } }>(page, "/v1/records/build.productversion/" + encodeURIComponent(id));
  expect(answer.record.descriptor).toMatchObject({ id: product, version });
  return Buffer.from(JSON.stringify(answer.record.descriptor));
}

export async function saveProductVersion(page: Page, product: string, version: string, drafts: { kind: string; id: string }[]) {
  const preview = await hostJSON<{ candidateId: string; diagnostic?: string }>(page, "/v1/releases/preview", { drafts });
  expect(preview.diagnostic ?? "").toBe("");
  expect(preview.candidateId).toBeTruthy();
  const id = product + "@" + version;
  await hostJSON(page, "/v1/releases/candidates", { drafts, candidateId: preview.candidateId, key: id });
  await submit(page, "build.productversion.create", "build.productversion", id, { product, version, candidate: preview.candidateId }, 0);
  return readFrozenPackage(page, product, version);
}

export async function frozenPackage(page: Page, project: string, title: string, itemTitle: string) {
  const type = `${project}.item`;
  const version = `${project}@0.1.0`;
  await submit(page, "build.app.create", "build.app", project, { name: project, title }, 0);
  await submit(page, "build.object.create", "build.object", type, { name: "item", project, title: itemTitle, plural: `${itemTitle}s`, display: "title", fields: [titleField] }, 0);
  await submit(page, "build.object.publish", "build.object", type, {}, 1);
  await submit(page, "build.app.edit", "build.app", project, { pages: [type], groups: [{ title: "Workspace", pages: [type] }] }, 1);
  await submit(page, "build.app.publish", "build.app", project, {}, 2);
  await page.goto("/ontology/products?surface=versions");
  await page.getByRole("button", { name: "New", exact: true }).first().click();
  const release = page.getByRole("dialog", { name: "Publish product version", exact: true });
  await release.getByRole("combobox", { name: "Product" }).click();
  await page.getByRole("option", { name: `${title} · Create product`, exact: true }).click();
  await expect(release.getByRole("textbox", { name: "Version" })).toHaveValue("0.1.0");
  await release.getByRole("button", { name: "Publish product version", exact: true }).click();
  await expect(page).toHaveURL((url) => url.pathname.endsWith(`/${encodeURIComponent(version)}`));
  return readFrozenPackage(page, project, "0.1.0");
}
