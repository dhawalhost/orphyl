package integration_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/migrate"
	"github.com/dhawalhost/orphyl/pack"
)

func TestServicePolicyMigrationEndToEnd(t *testing.T) {
	lp, err := pack.LoadDir("../../packs/service_policy")
	if err != nil {
		t.Fatalf("load service_policy pack: %v", err)
	}
	if err := pack.ValidatePack(lp); err != nil {
		t.Fatalf("validate service_policy pack: %v", err)
	}

	mig, err := migrate.LoadFile("../../packs/service_policy/migrations/retry_policy_1_to_2.json")
	if err != nil {
		t.Fatalf("load migration: %v", err)
	}

	enterpriseOv, err := pack.LoadOverlayFile("../../packs/service_policy/overlays/enterprise_retry.json")
	if err != nil {
		t.Fatalf("load enterprise overlay: %v", err)
	}

	target := engine.Reference{Kind: "retry_policy", ID: "standard_retry", Version: "1.0.0"}

	// Case 1: Clean migration with enterprise_retry.json + write to temp outDir + load & resolve
	cleanRes, err := migrate.Run(lp.Store, lp.Registry, mig, migrate.Options{
		Target:     target,
		NewVersion: "2.0.0",
		Overlays:   migrate.OverlaysForTarget(lp.Overlays, target),
	})
	if err != nil {
		t.Fatalf("clean migration failed: %v", err)
	}
	if !cleanRes.Compatible {
		t.Fatalf("expected compatible result, got %+v", cleanRes.Overlays)
	}
	if len(cleanRes.Overlays) != 1 || cleanRes.Overlays[0].MigratedOverlay == nil {
		t.Fatalf("expected 1 retargeted overlay, got %+v", cleanRes.Overlays)
	}
	if len(cleanRes.Dependents) != 1 || cleanRes.Dependents[0].Definition.String() != "service_endpoint/billing_api@1.0.0" {
		t.Fatalf("expected billing_api dependent, got %+v", cleanRes.Dependents)
	}
	if len(cleanRes.FieldChanges) != 4 {
		t.Fatalf("expected 4 field changes (backoff_ms, initial_backoff_ms, jitter, strategy), got %d: %+v", len(cleanRes.FieldChanges), cleanRes.FieldChanges)
	}

	outDir := filepath.Join(t.TempDir(), "migrated")
	written, err := migrate.WriteResult(outDir, cleanRes)
	if err != nil {
		t.Fatalf("WriteResult failed: %v", err)
	}
	if len(written) != 2 {
		t.Fatalf("expected 2 written files, got %v", written)
	}

	// Store migrated v2 definition into a fresh copy of store and verify v1 & v2 coexist cleanly
	if _, err := lp.Store.Put(cleanRes.Definition); err != nil {
		t.Fatalf("put migrated definition: %v", err)
	}
	migratedOv := *cleanRes.Overlays[0].MigratedOverlay
	resolver := engine.NewResolver(lp.Registry, lp.Store)

	// Old 1.0.0 endpoint continues resolving untouched
	v1Res, err := resolver.Resolve(
		engine.Reference{Kind: "service_endpoint", ID: "billing_api", Version: "1.0.0"},
		engine.Scope{"tenant": "enterprise"},
		[]engine.Overlay{enterpriseOv},
	)
	if err != nil {
		t.Fatalf("v1 resolution broken after migration: %v", err)
	}
	if v1Res.Definitions[target.String()].KindVersion != "1.0.0" {
		t.Fatalf("expected v1 kindVersion 1.0.0, got %s", v1Res.Definitions[target.String()].KindVersion)
	}

	// New 2.0.0 retry policy resolves cleanly with migrated overlay
	v2Res, err := resolver.Resolve(
		cleanRes.TargetRef,
		engine.Scope{"tenant": "enterprise"},
		[]engine.Overlay{migratedOv},
	)
	if err != nil {
		t.Fatalf("resolve migrated retry_policy@2.0.0: %v", err)
	}
	nodeV2 := v2Res.Definitions[cleanRes.TargetRef.String()]
	if nodeV2.KindVersion != "2.0.0" {
		t.Fatalf("expected kindVersion 2.0.0, got %s", nodeV2.KindVersion)
	}
	var specV2 struct {
		MaxAttempts      int    `json:"max_attempts"`
		InitialBackoffMS int    `json:"initial_backoff_ms"`
		Strategy         string `json:"strategy"`
		Jitter           bool   `json:"jitter"`
	}
	if err := json.Unmarshal(nodeV2.Definition.Spec, &specV2); err != nil {
		t.Fatal(err)
	}
	if specV2.MaxAttempts != 5 || specV2.InitialBackoffMS != 200 || specV2.Strategy != "exponential" || !specV2.Jitter {
		t.Fatalf("unexpected resolved v2 spec: %+v", specV2)
	}
	if nodeV2.Provenance["/spec/jitter"].Source != engine.ProvenanceSourceBase ||
		nodeV2.Provenance["/spec/max_attempts"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("unexpected v2 provenance: %+v", nodeV2.Provenance)
	}

	// Case 2: Mixed overlays where an aggressive tenant violates v2 max=6 limit
	aggressiveOv := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "aggressive-retry", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  target,
			Scope:   engine.Scope{"tenant": "aggressive"},
			Changes: json.RawMessage(`{"max_attempts": 8, "strategy": "fixed"}`),
		},
	}

	mixedRes, err := migrate.Run(lp.Store, lp.Registry, mig, migrate.Options{
		Target:     target,
		NewVersion: "2.1.0",
		Overlays:   []engine.Overlay{aggressiveOv, enterpriseOv},
	})
	if err != nil {
		t.Fatalf("mixed overlay run failed: %v", err)
	}
	if mixedRes.Compatible {
		t.Fatal("expected mixedRes.Compatible == false")
	}
	if len(mixedRes.Overlays) != 2 {
		t.Fatalf("expected 2 overlay results, got %d", len(mixedRes.Overlays))
	}
	// Deterministic sorted order: aggressive-retry before enterprise-retry
	if mixedRes.Overlays[0].Compatible || mixedRes.Overlays[0].Error == nil ||
		mixedRes.Overlays[0].Error.Code != engine.CodeOverlayConstraintViolation ||
		mixedRes.Overlays[0].Error.Path != "/spec/max_attempts" {
		t.Fatalf("expected aggressive-retry OVERLAY_CONSTRAINT_VIOLATION at /spec/max_attempts, got %+v", mixedRes.Overlays[0])
	}
	if !mixedRes.Overlays[1].Compatible || mixedRes.Overlays[1].MigratedOverlay == nil {
		t.Fatalf("expected enterprise-retry to pass, got %+v", mixedRes.Overlays[1])
	}
}

func TestTrafficRoutingMigrationEnforcesP2Constraints(t *testing.T) {
	lp, err := pack.LoadDir("../../packs/traffic_routing")
	if err != nil {
		t.Fatalf("load traffic_routing pack: %v", err)
	}

	// Register traffic_policy@2.0.0: renames weights->traffic_weights, adds required mode, preserves P2 constraints
	tpV2 := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "traffic_policy", Version: "2.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["pool", "mode", "routes", "traffic_weights"],
				"properties": {
					"pool": {
						"type": "object",
						"required": ["kind", "id", "version"],
						"properties": {
							"kind": {"const": "backend_pool"},
							"id": {"type": "string"},
							"version": {"type": "string"}
						},
						"additionalProperties": false
					},
					"mode": {"type": "string", "enum": ["weighted", "shadow"]},
					"routes": {
						"type": "array",
						"minItems": 1,
						"items": {
							"type": "object",
							"required": ["name", "backend"],
							"properties": {
								"name": {"type": "string"},
								"backend": {"type": "string"}
							},
							"additionalProperties": false
						}
					},
					"traffic_weights": {
						"type": "object",
						"additionalProperties": {"type": "number", "minimum": 0, "maximum": 100}
					}
				},
				"additionalProperties": false
			}`),
			References: []engine.ReferenceRule{
				{Path: "/pool", TargetKind: "backend_pool", Required: true},
			},
			Overrides: []engine.OverrideRule{
				{Path: "/traffic_weights", Operation: engine.OpMapEntryReplace},
			},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintUniqueBy, Path: "/routes/*/name"},
				{Type: engine.ConstraintRefMemberOf, Path: "/routes/*/backend", RefPath: "/pool", TargetPath: "/backends/*/id"},
				{Type: engine.ConstraintSumEquals, Path: "/traffic_weights/*", Target: json.Number("100")},
			},
		},
	}
	if err := lp.Registry.Register(tpV2); err != nil {
		t.Fatalf("register traffic_policy@2.0.0: %v", err)
	}

	mig := migrate.Migration{
		APIVersion: engine.APIVersionV1,
		Kind:       migrate.MigrationType,
		Metadata:   engine.Metadata{ID: "traffic-policy-1-to-2", Version: "1.0.0"},
		Spec: migrate.MigrationSpec{
			TargetKind:      "traffic_policy",
			FromKindVersion: "1.0.0",
			ToKindVersion:   "2.0.0",
			Steps: []migrate.Step{
				{Op: migrate.OpRenameField, From: "/weights", To: "/traffic_weights"},
				{Op: migrate.OpSetDefault, Path: "/mode", Value: json.RawMessage(`"weighted"`)},
			},
		},
	}

	target := engine.Reference{Kind: "traffic_policy", ID: "canary_rollout", Version: "1.0.0"}
	betaCanary, err := pack.LoadOverlayFile("../../packs/traffic_routing/overlays/beta_canary.json")
	if err != nil {
		t.Fatal(err)
	}

	res, err := migrate.Run(lp.Store, lp.Registry, mig, migrate.Options{
		Target:     target,
		NewVersion: "2.0.0",
		Overlays:   []engine.Overlay{betaCanary},
	})
	if err != nil {
		t.Fatalf("traffic_policy migration failed: %v", err)
	}
	if !res.Compatible {
		t.Fatalf("expected compatible traffic_policy migration, got %+v", res.Overlays)
	}
	if len(res.Dependents) != 1 || res.Dependents[0].Definition.String() != "gateway_route/api_gateway@1.0.0" {
		t.Fatalf("expected api_gateway dependent, got %+v", res.Dependents)
	}

	// Also prove P2 sum-equals catches an overlay on /weights after rename to /traffic_weights
	badSumOv := betaCanary
	badSumOv.Metadata.ID = "bad-sum"
	badSumOv.Spec.Changes = json.RawMessage(`{"weights": {"v1": 60, "v2": 60}}`)
	badRes, err := migrate.Run(lp.Store, lp.Registry, mig, migrate.Options{
		Target:     target,
		NewVersion: "2.0.0",
		Overlays:   []engine.Overlay{badSumOv},
	})
	if err != nil {
		t.Fatalf("unexpected hard error: %v", err)
	}
	if badRes.Compatible || badRes.Overlays[0].Error == nil || badRes.Overlays[0].Error.Code != engine.CodeConstraintViolation {
		t.Fatalf("expected CONSTRAINT_VIOLATION from sum-equals after rename, got %+v", badRes.Overlays[0])
	}
}
