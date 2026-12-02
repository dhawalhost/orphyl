# Orphyl Integration Examples

Complete, runnable Go examples showing how microservices and host applications embed **Orphyl Core** (`engine/` and `pack/`).

| Example | Integration Pattern | Use Case |
|---|---|---|
| [http-config-service](http-config-service/main.go) | **Pack-backed HTTP microservice** (`pack.LoadDir` + `net/http`) | Resolving service endpoint & retry policies (base vs. `enterprise` tenant overlay with provenance) and `POST /v1/overlays/dry-run` validation |
| [service-policy-client](service-policy-client/main.go) | **Programmatic / code-first Go embedding** (no disk packs) | Registering Kinds/Definitions in Go code (e.g., from DB/RPC), resolving a transitive `retry_policy` overlay for `enterprise`, and catching `OVERLAY_CONSTRAINT_VIOLATION` |

---

## 1. HTTP Config Service (Pack-Backed Microservice)

Run an instant in-process walkthrough against [packs/service_policy](../packs/service_policy):

```bash
go run ./examples/http-config-service --demo --pack ./packs/service_policy
```

Or start the HTTP server and query it directly:

```bash
go run ./examples/http-config-service --pack ./packs/service_policy --addr :8080
```

Example `curl` requests:

```bash
# Base endpoint configuration (no tenant overlay)
curl "http://localhost:8080/v1/endpoints/billing_api"

# Tenant-specific endpoint configuration (Enterprise retry overlay on transitive dependency)
curl -H "X-Tenant: enterprise" "http://localhost:8080/v1/endpoints/billing_api"

# Dry-run an invalid overlay (returns HTTP 400 with structured *engine.Error JSON)
curl -X POST http://localhost:8080/v1/overlays/dry-run \
  -H "Content-Type: application/json" \
  -d '{
    "apiVersion": "config/v1",
    "kind": "Overlay",
    "metadata": { "id": "bad-bounds", "version": "1.0.0" },
    "spec": {
      "target": { "kind": "retry_policy", "id": "standard_retry", "version": "1.0.0" },
      "scope": { "tenant": "enterprise" },
      "changes": { "max_attempts": 99 }
    }
  }'
```

---

## 2. Programmatic Service Policy Client (Zero Disk I/O)

```bash
go run ./examples/service-policy-client
```

Demonstrates:
1. Constructing `engine.KindRegistry` and `engine.DefinitionStore` directly in Go code (the pattern to follow when Definitions live in a database or config service instead of JSON files on disk).
2. Resolving `service_endpoint/billing_api@1.0.0` while applying a tenant overlay to its transitive dependency `retry_policy/standard_retry@1.0.0`.
3. Handling bounded override rejection (`OVERLAY_CONSTRAINT_VIOLATION`) atomically without affecting base snapshots.

---

## Choosing Pack-Backed vs. Programmatic Integration

- **Use `pack.LoadDir` + `pack.ValidatePack`** when your Kinds, base Definitions, and Overlays are versioned as JSON files in Git or shipped alongside a service.
- **Use `engine.NewKindRegistry()` + `engine.NewDefinitionStore(...)` directly** when your host application stores Definitions or Overlays in PostgreSQL/DynamoDB/etcd, loads them over RPC, or embeds them in Go code.

In both patterns, **Orphyl Core** keeps resolution pure and deterministic while **your application** owns storage, auth, tenant scoping, overlay selection, and runtime execution.
