package decision_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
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
