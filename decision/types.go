package decision

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

// Default Kind identifiers and versions for the standard Decision Engine pack.
const (
	DefaultKindID          = "decision_table"
	DefaultKindVersion     = "1.0.0"
	DefaultParameterKindID = "threshold_profile"
)

// Supported hit policies for decision table evaluation.
const (
	HitPolicyFirst    = "first"
	HitPolicyUnique   = "unique"
	HitPolicyCollect  = "collect"
	HitPolicyPriority = "priority"
)

// Supported condition operators for decision rules.
const (
	OpEq          = "eq"
	OpNeq         = "neq"
	OpGt          = "gt"
	OpGte         = "gte"
	OpLt          = "lt"
	OpLte         = "lte"
	OpIn          = "in"
	OpNotIn       = "not_in"
	OpContains    = "contains"
	OpNotContains = "not_contains"
	OpStartsWith  = "starts_with"
	OpEndsWith    = "ends_with"
	OpMatches     = "matches"
	OpNotMatches  = "not_matches"
	OpExists      = "exists"
	OpNotExists   = "not_exists"
)

// Stable error codes emitted by the decision package (via *engine.Error).
const (
	CodeDecisionInvalid              = "DECISION_INVALID"
	CodeDecisionUnsupportedHitPolicy = "DECISION_UNSUPPORTED_HIT_POLICY"
	CodeDecisionUnsupportedOp        = "DECISION_UNSUPPORTED_OP"
	CodeDecisionParamNotFound        = "DECISION_PARAM_NOT_FOUND"
	CodeDecisionTypeMismatch         = "DECISION_TYPE_MISMATCH"
	CodeDecisionAmbiguousMatch       = "DECISION_AMBIGUOUS_MATCH"
	CodeDecisionLimitExceeded        = "DECISION_LIMIT_EXCEEDED"
)

// Limits bounds decision table compilation and evaluation for multi-tenant safety.
// Zero/negative fields fall back to DefaultLimits().
type Limits struct {
	MaxRules          int
	MaxConditionDepth int
	ExprLimits        expr.Limits
}

// DefaultLimits returns conservative safety bounds sufficient for standard decision tables.
func DefaultLimits() Limits {
	return Limits{
		MaxRules:          1000,
		MaxConditionDepth: 32,
		ExprLimits:        expr.DefaultLimits(),
	}
}

func resolveLimits(l Limits) Limits {
	def := DefaultLimits()
	if l.MaxRules <= 0 {
		l.MaxRules = def.MaxRules
	}
	if l.MaxConditionDepth <= 0 {
		l.MaxConditionDepth = def.MaxConditionDepth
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

// KindOptions configures DecisionTableKind for packless or custom-pack Go integration.
type KindOptions struct {
	KindID               string
	Version              string
	ParameterKind        string
	ParameterRequired    bool
	CustomOperators      []string
	CustomUnaryOperators []string
	AllowCustomOperators bool
}

// OperatorFunc evaluates a custom customer-defined decision operator deterministically.
// For Unary operators, expected is nil.
type OperatorFunc func(actual, expected any) (bool, error)

// OperatorDef registers a named custom decision operator on an Evaluator.
type OperatorDef struct {
	Name             string
	Unary            bool
	ValidateExpected func(expected any) error
	Eval             OperatorFunc
}

// Evaluator holds optional customer-registered decision operators and expression functions
// for deterministic validation and execution of decision tables.
type Evaluator struct {
	mu        sync.RWMutex
	operators map[string]OperatorDef
	exprFuncs map[string]expr.Func
	limits    Limits
}

var defaultEvaluator = NewEvaluator()

// NewEvaluator constructs an Evaluator seeded with all built-in decision operators and functions.
func NewEvaluator() *Evaluator {
	return &Evaluator{
		operators: make(map[string]OperatorDef),
		exprFuncs: make(map[string]expr.Func),
		limits:    DefaultLimits(),
	}
}

// SetLimits updates execution limits on e (zero/negative fields resolve to DefaultLimits()).
func (e *Evaluator) SetLimits(limits Limits) error {
	if e == nil {
		return newError(CodeDecisionInvalid, "", "/limits", "evaluator cannot be nil")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.limits = resolveLimits(limits)
	return nil
}

func (e *Evaluator) currentLimits() Limits {
	if e == nil {
		return DefaultLimits()
	}
	e.mu.RLock()
	l := e.limits
	e.mu.RUnlock()
	return resolveLimits(l)
}

// RegisterOperator registers a custom deterministic condition operator on e.
func (e *Evaluator) RegisterOperator(def OperatorDef) error {
	if e == nil {
		return newError(CodeDecisionInvalid, "", "/op", "evaluator cannot be nil")
	}
	name := def.Name
	if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, " \t\r\n/@") {
		return newError(CodeDecisionInvalid, "", "/op", fmt.Sprintf("invalid custom operator name %q", name))
	}
	if isBuiltinOp(name) {
		return newError(CodeDecisionInvalid, "", "/op", fmt.Sprintf("cannot override built-in operator %q", name))
	}
	if def.Eval == nil {
		return newError(CodeDecisionInvalid, "", "/op", fmt.Sprintf("custom operator %q requires non-nil Eval function", name))
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.operators[name]; exists {
		return newError(CodeDecisionInvalid, "", "/op", fmt.Sprintf("custom operator %q is already registered", name))
	}
	e.operators[name] = def
	return nil
}

// RegisterFunc registers a custom deterministic function callable inside {"$expr": "..."} outputs.
func (e *Evaluator) RegisterFunc(name string, fn expr.Func) error {
	if e == nil {
		return newError(CodeDecisionInvalid, "", "/func", "evaluator cannot be nil")
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || strings.ContainsAny(name, " \t\r\n/@()") {
		return newError(CodeDecisionInvalid, "", "/func", fmt.Sprintf("invalid custom function name %q", name))
	}
	if expr.IsBuiltinFunc(name) {
		return newError(CodeDecisionInvalid, "", "/func", fmt.Sprintf("cannot override built-in expr function %q", name))
	}
	if fn == nil {
		return newError(CodeDecisionInvalid, "", "/func", fmt.Sprintf("custom function %q cannot be nil", name))
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.exprFuncs[name]; exists {
		return newError(CodeDecisionInvalid, "", "/func", fmt.Sprintf("custom function %q is already registered", name))
	}
	e.exprFuncs[name] = fn
	return nil
}

func (e *Evaluator) lookupOperator(op string) (OperatorDef, bool) {
	if e == nil {
		return OperatorDef{}, false
	}
	e.mu.RLock()
	def, ok := e.operators[op]
	e.mu.RUnlock()
	return def, ok
}

func (e *Evaluator) clonedFuncs() map[string]expr.Func {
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

// TableSpec is the canonical parsed spec of a decision_table Definition.
type TableSpec struct {
	Parameters    *engine.Reference `json:"parameters,omitempty"`
	HitPolicy     string            `json:"hitPolicy"`
	Rules         []Rule            `json:"rules"`
	DefaultOutput map[string]any    `json:"defaultOutput,omitempty"`
}

// Rule declares a single conditional rule row in a decision table.
type Rule struct {
	ID          string         `json:"id"`
	Description string         `json:"description,omitempty"`
	Priority    int            `json:"priority,omitempty"`
	When        ConditionNode  `json:"when"`
	Output      map[string]any `json:"output"`
}

// ConditionNode represents either a boolean combinator (All, Any, Not), an expression
// predicate (Expr), or a leaf check (Field + Op).
type ConditionNode struct {
	All        []ConditionNode `json:"all,omitempty"`
	Any        []ConditionNode `json:"any,omitempty"`
	Not        *ConditionNode  `json:"not,omitempty"`
	Expr       string          `json:"expr,omitempty"`
	Field      string          `json:"field,omitempty"`
	Op         string          `json:"op,omitempty"`
	Value      json.RawMessage `json:"value,omitempty"`
	Param      string          `json:"param,omitempty"`
	InputField string          `json:"inputField,omitempty"`
}

// ConditionTrace records the evaluation result and optional Orphyl Provenance of a single leaf check.
type ConditionTrace struct {
	Field         string             `json:"field,omitempty"`
	Op            string             `json:"op,omitempty"`
	Expr          string             `json:"expr,omitempty"`
	Missing       bool               `json:"missing,omitempty"`
	InputFieldRef string             `json:"inputFieldRef,omitempty"`
	Actual        *any               `json:"actual,omitempty"`
	Expected      *any               `json:"expected,omitempty"`
	ParamPath     string             `json:"paramPath,omitempty"`
	ParamSource   *engine.Provenance `json:"paramSource,omitempty"`
	Passed        bool               `json:"passed"`
}

// RuleTrace records the evaluation outcome and leaf condition checks of a single rule.
type RuleTrace struct {
	RuleID     string           `json:"ruleId"`
	Priority   int              `json:"priority,omitempty"`
	Matched    bool             `json:"matched"`
	Conditions []ConditionTrace `json:"conditions"`
}

// Result is the deterministic evaluation output and provenance-linked audit trace.
type Result struct {
	DecisionRef         engine.Reference             `json:"decisionRef"`
	HitPolicy           string                       `json:"hitPolicy"`
	Matched             bool                         `json:"matched"`
	UsedDefault         bool                         `json:"usedDefault,omitempty"`
	MatchedRuleIDs      []string                     `json:"matchedRuleIds"`
	Output              map[string]any               `json:"output,omitempty"`
	Outputs             []map[string]any             `json:"outputs,omitempty"`
	ParameterProvenance map[string]engine.Provenance `json:"parameterProvenance,omitempty"`
	Trace               []RuleTrace                  `json:"trace"`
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
