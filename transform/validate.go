package transform

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

// DecodePipelineSpec strictly decodes raw JSON into a PipelineSpec using json.Number preservation
// and rejecting unknown fields or trailing tokens.
func DecodePipelineSpec(artifact string, raw json.RawMessage) (PipelineSpec, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return PipelineSpec{}, newError(CodeTransformInvalid, artifact, "/spec", "transform pipeline spec cannot be empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()

	var spec PipelineSpec
	if err := dec.Decode(&spec); err != nil {
		return PipelineSpec{}, wrapError(CodeTransformInvalid, artifact, "/spec", "invalid transform pipeline spec", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return PipelineSpec{}, newError(CodeTransformInvalid, artifact, "/spec", "unexpected trailing JSON content in transform pipeline spec")
	}
	return spec, nil
}

// ValidateSpec checks structural validity of spec without requiring a resolved graph.
func ValidateSpec(artifact string, spec PipelineSpec) error {
	return defaultRunner.ValidateSpec(artifact, spec)
}

// ValidateSpec checks structural validity of spec using r.
func (r *Runner) ValidateSpec(artifact string, spec PipelineSpec) error {
	_, _, err := r.validateSpecCollectParamPtrs(artifact, spec)
	return err
}

// Validate statically checks the root Definition of graph (and any referenced parameters
// and param pointers) without requiring runtime input.
func Validate(graph engine.ResolvedGraph) error {
	return defaultRunner.Validate(graph)
}

// ValidateNode statically checks nodeRef inside graph as a valid transform pipeline,
// including resolving every referenced param pointer.
func ValidateNode(graph engine.ResolvedGraph, nodeRef engine.Reference) error {
	return defaultRunner.ValidateNode(graph, nodeRef)
}

// Validate statically checks the root Definition of graph using r.
func (r *Runner) Validate(graph engine.ResolvedGraph) error {
	return r.ValidateNode(graph, graph.Root)
}

// ValidateNode statically checks nodeRef inside graph using r.
func (r *Runner) ValidateNode(graph engine.ResolvedGraph, nodeRef engine.Reference) error {
	_, _, _, _, err := r.loadAndValidatePipeline(graph, nodeRef)
	return err
}

func (r *Runner) validateSpecCollectParamPtrs(artifact string, spec PipelineSpec) ([]string, map[string]*expr.Program, error) {
	if r == nil {
		return nil, nil, newError(CodeTransformInvalid, artifact, "", "runner cannot be nil")
	}
	switch spec.Mode {
	case "", ModeBuild, ModePatch:
	default:
		return nil, nil, newError(CodeTransformInvalid, artifact, "/spec/mode", fmt.Sprintf("unsupported transform mode %q", spec.Mode))
	}

	if spec.Parameters != nil {
		if err := spec.Parameters.Validate(artifact, "/spec/parameters"); err != nil {
			return nil, nil, err
		}
	}
	lim := r.currentLimits()
	if len(spec.Steps) == 0 {
		return nil, nil, newError(CodeTransformInvalid, artifact, "/spec/steps", "transform pipeline steps cannot be empty")
	}
	if len(spec.Steps) > lim.MaxSteps {
		return nil, nil, newError(CodeTransformLimitExceeded, artifact, "/spec/steps", fmt.Sprintf("transform step count %d exceeds max %d", len(spec.Steps), lim.MaxSteps))
	}

	hasParam := spec.Parameters != nil
	seenIDs := make(map[string]bool, len(spec.Steps))
	exprCache := make(map[string]*expr.Program)
	var paramPtrs []string

	for i, s := range spec.Steps {
		prefix := fmt.Sprintf("/spec/steps/%d", i)
		if strings.TrimSpace(s.ID) == "" {
			return nil, nil, newError(CodeTransformInvalid, artifact, prefix+"/id", "step id is required")
		}
		if seenIDs[s.ID] {
			return nil, nil, newError(CodeTransformInvalid, artifact, prefix+"/id", fmt.Sprintf("duplicate step id %q", s.ID))
		}
		seenIDs[s.ID] = true

		if err := r.validateStep(artifact, prefix, s, hasParam, lim, exprCache, &paramPtrs); err != nil {
			return nil, nil, err
		}
	}
	return paramPtrs, exprCache, nil
}

func (r *Runner) validateStep(artifact, prefix string, s Step, hasParam bool, lim Limits, exprCache map[string]*expr.Program, paramPtrs *[]string) error {
	var guarded map[string]bool
	if s.When != "" {
		whenOpt, err := parseAndCollectExpr(artifact, prefix+"/when", s.When, hasParam, nil, lim, exprCache, paramPtrs)
		if err != nil {
			return err
		}
		if len(whenOpt) > 0 {
			guarded = make(map[string]bool, len(whenOpt))
			for _, ptr := range whenOpt {
				guarded[ptr] = true
			}
		}
	}

	hasValue := len(bytes.TrimSpace(s.Value)) > 0
	hasDefault := len(bytes.TrimSpace(s.Default)) > 0

	switch s.Op {
	case OpCopy:
		if err := validateNonRootPointer(artifact, prefix+"/from", s.From); err != nil {
			return err
		}
		if err := validateNonRootPointer(artifact, prefix+"/target", s.Target); err != nil {
			return err
		}
		if err := validateSourceField(artifact, prefix+"/source", s.Source); err != nil {
			return err
		}
		if s.Required && hasDefault {
			return newError(CodeTransformInvalid, artifact, prefix, "copy step cannot set both required and default")
		}
		if hasDefault {
			if _, err := engine.DecodeJSON(s.Default); err != nil {
				return wrapError(CodeTransformInvalid, artifact, prefix+"/default", "copy default must be valid JSON", err)
			}
		}
		if hasValue || s.Param != "" || s.Expr != "" || s.OmitIfNull || s.OmitIfMissing || s.Template != nil || s.Filter != "" || s.ItemExpr != "" || s.ItemTemplate != nil {
			return newError(CodeTransformInvalid, artifact, prefix, "copy step contains unsupported fields for op \"copy\"")
		}
		return nil

	case OpSet:
		if err := validateNonRootPointer(artifact, prefix+"/target", s.Target); err != nil {
			return err
		}
		if s.Source != "" || s.From != "" || hasDefault || s.Required || s.OmitIfMissing || s.Template != nil || s.Filter != "" || s.ItemExpr != "" || s.ItemTemplate != nil {
			return newError(CodeTransformInvalid, artifact, prefix, "set step contains unsupported fields for op \"set\"")
		}
		sources := 0
		if hasValue {
			sources++
		}
		if s.Param != "" {
			sources++
		}
		if s.Expr != "" {
			sources++
		}
		if sources != 1 {
			return newError(CodeTransformInvalid, artifact, prefix, "set step must specify exactly one of value, param, or expr")
		}
		if hasValue {
			if _, err := engine.DecodeJSON(s.Value); err != nil {
				return wrapError(CodeTransformInvalid, artifact, prefix+"/value", "set value must be valid JSON", err)
			}
		}
		if s.Param != "" {
			if !hasParam {
				return newError(CodeTransformInvalid, artifact, prefix+"/param", "param pointer requires spec.parameters reference")
			}
			if err := validateNonRootPointer(artifact, prefix+"/param", s.Param); err != nil {
				return err
			}
			*paramPtrs = append(*paramPtrs, s.Param)
		}
		if s.Expr != "" {
			if _, err := parseAndCollectExpr(artifact, prefix+"/expr", s.Expr, hasParam, guarded, lim, exprCache, paramPtrs); err != nil {
				return err
			}
		}
		return nil

	case OpRemove:
		if err := validateNonRootPointer(artifact, prefix+"/target", s.Target); err != nil {
			return err
		}
		if s.Source != "" || s.From != "" || hasValue || s.Param != "" || s.Expr != "" || hasDefault || s.Required || s.OmitIfNull || s.OmitIfMissing || s.Template != nil || s.Filter != "" || s.ItemExpr != "" || s.ItemTemplate != nil {
			return newError(CodeTransformInvalid, artifact, prefix, "remove step contains unsupported fields for op \"remove\"")
		}
		return nil

	case OpProject:
		if err := engine.ValidatePointer(s.Target); err != nil {
			return wrapError(CodeTransformInvalid, artifact, prefix+"/target", "invalid RFC 6901 JSON Pointer", err)
		}
		if s.Template == nil {
			return newError(CodeTransformInvalid, artifact, prefix+"/template", "project step requires template")
		}
		if s.Target == "" {
			if _, ok := s.Template.(map[string]any); !ok {
				return newError(CodeTransformTypeMismatch, artifact, prefix+"/template", "root project template (target \"\") must be a JSON object")
			}
		}
		if s.Source != "" || s.From != "" || hasValue || s.Param != "" || s.Expr != "" || hasDefault || s.Required || s.OmitIfNull || s.OmitIfMissing || s.Filter != "" || s.ItemExpr != "" || s.ItemTemplate != nil {
			return newError(CodeTransformInvalid, artifact, prefix, "project step contains unsupported fields for op \"project\"")
		}
		return validateTemplateNode(artifact, prefix+"/template", s.Template, hasParam, guarded, lim, 1, exprCache, paramPtrs)

	case OpMapArray:
		if err := validateNonRootPointer(artifact, prefix+"/from", s.From); err != nil {
			return err
		}
		if err := validateNonRootPointer(artifact, prefix+"/target", s.Target); err != nil {
			return err
		}
		if err := validateSourceField(artifact, prefix+"/source", s.Source); err != nil {
			return err
		}
		if hasValue || s.Param != "" || s.Expr != "" || hasDefault || s.Required || s.OmitIfNull || s.Template != nil {
			return newError(CodeTransformInvalid, artifact, prefix, "map-array step contains unsupported fields for op \"map-array\"")
		}
		if s.Filter != "" {
			filterOpt, err := parseAndCollectExpr(artifact, prefix+"/filter", s.Filter, hasParam, guarded, lim, exprCache, paramPtrs)
			if err != nil {
				return err
			}
			if len(filterOpt) > 0 {
				if guarded == nil {
					guarded = make(map[string]bool, len(filterOpt))
				}
				for _, ptr := range filterOpt {
					guarded[ptr] = true
				}
			}
		}
		hasItemExpr := s.ItemExpr != ""
		hasItemTemplate := s.ItemTemplate != nil
		if hasItemExpr == hasItemTemplate {
			return newError(CodeTransformInvalid, artifact, prefix, "map-array step must specify exactly one of itemExpr or itemTemplate")
		}
		if hasItemExpr {
			_, err := parseAndCollectExpr(artifact, prefix+"/itemExpr", s.ItemExpr, hasParam, guarded, lim, exprCache, paramPtrs)
			return err
		}
		return validateTemplateNode(artifact, prefix+"/itemTemplate", s.ItemTemplate, hasParam, guarded, lim, 1, exprCache, paramPtrs)

	default:
		return newError(CodeTransformUnsupportedOp, artifact, prefix+"/op", fmt.Sprintf("unsupported transform op %q", s.Op))
	}
}

func validateTemplateNode(artifact, pathPrefix string, val any, hasParam bool, guarded map[string]bool, lim Limits, depth int, exprCache map[string]*expr.Program, paramPtrs *[]string) error {
	if depth > lim.MaxTemplateDepth {
		return newError(CodeTransformLimitExceeded, artifact, pathPrefix, fmt.Sprintf("transform template nesting depth %d exceeds max %d", depth, lim.MaxTemplateDepth))
	}
	switch tv := val.(type) {
	case map[string]any:
		if exprRaw, hasExpr := tv["$expr"]; hasExpr {
			if len(tv) != 1 {
				return newError(CodeTransformInvalid, artifact, pathPrefix, "$expr template object must contain only \"$expr\"")
			}
			src, ok := exprRaw.(string)
			if !ok || strings.TrimSpace(src) == "" {
				return newError(CodeTransformInvalid, artifact, pathPrefix+"/$expr", "$expr value must be a non-empty string expression")
			}
			_, err := parseAndCollectExpr(artifact, pathPrefix+"/$expr", src, hasParam, guarded, lim, exprCache, paramPtrs)
			return err
		}
		if paramRaw, hasP := tv["$param"]; hasP {
			if len(tv) != 1 {
				return newError(CodeTransformInvalid, artifact, pathPrefix, "$param template object must contain only \"$param\"")
			}
			ptr, ok := paramRaw.(string)
			if !ok {
				return newError(CodeTransformInvalid, artifact, pathPrefix+"/$param", "$param value must be a string pointer")
			}
			if !hasParam {
				return newError(CodeTransformInvalid, artifact, pathPrefix+"/$param", "$param pointer requires spec.parameters reference")
			}
			if err := validateNonRootPointer(artifact, pathPrefix+"/$param", ptr); err != nil {
				return err
			}
			*paramPtrs = append(*paramPtrs, ptr)
			return nil
		}
		keys := make([]string, 0, len(tv))
		for k := range tv {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if err := validateTemplateNode(artifact, engine.JoinPointer(pathPrefix, k), tv[k], hasParam, guarded, lim, depth+1, exprCache, paramPtrs); err != nil {
				return err
			}
		}

	case []any:
		for i, sub := range tv {
			if err := validateTemplateNode(artifact, fmt.Sprintf("%s/%d", pathPrefix, i), sub, hasParam, guarded, lim, depth+1, exprCache, paramPtrs); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseAndCollectExpr(artifact, errPath, src string, hasParams bool, guarded map[string]bool, lim Limits, exprCache map[string]*expr.Program, paramPtrs *[]string) ([]string, error) {
	prog, ok := exprCache[src]
	if !ok {
		var err error
		prog, err = expr.ParseWithLimits(src, lim.ExprLimits)
		if err != nil {
			var engErr *engine.Error
			if errors.As(err, &engErr) {
				return nil, newError(engErr.Code, artifact, errPath, engErr.Message)
			}
			return nil, wrapError(CodeTransformInvalid, artifact, errPath, "invalid expression", err)
		}
		if exprCache != nil {
			exprCache[src] = prog
		}
	}
	for _, ptr := range prog.ParamPointers() {
		if !hasParams {
			return nil, newError(CodeTransformInvalid, artifact, errPath, fmt.Sprintf("param pointer %q requires spec.parameters reference", ptr))
		}
		if err := validateNonRootPointer(artifact, errPath, ptr); err != nil {
			return nil, err
		}
	}
	for _, ptr := range prog.RequiredParamPointers() {
		if !guarded[ptr] {
			*paramPtrs = append(*paramPtrs, ptr)
		}
	}
	return prog.OptionalParamPointers(), nil
}

func validateSourceField(artifact, errPath, source string) error {
	switch source {
	case "", SourceInput, SourceOut:
		return nil
	default:
		return newError(CodeTransformInvalid, artifact, errPath, fmt.Sprintf("unsupported source %q; expected %q or %q", source, SourceInput, SourceOut))
	}
}

func validateNonRootPointer(artifact, errPath, ptr string) error {
	if ptr == "" {
		return newError(CodeTransformInvalid, artifact, errPath, "JSON pointer must be non-empty and start with '/'")
	}
	if err := engine.ValidatePointer(ptr); err != nil {
		return wrapError(CodeTransformInvalid, artifact, errPath, "invalid RFC 6901 JSON Pointer", err)
	}
	return nil
}

func (r *Runner) loadAndValidatePipeline(graph engine.ResolvedGraph, nodeRef engine.Reference) (PipelineSpec, any, map[string]engine.Provenance, map[string]*expr.Program, error) {
	artifact := nodeRef.String()
	node, ok := graph.Definitions[artifact]
	if !ok {
		return PipelineSpec{}, nil, nil, nil, newError(engine.CodeDefNotFound, artifact, "", fmt.Sprintf("transform pipeline definition %s not found in resolved graph", artifact))
	}
	spec, err := DecodePipelineSpec(artifact, node.Definition.Spec)
	if err != nil {
		return PipelineSpec{}, nil, nil, nil, err
	}
	paramPtrs, exprCache, err := r.validateSpecCollectParamPtrs(artifact, spec)
	if err != nil {
		return PipelineSpec{}, nil, nil, nil, err
	}

	if spec.Parameters == nil {
		return spec, nil, nil, exprCache, nil
	}

	paramKey := spec.Parameters.String()
	paramNode, ok := graph.Definitions[paramKey]
	if !ok {
		return PipelineSpec{}, nil, nil, nil, newError(CodeTransformParamNotFound, artifact, "/spec/parameters", fmt.Sprintf("referenced parameter definition %s not found in resolved graph", paramKey))
	}
	paramDoc, err := engine.DecodeJSON(paramNode.Definition.Spec)
	if err != nil {
		return PipelineSpec{}, nil, nil, nil, wrapError(CodeTransformInvalid, paramKey, "/spec", "failed to decode referenced parameter spec", err)
	}

	seenPtr := make(map[string]bool, len(paramPtrs))
	for _, ptr := range paramPtrs {
		if seenPtr[ptr] {
			continue
		}
		seenPtr[ptr] = true
		if _, found, err := engine.GetAtPointer(paramDoc, ptr); err != nil {
			return PipelineSpec{}, nil, nil, nil, wrapError(CodeTransformInvalid, paramKey, "/spec"+ptr, "invalid parameter pointer", err)
		} else if !found {
			return PipelineSpec{}, nil, nil, nil, newError(CodeTransformParamNotFound, paramKey, "/spec"+ptr, fmt.Sprintf("parameter path %q not found in %s", ptr, paramKey))
		}
	}

	return spec, paramDoc, paramNode.Provenance, exprCache, nil
}
