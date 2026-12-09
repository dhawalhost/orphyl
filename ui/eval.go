package ui

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
)

// Evaluate compiles and evaluates the root ui_spec Definition of graph against raw input JSON bytes.
func Evaluate(graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return defaultEngine.Evaluate(graph, input)
}

// EvaluateNode compiles and evaluates nodeRef inside graph against raw input JSON bytes.
func EvaluateNode(graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	return defaultEngine.EvaluateNode(graph, nodeRef, input)
}

// Evaluate compiles and evaluates the root ui_spec Definition of graph using e.
func (e *Engine) Evaluate(graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return e.EvaluateNode(graph, graph.Root, input)
}

// EvaluateNode compiles and evaluates nodeRef inside graph using e.
func (e *Engine) EvaluateNode(graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	cu, err := e.CompileNode(graph, nodeRef)
	if err != nil {
		return Result{}, err
	}
	return cu.Evaluate(input)
}
