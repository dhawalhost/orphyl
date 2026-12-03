package engine_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func setupStatusMappingFixture(t *testing.T) (*engine.KindRegistry, *engine.DefinitionStore, engine.Reference) {
	t.Helper()
	reg := engine.NewKindRegistry()
	if err := reg.Register(statusMappingKind("1.0.0")); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "status_mapping",
		Metadata:   engine.Metadata{ID: "delivery_status", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"status_type": "delivery",
			"mapping": {
				"PENDING": "pending",
				"COMPLETE": "completed"
			}
		}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	return reg, store, def.Ref()
}

func TestOverlayRestrictions(t *testing.T) {
	reg, store, root := setupStatusMappingFixture(t)
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "acme"}

	cases := []struct {
		name     string
		overlay  engine.Overlay
		wantCode string
	}{
		{
			name: "prohibited path",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov1", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   scope,
					Changes: json.RawMessage(`{"status_type":"hacked"}`),
				},
			},
			wantCode: engine.CodeOverlayPathNotAllowed,
		},
		{
			name: "wrong target",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov2", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  engine.Reference{Kind: "status_mapping", ID: "other", Version: "1.0.0"},
					Scope:   scope,
					Changes: json.RawMessage(`{"mapping":{"X":"y"}}`),
				},
			},
			wantCode: engine.CodeOverlayTargetMismatch,
		},
		{
			name: "wrong tenant scope",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov3", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   engine.Scope{"tenant": "other_tenant"},
					Changes: json.RawMessage(`{"mapping":{"X":"y"}}`),
				},
			},
			wantCode: engine.CodeOverlayScopeMismatch,
		},
		{
			name: "deletion via null rejected",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov4", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   scope,
					Changes: json.RawMessage(`{"mapping":{"PENDING":null}}`),
				},
			},
			wantCode: engine.CodeOverlayDeletionNotAllowed,
		},
		{
			name: "array value rejected",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov5", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   scope,
					Changes: json.RawMessage(`{"mapping":{"PENDING":["a"]}}`),
				},
			},
			wantCode: engine.CodeOverlayArrayNotAllowed,
		},
		{
			name: "invalid final schema value rejected atomically",
			overlay: engine.Overlay{
				APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
				Metadata: engine.Metadata{ID: "ov6", Version: "1.0.0"},
				Spec: engine.OverlaySpec{
					Target:  root,
					Scope:   scope,
					Changes: json.RawMessage(`{"mapping":{"READY":"processing","BAD":123}}`),
				},
			},
			wantCode: engine.CodeSchemaValidationFailed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolver.Resolve(root, scope, []engine.Overlay{tc.overlay})
			if !engine.HasCode(err, tc.wantCode) {
				t.Fatalf("expected code %s, got %v", tc.wantCode, err)
			}
		})
	}

	t.Run("atomic failure does not mutate base snapshot", func(t *testing.T) {
		snap, err := store.Get(root)
		if err != nil {
			t.Fatal(err)
		}
		var specMap map[string]any
		if err := json.Unmarshal(snap.Definition.Spec, &specMap); err != nil {
			t.Fatal(err)
		}
		m := specMap["mapping"].(map[string]any)
		if _, exists := m["READY"]; exists {
			t.Fatal("failed overlay mutated base snapshot")
		}
	})

	t.Run("overlay stacking rejected", func(t *testing.T) {
		ov := engine.Overlay{
			APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
			Metadata: engine.Metadata{ID: "ov1", Version: "1.0.0"},
			Spec: engine.OverlaySpec{
				Target:  root,
				Scope:   scope,
				Changes: json.RawMessage(`{"mapping":{"READY":"processing"}}`),
			},
		}
		_, err := resolver.Resolve(root, scope, []engine.Overlay{ov, ov})
		if !engine.HasCode(err, engine.CodeOverlayStackingNotSupported) {
			t.Fatalf("expected %s, got %v", engine.CodeOverlayStackingNotSupported, err)
		}
	})
}

func TestReplaceScalarAndMapReplaceOnly(t *testing.T) {
	reg := engine.NewKindRegistry()
	minVal := 1.0
	maxVal := 10.0
	k := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "policy", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["retries", "labels"],
				"properties": {
					"retries": {"type": "integer"},
					"labels": {"type": "object", "additionalProperties": {"type": "string"}}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/retries", Operation: engine.OpReplaceScalar, Min: &minVal, Max: &maxVal},
				{Path: "/labels", Operation: engine.OpMapEntryReplace, AdditionalProperties: false},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "policy",
		Metadata:   engine.Metadata{ID: "p1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"retries":3,"labels":{"tier":"standard"}}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "ent"}

	// Exceeding max rejected
	_, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "bad-max", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(`{"retries":20}`)},
	}})
	if !engine.HasCode(err, engine.CodeOverlayConstraintViolation) {
		t.Fatalf("expected %s, got %v", engine.CodeOverlayConstraintViolation, err)
	}

	// Adding new key under map-entry-replace rejected
	_, err = resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "bad-add", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(`{"labels":{"new_key":"x"}}`)},
	}})
	if !engine.HasCode(err, engine.CodeOverlayAddNotAllowed) {
		t.Fatalf("expected %s, got %v", engine.CodeOverlayAddNotAllowed, err)
	}

	// Valid scalar replace + map entry replace
	res, err := resolver.Resolve(def.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "good", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: scope, Changes: json.RawMessage(`{"retries":5,"labels":{"tier":"premium"}}`)},
	}})
	if err != nil {
		t.Fatalf("expected valid resolve, got %v", err)
	}
	rd := res.Definitions[def.Ref().String()]
	if rd.Provenance["/spec/retries"].Source != engine.ProvenanceSourceOverlay || rd.Provenance["/spec/labels/tier"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay provenance, got %+v", rd.Provenance)
	}
}

func TestNoOpOverrideAndRFC6901EscapingAndDeterminism(t *testing.T) {
	reg, store, root := setupStatusMappingFixture(t)
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "acme"}

	// COMPLETE is already "completed" (no-op); A/B~C tests RFC 6901 pointer escaping.
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "acme-ov", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target: root,
			Scope:  scope,
			Changes: json.RawMessage(`{
				"mapping": {
					"COMPLETE": "completed",
					"A/B~C": "processing"
				}
			}`),
		},
	}

	var baseline []byte
	for i := 0; i < 50; i++ {
		res, err := resolver.Resolve(root, scope, []engine.Overlay{ov})
		if err != nil {
			t.Fatalf("resolve %d failed: %v", i, err)
		}
		b, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			baseline = b
			prov := res.Definitions[root.String()].Provenance
			if prov["/spec/mapping/COMPLETE"].Source != engine.ProvenanceSourceBase {
				t.Fatalf("expected no-op override COMPLETE to retain base provenance, got %+v", prov["/spec/mapping/COMPLETE"])
			}
			if prov["/spec/mapping/A~1B~0C"].Source != engine.ProvenanceSourceOverlay {
				t.Fatalf("expected escaped RFC 6901 path /spec/mapping/A~1B~0C to have overlay provenance, got %+v", prov)
			}
		} else if !bytes.Equal(baseline, b) {
			t.Fatalf("non-deterministic output at run %d", i)
		}
	}
}
