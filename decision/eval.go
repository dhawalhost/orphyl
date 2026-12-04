package decision

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

// Evaluate validates and executes the root decision_table in graph against input JSON
// using built-in operators and expression functions.
func Evaluate(graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return defaultEvaluator.Evaluate(graph, input)
}

// EvaluateNode validates and executes nodeRef inside graph against input JSON
// using built-in operators and expression functions.
func EvaluateNode(graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	return defaultEvaluator.EvaluateNode(graph, nodeRef, input)
}

// Evaluate validates and executes the root decision_table in graph using e's registered
// operators and custom expression functions.
func (e *Evaluator) Evaluate(graph engine.ResolvedGraph, input json.RawMessage) (Result, error) {
	return e.EvaluateNode(graph, graph.Root, input)
}

// EvaluateNode validates and executes nodeRef inside graph using e's registered
// operators and custom expression functions.
func (e *Evaluator) EvaluateNode(graph engine.ResolvedGraph, nodeRef engine.Reference, input json.RawMessage) (Result, error) {
	if e == nil {
		return Result{}, newError(CodeDecisionInvalid, nodeRef.String(), "", "evaluator cannot be nil")
	}
	spec, paramDoc, paramProv, err := e.loadAndValidateTable(graph, nodeRef)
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
		matched, err := e.evalConditionNode(artifact, rule.When, inputDoc, paramDoc, paramProv, &condTraces, paramProvOut)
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

	customFuncs := e.clonedFuncs()
	materialize := func(out map[string]any, errPath string) (map[string]any, error) {
		return materializeOutputMap(artifact, errPath, out, inputDoc, paramDoc, paramProv, paramProvOut, customFuncs)
	}

	switch spec.HitPolicy {
	case HitPolicyFirst:
		if len(matchedRules) > 0 {
			out, err := materialize(matchedRules[0].Output, "/spec/rules/output")
			if err != nil {
				return Result{}, err
			}
			res.Output = out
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
			out, err := materialize(matchedRules[0].Output, "/spec/rules/output")
			if err != nil {
				return Result{}, err
			}
			res.Output = out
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
			out, err := materialize(best.Output, "/spec/rules/output")
			if err != nil {
				return Result{}, err
			}
			res.Output = out
		}

	case HitPolicyCollect:
		outputs := make([]map[string]any, 0, len(matchedRules))
		for _, r := range matchedRules {
			out, err := materialize(r.Output, "/spec/rules/output")
			if err != nil {
				return Result{}, err
			}
			outputs = append(outputs, out)
		}
		res.Outputs = outputs
	}

	if !res.Matched && spec.DefaultOutput != nil {
		res.UsedDefault = true
		defOut, err := materialize(spec.DefaultOutput, "/spec/defaultOutput")
		if err != nil {
			return Result{}, err
		}
		if spec.HitPolicy == HitPolicyCollect {
			res.Outputs = []map[string]any{defOut}
		} else {
			res.Output = defOut
		}
	}

	if len(paramProvOut) > 0 {
		res.ParameterProvenance = paramProvOut
	}

	return res, nil
}

func (e *Evaluator) evalConditionNode(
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
			ok, err := e.evalConditionNode(artifact, child, input, paramDoc, paramProv, condTraces, paramProvOut)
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
			ok, err := e.evalConditionNode(artifact, child, input, paramDoc, paramProv, condTraces, paramProvOut)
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
		ok, err := e.evalConditionNode(artifact, *node.Not, input, paramDoc, paramProv, condTraces, paramProvOut)
		if err != nil {
			return false, err
		}
		return !ok, nil
	}

	actual, exists, err := engine.GetAtPointer(input, node.Field)
	if err != nil {
		return false, wrapError(CodeDecisionInvalid, artifact, node.Field, "invalid condition field pointer", err)
	}

	supported, isUnary, customDef := e.resolveOp(node.Op)
	if !supported {
		return false, newError(CodeDecisionUnsupportedOp, artifact, node.Field, fmt.Sprintf("unsupported condition operator %q", node.Op))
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

	if isUnary {
		if !exists {
			*condTraces = append(*condTraces, ConditionTrace{
				Field:   node.Field,
				Op:      node.Op,
				Missing: true,
				Passed:  false,
			})
			return false, nil
		}
		passed, err := customDef.Eval(actual, nil)
		if err != nil {
			var engErr *engine.Error
			if errors.As(err, &engErr) {
				return false, err
			}
			return false, wrapError(CodeDecisionTypeMismatch, artifact, node.Field, fmt.Sprintf("operator %q failed at %s: %v", node.Op, node.Field, err), err)
		}
		*condTraces = append(*condTraces, ConditionTrace{
			Field:  node.Field,
			Op:     node.Op,
			Actual: valPtr(actual),
			Passed: passed,
		})
		return passed, nil
	}

	expected, rhsMissing, paramSpecPath, paramSrc, err := resolveExpected(artifact, node, input, paramDoc, paramProv, paramProvOut)
	if err != nil {
		return false, err
	}

	if !exists || rhsMissing {
		ct := ConditionTrace{
			Field:         node.Field,
			Op:            node.Op,
			Missing:       true,
			InputFieldRef: node.InputField,
			ParamPath:     paramSpecPath,
			ParamSource:   paramSrc,
			Passed:        false,
		}
		if exists {
			ct.Actual = valPtr(actual)
		}
		if !rhsMissing {
			ct.Expected = valPtr(expected)
		}
		*condTraces = append(*condTraces, ct)
		return false, nil
	}

	passed, err := compareValues(artifact, node.Field, node.Op, customDef, actual, expected)
	if err != nil {
		return false, err
	}

	*condTraces = append(*condTraces, ConditionTrace{
		Field:         node.Field,
		Op:            node.Op,
		InputFieldRef: node.InputField,
		Actual:        valPtr(actual),
		Expected:      valPtr(expected),
		ParamPath:     paramSpecPath,
		ParamSource:   paramSrc,
		Passed:        passed,
	})
	return passed, nil
}

func resolveExpected(
	artifact string,
	node ConditionNode,
	input map[string]any,
	paramDoc any,
	paramProv map[string]engine.Provenance,
	paramProvOut map[string]engine.Provenance,
) (expected any, missing bool, paramSpecPath string, paramSrc *engine.Provenance, err error) {
	if node.Param != "" {
		val, found, err := engine.GetAtPointer(paramDoc, node.Param)
		if err != nil {
			return nil, false, "", nil, wrapError(CodeDecisionInvalid, artifact, node.Param, "invalid parameter pointer", err)
		}
		if !found {
			return nil, false, "", nil, newError(CodeDecisionParamNotFound, artifact, "/spec"+node.Param, fmt.Sprintf("parameter path %q not found", node.Param))
		}
		paramPath := "/spec" + node.Param
		var srcPtr *engine.Provenance
		if prov, ok := paramProv[paramPath]; ok {
			srcPtr = cloneProvPtr(prov)
			recordParamProv(paramPath, prov, paramProvOut)
		}
		return val, false, paramPath, srcPtr, nil
	}

	if node.InputField != "" {
		val, found, err := engine.GetAtPointer(input, node.InputField)
		if err != nil {
			return nil, false, "", nil, wrapError(CodeDecisionInvalid, artifact, node.InputField, "invalid inputField pointer", err)
		}
		if !found {
			return nil, true, "", nil, nil
		}
		return val, false, "", nil, nil
	}

	val, err := engine.DecodeJSON(node.Value)
	if err != nil {
		return nil, false, "", nil, wrapError(CodeDecisionInvalid, artifact, node.Field, "failed to decode condition expected value", err)
	}
	return val, false, "", nil, nil
}

func compareValues(artifact, field, op string, customDef *OperatorDef, actual, expected any) (bool, error) {
	if customDef != nil {
		passed, err := customDef.Eval(actual, expected)
		if err != nil {
			var engErr *engine.Error
			if errors.As(err, &engErr) {
				return false, err
			}
			return false, wrapError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q failed at %s: %v", op, field, err), err)
		}
		return passed, nil
	}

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

	case OpContains, OpNotContains:
		matched, err := evalContains(artifact, field, op, actual, expected)
		if err != nil {
			return false, err
		}
		if op == OpNotContains {
			return !matched, nil
		}
		return matched, nil

	case OpStartsWith, OpEndsWith:
		av, aOk := actual.(string)
		if !aOk {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q requires string input at %s, got %T", op, field, actual))
		}
		ev, eOk := expected.(string)
		if !eOk {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q requires string target, got %T", op, expected))
		}
		if op == OpStartsWith {
			return strings.HasPrefix(av, ev), nil
		}
		return strings.HasSuffix(av, ev), nil

	case OpMatches, OpNotMatches:
		av, aOk := actual.(string)
		if !aOk {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q requires string input at %s, got %T", op, field, actual))
		}
		pat, eOk := expected.(string)
		if !eOk {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q requires regex string target, got %T", op, expected))
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return false, wrapError(CodeDecisionInvalid, artifact, field, fmt.Sprintf("invalid regex %q for operator %q", pat, op), err)
		}
		matched := re.MatchString(av)
		if op == OpNotMatches {
			return !matched, nil
		}
		return matched, nil

	default:
		return false, newError(CodeDecisionUnsupportedOp, artifact, field, fmt.Sprintf("unsupported condition operator %q", op))
	}
}

func evalContains(artifact, field, op string, actual, expected any) (bool, error) {
	switch av := actual.(type) {
	case string:
		sub, ok := expected.(string)
		if !ok {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("string %s requires string value, got %T", op, expected))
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
		return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("%s requires array or string input at %s, got %T", op, field, actual))
	}
}

func materializeOutputMap(
	artifact, pathPrefix string,
	out map[string]any,
	inputDoc map[string]any,
	paramDoc any,
	paramProv map[string]engine.Provenance,
	paramProvOut map[string]engine.Provenance,
	customFuncs map[string]expr.Func,
) (map[string]any, error) {
	if out == nil {
		return nil, nil
	}
	res := make(map[string]any, len(out))
	for k, v := range out {
		evaled, err := materializeOutputValue(artifact, engine.JoinPointer(pathPrefix, k), v, inputDoc, paramDoc, paramProv, paramProvOut, customFuncs)
		if err != nil {
			return nil, err
		}
		res[k] = evaled
	}
	return res, nil
}

func materializeOutputValue(
	artifact, pathPrefix string,
	val any,
	inputDoc map[string]any,
	paramDoc any,
	paramProv map[string]engine.Provenance,
	paramProvOut map[string]engine.Provenance,
	customFuncs map[string]expr.Func,
) (any, error) {
	switch tv := val.(type) {
	case map[string]any:
		if exprRaw, hasExpr := tv["$expr"]; hasExpr {
			src, ok := exprRaw.(string)
			if !ok {
				return nil, newError(CodeDecisionInvalid, artifact, pathPrefix+"/$expr", "$expr value must be a string")
			}
			prog, err := expr.Parse(src)
			if err != nil {
				return nil, err
			}
			env := expr.Env{
				Input:  inputDoc,
				Params: paramDoc,
				OnParamAccess: func(ptr string) {
					paramPath := "/spec" + ptr
					if prov, exists := paramProv[paramPath]; exists {
						recordParamProv(paramPath, prov, paramProvOut)
					}
				},
			}
			evaled, err := prog.EvalWithFuncs(env, customFuncs)
			if err != nil {
				var engErr *engine.Error
				if errors.As(err, &engErr) {
					return nil, newError(engErr.Code, artifact, pathPrefix+"/$expr", engErr.Message)
				}
				return nil, wrapError(CodeDecisionInvalid, artifact, pathPrefix+"/$expr", "failed to evaluate output expression", err)
			}
			return cloneValue(evaled), nil
		}
		outMap := make(map[string]any, len(tv))
		for k, sub := range tv {
			mv, err := materializeOutputValue(artifact, engine.JoinPointer(pathPrefix, k), sub, inputDoc, paramDoc, paramProv, paramProvOut, customFuncs)
			if err != nil {
				return nil, err
			}
			outMap[k] = mv
		}
		return outMap, nil

	case []any:
		outArr := make([]any, len(tv))
		for i, item := range tv {
			mv, err := materializeOutputValue(artifact, fmt.Sprintf("%s/%d", pathPrefix, i), item, inputDoc, paramDoc, paramProv, paramProvOut, customFuncs)
			if err != nil {
				return nil, err
			}
			outArr[i] = mv
		}
		return outArr, nil

	default:
		return val, nil
	}
}

func cloneProvPtr(prov engine.Provenance) *engine.Provenance {
	cp := prov
	cp.Scope = prov.Scope.Clone()
	return &cp
}

func recordParamProv(paramPath string, prov engine.Provenance, paramProvOut map[string]engine.Provenance) {
	cp := prov
	cp.Scope = prov.Scope.Clone()
	paramProvOut[paramPath] = cp
}

func valPtr(v any) *any {
	return &v
}

func cloneValue(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		cp := make(map[string]any, len(tv))
		for k, item := range tv {
			cp[k] = cloneValue(item)
		}
		return cp
	case []any:
		cp := make([]any, len(tv))
		for i, item := range tv {
			cp[i] = cloneValue(item)
		}
		return cp
	default:
		return v
	}
}
