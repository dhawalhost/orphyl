package integration_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

func TestDecisionsPackEndToEnd(t *testing.T) {
	lp, err := pack.LoadDir("../../packs/decisions")
	if err != nil {
		t.Fatalf("load decisions pack: %v", err)
	}
	if err := pack.ValidatePack(lp); err != nil {
		t.Fatalf("validate decisions pack: %v", err)
	}

	root := engine.Reference{Kind: "decision_table", ID: "request_triage", Version: "1.0.0"}
	resolver := engine.NewResolver(lp.Registry, lp.Store)
	input := json.RawMessage(`{"amount": 2500, "risk_score": 40, "region": "us", "verified": true}`)

	// Base limit (1000) -> falls back to defaultOutput manual_review
	baseGraph, err := resolver.Resolve(root, engine.Scope{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := decision.Validate(baseGraph); err != nil {
		t.Fatalf("static Validate(baseGraph): %v", err)
	}
	baseRes, err := decision.Evaluate(baseGraph, input)
	if err != nil {
		t.Fatal(err)
	}
	if baseRes.Matched || !baseRes.UsedDefault || baseRes.Output["action"] != "manual_review" {
		t.Fatalf("expected manual_review defaultOutput on base limits, got %+v", baseRes)
	}
	if baseRes.ParameterProvenance["/spec/max_auto_approve_amount"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base parameter provenance, got %+v", baseRes.ParameterProvenance)
	}

	// Enterprise overlay (5000) -> matches auto_approve with overlay provenance
	entOv, err := pack.LoadOverlayFile("../../packs/decisions/overlays/enterprise_limits.json")
	if err != nil {
		t.Fatal(err)
	}
	entGraph, err := resolver.Resolve(root, engine.Scope{"tenant": "enterprise"}, []engine.Overlay{entOv})
	if err != nil {
		t.Fatal(err)
	}
	entRes, err := decision.Evaluate(entGraph, input)
	if err != nil {
		t.Fatal(err)
	}
	if !entRes.Matched || entRes.UsedDefault || entRes.MatchedRuleIDs[0] != "auto_approve" || entRes.Output["action"] != "approve" {
		t.Fatalf("expected auto_approve on enterprise overlay, got %+v", entRes)
	}
	if entRes.ParameterProvenance["/spec/max_auto_approve_amount"].Source != engine.ProvenanceSourceOverlay ||
		entRes.ParameterProvenance["/spec/max_auto_approve_amount"].Scope["tenant"] != "enterprise" {
		t.Fatalf("expected enterprise overlay provenance, got %+v", entRes.ParameterProvenance)
	}

	// Disallowed region -> rejected via /allowed_regions parameter
	badRegionRes, err := decision.Evaluate(entGraph, json.RawMessage(`{"amount": 100, "risk_score": 5, "region": "latam", "verified": true}`))
	if err != nil {
		t.Fatal(err)
	}
	if !badRegionRes.Matched || badRegionRes.MatchedRuleIDs[0] != "block_disallowed_region" || badRegionRes.Output["action"] != "reject" {
		t.Fatalf("expected block_disallowed_region reject, got %+v", badRegionRes)
	}
}

func TestPacklessDatabaseStyleDecisionWorkflow(t *testing.T) {
	reg := engine.NewKindRegistry()
	if err := decision.RegisterDefaultKinds(reg); err != nil {
		t.Fatal(err)
	}
	store := engine.NewDefinitionStore(reg)

	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "threshold_profile",
		Metadata:   engine.Metadata{ID: "db_limits", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec:       json.RawMessage(`{"max_auto_approve_amount": 500, "max_risk_score": 30, "allowed_regions": ["us"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "decision_table",
		Metadata:   engine.Metadata{ID: "db_policy", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"parameters": {"kind": "threshold_profile", "id": "db_limits", "version": "1.0.0"},
			"hitPolicy": "first",
			"rules": [
				{
					"id": "approve_small",
					"when": {"field": "/amount", "op": "lte", "param": "/max_auto_approve_amount"},
					"output": {"decision": "approve"}
				}
			],
			"defaultOutput": {"decision": "review"}
		}`),
	}); err != nil {
		t.Fatal(err)
	}

	resolved, err := engine.NewResolver(reg, store).Resolve(
		engine.Reference{Kind: "decision_table", ID: "db_policy", Version: "1.0.0"},
		engine.Scope{},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	res, err := decision.Evaluate(resolved, json.RawMessage(`{"amount": 450}`))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Matched || res.Output["decision"] != "approve" {
		t.Fatalf("expected approve in packless workflow, got %+v", res)
	}

	// Custom multi-dimension scope (region + plan) without tenant/environment
	euOv := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "eu-pro", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  engine.Reference{Kind: "threshold_profile", ID: "db_limits", Version: "1.0.0"},
			Scope:   engine.Scope{"region": "eu", "plan": "pro"},
			Changes: json.RawMessage(`{"max_auto_approve_amount": 2500}`),
		},
	}
	euGraph, err := engine.NewResolver(reg, store).Resolve(
		engine.Reference{Kind: "decision_table", ID: "db_policy", Version: "1.0.0"},
		engine.Scope{"region": "eu", "plan": "pro"},
		[]engine.Overlay{euOv},
	)
	if err != nil {
		t.Fatalf("multi-dimension scope resolve failed: %v", err)
	}
	euRes, err := decision.Evaluate(euGraph, json.RawMessage(`{"amount": 2000}`))
	if err != nil {
		t.Fatal(err)
	}
	if !euRes.Matched || euRes.Output["decision"] != "approve" {
		t.Fatalf("expected approve on eu+pro scope, got %+v", euRes)
	}
	prov := euRes.ParameterProvenance["/spec/max_auto_approve_amount"]
	if prov.Scope["region"] != "eu" || prov.Scope["plan"] != "pro" {
		t.Fatalf("expected multi-dimension provenance scope, got %+v", prov)
	}
}
