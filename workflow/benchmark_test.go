package workflow_test

import (
	"context"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/workflow"
)

func BenchmarkWorkflowCompile(b *testing.B) {
	reg := engine.NewKindRegistry()
	if err := workflow.RegisterAllDefaultKinds(reg); err != nil {
		b.Fatal(err)
	}
	wfRef, defs := fullPacklessDefs(&testing.T{})
	graph := resolveWorkflowGraph(&testing.T{}, reg, defs, wfRef, nil, nil)
	eng := workflow.NewEngine()
	_ = eng.RegisterAction("dispatch", func(_ context.Context, in map[string]any, _ any) (any, error) {
		return in, nil
	})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := eng.Compile(graph); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWorkflowRun(b *testing.B) {
	reg := engine.NewKindRegistry()
	if err := workflow.RegisterAllDefaultKinds(reg); err != nil {
		b.Fatal(err)
	}
	wfRef, defs := fullPacklessDefs(&testing.T{})
	graph := resolveWorkflowGraph(&testing.T{}, reg, defs, wfRef, nil, nil)
	eng := workflow.NewEngine()
	_ = eng.RegisterAction("dispatch", func(_ context.Context, in map[string]any, _ any) (any, error) {
		return map[string]any{"sent": true, "channel": in["channel"]}, nil
	})
	cw, err := eng.Compile(graph)
	if err != nil {
		b.Fatal(err)
	}
	input := map[string]any{
		"id":        "bench-1",
		"amount":    150,
		"riskScore": 15,
		"region":    "US",
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := cw.RunMap(context.Background(), input); err != nil {
			b.Fatal(err)
		}
	}
}
