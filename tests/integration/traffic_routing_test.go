package integration_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

func TestTrafficRoutingConstraintsEndToEnd(t *testing.T) {
	lp, err := pack.LoadDir("../../packs/traffic_routing")
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	if err := pack.ValidatePack(lp); err != nil {
		t.Fatalf("ValidatePack: %v", err)
	}

	resolver := engine.NewResolver(lp.Registry, lp.Store)
	root := engine.Reference{Kind: "traffic_policy", ID: "canary_rollout", Version: "1.0.0"}

	// 1. Base resolution (90/10)
	baseRes, err := resolver.Resolve(root, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("base resolve: %v", err)
	}
	var baseSpec struct {
		Weights map[string]int `json:"weights"`
	}
	if err := json.Unmarshal(baseRes.Definitions[root.String()].Definition.Spec, &baseSpec); err != nil {
		t.Fatal(err)
	}
	if baseSpec.Weights["v1"] != 90 || baseSpec.Weights["v2"] != 10 {
		t.Fatalf("unexpected base weights: %+v", baseSpec.Weights)
	}

	// 2. Beta tenant overlay (50/50 -> sums to 100)
	if len(lp.Overlays) != 1 {
		t.Fatalf("expected 1 overlay in traffic_routing pack, got %d", len(lp.Overlays))
	}
	betaRes, err := resolver.Resolve(root, engine.Scope{Tenant: "beta"}, lp.Overlays)
	if err != nil {
		t.Fatalf("beta resolve: %v", err)
	}
	betaDef := betaRes.Definitions[root.String()]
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

	// 3. Unbalanced tenant overlay (60 + 10 = 70 != 100) rejected atomically
	badOverlay := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "bad-canary", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  root,
			Scope:   engine.Scope{Tenant: "beta"},
			Changes: json.RawMessage(`{"weights":{"v1":60}}`),
		},
	}
	if _, err := resolver.Resolve(root, engine.Scope{Tenant: "beta"}, []engine.Overlay{badOverlay}); !engine.HasCode(err, engine.CodeConstraintViolation) {
		t.Fatalf("expected %s for unbalanced overlay, got %v", engine.CodeConstraintViolation, err)
	}
}
