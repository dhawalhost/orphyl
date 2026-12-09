package decision

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

type condKind int

const (
	condAll condKind = iota
	condAny
	condNot
	condExpr
	condExists
	condNotExists
	condUnaryCustom
	condBinary
)

type rhsKind int

const (
	rhsLiteral rhsKind = iota
	rhsParam
	rhsInputField
)

type compiledCondNode struct {
	kind             condKind
	children         []compiledCondNode
	child            *compiledCondNode
	exprSource       string
	exprProg         *expr.Program
	field            string
	fieldTokens      []string
	op               string
	customDef        *OperatorDef
	rhs              rhsKind
	expectedVal      any
	compiledRegex    *regexp.Regexp
	paramSpecPath    string
	paramProv        *engine.Provenance
	inputFieldRef    string
	inputFieldTokens []string
}

type compiledOutputValue struct {
	isExpr    bool
	prog      *expr.Program
	path      string
	staticVal any
	mapFields map[string]compiledOutputValue
	arrElems  []compiledOutputValue
}

type compiledRule struct {
	id       string
	priority int
	when     compiledCondNode
	output   compiledOutputValue
}

// CompiledTable is a pre-validated, pre-parsed decision table optimized for repeated
// low-latency evaluation in hot loops without re-decoding specs, regexes, or expressions.
type CompiledTable struct {
	artifact      string
	ref           engine.Reference
	hitPolicy     string
	rules         []compiledRule
	hasDefault    bool
	defaultOutput compiledOutputValue
	paramDoc      any
	paramProv     map[string]engine.Provenance
	customFuncs   map[string]expr.Func
	limits        Limits
}

// Compile validates and pre-compiles the root decision_table in graph using built-in
// operators and expression functions.
func Compile(graph engine.ResolvedGraph) (*CompiledTable, error) {
	return defaultEvaluator.Compile(graph)
}

// CompileNode validates and pre-compiles nodeRef inside graph using built-in
// operators and expression functions.
func CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledTable, error) {
	return defaultEvaluator.CompileNode(graph, nodeRef)
}

// Compile validates and pre-compiles the root decision_table in graph using e's
// registered operators and expression functions.
func (e *Evaluator) Compile(graph engine.ResolvedGraph) (*CompiledTable, error) {
	return e.CompileNode(graph, graph.Root)
}

// CompileNode validates and pre-compiles nodeRef inside graph using e's registered
// operators and expression functions.
func (e *Evaluator) CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledTable, error) {
	if e == nil {
		return nil, newError(CodeDecisionInvalid, nodeRef.String(), "", "evaluator cannot be nil")
	}
	spec, paramDoc, paramProv, err := e.loadAndValidateTable(graph, nodeRef)
	if err != nil {
		return nil, err
	}

	artifact := nodeRef.String()
	lim := e.currentLimits()
	ct := &CompiledTable{
		artifact:    artifact,
		ref:         nodeRef,
		hitPolicy:   spec.HitPolicy,
		rules:       make([]compiledRule, len(spec.Rules)),
		paramDoc:    paramDoc,
		paramProv:   paramProv,
		customFuncs: e.clonedFuncs(),
		limits:      lim,
	}

	for i, r := range spec.Rules {
		cWhen, err := e.compileCondNode(artifact, fmt.Sprintf("/spec/rules/%d/when", i), r.When, paramDoc, paramProv, lim)
		if err != nil {
			return nil, err
		}
		cOut, err := compileOutputValue(artifact, fmt.Sprintf("/spec/rules/%d/output", i), map[string]any(r.Output), lim)
		if err != nil {
			return nil, err
		}
		ct.rules[i] = compiledRule{
			id:       r.ID,
			priority: r.Priority,
			when:     cWhen,
			output:   cOut,
		}
	}

	if spec.DefaultOutput != nil {
		cDef, err := compileOutputValue(artifact, "/spec/defaultOutput", map[string]any(spec.DefaultOutput), lim)
		if err != nil {
			return nil, err
		}
		ct.hasDefault = true
		ct.defaultOutput = cDef
	}

	return ct, nil
}

func (e *Evaluator) compileCondNode(artifact, pathPrefix string, node ConditionNode, paramDoc any, paramProv map[string]engine.Provenance, lim Limits) (compiledCondNode, error) {
	if node.All != nil {
		children := make([]compiledCondNode, len(node.All))
		for i, ch := range node.All {
			cc, err := e.compileCondNode(artifact, fmt.Sprintf("%s/all/%d", pathPrefix, i), ch, paramDoc, paramProv, lim)
			if err != nil {
				return compiledCondNode{}, err
			}
			children[i] = cc
		}
		return compiledCondNode{kind: condAll, children: children}, nil
	}

	if node.Any != nil {
		children := make([]compiledCondNode, len(node.Any))
		for i, ch := range node.Any {
			cc, err := e.compileCondNode(artifact, fmt.Sprintf("%s/any/%d", pathPrefix, i), ch, paramDoc, paramProv, lim)
			if err != nil {
				return compiledCondNode{}, err
			}
			children[i] = cc
		}
		return compiledCondNode{kind: condAny, children: children}, nil
	}

	if node.Not != nil {
		child, err := e.compileCondNode(artifact, pathPrefix+"/not", *node.Not, paramDoc, paramProv, lim)
		if err != nil {
			return compiledCondNode{}, err
		}
		return compiledCondNode{kind: condNot, child: &child}, nil
	}

	if node.Expr != "" {
		prog, err := expr.ParseWithLimits(node.Expr, lim.ExprLimits)
		if err != nil {
			return compiledCondNode{}, err
		}
		return compiledCondNode{
			kind:       condExpr,
			exprSource: node.Expr,
			exprProg:   prog,
		}, nil
	}

	fieldTokens, err := engine.ParsePointer(node.Field)
	if err != nil {
		return compiledCondNode{}, wrapError(CodeDecisionInvalid, artifact, node.Field, "invalid condition field pointer", err)
	}

	supported, isUnary, customDef := e.resolveOp(node.Op)
	if !supported {
		return compiledCondNode{}, newError(CodeDecisionUnsupportedOp, artifact, pathPrefix+"/op", fmt.Sprintf("unsupported condition operator %q", node.Op))
	}

	if node.Op == OpExists {
		return compiledCondNode{kind: condExists, field: node.Field, fieldTokens: fieldTokens, op: node.Op}, nil
	}
	if node.Op == OpNotExists {
		return compiledCondNode{kind: condNotExists, field: node.Field, fieldTokens: fieldTokens, op: node.Op}, nil
	}
	if isUnary {
		return compiledCondNode{kind: condUnaryCustom, field: node.Field, fieldTokens: fieldTokens, op: node.Op, customDef: customDef}, nil
	}

	cn := compiledCondNode{
		kind:        condBinary,
		field:       node.Field,
		fieldTokens: fieldTokens,
		op:          node.Op,
		customDef:   customDef,
	}

	switch {
	case node.Param != "":
		val, found, err := engine.GetAtPointer(paramDoc, node.Param)
		if err != nil {
			return compiledCondNode{}, wrapError(CodeDecisionInvalid, artifact, node.Param, "invalid parameter pointer", err)
		}
		if !found {
			return compiledCondNode{}, newError(CodeDecisionParamNotFound, artifact, "/spec"+node.Param, fmt.Sprintf("parameter path %q not found", node.Param))
		}
		cn.rhs = rhsParam
		cn.expectedVal = val
		cn.paramSpecPath = "/spec" + node.Param
		if prov, ok := paramProv[cn.paramSpecPath]; ok {
			cn.paramProv = cloneProvPtr(prov)
		}

	case node.InputField != "":
		rhsTokens, err := engine.ParsePointer(node.InputField)
		if err != nil {
			return compiledCondNode{}, wrapError(CodeDecisionInvalid, artifact, node.InputField, "invalid inputField pointer", err)
		}
		cn.rhs = rhsInputField
		cn.inputFieldRef = node.InputField
		cn.inputFieldTokens = rhsTokens

	default:
		val, err := engine.DecodeJSON(node.Value)
		if err != nil {
			return compiledCondNode{}, wrapError(CodeDecisionInvalid, artifact, node.Field, "failed to decode condition expected value", err)
		}
		cn.rhs = rhsLiteral
		cn.expectedVal = val
	}

	if (node.Op == OpMatches || node.Op == OpNotMatches) && cn.rhs != rhsInputField {
		pat, ok := cn.expectedVal.(string)
		if !ok {
			return compiledCondNode{}, newError(CodeDecisionTypeMismatch, artifact, pathPrefix, fmt.Sprintf("operator %q requires a regex string target, got %T", node.Op, cn.expectedVal))
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return compiledCondNode{}, wrapError(CodeDecisionInvalid, artifact, pathPrefix, fmt.Sprintf("invalid regex %q for operator %q", pat, node.Op), err)
		}
		cn.compiledRegex = re
	}

	return cn, nil
}

func compileOutputValue(artifact, pathPrefix string, val any, lim Limits) (compiledOutputValue, error) {
	switch tv := val.(type) {
	case map[string]any:
		if exprRaw, hasExpr := tv["$expr"]; hasExpr {
			src, ok := exprRaw.(string)
			if !ok {
				return compiledOutputValue{}, newError(CodeDecisionInvalid, artifact, pathPrefix+"/$expr", "$expr value must be a string")
			}
			prog, err := expr.ParseWithLimits(src, lim.ExprLimits)
			if err != nil {
				return compiledOutputValue{}, err
			}
			return compiledOutputValue{
				isExpr: true,
				prog:   prog,
				path:   pathPrefix + "/$expr",
			}, nil
		}
		fields := make(map[string]compiledOutputValue, len(tv))
		for k, sub := range tv {
			co, err := compileOutputValue(artifact, engine.JoinPointer(pathPrefix, k), sub, lim)
			if err != nil {
				return compiledOutputValue{}, err
			}
			fields[k] = co
		}
		return compiledOutputValue{path: pathPrefix, mapFields: fields}, nil

	case []any:
		elems := make([]compiledOutputValue, len(tv))
		for i, item := range tv {
			co, err := compileOutputValue(artifact, fmt.Sprintf("%s/%d", pathPrefix, i), item, lim)
			if err != nil {
				return compiledOutputValue{}, err
			}
			elems[i] = co
		}
		return compiledOutputValue{path: pathPrefix, arrElems: elems}, nil

	default:
		return compiledOutputValue{path: pathPrefix, staticVal: val}, nil
	}
}

// Evaluate executes ct against raw input JSON bytes.
func (ct *CompiledTable) Evaluate(input json.RawMessage) (Result, error) {
	if ct == nil {
		return Result{}, newError(CodeDecisionInvalid, "", "", "compiled table cannot be nil")
	}
	inputDoc, err := engine.DecodeJSONObject(input)
	if err != nil {
		return Result{}, wrapError(CodeDecisionInvalid, ct.artifact, "/input", "decision input must be a JSON object", err)
	}
	return ct.EvaluateMap(inputDoc)
}

// EvaluateMap executes ct directly against an already-decoded Go map input without
// re-decoding JSON or re-compiling rules, regexes, or expressions.
func (ct *CompiledTable) EvaluateMap(input map[string]any) (Result, error) {
	if ct == nil {
		return Result{}, newError(CodeDecisionInvalid, "", "", "compiled table cannot be nil")
	}
	if input == nil {
		return Result{}, newError(CodeDecisionInvalid, ct.artifact, "/input", "decision input must be a non-nil map")
	}

	matchedIDs := make([]string, 0)
	trace := make([]RuleTrace, 0, len(ct.rules))
	var paramProvOut map[string]engine.Provenance
	matchedRules := make([]compiledRule, 0, len(ct.rules))

	for _, rule := range ct.rules {
		condTraces := make([]ConditionTrace, 0, 2)
		matched, err := ct.evalCompiledCond(rule.when, input, &condTraces, &paramProvOut)
		if err != nil {
			return Result{}, err
		}

		trace = append(trace, RuleTrace{
			RuleID:     rule.id,
			Priority:   rule.priority,
			Matched:    matched,
			Conditions: condTraces,
		})

		if matched {
			matchedIDs = append(matchedIDs, rule.id)
			matchedRules = append(matchedRules, rule)
			if ct.hitPolicy == HitPolicyFirst {
				break
			}
		}
	}

	res := Result{
		DecisionRef:    ct.ref,
		HitPolicy:      ct.hitPolicy,
		Matched:        len(matchedRules) > 0,
		MatchedRuleIDs: matchedIDs,
		Trace:          trace,
	}

	switch ct.hitPolicy {
	case HitPolicyFirst:
		if len(matchedRules) > 0 {
			out, err := ct.evalCompiledOutputMap(matchedRules[0].output, input, &paramProvOut)
			if err != nil {
				return Result{}, err
			}
			res.Output = out
		}

	case HitPolicyUnique:
		if len(matchedRules) > 1 {
			return Result{}, newError(
				CodeDecisionAmbiguousMatch,
				ct.artifact,
				"/spec/rules",
				fmt.Sprintf("unique hitPolicy violated: multiple rules matched (%s)", strings.Join(matchedIDs, ", ")),
			)
		}
		if len(matchedRules) == 1 {
			out, err := ct.evalCompiledOutputMap(matchedRules[0].output, input, &paramProvOut)
			if err != nil {
				return Result{}, err
			}
			res.Output = out
		}

	case HitPolicyPriority:
		if len(matchedRules) > 0 {
			best := matchedRules[0]
			tied := []string{best.id}
			for _, r := range matchedRules[1:] {
				if r.priority > best.priority {
					best = r
					tied = []string{r.id}
				} else if r.priority == best.priority {
					tied = append(tied, r.id)
				}
			}
			if len(tied) > 1 {
				sort.Strings(tied)
				return Result{}, newError(
					CodeDecisionAmbiguousMatch,
					ct.artifact,
					"/spec/rules",
					fmt.Sprintf("priority hitPolicy tie at priority %d between rules (%s)", best.priority, strings.Join(tied, ", ")),
				)
			}
			res.MatchedRuleIDs = []string{best.id}
			out, err := ct.evalCompiledOutputMap(best.output, input, &paramProvOut)
			if err != nil {
				return Result{}, err
			}
			res.Output = out
		}

	case HitPolicyCollect:
		outputs := make([]map[string]any, 0, len(matchedRules))
		for _, r := range matchedRules {
			out, err := ct.evalCompiledOutputMap(r.output, input, &paramProvOut)
			if err != nil {
				return Result{}, err
			}
			outputs = append(outputs, out)
		}
		res.Outputs = outputs
	}

	if !res.Matched && ct.hasDefault {
		res.UsedDefault = true
		defOut, err := ct.evalCompiledOutputMap(ct.defaultOutput, input, &paramProvOut)
		if err != nil {
			return Result{}, err
		}
		if ct.hitPolicy == HitPolicyCollect {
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

func (ct *CompiledTable) recordParamByPtr(ptr string, out *map[string]engine.Provenance) {
	if len(ct.paramProv) == 0 {
		return
	}
	paramPath := "/spec" + ptr
	if prov, ok := ct.paramProv[paramPath]; ok {
		if *out == nil {
			*out = make(map[string]engine.Provenance)
		}
		recordParamProv(paramPath, prov, *out)
	}
}

func (ct *CompiledTable) evalCompiledCond(
	node compiledCondNode,
	input map[string]any,
	condTraces *[]ConditionTrace,
	paramProvOut *map[string]engine.Provenance,
) (bool, error) {
	switch node.kind {
	case condAll:
		for _, child := range node.children {
			ok, err := ct.evalCompiledCond(child, input, condTraces, paramProvOut)
			if err != nil {
				return false, err
			}
			if !ok {
				return false, nil
			}
		}
		return true, nil

	case condAny:
		for _, child := range node.children {
			ok, err := ct.evalCompiledCond(child, input, condTraces, paramProvOut)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
		}
		return false, nil

	case condNot:
		ok, err := ct.evalCompiledCond(*node.child, input, condTraces, paramProvOut)
		if err != nil {
			return false, err
		}
		return !ok, nil

	case condExpr:
		env := expr.Env{
			Input:  input,
			Params: ct.paramDoc,
			OnParamAccess: func(ptr string) {
				ct.recordParamByPtr(ptr, paramProvOut)
			},
		}
		val, err := node.exprProg.EvalWithLimits(env, ct.customFuncs, ct.limits.ExprLimits)
		if err != nil {
			var engErr *engine.Error
			if errors.As(err, &engErr) {
				return false, newError(engErr.Code, ct.artifact, node.exprSource, engErr.Message)
			}
			return false, wrapError(CodeDecisionInvalid, ct.artifact, node.exprSource, "failed to evaluate condition expression", err)
		}
		passed, ok := val.(bool)
		if !ok {
			return false, newError(CodeDecisionTypeMismatch, ct.artifact, node.exprSource, fmt.Sprintf("condition expr must evaluate to boolean, got %T", val))
		}
		*condTraces = append(*condTraces, ConditionTrace{
			Expr:   node.exprSource,
			Passed: passed,
		})
		return passed, nil
	}

	actual, exists := getAtTokens(input, node.fieldTokens)

	switch node.kind {
	case condExists, condNotExists:
		passed := exists
		if node.kind == condNotExists {
			passed = !exists
		}
		ctTrace := ConditionTrace{
			Field:   node.field,
			Op:      node.op,
			Missing: !exists,
			Passed:  passed,
		}
		if exists {
			ctTrace.Actual = valPtr(actual)
		}
		*condTraces = append(*condTraces, ctTrace)
		return passed, nil

	case condUnaryCustom:
		if !exists {
			*condTraces = append(*condTraces, ConditionTrace{
				Field:   node.field,
				Op:      node.op,
				Missing: true,
				Passed:  false,
			})
			return false, nil
		}
		passed, err := node.customDef.Eval(actual, nil)
		if err != nil {
			var engErr *engine.Error
			if errors.As(err, &engErr) {
				return false, err
			}
			return false, wrapError(CodeDecisionTypeMismatch, ct.artifact, node.field, fmt.Sprintf("operator %q failed at %s: %v", node.op, node.field, err), err)
		}
		*condTraces = append(*condTraces, ConditionTrace{
			Field:  node.field,
			Op:     node.op,
			Actual: valPtr(actual),
			Passed: passed,
		})
		return passed, nil
	}

	// Binary condition
	var expected any
	var rhsMissing bool
	var paramSrc *engine.Provenance

	switch node.rhs {
	case rhsParam:
		expected = node.expectedVal
		if node.paramProv != nil {
			paramSrc = cloneProvPtr(*node.paramProv)
			if *paramProvOut == nil {
				*paramProvOut = make(map[string]engine.Provenance)
			}
			recordParamProv(node.paramSpecPath, *node.paramProv, *paramProvOut)
		}
	case rhsInputField:
		var rhsExists bool
		expected, rhsExists = getAtTokens(input, node.inputFieldTokens)
		rhsMissing = !rhsExists
	default:
		expected = node.expectedVal
	}

	if !exists || rhsMissing {
		ctTrace := ConditionTrace{
			Field:         node.field,
			Op:            node.op,
			Missing:       true,
			InputFieldRef: node.inputFieldRef,
			ParamPath:     node.paramSpecPath,
			ParamSource:   paramSrc,
			Passed:        false,
		}
		if exists {
			ctTrace.Actual = valPtr(actual)
		}
		if !rhsMissing {
			ctTrace.Expected = valPtr(expected)
		}
		*condTraces = append(*condTraces, ctTrace)
		return false, nil
	}

	var passed bool
	var err error
	if node.compiledRegex != nil {
		av, aOk := actual.(string)
		if !aOk {
			return false, newError(CodeDecisionTypeMismatch, ct.artifact, node.field, fmt.Sprintf("operator %q requires string input at %s, got %T", node.op, node.field, actual))
		}
		matched := node.compiledRegex.MatchString(av)
		if node.op == OpNotMatches {
			passed = !matched
		} else {
			passed = matched
		}
	} else {
		passed, err = compareValues(ct.artifact, node.field, node.op, node.customDef, actual, expected)
		if err != nil {
			return false, err
		}
	}

	*condTraces = append(*condTraces, ConditionTrace{
		Field:         node.field,
		Op:            node.op,
		InputFieldRef: node.inputFieldRef,
		Actual:        valPtr(actual),
		Expected:      valPtr(expected),
		ParamPath:     node.paramSpecPath,
		ParamSource:   paramSrc,
		Passed:        passed,
	})
	return passed, nil
}

func (ct *CompiledTable) evalCompiledOutputMap(
	out compiledOutputValue,
	input map[string]any,
	paramProvOut *map[string]engine.Provenance,
) (map[string]any, error) {
	v, err := ct.evalCompiledOutputValue(out, input, paramProvOut)
	if err != nil {
		return nil, err
	}
	m, _ := v.(map[string]any)
	return m, nil
}

func (ct *CompiledTable) evalCompiledOutputValue(
	out compiledOutputValue,
	input map[string]any,
	paramProvOut *map[string]engine.Provenance,
) (any, error) {
	if out.isExpr {
		env := expr.Env{
			Input:  input,
			Params: ct.paramDoc,
			OnParamAccess: func(ptr string) {
				ct.recordParamByPtr(ptr, paramProvOut)
			},
		}
		val, err := out.prog.EvalWithLimits(env, ct.customFuncs, ct.limits.ExprLimits)
		if err != nil {
			var engErr *engine.Error
			if errors.As(err, &engErr) {
				return nil, newError(engErr.Code, ct.artifact, out.path, engErr.Message)
			}
			return nil, wrapError(CodeDecisionInvalid, ct.artifact, out.path, "failed to evaluate output expression", err)
		}
		return cloneValue(val), nil
	}

	if out.mapFields != nil {
		res := make(map[string]any, len(out.mapFields))
		for k, sub := range out.mapFields {
			v, err := ct.evalCompiledOutputValue(sub, input, paramProvOut)
			if err != nil {
				return nil, err
			}
			res[k] = v
		}
		return res, nil
	}

	if out.arrElems != nil {
		res := make([]any, len(out.arrElems))
		for i, item := range out.arrElems {
			v, err := ct.evalCompiledOutputValue(item, input, paramProvOut)
			if err != nil {
				return nil, err
			}
			res[i] = v
		}
		return res, nil
	}

	return out.staticVal, nil
}

func getAtTokens(doc any, tokens []string) (any, bool) {
	cur := doc
	for _, tok := range tokens {
		switch node := cur.(type) {
		case map[string]any:
			next, exists := node[tok]
			if !exists {
				return nil, false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(tok)
			if err != nil || idx < 0 || idx >= len(node) || (len(tok) > 1 && tok[0] == '0') {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

func toRat(v any) (*big.Rat, bool) {
	switch tv := v.(type) {
	case json.Number:
		r, ok := new(big.Rat).SetString(string(tv))
		return r, ok
	case int:
		return big.NewRat(int64(tv), 1), true
	case int64:
		return big.NewRat(tv, 1), true
	case float64:
		r := new(big.Rat).SetFloat64(tv)
		return r, r != nil
	default:
		return nil, false
	}
}

func valuesEqual(a, b any) bool {
	if ar, aOk := toRat(a); aOk {
		if br, bOk := toRat(b); bOk {
			return ar.Cmp(br) == 0
		}
		return false
	}
	return engine.DeepEqualJSON(a, b)
}
