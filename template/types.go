package template

import (
	"fmt"
	"strings"
	"sync"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

// Default Kind identifiers and versions for the standard Template Engine pack.
const (
	DefaultKindID          = "template_spec"
	DefaultKindVersion     = "1.0.0"
	DefaultParameterKindID = "template_vars"
)

// Supported output escaping formats for template rendering.
const (
	FormatPlain    = "plain"
	FormatHTML     = "html"
	FormatMarkdown = "markdown"
	FormatJSON     = "json"
	FormatURL      = "url"
)

// Stable error codes emitted by the template package (via *engine.Error).
const (
	CodeTemplateInvalid       = "TEMPLATE_INVALID"
	CodeTemplateSyntax        = "TEMPLATE_SYNTAX"
	CodeTemplateParamNotFound = "TEMPLATE_PARAM_NOT_FOUND"
	CodeTemplateSlotNotFound  = "TEMPLATE_SLOT_NOT_FOUND"
	CodeTemplateTypeMismatch  = "TEMPLATE_TYPE_MISMATCH"
	CodeTemplateLimitExceeded = "TEMPLATE_LIMIT_EXCEEDED"
)

// Limits bounds template parsing and deterministic rendering for multi-tenant safety.
// Zero/negative fields fall back to DefaultLimits().
type Limits struct {
	MaxOutputBytes    int
	MaxLoopIterations int
	MaxBlockDepth     int
	ExprLimits        expr.Limits
}

// DefaultLimits returns conservative safety bounds sufficient for standard templates.
func DefaultLimits() Limits {
	return Limits{
		MaxOutputBytes:    4 << 20,
		MaxLoopIterations: 10000,
		MaxBlockDepth:     32,
		ExprLimits:        expr.DefaultLimits(),
	}
}

func resolveLimits(l Limits) Limits {
	def := DefaultLimits()
	if l.MaxOutputBytes <= 0 {
		l.MaxOutputBytes = def.MaxOutputBytes
	}
	if l.MaxLoopIterations <= 0 {
		l.MaxLoopIterations = def.MaxLoopIterations
	}
	if l.MaxBlockDepth <= 0 {
		l.MaxBlockDepth = def.MaxBlockDepth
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

// KindOptions configures TemplateKind for packless or custom-pack Go integration.
type KindOptions struct {
	KindID            string
	Version           string
	ParameterKind     string
	ParameterRequired bool
}

// Renderer holds optional customer-registered expression functions for deterministic
// validation, compilation, and rendering of templates.
type Renderer struct {
	mu        sync.RWMutex
	exprFuncs map[string]expr.Func
	limits    Limits
}

var defaultRenderer = NewRenderer()

// NewRenderer constructs a Renderer seeded with built-in expr and slot functions.
func NewRenderer() *Renderer {
	return &Renderer{
		exprFuncs: make(map[string]expr.Func),
		limits:    DefaultLimits(),
	}
}

// SetLimits updates execution limits on r (zero/negative fields resolve to DefaultLimits()).
func (r *Renderer) SetLimits(limits Limits) error {
	if r == nil {
		return newError(CodeTemplateInvalid, "", "/limits", "renderer cannot be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.limits = resolveLimits(limits)
	return nil
}

func (r *Renderer) currentLimits() Limits {
	if r == nil {
		return DefaultLimits()
	}
	r.mu.RLock()
	l := r.limits
	r.mu.RUnlock()
	return resolveLimits(l)
}

// RegisterFunc registers a custom deterministic function callable inside template expressions.
func (r *Renderer) RegisterFunc(name string, fn expr.Func) error {
	if r == nil {
		return newError(CodeTemplateInvalid, "", "/func", "renderer cannot be nil")
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, " \t\r\n/@()") {
		return newError(CodeTemplateInvalid, "", "/func", fmt.Sprintf("invalid custom function name %q", name))
	}
	if expr.IsBuiltinFunc(name) || name == "slot" {
		return newError(CodeTemplateInvalid, "", "/func", fmt.Sprintf("cannot override reserved function %q", name))
	}
	if fn == nil {
		return newError(CodeTemplateInvalid, "", "/func", fmt.Sprintf("custom function %q cannot be nil", name))
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.exprFuncs[name]; exists {
		return newError(CodeTemplateInvalid, "", "/func", fmt.Sprintf("custom function %q is already registered", name))
	}
	r.exprFuncs[name] = fn
	return nil
}

func (r *Renderer) clonedFuncs() map[string]expr.Func {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.exprFuncs) == 0 {
		return nil
	}
	cp := make(map[string]expr.Func, len(r.exprFuncs))
	for k, v := range r.exprFuncs {
		cp[k] = v
	}
	return cp
}

// TemplateSpec is the canonical parsed spec of a template_spec Definition.
type TemplateSpec struct {
	Parameters *engine.Reference `json:"parameters,omitempty"`
	Format     string            `json:"format,omitempty"`
	Slots      map[string]string `json:"slots,omitempty"`
	Body       string            `json:"body,omitempty"`
	Parts      map[string]string `json:"parts,omitempty"`
}

// Result is the deterministic rendered output and provenance-linked audit trail.
type Result struct {
	TemplateRef         engine.Reference             `json:"templateRef"`
	Format              string                       `json:"format"`
	Rendered            string                       `json:"rendered,omitempty"`
	Parts               map[string]string            `json:"parts,omitempty"`
	SlotProvenance      map[string]engine.Provenance `json:"slotProvenance,omitempty"`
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
