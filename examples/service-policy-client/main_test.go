package main

import (
	"encoding/json"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func TestResolveEndpointConfigScenarios(t *testing.T) {
	reg, store, err := BuildEngine()
	if err != nil {
		t.Fatalf("BuildEngine: %v", err)
	}
	resolver := engine.NewResolver(reg, store)
	endpointRef := engine.Reference{Kind: "service_endpoint", ID: "billing_api", Version: "1.0.0"}
	retryRef := engine.Reference{Kind: "retry_policy", ID: "standard_retry", Version: "1.0.0"}

	t.Run("base resolution without overlay", func(t *testing.T) {
		cfg, err := ResolveEndpointConfig(resolver, endpointRef, engine.Scope{"tenant": "standard"}, nil)
		if err != nil {
			t.Fatalf("ResolveEndpointConfig: %v", err)
		}
		if cfg.URL != "https://billing.internal/v1" || cfg.MaxAttempts != 3 || cfg.BackoffMS != 200 || cfg.Strategy != "fixed" {
			t.Fatalf("unexpected base config: %+v", cfg)
		}
		if cfg.MaxAttemptsSource.Source != engine.ProvenanceSourceBase || cfg.StrategySource.Source != engine.ProvenanceSourceBase {
			t.Fatalf("expected base provenance, got %+v", cfg)
		}
	})

	t.Run("enterprise transitive overlay on retry_policy", func(t *testing.T) {
		ov := engine.Overlay{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.OverlayType,
			Metadata:   engine.Metadata{ID: "enterprise-retry", Version: "1.0.0"},
			Spec: engine.OverlaySpec{
				Target:  retryRef,
				Scope:   engine.Scope{"tenant": "enterprise"},
				Changes: json.RawMessage(`{"max_attempts": 5, "strategy": "exponential"}`),
			},
		}
		cfg, err := ResolveEndpointConfig(resolver, endpointRef, engine.Scope{"tenant": "enterprise"}, &ov)
		if err != nil {
			t.Fatalf("ResolveEndpointConfig: %v", err)
		}
		if cfg.MaxAttempts != 5 || cfg.Strategy != "exponential" || cfg.BackoffMS != 200 {
			t.Fatalf("unexpected enterprise config: %+v", cfg)
		}
		if cfg.MaxAttemptsSource.Source != engine.ProvenanceSourceOverlay ||
			cfg.MaxAttemptsSource.Overlay != "enterprise-retry@1.0.0" ||
			cfg.MaxAttemptsSource.Scope["tenant"] != "enterprise" {
			t.Fatalf("unexpected max_attempts provenance: %+v", cfg.MaxAttemptsSource)
		}
		if cfg.StrategySource.Source != engine.ProvenanceSourceOverlay {
			t.Fatalf("unexpected strategy provenance: %+v", cfg.StrategySource)
		}
	})

	t.Run("out-of-bounds overlay rejected atomically without mutating base", func(t *testing.T) {
		bad := engine.Overlay{
			APIVersion: engine.APIVersionV1,
			Kind:       engine.OverlayType,
			Metadata:   engine.Metadata{ID: "bad-retry", Version: "1.0.0"},
			Spec: engine.OverlaySpec{
				Target:  retryRef,
				Scope:   engine.Scope{"tenant": "enterprise"},
				Changes: json.RawMessage(`{"max_attempts": 99}`),
			},
		}
		if _, err := ResolveEndpointConfig(resolver, endpointRef, engine.Scope{"tenant": "enterprise"}, &bad); !engine.HasCode(err, engine.CodeOverlayConstraintViolation) {
			t.Fatalf("expected %s, got %v", engine.CodeOverlayConstraintViolation, err)
		}

		// Base remains untouched
		cfg, err := ResolveEndpointConfig(resolver, endpointRef, engine.Scope{"tenant": "standard"}, nil)
		if err != nil {
			t.Fatalf("base re-resolve failed: %v", err)
		}
		if cfg.MaxAttempts != 3 || cfg.Strategy != "fixed" {
			t.Fatalf("base config mutated after rejected overlay: %+v", cfg)
		}
	})
}
