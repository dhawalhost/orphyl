# Orphyl — Project Status

> **Status:** Public Preview / Beta (`v0.x`) — specification remains provisional on `v0.x` until the `v1.0` lock.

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

### 3. Repo Foundation & Documentation Suite

- Initialized local Git repository (`main` branch) and `.gitignore`.
- Preserved original design export in [docs/handoff.md](handoff.md) and established [docs/status.md](status.md).
- Added always-on workspace agent rules in `.agents/rules/orphyl.md`.
- Added separated Core & Platform documentation suite: [core-architecture.md](core-architecture.md), [platform-architecture.md](platform-architecture.md), [spec-v0.md](spec-v0.md), [pack-authoring.md](pack-authoring.md), and [embedding-and-cli.md](embedding-and-cli.md).
- Added runnable integration examples in [examples/README.md](../examples/README.md): HTTP microservice (`examples/http-config-service`) and programmatic code-first client (`examples/service-policy-client`).

### 4. Core Engine Hardening

- Preserved `SCHEMA_EXTERNAL_REF_BLOCKED` as the outer error code in `CompileSchema`.
- Rejected `/`, `@`, and whitespace in Kind/Definition/Reference/Overlay identifiers (`validateIdentifier`).
- Prevented override rules from overlapping reference rules, duplicate/overlapping override rules, and non-finite or inapplicable `min`/`max`/`additionalProperties` settings at `KindRegistry.Register` time.
- Added `sync.RWMutex` concurrency protection to `KindRegistry` and `DefinitionStore`, `big.Rat` numeric bounds comparison in `ApplyOverlay`, `Provenance.Environment` tracking, per-element `Required` array reference checks, RFC 6901 array indexing in `GetAtPointer`, and `DisallowUnknownFields()` in `pack/loader.go`.
- Completed follow-up audit polish: rejected duplicate/overlapping `ReferenceRule`s and meta-kind `target_kind`, rejected whitespace-padded `Overlay.Spec.Scope`, required JSON object roots on `Definition.Spec`, and added nil-argument guards on `BuildGraph`, `ValidateReferences`, and `ApplyOverlay`.

### 5. P2 — Declarative Semantic Constraints (`Kind.Spec.Constraints`)

- Added `ConstraintRule` and `CodeConstraintViolation` (`CONSTRAINT_VIOLATION`) supporting three domain-agnostic primitives (`sum-equals`, `unique-by`, `ref-member-of`) evaluated with exact `math/big.Rat` arithmetic in `engine/constraint.go`.
- Wired local constraints into `DefinitionStore.Put` and `ApplyOverlay`, and cross-definition `ref-member-of` constraints into `BuildGraph` and post-overlay `Resolver.Resolve`.
- Added generic showcase pack [packs/traffic_routing](../packs/traffic_routing) (`backend_pool`, `traffic_policy`, `beta` canary overlay) and end-to-end integration tests.

### 6. P4 — Multi-Target Overlays & Deterministic `diff`
- Relaxed `Resolver.Resolve` strictly from max 1 overlay per call to **at most 1 overlay per target definition** in the resolved graph (same-target stacking remains rejected with `OVERLAY_STACKING_NOT_SUPPORTED`).
- Implemented deterministic structural and provenance diffing (`DiffDefinitions`, `DiffResolvedDefinitions`, `DiffGraphs`) in `engine/diff.go`.
- Added `orphyl diff` subcommand and repeatable `--overlay` flags in `cmd/orphyl/main.go`.
- Expanded [packs/traffic_routing](../packs/traffic_routing) with `rate_limit` and `gateway_route` to verify multi-target overlays and `DiffGraphs` end-to-end.

### 7. P5 — Explicit Version Migration (`migrate/` + `orphyl migrate`)
- Added top-level `migrate/` package (`github.com/dhawalhost/orphyl/migrate`) sitting cleanly above `engine/` (one-way dependency; zero edits to `engine/`).
- Defined declarative `Migration` envelope and pure deterministic step engine (`rename-field`, `set-default`, `remove-field`, `map-value`), producing new immutable `Definition` snapshots validated against the target Kind schema, typed references, and P2 constraints (`sum-equals`, `unique-by`, `ref-member-of`), plus field-level diffs (`DiffDefinitions`), overlay retargeting/compatibility reports, and downstream dependent scans.
- Added atomic `WriteResult` (`O_EXCL`, refuses partial writes on incompatible overlays) and wired `orphyl migrate` CLI subcommand.
- Added `retry_policy@2.0.0` (`packs/service_policy/kinds/retry_policy_v2.json`) and `packs/service_policy/migrations/retry_policy_1_to_2.json` alongside unit (`migrate/migrate_test.go`) and integration (`tests/integration/migration_test.go`) suites.

### 8. P7 (First Platform Module) — Orphyl Studio (`studio/` + `orphyl studio`)
- Added top-level `studio/` package (`github.com/dhawalhost/orphyl/studio`) strictly above `engine/`, `pack/`, and `migrate/` (zero Core edits).
- Implemented JSON HTTP API (`/api/v1/healthz`, `/api/v1/workspace`, `/api/v1/graph`, `/api/v1/resolve`, `/api/v1/diff`, `/api/v1/definitions`, `/api/v1/overlays`, `/api/v1/migrations/run`) with safe default in-memory session writes and opt-in `--write` immutable disk persistence (`O_CREATE|O_EXCL`).
- Built the 5-tab schema-driven Control Plane UI in **React 19 + TypeScript + Tailwind CSS v4** (`studio/ui/` bundled via Vite into `studio/web/dist/` and embedded in Go via `//go:embed all:web/dist`): `Graph & Resolve` SVG DAG + provenance/diff, schema-driven `Author Definition` with live `sum-equals` indicators, `Overlay Builder` exposing only declared `Kind.Spec.Overrides`, `Migrations` dry-run/apply, and `Kinds Catalog`, wired into `orphyl studio` CLI.

### 9. P7 (Layer 1+2 Module) — Orphyl Decision Engine (`decision/`, `packs/decisions/`, `orphyl evaluate`)
- Added pure top-level `decision/` runtime package (`github.com/dhawalhost/orphyl/decision`) importing only `engine/` + pure stdlib (enforced by `TestDecisionPackagePurityAndBoundaries`), with both packless (`RegisterDefaultKinds`, configurable `DecisionTableKind`) and pack-backed (`packs/decisions/`) workflows.
- Supported 4 deterministic hit policies (`first`, `unique`, `priority`, `collect`), nested `all`/`any`/`not` conditions, 11 operators (`eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `in`, `not_in`, `contains`, `exists`, `not_exists`) using exact `math/big.Rat`, static `Validate(graph)`, and runtime `Evaluate` traces linked to Orphyl parameter `Provenance`.
- Wired `orphyl evaluate` CLI subcommand and Studio `POST /api/v1/decisions/evaluate` + interactive **Decision Playground** tab.

### 10. Overlay v1 (`ApplyOverlays`, Explicit Deletion, Keyed Arrays)
- Added ordered per-target overlay stacking (`ApplyOverlays` in `engine/overlay.go` and `Resolver.Resolve` in `engine/resolver.go`), with deterministic per-path attribution to the winning overlay, base provenance restoration, duplicate overlay detection (`OVERLAY_DUPLICATE`), and final composed schema/reference/constraint validation.
- Added opt-in explicit removal (`allowRemove: true` + `{"$op": "remove"}`) on scalars, map entries, and keyed-array entries while keeping raw `null` deletion blocked (`OVERLAY_DELETION_NOT_ALLOWED`).
- Added keyed-array override operations (`array-entry-upsert`, `array-entry-replace` with `keyField`) and updated Studio (`OverlayView` + `ResolveView` stack badges), CLI usage, and docs.

### 11. Extensible Validation, `SnapshotReader`, & Host Version Binding (Milestones 2 & 4)
- Added `KindRegistry.RegisterValidator(kindID, version, fn)` pure Go validation hooks, standalone `engine.ValidateDefinition(registry, def)`, built-in declarative `json-string` constraint (`ConstraintJSONString`), and large-catalog benchmarks at 300 / 1,000 / 5,000 records (`engine/benchmark_test.go`).
- Widened `BuildGraph`, `ValidateReferences`, and `Resolver` to accept read-only `engine.SnapshotReader` (plus per-request `engine.NewCachedReader`), enabling lazy DB-backed graph resolution without preloading `DefinitionStore`.
- Added host-boundary exact-version binding helpers (`VersionResolver`, `PinDefinitionReferences`, `BindOverlayTarget`, `BindOverlayTargets`) in `engine/bind.go`.

### 12. Pure Expression Layer & Decision Engine v1 (Milestone 3)
- Added zero-dependency pure `expr/` package (`github.com/dhawalhost/orphyl/expr`) with recursive-descent AST parsing, exact `math/big.Rat` arithmetic, short-circuit logic (`&&`, `||`, `?:`, `if()`), pointer accessors (`input`, `param`, `spec`), string/RE2/math builtins, custom `expr.Func` hooks, and `expr.NewSpecValidator` / `expr.RegisterSpecValidators` integration for `KindRegistry.RegisterValidator`.
- Expanded `decision/` and `packs/decisions/` with 5 new built-in operators (`not_contains`, `starts_with`, `ends_with`, `matches`, `not_matches`), field-to-field `inputField` comparisons, boolean `when.expr` leaf predicates, computed outputs (`{"$expr": "..."}`) with parameter provenance tracking, extensible customer `decision.Evaluator` (`RegisterOperator` for binary/unary custom checks + `RegisterFunc`, paired with `KindOptions.CustomOperators` / `CustomUnaryOperators` / `AllowCustomOperators`), and pre-compiled hot-path `CompiledTable` (`Compile` / `EvaluateMap`).

### 13. Intra-Doc `member-of`, `@keys`, `allowObjectValues`, & Multi-Error Validation (Plans A & B)
- Added intra-document `ConstraintMemberOf` (`member-of`) and map-key `@keys` terminal pointer segment for both `member-of` and `ref-member-of`.
- Added opt-in `OverrideRule.AllowObjectValues` (`allowObjectValues: true`) permitting whole-object map entry replacement with inherited nested provenance (plus Studio UI JSON editing support).
- Added non-breaking multi-error validation reporting (`ValidationErrors`, `CompiledSchema.ValidateAll`, `ValidateLocalConstraintsAll`, `ValidateGraphConstraintsAll`, `KindRegistry.ValidateSpecAll`, `ValidateDefinitionAll`, and `ValidateGraphAll`).

### 14. P7 Data Transformation Engine (`transform/`, `packs/transforms/`, `orphyl transform`)
- Extended pure `expr/` with pipeline & array-mapping builtins (`item()`, `has_item()`, `out()`, `has_out()`, `split()`, `join()`, and 2-arg `round(x, places)`).
- Added pure Layer 2 `transform/` package (`github.com/dhawalhost/orphyl/transform`) importing only `engine/` and `expr/` (enforced by `TestTransformPackagePurityAndBoundaries`), with `build` and `patch` modes, 5 declarative ops (`copy`, `set`, `remove`, `project`, `map-array`), `when` / `filter` / `out(...)` step chaining, `{"$expr": "..."}` and `{"$param": "..."}` template directives, custom `Runner.RegisterFunc`, pre-compiled `CompiledPipeline` (`Compile` / `ExecuteMap`), and parameter `Provenance` + `StepTrace` attribution.
- Added standard capability pack [packs/transforms](../packs/transforms) (`mapping_config@1.0.0`, `transform_pipeline@1.0.0`, `order_projection`, `eu_mapping` overlay), wired `orphyl transform` CLI and Studio `POST /api/v1/transforms/execute`, and added `./packs/transforms` validation to CI.

### 15. P7 Template Engine (`template/`, `packs/templates/`, `orphyl render`)
- Added pure Layer 2 `template/` package (`github.com/dhawalhost/orphyl/template`) importing only `engine/` and `expr/` (enforced by `TestTemplatePackagePurityAndBoundaries`), supporting single-`body` and multi-part `parts` templates, 5 output formats (`plain`, `markdown`, `html`, `json`, RFC 3986 `url`), raw `{{{...}}}`, named copy slots (`{{@slot}}` + `slot(...)`), `{{#if}}`/`{{#elseif}}`/`{{#else if}}`/`{{#else}}`/`{{/if}}` with `has_param` guard propagation, `{{#each}}`/`{{#else}}`/`{{/each}}`, comments, whitespace trimming (`{{-`/`-}}`), custom `Renderer.RegisterFunc`, pre-compiled `CompiledTemplate` (`Compile` / `RenderMap`), and both `SlotProvenance` and `ParameterProvenance`.
- Added standard capability pack [packs/templates](../packs/templates) (`template_vars@1.0.0`, `template_spec@1.0.0`, `order_confirmation`, `eu_template_vars` & `eu_slots` overlays), wired `orphyl render` CLI and Studio `POST /api/v1/templates/render`, and added `./packs/templates` validation to CI.

### 16. P7 Workflow Engine (`workflow/`, `packs/workflows/`, `orphyl run`)
- Added pure Layer 2 `workflow/` orchestrator package (`github.com/dhawalhost/orphyl/workflow`) importing only `engine/`, `expr/`, `decision/`, `transform/`, and `template/` + pure stdlib (enforced by `TestWorkflowPackagePurityAndBoundaries`), supporting 5 step types (`decision`, `transform`, `template`, `action`, `set`), deterministic Kahn topological sorting (`WORKFLOW_CYCLE_DETECTED`, `WORKFLOW_UNKNOWN_DEPENDENCY`), `when` conditions, `dependency_skipped` & `runOnSkippedDep` propagation, host-registered `ActionFunc` callbacks, `RunOptions{DryRun: true}`, `context.Context` cancellation, `has_param` guard propagation, pre-compiled `CompiledWorkflow` (`Compile` / `RunMapWithOptions`), `RegisterAllDefaultKinds`, and isolated per-step + workflow-level provenance.
- Added standard capability pack [packs/workflows](../packs/workflows) (`workflow_config@1.0.0`, `workflow_spec@1.0.0`, plus composed `decision`/`transform`/`template` kinds and `order_fulfillment@1.0.0` DAG + EU overlays), wired `orphyl run` (with `--dry-run`) CLI and Studio `POST /api/v1/workflows/run`, and added `./packs/workflows` validation to CI.

### 17. Studio Web UI Runtime Playgrounds (`studio/ui/`)
- Wired the Studio Web UI sidebar with interactive Playgrounds for all 5 Layer 2 runtime engines: `Decisions` (`POST /api/v1/decisions/evaluate`), `Transforms` (`POST /api/v1/transforms/execute`), `Templates` (`POST /api/v1/templates/render` with sandboxed HTML preview), `Workflows` (`POST /api/v1/workflows/run` with preset scenarios, `dryRun` toggle, topological execution strip, and per-step outputs/provenance), and `Dynamic UI` (`POST /api/v1/ui/evaluate` with live interactive form preview), rebuilt into the embedded `studio/web/dist/` bundle.

### 18. P7 Dynamic UI Engine (`ui/`, `packs/ui/`, `orphyl ui`)
- Implemented pure Layer 2 Dynamic UI package (`ui/`) supporting `ui_config` and `ui_spec` definitions, `expr/`-backed visibility/requiredness/read-only/validation rules, static/dynamic options, overlay-aware configuration, and deterministic layout/field/section evaluation.
- Added canonical `packs/ui/` capability pack (`ui_config/default@1.0.0`, `ui_spec/onboarding_form@1.0.0`, and EU overlays), `orphyl ui` CLI subcommand, Studio `POST /api/v1/ui/evaluate` endpoint + `UIView.tsx` interactive Playground, purity boundary test, unit/integration tests, and benchmarks.

### 19. Multi-Tenant Execution Guardrails & Open-Core Boundary
- Added configurable, pure execution guardrails (`DefaultLimits()`, `Limits`, `SetLimits` / `WithLimits` / `ParseWithLimits` / `EvalWithLimits`, and `*_LIMIT_EXCEEDED` error codes) across all 6 Layer 2 engines (`expr/`, `decision/`, `transform/`, `template/`, `workflow/`, `ui/`) covering AST size/depth, eval steps, string output bytes, rule/step/field/option counts, condition/template/block nesting depth, and loop/array bounds.
- Documented the two-repository Open-Core split (`orphyl` Apache 2.0 vs. closed-source Layer 3 SaaS Control Plane) in [open-core-architecture.md](open-core-architecture.md) and documented guardrail APIs in [embedding-and-cli.md](embedding-and-cli.md).

### 20. v0.5 Public Preview / Beta Readiness & Hardening
- Applied Orphyl Studio UI branding, self-hosted Montserrat fonts, and README header assets (`docs/assets/`) while separating the full brand kit outside the open-source repository (`v0.5.1`).
- Repositioned living documentation (`README.md`, `docs/status.md`, `docs/core-architecture.md`, `docs/spec-v0.md`) from prototype framing to **v0.5 Public Preview / Beta** and added [CHANGELOG.md](../CHANGELOG.md).
- Added CLI unit and end-to-end test suite in `cmd/orphyl/main_test.go` and Go fuzz tests for untrusted-input parsers in `expr/fuzz_test.go`, `template/fuzz_test.go`, and `engine/fuzz_test.go` (`v0.5.2`).

### 21. Opt-In Per-Kind Versioning & Immutable Release Bundles
- Added optional `Kind.Spec.Versioning` (`"strict"` default vs. `"unversioned"`) in `engine/` so leaf/building-block Kinds (e.g., fields, sections, variables, submodels) can omit `metadata.version` and update atomically in place while root models remain strictly versioned.
- Added `engine.ParseAnyReference`, `Reference.ValidateAny`, `KindRegistry.IsUnversionedKind`, unversioned reference/overlay validation, `PinDefinitionReferences` passthrough for unversioned targets, duplicate unversioned definition rejection in `pack.LoadDir`, and `ParseAnyReference` CLI root parsing.
- Added content-addressed release bundles (`FreezeBundle`, `VerifyBundle`, `Bundle.Reader`) in `engine/bundle.go` so frozen releases capture exact unversioned leaf states immutably while live leaves continue to evolve.

### 22. Core Flexibility & Graph Ergonomics
- Added polymorphic references (`ReferenceRule.TargetKinds` and `"*"` wildcard) in `engine/` so a single field or array can reference multiple allowed Kind types.
- Added optional `Metadata.Labels` and `Metadata.Annotations` with deterministic validation and deep-cloning across `Kind`, `Definition`, `Overlay`, `ResolvedGraph`, and `Bundle`.
- Added pure recursive tree expansion (`engine.Materialize` with `MaxDepth`, `IncludeKinds`, `ExcludeKinds`, `RefAnnotationKey`, and remapped RFC 6901 provenance) in `engine/materialize.go`.
- Added reverse-dependency / blast-radius analysis (`engine.FindDependents` and `DefinitionStore.FindDependents`) in `engine/impact.go`.

### 23. Core Ergonomics, CLI Surface, & Studio Integration
- Added `OpReplaceValue` (`replace-value`) overlay operation in `engine/`, `KindRegistry.RegisterGraphValidator` cross-node Go validation hooks (`BuildGraph`, `ValidateGraphAll`, `Resolver.Resolve`), and generic typed helpers (`DecodeSnapshotSpec`, `DecodeSpec`, `MaterializeInto`) in `engine/decode.go`.
- Added `orphyl version` (injected via `Makefile` / `release.yml` `-ldflags`), `orphyl materialize`, `orphyl impact`, and `orphyl bundle freeze` / `verify` CLI subcommands.
- Wired `ParseAnyReference`, unversioned Definition authoring/upsert persistence, `POST /api/v1/materialize`, `GET /api/v1/impact`, and `POST /api/v1/bundle` into `studio/` and the embedded React Studio UI (`ResolveView.tsx`, `AuthorView.tsx`).

---

## Provisional v0 Decisions (Not Locked)

1. **Required Explicit `metadata.kindVersion` Pinning:** Every `Definition` must pin `metadata.kindVersion` explicitly (`DEF_MISSING_KIND_VERSION` if omitted). Adding newer Kind versions never breaks or silently re-validates older immutable snapshots.
2. **Canonical Provenance Location:** Effective provenance lives once per node on `ResolvedDefinition.Provenance`, not duplicated at the top level of `ResolvedGraph`.
3. **No-op Override Provenance:** An overlay setting a path to the exact same value as the base snapshot retains `source: "base"`.
4. **Cycle Policy:** All cycles in the definition graph are rejected (`GRAPH_CYCLE_DETECTED`).
5. **External `$ref` Blocking:** Kind schemas must be self-contained (`SCHEMA_EXTERNAL_REF_BLOCKED`).
6. **Explicit Overlay Composition (v1):** Overlay selection stays explicit (zero implicit discovery), and `latest` versions remain rejected. Distinct overlays targeting the same definition compose in ordered caller slice precedence (`ApplyOverlays` / `Resolver.Resolve`), with explicit `{"$op": "remove"}` deletions (when `allowRemove: true`) and keyed-array patching (`array-entry-upsert` / `array-entry-replace` with `keyField`). Raw `null` deletion remains rejected.
7. **Public Flat Package Layout:** Core lives in public `engine/` and `pack/` packages (rather than `internal/`) so external host Go applications can embed `github.com/dhawalhost/orphyl` directly.
8. **Two-Tier Architecture (Standalone Core + Modular Platform):** `engine/` stays domain-agnostic, pure, and embeddable with strict one-way dependencies (`engine/` never imports higher-level runtimes). Higher-level capabilities (Dynamic UI, Rules/Decisions, Expressions, Transforms, Templates, Workflows, Registry/Control Plane) are planned as optional modular layers built _on top of_ Core per [platform-architecture.md](platform-architecture.md), sequenced after Core hardening (semantic constraints, diff, lifecycle).
9. **Dimension-Agnostic `Scope` Labels (`map[string]string`):** `engine.Scope` and `engine.Provenance.Scope` use arbitrary validated key-value labels (e.g., `{"region": "eu", "plan": "pro"}` or `{"tenant": "acme", "environment": "prod"}`) rather than hardcoded `Tenant`/`Environment` fields, preserving full JSON compatibility with existing `tenant`/`environment` overlays while supporting any scoping dimension.
10. **Domain-Neutral Showcase Policy:** Public docs, runnable examples, and new packs showcase generic, reusable use cases (e.g., service policies, routing/allocation weights, views/schemas) so any developer can adopt Core for their own domain complexity (original domain motivation remains preserved as historical context in [handoff.md](handoff.md)).

---

## Open Questions for Upcoming Milestones

- **Per-target overlay composition:** Settled for v1: ordered per-target overlay stacking via explicit caller slice order (`ApplyOverlays` / `Resolver.Resolve`) with duplicate overlay detection (`OVERLAY_DUPLICATE`), opt-in explicit `{"$op": "remove"}`, keyed-array patching, and opt-in `allowObjectValues`; implicit overlay discovery remains disallowed.
- **Declarative semantic constraints:** Implemented via `Kind.Spec.Constraints` (`sum-equals`, `unique-by`, `member-of`, `ref-member-of` with terminal `@keys`, and `json-string`), plus pure Go hooks (`KindRegistry.RegisterValidator`) and declarative expression bundles (`expr.RegisterSpecValidators`).
- **Deterministic `diff` module:** Implemented in `engine/diff.go` (`DiffGraphs`, `DiffResolvedDefinitions`, `DiffDefinitions`) and exposed via `orphyl diff`.

---

## Roadmap (P0–P7)

| Phase                                       | Objective                                                                                            | Status    | Exit Criterion                                            |
| ------------------------------------------- | ---------------------------------------------------------------------------------------------------- | --------- | --------------------------------------------------------- |
| **P0 — Definition core**                    | Kinds, schemas, definitions, exact versions, references, graph                                       | Done (v0) | Valid definitions and cycle-free graph                    |
| **P1 — Composition**                        | Limited overlays, resolve, provenance                                                                | Done (v0) | Tenant-resolved graph with provenance                     |
| **P2 — Semantic Constraints**               | Declarative cross-definition membership, numeric sum, and uniqueness (`Kind.Spec.Constraints`)       | Done (v0) | Constraints validated across base and overlaid graphs     |
| **P3 — Generality proof**                   | Add unrelated kind/pack (`service_policy`)                                                           | Done (v0) | No core code changes                                      |
| **P4 — Multi-Target Composition & `diff`**    | Multi-target overlays (extended to ordered per-target stacking in Overlay v1), complex generic graphs, and deterministic `diff` | Done (v0) | Multi-target graphs resolve and diff deterministically     |
| **P5 — Migration**                          | Explicit version upgrades (`migrate/` + `orphyl migrate`)                                            | Done (v0) | Old instances upgraded safely into immutable snapshots     |
| **P6 — Product validation**                 | Test with other developers/users                                                                     | Pending   | Evidence of adoption and differentiation                  |
| **P7 — Expansion**                          | Modular platform capabilities built on Core (`studio/`, `decision/`, `expr/`, `transform/`, `template/`, `workflow/`, `ui/`) | In Progress | UI (`studio/`), decision (`decision/`), expressions (`expr/`), transforms (`transform/`), templates (`template/`), workflows (`workflow/`), Dynamic UI (`ui/`) |
