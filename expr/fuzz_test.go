package expr

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func FuzzParseAndEval(f *testing.F) {
	seeds := []string{
		"1 + 2 * 3 - 4 / 2",
		"1 / 0",
		"10 % 3",
		`"hello" == "hello" && true || false`,
		`input('/amount') > param('/limit') ? "high" : "low"`,
		`if(has_input('/name'), upper(trim(input('/name'))), "ANON")`,
		`coalesce(input('/missing'), param('/currency'), "USD")`,
		`concat(spec('/prefix'), ":", item('/sku'), ":", out('/id'))`,
		`has_param('/taxMultiplier') && has_spec('/prefix') && has_item('/qty') && has_out('/id')`,
		`round(item('/price') * item('/qty') * param('/taxMultiplier'), 2)`,
		`floor(3.7) + ceil(1.2) + abs(-5) + min(4, 2) + max(4, 2)`,
		`join(split("a,b,c", ","), "|")`,
		`contains("orphyl", "phy") && starts_with("orphyl", "or") && ends_with("orphyl", "yl")`,
		`matches("ord-123", "^ord-[0-9]+$") && replace("a-b-c", "-", "_") == "a_b_c"`,
		`len([1, 2, 3]) + len("abc")`,
		`to_string(42) + ":" + to_number("3.5")`,
		`[1, 2, 3]`,
		`((((((1 + 2))))))`,
		`"unterminated`,
		`unknown_fn(1, 2)`,
		`input('/a'`,
		`1 === 2`,
		`matches("abc", "[invalid-regex")`,
	}
	for _, s := range seeds {
		f.Add(s)
	}

	lim := Limits{
		MaxSourceBytes: 4096,
		MaxASTDepth:    32,
		MaxASTNodes:    512,
		MaxEvalSteps:   1000,
		MaxStringBytes: 8192,
	}

	env := Env{
		Input: map[string]any{
			"amount": json.Number("250.5"),
			"name":   "  ada ",
			"flag":   true,
		},
		Params: map[string]any{
			"limit":         json.Number("100"),
			"currency":      "EUR",
			"taxMultiplier": json.Number("1.08"),
		},
		Spec: map[string]any{
			"prefix": "ORD",
		},
		Item: map[string]any{
			"sku":   "sku-1",
			"qty":   json.Number("2"),
			"price": json.Number("19.99"),
		},
		HasItem: true,
		Out: map[string]any{
			"id": "out-1",
		},
	}

	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 8192 {
			return
		}
		prog, err := ParseWithLimits(src, lim)
		if err != nil {
			return
		}

		_ = prog.ParamPointers()
		_ = prog.RequiredParamPointers()
		_ = prog.OptionalParamPointers()

		v1, err1 := prog.EvalWithLimits(env, nil, lim)
		v2, err2 := prog.EvalWithLimits(env, nil, lim)
		if (err1 != nil) != (err2 != nil) {
			t.Fatalf("nondeterministic error presence for %q: %v vs %v", src, err1, err2)
		}
		if err1 != nil {
			if err1.Error() != err2.Error() {
				t.Fatalf("nondeterministic error message for %q: %q vs %q", src, err1.Error(), err2.Error())
			}
			return
		}

		b1, m1 := engine.CanonicalMarshal(v1)
		b2, m2 := engine.CanonicalMarshal(v2)
		if (m1 != nil) != (m2 != nil) {
			t.Fatalf("marshal error mismatch: %v vs %v", m1, m2)
		}
		if m1 == nil && !bytes.Equal(b1, b2) {
			t.Fatalf("nondeterministic eval output for %q: %s vs %s", src, b1, b2)
		}
	})
}
