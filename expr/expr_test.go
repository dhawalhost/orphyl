package expr_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

func TestParseAndEvaluateExpressions(t *testing.T) {
	t.Run("exact arithmetic, precedence, and comparisons", func(t *testing.T) {
		p, err := expr.Parse(`1 + 2 * 3 == 7 && (0.1 + 0.2) == 0.3 && 10 % 3 == 1 && !false`)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Eval(expr.Env{})
		if err != nil {
			t.Fatal(err)
		}
		if got != true {
			t.Fatalf("expected true, got %#v", got)
		}
	})

	t.Run("input, param, short-circuit ternary and if", func(t *testing.T) {
		var accessed []string
		env := expr.Env{
			Input: map[string]any{
				"amount": json.Number("1200"),
				"email":  "User@Example.COM",
				"tags":   []any{"vip", "eu"},
			},
			Params: map[string]any{
				"fee_rate": json.Number("0.025"),
				"min_fee":  json.Number("15"),
			},
			OnParamAccess: func(ptr string) {
				accessed = append(accessed, ptr)
			},
		}

		p, err := expr.Parse(`round(max(input("/amount") * param("/fee_rate"), param("/min_fee")))`)
		if err != nil {
			t.Fatal(err)
		}
		ptrs := p.ParamPointers()
		if len(ptrs) != 2 || ptrs[0] != "/fee_rate" || ptrs[1] != "/min_fee" {
			t.Fatalf("unexpected ParamPointers: %v", ptrs)
		}

		got, err := p.Eval(env)
		if err != nil {
			t.Fatal(err)
		}
		if got != json.Number("30") {
			t.Fatalf("expected json.Number(30), got %#v (%T)", got, got)
		}
		if len(accessed) != 2 {
			t.Fatalf("expected OnParamAccess twice, got %v", accessed)
		}

		// Short-circuit prevents div by zero
		sc, err := expr.Parse(`has_input("/missing") ? (1 / 0) : coalesce(input("/missing"), 42)`)
		if err != nil {
			t.Fatal(err)
		}
		gotSC, err := sc.Eval(env)
		if err != nil {
			t.Fatal(err)
		}
		if gotSC != json.Number("42") {
			t.Fatalf("expected 42, got %#v", gotSC)
		}

		// if() lazy evaluation prevents div by zero on false branch
		ifProg, err := expr.Parse(`if(input("/amount") > 1000, lower(trim(input("/email"))), 1 / 0)`)
		if err != nil {
			t.Fatal(err)
		}
		gotIf, err := ifProg.Eval(env)
		if err != nil {
			t.Fatal(err)
		}
		if gotIf != "user@example.com" {
			t.Fatalf("expected user@example.com, got %#v", gotIf)
		}
	})

	t.Run("string, regex, math, array builtins and custom Func", func(t *testing.T) {
		env := expr.Env{
			Input: map[string]any{
				"code": "US-94107",
				"list": []any{"alpha", "beta"},
			},
		}
		cases := []struct {
			src  string
			want any
		}{
			{`starts_with(input("/code"), "US-") && ends_with(input("/code"), "07")`, true},
			{`matches(input("/code"), "^[A-Z]{2}-[0-9]{5}$")`, true},
			{`replace(lower(input("/code")), "-", "_")`, "us_94107"},
			{`contains(input("/list"), "beta") && !contains(input("/list"), "gamma")`, true},
			{`len(input("/list")) + len("abc")`, json.Number("5")},
			{`concat("tier=", upper("pro"), ":", 3)`, "tier=PRO:3"},
			{`abs(-4.5) + floor(2.9) + ceil(1.1) - round(1.5)`, json.Number("6.5")},
			{`to_number("12.50") + 2.5`, json.Number("15")},
			{`to_string(true) + ":" + to_string(99)`, "true:99"},
		}
		for _, tc := range cases {
			p, err := expr.Parse(tc.src)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.src, err)
			}
			got, err := p.Eval(env)
			if err != nil {
				t.Fatalf("eval %q: %v", tc.src, err)
			}
			if !engine.DeepEqualJSON(got, tc.want) {
				t.Fatalf("expr %q = %#v, want %#v", tc.src, got, tc.want)
			}
		}

		// Custom function invocation
		p, err := expr.Parse(`double_it(21)`)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.EvalWithFuncs(env, map[string]expr.Func{
			"double_it": func(args []any) (any, error) {
				return json.Number("42"), nil
			},
		})
		if err != nil || got != json.Number("42") {
			t.Fatalf("custom func got (%v, %v), want 42", got, err)
		}
	})

	t.Run("syntax and runtime errors", func(t *testing.T) {
		badSyntax := []string{
			"",
			`"unterminated`,
			`1 + * 2`,
			`foo`,
			`matches(input("/a"), "[unclosed")`,
			`1 + 2 trailing`,
		}
		for _, src := range badSyntax {
			if _, err := expr.Parse(src); !engine.HasCode(err, expr.CodeExprSyntax) {
				t.Fatalf("expected %s for %q, got %v", expr.CodeExprSyntax, src, err)
			}
		}

		pDiv, _ := expr.Parse(`10 / 0`)
		if _, err := pDiv.Eval(expr.Env{}); !engine.HasCode(err, expr.CodeExprEval) {
			t.Fatalf("expected %s for div0, got %v", expr.CodeExprEval, err)
		}

		pUnk, _ := expr.Parse(`no_such_fn(1)`)
		if _, err := pUnk.Eval(expr.Env{}); !engine.HasCode(err, expr.CodeExprUnknownFunc) {
			t.Fatalf("expected %s for unknown fn, got %v", expr.CodeExprUnknownFunc, err)
		}
	})
}

func TestNewSpecValidatorWithKindRegistry(t *testing.T) {
	reg := engine.NewKindRegistry()
	k := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "budget_window", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["min", "max", "webhook"],
				"properties": {
					"min": {"type": "number"},
					"max": {"type": "number"},
					"webhook": {"type": "string"}
				}
			}`),
		},
	}
	if err := reg.Register(k); err != nil {
		t.Fatal(err)
	}
	vFn, err := expr.NewSpecValidator(
		`spec("/min") <= spec("/max") && matches(spec("/webhook"), "^https://")`,
		"/spec",
		"min must be <= max and webhook must use https://",
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterValidator("budget_window", "1.0.0", vFn); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "budget_window",
		Metadata: engine.Metadata{ID: "ok", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"min":10,"max":100,"webhook":"https://hooks.internal/v1"}`),
	}); err != nil {
		t.Fatalf("expected valid budget_window, got %v", err)
	}

	_, err = store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "budget_window",
		Metadata: engine.Metadata{ID: "bad", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"min":200,"max":100,"webhook":"http://insecure"}`),
	})
	if !engine.HasCode(err, engine.CodeConstraintViolation) || !strings.Contains(err.Error(), "https://") {
		t.Fatalf("expected constraint violation message, got %v", err)
	}
}

func TestRegisterSpecValidatorsBundle(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "cfg", Version: "1.0.0"},
		Spec:     engine.KindSpec{Schema: json.RawMessage(`{"type":"object","required":["a","b"],"properties":{"a":{"type":"integer"},"b":{"type":"integer"}}}`)},
	}); err != nil {
		t.Fatal(err)
	}

	// Atomic failure when any rule has syntax error
	if err := expr.RegisterSpecValidators(reg, "cfg", "1.0.0", []expr.ConstraintSpec{
		{Expression: `spec("/a") > 0`, Path: "/spec/a", Message: "a must be > 0"},
		{Expression: `1 + *`, Path: "/spec/b", Message: "bad"},
	}); !engine.HasCode(err, expr.CodeExprSyntax) {
		t.Fatalf("expected %s on invalid bundle, got %v", expr.CodeExprSyntax, err)
	}

	// Register valid multi-rule bundle
	if err := expr.RegisterSpecValidators(reg, "cfg", "1.0.0", []expr.ConstraintSpec{
		{Expression: `spec("/a") > 0`, Path: "/spec/a", Message: "a must be positive"},
		{Expression: `spec("/b") >= spec("/a")`, Path: "/spec/b", Message: "b must be >= a"},
	}); err != nil {
		t.Fatal(err)
	}

	_, errs := engine.ValidateDefinitionAll(reg, engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "cfg",
		Metadata: engine.Metadata{ID: "bad", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"a": 0, "b": -5}`),
	})
	if len(errs) != 2 {
		t.Fatalf("expected 2 constraint violations from bundle, got %d: %v", len(errs), errs)
	}
}

func TestTransformOrientedBuiltins(t *testing.T) {
	t.Run("item and has_item", func(t *testing.T) {
		pObj, err := expr.Parse(`has_item("/price") ? item("/price") * 2 : 0`)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pObj.Eval(expr.Env{Item: map[string]any{"price": json.Number("12.5")}, HasItem: true})
		if err != nil {
			t.Fatal(err)
		}
		if !engine.DeepEqualJSON(got, json.Number("25")) {
			t.Fatalf("expected 25, got %#v", got)
		}

		pScalar, _ := expr.Parse(`item("")`)
		gotScalar, err := pScalar.Eval(expr.Env{Item: "raw-tag", HasItem: true})
		if err != nil || gotScalar != "raw-tag" {
			t.Fatalf("expected raw-tag, got %#v, %v", gotScalar, err)
		}

		pHas, _ := expr.Parse(`has_item("")`)
		gotNilItem, err := pHas.Eval(expr.Env{Item: nil, HasItem: true})
		if err != nil || gotNilItem != true {
			t.Fatalf("expected true for explicit nil item with HasItem: true, got %#v, %v", gotNilItem, err)
		}

		gotUnset, err := pHas.Eval(expr.Env{})
		if err != nil || gotUnset != false {
			t.Fatalf("expected false when item is unset, got %#v, %v", gotUnset, err)
		}
	})

	t.Run("out and has_out", func(t *testing.T) {
		p, err := expr.Parse(`has_out("/orderId") ? concat("ord-", out("/orderId")) : "none"`)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Eval(expr.Env{Out: map[string]any{"orderId": "42"}})
		if err != nil || got != "ord-42" {
			t.Fatalf("expected ord-42, got %#v, %v", got, err)
		}
		gotEmpty, err := p.Eval(expr.Env{})
		if err != nil || gotEmpty != "none" {
			t.Fatalf("expected none, got %#v, %v", gotEmpty, err)
		}
	})

	t.Run("split join and 2-arg round", func(t *testing.T) {
		pSplitJoin, err := expr.Parse(`join(split(trim(" a,b,c "), ","), "|")`)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pSplitJoin.Eval(expr.Env{})
		if err != nil || got != "a|b|c" {
			t.Fatalf("expected a|b|c, got %#v, %v", got, err)
		}

		pRound, err := expr.Parse(`round(1.235, 2)`)
		if err != nil {
			t.Fatal(err)
		}
		gotRound, err := pRound.Eval(expr.Env{})
		if err != nil || !engine.DeepEqualJSON(gotRound, json.Number("1.24")) {
			t.Fatalf("expected 1.24, got %#v, %v", gotRound, err)
		}

		pRoundBad, _ := expr.Parse(`round(1.23, 25)`)
		if _, err := pRoundBad.Eval(expr.Env{}); !engine.HasCode(err, expr.CodeExprEval) {
			t.Fatalf("expected %s for out-of-range precision, got %v", expr.CodeExprEval, err)
		}
	})

	t.Run("native Go numerics equality and RequiredParamPointers", func(t *testing.T) {
		pEq, err := expr.Parse(`input("/qty") == 2 && input("/rate") == 1.5 && input("/qty") != 3 && contains(input("/nums"), 2)`)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pEq.Eval(expr.Env{
			Input: map[string]any{
				"qty":  2,
				"rate": float64(1.5),
				"nums": []any{1, int64(2), 3},
			},
		})
		if err != nil || got != true {
			t.Fatalf("expected true for Go native numeric comparisons, got %#v, %v", got, err)
		}

		pPtrs, err := expr.Parse(`has_param("/optional") ? param("/required") : param("/fallback")`)
		if err != nil {
			t.Fatal(err)
		}
		allPtrs := pPtrs.ParamPointers()
		reqPtrs := pPtrs.RequiredParamPointers()
		if len(allPtrs) != 3 || allPtrs[1] != "/optional" {
			t.Fatalf("expected 3 ParamPointers including /optional, got %#v", allPtrs)
		}
		if len(reqPtrs) != 2 || reqPtrs[0] != "/fallback" || reqPtrs[1] != "/required" {
			t.Fatalf("expected 2 RequiredParamPointers [/fallback /required], got %#v", reqPtrs)
		}

		pGuarded, err := expr.Parse(`has_param("/x") ? param("/x") : "default"`)
		if err != nil {
			t.Fatal(err)
		}
		if gotAll := pGuarded.ParamPointers(); len(gotAll) != 1 || gotAll[0] != "/x" {
			t.Fatalf("expected ParamPointers [/x], got %#v", gotAll)
		}
		if gotOpt := pGuarded.OptionalParamPointers(); len(gotOpt) != 1 || gotOpt[0] != "/x" {
			t.Fatalf("expected OptionalParamPointers [/x], got %#v", gotOpt)
		}
		if gotReq := pGuarded.RequiredParamPointers(); gotReq != nil {
			t.Fatalf("expected nil RequiredParamPointers when guarded by has_param, got %#v", gotReq)
		}
	})
}

func TestExprLimits(t *testing.T) {
	def := expr.DefaultLimits()
	if def.MaxSourceBytes <= 0 || def.MaxASTDepth <= 0 || def.MaxASTNodes <= 0 || def.MaxEvalSteps <= 0 || def.MaxStringBytes <= 0 {
		t.Fatalf("expected positive default limits, got %+v", def)
	}

	if _, err := expr.ParseWithLimits("1 + 2", expr.Limits{MaxSourceBytes: 4}); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for source bytes limit, got %v", expr.CodeExprLimitExceeded, err)
	}

	if _, err := expr.ParseWithLimits("(((1)))", expr.Limits{MaxASTDepth: 2}); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for paren AST depth limit, got %v", expr.CodeExprLimitExceeded, err)
	}

	if _, err := expr.ParseWithLimits("!!!!true", expr.Limits{MaxASTDepth: 2}); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for unary AST depth limit, got %v", expr.CodeExprLimitExceeded, err)
	}

	if _, err := expr.ParseWithLimits("1 + 2 + 3", expr.Limits{MaxASTNodes: 3}); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for AST node limit, got %v", expr.CodeExprLimitExceeded, err)
	}

	p, err := expr.Parse("1 + 2 + 3")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.EvalWithLimits(expr.Env{}, nil, expr.Limits{MaxEvalSteps: 3}); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for eval steps limit, got %v", expr.CodeExprLimitExceeded, err)
	}

	// MaxStringBytes across +, concat, join, replace
	strCases := []string{
		`'abcdef' + 'ghijk'`,
		`concat('abcdef', 'ghijk')`,
		`join(['abcdef', 'ghijk'], '-')`,
		`replace('aaaa', 'a', 'bbb')`,
	}
	for _, src := range strCases {
		sp, err := expr.Parse(src)
		if err != nil {
			t.Fatalf("parse %s: %v", src, err)
		}
		if _, err := sp.EvalWithLimits(expr.Env{}, nil, expr.Limits{MaxStringBytes: 10}); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
			t.Fatalf("expected %s for string size limit on %s, got %v", expr.CodeExprLimitExceeded, src, err)
		}
	}
}
