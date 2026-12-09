# Orphyl Open-Core Architecture & SaaS Boundary

This document defines the strict boundary between the open-source **`orphyl`** engine (`github.com/dhawalhost/orphyl`, Apache License 2.0) and any separate, closed-source SaaS / hosted Control Plane repository (Layer 3).

---

## 1. Two-Repository Split

Orphyl intentionally separates pure definition semantics and embeddable runtime execution from multi-tenant hosted infrastructure:

| Responsibility | Open-Source `orphyl` (Apache 2.0) | Private Control Plane / SaaS Repo (Closed Source) |
|---|---|---|
| **Core Primitives** | `engine/` (`KindRegistry`, `DefinitionStore`, `BuildGraph`, `Resolver`, `Diff`, `Provenance`, `Constraints`) | Imports `github.com/dhawalhost/orphyl` as a versioned Go module |
| **Layer 2 Runtimes** | `expr/`, `decision/`, `transform/`, `template/`, `workflow/`, `ui/`, `migrate/` | Imports and configures runtime instances (`Limits`, custom `Func` / `OperatorDef` / `ActionFunc`) |
| **Packs & Local Tooling** | `pack/`, `packs/`, `cmd/orphyl`, local single-workspace `studio/` (`orphyl studio`) | SaaS-hosted workspaces, org catalogs, vertical/customer packs |
| **Storage & Persistence** | Filesystem pack loader (`pack/`), in-memory store, read-only `engine.SnapshotReader` interface | PostgreSQL / MongoDB persistence, backups, S3/blob snapshots |
| **Tenancy & Auth** | Arbitrary `engine.Scope` key-value labels (`region`, `env`, `plan`, etc.) | Organizations, workspaces, OIDC/SSO/SAML, RBAC, scoped API keys |
| **Governance & Releases** | Immutable `kind/id@version` snapshots, structural `DiffGraphs`, explicit `migrate/` | Drafts, PR-style approvals, mutable release channels (`dev`/`staging`/`prod`), rollback, actor/timestamp audit logs |
| **Delivery, Scale & Billing** | Pure `Compile()` / `Evaluate*()` / `Run*()` with zero I/O or global state | Multi-tenant runtime API, compiled-artifact LRU/Redis cache + webhook invalidation, rate limiting, telemetry, Stripe billing/quotas |

---

## 2. Public Extension Seams in `orphyl`

A hosted Control Plane can integrate cleanly **without forking `orphyl`** using existing public seams:

1. **Lazy Database-Backed Resolution (`engine.SnapshotReader` & `engine.NewCachedReader`):**
   Implement `SnapshotReader` over PostgreSQL/MongoDB so `BuildGraph`, `ValidateReferences`, and `Resolver.Resolve` fetch only reachable definitions instead of preloading an entire tenant workspace into memory.
2. **Release Channels -> Exact-Version Snapshots (`engine.PinDefinitionReferences`, `engine.BindOverlayTarget`, `engine.BindOverlayTargets`):**
   Keep Core deterministic and pinned to exact immutable versions while resolving mutable environment/channel pointers (`dev`/`staging`/`prod`) at write or request boundaries in the Control Plane.
3. **Pure Custom Hooks & Domain Constraints:**
   Extend packs without touching Core using `KindRegistry.RegisterValidator`, `expr.RegisterSpecValidators`, `decision.Evaluator.RegisterOperator`, `expr.Func`, and `workflow.Engine.RegisterAction`.
4. **Multi-Tenant Execution Guardrails (`Limits`):**
   Protect shared SaaS CPUs and memory against adversarial or runaway tenant specs via `DefaultLimits()` and configurable `SetLimits(...)` / `WithLimits(...)` / `ParseWithLimits(...)` / `EvalWithLimits(...)` across every Layer 2 package (`expr`, `decision`, `transform`, `template`, `workflow`, `ui`).
   All limit breaches fail deterministically with stable `*_LIMIT_EXCEEDED` error codes (`EXPR_LIMIT_EXCEEDED`, `DECISION_LIMIT_EXCEEDED`, `TRANSFORM_LIMIT_EXCEEDED`, `TEMPLATE_LIMIT_EXCEEDED`, `WORKFLOW_LIMIT_EXCEEDED`, `UI_LIMIT_EXCEEDED`).

---

## 3. Non-Negotiable Boundary Rules

- **`orphyl` stays SaaS-agnostic:** Never add org IDs, SQL/NoSQL drivers, HTTP auth middleware, SaaS billing, or tenant databases into `engine/` or the Layer 2 packages.
- **Generic engine improvements belong in OSS:** Improvements to resolution speed, validation, expression builtins, or execution guardrails (`Limits`) live in `orphyl` as generic options with zero SaaS coupling.
- **Local Co-Development:** `go.work` is listed in `.gitignore`. When building the private SaaS repo alongside `orphyl` locally, link both directories with a temporary `go.work` file before tagging the corresponding `orphyl` minor release.
- **Frontend Strategy:** Local single-workspace `studio/ui/` remains part of OSS `orphyl studio`. The private SaaS console should own org/auth/approval/channel UX separately (optionally extracting reusable DAG/UI components into a shared package later if duplication warrants it).
