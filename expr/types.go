package expr

import (
	"fmt"
	"sort"

	"github.com/dhawalhost/orphyl/engine"
)

// Stable error codes emitted by the expr package (via *engine.Error).
const (
	CodeExprSyntax        = "EXPR_SYNTAX"
	CodeExprEval          = "EXPR_EVAL"
	CodeExprTypeMismatch  = "EXPR_TYPE_MISMATCH"
	CodeExprUnknownFunc   = "EXPR_UNKNOWN_FUNC"
	CodeExprLimitExceeded = "EXPR_LIMIT_EXCEEDED"
)

// Limits bounds expression parsing and deterministic evaluation to protect multi-tenant hosts
// from pathological or deeply nested user-authored expressions. Zero/negative fields use DefaultLimits().
type Limits struct {
	MaxSourceBytes int
	MaxASTDepth    int
	MaxASTNodes    int
	MaxEvalSteps   int
	MaxStringBytes int
}

// DefaultLimits returns conservative safety bounds sufficient for standard production expressions.
func DefaultLimits() Limits {
	return Limits{
		MaxSourceBytes: 64 * 1024,
		MaxASTDepth:    64,
		MaxASTNodes:    2048,
		MaxEvalSteps:   10000,
		MaxStringBytes: 1 << 20,
	}
}

func resolveLimits(l Limits) Limits {
	def := DefaultLimits()
	if l.MaxSourceBytes <= 0 {
		l.MaxSourceBytes = def.MaxSourceBytes
	}
	if l.MaxASTDepth <= 0 {
		l.MaxASTDepth = def.MaxASTDepth
	}
	if l.MaxASTNodes <= 0 {
		l.MaxASTNodes = def.MaxASTNodes
	}
	if l.MaxEvalSteps <= 0 {
		l.MaxEvalSteps = def.MaxEvalSteps
	}
	if l.MaxStringBytes <= 0 {
		l.MaxStringBytes = def.MaxStringBytes
	}
	return l
}

// Func is a customer-supplied deterministic function callable from expressions.
type Func func(args []any) (any, error)

// Env provides runtime data to Program evaluation.
type Env struct {
	Input         map[string]any
	Params        any
	Spec          any
	Item          any
	HasItem       bool
	Out           any
	OnParamAccess func(ptr string)
}

// Program is a parsed, immutable expression AST ready for pure, deterministic evaluation.
type Program struct {
	source string
	root   node
}

// String returns the original source text of the compiled expression.
func (p *Program) String() string {
	if p == nil {
		return ""
	}
	return p.source
}

// ParamPointers returns the sorted, deduplicated list of static JSON pointer strings
// passed to param(...) or has_param(...) within this expression.
func (p *Program) ParamPointers() []string {
	req, opt := p.paramSets()
	if len(req) == 0 && len(opt) == 0 {
		return nil
	}
	union := make(map[string]bool, len(req)+len(opt))
	for k := range req {
		union[k] = true
	}
	for k := range opt {
		union[k] = true
	}
	return sortedMapKeys(union)
}

// OptionalParamPointers returns the sorted, deduplicated list of static JSON pointer
// strings passed to has_param(...) within this expression.
func (p *Program) OptionalParamPointers() []string {
	_, opt := p.paramSets()
	return sortedMapKeys(opt)
}

// RequiredParamPointers returns the sorted, deduplicated list of static JSON pointer strings
// passed to param(...) that are not guarded by has_param(...) within this expression.
func (p *Program) RequiredParamPointers() []string {
	req, opt := p.paramSets()
	if len(req) == 0 {
		return nil
	}
	filtered := make(map[string]bool, len(req))
	for k := range req {
		if !opt[k] {
			filtered[k] = true
		}
	}
	return sortedMapKeys(filtered)
}

func (p *Program) paramSets() (map[string]bool, map[string]bool) {
	if p == nil || p.root == nil {
		return nil, nil
	}
	req := make(map[string]bool)
	opt := make(map[string]bool)
	collectParamPointers(p.root, req, opt)
	return req, opt
}

func sortedMapKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Eval evaluates the compiled expression against env using built-in functions only.
func (p *Program) Eval(env Env) (any, error) {
	return p.EvalWithLimits(env, nil, DefaultLimits())
}

// EvalWithFuncs evaluates the compiled expression against env with optional custom functions.
func (p *Program) EvalWithFuncs(env Env, custom map[string]Func) (any, error) {
	return p.EvalWithLimits(env, custom, DefaultLimits())
}

// EvalWithLimits evaluates the compiled expression against env with optional custom functions
// and enforced execution limits.
func (p *Program) EvalWithLimits(env Env, custom map[string]Func, limits Limits) (any, error) {
	if p == nil || p.root == nil {
		return nil, newError(CodeExprEval, "", "cannot evaluate nil expression program")
	}
	st := &evalState{limits: resolveLimits(limits)}
	return evalNode(p.root, env, custom, st)
}

// NewSpecValidator compiles expression into an engine.SpecValidator hook that evaluates
// against a Definition's decoded spec (accessible via spec("/...")). Non-boolean results or
// false evaluations return engine.CodeConstraintViolation at errPath.
func NewSpecValidator(expression, errPath, message string) (engine.SpecValidator, error) {
	prog, err := Parse(expression)
	if err != nil {
		return nil, err
	}
	if errPath == "" {
		errPath = "/spec"
	}
	return func(artifact string, specJSON []byte) error {
		doc, err := engine.DecodeJSON(specJSON)
		if err != nil {
			return &engine.Error{
				Code:     engine.CodeDefInvalid,
				Artifact: artifact,
				Path:     "/spec",
				Message:  "failed to decode spec for expression validator",
				Cause:    err,
			}
		}
		val, err := prog.Eval(Env{Spec: doc})
		if err != nil {
			return &engine.Error{
				Code:     engine.CodeConstraintViolation,
				Artifact: artifact,
				Path:     errPath,
				Message:  fmt.Sprintf("validator expression failed: %v", err),
				Cause:    err,
			}
		}
		passed, ok := val.(bool)
		if !ok {
			return &engine.Error{
				Code:     engine.CodeConstraintViolation,
				Artifact: artifact,
				Path:     errPath,
				Message:  fmt.Sprintf("validator expression must return boolean, got %T", val),
			}
		}
		if !passed {
			msg := message
			if msg == "" {
				msg = fmt.Sprintf("spec failed expression constraint %q", prog.String())
			}
			return &engine.Error{
				Code:     engine.CodeConstraintViolation,
				Artifact: artifact,
				Path:     errPath,
				Message:  msg,
			}
		}
		return nil
	}, nil
}

// ConstraintSpec declares a serialized expression validator rule for a Kind.
type ConstraintSpec struct {
	Expression string `json:"expression"`
	Path       string `json:"path,omitempty"`
	Message    string `json:"message,omitempty"`
}

// RegisterSpecValidators compiles all specs atomically via NewSpecValidator and registers
// each onto registry for (kindID, version). If any expression has a syntax error, no
// validators are registered.
func RegisterSpecValidators(registry *engine.KindRegistry, kindID, version string, specs []ConstraintSpec) error {
	if registry == nil {
		return newError(CodeExprEval, "", "registry cannot be nil")
	}
	compiled := make([]engine.SpecValidator, 0, len(specs))
	for _, s := range specs {
		fn, err := NewSpecValidator(s.Expression, s.Path, s.Message)
		if err != nil {
			return err
		}
		compiled = append(compiled, fn)
	}
	for _, fn := range compiled {
		if err := registry.RegisterValidator(kindID, version, fn); err != nil {
			return err
		}
	}
	return nil
}

func newError(code, path, msg string) *engine.Error {
	return &engine.Error{
		Code:    code,
		Path:    path,
		Message: msg,
	}
}

func wrapError(code, path, msg string, cause error) *engine.Error {
	return &engine.Error{
		Code:    code,
		Path:    path,
		Message: msg,
		Cause:   cause,
	}
}
