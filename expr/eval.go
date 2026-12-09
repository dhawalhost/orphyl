package expr

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dhawalhost/orphyl/engine"
)

var builtinFuncs = map[string]bool{
	"input":       true,
	"has_input":   true,
	"param":       true,
	"has_param":   true,
	"spec":        true,
	"has_spec":    true,
	"item":        true,
	"has_item":    true,
	"out":         true,
	"has_out":     true,
	"if":          true,
	"coalesce":    true,
	"lower":       true,
	"upper":       true,
	"trim":        true,
	"concat":      true,
	"split":       true,
	"join":        true,
	"contains":    true,
	"starts_with": true,
	"ends_with":   true,
	"matches":     true,
	"replace":     true,
	"len":         true,
	"min":         true,
	"max":         true,
	"abs":         true,
	"round":       true,
	"floor":       true,
	"ceil":        true,
	"to_string":   true,
	"to_number":   true,
}

// IsBuiltinFunc reports whether name is reserved by a built-in expr function.
func IsBuiltinFunc(name string) bool {
	return builtinFuncs[name]
}

type evalState struct {
	steps  int
	limits Limits
}

func (s *evalState) step() error {
	s.steps++
	if s.steps > s.limits.MaxEvalSteps {
		return newError(CodeExprLimitExceeded, "", fmt.Sprintf("expression evaluation exceeded max steps (%d)", s.limits.MaxEvalSteps))
	}
	return nil
}

func (s *evalState) checkStringBytes(n int) error {
	if n > s.limits.MaxStringBytes {
		return newError(CodeExprLimitExceeded, "", fmt.Sprintf("expression string size %d exceeds max %d bytes", n, s.limits.MaxStringBytes))
	}
	return nil
}

func evalNode(n node, env Env, custom map[string]Func, st *evalState) (any, error) {
	if err := st.step(); err != nil {
		return nil, err
	}
	switch cur := n.(type) {
	case *literalNode:
		return cur.val, nil

	case *arrayNode:
		out := make([]any, len(cur.elems))
		for i, el := range cur.elems {
			v, err := evalNode(el, env, custom, st)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil

	case *unaryNode:
		v, err := evalNode(cur.expr, env, custom, st)
		if err != nil {
			return nil, err
		}
		if cur.op == tokBang {
			b, ok := v.(bool)
			if !ok {
				return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("unary '!' requires boolean operand, got %T", v))
			}
			return !b, nil
		}
		r, ok := toRat(v)
		if !ok {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("unary '-' requires numeric operand, got %T", v))
		}
		return ratToJSONNumber(new(big.Rat).Neg(r)), nil

	case *ternaryNode:
		cv, err := evalNode(cur.cond, env, custom, st)
		if err != nil {
			return nil, err
		}
		cb, ok := cv.(bool)
		if !ok {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("ternary condition requires boolean, got %T", cv))
		}
		if cb {
			return evalNode(cur.thenExpr, env, custom, st)
		}
		return evalNode(cur.elseExpr, env, custom, st)

	case *binaryNode:
		return evalBinary(cur, env, custom, st)

	case *callNode:
		return evalCall(cur, env, custom, st)

	default:
		return nil, newError(CodeExprEval, "", fmt.Sprintf("unsupported AST node %T", n))
	}
}

func evalBinary(cur *binaryNode, env Env, custom map[string]Func, st *evalState) (any, error) {
	// Short-circuit boolean operators.
	if cur.op == tokAnd || cur.op == tokOr {
		lv, err := evalNode(cur.left, env, custom, st)
		if err != nil {
			return nil, err
		}
		lb, ok := lv.(bool)
		if !ok {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("logical operator requires boolean left operand, got %T", lv))
		}
		if cur.op == tokAnd && !lb {
			return false, nil
		}
		if cur.op == tokOr && lb {
			return true, nil
		}
		rv, err := evalNode(cur.right, env, custom, st)
		if err != nil {
			return nil, err
		}
		rb, ok := rv.(bool)
		if !ok {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("logical operator requires boolean right operand, got %T", rv))
		}
		return rb, nil
	}

	lv, err := evalNode(cur.left, env, custom, st)
	if err != nil {
		return nil, err
	}
	rv, err := evalNode(cur.right, env, custom, st)
	if err != nil {
		return nil, err
	}

	switch cur.op {
	case tokEQ:
		return valuesEqual(lv, rv), nil
	case tokNEQ:
		return !valuesEqual(lv, rv), nil
	case tokPlus:
		if ls, okL := lv.(string); okL {
			rs, okR := rv.(string)
			if !okR {
				return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("cannot concatenate string with %T", rv))
			}
			if len(ls) > st.limits.MaxStringBytes || len(rs) > st.limits.MaxStringBytes-len(ls) {
				return nil, st.checkStringBytes(st.limits.MaxStringBytes + 1)
			}
			return ls + rs, nil
		}
		return evalArithmetic(cur.op, lv, rv)
	case tokMinus, tokMul, tokDiv, tokMod:
		return evalArithmetic(cur.op, lv, rv)
	case tokLT, tokLTE, tokGT, tokGTE:
		lr, okL := toRat(lv)
		if !okL {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("comparison requires numeric left operand, got %T", lv))
		}
		rr, okR := toRat(rv)
		if !okR {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("comparison requires numeric right operand, got %T", rv))
		}
		cmp := lr.Cmp(rr)
		switch cur.op {
		case tokLT:
			return cmp < 0, nil
		case tokLTE:
			return cmp <= 0, nil
		case tokGT:
			return cmp > 0, nil
		default:
			return cmp >= 0, nil
		}
	default:
		return nil, newError(CodeExprEval, "", "unsupported binary operator")
	}
}

func evalArithmetic(op tokenKind, lv, rv any) (any, error) {
	lr, okL := toRat(lv)
	if !okL {
		return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("arithmetic operator requires numeric left operand, got %T", lv))
	}
	rr, okR := toRat(rv)
	if !okR {
		return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("arithmetic operator requires numeric right operand, got %T", rv))
	}
	switch op {
	case tokPlus:
		return ratToJSONNumber(new(big.Rat).Add(lr, rr)), nil
	case tokMinus:
		return ratToJSONNumber(new(big.Rat).Sub(lr, rr)), nil
	case tokMul:
		return ratToJSONNumber(new(big.Rat).Mul(lr, rr)), nil
	case tokDiv:
		if rr.Sign() == 0 {
			return nil, newError(CodeExprEval, "", "division by zero")
		}
		return ratToJSONNumber(new(big.Rat).Quo(lr, rr)), nil
	case tokMod:
		if !lr.IsInt() || !rr.IsInt() {
			return nil, newError(CodeExprTypeMismatch, "", "modulo operator '%' requires integer operands")
		}
		if rr.Sign() == 0 {
			return nil, newError(CodeExprEval, "", "modulo by zero")
		}
		rem := new(big.Int).Rem(lr.Num(), rr.Num())
		return json.Number(rem.String()), nil
	default:
		return nil, newError(CodeExprEval, "", "unsupported arithmetic operator")
	}
}

func evalCall(cur *callNode, env Env, custom map[string]Func, st *evalState) (any, error) {
	// Lazy-evaluated built-in functions:
	switch cur.name {
	case "if":
		if len(cur.args) != 3 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("if() expects 3 arguments, got %d", len(cur.args)))
		}
		cv, err := evalNode(cur.args[0], env, custom, st)
		if err != nil {
			return nil, err
		}
		cb, ok := cv.(bool)
		if !ok {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("if() condition must be boolean, got %T", cv))
		}
		if cb {
			return evalNode(cur.args[1], env, custom, st)
		}
		return evalNode(cur.args[2], env, custom, st)

	case "coalesce":
		if len(cur.args) == 0 {
			return nil, newError(CodeExprEval, "", "coalesce() requires at least 1 argument")
		}
		for _, argNode := range cur.args {
			v, err := evalNode(argNode, env, custom, st)
			if err != nil {
				return nil, err
			}
			if v != nil {
				return v, nil
			}
		}
		return nil, nil
	}

	// Eagerly evaluate arguments for remaining functions.
	args := make([]any, len(cur.args))
	for i, argNode := range cur.args {
		v, err := evalNode(argNode, env, custom, st)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}

	if builtinFuncs[cur.name] {
		return evalBuiltinEager(cur.name, args, env, st)
	}
	if custom != nil {
		if fn, ok := custom[cur.name]; ok && fn != nil {
			return fn(args)
		}
	}
	return nil, newError(CodeExprUnknownFunc, "", fmt.Sprintf("unknown function %q", cur.name))
}

func evalBuiltinEager(name string, args []any, env Env, st *evalState) (any, error) {
	switch name {
	case "input", "has_input":
		ptr, err := requireOneStringArg(name, args)
		if err != nil {
			return nil, err
		}
		val, found, err := engine.GetAtPointer(env.Input, ptr)
		if err != nil {
			return nil, wrapError(CodeExprEval, ptr, fmt.Sprintf("invalid pointer %q in %s()", ptr, name), err)
		}
		if name == "has_input" {
			return found, nil
		}
		if !found {
			return nil, nil
		}
		return val, nil

	case "param", "has_param":
		ptr, err := requireOneStringArg(name, args)
		if err != nil {
			return nil, err
		}
		val, found, err := engine.GetAtPointer(env.Params, ptr)
		if err != nil {
			return nil, wrapError(CodeExprEval, ptr, fmt.Sprintf("invalid pointer %q in %s()", ptr, name), err)
		}
		if env.OnParamAccess != nil {
			env.OnParamAccess(ptr)
		}
		if name == "has_param" {
			return found, nil
		}
		if !found {
			return nil, newError(CodeExprEval, "/spec"+ptr, fmt.Sprintf("parameter path %q not found", ptr))
		}
		return val, nil

	case "spec", "has_spec":
		ptr, err := requireOneStringArg(name, args)
		if err != nil {
			return nil, err
		}
		val, found, err := engine.GetAtPointer(env.Spec, ptr)
		if err != nil {
			return nil, wrapError(CodeExprEval, ptr, fmt.Sprintf("invalid pointer %q in %s()", ptr, name), err)
		}
		if name == "has_spec" {
			return found, nil
		}
		if !found {
			return nil, nil
		}
		return val, nil

	case "item", "has_item":
		ptr, err := requireOneStringArg(name, args)
		if err != nil {
			return nil, err
		}
		if err := engine.ValidatePointer(ptr); err != nil {
			return nil, wrapError(CodeExprEval, ptr, fmt.Sprintf("invalid pointer %q in %s()", ptr, name), err)
		}
		if !env.HasItem && env.Item == nil {
			if name == "has_item" {
				return false, nil
			}
			return nil, nil
		}
		val, found, err := engine.GetAtPointer(env.Item, ptr)
		if err != nil {
			return nil, wrapError(CodeExprEval, ptr, fmt.Sprintf("invalid pointer %q in %s()", ptr, name), err)
		}
		if name == "has_item" {
			return found, nil
		}
		if !found {
			return nil, nil
		}
		return val, nil

	case "out", "has_out":
		ptr, err := requireOneStringArg(name, args)
		if err != nil {
			return nil, err
		}
		if err := engine.ValidatePointer(ptr); err != nil {
			return nil, wrapError(CodeExprEval, ptr, fmt.Sprintf("invalid pointer %q in %s()", ptr, name), err)
		}
		if env.Out == nil {
			if name == "has_out" {
				return false, nil
			}
			return nil, nil
		}
		val, found, err := engine.GetAtPointer(env.Out, ptr)
		if err != nil {
			return nil, wrapError(CodeExprEval, ptr, fmt.Sprintf("invalid pointer %q in %s()", ptr, name), err)
		}
		if name == "has_out" {
			return found, nil
		}
		if !found {
			return nil, nil
		}
		return val, nil

	case "lower", "upper", "trim":
		s, err := requireOneStringArg(name, args)
		if err != nil {
			return nil, err
		}
		switch name {
		case "lower":
			return strings.ToLower(s), nil
		case "upper":
			return strings.ToUpper(s), nil
		default:
			return strings.TrimSpace(s), nil
		}

	case "concat":
		var b strings.Builder
		for i, a := range args {
			s, err := scalarToString(a)
			if err != nil {
				return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("concat() arg %d: %v", i, err))
			}
			if len(s) > st.limits.MaxStringBytes-b.Len() {
				return nil, st.checkStringBytes(b.Len() + len(s))
			}
			b.WriteString(s)
		}
		return b.String(), nil

	case "split":
		if len(args) != 2 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("split() expects 2 arguments, got %d", len(args)))
		}
		s, ok1 := args[0].(string)
		sep, ok2 := args[1].(string)
		if !ok1 || !ok2 {
			return nil, newError(CodeExprTypeMismatch, "", "split() requires two string arguments")
		}
		rawParts := strings.Split(s, sep)
		out := make([]any, len(rawParts))
		for i, part := range rawParts {
			out[i] = part
		}
		return out, nil

	case "join":
		if len(args) != 2 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("join() expects 2 arguments, got %d", len(args)))
		}
		sep, ok := args[1].(string)
		if !ok {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("join() requires string separator, got %T", args[1]))
		}
		var parts []string
		switch arr := args[0].(type) {
		case []any:
			parts = make([]string, len(arr))
			for i, el := range arr {
				s, ok := el.(string)
				if !ok {
					return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("join() element %d must be string, got %T", i, el))
				}
				parts[i] = s
			}
		case []string:
			parts = arr
		default:
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("join() requires string array first argument, got %T", args[0]))
		}
		totalLen := 0
		for i, p := range parts {
			if i > 0 {
				if len(sep) > st.limits.MaxStringBytes-totalLen {
					return nil, st.checkStringBytes(totalLen + len(sep))
				}
				totalLen += len(sep)
			}
			if len(p) > st.limits.MaxStringBytes-totalLen {
				return nil, st.checkStringBytes(totalLen + len(p))
			}
			totalLen += len(p)
		}
		return strings.Join(parts, sep), nil

	case "contains":
		if len(args) != 2 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("contains() expects 2 arguments, got %d", len(args)))
		}
		switch h := args[0].(type) {
		case string:
			sub, ok := args[1].(string)
			if !ok {
				return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("contains(string, needle) expects string needle, got %T", args[1]))
			}
			return strings.Contains(h, sub), nil
		case []any:
			for _, item := range h {
				if valuesEqual(item, args[1]) {
					return true, nil
				}
			}
			return false, nil
		default:
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("contains() expects string or array first argument, got %T", args[0]))
		}

	case "starts_with", "ends_with":
		if len(args) != 2 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("%s() expects 2 arguments, got %d", name, len(args)))
		}
		s, ok1 := args[0].(string)
		sub, ok2 := args[1].(string)
		if !ok1 || !ok2 {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("%s() requires two string arguments", name))
		}
		if name == "starts_with" {
			return strings.HasPrefix(s, sub), nil
		}
		return strings.HasSuffix(s, sub), nil

	case "matches":
		if len(args) != 2 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("matches() expects 2 arguments, got %d", len(args)))
		}
		s, ok1 := args[0].(string)
		pat, ok2 := args[1].(string)
		if !ok1 || !ok2 {
			return nil, newError(CodeExprTypeMismatch, "", "matches() requires two string arguments")
		}
		matched, err := regexp.MatchString(pat, s)
		if err != nil {
			return nil, wrapError(CodeExprSyntax, "", fmt.Sprintf("invalid regex %q in matches()", pat), err)
		}
		return matched, nil

	case "replace":
		if len(args) != 3 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("replace() expects 3 arguments, got %d", len(args)))
		}
		s, ok1 := args[0].(string)
		oldS, ok2 := args[1].(string)
		newS, ok3 := args[2].(string)
		if !ok1 || !ok2 || !ok3 {
			return nil, newError(CodeExprTypeMismatch, "", "replace() requires three string arguments")
		}
		if oldS == "" {
			if len(s)+(utf8.RuneCountInString(s)+1)*len(newS) > st.limits.MaxStringBytes {
				return nil, st.checkStringBytes(st.limits.MaxStringBytes + 1)
			}
		} else if len(newS) > len(oldS) {
			count := strings.Count(s, oldS)
			delta := len(newS) - len(oldS)
			if count > 0 && (len(s) > st.limits.MaxStringBytes || count > (st.limits.MaxStringBytes-len(s))/delta) {
				return nil, st.checkStringBytes(st.limits.MaxStringBytes + 1)
			}
		}
		res := strings.ReplaceAll(s, oldS, newS)
		if err := st.checkStringBytes(len(res)); err != nil {
			return nil, err
		}
		return res, nil

	case "len":
		if len(args) != 1 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("len() expects 1 argument, got %d", len(args)))
		}
		switch v := args[0].(type) {
		case string:
			return json.Number(strconv.Itoa(utf8.RuneCountInString(v))), nil
		case []any:
			return json.Number(strconv.Itoa(len(v))), nil
		case map[string]any:
			return json.Number(strconv.Itoa(len(v))), nil
		default:
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("len() requires string, array, or object, got %T", args[0]))
		}

	case "min", "max":
		if len(args) == 0 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("%s() requires at least 1 numeric argument", name))
		}
		best, ok := toRat(args[0])
		if !ok {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("%s() expects numeric argument, got %T", name, args[0]))
		}
		for i := 1; i < len(args); i++ {
			cur, ok := toRat(args[i])
			if !ok {
				return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("%s() expects numeric argument, got %T", name, args[i]))
			}
			if (name == "min" && cur.Cmp(best) < 0) || (name == "max" && cur.Cmp(best) > 0) {
				best = cur
			}
		}
		return ratToJSONNumber(best), nil

	case "abs", "floor", "ceil":
		if len(args) != 1 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("%s() expects 1 numeric argument, got %d", name, len(args)))
		}
		r, ok := toRat(args[0])
		if !ok {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("%s() expects numeric argument, got %T", name, args[0]))
		}
		switch name {
		case "abs":
			return ratToJSONNumber(new(big.Rat).Abs(r)), nil
		case "floor":
			return json.Number(ratFloor(r).String()), nil
		default:
			return json.Number(ratCeil(r).String()), nil
		}

	case "round":
		if len(args) != 1 && len(args) != 2 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("round() expects 1 or 2 numeric arguments, got %d", len(args)))
		}
		r, ok := toRat(args[0])
		if !ok {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("round() expects numeric argument, got %T", args[0]))
		}
		if len(args) == 1 {
			return json.Number(ratRound(r).String()), nil
		}
		placesRat, ok := toRat(args[1])
		if !ok || !placesRat.IsInt() {
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("round() decimal places must be an integer, got %v", args[1]))
		}
		if !placesRat.Num().IsInt64() {
			return nil, newError(CodeExprEval, "", "round() decimal places must be between 0 and 18")
		}
		places := placesRat.Num().Int64()
		if places < 0 || places > 18 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("round() decimal places %d out of range [0, 18]", places))
		}
		if places == 0 {
			return json.Number(ratRound(r).String()), nil
		}
		scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(places), nil)
		scaled := new(big.Rat).Mul(r, new(big.Rat).SetInt(scale))
		roundedInt := ratRound(scaled)
		outRat := new(big.Rat).SetFrac(roundedInt, scale)
		if outRat.IsInt() {
			return json.Number(outRat.Num().String()), nil
		}
		s := outRat.FloatString(int(places))
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
		return json.Number(s), nil

	case "to_string":
		if len(args) != 1 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("to_string() expects 1 argument, got %d", len(args)))
		}
		s, err := scalarToString(args[0])
		if err != nil {
			return nil, newError(CodeExprTypeMismatch, "", err.Error())
		}
		return s, nil

	case "to_number":
		if len(args) != 1 {
			return nil, newError(CodeExprEval, "", fmt.Sprintf("to_number() expects 1 argument, got %d", len(args)))
		}
		switch v := args[0].(type) {
		case json.Number, int, int64, float64:
			r, ok := toRat(v)
			if !ok {
				return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("invalid number %v", v))
			}
			return ratToJSONNumber(r), nil
		case string:
			trimmed := strings.TrimSpace(v)
			r, ok := new(big.Rat).SetString(trimmed)
			if !ok {
				return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("cannot parse %q as number", v))
			}
			return ratToJSONNumber(r), nil
		default:
			return nil, newError(CodeExprTypeMismatch, "", fmt.Sprintf("to_number() requires string or number, got %T", args[0]))
		}

	default:
		return nil, newError(CodeExprUnknownFunc, "", fmt.Sprintf("unknown built-in function %q", name))
	}
}

func requireOneStringArg(name string, args []any) (string, error) {
	if len(args) != 1 {
		return "", newError(CodeExprEval, "", fmt.Sprintf("%s() expects 1 string argument, got %d", name, len(args)))
	}
	s, ok := args[0].(string)
	if !ok {
		return "", newError(CodeExprTypeMismatch, "", fmt.Sprintf("%s() expects string argument, got %T", name, args[0]))
	}
	return s, nil
}

func scalarToString(v any) (string, error) {
	switch tv := v.(type) {
	case nil:
		return "", nil
	case string:
		return tv, nil
	case json.Number:
		return string(tv), nil
	case bool:
		if tv {
			return "true", nil
		}
		return "false", nil
	case int:
		return strconv.Itoa(tv), nil
	case int64:
		return strconv.FormatInt(tv, 10), nil
	case float64:
		return strconv.FormatFloat(tv, 'g', -1, 64), nil
	default:
		return "", fmt.Errorf("expected scalar, got %T", v)
	}
}

func toRat(v any) (*big.Rat, bool) {
	switch tv := v.(type) {
	case json.Number:
		r, ok := new(big.Rat).SetString(string(tv))
		return r, ok
	case int:
		return big.NewRat(int64(tv), 1), true
	case int64:
		return big.NewRat(tv, 1), true
	case float64:
		r := new(big.Rat).SetFloat64(tv)
		return r, r != nil
	default:
		return nil, false
	}
}

func ratToJSONNumber(r *big.Rat) json.Number {
	if r.IsInt() {
		return json.Number(r.Num().String())
	}
	s := r.FloatString(10)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return json.Number(s)
}

func ratFloor(r *big.Rat) *big.Int {
	q, rem := new(big.Int).QuoRem(r.Num(), r.Denom(), new(big.Int))
	if r.Sign() < 0 && rem.Sign() != 0 {
		q.Sub(q, big.NewInt(1))
	}
	return q
}

func ratCeil(r *big.Rat) *big.Int {
	q, rem := new(big.Int).QuoRem(r.Num(), r.Denom(), new(big.Int))
	if r.Sign() > 0 && rem.Sign() != 0 {
		q.Add(q, big.NewInt(1))
	}
	return q
}

func ratRound(r *big.Rat) *big.Int {
	half := big.NewRat(1, 2)
	if r.Sign() >= 0 {
		return ratFloor(new(big.Rat).Add(r, half))
	}
	return ratCeil(new(big.Rat).Sub(r, half))
}

func valuesEqual(a, b any) bool {
	if ra, okA := toRat(a); okA {
		if rb, okB := toRat(b); okB {
			return ra.Cmp(rb) == 0
		}
		return false
	}
	if _, okB := toRat(b); okB {
		return false
	}
	switch va := a.(type) {
	case []any:
		vb, ok := b.([]any)
		if !ok || len(va) != len(vb) {
			return false
		}
		for i := range va {
			if !valuesEqual(va[i], vb[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		vb, ok := b.(map[string]any)
		if !ok || len(va) != len(vb) {
			return false
		}
		for k, valA := range va {
			valB, exists := vb[k]
			if !exists || !valuesEqual(valA, valB) {
				return false
			}
		}
		return true
	default:
		return engine.DeepEqualJSON(a, b)
	}
}
