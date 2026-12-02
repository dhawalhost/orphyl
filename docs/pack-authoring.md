# Pack Authoring Guide

An Orphyl **pack** is a self-contained directory of domain `Kind` declarations, base `Definition` snapshots, and optional `Overlay` files. Packs let you model new domains without changing anything in `engine/`.

---

## 1. Directory Layout

`pack.LoadDir` expects the following layout:

```text
packs/<pack-name>/
├── kinds/        # Required directory: one or more *.json Kind files
├── definitions/  # Required directory: one or more *.json Definition files
└── overlays/     # Optional directory: *.json Overlay files
```

- Files are loaded in deterministic lexicographical filename order.
- Subdirectories inside `kinds/`, `definitions/`, and `overlays/` are ignored; non-`.json` files are ignored.
- Overlays in `overlays/` are **parsed and envelope-validated** on load, never implicitly applied.

---

## 2. Step-by-Step: Authoring a Pack

### Step 1: Define a `Kind` (`kinds/*.json`)
A `Kind` declares:
1. `spec.schema` — self-contained Draft 2020-12 JSON Schema (no external `$ref`).
2. `spec.references` — typed reference pointers inside `spec` (`path`, `target_kind`, optional `required`).
3. `spec.overrides` — explicit paths and operations tenants may customize.

**Example 1 — Map overrides ([packs/media/kinds/status_mapping.json](../packs/media/kinds/status_mapping.json)):**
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
          "additionalProperties": { "type": "string" }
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

**Example 2 — Typed reference ([packs/media/kinds/view.json](../packs/media/kinds/view.json)):**
```json
{
  "path": "/data_source",
  "target_kind": "datadef"
}
```
Use `"*"` inside `references[].path` to match every item of an array (e.g., `"/steps/*/policy"`).

**Example 3 — Scalar override with numeric bounds ([packs/service_policy/kinds/retry_policy.json](../packs/service_policy/kinds/retry_policy.json)):**
```json
{
  "path": "/max_attempts",
  "operation": "replace-scalar",
  "min": 1,
  "max": 10
}
```

**Example 4 — Declarative semantic constraints ([packs/traffic_routing/kinds/traffic_policy.json](../packs/traffic_routing/kinds/traffic_policy.json)):**
```json
"constraints": [
  { "type": "unique-by", "path": "/routes/*/name" },
  { "type": "ref-member-of", "path": "/routes/*/backend", "ref_path": "/pool", "target_path": "/backends/*/id" },
  { "type": "sum-equals", "path": "/weights/*", "target": 100 }
]
```

### Step 2: Author Base `Definition` Snapshots (`definitions/*.json`)
Every `Definition` must:
- Set `"apiVersion": "config/v1"` and `"kind": "<kind-id>"`.
- Set `metadata.id`, exact `metadata.version`, and explicit `metadata.kindVersion` (pinning the Kind schema version).
- Reference other definitions using exact `{"kind", "id", "version"}` objects.

Example ([packs/media/definitions/delivery_overview.json](../packs/media/definitions/delivery_overview.json)):
```json
{
  "apiVersion": "config/v1",
  "kind": "view",
  "metadata": {
    "id": "delivery_overview",
    "version": "1.0.0",
    "kindVersion": "1.0.0"
  },
  "spec": {
    "data_source": {
      "kind": "datadef",
      "id": "delivery_metrics",
      "version": "1.0.0"
    },
    "columns": [
      { "field": "delivery_id", "visible": true, "searchable": true, "sortable": true, "width": 180 }
    ]
  }
}
```

### Step 3: Author an Explicit `Overlay` (`overlays/*.json`, optional)
An `Overlay` targets one exact snapshot `<kind>/<id>@<version>` for a `tenant` and/or `environment` scope, touching only paths declared in that Kind's `spec.overrides`:

Example ([packs/media/overlays/acme_delivery_status.json](../packs/media/overlays/acme_delivery_status.json)):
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

### Step 4: Validate & Inspect with `orphyl`
```bash
go run ./cmd/orphyl validate --pack ./packs/media
go run ./cmd/orphyl graph --pack ./packs/media --root view/delivery_overview@1.0.0
go run ./cmd/orphyl resolve \
  --pack ./packs/media \
  --root status_mapping/delivery_status@1.0.0 \
  --tenant acme \
  --overlay ./packs/media/overlays/acme_delivery_status.json
```

---

## 3. Common Pitfalls & Troubleshooting

| Error Code / Symptom | Cause | Fix |
|---|---|---|
| `DEF_MISSING_KIND_VERSION` | `metadata.kindVersion` omitted in a `Definition` | Add `"kindVersion": "<exact-version>"` under `metadata` |
| `REF_INVALID_VERSION` / `DEF_INVALID` / `KIND_INVALID` | Using `"latest"` as a version | Pin an exact version string (e.g., `"1.0.0"`) |
| `SCHEMA_EXTERNAL_REF_BLOCKED` | Kind JSON Schema uses external `$ref` (e.g., `https://...` or file path) | Inline subschemas or use local `"$defs"` + `"#/$defs/..."` |
| `OVERLAY_ADD_NOT_ALLOWED` | Overlay adds a new map key under `map-entry-replace` or without `"additionalProperties": true` | Use `"operation": "map-entry-add-or-replace"` with `"additionalProperties": true` on the `OverrideRule` |
| `OVERLAY_ARRAY_NOT_ALLOWED` | Overlay targets an array or uses `"*"` in an override rule path | Only scalar fields and scalar-valued maps can be overridden in v0 |
| `OVERLAY_DELETION_NOT_ALLOWED` | Overlay sets a key or field to `null` | Deletion is not supported in v0; override to a valid value |
| `CONSTRAINT_VIOLATION` | Base or overlaid spec breaks `sum-equals`, `unique-by`, or `ref-member-of` | Ensure weights/sums match `target`, collection keys are unique, and referenced values exist in the target definition |
| `unexpected trailing JSON content` | More than one JSON value in a `.json` file | Keep exactly one JSON object per file |
