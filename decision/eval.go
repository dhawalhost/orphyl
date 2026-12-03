package decision

import (
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
)

// Evaluate validates and executes the root decision_table in graph against input JSON.
func Evaluate(graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return EvaluateNode(graph, graph.Root, input)
}

// EvaluateNode validates and executes nodeRef inside graph against input JSON,
// producing a deterministic Result carrying Orphyl Provenance for referenced parameters.
func EvaluateNode(graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	spec, paramDoc, paramProv, err := loadAndValidateTable(graph, nodeRef)
	if err != nil {
		return Result{}, err
	}

	artifact := nodeRef.String()
	inputDoc, err := engine.DecodeJSONObject(input)
	if err != nil {
		return Result{}, wrapError(CodeDecisionInvalid, artifact, "/input", "decision input must be a JSON object", err)
	}

	matchedIDs := make([]string, 0)
	trace := make([]RuleTrace, 0, len(spec.Rules))
	paramProvOut := make(map[string]engine.Provenance)
	matchedRules := make([]Rule, 0)

	for _, rule := range spec.Rules {
		condTraces := make([]ConditionTrace, 0)
		matched, err := evalConditionNode(artifact, rule.When, inputDoc, paramDoc, paramProv, &condTraces, paramProvOut)
		if err != nil {
			return Result{}, err
		}

		trace = append(trace, RuleTrace{
			RuleID:     rule.ID,
			Priority:   rule.Priority,
			Matched:    matched,
			Conditions: condTraces,
		})

		if matched {
			matchedIDs = append(matchedIDs, rule.ID)
			matchedRules = append(matchedRules, rule)
			if spec.HitPolicy == HitPolicyFirst {
				break
			}
		}
	}

	res := Result{
		DecisionRef:    nodeRef,
		HitPolicy:      spec.HitPolicy,
		Matched:        len(matchedRules) > 0,
		MatchedRuleIDs: matchedIDs,
		Trace:          trace,
	}
	if len(paramProvOut) > 0 {
		res.ParameterProvenance = paramProvOut
	}

	switch spec.HitPolicy {
	case HitPolicyFirst:
		if len(matchedRules) > 0 {
			res.Output = cloneObject(matchedRules[0].Output)
		}

	case HitPolicyUnique:
		if len(matchedRules) > 1 {
			return Result{}, newError(
				CodeDecisionAmbiguousMatch,
				artifact,
				"/spec/rules",
				fmt.Sprintf("unique hitPolicy violated: multiple rules matched (%s)", strings.Join(matchedIDs, ", ")),
			)
		}
		if len(matchedRules) == 1 {
			res.Output = cloneObject(matchedRules[0].Output)
		}

	case HitPolicyPriority:
		if len(matchedRules) > 0 {
			best := matchedRules[0]
			tied := []string{best.ID}
			for _, r := range matchedRules[1:] {
				if r.Priority > best.Priority {
					best = r
					tied = []string{r.ID}
				} else if r.Priority == best.Priority {
					tied = append(tied, r.ID)
				}
			}
			if len(tied) > 1 {
				sort.Strings(tied)
				return Result{}, newError(
					CodeDecisionAmbiguousMatch,
					artifact,
					"/spec/rules",
					fmt.Sprintf("priority hitPolicy tie at priority %d between rules (%s)", best.Priority, strings.Join(tied, ", ")),
				)
			}
			res.MatchedRuleIDs = []string{best.ID}
			res.Output = cloneObject(best.Output)
		}

	case HitPolicyCollect:
		outputs := make([]map[string]any, 0, len(matchedRules))
		for _, r := range matchedRules {
			outputs = append(outputs, cloneObject(r.Output))
		}
		res.Outputs = outputs
	}

	if !res.Matched && spec.DefaultOutput != nil {
		res.UsedDefault = true
		if spec.HitPolicy == HitPolicyCollect {
			res.Outputs = []map[string]any{cloneObject(spec.DefaultOutput)}
		} else {
			res.Output = cloneObject(spec.DefaultOutput)
		}
	}

	return res, nil
}

func evalConditionNode(
	artifact string,
	node ConditionNode,
	input map[string]any,
	paramDoc any,
	paramProv map[string]engine.Provenance,
	condTraces *[]ConditionTrace,
	paramProvOut map[string]engine.Provenance,
) (bool, error) {
	if node.All != nil {
		for _, child := range node.All {
			ok, err := evalConditionNode(artifact, child, input, paramDoc, paramProv, condTraces, paramProvOut)
			if err != nil {
				return false, err
			}
			if !ok {
				return false, nil
			}
		}
		return true, nil
	}

	if node.Any != nil {
		for _, child := range node.Any {
			ok, err := evalConditionNode(artifact, child, input, paramDoc, paramProv, condTraces, paramProvOut)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
		}
		return false, nil
	}

	if node.Not != nil {
		ok, err := evalConditionNode(artifact, *node.Not, input, paramDoc, paramProv, condTraces, paramProvOut)
		if err != nil {
			return false, err
		}
		return !ok, nil
	}

	actual, exists, err := engine.GetAtPointer(input, node.Field)
	if err != nil {
		return false, wrapError(CodeDecisionInvalid, artifact, node.Field, "invalid condition field pointer", err)
	}

	if node.Op == OpExists || node.Op == OpNotExists {
		passed := exists
		if node.Op == OpNotExists {
			passed = !exists
		}
		ct := ConditionTrace{
			Field:   node.Field,
			Op:      node.Op,
			Missing: !exists,
			Passed:  passed,
		}
		if exists {
			ct.Actual = valPtr(actual)
		}
		*condTraces = append(*condTraces, ct)
		return passed, nil
	}

	expected, paramSpecPath, paramSrc, err := resolveExpected(artifact, node, paramDoc, paramProv, paramProvOut)
	if err != nil {
		return false, err
	}

	if !exists {
		*condTraces = append(*condTraces, ConditionTrace{
			Field:       node.Field,
			Op:          node.Op,
			Missing:     true,
			Expected:    valPtr(expected),
			ParamPath:   paramSpecPath,
			ParamSource: paramSrc,
			Passed:      false,
		})
		return false, nil
	}

	passed, err := compareValues(artifact, node.Field, node.Op, actual, expected)
	if err != nil {
		return false, err
	}

	*condTraces = append(*condTraces, ConditionTrace{
		Field:       node.Field,
		Op:          node.Op,
		Actual:      valPtr(actual),
		Expected:    valPtr(expected),
		ParamPath:   paramSpecPath,
		ParamSource: paramSrc,
		Passed:      passed,
	})
	return passed, nil
}

func resolveExpected(
	artifact string,
	node ConditionNode,
	paramDoc any,
	paramProv map[string]engine.Provenance,
	paramProvOut map[string]engine.Provenance,
) (any, string, *engine.Provenance, error) {
	if node.Param != "" {
		val, found, err := engine.GetAtPointer(paramDoc, node.Param)
		if err != nil {
			return nil, "", nil, wrapError(CodeDecisionInvalid, artifact, node.Param, "invalid parameter pointer", err)
		}
		if !found {
			return nil, "", nil, newError(CodeDecisionParamNotFound, artifact, "/spec"+node.Param, fmt.Sprintf("parameter path %q not found", node.Param))
		}
		paramPath := "/spec" + node.Param
		var srcPtr *engine.Provenance
		if prov, ok := paramProv[paramPath]; ok {
			cp := prov
			cp.Scope = prov.Scope.Clone()
			srcPtr = &cp

			provCopy := prov
			provCopy.Scope = prov.Scope.Clone()
			paramProvOut[paramPath] = provCopy
		}
		return val, paramPath, srcPtr, nil
	}

	val, err := engine.DecodeJSON(node.Value)
	if err != nil {
		return nil, "", nil, wrapError(CodeDecisionInvalid, artifact, node.Field, "failed to decode condition expected value", err)
	}
	return val, "", nil, nil
}

func compareValues(artifact, field, op string, actual, expected any) (bool, error) {
	switch op {
	case OpEq:
		return engine.DeepEqualJSON(actual, expected), nil
	case OpNeq:
		return !engine.DeepEqualJSON(actual, expected), nil

	case OpGt, OpGte, OpLt, OpLte:
		aNum, aOk := actual.(json.Number)
		if !aOk {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q requires numeric input at %s, got %T", op, field, actual))
		}
		eNum, eOk := expected.(json.Number)
		if !eOk {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q requires numeric threshold, got %T", op, expected))
		}
		ar, aRatOk := new(big.Rat).SetString(string(aNum))
		er, eRatOk := new(big.Rat).SetString(string(eNum))
		if !aRatOk || !eRatOk {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("invalid numeric comparison %q %s %q", aNum, op, eNum))
		}
		cmp := ar.Cmp(er)
		switch op {
		case OpGt:
			return cmp > 0, nil
		case OpGte:
			return cmp >= 0, nil
		case OpLt:
			return cmp < 0, nil
		default:
			return cmp <= 0, nil
		}

	case OpIn, OpNotIn:
		arr, ok := expected.([]any)
		if !ok {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q requires array expected target, got %T", op, expected))
		}
		found := false
		for _, item := range arr {
			if engine.DeepEqualJSON(actual, item) {
				found = true
				break
			}
		}
		if op == OpNotIn {
			return !found, nil
		}
		return found, nil

	case OpContains:
		switch av := actual.(type) {
		case string:
			sub, ok := expected.(string)
			if !ok {
				return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("string contains requires string value, got %T", expected))
			}
			return strings.Contains(av, sub), nil
		case []any:
			for _, item := range av {
				if engine.DeepEqualJSON(item, expected) {
					return true, nil
				}
			}
			return false, nil
		default:
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("contains requires array or string input at %s, got %T", field, actual))
		}

	default:
		return false, newError(CodeDecisionUnsupportedOp, artifact, field, fmt.Sprintf("unsupported condition operator %q", op))
	}
}

func valPtr(v any) *any {
	return &v
}

func cloneObject(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	raw, err := engine.CanonicalMarshal(m)
	if err != nil {
		return nil
	}
	cloned, err := engine.DecodeJSONObject(raw)
	if err != nil {
		return nil
	}
	return cloned
}
