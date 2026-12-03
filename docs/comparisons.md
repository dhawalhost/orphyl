# Orphyl Core vs. Alternatives

> **Audience:** Backend and Platform Engineers building multi-tenant SaaS backends, Go services, or internal configuration platforms.  
> **Scope:** Compares **Orphyl Core** as implemented today (`engine/`, `pack/`, `migrate/`, `cmd/orphyl/`) against common engineering alternatives—honestly, including where Orphyl is *not* the right tool.

---

## 1. Quick Positioning Summary

**Orphyl Core is:**
- An **embeddable Go library and CLI** for **typed definition graphs** stored as canonical JSON snapshots.
- A deterministic composition engine supporting **constrained per-target tenant/environment overlays** without forking base definitions.
- A built-in lifecycle layer providing **RFC 6901 leaf-level provenance**, **declarative cross-definition semantic constraints**, **deterministic structural diff**, and **declarative Kind version migration with overlay compatibility checks**.

**Orphyl Core is NOT:**
- Not a Turing-complete config generation language (like CUE/Jsonnet/Dhall).
- Not a Kubernetes YAML manifest patcher (like Kustomize/Helm).
- Not a hosted SaaS feature flag control plane (like LaunchDarkly) or general runtime policy engine (like OPA).

---

## 2. Side-by-Side Comparison Matrix

| Dimension | Orphyl Core | Git + JSON Schema + Custom Go | CUE / Jsonnet / Dhall | Kustomize / Helm | LaunchDarkly / OpenFeature | OPA (Rego) |
|---|---|---|---|---|---|---|
| **Primary unit** | Typed, versioned JSON definition DAG | Files + ad-hoc directory loader | Evaluated language module | Kubernetes YAML manifests | Boolean / multivariate runtime flags | Policy decision (`allow` / `data`) |
| **Embeddable Go library (no sidecar/service)** | Yes (`engine/`, `migrate/`) | Hand-rolled | Yes (CUE Go API / go-jsonnet) | CLI / cluster-oriented | SDK + flag backend | Yes (Go SDK) |
| **Immutable exact-version pinning (`kind/id@v`)** | Enforced (`latest` disallowed, SHA-256 hash) | Manual discipline | Manual / package tags | Chart tags / Git SHA | Runtime targeting rules | Bundle revisions |
| **Safe tenant overlays without forks** | Restricted `replace-scalar`, `map-entry-*` with `min`/`max`, `<=1` overlay/target | Must build merge + policy yourself | Full language unification/merge | Strategic merge / JSON Patch (K8s-centric) | Targeting rules per key | Custom data overlays |
| **Cross-definition semantic guardrails** | Built-in `unique-by`, `sum-equals` (`big.Rat`), `ref-member-of` | Custom Go validation code | Expressible in CUE/Dhall (custom constraints) | None natively (needs policy agent) | None across structured configs | Built-in via Rego rules |
| **Leaf-level provenance (`base` vs. `overlay`)** | Built-in RFC 6901 map per node | Hand-rolled | Partial (`cue eval` / debugging) | Rendered YAML only | Evaluation reason (flag-level) | Decision logs / explain |
| **Deterministic graph diff** | Built-in (`DiffGraphs`) with provenance | External `diff` / JSON diff libs | Text / evaluated diff | `kubectl diff` / `helm diff` | Flag audit log in SaaS | Custom |
| **Explicit schema migration + overlay breakage check** | Built-in (`migrate/`, `orphyl migrate`) | Ad-hoc scripts | Manual refactors | Manual chart upgrades | Deprecation in UI | Manual Rego updates |
| **Authoring format / learning curve** | Plain JSON + JSON Schema + 4 migration ops | Familiar JSON | New language semantics | YAML + Go templates / patches | Web UI / JSON flags | Rego logic language |

---

## 3. Deep-Dive Tradeoffs

### vs. Git + JSON Schema + Custom Go Loader
Every Go team starts here: JSON files in Git, `santhosh-tekuri/jsonschema`, and 100 lines of `filepath.WalkDir`.

- **Pick Git + JSON Schema when:** configs are flat or single-file, all environments share one file or copy-paste per tenant, and you don't need graph-level dependency validation or field-level provenance.
- **Pick Orphyl when:** you start re-inventing:
  1. Versioned object references between configs (without broken links or accidental cycles),
  2. Multi-tenant customization where tenants **must not** edit arbitrary fields or exceed policy guardrails (`min`/`max`, `sum-equals`, `ref-member-of`),
  3. Answering *"which tenant overlay set `/spec/weights/v2` to 50?"* in production incidents (`Provenance`), and
  4. Safely upgrading schemas from `v1` to `v2` without silently breaking existing tenant overrides (`migrate/`).
- **Together:** Git stores Orphyl packs; Orphyl supplies the validated graph/overlay/provenance engine inside your Go binary instead of ad-hoc loader glue.

### vs. CUE / Jsonnet / Dhall
Programmable config languages excel at generating complex static config structures using functions, comprehensions, and lattice unification.

- **Pick CUE / Jsonnet / Dhall when:** platform engineers want DRY programmable abstractions, loops, functions, and compile-time config synthesis in CI before deploying static artifacts.
- **Pick Orphyl when:**
  - Configs and tenant overrides come from **multiple actors, UIs, APIs, or DB rows**—not just engineers editing `.cue` files. Accepting arbitrary CUE/Jsonnet evaluation from tenants or less-trusted config authors creates sandboxing, termination, and blast-radius problems.
  - You explicitly want **bounded, non-Turing-complete JSON + finite extension points** (`Kind.Spec.Overrides`) so a tenant can tune `/max_attempts` within `[1, 6]` without being allowed to rewrite references or structural topology.

### vs. Kustomize / Helm
- **Pick Kustomize / Helm when:** you are deploying Kubernetes workloads (`Deployment`, `Service`, `Ingress`) into clusters.
- **Pick Orphyl when:** you are managing **application-level domain configurations inside your own backend services** (service policies, routing weights, tenant plans, schema/view definitions, quota rules) that live in Go services or databases, not K8s API objects.

### vs. LaunchDarkly / OpenFeature
- **Pick Feature Flags when:** you need low-latency boolean toggles, percentage rollouts, user-segment targeting, or streaming SaaS dashboards for runtime flag evaluation.
- **Pick Orphyl when:** you have **structured, interconnected configuration graphs** with invariants across nodes (e.g., weighted pools summing to 100%, route targets belonging to an immutable pool snapshot, service endpoints pinning exact retry policies).
- **Together:** Feature flags answer *"is tenant X routed to `v2` right now?"*; Orphyl answers *"is the `v2` config graph for tenant X valid, self-consistent, and explainable?"*

### vs. OPA (Open Policy Agent)
- **Pick OPA / Rego when:** you need an expressive yes/no authorization or admission decision engine over arbitrary request payloads.
- **Pick Orphyl when:** you need **stateful snapshot composition**—resolving a versioned graph with restricted tenant overrides, provenance tracking, structural diffing, and schema migrations—and only need Orphyl's small declarative constraint set (`unique-by`, `sum-equals`, `ref-member-of`) rather than full Datalog/Rego policies.

---

## 4. When NOT to Use Orphyl

Do **not** force-fit Orphyl if any of the following describe your problem:

1. **Simple key-value app settings or `.env` flags:** Viper, `envconfig`, or plain JSON + `jsonschema` is simpler and has zero graph overhead.
2. **No per-tenant / per-environment overrides without forking:** If static Git files per environment work cleanly today, adding Kind/Overlay contracts buys little.
3. **Kubernetes deployment manifests:** Use Helm, Kustomize, or ArgoCD.
4. **You need general runtime expressions, workflows, or decision tables right now:** CEL/expressions, rules/decision tables, transforms, and hosted registry UIs are planned *Platform layers* above Core (see [platform-architecture.md](platform-architecture.md)), **not shipped in v0 Core today**.
5. **You are looking for a turnkey multi-language SaaS control plane today:** v0 is an **embeddable Go library + CLI + JSON pack format**. Non-Go services must either wrap the CLI/build a thin Go microservice (as shown in [examples/http-config-service](../examples/http-config-service/main.go)) or wait for future control-plane APIs.
6. **You require multi-overlay stacking or array-element patching inside overlays today:** Orphyl v0 intentionally restricts overlays to **at most 1 overlay per target definition**, no `null` deletions, and no array targets (`OVERLAY_ARRAY_NOT_ALLOWED`, `OVERLAY_STACKING_NOT_SUPPORTED`). If your workflow fundamentally depends on N-layer inheritance hierarchies or array-item patches right now, validate that gap explicitly during [product validation](product-validation.md) before adopting.
