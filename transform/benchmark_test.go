package transform_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/transform"
)

func buildTransformBenchmarkFixture(b *testing.B) (engine.ResolvedGraph, *transform.CompiledPipeline, json.RawMessage, map[string]any) {
	b.Helper()

	reg := engine.NewKindRegistry()
	if err := transform.RegisterDefaultKinds(reg); err != nil {
		b.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	paramDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       transform.DefaultParameterKindID,
		Metadata:   engine.Metadata{ID: "bench_cfg", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"currency":"USD","taxMultiplier":1.08,"includeMetadata":true,"defaultTag":"std"}`),
	}
	pipeDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       transform.DefaultKindID,
		Metadata:   engine.Metadata{ID: "bench_pipe", Version: "1.0.0", KindVersion: transform.DefaultKindVersion},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "mapping_config", "id": "bench_cfg", "version": "1.0.0"},
			"mode": "build",
			"steps": [
				{"id": "order_id", "op": "copy", "from": "/order/id", "target": "/orderId", "default": "unknown"},
				{
					"id": "customer",
					"op": "project",
					"target": "/customer",
					"template": {
						"email": {"$expr": "lower(trim(input('/customer/email')))"},
						"currency": {"$param": "/currency"}
					}
				},
				{
					"id": "items",
					"op": "map-array",
					"from": "/items",
					"target": "/lineItems",
					"filter": "item('/qty') > 0",
					"itemTemplate": {
						"sku": {"$expr": "upper(item('/sku'))"},
						"total": {"$expr": "round(item('/unitPrice') * item('/qty') * param('/taxMultiplier'), 2)"}
					}
				},
				{
					"id": "audit",
					"op": "set",
					"when": "param('/includeMetadata') == true",
					"target": "/meta/auditKey",
					"expr": "concat(out('/orderId'), ':', param('/defaultTag'))"
				}
			]
		}`),
	}
	if _, err := store.Put(paramDef); err != nil {
		b.Fatal(err)
	}
	if _, err := store.Put(pipeDef); err != nil {
		b.Fatal(err)
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(pipeDef.Ref(), engine.Scope{}, nil)
	if err != nil {
		b.Fatal(err)
	}
	cp, err := transform.Compile(resolved)
	if err != nil {
		b.Fatal(err)
	}

	rawInput := json.RawMessage(`{
		"order": {"id": "ord-42"},
		"customer": {"email": " ALICE@Acme.COM "},
		"items": [
			{"sku": "gpu-1", "qty": 2, "unitPrice": 100},
			{"sku": "cable", "qty": 3, "unitPrice": 15.5},
			{"sku": "zero", "qty": 0, "unitPrice": 10}
		]
	}`)
	mapInput, err := engine.DecodeJSONObject(rawInput)
	if err != nil {
		b.Fatal(err)
	}
	return resolved, cp, rawInput, mapInput
}

func BenchmarkTransformExecute(b *testing.B) {
	resolved, _, rawInput, _ := buildTransformBenchmarkFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := transform.Execute(resolved, rawInput); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTransformCompiledExecute(b *testing.B) {
	_, cp, rawInput, _ := buildTransformBenchmarkFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := cp.Execute(rawInput); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTransformCompiledExecuteMap(b *testing.B) {
	_, cp, _, mapInput := buildTransformBenchmarkFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := cp.ExecuteMap(mapInput); err != nil {
			b.Fatal(err)
		}
	}
}
