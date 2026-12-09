# Embedding Orphyl & CLI Reference

Orphyl is designed first as an embeddable Go library (`engine/` and `pack/`) with an accompanying CLI (`cmd/orphyl`).

---

## 1. Embedding Orphyl in a Go Host Application

Import the core and platform packages:
- `github.com/dhawalhost/orphyl/engine` — pure registry, store, graph, overlay, resolver, provenance, diff, and error types.
- `github.com/dhawalhost/orphyl/pack` — optional filesystem pack loader (`LoadDir`, `LoadOverlayFile`, `ValidatePack`).
- `github.com/dhawalhost/orphyl/migrate` — optional explicit Kind-version migration runner (`ValidateMigration`, `Run`, `LoadFile`, `WriteResult`).
- `github.com/dhawalhost/orphyl/decision` — pure Layer 2 Decision Engine (`RegisterDefaultKinds`, `DecisionTableKind`, `Validate`, `Evaluate`, `Compile`).
- `github.com/dhawalhost/orphyl/transform` — pure Layer 2 Data Transformation Engine (`RegisterDefaultKinds`, `PipelineKind`, `Validate`, `Execute`, `Compile`).
- `github.com/dhawalhost/orphyl/template` — pure Layer 2 Template Engine (`RegisterDefaultKinds`, `TemplateKind`, `Validate`, `Render`, `Compile`).
- `github.com/dhawalhost/orphyl/workflow` — pure Layer 2 Workflow Engine (`RegisterAllDefaultKinds`, `WorkflowKind`, `Engine`, `Validate`, `Compile`, `Run`, `RunWithOptions`).
- `github.com/dhawalhost/orphyl/ui` — pure Layer 2 Dynamic UI Engine (`RegisterDefaultKinds`, `UIKind`, `Engine`, `Validate`, `Compile`, `Evaluate`).
- `github.com/dhawalhost/orphyl/studio` — optional HTTP API and embedded React + TypeScript + Tailwind Web UI (`NewServer`, `NewServerFromPack`, `Handler()`).

> If your host app loads Kinds, Definitions, or Overlays from a database or embedded assets instead of disk, construct `engine.NewKindRegistry()` and `engine.NewDefinitionStore(reg)` directly and skip `pack.LoadDir`.

### Minimal End-to-End Go Example

```go
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

func main() {
	// 1. Load & validate a pack from disk (host may alternatively populate Registry/Store from DB).
	lp, err := pack.LoadDir("./packs/media")
	if err != nil {
		log.Fatal(err)
	}
	if err := pack.ValidatePack(lp); err != nil {
		log.Fatal(err)
	}

	// 2. Load the explicit overlay chosen by the host for this tenant/request.
	ov, err := pack.LoadOverlayFile("./packs/media/overlays/acme_delivery_status.json")
	if err != nil {
		log.Fatal(err)
	}

	// 3. Resolve deterministically (pure, no I/O).
	root, err := engine.ParseReference("status_mapping/delivery_status@1.0.0")
	if err != nil {
		log.Fatal(err)
	}

	resolver := engine.NewResolver(lp.Registry, lp.Store)
	resolved, err := resolver.Resolve(
		root,
		engine.Scope{"tenant": "acme"},
		[]engine.Overlay{ov},
	)
	if err != nil {
		// Inspect structured engine errors programmatically:
		var engErr *engine.Error
		if errors.As(err, &engErr) {
			log.Fatalf("orphyl error [%s] artifact=%s path=%s: %s", engErr.Code, engErr.Artifact, engErr.Path, engErr.Message)
		}
		if engine.HasCode(err, engine.CodeOverlayConstraintViolation) {
			// handle specific policy rejection
		}
		log.Fatal(err)
	}

	// 4. Consume effective spec and provenance from ResolvedGraph.Definitions[root.String()].
	node := resolved.Definitions[root.String()]
	var spec struct {
		StatusType string            `json:"status_type"`
		Mapping    map[string]string `json:"mapping"`
	}
	if err := json.Unmarshal(node.Definition.Spec, &spec); err != nil {
		log.Fatal(err)
	}

	fmt.Println("status_type:", spec.StatusType)
	fmt.Println("READY_FOR_EXPORT ->", spec.Mapping["READY_FOR_EXPORT"])
	fmt.Println("provenance:", node.Provenance["/spec/mapping/READY_FOR_EXPORT"])
}
```

### Host Application Responsibility Checklist

When integrating Orphyl into an application, the host owns:
- **Storage & Lifecycle:** Persisting packs/definitions/overlays and deciding which version is active for a given environment or request.
- **Auth & Scoping:** Authenticating callers and constructing trusted `engine.Scope` key-value labels (e.g., `engine.Scope{"tenant": "acme", "environment": "prod"}` or `engine.Scope{"region": "eu", "plan": "pro"}`).
- **Overlay Selection:** Deciding which explicit `engine.Overlay` stack applies in ordered precedence to a `Resolve` call.
- **Caching & Runtime Execution:** Caching `ResolvedGraph` outputs if desired and executing domain behavior (queries, status mapping, model training, UI rendering).

> **Complete Runnable Examples:** See [examples/README.md](../examples/README.md) for a pack-backed HTTP microservice ([http-config-service](../examples/http-config-service/main.go)) and a programmatic code-first microservice client ([service-policy-client](../examples/service-policy-client/main.go)).

### DB-Backed Host Integration (`SnapshotReader`, Validators, & Version Binding)

Hosts backed by Postgres, MongoDB, or other databases do not need to preload an in-memory `DefinitionStore`:

```go
// 1. Register optional pure Go validation hooks alongside Kind JSON Schemas:
_ = registry.RegisterValidator("model", "1.0.0", func(artifact string, specJSON []byte) error {
	// Return &engine.Error{Code: engine.CodeConstraintViolation, ...} for field-level pointer attribution
	return nil
})

// 2. Pin unpinned refs/overlays at write/request boundaries via active DB versions (no "latest" magic):
pinnedDef, err := engine.PinDefinitionReferences(registry, rawDef, db.ResolveActiveVersion)
snap, err := engine.ValidateDefinition(registry, pinnedDef) // canonicalized + hashed Snapshot for DB INSERT
boundOverlays, err := engine.BindOverlayTargets(overlays, db.ResolveActiveVersion)

// 3. Implement engine.SnapshotReader (Get + HasLogicalID) on your DB repo and wrap with NewCachedReader:
reader := engine.NewCachedReader(dbReader)
resolved, err := engine.NewResolver(registry, reader).Resolve(snap.Definition.Ref(), scope, boundOverlays)
```

### Custom Decision Operators & Computed Outputs (`decision/` + `expr/`)

```go
// Register customer-defined operators or expression functions on a decision.Evaluator:
ev := decision.NewEvaluator()
_ = ev.RegisterOperator(decision.OperatorDef{
	Name: "email_domain",
	Eval: func(actual, expected any) (bool, error) {
		return strings.HasSuffix(strings.ToLower(actual.(string)), "@"+strings.ToLower(expected.(string))), nil
	},
})
_ = ev.RegisterFunc("tag_score", func(args []any) (any, error) {
	return json.Number(strconv.Itoa(len(args[0].([]any)) * 10)), nil
})

// Pre-compile once on reload/startup for microsecond hot-path evaluation over Go maps:
compiled, err := ev.Compile(resolved)
res, err := compiled.EvaluateMap(map[string]any{"email": "Alice@ACME.IO", "tags": []any{"a", "b"}})
```

### Data Transformation Pipelines (`transform/` + `expr/`)

```go
// Pre-compile a resolved transform_pipeline once for low-latency Go map transformations:
compiled, err := transform.Compile(resolved)
res, err := compiled.ExecuteMap(map[string]any{
	"order":    map[string]any{"id": "ord-100"},
	"customer": map[string]any{"email": "  Alice@Acme.com "},
	"items":    []any{map[string]any{"sku": "gpu-1", "qty": 2, "unitPrice": 100}},
})
// res.Output holds the projected JSON payload; res.ParameterProvenance tracks parameter origins;
// res.Trace records per-step applied/skipped outcomes and item counts.
```

### Versioned Templates (`template/` + `expr/`)

```go
// Pre-compile a resolved template_spec once for low-latency deterministic Go map rendering:
compiled, err := template.Compile(resolved)
res, err := compiled.RenderMap(map[string]any{
	"orderId":      "ord-100",
	"customerName": "Alice <Admin>",
	"items":        []any{map[string]any{"sku": "gpu-1", "qty": 2, "unitPrice": 100}},
})
// res.Rendered / res.Parts hold format-escaped output (plain, markdown, html, json, url);
// res.SlotProvenance and res.ParameterProvenance track slot & parameter origins.
```

### Versioned Workflows (`workflow/` + `decision/` + `transform/` + `template/`)

```go
// Pre-compile and execute a resolved workflow_spec DAG with host ActionFunc handlers:
eng := workflow.NewEngine()
_ = eng.RegisterAction("send_email", func(ctx context.Context, input map[string]any, params any) (any, error) {
	return map[string]any{"sent": true, "to": input["to"]}, nil
})
compiled, err := eng.Compile(resolved)
res, err := compiled.RunMap(context.Background(), map[string]any{
	"orderId":       "ord-100",
	"customerEmail": "alice@example.com",
	"amount":        500,
	"riskScore":     20,
	"region":        "US",
})
// res.ExecutionOrder records deterministic Kahn topological order;
// res.Steps maps step IDs to StepResult (status, output, ParameterProvenance, SlotProvenance);
// pass workflow.RunOptions{DryRun: true} via RunMapWithOptions to skip action execution.
```

### Dynamic UI (`ui/` + `expr/`)

```go
// Pre-compile and evaluate a resolved ui_spec against runtime form state:
compiled, err := ui.Compile(resolved)
res, err := compiled.EvaluateMap(map[string]any{
	"accountType":  "business",
	"contactEmail": "ops@eu.de",
	"country":      "NL",
	"companyName":  "Acme BV",
	"creditLimit":  15000,
	"vatNumber":    "NL12345678B01",
})
// res.Valid, res.Values, res.Sections, res.Fields, res.Actions, res.Errors,
// res.FieldProvenance, and res.ParameterProvenance capture UI state & provenance.
```

### Multi-Tenant Execution Guardrails (`Limits`)

Every Layer 2 engine enforces conservative defaults (`DefaultLimits()`) and supports stricter per-instance bounds for untrusted or multi-tenant specs:

```go
// Expressions directly:
prog, err := expr.ParseWithLimits(src, expr.Limits{MaxSourceBytes: 8192, MaxASTDepth: 32, MaxASTNodes: 512})
val, err := prog.EvalWithLimits(env, nil, expr.Limits{MaxEvalSteps: 2000, MaxStringBytes: 65536})

// Decision, Transform, Template, Workflow, and Dynamic UI engines:
eval := decision.NewEvaluator()
_ = eval.SetLimits(decision.Limits{MaxRules: 200, MaxConditionDepth: 16, ExprLimits: expr.DefaultLimits()})

run := transform.NewRunner()
_ = run.SetLimits(transform.Limits{MaxSteps: 100, MaxArrayItems: 2000, MaxTemplateDepth: 16})

rend := template.NewRenderer()
_ = rend.SetLimits(template.Limits{MaxOutputBytes: 512 * 1024, MaxLoopIterations: 1000, MaxBlockDepth: 16})

wf := workflow.NewEngine(workflow.WithLimits(workflow.Limits{MaxSteps: 64, MaxTemplateDepth: 16}))

uiEng := ui.NewEngine()
_ = uiEng.SetLimits(ui.Limits{MaxSections: 32, MaxFields: 128, MaxOptionsPerField: 250, MaxRulesPerField: 16, MaxActions: 16})
```

---

## 2. CLI Reference (`cmd/orphyl`)

Run directly with `go run ./cmd/orphyl <command> [flags]` or build a binary:

```bash
go build -o orphyl ./cmd/orphyl
```

### Exit Codes & Error Output
- `0` — command succeeded; JSON written to `stdout`.
- `1` — execution or validation error; if the failure is an `*engine.Error`, formatted JSON (`code`, `artifact`, `path`, `message`) is written to `stderr`.
- `2` — missing/unknown subcommand or invalid CLI usage.

---

### `validate`
Loads all Kinds and Definitions from `--pack` and verifies every snapshot's typed references and cycle-freedom (`pack.ValidatePack`).

```bash
go run ./cmd/orphyl validate --pack ./packs/media
```

Example output:
```json
{
  "definitions": [
    "datadef/delivery_metrics@1.0.0",
    "status_mapping/delivery_status@1.0.0",
    "view/delivery_overview@1.0.0"
  ],
  "defsCount": 3,
  "kinds": [
    "datadef@1.0.0",
    "status_mapping@1.0.0",
    "view@1.0.0"
  ],
  "kindsCount": 3,
  "status": "valid"
}
```

---

### `graph`
Builds the cycle-free dependency DAG rooted at `--root` and prints transitive dependencies in topological order (`dependencies` before dependents) plus `edges`.

```bash
go run ./cmd/orphyl graph --pack ./packs/media --root view/delivery_overview@1.0.0
```

Example output:
```json
{
  "dependencies": [
    "datadef/delivery_metrics@1.0.0"
  ],
  "edges": {
    "datadef/delivery_metrics@1.0.0": [],
    "view/delivery_overview@1.0.0": [
      "datadef/delivery_metrics@1.0.0"
    ]
  },
  "root": "view/delivery_overview@1.0.0"
}
```

---

### `resolve`
Resolves `--root` and all transitive dependencies for optional repeatable `--scope key=value` labels (plus `--tenant` and `--env` shorthands) and one or more explicit `--overlay` JSON files (repeatable; distinct overlays targeting the same definition stack in CLI flag order).

```bash
# Base resolution (no overlay)
go run ./cmd/orphyl resolve --pack ./packs/service_policy --root service_endpoint/billing_api@1.0.0

# Scope overlay resolution on a transitive dependency (service_policy pack)
go run ./cmd/orphyl resolve \
  --pack ./packs/service_policy \
  --root service_endpoint/billing_api@1.0.0 \
  --scope tenant=enterprise \
  --overlay ./packs/service_policy/overlays/enterprise_retry.json

# Multi-target overlay resolution across distinct nodes (traffic_routing pack)
go run ./cmd/orphyl resolve \
  --pack ./packs/traffic_routing \
  --root gateway_route/api_gateway@1.0.0 \
  --tenant beta \
  --overlay ./packs/traffic_routing/overlays/beta_canary.json \
  --overlay ./packs/traffic_routing/overlays/beta_rate_limit.json
```

Output is a JSON-encoded `engine.ResolvedGraph`:
- `root`: resolved root `Reference`.
- `definitions`: map keyed by `"<kind>/<id>@<version>"`, where each entry contains `definition`, `kindVersion`, and `provenance` (RFC 6901 JSON Pointer map).
- `dependencies`: topological slice of dependency `Reference` objects (empty/omitted if none).

---

### `diff`
Compares a base resolved graph (`--root`) against an overlaid or updated resolved graph (`--after-root`, optional, defaults to `--root`) and outputs a deterministic `engine.GraphDiff` with field-level `before` / `after` values and provenance attribution.

```bash
go run ./cmd/orphyl diff \
  --pack ./packs/traffic_routing \
  --root gateway_route/api_gateway@1.0.0 \
  --tenant beta \
  --overlay ./packs/traffic_routing/overlays/beta_canary.json \
  --overlay ./packs/traffic_routing/overlays/beta_rate_limit.json
```

---

### `migrate`
Applies a declarative `Migration` file to an exact `--target` Definition snapshot, emits a new immutable `--new-version` Definition validated against `toKindVersion` (schema, typed references, and P2 constraints), retargets and dry-run validates any explicit `--overlay` files, and lists downstream dependents pinning `--target`. Pass `--out-dir` to atomically emit new JSON files when all overlays are compatible.

```bash
go run ./cmd/orphyl migrate \
  --pack ./packs/service_policy \
  --migration ./packs/service_policy/migrations/retry_policy_1_to_2.json \
  --target retry_policy/standard_retry@1.0.0 \
  --new-version 2.0.0 \
  --overlay ./packs/service_policy/overlays/enterprise_retry.json
```

---

### `studio`
Starts the local Orphyl Studio HTTP server and embedded React + TypeScript + Tailwind Web UI (`GET /`, `/api/v1/workspace`, `/api/v1/graph`, `/api/v1/resolve`, `/api/v1/diff`, `/api/v1/definitions`, `/api/v1/overlays`, `/api/v1/migrations/run`, `/api/v1/decisions/evaluate`, `/api/v1/transforms/execute`, `/api/v1/templates/render`, `/api/v1/workflows/run`, `/api/v1/ui/evaluate`), including interactive Playgrounds for Decisions, Transforms, Templates, Workflows, and Dynamic UI alongside graph inspection, authoring, overlays, and migrations. End-users need only the Go binary (`studio/web/dist/` is embedded via `//go:embed`); UI contributors can run `npm run dev` or `npm run build` in `studio/ui/`. Runs safely with in-memory session edits by default, or writes newly authored immutable JSON files into `--pack` when `--write` is passed (`O_CREATE|O_EXCL`).

```bash
# Start read-only-disk studio on http://127.0.0.1:8080
go run ./cmd/orphyl studio --pack ./packs/traffic_routing

# Optional: persist newly created definitions, overlays, and migrations to disk
go run ./cmd/orphyl studio --pack ./packs/service_policy --addr 127.0.0.1:8080 --write
```

---

### `evaluate`
Resolves a `decision_table` Definition (including referenced parameter snapshots and optional explicit `--scope key=value` / `--tenant` / `--env` `--overlay` files) and evaluates it deterministically against `--input` JSON (or stdin `-`)—returning the matched output plus parameter `Provenance` and leaf condition traces. Pass `--validate-only` to verify table structure and `param` pointers statically without runtime input.

```bash
# Base parameter thresholds (falls back to manual_review)
printf '{"amount":2500,"risk_score":40,"region":"us","verified":true}' | go run ./cmd/orphyl evaluate \
  --pack ./packs/decisions \
  --root decision_table/request_triage@1.0.0 \
  --input -

# Enterprise scope overlay (approves with overlay parameter provenance)
printf '{"amount":2500,"risk_score":40,"region":"us","verified":true}' | go run ./cmd/orphyl evaluate \
  --pack ./packs/decisions \
  --root decision_table/request_triage@1.0.0 \
  --scope tenant=enterprise \
  --overlay ./packs/decisions/overlays/enterprise_limits.json \
  --input -
```

---

### `transform`
Resolves a `transform_pipeline` Definition (including referenced parameter snapshots and optional explicit `--scope key=value` / `--tenant` / `--env` `--overlay` files) and executes it deterministically against `--input` JSON (or stdin `-`)—returning the transformed JSON `output`, parameter `Provenance`, and per-step execution traces. Pass `--validate-only` to verify pipeline steps, expressions, and `param` pointers statically without runtime input.

```bash
# Base mapping configuration (USD currency, 1.08 taxMultiplier)
printf '{"order":{"id":"ord-777"},"customer":{"email":" DEV@Orphyl.IO "},"items":[{"sku":"gpu-1","qty":2,"unitPrice":100}]}' | go run ./cmd/orphyl transform \
  --pack ./packs/transforms \
  --root transform_pipeline/order_projection@1.0.0 \
  --input -

# EU regional scope overlay (EUR currency, 1.2 taxMultiplier, overlay provenance)
printf '{"order":{"id":"ord-777"},"customer":{"email":" DEV@Orphyl.IO "},"items":[{"sku":"gpu-1","qty":2,"unitPrice":100}]}' | go run ./cmd/orphyl transform \
  --pack ./packs/transforms \
  --root transform_pipeline/order_projection@1.0.0 \
  --scope region=eu \
  --overlay ./packs/transforms/overlays/eu_mapping.json \
  --input -
```

---

### `render`
Resolves a `template_spec` Definition (including referenced parameter snapshots and optional explicit `--scope key=value` / `--tenant` / `--env` `--overlay` files) and renders `body` or multi-part `parts` deterministically against `--input` JSON (or stdin `-`)—returning the format-escaped rendered output plus `SlotProvenance` and `ParameterProvenance`. Pass `--validate-only` to verify template syntax, slots, and `param` pointers statically without runtime input.

```bash
# Base email template (Hello greeting, USD currency, HTML XSS escaping)
printf '{"orderId":"ord-888","customerName":"Alice <Admin>","items":[{"sku":"gpu-1","qty":2,"unitPrice":100}]}' | go run ./cmd/orphyl render \
  --pack ./packs/templates \
  --root template_spec/order_confirmation@1.0.0 \
  --input -

# EU regional scope overlays (Guten Tag slot, EUR currency, 1.2 tax, promoBanner)
printf '{"orderId":"ord-888","customerName":"Alice <Admin>","items":[{"sku":"gpu-1","qty":2,"unitPrice":100}]}' | go run ./cmd/orphyl render \
  --pack ./packs/templates \
  --root template_spec/order_confirmation@1.0.0 \
  --scope region=eu \
  --overlay ./packs/templates/overlays/eu_template_vars.json \
  --overlay ./packs/templates/overlays/eu_slots.json \
  --input -
```

---

### `run`
Resolves a `workflow_spec` Definition (including referenced `decision_table`, `transform_pipeline`, `template_spec`, and parameter snapshots, plus optional explicit `--scope key=value` / `--tenant` / `--env` `--overlay` files) and executes the topologically sorted DAG deterministically against `--input` JSON (or stdin `-`). Pass `--dry-run` to execute pure `decision`/`transform`/`template`/`set` steps while reporting `action` step inputs without invoking host `ActionFunc` callbacks, or `--validate-only` to validate the DAG, references, expressions, and parameter pointers statically.

```bash
# Dry-run order fulfillment workflow DAG with base US parameters
printf '{"orderId":"ord-100","customerEmail":"alice@example.com","amount":500,"riskScore":20,"region":"US"}' | go run ./cmd/orphyl run \
  --pack ./packs/workflows \
  --root workflow_spec/order_fulfillment@1.0.0 \
  --dry-run \
  --input -

# Dry-run with EU regional scope overlays across threshold_profile, mapping_config, template_vars, and slots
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
```

---

### `ui`
Resolves a `ui_spec` Definition (including referenced `ui_config` parameter snapshots and optional explicit `--scope key=value` / `--tenant` / `--env` `--overlay` files) and evaluates sections, fields, defaults, options, validations, and actions against `--input` JSON (or stdin `-`). Pass `--validate-only` to verify UI schema, expressions, label keys, and `param` pointers statically without runtime input.

```bash
# Base US onboarding form (individual mode)
printf '{"accountType":"individual","contactEmail":"alice@example.com"}' | go run ./cmd/orphyl ui \
  --pack ./packs/ui \
  --root ui_spec/onboarding_form@1.0.0 \
  --input -

# EU regional scope overlays (VAT field upserted, NL option added, EU credit ceiling)
printf '{"accountType":"business","contactEmail":"ops@eu.de","country":"NL","companyName":"Acme BV","creditLimit":15000,"vatNumber":"NL12345678B01"}' | go run ./cmd/orphyl ui \
  --pack ./packs/ui \
  --root ui_spec/onboarding_form@1.0.0 \
  --scope region=eu \
  --overlay ./packs/ui/overlays/eu_ui_config.json \
  --overlay ./packs/ui/overlays/eu_onboarding_form.json \
  --input -
```
