package transform

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
)

// Execute compiles and runs the root transform_pipeline Definition of graph against raw input JSON bytes.
func Execute(graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return defaultRunner.Execute(graph, input)
}

// ExecuteNode compiles and runs nodeRef inside graph against raw input JSON bytes.
func ExecuteNode(graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	return defaultRunner.ExecuteNode(graph, nodeRef, input)
}

// Execute compiles and runs the root transform_pipeline Definition of graph using r's
// registered expression functions.
func (r *Runner) Execute(graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return r.ExecuteNode(graph, graph.Root, input)
}

// ExecuteNode compiles and runs nodeRef inside graph using r's registered expression functions.
func (r *Runner) ExecuteNode(graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	cp, err := r.CompileNode(graph, nodeRef)
	if err != nil {
		return Result{}, err
	}
	return cp.Execute(input)
}
