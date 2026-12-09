package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

// Default Kind identifiers and versions for the standard Dynamic UI pack.
const (
	DefaultKindID          = "ui_spec"
	DefaultKindVersion     = "1.0.0"
	DefaultParameterKindID = "ui_config"
)

// Supported field types in a ui_spec Definition.
const (
	FieldText        = "text"
	FieldTextarea    = "textarea"
	FieldNumber      = "number"
	FieldInteger     = "integer"
	FieldBoolean     = "boolean"
	FieldSelect      = "select"
	FieldMultiselect = "multiselect"
	FieldDate        = "date"
	FieldEmail       = "email"
	FieldPassword    = "password"
	FieldHidden      = "hidden"
	FieldDisplay     = "display"
)

// Supported layout modes and responsive field widths.
const (
	LayoutForm   = "form"
	LayoutDetail = "detail"
	LayoutWizard = "wizard"

	WidthFull    = "full"
	WidthHalf    = "half"
	WidthThird   = "third"
	WidthQuarter = "quarter"
)

// Supported action kinds, variants, and validation severities.
const (
	ActionSubmit = "submit"
	ActionButton = "button"
	ActionReset  = "reset"
	ActionLink   = "link"

	VariantPrimary   = "primary"
	VariantSecondary = "secondary"
	VariantDanger    = "danger"
	VariantGhost     = "ghost"

	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Stable error codes emitted by the ui package (via *engine.Error).
const (
	CodeUIInvalid       = "UI_INVALID"
	CodeUIParamNotFound = "UI_PARAM_NOT_FOUND"
	CodeUILabelNotFound = "UI_LABEL_NOT_FOUND"
	CodeUILimitExceeded = "UI_LIMIT_EXCEEDED"
)

// Limits bounds Dynamic UI compilation and expression evaluation for multi-tenant safety.
// Zero/negative fields fall back to DefaultLimits().
type Limits struct {
	MaxSections        int
	MaxFields          int
	MaxOptionsPerField int
	MaxRulesPerField   int
	MaxActions         int
	ExprLimits         expr.Limits
}

// DefaultLimits returns conservative safety bounds sufficient for standard Dynamic UI specs.
func DefaultLimits() Limits {
	return Limits{
		MaxSections:        128,
		MaxFields:          512,
		MaxOptionsPerField: 1000,
		MaxRulesPerField:   64,
		MaxActions:         64,
		ExprLimits:         expr.DefaultLimits(),
	}
}

func resolveLimits(l Limits) Limits {
	def := DefaultLimits()
	if l.MaxSections <= 0 {
		l.MaxSections = def.MaxSections
	}
	if l.MaxFields <= 0 {
		l.MaxFields = def.MaxFields
	}
	if l.MaxOptionsPerField <= 0 {
		l.MaxOptionsPerField = def.MaxOptionsPerField
	}
	if l.MaxRulesPerField <= 0 {
		l.MaxRulesPerField = def.MaxRulesPerField
	}
	if l.MaxActions <= 0 {
		l.MaxActions = def.MaxActions
	}
	defExpr := expr.DefaultLimits()
	if l.ExprLimits.MaxSourceBytes <= 0 {
		l.ExprLimits.MaxSourceBytes = defExpr.MaxSourceBytes
	}
	if l.ExprLimits.MaxASTDepth <= 0 {
		l.ExprLimits.MaxASTDepth = defExpr.MaxASTDepth
	}
	if l.ExprLimits.MaxASTNodes <= 0 {
		l.ExprLimits.MaxASTNodes = defExpr.MaxASTNodes
	}
	if l.ExprLimits.MaxEvalSteps <= 0 {
		l.ExprLimits.MaxEvalSteps = defExpr.MaxEvalSteps
	}
	if l.ExprLimits.MaxStringBytes <= 0 {
		l.ExprLimits.MaxStringBytes = defExpr.MaxStringBytes
	}
	return l
}

// KindOptions configures UIKind for packless or custom-pack Go integration.
type KindOptions struct {
	KindID            string
	Version           string
	ParameterKind     string
	ParameterRequired bool
}

// Engine holds optional customer-registered expression functions for deterministic
// validation, compilation, and evaluation of Dynamic UI specs.
type Engine struct {
	mu        sync.RWMutex
	exprFuncs map[string]expr.Func
	limits    Limits
}

var defaultEngine = NewEngine()

// NewEngine constructs a Dynamic UI Engine.
func NewEngine() *Engine {
	return &Engine{
		exprFuncs: make(map[string]expr.Func),
		limits:    DefaultLimits(),
	}
}

// SetLimits updates execution limits on e (zero/negative fields resolve to DefaultLimits()).
func (e *Engine) SetLimits(limits Limits) error {
	if e == nil {
		return newError(CodeUIInvalid, "", "/limits", "ui engine cannot be nil")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.limits = resolveLimits(limits)
	return nil
}

func (e *Engine) currentLimits() Limits {
	if e == nil {
		return DefaultLimits()
	}
	e.mu.RLock()
	l := e.limits
	e.mu.RUnlock()
	return resolveLimits(l)
}

// RegisterFunc registers a custom deterministic function callable inside UI expressions
// (`visibleWhen`, `disabledWhen`, `readOnlyWhen`, `requiredWhen`, `defaultExpr`, `valueExpr`, and `rules[].expr`).
func (e *Engine) RegisterFunc(name string, fn expr.Func) error {
	if e == nil {
		return newError(CodeUIInvalid, "", "/func", "ui engine cannot be nil")
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, " \t\r\n/@()") {
		return newError(CodeUIInvalid, "", "/func", fmt.Sprintf("invalid custom function name %q", name))
	}
	if expr.IsBuiltinFunc(name) {
		return newError(CodeUIInvalid, "", "/func", fmt.Sprintf("cannot override built-in expr function %q", name))
	}
	if fn == nil {
		return newError(CodeUIInvalid, "", "/func", fmt.Sprintf("custom function %q cannot be nil", name))
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.exprFuncs[name]; exists {
		return newError(CodeUIInvalid, "", "/func", fmt.Sprintf("custom function %q is already registered", name))
	}
	e.exprFuncs[name] = fn
	return nil
}

func (e *Engine) clonedFuncs() map[string]expr.Func {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if len(e.exprFuncs) == 0 {
		return nil
	}
	cp := make(map[string]expr.Func, len(e.exprFuncs))
	for k, v := range e.exprFuncs {
		cp[k] = v
	}
	return cp
}

// UISpec is the canonical parsed spec of a ui_spec Definition.
type UISpec struct {
	Parameters  *engine.Reference `json:"parameters,omitempty"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Layout      string            `json:"layout,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Sections    []SectionSpec     `json:"sections,omitempty"`
	Fields      []FieldSpec       `json:"fields"`
	Actions     []ActionSpec      `json:"actions,omitempty"`
}

// SectionSpec groups fields visually inside a form, detail view, or wizard.
type SectionSpec struct {
	ID          string `json:"id"`
	Title       string `json:"title,omitempty"`
	LabelKey    string `json:"labelKey,omitempty"`
	Description string `json:"description,omitempty"`
	Order       *int   `json:"order,omitempty"`
	Collapsible bool   `json:"collapsible,omitempty"`
	Collapsed   bool   `json:"collapsed,omitempty"`
	VisibleWhen string `json:"visibleWhen,omitempty"`
}

// OptionSpec describes a selectable option for select/multiselect fields.
type OptionSpec struct {
	Value        any    `json:"value"`
	Label        string `json:"label,omitempty"`
	LabelKey     string `json:"labelKey,omitempty"`
	DisabledWhen string `json:"disabledWhen,omitempty"`
}

// ValidationRuleSpec defines an expr-based field validation rule.
type ValidationRuleSpec struct {
	ID       string `json:"id,omitempty"`
	Expr     string `json:"expr"`
	Message  string `json:"message"`
	Severity string `json:"severity,omitempty"`
}

// FieldSpec declares one dynamic UI field with bindings, conditions, options, and validation rules.
type FieldSpec struct {
	ID           string               `json:"id"`
	Name         string               `json:"name,omitempty"`
	Type         string               `json:"type"`
	Section      string               `json:"section,omitempty"`
	Order        *int                 `json:"order,omitempty"`
	Width        string               `json:"width,omitempty"`
	Label        string               `json:"label,omitempty"`
	LabelKey     string               `json:"labelKey,omitempty"`
	Placeholder  string               `json:"placeholder,omitempty"`
	HelpText     string               `json:"helpText,omitempty"`
	DefaultValue any                  `json:"defaultValue,omitempty"`
	DefaultExpr  string               `json:"defaultExpr,omitempty"`
	ValueExpr    string               `json:"valueExpr,omitempty"`
	VisibleWhen  string               `json:"visibleWhen,omitempty"`
	DisabledWhen string               `json:"disabledWhen,omitempty"`
	ReadOnlyWhen string               `json:"readOnlyWhen,omitempty"`
	Required     bool                 `json:"required,omitempty"`
	RequiredWhen string               `json:"requiredWhen,omitempty"`
	Options      []OptionSpec         `json:"options,omitempty"`
	OptionsParam string               `json:"optionsParam,omitempty"`
	Min          *json.Number         `json:"min,omitempty"`
	Max          *json.Number         `json:"max,omitempty"`
	MinParam     string               `json:"minParam,omitempty"`
	MaxParam     string               `json:"maxParam,omitempty"`
	MinLength    *int                 `json:"minLength,omitempty"`
	MaxLength    *int                 `json:"maxLength,omitempty"`
	Pattern      string               `json:"pattern,omitempty"`
	Rules        []ValidationRuleSpec `json:"rules,omitempty"`
}

// ActionSpec declares a view-level action button or link.
type ActionSpec struct {
	ID                 string `json:"id"`
	Kind               string `json:"kind"`
	Label              string `json:"label,omitempty"`
	LabelKey           string `json:"labelKey,omitempty"`
	Variant            string `json:"variant,omitempty"`
	Order              *int   `json:"order,omitempty"`
	VisibleWhen        string `json:"visibleWhen,omitempty"`
	DisabledWhen       string `json:"disabledWhen,omitempty"`
	DisableWhenInvalid bool   `json:"disableWhenInvalid,omitempty"`
	Href               string `json:"href,omitempty"`
}

// ResolvedSection captures the runtime visibility and layout state of a UI section.
type ResolvedSection struct {
	ID          string `json:"id"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Order       int    `json:"order"`
	Collapsible bool   `json:"collapsible,omitempty"`
	Collapsed   bool   `json:"collapsed,omitempty"`
	Visible     bool   `json:"visible"`
}

// ResolvedOption captures a selectable option after label lookup and disabledWhen evaluation.
type ResolvedOption struct {
	Value    any    `json:"value"`
	Label    string `json:"label"`
	Disabled bool   `json:"disabled,omitempty"`
}

// ResolvedField captures a field's evaluated visibility, interactivity, value, options, and validation issues.
type ResolvedField struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Type        string           `json:"type"`
	Section     string           `json:"section,omitempty"`
	Order       int              `json:"order"`
	Width       string           `json:"width"`
	Label       string           `json:"label,omitempty"`
	Placeholder string           `json:"placeholder,omitempty"`
	HelpText    string           `json:"helpText,omitempty"`
	Visible     bool             `json:"visible"`
	Disabled    bool             `json:"disabled"`
	ReadOnly    bool             `json:"readOnly"`
	Required    bool             `json:"required"`
	Value       any              `json:"value,omitempty"`
	Options     []ResolvedOption `json:"options,omitempty"`
	Min         *json.Number     `json:"min,omitempty"`
	Max         *json.Number     `json:"max,omitempty"`
	MinLength   *int             `json:"minLength,omitempty"`
	MaxLength   *int             `json:"maxLength,omitempty"`
	Pattern     string           `json:"pattern,omitempty"`
	Errors      []string         `json:"errors,omitempty"`
	Warnings    []string         `json:"warnings,omitempty"`
}

// ResolvedAction captures an action button/link's visibility and disabled state.
type ResolvedAction struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Label    string `json:"label,omitempty"`
	Variant  string `json:"variant"`
	Order    int    `json:"order"`
	Visible  bool   `json:"visible"`
	Disabled bool   `json:"disabled"`
	Href     string `json:"href,omitempty"`
}

// ValidationIssue records a single field validation error or warning.
type ValidationIssue struct {
	FieldID  string `json:"fieldId"`
	RuleID   string `json:"ruleId,omitempty"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

// Result is the deterministic evaluated Dynamic UI state and provenance audit trail.
type Result struct {
	UIRef               engine.Reference             `json:"uiRef"`
	Title               string                       `json:"title"`
	Description         string                       `json:"description,omitempty"`
	Layout              string                       `json:"layout"`
	Valid               bool                         `json:"valid"`
	Values              map[string]any               `json:"values"`
	Sections            []ResolvedSection            `json:"sections,omitempty"`
	Fields              []ResolvedField              `json:"fields"`
	Actions             []ResolvedAction             `json:"actions,omitempty"`
	Errors              []ValidationIssue            `json:"errors,omitempty"`
	Warnings            []ValidationIssue            `json:"warnings,omitempty"`
	FieldProvenance     map[string]engine.Provenance `json:"fieldProvenance,omitempty"`
	ParameterProvenance map[string]engine.Provenance `json:"parameterProvenance,omitempty"`
}

func newError(code, artifact, path, msg string) *engine.Error {
	return &engine.Error{
		Code:     code,
		Artifact: artifact,
		Path:     path,
		Message:  msg,
	}
}

func wrapError(code, artifact, path, msg string, cause error) *engine.Error {
	return &engine.Error{
		Code:     code,
		Artifact: artifact,
		Path:     path,
		Message:  msg,
		Cause:    cause,
	}
}
