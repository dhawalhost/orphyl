package workflow

import (
	"bytes"
	"container/heap"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
	"github.com/dhawalhost/orphyl/template"
	"github.com/dhawalhost/orphyl/transform"
)

type tmplNodeKind int

const (
	tmplLiteral tmplNodeKind = iota
	tmplObject
	tmplArray
	tmplExpr
	tmplParam
)

type compiledTmpl struct {
	kind      tmplNodeKind
	path      string
	staticVal any
	fields    map[string]compiledTmpl
	fieldKeys []string
	elems     []compiledTmpl
	prog      *expr.Program
	paramPath string
	paramProv map[string]engine.Provenance
}

type compiledStep struct {
	spec           StepSpec
	whenProg       *expr.Program
	whenOpt        map[string]bool
	decisionTable  *decision.CompiledTable
	transformPipe  *transform.CompiledPipeline
	templateSpec   *template.CompiledTemplate
	inputExprProg  *expr.Program
	hasInputMap    bool
	inputMapTmpl   compiledTmpl
	setTmpl        compiledTmpl
	depIndices     []int
	targetRef      *engine.Reference
}

// CompiledWorkflow is a validated, topologically sorted, immutable workflow execution plan.
type CompiledWorkflow struct {
	artifact      string
	workflowRef   engine.Reference
	steps         []compiledStep
	order         []int
	executionIDs  []string
	hasOutput     bool
	outputTmpl    compiledTmpl
	paramDoc      any
	paramProv     map[string]engine.Provenance
	customFuncs   map[string]expr.Func
	customActions map[string]ActionFunc
	limits        Limits
}

// Compile compiles and validates the root workflow_spec Definition of graph.
func Compile(graph engine.ResolvedGraph) (*CompiledWorkflow, error) {
	return defaultEngine.Compile(graph)
}

// CompileNode compiles and validates nodeRef inside graph as a workflow_spec.
func CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledWorkflow, error) {
	return defaultEngine.CompileNode(graph, nodeRef)
}

// Compile compiles and validates the root workflow_spec Definition of graph using e.
func (e *Engine) Compile(graph engine.ResolvedGraph) (*CompiledWorkflow, error) {
	return e.CompileNode(graph, graph.Root)
}

// DecodeWorkflowSpec strictly decodes raw JSON into a WorkflowSpec preserving json.Number
// and rejecting unknown fields or trailing JSON tokens.
func DecodeWorkflowSpec(artifact string, raw json.RawMessage) (WorkflowSpec, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return WorkflowSpec{}, newError(CodeWorkflowInvalid, artifact, "/spec", "workflow spec cannot be empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()

	var spec WorkflowSpec
	if err := dec.Decode(&spec); err != nil {
		return WorkflowSpec{}, wrapError(CodeWorkflowInvalid, artifact, "/spec", "invalid workflow_spec payload", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return WorkflowSpec{}, newError(CodeWorkflowInvalid, artifact, "/spec", "unexpected trailing JSON content in workflow spec")
	}
	return spec, nil
}

// CompileNode compiles and validates nodeRef inside graph as a workflow_spec using e.
func (e *Engine) CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledWorkflow, error) {
	if e == nil {
		return nil, newError(CodeWorkflowInvalid, nodeRef.String(), "", "workflow engine cannot be nil")
	}
	artifact := nodeRef.String()
	node, ok := graph.Definitions[artifact]
	if !ok {
		return nil, newError(engine.CodeDefNotFound, artifact, "", fmt.Sprintf("workflow definition %q not found in resolved graph", artifact))
	}

	spec, err := DecodeWorkflowSpec(artifact, node.Definition.Spec)
	if err != nil {
		return nil, err
	}
	if len(spec.Steps) == 0 {
		return nil, newError(CodeWorkflowInvalid, artifact, "/spec/steps", "workflow must declare at least one step")
	}
	lim := e.currentLimits()
	if len(spec.Steps) > lim.MaxSteps {
		return nil, newError(CodeWorkflowLimitExceeded, artifact, "/spec/steps", fmt.Sprintf("workflow step count %d exceeds max %d", len(spec.Steps), lim.MaxSteps))
	}

	var paramDoc any
	var paramProv map[string]engine.Provenance
	if spec.Parameters != nil {
		paramKey := spec.Parameters.String()
		paramNode, exists := graph.Definitions[paramKey]
		if !exists {
			return nil, newError(CodeWorkflowParamNotFound, artifact, "/spec/parameters", fmt.Sprintf("parameter definition %q not found in resolved graph", paramKey))
		}
		paramDoc, err = engine.DecodeJSON(paramNode.Definition.Spec)
		if err != nil {
			return nil, wrapError(CodeWorkflowInvalid, paramKey, "/spec", "invalid workflow parameters payload", err)
		}
		paramProv = paramNode.Provenance
	}

	stepIndex := make(map[string]int, len(spec.Steps))
	for i, s := range spec.Steps {
		stepPath := fmt.Sprintf("/spec/steps/%d", i)
		id := strings.TrimSpace(s.ID)
		if id == "" || id != s.ID || strings.ContainsAny(s.ID, " \t\r\n/@~") {
			return nil, newError(CodeWorkflowInvalid, artifact, stepPath+"/id", fmt.Sprintf("step id %q must be non-empty without whitespace or '/', '@', '~'", s.ID))
		}
		if _, dup := stepIndex[s.ID]; dup {
			return nil, newError(CodeWorkflowInvalid, artifact, stepPath+"/id", fmt.Sprintf("duplicate step id %q", s.ID))
		}
		stepIndex[s.ID] = i
	}

	exprCache := make(map[string]*expr.Program)
	customFuncs := e.clonedFuncs()
	customActions := e.clonedActions()

	compiledSteps := make([]compiledStep, len(spec.Steps))
	inDegree := make([]int, len(spec.Steps))
	dependents := make([][]int, len(spec.Steps))

	for i, s := range spec.Steps {
		stepPath := fmt.Sprintf("/spec/steps/%d", i)
		cs := compiledStep{spec: s}

		if err := validateStepShape(artifact, stepPath, s); err != nil {
			return nil, err
		}

		if len(s.DependsOn) > 0 {
			seenDeps := make(map[string]bool, len(s.DependsOn))
			depIndices := make([]int, 0, len(s.DependsOn))
			for j, depID := range s.DependsOn {
				depPath := fmt.Sprintf("%s/dependsOn/%d", stepPath, j)
				if seenDeps[depID] {
					return nil, newError(CodeWorkflowInvalid, artifact, depPath, fmt.Sprintf("duplicate dependency %q", depID))
				}
				seenDeps[depID] = true
				depIdx, exists := stepIndex[depID]
				if !exists {
					return nil, newError(CodeWorkflowUnknownDependency, artifact, depPath, fmt.Sprintf("step %q depends on unknown step %q", s.ID, depID))
				}
				depIndices = append(depIndices, depIdx)
				dependents[depIdx] = append(dependents[depIdx], i)
				inDegree[i]++
			}
			cs.depIndices = depIndices
		}

		if s.When != "" {
			prog, err := compileCheckedExpr(artifact, stepPath+"/when", s.When, paramDoc, nil, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cs.whenProg = prog
			if optPtrs := prog.OptionalParamPointers(); len(optPtrs) > 0 {
				cs.whenOpt = make(map[string]bool, len(optPtrs))
				for _, p := range optPtrs {
					cs.whenOpt[p] = true
				}
			}
		}

		switch s.Type {
		case StepDecision:
			ct, err := e.decisionEval.CompileNode(graph, *s.DecisionRef)
			if err != nil {
				return nil, err
			}
			cs.decisionTable = ct
			refCopy := *s.DecisionRef
			cs.targetRef = &refCopy
		case StepTransform:
			cp, err := e.transformRun.CompileNode(graph, *s.TransformRef)
			if err != nil {
				return nil, err
			}
			cs.transformPipe = cp
			refCopy := *s.TransformRef
			cs.targetRef = &refCopy
		case StepTemplate:
			ct, err := e.templateRend.CompileNode(graph, *s.TemplateRef)
			if err != nil {
				return nil, err
			}
			cs.templateSpec = ct
			refCopy := *s.TemplateRef
			cs.targetRef = &refCopy
		}

		if s.InputExpr != "" {
			prog, err := compileCheckedExpr(artifact, stepPath+"/inputExpr", s.InputExpr, paramDoc, cs.whenOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cs.inputExprProg = prog
		}
		if s.InputMap != nil {
			tmpl, err := compileTmpl(artifact, stepPath+"/inputMap", s.InputMap, paramDoc, paramProv, cs.whenOpt, lim, 1, exprCache)
			if err != nil {
				return nil, err
			}
			cs.hasInputMap = true
			cs.inputMapTmpl = tmpl
		}
		if s.Type == StepSet {
			tmpl, err := compileTmpl(artifact, stepPath+"/set", s.Set, paramDoc, paramProv, cs.whenOpt, lim, 1, exprCache)
			if err != nil {
				return nil, err
			}
			cs.setTmpl = tmpl
		}

		compiledSteps[i] = cs
	}

	order, err := topoSortSteps(artifact, spec.Steps, inDegree, dependents)
	if err != nil {
		return nil, err
	}

	execIDs := make([]string, len(order))
	for i, idx := range order {
		execIDs[i] = spec.Steps[idx].ID
	}

	var hasOutput bool
	var outputTmpl compiledTmpl
	if spec.Output != nil {
		tmpl, err := compileTmpl(artifact, "/spec/output", spec.Output, paramDoc, paramProv, nil, lim, 1, exprCache)
		if err != nil {
			return nil, err
		}
		hasOutput = true
		outputTmpl = tmpl
	}

	return &CompiledWorkflow{
		artifact:      artifact,
		workflowRef:   nodeRef,
		steps:         compiledSteps,
		order:         order,
		executionIDs:  execIDs,
		hasOutput:     hasOutput,
		outputTmpl:    outputTmpl,
		paramDoc:      paramDoc,
		paramProv:     paramProv,
		customFuncs:   customFuncs,
		customActions: customActions,
		limits:        lim,
	}, nil
}

func validateStepShape(artifact, stepPath string, s StepSpec) error {
	if s.InputExpr != "" && s.InputMap != nil {
		return newError(CodeWorkflowInvalid, artifact, stepPath, "step cannot specify both inputExpr and inputMap")
	}

	switch s.Type {
	case StepDecision:
		if s.DecisionRef == nil {
			return newError(CodeWorkflowInvalid, artifact, stepPath+"/decisionRef", "decision step requires decisionRef")
		}
		if s.TransformRef != nil || s.TemplateRef != nil || s.Action != "" || s.Set != nil {
			return newError(CodeWorkflowInvalid, artifact, stepPath, "decision step cannot specify transformRef, templateRef, action, or set")
		}
	case StepTransform:
		if s.TransformRef == nil {
			return newError(CodeWorkflowInvalid, artifact, stepPath+"/transformRef", "transform step requires transformRef")
		}
		if s.DecisionRef != nil || s.TemplateRef != nil || s.Action != "" || s.Set != nil {
			return newError(CodeWorkflowInvalid, artifact, stepPath, "transform step cannot specify decisionRef, templateRef, action, or set")
		}
	case StepTemplate:
		if s.TemplateRef == nil {
			return newError(CodeWorkflowInvalid, artifact, stepPath+"/templateRef", "template step requires templateRef")
		}
		if s.DecisionRef != nil || s.TransformRef != nil || s.Action != "" || s.Set != nil {
			return newError(CodeWorkflowInvalid, artifact, stepPath, "template step cannot specify decisionRef, transformRef, action, or set")
		}
	case StepAction:
		if !validateActionName(s.Action) {
			return newError(CodeWorkflowInvalid, artifact, stepPath+"/action", fmt.Sprintf("action step requires valid non-empty action name without whitespace or '/', '@', '(', ')': %q", s.Action))
		}
		if s.DecisionRef != nil || s.TransformRef != nil || s.TemplateRef != nil || s.Set != nil {
			return newError(CodeWorkflowInvalid, artifact, stepPath, "action step cannot specify decisionRef, transformRef, templateRef, or set")
		}
	case StepSet:
		if len(s.Set) == 0 {
			return newError(CodeWorkflowInvalid, artifact, stepPath+"/set", "set step requires a non-empty set object")
		}
		if s.DecisionRef != nil || s.TransformRef != nil || s.TemplateRef != nil || s.Action != "" || s.InputExpr != "" || s.InputMap != nil {
			return newError(CodeWorkflowInvalid, artifact, stepPath, "set step cannot specify decisionRef, transformRef, templateRef, action, inputExpr, or inputMap")
		}
	default:
		return newError(CodeWorkflowInvalid, artifact, stepPath+"/type", fmt.Sprintf("unsupported workflow step type %q", s.Type))
	}

	return nil
}

func compileCheckedExpr(
	artifact string,
	errPath string,
	src string,
	paramDoc any,
	whenOpt map[string]bool,
	exprLimits expr.Limits,
	cache map[string]*expr.Program,
) (*expr.Program, error) {
	prog, err := lookupOrParseExpr(src, exprLimits, cache)
	if err != nil {
		var ee *engine.Error
		if errors.As(err, &ee) && ee.Code == expr.CodeExprLimitExceeded {
			return nil, wrapError(ee.Code, artifact, errPath, ee.Message, err)
		}
		return nil, wrapError(CodeWorkflowInvalid, artifact, errPath, fmt.Sprintf("invalid expression %q", src), err)
	}
	for _, ptr := range prog.RequiredParamPointers() {
		if whenOpt[ptr] {
			continue
		}
		if _, found, err := getParamAtPointer(paramDoc, ptr); err != nil {
			return nil, wrapError(CodeWorkflowInvalid, artifact, errPath, fmt.Sprintf("invalid parameter pointer %q", ptr), err)
		} else if !found {
			return nil, newError(CodeWorkflowParamNotFound, artifact, "/spec"+ptr, fmt.Sprintf("parameter path %q not found", ptr))
		}
	}
	return prog, nil
}

func lookupOrParseExpr(src string, exprLimits expr.Limits, cache map[string]*expr.Program) (*expr.Program, error) {
	if cache != nil {
		if prog, ok := cache[src]; ok {
			return prog, nil
		}
	}
	prog, err := expr.ParseWithLimits(src, exprLimits)
	if err != nil {
		return nil, err
	}
	if cache != nil {
		cache[src] = prog
	}
	return prog, nil
}

func getParamAtPointer(paramDoc any, ptr string) (any, bool, error) {
	if err := engine.ValidatePointer(ptr); err != nil {
		return nil, false, err
	}
	if paramDoc == nil {
		return nil, false, nil
	}
	return engine.GetAtPointer(paramDoc, ptr)
}

func compileTmpl(
	artifact string,
	pathPrefix string,
	val any,
	paramDoc any,
	paramProv map[string]engine.Provenance,
	whenOpt map[string]bool,
	lim Limits,
	depth int,
	exprCache map[string]*expr.Program,
) (compiledTmpl, error) {
	if depth > lim.MaxTemplateDepth {
		return compiledTmpl{}, newError(CodeWorkflowLimitExceeded, artifact, pathPrefix, fmt.Sprintf("workflow template nesting depth %d exceeds max %d", depth, lim.MaxTemplateDepth))
	}
	switch tv := val.(type) {
	case map[string]any:
		if exprRaw, hasExpr := tv["$expr"]; hasExpr {
			if len(tv) != 1 {
				return compiledTmpl{}, newError(CodeWorkflowInvalid, artifact, pathPrefix, "$expr object must not contain sibling keys")
			}
			src, ok := exprRaw.(string)
			if !ok || strings.TrimSpace(src) == "" {
				return compiledTmpl{}, newError(CodeWorkflowInvalid, artifact, pathPrefix+"/$expr", "$expr value must be a non-empty string")
			}
			prog, err := compileCheckedExpr(artifact, pathPrefix+"/$expr", src, paramDoc, whenOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return compiledTmpl{}, err
			}
			return compiledTmpl{
				kind: tmplExpr,
				path: pathPrefix + "/$expr",
				prog: prog,
			}, nil
		}
		if paramRaw, hasParam := tv["$param"]; hasParam {
			if len(tv) != 1 {
				return compiledTmpl{}, newError(CodeWorkflowInvalid, artifact, pathPrefix, "$param object must not contain sibling keys")
			}
			ptr, ok := paramRaw.(string)
			if !ok {
				return compiledTmpl{}, newError(CodeWorkflowInvalid, artifact, pathPrefix+"/$param", "$param value must be a string pointer")
			}
			pVal, found, err := getParamAtPointer(paramDoc, ptr)
			if err != nil {
				return compiledTmpl{}, wrapError(CodeWorkflowInvalid, artifact, pathPrefix+"/$param", "invalid parameter pointer", err)
			}
			if !found {
				return compiledTmpl{}, newError(CodeWorkflowParamNotFound, artifact, "/spec"+ptr, fmt.Sprintf("parameter path %q not found", ptr))
			}
			return compiledTmpl{
				kind:      tmplParam,
				path:      pathPrefix + "/$param",
				staticVal: deepCloneAny(pVal),
				paramPath: "/spec" + ptr,
				paramProv: collectParamProvenance("/spec"+ptr, paramProv),
			}, nil
		}
		fields := make(map[string]compiledTmpl, len(tv))
		keys := make([]string, 0, len(tv))
		for k := range tv {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			child, err := compileTmpl(artifact, engine.JoinPointer(pathPrefix, k), tv[k], paramDoc, paramProv, whenOpt, lim, depth+1, exprCache)
			if err != nil {
				return compiledTmpl{}, err
			}
			fields[k] = child
		}
		return compiledTmpl{
			kind:      tmplObject,
			path:      pathPrefix,
			fields:    fields,
			fieldKeys: keys,
		}, nil

	case []any:
		elems := make([]compiledTmpl, len(tv))
		for i, el := range tv {
			child, err := compileTmpl(artifact, fmt.Sprintf("%s/%d", pathPrefix, i), el, paramDoc, paramProv, whenOpt, lim, depth+1, exprCache)
			if err != nil {
				return compiledTmpl{}, err
			}
			elems[i] = child
		}
		return compiledTmpl{
			kind:  tmplArray,
			path:  pathPrefix,
			elems: elems,
		}, nil

	default:
		return compiledTmpl{
			kind:      tmplLiteral,
			path:      pathPrefix,
			staticVal: val,
		}, nil
	}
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

func recordParamProv(specPath string, prov engine.Provenance, dst map[string]engine.Provenance) {
	if _, exists := dst[specPath]; exists {
		return
	}
	dst[specPath] = prov
}

func mergeProvenance(dst map[string]engine.Provenance, src map[string]engine.Provenance) map[string]engine.Provenance {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string]engine.Provenance, len(src))
	}
	for k, v := range src {
		recordParamProv(k, v, dst)
	}
	return dst
}

type intMinHeap []int

func (h intMinHeap) Len() int           { return len(h) }
func (h intMinHeap) Less(i, j int) bool { return h[i] < h[j] }
func (h intMinHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *intMinHeap) Push(x any)        { *h = append(*h, x.(int)) }
func (h *intMinHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

func topoSortSteps(artifact string, steps []StepSpec, inDegree []int, dependents [][]int) ([]int, error) {
	ready := &intMinHeap{}
	heap.Init(ready)
	for i, deg := range inDegree {
		if deg == 0 {
			heap.Push(ready, i)
		}
	}

	order := make([]int, 0, len(steps))
	for ready.Len() > 0 {
		u := heap.Pop(ready).(int)
		order = append(order, u)
		for _, v := range dependents[u] {
			inDegree[v]--
			if inDegree[v] == 0 {
				heap.Push(ready, v)
			}
		}
	}

	if len(order) != len(steps) {
		return nil, newError(CodeWorkflowCycleDetected, artifact, "/spec/steps", fmt.Sprintf("workflow %q contains a dependency cycle", artifact))
	}
	return order, nil
}

// ExecutionOrder returns a copy of the pre-computed topological step ID order.
func (cw *CompiledWorkflow) ExecutionOrder() []string {
	if cw == nil || len(cw.executionIDs) == 0 {
		return nil
	}
	out := make([]string, len(cw.executionIDs))
	copy(out, cw.executionIDs)
	return out
}

// Run executes cw against raw JSON object bytes using default RunOptions.
func (cw *CompiledWorkflow) Run(ctx context.Context, inputJSON json.RawMessage) (Result, error) {
	return cw.RunWithOptions(ctx, inputJSON, RunOptions{})
}

// RunWithOptions executes cw against raw JSON object bytes with caller-supplied RunOptions.
func (cw *CompiledWorkflow) RunWithOptions(ctx context.Context, inputJSON json.RawMessage, opts RunOptions) (Result, error) {
	if cw == nil {
		return Result{}, newError(CodeWorkflowInvalid, "", "", "compiled workflow cannot be nil")
	}
	inputDoc, err := engine.DecodeJSONObject(inputJSON)
	if err != nil {
		return Result{}, wrapError(CodeWorkflowInvalid, cw.artifact, "/input", "workflow input must be a JSON object", err)
	}
	return cw.RunMapWithOptions(ctx, inputDoc, opts)
}

// RunMap executes cw directly against an already-decoded Go map input without mutating input.
func (cw *CompiledWorkflow) RunMap(ctx context.Context, input map[string]any) (Result, error) {
	return cw.RunMapWithOptions(ctx, input, RunOptions{})
}

// RunMapWithOptions executes cw directly against an already-decoded Go map input with RunOptions.
func (cw *CompiledWorkflow) RunMapWithOptions(ctx context.Context, input map[string]any, opts RunOptions) (Result, error) {
	if cw == nil {
		return Result{}, newError(CodeWorkflowInvalid, "", "", "compiled workflow cannot be nil")
	}
	if input == nil {
		return Result{}, newError(CodeWorkflowInvalid, cw.artifact, "/input", "workflow input must be a non-nil map")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	stepOutputs := make(map[string]any, len(cw.steps))
	stepResults := make(map[string]StepResult, len(cw.steps))
	var workflowProv map[string]engine.Provenance

	for _, stepIdx := range cw.order {
		if err := ctx.Err(); err != nil {
			return Result{}, wrapError(CodeWorkflowActionFailed, cw.artifact, "/spec/steps", "workflow execution cancelled", err)
		}

		cs := cw.steps[stepIdx]
		s := cs.spec
		stepPath := fmt.Sprintf("/spec/steps/%d", stepIdx)

		var stepProv map[string]engine.Provenance
		onParam := func(ptr string) {
			paramPath := "/spec" + ptr
			provs := collectParamProvenance(paramPath, cw.paramProv)
			if len(provs) == 0 {
				return
			}
			stepProv = mergeProvenance(stepProv, provs)
			workflowProv = mergeProvenance(workflowProv, provs)
		}

		env := expr.Env{
			Input:         input,
			Params:        cw.paramDoc,
			Out:           stepOutputs,
			OnParamAccess: onParam,
		}

		depSkipped := false
		if !s.RunOnSkippedDep {
			for _, depIdx := range cs.depIndices {
				depID := cw.steps[depIdx].spec.ID
				if stepResults[depID].Status == StatusSkipped {
					depSkipped = true
					break
				}
			}
		}

		if depSkipped {
			sr := StepResult{
				ID:         s.ID,
				Type:       s.Type,
				Status:     StatusSkipped,
				SkipReason: SkipReasonDependencySkipped,
				TargetRef:  cloneRef(cs.targetRef),
				Action:     s.Action,
			}
			stepResults[s.ID] = sr
			stepOutputs[s.ID] = map[string]any{
				"status":     StatusSkipped,
				"type":       s.Type,
				"skipReason": SkipReasonDependencySkipped,
			}
			continue
		}

		if cs.whenProg != nil {
			condVal, err := evalExpr(cs.whenProg, env, cw.customFuncs, cw.limits.ExprLimits, cw.artifact, stepPath+"/when")
			if err != nil {
				return Result{}, err
			}
			condBool, ok := condVal.(bool)
			if !ok {
				return Result{}, newError(CodeWorkflowInvalid, cw.artifact, stepPath+"/when", fmt.Sprintf("when expression must evaluate to boolean, got %T", condVal))
			}
			if !condBool {
				sr := StepResult{
					ID:                  s.ID,
					Type:                s.Type,
					Status:              StatusSkipped,
					SkipReason:          SkipReasonWhenFalse,
					TargetRef:           cloneRef(cs.targetRef),
					Action:              s.Action,
					ParameterProvenance: stepProv,
				}
				stepResults[s.ID] = sr
				stepOutputs[s.ID] = map[string]any{
					"status":     StatusSkipped,
					"type":       s.Type,
					"skipReason": SkipReasonWhenFalse,
				}
				continue
			}
		}

		if s.Type == StepSet {
			val, evalProv, err := evalTmpl(cs.setTmpl, env, cw.customFuncs, cw.limits.ExprLimits, cw.artifact)
			if err != nil {
				return Result{}, err
			}
			stepProv = mergeProvenance(stepProv, evalProv)
			workflowProv = mergeProvenance(workflowProv, evalProv)
			sr := StepResult{
				ID:                  s.ID,
				Type:                s.Type,
				Status:              StatusCompleted,
				Output:              val,
				ParameterProvenance: stepProv,
			}
			stepResults[s.ID] = sr
			stepOutputs[s.ID] = map[string]any{
				"status": StatusCompleted,
				"type":   s.Type,
				"output": val,
			}
			continue
		}

		stepInput, inputProv, err := buildStepInput(cs, stepPath, input, env, cw.customFuncs, cw.limits.ExprLimits, cw.artifact)
		if err != nil {
			return Result{}, err
		}
		stepProv = mergeProvenance(stepProv, inputProv)
		workflowProv = mergeProvenance(workflowProv, inputProv)

		switch s.Type {
		case StepDecision:
			dRes, err := cs.decisionTable.EvaluateMap(stepInput)
			if err != nil {
				return Result{}, err
			}
			sr := StepResult{
				ID:                  s.ID,
				Type:                s.Type,
				Status:              StatusCompleted,
				TargetRef:           cloneRef(cs.targetRef),
				Output:              deepCloneMap(dRes.Output),
				ParameterProvenance: mergeProvenance(nil, dRes.ParameterProvenance),
			}
			stepResults[s.ID] = sr
			stepOutputs[s.ID] = map[string]any{
				"status":         StatusCompleted,
				"type":           s.Type,
				"matched":        dRes.Matched,
				"usedDefault":    dRes.UsedDefault,
				"matchedRuleIds": toAnySlice(dRes.MatchedRuleIDs),
				"output":         deepCloneMap(dRes.Output),
				"outputs":        toAnyMapsSlice(dRes.Outputs),
			}

		case StepTransform:
			tRes, err := cs.transformPipe.ExecuteMap(stepInput)
			if err != nil {
				return Result{}, err
			}
			clonedOut := deepCloneMap(tRes.Output)
			sr := StepResult{
				ID:                  s.ID,
				Type:                s.Type,
				Status:              StatusCompleted,
				TargetRef:           cloneRef(cs.targetRef),
				Output:              clonedOut,
				ParameterProvenance: mergeProvenance(nil, tRes.ParameterProvenance),
			}
			stepResults[s.ID] = sr
			stepOutputs[s.ID] = map[string]any{
				"status": StatusCompleted,
				"type":   s.Type,
				"mode":   tRes.Mode,
				"output": clonedOut,
			}

		case StepTemplate:
			rRes, err := cs.templateSpec.RenderMap(stepInput)
			if err != nil {
				return Result{}, err
			}
			tplOut := map[string]any{
				"format": rRes.Format,
			}
			if len(rRes.Parts) == 0 || rRes.Rendered != "" {
				tplOut["rendered"] = rRes.Rendered
			}
			if len(rRes.Parts) > 0 {
				tplOut["parts"] = toAnyStringMap(rRes.Parts)
			}
			sr := StepResult{
				ID:                  s.ID,
				Type:                s.Type,
				Status:              StatusCompleted,
				TargetRef:           cloneRef(cs.targetRef),
				Output:              tplOut,
				SlotProvenance:      mergeProvenance(nil, rRes.SlotProvenance),
				ParameterProvenance: mergeProvenance(nil, rRes.ParameterProvenance),
			}
			stepResults[s.ID] = sr
			stepOutputs[s.ID] = map[string]any{
				"status": StatusCompleted,
				"type":   s.Type,
				"output": tplOut,
			}

		case StepAction:
			if opts.DryRun {
				sr := StepResult{
					ID:                  s.ID,
					Type:                s.Type,
					Status:              StatusDryRun,
					Action:              s.Action,
					Output:              stepInput,
					ParameterProvenance: stepProv,
				}
				stepResults[s.ID] = sr
				stepOutputs[s.ID] = map[string]any{
					"status": StatusDryRun,
					"type":   s.Type,
					"action": s.Action,
					"output": stepInput,
				}
				continue
			}

			fn, ok := cw.customActions[s.Action]
			if !ok {
				return Result{}, newError(CodeWorkflowUnknownAction, cw.artifact, stepPath+"/action", fmt.Sprintf("action %q is not registered", s.Action))
			}
			actOut, err := fn(ctx, stepInput, deepCloneAny(cw.paramDoc))
			if err != nil {
				var ee *engine.Error
				if errors.As(err, &ee) {
					return Result{}, err
				}
				return Result{}, wrapError(CodeWorkflowActionFailed, cw.artifact, stepPath+"/action", fmt.Sprintf("action %q failed", s.Action), err)
			}
			normalizedOut := deepCloneAny(actOut)
			sr := StepResult{
				ID:                  s.ID,
				Type:                s.Type,
				Status:              StatusCompleted,
				Action:              s.Action,
				Output:              normalizedOut,
				ParameterProvenance: stepProv,
			}
			stepResults[s.ID] = sr
			stepOutputs[s.ID] = map[string]any{
				"status": StatusCompleted,
				"type":   s.Type,
				"action": s.Action,
				"output": normalizedOut,
			}
		}
	}

	var finalOutput map[string]any
	if cw.hasOutput {
		outEnv := expr.Env{
			Input:  input,
			Params: cw.paramDoc,
			Out:    stepOutputs,
			OnParamAccess: func(ptr string) {
				paramPath := "/spec" + ptr
				provs := collectParamProvenance(paramPath, cw.paramProv)
				if len(provs) == 0 {
					return
				}
				workflowProv = mergeProvenance(workflowProv, provs)
			},
		}
		evaluated, evalProv, err := evalTmpl(cw.outputTmpl, outEnv, cw.customFuncs, cw.limits.ExprLimits, cw.artifact)
		if err != nil {
			return Result{}, err
		}
		workflowProv = mergeProvenance(workflowProv, evalProv)
		if m, ok := evaluated.(map[string]any); ok {
			finalOutput = m
		}
	} else if len(cw.order) > 0 {
		lastID := cw.executionIDs[len(cw.executionIDs)-1]
		lastStep := stepResults[lastID]
		if lastStep.Status != StatusSkipped && lastStep.Output != nil {
			if m, ok := lastStep.Output.(map[string]any); ok {
				finalOutput = deepCloneMap(m)
			} else {
				finalOutput = map[string]any{"output": deepCloneAny(lastStep.Output)}
			}
		}
	}

	return Result{
		WorkflowRef:         cw.workflowRef,
		ExecutionOrder:      cw.ExecutionOrder(),
		Steps:               stepResults,
		Output:              finalOutput,
		DryRun:              opts.DryRun,
		ParameterProvenance: workflowProv,
	}, nil
}

func buildStepInput(
	cs compiledStep,
	stepPath string,
	workflowInput map[string]any,
	env expr.Env,
	custom map[string]expr.Func,
	exprLimits expr.Limits,
	artifact string,
) (map[string]any, map[string]engine.Provenance, error) {
	if cs.inputExprProg != nil {
		val, err := evalExpr(cs.inputExprProg, env, custom, exprLimits, artifact, stepPath+"/inputExpr")
		if err != nil {
			return nil, nil, err
		}
		m, ok := val.(map[string]any)
		if !ok {
			return nil, nil, newError(CodeWorkflowInvalid, artifact, stepPath+"/inputExpr", fmt.Sprintf("step inputExpr must evaluate to object, got %T", val))
		}
		return deepCloneMap(m), nil, nil
	}
	if cs.hasInputMap {
		val, prov, err := evalTmpl(cs.inputMapTmpl, env, custom, exprLimits, artifact)
		if err != nil {
			return nil, nil, err
		}
		m, ok := val.(map[string]any)
		if !ok {
			return nil, nil, newError(CodeWorkflowInvalid, artifact, stepPath+"/inputMap", fmt.Sprintf("step inputMap must evaluate to object, got %T", val))
		}
		return m, prov, nil
	}
	return deepCloneMap(workflowInput), nil, nil
}

func evalExpr(
	prog *expr.Program,
	env expr.Env,
	custom map[string]expr.Func,
	exprLimits expr.Limits,
	artifact string,
	errPath string,
) (any, error) {
	val, err := prog.EvalWithLimits(env, custom, exprLimits)
	if err != nil {
		var ee *engine.Error
		if errors.As(err, &ee) {
			return nil, wrapError(ee.Code, artifact, errPath, ee.Message, err)
		}
		return nil, wrapError(expr.CodeExprEval, artifact, errPath, "expression evaluation failed", err)
	}
	return val, nil
}

func evalTmpl(
	tmpl compiledTmpl,
	env expr.Env,
	custom map[string]expr.Func,
	exprLimits expr.Limits,
	artifact string,
) (any, map[string]engine.Provenance, error) {
	switch tmpl.kind {
	case tmplLiteral:
		return deepCloneAny(tmpl.staticVal), nil, nil

	case tmplParam:
		return deepCloneAny(tmpl.staticVal), tmpl.paramProv, nil

	case tmplExpr:
		val, err := evalExpr(tmpl.prog, env, custom, exprLimits, artifact, tmpl.path)
		if err != nil {
			return nil, nil, err
		}
		return deepCloneAny(val), nil, nil

	case tmplObject:
		out := make(map[string]any, len(tmpl.fields))
		var provOut map[string]engine.Provenance
		for _, k := range tmpl.fieldKeys {
			v, childProv, err := evalTmpl(tmpl.fields[k], env, custom, exprLimits, artifact)
			if err != nil {
				return nil, nil, err
			}
			out[k] = v
			provOut = mergeProvenance(provOut, childProv)
		}
		return out, provOut, nil

	case tmplArray:
		out := make([]any, len(tmpl.elems))
		var provOut map[string]engine.Provenance
		for i, el := range tmpl.elems {
			v, childProv, err := evalTmpl(el, env, custom, exprLimits, artifact)
			if err != nil {
				return nil, nil, err
			}
			out[i] = v
			provOut = mergeProvenance(provOut, childProv)
		}
		return out, provOut, nil

	default:
		return nil, nil, newError(CodeWorkflowInvalid, artifact, tmpl.path, "unknown compiled template kind")
	}
}

func cloneRef(r *engine.Reference) *engine.Reference {
	if r == nil {
		return nil
	}
	cp := *r
	return &cp
}

func toAnySlice(in []string) []any {
	if len(in) == 0 {
		return []any{}
	}
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

func toAnyMapsSlice(in []map[string]any) []any {
	if len(in) == 0 {
		return []any{}
	}
	out := make([]any, len(in))
	for i, m := range in {
		out[i] = deepCloneMap(m)
	}
	return out
}

func toAnyStringMap(in map[string]string) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func deepCloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = deepCloneAny(v)
	}
	return out
}

func deepCloneAny(v any) any {
	switch cur := v.(type) {
	case map[string]any:
		return deepCloneMap(cur)
	case map[string]string:
		return toAnyStringMap(cur)
	case []any:
		out := make([]any, len(cur))
		for i, el := range cur {
			out[i] = deepCloneAny(el)
		}
		return out
	case []string:
		return toAnySlice(cur)
	default:
		return cur
	}
}
