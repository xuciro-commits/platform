import { execFileSync, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { once } from "node:events";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer, request as httpRequest } from "node:http";
import { createServer as createTcpServer, type AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { type Page, expect } from "@playwright/test";
import { input } from "./package-inputs";

type Listing = { id: string; title: string; kind: "application" | "master-data"; stage: string; industries: string[]; capabilities: string[] };

export const sha = (bytes: Buffer) => "sha256:" + createHash("sha256").update(bytes).digest("hex");

export async function serveCatalog(title: string, listings: Listing[]) {
  const entries = listings.map((listing) => ({ listing, entry: input(listing.id) }));
  const catalog = JSON.stringify({
    version: 1,
    title,
    packages: entries.map(({ listing: { id, title, kind, stage, industries, capabilities }, entry }) => ({
      id, version: entry.version, title, kind, url: `./${id}.json`, sha256: sha(entry.bytes), listing: { stage, industries, capabilities },
    })),
  });
  const files = new Map(entries.map(({ listing, entry }) => [`/${listing.id}.json`, entry.bytes]));
  const server = createServer((req, res) => {
    const body = req.url === "/catalog.json" ? catalog : files.get(req.url ?? "");
    if (body === undefined) res.writeHead(404).end();
    else res.writeHead(200, { "content-type": "application/json" }).end(body);
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}/catalog.json`, close: () => server.close() };
}

export async function mailboxCode(page: Page, email: string) {
  const res = await page.request.get(`/v1/dev/mailbox?to=${encodeURIComponent(email)}`);
  expect(res.ok()).toBe(true);
  const letters = (await res.json()) as { text: string }[];
  expect(letters.length).toBeGreaterThan(0);
  const code = letters.at(-1)?.text.match(/\b(\d{6})\b/)?.[1];
  expect(code).toBeTruthy();
  return code!;
}

export async function verifyByMailbox(page: Page, email: string, code = () => mailboxCode(page, email)) {
  await page.getByRole("textbox", { name: "Work email", exact: true }).fill(email);
  await page.getByRole("button", { name: "Send verification code", exact: true }).click();
  await expect(page.getByRole("textbox", { name: "Verification code", exact: true })).toBeVisible();
  await page.getByRole("textbox", { name: "Verification code", exact: true }).fill(await code());
  await page.getByRole("button", { name: "Verify and continue", exact: true }).click();
}

export async function createBlankWorkspace(page: Page, name: string, id: string) {
  await expect(page.getByRole("heading", { level: 1, name: "Create workspace", exact: true })).toBeVisible();
  await page.getByRole("textbox", { name: /^Workspace name/ }).fill(name);
  await page.getByRole("textbox", { name: "Workspace URL", exact: true }).fill(id);
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await page.getByRole("radio", { name: "Blank workspace", exact: true }).click();
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await page.getByRole("button", { name: "Create workspace", exact: true }).click();
  await expect(page.getByRole("button", { name: "Account", exact: true })).toBeVisible();
}

export async function createWorkspace(page: Page, name: string, id: string, packageLabel: RegExp, digest: string) {
  await expect(page.getByRole("heading", { level: 1, name: "Create workspace", exact: true })).toBeVisible();
  await page.getByRole("textbox", { name: /^Workspace name/ }).fill(name);
  await page.getByRole("textbox", { name: "Workspace URL", exact: true }).fill(id);
  await page.getByRole("combobox", { name: "Default language", exact: true }).click();
  await page.getByRole("option", { name: "English", exact: true }).click();
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await expect(page.getByRole("radio", { name: packageLabel })).toBeChecked();
  await page.getByRole("button", { name: "Continue", exact: true }).click();
  await expect(page.getByText(digest, { exact: true })).toBeVisible({ timeout: 30_000 });
  await expect(page.getByText(/salesmanager/)).toBeVisible();
  await expect(page.getByText(/party ·/)).toBeVisible();
  await page.getByRole("button", { name: "Create workspace", exact: true }).click();
  await expect(page.getByRole("link", { name: "CRM", exact: true }).first()).toBeVisible({ timeout: 60_000 });
}

export async function startSmtpSink() {
  const mail = smtpSink();
  const port = await new Promise<number>((resolve) => mail.server.listen(0, "127.0.0.1", () => resolve((mail.server.address() as AddressInfo).port)));
  return { port, letters: mail.letters, close: () => new Promise<void>((resolve) => mail.server.close(() => resolve())) };
}

function smtpSink() {
  const letters: string[] = [];
  const server = createTcpServer((sock) => {
    let buf = "";
    let data: string | null = null;
    sock.write("220 localhost ESMTP\r\n");
    sock.on("data", (chunk) => {
      buf += chunk.toString("utf8");
      while (true) {
        if (data !== null) {
          const end = buf.indexOf("\r\n.\r\n");
          if (end < 0) return;
          letters.push(data + buf.slice(0, end));
          buf = buf.slice(end + 5);
          data = null;
          sock.write("250 OK\r\n");
          continue;
        }
        const nl = buf.indexOf("\r\n");
        if (nl < 0) return;
        const line = buf.slice(0, nl).toUpperCase();
        buf = buf.slice(nl + 2);
        if (line.startsWith("EHLO") || line.startsWith("HELO")) sock.write("250 localhost\r\n");
        else if (line === "DATA") { data = ""; sock.write("354 Start mail input\r\n"); }
        else if (line === "QUIT") { sock.write("221 Bye\r\n"); sock.end(); return; }
        else sock.write("250 OK\r\n");
      }
    });
  });
  return { letters, server };
}

async function freePort() {
  return new Promise<number>((resolve) => {
    const s = createServer();
    s.listen(0, "127.0.0.1", () => {
      const port = (s.address() as AddressInfo).port;
      s.close(() => resolve(port));
    });
  });
}

export async function startSecondHost(frontendURL: string) {
  const work = mkdtempSync(join(tmpdir(), "platform-trunk-hostb-"));
  const mail = smtpSink();
  const mailPort = await new Promise<number>((resolve) => mail.server.listen(0, "127.0.0.1", () => resolve((mail.server.address() as AddressInfo).port)));
  const apiPort = await freePort();
  const bin = process.env.PLATFORM_TRUNK_BIN ?? join(process.env.PLATFORM_TRUNK_WORK!, "platform-server");
  const env = {
    PATH: process.env.PATH,
    HOME: process.env.HOME,
    TMPDIR: process.env.TMPDIR,
    PLATFORM_CREDENTIAL_KEY: "33".repeat(32),
    PLATFORM_PERSONAL_TOKEN_KEY: "44".repeat(32),
    PLATFORM_SMTP_URL: `smtp://127.0.0.1:${mailPort}`,
    PLATFORM_SMTP_ALLOW_PRIVATE: "1",
  };
  execFileSync(bin, ["-profile", "lightweight", "-data", work, "-idp-new-key"], { env, stdio: "pipe" });
  let log = "";
  const proc = spawn(bin, ["-addr", `127.0.0.1:${apiPort}`, "-profile", "lightweight", "-data", work, "-allow-loopback-packages", "-allow-private-outbound"], { stdio: ["ignore", "pipe", "pipe"], env });
  proc.stdout?.on("data", (d) => { log += String(d); });
  proc.stderr?.on("data", (d) => { log += String(d); });
  const stop = async () => {
    proxy.close();
    mail.server.close();
    if (proc.exitCode === null) {
      const exited = once(proc, "exit");
      proc.kill("SIGTERM");
      await Promise.race([exited, new Promise((r) => setTimeout(r, 5000))]);
    }
    rmSync(work, { recursive: true, force: true });
  };
  const vite = new URL(frontendURL);
  const proxy = createServer((req, res) => {
    const url = req.url ?? "/";
    const api = /^\/(auth|v1|healthz|mcp|autoloop)(\/|$|\?)/.test(url);
    const upstream = httpRequest(
      { hostname: api ? "127.0.0.1" : vite.hostname, port: api ? apiPort : Number(vite.port), path: url, method: req.method, headers: api ? req.headers : { ...req.headers, host: vite.host } },
      (up) => { res.writeHead(up.statusCode ?? 502, up.headers); up.pipe(res); },
    );
    upstream.on("error", () => { if (!res.headersSent) res.writeHead(502); res.end(); });
    req.pipe(upstream);
  });
  const deadline = Date.now() + 30_000;
  let ready = false;
  while (!ready && Date.now() < deadline && proc.exitCode === null) {
    ready = await fetch(`http://127.0.0.1:${apiPort}/healthz`).then((r) => r.ok, () => false);
    if (!ready) await new Promise((r) => setTimeout(r, 100));
  }
  if (!ready) {
    await stop();
    throw new Error(`Host B failed to start (exit=${proc.exitCode}): ${log}`);
  }
  const proxyPort = await new Promise<number>((resolve) => proxy.listen(0, "127.0.0.1", () => resolve((proxy.address() as AddressInfo).port)));
  return { baseURL: `http://localhost:${proxyPort}`, api: `http://127.0.0.1:${apiPort}`, letters: mail.letters, stop };
}

export async function screencast(page: Page, out: string | undefined) {
  if (!out) return async () => 0;
  const frames = mkdtempSync(join(tmpdir(), "gate-frames-"));
  let count = 0;
  await page.setViewportSize({ width: 1280, height: 800 });
  mkdirSync(frames, { recursive: true });
  const cdp = await page.context().newCDPSession(page);
  let stopped: Promise<number> | undefined;
  cdp.on("Page.screencastFrame", ({ data, sessionId }) => {
    if (stopped) return;
    count += 1;
    writeFileSync(join(frames, `frame-${String(count).padStart(5, "0")}.jpg`), Buffer.from(data, "base64"));
    void cdp.send("Page.screencastFrameAck", { sessionId }).catch(() => {});
  });
  await cdp.send("Page.startScreencast", { format: "jpeg", quality: 80, maxWidth: 1280, maxHeight: 800, everyNthFrame: 1 });
  return () => stopped ??= (async () => {
    await cdp.send("Page.stopScreencast").catch(() => {});
    if (count > 0) {
      execFileSync("ffmpeg", ["-y", "-framerate", "10", "-i", join(frames, "frame-%05d.jpg"), "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", out], { stdio: "ignore" });
    }
    rmSync(frames, { recursive: true, force: true });
    return count;
  })();
}
