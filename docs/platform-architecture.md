# Orphyl Platform & Capabilities Architecture

> **Status: Modular Platform Vision (`studio/` Layer 3 v0 implemented; Layers 1–2 planned).**  
> **Layer 0 (Orphyl Core: `engine/`, `pack/`, `migrate/`)** remains strictly standalone and domain-agnostic (see [core-architecture.md](core-architecture.md)). **Orphyl Studio (`studio/`, `orphyl studio`)** is the first optional Layer 3 Platform module built cleanly *on top of* Core; remaining runtime modules are designed to be added modularly below (see [status.md](status.md)).

---

## 1. Two-Tier Strategy: Embeddable Core + Modular Platform

Orphyl follows a two-tier product architecture:

1. **Orphyl Core (`engine/`, `pack/`):** Stays small, pure, deterministic, and domain-agnostic so any application can embed just the definition graph engine without taking on platform weight.
2. **Orphyl Platform Modules (Optional Layers 1–3):** Full-capability modules—Dynamic UI, Rules/Decisions, Expressions, Data Transformations, Templates, Workflows, and Registry/Control Plane—built cleanly **on top of** Core's versioning, reference graph, overlay, validation, and provenance primitives.

```mermaid
flowchart TB
    L3["Layer 3 — Platform Services (Studio v0 Implemented: studio/)<br/>Orphyl Studio HTTP API + Schema-Driven Authoring, Diff, Provenance & Migration UI"]
    L2_UI["Dynamic UI Renderer"]
    L2_Rules["Rules / Decision & Expression Eval"]
    L2_Transform["Template & Transform Runner"]
    L2_Workflow["Workflow / Logic Runner"]
    L1["Layer 1 — Standard Capability Packs (Planned)<br/>Reusable Kinds, JSON Schemas, typed references, override policies"]
    L0["Layer 0 — Orphyl Core (Implemented v0: engine/, pack/)<br/>KindRegistry | DefinitionStore | BuildGraph | Overlay & Resolver | Provenance"]

    L3 -->|"manages & serves"| L1
    L3 -->|"resolves via"| L0
    L2_UI -->|"consumes resolved definitions"| L0
    L2_Rules -->|"consumes resolved definitions"| L0
    L2_Transform -->|"consumes resolved definitions"| L0
    L2_Workflow -->|"consumes resolved definitions"| L0
    L2_UI -.->|"uses Kinds from"| L1
    L2_Rules -.->|"uses Kinds from"| L1
    L2_Transform -.->|"uses Kinds from"| L1
    L2_Workflow -.->|"uses Kinds from"| L1
    L1 -->|"registers into"| L0
```

---

## 2. Capability Breakdown

Each capability splits cleanly between **what Core owns**, **what a Capability Pack defines**, and **what the optional Runtime / Platform Module executes**.

| Capability | What Orphyl Core (`engine/`) Provides | What the Capability Pack Defines (Conceptual) | What the Optional Runtime / Platform Module Owns |
|---|---|---|---|
| **Configuration Management** *(Implemented in v0)* | Kind registry, Draft 2020-12 schema validation, immutable exact versions, typed refs & DAG, constrained tenant overlays, deterministic resolution, leaf provenance | Domain Kinds, schemas, typed reference rules, override policies, base definitions, overlays | Persistence, auth, tenant scoping, caching |
| **Dynamic UI Engine** *(Planned)* | Versioned UI definition snapshots, tenant-customized visibility/labels/widths via safe overlays, provenance of UI overrides | Conceptual UI Kinds (e.g., views, forms, field layouts, section groups) referencing data schemas | Frontend/client component rendering, form state, user input validation & submission |
| **Rules & Expression Engine** *(Planned)* | Validated, versioned rule/expression graphs, cycle-free dependency checks, tenant parameter tuning via bounded overlays | Conceptual Kinds for expression bindings, rule sets, and typed inputs/outputs | Sandboxed expression parsing/compilation (e.g., CEL), runtime evaluation against live event/request data |
| **Decision Engine** *(Planned)* | Exact-versioned decision definitions, structural schema checks, per-tenant threshold/policy overrides with provenance | Conceptual decision table / scoring matrix Kinds referencing rule or metric Kinds | Deterministic decision evaluation, hit-policy execution, runtime decision trace logging |
| **Template Engine** *(Planned)* | Versioned template definitions and typed parameter references, safe tenant overrides on allowed template variables/slots | Conceptual document/payload/prompt template Kinds and parameter schemas | Template rendering/interpolation, escaping, output formatting |
| **Data Transformation Engine** *(Planned)* | Validated mapping/pipeline DAGs, cycle detection, tenant-specific field mapping overrides with provenance | Conceptual field-mapping, normalization, and pipeline-stage Kinds | Executing transformations over streaming/batch records, error handling, I/O |
| **Workflow / Logic Engine** *(Planned)* | Static step/transition DAG validation, typed references between steps/policies, tenant-level step parameter overrides | Conceptual workflow, step, retry-policy, and trigger Kinds | Stateful execution, scheduling, retries, timers, external side effects, persistence of run state |
| **Registry & Control Plane (`studio/`)** *(v0 Implemented)* | Canonical hashes, structured errors, deterministic graph/resolution/diff/migration outputs | Governance/metadata conventions if needed | `studio/` + `orphyl studio`: local Go HTTP API + React/TypeScript/Tailwind Web UI (`studio/ui/` built into `studio/web/dist/` and embedded in the Go binary) for DAG inspection, Definition authoring, bounded Overlay builder, provenance/diff, and explicit migrations |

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
