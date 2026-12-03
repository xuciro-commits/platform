import { type Locator, type Page, expect } from "@playwright/test";
import { packageInput, seedPackageRequest } from "../../scripts/package-fixtures.mjs";
import { submit } from "./support";

export const input = packageInput;

export async function selectPackage(wizard: Locator, name: string, file = false) {
  const entry = input(name);
  if (entry.url && !file) {
    await wizard.getByRole("radio", { name: "HTTPS address", exact: true }).click();
    await wizard.getByRole("textbox", { name: /Package URL/ }).fill(entry.url);
  } else {
    await wizard.locator('input[type="file"]').setInputFiles({ name: entry.id + ".json", mimeType: "application/json", buffer: entry.bytes });
  }
  await wizard.getByRole("textbox", { name: "Expected SHA-256", exact: true }).fill(entry.sha256);
  return entry;
}

export async function packageWizard(page: Page, name: string, file = false) {
  await page.goto("/delivery/marketplace");
  await page.getByRole("button", { name: "More actions", exact: true }).click();
  await page.getByRole("menuitem", { name: "Install from URL or file", exact: true }).click();
  const wizard = page.getByRole("dialog", { name: /Install from URL or file/ });
  const entry = await selectPackage(wizard, name, file);
  await wizard.getByRole("button", { name: "Inspect package", exact: true }).click();
  await expect(wizard.getByText(`${entry.id} · ${entry.version}`, { exact: true })).toBeVisible({ timeout: 30_000 });
  await expect(wizard.getByText(entry.sha256, { exact: true })).toBeVisible();
  return wizard;
}

export async function addToLibrary(wizard: Locator) {
  const addBtn = wizard.getByRole("button", { name: /^(Add to library|Install dependencies and continue)$/ });
  await expect(addBtn).toBeEnabled({ timeout: 30_000 });
  await addBtn.click();
  await expect(wizard.getByRole("button", { name: "Continue", exact: true })).toBeEnabled({ timeout: 120_000 });
}

export async function installInput(page: Page, name: string, action = "Install package", file = false) {
  const wizard = await packageWizard(page, name, file);
  await addToLibrary(wizard);
  await wizard.getByRole("button", { name: "Continue", exact: true }).click();
  const actionBtn = wizard.getByRole("button", { name: action, exact: true });
  await expect(actionBtn).toBeEnabled({ timeout: 30_000 });
  await actionBtn.click();
  await expect(wizard).toBeHidden({ timeout: 120_000 });
}

export async function installPackageDirect(page: Page, name: string) {
  const entry = input(name);
  const req = seedPackageRequest(name);
  const info = await page.evaluate(async ({ id, req }) => {
    const session = JSON.parse(sessionStorage.getItem("platform:session")!);
    const headers = { Authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant, "Content-Type": "application/json" };
    const [inspectRes, pkgsRes] = await Promise.all([
      fetch("/v1/packages/inspect", { method: "POST", headers, body: JSON.stringify(req) }),
      fetch("/v1/packages", { headers }),
    ]);
    const inspected = await inspectRes.json() as { digest?: string; error?: unknown };
    if (!inspectRes.ok || !inspected.digest) throw new Error(`inspect ${id}: ${JSON.stringify(inspected)}`);
    const pkgs = pkgsRes.ok ? await pkgsRes.json() as { descriptor: { id: string }; recordRevision?: number }[] : [];
    return { digest: inspected.digest, pkgs };
  }, { id: entry.id, req });
  void info.pkgs;
  const currentRev = await page.evaluate(async (id) => {
    const session = JSON.parse(sessionStorage.getItem("platform:session")!);
    const headers = { Authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant };
    const res = await fetch(`/v1/records/platform.package/${encodeURIComponent(id)}`, { headers });
    if (!res.ok) return 0;
    const body = await res.json() as { record?: { revision?: number } };
    return body.record?.revision ?? 0;
  }, entry.id);
  const imported = await submit(page, "platform.package.import", "platform.package", entry.id, { id: entry.id, digest: info.digest }, currentRev);
  await submit(page, "platform.package.install", "platform.package", entry.id, { id: entry.id, version: entry.version }, imported.record.revision);
  await expect.poll(async () => page.evaluate(async ({ id, version }) => {
    const session = JSON.parse(sessionStorage.getItem("platform:session")!);
    const headers = { Authorization: `Bearer ${session.token}`, "Platform-Tenant": session.tenant };
    const res = await fetch(`/v1/packages/${encodeURIComponent(id)}/readiness?version=${encodeURIComponent(version)}`, { headers });
    if (!res.ok) return false;
    const data = await res.json() as { ready?: boolean };
    return Boolean(data.ready);
  }, { id: entry.id, version: entry.version }), { timeout: 120_000, intervals: [150, 250, 500] }).toBe(true);
}
