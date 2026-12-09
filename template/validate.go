package template

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"github.com/dhawalhost/orphyl/engine"
)

// DecodeTemplateSpec strictly decodes raw JSON into a TemplateSpec using json.Number preservation
// and rejecting unknown fields or trailing tokens.
func DecodeTemplateSpec(artifact string, raw json.RawMessage) (TemplateSpec, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return TemplateSpec{}, newError(CodeTemplateInvalid, artifact, "/spec", "template spec cannot be empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()

	var spec TemplateSpec
	if err := dec.Decode(&spec); err != nil {
		return TemplateSpec{}, wrapError(CodeTemplateInvalid, artifact, "/spec", "invalid template spec", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return TemplateSpec{}, newError(CodeTemplateInvalid, artifact, "/spec", "unexpected trailing JSON content in template spec")
	}
	return spec, nil
}

type parsedSpec struct {
	spec      TemplateSpec
	hasBody   bool
	bodyNodes []tNode
	parts     []compiledPart
}

// ValidateSpec checks structural validity of spec without requiring a resolved graph.
func ValidateSpec(artifact string, spec TemplateSpec) error {
	return defaultRenderer.ValidateSpec(artifact, spec)
}

// ValidateSpec checks structural validity of spec using r.
func (r *Renderer) ValidateSpec(artifact string, spec TemplateSpec) error {
	_, _, err := r.validateSpecCollectParamPtrs(artifact, spec)
	return err
}

// Validate statically checks the root Definition of graph (and any referenced parameters,
// slots, and param pointers) without requiring runtime input.
func Validate(graph engine.ResolvedGraph) error {
	return defaultRenderer.Validate(graph)
}

// ValidateNode statically checks nodeRef inside graph as a valid template spec,
// including resolving every referenced param pointer.
func ValidateNode(graph engine.ResolvedGraph, nodeRef engine.Reference) error {
	return defaultRenderer.ValidateNode(graph, nodeRef)
}

// Validate statically checks the root Definition of graph using r.
func (r *Renderer) Validate(graph engine.ResolvedGraph) error {
	return r.ValidateNode(graph, graph.Root)
}

// ValidateNode statically checks nodeRef inside graph using r.
func (r *Renderer) ValidateNode(graph engine.ResolvedGraph, nodeRef engine.Reference) error {
	_, _, _, _, err := r.loadAndValidateTemplate(graph, nodeRef)
	return err
}

func (r *Renderer) validateSpecCollectParamPtrs(artifact string, spec TemplateSpec) (parsedSpec, []string, error) {
	if r == nil {
		return parsedSpec{}, nil, newError(CodeTemplateInvalid, artifact, "", "renderer cannot be nil")
	}
	switch spec.Format {
	case "", FormatPlain, FormatHTML, FormatMarkdown, FormatJSON, FormatURL:
	default:
		return parsedSpec{}, nil, newError(CodeTemplateInvalid, artifact, "/spec/format", fmt.Sprintf("unsupported template format %q", spec.Format))
	}

	if spec.Parameters != nil {
		if err := spec.Parameters.Validate(artifact, "/spec/parameters"); err != nil {
			return parsedSpec{}, nil, err
		}
	}

	if spec.Parts != nil && len(spec.Parts) == 0 {
		return parsedSpec{}, nil, newError(CodeTemplateInvalid, artifact, "/spec/parts", "template parts cannot be empty when specified")
	}
	if spec.Body == "" && len(spec.Parts) == 0 {
		return parsedSpec{}, nil, newError(CodeTemplateInvalid, artifact, "/spec", "template must specify non-empty body or parts")
	}

	lim := r.currentLimits()
	parsed := parsedSpec{spec: spec}
	hasParam := spec.Parameters != nil
	var reqParams []string

	if spec.Body != "" {
		nodes, err := parseTemplateString(artifact, "/spec/body", spec.Body, lim)
		if err != nil {
			return parsedSpec{}, nil, err
		}
		if err := collectTemplateRefs(nodes, artifact, "/spec/body", hasParam, nil, spec.Slots, &reqParams); err != nil {
			return parsedSpec{}, nil, err
		}
		parsed.hasBody = true
		parsed.bodyNodes = nodes
	}

	if len(spec.Parts) > 0 {
		partNames := make([]string, 0, len(spec.Parts))
		for k := range spec.Parts {
			partNames = append(partNames, k)
		}
		sort.Strings(partNames)
		parsed.parts = make([]compiledPart, 0, len(partNames))
		for _, k := range partNames {
			path := engine.JoinPointer("/spec/parts", k)
			nodes, err := parseTemplateString(artifact, path, spec.Parts[k], lim)
			if err != nil {
				return parsedSpec{}, nil, err
			}
			if err := collectTemplateRefs(nodes, artifact, path, hasParam, nil, spec.Slots, &reqParams); err != nil {
				return parsedSpec{}, nil, err
			}
			parsed.parts = append(parsed.parts, compiledPart{
				name:  k,
				path:  path,
				nodes: nodes,
			})
		}
	}

	return parsed, reqParams, nil
}

func validateNonRootPointer(artifact, errPath, ptr string) error {
	if ptr == "" {
		return newError(CodeTemplateInvalid, artifact, errPath, "JSON pointer must be non-empty and start with '/'")
	}
	if err := engine.ValidatePointer(ptr); err != nil {
		return wrapError(CodeTemplateInvalid, artifact, errPath, "invalid RFC 6901 JSON Pointer", err)
	}
	return nil
}

func (r *Renderer) loadAndValidateTemplate(graph engine.ResolvedGraph, nodeRef engine.Reference) (parsedSpec, map[string]engine.Provenance, any, map[string]engine.Provenance, error) {
	artifact := nodeRef.String()
	node, ok := graph.Definitions[artifact]
	if !ok {
		return parsedSpec{}, nil, nil, nil, newError(engine.CodeDefNotFound, artifact, "", fmt.Sprintf("template definition %s not found in resolved graph", artifact))
	}
	spec, err := DecodeTemplateSpec(artifact, node.Definition.Spec)
	if err != nil {
		return parsedSpec{}, nil, nil, nil, err
	}
	parsed, reqParams, err := r.validateSpecCollectParamPtrs(artifact, spec)
	if err != nil {
		return parsedSpec{}, nil, nil, nil, err
	}

	if spec.Parameters == nil {
		return parsed, node.Provenance, nil, nil, nil
	}

	paramKey := spec.Parameters.String()
	paramNode, ok := graph.Definitions[paramKey]
	if !ok {
		return parsedSpec{}, nil, nil, nil, newError(CodeTemplateParamNotFound, artifact, "/spec/parameters", fmt.Sprintf("referenced parameter definition %s not found in resolved graph", paramKey))
	}
	paramDoc, err := engine.DecodeJSON(paramNode.Definition.Spec)
	if err != nil {
		return parsedSpec{}, nil, nil, nil, wrapError(CodeTemplateInvalid, paramKey, "/spec", "failed to decode referenced parameter spec", err)
	}

	seenPtr := make(map[string]bool, len(reqParams))
	for _, ptr := range reqParams {
		if seenPtr[ptr] {
			continue
		}
		seenPtr[ptr] = true
		if _, found, err := engine.GetAtPointer(paramDoc, ptr); err != nil {
			return parsedSpec{}, nil, nil, nil, wrapError(CodeTemplateInvalid, paramKey, "/spec"+ptr, "invalid parameter pointer", err)
		} else if !found {
			return parsedSpec{}, nil, nil, nil, newError(CodeTemplateParamNotFound, paramKey, "/spec"+ptr, fmt.Sprintf("parameter path %q not found in %s", ptr, paramKey))
		}
	}

	return parsed, node.Provenance, paramDoc, paramNode.Provenance, nil
}
