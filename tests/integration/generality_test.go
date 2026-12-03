package integration_test

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

func TestSecondUnrelatedPackGenerality(t *testing.T) {
	// Proves Gate 12: an unrelated domain pack (service_policy) works purely via artifacts
	// with zero domain-specific core engine code.
	lp, err := pack.LoadDir("../../packs/service_policy")
	if err != nil {
		t.Fatalf("load service_policy pack: %v", err)
	}
	if err := pack.ValidatePack(lp); err != nil {
		t.Fatalf("validate service_policy pack: %v", err)
	}

	resolver := engine.NewResolver(lp.Registry, lp.Store)
	endpointRef := engine.Reference{Kind: "service_endpoint", ID: "billing_api", Version: "1.0.0"}
	retryRef := engine.Reference{Kind: "retry_policy", ID: "standard_retry", Version: "1.0.0"}

	// Base resolution
	baseRes, err := resolver.Resolve(endpointRef, engine.Scope{}, nil)
	if err != nil {
		t.Fatalf("resolve base service_endpoint: %v", err)
	}
	if len(baseRes.Dependencies) != 1 || baseRes.Dependencies[0] != retryRef {
		t.Fatalf("expected dependency [%s], got %+v", retryRef, baseRes.Dependencies)
	}

	// Enterprise tenant resolution with overlay targeting transitive dependency retry_policy
	ov, err := pack.LoadOverlayFile("../../packs/service_policy/overlays/enterprise_retry.json")
	if err != nil {
		t.Fatalf("load enterprise overlay: %v", err)
	}
	entRes, err := resolver.Resolve(endpointRef, engine.Scope{"tenant": "enterprise"}, []engine.Overlay{ov})
	if err != nil {
		t.Fatalf("resolve enterprise service_endpoint: %v", err)
	}

	resolvedRetry := entRes.Definitions[retryRef.String()]
	var spec struct {
		MaxAttempts int    `json:"max_attempts"`
		BackoffMs   int    `json:"backoff_ms"`
		Strategy    string `json:"strategy"`
	}
	if err := json.Unmarshal(resolvedRetry.Definition.Spec, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.MaxAttempts != 5 || spec.BackoffMs != 200 || spec.Strategy != "exponential" {
		t.Fatalf("unexpected overlaid retry policy: %+v", spec)
	}

	if resolvedRetry.Provenance["/spec/max_attempts"].Source != engine.ProvenanceSourceOverlay ||
		resolvedRetry.Provenance["/spec/strategy"].Source != engine.ProvenanceSourceOverlay ||
		resolvedRetry.Provenance["/spec/backoff_ms"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("unexpected provenance on overlaid retry_policy: %+v", resolvedRetry.Provenance)
	}

	// Root endpoint remains base-sourced
	resolvedEndpoint := entRes.Definitions[endpointRef.String()]
	if resolvedEndpoint.Provenance["/spec/url"].Source != engine.ProvenanceSourceBase {
		t.Fatalf("expected base provenance on service_endpoint url, got %+v", resolvedEndpoint.Provenance)
	}
}
