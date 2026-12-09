package transform

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

type tmplKind int

const (
	tmplStatic tmplKind = iota
	tmplExpr
	tmplParam
	tmplMap
	tmplArray
)

type compiledTemplateField struct {
	key  string
	node compiledTemplate
}

type compiledTemplate struct {
	kind      tmplKind
	path      string
	staticVal any
	prog      *expr.Program
	paramPath string
	paramVal  any
	paramProv map[string]engine.Provenance
	fields    []compiledTemplateField
	elems     []compiledTemplate
}

type compiledStep struct {
	id            string
	op            string
	whenProg      *expr.Program
	fromOut       bool
	fromTokens    []string
	target        string
	targetTokens  []string
	hasValue      bool
	staticVal     any
	paramSpecPath string
	paramVal      any
	paramProv     map[string]engine.Provenance
	exprProg      *expr.Program
	hasDefault    bool
	defaultVal    any
	required      bool
	omitIfNull    bool
	omitIfMissing bool
	template      compiledTemplate
	filterProg    *expr.Program
	itemExprProg  *expr.Program
	hasItemTmpl   bool
	itemTemplate  compiledTemplate
}

// CompiledPipeline is a pre-validated, pre-parsed transform pipeline optimized for repeated
// low-latency execution in hot loops without re-decoding specs or re-parsing expressions/pointers.
type CompiledPipeline struct {
	artifact    string
	ref         engine.Reference
	mode        string
	steps       []compiledStep
	paramDoc    any
	paramProv   map[string]engine.Provenance
	customFuncs map[string]expr.Func
	limits      Limits
}

// Compile validates and pre-compiles the root transform_pipeline in graph using built-in
// expression functions.
func Compile(graph engine.ResolvedGraph) (*CompiledPipeline, error) {
	return defaultRunner.Compile(graph)
}

// CompileNode validates and pre-compiles nodeRef inside graph using built-in
// expression functions.
func CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledPipeline, error) {
	return defaultRunner.CompileNode(graph, nodeRef)
}

// Compile validates and pre-compiles the root transform_pipeline in graph using r's
// registered expression functions.
func (r *Runner) Compile(graph engine.ResolvedGraph) (*CompiledPipeline, error) {
	return r.CompileNode(graph, graph.Root)
}

// CompileNode validates and pre-compiles nodeRef inside graph using r's registered
// expression functions.
func (r *Runner) CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledPipeline, error) {
	if r == nil {
		return nil, newError(CodeTransformInvalid, nodeRef.String(), "", "runner cannot be nil")
	}
	spec, paramDoc, paramProv, exprCache, err := r.loadAndValidatePipeline(graph, nodeRef)
	if err != nil {
		return nil, err
	}

	mode := spec.Mode
	if mode == "" {
		mode = ModeBuild
	}

	artifact := nodeRef.String()
	lim := r.currentLimits()
	cp := &CompiledPipeline{
		artifact:    artifact,
		ref:         nodeRef,
		mode:        mode,
		steps:       make([]compiledStep, len(spec.Steps)),
		paramDoc:    paramDoc,
		paramProv:   paramProv,
		customFuncs: r.clonedFuncs(),
		limits:      lim,
	}

	for i, s := range spec.Steps {
		cs, err := compileStep(artifact, fmt.Sprintf("/spec/steps/%d", i), s, paramDoc, paramProv, lim, exprCache)
		if err != nil {
			return nil, err
		}
		cp.steps[i] = cs
	}
	return cp, nil
}

func compileStep(artifact, prefix string, s Step, paramDoc any, paramProv map[string]engine.Provenance, lim Limits, exprCache map[string]*expr.Program) (compiledStep, error) {
	cs := compiledStep{
		id:            s.ID,
		op:            s.Op,
		fromOut:       s.Source == SourceOut,
		target:        s.Target,
		required:      s.Required,
		omitIfNull:    s.OmitIfNull,
		omitIfMissing: s.OmitIfMissing,
	}

	if s.When != "" {
		prog, err := lookupOrParseExpr(s.When, lim, exprCache)
		if err != nil {
			return compiledStep{}, err
		}
		cs.whenProg = prog
	}

	if s.From != "" {
		tokens, err := engine.ParsePointer(s.From)
		if err != nil {
			return compiledStep{}, wrapError(CodeTransformInvalid, artifact, prefix+"/from", "invalid from pointer", err)
		}
		cs.fromTokens = tokens
	}

	if s.Target != "" {
		tokens, err := engine.ParsePointer(s.Target)
		if err != nil {
			return compiledStep{}, wrapError(CodeTransformInvalid, artifact, prefix+"/target", "invalid target pointer", err)
		}
		cs.targetTokens = tokens
	}

	switch s.Op {
	case OpCopy:
		if len(bytes.TrimSpace(s.Default)) > 0 {
			val, err := engine.DecodeJSON(s.Default)
			if err != nil {
				return compiledStep{}, wrapError(CodeTransformInvalid, artifact, prefix+"/default", "failed to decode copy default", err)
			}
			cs.hasDefault = true
			cs.defaultVal = val
		}

	case OpSet:
		if len(bytes.TrimSpace(s.Value)) > 0 {
			val, err := engine.DecodeJSON(s.Value)
			if err != nil {
				return compiledStep{}, wrapError(CodeTransformInvalid, artifact, prefix+"/value", "failed to decode set value", err)
			}
			cs.hasValue = true
			cs.staticVal = val
		} else if s.Param != "" {
			val, prov, err := resolveStaticParam(artifact, prefix+"/param", s.Param, paramDoc, paramProv)
			if err != nil {
				return compiledStep{}, err
			}
			cs.paramSpecPath = "/spec" + s.Param
			cs.paramVal = val
			cs.paramProv = prov
		} else if s.Expr != "" {
			prog, err := lookupOrParseExpr(s.Expr, lim, exprCache)
			if err != nil {
				return compiledStep{}, err
			}
			cs.exprProg = prog
		}

	case OpProject:
		ct, err := compileTemplate(artifact, prefix+"/template", s.Template, paramDoc, paramProv, lim, exprCache)
		if err != nil {
			return compiledStep{}, err
		}
		cs.template = ct

	case OpMapArray:
		if s.Filter != "" {
			prog, err := lookupOrParseExpr(s.Filter, lim, exprCache)
			if err != nil {
				return compiledStep{}, err
			}
			cs.filterProg = prog
		}
		if s.ItemExpr != "" {
			prog, err := lookupOrParseExpr(s.ItemExpr, lim, exprCache)
			if err != nil {
				return compiledStep{}, err
			}
			cs.itemExprProg = prog
		} else {
			ct, err := compileTemplate(artifact, prefix+"/itemTemplate", s.ItemTemplate, paramDoc, paramProv, lim, exprCache)
			if err != nil {
				return compiledStep{}, err
			}
			cs.hasItemTmpl = true
			cs.itemTemplate = ct
		}
	}

	return cs, nil
}

func compileTemplate(artifact, pathPrefix string, val any, paramDoc any, paramProv map[string]engine.Provenance, lim Limits, exprCache map[string]*expr.Program) (compiledTemplate, error) {
	switch tv := val.(type) {
	case map[string]any:
		if exprRaw, hasExpr := tv["$expr"]; hasExpr {
			src, ok := exprRaw.(string)
			if !ok {
				return compiledTemplate{}, newError(CodeTransformInvalid, artifact, pathPrefix+"/$expr", "$expr value must be a string")
			}
			prog, err := lookupOrParseExpr(src, lim, exprCache)
			if err != nil {
				return compiledTemplate{}, err
			}
			return compiledTemplate{
				kind: tmplExpr,
				path: pathPrefix + "/$expr",
				prog: prog,
			}, nil
		}
		if paramRaw, hasParam := tv["$param"]; hasParam {
			ptr, ok := paramRaw.(string)
			if !ok {
				return compiledTemplate{}, newError(CodeTransformInvalid, artifact, pathPrefix+"/$param", "$param value must be a string pointer")
			}
			pVal, prov, err := resolveStaticParam(artifact, pathPrefix+"/$param", ptr, paramDoc, paramProv)
			if err != nil {
				return compiledTemplate{}, err
			}
			return compiledTemplate{
				kind:      tmplParam,
				path:      pathPrefix + "/$param",
				paramPath: "/spec" + ptr,
				paramVal:  pVal,
				paramProv: prov,
			}, nil
		}

		keys := make([]string, 0, len(tv))
		for k := range tv {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		fields := make([]compiledTemplateField, 0, len(keys))
		for _, k := range keys {
			sub, err := compileTemplate(artifact, engine.JoinPointer(pathPrefix, k), tv[k], paramDoc, paramProv, lim, exprCache)
			if err != nil {
				return compiledTemplate{}, err
			}
			fields = append(fields, compiledTemplateField{key: k, node: sub})
		}
		return compiledTemplate{
			kind:   tmplMap,
			path:   pathPrefix,
			fields: fields,
		}, nil

	case []any:
		elems := make([]compiledTemplate, len(tv))
		for i, item := range tv {
			sub, err := compileTemplate(artifact, fmt.Sprintf("%s/%d", pathPrefix, i), item, paramDoc, paramProv, lim, exprCache)
			if err != nil {
				return compiledTemplate{}, err
			}
			elems[i] = sub
		}
		return compiledTemplate{
			kind:  tmplArray,
			path:  pathPrefix,
			elems: elems,
		}, nil

	default:
		return compiledTemplate{
			kind:      tmplStatic,
			path:      pathPrefix,
			staticVal: val,
		}, nil
	}
}

func lookupOrParseExpr(src string, lim Limits, cache map[string]*expr.Program) (*expr.Program, error) {
	if cache != nil {
		if prog, ok := cache[src]; ok {
			return prog, nil
		}
	}
	return expr.ParseWithLimits(src, lim.ExprLimits)
}

func resolveStaticParam(artifact, errPath, ptr string, paramDoc any, paramProv map[string]engine.Provenance) (any, map[string]engine.Provenance, error) {
	val, found, err := engine.GetAtPointer(paramDoc, ptr)
	if err != nil {
		return nil, nil, wrapError(CodeTransformInvalid, artifact, errPath, "invalid parameter pointer", err)
	}
	if !found {
		return nil, nil, newError(CodeTransformParamNotFound, artifact, "/spec"+ptr, fmt.Sprintf("parameter path %q not found", ptr))
	}
	return val, collectParamProvenance("/spec"+ptr, paramProv), nil
}

func collectParamProvenance(specPath string, paramProv map[string]engine.Provenance) map[string]engine.Provenance {
	if len(paramProv) == 0 {
		return nil
	}
	if prov, ok := paramProv[specPath]; ok {
		return map[string]engine.Provenance{specPath: prov}
	}
	prefix := specPath + "/"
	var out map[string]engine.Provenance
	for p, prov := range paramProv {
		if strings.HasPrefix(p, prefix) {
			if out == nil {
				out = make(map[string]engine.Provenance)
			}
			out[p] = prov
		}
	}
	return out
}

// Execute runs cp against raw input JSON bytes.
func (cp *CompiledPipeline) Execute(inputJSON json.RawMessage) (Result, error) {
	if cp == nil {
		return Result{}, newError(CodeTransformInvalid, "", "", "compiled pipeline cannot be nil")
	}
	inputDoc, err := engine.DecodeJSONObject(inputJSON)
	if err != nil {
		return Result{}, wrapError(CodeTransformInvalid, cp.artifact, "/input", "transform input must be a JSON object", err)
	}
	return cp.ExecuteMap(inputDoc)
}

// ExecuteMap runs cp directly against an already-decoded Go map input without mutating input.
func (cp *CompiledPipeline) ExecuteMap(input map[string]any) (Result, error) {
	if cp == nil {
		return Result{}, newError(CodeTransformInvalid, "", "", "compiled pipeline cannot be nil")
	}
	if input == nil {
		return Result{}, newError(CodeTransformInvalid, cp.artifact, "/input", "transform input must be a non-nil map")
	}

	var out map[string]any
	if cp.mode == ModePatch {
		out = deepCloneMap(input)
	} else {
		out = make(map[string]any)
	}

	var paramProvOut map[string]engine.Provenance
	trace := make([]StepTrace, 0, len(cp.steps))

	for i, step := range cp.steps {
		stepPrefix := fmt.Sprintf("/spec/steps/%d", i)
		stepParamSet := make(map[string]bool)
		onParam := func(ptr string) {
			paramPath := "/spec" + ptr
			provs := collectParamProvenance(paramPath, cp.paramProv)
			if len(provs) == 0 {
				stepParamSet[paramPath] = true
				return
			}
			if paramProvOut == nil {
				paramProvOut = make(map[string]engine.Provenance)
			}
			for k, prov := range provs {
				stepParamSet[k] = true
				recordParamProv(k, prov, paramProvOut)
			}
		}

		if step.whenProg != nil {
			val, err := cp.evalProg(step.whenProg, stepPrefix+"/when", expr.Env{
				Input:         input,
				Params:        cp.paramDoc,
				Out:           out,
				OnParamAccess: onParam,
			})
			if err != nil {
				return Result{}, err
			}
			passed, ok := val.(bool)
			if !ok {
				return Result{}, newError(CodeTransformTypeMismatch, cp.artifact, stepPrefix+"/when", fmt.Sprintf("when expression must return boolean, got %T", val))
			}
			if !passed {
				trace = append(trace, StepTrace{
					StepID:     step.id,
					Op:         step.op,
					Target:     step.target,
					Applied:    false,
					Skipped:    true,
					ParamPaths: sortedSetKeys(stepParamSet),
				})
				continue
			}
		}

		st := StepTrace{
			StepID: step.id,
			Op:     step.op,
			Target: step.target,
		}

		switch step.op {
		case OpCopy:
			srcRoot := any(input)
			if step.fromOut {
				srcRoot = out
			}
			val, found := getAtTokens(srcRoot, step.fromTokens)
			if !found {
				if step.hasDefault {
					if err := setAtTokens(cp.artifact, stepPrefix+"/target", out, step.targetTokens, deepCloneJSON(step.defaultVal)); err != nil {
						return Result{}, err
					}
					st.Applied = true
				} else if step.required {
					return Result{}, newError(CodeTransformMissingInput, cp.artifact, stepPrefix+"/from", fmt.Sprintf("required source path %q not found", engine.FormatPointer(step.fromTokens...)))
				} else {
					st.Skipped = true
				}
			} else {
				if err := setAtTokens(cp.artifact, stepPrefix+"/target", out, step.targetTokens, deepCloneJSON(val)); err != nil {
					return Result{}, err
				}
				st.Applied = true
			}

		case OpSet:
			var val any
			switch {
			case step.hasValue:
				val = step.staticVal
			case step.paramSpecPath != "":
				val = step.paramVal
				if len(step.paramProv) == 0 {
					stepParamSet[step.paramSpecPath] = true
				} else {
					if paramProvOut == nil {
						paramProvOut = make(map[string]engine.Provenance)
					}
					for k, prov := range step.paramProv {
						stepParamSet[k] = true
						recordParamProv(k, prov, paramProvOut)
					}
				}
			case step.exprProg != nil:
				evalVal, err := cp.evalProg(step.exprProg, stepPrefix+"/expr", expr.Env{
					Input:         input,
					Params:        cp.paramDoc,
					Out:           out,
					OnParamAccess: onParam,
				})
				if err != nil {
					return Result{}, err
				}
				val = evalVal
			}
			if val == nil && step.omitIfNull {
				st.Skipped = true
			} else {
				if err := setAtTokens(cp.artifact, stepPrefix+"/target", out, step.targetTokens, deepCloneJSON(val)); err != nil {
					return Result{}, err
				}
				st.Applied = true
			}

		case OpRemove:
			deleted := deleteAtTokens(out, step.targetTokens)
			st.Applied = deleted
			st.Skipped = !deleted

		case OpProject:
			projected, err := cp.evalTemplate(step.template, input, out, nil, false, onParam, stepParamSet, &paramProvOut)
			if err != nil {
				return Result{}, err
			}
			if len(step.targetTokens) == 0 {
				obj, ok := projected.(map[string]any)
				if !ok {
					return Result{}, newError(CodeTransformTypeMismatch, cp.artifact, stepPrefix+"/template", fmt.Sprintf("root project template must evaluate to object, got %T", projected))
				}
				keys := make([]string, 0, len(obj))
				for k := range obj {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					out[k] = obj[k]
				}
			} else {
				if err := setAtTokens(cp.artifact, stepPrefix+"/target", out, step.targetTokens, projected); err != nil {
					return Result{}, err
				}
			}
			st.Applied = true

		case OpMapArray:
			srcRoot := any(input)
			if step.fromOut {
				srcRoot = out
			}
			rawArr, found := getAtTokens(srcRoot, step.fromTokens)
			if !found {
				if step.omitIfMissing {
					st.Skipped = true
					break
				}
				return Result{}, newError(CodeTransformMissingInput, cp.artifact, stepPrefix+"/from", fmt.Sprintf("source array path %q not found", engine.FormatPointer(step.fromTokens...)))
			}
			arr, ok := rawArr.([]any)
			if !ok {
				return Result{}, newError(CodeTransformTypeMismatch, cp.artifact, stepPrefix+"/from", fmt.Sprintf("map-array source must be array, got %T", rawArr))
			}
			if len(arr) > cp.limits.MaxArrayItems {
				return Result{}, newError(CodeTransformLimitExceeded, cp.artifact, stepPrefix+"/from", fmt.Sprintf("map-array input count %d exceeds max %d", len(arr), cp.limits.MaxArrayItems))
			}

			st.ItemsIn = len(arr)
			mapped := make([]any, 0, len(arr))
			for idx, item := range arr {
				itemEnv := expr.Env{
					Input:         input,
					Params:        cp.paramDoc,
					Out:           out,
					Item:          item,
					HasItem:       true,
					OnParamAccess: onParam,
				}
				if step.filterProg != nil {
					fVal, err := cp.evalProg(step.filterProg, fmt.Sprintf("%s/filter[%d]", stepPrefix, idx), itemEnv)
					if err != nil {
						return Result{}, err
					}
					keep, ok := fVal.(bool)
					if !ok {
						return Result{}, newError(CodeTransformTypeMismatch, cp.artifact, stepPrefix+"/filter", fmt.Sprintf("map-array filter must return boolean, got %T", fVal))
					}
					if !keep {
						continue
					}
				}
				var outItem any
				if step.hasItemTmpl {
					var err error
					outItem, err = cp.evalTemplate(step.itemTemplate, input, out, item, true, onParam, stepParamSet, &paramProvOut)
					if err != nil {
						return Result{}, err
					}
				} else {
					var err error
					outItem, err = cp.evalProg(step.itemExprProg, fmt.Sprintf("%s/itemExpr[%d]", stepPrefix, idx), itemEnv)
					if err != nil {
						return Result{}, err
					}
					outItem = deepCloneJSON(outItem)
				}
				mapped = append(mapped, outItem)
			}

			if err := setAtTokens(cp.artifact, stepPrefix+"/target", out, step.targetTokens, mapped); err != nil {
				return Result{}, err
			}
			st.ItemsOut = len(mapped)
			st.Applied = true
		}

		st.ParamPaths = sortedSetKeys(stepParamSet)
		trace = append(trace, st)
	}

	return Result{
		PipelineRef:         cp.ref,
		Mode:                cp.mode,
		Output:              out,
		ParameterProvenance: paramProvOut,
		Trace:               trace,
	}, nil
}

func (cp *CompiledPipeline) evalProg(prog *expr.Program, errPath string, env expr.Env) (any, error) {
	val, err := prog.EvalWithLimits(env, cp.customFuncs, cp.limits.ExprLimits)
	if err != nil {
		var engErr *engine.Error
		if errors.As(err, &engErr) {
			return nil, newError(engErr.Code, cp.artifact, errPath, engErr.Message)
		}
		return nil, wrapError(CodeTransformInvalid, cp.artifact, errPath, "failed to evaluate expression", err)
	}
	return val, nil
}

func (cp *CompiledPipeline) evalTemplate(
	tmpl compiledTemplate,
	input map[string]any,
	out map[string]any,
	item any,
	hasItem bool,
	onParam func(string),
	stepParamSet map[string]bool,
	paramProvOut *map[string]engine.Provenance,
) (any, error) {
	switch tmpl.kind {
	case tmplExpr:
		val, err := cp.evalProg(tmpl.prog, tmpl.path, expr.Env{
			Input:         input,
			Params:        cp.paramDoc,
			Out:           out,
			Item:          item,
			HasItem:       hasItem,
			OnParamAccess: onParam,
		})
		if err != nil {
			return nil, err
		}
		return deepCloneJSON(val), nil

	case tmplParam:
		if len(tmpl.paramProv) == 0 {
			stepParamSet[tmpl.paramPath] = true
		} else {
			if *paramProvOut == nil {
				*paramProvOut = make(map[string]engine.Provenance)
			}
			for k, prov := range tmpl.paramProv {
				stepParamSet[k] = true
				recordParamProv(k, prov, *paramProvOut)
			}
		}
		return deepCloneJSON(tmpl.paramVal), nil

	case tmplMap:
		res := make(map[string]any, len(tmpl.fields))
		for _, f := range tmpl.fields {
			v, err := cp.evalTemplate(f.node, input, out, item, hasItem, onParam, stepParamSet, paramProvOut)
			if err != nil {
				return nil, err
			}
			res[f.key] = v
		}
		return res, nil

	case tmplArray:
		res := make([]any, len(tmpl.elems))
		for i, el := range tmpl.elems {
			v, err := cp.evalTemplate(el, input, out, item, hasItem, onParam, stepParamSet, paramProvOut)
			if err != nil {
				return nil, err
			}
			res[i] = v
		}
		return res, nil

	default:
		return deepCloneJSON(tmpl.staticVal), nil
	}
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
			idx, ok := parseArrayIndex(tok, len(node))
			if !ok {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

func setAtTokens(artifact, errPath string, doc map[string]any, tokens []string, val any) error {
	if len(tokens) == 0 {
		return newError(CodeTransformInvalid, artifact, errPath, "target pointer cannot be root")
	}
	cur := doc
	for i := 0; i < len(tokens)-1; i++ {
		tok := tokens[i]
		next, exists := cur[tok]
		if !exists {
			child := make(map[string]any)
			cur[tok] = child
			cur = child
			continue
		}
		nextMap, ok := next.(map[string]any)
		if !ok {
			return newError(CodeTransformTypeMismatch, artifact, errPath, fmt.Sprintf("cannot traverse intermediate key %q of type %T when writing target", tok, next))
		}
		cur = nextMap
	}
	cur[tokens[len(tokens)-1]] = val
	return nil
}

func deleteAtTokens(doc map[string]any, tokens []string) bool {
	if len(tokens) == 0 || doc == nil {
		return false
	}
	cur := doc
	for i := 0; i < len(tokens)-1; i++ {
		next, exists := cur[tokens[i]]
		if !exists {
			return false
		}
		nextMap, ok := next.(map[string]any)
		if !ok {
			return false
		}
		cur = nextMap
	}
	last := tokens[len(tokens)-1]
	if _, exists := cur[last]; !exists {
		return false
	}
	delete(cur, last)
	return true
}

func parseArrayIndex(tok string, length int) (int, bool) {
	if tok == "" {
		return 0, false
	}
	if len(tok) > 1 && tok[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return 0, false
		}
	}
	idx, err := strconv.Atoi(tok)
	if err != nil || idx < 0 || idx >= length {
		return 0, false
	}
	return idx, true
}

func deepCloneMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = deepCloneJSON(v)
	}
	return out
}

func deepCloneJSON(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		return deepCloneMap(tv)
	case []any:
		cp := make([]any, len(tv))
		for i, item := range tv {
			cp[i] = deepCloneJSON(item)
		}
		return cp
	default:
		return v
	}
}

func recordParamProv(path string, src engine.Provenance, dst map[string]engine.Provenance) {
	if dst == nil {
		return
	}
	cp := src
	if src.Scope != nil {
		cp.Scope = make(engine.Scope, len(src.Scope))
		for k, v := range src.Scope {
			cp.Scope[k] = v
		}
	}
	dst[path] = cp
}

func sortedSetKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
