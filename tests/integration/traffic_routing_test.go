package integration_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

func TestTrafficRoutingConstraintsAndMultiTargetDiffEndToEnd(t *testing.T) {
	lp, err := pack.LoadDir("../../packs/traffic_routing")
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	if err := pack.ValidatePack(lp); err != nil {
		t.Fatalf("ValidatePack: %v", err)
	}

	resolver := engine.NewResolver(lp.Registry, lp.Store)
	policyRoot := engine.Reference{Kind: "traffic_policy", ID: "canary_rollout", Version: "1.0.0"}
	gatewayRoot := engine.Reference{Kind: "gateway_route", ID: "api_gateway", Version: "1.0.0"}

	if len(lp.Overlays) != 2 {
		t.Fatalf("expected 2 overlays in traffic_routing pack, got %d", len(lp.Overlays))
	}

	var canaryOv engine.Overlay
	for _, ov := range lp.Overlays {
		if ov.Metadata.ID == "beta-canary" {
			canaryOv = ov
		}
	}

	// 1. Single-target base vs beta canary resolution (90/10 -> 50/50)
	basePolicy, err := resolver.Resolve(policyRoot, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("base policy resolve: %v", err)
	}
	var baseSpec struct {
		Weights map[string]int `json:"weights"`
	}
	if err := json.Unmarshal(basePolicy.Definitions[policyRoot.String()].Definition.Spec, &baseSpec); err != nil {
		t.Fatal(err)
	}
	if baseSpec.Weights["v1"] != 90 || baseSpec.Weights["v2"] != 10 {
		t.Fatalf("unexpected base weights: %+v", baseSpec.Weights)
	}

	betaPolicy, err := resolver.Resolve(policyRoot, engine.Scope{"tenant": "beta"}, []engine.Overlay{canaryOv})
	if err != nil {
		t.Fatalf("beta policy resolve: %v", err)
	}
	betaDef := betaPolicy.Definitions[policyRoot.String()]
	var betaSpec struct {
		Weights map[string]int `json:"weights"`
	}
	if err := json.Unmarshal(betaDef.Definition.Spec, &betaSpec); err != nil {
		t.Fatal(err)
	}
	if betaSpec.Weights["v1"] != 50 || betaSpec.Weights["v2"] != 50 {
		t.Fatalf("unexpected beta weights: %+v", betaSpec.Weights)
	}
	if betaDef.Provenance["/spec/weights/v1"].Source != engine.ProvenanceSourceOverlay ||
		betaDef.Provenance["/spec/weights/v2"].Source != engine.ProvenanceSourceOverlay {
		t.Fatalf("expected overlay provenance on weights: %+v", betaDef.Provenance)
	}

	// 2. Multi-target resolution on gateway_route/api_gateway@1.0.0 with both overlays
	baseGateway, err := resolver.Resolve(gatewayRoot, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("base gateway resolve: %v", err)
	}
	betaGateway, err := resolver.Resolve(gatewayRoot, engine.Scope{"tenant": "beta"}, lp.Overlays)
	if err != nil {
		t.Fatalf("beta gateway multi-overlay resolve: %v", err)
	}

	diff, err := engine.DiffGraphs(baseGateway, betaGateway)
	if err != nil {
		t.Fatalf("DiffGraphs: %v", err)
	}
	if !diff.Changed || len(diff.Nodes) != 2 {
		t.Fatalf("expected 2 modified nodes in gateway diff, got %+v", diff)
	}
	if diff.Nodes[0].Key != "rate_limit/default_limit@1.0.0" || diff.Nodes[1].Key != "traffic_policy/canary_rollout@1.0.0" {
		t.Fatalf("unexpected modified node keys: %+v", diff.Nodes)
	}
	if len(diff.Nodes[0].FieldChanges) != 1 || diff.Nodes[0].FieldChanges[0].Path != "/spec/requests_per_sec" {
		t.Fatalf("unexpected rate_limit field changes: %+v", diff.Nodes[0].FieldChanges)
	}
	if len(diff.Nodes[1].FieldChanges) != 2 {
		t.Fatalf("unexpected canary_rollout field changes: %+v", diff.Nodes[1].FieldChanges)
	}

	// 3. Unbalanced tenant overlay (60 + 10 = 70 != 100) rejected atomically
	badOverlay := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "bad-canary", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  policyRoot,
			Scope:   engine.Scope{"tenant": "beta"},
			Changes: json.RawMessage(`{"weights":{"v1":60}}`),
		},
	}
	if _, err := resolver.Resolve(policyRoot, engine.Scope{"tenant": "beta"}, []engine.Overlay{badOverlay}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for unbalanced overlay, got %v", engine.CodeConstraintViolation, err)
	}
}
