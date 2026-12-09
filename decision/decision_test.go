package decision_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

func setupDecisionEnv(t *testing.T) (*engine.KindRegistry, *engine.DefinitionStore) {
	t.Helper()
	reg := engine.NewKindRegistry()
	if err := decision.RegisterDefaultKinds(reg); err != nil {
		t.Fatalf("RegisterDefaultKinds: %v", err)
	}
	store := engine.NewDefinitionStore(reg)
	return reg, store
}

func TestValidateSpecMatrix(t *testing.T) {
	validLeaf := decision.ConditionNode{Field: "/amount", Op: decision.OpGt, Value: json.RawMessage(`100`)}
	validRule := decision.Rule{ID: "r1", When: validLeaf, Output: map[string]any{"action": "approve"}}

	cases := []struct {
		name string
		spec decision.TableSpec
		code string
	}{
		{
			name: "unsupported hitPolicy",
			spec: decision.TableSpec{HitPolicy: "random", Rules: []decision.Rule{validRule}},
			code: decision.CodeDecisionUnsupportedHitPolicy,
		},
		{
			name: "empty rules",
			spec: decision.TableSpec{HitPolicy: decision.HitPolicyFirst},
			code: decision.CodeDecisionInvalid,
		},
		{
			name: "duplicate rule id",
			spec: decision.TableSpec{
				HitPolicy: decision.HitPolicyFirst,
				Rules:     []decision.Rule{validRule, validRule},
			},
			code: decision.CodeDecisionInvalid,
		},
		{
			name: "empty output",
			spec: decision.TableSpec{
				HitPolicy: decision.HitPolicyFirst,
				Rules:     []decision.Rule{{ID: "r1", When: validLeaf}},
			},
			code: decision.CodeDecisionInvalid,
		},
		{
			name: "ambiguous condition node all + leaf",
			spec: decision.TableSpec{
				HitPolicy: decision.HitPolicyFirst,
				Rules: []decision.Rule{{
					ID:     "r1",
					When:   decision.ConditionNode{All: []decision.ConditionNode{validLeaf}, Field: "/x", Op: decision.OpExists},
					Output: map[string]any{"ok": true},
				}},
			},
			code: decision.CodeDecisionInvalid,
		},
		{
			name: "empty all combinator",
			spec: decision.TableSpec{
				HitPolicy: decision.HitPolicyFirst,
				Rules: []decision.Rule{{
					ID:     "r1",
					When:   decision.ConditionNode{All: []decision.ConditionNode{}},
					Output: map[string]any{"ok": true},
				}},
			},
			code: decision.CodeDecisionInvalid,
		},
		{
			name: "unsupported op",
			spec: decision.TableSpec{
				HitPolicy: decision.HitPolicyFirst,
				Rules: []decision.Rule{{
					ID:     "r1",
					When:   decision.ConditionNode{Field: "/x", Op: "regex", Value: json.RawMessage(`".*"`)},
					Output: map[string]any{"ok": true},
				}},
			},
			code: decision.CodeDecisionUnsupportedOp,
		},
		{
			name: "exists rejects value",
			spec: decision.TableSpec{
				HitPolicy: decision.HitPolicyFirst,
				Rules: []decision.Rule{{
					ID:     "r1",
					When:   decision.ConditionNode{Field: "/x", Op: decision.OpExists, Value: json.RawMessage(`true`)},
					Output: map[string]any{"ok": true},
				}},
			},
			code: decision.CodeDecisionInvalid,
		},
		{
			name: "both value and param disallowed",
			spec: decision.TableSpec{
				Parameters: &engine.Reference{Kind: "threshold_profile", ID: "std", Version: "1.0.0"},
				HitPolicy:  decision.HitPolicyFirst,
				Rules: []decision.Rule{{
					ID:     "r1",
					When:   decision.ConditionNode{Field: "/x", Op: decision.OpGt, Value: json.RawMessage(`10`), Param: "/max"},
					Output: map[string]any{"ok": true},
				}},
			},
			code: decision.CodeDecisionInvalid,
		},
		{
			name: "param without spec.parameters disallowed",
			spec: decision.TableSpec{
				HitPolicy: decision.HitPolicyFirst,
				Rules: []decision.Rule{{
					ID:     "r1",
					When:   decision.ConditionNode{Field: "/x", Op: decision.OpGt, Param: "/max"},
					Output: map[string]any{"ok": true},
				}},
			},
			code: decision.CodeDecisionInvalid,
		},
		{
			name: "numeric op requires number value",
			spec: decision.TableSpec{
				HitPolicy: decision.HitPolicyFirst,
				Rules: []decision.Rule{{
					ID:     "r1",
					When:   decision.ConditionNode{Field: "/x", Op: decision.OpGte, Value: json.RawMessage(`"10"`)},
					Output: map[string]any{"ok": true},
				}},
			},
			code: decision.CodeDecisionTypeMismatch,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := decision.ValidateSpec("decision_table/test@1.0.0", tc.spec)
			if err == nil || !engine.HasCode(err, tc.code) {
				t.Fatalf("expected error %s, got %v", tc.code, err)
			}
		})
	}
}

func TestAllOperatorsCombinatorsBigRatAndMissingFields(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := reg.Register(decision.DecisionTableKind(decision.KindOptions{})); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	_, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "decision_table",
		Metadata:   engine.Metadata{ID: "ops_test", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"hitPolicy": "collect",
			"rules": [
				{
					"id": "exact_bigrat_gt",
					"when": {
						"all": [
							{"field": "/precise_id", "op": "gt", "value": 9007199254740992},
							{"field": "/one_num", "op": "eq", "value": 1.0}
						]
					},
					"output": {"tag": "bigrat_eq"}
				},
				{
					"id": "combinators_and_membership",
					"when": {
						"all": [
							{
								"any": [
									{"field": "/tier", "op": "in", "value": ["gold", "platinum"]},
									{"field": "/score", "op": "gte", "value": 90}
								]
							},
							{
								"not": {"field": "/flags", "op": "contains", "value": "suspended"}
							},
							{"field": "/email", "op": "contains", "value": "@example.com"},
							{"field": "/deleted_at", "op": "not_exists"},
							{"field": "/tier", "op": "exists"}
						]
					},
					"output": {"tag": "eligible"}
				},
				{
					"id": "missing_field_does_not_pass_neq",
					"when": {"field": "/optional_missing", "op": "neq", "value": "blocked"},
					"output": {"tag": "should_not_match"}
				},
				{
					"id": "lt_lte_neq",
					"when": {
						"all": [
							{"field": "/score", "op": "lt", "value": 95},
							{"field": "/score", "op": "lte", "value": 92},
							{"field": "/tier", "op": "neq", "value": "free"},
							{"field": "/tier", "op": "not_in", "value": ["free", "trial"]}
						]
					},
					"output": {"tag": "bounds_ok"}
				}
			],
			"defaultOutput": {"tag": "fallback"}
		}`),
	})
	if err != nil {
		t.Fatalf("Put decision_table: %v", err)
	}

	resolver := engine.NewResolver(reg, store)
	root := engine.Reference{Kind: "decision_table", ID: "ops_test", Version: "1.0.0"}
	resolved, err := resolver.Resolve(root, engine.Scope{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := decision.Validate(resolved); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	res, err := decision.Evaluate(resolved, json.RawMessage(`{
		"precise_id": 9007199254740993,
		"one_num": 1,
		"tier": "gold",
		"score": 92,
		"flags": ["verified"],
		"email": "ops@example.com"
	}`))
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !res.Matched || res.UsedDefault || len(res.Outputs) != 3 {
		t.Fatalf("expected 3 collect matches without default, got matched=%v usedDefault=%v outputs=%+v", res.Matched, res.UsedDefault, res.Outputs)
	}
	if res.MatchedRuleIDs[0] != "exact_bigrat_gt" || res.MatchedRuleIDs[1] != "combinators_and_membership" || res.MatchedRuleIDs[2] != "lt_lte_neq" {
		t.Fatalf("unexpected matchedRuleIds: %v", res.MatchedRuleIDs)
	}
	if !res.Trace[2].Conditions[0].Missing || res.Trace[2].Matched {
		t.Fatalf("expected missing optional field to fail neq with Missing=true, got %+v", res.Trace[2])
	}

	// Type mismatch on present non-numeric input
	if _, err := decision.Evaluate(resolved, json.RawMessage(`{"precise_id": "not-a-number", "one_num": 1}`)); !engine.HasCode(err, decision.CodeDecisionTypeMismatch) {
		t.Fatalf("expected DECISION_TYPE_MISMATCH, got %v", err)
	}
}

func TestHitPoliciesUniquePriorityAndDefaultOutput(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := reg.Register(decision.DecisionTableKind(decision.KindOptions{})); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	putTable := func(id, specJSON string) engine.ResolvedGraph {
		ref := engine.Reference{Kind: "decision_table", ID: id, Version: "1.0.0"}
		if _, err := store.Put(engine.Definition{
			APIVersion: engine.APIVersionV1,
			Kind:       "decision_table",
			Metadata:   engine.Metadata{ID: id, Version: "1.0.0", KindVersion: "1.0.0"},
			Spec:       json.RawMessage(specJSON),
		}); err != nil {
			t.Fatal(err)
		}
		g, err := engine.NewResolver(reg, store).Resolve(ref, engine.Scope{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}

	// Unique: ambiguous match returns DECISION_AMBIGUOUS_MATCH
	uniqueGraph := putTable("uniq", `{
		"hitPolicy": "unique",
		"rules": [
			{"id": "r1", "when": {"field": "/x", "op": "gt", "value": 5}, "output": {"res": "a"}},
			{"id": "r2", "when": {"field": "/x", "op": "gt", "value": 10}, "output": {"res": "b"}}
		],
		"defaultOutput": {"res": "none"}
	}`)
	if _, err := decision.Evaluate(uniqueGraph, json.RawMessage(`{"x": 20}`)); !engine.HasCode(err, decision.CodeDecisionAmbiguousMatch) {
		t.Fatalf("expected unique DECISION_AMBIGUOUS_MATCH, got %v", err)
	}
	// Unique fallback when zero match
	defRes, err := decision.Evaluate(uniqueGraph, json.RawMessage(`{"x": 1}`))
	if err != nil || defRes.Matched || !defRes.UsedDefault || defRes.Output["res"] != "none" {
		t.Fatalf("expected defaultOutput fallback, got %+v err=%v", defRes, err)
	}

	// Priority: highest integer priority wins; tie fails
	prioGraph := putTable("prio", `{
		"hitPolicy": "priority",
		"rules": [
			{"id": "low", "priority": 1, "when": {"field": "/x", "op": "gt", "value": 5}, "output": {"tier": "low"}},
			{"id": "high", "priority": 10, "when": {"field": "/x", "op": "gt", "value": 10}, "output": {"tier": "high"}},
			{"id": "tie_high", "priority": 10, "when": {"field": "/tie", "op": "eq", "value": true}, "output": {"tier": "tie"}}
		]
	}`)
	prioWin, err := decision.Evaluate(prioGraph, json.RawMessage(`{"x": 20, "tie": false}`))
	if err != nil || !prioWin.Matched || prioWin.MatchedRuleIDs[0] != "high" || prioWin.Output["tier"] != "high" {
		t.Fatalf("expected high priority rule to win, got %+v err=%v", prioWin, err)
	}
	if _, err := decision.Evaluate(prioGraph, json.RawMessage(`{"x": 20, "tie": true}`)); !engine.HasCode(err, decision.CodeDecisionAmbiguousMatch) {
		t.Fatalf("expected priority tie DECISION_AMBIGUOUS_MATCH, got %v", err)
	}
}

func TestParameterizedProvenanceAndPacklessCustomKind(t *testing.T) {
	// Also tests packless DB-style custom ParameterKind ("tenant_quotas")
	reg := engine.NewKindRegistry()
	minCap := 50.0
	maxCap := 5000.0
	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "tenant_quotas", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["daily_cap"],
				"properties": {
					"daily_cap": {"type": "integer", "minimum": 1}
				},
				"additionalProperties": false
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/daily_cap", Operation: engine.OpReplaceScalar, Min: &minCap, Max: &maxCap},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(decision.DecisionTableKind(decision.KindOptions{
		ParameterKind:     "tenant_quotas",
		ParameterRequired: true,
	})); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "tenant_quotas",
		Metadata:   engine.Metadata{ID: "default_quotas", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"daily_cap": 100}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "decision_table",
		Metadata:   engine.Metadata{ID: "quota_gate", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "tenant_quotas", "id": "default_quotas", "version": "1.0.0"},
			"hitPolicy": "first",
			"rules": [
				{
					"id": "within_cap",
					"when": {"field": "/usage", "op": "lte", "param": "/daily_cap"},
					"output": {"allow": true}
				}
			],
			"defaultOutput": {"allow": false}
		}`),
	}); err != nil {
		t.Fatal(err)
	}

	root := engine.Reference{Kind: "decision_table", ID: "quota_gate", Version: "1.0.0"}
	resolver := engine.NewResolver(reg, store)
	input := json.RawMessage(`{"usage": 250}`)

	// Base -> denied with base provenance
	baseGraph, err := resolver.Resolve(root, engine.Scope{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	baseRes, err := decision.Evaluate(baseGraph, input)
	if err != nil {
		t.Fatal(err)
	}
	if baseRes.Matched || !baseRes.UsedDefault || baseRes.Output["allow"] != false {
		t.Fatalf("expected deny on base quota 100, got %+v", baseRes)
	}
	if baseRes.ParameterProvenance["/spec/daily_cap"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base parameter provenance, got %+v", baseRes.ParameterProvenance)
	}

	// Enterprise overlay -> allowed with overlay provenance
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "ent-quota", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "tenant_quotas", ID: "default_quotas", Version: "1.0.0"},
			Scope:   engine.Scope{"tenant": "enterprise"},
			Changes: json.RawMessage(`{"daily_cap": 1000}`),
		},
	}
	entGraph, err := resolver.Resolve(root, engine.Scope{"tenant": "enterprise"}, []engine.Overlay{ov})
	if err != nil {
		t.Fatal(err)
	}
	entRes, err := decision.Evaluate(entGraph, input)
	if err != nil {
		t.Fatal(err)
	}
	if !entRes.Matched || entRes.UsedDefault || entRes.Output["allow"] != true {
		t.Fatalf("expected allow on enterprise quota 1000, got %+v", entRes)
	}
	prov := entRes.ParameterProvenance["/spec/daily_cap"]
	if prov.Source != engine.ProvenanceSourceOverlay || prov.Scope["tenant"] != "enterprise" || prov.Overlay != "ent-quota@1.0.0" {
		t.Fatalf("unexpected overlay provenance: %+v", prov)
	}
	if entRes.Trace[0].Conditions[0].ParamSource == nil || entRes.Trace[0].Conditions[0].ParamSource.Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected condition trace ParamSource overlay, got %+v", entRes.Trace[0].Conditions[0])
	}
}

func TestStaticValidateCatchesBrokenParamPointer(t *testing.T) {
	reg, store := setupDecisionEnv(t)
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "threshold_profile",
		Metadata:   engine.Metadata{ID: "p", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"max_auto_approve_amount": 1000, "max_risk_score": 50, "allowed_regions": ["us"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "decision_table",
		Metadata:   engine.Metadata{ID: "bad_param", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "threshold_profile", "id": "p", "version": "1.0.0"},
			"hitPolicy": "first",
			"rules": [
				{"id": "r1", "when": {"field": "/amount", "op": "lte", "param": "/missing_field"}, "output": {"ok": true}}
			]
		}`),
	}); err != nil {
		t.Fatal(err)
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(
		engine.Reference{Kind: "decision_table", ID: "bad_param", Version: "1.0.0"},
		engine.Scope{},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := decision.Validate(resolved); !engine.HasCode(err, decision.CodeDecisionParamNotFound) {
		t.Fatalf("expected DECISION_PARAM_NOT_FOUND, got %v", err)
	}
}

func TestStringRegexOpsAndInputFieldComparison(t *testing.T) {
	reg, store := setupDecisionEnv(t)

	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "decision_table",
		Metadata:   engine.Metadata{ID: "routing_rules", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"hitPolicy": "first",
			"rules": [
				{
					"id": "same_region_and_prefix",
					"when": {
						"all": [
							{"field": "/region", "op": "eq", "inputField": "/billing_region"},
							{"field": "/code", "op": "starts_with", "value": "ENT-"},
							{"field": "/code", "op": "ends_with", "value": "-US"},
							{"field": "/email", "op": "matches", "value": "^[^@]+@acme\\.com$"},
							{"field": "/tags", "op": "not_contains", "value": "blocked"},
							{"field": "/note", "op": "not_matches", "value": "(?i)fraud"}
						]
					},
					"output": {"tier": "fast_lane"}
				}
			],
			"defaultOutput": {"tier": "standard"}
		}`),
	}); err != nil {
		t.Fatal(err)
	}

	resolved, err := engine.NewResolver(reg, store).Resolve(
		engine.Reference{Kind: "decision_table", ID: "routing_rules", Version: "1.0.0"},
		engine.Scope{},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Match case
	res, err := decision.Evaluate(resolved, json.RawMessage(`{
		"region": "us-east",
		"billing_region": "us-east",
		"code": "ENT-99-US",
		"email": "alice@acme.com",
		"tags": ["vip", "annual"],
		"note": "verified customer"
	}`))
	if err != nil {
		t.Fatalf("evaluate match failed: %v", err)
	}
	if !res.Matched || res.Output["tier"] != "fast_lane" {
		t.Fatalf("expected fast_lane match, got %+v", res)
	}
	if res.Trace[0].Conditions[0].InputFieldRef != "/billing_region" {
		t.Fatalf("expected InputFieldRef /billing_region in trace, got %+v", res.Trace[0].Conditions[0])
	}

	// Missing inputField RHS triggers Missing=true and falls back cleanly without error
	missRes, err := decision.Evaluate(resolved, json.RawMessage(`{
		"region": "us-east",
		"code": "ENT-99-US",
		"email": "alice@acme.com",
		"tags": [],
		"note": "ok"
	}`))
	if err != nil {
		t.Fatalf("evaluate missing RHS failed: %v", err)
	}
	if missRes.Matched || !missRes.UsedDefault || !missRes.Trace[0].Conditions[0].Missing {
		t.Fatalf("expected default + Missing trace when inputField missing, got %+v", missRes)
	}

	// Static invalid regex rejected in Validate
	badRegexSpec := decision.TableSpec{
		HitPolicy: decision.HitPolicyFirst,
		Rules: []decision.Rule{{
			ID:     "bad_rx",
			When:   decision.ConditionNode{Field: "/email", Op: decision.OpMatches, Value: json.RawMessage(`"[unclosed"`)},
			Output: map[string]any{"ok": true},
		}},
	}
	if err := decision.ValidateSpec("decision_table/bad@1.0.0", badRegexSpec); !engine.HasCode(err, decision.CodeDecisionInvalid) {
		t.Fatalf("expected %s for bad regex, got %v", decision.CodeDecisionInvalid, err)
	}
}

func TestComputedOutputsAndParameterProvenance(t *testing.T) {
	reg := engine.NewKindRegistry()
	feeParamKind := engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "fee_policy", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["rate", "min_fee", "discount_label"],
				"properties": {
					"rate": {"type": "number"},
					"min_fee": {"type": "number"},
					"discount_label": {"type": "string"}
				}
			}`),
			Overrides: []engine.OverrideRule{
				{Path: "/rate", Operation: engine.OpReplaceScalar},
				{Path: "/discount_label", Operation: engine.OpReplaceScalar},
			},
		},
	}
	if err := reg.Register(feeParamKind); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(decision.DecisionTableKind(decision.KindOptions{
		KindID:        "fee_calc",
		Version:       "1.0.0",
		ParameterKind: "fee_policy",
	})); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	paramDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "fee_policy",
		Metadata: engine.Metadata{ID: "base_fees", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"rate": 0.05, "min_fee": 10, "discount_label": "STD"}`),
	}
	tableDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "fee_calc",
		Metadata: engine.Metadata{ID: "calc", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "fee_policy", "id": "base_fees", "version": "1.0.0"},
			"hitPolicy": "first",
			"rules": [
				{
					"id": "express",
					"when": {"field": "/amount", "op": "gte", "value": 100},
					"output": {
						"fee": {"$expr": "round(max(input(\"/amount\") * param(\"/rate\"), param(\"/min_fee\")))"},
						"code": {"$expr": "concat(param(\"/discount_label\"), \"-\", input(\"/currency\"))"}
					}
				}
			],
			"defaultOutput": {
				"fee": {"$expr": "param(\"/min_fee\")"},
				"code": "MIN"
			}
		}`),
	}
	if _, err := store.Put(paramDef); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(tableDef); err != nil {
		t.Fatal(err)
	}

	scope := engine.Scope{"plan": "pro"}
	ov := engine.Overlay{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "pro-rate", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: paramDef.Ref(), Scope: scope, Changes: json.RawMessage(`{"rate": 0.02, "discount_label": "PRO"}`)},
	}

	resolved, err := engine.NewResolver(reg, store).Resolve(tableDef.Ref(), scope, []engine.Overlay{ov})
	if err != nil {
		t.Fatal(err)
	}

	// Note: conditions do NOT reference /rate or /discount_label — ONLY the computed $expr output does!
	res, err := decision.Evaluate(resolved, json.RawMessage(`{"amount": 1000, "currency": "USD"}`))
	if err != nil {
		t.Fatalf("evaluate computed output failed: %v", err)
	}
	if res.Output["fee"] != json.Number("20") || res.Output["code"] != "PRO-USD" {
		t.Fatalf("unexpected computed output: %#v", res.Output)
	}
	if res.ParameterProvenance["/spec/rate"].Overlay != "pro-rate@1.0.0" {
		t.Fatalf("expected overlaid provenance for /spec/rate accessed in output $expr, got %+v", res.ParameterProvenance)
	}
	if res.ParameterProvenance["/spec/min_fee"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base provenance for /spec/min_fee, got %+v", res.ParameterProvenance)
	}

	// DefaultOutput also evaluates $expr when no rule matches
	defRes, err := decision.Evaluate(resolved, json.RawMessage(`{"amount": 50, "currency": "USD"}`))
	if err != nil {
		t.Fatalf("evaluate defaultOutput $expr failed: %v", err)
	}
	if !defRes.UsedDefault || defRes.Output["fee"] != json.Number("10") {
		t.Fatalf("unexpected defaultOutput $expr result: %+v", defRes)
	}

	// Missing param pointer inside output $expr fails static Validate
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "fee_calc",
		Metadata: engine.Metadata{ID: "bad_expr_param", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "fee_policy", "id": "base_fees", "version": "1.0.0"},
			"hitPolicy": "first",
			"rules": [
				{
					"id": "r1",
					"when": {"field": "/amount", "op": "gt", "value": 0},
					"output": {"x": {"$expr": "param(\"/no_such_param\")"}}
				}
			]
		}`),
	}); err != nil {
		t.Fatal(err)
	}
	badGraph, err := engine.NewResolver(reg, store).Resolve(
		engine.Reference{Kind: "fee_calc", ID: "bad_expr_param", Version: "1.0.0"},
		engine.Scope{},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := decision.Validate(badGraph); !engine.HasCode(err, decision.CodeDecisionParamNotFound) {
		t.Fatalf("expected %s for missing param in output $expr, got %v", decision.CodeDecisionParamNotFound, err)
	}
}

func TestCustomDecisionOperatorsAndFunctions(t *testing.T) {
	ev := decision.NewEvaluator()

	// Reject overriding built-in operator or function
	if err := ev.RegisterOperator(decision.OperatorDef{
		Name: decision.OpEq,
		Eval: func(a, b any) (bool, error) { return false, nil },
	}); !engine.HasCode(err, decision.CodeDecisionInvalid) {
		t.Fatalf("expected %s shadowing builtin op, got %v", decision.CodeDecisionInvalid, err)
	}
	if err := ev.RegisterFunc("lower", func(args []any) (any, error) { return "", nil }); !engine.HasCode(err, decision.CodeDecisionInvalid) {
		t.Fatalf("expected %s shadowing builtin expr func, got %v", decision.CodeDecisionInvalid, err)
	}

	// Register customer binary operator ("email_domain") and unary operator ("is_business_hours")
	if err := ev.RegisterOperator(decision.OperatorDef{
		Name: "email_domain",
		ValidateExpected: func(expected any) error {
			s, ok := expected.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return fmt.Errorf("domain must be non-empty string")
			}
			return nil
		},
		Eval: func(actual, expected any) (bool, error) {
			email, ok := actual.(string)
			if !ok {
				return false, fmt.Errorf("actual must be email string")
			}
			domain := expected.(string)
			return strings.HasSuffix(strings.ToLower(email), "@"+strings.ToLower(domain)), nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ev.RegisterOperator(decision.OperatorDef{
		Name:  "non_empty_string",
		Unary: true,
		Eval: func(actual, _ any) (bool, error) {
			s, ok := actual.(string)
			return ok && strings.TrimSpace(s) != "", nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := ev.RegisterFunc("tag_score", func(args []any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("expected 1 arg")
		}
		return json.Number(fmt.Sprintf("%d", len(args[0].([]any))*10)), nil
	}); err != nil {
		t.Fatal(err)
	}

	reg := engine.NewKindRegistry()
	if err := reg.Register(decision.DecisionTableKind(decision.KindOptions{
		CustomOperators:      []string{"email_domain"},
		CustomUnaryOperators: []string{"non_empty_string"},
	})); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: decision.DefaultKindID,
		Metadata: engine.Metadata{ID: "customer_custom", Version: "1.0.0", KindVersion: decision.DefaultKindVersion},
		Spec: json.RawMessage(`{
			"hitPolicy": "first",
			"rules": [
				{
					"id": "acme_staff",
					"when": {
						"all": [
							{"field": "/email", "op": "email_domain", "value": "acme.io"},
							{"field": "/department", "op": "non_empty_string"}
						]
					},
					"output": {
						"queue": "internal",
						"score": {"$expr": "tag_score(input(\"/tags\"))"}
					}
				}
			],
			"defaultOutput": {"queue": "external"}
		}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(def.Ref(), engine.Scope{}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Package default evaluator rejects unregistered custom operator cleanly
	if _, err := decision.Evaluate(resolved, json.RawMessage(`{"email":"a@acme.io","department":"eng","tags":["x"]}`)); !engine.HasCode(err, decision.CodeDecisionUnsupportedOp) {
		t.Fatalf("expected %s on defaultEvaluator, got %v", decision.CodeDecisionUnsupportedOp, err)
	}

	// Custom Evaluator matches rule and evaluates custom expr func
	res, err := ev.Evaluate(resolved, json.RawMessage(`{"email":"Alice@ACME.IO","department":"eng","tags":["x","y"]}`))
	if err != nil {
		t.Fatalf("custom evaluator failed: %v", err)
	}
	if !res.Matched || res.Output["queue"] != "internal" || res.Output["score"] != json.Number("20") {
		t.Fatalf("unexpected custom operator/func result: %+v", res)
	}

	// Test ValidateExpected on invalid target
	badSpec := decision.TableSpec{
		HitPolicy: decision.HitPolicyFirst,
		Rules: []decision.Rule{{
			ID:     "bad_dom",
			When:   decision.ConditionNode{Field: "/email", Op: "email_domain", Value: json.RawMessage(`123`)},
			Output: map[string]any{"ok": true},
		}},
	}
	if err := ev.ValidateSpec("decision_table/bad@1.0.0", badSpec); !engine.HasCode(err, decision.CodeDecisionTypeMismatch) {
		t.Fatalf("expected %s for custom ValidateExpected failure, got %v", decision.CodeDecisionTypeMismatch, err)
	}

	// Verify AllowCustomOperators mode allows arbitrary operator names in Kind schema while Evaluator validates them
	regFlex := engine.NewKindRegistry()
	if err := regFlex.Register(decision.DecisionTableKind(decision.KindOptions{
		KindID:               "flex_table",
		Version:              "1.0.0",
		AllowCustomOperators: true,
	})); err != nil {
		t.Fatal(err)
	}
	storeFlex := engine.NewDefinitionStore(regFlex)
	flexDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "flex_table",
		Metadata: engine.Metadata{ID: "flex1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"hitPolicy": "first",
			"rules": [
				{"id": "r1", "when": {"field": "/email", "op": "email_domain", "value": "acme.io"}, "output": {"ok": true}}
			]
		}`),
	}
	if _, err := storeFlex.Put(flexDef); err != nil {
		t.Fatalf("expected AllowCustomOperators schema put to succeed, got %v", err)
	}
}

func TestConditionExprLeafAndCompiledTableHotPath(t *testing.T) {
	ev := decision.NewEvaluator()
	if err := ev.RegisterOperator(decision.OperatorDef{
		Name: "email_domain",
		Eval: func(actual, expected any) (bool, error) {
			s, ok := actual.(string)
			if !ok {
				return false, fmt.Errorf("expected string")
			}
			return strings.HasSuffix(strings.ToLower(s), "@"+strings.ToLower(expected.(string))), nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	reg := engine.NewKindRegistry()
	if err := reg.Register(engine.Kind{
		APIVersion: engine.APIVersionV1, Kind: engine.KindType,
		Metadata: engine.Metadata{ID: "thresh", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["cap", "special_name"],
				"properties": {
					"cap": {"type": "integer"},
					"special_name": {"type": "string"}
				}
			}`),
			Overrides: []engine.OverrideRule{{Path: "/cap", Operation: engine.OpReplaceScalar}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(decision.DecisionTableKind(decision.KindOptions{
		KindID:          "hot_rules",
		Version:         "1.0.0",
		ParameterKind:   "thresh",
		CustomOperators: []string{"email_domain"},
	})); err != nil {
		t.Fatal(err)
	}

	store := engine.NewDefinitionStore(reg)
	paramDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "thresh",
		Metadata: engine.Metadata{ID: "p1", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:     json.RawMessage(`{"cap": 500, "special_name": "watermarkrequest"}`),
	}
	tableDef := engine.Definition{
		APIVersion: engine.APIVersionV1, Kind: "hot_rules",
		Metadata: engine.Metadata{ID: "disp", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "thresh", "id": "p1", "version": "1.0.0"},
			"hitPolicy": "first",
			"rules": [
				{
					"id": "special_case_expr",
					"when": {
						"all": [
							{"expr": "lower(trim(input(\"/statusName\"))) == param(\"/special_name\") && input(\"/count\") <= param(\"/cap\")"},
							{"field": "/email", "op": "email_domain", "value": "studio.org"}
						]
					},
					"output": {
						"renderer": "results_only",
						"limit": {"$expr": "param(\"/cap\") * 2"}
					}
				},
				{
					"id": "numeric_gt",
					"when": {"field": "/count", "op": "gt", "param": "/cap"},
					"output": {"renderer": "overflow"}
				}
			],
			"defaultOutput": {"renderer": "DisplayV2"}
		}`),
	}
	if _, err := store.Put(paramDef); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(tableDef); err != nil {
		t.Fatal(err)
	}

	scope := engine.Scope{"env": "prod"}
	resolved, err := engine.NewResolver(reg, store).Resolve(tableDef.Ref(), scope, []engine.Overlay{{
		APIVersion: engine.APIVersionV1, Kind: engine.OverlayType,
		Metadata: engine.Metadata{ID: "prod-cap", Version: "1.0.0"},
		Spec:     engine.OverlaySpec{Target: paramDef.Ref(), Scope: scope, Changes: json.RawMessage(`{"cap": 1000}`)},
	}})
	if err != nil {
		t.Fatal(err)
	}

	ct, err := ev.Compile(resolved)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}

	// EvaluateMap using native Go primitives (int, string) matches Evaluate(rawJSON) identically
	mapRes, err := ct.EvaluateMap(map[string]any{
		"statusName": " WatermarkRequest ",
		"count":      800,
		"email":      "ops@studio.org",
	})
	if err != nil {
		t.Fatalf("EvaluateMap failed: %v", err)
	}
	if !mapRes.Matched || mapRes.MatchedRuleIDs[0] != "special_case_expr" || mapRes.Output["limit"] != json.Number("2000") {
		t.Fatalf("unexpected EvaluateMap result: %+v", mapRes)
	}
	if mapRes.Trace[0].Conditions[0].Expr == "" || !mapRes.Trace[0].Conditions[0].Passed {
		t.Fatalf("expected ConditionTrace.Expr recorded, got %+v", mapRes.Trace[0].Conditions[0])
	}
	if mapRes.ParameterProvenance["/spec/cap"].Overlay != "prod-cap@1.0.0" {
		t.Fatalf("expected /spec/cap overlay provenance from when.expr/output.$expr, got %+v", mapRes.ParameterProvenance)
	}

	rawRes, err := ev.Evaluate(resolved, json.RawMessage(`{"statusName":" WatermarkRequest ","count":800,"email":"ops@studio.org"}`))
	if err != nil {
		t.Fatal(err)
	}
	bMap, _ := json.Marshal(mapRes)
	bRaw, _ := json.Marshal(rawRes)
	if string(bMap) != string(bRaw) {
		t.Fatalf("CompiledTable.EvaluateMap differs from Evaluate:\nmap=%s\nraw=%s", bMap, bRaw)
	}

	// Static validation catches missing param(...) pointer in when.expr
	badExprSpec := decision.TableSpec{
		Parameters: &engine.Reference{Kind: "thresh", ID: "p1", Version: "1.0.0"},
		HitPolicy:  decision.HitPolicyFirst,
		Rules: []decision.Rule{{
			ID:     "r1",
			When:   decision.ConditionNode{Expr: `param("/ghost_param") == 1`},
			Output: map[string]any{"ok": true},
		}},
	}
	resolvedBad := resolved
	defCopy := resolved.Definitions[tableDef.Ref().String()]
	specBytes, _ := json.Marshal(badExprSpec)
	defCopy.Definition.Spec = specBytes
	resolvedBad.Definitions = map[string]engine.ResolvedDefinition{
		tableDef.Ref().String(): defCopy,
		paramDef.Ref().String(): resolved.Definitions[paramDef.Ref().String()],
	}
	if err := decision.Validate(resolvedBad); !engine.HasCode(err, decision.CodeDecisionParamNotFound) {
		t.Fatalf("expected %s for missing param in when.expr, got %v", decision.CodeDecisionParamNotFound, err)
	}

	// Non-boolean when.expr returns CodeDecisionTypeMismatch cleanly at runtime
	nonBoolSpec := badExprSpec
	nonBoolSpec.Rules[0].When.Expr = `"not_a_bool"`
	specBytes2, _ := json.Marshal(nonBoolSpec)
	defCopy.Definition.Spec = specBytes2
	resolvedBad.Definitions[tableDef.Ref().String()] = defCopy
	if _, err := decision.Evaluate(resolvedBad, json.RawMessage(`{}`)); !engine.HasCode(err, decision.CodeDecisionTypeMismatch) {
		t.Fatalf("expected %s for non-bool when.expr, got %v", decision.CodeDecisionTypeMismatch, err)
	}
}

func TestDecisionLimits(t *testing.T) {
	ev := decision.NewEvaluator()
	if err := ev.SetLimits(decision.Limits{
		MaxRules:          2,
		MaxConditionDepth: 2,
		ExprLimits:        expr.Limits{MaxASTDepth: 2, MaxEvalSteps: 3},
	}); err != nil {
		t.Fatal(err)
	}

	// MaxRules check
	tooManyRules := decision.TableSpec{
		HitPolicy: decision.HitPolicyFirst,
		Rules: []decision.Rule{
			{ID: "r1", When: decision.ConditionNode{Field: "/a", Op: decision.OpExists}, Output: map[string]any{"x": 1}},
			{ID: "r2", When: decision.ConditionNode{Field: "/b", Op: decision.OpExists}, Output: map[string]any{"x": 2}},
			{ID: "r3", When: decision.ConditionNode{Field: "/c", Op: decision.OpExists}, Output: map[string]any{"x": 3}},
		},
	}
	if err := ev.ValidateSpec("decision_table/many@1.0.0", tooManyRules); !engine.HasCode(err, decision.CodeDecisionLimitExceeded) {
		t.Fatalf("expected %s for MaxRules, got %v", decision.CodeDecisionLimitExceeded, err)
	}

	// MaxConditionDepth check (depth 3: root all -> all -> leaf)
	leaf := decision.ConditionNode{Field: "/a", Op: decision.OpExists}
	deepCond := decision.TableSpec{
		HitPolicy: decision.HitPolicyFirst,
		Rules: []decision.Rule{{
			ID:     "deep",
			When:   decision.ConditionNode{All: []decision.ConditionNode{{All: []decision.ConditionNode{leaf}}}},
			Output: map[string]any{"x": 1},
		}},
	}
	if err := ev.ValidateSpec("decision_table/deep@1.0.0", deepCond); !engine.HasCode(err, decision.CodeDecisionLimitExceeded) {
		t.Fatalf("expected %s for MaxConditionDepth, got %v", decision.CodeDecisionLimitExceeded, err)
	}

	// ExprLimits propagation at compile/validate and eval time
	deepExprSpec := decision.TableSpec{
		HitPolicy: decision.HitPolicyFirst,
		Rules: []decision.Rule{{
			ID:     "deep_expr",
			When:   decision.ConditionNode{Expr: `(((input("/a") == 1)))`},
			Output: map[string]any{"x": 1},
		}},
	}
	if err := ev.ValidateSpec("decision_table/deep_expr@1.0.0", deepExprSpec); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for ExprLimits.MaxASTDepth, got %v", expr.CodeExprLimitExceeded, err)
	}

	reg := engine.NewKindRegistry()
	if err := decision.RegisterDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)
	def := engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       decision.DefaultKindID,
		Metadata:   engine.Metadata{ID: "eval_cap", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"hitPolicy":"first","rules":[{"id":"r1","when":{"expr":"1 + 2 + 3 == 6"},"output":{"ok":true}}]}`),
	}
	if _, err := store.Put(def); err != nil {
		t.Fatal(err)
	}
	resolved, err := engine.NewResolver(reg, store).Resolve(def.Ref(), engine.Scope{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ev.Evaluate(resolved, json.RawMessage(`{}`)); !engine.HasCode(err, expr.CodeExprLimitExceeded) {
		t.Fatalf("expected %s for ExprLimits.MaxEvalSteps, got %v", expr.CodeExprLimitExceeded, err)
	}
}
