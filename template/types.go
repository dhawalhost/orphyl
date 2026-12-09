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
)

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
}

var defaultRenderer = NewRenderer()

// NewRenderer constructs a Renderer seeded with built-in expr and slot functions.
func NewRenderer() *Renderer {
	return &Renderer{
		exprFuncs: make(map[string]expr.Func),
	}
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
