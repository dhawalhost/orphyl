package transform

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

// Default Kind identifiers and versions for the standard Data Transformation pack.
const (
	DefaultKindID          = "transform_pipeline"
	DefaultKindVersion     = "1.0.0"
	DefaultParameterKindID = "mapping_config"
)

// Pipeline execution modes.
const (
	ModeBuild = "build"
	ModePatch = "patch"
)

// Step input read sources.
const (
	SourceInput = "input"
	SourceOut   = "out"
)

// Supported declarative transform step operations.
const (
	OpCopy     = "copy"
	OpSet      = "set"
	OpRemove   = "remove"
	OpProject  = "project"
	OpMapArray = "map-array"
)

// Stable error codes emitted by the transform package (via *engine.Error).
const (
	CodeTransformInvalid       = "TRANSFORM_INVALID"
	CodeTransformUnsupportedOp = "TRANSFORM_UNSUPPORTED_OP"
	CodeTransformParamNotFound = "TRANSFORM_PARAM_NOT_FOUND"
	CodeTransformMissingInput  = "TRANSFORM_MISSING_INPUT"
	CodeTransformTypeMismatch  = "TRANSFORM_TYPE_MISMATCH"
	CodeTransformLimitExceeded = "TRANSFORM_LIMIT_EXCEEDED"
)

// Limits bounds pipeline compilation and execution for multi-tenant safety.
// Zero/negative fields fall back to DefaultLimits().
type Limits struct {
	MaxSteps         int
	MaxArrayItems    int
	MaxTemplateDepth int
	ExprLimits       expr.Limits
}

// DefaultLimits returns conservative safety bounds sufficient for standard transform pipelines.
func DefaultLimits() Limits {
	return Limits{
		MaxSteps:         256,
		MaxArrayItems:    10000,
		MaxTemplateDepth: 32,
		ExprLimits:       expr.DefaultLimits(),
	}
}

func resolveLimits(l Limits) Limits {
	def := DefaultLimits()
	if l.MaxSteps <= 0 {
		l.MaxSteps = def.MaxSteps
	}
	if l.MaxArrayItems <= 0 {
		l.MaxArrayItems = def.MaxArrayItems
	}
	if l.MaxTemplateDepth <= 0 {
		l.MaxTemplateDepth = def.MaxTemplateDepth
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

// KindOptions configures PipelineKind for packless or custom-pack Go integration.
type KindOptions struct {
	KindID            string
	Version           string
	ParameterKind     string
	ParameterRequired bool
}

// Runner holds optional customer-registered expression functions for deterministic
// validation, compilation, and execution of transform pipelines.
type Runner struct {
	mu        sync.RWMutex
	exprFuncs map[string]expr.Func
	limits    Limits
}

var defaultRunner = NewRunner()

// NewRunner constructs a Runner seeded with built-in expr functions.
func NewRunner() *Runner {
	return &Runner{
		exprFuncs: make(map[string]expr.Func),
		limits:    DefaultLimits(),
	}
}

// SetLimits updates execution limits on r (zero/negative fields resolve to DefaultLimits()).
func (r *Runner) SetLimits(limits Limits) error {
	if r == nil {
		return newError(CodeTransformInvalid, "", "/limits", "runner cannot be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.limits = resolveLimits(limits)
	return nil
}

func (r *Runner) currentLimits() Limits {
	if r == nil {
		return DefaultLimits()
	}
	r.mu.RLock()
	l := r.limits
	r.mu.RUnlock()
	return resolveLimits(l)
}

// RegisterFunc registers a custom deterministic function callable inside step expressions.
func (r *Runner) RegisterFunc(name string, fn expr.Func) error {
	if r == nil {
		return newError(CodeTransformInvalid, "", "/func", "runner cannot be nil")
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, " \t\r\n/@()") {
		return newError(CodeTransformInvalid, "", "/func", fmt.Sprintf("invalid custom function name %q", name))
	}
	if expr.IsBuiltinFunc(name) {
		return newError(CodeTransformInvalid, "", "/func", fmt.Sprintf("cannot override built-in expr function %q", name))
	}
	if fn == nil {
		return newError(CodeTransformInvalid, "", "/func", fmt.Sprintf("custom function %q cannot be nil", name))
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.exprFuncs[name]; exists {
		return newError(CodeTransformInvalid, "", "/func", fmt.Sprintf("custom function %q is already registered", name))
	}
	r.exprFuncs[name] = fn
	return nil
}

func (r *Runner) clonedFuncs() map[string]expr.Func {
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

// PipelineSpec is the canonical parsed spec of a transform_pipeline Definition.
type PipelineSpec struct {
	Parameters *engine.Reference `json:"parameters,omitempty"`
	Mode       string            `json:"mode,omitempty"`
	Steps      []Step            `json:"steps"`
}

// Step declares a single deterministic transformation operation in a pipeline.
type Step struct {
	ID            string          `json:"id"`
	Description   string          `json:"description,omitempty"`
	Op            string          `json:"op"`
	When          string          `json:"when,omitempty"`
	Source        string          `json:"source,omitempty"`
	From          string          `json:"from,omitempty"`
	Target        string          `json:"target,omitempty"`
	Value         json.RawMessage `json:"value,omitempty"`
	Param         string          `json:"param,omitempty"`
	Expr          string          `json:"expr,omitempty"`
	Default       json.RawMessage `json:"default,omitempty"`
	Required      bool            `json:"required,omitempty"`
	OmitIfNull    bool            `json:"omitIfNull,omitempty"`
	OmitIfMissing bool            `json:"omitIfMissing,omitempty"`
	Template      any             `json:"template,omitempty"`
	Filter        string          `json:"filter,omitempty"`
	ItemExpr      string          `json:"itemExpr,omitempty"`
	ItemTemplate  any             `json:"itemTemplate,omitempty"`
}

// StepTrace records the execution outcome and accessed parameters of a single step.
type StepTrace struct {
	StepID     string   `json:"stepId"`
	Op         string   `json:"op"`
	Target     string   `json:"target,omitempty"`
	Applied    bool     `json:"applied"`
	Skipped    bool     `json:"skipped,omitempty"`
	ItemsIn    int      `json:"itemsIn,omitempty"`
	ItemsOut   int      `json:"itemsOut,omitempty"`
	ParamPaths []string `json:"paramPaths,omitempty"`
}

// Result is the deterministic transformation output and provenance-linked execution trace.
type Result struct {
	PipelineRef         engine.Reference             `json:"pipelineRef"`
	Mode                string                       `json:"mode"`
	Output              map[string]any               `json:"output"`
	ParameterProvenance map[string]engine.Provenance `json:"parameterProvenance,omitempty"`
	Trace               []StepTrace                  `json:"trace"`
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
