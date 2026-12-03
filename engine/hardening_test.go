package engine_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func TestIdentifierDelimiterAndWhitespaceValidation(t *testing.T) {
	t.Run("ParseReference valid and invalid", func(t *testing.T) {
		ref, err := engine.ParseReference("policy/default@1.0.0")
		if err != nil {
			t.Fatalf("ParseReference valid failed: %v", err)
		}
		if ref.Kind != "policy" || ref.ID != "default" || ref.Version != "1.0.0" {
			t.Fatalf("unexpected ref: %+v", ref)
		}

		badRefs := []string{
			"",
			"policy",
			"policy/default",
			"policy/@1.0.0",
			"/default@1.0.0",
			"policy/default@",
			"a/b/c@1.0.0",
			"policy/def@1@2",
			"policy/def with space@1.0.0",
		}
		for _, raw := range badRefs {
			if _, err := engine.ParseReference(raw); !engine.HasCode(err, engine.CodeRefMalformed) {
				t.Fatalf("ParseReference(%q): expected %s, got %v", raw, engine.CodeRefMalformed, err)
			}
		}

		if _, err := engine.ParseReference("policy/default@latest"); !engine.HasCode(err, engine.CodeRefInvalidVersion) {
			t.Fatalf("expected %s for latest, got %v", engine.CodeRefInvalidVersion, err)
		}
	})

	t.Run("KindRegistry rejects delimiters and whitespace", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		for _, id := range []string{"bad/kind", "bad@kind", "bad kind", " "} {
			k := statusMappingKind("1.0.0")
			k.Metadata.ID = id
			if err := reg.Register(k); !engine.HasCode(err, engine.CodeKindInvalid) {
				t.Fatalf("Register id=%q: expected %s, got %v", id, engine.CodeKindInvalid, err)
			}
		}
		for _, ver := range []string{"1.0/0", "1.0@0", " 1.0.0"} {
			k := statusMappingKind(ver)
			if err := reg.Register(k); !engine.HasCode(err, engine.CodeKindInvalid) {
				t.Fatalf("Register ver=%q: expected %s, got %v", ver, engine.CodeKindInvalid, err)
			}
		}
		// Reserved Kind/Overlay IDs rejected
		for _, reserved := range []string{engine.KindType, engine.OverlayType} {
			k := statusMappingKind("1.0.0")
			k.Metadata.ID = reserved
			if err := reg.Register(k); !engine.HasCode(err, engine.CodeKindInvalid) {
				t.Fatalf("Register reserved=%q: expected %s, got %v", reserved, engine.CodeKindInvalid, err)
			}
		}
	})

	t.Run("DefinitionStore rejects delimiters and whitespace", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		if err := reg.Register(statusMappingKind("1.0.0")); err != nil {
			t.Fatal(err)
		}
		store := engine.NewDefinitionStore(reg)

		badDefs := []engine.Definition{
			{
				APIVersion: engine.APIVersionV1, Kind: "status_mapping",
				Metadata: engine.Metadata{ID: "bad/id", Version: "1.0.0", KindVersion: "1.0.0"},
				Spec:     json.RawMessage(`{"status_type":"x","mapping":{}}`),
			},
			{
				APIVersion: engine.APIVersionV1, Kind: "status_mapping",
				Metadata: engine.Metadata{ID: "bad@id", Version: "1.0.0", KindVersion: "1.0.0"},
				Spec:     json.RawMessage(`{"status_type":"x","mapping":{}}`),
			},
			{
				APIVersion: engine.APIVersionV1, Kind: "status_mapping",
				Metadata: engine.Metadata{ID: "ok", Version: "1.0.0 ", KindVersion: "1.0.0"},
				Spec:     json.RawMessage(`{"status_type":"x","mapping":{}}`),
			},
			{
				APIVersion: engine.APIVersionV1, Kind: "status_mapping",
				Metadata: engine.Metadata{ID: "ok", Version: "1.0.0", KindVersion: " 1.0.0 "},
				Spec:     json.RawMessage(`{"status_type":"x","mapping":{}}`),
			},
		}
		for i, def := range badDefs {
			if _, err := store.Put(def); !engine.HasCode(err, engine.CodeDefInvalid) {
				t.Fatalf("case %d: expected %s, got %v", i, engine.CodeDefInvalid, err)
			}
		}
	})
}

func TestKindRegistryRuleIntegrity(t *testing.T) {
	baseSchema := json.RawMessage(`{
		"type": "object",
		"properties": {
			"ref": {"type": "object"},
			"deps": {"type": "array"},
			"mapping": {"type": "object"},
			"retries": {"type": "integer"}
		}
	}`)

	minVal := 1.0
	maxVal := 10.0
	nanVal := math.NaN()
	infVal := math.Inf(1)

	cases := []struct {
		name string
		kind engine.Kind
		code string
	}{
		{
			name: "override overlaps exact reference rule",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k1", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema:     baseSchema,
					References: []engine.ReferenceRule{{Path: "/ref", TargetKind: "leaf"}},
					Overrides:  []engine.OverrideRule{{Path: "/ref/version", Operation: engine.OpReplaceScalar}},
				},
			},
			code: engine.CodeKindInvalid,
		},
		{
			name: "override overlaps array wildcard reference rule",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k2", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema:     baseSchema,
					References: []engine.ReferenceRule{{Path: "/deps/*", TargetKind: "leaf"}},
					Overrides:  []engine.OverrideRule{{Path: "/deps", Operation: engine.OpMapEntryReplace}},
				},
			},
			code: engine.CodeKindInvalid,
		},
		{
			name: "duplicate override rule path",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k3", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema: baseSchema,
					Overrides: []engine.OverrideRule{
						{Path: "/retries", Operation: engine.OpReplaceScalar},
						{Path: "/retries", Operation: engine.OpReplaceScalar},
					},
				},
			},
			code: engine.CodeKindInvalid,
		},
		{
			name: "overlapping ancestor and descendant override rules",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k4", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema: baseSchema,
					Overrides: []engine.OverrideRule{
						{Path: "/mapping", Operation: engine.OpMapEntryReplace},
						{Path: "/mapping/foo", Operation: engine.OpReplaceScalar},
					},
				},
			},
			code: engine.CodeKindInvalid,
		},
		{
			name: "min/max rejected on map-entry-replace",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k5", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema: baseSchema,
					Overrides: []engine.OverrideRule{
						{Path: "/mapping", Operation: engine.OpMapEntryReplace, Min: &minVal, Max: &maxVal},
					},
				},
			},
			code: engine.CodeKindInvalid,
		},
		{
			name: "NaN min bound rejected",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k6", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema: baseSchema,
					Overrides: []engine.OverrideRule{
						{Path: "/retries", Operation: engine.OpReplaceScalar, Min: &nanVal},
					},
				},
			},
			code: engine.CodeKindInvalid,
		},
		{
			name: "Inf max bound rejected",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k7", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema: baseSchema,
					Overrides: []engine.OverrideRule{
						{Path: "/retries", Operation: engine.OpReplaceScalar, Max: &infVal},
					},
				},
			},
			code: engine.CodeKindInvalid,
		},
		{
			name: "additionalProperties rejected on replace-scalar",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k8", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema: baseSchema,
					Overrides: []engine.OverrideRule{
						{Path: "/retries", Operation: engine.OpReplaceScalar, AdditionalProperties: true},
					},
				},
			},
			code: engine.CodeKindInvalid,
		},
		{
			name: "additionalProperties rejected on map-entry-replace",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k9", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema: baseSchema,
					Overrides: []engine.OverrideRule{
						{Path: "/mapping", Operation: engine.OpMapEntryReplace, AdditionalProperties: true},
					},
				},
			},
			code: engine.CodeKindInvalid,
		},
		{
			name: "array wildcard in override path rejected",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k10", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema:    baseSchema,
					Overrides: []engine.OverrideRule{{Path: "/deps/*", Operation: engine.OpReplaceScalar}},
				},
			},
			code: engine.CodeOverlayArrayNotAllowed,
		},
		{
			name: "unsupported override op rejected",
			kind: engine.Kind{
				APIVersion: engine.APIVersionV1, Kind: engine.KindType,
				Metadata: engine.Metadata{ID: "k11", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema:    baseSchema,
					Overrides: []engine.OverrideRule{{Path: "/retries", Operation: "json-merge"}},
				},
			},
			code: engine.CodeOverlayUnsupportedOp,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := engine.NewKindRegistry()
			err := reg.Register(tc.kind)
			if !engine.HasCode(err, tc.code) {
				t.Fatalf("expected %s, got %v", tc.code, err)
			}
		})
	}
}

func TestEnvironmentScopeNestedOverridesAndBigRatBounds(t *testing.T) {
	reg := engine.NewKindRegistry()
	minBig := float64(9007199254740992) // 2^53
	maxBig := float64(9007199254740992) // exact integer boundary where 2^53+1 == 2^53 in float64

	k := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "nested_cfg", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["nested", "big_num"],
				"properties": {
					"nested": {
						"type": "object",
						"required": ["a"],
						"properties": {
							"a": {
								"type": "object",
								"required": ["b"],
								"properties": {
									"b": {"type": "string"}
								}
							}
						}
					},
					"big_num": {"type": "integer"}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/nested/a/b", Operation: engine.OpReplaceScalar},
				{Path: "/big_num", Operation: engine.OpReplaceScalar, Min: &minBig, Max: &maxBig},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "nested_cfg",
		Metadata:   engine.Metadata{ID: "cfg1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"nested":{"a":{"b":"base-val"}},"big_num":9007199254740992}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	resolver := engine.NewResolver(reg, store)

	t.Run("arbitrary dimension and multi-label scopes record Provenance.Scope", func(t *testing.T) {
		ov := engine.Overlay{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.OverlayType,
			Metadata:   engine.Metadata{ID: "prod-ov", Version: "1.0.0"},
			Spec: engine.OverlaySpec{
				Target:  def.Ref(),
				Scope:   engine.Scope{"environment": "prod", "region": "eu"},
				Changes: json.RawMessage(`{"nested":{"a":{"b":"prod-val"}}}`),
			},
		}
		res, err := resolver.Resolve(def.Ref(), engine.Scope{"environment": "prod", "region": "eu", "extra": "ignored"}, []engine.Overlay{ov})
		if err != nil {
			t.Fatalf("resolve failed: %v", err)
		}
		prov := res.Definitions[def.Ref().String()].Provenance["/spec/nested/a/b"]
		if prov.Source != engine.ProvenanceSourceOverlay || prov.Scope["environment"] != "prod" || prov.Scope["region"] != "eu" || prov.Overlay != "prod-ov@1.0.0" {
			t.Fatalf("expected multi-label scope provenance, got %+v", prov)
		}

		// Mutating returned Scope clone must not corrupt other resolved output if re-resolved
		prov.Scope["region"] = "mutated"
		res2, err := resolver.Resolve(def.Ref(), engine.Scope{"environment": "prod", "region": "eu"}, []engine.Overlay{ov})
		if err != nil {
			t.Fatal(err)
		}
		if res2.Definitions[def.Ref().String()].Provenance["/spec/nested/a/b"].Scope["region"] != "eu" {
			t.Fatalf("expected immutable provenance scope clone")
		}

		// Mismatched dimension rejected on exact missing/different label
		_, err = resolver.Resolve(def.Ref(), engine.Scope{"environment": "prod", "region": "us"}, []engine.Overlay{ov})
		if !engine.HasCode(err, engine.CodeOverlayScopeMismatch) {
			t.Fatalf("expected %s, got %v", engine.CodeOverlayScopeMismatch, err)
		}
	})

	t.Run("nested empty change object rejected", func(t *testing.T) {
		ov := engine.Overlay{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.OverlayType,
			Metadata:   engine.Metadata{ID: "empty-nested", Version: "1.0.0"},
			Spec: engine.OverlaySpec{
				Target:  def.Ref(),
				Scope:   engine.Scope{"environment": "prod"},
				Changes: json.RawMessage(`{"nested":{"a":{}}}`),
			},
		}
		if _, err := resolver.Resolve(def.Ref(), engine.Scope{"environment": "prod"}, []engine.Overlay{ov}); !engine.HasCode(err, engine.CodeOverlayEmptyChanges) {
			t.Fatalf("expected %s, got %v", engine.CodeOverlayEmptyChanges, err)
		}
	})

	t.Run("big.Rat catches 2^53+1 precision loss against max=2^53", func(t *testing.T) {
		ov := engine.Overlay{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.OverlayType,
			Metadata:   engine.Metadata{ID: "big-ov", Version: "1.0.0"},
			Spec: engine.OverlaySpec{
				Target:  def.Ref(),
				Scope:   engine.Scope{"environment": "prod"},
				Changes: json.RawMessage(`{"big_num":9007199254740993}`),
			},
		}
		_, err := resolver.Resolve(def.Ref(), engine.Scope{"environment": "prod"}, []engine.Overlay{ov})
		if !engine.HasCode(err, engine.CodeOverlayConstraintViolation) {
			t.Fatalf("expected %s for 2^53+1 > 2^53, got %v", engine.CodeOverlayConstraintViolation, err)
		}
	})
}

func TestRequiredArrayElementReferenceValidation(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "leaf", Version: "1.0.0"},
		Spec:       engine.KindSpec{Schema: json.RawMessage(`{"type":"object"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "pipeline", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["steps"],
				"properties": {
					"steps": {
						"type": "array",
						"items": { "type": "object" }
					}
				}
			}`),
			References: []engine.ReferenceRule{
				{Path: "/steps/*/policy", TargetKind: "leaf", Required: true},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "leaf",
		Metadata: engine.Metadata{ID: "l1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{}`),
	}); err != nil {
		t.Fatal(err)
	}

	// Element 0 has policy, element 1 omits policy -> must fail with REF_MALFORMED
	badPipe := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "pipeline",
		Metadata: engine.Metadata{ID: "p1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"steps": [
				{ "policy": { "kind": "leaf", "id": "l1", "version": "1.0.0" } },
				{ "name": "missing-policy-step" }
			]
		}`),
	}
	if _, err := store.Put(badPipe); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.BuildGraph(store, reg, badPipe.Ref()); !engine.HasCode(err, engine.CodeRefMalformed) {
		t.Fatalf("expected %s for missing required reference in array element, got %v", engine.CodeRefMalformed, err)
	}

	// Empty array with Required: true -> also fails with REF_MALFORMED
	emptyPipe := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "pipeline",
		Metadata: engine.Metadata{ID: "p_empty", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"steps":[]}`),
	}
	if _, err := store.Put(emptyPipe); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.BuildGraph(store, reg, emptyPipe.Ref()); !engine.HasCode(err, engine.CodeRefMalformed) {
		t.Fatalf("expected %s for empty array with required ref, got %v", engine.CodeRefMalformed, err)
	}
}

func TestConcurrencyRegistryStoreResolver(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := reg.Register(statusMappingKind("1.0.0")); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	baseDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "status_mapping",
		Metadata:   engine.Metadata{ID: "shared", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"status_type":"delivery","mapping":{"PENDING":"pending"}}`),
	}
	if _, err := store.Put(baseDef); err != nil {
		t.Fatal(err)
	}
	resolver := engine.NewResolver(reg, store)

	var wg sync.WaitGroup
	errs := make(chan error, 60)

	for i := 0; i < 20; i++ {
		i := i
		wg.Add(3)
		go func() {
			defer wg.Done()
			k := statusMappingKind(fmt.Sprintf("1.0.%d", i+1))
			if err := reg.Register(k); err != nil {
				errs <- err
			}
			_ = reg.List()
		}()
		go func() {
			defer wg.Done()
			d := engine.Definition{
				APIVersion: engine.APIVersionV1,
				Kind:       "status_mapping",
				Metadata:   engine.Metadata{ID: fmt.Sprintf("def_%d", i), Version: "1.0.0", KindVersion: "1.0.0"},
				Spec:       json.RawMessage(`{"status_type":"delivery","mapping":{"PENDING":"pending"}}`),
			}
			if _, err := store.Put(d); err != nil {
				errs <- err
			}
			_ = store.All()
		}()
		go func() {
			defer wg.Done()
			if _, err := resolver.Resolve(baseDef.Ref(), engine.Scope{}, nil); err != nil {
				errs <- err
			}
		}()
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent operation failed: %v", err)
	}
}

func TestHelpersCoveragePointerCanonicalErrorsListing(t *testing.T) {
	t.Run("Error formatting and Unwrap", func(t *testing.T) {
		cause := errors.New("underlying cause")
		reg := engine.NewKindRegistry()
		ext := statusMappingKind("1.0.0")
		ext.Spec.Schema = json.RawMessage(`{"$ref":"https://example.com/x.json"}`)
		err := reg.Register(ext)
		if err == nil || !strings.Contains(err.Error(), engine.CodeSchemaExternalRefBlocked) {
			t.Fatalf("unexpected Error() string: %v", err)
		}
		if errors.Unwrap(err) == nil {
			t.Fatal("expected wrapped cause from CompileSchema external ref error")
		}
		_ = cause

		// Also cover Resolver nil guard
		var nilRes engine.Resolver
		if _, err := nilRes.Resolve(engine.Reference{Kind: "k", ID: "id", Version: "1.0.0"}, engine.Scope{}, nil); !engine.HasCode(err, engine.CodeDefInvalid) {
			t.Fatalf("expected %s for nil resolver, got %v", engine.CodeDefInvalid, err)
		}
	})

	t.Run("Pointer helpers and RFC 6901 arrays", func(t *testing.T) {
		if err := engine.ValidatePointer("/a/b~0c/d~1e"); err != nil {
			t.Fatalf("valid pointer failed: %v", err)
		}
		for _, bad := range []string{"no-slash", "/bad~2escape", "/dangling~"} {
			if err := engine.ValidatePointer(bad); err == nil {
				t.Fatalf("expected error for invalid pointer %q", bad)
			}
		}
		if got := engine.FormatPointer("a", "b/c~d"); got != "/a/b~1c~0d" {
			t.Fatalf("FormatPointer got %q", got)
		}
		if got := engine.FormatPointer(); got != "" {
			t.Fatalf("FormatPointer empty got %q", got)
		}

		doc, err := engine.DecodeJSON(json.RawMessage(`{"items":[{"name":"first"},{"name":"second"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if v, ok, err := engine.GetAtPointer(doc, "/items/1/name"); err != nil || !ok || v != "second" {
			t.Fatalf("GetAtPointer array got v=%v ok=%v err=%v", v, ok, err)
		}
		for _, miss := range []string{"/items/01/name", "/items/9/name", "/items/abc/name", "/missing"} {
			if _, ok, err := engine.GetAtPointer(doc, miss); err != nil || ok {
				t.Fatalf("expected miss for %q, got ok=%v err=%v", miss, ok, err)
			}
		}
	})

	t.Run("DeepEqualJSON across types", func(t *testing.T) {
		a, _ := engine.DecodeJSON(json.RawMessage(`{"n":1,"arr":[true,null,{"k":"v"}]}`))
		b, _ := engine.DecodeJSON(json.RawMessage(`{"n":1.0,"arr":[true,null,{"k":"v"}]}`))
		c, _ := engine.DecodeJSON(json.RawMessage(`{"n":2,"arr":[true,null,{"k":"v"}]}`))
		if !engine.DeepEqualJSON(a, b) {
			t.Fatal("expected 1 and 1.0 nested JSON values to be DeepEqualJSON")
		}
		if engine.DeepEqualJSON(a, c) {
			t.Fatal("expected different numbers not to be DeepEqualJSON")
		}
		if !engine.DeepEqualJSON(nil, nil) || engine.DeepEqualJSON(nil, "x") {
			t.Fatal("unexpected nil comparison result")
		}
	})

	t.Run("KindRegistry.List and DefinitionStore.List/All", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		_ = reg.Register(statusMappingKind("2.0.0"))
		_ = reg.Register(statusMappingKind("1.0.0"))
		list := reg.List()
		if len(list) != 2 || list[0].Metadata.Version != "1.0.0" || list[1].Metadata.Version != "2.0.0" {
			t.Fatalf("unexpected KindRegistry.List: %+v", list)
		}

		store := engine.NewDefinitionStore(reg)
		_, _ = store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: "status_mapping",
			Metadata: engine.Metadata{ID: "b", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`{"status_type":"x","mapping":{}}`),
		})
		_, _ = store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: "status_mapping",
			Metadata: engine.Metadata{ID: "a", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`{"status_type":"x","mapping":{}}`),
		})
		all := store.All()
		if len(all) != 2 || all[0].Definition.Metadata.ID != "a" || all[1].Definition.Metadata.ID != "b" {
			t.Fatalf("unexpected DefinitionStore.All: %+v", all)
		}
		if len(store.List("other")) != 0 {
			t.Fatal("expected 0 snapshots for non-matching kind")
		}
	})
}

func TestReferenceRuleIntegrityAndValidationBranches(t *testing.T) {
	baseSchema := json.RawMessage(`{"type":"object"}`)
	cases := []struct {
		name string
		refs []engine.ReferenceRule
	}{
		{
			name: "duplicate reference rule path",
			refs: []engine.ReferenceRule{
				{Path: "/a", TargetKind: "leaf"},
				{Path: "/a", TargetKind: "node"},
			},
		},
		{
			name: "overlapping reference rule paths",
			refs: []engine.ReferenceRule{
				{Path: "/a", TargetKind: "leaf"},
				{Path: "/a/b", TargetKind: "leaf"},
			},
		},
		{
			name: "reserved meta-kind Kind target_kind",
			refs: []engine.ReferenceRule{{Path: "/a", TargetKind: engine.KindType}},
		},
		{
			name: "reserved meta-kind Overlay target_kind",
			refs: []engine.ReferenceRule{{Path: "/a", TargetKind: engine.OverlayType}},
		},
		{
			name: "empty reference rule path",
			refs: []engine.ReferenceRule{{Path: " ", TargetKind: "leaf"}},
		},
		{
			name: "malformed pointer in reference rule",
			refs: []engine.ReferenceRule{{Path: "no-slash", TargetKind: "leaf"}},
		},
		{
			name: "empty target_kind",
			refs: []engine.ReferenceRule{{Path: "/a", TargetKind: " "}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := engine.NewKindRegistry()
			err := reg.Register(engine.Kind{
				APIVersion: engine.APIVersionV1,
				Kind:       engine.KindType,
				Metadata:   engine.Metadata{ID: "k_ref", Version: "1.0.0"},
				Spec: engine.KindSpec{
					Schema:     baseSchema,
					References: tc.refs,
				},
			})
			if !engine.HasCode(err, engine.CodeKindInvalid) {
				t.Fatalf("expected %s, got %v", engine.CodeKindInvalid, err)
			}
		})
	}
}

func TestOverlayEnvelopeScopeValidationAndNilGuards(t *testing.T) {
	t.Run("ValidateOverlayEnvelope rejects invalid envelopes and whitespace scopes", func(t *testing.T) {
		target := engine.Reference{Kind: "status_mapping", ID: "s1", Version: "1.0.0"}
		cases := []struct {
			name string
			ov   engine.Overlay
			code string
		}{
			{
				name: "bad apiVersion",
				ov: engine.Overlay{
					APIVersion: "v0", Kind: engine.OverlayType,
					Metadata: engine.Metadata{ID: "o1", Version: "1.0.0"},
					Spec:     engine.OverlaySpec{Target: target, Scope: engine.Scope{"tenant": "acme"}, Changes: json.RawMessage(`{"a":1}`)},
				},
				code: engine.CodeOverlayInvalid,
			},
			{
				name: "wrong kind",
				ov: engine.Overlay{
					APIVersion: engine.APIVersionV1, Kind: "NotOverlay",
					Metadata: engine.Metadata{ID: "o1", Version: "1.0.0"},
					Spec:     engine.OverlaySpec{Target: target, Scope: engine.Scope{"tenant": "acme"}, Changes: json.RawMessage(`{"a":1}`)},
				},
				code: engine.CodeOverlayInvalid,
			},
			{
				name: "latest version",
				ov: engine.Overlay{
					APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
					Metadata: engine.Metadata{ID: "o1", Version: "latest"},
					Spec:     engine.OverlaySpec{Target: target, Scope: engine.Scope{"tenant": "acme"}, Changes: json.RawMessage(`{"a":1}`)},
				},
				code: engine.CodeOverlayInvalid,
			},
			{
				name: "empty scope",
				ov: engine.Overlay{
					APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
					Metadata: engine.Metadata{ID: "o1", Version: "1.0.0"},
					Spec:     engine.OverlaySpec{Target: target, Scope: engine.Scope{}, Changes: json.RawMessage(`{"a":1}`)},
				},
				code: engine.CodeOverlayInvalid,
			},
			{
				name: "whitespace-only value with valid peer label",
				ov: engine.Overlay{
					APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
					Metadata: engine.Metadata{ID: "o1", Version: "1.0.0"},
					Spec:     engine.OverlaySpec{Target: target, Scope: engine.Scope{"tenant": "   ", "environment": "prod"}, Changes: json.RawMessage(`{"a":1}`)},
				},
				code: engine.CodeOverlayInvalid,
			},
			{
				name: "padded scope value",
				ov: engine.Overlay{
					APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
					Metadata: engine.Metadata{ID: "o1", Version: "1.0.0"},
					Spec:     engine.OverlaySpec{Target: target, Scope: engine.Scope{"environment": " prod "}, Changes: json.RawMessage(`{"a":1}`)},
				},
				code: engine.CodeOverlayInvalid,
			},
			{
				name: "invalid scope key with slash",
				ov: engine.Overlay{
					APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
					Metadata: engine.Metadata{ID: "o1", Version: "1.0.0"},
					Spec:     engine.OverlaySpec{Target: target, Scope: engine.Scope{"bad/key": "prod"}, Changes: json.RawMessage(`{"a":1}`)},
				},
				code: engine.CodeOverlayInvalid,
			},
			{
				name: "non-object changes",
				ov: engine.Overlay{
					APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
					Metadata: engine.Metadata{ID: "o1", Version: "1.0.0"},
					Spec:     engine.OverlaySpec{Target: target, Scope: engine.Scope{"tenant": "acme"}, Changes: json.RawMessage(`[1,2]`)},
				},
				code: engine.CodeOverlayInvalid,
			},
			{
				name: "empty changes object",
				ov: engine.Overlay{
					APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
					Metadata: engine.Metadata{ID: "o1", Version: "1.0.0"},
					Spec:     engine.OverlaySpec{Target: target, Scope: engine.Scope{"tenant": "acme"}, Changes: json.RawMessage(`{}`)},
				},
				code: engine.CodeOverlayEmptyChanges,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := engine.ValidateOverlayEnvelope(tc.ov)
				if !engine.HasCode(err, tc.code) {
					t.Fatalf("expected %s, got %v", tc.code, err)
				}
			})
		}
	})

	t.Run("non-object Definition.Spec rejected by Put", func(t *testing.T) {
		reg := engine.NewKindRegistry()
		if err := reg.Register(engine.Kind{
			APIVersion: engine.APIVersionV1, Kind: engine.KindType,
			Metadata: engine.Metadata{ID: "any_kind", Version: "1.0.0"},
			Spec:     engine.KindSpec{Schema: json.RawMessage(`{}`)},
		}); err != nil {
			t.Fatal(err)
		}
		store := engine.NewDefinitionStore(reg)
		_, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1, Kind: "any_kind",
			Metadata: engine.Metadata{ID: "arr_spec", Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:     json.RawMessage(`[1, 2, 3]`),
		})
		if !engine.HasCode(err, engine.CodeDefInvalid) {
			t.Fatalf("expected %s for non-object spec, got %v", engine.CodeDefInvalid, err)
		}
	})

	t.Run("nil guards on BuildGraph, ValidateReferences, ApplyOverlay", func(t *testing.T) {
		ref := engine.Reference{Kind: "k", ID: "id", Version: "1.0.0"}
		if _, err := engine.BuildGraph(nil, nil, ref); !engine.HasCode(err, engine.CodeDefInvalid) {
			t.Fatalf("BuildGraph nil guard: expected %s, got %v", engine.CodeDefInvalid, err)
		}
		if _, err := engine.ValidateReferences(nil, nil, engine.Snapshot{}); !engine.HasCode(err, engine.CodeDefInvalid) {
			t.Fatalf("ValidateReferences nil guard: expected %s, got %v", engine.CodeDefInvalid, err)
		}
		if _, _, err := engine.ApplyOverlay(engine.Kind{}, nil, engine.Snapshot{}, engine.Scope{}, engine.Overlay{}); !engine.HasCode(err, engine.CodeSchemaInvalid) {
			t.Fatalf("ApplyOverlay nil compiled guard: expected %s, got %v", engine.CodeSchemaInvalid, err)
		}
	})
}

func TestErrorFormattingAndDecodeEdgeCases(t *testing.T) {
	cases := []struct {
		err  *engine.Error
		want string
	}{
		{&engine.Error{Code: "C", Artifact: "A", Path: "/p", Message: "m"}, "[C] A (/p): m"},
		{&engine.Error{Code: "C", Artifact: "A", Message: "m"}, "[C] A: m"},
		{&engine.Error{Code: "C", Path: "/p", Message: "m"}, "[C] (/p): m"},
		{&engine.Error{Code: "C", Message: "m"}, "[C] m"},
	}
	for _, tc := range cases {
		if got := tc.err.Error(); got != tc.want {
			t.Fatalf("Error() got %q, want %q", got, tc.want)
		}
	}
	if engine.HasCode(nil, "C") || engine.HasCode(errors.New("plain"), "C") {
		t.Fatal("HasCode should be false for nil and non-engine errors")
	}

	if _, err := engine.DecodeJSON(json.RawMessage("   ")); err == nil {
		t.Fatal("expected error for empty JSON")
	}
	if _, err := engine.DecodeJSON(json.RawMessage(`{"a":1} {"b":2}`)); err == nil {
		t.Fatal("expected error for trailing JSON token")
	}
	if _, err := engine.DecodeJSONObject(json.RawMessage(`"scalar"`)); err == nil {
		t.Fatal("expected error for non-object JSON")
	}
	if _, err := engine.CanonicalizeRaw(json.RawMessage(`{bad`)); err == nil {
		t.Fatal("expected error for malformed JSON")
	}

	// Non-scalar base target for replace-scalar
	reg := engine.NewKindRegistry()
	_ = reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "obj_kind", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema:    json.RawMessage(`{"type":"object"}`),
			Overrides: []engine.OverrideRule{{Path: "/target", Operation: engine.OpReplaceScalar}},
		},
	})
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "obj_kind",
		Metadata: engine.Metadata{ID: "d1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"target":{"nested":1}}`),
	}
	_, _ = store.Put(def)
	resolver := engine.NewResolver(reg, store)
	_, err := resolver.Resolve(def.Ref(), engine.Scope{"tenant": "t"}, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "ov", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: def.Ref(), Scope: engine.Scope{"tenant": "t"}, Changes: json.RawMessage(`{"target":"scalar"}`)},
	}})
	if !engine.HasCode(err, engine.CodeOverlayTypeMismatch) {
		t.Fatalf("expected %s for non-scalar base target, got %v", engine.CodeOverlayTypeMismatch, err)
	}
}
