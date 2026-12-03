# Orphyl — P6 Product Validation Kit

> **Target Audience:** Backend & Platform Engineers building multi-tenant SaaS backends, Go services, or internal configuration platforms.  
> **Status:** Kit ready (`In Progress`). Technical validation (P0–P5) does not prove product-market fit ([handoff.md](handoff.md) §15.10). **P6 stays `In Progress` until external developer sessions provide real adoption and differentiation evidence.**

---

## P6 Exit Criteria

Before promoting **P6 — Product validation** to `Done` or starting **P7 (Platform expansion)**:
1. **5+ external backend/platform engineers** (who did not design Orphyl) complete Part 1 (and ideally Part 2) + the Part 5 interview.
2. **Evidence logged** in Part 6 with concrete friction points, comparison objections, and top requested capabilities.
3. **Clear signal on three questions:**
   - Does the combination of typed graphs + constrained overlays + provenance + migration beat ad-hoc Git + JSON Schema or CUE/flags for their real workload?
   - Which provisional v0 constraint hurts real adoption first (`<=1` overlay per target, no array targets, no `null` deletion, JSON-only syntax)?
   - Which next capability deserves priority (commit cleanly & ship v0 Core, relax a specific overlay limit, or build a Platform layer such as expressions/UI/registry)?

---

## Part 1 — 5-Minute Hands-On Walkthrough (4 Differentiated Moments)

Run every command from the repository root. Each demonstrates one core Orphyl capability without bespoke glue code.

### Moment 1: Bounded Tenant Customization + Provenance (No Forks, No Unsafe Merges)

Resolve an API endpoint pinning `retry_policy/standard_retry@1.0.0` with the `enterprise` tenant overlay targeting that transitive dependency:

```bash
go run ./cmd/orphyl resolve \
  --pack ./packs/service_policy \
  --root service_endpoint/billing_api@1.0.0 \
  --tenant enterprise \
  --overlay ./packs/service_policy/overlays/enterprise_retry.json
```

What to inspect:
- `definitions["retry_policy/standard_retry@1.0.0"].definition.spec`: `max_attempts` is `5` and `strategy` is `"exponential"`, while `backoff_ms` stays `200`.
- `definitions["retry_policy/standard_retry@1.0.0"].provenance`: leaf-level attribution distinguishes `"source": "overlay"` (`/spec/max_attempts`, `/spec/strategy`) from `"source": "base"` (`/spec/backoff_ms`).
- **Safety proof (atomic rejection):** Run the Go embedding demo to see an out-of-bounds overlay (`max_attempts: 99` > Kind max `10`) rejected atomically with `OVERLAY_CONSTRAINT_VIOLATION` while leaving the base snapshot untouched:

```bash
go run ./examples/service-policy-client
```

### Moment 2: Cross-Definition Semantic Guardrails (Zero Custom Go Validators)

Validate and resolve the generic `traffic_routing` pack with multi-target overlays (`beta_canary` + `beta_rate_limit`):

```bash
go run ./cmd/orphyl validate --pack ./packs/traffic_routing

go run ./cmd/orphyl resolve \
  --pack ./packs/traffic_routing \
  --root gateway_route/api_gateway@1.0.0 \
  --tenant beta \
  --overlay ./packs/traffic_routing/overlays/beta_canary.json \
  --overlay ./packs/traffic_routing/overlays/beta_rate_limit.json
```

What to inspect:
- Kind [traffic_policy.json](../packs/traffic_routing/kinds/traffic_policy.json) enforces three declarative invariants without Go plugins:
  - `unique-by` on `/routes/*/name`
  - `ref-member-of` verifying `/routes/*/backend` exists in `backend_pool/api_pool@1.0.0`
  - `sum-equals: 100` across `/weights/*` via exact `math/big.Rat` arithmetic.
- Two distinct nodes in the same resolved graph (`traffic_policy/canary_rollout@1.0.0` and `rate_limit/default_limit@1.0.0`) are overlaid in one deterministic pass (`<=1` overlay per target).

### Moment 3: Deterministic Multi-Target Graph Diff

Inspect exact RFC 6901 field changes + provenance shifts between the base graph and the multi-overlay `beta` graph:

```bash
go run ./cmd/orphyl diff \
  --pack ./packs/traffic_routing \
  --root gateway_route/api_gateway@1.0.0 \
  --tenant beta \
  --overlay ./packs/traffic_routing/overlays/beta_canary.json \
  --overlay ./packs/traffic_routing/overlays/beta_rate_limit.json
```

What to inspect:
- Every modified node lists sorted field changes with explicit `before`, `after`, `beforeSource`, and `afterSource` provenance pointers.

### Moment 4: Explicit Kind v1 → v2 Upgrade & Overlay Compatibility Report

Preview upgrading `retry_policy/standard_retry@1.0.0` to `2.0.0` (`backoff_ms` renamed to `initial_backoff_ms`, required `jitter: true` added, `"fixed"` mapped to `"constant"`, `/max_attempts` max tightened to `6`):

```bash
go run ./cmd/orphyl migrate \
  --pack ./packs/service_policy \
  --migration ./packs/service_policy/migrations/retry_policy_1_to_2.json \
  --target retry_policy/standard_retry@1.0.0 \
  --new-version 2.0.0 \
  --overlay ./packs/service_policy/overlays/enterprise_retry.json
```

What to inspect:
- `definition`: brand-new immutable `retry_policy/standard_retry@2.0.0` pinning `kindVersion: "2.0.0"` (`1.0.0` untouched).
- `overlays`: `Overlay/enterprise-retry@1.0.0` retargets cleanly to `2.0.0` (`"compatible": true`), whereas any tenant overlay with `max_attempts > 6` is flagged before rollout with `OVERLAY_CONSTRAINT_VIOLATION`.
- `dependents`: `service_endpoint/billing_api@1.0.0` is reported at `/spec/retry_policy` so teams opt in explicitly rather than silently breaking pinned consumers.

---

## Part 2 — 15-Minute "Build & Break Your Own Pack" Task

Give an external engineer a temporary directory (`mkdir -p /tmp/orphyl-eval/{kinds,definitions,overlays}`) and ask them to model a realistic piece of their own backend config—or use this default prompt:

> *"Create a 2-Kind pack: `quota_pool@1.0.0` (declares named resource tiers like `api`, `burst`) and `tenant_plan@1.0.0` (pins `quota_pool@1.0.0`, splits percentage allocations across tiers summing to `100`, and allows tenants to override `/rate_limit_rps` between `10` and `500` and `/allocations/*` weights).*  
> *1. Validate the pack with `orphyl validate`.*  
> *2. Create a tenant overlay violating either `sum-equals: 100`, `ref-member-of`, or `rate_limit_rps > 500`, and verify rejection.*  
> *3. Fix the overlay and run `orphyl diff`."*

### Friction Checkpoints to Measure While Observing (Do Not Help Too Early)

1. **Time to first valid `Kind` + `Definition`:** Where did they stall (JSON Schema, `ReferenceRule` paths, `kindVersion` pinning, `additionalProperties`)?
2. **Error actionability:** Did `*engine.Error` (`code`, `artifact`, `path`, `message`) immediately tell them what to fix?
3. **Constraint clarity:** Did `path`, `ref_path`, `target_path`, and `*` wildcard semantics make sense without reading `engine/` source?
4. **Overlay boundaries:** Did the `<=1` overlay/target, no-array, no-`null`-deletion rules feel helpful or immediately block their mental model?
5. **Embedding fit:** Looking at [examples/service-policy-client/main.go](../examples/service-policy-client/main.go), how well does the Go API fit how their service loads/caches config today?

---

## Part 3 — Measured Core Performance Snapshot

Reproducible benchmarks in [engine/benchmark_test.go](../engine/benchmark_test.go) using realistic layered DAGs (`resource_pool` + `service_node` with typed `deps`, `ref-member-of`, `unique-by`, `sum-equals`, and multi-target overlays):

- **Command:** `go test -run=^$ -bench=. -benchmem -benchtime=300ms ./engine`
- **Environment:** `go1.26.2 darwin/arm64` (`Apple M3 Pro`, 11 cores)

| Benchmark | Workload | ns/op | B/op | allocs/op |
|---|---|---|---|---|
| `BenchmarkDefinitionStorePut` | Single node schema validate + canonicalize + SHA-256 | 23,488 (~23.5 µs) | 19,330 | 398 |
| `BenchmarkResolveSmallGraph_Base` | 5-node DAG (+ leaf pool), no overlays | 138,028 (~0.14 ms) | 156,257 | 2,698 |
| `BenchmarkResolveSmallGraph_Overlaid` | 5-node DAG, 2 non-overlapping overlays | 173,579 (~0.17 ms) | 220,127 | 4,115 |
| `BenchmarkResolveDAG50_Base` | 50-node DAG (+ leaf pool), no overlays | 1,254,243 (~1.25 ms) | 1,553,113 | 26,899 |
| `BenchmarkResolveDAG50_MultiOverlay` | 50-node DAG, 3 distinct target overlays | 1,258,583 (~1.26 ms) | 1,647,238 | 28,944 |
| `BenchmarkResolveDAG200_MultiOverlay` | 200-node DAG, 3 distinct target overlays | 4,999,376 (~5.00 ms) | 6,309,870 | 109,538 |
| `BenchmarkResolveDAG50_Parallel` | Concurrent `b.RunParallel` on 50-node DAG (3 overlays) | 621,700 (~0.62 ms/op throughput) | 1,648,027 | 28,960 |
| `BenchmarkDiffGraphs50` | Structural + provenance `DiffGraphs` on 50-node DAG | 405,836 (~0.41 ms) | 410,779 | 8,260 |

*Note: Typical production services resolve once per config refresh/cache miss or dry-run write (~0.14–5.0 ms sub-millisecond-to-few-ms range), well suited for synchronous HTTP admin dry-runs and startup/refresh pipelines.*

---

## Part 4 — Critical Hypothesis Scorecard (Testing `docs/handoff.md` §15 Risks)

Every hypothesis directly tests one failure mode warned about in [handoff.md](handoff.md) §15:

| ID | Risk (`handoff.md`) | Hypothesis | What Would Falsify It | Status |
|---|---|---|---|---|
| **H1** | §15.1 Config DB trap | Developers recognize clear value beyond "Git + JSON Schema + custom loader" once multi-tenant overlays, provenance, and constraints appear together. | 3+ engineers say *"I'd still just write a 150-line loader + JSON Schema check myself."* | Unvalidated |
| **H2** | §15.2–15.3 Schema limits | P2 declarative constraints (`sum-equals`, `unique-by`, `ref-member-of`) cover most common cross-field/cross-node invariants without custom Go plugins. | Engineers immediately hit an unexpressible rule in their first real Kind (e.g., cross-field `a < b` or conditional requirements). | Unvalidated |
| **H3** | §15.4 Overlay complexity | Restrictive v0 overlays (no array targets, no `null` deletion, `<=1` overlay per target) feel like safe guardrails rather than dealbreakers. | Engineers reject v0 immediately because they need tenant + env stacking (`>1` overlay/target) or array item overrides. | Unvalidated |
| **H4** | §15.5 Lifecycle friction | Explicit `kindVersion` pinning + `orphyl migrate` overlay compatibility reports make schema upgrades predictable instead of tedious. | Engineers find manual `Kind`/`Definition` version bumping too heavyweight compared to mutable in-place files. | Unvalidated |
| **H5** | §15.6 Provenance complexity | Effective leaf provenance (`Provenance`) + `DiffGraphs` materially speed up config debugging without needing full historical audit trails on day 1. | Engineers ignore provenance or demand historical blame/who-changed-when logs immediately. | Unvalidated |
| **H6** | §15.7 Consumer complexity | Thin Go integration (`engine` + `pack`) leaves host apps clean rather than requiring heavy post-resolution parsing boilerplate. | Engineers complain unmarshaling per-node `Definition.Spec` JSON in Go still requires too much boilerplate. | Unvalidated |
| **H7** | §15.8 Market differentiation | Positioning Orphyl alongside (not against) Git/CUE/Feature Flags resonates as a distinct niche for multi-tenant domain config graphs. | Engineers categorize Orphyl purely as "worse CUE" or "YAML-less Kustomize" and see no distinct niche. | Unvalidated |

---

## Part 5 — 20-Minute Developer Interview Script

Keep questions anchored in **concrete past work** rather than hypothetical praise:

### A. Past Behavior & Pain (5 minutes — before showing Orphyl)
1. *"Walk me through the last time your team had to support per-tenant or per-environment configuration overrides in a backend service. How did you store, validate, and merge them?"*
2. *"What broke in production—or slowed down a schema change—because of configuration structure, bad overrides, or unclear defaults?"*
3. *"How do you currently answer 'why does tenant X have value Y for setting Z right now?'"*
4. *"Why haven't you replaced that setup with CUE, Jsonnet, OPA, or a feature flag tool?"*

### B. Live Reaction to Part 1 / Part 2 (10 minutes — observe silently)
5. *"As you ran the 4 CLI moments / built your mini-pack, where did your mental model clash with Orphyl?"*
6. *"Look at `docs/comparisons.md`: which alternative is closest to what you'd actually compare Orphyl against internally, and why?"*
7. *"Look at the v0 overlay limits (`<=1` overlay per target, no arrays, no `null` deletion). Which one—if any—would stop you from modeling your real system today?"*

### C. Adoption Commitment & Next Priority (5 minutes)
8. *"If you had a greenfield multi-tenant Go service next Monday, what specific hurdle would prevent you from importing `orphyl/engine`?"*
9. *"If we could build only ONE thing next—between relaxing overlay stacking (`tenant` + `env`), array-keyed overlays, typed Go codegen for specs, expression rules (CEL), or a lightweight admin/registry UI—which single one would unblock real usage for you, and why?"*

---

## Part 6 — Living Validation Evidence Log

Record one row per external developer session below:

| Date | Persona / Stack | Walkthrough / Task Time | Strongest Differentiated Signal | Top Friction / Blocker | Would Try in Real Service? | Top Requested Next Capability |
|---|---|---|---|---|---|---|
| *(pending external sessions)* | — | — | — | — | — | — |
