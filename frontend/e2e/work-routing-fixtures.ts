import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";

const subjectNames = ["quality", "production", "boarding"] as const;
const roles = { quality: "reviewer", production: "operator", boarding: "hr" };

export function buildWorkRoutingPackage(scratch: string, server: string, invalid = false) {
  const pkg = join(scratch, invalid ? "invalid" : "package");
  const bin = join(scratch, "pkg");
  const write = (file: string, value: Record<string, unknown>) => {
    const path = join(pkg, file);
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, JSON.stringify(value));
  };
  const app = invalid ? "invalidworkroute" : "workrouting";
  const key = "handle";
  const ref = (kind: string, name: string) => ({ app: "build", kind, name });
  const resource = (name: string) => `${app}.${name}`;
  const artifactName = invalid ? "invalid-work-routing-check.json" : "work-routing-check.json";
  write("package.yaml", {
    id: invalid ? "invalid-work-routing-check" : "work-routing-check", version: "0.1.0", title: "Work routing check", namespace: app, artifact: artifactName,
    listing: { stage: "test", source: { ecosystem: "platform", app: "fixtures", relation: "original" } },
    roots: [ref("app", app)],
  });
  write("applications/queue.yaml", {
    name: app, title: "Work routing check", icon: "clipboard-document-check",
    pages: subjectNames.map(resource), resources: subjectNames.map((name) => ref("object", resource(name))),
  });
  for (const name of subjectNames) {
    const role = roles[name];
    write(`objects/${name}/object.yaml`, {
      namespace: app, name, title: name, plural: name + " items", display: "title", actions: ["send", "finish"],
      fields: [{ name: "title", title: "Title", type: "text", required: true, sourceType: "user-input" }, { name: "owner", title: "Owner", type: "member" }],
      access: [
        { role: "dispatcher", read: "all", create: true },
        { role, read: "all" },
        { role: "observer", read: "all" },
      ],
      states: [
        { name: "new", title: "Draft" }, { name: "pending", title: "Pending" }, { name: "done", title: "Done" },
      ],
    });
    write(`objects/${name}/actions/send.yaml`, {
      title: "Send to next handler", from: ["new"], roles: ["dispatcher"],
      transaction: { steps: [
        { target: "$subject", set: { state: "'pending'" } },
        { name: "assign", work: {
          dispatch: true, key, title: "Handle " + name, body: "Open the original record and verify the result.",
          next: ["finish"], ...(name === "quality" ? { member: "owner" } : { role }),
        } },
      ] },
    });
    write(`objects/${name}/actions/finish.yaml`, {
      title: "Accept business result", from: ["pending"], roles: [role],
      transaction: { steps: [
        { target: "$subject", set: { state: "'done'" } },
        ...(invalid && name === "production" ? [] : [{ name: "close", work: { dispatch: true, key, close: true } }]),
      ] },
    });
  }
  const options = { cwd: server, env: { ...process.env, GOTOOLCHAIN: "auto" }, stdio: "pipe" as const };
  execFileSync("go", ["build", "-o", bin, "./cmd/pkg"], options);
  execFileSync(bin, ["lock", pkg], options);
  execFileSync(bin, ["check", "-install=false", pkg], options);
  const artifact = join(scratch, artifactName);
  execFileSync(bin, ["build", "-o", artifact, pkg], options);
  const bytes = readFileSync(artifact);
  return { bytes, sha256: "sha256:" + createHash("sha256").update(bytes).digest("hex") };
}
