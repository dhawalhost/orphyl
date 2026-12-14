# Orphyl — Provisional v0 Specification

> **Status: PROVISIONAL (Not Locked).** This specification documents the exact behavior implemented in `engine/` today. Real-world host integrations and external feedback (Phase P6) may refine these contracts before the v1.0 lock.

---

## 1. Envelope Contracts & Identity

All Orphyl artifacts share `apiVersion: "config/v1"` (`engine.APIVersionV1`).

### 1.1 `Kind`
```json
{
  "apiVersion": "config/v1",
  "kind": "Kind",
  "metadata": {
    "id": "status_mapping",
    "version": "1.0.0"
  },
  "spec": {
    "schema": { "type": "object" },
    "references": [],
    "overrides": []
  }
}
```
- `metadata.id` and `metadata.version` must be non-empty and must not contain `'/'`, `'@'`, or whitespace (`KIND_INVALID`).
- `metadata.version` cannot be `"latest"`.
- Optional `metadata.labels` (identifier keys, non-empty trimmed values) and `metadata.annotations` (non-whitespace keys, arbitrary string values) are supported across `Kind`, `Definition`, and `Overlay`.
- Reserved IDs `"Kind"`, `"Overlay"`, and `"Bundle"` are rejected (`KIND_INVALID`).
- `spec.versioning` (optional) accepts `"strict"` (default when omitted) or `"unversioned"` (`KIND_INVALID`). All versions of a given Kind ID must share the same `spec.versioning` mode.
- Duplicate `(metadata.id, metadata.version)` registration is rejected (`KIND_ALREADY_EXISTS`).
- Multiple versions of the same Kind ID (e.g., `1.0.0` and `2.0.0`) may coexist in `KindRegistry`.

### 1.2 `Definition` & `Snapshot`
```json
{
  "apiVersion": "config/v1",
  "kind": "status_mapping",
  "metadata": {
    "id": "delivery_status",
    "version": "1.0.0",
    "kindVersion": "1.0.0"
  },
  "spec": { }
}
```
- `kind` cannot be empty or a meta-kind (`"Kind"`, `"Overlay"`, `"Bundle"`).
- `spec` must be a JSON object (`DEF_INVALID`).
- `metadata.id` and `metadata.kindVersion` are always **required**; `metadata.version` is required for `"strict"` Kinds (default) and must be omitted for `"unversioned"` Kinds (`DEF_MISSING_KIND_VERSION` / `DEF_INVALID`). None (including `kind`) may contain `'/'`, `'@'`, or whitespace, and `"latest"` is disallowed on both `version` and `kindVersion`.
- Canonical snapshot identity is `<kind>/<id>@<version>` for strict Kinds, or `<kind>/<id>` for unversioned Kinds.
- Stored `Snapshot` records the canonicalized `Definition`, pinned `KindVersion`, and SHA-256 `ContentHash` of the canonicalized `Definition`.
- Strict snapshots are immutable: storing the same `<kind>/<id>@<version>` again fails with `DEF_ALREADY_EXISTS`. Unversioned definitions allow atomic in-place updates via `DefinitionStore.Put` without recording version history.

### 1.3 `Reference` & `Bundle`
- **Object form** (inside `spec`): `{"kind": "<kind>", "id": "<id>", "version": "<version>"}` for strict targets, or `{"kind": "<kind>", "id": "<id>"}` (omitting `version`) when the target Kind has `spec.versioning: "unversioned"`.
- **Canonical string form**: `"<kind>/<id>@<version>"` (`engine.ParseReference`) or `"<kind>/<id>"` when unversioned (`engine.ParseAnyReference`).
- Non-empty fields must be free of `'/'`, `'@'`, and whitespace (`REF_MALFORMED`); `version: "latest"` is rejected (`REF_INVALID_VERSION`). Referencing an unversioned Kind with a version returns `REF_INVALID_VERSION`, while referencing a strict Kind without a version returns `REF_MALFORMED`.
- **Immutable Release Bundles (`Bundle`):** `engine.FreezeBundle(store, registry, root)` captures a validated dependency graph (including any unversioned leaves) into a self-contained, content-addressed `Bundle` (`VerifyBundle`, `Bundle.Reader`).

### 1.4 `Overlay`
```json
{
  "apiVersion": "config/v1",
  "kind": "Overlay",
  "metadata": {
    "id": "acme-delivery-status",
    "version": "1.0.0"
  },
  "spec": {
    "target": {
      "kind": "status_mapping",
      "id": "delivery_status",
      "version": "1.0.0"
    },
    "scope": {
      "tenant": "acme"
    },
    "changes": { }
  }
}
```
- `metadata.id` and `metadata.version` must be non-empty and free of `'/'`, `'@'`, and whitespace; `metadata.version` cannot be `"latest"`.
- `spec.target` must be a valid exact `Reference`.
- `spec.scope` must be a non-empty map of key-value scope labels (at least one entry); every label key must be a valid identifier (`[a-z0-9._-]`), and every label value must be non-empty without leading or trailing whitespace (`OVERLAY_INVALID`).
- `spec.changes` must be a non-empty JSON object (`OVERLAY_INVALID` / `OVERLAY_EMPTY_CHANGES`).

---

## 2. Schema Validation Rules

- Kind `spec.schema` must be a non-empty JSON object compiled with `jsonschema/v6` defaulting to **Draft 2020-12** (`jsonschema.Draft2020`).
- Internal document references (`$defs` / `#/...`) are permitted; any external `$ref` (HTTP, file, or unknown URI) is blocked via `blockingURLLoader` with `SCHEMA_EXTERNAL_REF_BLOCKED`.
- `DefinitionStore.Put` and `ApplyOverlay` validate `spec` against the compiled schema pinned by `metadata.kindVersion`, preserving exact numbers via `UseNumber()`.

---

## 3. Typed References & Dependency Graph

### 3.1 `ReferenceRule` (in `Kind.Spec.References`)
- `path`: non-empty RFC 6901 JSON Pointer inside `spec` (e.g., `"/data_source"` or `"/steps/*/policy"`). Segment `"*"` matches every element of a JSON array. Duplicate or overlapping `ReferenceRule` paths are rejected at Kind registration (`KIND_INVALID`).
- `target_kind` / `target_kinds`: expected Kind ID(s) at the referenced location—either a single `target_kind` (including `"*"` for any registered non-meta Kind) or a `target_kinds` slice for polymorphic references (cannot set both or mix with reserved meta-kinds `"Kind"`, `"Overlay"`, `"Bundle"`, `KIND_INVALID`).
- `required`: if `true`, missing target path yields `REF_MALFORMED` (including any array element missing the reference field when `"*"` is used).

### 3.2 Reference Resolution & Graph Policy
- Rules are evaluated in deterministic `(Path, TargetKind/TargetKinds)` order.
- Each matched value must be a valid `Reference` object whose `kind` satisfies `rule.AllowsKind(ref.Kind)` (`REF_WRONG_KIND`).
- Exact lookup in `DefinitionStore`:
  - If `(kind, id, version)` exists → valid edge.
  - If `(kind, id)` exists with other versions → `REF_WRONG_VERSION`.
  - Otherwise → `REF_NOT_FOUND`.
- `BuildGraph` traverses reachable definitions via DFS from `root`:
  - Any cycle (including self-references) fails with `GRAPH_CYCLE_DETECTED` and includes the cycle chain (e.g., `a -> b -> a`).
  - `DependencyGraph.Dependencies` lists transitive dependencies in deterministic post-order (dependencies before dependents; `root` excluded).

---

## 4. Override Policy & Overlay Semantics

### 4.1 Resolution Constraints (Overlay v1)
- `Resolver.Resolve(root, scope, overlays)` accepts `0` or more explicit overlays. Distinct overlays targeting the same definition compose in **caller slice order** (`overlays[0]` first, later overlays override earlier ones per path). Supplying duplicate identical overlay instances (`Overlay/<id>@<version>`) targeting the same definition fails with `OVERLAY_DUPLICATE`.
- No implicit overlay discovery is performed.
- For each overlay provided:
  - `ov.Spec.Target` must match a node in the resolved graph rooted at `root` (`OVERLAY_TARGET_MISMATCH`).
  - Every key `k` in `ov.Spec.Scope` must match `scope[k] == ov.Spec.Scope[k]` (`OVERLAY_SCOPE_MISMATCH`).
- Per-target evaluation runs across nodes in deterministic sorted key order; within a single node, overlays apply sequentially in caller slice order. Effective provenance attributes each path to the **last overlay that changed it** (restoring a value back to the base snapshot reverts provenance to `source: "base"`).

### 4.2 `OverrideRule` Operations & Registration Rules
Every `OverrideRule` in `Kind.Spec.Overrides` specifies a non-empty RFC 6901 `path` inside `spec` (no root `""`, no `"*"` array wildcards), one `operation`, and optional `allowRemove: true` (allowing explicit deletion via `{"$op": "remove"}`):

- Duplicate `path` entries and overlapping ancestor/descendant `OverrideRule` paths are rejected at `KindRegistry.Register` time (`KIND_INVALID`).
- `OverrideRule` paths cannot overlap any declared `ReferenceRule` path (`KIND_INVALID`), preventing overlays from mutating graph edges.
- Finite `min`/`max` bounds are only valid on `replace-scalar` (`KIND_INVALID` otherwise) and are evaluated using exact `math/big.Rat` arithmetic.
- `additionalProperties: true` is only valid on `map-entry-add-or-replace` (`KIND_INVALID` otherwise).
- `keyField` is required (non-empty without whitespace, not `"$op"`) on `array-entry-upsert` / `array-entry-replace`, and forbidden on all other operations (`KIND_INVALID` otherwise).

| Operation | Allowed Target in Base | Allowed Change Value | Adding Missing Entries | Extra Constraints |
|---|---|---|---|---|
| `replace-scalar` | Existing scalar (`string`, `number`, `bool`) | Scalar (`string`, `number`, `bool`), or `{"$op": "remove"}` when `allowRemove: true` | Not allowed (`OVERLAY_PATH_NOT_ALLOWED`) | Optional finite `min` / `max` numeric bounds via exact `big.Rat` (`OVERLAY_CONSTRAINT_VIOLATION`) |
| `replace-value` | Any existing field (scalar, array, or object) | Any JSON value (scalar, array, or object), or `{"$op": "remove"}` when `allowRemove: true` | Not allowed (`OVERLAY_PATH_NOT_ALLOWED`) | Replaced value must still pass the Kind's JSON Schema, references, and constraints |
| `map-entry-add-or-replace` | Existing JSON object (map) | Non-empty JSON object of scalar entries (or whole objects when `allowObjectValues: true`) or `{"$op": "remove"}` entries (when `allowRemove: true`) | Allowed only when rule has `additionalProperties: true` (`OVERLAY_ADD_NOT_ALLOWED` otherwise) | Object entries replace whole value atomically (no deep merge); nested arrays inside entries rejected |
| `map-entry-replace` | Existing JSON object (map) | Non-empty JSON object of scalar entries (or whole objects when `allowObjectValues: true`) or `{"$op": "remove"}` entries (when `allowRemove: true`) | Never allowed for new keys (`OVERLAY_ADD_NOT_ALLOWED`) | Object entries replace whole value atomically (no deep merge); nested arrays inside entries rejected |
| `array-entry-upsert` | Existing JSON array of objects containing scalar `keyField` | Non-empty JSON array of entry objects keyed by `keyField` (or `{"<keyField>": ..., "$op": "remove"}` when `allowRemove: true`) | New entries appended cleanly | Duplicate keys within a single patch fail (`OVERLAY_INVALID`) |
| `array-entry-replace` | Existing JSON array of objects containing scalar `keyField` | Non-empty JSON array of existing entry objects keyed by `keyField` (or `{"<keyField>": ..., "$op": "remove"}` when `allowRemove: true`) | Never allowed for new keys (`OVERLAY_ADD_NOT_ALLOWED`) | Duplicate keys within a single patch fail (`OVERLAY_INVALID`) |

### 4.3 Prohibited Overlay Constructs & Final Atomic Validation
- Raw `null` deletion in `changes` or map entries → `OVERLAY_DELETION_NOT_ALLOWED` (use explicit `{"$op": "remove"}` with `allowRemove: true` instead).
- Unkeyed JSON array targets in `changes`, JSON arrays as map entry values, or `"*"` in override rule paths → `OVERLAY_ARRAY_NOT_ALLOWED`.
- Deletion (`{"$op": "remove"}`) when `allowRemove` is `false` → `OVERLAY_DELETION_NOT_ALLOWED`.
- Any path not matching a declared `OverrideRule` (or object prefix leading to one) → `OVERLAY_PATH_NOT_ALLOWED`.
- Any empty object or array change in `changes` → `OVERLAY_EMPTY_CHANGES`.
- Post-stack `effectiveSpec` is canonicalized, re-validated against the pinned Kind's JSON Schema (`SCHEMA_VALIDATION_FAILED`), local semantic constraints (`CONSTRAINT_VIOLATION`), typed references (`validateReferencesForSpec`), and graph constraints. Failure aborts atomically.

---

## 5. Declarative Semantic Constraints (`Kind.Spec.Constraints`)

Kinds may optionally declare domain-agnostic semantic constraints in `spec.constraints` evaluated without custom Go code or expression languages:

| Type | Required Fields | Execution Timing | Semantics |
|---|---|---|---|
| `sum-equals` | `path`, `target` (JSON number) | `DefinitionStore.Put`, `ValidateDefinition`, and post-overlay in `ApplyOverlays` | Sums all numeric values matched at `path` (supports array `*` and map `*`) via exact `math/big.Rat` arithmetic and checks equality with `target` (`CONSTRAINT_VIOLATION`) |
| `unique-by` | `path` | `DefinitionStore.Put`, `ValidateDefinition`, and post-overlay in `ApplyOverlays` | Verifies all values matched at `path` are unique using canonical value keys (`1` and `1.0` match identically; `CONSTRAINT_VIOLATION`) |
| `json-string` | `path` | `DefinitionStore.Put`, `ValidateDefinition`, and post-overlay in `ApplyOverlays` | Verifies every value matched at `path` (supports `*`) is a JSON string containing valid JSON (`CONSTRAINT_VIOLATION`) |
| `member-of` | `path`, `target_path` | `DefinitionStore.Put`, `ValidateDefinition`, and post-overlay in `ApplyOverlays` | Verifies every value matched at `path` exists in the intra-document set matched at `target_path` (supports `*` and terminal `@keys` map-key sets; `CONSTRAINT_VIOLATION`) |
| `ref-member-of` | `path`, `ref_path`, `target_path` | `BuildGraph` and post-overlay across effective specs in `Resolver.Resolve` | Verifies every value matched at `path` exists in the set matched at `target_path` inside the definition referenced at `ref_path` (supports `*` and terminal `@keys`; `CONSTRAINT_VIOLATION`) |

Registration rules (`KindRegistry.Register`):
- `ref-member-of` requires `ref_path` (no `"*"` wildcards) to match a declared `ReferenceRule` on the same Kind (`KIND_INVALID`).
- `@keys` is permitted only as the final pointer segment on `path` or `target_path` (`KIND_INVALID`).
- Unsupported `type` values or invalid/extraneous rule fields are rejected with `KIND_INVALID`.

### 5.1 Custom Go Validator Hooks, Multi-Error Reporting, & Host Storage Adapters
- **`KindRegistry.RegisterValidator(kindID, version, fn)` & `RegisterGraphValidator(fn)`:** Registers pure, deterministic per-Kind `SpecValidator` hooks (executed on `ValidateDefinition`, `DefinitionStore.Put`, and post-overlay `Resolver.Resolve`) and cross-definition `GraphValidator` hooks (executed on `BuildGraph`, `ValidateGraphAll`, and post-overlay `Resolver.Resolve`). Plain Go errors are wrapped as `CONSTRAINT_VIOLATION`; `*engine.Error` and `ValidationErrors` preserve structured codes and pointer paths.
- **`ValidateDefinition` & `ValidateDefinitionAll`:** Validates, canonicalizes, and computes `ContentHash` for an immutable `Snapshot` without requiring an in-memory `DefinitionStore`; `ValidateDefinitionAll` (`ValidateGraphAll`, `CompiledSchema.ValidateAll`) collects every violation rather than failing fast.
- **`SnapshotReader` & `NewCachedReader(base)`:** Read-only storage interface accepted by `BuildGraph`, `ValidateReferences`, and `Resolver` so hosts can load only reachable snapshots lazily per request with built-in request-scoped memoization.
- **`PinDefinitionReferences`, `BindOverlayTarget`, `BindOverlayTargets`:** Explicit host-boundary helpers using a `VersionResolver(kind, id)` callback to pin omitted/empty versions before storage or graph resolution (`"latest"` remains disallowed).

---

## 6. Effective Provenance

`BuildProvenance` produces `map[string]Provenance` keyed by RFC 6901 JSON Pointer starting at `"/spec"` (`~` escaped as `~0`, `/` escaped as `~1`).

- **Leaf rule:** Non-empty JSON objects recurse in sorted key order. Scalars, arrays, and empty objects `{}` are recorded at their pointer path.
- **Base entry:**
  ```json
  {
    "source": "base",
    "definition": "status_mapping/delivery_status@1.0.0"
  }
  ```
- **Overlay entry:**
  ```json
  {
    "source": "overlay",
    "overlay": "acme-delivery-status@1.0.0",
    "scope": {
      "tenant": "acme",
      "environment": "prod"
    }
  }
  ```
  (`scope` uses `omitempty` and reflects the applied `Overlay.Spec.Scope` key-value labels).
- **No-op rule:** If an overlay writes a value that is `DeepEqualJSON` to the existing base value, effective provenance retains `source: "base"`.
- **Canonical location:** Provenance is stored once per node inside `ResolvedGraph.Definitions[key].Provenance` (`definitions[key].provenance`).

---

## 7. Deterministic Structural & Provenance Diff (`engine/diff.go`)

- `DiffDefinitions(before, after Definition)` and `DiffResolvedDefinitions(before, after ResolvedDefinition)` compare specs at the same RFC 6901 leaf granularity as `BuildProvenance` (non-empty objects recurse in sorted union-of-keys order; scalars, arrays, and empty objects `{}` are compared as leaves).
- `DiffGraphs(before, after ResolvedGraph) (GraphDiff, error)` compares two resolved graphs deterministically across sorted node keys:
  - Emits node operations `added`, `removed`, or `modified` (including `BeforeKindVersion` / `AfterKindVersion` and `FieldChanges`).
  - Each `FieldDiff` records `Path`, `Op` (`added`, `removed`, `modified`), optional pointer values `Before` / `After` (preserving `false`, `0`, `""`, and `null` in JSON), and `BeforeSource` / `AfterSource` provenance pointers.
  - Numeric equality uses `DeepEqualJSON` (`1` equals `1.0`).
  - When graphs are identical, `Changed` is `false` and `Nodes` is `[]` (non-nil empty slice).

---

## 8. Explicit Version Migration (`migrate/`)

The `migrate` package provides declarative, deterministic upgrades from `fromKindVersion` to `toKindVersion` without mutating existing immutable snapshots or `engine/`:

- **Envelope (`Migration`, `apiVersion: "config/v1"`, `kind: "Migration"`):** Declares `targetKind`, distinct exact `fromKindVersion` and `toKindVersion` (no `"latest"`, no reserved meta-kinds), and a non-empty ordered `steps` slice.
- **Supported Step Operations (RFC 6901 non-root JSON Pointers, no `"*"` wildcard):**
  - `rename-field` (`from`, `to` non-overlapping): moves value on Definitions and Overlays (pruning empty intermediate objects on sparse Overlays); fails with `MIGRATION_STEP_FAILED` if `to` already exists.
  - `set-default` (`path`, `value`): sets missing field on Definitions (no-op if already set; skipped on sparse Overlays).
  - `remove-field` (`path`): deletes field on Definitions if present; fails with `MIGRATION_STEP_FAILED` if an Overlay overrides the removed path.
  - `map-value` (`path`, `mapping`): maps matched string values to replacement JSON values on both Definitions and Overlays.
- **Validation & Safety Guarantees:**
  - The new snapshot (`metadata.version = newVersion`, `metadata.kindVersion = toKindVersion`) must not match an existing snapshot (`MIGRATION_VERSION_CONFLICT`) and is validated against `toKind` JSON Schema, typed references, local constraints, and cross-definition `ref-member-of` constraints.
  - Each explicit overlay targeting the source Definition is transformed, retargeted to `newRef`, and dry-run validated (`ApplyOverlay` + post-overlay `ValidateGraphConstraints`), reporting per-overlay pass/block status (`Compatible`).
  - Downstream dependents pinning the source Definition are reported in deterministic sorted order for explicit adoption.

---

## 9. Error Code Reference

All 30 structured error codes defined in [engine/errors.go](../engine/errors.go), plus 5 migration error codes defined in [migrate/types.go](../migrate/types.go) (returned via `*engine.Error`):

### Kind & Schema
| Code | Trigger |
|---|---|
| `KIND_INVALID` | Malformed `Kind` envelope, empty/reserved metadata ID, `"latest"` kind version, invalid reference/override rule path or `min > max` |
| `KIND_ALREADY_EXISTS` | Duplicate `(metadata.id, metadata.version)` registered in `KindRegistry` |
| `KIND_NOT_FOUND` | Requested `(kind, version)` does not exist in `KindRegistry` |
| `SCHEMA_INVALID` | Empty, non-JSON, non-object, or uncompilable Kind `spec.schema` |
| `SCHEMA_VALIDATION_FAILED` | Definition `spec` (base or post-overlay) fails compiled JSON Schema validation |
| `SCHEMA_EXTERNAL_REF_BLOCKED` | Kind schema attempts to resolve an external `$ref` URI |

### Definition
| Code | Trigger |
|---|---|
| `DEF_INVALID` | Malformed `Definition` envelope, meta-kind used as definition kind, empty `id`/`version`, `"latest"` version/kindVersion, or undecodable JSON spec |
| `DEF_ALREADY_EXISTS` | Attempting to `Put` a snapshot `<kind>/<id>@<version>` that already exists |
| `DEF_NOT_FOUND` | Snapshot `<kind>/<id>@<version>` not found in `DefinitionStore` |
| `DEF_MISSING_KIND_VERSION` | `Definition.Metadata.KindVersion` is empty/omitted |

### Reference & Graph
| Code | Trigger |
|---|---|
| `REF_MALFORMED` | Missing `kind`/`id`/`version` in reference, invalid `<kind>/<id>@<version>` syntax, non-object reference value, or missing `required` reference |
| `REF_INVALID_VERSION` | Reference `version` is `"latest"` |
| `REF_NOT_FOUND` | Referenced `<kind>/<id>@<version>` (and logical `(kind, id)`) does not exist in store |
| `REF_WRONG_KIND` | Reference `kind` does not match `ReferenceRule.TargetKind` |
| `REF_WRONG_VERSION` | Logical `(kind, id)` exists in store, but exact requested `version` does not |
| `GRAPH_CYCLE_DETECTED` | Cycle detected during `BuildGraph` traversal (error message includes cycle path) |
| `CONSTRAINT_VIOLATION` | Definition (base or post-overlay) violates a declared `Kind.Spec.Constraints` rule (`sum-equals`, `unique-by`, `json-string`, or `ref-member-of`) or a registered `SpecValidator` |

### Overlay
| Code | Trigger |
|---|---|
| `OVERLAY_INVALID` | Malformed `Overlay` envelope, missing metadata/scope, `"latest"` overlay version, duplicate array keys, invalid remove directive, or non-object `changes` |
| `OVERLAY_DUPLICATE` | Passing the exact same `Overlay/<id>@<version>` more than once for the same target definition |
| `OVERLAY_STACKING_NOT_SUPPORTED` | Legacy constant kept for API compatibility (v1 allows ordered stacking of distinct overlays per target) |
| `OVERLAY_TARGET_MISMATCH` | Overlay `spec.target` does not match base snapshot or is not in the resolved graph |
| `OVERLAY_SCOPE_MISMATCH` | One or more labels in overlay `spec.scope` do not match requested resolution `Scope` |
| `OVERLAY_PATH_NOT_ALLOWED` | Overlay change targets a path not declared in `Kind.Spec.Overrides`, or targets/removes a missing base field/entry |
| `OVERLAY_UNSUPPORTED_OP` | `OverrideRule.Operation` or `$op` directive is unsupported |
| `OVERLAY_ADD_NOT_ALLOWED` | Map or keyed-array overlay attempts to add a new entry under replace-only rule or when `additionalProperties` is `false` |
| `OVERLAY_ARRAY_NOT_ALLOWED` | Unkeyed JSON array target/value in overlay, or `"*"` in an `OverrideRule` path |
| `OVERLAY_DELETION_NOT_ALLOWED` | Raw `null` deletion or `{"$op": "remove"}` used where `allowRemove` is `false` |
| `OVERLAY_EMPTY_CHANGES` | `spec.changes` or a nested change object/map is `{}` |
| `OVERLAY_CONSTRAINT_VIOLATION` | Numeric `replace-scalar` value violates `OverrideRule.Min` or `OverrideRule.Max` |
| `OVERLAY_TYPE_MISMATCH` | Scalar vs. object mismatch, nested object inside map entry, or non-numeric value for `min`/`max` constrained rule |

### Migration (`migrate/`)
| Code | Trigger |
|---|---|
| `MIGRATION_INVALID` | Malformed `Migration` envelope, `"latest"` or reserved Kind version, empty/duplicate overlay, or invalid step pointer/arguments |
| `MIGRATION_UNSUPPORTED_OP` | Migration step `op` is not one of `rename-field`, `set-default`, `remove-field`, `map-value` |
| `MIGRATION_TARGET_MISMATCH` | Target Definition's `kind` or `kindVersion` does not match `Migration` `targetKind` / `fromKindVersion` |
| `MIGRATION_STEP_FAILED` | Runtime step failure (target path collision, non-string `map-value`, overlay touching removed field, or refusal to write partial incompatible output) |
| `MIGRATION_VERSION_CONFLICT` | Target `newVersion` or `newOverlayVersion` equals source version or destination snapshot/file already exists |

### Expressions (`expr/`)
| Code | Trigger |
|---|---|
| `EXPR_SYNTAX` | Empty expression, invalid token, unexpected trailing input, or malformed regex literal passed to `matches()` |
| `EXPR_EVAL` | Runtime evaluation error (division/modulo by zero, invalid argument count, missing `param(...)` pointer) |
| `EXPR_TYPE_MISMATCH` | Operand or function argument has incompatible JSON type (e.g., string + number, non-boolean condition) |
| `EXPR_UNKNOWN_FUNC` | Call to an unregistered function identifier |
