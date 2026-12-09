package ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

type compiledSection struct {
	spec        SectionSpec
	order       int
	origIdx     int
	title       string
	visibleProg *expr.Program
	optParams   map[string]bool
}

type compiledOption struct {
	value        any
	label        string
	disabledProg *expr.Program
}

type compiledRule struct {
	id       string
	prog     *expr.Program
	message  string
	severity string
}

type compiledField struct {
	spec          FieldSpec
	name          string
	order         int
	origIdx       int
	width         string
	label         string
	visibleProg   *expr.Program
	disabledProg  *expr.Program
	readOnlyProg  *expr.Program
	requiredProg  *expr.Program
	defaultProg   *expr.Program
	valueProg     *expr.Program
	options       []compiledOption
	optionsParam  string
	minNum        *json.Number
	minRat        *big.Rat
	minParam      string
	maxNum        *json.Number
	maxRat        *big.Rat
	maxParam      string
	patternRe     *regexp.Regexp
	rules         []compiledRule
}

type compiledAction struct {
	spec         ActionSpec
	order        int
	origIdx      int
	variant      string
	label        string
	visibleProg  *expr.Program
	disabledProg *expr.Program
}

// CompiledUI is a validated, ordered, immutable Dynamic UI specification ready for evaluation.
type CompiledUI struct {
	artifact      string
	uiRef         engine.Reference
	title         string
	description   string
	layout        string
	sections      []compiledSection
	fields        []compiledField
	actions       []compiledAction
	specDoc       any
	paramDoc      any
	paramProv     map[string]engine.Provenance
	fieldProv     map[string]engine.Provenance
	customFuncs   map[string]expr.Func
	limits        Limits
}

// Compile compiles and validates the root ui_spec Definition of graph.
func Compile(graph engine.ResolvedGraph) (*CompiledUI, error) {
	return defaultEngine.Compile(graph)
}

// CompileNode compiles and validates nodeRef inside graph as a ui_spec.
func CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledUI, error) {
	return defaultEngine.CompileNode(graph, nodeRef)
}

// Compile compiles and validates the root ui_spec Definition of graph using e.
func (e *Engine) Compile(graph engine.ResolvedGraph) (*CompiledUI, error) {
	return e.CompileNode(graph, graph.Root)
}

// DecodeUISpec strictly decodes raw JSON into a UISpec preserving json.Number
// and rejecting unknown fields or trailing JSON tokens.
func DecodeUISpec(artifact string, raw json.RawMessage) (UISpec, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return UISpec{}, newError(CodeUIInvalid, artifact, "/spec", "ui spec cannot be empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()

	var spec UISpec
	if err := dec.Decode(&spec); err != nil {
		return UISpec{}, wrapError(CodeUIInvalid, artifact, "/spec", "invalid ui_spec payload", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return UISpec{}, newError(CodeUIInvalid, artifact, "/spec", "unexpected trailing JSON content in ui spec")
	}
	return spec, nil
}

// CompileNode compiles and validates nodeRef inside graph as a ui_spec using e.
func (e *Engine) CompileNode(graph engine.ResolvedGraph, nodeRef engine.Reference) (*CompiledUI, error) {
	if e == nil {
		return nil, newError(CodeUIInvalid, nodeRef.String(), "", "ui engine cannot be nil")
	}
	artifact := nodeRef.String()
	node, ok := graph.Definitions[artifact]
	if !ok {
		return nil, newError(engine.CodeDefNotFound, artifact, "", fmt.Sprintf("ui definition %q not found in resolved graph", artifact))
	}

	spec, err := DecodeUISpec(artifact, node.Definition.Spec)
	if err != nil {
		return nil, err
	}
	specDoc, err := engine.DecodeJSON(node.Definition.Spec)
	if err != nil {
		return nil, wrapError(CodeUIInvalid, artifact, "/spec", "failed to decode ui spec", err)
	}

	if strings.TrimSpace(spec.Title) == "" {
		return nil, newError(CodeUIInvalid, artifact, "/spec/title", "ui spec requires a non-empty title")
	}
	layout := spec.Layout
	if layout == "" {
		layout = LayoutForm
	}
	switch layout {
	case LayoutForm, LayoutDetail, LayoutWizard:
	default:
		return nil, newError(CodeUIInvalid, artifact, "/spec/layout", fmt.Sprintf("unsupported ui layout %q", layout))
	}
	if len(spec.Fields) == 0 {
		return nil, newError(CodeUIInvalid, artifact, "/spec/fields", "ui spec must declare at least one field")
	}
	lim := e.currentLimits()
	if len(spec.Sections) > lim.MaxSections {
		return nil, newError(CodeUILimitExceeded, artifact, "/spec/sections", fmt.Sprintf("ui section count %d exceeds max %d", len(spec.Sections), lim.MaxSections))
	}
	if len(spec.Fields) > lim.MaxFields {
		return nil, newError(CodeUILimitExceeded, artifact, "/spec/fields", fmt.Sprintf("ui field count %d exceeds max %d", len(spec.Fields), lim.MaxFields))
	}
	if len(spec.Actions) > lim.MaxActions {
		return nil, newError(CodeUILimitExceeded, artifact, "/spec/actions", fmt.Sprintf("ui action count %d exceeds max %d", len(spec.Actions), lim.MaxActions))
	}

	var paramDoc any
	var paramProv map[string]engine.Provenance
	if spec.Parameters != nil {
		paramKey := spec.Parameters.String()
		paramNode, exists := graph.Definitions[paramKey]
		if !exists {
			return nil, newError(CodeUIParamNotFound, artifact, "/spec/parameters", fmt.Sprintf("parameter definition %q not found in resolved graph", paramKey))
		}
		paramDoc, err = engine.DecodeJSON(paramNode.Definition.Spec)
		if err != nil {
			return nil, wrapError(CodeUIInvalid, paramKey, "/spec", "invalid ui parameters payload", err)
		}
		paramProv = paramNode.Provenance
	}

	exprCache := make(map[string]*expr.Program)
	customFuncs := e.clonedFuncs()

	sectionIndex := make(map[string]int, len(spec.Sections))
	compiledSections := make([]compiledSection, len(spec.Sections))
	for i, s := range spec.Sections {
		secPath := fmt.Sprintf("/spec/sections/%d", i)
		if !validateLocalID(s.ID) {
			return nil, newError(CodeUIInvalid, artifact, secPath+"/id", fmt.Sprintf("section id %q must be non-empty without whitespace or '/', '@', '~'", s.ID))
		}
		if _, dup := sectionIndex[s.ID]; dup {
			return nil, newError(CodeUIInvalid, artifact, secPath+"/id", fmt.Sprintf("duplicate section id %q", s.ID))
		}
		sectionIndex[s.ID] = i

		title, err := resolveLabel(artifact, secPath+"/labelKey", spec.Labels, s.Title, s.LabelKey)
		if err != nil {
			return nil, err
		}
		effOrder := i
		if s.Order != nil {
			effOrder = *s.Order
		}
		cs := compiledSection{
			spec:    s,
			order:   effOrder,
			origIdx: i,
			title:   title,
		}
		if s.VisibleWhen != "" {
			prog, err := compileCheckedExpr(artifact, secPath+"/visibleWhen", s.VisibleWhen, paramDoc, nil, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cs.visibleProg = prog
			cs.optParams = optionalSet(prog)
		}
		compiledSections[i] = cs
	}

	fieldIndex := make(map[string]bool, len(spec.Fields))
	compiledFields := make([]compiledField, len(spec.Fields))
	for i, f := range spec.Fields {
		fieldPath := fmt.Sprintf("/spec/fields/%d", i)
		if !validateLocalID(f.ID) {
			return nil, newError(CodeUIInvalid, artifact, fieldPath+"/id", fmt.Sprintf("field id %q must be non-empty without whitespace or '/', '@', '~'", f.ID))
		}
		if fieldIndex[f.ID] {
			return nil, newError(CodeUIInvalid, artifact, fieldPath+"/id", fmt.Sprintf("duplicate field id %q", f.ID))
		}
		fieldIndex[f.ID] = true

		name := f.Name
		if name == "" {
			name = "/" + f.ID
		}
		if err := engine.ValidatePointer(name); err != nil {
			return nil, wrapError(CodeUIInvalid, artifact, fieldPath+"/name", fmt.Sprintf("invalid field pointer %q", name), err)
		}
		if !isSupportedFieldType(f.Type) {
			return nil, newError(CodeUIInvalid, artifact, fieldPath+"/type", fmt.Sprintf("unsupported field type %q", f.Type))
		}

		var secOpt map[string]bool
		if f.Section != "" {
			secIdx, ok := sectionIndex[f.Section]
			if !ok {
				return nil, newError(CodeUIInvalid, artifact, fieldPath+"/section", fmt.Sprintf("field %q references unknown section %q", f.ID, f.Section))
			}
			secOpt = compiledSections[secIdx].optParams
		}

		width := f.Width
		if width == "" {
			width = WidthFull
		}
		switch width {
		case WidthFull, WidthHalf, WidthThird, WidthQuarter:
		default:
			return nil, newError(CodeUIInvalid, artifact, fieldPath+"/width", fmt.Sprintf("unsupported field width %q", width))
		}

		label, err := resolveLabel(artifact, fieldPath+"/labelKey", spec.Labels, f.Label, f.LabelKey)
		if err != nil {
			return nil, err
		}

		if f.DefaultValue != nil && f.DefaultExpr != "" {
			return nil, newError(CodeUIInvalid, artifact, fieldPath, "field cannot specify both defaultValue and defaultExpr")
		}
		if f.ValueExpr != "" && (f.DefaultValue != nil || f.DefaultExpr != "") {
			return nil, newError(CodeUIInvalid, artifact, fieldPath, "field cannot specify valueExpr together with defaultValue or defaultExpr")
		}
		if len(f.Options) > 0 && f.OptionsParam != "" {
			return nil, newError(CodeUIInvalid, artifact, fieldPath, "field cannot specify both options and optionsParam")
		}
		if f.Min != nil && f.MinParam != "" {
			return nil, newError(CodeUIInvalid, artifact, fieldPath, "field cannot specify both min and minParam")
		}
		if f.Max != nil && f.MaxParam != "" {
			return nil, newError(CodeUIInvalid, artifact, fieldPath, "field cannot specify both max and maxParam")
		}

		effOrder := i
		if f.Order != nil {
			effOrder = *f.Order
		}
		cf := compiledField{
			spec:    f,
			name:    name,
			order:   effOrder,
			origIdx: i,
			width:   width,
			label:   label,
		}

		fieldOpt := secOpt
		if f.VisibleWhen != "" {
			prog, err := compileCheckedExpr(artifact, fieldPath+"/visibleWhen", f.VisibleWhen, paramDoc, secOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cf.visibleProg = prog
			fieldOpt = mergeOptSets(secOpt, optionalSet(prog))
		}
		if f.DisabledWhen != "" {
			prog, err := compileCheckedExpr(artifact, fieldPath+"/disabledWhen", f.DisabledWhen, paramDoc, fieldOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cf.disabledProg = prog
		}
		if f.ReadOnlyWhen != "" {
			prog, err := compileCheckedExpr(artifact, fieldPath+"/readOnlyWhen", f.ReadOnlyWhen, paramDoc, fieldOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cf.readOnlyProg = prog
		}
		if f.RequiredWhen != "" {
			prog, err := compileCheckedExpr(artifact, fieldPath+"/requiredWhen", f.RequiredWhen, paramDoc, fieldOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cf.requiredProg = prog
		}
		if f.DefaultExpr != "" {
			prog, err := compileCheckedExpr(artifact, fieldPath+"/defaultExpr", f.DefaultExpr, paramDoc, fieldOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cf.defaultProg = prog
		}
		if f.ValueExpr != "" {
			prog, err := compileCheckedExpr(artifact, fieldPath+"/valueExpr", f.ValueExpr, paramDoc, fieldOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cf.valueProg = prog
		}

		if f.Min != nil {
			rat, ok := toRat(*f.Min)
			if !ok {
				return nil, newError(CodeUIInvalid, artifact, fieldPath+"/min", fmt.Sprintf("invalid numeric min %q", *f.Min))
			}
			nCopy := *f.Min
			cf.minNum = &nCopy
			cf.minRat = rat
		} else if f.MinParam != "" {
			val, err := resolveStaticParam(artifact, fieldPath+"/minParam", f.MinParam, paramDoc)
			if err != nil {
				return nil, err
			}
			rat, num, ok := toRatAndNumber(val)
			if !ok {
				return nil, newError(CodeUIInvalid, artifact, fieldPath+"/minParam", fmt.Sprintf("parameter %q for minParam must be numeric", f.MinParam))
			}
			cf.minParam = f.MinParam
			cf.minNum = &num
			cf.minRat = rat
		}

		if f.Max != nil {
			rat, ok := toRat(*f.Max)
			if !ok {
				return nil, newError(CodeUIInvalid, artifact, fieldPath+"/max", fmt.Sprintf("invalid numeric max %q", *f.Max))
			}
			nCopy := *f.Max
			cf.maxNum = &nCopy
			cf.maxRat = rat
		} else if f.MaxParam != "" {
			val, err := resolveStaticParam(artifact, fieldPath+"/maxParam", f.MaxParam, paramDoc)
			if err != nil {
				return nil, err
			}
			rat, num, ok := toRatAndNumber(val)
			if !ok {
				return nil, newError(CodeUIInvalid, artifact, fieldPath+"/maxParam", fmt.Sprintf("parameter %q for maxParam must be numeric", f.MaxParam))
			}
			cf.maxParam = f.MaxParam
			cf.maxNum = &num
			cf.maxRat = rat
		}

		if cf.minRat != nil && cf.maxRat != nil && cf.minRat.Cmp(cf.maxRat) > 0 {
			return nil, newError(CodeUIInvalid, artifact, fieldPath, fmt.Sprintf("field %q min (%s) exceeds max (%s)", f.ID, cf.minRat.FloatString(4), cf.maxRat.FloatString(4)))
		}
		if f.MinLength != nil && *f.MinLength < 0 {
			return nil, newError(CodeUIInvalid, artifact, fieldPath+"/minLength", "minLength cannot be negative")
		}
		if f.MaxLength != nil && *f.MaxLength < 0 {
			return nil, newError(CodeUIInvalid, artifact, fieldPath+"/maxLength", "maxLength cannot be negative")
		}
		if f.MinLength != nil && f.MaxLength != nil && *f.MinLength > *f.MaxLength {
			return nil, newError(CodeUIInvalid, artifact, fieldPath, fmt.Sprintf("field %q minLength (%d) exceeds maxLength (%d)", f.ID, *f.MinLength, *f.MaxLength))
		}
		if f.Pattern != "" {
			re, err := regexp.Compile(f.Pattern)
			if err != nil {
				return nil, wrapError(CodeUIInvalid, artifact, fieldPath+"/pattern", fmt.Sprintf("invalid field regex pattern %q", f.Pattern), err)
			}
			cf.patternRe = re
		}

		if len(f.Options) > 0 {
			if len(f.Options) > lim.MaxOptionsPerField {
				return nil, newError(CodeUILimitExceeded, artifact, fieldPath+"/options", fmt.Sprintf("field %q option count %d exceeds max %d", f.ID, len(f.Options), lim.MaxOptionsPerField))
			}
			opts, err := compileOptionsList(artifact, fieldPath+"/options", f.Options, spec.Labels, paramDoc, fieldOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cf.options = opts
		} else if f.OptionsParam != "" {
			rawOpts, err := resolveStaticParam(artifact, fieldPath+"/optionsParam", f.OptionsParam, paramDoc)
			if err != nil {
				return nil, err
			}
			arr, ok := rawOpts.([]any)
			if !ok {
				return nil, newError(CodeUIInvalid, artifact, fieldPath+"/optionsParam", fmt.Sprintf("parameter %q for optionsParam must be an array", f.OptionsParam))
			}
			if len(arr) > lim.MaxOptionsPerField {
				return nil, newError(CodeUILimitExceeded, artifact, fieldPath+"/optionsParam", fmt.Sprintf("field %q option count %d exceeds max %d", f.ID, len(arr), lim.MaxOptionsPerField))
			}
			optSpecs := make([]OptionSpec, len(arr))
			for j, el := range arr {
				optSpec, err := decodeOptionParamElement(artifact, fmt.Sprintf("%s/optionsParam/%d", fieldPath, j), el)
				if err != nil {
					return nil, err
				}
				optSpecs[j] = optSpec
			}
			opts, err := compileOptionsList(artifact, fieldPath+"/optionsParam", optSpecs, spec.Labels, paramDoc, fieldOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			cf.options = opts
			cf.optionsParam = f.OptionsParam
		}

		if len(f.Rules) > 0 {
			if len(f.Rules) > lim.MaxRulesPerField {
				return nil, newError(CodeUILimitExceeded, artifact, fieldPath+"/rules", fmt.Sprintf("field %q rule count %d exceeds max %d", f.ID, len(f.Rules), lim.MaxRulesPerField))
			}
			cf.rules = make([]compiledRule, len(f.Rules))
			for j, r := range f.Rules {
				rulePath := fmt.Sprintf("%s/rules/%d", fieldPath, j)
				if strings.TrimSpace(r.Message) == "" {
					return nil, newError(CodeUIInvalid, artifact, rulePath+"/message", "validation rule requires a non-empty message")
				}
				sev := r.Severity
				if sev == "" {
					sev = SeverityError
				}
				if sev != SeverityError && sev != SeverityWarning {
					return nil, newError(CodeUIInvalid, artifact, rulePath+"/severity", fmt.Sprintf("unsupported validation rule severity %q", sev))
				}
				prog, err := compileCheckedExpr(artifact, rulePath+"/expr", r.Expr, paramDoc, fieldOpt, lim.ExprLimits, exprCache)
				if err != nil {
					return nil, err
				}
				cf.rules[j] = compiledRule{
					id:       r.ID,
					prog:     prog,
					message:  r.Message,
					severity: sev,
				}
			}
		}

		compiledFields[i] = cf
	}

	actionIndex := make(map[string]bool, len(spec.Actions))
	compiledActions := make([]compiledAction, len(spec.Actions))
	for i, a := range spec.Actions {
		actPath := fmt.Sprintf("/spec/actions/%d", i)
		if !validateLocalID(a.ID) {
			return nil, newError(CodeUIInvalid, artifact, actPath+"/id", fmt.Sprintf("action id %q must be non-empty without whitespace or '/', '@', '~'", a.ID))
		}
		if actionIndex[a.ID] {
			return nil, newError(CodeUIInvalid, artifact, actPath+"/id", fmt.Sprintf("duplicate action id %q", a.ID))
		}
		actionIndex[a.ID] = true

		switch a.Kind {
		case ActionSubmit, ActionButton, ActionReset, ActionLink:
		default:
			return nil, newError(CodeUIInvalid, artifact, actPath+"/kind", fmt.Sprintf("unsupported action kind %q", a.Kind))
		}
		if a.Kind == ActionLink && strings.TrimSpace(a.Href) == "" {
			return nil, newError(CodeUIInvalid, artifact, actPath+"/href", "link action requires a non-empty href")
		}
		if a.Href != "" && !isValidHref(a.Href) {
			return nil, newError(CodeUIInvalid, artifact, actPath+"/href", fmt.Sprintf("invalid or unsafe action href %q", a.Href))
		}

		variant := a.Variant
		if variant == "" {
			if a.Kind == ActionSubmit {
				variant = VariantPrimary
			} else {
				variant = VariantSecondary
			}
		}
		switch variant {
		case VariantPrimary, VariantSecondary, VariantDanger, VariantGhost:
		default:
			return nil, newError(CodeUIInvalid, artifact, actPath+"/variant", fmt.Sprintf("unsupported action variant %q", variant))
		}

		label, err := resolveLabel(artifact, actPath+"/labelKey", spec.Labels, a.Label, a.LabelKey)
		if err != nil {
			return nil, err
		}

		effOrder := i
		if a.Order != nil {
			effOrder = *a.Order
		}
		ca := compiledAction{
			spec:    a,
			order:   effOrder,
			origIdx: i,
			variant: variant,
			label:   label,
		}
		var actionOpt map[string]bool
		if a.VisibleWhen != "" {
			prog, err := compileCheckedExpr(artifact, actPath+"/visibleWhen", a.VisibleWhen, paramDoc, nil, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			ca.visibleProg = prog
			actionOpt = optionalSet(prog)
		}
		if a.DisabledWhen != "" {
			prog, err := compileCheckedExpr(artifact, actPath+"/disabledWhen", a.DisabledWhen, paramDoc, actionOpt, lim.ExprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			ca.disabledProg = prog
		}
		compiledActions[i] = ca
	}

	sort.SliceStable(compiledSections, func(i, j int) bool {
		if compiledSections[i].order != compiledSections[j].order {
			return compiledSections[i].order < compiledSections[j].order
		}
		return compiledSections[i].origIdx < compiledSections[j].origIdx
	})
	sort.SliceStable(compiledFields, func(i, j int) bool {
		if compiledFields[i].order != compiledFields[j].order {
			return compiledFields[i].order < compiledFields[j].order
		}
		return compiledFields[i].origIdx < compiledFields[j].origIdx
	})
	sort.SliceStable(compiledActions, func(i, j int) bool {
		if compiledActions[i].order != compiledActions[j].order {
			return compiledActions[i].order < compiledActions[j].order
		}
		return compiledActions[i].origIdx < compiledActions[j].origIdx
	})

	return &CompiledUI{
		artifact:    artifact,
		uiRef:       nodeRef,
		title:       spec.Title,
		description: spec.Description,
		layout:      layout,
		sections:    compiledSections,
		fields:      compiledFields,
		actions:     compiledActions,
		specDoc:     specDoc,
		paramDoc:    paramDoc,
		paramProv:   paramProv,
		fieldProv:   collectFieldProvenance(node.Provenance),
		customFuncs: customFuncs,
		limits:      lim,
	}, nil
}

// Evaluate validates raw JSON object input and evaluates c.
func (c *CompiledUI) Evaluate(inputJSON json.RawMessage) (Result, error) {
	if c == nil {
		return Result{}, newError(CodeUIInvalid, "", "", "compiled ui cannot be nil")
	}
	inputDoc, err := engine.DecodeJSONObject(inputJSON)
	if err != nil {
		return Result{}, wrapError(CodeUIInvalid, c.artifact, "/input", "ui input must be a JSON object", err)
	}
	return c.EvaluateMap(inputDoc)
}

// EvaluateMap evaluates c against an already-decoded Go map input without mutating input.
func (c *CompiledUI) EvaluateMap(input map[string]any) (Result, error) {
	if c == nil {
		return Result{}, newError(CodeUIInvalid, "", "", "compiled ui cannot be nil")
	}
	if input == nil {
		return Result{}, newError(CodeUIInvalid, c.artifact, "/input", "ui input must be a non-nil map")
	}

	effectiveValues := make(map[string]any, len(c.fields))
	var paramProvOut map[string]engine.Provenance

	recordParam := func(ptr string) {
		provs := collectParamProvenance("/spec"+ptr, c.paramProv)
		if len(provs) == 0 {
			return
		}
		if paramProvOut == nil {
			paramProvOut = make(map[string]engine.Provenance, len(provs))
		}
		for k, v := range provs {
			if _, exists := paramProvOut[k]; !exists {
				paramProvOut[k] = v
			}
		}
	}

	env := expr.Env{
		Input:         input,
		Params:        c.paramDoc,
		Spec:          c.specDoc,
		Out:           effectiveValues,
		OnParamAccess: recordParam,
	}

	sectionVisible := make(map[string]bool, len(c.sections))
	var resolvedSections []ResolvedSection
	if len(c.sections) > 0 {
		resolvedSections = make([]ResolvedSection, len(c.sections))
		for i, cs := range c.sections {
			vis := true
			if cs.visibleProg != nil {
				b, err := evalBool(cs.visibleProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, fmt.Sprintf("/spec/sections/%d/visibleWhen", cs.origIdx))
				if err != nil {
					return Result{}, err
				}
				vis = b
			}
			sectionVisible[cs.spec.ID] = vis
			resolvedSections[i] = ResolvedSection{
				ID:          cs.spec.ID,
				Title:       cs.title,
				Description: cs.spec.Description,
				Order:       cs.order,
				Collapsible: cs.spec.Collapsible,
				Collapsed:   cs.spec.Collapsed,
				Visible:     vis,
			}
		}
	}

	resolvedFields := make([]ResolvedField, len(c.fields))
	var allErrors []ValidationIssue
	var allWarnings []ValidationIssue

	for i, cf := range c.fields {
		fieldPath := fmt.Sprintf("/spec/fields/%d", cf.origIdx)

		visible := true
		if cf.spec.Section != "" && !sectionVisible[cf.spec.Section] {
			visible = false
		} else if cf.visibleProg != nil {
			b, err := evalBool(cf.visibleProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, fieldPath+"/visibleWhen")
			if err != nil {
				return Result{}, err
			}
			visible = b
		}

		rf := ResolvedField{
			ID:          cf.spec.ID,
			Name:        cf.name,
			Type:        cf.spec.Type,
			Section:     cf.spec.Section,
			Order:       cf.order,
			Width:       cf.width,
			Label:       cf.label,
			Placeholder: cf.spec.Placeholder,
			HelpText:    cf.spec.HelpText,
			Visible:     visible,
			MinLength:   cloneIntPtr(cf.spec.MinLength),
			MaxLength:   cloneIntPtr(cf.spec.MaxLength),
			Pattern:     cf.spec.Pattern,
		}
		if cf.minNum != nil {
			nCopy := *cf.minNum
			rf.Min = &nCopy
		}
		if cf.maxNum != nil {
			nCopy := *cf.maxNum
			rf.Max = &nCopy
		}

		if !visible {
			resolvedFields[i] = rf
			continue
		}

		if cf.minParam != "" {
			recordParam(cf.minParam)
		}
		if cf.maxParam != "" {
			recordParam(cf.maxParam)
		}
		if cf.optionsParam != "" {
			recordParam(cf.optionsParam)
		}

		var val any
		if cf.valueProg != nil {
			v, err := evalExpr(cf.valueProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, fieldPath+"/valueExpr")
			if err != nil {
				return Result{}, err
			}
			val = deepCloneAny(v)
		} else {
			inVal, found, err := engine.GetAtPointer(input, cf.name)
			if err != nil {
				return Result{}, wrapError(CodeUIInvalid, c.artifact, fieldPath+"/name", "invalid field pointer lookup", err)
			}
			if found && inVal != nil {
				val = deepCloneAny(inVal)
			} else if cf.defaultProg != nil {
				v, err := evalExpr(cf.defaultProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, fieldPath+"/defaultExpr")
				if err != nil {
					return Result{}, err
				}
				val = deepCloneAny(v)
			} else if cf.spec.DefaultValue != nil {
				val = deepCloneAny(cf.spec.DefaultValue)
			}
		}

		rf.Value = val
		if val != nil {
			effectiveValues[cf.spec.ID] = deepCloneAny(val)
		}

		if cf.disabledProg != nil {
			b, err := evalBool(cf.disabledProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, fieldPath+"/disabledWhen")
			if err != nil {
				return Result{}, err
			}
			rf.Disabled = b
		}
		if cf.spec.Type == FieldDisplay {
			rf.ReadOnly = true
		} else if cf.readOnlyProg != nil {
			b, err := evalBool(cf.readOnlyProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, fieldPath+"/readOnlyWhen")
			if err != nil {
				return Result{}, err
			}
			rf.ReadOnly = b
		}

		req := cf.spec.Required
		if !req && cf.requiredProg != nil {
			b, err := evalBool(cf.requiredProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, fieldPath+"/requiredWhen")
			if err != nil {
				return Result{}, err
			}
			req = b
		}
		rf.Required = req

		if len(cf.options) > 0 {
			opts := make([]ResolvedOption, len(cf.options))
			for j, opt := range cf.options {
				disabled := false
				if opt.disabledProg != nil {
					optPath := fmt.Sprintf("%s/options/%d/disabledWhen", fieldPath, j)
					b, err := evalBool(opt.disabledProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, optPath)
					if err != nil {
						return Result{}, err
					}
					disabled = b
				}
				opts[j] = ResolvedOption{
					Value:    deepCloneAny(opt.value),
					Label:    opt.label,
					Disabled: disabled,
				}
			}
			rf.Options = opts
		}

		fErrs, fWarns, err := validateResolvedField(cf, rf, fieldPath, env, c.customFuncs, c.limits.ExprLimits, c.artifact)
		if err != nil {
			return Result{}, err
		}
		for _, issue := range fErrs {
			rf.Errors = append(rf.Errors, issue.Message)
			allErrors = append(allErrors, issue)
		}
		for _, issue := range fWarns {
			rf.Warnings = append(rf.Warnings, issue.Message)
			allWarnings = append(allWarnings, issue)
		}

		resolvedFields[i] = rf
	}

	valid := len(allErrors) == 0

	var resolvedActions []ResolvedAction
	if len(c.actions) > 0 {
		resolvedActions = make([]ResolvedAction, len(c.actions))
		for i, ca := range c.actions {
			actPath := fmt.Sprintf("/spec/actions/%d", ca.origIdx)
			vis := true
			if ca.visibleProg != nil {
				b, err := evalBool(ca.visibleProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, actPath+"/visibleWhen")
				if err != nil {
					return Result{}, err
				}
				vis = b
			}
			disabled := false
			if vis && ca.disabledProg != nil {
				b, err := evalBool(ca.disabledProg, env, c.customFuncs, c.limits.ExprLimits, c.artifact, actPath+"/disabledWhen")
				if err != nil {
					return Result{}, err
				}
				disabled = b
			}
			if vis && ca.spec.DisableWhenInvalid && !valid {
				disabled = true
			}
			resolvedActions[i] = ResolvedAction{
				ID:       ca.spec.ID,
				Kind:     ca.spec.Kind,
				Label:    ca.label,
				Variant:  ca.variant,
				Order:    ca.order,
				Visible:  vis,
				Disabled: disabled,
				Href:     ca.spec.Href,
			}
		}
	}

	return Result{
		UIRef:               c.uiRef,
		Title:               c.title,
		Description:         c.description,
		Layout:              c.layout,
		Valid:               valid,
		Values:              effectiveValues,
		Sections:            resolvedSections,
		Fields:              resolvedFields,
		Actions:             resolvedActions,
		Errors:              allErrors,
		Warnings:            allWarnings,
		FieldProvenance:     cloneProvenance(c.fieldProv),
		ParameterProvenance: paramProvOut,
	}, nil
}

func validateResolvedField(
	cf compiledField,
	rf ResolvedField,
	fieldPath string,
	env expr.Env,
	custom map[string]expr.Func,
	exprLimits expr.Limits,
	artifact string,
) (errs []ValidationIssue, warns []ValidationIssue, _ error) {
	labelOrID := rf.Label
	if labelOrID == "" {
		labelOrID = rf.ID
	}

	val := rf.Value
	empty := isEmptyValue(cf.spec.Type, val)
	if rf.Required && empty {
		errs = append(errs, ValidationIssue{
			FieldID:  rf.ID,
			RuleID:   "required",
			Message:  fmt.Sprintf("%s is required", labelOrID),
			Severity: SeverityError,
		})
	}

	if !empty {
		switch cf.spec.Type {
		case FieldText, FieldTextarea, FieldPassword:
			if _, ok := val.(string); !ok {
				errs = append(errs, ValidationIssue{
					FieldID:  rf.ID,
					RuleID:   "type",
					Message:  fmt.Sprintf("%s must be a string", labelOrID),
					Severity: SeverityError,
				})
			}

		case FieldDate:
			s, ok := val.(string)
			if !ok || !isValidISODate(s) {
				errs = append(errs, ValidationIssue{
					FieldID:  rf.ID,
					RuleID:   "date",
					Message:  fmt.Sprintf("%s must be a valid YYYY-MM-DD date", labelOrID),
					Severity: SeverityError,
				})
			}

		case FieldBoolean:
			if _, ok := val.(bool); !ok {
				errs = append(errs, ValidationIssue{
					FieldID:  rf.ID,
					RuleID:   "type",
					Message:  fmt.Sprintf("%s must be a boolean", labelOrID),
					Severity: SeverityError,
				})
			}

		case FieldEmail:
			s, ok := val.(string)
			if !ok || !isValidEmail(s) {
				errs = append(errs, ValidationIssue{
					FieldID:  rf.ID,
					RuleID:   "email",
					Message:  fmt.Sprintf("%s must be a valid email address", labelOrID),
					Severity: SeverityError,
				})
			}

		case FieldNumber, FieldInteger:
			rat, ok := toRat(val)
			if !ok {
				errs = append(errs, ValidationIssue{
					FieldID:  rf.ID,
					RuleID:   "type",
					Message:  fmt.Sprintf("%s must be a valid number", labelOrID),
					Severity: SeverityError,
				})
			} else {
				if cf.spec.Type == FieldInteger && !rat.IsInt() {
					errs = append(errs, ValidationIssue{
						FieldID:  rf.ID,
						RuleID:   "integer",
						Message:  fmt.Sprintf("%s must be a whole integer", labelOrID),
						Severity: SeverityError,
					})
				}
				if cf.minRat != nil && rat.Cmp(cf.minRat) < 0 {
					errs = append(errs, ValidationIssue{
						FieldID:  rf.ID,
						RuleID:   "min",
						Message:  fmt.Sprintf("%s must be at least %s", labelOrID, cf.minNum.String()),
						Severity: SeverityError,
					})
				}
				if cf.maxRat != nil && rat.Cmp(cf.maxRat) > 0 {
					errs = append(errs, ValidationIssue{
						FieldID:  rf.ID,
						RuleID:   "max",
						Message:  fmt.Sprintf("%s must be at most %s", labelOrID, cf.maxNum.String()),
						Severity: SeverityError,
					})
				}
			}

		case FieldSelect:
			if len(rf.Options) > 0 && !isAllowedOption(val, rf.Options) {
				errs = append(errs, ValidationIssue{
					FieldID:  rf.ID,
					RuleID:   "option",
					Message:  fmt.Sprintf("%s must be one of the available options", labelOrID),
					Severity: SeverityError,
				})
			}

		case FieldMultiselect:
			arr, ok := val.([]any)
			if !ok {
				errs = append(errs, ValidationIssue{
					FieldID:  rf.ID,
					RuleID:   "type",
					Message:  fmt.Sprintf("%s must be an array", labelOrID),
					Severity: SeverityError,
				})
			} else if len(rf.Options) > 0 {
				for _, item := range arr {
					if !isAllowedOption(item, rf.Options) {
						errs = append(errs, ValidationIssue{
							FieldID:  rf.ID,
							RuleID:   "option",
							Message:  fmt.Sprintf("%s contains an unavailable option", labelOrID),
							Severity: SeverityError,
						})
						break
					}
				}
			}
		}

		if cf.spec.MinLength != nil || cf.spec.MaxLength != nil {
			var length int
			var hasLen bool
			switch v := val.(type) {
			case string:
				length = utf8.RuneCountInString(v)
				hasLen = true
			case []any:
				length = len(v)
				hasLen = true
			}
			if hasLen {
				if cf.spec.MinLength != nil && length < *cf.spec.MinLength {
					errs = append(errs, ValidationIssue{
						FieldID:  rf.ID,
						RuleID:   "minLength",
						Message:  fmt.Sprintf("%s must have length at least %d", labelOrID, *cf.spec.MinLength),
						Severity: SeverityError,
					})
				}
				if cf.spec.MaxLength != nil && length > *cf.spec.MaxLength {
					errs = append(errs, ValidationIssue{
						FieldID:  rf.ID,
						RuleID:   "maxLength",
						Message:  fmt.Sprintf("%s must have length at most %d", labelOrID, *cf.spec.MaxLength),
						Severity: SeverityError,
					})
				}
			}
		}

		if cf.patternRe != nil {
			s, ok := val.(string)
			if !ok || !cf.patternRe.MatchString(s) {
				errs = append(errs, ValidationIssue{
					FieldID:  rf.ID,
					RuleID:   "pattern",
					Message:  fmt.Sprintf("%s does not match required format", labelOrID),
					Severity: SeverityError,
				})
			}
		}
	}

	if len(cf.rules) > 0 {
		ruleEnv := env
		ruleEnv.Item = val
		ruleEnv.HasItem = true
		for j, r := range cf.rules {
			ok, err := evalBool(r.prog, ruleEnv, custom, exprLimits, artifact, fmt.Sprintf("%s/rules/%d/expr", fieldPath, j))
			if err != nil {
				return nil, nil, err
			}
			if !ok {
				issue := ValidationIssue{
					FieldID:  rf.ID,
					RuleID:   r.id,
					Message:  r.message,
					Severity: r.severity,
				}
				if r.severity == SeverityWarning {
					warns = append(warns, issue)
				} else {
					errs = append(errs, issue)
				}
			}
		}
	}

	return errs, warns, nil
}

func validateLocalID(id string) bool {
	trimmed := strings.TrimSpace(id)
	return trimmed != "" && trimmed == id && !strings.ContainsAny(id, " \t\r\n/@~")
}

func isSupportedFieldType(t string) bool {
	switch t {
	case FieldText, FieldTextarea, FieldNumber, FieldInteger,
		FieldBoolean, FieldSelect, FieldMultiselect, FieldDate,
		FieldEmail, FieldPassword, FieldHidden, FieldDisplay:
		return true
	default:
		return false
	}
}

func resolveLabel(artifact, errPath string, labels map[string]string, literal, key string) (string, error) {
	if key != "" {
		v, ok := labels[key]
		if !ok {
			return "", newError(CodeUILabelNotFound, artifact, errPath, fmt.Sprintf("labelKey %q not found in spec.labels", key))
		}
		return v, nil
	}
	return literal, nil
}

func compileCheckedExpr(
	artifact, errPath, src string,
	paramDoc any,
	guardOpt map[string]bool,
	exprLimits expr.Limits,
	cache map[string]*expr.Program,
) (*expr.Program, error) {
	prog, err := lookupOrParseExpr(src, exprLimits, cache)
	if err != nil {
		var ee *engine.Error
		if errors.As(err, &ee) && ee.Code == expr.CodeExprLimitExceeded {
			return nil, wrapError(ee.Code, artifact, errPath, ee.Message, err)
		}
		return nil, wrapError(CodeUIInvalid, artifact, errPath, fmt.Sprintf("invalid expression %q", src), err)
	}
	for _, ptr := range prog.RequiredParamPointers() {
		if guardOpt[ptr] {
			continue
		}
		if _, found, err := getParamAtPointer(paramDoc, ptr); err != nil {
			return nil, wrapError(CodeUIInvalid, artifact, errPath, fmt.Sprintf("invalid parameter pointer %q", ptr), err)
		} else if !found {
			return nil, newError(CodeUIParamNotFound, artifact, "/spec"+ptr, fmt.Sprintf("parameter path %q not found", ptr))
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

func resolveStaticParam(artifact, errPath, ptr string, paramDoc any) (any, error) {
	val, found, err := getParamAtPointer(paramDoc, ptr)
	if err != nil {
		return nil, wrapError(CodeUIInvalid, artifact, errPath, fmt.Sprintf("invalid parameter pointer %q", ptr), err)
	}
	if !found {
		return nil, newError(CodeUIParamNotFound, artifact, "/spec"+ptr, fmt.Sprintf("parameter path %q not found", ptr))
	}
	return val, nil
}

func decodeOptionParamElement(artifact, errPath string, raw any) (OptionSpec, error) {
	if m, ok := raw.(map[string]any); ok {
		b, err := json.Marshal(m)
		if err != nil {
			return OptionSpec{}, wrapError(CodeUIInvalid, artifact, errPath, "invalid option entry", err)
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		dec.DisallowUnknownFields()
		var opt OptionSpec
		if err := dec.Decode(&opt); err != nil {
			return OptionSpec{}, wrapError(CodeUIInvalid, artifact, errPath, "invalid option object in optionsParam", err)
		}
		if opt.Value == nil {
			return OptionSpec{}, newError(CodeUIInvalid, artifact, errPath+"/value", "option value cannot be null")
		}
		return opt, nil
	}
	if raw == nil {
		return OptionSpec{}, newError(CodeUIInvalid, artifact, errPath, "option value cannot be null")
	}
	return OptionSpec{
		Value: raw,
		Label: fmt.Sprint(raw),
	}, nil
}

func compileOptionsList(
	artifact, pathPrefix string,
	specs []OptionSpec,
	labels map[string]string,
	paramDoc any,
	guardOpt map[string]bool,
	exprLimits expr.Limits,
	exprCache map[string]*expr.Program,
) ([]compiledOption, error) {
	out := make([]compiledOption, len(specs))
	for j, o := range specs {
		optPath := fmt.Sprintf("%s/%d", pathPrefix, j)
		if o.Value == nil {
			return nil, newError(CodeUIInvalid, artifact, optPath+"/value", "option value cannot be null")
		}
		lbl, err := resolveLabel(artifact, optPath+"/labelKey", labels, o.Label, o.LabelKey)
		if err != nil {
			return nil, err
		}
		if lbl == "" {
			lbl = fmt.Sprint(o.Value)
		}
		co := compiledOption{
			value: deepCloneAny(o.Value),
			label: lbl,
		}
		if o.DisabledWhen != "" {
			prog, err := compileCheckedExpr(artifact, optPath+"/disabledWhen", o.DisabledWhen, paramDoc, guardOpt, exprLimits, exprCache)
			if err != nil {
				return nil, err
			}
			co.disabledProg = prog
		}
		out[j] = co
	}
	return out, nil
}

func optionalSet(prog *expr.Program) map[string]bool {
	ptrs := prog.OptionalParamPointers()
	if len(ptrs) == 0 {
		return nil
	}
	out := make(map[string]bool, len(ptrs))
	for _, p := range ptrs {
		out[p] = true
	}
	return out
}

func mergeOptSets(a, b map[string]bool) map[string]bool {
	if len(a) == 0 {
		return b
	}
	if len(b) == 0 {
		return a
	}
	out := make(map[string]bool, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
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

func evalBool(
	prog *expr.Program,
	env expr.Env,
	custom map[string]expr.Func,
	exprLimits expr.Limits,
	artifact string,
	errPath string,
) (bool, error) {
	val, err := evalExpr(prog, env, custom, exprLimits, artifact, errPath)
	if err != nil {
		return false, err
	}
	b, ok := val.(bool)
	if !ok {
		return false, newError(CodeUIInvalid, artifact, errPath, fmt.Sprintf("expression must evaluate to boolean, got %T", val))
	}
	return b, nil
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

func collectFieldProvenance(nodeProv map[string]engine.Provenance) map[string]engine.Provenance {
	if len(nodeProv) == 0 {
		return nil
	}
	var out map[string]engine.Provenance
	for p, prov := range nodeProv {
		if p == "/spec/title" ||
			p == "/spec/description" ||
			p == "/spec/layout" ||
			p == "/spec/labels" ||
			p == "/spec/sections" ||
			p == "/spec/fields" ||
			p == "/spec/actions" ||
			strings.HasPrefix(p, "/spec/labels/") ||
			strings.HasPrefix(p, "/spec/sections/") ||
			strings.HasPrefix(p, "/spec/fields/") ||
			strings.HasPrefix(p, "/spec/actions/") {
			if out == nil {
				out = make(map[string]engine.Provenance)
			}
			out[p] = prov
		}
	}
	return out
}

func cloneProvenance(src map[string]engine.Provenance) map[string]engine.Provenance {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]engine.Provenance, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func toRat(v any) (*big.Rat, bool) {
	switch cur := v.(type) {
	case json.Number:
		r, ok := new(big.Rat).SetString(cur.String())
		return r, ok
	case float64:
		r := new(big.Rat).SetFloat64(cur)
		return r, r != nil
	case float32:
		r := new(big.Rat).SetFloat64(float64(cur))
		return r, r != nil
	case int:
		return big.NewRat(int64(cur), 1), true
	case int64:
		return big.NewRat(cur, 1), true
	default:
		return nil, false
	}
}

func toRatAndNumber(v any) (*big.Rat, json.Number, bool) {
	r, ok := toRat(v)
	if !ok {
		return nil, "", false
	}
	if n, ok := v.(json.Number); ok {
		return r, n, true
	}
	return r, json.Number(strconv.FormatFloat(func() float64 { f, _ := r.Float64(); return f }(), 'g', -1, 64)), true
}

func isEmptyValue(fieldType string, v any) bool {
	if v == nil {
		return true
	}
	switch cur := v.(type) {
	case string:
		return strings.TrimSpace(cur) == ""
	case []any:
		return len(cur) == 0
	case bool:
		return fieldType == FieldBoolean && !cur
	default:
		return false
	}
}

func isValidEmail(s string) bool {
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	at := strings.IndexByte(s, '@')
	if at <= 0 || at != strings.LastIndexByte(s, '@') {
		return false
	}
	domain := s[at+1:]
	if domain == "" || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return false
	}
	parts := strings.Split(domain, ".")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
	}
	return true
}

func isValidISODate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 4 || i == 7 {
			continue
		}
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	year, err := strconv.Atoi(s[0:4])
	if err != nil || year < 1 {
		return false
	}
	month, err := strconv.Atoi(s[5:7])
	if err != nil || month < 1 || month > 12 {
		return false
	}
	day, err := strconv.Atoi(s[8:10])
	if err != nil || day < 1 {
		return false
	}
	return day <= daysInMonth(year, month)
}

func daysInMonth(year, month int) int {
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
			return 29
		}
		return 28
	default:
		return 0
	}
}

func isValidHref(href string) bool {
	if href == "" || strings.ContainsAny(href, " \t\r\n") {
		return false
	}
	if strings.HasPrefix(href, "//") {
		return false
	}
	if strings.HasPrefix(href, "/") || strings.HasPrefix(href, "#") {
		return true
	}
	lower := strings.ToLower(href)
	for _, prefix := range []string{"http://", "https://", "mailto:"} {
		if strings.HasPrefix(lower, prefix) {
			return len(href) > len(prefix)
		}
	}
	return false
}

func isAllowedOption(val any, opts []ResolvedOption) bool {
	for _, o := range opts {
		if o.Disabled {
			continue
		}
		if valuesEqual(val, o.Value) {
			return true
		}
	}
	return false
}

func valuesEqual(a, b any) bool {
	ra, okA := toRat(a)
	rb, okB := toRat(b)
	if okA && okB {
		return ra.Cmp(rb) == 0
	}
	ca, errA := engine.CanonicalMarshal(a)
	cb, errB := engine.CanonicalMarshal(b)
	return errA == nil && errB == nil && bytes.Equal(ca, cb)
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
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
		out := make(map[string]any, len(cur))
		for k, s := range cur {
			out[k] = s
		}
		return out
	case []any:
		out := make([]any, len(cur))
		for i, el := range cur {
			out[i] = deepCloneAny(el)
		}
		return out
	case []string:
		out := make([]any, len(cur))
		for i, s := range cur {
			out[i] = s
		}
		return out
	default:
		return cur
	}
}
