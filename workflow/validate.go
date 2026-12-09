package workflow

import (
	"github.com/dhawalhost/orphyl/engine"
)

// Validate compiles and validates the root workflow_spec Definition of graph.
func Validate(graph engine.ResolvedGraph) error {
	return defaultEngine.Validate(graph)
}

// ValidateNode compiles and validates nodeRef inside graph as a workflow_spec.
func ValidateNode(graph engine.ResolvedGraph, nodeRef engine.Reference) error {
	return defaultEngine.ValidateNode(graph, nodeRef)
}

// Validate compiles and validates the root workflow_spec Definition of graph using e.
func (e *Engine) Validate(graph engine.ResolvedGraph) error {
	return e.ValidateNode(graph, graph.Root)
}

// ValidateNode compiles and validates nodeRef inside graph as a workflow_spec using e.
func (e *Engine) ValidateNode(graph engine.ResolvedGraph, nodeRef engine.Reference) error {
	_, err := e.CompileNode(graph, nodeRef)
	return err
}
