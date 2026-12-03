package engine_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func TestConstraintRuleRegistrationValidation(t *testing.T) {
	baseSchema := json.RawMessage(`{"type":"object"}`)
	refs := []engine.ReferenceRule{{Path: "/pool", TargetKind: "pool"}}

	cases := []struct {
		name        string
		constraints []engine.ConstraintRule
	}{
		{
			name:        "empty path",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintUniqueBy, Path: " "}},
		},
		{
			name:        "root path rejected",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintUniqueBy, Path: ""}},
		},
		{
			name:        "malformed pointer",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintUniqueBy, Path: "no-slash"}},
		},
		{
			name:        "unsupported constraint type",
			constraints: []engine.ConstraintRule{{Type: "cel-expr", Path: "/x"}},
		},
		{
			name:        "sum-equals missing target",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintSumEquals, Path: "/weights/*"}},
		},
		{
			name:        "sum-equals invalid target",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintSumEquals, Path: "/weights/*", Target: json.Number("1/2")}},
		},
		{
			name:        "sum-equals rejects ref_path",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintSumEquals, Path: "/weights/*", RefPath: "/pool", Target: json.Number("1")}},
		},
		{
			name:        "unique-by rejects target",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintUniqueBy, Path: "/items/*/id", Target: json.Number("1")}},
		},
		{
			name:        "unique-by rejects target_path",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintUniqueBy, Path: "/items/*/id", TargetPath: "/x"}},
		},
		{
			name:        "ref-member-of rejects target",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintRefMemberOf, Path: "/routes/*/backend", RefPath: "/pool", TargetPath: "/backends/*/id", Target: json.Number("1")}},
		},
		{
			name:        "ref-member-of missing ref_path",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintRefMemberOf, Path: "/routes/*/backend", TargetPath: "/backends/*/id"}},
		},
		{
			name:        "ref-member-of undeclared ref_path",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintRefMemberOf, Path: "/routes/*/backend", RefPath: "/other", TargetPath: "/backends/*/id"}},
		},
		{
			name:        "ref-member-of wildcard in ref_path rejected",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintRefMemberOf, Path: "/routes/*/backend", RefPath: "/pools/*", TargetPath: "/backends/*/id"}},
		},
		{
			name:        "ref-member-of missing target_path",
			constraints: []engine.ConstraintRule{{Type: engine.ConstraintRefMemberOf, Path: "/routes/*/backend", RefPath: "/pool"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := engine.NewKindRegistry()
			err := reg.Register(engine.Kind{
				APIVersion: engine.APIVersionV1,
				Kind:       engine.KindType,
				Metadata:   engine.Metadata{ID: "constrained", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema:      baseSchema,
					References:  refs,
					Constraints: tc.constraints,
				},
			})
			if !engine.HasCode(err, engine.CodeKindInvalid) {
				t.Fatalf("expected %s, got %v", engine.CodeKindInvalid, err)
			}
		})
	}
}

func TestSumEqualsBigRatAndOverlayAtomicity(t *testing.T) {
	reg := engine.NewKindRegistry()
	err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "split", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["weights"],
				"properties": {
					"weights": {
						"type": "object",
						"additionalProperties": { "type": "number", "minimum": 0, "maximum": 1 }
					},
					"items": {
						"type": "array",
						"items": {
							"type": "object",
							"properties": { "weight": { "type": "number" } }
						}
					}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/weights", Operation: engine.OpMapEntryReplace},
			},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintSumEquals, Path: "/weights/*", Target: json.Number("1")},
				{Type: engine.ConstraintSumEquals, Path: "/items/*/weight", Target: json.Number("100")},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	// 0.1 + 0.2 + 0.7 == 1 exactly in big.Rat (would fail naive float64 == 1 in many combinations)
	validDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "split",
		Metadata:   engine.Metadata{ID: "s1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"weights": { "a": 0.1, "b": 0.2, "c": 0.7 },
			"items": [ { "weight": 40 }, { "weight": 60 } ]
		}`),
	}
	if _, err := store.Put(validDef); err != nil {
		t.Fatalf("expected exact 0.1+0.2+0.7=1 to succeed, got %v", err)
	}

	// Base violation rejected at Put
	_, err = store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "split",
		Metadata:   engine.Metadata{ID: "bad", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"weights": { "a": 0.5, "b": 0.4 },
			"items": [ { "weight": 100 } ]
		}`),
	})
	if !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s at Put, got %v", engine.CodeConstraintViolation, err)
	}

	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "t1"}

	// Valid overlay preserving sum=1 succeeds
	res, err := resolver.Resolve(validDef.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "good-split", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: validDef.Ref(), Scope: scope, Changes: json.RawMessage(`{"weights":{"a":0.5,"b":0.25,"c":0.25}}`)},
	}})
	if err != nil {
		t.Fatalf("expected balanced overlay to pass, got %v", err)
	}
	if res.Definitions[validDef.Ref().String()].Provenance["/spec/weights/a"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay provenance on /spec/weights/a")
	}

	// Unbalanced overlay fails atomically with CONSTRAINT_VIOLATION and does not mutate base
	_, err = resolver.Resolve(validDef.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "bad-split", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: validDef.Ref(), Scope: scope, Changes: json.RawMessage(`{"weights":{"a":0.5}}`)},
	}})
	if !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s on unbalanced overlay, got %v", engine.CodeConstraintViolation, err)
	}
	snap, _ := store.Get(validDef.Ref())
	if !json.Valid(snap.Definition.Spec) {
		t.Fatal("invalid base spec")
	}
	doc, _ := engine.DecodeJSON(snap.Definition.Spec)
	v, ok, _ := engine.GetAtPointer(doc, "/weights/a")
	if !ok || v.(json.Number).String() != "0.1" {
		t.Fatalf("base snapshot was mutated after rejected overlay: %v", v)
	}

	// Non-numeric matched value rejected
	_, err = store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "split",
		Metadata:   engine.Metadata{ID: "nonnum", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"weights": { "a": 1 },
			"items": [ { "weight": 100 } ]
		}`),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUniqueByConstraint(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "uniq_kind", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{"type":"object"}`),
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintUniqueBy, Path: "/items/*/id"},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	// Unique succeeds
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "uniq_kind",
		Metadata: engine.Metadata{ID: "u1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"items":[{"id":"a"},{"id":"b"}]}`),
	}); err != nil {
		t.Fatalf("expected unique items to pass, got %v", err)
	}

	// Duplicate strings rejected
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "uniq_kind",
		Metadata: engine.Metadata{ID: "dup_str", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"items":[{"id":"a"},{"id":"a"}]}`),
	}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for duplicate string, got %v", engine.CodeConstraintViolation, err)
	}

	// Numeric normalization catches 1 vs 1.0 as duplicate
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "uniq_kind",
		Metadata: engine.Metadata{ID: "dup_num", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"items":[{"id":1},{"id":1.0}]}`),
	}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for duplicate numeric 1 vs 1.0, got %v", engine.CodeConstraintViolation, err)
	}
}

func TestRefMemberOfCrossDefinitionAndPostOverlay(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "pool", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["primary", "members"],
				"properties": {
					"primary": { "type": "string" },
					"members": { "type": "array", "items": { "type": "string" } }
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/primary", Operation: engine.OpReplaceScalar},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "router", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["selected"],
				"properties": {
					"pool": {
						"type": "object",
						"required": ["kind", "id", "version"],
						"properties": {
							"kind": { "const": "pool" },
							"id": { "type": "string" },
							"version": { "type": "string" }
						}
					},
					"selected": { "type": "array", "items": { "type": "string" } }
				}
			}`),
			References: []engine.ReferenceRule{
				{Path: "/pool", TargetKind: "pool", Required: false},
			},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintRefMemberOf, Path: "/selected/*", RefPath: "/pool", TargetPath: "/primary"},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	poolDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "pool",
		Metadata: engine.Metadata{ID: "p1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"primary":"node-a","members":["node-a","node-b"]}`),
	}
	if _, err := store.Put(poolDef); err != nil {
		t.Fatal(err)
	}

	validRouter := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "router",
		Metadata: engine.Metadata{ID: "r_ok", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"pool":{"kind":"pool","id":"p1","version":"1.0.0"},"selected":["node-a"]}`),
	}
	if _, err := store.Put(validRouter); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.BuildGraph(store, reg, validRouter.Ref()); err != nil {
		t.Fatalf("expected valid ref-member-of graph, got %v", err)
	}

	// Optional ref omitted -> skips cleanly
	noRefRouter := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "router",
		Metadata: engine.Metadata{ID: "r_opt", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"selected":["anything"]}`),
	}
	if _, err := store.Put(noRefRouter); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.BuildGraph(store, reg, noRefRouter.Ref()); err != nil {
		t.Fatalf("expected omitted optional ref to skip ref-member-of, got %v", err)
	}

	// Invalid member caught at BuildGraph
	badRouter := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "router",
		Metadata: engine.Metadata{ID: "r_bad", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"pool":{"kind":"pool","id":"p1","version":"1.0.0"},"selected":["missing-node"]}`),
	}
	if _, err := store.Put(badRouter); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.BuildGraph(store, reg, badRouter.Ref()); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for non-member value, got %v", engine.CodeConstraintViolation, err)
	}

	// Overlay modifying referenced target (pool.primary) invalidates router's ref-member-of post-overlay
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{"tenant": "t1"}
	_, err := resolver.Resolve(validRouter.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "break-member", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: poolDef.Ref(), Scope: scope, Changes: json.RawMessage(`{"primary":"node-b"}`)},
	}})
	if !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s when overlay breaks downstream ref-member-of, got %v", engine.CodeConstraintViolation, err)
	}
}
