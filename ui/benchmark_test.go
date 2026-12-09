package ui_test

import "testing"
import "github.com/dhawalhost/orphyl/ui"

func BenchmarkUICompile(b *testing.B) {
	graph := samplePacklessUIGraph(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ui.Compile(graph); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkUIEvaluate(b *testing.B) {
	graph := samplePacklessUIGraph(b)
	compiled, err := ui.Compile(graph)
	if err != nil {
		b.Fatal(err)
	}
	input := map[string]any{
		"email":         "alice@example.com",
		"age":           25,
		"role":          "editor",
		"tags":          []any{"alpha"},
		"enableBilling": true,
		"limit":         3000,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := compiled.EvaluateMap(input); err != nil {
			b.Fatal(err)
		}
	}
}
