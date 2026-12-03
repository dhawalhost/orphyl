package decision

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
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

// ValidateSpec checks structural validity of a TableSpec (hitPolicy, unique rules,
// condition tree shape, operators, and RFC 6901 field/param pointers).
func ValidateSpec(artifact string, spec TableSpec) error {
	switch spec.HitPolicy {
	case HitPolicyFirst, HitPolicyUnique, HitPolicyCollect, HitPolicyPriority:
	default:
		return newError(CodeDecisionUnsupportedHitPolicy, artifact, "/spec/hitPolicy", fmt.Sprintf("unsupported hitPolicy %q", spec.HitPolicy))
	}

	if spec.Parameters != nil {
		if err := spec.Parameters.Validate(artifact, "/spec/parameters"); err != nil {
			return err
		}
	}

	if len(spec.Rules) == 0 {
		return newError(CodeDecisionInvalid, artifact, "/spec/rules", "decision table rules cannot be empty")
	}

	hasParam := spec.Parameters != nil
	seenIDs := make(map[string]bool, len(spec.Rules))
	for i, r := range spec.Rules {
		prefix := fmt.Sprintf("/spec/rules/%d", i)
		if strings.TrimSpace(r.ID) == "" {
			return newError(CodeDecisionInvalid, artifact, prefix+"/id", "rule id is required")
		}
		if seenIDs[r.ID] {
			return newError(CodeDecisionInvalid, artifact, prefix+"/id", fmt.Sprintf("duplicate rule id %q", r.ID))
		}
		seenIDs[r.ID] = true

		if len(r.Output) == 0 {
			return newError(CodeDecisionInvalid, artifact, prefix+"/output", "rule output must be a non-empty JSON object")
		}
		if err := validateConditionNode(artifact, prefix+"/when", r.When, hasParam); err != nil {
			return err
		}
	}

	if spec.DefaultOutput != nil && len(spec.DefaultOutput) == 0 {
		return newError(CodeDecisionInvalid, artifact, "/spec/defaultOutput", "defaultOutput cannot be an empty object when specified")
	}
	return nil
}

func validateConditionNode(artifact, pathPrefix string, node ConditionNode, hasParams bool) error {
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
	isLeaf := node.Field != "" || node.Op != "" || len(bytes.TrimSpace(node.Value)) > 0 || node.Param != ""
	if isLeaf {
		branches++
	}
	if branches != 1 {
		return newError(CodeDecisionInvalid, artifact, pathPrefix, "condition node must specify exactly one of all, any, not, or leaf field/op")
	}

	if node.All != nil {
		if len(node.All) == 0 {
			return newError(CodeDecisionInvalid, artifact, pathPrefix+"/all", "all combinator cannot be empty")
		}
		for i, child := range node.All {
			if err := validateConditionNode(artifact, fmt.Sprintf("%s/all/%d", pathPrefix, i), child, hasParams); err != nil {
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
			if err := validateConditionNode(artifact, fmt.Sprintf("%s/any/%d", pathPrefix, i), child, hasParams); err != nil {
				return err
			}
		}
		return nil
	}

	if node.Not != nil {
		return validateConditionNode(artifact, pathPrefix+"/not", *node.Not, hasParams)
	}

	// Leaf validation
	if err := validateNonRootPointer(artifact, pathPrefix+"/field", node.Field); err != nil {
		return err
	}
	if !isSupportedOp(node.Op) {
		return newError(CodeDecisionUnsupportedOp, artifact, pathPrefix+"/op", fmt.Sprintf("unsupported condition operator %q", node.Op))
	}

	hasVal := len(bytes.TrimSpace(node.Value)) > 0
	hasParam := strings.TrimSpace(node.Param) != ""

	if node.Op == OpExists || node.Op == OpNotExists {
		if hasVal || node.Param != "" {
			return newError(CodeDecisionInvalid, artifact, pathPrefix, fmt.Sprintf("operator %q does not accept value or param", node.Op))
		}
		return nil
	}

	if hasVal && hasParam {
		return newError(CodeDecisionInvalid, artifact, pathPrefix, "condition cannot set both value and param")
	}
	if !hasVal && node.Param == "" {
		return newError(CodeDecisionInvalid, artifact, pathPrefix, fmt.Sprintf("operator %q requires either value or param", node.Op))
	}

	if hasVal {
		decoded, err := engine.DecodeJSON(node.Value)
		if err != nil {
			return wrapError(CodeDecisionInvalid, artifact, pathPrefix+"/value", "condition value must be valid JSON", err)
		}
		if err := validateExpectedType(artifact, pathPrefix+"/value", node.Op, decoded); err != nil {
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
	return nil
}

// Validate statically checks the root Definition of graph (and any referenced
// parameters node and param pointers) without requiring runtime input.
func Validate(graph engine.ResolvedGraph) error {
	return ValidateNode(graph, graph.Root)
}

// ValidateNode statically checks nodeRef inside graph as a valid decision table,
// including resolving and type-checking every referenced param pointer.
func ValidateNode(graph engine.ResolvedGraph, nodeRef engine.Reference) error {
	_, _, _, err := loadAndValidateTable(graph, nodeRef)
	return err
}

func loadAndValidateTable(graph engine.ResolvedGraph, nodeRef engine.Reference) (TableSpec, any, map[string]engine.Provenance, error) {
	artifact := nodeRef.String()
	node, ok := graph.Definitions[artifact]
	if !ok {
		return TableSpec{}, nil, nil, newError(engine.CodeDefNotFound, artifact, "", fmt.Sprintf("decision definition %s not found in resolved graph", artifact))
	}
	spec, err := DecodeTableSpec(artifact, node.Definition.Spec)
	if err != nil {
		return TableSpec{}, nil, nil, err
	}
	if err := ValidateSpec(artifact, spec); err != nil {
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
		if err := validateNodeParams(artifact, prefix, r.When, paramKey, paramDoc); err != nil {
			return TableSpec{}, nil, nil, err
		}
	}
	return spec, paramDoc, paramNode.Provenance, nil
}

func validateNodeParams(artifact, pathPrefix string, node ConditionNode, paramKey string, paramDoc any) error {
	if node.All != nil {
		for i, child := range node.All {
			if err := validateNodeParams(artifact, fmt.Sprintf("%s/all/%d", pathPrefix, i), child, paramKey, paramDoc); err != nil {
				return err
			}
		}
		return nil
	}
	if node.Any != nil {
		for i, child := range node.Any {
			if err := validateNodeParams(artifact, fmt.Sprintf("%s/any/%d", pathPrefix, i), child, paramKey, paramDoc); err != nil {
				return err
			}
		}
		return nil
	}
	if node.Not != nil {
		return validateNodeParams(artifact, pathPrefix+"/not", *node.Not, paramKey, paramDoc)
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
	return validateExpectedType(paramKey, "/spec"+node.Param, node.Op, val)
}

func validateExpectedType(artifact, errPath, op string, val any) error {
	switch op {
	case OpGt, OpGte, OpLt, OpLte:
		if _, isNum := val.(json.Number); !isNum {
			return newError(CodeDecisionTypeMismatch, artifact, errPath, fmt.Sprintf("operator %q requires a numeric threshold, got %T", op, val))
		}
	case OpIn, OpNotIn:
		if _, isArr := val.([]any); !isArr {
			return newError(CodeDecisionTypeMismatch, artifact, errPath, fmt.Sprintf("operator %q requires a JSON array target, got %T", op, val))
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

func isSupportedOp(op string) bool {
	switch op {
	case OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte, OpIn, OpNotIn, OpContains, OpExists, OpNotExists:
		return true
	default:
		return false
	}
}
