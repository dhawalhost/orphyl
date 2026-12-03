package engine_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

var (
	benchResolvedSink engine.ResolvedGraph
	benchDiffSink     engine.GraphDiff
	benchSnapSink     engine.Snapshot
)

func benchmarkKinds() (engine.Kind, engine.Kind) {
	poolKind := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "resource_pool", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["items"],
				"properties": {
					"items": {
						"type": "array",
						"minItems": 1,
						"items": {
							"type": "object",
							"required": ["id"],
							"properties": {
								"id": {"type": "string"}
							},
							"additionalProperties": false
						}
					}
				},
				"additionalProperties": false
			}`),
			References: []engine.ReferenceRule{},
			Overrides:  []engine.OverrideRule{},
		},
	}

	minOne := 1.0
	maxTen := 10.0
	nodeKind := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "service_node", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["pool", "deps", "routes", "weights", "max_retries"],
				"properties": {
					"pool": {
						"type": "object",
						"required": ["kind", "id", "version"],
						"properties": {
							"kind": {"const": "resource_pool"},
							"id": {"type": "string"},
							"version": {"type": "string"}
						},
						"additionalProperties": false
					},
					"deps": {
						"type": "array",
						"items": {
							"type": "object",
							"required": ["kind", "id", "version"],
							"properties": {
								"kind": {"const": "service_node"},
								"id": {"type": "string"},
								"version": {"type": "string"}
							},
							"additionalProperties": false
						}
					},
					"routes": {
						"type": "array",
						"minItems": 1,
						"items": {
							"type": "object",
							"required": ["name", "target"],
							"properties": {
								"name": {"type": "string"},
								"target": {"type": "string"}
							},
							"additionalProperties": false
						}
					},
					"weights": {
						"type": "object",
						"additionalProperties": {"type": "number", "minimum": 0, "maximum": 100}
					},
					"max_retries": {
						"type": "integer",
						"minimum": 1
					}
				},
				"additionalProperties": false
			}`),
			References: []engine.ReferenceRule{
				{Path: "/pool", TargetKind: "resource_pool", Required: true},
				{Path: "/deps/*", TargetKind: "service_node", Required: false},
			},
			Overrides: []engine.OverrideRule{
				{Path: "/max_retries", Operation: engine.OpReplaceScalar, Min: &minOne, Max: &maxTen},
				{Path: "/weights", Operation: engine.OpMapEntryReplace},
			},
			Constraints: []engine.ConstraintRule{
				{Type: engine.ConstraintUniqueBy, Path: "/routes/*/name"},
				{Type: engine.ConstraintRefMemberOf, Path: "/routes/*/target", RefPath: "/pool", TargetPath: "/items/*/id"},
				{Type: engine.ConstraintSumEquals, Path: "/weights/*", Target: json.Number("100")},
			},
		},
	}

	return poolKind, nodeKind
}

func buildBenchmarkDAG(tb testing.TB, nodeCount int) (*engine.KindRegistry, *engine.DefinitionStore, engine.Reference, []engine.Overlay) {
	tb.Helper()
	if nodeCount < 3 {
		tb.Fatalf("nodeCount must be >= 3, got %d", nodeCount)
	}

	reg := engine.NewKindRegistry()
	poolKind, nodeKind := benchmarkKinds()
	if err := reg.Register(poolKind); err != nil {
		tb.Fatal(err)
	}
	if err := reg.Register(nodeKind); err != nil {
		tb.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "resource_pool",
		Metadata:   engine.Metadata{ID: "pool_0", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"items": [{"id": "p0"}, {"id": "p1"}]}`),
	}); err != nil {
		tb.Fatal(err)
	}

	type benchSpec struct {
		Pool       engine.Reference   `json:"pool"`
		Deps       []engine.Reference `json:"deps"`
		Routes     []map[string]any   `json:"routes"`
		Weights    map[string]int     `json:"weights"`
		MaxRetries int                `json:"max_retries"`
	}

	for i := 0; i < nodeCount; i++ {
		deps := make([]engine.Reference, 0, 2)
		if left := 2*i + 1; left < nodeCount {
			deps = append(deps, engine.Reference{Kind: "service_node", ID: fmt.Sprintf("node_%d", left), Version: "1.0.0"})
		}
		if right := 2*i + 2; right < nodeCount {
			deps = append(deps, engine.Reference{Kind: "service_node", ID: fmt.Sprintf("node_%d", right), Version: "1.0.0"})
		}

		raw, err := json.Marshal(benchSpec{
			Pool: engine.Reference{Kind: "resource_pool", ID: "pool_0", Version: "1.0.0"},
			Deps: deps,
			Routes: []map[string]any{
				{"name": "primary", "target": "p0"},
				{"name": "secondary", "target": "p1"},
			},
			Weights:    map[string]int{"p0": 80, "p1": 20},
			MaxRetries: 3,
		})
		if err != nil {
			tb.Fatal(err)
		}

		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "service_node",
			Metadata:   engine.Metadata{ID: fmt.Sprintf("node_%d", i), Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       raw,
		}); err != nil {
			tb.Fatal(err)
		}
	}

	targetIndices := []int{0, nodeCount / 2, nodeCount - 1}
	overlays := make([]engine.Overlay, 0, len(targetIndices))
	for i, idx := range targetIndices {
		overlays = append(overlays, engine.Overlay{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.OverlayType,
			Metadata:   engine.Metadata{ID: fmt.Sprintf("ov_%d", i), Version: "1.0.0"},
			Spec: engine.OverlaySpec{
				Target:  engine.Reference{Kind: "service_node", ID: fmt.Sprintf("node_%d", idx), Version: "1.0.0"},
				Scope:   engine.Scope{Tenant: "bench"},
				Changes: json.RawMessage(`{"max_retries": 5, "weights": {"p0": 50, "p1": 50}}`),
			},
		})
	}

	root := engine.Reference{Kind: "service_node", ID: "node_0", Version: "1.0.0"}
	return reg, store, root, overlays
}

func BenchmarkDefinitionStorePut(b *testing.B) {
	reg := engine.NewKindRegistry()
	poolKind, nodeKind := benchmarkKinds()
	if err := reg.Register(poolKind); err != nil {
		b.Fatal(err)
	}
	if err := reg.Register(nodeKind); err != nil {
		b.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	spec := json.RawMessage(`{
		"pool": {"kind": "resource_pool", "id": "pool_0", "version": "1.0.0"},
		"deps": [],
		"routes": [{"name": "primary", "target": "p0"}, {"name": "secondary", "target": "p1"}],
		"weights": {"p0": 80, "p1": 20},
		"max_retries": 3
	}`)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "service_node",
			Metadata:   engine.Metadata{ID: "node_bench", Version: fmt.Sprintf("1.0.%d", i), KindVersion: "1.0.0"},
			Spec:       spec,
		})
		if err != nil {
			b.Fatal(err)
		}
		benchSnapSink = snap
	}
}

func BenchmarkResolveSmallGraph_Base(b *testing.B) {
	reg, store, root, _ := buildBenchmarkDAG(b, 5)
	resolver := engine.NewResolver(reg, store)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := resolver.Resolve(root, engine.Scope{}, nil)
		if err != nil {
			b.Fatal(err)
		}
		benchResolvedSink = res
	}
}

func BenchmarkResolveSmallGraph_Overlaid(b *testing.B) {
	reg, store, root, overlays := buildBenchmarkDAG(b, 5)
	resolver := engine.NewResolver(reg, store)
	ovs := overlays[:2]
	scope := engine.Scope{Tenant: "bench"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := resolver.Resolve(root, scope, ovs)
		if err != nil {
			b.Fatal(err)
		}
		benchResolvedSink = res
	}
}

func BenchmarkResolveDAG50_Base(b *testing.B) {
	reg, store, root, _ := buildBenchmarkDAG(b, 50)
	resolver := engine.NewResolver(reg, store)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := resolver.Resolve(root, engine.Scope{}, nil)
		if err != nil {
			b.Fatal(err)
		}
		benchResolvedSink = res
	}
}

func BenchmarkResolveDAG50_MultiOverlay(b *testing.B) {
	reg, store, root, overlays := buildBenchmarkDAG(b, 50)
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{Tenant: "bench"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := resolver.Resolve(root, scope, overlays)
		if err != nil {
			b.Fatal(err)
		}
		benchResolvedSink = res
	}
}

func BenchmarkResolveDAG200_MultiOverlay(b *testing.B) {
	reg, store, root, overlays := buildBenchmarkDAG(b, 200)
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{Tenant: "bench"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := resolver.Resolve(root, scope, overlays)
		if err != nil {
			b.Fatal(err)
		}
		benchResolvedSink = res
	}
}

func BenchmarkResolveDAG50_Parallel(b *testing.B) {
	reg, store, root, overlays := buildBenchmarkDAG(b, 50)
	resolver := engine.NewResolver(reg, store)
	scope := engine.Scope{Tenant: "bench"}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var localSink engine.ResolvedGraph
		for pb.Next() {
			res, err := resolver.Resolve(root, scope, overlays)
			if err != nil {
				b.Fatal(err)
			}
			localSink = res
		}
		_ = localSink
	})
}

func BenchmarkDiffGraphs50(b *testing.B) {
	reg, store, root, overlays := buildBenchmarkDAG(b, 50)
	resolver := engine.NewResolver(reg, store)
	baseGraph, err := resolver.Resolve(root, engine.Scope{}, nil)
	if err != nil {
		b.Fatal(err)
	}
	overlaidGraph, err := resolver.Resolve(root, engine.Scope{Tenant: "bench"}, overlays)
	if err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		diff, err := engine.DiffGraphs(baseGraph, overlaidGraph)
		if err != nil {
			b.Fatal(err)
		}
		benchDiffSink = diff
	}
}
