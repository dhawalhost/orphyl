---
trigger: always_on
description: Core thesis, architecture boundaries, provisional v0 constraints, and work style for the Orphyl definition graph engine.
---

# Orphyl Workspace Rules

## Product Thesis

**Orphyl** is a domain-agnostic definition graph engine in Go (JSON canonical format) that makes complex application definitions reusable, connected, versioned, safely customizable, and explainable—without forcing applications to build that infrastructure themselves.

## Source-of-Truth Order

1. Current repository implementation and tests (`engine/`, `pack/`, `cmd/orphyl/`, `packs/`, `tests/`).
2. `docs/status.md` and explicit project-owner decisions.
3. `docs/handoff.md` (original architecture export).

If repository code and `docs/handoff.md` conflict, identify and explain the conflict explicitly—do not silently rewrite either.

## Architecture Boundaries

- **Core (`engine/`):** Strictly domain-agnostic and standalone. Zero domain-specific or platform-runtime logic. Resolution must be pure and deterministic (no I/O, no clock, no randomness, no map-order-dependent output). Strict one-way dependency rule: `engine/` never imports platform modules.
- **Packs & Loader (`pack/`, `packs/`):** Pack schemas, definitions, typed reference rules, override policies, and filesystem pack loading.
- **Platform Capabilities (Planned, Built on Top of Core):** Dynamic UI, Rules/Decisions, Expressions, Templates, Transforms, Workflows, and Registry/Control Plane live in separate modules/packs above `engine/` (`docs/platform-architecture.md`).
- **Host Applications:** Own persistence, auth/security, transactions, external integrations, queries/training/prediction/checkout, UI rendering, and side effects.

## Provisional v0 Constraints

Do not violate these unless explicitly approved by the project owner:

- No arbitrary JSON merge; only declared override operations (`replace-scalar`, `map-entry-add-or-replace`, `map-entry-replace`, `array-entry-upsert`, `array-entry-replace` by `keyField`).
- Unkeyed array overlay targets remain disallowed.
- Raw `null` deletion remains disallowed; explicit deletions require `allowRemove: true` and `{"$op": "remove"}`.
- Ordered overlay stacking per target definition uses explicit caller slice order; implicit overlay discovery remains disallowed.
- Exact versions everywhere (`latest` is disallowed); every `Definition` must pin `metadata.kindVersion`.
- Immutable snapshots: released versions cannot be overwritten.
- Atomic overlay application: an invalid overlay must never produce a partial result.
- External JSON Schema `$ref` resolution is blocked (`SCHEMA_EXTERNAL_REF_BLOCKED`).

## Deferred Scope (Not Yet in Implementation)

Architected separately in `docs/platform-architecture.md` and deferred from implementation until Core capabilities mature and the project owner prioritizes them: CEL, expression evaluation, decision/rule tables, transforms, templates, UI renderer, registry UI, SaaS/control plane, workflow engine, migration engine, plugin systems, and full provenance history. Do not introduce any of these into `engine/`.

## Work Style & Milestone Reporting

- Keep new examples, docs, and packs generic and domain-neutral rather than tied to one vertical domain.

- Challenge assumptions when evidence warrants it; avoid premature abstraction.
- Keep the specification provisional—let prototype tests and real integration drive spec changes.
- Report exact commands run and actual results; never claim tests passed without running them after final edits.
- End milestones with: **what changed**, **files created/modified**, **decisions made**, **exact commands & results**, **remaining failures**, **spec changes**, and **next smallest milestone**.

## References

- Core engine architecture: `docs/core-architecture.md`
- Platform & capabilities architecture: `docs/platform-architecture.md`
- Living state & open questions: `docs/status.md`
- Original design export: `docs/handoff.md`
