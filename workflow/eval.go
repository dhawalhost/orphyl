package workflow

import (
	"context"
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
)

// Run compiles and executes the root workflow_spec Definition of graph against raw input JSON bytes.
func Run(ctx context.Context, graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return defaultEngine.Run(ctx, graph, input)
}

// RunWithOptions compiles and executes the root workflow_spec Definition of graph with opts.
func RunWithOptions(ctx context.Context, graph engine.ResolvedGraph, input json.RawMessage, opts RunOptions) (Result, error) {
	return defaultEngine.RunWithOptions(ctx, graph, input, opts)
}

// RunNode compiles and executes nodeRef inside graph against raw input JSON bytes.
func RunNode(ctx context.Context, graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	return defaultEngine.RunNode(ctx, graph, nodeRef, input)
}

// RunNodeWithOptions compiles and executes nodeRef inside graph with opts.
func RunNodeWithOptions(ctx context.Context, graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage, opts RunOptions) (Result, error) {
	return defaultEngine.RunNodeWithOptions(ctx, graph, nodeRef, input, opts)
}

// Run compiles and executes the root workflow_spec Definition of graph using e.
func (e *Engine) Run(ctx context.Context, graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return e.RunWithOptions(ctx, graph, input, RunOptions{})
}

// RunWithOptions compiles and executes the root workflow_spec Definition of graph using e and opts.
func (e *Engine) RunWithOptions(ctx context.Context, graph engine.ResolvedGraph, input json.RawMessage, opts RunOptions) (Result, error) {
	return e.RunNodeWithOptions(ctx, graph, graph.Root, input, opts)
}

// RunNode compiles and executes nodeRef inside graph using e.
func (e *Engine) RunNode(ctx context.Context, graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	return e.RunNodeWithOptions(ctx, graph, nodeRef, input, RunOptions{})
}

// RunNodeWithOptions compiles and executes nodeRef inside graph using e and opts.
func (e *Engine) RunNodeWithOptions(ctx context.Context, graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage, opts RunOptions) (Result, error) {
	cw, err := e.CompileNode(graph, nodeRef)
	if err != nil {
		return Result{}, err
	}
	return cw.RunWithOptions(ctx, input, opts)
}
