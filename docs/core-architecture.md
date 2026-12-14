# Orphyl Core Engine Architecture

> **Status:** Public Preview / Beta (`v0.x`) — specification remains provisional on `v0.x` until the `v1.0` lock. Source of truth follows repository code & tests first, then [status.md](status.md), then [handoff.md](handoff.md).

## 1. Purpose & Standalone Boundary

**Orphyl Core** (`engine/` and `pack/`) is a standalone, domain-agnostic definition graph engine in Go (JSON canonical format) that makes complex application definitions reusable, connected, versioned, safely customizable, and explainable—without forcing applications to build that infrastructure themselves.

Orphyl Core is intentionally **self-contained and embeddable**: any Go application can import `engine/` (and optionally `pack/`) directly to manage versioned, customizable definition graphs without adopting any higher-level Orphyl platform capabilities (see [platform-architecture.md](platform-architecture.md)).

```mermaid
flowchart TB
    Host["Host Application / CLI (cmd/orphyl or embedding Go app)<br/>Persistence, auth, tenant scoping, overlay selection, runtime execution, UI, side effects"]
    Migrate["Migration Layer (migrate/)<br/>Declarative Kind-to-Kind upgrades, overlay retargeting, dependent impact scan"]
    Pack["Pack Layer (pack/, packs/)<br/>Filesystem pack loading, domain Kinds, schemas, ref rules, override rules, base definitions"]
    Core["Orphyl Core Engine (engine/)<br/>Domain-agnostic KindRegistry, DefinitionStore, BuildGraph, Overlay, Resolver, Provenance, Diff"]

    Host -->|"loads packs & selects root + scope + overlay"| Pack
    Host -->|"runs explicit version upgrades"| Migrate
    Host -->|"calls pure Resolve / BuildGraph / Diff API"| Core
    Migrate -->|"validates against Kinds, diffs, dry-runs overlays"| Core
    Pack -->|"registers Kinds & stores immutable Definitions"| Core
```

### Layer Ownership

| Layer                              | Owns                                                                                                                                                                                                                                                   | Must NOT Own                                                                                                                                                            |
| ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Core (`engine/`)**               | Kind registry, Draft 2020-12 JSON Schema compilation/validation, exact identity & immutable snapshots, typed references, cycle-free dependency graph, constrained overlay mechanics, deterministic resolution, effective provenance, structured errors | Domain-specific types or schemas, platform runtimes (UI, rules/CEL, transforms, workflows, control plane), filesystem/network I/O during resolution, clocks, randomness |
| **Pack Layer (`pack/`, `packs/`)** | Domain `Kind` definitions, JSON Schemas, typed `ReferenceRule` declarations, `OverrideRule` policies, base `Definition` snapshots, optional `Overlay` files, strict JSON directory loading                                                             | Core resolution mechanics, tenant auth, runtime execution                                                                                                               |
| **Host Application / CLI**         | Persistence/DB, auth & security, transactions, choosing which `Overlay` applies for a tenant/environment, caching resolved outputs, runtime execution/rendering, side effects                                                                          | Re-implementing schema validation, reference integrity, overlay merging, or provenance                                                                                  |

---

## 2. Repository & Package Map

| Path                     | Responsibility                                                                                                                                                                                                                                   |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `engine/types.go`        | Core envelope types (`Kind`, `Definition`, `Snapshot`, `Reference`, `Overlay`, `Scope`, `Provenance`, `ResolvedDefinition`, `ResolvedGraph`) and constants (`APIVersionV1`, operations, provenance sources)                                      |
| `engine/errors.go`       | Structured `*Error` (`code`, `artifact`, `path`, `message`, `Cause`), 29 error code constants, and `HasCode` helper                                                                                                                              |
| `engine/pointer.go`      | RFC 6901 JSON Pointer parsing, escape validation (`~0`, `~1`), formatting, joining, and object/array lookup                                                                                                                                      |
| `engine/canonical.go`    | Strict `json.Number` decoding (`DecodeJSON`, `DecodeJSONObject`), deterministic marshaling (`CanonicalMarshal`), `CanonicalHash` (SHA-256), `CloneBytes`, and `DeepEqualJSON`                                                                    |
| `engine/schema.go`       | `CompiledSchema` wrapping `jsonschema/v6` (`Draft2020`), blocking external `$ref` via `blockingURLLoader` (`SCHEMA_EXTERNAL_REF_BLOCKED`)                                                                                                        |
| `engine/registry.go`     | `KindRegistry` (`sync.RWMutex`-guarded) storing validated `(id, version)` Kinds and compiled schemas; validates identifiers, reference/override rule integrity, and returns deep clones                                                          |
| `engine/store.go`        | `DefinitionStore` (`sync.RWMutex`-guarded) storing immutable `Snapshot`s keyed by `<kind>/<id>@<version>`; enforces required `metadata.kindVersion` pinning, validates spec against pinned Kind schema, computes canonical SHA-256 `ContentHash` |
| `engine/reference.go`    | `ExtractReferences` (deterministic rule sort + `*` array wildcard traversal) and `ValidateReferences` (exact snapshot lookup, distinguishing missing ID vs. wrong version vs. wrong kind)                                                        |
| `engine/graph.go`        | `BuildGraph` DFS traversal from `root`, 3-color cycle detection (`GRAPH_CYCLE_DETECTED`) reporting full cycle path, and deterministic topological `Dependencies` slice                                                                           |
| `engine/overlay.go`      | `ValidateOverlayEnvelope` and pure atomic `ApplyOverlay` enforcing scope/target checks, declared override rules, `min`/`max` bounds, v0 restrictions, and post-overlay schema validation                                                         |
| `engine/provenance.go`   | `BuildProvenance` walking effective spec in sorted key order to emit RFC 6901 leaf provenance (`base` vs. `overlay`, keeping `base` for no-op overrides)                                                                                         |
| `engine/constraint.go` | Declarative local (`sum-equals`, `unique-by`) and cross-definition (`ref-member-of`) constraint evaluation via exact `big.Rat` arithmetic |
| `engine/diff.go` | Deterministic structural and provenance diff (`DiffDefinitions`, `DiffResolvedDefinitions`, `DiffGraphs`) across definitions and resolved graphs |
| `engine/resolver.go` | `Resolver.Resolve(root, scope, overlays)` orchestrating graph build, per-target overlay uniqueness, atomic overlay apply, post-overlay reference & constraint re-validation, and provenance assembly |
| `pack/loader.go` | `LoadDir`, `LoadOverlayFile`, and `ValidatePack` for loading `kinds/`, `definitions/`, and optional `overlays/` from disk with strict single-JSON-value and `DisallowUnknownFields()` decoding |
| `migrate/` | `ValidateMigration`, `Run`, `LoadFile`, `WriteResult` for explicit declarative `Kind@from -> Kind@to` upgrades, overlay compatibility reports, and downstream dependent impact scanning (strictly above `engine/`) |
| `cmd/orphyl/main.go` | `orphyl` CLI (`validate`, `graph`, `resolve`, `diff`, `migrate`) outputting deterministic JSON and structured `*engine.Error` JSON on `stderr` |
| `packs/media/` | First proof pack (`datadef`, `view`, `status_mapping`, Acme tenant overlay) |
| `packs/service_policy/` | Second unrelated pack (`retry_policy@1.0.0`, `retry_policy@2.0.0`, `service_endpoint`, Enterprise retry overlay, `1->2` migration) proving zero domain code in `engine/` |
| `packs/traffic_routing/` | Generic weighted routing pack (`backend_pool`, `traffic_policy`, `rate_limit`, `gateway_route`, Beta overlays) exercising `unique-by`, `ref-member-of`, `sum-equals`, multi-target overlays, and `diff` |
| `fixtures/`              | Valid and invalid standalone JSON fixtures for loader/engine tests                                                                                                                                                                               |
| `tests/integration/`     | End-to-end tests (`media_pack_test.go`, `generality_test.go`)                                                                                                                                                                                    |

---

## 3. End-to-End Resolution Pipeline

```mermaid
flowchart LR
    Register["1. KindRegistry.Register<br/>Envelope check, Draft 2020-12 compile,<br/>external $ref blocked, rule checks"]
    Store["2. DefinitionStore.Put<br/>Require kindVersion, schema validate,<br/>canonicalize spec + SHA-256 hash"]
    Graph["3. BuildGraph<br/>DFS from root, typed ref lookup,<br/>cycle check, topological deps"]
    Resolve["4. Resolver.Resolve<br/>Enforce <=1 overlay per target,<br/>ApplyOverlay, re-validate & BuildProvenance"]

    Register --> Store --> Graph --> Resolve
```

1. **Kind Registration (`KindRegistry.Register`):** Validates envelope (`apiVersion: "config/v1"`, `kind: "Kind"`), rejects `"latest"` and reserved IDs (`"Kind"`, `"Overlay"`), compiles JSON Schema with `blockingURLLoader`, validates `references` and `overrides` rules, canonicalizes the schema JSON, and stores an isolated clone.
2. **Immutable Snapshot Storage (`DefinitionStore.Put`):** Rejects duplicate `<kind>/<id>@<version>` writes (`DEF_ALREADY_EXISTS`), requires explicit `metadata.kindVersion` (`DEF_MISSING_KIND_VERSION`), validates `spec` against the pinned Kind's compiled schema, canonicalizes `spec`, and records a deterministic SHA-256 `ContentHash`.
3. **Graph Construction (`BuildGraph`):** Traverses from `root` via DFS using `ValidateReferences`. Rejects any cycle with the exact cycle path (`GRAPH_CYCLE_DETECTED`) and emits `Dependencies` in post-order (dependencies before dependents; `root` excluded).
4. **Deterministic Resolution (`Resolver.Resolve`):**
   - Builds and validates the dependency graph via `BuildGraph`.
   - Validates each overlay envelope, ensures `ov.Spec.Target` is a node in the resolved graph (`OVERLAY_TARGET_MISMATCH`), and enforces at most 1 overlay per target definition (`OVERLAY_STACKING_NOT_SUPPORTED`).
   - Iterates graph nodes in sorted canonical key order (`kind/id@version`).
   - On each overlaid node, runs `ApplyOverlay` on a freshly decoded spec tree, re-validates against the pinned Kind schema + local constraints, and re-validates typed references via `validateReferencesForSpec`.
   - Computes leaf-level RFC 6901 provenance via `BuildProvenance`, re-validates cross-definition `ref-member-of` constraints across effective post-overlay specs, and returns `ResolvedGraph`.

---

## 4. Determinism, Immutability, & Purity Guarantees

- **No Mutation of Stored State:** `KindRegistry.Get`/`List` and `DefinitionStore.Put`/`Get`/`List` clone byte slices and rule slices; `ApplyOverlay` decodes from `base.Definition.Spec` bytes into fresh Go maps before mutating and marshaling.
- **Atomic Failure:** Any overlay validation, bound, schema, or post-overlay reference failure aborts `Resolve` with an `*engine.Error` and returns a zero `ResolvedGraph`.
- **Exact Numeric Preservation:** JSON decoding uses `json.Decoder.UseNumber()` (`engine/canonical.go`, `pack/loader.go`) so integers/floats are never corrupted through `float64` round-trips during schema validation or no-op comparison (`DeepEqualJSON` uses `big.Rat` equality).
- **Order Independence:** Map keys are sorted before recursive traversal (`applyChangesNode`, `walkProvenance`), reference rules are sorted by `(Path, TargetKind)`, `Resolver` iterates `nodeKeys` in sorted order, and `CanonicalMarshal` uses Go's `encoding/json` sorted map key serialization.
- **Self-Contained Schemas:** `CompileSchema` sets `blockingURLLoader` so any remote or filesystem schema `$ref` fails deterministically with `SCHEMA_EXTERNAL_REF_BLOCKED`.

---

## 5. Deltas from Original Handoff (`docs/handoff.md`)

Where the current repository differs from the illustrative design in [docs/handoff.md](handoff.md):

1. **Public Flat Package Layout (`engine/`, `pack/`) vs. `internal/...`:** `docs/handoff.md` §12.2 sketched `internal/{kind,schema,definition,reference,graph,overlay,resolve,provenance,diff,errors}`. The repository uses public `engine/` and `pack/` packages so external Go host applications can import `github.com/dhawalhost/orphyl` directly without `internal/` visibility blocks.
2. **Required `metadata.kindVersion`:** Every `Definition` must explicitly pin `metadata.kindVersion` (`DEF_MISSING_KIND_VERSION` if omitted). This guarantees adding newer Kind versions later never breaks or silently re-validates older immutable snapshots.
3. **Canonical Provenance Location:** Effective provenance is stored once per node inside `ResolvedGraph.Definitions[key].Provenance` rather than duplicated at the top level of `ResolvedGraph`.
4. **Deterministic `diff` Added:** `engine/diff.go` implements structural and provenance diffing (`DiffDefinitions`, `DiffResolvedDefinitions`, `DiffGraphs`) matching `docs/handoff.md` §10/§12.2.

---

## 6. Boundary with Orphyl Platform Capabilities

Orphyl Core obeys a **strict one-way dependency rule**:

- `engine/` never imports or knows about rules engines, expression evaluators, transforms, templates, workflows, dynamic UI renderers, or registry/control-plane services.
- Higher-level platform capabilities are built **on top of** Core as independent modules and packs—see [Orphyl Platform & Capabilities Architecture](platform-architecture.md).
