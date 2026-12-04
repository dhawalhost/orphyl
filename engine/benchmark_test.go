package engine_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func buildFootprintFixture(b *testing.B, count int) (*engine.KindRegistry, *engine.Kind, *engine.CompiledSchema, engine.Definition, engine.Overlay) {
	b.Helper()

	reg := engine.NewKindRegistry()
	k := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "footprint", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["records"],
				"properties": {
					"records": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["id", "slug", "payload"],
							"additionalProperties": false,
							"properties": {
								"id": {"type": "string"},
								"slug": {"type": "string"},
								"payload": {"type": "string"}
							}
						}
					}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/records", Operation: engine.OpArrayEntryUpsert, KeyField: "id", AllowRemove: true},
			},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintUniqueBy, Path: "/records/*/id"},
				{Type: engine.ConstraintUniqueBy, Path: "/records/*/slug"},
				{Type: engine.ConstraintJSONString, Path: "/records/*/payload"},
			},
		},
	}
	if err := reg.Register(k); err != nil {
		b.Fatal(err)
	}
	kind, compiled, err := reg.Get("footprint", "1.0.0")
	if err != nil {
		b.Fatal(err)
	}

	records := make([]map[string]any, count)
	for i := 0; i < count; i++ {
		records[i] = map[string]any{
			"id":      fmt.Sprintf("rec-%05d", i),
			"slug":    fmt.Sprintf("slug_%05d", i),
			"payload": fmt.Sprintf(`{"idx":%d,"active":true}`, i),
		}
	}
	specBytes, err := json.Marshal(map[string]any{"records": records})
	if err != nil {
		b.Fatal(err)
	}

	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "footprint",
		Metadata:   engine.Metadata{ID: "fp", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       specBytes,
	}

	patchCount := 10
	if count < patchCount {
		patchCount = count
	}
	patches := make([]map[string]any, patchCount)
	for i := 0; i < patchCount; i++ {
		patches[i] = map[string]any{
			"id":      fmt.Sprintf("rec-%05d", i),
			"slug":    fmt.Sprintf("slug_%05d", i),
			"payload": fmt.Sprintf(`{"idx":%d,"active":false}`, i),
		}
	}
	changesBytes, err := json.Marshal(map[string]any{"records": patches})
	if err != nil {
		b.Fatal(err)
	}
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "ov-fp", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  def.Ref(),
			Scope:   engine.Scope{"env": "prod"},
			Changes: changesBytes,
		},
	}

	return reg, &kind, compiled, def, ov
}

var footprintSizes = []int{300, 1000, 5000}

func BenchmarkFootprintPutUniqueByAndJSONString(b *testing.B) {
	for _, n := range footprintSizes {
		b.Run(fmt.Sprintf("records=%d", n), func(b *testing.B) {
			reg, _, _, def, _ := buildFootprintFixture(b, n)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := engine.ValidateDefinition(reg, def); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkFootprintKeyedArrayOverlay(b *testing.B) {
	for _, n := range footprintSizes {
		b.Run(fmt.Sprintf("records=%d", n), func(b *testing.B) {
			reg, kind, compiled, def, ov := buildFootprintFixture(b, n)
			snap, err := engine.ValidateDefinition(reg, def)
			if err != nil {
				b.Fatal(err)
			}
			scope := engine.Scope{"env": "prod"}
			overlays := []engine.Overlay{ov}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := engine.ApplyOverlays(*kind, compiled, snap, scope, overlays); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkFootprintResolve(b *testing.B) {
	for _, n := range footprintSizes {
		b.Run(fmt.Sprintf("records=%d", n), func(b *testing.B) {
			reg, _, _, def, ov := buildFootprintFixture(b, n)
			store := engine.NewDefinitionStore(reg)
			if _, err := store.Put(def); err != nil {
				b.Fatal(err)
			}
			res := engine.NewResolver(reg, store)
			ref := def.Ref()
			scope := engine.Scope{"env": "prod"}
			overlays := []engine.Overlay{ov}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := res.Resolve(ref, scope, overlays); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
