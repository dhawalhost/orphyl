package template

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
)

// Render compiles and renders the root template_spec Definition of graph against raw input JSON bytes.
func Render(graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return defaultRenderer.Render(graph, input)
}

// RenderNode compiles and renders nodeRef inside graph against raw input JSON bytes.
func RenderNode(graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	return defaultRenderer.RenderNode(graph, nodeRef, input)
}

// Render compiles and renders the root template_spec Definition of graph using r's
// registered expression functions.
func (r *Renderer) Render(graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return r.RenderNode(graph, graph.Root, input)
}

// RenderNode compiles and renders nodeRef inside graph using r's registered expression functions.
func (r *Renderer) RenderNode(graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	ct, err := r.CompileNode(graph, nodeRef)
	if err != nil {
		return Result{}, err
	}
	return ct.Render(input)
}
