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
