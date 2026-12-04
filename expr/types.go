package expr

import (
	"fmt"
	"sort"

	"github.com/dhawalhost/orphyl/engine"
)

// Stable error codes emitted by the expr package (via *engine.Error).
const (
	CodeExprSyntax       = "EXPR_SYNTAX"
	CodeExprEval         = "EXPR_EVAL"
	CodeExprTypeMismatch = "EXPR_TYPE_MISMATCH"
	CodeExprUnknownFunc  = "EXPR_UNKNOWN_FUNC"
)

// Func is a customer-supplied deterministic function callable from expressions.
type Func func(args []any) (any, error)

// Env provides runtime data to Program evaluation.
type Env struct {
	Input         map[string]any
	Params        any
	Spec          any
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
	if p == nil || p.root == nil {
		return nil
	}
	seen := make(map[string]bool)
	collectParamPointers(p.root, seen)
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for ptr := range seen {
		out = append(out, ptr)
	}
	sort.Strings(out)
	return out
}

// Eval evaluates the compiled expression against env using built-in functions only.
func (p *Program) Eval(env Env) (any, error) {
	return p.EvalWithFuncs(env, nil)
}

// EvalWithFuncs evaluates the compiled expression against env with optional custom functions.
func (p *Program) EvalWithFuncs(env Env, custom map[string]Func) (any, error) {
	if p == nil || p.root == nil {
		return nil, newError(CodeExprEval, "", "cannot evaluate nil expression program")
	}
	return evalNode(p.root, env, custom)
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
