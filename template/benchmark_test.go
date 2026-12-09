package template_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/template"
)

func buildTemplateBenchmarkFixture(b *testing.B) (engine.ResolvedGraph, *template.CompiledTemplate, json.RawMessage, map[string]any) {
	b.Helper()

	reg := engine.NewKindRegistry()
	if err := template.RegisterDefaultKinds(reg); err != nil {
		b.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	varDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       template.DefaultParameterKindID,
		Metadata:   engine.Metadata{ID: "bench_vars", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"brandName":"Orphyl","currency":"USD","taxMultiplier":1.08,"labels":{"support":"help@orphyl.dev"}}`),
	}
	tmplDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       template.DefaultKindID,
		Metadata:   engine.Metadata{ID: "bench_tmpl", Version: "1.0.0", KindVersion: template.DefaultKindVersion},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "template_vars", "id": "bench_vars", "version": "1.0.0"},
			"format": "html",
			"slots": {"greeting": "Hello"},
			"parts": {
				"subject": "[{{ param('/brandName') }}] Order {{ input('/orderId') }}",
				"body": "<p>{{@slot greeting}} {{ input('/customerName') }},</p>{{#if has_param('/labels/promo')}}<p>{{ param('/labels/promo') }}</p>{{/if}}<ul>{{#each input('/items')}}<li>{{ upper(item('/sku')) }}: {{ round(item('/unitPrice') * item('/qty') * param('/taxMultiplier'), 2) }} {{ param('/currency') }}</li>{{/each}}</ul>"
			}
		}`),
	}
	if _, err := store.Put(varDef); err != nil {
		b.Fatal(err)
	}
	if _, err := store.Put(tmplDef); err != nil {
		b.Fatal(err)
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(tmplDef.Ref(), engine.Scope{}, nil)
	if err != nil {
		b.Fatal(err)
	}
	ct, err := template.Compile(resolved)
	if err != nil {
		b.Fatal(err)
	}

	rawInput := json.RawMessage(`{
		"orderId": "ord-42",
		"customerName": "Alice <Test>",
		"items": [
			{"sku": "gpu-1", "qty": 2, "unitPrice": 100},
			{"sku": "cable", "qty": 3, "unitPrice": 15.5}
		]
	}`)
	mapInput, err := engine.DecodeJSONObject(rawInput)
	if err != nil {
		b.Fatal(err)
	}
	return resolved, ct, rawInput, mapInput
}

func BenchmarkTemplateRender(b *testing.B) {
	resolved, _, rawInput, _ := buildTemplateBenchmarkFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := template.Render(resolved, rawInput); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTemplateCompiledRender(b *testing.B) {
	_, ct, rawInput, _ := buildTemplateBenchmarkFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ct.Render(rawInput); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTemplateCompiledRenderMap(b *testing.B) {
	_, ct, _, mapInput := buildTemplateBenchmarkFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ct.RenderMap(mapInput); err != nil {
			b.Fatal(err)
		}
	}
}
