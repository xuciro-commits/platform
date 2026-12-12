#!/usr/bin/env node
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import http from "node:http";
import net from "node:net";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const workDir = join(root, ".build/frontend-host-live");
mkdirSync(workDir, { recursive: true });

function findFreePort(startPort, host = "127.0.0.1") {
  return new Promise((resolvePort, reject) => {
    const tryPort = (p) => {
      const srv = net.createServer();
      srv.once("error", () => {
        if (p > startPort + 50) reject(new Error("no free port"));
        else tryPort(p + 1);
      });
      srv.listen(p, host, () => {
        const chosen = srv.address().port;
        srv.close(() => resolvePort(chosen));
      });
    };
    tryPort(startPort);
  });
}

function runAsync(cmd, args, opts) {
  return new Promise((resolveRun, reject) => {
    const child = spawn(cmd, args, { ...opts, stdio: "inherit" });
    child.on("error", reject);
    child.on("exit", (code, sig) => {
      if (code === 0) resolveRun();
      else reject(new Error(`${cmd} ${args.join(" ")} exited ${code ?? sig}`));
    });
  });
}

const httpGet = (host, port, path) =>
  new Promise((resolveReq, reject) => {
    const req = http.get({ host, port, path, timeout: 5000 }, (res) => {
      let body = "";
      res.setEncoding("utf8");
      res.on("data", (c) => {
        body += c;
      });
      res.on("end", () => resolveReq({ status: res.statusCode ?? 0, body }));
    });
    req.on("error", reject);
    req.on("timeout", () => {
      req.destroy(new Error("timeout"));
    });
  });

const env = {
  ...process.env,
  PATH: `/opt/homebrew/bin:/usr/local/bin:${process.env.PATH ?? ""}`,
};

const bin = join(workDir, "platform-server");
if (!existsSync(bin)) {
  await runAsync("go", ["build", "-o", bin, "./cmd/platform-server"], {
    cwd: join(root, "capabilities/server"),
    env,
  });
}

const HOST_PORT = Number(process.env.PORTAL_HOST_PORT || (await findFreePort(18525, "127.0.0.1")));
const WEB_PORT = Number(process.env.PORTAL_WEB_PORT || (await findFreePort(8500, "127.0.0.1")));

const tenantsRaw = JSON.parse(readFileSync(join(root, "scripts/frontend-tenants.json"), "utf8"));
const acceptanceOnly = tenantsRaw
  .filter((t) => t.id === "acceptance")
  .map((t) => ({ ...t, settings: { ...t.settings, name: t.name } }));
const tenantsPath = join(workDir, `tenants-${HOST_PORT}.json`);
writeFileSync(tenantsPath, JSON.stringify(acceptanceOnly, null, 2));

const tokenKey = randomBytes(32).toString("hex");
let serverProc = null;
let webProc = null;
const stopAll = () => {
  try { serverProc?.kill("SIGKILL"); } catch {}
  try { webProc?.kill("SIGKILL"); } catch {}
};
process.on("SIGINT", () => { stopAll(); process.exit(0); });
process.on("SIGTERM", () => { stopAll(); process.exit(0); });

const hostOrigin = ["http:", "", `127.0.0.1:${HOST_PORT}`].join("/");
const webOrigin = ["http:", "", `127.0.0.1:${WEB_PORT}`].join("/");

try {
  serverProc = spawn(
    bin,
    [
      "-addr",
      `127.0.0.1:${HOST_PORT}`,
      "-web",
      join(root, "frontend/dist"),
      "-tenants",
      tenantsPath,
      "-host-admins",
      "admin,root",
      "-allow-loopback-packages",
      "-allow-private-outbound",
    ],
    {
      cwd: join(root, "capabilities/server"),
      env: {
        ...env,
        PLATFORM_PACKAGES_DIR: "",
        PLATFORM_PERSONAL_TOKEN_KEY: tokenKey,
      },
      stdio: "inherit",
    },
  );

  webProc = spawn(
    "pnpm",
    ["--dir", "frontend", "exec", "vite", "--port", String(WEB_PORT), "--host", "127.0.0.1"],
    {
      cwd: root,
      env: {
        ...env,
        PLATFORM_HOST: hostOrigin,
        PLATFORM_TRUNK_PAGE_PORT: String(WEB_PORT),
      },
      stdio: "inherit",
    },
  );

  for (let i = 0; i < 100; i += 1) {
    const health = await httpGet("127.0.0.1", HOST_PORT, "/healthz").catch(() => null);
    if (health && health.status === 200) break;
    await new Promise((r) => setTimeout(r, 150));
  }

  await runAsync(
    "node",
    ["scripts/package-fixtures.mjs", "--lazy", "--", "node", "scripts/frontend-seed.mjs"],
    {
      cwd: root,
      env: {
        ...env,
        PLATFORM_HOST: hostOrigin,
        PLATFORM_SEED_TENANTS: "acceptance",
        PLATFORM_ACCEPTANCE_CRM: "1",
      },
    },
  );

  console.log(`\nPortal & Knowledge Base ready:\n  Vite HMR: ${webOrigin}/welcome\n  Docs:     ${webOrigin}/docs\n  Go Host:  ${hostOrigin}/welcome\n`);
  await new Promise((r) => serverProc.on("close", r));
} catch (err) {
  stopAll();
  throw err;
}
