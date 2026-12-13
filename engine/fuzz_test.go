package engine

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func FuzzPointerRoundTrip(f *testing.F) {
	seeds := []string{
		"",
		"/",
		"/a/b/c",
		"/a~0b/c~1d",
		"/items/0/name",
		"/items/01/name",
		"/~2",
		"/trailing~",
		"no-leading-slash",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	sampleDoc := map[string]any{
		"a": map[string]any{
			"b": map[string]any{"c": "ok"},
		},
		"a~b": map[string]any{"c/d": float64(42)},
		"items": []any{
			map[string]any{"name": "first"},
		},
	}

	f.Fuzz(func(t *testing.T, ptr string) {
		if len(ptr) > 4096 {
			return
		}
		tokens, err := ParsePointer(ptr)
		_, _, _ = GetAtPointer(sampleDoc, ptr)
		if err != nil {
			return
		}
		formatted := FormatPointer(tokens...)
		if formatted != ptr {
			t.Fatalf("FormatPointer(ParsePointer(%q)) = %q", ptr, formatted)
		}
		reparsed, err := ParsePointer(formatted)
		if err != nil {
			t.Fatalf("re-parse %q failed: %v", formatted, err)
		}
		if !reflect.DeepEqual(tokens, reparsed) {
			t.Fatalf("token round-trip mismatch: %v vs %v", tokens, reparsed)
		}
	})
}

func FuzzParseReference(f *testing.F) {
	seeds := []string{
		"retry_policy/standard@1.0.0",
		"a/b@latest",
		"bad",
		"a/b@1 2",
		"Kind/x@1.0.0",
		"a/b/c@1.0.0",
		"/b@1.0.0",
		"a/@1.0.0",
		"a/b@",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 2048 {
			return
		}
		ref, err := ParseReference(raw)
		if err != nil {
			return
		}
		if err := ref.Validate("fuzz", "/ref"); err != nil {
			t.Fatalf("parsed ref %+v failed Validate: %v", ref, err)
		}
		roundTrip, err := ParseReference(ref.String())
		if err != nil {
			t.Fatalf("ParseReference(%q) failed: %v", ref.String(), err)
		}
		if roundTrip != ref {
			t.Fatalf("reference round-trip mismatch: %+v vs %+v", roundTrip, ref)
		}
	})
}

func FuzzOverlayApply(f *testing.F) {
	minVal := 1.0
	maxVal := 100.0
	kind := Kind{
		APIVersion: APIVersionV1,
		Kind:       KindType,
		Metadata:   Metadata{ID: "fuzz_cfg", Version: "1.0.0"},
		Spec: KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["count", "labels", "routes"],
				"additionalProperties": false,
				"properties": {
					"count": { "type": "number" },
					"note": { "type": "string" },
					"labels": {
						"type": "object",
						"additionalProperties": { "type": "string" }
					},
					"routes": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["id", "weight"],
							"additionalProperties": false,
							"properties": {
								"id": { "type": "string" },
								"weight": { "type": "integer" }
							}
						}
					}
				}
			}`),
			Overrides: []OverrideRule{
				{Path: "/count", Operation: OpReplaceScalar, Min: &minVal, Max: &maxVal},
				{Path: "/note", Operation: OpReplaceScalar, AllowRemove: true},
				{Path: "/labels", Operation: OpMapEntryAddOrReplace, AdditionalProperties: true, AllowRemove: true},
				{Path: "/routes", Operation: OpArrayEntryUpsert, KeyField: "id", AllowRemove: true},
			},
		},
	}

	reg := NewKindRegistry()
	if err := reg.Register(kind); err != nil {
		f.Fatalf("register fuzz kind: %v", err)
	}
	registeredKind, compiled, err := reg.Get("fuzz_cfg", "1.0.0")
	if err != nil {
		f.Fatalf("get fuzz kind: %v", err)
	}

	store := NewDefinitionStore(reg)
	baseDef := Definition{
		APIVersion: APIVersionV1,
		Kind:       "fuzz_cfg",
		Metadata:   Metadata{ID: "base", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"count":10,"note":"init","labels":{"env":"dev"},"routes":[{"id":"primary","weight":100}]}`),
	}
	snap, err := store.Put(baseDef)
	if err != nil {
		f.Fatalf("put base def: %v", err)
	}
	origSpec := CloneBytes(snap.Definition.Spec)

	seeds := [][]byte{
		[]byte(`{"count": 25}`),
		[]byte(`{"count": 999}`),
		[]byte(`{"note": {"$op": "remove"}}`),
		[]byte(`{"note": null}`),
		[]byte(`{"labels": {"region": "eu", "env": {"$op": "remove"}}}`),
		[]byte(`{"routes": [{"id": "canary", "weight": 20}]}`),
		[]byte(`{"routes": [{"id": "primary", "$op": "remove"}]}`),
		[]byte(`{"unknown": 1}`),
		[]byte(`{}`),
		[]byte(`not-json`),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	scope := Scope{"tenant": "acme", "environment": "prod"}

	f.Fuzz(func(t *testing.T, rawChanges []byte) {
		if len(rawChanges) > 8192 {
			return
		}
		ov := Overlay{
			APIVersion: APIVersionV1,
			Kind:       OverlayType,
			Metadata:   Metadata{ID: "fuzz-ov", Version: "1.0.0"},
			Spec: OverlaySpec{
				Target:  snap.Definition.Ref(),
				Scope:   scope,
				Changes: json.RawMessage(rawChanges),
			},
		}

		_ = ValidateOverlayEnvelope(ov)
		outSpec, _, err := ApplyOverlays(registeredKind, compiled, snap, scope, []Overlay{ov})
		if err != nil && len(outSpec) != 0 {
			t.Fatalf("non-empty outSpec on error (%v): %s", err, outSpec)
		}
		if !bytes.Equal(snap.Definition.Spec, origSpec) {
			t.Fatalf("ApplyOverlays mutated base snapshot spec!")
		}
	})
}
