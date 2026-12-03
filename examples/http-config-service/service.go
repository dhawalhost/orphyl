package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/pack"
)

type overlayKey struct {
	target string
	tenant string
}

// Service is a generic HTTP configuration microservice backed by Orphyl Core.
// The host application owns pack loading, HTTP routing, and explicit tenant overlay selection;
// Orphyl Core owns schema validation, typed reference resolution, overlay safety, and provenance.
type Service struct {
	registry *engine.KindRegistry
	store    *engine.DefinitionStore
	resolver *engine.Resolver
	overlays map[overlayKey]engine.Overlay
}

// NewServiceFromPack loads and validates a pack directory and indexes overlays by (target, tenant).
func NewServiceFromPack(packDir string) (*Service, error) {
	lp, err := pack.LoadDir(packDir)
	if err != nil {
		return nil, err
	}
	if err := pack.ValidatePack(lp); err != nil {
		return nil, err
	}

	overlays := make(map[overlayKey]engine.Overlay, len(lp.Overlays))
	for _, ov := range lp.Overlays {
		tenant := ov.Spec.Scope["tenant"]
		if tenant == "" {
			continue
		}
		key := overlayKey{
			target: ov.Spec.Target.String(),
			tenant: tenant,
		}
		overlays[key] = ov
	}

	return &Service{
		registry: lp.Registry,
		store:    lp.Store,
		resolver: engine.NewResolver(lp.Registry, lp.Store),
		overlays: overlays,
	}, nil
}

// Handler returns the HTTP routes for the configuration service.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /v1/endpoints/{id}", s.handleGetEndpoint)
	mux.HandleFunc("POST /v1/overlays/dry-run", s.handleOverlayDryRun)
	return mux
}

func (s *Service) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSONResponse(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Service) handleGetEndpoint(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSONResponse(w, http.StatusBadRequest, map[string]string{"error": "endpoint id is required"})
		return
	}
	version := strings.TrimSpace(r.URL.Query().Get("version"))
	if version == "" {
		version = "1.0.0"
	}

	root := engine.Reference{
		Kind:    "service_endpoint",
		ID:      id,
		Version: version,
	}
	if err := root.Validate(root.String(), ""); err != nil {
		writeEngineError(w, http.StatusBadRequest, err)
		return
	}

	graph, err := engine.BuildGraph(s.store, s.registry, root)
	if err != nil {
		status := http.StatusBadRequest
		if engine.HasCode(err, engine.CodeDefNotFound) {
			status = http.StatusNotFound
		}
		writeEngineError(w, status, err)
		return
	}

	tenant := strings.TrimSpace(r.Header.Get("X-Tenant"))
	var overlays []engine.Overlay
	if tenant != "" {
		if ov, found := s.findOverlayForGraph(graph, tenant); found {
			overlays = []engine.Overlay{ov}
		}
	}

	resolved, err := s.resolver.Resolve(root, engine.Scope{"tenant": tenant}, overlays)
	if err != nil {
		writeEngineError(w, http.StatusBadRequest, err)
		return
	}

	epNode := resolved.Definitions[root.String()]
	var epSpec struct {
		URL         string           `json:"url"`
		RetryPolicy engine.Reference `json:"retry_policy"`
	}
	if err := json.Unmarshal(epNode.Definition.Spec, &epSpec); err != nil {
		writeJSONResponse(w, http.StatusInternalServerError, map[string]string{
			"error": fmt.Sprintf("decode service_endpoint spec: %v", err),
		})
		return
	}

	retryKey := epSpec.RetryPolicy.String()
	retryNode := resolved.Definitions[retryKey]
	var retrySpec struct {
		MaxAttempts int    `json:"max_attempts"`
		BackoffMS   int    `json:"backoff_ms"`
		Strategy    string `json:"strategy"`
	}
	if err := json.Unmarshal(retryNode.Definition.Spec, &retrySpec); err != nil {
		writeJSONResponse(w, http.StatusInternalServerError, map[string]string{
			"error": fmt.Sprintf("decode retry_policy spec: %v", err),
		})
		return
	}

	depStrings := make([]string, 0, len(resolved.Dependencies))
	for _, dep := range resolved.Dependencies {
		depStrings = append(depStrings, dep.String())
	}

	writeJSONResponse(w, http.StatusOK, map[string]any{
		"endpoint": root.String(),
		"tenant":   tenant,
		"url":      epSpec.URL,
		"retryPolicy": map[string]any{
			"ref":         retryKey,
			"maxAttempts": retrySpec.MaxAttempts,
			"backoffMs":   retrySpec.BackoffMS,
			"strategy":    retrySpec.Strategy,
		},
		"dependencies": depStrings,
		"provenance":   retryNode.Provenance,
	})
}

func (s *Service) findOverlayForGraph(graph *engine.DependencyGraph, tenant string) (engine.Overlay, bool) {
	keys := make([]string, 0, len(graph.Nodes))
	for k := range graph.Nodes {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		if ov, ok := s.overlays[overlayKey{target: key, tenant: tenant}]; ok {
			return ov, true
		}
	}
	return engine.Overlay{}, false
}

func (s *Service) handleOverlayDryRun(w http.ResponseWriter, r *http.Request) {
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()

	var ov engine.Overlay
	if err := dec.Decode(&ov); err != nil {
		writeJSONResponse(w, http.StatusBadRequest, map[string]string{
			"error": fmt.Sprintf("invalid overlay JSON: %v", err),
		})
		return
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeJSONResponse(w, http.StatusBadRequest, map[string]string{
			"error": "unexpected trailing JSON content in request body",
		})
		return
	}

	resolved, err := s.resolver.Resolve(ov.Spec.Target, ov.Spec.Scope, []engine.Overlay{ov})
	if err != nil {
		writeEngineError(w, http.StatusBadRequest, err)
		return
	}

	writeJSONResponse(w, http.StatusOK, map[string]any{
		"status":   "valid",
		"resolved": resolved,
	})
}

func writeJSONResponse(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

func writeEngineError(w http.ResponseWriter, status int, err error) {
	var engErr *engine.Error
	if errors.As(err, &engErr) {
		writeJSONResponse(w, status, engErr)
		return
	}
	writeJSONResponse(w, status, map[string]string{"error": err.Error()})
}
