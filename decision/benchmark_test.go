package decision_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
)

func buildDecisionBenchmarkFixture(b *testing.B) (engine.ResolvedGraph, *decision.CompiledTable, json.RawMessage, map[string]any) {
	b.Helper()

	reg := engine.NewKindRegistry()
	if err := decision.RegisterDefaultKinds(reg); err != nil {
		b.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	paramDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       decision.DefaultParameterKindID,
		Metadata:   engine.Metadata{ID: "bench_params", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"max_auto_approve_amount": 5000, "max_risk_score": 60, "allowed_regions": ["us", "eu", "apac"]}`),
	}
	tableDef := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       decision.DefaultKindID,
		Metadata:   engine.Metadata{ID: "bench_table", Version: "1.0.0", KindVersion: decision.DefaultKindVersion},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "threshold_profile", "id": "bench_params", "version": "1.0.0"},
			"hitPolicy": "first",
			"rules": [
				{
					"id": "block_region",
					"when": {"field": "/region", "op": "not_in", "param": "/allowed_regions"},
					"output": {"action": "reject"}
				},
				{
					"id": "special_email_match",
					"when": {
						"all": [
							{"field": "/email", "op": "matches", "value": "^[^@]+@(acme|studio)\\.com$"},
							{"expr": "lower(trim(input(\"/status\"))) == \"active\" && input(\"/amount\") <= param(\"/max_auto_approve_amount\")"}
						]
					},
					"output": {
						"action": "approve",
						"capRemaining": {"$expr": "param(\"/max_auto_approve_amount\") - input(\"/amount\")"}
					}
				}
			],
			"defaultOutput": {"action": "review"}
		}`),
	}
	if _, err := store.Put(paramDef); err != nil {
		b.Fatal(err)
	}
	if _, err := store.Put(tableDef); err != nil {
		b.Fatal(err)
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(tableDef.Ref(), engine.Scope{}, nil)
	if err != nil {
		b.Fatal(err)
	}
	ct, err := decision.Compile(resolved)
	if err != nil {
		b.Fatal(err)
	}
	rawInput := json.RawMessage(`{"region":"us","email":"alice@acme.com","status":"ACTIVE","amount":2500}`)
	mapInput := map[string]any{
		"region": "us",
		"email":  "alice@acme.com",
		"status": "ACTIVE",
		"amount": 2500,
	}
	return resolved, ct, rawInput, mapInput
}

func BenchmarkDecisionEvaluate(b *testing.B) {
	resolved, _, rawInput, _ := buildDecisionBenchmarkFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := decision.Evaluate(resolved, rawInput); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecisionCompiledEvaluate(b *testing.B) {
	_, ct, rawInput, _ := buildDecisionBenchmarkFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ct.Evaluate(rawInput); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecisionCompiledEvaluateMap(b *testing.B) {
	_, ct, _, mapInput := buildDecisionBenchmarkFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ct.EvaluateMap(mapInput); err != nil {
			b.Fatal(err)
		}
	}
}
