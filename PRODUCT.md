# Product

<!-- impeccable:product-schema 1 -->

## Xirang

web

## Users

- **Enterprise business operators, industrial engineers, and team managers** across SMEs and mid-to-large manufacturing and service organizations who work in the workspace daily managing operations across ERP, MES, WMS, CRM, finance, support, and master data.
- **Independent package developers, system integrators, and tenant builders** who model domain types, lifecycles, WASM/service capabilities, governed data migrations, and specialized industrial views as versioned packages without modifying Xirang core code.

## Product Purpose

**Xirang** (**息壤**, developed under the direction of **Xu Qiang (许强)**, with **Xinger (形而科技)** as the planned business brand) is a free-to-use (Xirang Free Use License 1.0), evolutionary, metadata-driven enterprise runtime environment guided by **"converged kernel, stable boundaries, open periphery"**. It provides a minimal, unbypassable authority kernel for facts, consistency, exact numeric semantics, permissions, and auditability, while opening expression (declarative pages + sandboxed custom industrial views), computation (Expr rules + WASM/connectors/managed services), and data consumption (transactional + governed analytical SQL/columnar projections).

## Positioning

- **Unified UI runtime with open professional views**: One web runtime (`frontend/`) auto-generates standard lists, boards, calendars, Gantt timelines, 2D spatial plans, dashboards, and forms from host contracts using Astryx by default, while allowing packages to mount sandboxed custom views (e.g., AGV maps, routing editors, APS canvases) over the same governed read/action/stream APIs.
- **Exact numeric & governed mutations by construction**: Every write (including package data migrations) passes through typed actions (`POST /v1/submissions`) with exact numeric semantics (`integer`, `decimal`, `float`, `money`, `quantity`), field/row RBAC and markings, approvals, and deterministic fact replay across versioned format epochs.
- **Evolvable declarative & extensible packages**: Industry products ship as SHA-256 verified versioned packages (`platform-packages` and third-party ecosystems) with explicit authority boundaries, governed schema/state/in-flight business migrations, and clean separation between platform capabilities and commercial product lines.

## Operating Context

- Desktop-first web workspace (`frontend/`, React + TypeScript + Vite) with narrow-viewport responsiveness and bilingual English / Simplified Chinese (`zh-CN`) per member profile.
- Live incremental updates via `/v1/changes` SSE and out-of-lane authorized telemetry streams (`/v1/observations/stream`).
- Single Go binary + PostgreSQL deployment supporting SaaS and on-premise hosting, local fixture dev (`make frontend-host` + `:8496`), full local stack (`make local` on `:8495`), and Playwright PostgreSQL trunk verification.

## Capabilities and Constraints

- **Confirmed capabilities**: Generic list/table, Kanban, calendar, Gantt, tree table, 2D spatial `PlanView`, record peek & detail, dashboards, omnichannel messaging & AI copilot/delegation (`/mcp`, `ask` questions, batch solver proposals), A4 managed PDF rendering (`document.render/1`), public portal & knowledge base, and marketplace lifecycle management.
- **Technical constraints**: All network reads and writes go exclusively through `frontend/src/host/`; built-in UI surfaces use `@astryxdesign/core` (`@astryxdesign/theme-neutral` and StyleX tokens); governed custom views run inside isolated view sandboxes bound to `src/host/` contracts; all visible built-in strings use `t()` with `zh-CN` translations; static gates run via `make check` and `make check-frontend`.
- **Undecided product facts**: Commercial pricing tiers and flagship paying industrial customer selection remain owner decisions.

## Brand Commitments

- **Three-tier brand separation**:
  - **Planned Company & Brand**: **形而科技 / Xinger** is the planned business brand. The current first-party copyright holder is Xu Qiang (许强), to the extent of his lawful rights; any future corporate ownership requires a documented transfer. See [COPYRIGHT](COPYRIGHT).
  - **Product (Enterprise Runtime Platform)**: **息壤** / **Xirang** (replacing working engineering names `Platform` / `EIDOS` across user-facing surfaces while keeping internal protocol/wire identifiers such as `platform.*`, `Platform-Tenant`, and `PLATFORM_HOST` stable). Tagline: *开放土壤，允许万物生长。 / Open the soil. Let everything grow.*
  - **Tenant Workspace & Customer Zero (`xinger`)**: Customer workspaces display their own enterprise identity; Xinger is intended to operate as Customer Zero on Xirang after incorporation, managing its legal entity, tax ID, business scope, licenses, and IP/trademarks via `corporate` (`surface: master-data`) and its multi-brand portals (`Xinger` corporate + `Xirang` product) via `portal`.
- **Bilingual voice**: Clear, concise, direct operational copy in English and Simplified Chinese without mixing locales or exposing raw internal IDs/UUIDs as headings.
- **Default design system**: Built-in workspace views use Astryx (`@astryxdesign/core`), `@astryxdesign/theme-neutral`, and Heroicons outline (`@heroicons/react`), per `docs/frontend.md` and `docs/design.md`.

## Evidence on Hand

- **Official package catalog** (`xuciro-commits/platform-packages`, 25 packages on `v0.6.0` baseline): 14 applications (`crm`, `sales`, `purchasing`, `inventory`, `quality`, `manufacturing`, `accounting`, `hr-core`, `assets`, `projects`, `helpdesk`, `erp-settings`, `portal`, `phone`), 6 capability contracts (`stock-contract`, `gl-contract`, `plan-contract`, `lead-contract`, `messaging-contract`, `call`), and 5 master-data packages (`corporate`, `geo`, `party`, `uom`, `item-master`).
- **Absences (do not fabricate)**: No external paying customer testimonials, production customer logos, or published pricing exist yet; never invent them.

## Product Principles

1. **Unify laws, open implementations**: Freeze business semantics, exact numerics, authority submission, and governance while keeping storage projections, compute engines, and specialized views evolvable.
2. **Operate with calm precision**: Treat the workspace as an eight-hour daily operational tool where exact numbers, alignment, and one clear primary action come first.
3. **Governance without friction**: Enforce roles, markings, approvals, and audit trails at the single kernel boundary with clear, actionable refusal reasons.
4. **Evolvable package lifecycle**: Support both zero-risk demo exploration and governed Day-2 business schema/workflow migrations without stranding customer data.
5. **Bilingual and verifiable by default**: Ship complete English and Simplified Chinese interfaces backed by deterministic invariants and PostgreSQL trunk verification.
