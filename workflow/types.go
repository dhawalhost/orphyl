package workflow

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
	"github.com/dhawalhost/orphyl/template"
	"github.com/dhawalhost/orphyl/transform"
)

// Default Kind identifiers and versions for the standard Workflow Engine pack.
const (
	DefaultKindID          = "workflow_spec"
	DefaultKindVersion     = "1.0.0"
	DefaultParameterKindID = "workflow_config"
)

// Supported step types inside a workflow_spec Definition.
const (
	StepDecision  = "decision"
	StepTransform = "transform"
	StepTemplate  = "template"
	StepAction    = "action"
	StepSet       = "set"
)

// Step execution statuses emitted in StepResult.
const (
	StatusCompleted = "completed"
	StatusSkipped   = "skipped"
	StatusDryRun    = "dry_run"
)

// Reasons a step was skipped during workflow execution.
const (
	SkipReasonWhenFalse         = "when_false"
	SkipReasonDependencySkipped = "dependency_skipped"
)

// Stable error codes emitted by the workflow package (via *engine.Error).
const (
	CodeWorkflowInvalid           = "WORKFLOW_INVALID"
	CodeWorkflowCycleDetected     = "WORKFLOW_CYCLE_DETECTED"
	CodeWorkflowUnknownDependency = "WORKFLOW_UNKNOWN_DEPENDENCY"
	CodeWorkflowParamNotFound     = "WORKFLOW_PARAM_NOT_FOUND"
	CodeWorkflowUnknownAction     = "WORKFLOW_UNKNOWN_ACTION"
	CodeWorkflowActionFailed      = "WORKFLOW_ACTION_FAILED"
	CodeWorkflowLimitExceeded     = "WORKFLOW_LIMIT_EXCEEDED"
)

// Limits bounds workflow compilation and expression evaluation for multi-tenant safety.
// Zero/negative fields fall back to DefaultLimits().
type Limits struct {
	MaxSteps         int
	MaxTemplateDepth int
	ExprLimits       expr.Limits
}

// DefaultLimits returns conservative safety bounds sufficient for standard workflow DAGs.
func DefaultLimits() Limits {
	return Limits{
		MaxSteps:         256,
		MaxTemplateDepth: 32,
		ExprLimits:       expr.DefaultLimits(),
	}
}

func resolveLimits(l Limits) Limits {
	def := DefaultLimits()
	if l.MaxSteps <= 0 {
		l.MaxSteps = def.MaxSteps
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

// ActionFunc is a host-registered handler invoked by "action" steps during live workflow execution.
// Outputs referenced by downstream `out('/<step>/output/...')` expressions should return
// JSON-compatible values (such as map[string]any, map[string]string, []any, []string, or scalars).
type ActionFunc func(ctx context.Context, input map[string]any, params any) (any, error)

// KindOptions configures WorkflowKind for packless or custom-pack Go integration.
type KindOptions struct {
	KindID            string
	Version           string
	ParameterKind     string
	ParameterRequired bool
	DecisionKind      string
	TransformKind     string
	TemplateKind      string
}

// RunOptions controls runtime execution behavior such as dry-run mode.
type RunOptions struct {
	DryRun bool
}

// Option configures an Engine constructed by NewEngine.
type Option func(*Engine)

// WithDecisionEvaluator sets the decision.Evaluator used to validate, compile, and run decision steps.
func WithDecisionEvaluator(eval *decision.Evaluator) Option {
	return func(e *Engine) {
		if eval != nil {
			e.decisionEval = eval
		}
	}
}

// WithTransformRunner sets the transform.Runner used to validate, compile, and run transform steps.
func WithTransformRunner(run *transform.Runner) Option {
	return func(e *Engine) {
		if run != nil {
			e.transformRun = run
		}
	}
}

// WithTemplateRenderer sets the template.Renderer used to validate, compile, and render template steps.
func WithTemplateRenderer(rend *template.Renderer) Option {
	return func(e *Engine) {
		if rend != nil {
			e.templateRend = rend
		}
	}
}

// WithLimits sets execution guardrails enforced during workflow compilation and evaluation.
func WithLimits(limits Limits) Option {
	return func(e *Engine) {
		e.limits = resolveLimits(limits)
	}
}

// Engine holds optional host-registered expression functions, action handlers, and
// sub-engine instances for validating, compiling, and running workflows.
type Engine struct {
	mu           sync.RWMutex
	exprFuncs    map[string]expr.Func
	actions      map[string]ActionFunc
	decisionEval *decision.Evaluator
	transformRun *transform.Runner
	templateRend *template.Renderer
	limits       Limits
}

var defaultEngine = NewEngine()

// NewEngine constructs a workflow Engine initialized with default or caller-supplied sub-engines.
func NewEngine(opts ...Option) *Engine {
	e := &Engine{
		exprFuncs: make(map[string]expr.Func),
		actions:   make(map[string]ActionFunc),
		limits:    DefaultLimits(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	if e.decisionEval == nil {
		e.decisionEval = decision.NewEvaluator()
	}
	if e.transformRun == nil {
		e.transformRun = transform.NewRunner()
	}
	if e.templateRend == nil {
		e.templateRend = template.NewRenderer()
	}
	return e
}

// RegisterFunc registers a custom deterministic function callable inside workflow expressions
// (`when`, `inputExpr`, and `$expr` fields inside `inputMap`, `set`, and `output`).
func (e *Engine) RegisterFunc(name string, fn expr.Func) error {
	if e == nil {
		return newError(CodeWorkflowInvalid, "", "/func", "workflow engine cannot be nil")
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, " \t\r\n/@()") {
		return newError(CodeWorkflowInvalid, "", "/func", fmt.Sprintf("invalid custom function name %q", name))
	}
	if expr.IsBuiltinFunc(name) {
		return newError(CodeWorkflowInvalid, "", "/func", fmt.Sprintf("cannot override built-in expr function %q", name))
	}
	if fn == nil {
		return newError(CodeWorkflowInvalid, "", "/func", fmt.Sprintf("custom function %q cannot be nil", name))
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.exprFuncs[name]; exists {
		return newError(CodeWorkflowInvalid, "", "/func", fmt.Sprintf("custom function %q is already registered", name))
	}
	e.exprFuncs[name] = fn
	return nil
}

func validateActionName(name string) bool {
	trimmed := strings.TrimSpace(name)
	return trimmed != "" && trimmed == name && !strings.ContainsAny(name, " \t\r\n/@()")
}

// RegisterAction registers a named host handler for "action" workflow steps.
func (e *Engine) RegisterAction(name string, fn ActionFunc) error {
	if e == nil {
		return newError(CodeWorkflowInvalid, "", "/action", "workflow engine cannot be nil")
	}
	if !validateActionName(name) {
		return newError(CodeWorkflowInvalid, "", "/action", fmt.Sprintf("invalid action name %q", name))
	}
	if fn == nil {
		return newError(CodeWorkflowInvalid, "", "/action", fmt.Sprintf("action %q handler cannot be nil", name))
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.actions[name]; exists {
		return newError(CodeWorkflowInvalid, "", "/action", fmt.Sprintf("action %q is already registered", name))
	}
	e.actions[name] = fn
	return nil
}

// SetLimits updates execution limits on e (zero/negative fields resolve to DefaultLimits()).
func (e *Engine) SetLimits(limits Limits) error {
	if e == nil {
		return newError(CodeWorkflowInvalid, "", "/limits", "workflow engine cannot be nil")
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

func (e *Engine) clonedActions() map[string]ActionFunc {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if len(e.actions) == 0 {
		return nil
	}
	cp := make(map[string]ActionFunc, len(e.actions))
	for k, v := range e.actions {
		cp[k] = v
	}
	return cp
}

// WorkflowSpec is the canonical parsed spec of a workflow_spec Definition.
type WorkflowSpec struct {
	Parameters *engine.Reference `json:"parameters,omitempty"`
	Steps      []StepSpec        `json:"steps"`
	Output     map[string]any    `json:"output,omitempty"`
}

// StepSpec describes one node in the workflow execution DAG.
type StepSpec struct {
	ID              string            `json:"id"`
	Type            string            `json:"type"`
	DependsOn       []string          `json:"dependsOn,omitempty"`
	When            string            `json:"when,omitempty"`
	RunOnSkippedDep bool              `json:"runOnSkippedDep,omitempty"`
	DecisionRef     *engine.Reference `json:"decisionRef,omitempty"`
	TransformRef    *engine.Reference `json:"transformRef,omitempty"`
	TemplateRef     *engine.Reference `json:"templateRef,omitempty"`
	Action          string            `json:"action,omitempty"`
	InputExpr       string            `json:"inputExpr,omitempty"`
	InputMap        map[string]any    `json:"inputMap,omitempty"`
	Set             map[string]any    `json:"set,omitempty"`
}

// StepResult captures the outcome and provenance of a single workflow step.
type StepResult struct {
	ID                  string                       `json:"id"`
	Type                string                       `json:"type"`
	Status              string                       `json:"status"`
	SkipReason          string                       `json:"skipReason,omitempty"`
	TargetRef           *engine.Reference            `json:"targetRef,omitempty"`
	Action              string                       `json:"action,omitempty"`
	Output              any                          `json:"output,omitempty"`
	SlotProvenance      map[string]engine.Provenance `json:"slotProvenance,omitempty"`
	ParameterProvenance map[string]engine.Provenance `json:"parameterProvenance,omitempty"`
}

// Result is the deterministic workflow execution result and provenance audit trail.
type Result struct {
	WorkflowRef         engine.Reference             `json:"workflowRef"`
	ExecutionOrder      []string                     `json:"executionOrder"`
	Steps               map[string]StepResult        `json:"steps"`
	Output              map[string]any               `json:"output,omitempty"`
	DryRun              bool                         `json:"dryRun"`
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
