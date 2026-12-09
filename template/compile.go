package template

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

type compiledPart struct {
	name  string
	path  string
	nodes []tNode
}

// CompiledTemplate is a pre-validated, pre-parsed template ready for repeated
// low-latency deterministic rendering without re-decoding specs or re-parsing blocks/expressions.
type CompiledTemplate struct {
	artifact    string
	ref         engine.Reference
	format      string
	hasBody     bool
	bodyNodes   []tNode
	parts       []compiledPart
	slots       map[string]string
	slotProv    map[string]engine.Provenance
	paramDoc    any
	paramProv   map[string]engine.Provenance
	customFuncs map[string]expr.Func
	limits      Limits
}

// Compile validates and pre-compiles the root template_spec in graph using built-in
// expression functions.
func Compile(graph engine.ResolvedGraph) (*CompiledTemplate, error) {
	return defaultRenderer.Compile(graph)
}

// CompileNode validates and pre-compiles nodeRef inside graph using built-in
// expression functions.
func CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledTemplate, error) {
	return defaultRenderer.CompileNode(graph, nodeRef)
}

// Compile validates and pre-compiles the root template_spec in graph using r's
// registered expression functions.
func (r *Renderer) Compile(graph engine.ResolvedGraph) (*CompiledTemplate, error) {
	return r.CompileNode(graph, graph.Root)
}

// CompileNode validates and pre-compiles nodeRef inside graph using r's registered
// expression functions.
func (r *Renderer) CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledTemplate, error) {
	if r == nil {
		return nil, newError(CodeTemplateInvalid, nodeRef.String(), "", "renderer cannot be nil")
	}
	parsed, tmplProv, paramDoc, paramProv, err := r.loadAndValidateTemplate(graph, nodeRef)
	if err != nil {
		return nil, err
	}

	format := parsed.spec.Format
	if format == "" {
		format = FormatPlain
	}

	artifact := nodeRef.String()
	slotsCopy := make(map[string]string, len(parsed.spec.Slots))
	for k, v := range parsed.spec.Slots {
		slotsCopy[k] = v
	}

	slotProv := make(map[string]engine.Provenance)
	for p, prov := range tmplProv {
		if strings.HasPrefix(p, "/spec/slots/") {
			slotProv[p] = prov
		}
	}

	return &CompiledTemplate{
		artifact:    artifact,
		ref:         nodeRef,
		format:      format,
		hasBody:     parsed.hasBody,
		bodyNodes:   parsed.bodyNodes,
		parts:       parsed.parts,
		slots:       slotsCopy,
		slotProv:    slotProv,
		paramDoc:    paramDoc,
		paramProv:   paramProv,
		customFuncs: r.clonedFuncs(),
		limits:      r.currentLimits(),
	}, nil
}

// Render executes ct against raw input JSON bytes.
func (ct *CompiledTemplate) Render(inputJSON json.RawMessage) (Result, error) {
	if ct == nil {
		return Result{}, newError(CodeTemplateInvalid, "", "", "compiled template cannot be nil")
	}
	inputDoc, err := engine.DecodeJSONObject(inputJSON)
	if err != nil {
		return Result{}, wrapError(CodeTemplateInvalid, ct.artifact, "/input", "template input must be a JSON object", err)
	}
	return ct.RenderMap(inputDoc)
}

// RenderMap executes ct directly against an already-decoded Go map input without mutating input.
func (ct *CompiledTemplate) RenderMap(input map[string]any) (Result, error) {
	if ct == nil {
		return Result{}, newError(CodeTemplateInvalid, "", "", "compiled template cannot be nil")
	}
	if input == nil {
		return Result{}, newError(CodeTemplateInvalid, ct.artifact, "/input", "template input must be a non-nil map")
	}

	var slotProvOut map[string]engine.Provenance
	var paramProvOut map[string]engine.Provenance

	recordSlot := func(name string) (string, error) {
		val, ok := ct.slots[name]
		if !ok {
			return "", newError(CodeTemplateSlotNotFound, ct.artifact, "/spec/slots", fmt.Sprintf("slot %q not found", name))
		}
		provPath := engine.JoinPointer("/spec/slots", name)
		if prov, exists := ct.slotProv[provPath]; exists {
			if slotProvOut == nil {
				slotProvOut = make(map[string]engine.Provenance)
			}
			recordProvenance(provPath, prov, slotProvOut)
		}
		return val, nil
	}

	onParam := func(ptr string) {
		paramPath := "/spec" + ptr
		provs := collectParamProvenance(paramPath, ct.paramProv)
		if len(provs) == 0 {
			return
		}
		if paramProvOut == nil {
			paramProvOut = make(map[string]engine.Provenance)
		}
		for k, prov := range provs {
			recordProvenance(k, prov, paramProvOut)
		}
	}

	funcs := make(map[string]expr.Func, len(ct.customFuncs)+1)
	for k, fn := range ct.customFuncs {
		funcs[k] = fn
	}
	funcs["slot"] = func(args []any) (any, error) {
		if len(args) != 1 {
			return nil, newError(expr.CodeExprEval, "", "", fmt.Sprintf("slot() expects 1 string argument, got %d", len(args)))
		}
		name, ok := args[0].(string)
		if !ok {
			return nil, newError(expr.CodeExprTypeMismatch, "", "", fmt.Sprintf("slot() expects string argument, got %T", args[0]))
		}
		return recordSlot(name)
	}

	res := Result{
		TemplateRef: ct.ref,
		Format:      ct.format,
	}

	budget := &renderBudget{limits: ct.limits}

	if ct.hasBody {
		var buf strings.Builder
		if err := ct.renderNodes(&buf, "/spec/body", ct.bodyNodes, input, nil, false, funcs, onParam, recordSlot, budget); err != nil {
			return Result{}, err
		}
		res.Rendered = buf.String()
	}

	if len(ct.parts) > 0 {
		outParts := make(map[string]string, len(ct.parts))
		for _, p := range ct.parts {
			var buf strings.Builder
			if err := ct.renderNodes(&buf, p.path, p.nodes, input, nil, false, funcs, onParam, recordSlot, budget); err != nil {
				return Result{}, err
			}
			outParts[p.name] = buf.String()
		}
		res.Parts = outParts
	}

	res.SlotProvenance = slotProvOut
	res.ParameterProvenance = paramProvOut
	return res, nil
}

type renderBudget struct {
	outputBytes int
	loopIters   int
	limits      Limits
}

func (b *renderBudget) writeChecked(buf *strings.Builder, artifact, errPath, s string) error {
	if len(s) > b.limits.MaxOutputBytes-b.outputBytes {
		return newError(CodeTemplateLimitExceeded, artifact, errPath, fmt.Sprintf("rendered output exceeds max %d bytes", b.limits.MaxOutputBytes))
	}
	b.outputBytes += len(s)
	buf.WriteString(s)
	return nil
}

func (b *renderBudget) nextLoopIter(artifact, errPath string) error {
	b.loopIters++
	if b.loopIters > b.limits.MaxLoopIterations {
		return newError(CodeTemplateLimitExceeded, artifact, errPath, fmt.Sprintf("template loop iterations exceeded max %d", b.limits.MaxLoopIterations))
	}
	return nil
}

func (ct *CompiledTemplate) renderNodes(
	buf *strings.Builder,
	errPath string,
	nodes []tNode,
	input map[string]any,
	curItem any,
	hasItem bool,
	funcs map[string]expr.Func,
	onParam func(string),
	recordSlot func(string) (string, error),
	budget *renderBudget,
) error {
	env := expr.Env{
		Input:         input,
		Params:        ct.paramDoc,
		Item:          curItem,
		HasItem:       hasItem,
		OnParamAccess: onParam,
	}

	for _, n := range nodes {
		switch cur := n.(type) {
		case textNode:
			if err := budget.writeChecked(buf, ct.artifact, errPath, cur.text); err != nil {
				return err
			}

		case slotNode:
			val, err := recordSlot(cur.name)
			if err != nil {
				return err
			}
			out := val
			if !cur.raw {
				out = escapeForFormat(ct.format, val)
			}
			if err := budget.writeChecked(buf, ct.artifact, errPath, out); err != nil {
				return err
			}

		case exprNode:
			val, err := ct.evalProg(cur.prog, errPath, env, funcs)
			if err != nil {
				return err
			}
			strVal, err := formatScalar(ct.artifact, errPath, val)
			if err != nil {
				return err
			}
			out := strVal
			if !cur.raw {
				out = escapeForFormat(ct.format, strVal)
			}
			if err := budget.writeChecked(buf, ct.artifact, errPath, out); err != nil {
				return err
			}

		case ifNode:
			matched := false
			for _, br := range cur.branches {
				val, err := ct.evalProg(br.cond, errPath, env, funcs)
				if err != nil {
					return err
				}
				condBool, ok := val.(bool)
				if !ok {
					return newError(CodeTemplateTypeMismatch, ct.artifact, errPath, fmt.Sprintf("{{#if %s}} must evaluate to boolean, got %T", br.condSource, val))
				}
				if condBool {
					if err := ct.renderNodes(buf, errPath, br.body, input, curItem, hasItem, funcs, onParam, recordSlot, budget); err != nil {
						return err
					}
					matched = true
					break
				}
			}
			if !matched && len(cur.elseBody) > 0 {
				if err := ct.renderNodes(buf, errPath, cur.elseBody, input, curItem, hasItem, funcs, onParam, recordSlot, budget); err != nil {
					return err
				}
			}

		case eachNode:
			val, err := ct.evalProg(cur.listProg, errPath, env, funcs)
			if err != nil {
				return err
			}
			if val == nil {
				if len(cur.elseBody) > 0 {
					if err := ct.renderNodes(buf, errPath, cur.elseBody, input, curItem, hasItem, funcs, onParam, recordSlot, budget); err != nil {
						return err
					}
				}
				continue
			}
			arr, ok := val.([]any)
			if !ok {
				return newError(CodeTemplateTypeMismatch, ct.artifact, errPath, fmt.Sprintf("{{#each %s}} requires array value, got %T", cur.listSource, val))
			}
			if len(arr) == 0 {
				if len(cur.elseBody) > 0 {
					if err := ct.renderNodes(buf, errPath, cur.elseBody, input, curItem, hasItem, funcs, onParam, recordSlot, budget); err != nil {
						return err
					}
				}
				continue
			}
			for _, item := range arr {
				if err := budget.nextLoopIter(ct.artifact, errPath); err != nil {
					return err
				}
				if err := ct.renderNodes(buf, errPath, cur.body, input, item, true, funcs, onParam, recordSlot, budget); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (ct *CompiledTemplate) evalProg(prog *expr.Program, errPath string, env expr.Env, funcs map[string]expr.Func) (any, error) {
	val, err := prog.EvalWithLimits(env, funcs, ct.limits.ExprLimits)
	if err != nil {
		var engErr *engine.Error
		if errors.As(err, &engErr) {
			code := engErr.Code
			path := errPath
			if engErr.Path != "" {
				path = engErr.Path
			}
			return nil, newError(code, ct.artifact, path, engErr.Message)
		}
		return nil, wrapError(CodeTemplateInvalid, ct.artifact, errPath, "failed to evaluate template expression", err)
	}
	return val, nil
}

func formatScalar(artifact, errPath string, v any) (string, error) {
	switch tv := v.(type) {
	case nil:
		return "", nil
	case string:
		return tv, nil
	case bool:
		if tv {
			return "true", nil
		}
		return "false", nil
	case json.Number:
		return string(tv), nil
	case int:
		return strconv.Itoa(tv), nil
	case int64:
		return strconv.FormatInt(tv, 10), nil
	case float64:
		if math.IsNaN(tv) || math.IsInf(tv, 0) {
			return "", newError(CodeTemplateTypeMismatch, artifact, errPath, "non-finite float cannot be rendered")
		}
		return strconv.FormatFloat(tv, 'g', -1, 64), nil
	default:
		return "", newError(CodeTemplateTypeMismatch, artifact, errPath, fmt.Sprintf("cannot interpolate non-scalar type %T", v))
	}
}

func escapeForFormat(format, s string) string {
	switch format {
	case FormatHTML:
		return html.EscapeString(s)
	case FormatJSON:
		return escapeJSONStringContent(s)
	case FormatURL:
		return percentEncodeRFC3986(s)
	default:
		return s
	}
}

func escapeJSONStringContent(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return s
	}
	// Encode appends trailing '\n' and surrounds the string with '"'.
	raw := strings.TrimSuffix(buf.String(), "\n")
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		return raw[1 : len(raw)-1]
	}
	return raw
}

func percentEncodeRFC3986(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0F])
	}
	return b.String()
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

func recordProvenance(path string, src engine.Provenance, dst map[string]engine.Provenance) {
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
