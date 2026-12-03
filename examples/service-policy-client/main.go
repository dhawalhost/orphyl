package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/dhawalhost/orphyl/engine"
)

// EffectiveEndpointConfig is the typed runtime configuration a microservice
// consumes after Orphyl resolves the endpoint graph and any tenant overlay.
type EffectiveEndpointConfig struct {
	URL               string
	MaxAttempts       int
	BackoffMS         int
	Strategy          string
	MaxAttemptsSource engine.Provenance
	StrategySource    engine.Provenance
}

// BuildEngine demonstrates registering Kinds and storing immutable Definitions
// purely in Go code (e.g., backed by a database or RPC store rather than disk packs).
func BuildEngine() (*engine.KindRegistry, *engine.DefinitionStore, error) {
	reg := engine.NewKindRegistry()

	minAttempts := 1.0
	maxAttempts := 10.0
	retryKind := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "retry_policy", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["max_attempts", "backoff_ms", "strategy"],
				"properties": {
					"max_attempts": { "type": "integer", "minimum": 1 },
					"backoff_ms":   { "type": "integer", "minimum": 0 },
					"strategy":     { "type": "string", "enum": ["fixed", "exponential"] }
				},
				"additionalProperties": false
			}`),
			Overrides: []engine.OverrideRule{
				{
					Path:      "/max_attempts",
					Operation: engine.OpReplaceScalar,
					Min:       &minAttempts,
					Max:       &maxAttempts,
				},
				{
					Path:      "/strategy",
					Operation: engine.OpReplaceScalar,
				},
			},
		},
	}
	if err := reg.Register(retryKind); err != nil {
		return nil, nil, err
	}

	endpointKind := engine.Kind{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.KindType,
		Metadata:   engine.Metadata{ID: "service_endpoint", Version: "1.0.0"},
		Spec: engine.KindSpec{
			Schema: json.RawMessage(`{
				"type": "object",
				"required": ["url", "retry_policy"],
				"properties": {
					"url": { "type": "string" },
					"retry_policy": {
						"type": "object",
						"required": ["kind", "id", "version"],
						"properties": {
							"kind":    { "const": "retry_policy" },
							"id":      { "type": "string" },
							"version": { "type": "string" }
						}
					}
				},
				"additionalProperties": false
			}`),
			References: []engine.ReferenceRule{
				{Path: "/retry_policy", TargetKind: "retry_policy", Required: true},
			},
		},
	}
	if err := reg.Register(endpointKind); err != nil {
		return nil, nil, err
	}

	store := engine.NewDefinitionStore(reg)

	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "retry_policy",
		Metadata:   engine.Metadata{ID: "standard_retry", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"max_attempts": 3,
			"backoff_ms": 200,
			"strategy": "fixed"
		}`),
	}); err != nil {
		return nil, nil, err
	}

	if _, err := store.Put(engine.Definition{
		APIVersion: engine.APIVersionV1,
		Kind:       "service_endpoint",
		Metadata:   engine.Metadata{ID: "billing_api", Version: "1.0.0", KindVersion: "1.0.0"},
		Spec: json.RawMessage(`{
			"url": "https://billing.internal/v1",
			"retry_policy": {
				"kind": "retry_policy",
				"id": "standard_retry",
				"version": "1.0.0"
			}
		}`),
	}); err != nil {
		return nil, nil, err
	}

	return reg, store, nil
}

// ResolveEndpointConfig resolves an endpoint Definition and its referenced retry_policy
// into a typed struct ready for an application HTTP/RPC client.
func ResolveEndpointConfig(
	resolver *engine.Resolver,
	endpointRef engine.Reference,
	scope engine.Scope,
	overlay *engine.Overlay,
) (EffectiveEndpointConfig, error) {
	var overlays []engine.Overlay
	if overlay != nil {
		overlays = []engine.Overlay{*overlay}
	}

	resolved, err := resolver.Resolve(endpointRef, scope, overlays)
	if err != nil {
		return EffectiveEndpointConfig{}, err
	}

	epNode := resolved.Definitions[endpointRef.String()]
	var epSpec struct {
		URL         string           `json:"url"`
		RetryPolicy engine.Reference `json:"retry_policy"`
	}
	if err := json.Unmarshal(epNode.Definition.Spec, &epSpec); err != nil {
		return EffectiveEndpointConfig{}, err
	}

	retryNode := resolved.Definitions[epSpec.RetryPolicy.String()]
	var retrySpec struct {
		MaxAttempts int    `json:"max_attempts"`
		BackoffMS   int    `json:"backoff_ms"`
		Strategy    string `json:"strategy"`
	}
	if err := json.Unmarshal(retryNode.Definition.Spec, &retrySpec); err != nil {
		return EffectiveEndpointConfig{}, err
	}

	return EffectiveEndpointConfig{
		URL:               epSpec.URL,
		MaxAttempts:       retrySpec.MaxAttempts,
		BackoffMS:         retrySpec.BackoffMS,
		Strategy:          retrySpec.Strategy,
		MaxAttemptsSource: retryNode.Provenance["/spec/max_attempts"],
		StrategySource:    retryNode.Provenance["/spec/strategy"],
	}, nil
}

func main() {
	reg, store, err := BuildEngine()
	if err != nil {
		log.Fatalf("build engine: %v", err)
	}
	resolver := engine.NewResolver(reg, store)
	endpointRef := engine.Reference{Kind: "service_endpoint", ID: "billing_api", Version: "1.0.0"}
	retryRef := engine.Reference{Kind: "retry_policy", ID: "standard_retry", Version: "1.0.0"}

	// 1. Default tenant using base policy
	baseCfg, err := ResolveEndpointConfig(resolver, endpointRef, engine.Scope{"tenant": "standard"}, nil)
	if err != nil {
		log.Fatalf("resolve standard: %v", err)
	}
	fmt.Printf("1. Standard tenant: url=%s max_attempts=%d (%s) backoff_ms=%d strategy=%s (%s)\n",
		baseCfg.URL, baseCfg.MaxAttempts, baseCfg.MaxAttemptsSource.Source,
		baseCfg.BackoffMS, baseCfg.Strategy, baseCfg.StrategySource.Source,
	)

	// 2. Enterprise tenant customizing a transitive dependency (retry_policy)
	entOverlay := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "enterprise-retry", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  retryRef,
			Scope:   engine.Scope{"tenant": "enterprise"},
			Changes: json.RawMessage(`{"max_attempts": 5, "strategy": "exponential"}`),
		},
	}
	entCfg, err := ResolveEndpointConfig(resolver, endpointRef, engine.Scope{"tenant": "enterprise"}, &entOverlay)
	if err != nil {
		log.Fatalf("resolve enterprise: %v", err)
	}
	fmt.Printf("2. Enterprise tenant: url=%s max_attempts=%d (%s:%s) backoff_ms=%d strategy=%s (%s:%s)\n",
		entCfg.URL,
		entCfg.MaxAttempts, entCfg.MaxAttemptsSource.Source, entCfg.MaxAttemptsSource.Overlay,
		entCfg.BackoffMS,
		entCfg.Strategy, entCfg.StrategySource.Source, entCfg.StrategySource.Overlay,
	)

	// 3. Invalid overlay exceeding max=10 bound -> atomic rejection
	badOverlay := engine.Overlay{
		APIVersion: engine.APIVersionV1,
		Kind:       engine.OverlayType,
		Metadata:   engine.Metadata{ID: "bad-retry", Version: "1.0.0"},
		Spec: engine.OverlaySpec{
			Target:  retryRef,
			Scope:   engine.Scope{"tenant": "enterprise"},
			Changes: json.RawMessage(`{"max_attempts": 99}`),
		},
	}
	_, err = ResolveEndpointConfig(resolver, endpointRef, engine.Scope{"tenant": "enterprise"}, &badOverlay)
	if engine.HasCode(err, engine.CodeOverlayConstraintViolation) {
		var engErr *engine.Error
		errors.As(err, &engErr)
		fmt.Printf("3. Rejected invalid overlay atomically: code=%s artifact=%s path=%s msg=%s\n",
			engErr.Code, engErr.Artifact, engErr.Path, engErr.Message,
		)
	} else {
		log.Fatalf("expected OVERLAY_CONSTRAINT_VIOLATION, got %v", err)
	}
}
