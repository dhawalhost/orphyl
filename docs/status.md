# Orphyl — Project Status

> **Status:** Provisional v0 prototype (specification is not locked).

## Source-of-Truth Order

1. Current repository implementation and tests (`engine/`, `pack/`, `cmd/orphyl/`, `packs/`, `tests/`).
2. This living status document (`docs/status.md`) and explicit decisions made by the project owner.
3. Original design export ([docs/handoff.md](handoff.md)).

If repository code and `docs/handoff.md` conflict, identify the conflict explicitly rather than silently rewriting either.

---

## Completed Milestones

### 1. v0 Prototype (Phases P0, P1, P3)
- **Core engine (`engine/`):**
  - `KindRegistry`: pack-driven Kind registration, Draft 2020-12 JSON Schema compilation, external `$ref` blocking (`SCHEMA_EXTERNAL_REF_BLOCKED`), reference rules, override policies, and multi-version Kind coexistence.
  - `DefinitionStore`: immutable definition snapshots keyed by exact `kind/id@version`, canonical SHA-256 content hashes, and schema validation.
  - Typed references & dependency graph (`BuildGraph`): exact version checks, cycle detection with cycle path reporting (`GRAPH_CYCLE_DETECTED`), and deterministic topological order.
  - `Resolver`: single explicit tenant/environment overlay, restricted operations (`replace-scalar`, `map-entry-add-or-replace`, `map-entry-replace`) with `min`/`max` numeric bounds, atomic failure, and final schema + reference validation.
  - `BuildProvenance`: effective-value provenance keyed by RFC 6901 JSON Pointer (`base` vs. `overlay`).
- **Pack loader & CLI (`pack/`, `cmd/orphyl/`):** JSON pack loading and `validate` / `graph` / `resolve` CLI commands.
- **Domain packs & tests (`packs/`, `tests/integration/`):** `packs/media` (`datadef`, `view`, `status_mapping`) and second unrelated pack `packs/service_policy` (`retry_policy`, `service_endpoint`) proving zero domain logic in `engine/`.

### 2. Milestone A — Orphyl Alignment & Core Polish
- Aligned module path to `github.com/dhawalhost/orphyl` and renamed CLI from `defctl` to `cmd/orphyl`.
- Deduplicated `Provenance` canonically inside `ResolvedDefinition.Provenance` (`definitions[key].provenance`).
- Enforced explicit `metadata.kindVersion` pinning on every Definition (`DEF_MISSING_KIND_VERSION` when omitted).
- Updated [README.md](../README.md) with Orphyl branding and provisional v0 decisions.

### 3. Repo Foundation
- Initialized local Git repository (`main` branch) and `.gitignore`.
- Preserved original design export in [docs/handoff.md](handoff.md) and established [docs/status.md](status.md).
- Added always-on workspace agent rules in `.agents/rules/orphyl.md`.

---

## Provisional v0 Decisions (Not Locked)

1. **Required Explicit `metadata.kindVersion` Pinning:** Every `Definition` must pin `metadata.kindVersion` explicitly (`DEF_MISSING_KIND_VERSION` if omitted). Adding newer Kind versions never breaks or silently re-validates older immutable snapshots.
2. **Canonical Provenance Location:** Effective provenance lives once per node on `ResolvedDefinition.Provenance`, not duplicated at the top level of `ResolvedGraph`.
3. **No-op Override Provenance:** An overlay setting a path to the exact same value as the base snapshot retains `source: "base"`.
4. **Cycle Policy:** All cycles in the definition graph are rejected (`GRAPH_CYCLE_DETECTED`).
5. **External `$ref` Blocking:** Kind schemas must be self-contained (`SCHEMA_EXTERNAL_REF_BLOCKED`).
6. **Single Explicit Overlay:** Stacking (`>1` overlay), array patching, deletion (`null`), and `latest` refs are rejected in v0.
7. **Public Flat Package Layout:** Core lives in public `engine/` and `pack/` packages (rather than `internal/`) so external host Go applications can embed `github.com/dhawalhost/orphyl` directly.

---

## Open Questions for Upcoming Milestones

- **Per-target overlay limit:** Keep max 1 overlay per `Resolve` call, or allow multiple non-overlapping overlays as long as there is at most 1 overlay per target definition in a graph?
- **Cross-definition semantic constraints:** How should declarative constraints handle cross-definition membership (e.g., `view` column fields belonging to `datadef`) and numeric constraints (e.g., section weight sum = 1) without turning Orphyl into a rules/CEL engine?
- **Deterministic `diff` module:** What structural/provenance diff output is most useful for host apps and CLI workflows?

---

## Roadmap (P0–P7)

| Phase | Objective | Status | Exit Criterion |
|---|---|---|---|
| **P0 — Definition core** | Kinds, schemas, definitions, exact versions, references, graph | Done (v0) | Valid definitions and cycle-free graph |
| **P1 — Composition** | Limited overlays, resolve, provenance | Done (v0) | Tenant-resolved graph with provenance |
| **P2 — Media integration** | Move status mapping out of code in real app | Next | Existing application works with config |
| **P3 — Generality proof** | Add unrelated kind/pack (`service_policy`) | Done (v0) | No core code changes |
| **P4 — Hierarchical template proof** | Hierarchical templates and weight constraints | Next / Stress test | Multi-level weighted configuration resolves |
| **P5 — Migration** | Explicit version upgrades | Pending | Old instances upgraded safely |
| **P6 — Product validation** | Test with other developers/users | Pending | Evidence of adoption and differentiation |
| **P7 — Expansion** | Only evidence-driven capabilities | Pending | UI, expressions, transforms, registry, etc. |
