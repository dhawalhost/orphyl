package engine_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func statusMappingKind(version string) engine.Kind {
	return engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "status_mapping", Version: version},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["status_type", "mapping"],
				"properties": {
					"status_type": {"type": "string"},
					"mapping": {"type": "object", "additionalProperties": {"type": "string"}}
				},
				"additionalProperties": false
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/mapping", Operation: engine.OpMapEntryAddOrReplace, AdditionalProperties: true},
			},
		},
	}
}

func TestKindRegistry(t *testing.T) {
	t.Run("valid registration and multiple versions coexist", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		if err := reg.Register(statusMappingKind("1.0.0")); err != nil {
			t.Fatalf("register v1 failed: %v", err)
		}

		v2 := statusMappingKind("2.0.0")
		v2.Spec.Schema = json.RawMessage(`{
			"type": "object",
			"required": ["status_type", "mapping", "description"],
			"properties": {
				"status_type": {"type": "string"},
				"description": {"type": "string"},
				"mapping": {"type": "object", "additionalProperties": {"type": "string"}}
			}
		}`)
		if err := reg.Register(v2); err != nil {
			t.Fatalf("register v2 failed: %v", err)
		}

		versions := reg.Versions("status_mapping")
		if len(versions) != 2 || versions[0] != "1.0.0" || versions[1] != "2.0.0" {
			t.Fatalf("unexpected versions: %v", versions)
		}

		k1, _, err := reg.Get("status_mapping", "1.0.0")
		if err != nil || k1.Metadata.Version != "1.0.0" {
			t.Fatalf("get v1 failed: %v", err)
		}
		k2, _, err := reg.Get("status_mapping", "2.0.0")
		if err != nil || k2.Metadata.Version != "2.0.0" {
			t.Fatalf("get v2 failed: %v", err)
		}
	})

	t.Run("duplicate registration rejected", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		if err := reg.Register(statusMappingKind("1.0.0")); err != nil {
			t.Fatalf("initial register failed: %v", err)
		}
		err := reg.Register(statusMappingKind("1.0.0"))
		if !engine.HasCode(err, engine.CodeKindAlreadyExists) {
			t.Fatalf("expected %s, got %v", engine.CodeKindAlreadyExists, err)
		}
	})

	t.Run("invalid JSON schema rejected", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		bad := statusMappingKind("1.0.0")
		bad.Spec.Schema = json.RawMessage(`{"type": "bogus_type"}`)
		err := reg.Register(bad)
		if !engine.HasCode(err, engine.CodeSchemaInvalid) {
			t.Fatalf("expected %s, got %v", engine.CodeSchemaInvalid, err)
		}
	})

	t.Run("external schema ref blocked", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		ext := statusMappingKind("1.0.0")
		ext.Spec.Schema = json.RawMessage(`{"$ref": "https://example.com/schema.json"}`)
		err := reg.Register(ext)
		if !engine.HasCode(err, engine.CodeSchemaInvalid) && !engine.HasCode(err, engine.CodeSchemaExternalRefBlocked) {
			t.Fatalf("expected schema error for external ref, got %v", err)
		}
	})

	t.Run("unknown kind lookup rejected", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		_, _, err := reg.Get("unknown_kind", "1.0.0")
		if !engine.HasCode(err, engine.CodeKindNotFound) {
			t.Fatalf("expected %s, got %v", engine.CodeKindNotFound, err)
		}
	})

	t.Run("latest kind version rejected", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		err := reg.Register(statusMappingKind("latest"))
		if !engine.HasCode(err, engine.CodeKindInvalid) {
			t.Fatalf("expected %s, got %v", engine.CodeKindInvalid, err)
		}
	})
}

func TestDefinitionStoreAndSchemaPinning(t *testing.T) {
	t.Run("valid, invalid spec, missing kind, and immutable snapshots", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		if err := reg.Register(statusMappingKind("1.0.0")); err != nil {
			t.Fatal(err)
		}
		store := engine.NewDefinitionStore(reg)

		// Missing kindVersion
		_, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "status_mapping",
			Metadata:   engine.Metadata{ID: "no_kind_ver", Version: "1.0.0"},
			Spec:       json.RawMessage(`{"status_type":"delivery","mapping":{"PENDING":"pending"}}`),
		})
		if !engine.HasCode(err, engine.CodeDefMissingKindVersion) {
			t.Fatalf("expected %s, got %v", engine.CodeDefMissingKindVersion, err)
		}

		// Missing kind
		_, err = store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "nonexistent",
			Metadata:   engine.Metadata{ID: "x", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{}`),
		})
		if !engine.HasCode(err, engine.CodeKindNotFound) {
			t.Fatalf("expected %s, got %v", engine.CodeKindNotFound, err)
		}

		// Invalid spec against schema
		_, err = store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "status_mapping",
			Metadata:   engine.Metadata{ID: "bad", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"status_type": "delivery"}`),
		})
		if !engine.HasCode(err, engine.CodeSchemaValidationFailed) {
			t.Fatalf("expected %s, got %v", engine.CodeSchemaValidationFailed, err)
		}

		// Valid definition
		def := engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "status_mapping",
			Metadata:   engine.Metadata{ID: "delivery_status", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"status_type":"delivery","mapping":{"PENDING":"pending"}}`),
		}
		snap, err := store.Put(def)
		if err != nil {
			t.Fatalf("put valid def failed: %v", err)
		}
		if snap.KindVersion != "1.0.0" {
			t.Fatalf("expected pinned kindVersion 1.0.0, got %q", snap.KindVersion)
		}
		if snap.ContentHash == "" {
			t.Fatal("expected non-empty content hash")
		}

		// Duplicate snapshot identity rejected (immutable)
		_, err = store.Put(def)
		if !engine.HasCode(err, engine.CodeDefAlreadyExists) {
			t.Fatalf("expected %s, got %v", engine.CodeDefAlreadyExists, err)
		}

		// Mutating returned snapshot bytes does not mutate store
		snap.Definition.Spec[0] = 'X'
		fetched, err := store.Get(def.Ref())
		if err != nil {
			t.Fatalf("get failed: %v", err)
		}
		if fetched.Definition.Spec[0] != '{' {
			t.Fatalf("store snapshot was mutated through returned clone")
		}
	})

	t.Run("kind schema version pinning across multiple kind versions", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		if err := reg.Register(statusMappingKind("1.0.0")); err != nil {
			t.Fatal(err)
		}
		store := engine.NewDefinitionStore(reg)

		// Omitting kindVersion must fail even when only 1.0.0 exists
		_, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "status_mapping",
			Metadata:   engine.Metadata{ID: "missing_pin", Version: "1.0.0"},
			Spec:       json.RawMessage(`{"status_type":"delivery","mapping":{"PENDING":"pending"}}`),
		})
		if !engine.HasCode(err, engine.CodeDefMissingKindVersion) {
			t.Fatalf("expected %s, got %v", engine.CodeDefMissingKindVersion, err)
		}

		// Explicit pin to 1.0.0 succeeds
		snap1, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "status_mapping",
			Metadata:   engine.Metadata{ID: "s1", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"status_type":"delivery","mapping":{"PENDING":"pending"}}`),
		})
		if err != nil || snap1.KindVersion != "1.0.0" {
			t.Fatalf("expected pin 1.0.0, got %+v, err=%v", snap1, err)
		}

		// Register 2.0.0 requiring "description"
		v2 := statusMappingKind("2.0.0")
		v2.Spec.Schema = json.RawMessage(`{
			"type": "object",
			"required": ["status_type", "mapping", "description"],
			"properties": {
				"status_type": {"type": "string"},
				"description": {"type": "string"},
				"mapping": {"type": "object", "additionalProperties": {"type": "string"}}
			}
		}`)
		if err := reg.Register(v2); err != nil {
			t.Fatal(err)
		}

		// Storing another definition pinned to 1.0.0 still succeeds without "description"
		snap2, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "status_mapping",
			Metadata:   engine.Metadata{ID: "s2", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(`{"status_type":"delivery","mapping":{"PENDING":"pending"}}`),
		})
		if err != nil || snap2.KindVersion != "1.0.0" {
			t.Fatalf("expected explicit pin 1.0.0, got err=%v", err)
		}

		// Storing a definition pinned to 2.0.0 validates against 2.0.0 schema
		_, err = store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "status_mapping",
			Metadata:   engine.Metadata{ID: "s3", Version: "1.0.0", KindVersion: "2.0.0"},
			Spec:       json.RawMessage(`{"status_type":"delivery","mapping":{"PENDING":"pending"}}`),
		})
		if !engine.HasCode(err, engine.CodeSchemaValidationFailed) {
			t.Fatalf("expected %s for 2.0.0 missing description, got %v", engine.CodeSchemaValidationFailed, err)
		}

		snap3, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "status_mapping",
			Metadata:   engine.Metadata{ID: "s3", Version: "1.0.0", KindVersion: "2.0.0"},
			Spec:       json.RawMessage(`{"status_type":"delivery","description":"v2 mapping","mapping":{"PENDING":"pending"}}`),
		})
		if err != nil || snap3.KindVersion != "2.0.0" {
			t.Fatalf("expected pin 2.0.0, got %+v, err=%v", snap3, err)
		}

		// Previously stored s1 remains pinned to 1.0.0
		got1, err := store.Get(engine.Reference{Kind: "status_mapping", ID: "s1", Version: "1.0.0"})
		if err != nil || got1.KindVersion != "1.0.0" {
			t.Fatalf("expected s1 pinned to 1.0.0, got %+v, err=%v", got1, err)
		}
	})
}
