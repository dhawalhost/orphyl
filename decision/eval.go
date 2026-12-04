package decision

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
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
	ct, err := e.CompileNode(graph, nodeRef)
	if err != nil {
		return Result{}, err
	}
	return ct.Evaluate(input)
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
		return valuesEqual(actual, expected), nil
	case OpNeq:
		return !valuesEqual(actual, expected), nil

	case OpGt, OpGte, OpLt, OpLte:
		ar, aOk := toRat(actual)
		if !aOk {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q requires numeric input at %s, got %T", op, field, actual))
		}
		er, eOk := toRat(expected)
		if !eOk {
			return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("operator %q requires numeric threshold, got %T", op, expected))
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
			if valuesEqual(actual, item) {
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
			if valuesEqual(item, expected) {
				return true, nil
			}
		}
		return false, nil
	default:
		return false, newError(CodeDecisionTypeMismatch, artifact, field, fmt.Sprintf("%s requires array or string input at %s, got %T", op, field, actual))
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
