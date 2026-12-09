package decision

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

// DecodeTableSpec strictly decodes raw JSON into a TableSpec using json.Number preservation
// and rejecting unknown fields or trailing tokens.
func DecodeTableSpec(artifact string, raw json.RawMessage) (TableSpec, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return TableSpec{}, newError(CodeDecisionInvalid, artifact, "/spec", "decision table spec cannot be empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()

	var spec TableSpec
	if err := dec.Decode(&spec); err != nil {
		return TableSpec{}, wrapError(CodeDecisionInvalid, artifact, "/spec", "invalid decision table spec", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return TableSpec{}, newError(CodeDecisionInvalid, artifact, "/spec", "unexpected trailing JSON content in decision table spec")
	}
	return spec, nil
}

// ValidateSpec checks structural validity of a TableSpec using built-in operators and functions.
func ValidateSpec(artifact string, spec TableSpec) error {
	return defaultEvaluator.ValidateSpec(artifact, spec)
}

// ValidateSpec checks structural validity of a TableSpec using operators and functions registered on e.
func (e *Evaluator) ValidateSpec(artifact string, spec TableSpec) error {
	_, err := e.validateSpecCollectExprParamPtrs(artifact, spec)
	return err
}

func (e *Evaluator) validateSpecCollectExprParamPtrs(artifact string, spec TableSpec) ([]string, error) {
	if e == nil {
		return nil, newError(CodeDecisionInvalid, artifact, "", "evaluator cannot be nil")
	}
	switch spec.HitPolicy {
	case HitPolicyFirst, HitPolicyUnique, HitPolicyCollect, HitPolicyPriority:
	default:
		return nil, newError(CodeDecisionUnsupportedHitPolicy, artifact, "/spec/hitPolicy", fmt.Sprintf("unsupported hitPolicy %q", spec.HitPolicy))
	}

	if spec.Parameters != nil {
		if err := spec.Parameters.Validate(artifact, "/spec/parameters"); err != nil {
			return nil, err
		}
	}

	lim := e.currentLimits()
	if len(spec.Rules) == 0 {
		return nil, newError(CodeDecisionInvalid, artifact, "/spec/rules", "decision table rules cannot be empty")
	}
	if len(spec.Rules) > lim.MaxRules {
		return nil, newError(CodeDecisionLimitExceeded, artifact, "/spec/rules", fmt.Sprintf("decision table rule count %d exceeds max %d", len(spec.Rules), lim.MaxRules))
	}

	hasParam := spec.Parameters != nil
	seenIDs := make(map[string]bool, len(spec.Rules))
	var exprParamPtrs []string
	for i, r := range spec.Rules {
		prefix := fmt.Sprintf("/spec/rules/%d", i)
		if strings.TrimSpace(r.ID) == "" {
			return nil, newError(CodeDecisionInvalid, artifact, prefix+"/id", "rule id is required")
		}
		if seenIDs[r.ID] {
			return nil, newError(CodeDecisionInvalid, artifact, prefix+"/id", fmt.Sprintf("duplicate rule id %q", r.ID))
		}
		seenIDs[r.ID] = true

		if len(r.Output) == 0 {
			return nil, newError(CodeDecisionInvalid, artifact, prefix+"/output", "rule output must be a non-empty JSON object")
		}
		if err := e.validateOutputValue(artifact, prefix+"/output", r.Output, hasParam, lim, &exprParamPtrs); err != nil {
			return nil, err
		}
		if err := e.validateConditionNode(artifact, prefix+"/when", r.When, hasParam, lim, 1, &exprParamPtrs); err != nil {
			return nil, err
		}
	}

	if spec.DefaultOutput != nil {
		if len(spec.DefaultOutput) == 0 {
			return nil, newError(CodeDecisionInvalid, artifact, "/spec/defaultOutput", "defaultOutput cannot be an empty object when specified")
		}
		if err := e.validateOutputValue(artifact, "/spec/defaultOutput", spec.DefaultOutput, hasParam, lim, &exprParamPtrs); err != nil {
			return nil, err
		}
	}
	return exprParamPtrs, nil
}

func (e *Evaluator) parseAndCheckExpr(artifact, errPath, src string, hasParams bool, lim Limits, paramPtrsOut *[]string) error {
	prog, err := expr.ParseWithLimits(src, lim.ExprLimits)
	if err != nil {
		var engErr *engine.Error
		if errors.As(err, &engErr) {
			return newError(engErr.Code, artifact, errPath, engErr.Message)
		}
		return wrapError(CodeDecisionInvalid, artifact, errPath, "invalid expression", err)
	}
	for _, ptr := range prog.ParamPointers() {
		if !hasParams {
			return newError(CodeDecisionInvalid, artifact, errPath, fmt.Sprintf("param pointer %q requires spec.parameters reference", ptr))
		}
		if err := validateNonRootPointer(artifact, errPath, ptr); err != nil {
			return err
		}
	}
	*paramPtrsOut = append(*paramPtrsOut, prog.RequiredParamPointers()...)
	return nil
}

func (e *Evaluator) validateOutputValue(artifact, pathPrefix string, val any, hasParams bool, lim Limits, paramPtrsOut *[]string) error {
	switch tv := val.(type) {
	case map[string]any:
		if exprRaw, hasExpr := tv["$expr"]; hasExpr {
			if len(tv) != 1 {
				return newError(CodeDecisionInvalid, artifact, pathPrefix, "$expr output object must contain only \"$expr\"")
			}
			src, ok := exprRaw.(string)
			if !ok {
				return newError(CodeDecisionInvalid, artifact, pathPrefix+"/$expr", "$expr value must be a string expression")
			}
			return e.parseAndCheckExpr(artifact, pathPrefix+"/$expr", src, hasParams, lim, paramPtrsOut)
		}
		for k, sub := range tv {
			if err := e.validateOutputValue(artifact, engine.JoinPointer(pathPrefix, k), sub, hasParams, lim, paramPtrsOut); err != nil {
				return err
			}
		}
	case []any:
		for i, sub := range tv {
			if err := e.validateOutputValue(artifact, fmt.Sprintf("%s/%d", pathPrefix, i), sub, hasParams, lim, paramPtrsOut); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Evaluator) validateConditionNode(artifact, pathPrefix string, node ConditionNode, hasParams bool, lim Limits, depth int, exprParamPtrsOut *[]string) error {
	if depth > lim.MaxConditionDepth {
		return newError(CodeDecisionLimitExceeded, artifact, pathPrefix, fmt.Sprintf("condition nesting depth %d exceeds max %d", depth, lim.MaxConditionDepth))
	}
	branches := 0
	if node.All != nil {
		branches++
	}
	if node.Any != nil {
		branches++
	}
	if node.Not != nil {
		branches++
	}
	if node.Expr != "" {
		branches++
	}
	isLeaf := node.Field != "" || node.Op != "" || len(bytes.TrimSpace(node.Value)) > 0 || node.Param != "" || node.InputField != ""
	if isLeaf {
		branches++
	}
	if branches != 1 {
		return newError(CodeDecisionInvalid, artifact, pathPrefix, "condition node must specify exactly one of all, any, not, expr, or leaf field/op")
	}

	if node.All != nil {
		if len(node.All) == 0 {
			return newError(CodeDecisionInvalid, artifact, pathPrefix+"/all", "all combinator cannot be empty")
		}
		for i, child := range node.All {
			if err := e.validateConditionNode(artifact, fmt.Sprintf("%s/all/%d", pathPrefix, i), child, hasParams, lim, depth+1, exprParamPtrsOut); err != nil {
				return err
			}
		}
		return nil
	}

	if node.Any != nil {
		if len(node.Any) == 0 {
			return newError(CodeDecisionInvalid, artifact, pathPrefix+"/any", "any combinator cannot be empty")
		}
		for i, child := range node.Any {
			if err := e.validateConditionNode(artifact, fmt.Sprintf("%s/any/%d", pathPrefix, i), child, hasParams, lim, depth+1, exprParamPtrsOut); err != nil {
				return err
			}
		}
		return nil
	}

	if node.Not != nil {
		return e.validateConditionNode(artifact, pathPrefix+"/not", *node.Not, hasParams, lim, depth+1, exprParamPtrsOut)
	}

	if node.Expr != "" {
		return e.parseAndCheckExpr(artifact, pathPrefix+"/expr", node.Expr, hasParams, lim, exprParamPtrsOut)
	}

	// Leaf validation
	if err := validateNonRootPointer(artifact, pathPrefix+"/field", node.Field); err != nil {
		return err
	}
	supported, isUnary, customDef := e.resolveOp(node.Op)
	if !supported {
		return newError(CodeDecisionUnsupportedOp, artifact, pathPrefix+"/op", fmt.Sprintf("unsupported condition operator %q", node.Op))
	}

	hasVal := len(bytes.TrimSpace(node.Value)) > 0
	hasParam := strings.TrimSpace(node.Param) != ""
	hasInputField := strings.TrimSpace(node.InputField) != ""

	sources := 0
	if hasVal {
		sources++
	}
	if hasParam {
		sources++
	}
	if hasInputField {
		sources++
	}

	if isUnary {
		if sources > 0 || node.Param != "" || node.InputField != "" {
			return newError(CodeDecisionInvalid, artifact, pathPrefix, fmt.Sprintf("unary operator %q does not accept value, param, or inputField", node.Op))
		}
		return nil
	}

	if sources != 1 {
		if sources > 1 {
			return newError(CodeDecisionInvalid, artifact, pathPrefix, "condition must set exactly one of value, param, or inputField")
		}
		return newError(CodeDecisionInvalid, artifact, pathPrefix, fmt.Sprintf("operator %q requires value, param, or inputField", node.Op))
	}

	if hasVal {
		decoded, err := engine.DecodeJSON(node.Value)
		if err != nil {
			return wrapError(CodeDecisionInvalid, artifact, pathPrefix+"/value", "condition value must be valid JSON", err)
		}
		if err := validateExpectedType(artifact, pathPrefix+"/value", node.Op, customDef, decoded); err != nil {
			return err
		}
	}

	if node.Param != "" {
		if !hasParams {
			return newError(CodeDecisionInvalid, artifact, pathPrefix+"/param", "param pointer requires spec.parameters reference")
		}
		if err := validateNonRootPointer(artifact, pathPrefix+"/param", node.Param); err != nil {
			return err
		}
	}

	if node.InputField != "" {
		if err := validateNonRootPointer(artifact, pathPrefix+"/inputField", node.InputField); err != nil {
			return err
		}
	}
	return nil
}

// Validate statically checks the root Definition of graph (and any referenced
// parameters node and param pointers) without requiring runtime input.
func Validate(graph engine.ResolvedGraph) error {
	return defaultEvaluator.Validate(graph)
}

// ValidateNode statically checks nodeRef inside graph as a valid decision table,
// including resolving and type-checking every referenced param pointer.
func ValidateNode(graph engine.ResolvedGraph, nodeRef engine.Reference) error {
	return defaultEvaluator.ValidateNode(graph, nodeRef)
}

// Validate statically checks the root Definition of graph using e's registered operators and functions.
func (e *Evaluator) Validate(graph engine.ResolvedGraph) error {
	return e.ValidateNode(graph, graph.Root)
}

// ValidateNode statically checks nodeRef inside graph using e's registered operators and functions.
func (e *Evaluator) ValidateNode(graph engine.ResolvedGraph, nodeRef engine.Reference) error {
	_, _, _, err := e.loadAndValidateTable(graph, nodeRef)
	return err
}

func (e *Evaluator) loadAndValidateTable(graph engine.ResolvedGraph, nodeRef engine.Reference) (TableSpec, any, map[string]engine.Provenance, error) {
	artifact := nodeRef.String()
	node, ok := graph.Definitions[artifact]
	if !ok {
		return TableSpec{}, nil, nil, newError(engine.CodeDefNotFound, artifact, "", fmt.Sprintf("decision definition %s not found in resolved graph", artifact))
	}
	spec, err := DecodeTableSpec(artifact, node.Definition.Spec)
	if err != nil {
		return TableSpec{}, nil, nil, err
	}
	exprParamPtrs, err := e.validateSpecCollectExprParamPtrs(artifact, spec)
	if err != nil {
		return TableSpec{}, nil, nil, err
	}

	if spec.Parameters == nil {
		return spec, nil, nil, nil
	}

	paramKey := spec.Parameters.String()
	paramNode, ok := graph.Definitions[paramKey]
	if !ok {
		return TableSpec{}, nil, nil, newError(CodeDecisionParamNotFound, artifact, "/spec/parameters", fmt.Sprintf("referenced parameter definition %s not found in resolved graph", paramKey))
	}
	paramDoc, err := engine.DecodeJSON(paramNode.Definition.Spec)
	if err != nil {
		return TableSpec{}, nil, nil, wrapError(CodeDecisionInvalid, paramKey, "/spec", "failed to decode referenced parameter spec", err)
	}

	for i, r := range spec.Rules {
		prefix := fmt.Sprintf("/spec/rules/%d/when", i)
		if err := e.validateNodeParams(artifact, prefix, r.When, paramKey, paramDoc); err != nil {
			return TableSpec{}, nil, nil, err
		}
	}
	for _, ptr := range exprParamPtrs {
		if _, found, err := engine.GetAtPointer(paramDoc, ptr); err != nil {
			return TableSpec{}, nil, nil, wrapError(CodeDecisionInvalid, artifact, "/spec"+ptr, "invalid parameter JSON pointer in expression", err)
		} else if !found {
			return TableSpec{}, nil, nil, newError(CodeDecisionParamNotFound, paramKey, "/spec"+ptr, fmt.Sprintf("parameter path %q not found in %s", ptr, paramKey))
		}
	}
	return spec, paramDoc, paramNode.Provenance, nil
}

func (e *Evaluator) validateNodeParams(artifact, pathPrefix string, node ConditionNode, paramKey string, paramDoc any) error {
	if node.All != nil {
		for i, child := range node.All {
			if err := e.validateNodeParams(artifact, fmt.Sprintf("%s/all/%d", pathPrefix, i), child, paramKey, paramDoc); err != nil {
				return err
			}
		}
		return nil
	}
	if node.Any != nil {
		for i, child := range node.Any {
			if err := e.validateNodeParams(artifact, fmt.Sprintf("%s/any/%d", pathPrefix, i), child, paramKey, paramDoc); err != nil {
				return err
			}
		}
		return nil
	}
	if node.Not != nil {
		return e.validateNodeParams(artifact, pathPrefix+"/not", *node.Not, paramKey, paramDoc)
	}
	if node.Param == "" {
		return nil
	}

	val, found, err := engine.GetAtPointer(paramDoc, node.Param)
	if err != nil {
		return wrapError(CodeDecisionInvalid, artifact, pathPrefix+"/param", "invalid parameter JSON pointer", err)
	}
	if !found {
		return newError(CodeDecisionParamNotFound, paramKey, "/spec"+node.Param, fmt.Sprintf("parameter path %q not found in %s", node.Param, paramKey))
	}
	_, _, customDef := e.resolveOp(node.Op)
	return validateExpectedType(paramKey, "/spec"+node.Param, node.Op, customDef, val)
}

func validateExpectedType(artifact, errPath, op string, customDef *OperatorDef, val any) error {
	if customDef != nil {
		if customDef.ValidateExpected != nil {
			if err := customDef.ValidateExpected(val); err != nil {
				var engErr *engine.Error
				if errors.As(err, &engErr) {
					return err
				}
				return wrapError(CodeDecisionTypeMismatch, artifact, errPath, fmt.Sprintf("invalid expected value for custom operator %q: %v", op, err), err)
			}
		}
		return nil
	}

	switch op {
	case OpGt, OpGte, OpLt, OpLte:
		if _, isNum := val.(json.Number); !isNum {
			return newError(CodeDecisionTypeMismatch, artifact, errPath, fmt.Sprintf("operator %q requires a numeric threshold, got %T", op, val))
		}
	case OpIn, OpNotIn:
		if _, isArr := val.([]any); !isArr {
			return newError(CodeDecisionTypeMismatch, artifact, errPath, fmt.Sprintf("operator %q requires a JSON array target, got %T", op, val))
		}
	case OpStartsWith, OpEndsWith:
		if _, isStr := val.(string); !isStr {
			return newError(CodeDecisionTypeMismatch, artifact, errPath, fmt.Sprintf("operator %q requires a string target, got %T", op, val))
		}
	case OpMatches, OpNotMatches:
		pat, isStr := val.(string)
		if !isStr {
			return newError(CodeDecisionTypeMismatch, artifact, errPath, fmt.Sprintf("operator %q requires a regex string target, got %T", op, val))
		}
		if _, err := regexp.Compile(pat); err != nil {
			return wrapError(CodeDecisionInvalid, artifact, errPath, fmt.Sprintf("invalid regex %q for operator %q", pat, op), err)
		}
	}
	return nil
}

func validateNonRootPointer(artifact, errPath, ptr string) error {
	if strings.TrimSpace(ptr) == "" {
		return newError(CodeDecisionInvalid, artifact, errPath, "JSON pointer cannot be empty")
	}
	tokens, err := engine.ParsePointer(ptr)
	if err != nil {
		return wrapError(CodeDecisionInvalid, artifact, errPath, "invalid RFC 6901 JSON pointer", err)
	}
	if len(tokens) == 0 {
		return newError(CodeDecisionInvalid, artifact, errPath, "JSON pointer must target a field inside document (cannot be root)")
	}
	return nil
}

func isBuiltinOp(op string) bool {
	switch op {
	case OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte,
		OpIn, OpNotIn, OpContains, OpNotContains,
		OpStartsWith, OpEndsWith, OpMatches, OpNotMatches,
		OpExists, OpNotExists:
		return true
	default:
		return false
	}
}

func (e *Evaluator) resolveOp(op string) (supported bool, isUnary bool, custom *OperatorDef) {
	switch op {
	case OpExists, OpNotExists:
		return true, true, nil
	case OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte,
		OpIn, OpNotIn, OpContains, OpNotContains,
		OpStartsWith, OpEndsWith, OpMatches, OpNotMatches:
		return true, false, nil
	}
	if e != nil {
		if def, ok := e.lookupOperator(op); ok {
			return true, def.Unary, &def
		}
	}
	return false, false, nil
}
