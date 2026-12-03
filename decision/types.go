package decision

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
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
	OpEq        = "eq"
	OpNeq       = "neq"
	OpGt        = "gt"
	OpGte       = "gte"
	OpLt        = "lt"
	OpLte       = "lte"
	OpIn        = "in"
	OpNotIn     = "not_in"
	OpContains  = "contains"
	OpExists    = "exists"
	OpNotExists = "not_exists"
)

// Stable error codes emitted by the decision package (via *engine.Error).
const (
	CodeDecisionInvalid              = "DECISION_INVALID"
	CodeDecisionUnsupportedHitPolicy = "DECISION_UNSUPPORTED_HIT_POLICY"
	CodeDecisionUnsupportedOp        = "DECISION_UNSUPPORTED_OP"
	CodeDecisionParamNotFound        = "DECISION_PARAM_NOT_FOUND"
	CodeDecisionTypeMismatch         = "DECISION_TYPE_MISMATCH"
	CodeDecisionAmbiguousMatch       = "DECISION_AMBIGUOUS_MATCH"
)

// KindOptions configures DecisionTableKind for packless or custom-pack Go integration.
type KindOptions struct {
	KindID            string
	Version           string
	ParameterKind     string
	ParameterRequired bool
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

// ConditionNode represents either a boolean combinator (All, Any, Not) or a leaf check (Field + Op).
type ConditionNode struct {
	All   []ConditionNode `json:"all,omitempty"`
	Any   []ConditionNode `json:"any,omitempty"`
	Not   *ConditionNode  `json:"not,omitempty"`
	Field string          `json:"field,omitempty"`
	Op    string          `json:"op,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
	Param string          `json:"param,omitempty"`
}

// ConditionTrace records the evaluation result and optional Orphyl Provenance of a single leaf check.
type ConditionTrace struct {
	Field       string             `json:"field"`
	Op          string             `json:"op"`
	Missing     bool               `json:"missing,omitempty"`
	Actual      *any               `json:"actual,omitempty"`
	Expected    *any               `json:"expected,omitempty"`
	ParamPath   string             `json:"paramPath,omitempty"`
	ParamSource *engine.Provenance `json:"paramSource,omitempty"`
	Passed      bool               `json:"passed"`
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
