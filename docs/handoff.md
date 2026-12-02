# Orphyl — Conversation Export and Development Handoff

**Prepared:** 2 December 2026  
**Purpose:** Share the conversation and accumulated product decisions with Antigravity so development can continue with the right context.

> **Important completeness note:** The chat interface supplied portions of this conversation as “Skipped messages” rather than their full text. Those omitted messages cannot be reproduced verbatim in this export. This file preserves all substantive context, decisions, requirements, analysis, examples, and handoff material available in the conversation. It is a consolidated conversation record, not a literal byte-for-byte transcript.

---

# 1. Product name

The user selected **Orphyl** as the product name.

Use Orphyl consistently in future:
- Product documentation.
- Architecture and technical specifications.
- Repository documentation.
- Go module/package naming where appropriate.
- Development plans and prompts.
- Product positioning.

The name is a selected working product name; trademark and domain availability have not been legally or commercially cleared.

Working product thesis:

> **Orphyl is a definition graph engine for building complex, connected, versioned, and safely customizable application configurations.**

Expanded description:

> Orphyl makes complex application definitions reusable, connected, versioned, safely customizable, and explainable—without forcing applications to build that infrastructure themselves.

---

# 2. Original product idea and initial discussion

The conversation began with the idea of a configuration server or templating/rules engine that could be shaped flexibly to build configurations and the logic behind them, then display data based on those rules and configurations.

The initial questions were:
- What would such a product look like?
- Is there competition in this area?
- Is the product direction valuable?
- Could it be generalized across different application domains?

The discussion initially explored a broad configuration/rules/templating engine. The user then challenged the direction and supplied concrete use cases and architectural corrections.

The important outcome was a change in product framing: Orphyl should not primarily be a rules engine or a fixed execution pipeline. Its central abstraction should be a **domain-agnostic definition graph with versioning, references, overlays, resolution, and provenance**.

---

# 3. Representative problem archetypes Orphyl must serve

Orphyl's architecture is grounded in three representative configuration archetypes.

## 3.1 Hierarchical weighted-template & scoring systems

A multi-tenant configuration domain may use:
- Versioned model or policy templates.
- Templates composed of sections, parameters, component groups, and root configurations.
- Each tenant/organization having its own customized instance.
- Organizations tuning numeric weightages within bounded rules.
- Dynamic UIs generated from the same resolved JSON configuration.
- Final resolved JSON passed downstream to host compute, analytics, or execution pipelines.

Implications:
- Definitions can be hierarchical and interconnected.
- Organizations need controlled customization of shared templates.
- Numeric constraints may matter, e.g. weight values between 0 and 1 and weights within a section summing to 1.
- The final resolved configuration must be suitable for downstream host processing.
- UI metadata may be represented in definitions, but rendering is not necessarily a core engine responsibility.
- Execution, analytics, and statistical semantics remain responsibilities of the host application/domain layer.

## 3.2 Multi-tenant data views & status catalogs

Operational data-plane domains often require:
- Reusable data schemas (`datadefs`) defining canonical fields and types.
- Configurable UI/report views referencing `datadefs` and controlling whether columns are visible, searchable, and sortable.
- Tenant-extensible status code catalogs and mappings where source codes map cleanly to canonical statuses, replacing hardcoded conditional logic in host services.

This represents a **first proof of concept** archetype for Orphyl.

Why this is the first proof:
- It exercises definition kinds.
- It exercises typed references.
- It exercises tenant customization.
- It moves real hardcoded behavior/configuration into data.
- It is a smaller first integration than deeply nested weighted hierarchies.

The most valuable test is not simply that a resolver returns JSON. It is that a host application can move status handling and view configuration out of hardcoded code and continue functioning using resolved configuration.

## 3.3 Multi-category catalogs & configurable business workflows

Additional generality archetypes include:
- Category-specific attribute schemas and attribute sets.
- Promotional or business policy rules.
- Regional/locale form or checkout fields per country.
- Internal application configuration.

This serves as a later generality test. It should not shape the first implementation beyond validating that the core is genuinely domain-agnostic.

## 3.4 Generality requirement

Orphyl must not be tied to any single vertical or domain.

Domain-specific concepts should be delivered as **packs of kinds and definitions**. Adding a pack or a new kind should not require changes to the Orphyl core.

---

# 4. The user's critique of the earlier architecture

The user explicitly challenged the earlier plan and asked that assumptions be challenged rather than automatically agreed with.

The key criticisms were:

1. The core was a fixed execution pipeline with four hardcoded kinds:
   - module
   - rule set
   - transform
   - template

2. The primary configuration archetypes require user-defined kinds, such as:
   - datadef
   - view
   - component_group
   - attribute_set

3. Overlays, versioning, and UI definitions were scheduled too late, despite shaping the core data model.

4. The primary configuration archetypes could not be represented after the early milestones of the old plan.

5. Rules and expressions are a crowded market category (examples discussed included GoRules), while rules are only a small part of the real use cases.

The user wanted to retain:
- `apiVersion` / `kind` / `metadata` / `spec` envelope.
- JSON.
- Go.
- Compile once.
- Deterministic behavior.
- No side effects; host owns I/O.
- Immutable versions.
- Provenance.
- CEL as a possible expression language later.

The direction was then revised away from the fixed execution pipeline.

---

# 5. Revised Orphyl core model

The proposed domain-agnostic primitives are:

## 5.1 Kind

A **Kind** is a definition type registered with its own JSON Schema, similar in spirit to a Kubernetes CRD.

A Kind declares:
- Its structural schema.
- Its version/identity.
- Its reference rules.
- Its permitted override points and operations.
- Potentially declarative constraints where needed.

A pack can introduce new kinds without core changes.

Important open design question: the exact Kind/schema version used to validate a Definition must be pinned or recorded. It must not be implicit, otherwise changing a Kind schema could unexpectedly invalidate old definitions.

## 5.2 Definition

A **Definition** is an instance of a Kind with:
- `kind`
- `id`
- `version`
- `spec`

Conceptual envelope:

```json
{
  "apiVersion": "config/v1",
  "kind": "datadef",
  "metadata": {
    "id": "delivery_metrics",
    "version": "1.0.0"
  },
  "spec": {}
}
```

Logical identity:
- `kind + id`

Released snapshot identity:
- `kind + id + version`

Released definitions are immutable. Editing a released definition creates a new version.

## 5.3 Reference

A **Reference** is a typed, integrity-checked link to another Definition.

Example:

```json
{
  "kind": "datadef",
  "id": "delivery_metrics",
  "version": "1.0.0"
}
```

A reference should validate:
- Target exists.
- Target kind matches the expected kind.
- Exact target version exists.
- Target definition/schema is valid.
- Cycles are handled according to explicit graph policy.

The initial prototype should use exact version pinning. Avoid mutable `latest` references.

References should ultimately produce a dependency graph, not just isolated lookup checks.

## 5.4 Version

Versions are immutable releases.

Principles:
- A released version cannot be overwritten.
- Diffs can be computed between versions.
- A diff is not the source of truth.
- Exact version references are used initially.
- Compatibility ranges and automatic upgrades are deferred.
- Migration is explicit and creates a new version/instance; it never mutates the old one.

## 5.5 Overlay

An **Overlay** is a scoped, constrained customization of a base Definition.

Example use:
- Shared base status mapping.
- Acme tenant adds or changes selected mappings.
- Other tenants retain the base mapping.

Overlays may only change declared override points and must respect bounds/constraints.

The first prototype should be deliberately restrictive:
- One explicitly selected tenant overlay.
- No implicit overlay discovery.
- No automatic environment precedence.
- No arbitrary stacking.
- No generic recursive merge.
- No array merging or array-index edits initially.
- No deletion initially.
- Only explicitly declared operations.
- Invalid overlay fails atomically; do not return a partially applied result.

Initial operations considered:
- Replace scalar at a declared path.
- Add object property where declared.
- Replace existing object property where declared.

Array behavior is deferred because it is ambiguous: replacing by index, merging by ID, appending, or replacing the whole array are materially different semantics.

If future array overrides are required, collections should use stable element identities rather than accidental positional indices.

## 5.6 Expression

CEL was retained as a possible future expression language, but expressions are not needed for the first core prototype.

Possible future uses:
- Conditions.
- Computed values.
- Constraints.

Earlier CEL-specific concerns must be remembered if this feature is revisited:
- `behavior.has()` cannot be an ordinary function for checking missing fields because arguments are evaluated before the function call.
- Use CEL's `has()` macro and optional types such as `.?field.orValue(x)` where appropriate.
- Pick one absent-value model: strict runtime errors plus CEL optionals for optional fields; do not add an internal `Missing` value without strong justification.
- CEL has no native decimal type and does not automatically promote int to double (`1 + 2.5` does not compile; `0.15` is a double).
- If CEL is introduced, decide between a custom decimal type with operator overloads and decimal JSON parsing, or justified `float64` semantics. Test this early.
- Use snake_case or camelCase IDs that are valid CEL identifiers, and maintain one reference syntax.

These concerns are deferred; do not implement CEL in the first prototype.

## 5.7 Resolve

Resolution produces the effective definitions for a tenant/scope.

Conceptual flow:

```text
Resolve(base snapshot, explicitly selected overlays, scope)
    -> validate references and targets
    -> apply declared overlay operations
    -> validate effective result
    -> return resolved graph + provenance
```

Resolution must be:
- Deterministic.
- Side-effect-free.
- Independent of I/O.
- Independent of clocks/randomness.
- Reproducible for the same input artifacts and scope.

## 5.8 Provenance

The resolver should explain where each effective value came from.

Distinguish:
- **Origin:** where a value originally came from.
- **Modification history:** changes applied over time.
- **Effective provenance:** which source determines the current effective value.

Initial scope is effective-value provenance only.

A JSON-pointer-like path can identify values, but arrays make path stability difficult. Array override support is deferred partly for this reason.

## 5.9 Migration

Migrations are explicit transformations between definition versions.

Conceptual flow:

```text
Old instance @ v2
       |
       | explicit migration
       v
New instance @ v3
       |
       +-- validation
       +-- reference validation
       +-- new immutable version
```

Migrations are not part of the first prototype.

---

# 6. Graph-aware resolution

A significant architectural refinement was to make the definition graph explicit.

Example:

```text
view
 └── datadef
       └── referenced field definition
```

The resolver should be able to produce a consistent effective snapshot of the complete dependency graph, rather than returning isolated documents that consumers might accidentally combine at incompatible versions.

Illustrative Go shape:

```go
type ResolvedGraph struct {
    Root         Reference
    Definitions  map[string]ResolvedDefinition
    Dependencies []Reference
    Provenance   ProvenanceGraph
}
```

The exact types are not locked. Maps must not determine serialized ordering; deterministic ordering should be explicit.

Graph responsibilities:
- Build dependency edges.
- Validate target identity and versions.
- Apply cycle policy.
- Produce deterministic dependency order.
- Make the resolved dependency set available to the consumer.

A remaining question is whether the first resolver resolves one root and all dependencies, or a caller-supplied set of roots.

---

# 7. JSON Schema and semantic validation

JSON Schema can validate structure:
- Required fields.
- Types.
- Enums.
- Bounds.
- Array/object shape.
- Basic constraints.

But JSON Schema alone cannot necessarily validate domain relationships such as:
- A view column's field must exist in its referenced datadef.
- Numeric weights in a section must sum to 1.
- A selected component reference must exist.
- Conditional attributes based on category.

Do not solve this by immediately adding arbitrary custom Go validators for every pack. That would undermine pack-driven extensibility.

Start with:
1. Structural JSON Schema validation.
2. Typed reference declarations.
3. A small declarative constraint vocabulary only if the real use cases require it.

A generic semantic validation mechanism remains an open design issue to test against representative multi-domain examples.

---

# 8. Core, pack, and host boundaries

## Core owns

- Kind registry.
- Schema validation.
- Definition identity and immutable snapshot handling.
- Typed references.
- Dependency graph.
- Overlay application mechanics.
- Final resolved validation.
- Deterministic resolution.
- Effective provenance.
- Potentially version diff support.

## Pack owns

- Kind definitions and schemas.
- Domain definitions.
- Reference declarations.
- Override policies.
- Domain-level declarative constraints.

## Host application owns

- Storage and persistence choices.
- Authentication and authorization.
- Security boundaries.
- Transactions.
- External integrations.
- Domain execution.
- UI rendering.
- Downstream analytics and compute.
- Query execution.
- Side effects.

This boundary is essential: Orphyl should not become an application runtime that owns domain behavior.

---

# 9. Product form: embedded engine first, not SaaS first

The conversation considered two directions.

## Direction A — Configuration platform/control plane

```text
Web Studio
    |
Configuration API
    |
Storage / Registry
    |
SDKs
    |
Applications
```

This would require:
- Multi-tenant SaaS infrastructure.
- Authentication and authorization.
- Admin UI.
- Auditing.
- Deployment and availability.
- Collaboration and governance.

This is a larger product and would compete more directly with configuration-management platforms.

## Direction B — Embedded definition engine

```text
Application
    |
    +-- Definition packs
    +-- Go SDK
    +-- Validation
    +-- References
    +-- Resolution
    +-- Provenance
```

The application owns storage, delivery, UI, and access control. Orphyl handles definition semantics.

Advantages:
- Smaller initial product.
- Fits Go ecosystem.
- Can run locally, on-premise, or inside existing applications.
- No cloud control-plane dependency.
- Faster proof of core architecture.

**Recommendation:** Start with Direction B: a Go library, pack format, and a small CLI. Do not build configuration SaaS/control plane yet.

A control plane may become a separate layer later:

```text
                Orphyl Definition Engine
                         |
              +----------+----------+
              |                     |
           Embedded             Control Plane
              |                     |
         Application SDK       Registry / Studio
```

This is a recommended direction, not a fully implemented or validated product decision.

---

# 10. Recommended architecture

Conceptual architecture:

```mermaid
flowchart TD
    P[Definition Packs] --> K[Kind Registry]
    P --> D[Definition Repository]
    K --> V[Schema and Validation]
    D --> R[Reference Resolver]
    O[Scoped Overlay] --> C[Composition Engine]
    R --> C
    V --> C
    C --> CV[Resolved Graph]
    CV --> PR[Provenance]
    CV --> A[Application Consumer]
```

Suggested modules:

| Module | Responsibility |
|---|---|
| `kind` | Register and retrieve kind schemas |
| `schema` | Structural validation |
| `definition` | Identity, version, immutable snapshots |
| `reference` | Typed references and integrity |
| `graph` | Dependency graph, cycle checks, ordering |
| `overlay` | Constrained modifications |
| `resolve` | Effective graph resolution |
| `provenance` | Effective-value source tracking |
| `diff` | Version/resolved graph differences |

Do not initially add:
- Expression engine.
- Decision/rule engine.
- Transform engine.
- Workflow engine.
- UI renderer.
- Database layer.
- Registry service.
- Plugin execution system.

---

# 11. Illustrative pack example (views & status mapping)

The following is an illustrative example for the first proof. It is not yet validated against implemented schemas or a live application.

The pack defines three kinds:
- `datadef`
- `view`
- `status_mapping`

## 11.1 Datadef Kind (illustrative)

```json
{
  "apiVersion": "config/v1",
  "kind": "Kind",
  "metadata": {
    "id": "datadef",
    "version": "1.0.0"
  },
  "spec": {
    "schema": {
      "type": "object",
      "required": ["fields"],
      "properties": {
        "fields": {
          "type": "array",
          "items": {
            "type": "object",
            "required": ["id", "type"],
            "properties": {
              "id": { "type": "string" },
              "type": { "type": "string" },
              "label": { "type": "string" },
              "description": { "type": "string" }
            }
          }
        }
      }
    },
    "references": [],
    "overrides": []
  }
}
```

## 11.2 View Kind (illustrative)

```json
{
  "apiVersion": "config/v1",
  "kind": "Kind",
  "metadata": {
    "id": "view",
    "version": "1.0.0"
  },
  "spec": {
    "schema": {
      "type": "object",
      "required": ["data_source", "columns"],
      "properties": {
        "data_source": {
          "type": "object",
          "required": ["kind", "id", "version"],
          "properties": {
            "kind": { "const": "datadef" },
            "id": { "type": "string" },
            "version": { "type": "string" }
          }
        },
        "columns": {
          "type": "array",
          "items": {
            "type": "object",
            "required": ["field", "visible"],
            "properties": {
              "field": { "type": "string" },
              "visible": { "type": "boolean" },
              "searchable": { "type": "boolean" },
              "sortable": { "type": "boolean" },
              "width": { "type": "integer" }
            }
          }
        }
      }
    },
    "references": [
      {
        "path": "/data_source",
        "target_kind": "datadef"
      }
    ],
    "overrides": []
  }
}
```

Open issue: structural validation can validate the reference object, but validating every `columns[].field` against the referenced datadef requires generic semantic validation.

## 11.3 Status Mapping Kind (illustrative)

```json
{
  "apiVersion": "config/v1",
  "kind": "Kind",
  "metadata": {
    "id": "status_mapping",
    "version": "1.0.0"
  },
  "spec": {
    "schema": {
      "type": "object",
      "required": ["status_type", "mapping"],
      "properties": {
        "status_type": { "type": "string" },
        "mapping": {
          "type": "object",
          "additionalProperties": {
            "type": "string"
          }
        }
      }
    },
    "references": [],
    "overrides": [
      {
        "path": "/mapping",
        "operation": "map-entry-add-or-replace",
        "additionalProperties": true
      }
    ]
  }
}
```

`map-entry-add-or-replace` is a proposed operation name and must be validated by prototype tests.

## 11.4 Base datadef

`delivery_metrics@1.0.0`

```json
{
  "apiVersion": "config/v1",
  "kind": "datadef",
  "metadata": {
    "id": "delivery_metrics",
    "version": "1.0.0"
  },
  "spec": {
    "fields": [
      { "id": "delivery_id", "type": "string", "label": "Delivery ID" },
      { "id": "status_code", "type": "string", "label": "Source Status" },
      { "id": "canonical_status", "type": "string", "label": "Status" },
      { "id": "updated_at", "type": "timestamp", "label": "Updated At" },
      { "id": "publisher", "type": "string", "label": "Publisher" }
    ]
  }
}
```

## 11.5 Base view

`delivery_overview@1.0.0`

```json
{
  "apiVersion": "config/v1",
  "kind": "view",
  "metadata": {
    "id": "delivery_overview",
    "version": "1.0.0"
  },
  "spec": {
    "data_source": {
      "kind": "datadef",
      "id": "delivery_metrics",
      "version": "1.0.0"
    },
    "columns": [
      { "field": "delivery_id", "visible": true, "searchable": true, "sortable": true, "width": 180 },
      { "field": "status_code", "visible": false, "searchable": false, "sortable": false, "width": 100 },
      { "field": "canonical_status", "visible": true, "searchable": true, "sortable": true, "width": 140 },
      { "field": "updated_at", "visible": true, "searchable": false, "sortable": true, "width": 180 },
      { "field": "publisher", "visible": true, "searchable": true, "sortable": true, "width": 160 }
    ]
  }
}
```

## 11.6 Base status mapping

`delivery_status@1.0.0`

```json
{
  "apiVersion": "config/v1",
  "kind": "status_mapping",
  "metadata": {
    "id": "delivery_status",
    "version": "1.0.0"
  },
  "spec": {
    "status_type": "delivery",
    "mapping": {
      "PENDING": "pending",
      "QUEUED": "pending",
      "IN_PROGRESS": "processing",
      "COMPLETE": "completed",
      "FAILED": "failed",
      "CANCELLED": "cancelled"
    }
  }
}
```

## 11.7 Acme tenant overlay

Target: `status_mapping/delivery_status@1.0.0`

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
    "changes": {
      "mapping": {
        "READY_FOR_EXPORT": "processing",
        "DELIVERED_OK": "completed"
      }
    }
  }
}
```

## 11.8 Expected resolved status mapping for Acme

```json
{
  "apiVersion": "config/v1",
  "kind": "status_mapping",
  "metadata": {
    "id": "delivery_status",
    "version": "1.0.0"
  },
  "spec": {
    "status_type": "delivery",
    "mapping": {
      "PENDING": "pending",
      "QUEUED": "pending",
      "IN_PROGRESS": "processing",
      "COMPLETE": "completed",
      "FAILED": "failed",
      "CANCELLED": "cancelled",
      "READY_FOR_EXPORT": "processing",
      "DELIVERED_OK": "completed"
    }
  }
}
```

## 11.9 Expected effective-value provenance

```json
{
  "/spec/status_type": {
    "source": "base",
    "definition": "status_mapping/delivery_status@1.0.0"
  },
  "/spec/mapping/PENDING": {
    "source": "base",
    "definition": "status_mapping/delivery_status@1.0.0"
  },
  "/spec/mapping/READY_FOR_EXPORT": {
    "source": "overlay",
    "overlay": "acme-delivery-status@1.0.0",
    "tenant": "acme"
  },
  "/spec/mapping/DELIVERED_OK": {
    "source": "overlay",
    "overlay": "acme-delivery-status@1.0.0",
    "tenant": "acme"
  }
}
```

Expected behavior:

| Source status | Base | Acme |
|---|---|---|
| `PENDING` | pending | pending |
| `IN_PROGRESS` | processing | processing |
| `COMPLETE` | completed | completed |
| `READY_FOR_EXPORT` | unmapped | processing |
| `DELIVERED_OK` | unmapped | completed |

The first proof must also verify that a non-Acme tenant does not inherit Acme changes.

---

# 12. Go prototype plan

## 12.1 Initial delivery form

Start with:
- Go library.
- Definition pack format.
- Small CLI.
- Filesystem pack loading.
- In-memory store for tests.

Do not start with:
- SaaS/control plane.
- Admin UI.
- Database.
- Hosted registry.
- Distribution service.

## 12.2 Suggested package layout

```text
orphyl/
├── cmd/
│   └── orphyl/
│       └── main.go
├── internal/
│   ├── kind/
│   │   ├── registry.go
│   │   └── schema.go
│   ├── schema/
│   │   └── validator.go
│   ├── definition/
│   │   ├── definition.go
│   │   ├── identity.go
│   │   ├── snapshot.go
│   │   └── store.go
│   ├── reference/
│   │   ├── reference.go
│   │   └── validator.go
│   ├── graph/
│   │   ├── graph.go
│   │   ├── build.go
│   │   └── cycle.go
│   ├── overlay/
│   │   ├── overlay.go
│   │   ├── policy.go
│   │   └── apply.go
│   ├── resolve/
│   │   ├── resolver.go
│   │   └── result.go
│   ├── provenance/
│   │   ├── provenance.go
│   │   └── builder.go
│   ├── diff/
│   │   └── diff.go
│   └── errors/
│       └── errors.go
├── packs/
│   └── media/
│       ├── kinds/
│       ├── definitions/
│       └── overlays/
├── fixtures/
│   ├── valid/
│   └── invalid/
├── tests/
│   └── integration/
├── docs/
└── go.mod
```

This layout is provisional. Keep the implementation small; do not create packages merely to satisfy the diagram.

## 12.3 Illustrative core types

```go
type Metadata struct {
    ID      string `json:"id"`
    Version string `json:"version"`
}

type Kind struct {
    APIVersion string   `json:"apiVersion"`
    Kind       string   `json:"kind"`
    Metadata   Metadata `json:"metadata"`
    Spec       KindSpec `json:"spec"`
}

type KindSpec struct {
    Schema     json.RawMessage `json:"schema"`
    References []ReferenceRule `json:"references"`
    Overrides  []OverrideRule  `json:"overrides"`
}

type Definition struct {
    APIVersion string          `json:"apiVersion"`
    Kind       string          `json:"kind"`
    Metadata   Metadata        `json:"metadata"`
    Spec       json.RawMessage `json:"spec"`
}

type Reference struct {
    Kind    string `json:"kind"`
    ID      string `json:"id"`
    Version string `json:"version"`
}

type Overlay struct {
    APIVersion string      `json:"apiVersion"`
    Kind       string      `json:"kind"`
    Metadata   Metadata    `json:"metadata"`
    Spec       OverlaySpec `json:"spec"`
}

type OverlaySpec struct {
    Target  Reference       `json:"target"`
    Scope   Scope           `json:"scope"`
    Changes json.RawMessage `json:"changes"`
}

type Scope struct {
    Tenant      string `json:"tenant,omitempty"`
    Environment string `json:"environment,omitempty"`
}
```

Candidate resolved types:

```go
type ResolvedDefinition struct {
    Definition Definition
    Provenance map[string]Provenance
}

type Provenance struct {
    Source     string `json:"source"`
    Definition string `json:"definition,omitempty"`
    Overlay    string `json:"overlay,omitempty"`
    Tenant     string `json:"tenant,omitempty"`
}

type ResolvedGraph struct {
    Root         Reference
    Definitions  map[string]ResolvedDefinition
    Dependencies []Reference
    Provenance   ProvenanceGraph
}
```

These are sketches, not locked API contracts. Ensure output ordering is deterministic.

## 12.4 Candidate interfaces

```go
type KindRegistry interface {
    Register(kind Kind) error
    Get(kindID, version string) (Kind, error)
}

type DefinitionStore interface {
    Put(def Definition) error
    Get(ref Reference) (Definition, error)
    List(kindID string) ([]Definition, error)
}

type Validator interface {
    Validate(kind Kind, def Definition) error
}

type Resolver interface {
    Resolve(
        root Reference,
        scope Scope,
        overlays []Overlay,
    ) (ResolvedGraph, error)
}
```

Only introduce interfaces where they improve testing or support a real variation. Avoid overengineering.

## 12.5 Candidate dependencies

Investigate, do not blindly adopt:
- A maintained Go JSON Schema validator compatible with the chosen JSON Schema dialect.
- JSON Pointer library or a small well-tested internal implementation.
- SemVer library only if needed.
- Deterministic JSON encoding strategy.

Inspect current maintenance, license, compatibility, and behavior before choosing dependencies.

## 12.6 Operation flow

```text
Load pack artifacts
  |
Register kinds
  |
Validate kind/schema artifacts
  |
Load definitions
  |
Validate definition structure
  |
Build definition identity index
  |
Resolve references and build dependency graph
  |
Validate graph/cycles
  |
Select explicit overlay(s)
  |
Validate overlay target and allowed operations
  |
Apply overlay atomically
  |
Validate resolved definition(s)
  |
Return resolved graph and provenance
```

No CEL or domain execution in this prototype.

---

# 13. Prototype tests and acceptance criteria

The prototype must test the product thesis, not merely demonstrate a successful Go API call.

## Kind registry
- Register valid kind.
- Duplicate kind/version rejected.
- Invalid schema rejected.
- Unknown kind rejected.
- Different Kind versions coexist.

## Definition
- Valid definition accepted.
- Invalid spec rejected.
- Missing kind rejected.
- Duplicate identity/version rejected.
- Released snapshot immutable.
- Kind schema version pinning behavior tested.

## References
- Valid reference accepted.
- Missing target rejected.
- Wrong kind rejected.
- Wrong version rejected.
- Invalid reference shape rejected.
- Multiple dependencies deterministic.
- Cycles tested against explicit policy.

## Overlay
- Valid permitted scalar/object change.
- Add permitted map entry.
- Replace permitted existing map entry, if policy permits.
- Prohibited path rejected.
- Wrong target rejected.
- Wrong scope rejected.
- Unsupported operation rejected.
- Array modification rejected initially.
- Deletion rejected initially.
- Invalid final result rejected.
- Overlay failure atomicity verified.

## Resolver
- Base-only resolution.
- Tenant resolution.
- Non-overlaid tenant unaffected.
- Repeated resolution gives identical output.
- Dependency graph output deterministic.
- Base definitions are not mutated.
- Tenant resolutions are isolated.

## Provenance
- Base inherited value.
- Tenant added value.
- Tenant changed value.
- No-op override behavior clarified and tested if allowed.
- Provenance paths match resolved values.
- Source attribution is accurate.

## Pack independence
Create an unrelated Kind using pack files only. Validate and resolve it without changing core Go code.

## First integration test

```text
Load media pack
    |
Register datadef, view, status_mapping
    |
Load delivery_metrics@1.0.0
    |
Load delivery_overview@1.0.0
    |
Validate view -> datadef reference
    |
Load delivery_status@1.0.0
    |
Load Acme overlay
    |
Resolve delivery_status for Acme
    |
Verify output mappings
    |
Verify provenance
    |
Resolve for non-Acme tenant and verify base behavior
```

Expected:
- `READY_FOR_EXPORT -> processing` for Acme.
- `DELIVERED_OK -> completed` for Acme.
- Existing base statuses remain.
- Non-Acme does not inherit Acme changes.
- Resolution is deterministic.

Candidate baseline commands after the repository exists:

```bash
go test ./...
go test -race ./...
go vet ./...
```

Never claim these tests passed unless they have actually been run.

---

# 14. Revised roadmap

| Phase | Objective | Exit criterion |
|---|---|---|
| P0 — Definition core | Kinds, schemas, definitions, exact versions, references, graph | Valid definitions and graph |
| P1 — Composition | Limited overlays, resolve, provenance | Tenant-resolved graph |
| P2 — Status-mapping & view integration | Move status mapping out of code | Host application works with resolved config |
| P3 — Generality proof | Add unrelated kind/pack | No core code changes |
| P4 — Hierarchical template & constraint proof | Hierarchical templates and weight constraints | Multi-level weighted configuration resolves |
| P5 — Migration | Explicit version upgrades | Old instances upgraded safely |
| P6 — Product validation | Test with other developers/users | Evidence of adoption and differentiation |
| P7 — Expansion | Only evidence-driven capabilities | UI, expressions, transforms, registry, etc. |

Priority:
1. Core.
2. Overlay/resolution.
3. Status-mapping & view proof.
4. Generality proof.
5. Hierarchical template & constraint proof.
6. Migration.
7. Product validation.
8. Evidence-driven expansion.

---

# 15. Critical analysis: what could make Orphyl wrong?

The conversation deliberately challenged the idea instead of simply endorsing it.

## 15.1 It could become a sophisticated configuration database

A developer may reasonably ask:

> Why not store JSON in Git, validate it with JSON Schema, and load it in the application?

Potential differentiated value to validate:
- Typed definition graph.
- Reference integrity.
- Safe tenant customization without forks.
- Validation of effective configuration.
- Deterministic resolution.
- Explainability/provenance.
- Version compatibility and lifecycle.

Do not assume this combination is automatically enough to create a product.

## 15.2 Abstraction mismatch

The archetypes share configurability but have different semantics:
- Hierarchical weighted templates: multi-level composition, selection, numeric and cross-field constraints.
- Operational views & status catalogs: metadata references, view behavior, status mapping.
- Multi-category catalogs & regional forms: category schemas, conditional fields, business rules.

A generic storage layer could fit all while failing to support their important semantics.

The core should be generic in mechanics, but not so generic that domain validation becomes impossible.

## 15.3 Kind schema limitations

JSON Schema handles structure but not all semantic relationships.

Avoid solving this by adding custom Go validators for every domain kind as the default. Begin with schemas, typed references, and only a small declarative constraint set if necessary.

## 15.4 Overlay complexity

Overlay semantics can dominate the system:
- Precedence.
- Conflicts.
- Object vs child replacement.
- Deletion.
- Arrays.
- Nested overlays.
- Version changes.
- Constraints.
- Provenance.

Keep the prototype deliberately restrictive.

## 15.5 Version lifecycle friction

Immutable snapshots improve reproducibility but can create upgrade friction. Exact pinning is appropriate initially. Compatibility evaluation, dependency locks, migration tools, and upgrades can follow later.

## 15.6 Provenance complexity

Start with effective provenance only. Full history, arrays, derived values, and multi-source derivations can be added only when required.

## 15.7 Application consumer complexity

A core that resolves JSON successfully may still leave the host application with significant interpretation code. This is why integration into a real host application is more valuable than a standalone resolver demo.

## 15.8 Market differentiation

Overlapping categories include:
- Configuration-as-code platforms.
- Schema registries.
- Internal configuration platforms.
- Kubernetes declarative resources.
- Developer portals and plugin configuration.
- Layered configuration products.

The potential differentiation is the combination of definition lifecycle and resolved graph semantics. This is a hypothesis, not a claim of market novelty.

## 15.9 Scope creep

Orphyl could expand into:
- Rules engine.
- Workflow engine.
- Form builder.
- UI renderer.
- Product information management.
- ETL.
- SaaS registry.

Keep these outside core until a validated use case requires them.

## 15.10 Technical success is not product validation

A prototype can prove that the architecture works. It cannot prove:
- Customers need it.
- It is better than existing tools.
- Developers will adopt it.
- It is commercially viable.

Technical validation and product/market validation are separate.

---

# 16. Final strategic recommendation from the conversation

The recommendation was:

> **Build the definition graph engine. Do not build the universal behavior engine.**

Start with a Go library, pack format, and CLI. Do not start with SaaS/control plane.

The first proof is tenant-overridable status mapping integrated into a host application.

The second, harder proof is hierarchical weighted templates and cross-field numeric constraints.

Multi-category catalogs and regional forms serve as a later generality test.

The success metric is not how elegant the core API looks. It is whether real applications become easier to change.

The most concise description of the product is:

> Orphyl is a system that makes complex application definitions reusable, connected, versioned, safely customizable, and explainable—without forcing applications to build that infrastructure themselves.

---

# 17. Superseded architecture and deferred features

An earlier direction centered on a programmable application behavior runtime with a fixed execution pipeline:
- module
- rule set
- transform
- template

It also contemplated:
- CEL expressions.
- Decision/rule execution.
- Transform pipeline.
- Template output.
- UI contracts and renderer.
- Runtime plan compilation.

That architecture is **superseded** for the current project.

Do not carry the rules-first fixed pipeline into Orphyl's first prototype.

The following are deferred:
- CEL.
- Expressions.
- Decision tables.
- Transforms.
- UI renderer.
- Registry UI.
- SaaS control plane.
- Workflow engine.
- Arbitrary plugins.
- Automatic version upgrades.
- Migration engine.
- Environment overlay precedence.
- Overlay stacking.
- Array patching.
- Deletion semantics.
- Generic custom validator/plugin interface.
- Full provenance history.

Some capabilities may later be added as packs or optional layers, but they are not part of the initial core.

---

# 18. Instructions for Antigravity / development agent

Use this section as the starting instruction when sharing this file with Antigravity.

## Project context

You are helping develop **Orphyl**, a domain-agnostic definition graph engine in Go.

Current thesis:

> Orphyl makes complex application definitions reusable, connected, versioned, safely customizable, and explainable—without forcing applications to build that infrastructure themselves.

First proof: tenant-overridable status mapping and view definitions.

The core must not contain domain-specific logic.

## Source-of-truth order

1. Current repository implementation and tests, once available.
2. This document's current direction and constraints.
3. New explicit decisions made by the project owner.

If repository code and this document conflict, identify the conflict and explain it. Do not silently rewrite either.

## Work style

- Challenge assumptions when evidence warrants it.
- Do not automatically agree with proposals.
- Do not expand scope without being asked.
- Prefer the smallest experiment that tests a key hypothesis.
- Keep the spec provisional until prototype tests run.
- Report actual tests run and results.
- Let failures drive specification changes.
- Avoid premature abstraction and excessive interfaces.
- Keep domain-specific code in packs or host applications, not core.
- Do not claim code/tests have been run unless they have.

## Prototype target

Implement incrementally:
1. Pack-driven Kind registration.
2. JSON Schema validation.
3. Definition identity and exact immutable snapshots.
4. Typed references.
5. Dependency graph and cycle policy.
6. One explicit tenant overlay with restricted operations.
7. Atomic overlay application.
8. Final validation.
9. Deterministic resolution.
10. Effective provenance.
11. Status-mapping and view integration test.
12. Second unrelated Kind proof without core code changes.

## Constraints

- No arbitrary JSON merge.
- No arrays as overlay targets initially.
- No deletion semantics initially.
- No implicit overlay discovery.
- No overlay stacking initially.
- No `latest` references.
- Exact versions.
- No I/O during resolution.
- No clock/random dependencies.
- No nondeterministic map output.
- No partial result on invalid overlay.
- Released versions cannot be overwritten.
- No CEL, rules, transforms, UI rendering, workflows, SaaS/control plane, migrations, or plugin systems unless explicitly approved.

## First requested response from the development agent

Before implementing:
1. Read and analyze this entire document.
2. Inspect the current repository.
3. Explain the product thesis.
4. Identify core primitives and responsibilities.
5. Identify architecture boundaries.
6. Identify the smallest first milestone and acceptance criteria.
7. List contradictions, ambiguities, and risks.
8. Propose the smallest implementation sequence.

Do not implement the entire system immediately. Wait for project-owner approval of the analysis and first milestone.

## Milestone reporting format

For each milestone, report:
- What changed.
- Files created/modified.
- Decisions made.
- Tests run (exact commands).
- Test results.
- Remaining failures.
- Specification changes required.
- Next smallest milestone.

Do not declare the specification locked. The prototype is explicitly allowed to invalidate it.

---

# 19. Conversation timeline and key turns

The available conversation shows the following progression:

1. User explored a flexible configuration server / templating / rules engine that could shape configurations and logic and display data according to configuration.
2. User asked whether there were competitors in this area.
3. Several exploratory turns followed; some were supplied to the export process only as skipped-message placeholders.
4. Discussion shifted to three representative problem archetypes: multi-tenant operational views & status catalogs, hierarchical weighted templates, and multi-category catalogs/regional forms.
5. User identified problems with a fixed four-kind execution pipeline and moved the focus to user-defined kinds, definitions, references, versions, overlays, expressions as a future field type, resolution, provenance, and migrations.
6. User retained JSON, Go, deterministic execution, compile-once intent, no side effects, immutable versions, provenance, and CEL as a possible later capability.
7. User identified CEL-specific correctness issues and requested those be fixed in the old spec.
8. User asked for a short core spec for steps 1–3, media status-mapping examples, and a Go prototype plan/tests, with no spec lock before the prototype runs.
9. User asked what could make the direction wrong.
10. Assistant analysis highlighted schema version pinning, richer typed references, graph-aware resolution, restricted overlays, separation of migration from versioning, and the risk of prematurely building a control plane.
11. Assistant recommended an embedded Go library + pack format + CLI first, not a SaaS configuration platform.
12. Assistant recommended status-mapping/view integration as the first proof, hierarchical weighted templates as the second/harder proof, and multi-category catalogs as a later generality test.
13. User asked for the whole set of documents to continue development in Cursor.
14. A development handoff package was prepared in the prior turn, with a README and documents covering product thesis, core spec, media examples, Go architecture, prototype tests, roadmap, risks, decisions/history, and Cursor instructions.
15. User selected **Orphyl** as the product name.
16. Assistant confirmed Orphyl as the product name and preserved the product thesis.
17. User then requested this whole conversation in one Markdown file to share with Antigravity.

This timeline is reconstructed from the conversation content available to the export process. It is not a verbatim transcript of omitted turns.

---

# 20. Current status at export

| Area | Current status |
|---|---|
| Product name | **Orphyl** selected |
| Product thesis | Definition graph engine |
| Core direction | Domain-agnostic, pack-driven |
| Initial implementation language | Go |
| Canonical format | JSON |
| First archetype | Multi-tenant status mapping & views |
| Second archetype | Hierarchical weighted templates |
| Later generality archetype | Multi-category catalogs & regional forms |
| Product form first | Embedded library + pack format + CLI |
| SaaS/control plane | Deferred |
| Rules-first fixed pipeline | Superseded |
| CEL | Deferred |
| Migrations | Deferred |
| Core spec | Provisional, not locked |
| Prototype execution | Not established by this conversation export |
| Market validation | Still required |

**The next step is to give this document to Antigravity, have it inspect the actual repository and challenge the architecture, then agree on the smallest prototype milestone before implementation.**
