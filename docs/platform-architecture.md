# Orphyl Platform & Capabilities Architecture

> **Status: Modular Platform Vision (`expr/` Layer 1 + `decision/`, `transform/`, `template/`, `workflow/`, `ui/` Layer 2 + `packs/decisions/`, `packs/transforms/`, `packs/templates/`, `packs/workflows/`, `packs/ui/` Layer 1 + `studio/` Layer 3 v0 implemented).**  
> **Layer 0 (Orphyl Core: `engine/`, `pack/`, `migrate/`)** remains strictly standalone and domain-agnostic (see [core-architecture.md](core-architecture.md)). **Orphyl Expressions (`expr/`)**, **Orphyl Decision Engine (`decision/`, `packs/decisions/`)**, **Orphyl Data Transformation Engine (`transform/`, `packs/transforms/`)**, **Orphyl Template Engine (`template/`, `packs/templates/`)**, **Orphyl Workflow Engine (`workflow/`, `packs/workflows/`)**, **Orphyl Dynamic UI Engine (`ui/`, `packs/ui/`)**, and **Orphyl Studio (`studio/`, `orphyl studio`)** sit cleanly _on top of_ Core; remaining runtime modules are designed to be added modularly below (see [status.md](status.md)).

---

## 1. Two-Tier Strategy: Embeddable Core + Modular Platform

Orphyl follows a two-tier product architecture:

1. **Orphyl Core (`engine/`, `pack/`):** Stays small, pure, deterministic, and domain-agnostic so any application can embed just the definition graph engine without taking on platform weight.
2. **Orphyl Platform Modules (Optional Layers 1–3):** Full-capability modules—Dynamic UI, Rules/Decisions, Expressions, Data Transformations, Templates, Workflows, and Registry/Control Plane—built cleanly **on top of** Core's versioning, reference graph, overlay, validation, and provenance primitives.

```mermaid
flowchart TB
    L3["Layer 3 — Platform Services (Studio v0 Implemented: studio/)<br/>Orphyl Studio HTTP API + Schema-Driven Authoring, Diff, Provenance & Migration UI"]
    L2_UI["Dynamic UI Engine (Implemented: ui/)<br/>Sections/fields/actions, expr conditions/defaults/validations, CompiledUI, provenance"]
    L2_Rules["Rules / Decision Engine (Implemented: decision/)<br/>Hit policies, exact big.Rat & expr eval, CompiledTable, provenance traces"]
    L2_Transform["Data Transformation Engine (Implemented: transform/)<br/>Declarative build/patch pipelines, CompiledPipeline, provenance traces"]
    L2_Template["Template Engine (Implemented: template/)<br/>Typed slots, expr blocks/escaping, CompiledTemplate, provenance traces"]
    L2_Workflow["Workflow Engine (Implemented: workflow/)<br/>Topological DAG runner, decision/transform/template/action/set steps, dry-run, provenance"]
    L1["Layer 1 — Shared Expressions & Packs (expr/, packs/decisions/, packs/transforms/, packs/templates/, packs/workflows/, packs/ui/)<br/>Reusable Kinds, JSON Schemas, typed references, override policies"]
    L0["Layer 0 — Orphyl Core (Implemented v0: engine/, pack/)<br/>KindRegistry | DefinitionStore | BuildGraph | Overlay & Resolver | Provenance"]

    L3 -->|"manages & serves"| L1
    L3 -->|"resolves via"| L0
    L2_UI -->|"consumes resolved definitions"| L0
    L2_Rules -->|"consumes resolved definitions"| L0
    L2_Transform -->|"consumes resolved definitions"| L0
    L2_Template -->|"consumes resolved definitions"| L0
    L2_Workflow -->|"consumes resolved definitions"| L0
    L2_UI -.->|"uses Kinds from"| L1
    L2_Rules -.->|"uses Kinds from"| L1
    L2_Transform -.->|"uses Kinds from"| L1
    L2_Template -.->|"uses Kinds from"| L1
    L2_Workflow -.->|"uses Kinds from"| L1
    L1 -->|"registers into"| L0
```

---

## 2. Capability Breakdown

Each capability splits cleanly between **what Core owns**, **what a Capability Pack defines**, and **what the optional Runtime / Platform Module executes**.

| Capability                                                  | What Orphyl Core (`engine/`) Provides                                                                                                                              | What the Capability Pack Defines (Conceptual)                                                                                      | What the Optional Runtime / Platform Module Owns                                                                                                                                                                                                                         |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Configuration Management** _(Implemented in v0)_          | Kind registry, Draft 2020-12 schema validation, immutable exact versions, typed refs & DAG, constrained tenant overlays, deterministic resolution, leaf provenance | Domain Kinds, schemas, typed reference rules, override policies, base definitions, overlays                                        | Persistence, auth, tenant scoping, caching                                                                                                                                                                                                                               |
| **Dynamic UI Engine (`ui/`)** _(Implemented)_               | Versioned `ui_spec` & `ui_config` snapshots, `unique-by` section/field/action IDs, safe `/title`/`/description`/`/labels`/`array-entry-upsert` overlays, provenance | `packs/ui/` (`ui_config`, `ui_spec`) — or packless via `ui.RegisterDefaultKinds` / `UIKind` | `ui.Evaluate` / `CompiledUI`: `form`/`detail`/`wizard` layouts, 12 field types, dynamic `visibleWhen`/`disabledWhen`/`readOnlyWhen`/`requiredWhen`, `defaultExpr`/`valueExpr`, param-backed options/bounds, `big.Rat`/regex/`expr` validations, custom `Engine.RegisterFunc`, and field + parameter provenance |
| **Rules & Expression Engine (`expr/`)** _(Implemented)_        | Validated, versioned rule/expression graphs, `RegisterValidator` hooks (`expr.RegisterSpecValidators`), tenant parameter tuning | Domain Kinds with declarative `expr` validators and bindings                                                                         | Pure zero-dependency AST parser & evaluator (`expr/`): `big.Rat` math, `input`/`param`/`spec`/`item`/`out` pointers, RE2 regex, custom `expr.Func`s                                                                                                                                      |
| **Decision Engine (`decision/`)** _(v0 Implemented)_        | Exact-versioned decision definitions, structural schema checks, per-tenant threshold/policy overrides with provenance                                              | `packs/decisions/` (`threshold_profile`, `decision_table`) — or packless via `decision.RegisterDefaultKinds` / `DecisionTableKind` | `decision.Evaluate` / `CompiledTable`: pure deterministic evaluation (`first`, `unique`, `priority`, `collect`), 16 built-in + custom operators, `when.expr`, computed `{"$expr"}` outputs, and provenance traces                                                                   |
| **Template Engine (`template/`)** _(Implemented)_        | Versioned template definitions, `parameters` typed refs, safe tenant overrides on allowed copy `/slots` (`map-entry-add-or-replace`), provenance | `packs/templates/` (`template_vars`, `template_spec`) — or packless via `template.RegisterDefaultKinds` / `TemplateKind` | `template.Render` / `CompiledTemplate`: `body` & multi-part `parts`, `plain`/`markdown`/`html`/`json`/`url` auto-escaping, raw `{{{...}}}`, `{{@slot}}` & `slot()`, `{{#if}}`/`{{#each}}` blocks, custom `Renderer.RegisterFunc`, and slot + param provenance |
| **Data Transformation Engine (`transform/`)** _(Implemented)_ | Validated mapping pipelines, `parameters` typed references, keyed-array step overrides (`array-entry-upsert` by `id`), parameter provenance                        | `packs/transforms/` (`mapping_config`, `transform_pipeline`) — or packless via `transform.RegisterDefaultKinds` / `PipelineKind` | `transform.Execute` / `CompiledPipeline`: pure deterministic `build`/`patch` execution (`copy`, `set`, `remove`, `project`, `map-array`), `when`/`filter`/`$expr`/`$param`, step chaining (`out()`), custom `Runner.RegisterFunc`, and step + provenance traces                  |
| **Workflow / Logic Engine (`workflow/`)** _(Implemented)_ | Static step DAG & cycle checks (`unique-by` step IDs, typed `decisionRef`/`transformRef`/`templateRef` refs), safe `/output` and parameter overrides, provenance | `packs/workflows/` (`workflow_config`, `workflow_spec`, plus child Kinds) — or packless via `workflow.RegisterAllDefaultKinds` / `WorkflowKind` | `workflow.Run` / `CompiledWorkflow`: deterministic Kahn topological DAG execution (`decision`, `transform`, `template`, `action`, `set`), `when` & `dependency_skipped` propagation (`runOnSkippedDep`), host `ActionFunc` callbacks, `DryRun` mode, `context.Context` cancellation, custom `Engine.RegisterFunc` & sub-engine injection, and per-step + workflow provenance |
| **Registry & Control Plane (`studio/`)** _(v0 Implemented)_ | Canonical hashes, structured errors, deterministic graph/resolution/diff/migration outputs                                                                         | Governance/metadata conventions if needed                                                                                          | `studio/` + `orphyl studio`: local Go HTTP API + React/TypeScript/Tailwind Web UI (`studio/ui/` built into `studio/web/dist/` and embedded in the Go binary) for DAG inspection, Definition authoring, bounded Overlay builder, provenance/diff, and explicit migrations |

---

## 3. Non-Negotiable Architectural Invariants

To prevent the platform from collapsing into a coupled monolith:

1. **Strict One-Way Dependency:**  
   Platform runtimes and services depend on `engine/` and `pack/`. `engine/` **never** imports UI, CEL/rules, transform, workflow, or control-plane packages.
2. **Independent Adoptability:**  
   External applications can embed `engine/` alone for pure definition management, or compose `engine/` + a single capability module (e.g., Core + Rules, or Core + Dynamic UI) without adopting the entire platform.
3. **Pure Resolution vs. Stateful Execution:**  
   Orphyl Core resolves static, immutable configuration graphs with zero I/O, zero clocks, and zero side effects. Platform runtimes take a `ResolvedGraph` as input and own runtime state, execution traces, and side effects.
4. **Domain Semantics Stay Out of Core:**  
   Capability-specific semantics (e.g., CEL type-checking, UI layout rules, workflow state transitions) belong in their respective capability pack/runtime—never hardcoded inside `engine/`.

---

## 4. Phased Delivery & Sequencing

Per [docs/status.md](status.md), platform capabilities are sequenced **after** Core hardens on generic, complex configuration graphs:

1. **Core Hardening & Constraints First (P2 & P4):** Prove declarative semantic constraints (cross-definition membership, numeric sum/uniqueness), multi-target graph overlays, and deterministic `diff` across generic complex configuration graphs.
2. **Lifecycle & Migration (P5):** Add safe version upgrade/migration tooling for immutable snapshots.
3. **Modular Platform Expansion (P7+):** Build capability packs and companion runtimes one at a time, driven by concrete product needs rather than upfront speculation.

> **Note vs. [docs/handoff.md](handoff.md):** Section 17 of the original handoff marked these higher-level capabilities as deferred/superseded relative to the initial v0 Core prototype. Per explicit project-owner direction, they remain **out of `engine/` (Core)** while being explicitly part of **Orphyl's modular platform architecture** documented here.  
> For how this open-source platform interfaces with a separate closed-source SaaS / Layer 3 Control Plane repository (via `engine.SnapshotReader`, `PinDefinitionReferences`, and Layer 2 execution `Limits`), see [open-core-architecture.md](open-core-architecture.md).
