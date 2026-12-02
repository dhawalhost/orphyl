# Orphyl (v0 Prototype)

**Orphyl** is a definition graph engine for building complex, connected, versioned, and safely customizable application configurations.

Orphyl makes complex application definitions reusable, connected, versioned, safely customizable, and explainable—without forcing applications to build that infrastructure themselves.

> **Status:** Provisional v0 prototype (specification not locked).

## Capabilities (v0)

- **Pack-driven Kind registration** (`KindRegistry`): JSON Schema (Draft 2020-12) compilation, external `$ref` blocking, reference rules, override policies, and multi-version Kind coexistence.
- **Immutable Definition snapshots** (`DefinitionStore`): Exact `kind/id@version` identity, canonical SHA-256 content hash, and required explicit Kind schema version pinning (`metadata.kindVersion`).
- **Typed References & Dependency Graph** (`BuildGraph`): Exact version reference validation, cycle detection with cycle path reporting, and deterministic topological dependency order.
- **Constrained Single-Overlay Composition** (`Resolver`): Single explicit tenant/environment overlay, declared override points (`replace-scalar`, `map-entry-add-or-replace`, `map-entry-replace`) with `min`/`max` bounds, atomic failure, and final schema + reference validation.
- **Effective Provenance** (`BuildProvenance`): Canonical per-definition RFC 6901 JSON Pointer provenance inside `ResolvedDefinition.Provenance`, attributing every leaf path to either `base` or `overlay`.

## Provisional v0 Design Decisions

1. **Required Explicit Kind Version Pinning:** Every `Definition` must explicitly specify `metadata.kindVersion` (`DEF_MISSING_KIND_VERSION` if omitted). Adding a newer Kind version later never breaks or silently re-validates older immutable snapshots.
2. **Canonical Provenance Location:** `ResolvedGraph` stores effective-value provenance once per node inside `definitions[key].provenance` (`ResolvedDefinition.Provenance`).
3. **No-op Override Provenance:** If an overlay sets a path to the exact same value as the base snapshot, effective provenance retains `source: "base"`.
4. **Cycle Policy:** All cycles in the definition graph are rejected (`GRAPH_CYCLE_DETECTED`).
5. **External `$ref` Blocking:** Kind schemas must be self-contained; external network/filesystem `$ref` resolution is blocked (`SCHEMA_EXTERNAL_REF_BLOCKED`).
6. **Single Explicit Overlay:** Stacking (`>1` overlay), array patching, deletion (`null`), and `latest` versions are explicitly rejected in v0.

## CLI Quickstart (`orphyl`)

```bash
# Validate a pack (kinds, definitions, references, cycle-freedom)
go run ./cmd/orphyl validate --pack ./packs/media

# Inspect deterministic dependency graph
go run ./cmd/orphyl graph --pack ./packs/media --root view/delivery_overview@1.0.0

# Resolve status_mapping with explicit Acme tenant overlay
go run ./cmd/orphyl resolve \
  --pack ./packs/media \
  --root status_mapping/delivery_status@1.0.0 \
  --tenant acme \
  --overlay ./packs/media/overlays/acme_delivery_status.json

# Validate and resolve a second unrelated pack (service_policy)
go run ./cmd/orphyl validate --pack ./packs/service_policy
go run ./cmd/orphyl resolve \
  --pack ./packs/service_policy \
  --root service_endpoint/billing_api@1.0.0 \
  --tenant enterprise \
  --overlay ./packs/service_policy/overlays/enterprise_retry.json
```

## Examples

See [examples/README.md](examples/README.md) for complete runnable integration apps:

```bash
# 1. Pack-backed HTTP microservice (endpoint + retry policy resolution, overlay dry-run)
go run ./examples/http-config-service --demo --pack ./packs/service_policy

# 2. Programmatic code-first Go embedding (zero disk I/O, transitive retry_policy overlay)
go run ./examples/service-policy-client
```

## Running Tests

```bash
go test -v ./...
go test -race ./...
go vet ./...
```

## Documentation

- [Core Engine Architecture](docs/core-architecture.md) — standalone Core (`engine/`, `pack/`, `cmd/orphyl/`) boundaries, package map, resolution pipeline, determinism guarantees, and deltas vs. the original handoff.
- [Platform & Capabilities Architecture](docs/platform-architecture.md) — planned modular platform layers built *on top of* Core (Dynamic UI, Rules/Decisions, Expressions, Templates, Transforms, Workflows, Registry/Control Plane).
- [Provisional v0 Specification](docs/spec-v0.md) — envelope schemas, typed references, overlay rules, effective provenance, and complete error code reference.
- [Pack Authoring Guide](docs/pack-authoring.md) — pack layout, authoring Kinds/Definitions/Overlays, and troubleshooting.
- [Embedding & CLI Reference](docs/embedding-and-cli.md) — Go library integration guide and `orphyl` CLI commands.
- [Project Status & Roadmap](docs/status.md) — completed milestones, provisional v0 decisions, and open design questions.
- [Architecture & Development Handoff](docs/handoff.md) — original design export, product thesis, and domain examples.
