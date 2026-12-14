<p align="left">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/orphyl-horizontal-reversed.svg" />
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/orphyl-horizontal-color.svg" />
    <img src="docs/assets/orphyl-horizontal-color.svg" alt="Orphyl" height="40" />
  </picture>
</p>

# Orphyl

_Definitions. Composed._

**Orphyl** is a definition graph engine for building complex, connected, versioned, and safely customizable application configurations.

Orphyl makes complex application definitions reusable, connected, versioned, safely customizable, and explainable—without forcing applications to build that infrastructure themselves.

> **Status:** Public Preview / Beta (`v0.x`) — embeddable Go engine and modular Layer 2 runtimes; Go API and JSON spec remain provisional on `v0.x` until the `v1.0` lock. See [CHANGELOG.md](CHANGELOG.md) and [docs/status.md](docs/status.md).

## Capabilities

- **Pack-driven Kind registration** (`KindRegistry`): JSON Schema (Draft 2020-12) compilation, external `$ref` blocking, single/polymorphic reference rules (`target_kind`, `target_kinds`, `"*"`), override policies, opt-in per-Kind versioning (`"strict"` default vs. `"unversioned"`), metadata `labels`/`annotations`, and multi-version Kind coexistence.
- **Definition snapshots & Release Bundles** (`DefinitionStore`, `FreezeBundle`): Strict `kind/id@version` immutable snapshots (or atomic in-place updates for `"unversioned"` leaf Kinds), canonical SHA-256 content hashes, required explicit Kind schema version pinning (`metadata.kindVersion`), and self-contained immutable `Bundle` snapshots (`VerifyBundle`, `Bundle.Reader`).
- **Typed References, Graph Materialization, & Impact Analysis** (`BuildGraph`, `Materialize`, `FindDependents`): Exact/unversioned/polymorphic reference validation, cycle detection with cycle path reporting, deterministic topological order, recursive nested-tree expansion with remapped provenance (`Materialize`), and direct/transitive reverse impact lookups (`FindDependents`).
- **Constrained Overlay Composition** (`Resolver`): Explicit scope-labeled overlays (`key=value` dimensions such as `tenant`, `environment`, `region`, `plan`; ordered per-target stacking), declared override points (`replace-scalar`, `replace-value`, `map-entry-add-or-replace`, `map-entry-replace`, `array-entry-upsert`, `array-entry-replace` by `keyField`) with `min`/`max` bounds, opt-in `allowObjectValues`, and opt-in `allowRemove` (`{"$op": "remove"}`), atomic failure, and final schema + reference + constraint validation.
- **Declarative Semantic Constraints, Multi-Error Reporting, & Go Validator Hooks** (`Kind.Spec.Constraints`, `RegisterValidator`, `RegisterGraphValidator`, `ValidateDefinitionAll`, `ValidateGraphAll`): Domain-agnostic `sum-equals` (exact `big.Rat`), `unique-by`, `json-string`, intra-doc `member-of`, cross-definition `ref-member-of` rules (supporting `@keys` map-key sets), full multi-error collection (`ValidationErrors`), plus per-Kind and cross-node Go (`RegisterGraphValidator`) and `expr` validator hooks, alongside generic `DecodeSpec` / `DecodeSnapshotSpec` / `MaterializeInto` helpers.
- **DB-Ready Lazy Resolution & Version Binding** (`SnapshotReader`, `NewCachedReader`, `PinDefinitionReferences`, `BindOverlayTargets`): Read-only graph resolution directly over external stores (Postgres/Mongo) without preloading, paired with explicit host-boundary version pinning.
- **Effective Provenance & Deterministic `diff`** (`BuildProvenance`, `DiffGraphs`): Canonical per-definition RFC 6901 JSON Pointer provenance inside `ResolvedDefinition.Provenance`, plus deterministic structural and provenance diffing across versions or tenant overlays.
- **Explicit Version Migration** (`migrate/` + `orphyl migrate`): Declarative Kind version upgrades (`rename-field`, `set-default`, `remove-field`, `map-value`) generating new immutable snapshots, overlay compatibility checks, and downstream dependent impact lists without mutating existing graphs.
- **Orphyl Studio UI & API** (`studio/` + `orphyl studio`): Optional local React + TypeScript + Tailwind Control Plane UI (embedded in the Go binary) and HTTP API built on Core for schema-driven Definition authoring, bounded Overlay building, interactive DAG/provenance/diff exploration, migration dry-runs, and decision evaluation.
- **Decision Engine & Pure Expressions** (`decision/`, `expr/`, `packs/decisions/`, `orphyl evaluate`): Pure deterministic decision table evaluator (`first`, `unique`, `priority`, `collect` hit policies; 16 built-in operators including string/regex + `inputField` comparisons; `when.expr`; computed `{"$expr": "..."}` outputs; pre-compiled `CompiledTable`; extensible customer operators via `decision.Evaluator.RegisterOperator`) with condition traces linked to Orphyl parameter provenance.
- **Data Transformation Engine** (`transform/`, `packs/transforms/`, `orphyl transform`): Pure declarative JSON-to-JSON mapping pipelines (`build` and `patch` modes; `copy`, `set`, `remove`, `project`, `map-array` operations; `when` / `filter` / `out(...)` chaining; `{"$expr"}` & `{"$param"}` template directives; pre-compiled `CompiledPipeline`; Studio `POST /api/v1/transforms/execute`) with per-step traces and parameter provenance.
- **Template Engine** (`template/`, `packs/templates/`, `orphyl render`): Pure versioned text/Markdown/HTML/JSON/URL templates (`body` and multi-part `parts`; `{{@slot}}` & `slot()` copy overrides; `{{#if}}`/`{{#each}}` blocks; format-aware auto-escaping + raw `{{{...}}}`; pre-compiled `CompiledTemplate`; Studio `POST /api/v1/templates/render`) with slot and parameter provenance.
- **Workflow Engine** (`workflow/`, `packs/workflows/`, `orphyl run`): Pure declarative DAG orchestrator composing `decision`, `transform`, `template`, `action`, and `set` steps in deterministic topological order (`when` & `dependency_skipped` propagation with `runOnSkippedDep`; host `ActionFunc` callbacks; `--dry-run` mode; `context.Context` cancellation; pre-compiled `CompiledWorkflow`; Studio `POST /api/v1/workflows/run`) with per-step and workflow-level provenance.
- **Dynamic UI Engine** (`ui/`, `packs/ui/`, `orphyl ui`): Pure declarative form, detail, and wizard specification evaluator (`sections`, `fields`, `actions`; dynamic `visibleWhen`/`disabledWhen`/`readOnlyWhen`/`requiredWhen`; `defaultExpr`/`valueExpr`; param-backed options and `big.Rat` numeric/length/regex/expr validations; pre-compiled `CompiledUI`; Studio `POST /api/v1/ui/evaluate` + live preview playground) with field and parameter provenance.

## Core Design Decisions (v0.x)

1. **Required Explicit Kind Version Pinning:** Every `Definition` must explicitly specify `metadata.kindVersion` (`DEF_MISSING_KIND_VERSION` if omitted). Adding a newer Kind version later never breaks or silently re-validates older immutable snapshots.
2. **Canonical Provenance Location:** `ResolvedGraph` stores effective-value provenance once per node inside `definitions[key].provenance` (`ResolvedDefinition.Provenance`).
3. **No-op Override Provenance:** If an overlay sets a path to the exact same value as the base snapshot, effective provenance retains `source: "base"`.
4. **Cycle Policy:** All cycles in the definition graph are rejected (`GRAPH_CYCLE_DETECTED`).
5. **External `$ref` Blocking:** Kind schemas must be self-contained; external network/filesystem `$ref` resolution is blocked (`SCHEMA_EXTERNAL_REF_BLOCKED`).
6. **Explicit Ordered Overlays (Overlay v1):** Implicit overlay discovery and `latest` versions remain rejected; distinct overlays stack in explicit caller order, deletions require `allowRemove: true` + `{"$op": "remove"}` (raw `null` stays rejected), and arrays support keyed patching via `keyField`.

## Install

Download prebuilt cross-platform binaries (`linux`, `macOS`, `windows`) from [GitHub Releases](https://github.com/dhawalhost/orphyl/releases), or install via Go:

```bash
go install github.com/dhawalhost/orphyl/cmd/orphyl@v0.6.1
```

## CLI Quickstart (`orphyl`)

```bash
# Print build version
go run ./cmd/orphyl version

# Materialize nested JSON tree with remapped provenance
go run ./cmd/orphyl materialize --pack ./packs/traffic_routing --root gateway_route/api_gateway@1.0.0 --ref-key '$ref'

# Reverse dependency / blast-radius check
go run ./cmd/orphyl impact --pack ./packs/traffic_routing --target backend_pool/api_pool@1.0.0

# Freeze and verify an immutable release bundle
go run ./cmd/orphyl bundle freeze --pack ./packs/traffic_routing --root gateway_route/api_gateway@1.0.0 --out /tmp/bundle.json
go run ./cmd/orphyl bundle verify --file /tmp/bundle.json

# Validate a pack (kinds, definitions, references, cycle-freedom)
go run ./cmd/orphyl validate --pack ./packs/media

# Inspect deterministic dependency graph
go run ./cmd/orphyl graph --pack ./packs/media --root view/delivery_overview@1.0.0

# Resolve status_mapping with explicit Acme scope overlay (--scope key=value is repeatable; --tenant/--env also work as shorthand)
go run ./cmd/orphyl resolve \
  --pack ./packs/media \
  --root status_mapping/delivery_status@1.0.0 \
  --scope tenant=acme \
  --overlay ./packs/media/overlays/acme_delivery_status.json

# Validate and resolve a second unrelated pack (service_policy)
go run ./cmd/orphyl validate --pack ./packs/service_policy
go run ./cmd/orphyl resolve \
  --pack ./packs/service_policy \
  --root service_endpoint/billing_api@1.0.0 \
  --scope tenant=enterprise \
  --overlay ./packs/service_policy/overlays/enterprise_retry.json

# Validate, resolve multi-target overlays, and diff (traffic_routing pack)
go run ./cmd/orphyl validate --pack ./packs/traffic_routing
go run ./cmd/orphyl resolve \
  --pack ./packs/traffic_routing \
  --root gateway_route/api_gateway@1.0.0 \
  --tenant beta \
  --overlay ./packs/traffic_routing/overlays/beta_canary.json \
  --overlay ./packs/traffic_routing/overlays/beta_rate_limit.json
go run ./cmd/orphyl diff \
  --pack ./packs/traffic_routing \
  --root gateway_route/api_gateway@1.0.0 \
  --tenant beta \
  --overlay ./packs/traffic_routing/overlays/beta_canary.json \
  --overlay ./packs/traffic_routing/overlays/beta_rate_limit.json

# Dry-run declarative Kind v1->v2 migration with overlay retargeting & dependent impact
go run ./cmd/orphyl migrate \
  --pack ./packs/service_policy \
  --migration ./packs/service_policy/migrations/retry_policy_1_to_2.json \
  --target retry_policy/standard_retry@1.0.0 \
  --new-version 2.0.0 \
  --overlay ./packs/service_policy/overlays/enterprise_retry.json

# Evaluate a decision table with enterprise tenant parameter overrides
printf '{"amount":2500,"risk_score":40,"region":"us","verified":true}' | go run ./cmd/orphyl evaluate \
  --pack ./packs/decisions \
  --root decision_table/request_triage@1.0.0 \
  --tenant enterprise \
  --overlay ./packs/decisions/overlays/enterprise_limits.json \
  --input -

# Transform an order payload with EU regional mapping overrides
printf '{"order":{"id":"ord-777"},"customer":{"email":" DEV@Orphyl.IO "},"items":[{"sku":"gpu-1","qty":2,"unitPrice":100}]}' | go run ./cmd/orphyl transform \
  --pack ./packs/transforms \
  --root transform_pipeline/order_projection@1.0.0 \
  --scope region=eu \
  --overlay ./packs/transforms/overlays/eu_mapping.json \
  --input -

# Render an HTML order confirmation template with EU vars + slot overlays
printf '{"orderId":"ord-888","customerName":"Alice <Admin>","items":[{"sku":"gpu-1","qty":2,"unitPrice":100}]}' | go run ./cmd/orphyl render \
  --pack ./packs/templates \
  --root template_spec/order_confirmation@1.0.0 \
  --scope region=eu \
  --overlay ./packs/templates/overlays/eu_template_vars.json \
  --overlay ./packs/templates/overlays/eu_slots.json \
  --input -

# Dry-run an end-to-end order fulfillment workflow DAG (decision -> transform -> template -> action/set) with EU overlays
printf '{"orderId":"ord-200","customerEmail":"hans@example.de","amount":1500,"riskScore":45,"region":"DE"}' | go run ./cmd/orphyl run \
  --pack ./packs/workflows \
  --root workflow_spec/order_fulfillment@1.0.0 \
  --scope region=eu \
  --overlay ./packs/workflows/overlays/eu_limits.json \
  --overlay ./packs/workflows/overlays/eu_mapping.json \
  --overlay ./packs/workflows/overlays/eu_template_vars.json \
  --overlay ./packs/workflows/overlays/eu_slots.json \
  --dry-run \
  --input -

# Evaluate a Dynamic UI onboarding form with EU VAT + credit ceiling overlays
printf '{"accountType":"business","contactEmail":"ops@eu.de","country":"NL","companyName":"Acme BV","creditLimit":15000,"vatNumber":"NL12345678B01"}' | go run ./cmd/orphyl ui \
  --pack ./packs/ui \
  --root ui_spec/onboarding_form@1.0.0 \
  --scope region=eu \
  --overlay ./packs/ui/overlays/eu_ui_config.json \
  --overlay ./packs/ui/overlays/eu_onboarding_form.json \
  --input -

# Launch Orphyl Studio (local HTTP API + schema-driven Web UI at http://127.0.0.1:8080)
go run ./cmd/orphyl studio --pack ./packs/traffic_routing
```

## Examples

See [examples/README.md](examples/README.md) for complete runnable integration apps:

```bash
# 1. Pack-backed HTTP microservice (endpoint + retry policy resolution, overlay dry-run)
go run ./examples/http-config-service --demo --pack ./packs/service_policy

# 2. Programmatic code-first Go embedding (zero disk I/O, transitive retry_policy overlay)
go run ./examples/service-policy-client
```

## Running Tests & Building

Run the full Go + Studio UI verification suite or individual targets via the root `Makefile`:

```bash
# Full check: typecheck + build Studio UI, go vet, and go test -race
make check

# Build Studio UI + orphyl CLI binary (or `make build-go` without Node.js)
make build

# Run Go checks directly
make test        # go test -race ./...
make vet         # go vet ./...
go test -v ./...
```

> **Studio Frontend Assets:** `studio/web/dist/` is checked in so Go users can run `go install`, `go run ./cmd/orphyl studio`, and `go test ./...` without Node.js. When editing `studio/ui/`, rebuild embedded assets with `make ui-build` (or `go generate ./studio`).

## Documentation

- [Core Engine Architecture](docs/core-architecture.md) — standalone Core (`engine/`, `pack/`, `cmd/orphyl/`) boundaries, package map, resolution pipeline, determinism guarantees, and deltas vs. the original handoff.
- [Platform & Capabilities Architecture](docs/platform-architecture.md) — planned modular platform layers built _on top of_ Core (Dynamic UI, Rules/Decisions, Expressions, Templates, Transforms, Workflows, Registry/Control Plane).
- [Open-Core Architecture & SaaS Boundary](docs/open-core-architecture.md) — two-repo separation between open-source `orphyl` and a closed-source Layer 3 SaaS Control Plane, extension seams, and multi-tenant execution guardrails.
- [Provisional v0 Specification](docs/spec-v0.md) — envelope schemas, typed references, overlay rules, effective provenance, and complete error code reference.
- [Pack Authoring Guide](docs/pack-authoring.md) — pack layout, authoring Kinds/Definitions/Overlays, and troubleshooting.
- [Embedding & CLI Reference](docs/embedding-and-cli.md) — Go library integration guide and `orphyl` CLI commands.
- [Project Status & Roadmap](docs/status.md) — completed milestones, provisional v0 decisions, and open design questions.
- [Changelog](CHANGELOG.md) — release history from `v0.1.0` onward.
- [Architecture & Development Handoff](docs/handoff.md) — original design export, product thesis, and domain examples.

## License

Licensed under the [Apache License, Version 2.0](LICENSE).
