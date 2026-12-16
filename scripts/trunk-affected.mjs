#!/usr/bin/env node
import { execFileSync } from "node:child_process";
import { readdirSync } from "node:fs";
import { resolve } from "node:path";

const root = resolve(new URL("..", import.meta.url).pathname);
const specs = readdirSync(resolve(root, "frontend/e2e"))
  .filter((name) => name.endsWith(".spec.ts"))
  .map((name) => name.replace(/\.spec\.ts$/, ""))
  .sort();

const ALL = "all";
const rules = [
  [/^capabilities\/field\/.*\.go$/, ["stage15-field-gate"]],
  [/^(docs|study|idea|\.github)\//, []],
  [/\.md$/, []],
  [/^\.(githooks|claude|grepai|codegraph)\//, []],
  [/^Makefile$/, []],
  [/^scripts\/(check-[^/]+|test-results(?:\.test)?|trunk-affected|make-step)\.mjs$/, []],
  [/^(?:package-fixtures\.lock\.json|scripts\/package-fixtures\.mjs)$/, ["builder", "connector", "crm", "crm-records", "erp-gate", "erp-marketplace", "package-extension", "marketplace", "package-upgrade", "party-upgrade", "package-library", "package-apps", "official", "phone", "package-lifecycle", "stage9-gate"]],
  [/^frontend\/e2e\/([a-z0-9-]+)\.spec\.ts$/, (match) => [match[1]]],
  [/^frontend\/e2e\/package-inputs\.ts$/, ["ecosystem-gate", "package-lifecycle", "marketplace", "package-upgrade", "party-upgrade", "package-library", "package-apps", "official", "stage9-gate"]],
  [/^frontend\/e2e\/package-release\.ts$/, ["ecosystem-gate", "package-lifecycle", "stage9-gate"]],
  [/^frontend\/e2e\/stage14-industrial-fixtures\.ts$/, ["stage14-industrial-gate"]],
  [/^frontend\/e2e\/receiving-exception-fixtures\.ts$/, ["receiving-exception-gate"]],
  [/^frontend\/src\/apps\/delivery\//, ["ecosystem-gate", "package-lifecycle", "package-extension", "marketplace", "package-upgrade", "party-upgrade", "package-library", "package-apps", "official"]],
  [/^frontend\/src\/(apps\/admin\/models\.ts|pages\/ModelConfigurationDialogs\.tsx)$/, ["agents"]],
  [/^frontend\/src\/apps\/admin\//, ["rebac", "workspace"]],
  [/^frontend\/src\/apps\/(ontology|logic|apps)\//, ["builder", "records", "package-extension"]],
  [/^frontend\/src\/apps\/(home|ai)\//, ["workspace", "receiving-exception-gate"]],
  [/^frontend\/src\/apps\/messages\//, ["messages"]],
  [/^frontend\/src\/pages\/(ConversationPage|ObjectCard|MessageRow|MessageComposer|MessageThreadPane|ChannelContextPane|ChannelDialogs|MessageActionDialogs|MessagesFeedViews|messagesModel)\.(ts|tsx)$/, ["messages"]],
  [/^capabilities\/server\/services\/work\/(channels|messages|messages_http|messages_read|polls|contracts)\.go$/, ["messages"]],
  [/^frontend\/src\/apps\/data\//, ["data", "workspace"]],
  [/^capabilities\/server\/services\/data\//, ["data"]],
  [/^capabilities\/server\/services\/ai\/gateway\//, ["agents"]],
  [/^frontend\/src\/pages\/AssistantPanel\.tsx$/, ["agents"]],
  [/^frontend\/src\/apps\/(operations|host)\//, ["operations", "workspace"]],
  [/^frontend\/src\/pages\/(WorkspaceUsage|HostTenantsPage|HostAlertRulesDialog)\.tsx$/, ["operations"]],
  [/^frontend\/src\/pages\/WorkspaceMembersSettings\.tsx$/, ["workspace"]],
  [/^frontend\/src\/pages\/GanttView\.tsx$/, ["gantt"]],
  [/^frontend\/src\/pages\/CallDock\.tsx$/, ["phone"]],
  [/^frontend\/src\/pages\/Capabilities\.tsx$/, ["connector", "workspace"]],
  [/^frontend\/src\/pages\/InboxPage\.tsx$/, ["crm", "rebac", "workspace"]],
  [/^frontend\/src\/pages\/(InboxBatchProposalCard|InboxItemPane|RecordComparison)\.tsx$/, ["stage12-gate", "workspace"]],
  [/^frontend\/src\/pages\/inbox\.ts$/, ["stage12-gate", "workspace"]],
  [/^frontend\/src\/pages\/(PlanView|PlanStage|planModel|planGeometry|planStyles)\.(ts|tsx)$/, ["stage13-gate"]],
  [/^frontend\/src\/host\/observations\.ts$/, ["stage13-gate"]],
  [/^frontend\/src\/pages\/CustomViewSurface\.tsx$/, ["custom-views"]],
  [/^frontend\/src\/host\/customViews\.ts$/, ["custom-views"]],
  [/^frontend\/src\/pages\/(ActionTypeDialog|ActionRuleDialog|ConditionBuilder|ExpressionEditor|ObjectInboxCard)\.tsx$/, ["builder", "package-extension", "receiving-exception-gate"]],
  [/^frontend\/src\/pages\/(Package[A-Za-z]*|FormWizard|MemberRoles)\.tsx$/, ["ecosystem-gate", "package-lifecycle", "package-extension", "marketplace", "package-upgrade", "party-upgrade", "package-library", "package-apps", "official"]],
  [/^frontend\/src\/pages\/(CalendarView|AppDashboard|DashboardPage|ImportWizard|WorkDesk|workDeskActions)\.(ts|tsx)$/, ["crm", "crm-records", "workspace", "receiving-exception-gate"]],
  [/^frontend\/src\/pages\/(SettingsTables|RecordFollowUps|RecordActivity|BoardView|DotMark)\.tsx$/, ["crm", "crm-records", "official", "records", "package-extension", "messages"]],
  [/^frontend\/src\/pages\/(Public[A-Za-z]*)\.tsx$/, ["portal"]],
  [/^frontend\/src\/host\/portal\.ts$/, ["portal"]],
  [/^capabilities\/server\/services\/apps\/portal\//, ["portal"]],
  [/^scripts\/portal-seed\.json$/, ["portal"]],
  [/^capabilities\/server\/cmd\/pkg\//, []],
  [/^capabilities\/voice\//, ["phone"]],
];

function changedFiles(base) {
  const git = (...args) => execFileSync("git", args, { cwd: root, encoding: "utf8" }).split("\n").filter(Boolean);
  const files = base ? git("diff", "--name-only", `${base}...HEAD`) : [];
  files.push(...git("diff", "--name-only", "HEAD"), ...git("ls-files", "--others", "--exclude-standard"));
  return [...new Set(files)];
}

function affected(file) {
  for (const [pattern, target] of rules) {
    const match = file.match(pattern);
    if (!match) continue;
    const chosen = typeof target === "function" ? target(match) : target;
    if (chosen.some((spec) => !specs.includes(spec))) return ALL;
    return chosen;
  }
  return ALL;
}

const [base] = process.argv.slice(2);
const chosen = new Set();
const reasons = [];
for (const file of changedFiles(base)) {
  const target = affected(file);
  if (target === ALL) {
    reasons.push(`${file} -> all`);
    chosen.clear();
    chosen.add(ALL);
    break;
  }
  for (const spec of target) chosen.add(spec);
  if (target.length) reasons.push(`${file} -> ${target.join(", ")}`);
}

for (const reason of reasons) console.error(reason);
if (chosen.has(ALL)) console.log(ALL);
else console.log([...chosen].sort().map((spec) => `${spec}.spec.ts`).join(" "));
