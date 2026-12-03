package migrate_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/migrate"
)

func baseKindV1() engine.Kind {
	return engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "policy", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["mode", "legacy_ms", "nested"],
				"properties": {
					"mode": {"type": "string", "enum": ["fast", "safe"]},
					"legacy_ms": {"type": "integer", "minimum": 0},
					"deprecated_flag": {"type": "boolean"},
					"nested": {
						"type": "object",
						"properties": {
							"old_key": {"type": "string"},
							"count": {"type": "integer"}
						},
						"additionalProperties": false
					},
					"pool_ref": {
						"type": "object",
						"required": ["kind", "id", "version"],
						"properties": {
							"kind": {"const": "backend"},
							"id": {"type": "string"},
							"version": {"type": "string"}
						},
						"additionalProperties": false
					}
				},
				"additionalProperties": false
			}`),
			References: []engine.ReferenceRule{
				{Path: "/pool_ref", TargetKind: "backend", Required: false},
			},
			Overrides: []engine.OverrideRule{
				{Path: "/mode", Operation: engine.OpReplaceScalar},
				{Path: "/nested/old_key", Operation: engine.OpReplaceScalar},
				{Path: "/nested/count", Operation: engine.OpReplaceScalar, Min: floatPtr(1), Max: floatPtr(10)},
				{Path: "/deprecated_flag", Operation: engine.OpReplaceScalar},
			},
		},
	}
}

func baseKindV2() engine.Kind {
	return engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "policy", Version: "2.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["mode", "timeout_ms", "enabled", "nested"],
				"properties": {
					"mode": {"type": "string", "enum": ["turbo", "safe"]},
					"timeout_ms": {"type": "integer", "minimum": 0},
					"enabled": {"type": "boolean"},
					"nested": {
						"type": "object",
						"properties": {
							"new_key": {"type": "string"},
							"count": {"type": "integer"}
						},
						"additionalProperties": false
					},
					"extra_nested": {
						"type": "object",
						"properties": {
							"promoted": {"type": "string"}
						},
						"additionalProperties": false
					},
					"pool_ref": {
						"type": "object",
						"required": ["kind", "id", "version"],
						"properties": {
							"kind": {"const": "backend"},
							"id": {"type": "string"},
							"version": {"type": "string"}
						},
						"additionalProperties": false
					},
					"allocs": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["slot", "share"],
							"properties": {
								"slot": {"type": "string"},
								"share": {"type": "integer"}
							},
							"additionalProperties": false
						}
					}
				},
				"additionalProperties": false
			}`),
			References: []engine.ReferenceRule{
				{Path: "/pool_ref", TargetKind: "backend", Required: false},
			},
			Overrides: []engine.OverrideRule{
				{Path: "/mode", Operation: engine.OpReplaceScalar},
				{Path: "/extra_nested/promoted", Operation: engine.OpReplaceScalar},
				{Path: "/nested/count", Operation: engine.OpReplaceScalar, Min: floatPtr(1), Max: floatPtr(5)},
			},
		},
	}
}

func constrainedKindV2() engine.Kind {
	return engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "constrained_policy", Version: "2.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["allocs", "pool_ref"],
				"properties": {
					"pool_ref": {
						"type": "object",
						"required": ["kind", "id", "version"],
						"properties": {
							"kind": {"const": "backend"},
							"id": {"type": "string"},
							"version": {"type": "string"}
						},
						"additionalProperties": false
					},
					"allocs": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["slot", "share"],
							"properties": {
								"slot": {"type": "string"},
								"share": {"type": "integer"}
							},
							"additionalProperties": false
						}
					}
				},
				"additionalProperties": false
			}`),
			References: []engine.ReferenceRule{
				{Path: "/pool_ref", TargetKind: "backend", Required: true},
			},
			Overrides: []engine.OverrideRule{},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintUniqueBy, Path: "/allocs/*/slot"},
				{Type: engine.ConstraintSumEquals, Path: "/allocs/*/share", Target: json.Number("100")},
				{Type: engine.ConstraintRefMemberOf, Path: "/allocs/*/slot", RefPath: "/pool_ref", TargetPath: "/tiers/*"},
			},
		},
	}
}

func backendKind() engine.Kind {
	return engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "backend", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["tiers"],
				"properties": {
					"tiers": {
						"type": "array",
						"items": {"type": "string"}
					}
				},
				"additionalProperties": false
			}`),
			References: []engine.ReferenceRule{},
			Overrides:  []engine.OverrideRule{},
		},
	}
}

func callerKind() engine.Kind {
	return engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "caller", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["policies"],
				"properties": {
					"policies": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["kind", "id", "version"],
							"properties": {
								"kind": {"const": "policy"},
								"id": {"type": "string"},
								"version": {"type": "string"}
							},
							"additionalProperties": false
						}
					}
				},
				"additionalProperties": false
			}`),
			References: []engine.ReferenceRule{
				{Path: "/policies/*", TargetKind: "policy", Required: true},
			},
			Overrides: []engine.OverrideRule{},
		},
	}
}

func floatPtr(v float64) *float64 { return &v }

func setupTestEnv(t *testing.T) (*engine.KindRegistry, *engine.DefinitionStore) {
	t.Helper()
	reg := engine.NewKindRegistry()
	for _, k := range []engine.Kind{baseKindV1(), baseKindV2(), constrainedKindV2(), backendKind(), callerKind()} {
		if err := reg.Register(k); err != nil {
			t.Fatalf("register kind %s: %v", k.Ref(), err)
		}
	}
	store := engine.NewDefinitionStore(reg)
	return reg, store
}

func TestValidateMigrationMatrix(t *testing.T) {
	validStep := migrate.Step{Op: migrate.OpSetDefault, Path: "/enabled", Value: json.RawMessage(`true`)}
	baseMig := func() migrate.Migration {
		return migrate.Migration{
			APIVersion: engine.APIVersionV1,
			Kind:       migrate.MigrationType,
			Metadata:   engine.Metadata{ID: "mig-1", Version: "1.0.0"},
			Spec: migrate.MigrationSpec{
				TargetKind:      "policy",
				FromKindVersion: "1.0.0",
				ToKindVersion:   "2.0.0",
				Steps:           []migrate.Step{validStep},
			},
		}
	}

	tests := []struct {
		name string
		edit func(*migrate.Migration)
		code string
	}{
		{
			name: "bad apiVersion",
			edit: func(m *migrate.Migration) { m.APIVersion = "config/v2" },
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "bad kind",
			edit: func(m *migrate.Migration) { m.Kind = "Kind" },
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "id with slash",
			edit: func(m *migrate.Migration) { m.Metadata.ID = "bad/id" },
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "version latest disallowed",
			edit: func(m *migrate.Migration) { m.Metadata.Version = "latest" },
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "reserved targetKind",
			edit: func(m *migrate.Migration) { m.Spec.TargetKind = engine.OverlayType },
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "fromKindVersion latest",
			edit: func(m *migrate.Migration) { m.Spec.FromKindVersion = "latest" },
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "toKindVersion latest",
			edit: func(m *migrate.Migration) { m.Spec.ToKindVersion = "latest" },
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "same from and to kindVersion",
			edit: func(m *migrate.Migration) { m.Spec.ToKindVersion = "1.0.0" },
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "empty steps",
			edit: func(m *migrate.Migration) { m.Spec.Steps = nil },
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "unsupported step op",
			edit: func(m *migrate.Migration) {
				m.Spec.Steps = []migrate.Step{{Op: "eval-cel", Path: "/x"}}
			},
			code: migrate.CodeMigrationUnsupportedOp,
		},
		{
			name: "root pointer disallowed",
			edit: func(m *migrate.Migration) {
				m.Spec.Steps = []migrate.Step{{Op: migrate.OpRemoveField, Path: ""}}
			},
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "wildcard pointer disallowed",
			edit: func(m *migrate.Migration) {
				m.Spec.Steps = []migrate.Step{{Op: migrate.OpRemoveField, Path: "/allocs/*/slot"}}
			},
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "rename identical paths",
			edit: func(m *migrate.Migration) {
				m.Spec.Steps = []migrate.Step{{Op: migrate.OpRenameField, From: "/a", To: "/a"}}
			},
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "rename overlapping prefix",
			edit: func(m *migrate.Migration) {
				m.Spec.Steps = []migrate.Step{{Op: migrate.OpRenameField, From: "/a", To: "/a/b"}}
			},
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "rename rejects extraneous path",
			edit: func(m *migrate.Migration) {
				m.Spec.Steps = []migrate.Step{{Op: migrate.OpRenameField, From: "/a", To: "/b", Path: "/c"}}
			},
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "set-default invalid JSON",
			edit: func(m *migrate.Migration) {
				m.Spec.Steps = []migrate.Step{{Op: migrate.OpSetDefault, Path: "/enabled", Value: json.RawMessage(`{bad`)}}
			},
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "map-value empty mapping",
			edit: func(m *migrate.Migration) {
				m.Spec.Steps = []migrate.Step{{Op: migrate.OpMapValue, Path: "/mode"}}
			},
			code: migrate.CodeMigrationInvalid,
		},
		{
			name: "map-value invalid replacement JSON",
			edit: func(m *migrate.Migration) {
				m.Spec.Steps = []migrate.Step{{
					Op:      migrate.OpMapValue,
					Path:    "/mode",
					Mapping: map[string]json.RawMessage{"fast": json.RawMessage(`invalid`)},
				}}
			},
			code: migrate.CodeMigrationInvalid,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := baseMig()
			tc.edit(&m)
			err := migrate.ValidateMigration(m)
			if err == nil {
				t.Fatalf("expected error %s, got nil", tc.code)
			}
			if !engine.HasCode(err, tc.code) {
				t.Fatalf("expected error code %s, got %v", tc.code, err)
			}
		})
	}

	if err := migrate.ValidateMigration(baseMig()); err != nil {
		t.Fatalf("expected valid migration, got %v", err)
	}
}

func TestRunStepsAndOverlayRetargeting(t *testing.T) {
	reg, store := setupTestEnv(t)

	_, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "policy",
		Metadata:   engine.Metadata{ID: "core_policy", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"mode": "fast",
			"legacy_ms": 150,
			"deprecated_flag": false,
			"nested": {"old_key": "alpha", "count": 3}
		}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Second caller definition referencing core_policy@1.0.0 twice in array
	_, err = store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "caller",
		Metadata:   engine.Metadata{ID: "gateway_caller", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"policies": [
				{"kind": "policy", "id": "core_policy", "version": "1.0.0"}
			]
		}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	targetRef := engine.Reference{Kind: "policy", ID: "core_policy", Version: "1.0.0"}
	mig := migrate.Migration{
		APIVersion: engine.APIVersionV1,
		Kind:       migrate.MigrationType,
		Metadata:   engine.Metadata{ID: "policy-1-to-2", Version: "1.0.0"},
		Spec: migrate.MigrationSpec{
			TargetKind:      "policy",
			FromKindVersion: "1.0.0",
			ToKindVersion:   "2.0.0",
			Steps: []migrate.Step{
				{Op: migrate.OpRenameField, From: "/legacy_ms", To: "/timeout_ms"},
				{Op: migrate.OpRenameField, From: "/nested/old_key", To: "/extra_nested/promoted"},
				{Op: migrate.OpSetDefault, Path: "/enabled", Value: json.RawMessage(`true`)},
				{Op: migrate.OpSetDefault, Path: "/mode", Value: json.RawMessage(`"safe"`)}, // already present -> no-op
				{Op: migrate.OpRemoveField, Path: "/deprecated_flag"},
				{Op: migrate.OpMapValue, Path: "/mode", Mapping: map[string]json.RawMessage{"fast": json.RawMessage(`"turbo"`)}},
			},
		},
	}

	// Clean overlay: renames /nested/old_key -> /extra_nested/promoted (pruning empty /nested if alone),
	// maps "fast" -> "turbo", keeps count=4 within new max=5.
	cleanOv := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "tenant-clean", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  targetRef,
			Scope:   engine.Scope{"tenant": "acme"},
			Changes: json.RawMessage(`{"mode": "fast", "nested": {"old_key": "beta"}}`),
		},
	}

	res, err := migrate.Run(store, reg, mig, migrate.Options{
		Target:     targetRef,
		NewVersion: "2.0.0",
		Overlays:   []engine.Overlay{cleanOv},
	})
	if err != nil {
		t.Fatalf("unexpected migration error: %v", err)
	}
	if !res.Compatible {
		t.Fatalf("expected compatible migration result, got %+v", res.Overlays)
	}
	if res.TargetRef != (engine.Reference{Kind: "policy", ID: "core_policy", Version: "2.0.0"}) {
		t.Fatalf("unexpected targetRef: %+v", res.TargetRef)
	}
	if res.Definition.Metadata.KindVersion != "2.0.0" {
		t.Fatalf("expected kindVersion 2.0.0, got %q", res.Definition.Metadata.KindVersion)
	}

	var migratedSpec struct {
		Mode        string `json:"mode"`
		TimeoutMS   int    `json:"timeout_ms"`
		Enabled     bool   `json:"enabled"`
		ExtraNested struct {
			Promoted string `json:"promoted"`
		} `json:"extra_nested"`
	}
	if err := json.Unmarshal(res.Definition.Spec, &migratedSpec); err != nil {
		t.Fatal(err)
	}
	if migratedSpec.Mode != "turbo" || migratedSpec.TimeoutMS != 150 || !migratedSpec.Enabled || migratedSpec.ExtraNested.Promoted != "alpha" {
		t.Fatalf("unexpected migrated spec: %+v", migratedSpec)
	}

	// Verify immutable store.Put produces exact same ContentHash
	snap2, err := store.Put(res.Definition)
	if err != nil {
		t.Fatalf("put migrated definition: %v", err)
	}
	if snap2.ContentHash != res.ContentHash {
		t.Fatalf("content hash mismatch: result=%s stored=%s", res.ContentHash, snap2.ContentHash)
	}

	// Verify clean overlay retargeted + pruned /nested and did NOT inject set-default enabled
	if len(res.Overlays) != 1 || res.Overlays[0].MigratedOverlay == nil {
		t.Fatalf("expected 1 migrated overlay, got %+v", res.Overlays)
	}
	migOv := *res.Overlays[0].MigratedOverlay
	if migOv.Metadata.Version != "2.0.0" || migOv.Spec.Target != res.TargetRef {
		t.Fatalf("unexpected migrated overlay metadata/target: %+v", migOv)
	}
	var ovChanges map[string]any
	if err := json.Unmarshal(migOv.Spec.Changes, &ovChanges); err != nil {
		t.Fatal(err)
	}
	if _, hasNested := ovChanges["nested"]; hasNested {
		t.Fatalf("expected empty nested object to be pruned from overlay changes, got %v", ovChanges)
	}
	if _, hasEnabled := ovChanges["enabled"]; hasEnabled {
		t.Fatalf("did not expect set-default field injected into overlay, got %v", ovChanges)
	}
	if ovChanges["mode"] != "turbo" {
		t.Fatalf("expected mode=turbo in migrated overlay, got %v", ovChanges["mode"])
	}

	// Verify dependents scan
	if len(res.Dependents) != 1 || res.Dependents[0].Definition.String() != "caller/gateway_caller@1.0.0" || res.Dependents[0].Path != "/spec/policies/0" {
		t.Fatalf("unexpected dependents: %+v", res.Dependents)
	}
}

func TestOverlayBlockedCasesAndOrderIndependence(t *testing.T) {
	reg, store := setupTestEnv(t)

	_, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "policy",
		Metadata:   engine.Metadata{ID: "p", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"mode": "safe", "legacy_ms": 100, "deprecated_flag": false, "nested": {"count": 3}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	targetRef := engine.Reference{Kind: "policy", ID: "p", Version: "1.0.0"}

	mig := migrate.Migration{
		APIVersion: engine.APIVersionV1,
		Kind:       migrate.MigrationType,
		Metadata:   engine.Metadata{ID: "policy-mig", Version: "1.0.0"},
		Spec: migrate.MigrationSpec{
			TargetKind:      "policy",
			FromKindVersion: "1.0.0",
			ToKindVersion:   "2.0.0",
			Steps: []migrate.Step{
				{Op: migrate.OpRenameField, From: "/legacy_ms", To: "/timeout_ms"},
				{Op: migrate.OpSetDefault, Path: "/enabled", Value: json.RawMessage(`true`)},
				{Op: migrate.OpRemoveField, Path: "/deprecated_flag"},
			},
		},
	}

	ovConstraint := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "b-ov", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  targetRef,
			Scope:   engine.Scope{"tenant": "t1"},
			Changes: json.RawMessage(`{"nested": {"count": 8}}`), // exceeds v2 max 5
		},
	}
	ovRemoved := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "a-ov", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  targetRef,
			Scope:   engine.Scope{"tenant": "t2"},
			Changes: json.RawMessage(`{"deprecated_flag": true}`), // touches removed field
		},
	}
	ovVerConflict := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "c-ov", Version: "2.0.0"},
		Spec: engine.OverlaySpec{
			Target:  targetRef,
			Scope:   engine.Scope{"tenant": "t3"},
			Changes: json.RawMessage(`{"mode": "safe"}`),
		},
	}

	res1, err := migrate.Run(store, reg, mig, migrate.Options{
		Target:     targetRef,
		NewVersion: "2.0.0",
		Overlays:   []engine.Overlay{ovConstraint, ovVerConflict, ovRemoved},
	})
	if err != nil {
		t.Fatalf("expected report (not hard error) for incompatible overlays, got %v", err)
	}
	res2, err := migrate.Run(store, reg, mig, migrate.Options{
		Target:     targetRef,
		NewVersion: "2.0.0",
		Overlays:   []engine.Overlay{ovRemoved, ovConstraint, ovVerConflict},
	})
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := json.Marshal(res1)
	b2, _ := json.Marshal(res2)
	if string(b1) != string(b2) {
		t.Fatalf("expected order-independent JSON output:\n%s\nvs\n%s", b1, b2)
	}
	if res1.Compatible {
		t.Fatal("expected res1.Compatible == false")
	}
	if len(res1.Overlays) != 3 {
		t.Fatalf("expected 3 overlay results, got %d", len(res1.Overlays))
	}
	if res1.Overlays[0].Error == nil || res1.Overlays[0].Error.Code != migrate.CodeMigrationStepFailed {
		t.Fatalf("expected a-ov MIGRATION_STEP_FAILED, got %+v", res1.Overlays[0].Error)
	}
	if res1.Overlays[1].Error == nil || res1.Overlays[1].Error.Code != engine.CodeOverlayConstraintViolation {
		t.Fatalf("expected b-ov OVERLAY_CONSTRAINT_VIOLATION, got %+v", res1.Overlays[1].Error)
	}
	if res1.Overlays[2].Error == nil || res1.Overlays[2].Error.Code != migrate.CodeMigrationVersionConflict {
		t.Fatalf("expected c-ov MIGRATION_VERSION_CONFLICT, got %+v", res1.Overlays[2].Error)
	}

	// Wrong overlay target rejects Run upfront
	wrongTargetOv := ovConstraint
	wrongTargetOv.Spec.Target.ID = "other"
	if _, err := migrate.Run(store, reg, mig, migrate.Options{
		Target:     targetRef,
		NewVersion: "2.0.0",
		Overlays:   []engine.Overlay{wrongTargetOv},
	}); !engine.HasCode(err, engine.CodeOverlayTargetMismatch) {
		t.Fatalf("expected OVERLAY_TARGET_MISMATCH, got %v", err)
	}

	// Duplicate overlay rejects Run upfront
	if _, err := migrate.Run(store, reg, mig, migrate.Options{
		Target:     targetRef,
		NewVersion: "2.0.0",
		Overlays:   []engine.Overlay{ovConstraint, ovConstraint},
	}); !engine.HasCode(err, migrate.CodeMigrationInvalid) {
		t.Fatalf("expected duplicate overlay MIGRATION_INVALID, got %v", err)
	}

	// WriteResult refuses when Compatible is false
	if _, err := migrate.WriteResult(t.TempDir(), res1); !engine.HasCode(err, migrate.CodeMigrationStepFailed) {
		t.Fatalf("expected WriteResult refusal when incompatible, got %v", err)
	}
}

func TestRunErrorCasesAndConstraintEnforcement(t *testing.T) {
	reg, store := setupTestEnv(t)

	_, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "policy",
		Metadata:   engine.Metadata{ID: "bad_mig", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"mode": "fast", "legacy_ms": 100, "nested": {"count": 2}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	target := engine.Reference{Kind: "policy", ID: "bad_mig", Version: "1.0.0"}

	// Version conflict against same version
	validMig := migrate.Migration{
		APIVersion: engine.APIVersionV1,
		Kind:       migrate.MigrationType,
		Metadata:   engine.Metadata{ID: "m", Version: "1.0.0"},
		Spec: migrate.MigrationSpec{
			TargetKind:      "policy",
			FromKindVersion: "1.0.0",
			ToKindVersion:   "2.0.0",
			Steps: []migrate.Step{
				{Op: migrate.OpRenameField, From: "/legacy_ms", To: "/timeout_ms"},
				{Op: migrate.OpSetDefault, Path: "/enabled", Value: json.RawMessage(`true`)},
				{Op: migrate.OpMapValue, Path: "/mode", Mapping: map[string]json.RawMessage{"fast": json.RawMessage(`"turbo"`)}},
			},
		},
	}
	if _, err := migrate.Run(store, reg, validMig, migrate.Options{Target: target, NewVersion: "1.0.0"}); !engine.HasCode(err, migrate.CodeMigrationVersionConflict) {
		t.Fatalf("expected MIGRATION_VERSION_CONFLICT, got %v", err)
	}

	// Schema failure when missing required field default ("enabled")
	incompleteMig := validMig
	incompleteMig.Spec.Steps = []migrate.Step{
		{Op: migrate.OpRenameField, From: "/legacy_ms", To: "/timeout_ms"},
		{Op: migrate.OpMapValue, Path: "/mode", Mapping: map[string]json.RawMessage{"fast": json.RawMessage(`"turbo"`)}},
	}
	if _, err := migrate.Run(store, reg, incompleteMig, migrate.Options{Target: target, NewVersion: "2.0.0"}); !engine.HasCode(err, engine.CodeSchemaValidationFailed) {
		t.Fatalf("expected SCHEMA_VALIDATION_FAILED, got %v", err)
	}

	// Constraint violation when set-default produces invalid sum-equals or ref-member-of
	constrainedV1 := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "constrained_policy", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema:     constrainedKindV2().Spec.Schema,
			References: constrainedKindV2().Spec.References,
		},
	}
	if err := reg.Register(constrainedV1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "backend",
		Metadata:   engine.Metadata{ID: "be1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"tiers": ["primary"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "constrained_policy",
		Metadata:   engine.Metadata{ID: "cp1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"pool_ref": {"kind": "backend", "id": "be1", "version": "1.0.0"},
			"allocs": [{"slot": "primary", "share": 100}]
		}`),
	}); err != nil {
		t.Fatal(err)
	}
	cpTarget := engine.Reference{Kind: "constrained_policy", ID: "cp1", Version: "1.0.0"}
	sumFailMig := migrate.Migration{
		APIVersion: engine.APIVersionV1,
		Kind:       migrate.MigrationType,
		Metadata:   engine.Metadata{ID: "cp-sum-fail", Version: "1.0.0"},
		Spec: migrate.MigrationSpec{
			TargetKind:      "constrained_policy",
			FromKindVersion: "1.0.0",
			ToKindVersion:   "2.0.0",
			Steps: []migrate.Step{
				{Op: migrate.OpRemoveField, Path: "/allocs"},
				{Op: migrate.OpSetDefault, Path: "/allocs", Value: json.RawMessage(`[{"slot": "primary", "share": 80}]`)},
			},
		},
	}
	if _, err := migrate.Run(store, reg, sumFailMig, migrate.Options{Target: cpTarget, NewVersion: "2.0.0"}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected sum-equals CONSTRAINT_VIOLATION, got %v", err)
	}
	refMemberFailMig := sumFailMig
	refMemberFailMig.Spec.Steps = []migrate.Step{
		{Op: migrate.OpRemoveField, Path: "/allocs"},
		{Op: migrate.OpSetDefault, Path: "/allocs", Value: json.RawMessage(`[{"slot": "unknown_tier", "share": 100}]`)},
	}
	if _, err := migrate.Run(store, reg, refMemberFailMig, migrate.Options{Target: cpTarget, NewVersion: "2.0.0"}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected ref-member-of CONSTRAINT_VIOLATION, got %v", err)
	}

	// Kind version mismatch
	_, err = store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "policy",
		Metadata:   engine.Metadata{ID: "already_v2", Version: "2.0.0", KindVersion: "2.0.0"},
		Spec:       json.RawMessage(`{"mode": "safe", "timeout_ms": 100, "enabled": true, "nested": {"count": 1}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Run(store, reg, validMig, migrate.Options{
		Target:     engine.Reference{Kind: "policy", ID: "already_v2", Version: "2.0.0"},
		NewVersion: "3.0.0",
	}); !engine.HasCode(err, migrate.CodeMigrationTargetMismatch) {
		t.Fatalf("expected MIGRATION_TARGET_MISMATCH, got %v", err)
	}
}

func TestLoadFileAndWriteResultImmutability(t *testing.T) {
	dir := t.TempDir()
	migPath := filepath.Join(dir, "mig.json")

	// Reject unknown field via DisallowUnknownFields
	badJSON := `{
		"apiVersion": "config/v1",
		"kind": "Migration",
		"metadata": {"id": "m", "version": "1.0.0"},
		"spec": {
			"targetKind": "policy",
			"fromKindVersion": "1.0.0",
			"toKindVersion": "2.0.0",
			"unknownField": true,
			"steps": [{"op": "remove-field", "path": "/x"}]
		}
	}`
	if err := os.WriteFile(migPath, []byte(badJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.LoadFile(migPath); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("expected unknown field error, got %v", err)
	}

	reg, store := setupTestEnv(t)
	_, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "policy",
		Metadata:   engine.Metadata{ID: "w", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"mode": "safe", "legacy_ms": 50, "nested": {"count": 2}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	mig := migrate.Migration{
		APIVersion: engine.APIVersionV1,
		Kind:       migrate.MigrationType,
		Metadata:   engine.Metadata{ID: "m", Version: "1.0.0"},
		Spec: migrate.MigrationSpec{
			TargetKind:      "policy",
			FromKindVersion: "1.0.0",
			ToKindVersion:   "2.0.0",
			Steps: []migrate.Step{
				{Op: migrate.OpRenameField, From: "/legacy_ms", To: "/timeout_ms"},
				{Op: migrate.OpSetDefault, Path: "/enabled", Value: json.RawMessage(`true`)},
			},
		},
	}
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "ov-w", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "policy", ID: "w", Version: "1.0.0"},
			Scope:   engine.Scope{"environment": "prod"},
			Changes: json.RawMessage(`{"nested": {"count": 4}}`),
		},
	}

	res, err := migrate.Run(store, reg, mig, migrate.Options{
		Target:     engine.Reference{Kind: "policy", ID: "w", Version: "1.0.0"},
		NewVersion: "2.0.0",
		Overlays:   []engine.Overlay{ov},
	})
	if err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "out")
	written, err := migrate.WriteResult(outDir, res)
	if err != nil {
		t.Fatalf("WriteResult: %v", err)
	}
	if len(written) != 2 {
		t.Fatalf("expected 2 written files, got %v", written)
	}

	// Second WriteResult to same directory must refuse overwrite
	if _, err := migrate.WriteResult(outDir, res); !engine.HasCode(err, migrate.CodeMigrationVersionConflict) {
		t.Fatalf("expected MIGRATION_VERSION_CONFLICT on overwrite attempt, got %v", err)
	}
}
