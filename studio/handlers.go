package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/decision"
	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/migrate"
	"github.com/dhawalhost/orphyl/template"
	"github.com/dhawalhost/orphyl/transform"
	"github.com/dhawalhost/orphyl/ui"
	"github.com/dhawalhost/orphyl/workflow"
)

const maxRequestBodyBytes = 2 << 20 // 2 MiB

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"writable": s.writable,
	})
}

func (s *Server) handleWorkspace(w http.ResponseWriter, _ *http.Request) {
	kinds := s.registry.List()
	if kinds == nil {
		kinds = make([]engine.Kind, 0)
	}

	snaps := s.store.All()
	defs := make([]DefinitionItem, 0, len(snaps))
	for _, snap := range snaps {
		defs = append(defs, DefinitionItem{
			Ref:         snap.Definition.Ref().String(),
			Kind:        snap.Definition.Kind,
			ID:          snap.Definition.Metadata.ID,
			Version:     snap.Definition.Metadata.Version,
			KindVersion: snap.KindVersion,
			ContentHash: snap.ContentHash,
			Definition:  snap.Definition,
		})
	}

	s.mu.RLock()
	ovKeys := make([]string, 0, len(s.overlays))
	for k := range s.overlays {
		ovKeys = append(ovKeys, k)
	}
	sort.Strings(ovKeys)
	overlays := make([]OverlayItem, 0, len(ovKeys))
	for _, k := range ovKeys {
		ov := s.overlays[k]
		overlays = append(overlays, OverlayItem{
			Key:     k,
			Target:  ov.Spec.Target,
			Scope:   ov.Spec.Scope,
			Overlay: ov,
		})
	}

	migKeys := make([]string, 0, len(s.migrations))
	for k := range s.migrations {
		migKeys = append(migKeys, k)
	}
	sort.Strings(migKeys)
	migrations := make([]MigrationItem, 0, len(migKeys))
	for _, k := range migKeys {
		m := s.migrations[k]
		migrations = append(migrations, MigrationItem{
			Artifact:        k,
			TargetKind:      m.Spec.TargetKind,
			FromKindVersion: m.Spec.FromKindVersion,
			ToKindVersion:   m.Spec.ToKindVersion,
			Migration:       m,
		})
	}
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, WorkspaceResponse{
		PackDir:     s.packDir,
		Writable:    s.writable,
		Kinds:       kinds,
		Definitions: defs,
		Overlays:    overlays,
		Migrations:  migrations,
	})
}

func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request) {
	rootStr := strings.TrimSpace(r.URL.Query().Get("root"))
	if rootStr == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "root query parameter is required"})
		return
	}
	root, err := engine.ParseReference(rootStr)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	g, err := engine.BuildGraph(s.store, s.registry, root)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	deps := make([]string, 0, len(g.Dependencies))
	for _, d := range g.Dependencies {
		deps = append(deps, d.String())
	}

	edges := make(map[string][]string, len(g.Edges))
	for k, list := range g.Edges {
		out := make([]string, 0, len(list))
		for _, target := range list {
			out = append(out, target.String())
		}
		edges[k] = out
	}

	kindVersions := make(map[string]string, len(g.Nodes))
	for k, snap := range g.Nodes {
		kindVersions[k] = snap.KindVersion
	}

	writeJSON(w, http.StatusOK, GraphResponse{
		Root:         g.Root.String(),
		Dependencies: deps,
		Edges:        edges,
		KindVersions: kindVersions,
	})
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	var req ResolveRequest
	if err := decodeStrictBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	root, err := engine.ParseReference(strings.TrimSpace(req.Root))
	if err != nil {
		writeEngineError(w, err)
		return
	}

	overlays, err := s.collectOverlays(req.OverlayKeys, req.InlineOverlays)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	resolver := engine.NewResolver(s.registry, s.store)
	baseGraph, err := resolver.Resolve(root, engine.Scope{}, nil)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	resolved, err := resolver.Resolve(root, req.Scope, overlays)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	diff, err := engine.DiffGraphs(baseGraph, resolved)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, ResolveResponse{
		Resolved: resolved,
		Diff:     diff,
	})
}

func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request) {
	var req DiffRequest
	if err := decodeStrictBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	beforeRoot, err := engine.ParseReference(strings.TrimSpace(req.BeforeRoot))
	if err != nil {
		writeEngineError(w, err)
		return
	}
	afterRoot := beforeRoot
	if strings.TrimSpace(req.AfterRoot) != "" {
		afterRoot, err = engine.ParseReference(strings.TrimSpace(req.AfterRoot))
		if err != nil {
			writeEngineError(w, err)
			return
		}
	}

	overlays, err := s.collectOverlays(req.OverlayKeys, req.InlineOverlays)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	resolver := engine.NewResolver(s.registry, s.store)
	beforeGraph, err := resolver.Resolve(beforeRoot, engine.Scope{}, nil)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	afterGraph, err := resolver.Resolve(afterRoot, req.Scope, overlays)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	diff, err := engine.DiffGraphs(beforeGraph, afterGraph)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) handleDefinitions(w http.ResponseWriter, r *http.Request) {
	var req DefinitionAuthorRequest
	if err := decodeStrictBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if !req.DryRun {
		s.mu.Lock()
		defer s.mu.Unlock()
	}

	storedDef, hash, err := s.validateDefinitionCandidate(req.Definition)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	refStr := storedDef.Ref().String()

	if req.DryRun {
		writeJSON(w, http.StatusOK, DefinitionAuthorResponse{
			Valid:       true,
			Ref:         refStr,
			ContentHash: hash,
			Definition:  storedDef,
			Persisted:   false,
		})
		return
	}

	var writtenFile string
	if s.writable {
		writtenFile, err = writeImmutableJSON(s.packDir, "definitions", storedDef.Metadata.ID, storedDef.Metadata.Version, storedDef)
		if err != nil {
			writeEngineError(w, err)
			return
		}
	}

	snap, err := s.store.Put(storedDef)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, DefinitionAuthorResponse{
		Valid:       true,
		Ref:         snap.Definition.Ref().String(),
		ContentHash: snap.ContentHash,
		Definition:  snap.Definition,
		Persisted:   true,
		WrittenFile: writtenFile,
	})
}

func (s *Server) handleOverlays(w http.ResponseWriter, r *http.Request) {
	var req OverlayAuthorRequest
	if err := decodeStrictBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	ov := req.Overlay
	if err := engine.ValidateOverlayEnvelope(ov); err != nil {
		writeEngineError(w, err)
		return
	}
	ovKey := overlayKey(ov)

	if !req.DryRun {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, exists := s.overlays[ovKey]; exists {
			writeEngineError(w, &engine.Error{
				Code:     "OVERLAY_ALREADY_EXISTS",
				Artifact: ovKey,
				Path:     "/metadata/version",
				Message:  fmt.Sprintf("overlay %s already exists and cannot be overwritten", ovKey),
			})
			return
		}
	}

	baseSnap, err := s.store.Get(ov.Spec.Target)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	kind, compiled, err := s.registry.Get(baseSnap.Definition.Kind, baseSnap.KindVersion)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	effSpec, appliedPaths, err := engine.ApplyOverlay(kind, compiled, baseSnap, ov.Spec.Scope, ov)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	if err := s.registry.ValidateSpec(baseSnap.Definition.Kind, baseSnap.KindVersion, baseSnap.Definition.Ref().String(), effSpec); err != nil {
		writeEngineError(w, err)
		return
	}

	candidateDef := baseSnap.Definition
	candidateDef.Spec = effSpec
	candidateSnap := engine.Snapshot{
		Definition:  candidateDef,
		KindVersion: baseSnap.KindVersion,
	}
	refs, err := engine.ValidateReferences(s.store, s.registry, candidateSnap)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	specsByKey := make(map[string][]byte, len(refs)+1)
	specsByKey[baseSnap.Definition.Ref().String()] = effSpec
	for _, ref := range refs {
		depSnap, err := s.store.Get(ref)
		if err != nil {
			writeEngineError(w, err)
			return
		}
		specsByKey[ref.String()] = depSnap.Definition.Spec
	}
	if err := engine.ValidateGraphConstraints(kind, baseSnap.Definition.Ref().String(), effSpec, specsByKey); err != nil {
		writeEngineError(w, err)
		return
	}

	prov, err := engine.BuildProvenance(baseSnap.Definition.Ref(), effSpec, &ov, appliedPaths)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	baseProv, err := engine.BuildProvenance(baseSnap.Definition.Ref(), baseSnap.Definition.Spec, nil, nil)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	fieldChanges, err := engine.DiffResolvedDefinitions(
		engine.ResolvedDefinition{
			Definition:  baseSnap.Definition,
			KindVersion: baseSnap.KindVersion,
			Provenance:  baseProv,
		},
		engine.ResolvedDefinition{
			Definition:  candidateDef,
			KindVersion: baseSnap.KindVersion,
			Provenance:  prov,
		},
	)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	if req.DryRun {
		writeJSON(w, http.StatusOK, OverlayAuthorResponse{
			Valid:         true,
			Key:           ovKey,
			Overlay:       ov,
			EffectiveSpec: effSpec,
			Provenance:    prov,
			FieldChanges:  fieldChanges,
			Persisted:     false,
		})
		return
	}

	var writtenFile string
	if s.writable {
		writtenFile, err = writeImmutableJSON(s.packDir, "overlays", ov.Metadata.ID, ov.Metadata.Version, ov)
		if err != nil {
			writeEngineError(w, err)
			return
		}
	}
	s.overlays[ovKey] = ov

	writeJSON(w, http.StatusCreated, OverlayAuthorResponse{
		Valid:         true,
		Key:           ovKey,
		Overlay:       ov,
		EffectiveSpec: effSpec,
		Provenance:    prov,
		FieldChanges:  fieldChanges,
		Persisted:     true,
		WrittenFile:   writtenFile,
	})
}

func (s *Server) handleMigrationRun(w http.ResponseWriter, r *http.Request) {
	var req MigrationRunRequest
	if err := decodeStrictBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	var mig migrate.Migration
	switch {
	case req.InlineMigration != nil:
		mig = *req.InlineMigration
	case strings.TrimSpace(req.MigrationKey) != "":
		s.mu.RLock()
		loaded, ok := s.migrations[strings.TrimSpace(req.MigrationKey)]
		s.mu.RUnlock()
		if !ok {
			writeEngineError(w, &engine.Error{
				Code:     migrate.CodeMigrationInvalid,
				Artifact: req.MigrationKey,
				Path:     "/migrationKey",
				Message:  fmt.Sprintf("migration %q not found in workspace", req.MigrationKey),
			})
			return
		}
		mig = loaded
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "migrationKey or inlineMigration is required"})
		return
	}

	target, err := engine.ParseReference(strings.TrimSpace(req.Target))
	if err != nil {
		writeEngineError(w, err)
		return
	}

	if req.Apply {
		s.mu.Lock()
		defer s.mu.Unlock()
	}

	var overlays []engine.Overlay
	if req.Apply {
		overlays, err = s.collectOverlaysLocked(req.OverlayKeys, req.InlineOverlays)
	} else {
		overlays, err = s.collectOverlays(req.OverlayKeys, req.InlineOverlays)
	}
	if err != nil {
		writeEngineError(w, err)
		return
	}

	res, err := migrate.Run(s.store, s.registry, mig, migrate.Options{
		Target:            target,
		NewVersion:        strings.TrimSpace(req.NewVersion),
		NewOverlayVersion: strings.TrimSpace(req.NewOverlayVersion),
		Overlays:          overlays,
	})
	if err != nil {
		writeEngineError(w, err)
		return
	}

	if !req.Apply {
		writeJSON(w, http.StatusOK, MigrationRunResponse{
			Result:  res,
			Applied: false,
		})
		return
	}

	if !res.Compatible {
		writeEngineError(w, &engine.Error{
			Code:     migrate.CodeMigrationStepFailed,
			Artifact: res.Migration,
			Path:     "/overlays",
			Message:  "cannot apply migration while one or more overlays are incompatible",
		})
		return
	}

	for _, ovRes := range res.Overlays {
		if ovRes.MigratedOverlay == nil {
			continue
		}
		k := overlayKey(*ovRes.MigratedOverlay)
		if _, exists := s.overlays[k]; exists {
			writeEngineError(w, &engine.Error{
				Code:     migrate.CodeMigrationVersionConflict,
				Artifact: k,
				Path:     "/metadata/version",
				Message:  fmt.Sprintf("migrated overlay %s already exists", k),
			})
			return
		}
	}

	var writtenFiles []string
	if s.writable {
		writtenFiles, err = migrate.WriteResult(s.packDir, res)
		if err != nil {
			writeEngineError(w, err)
			return
		}
	}

	if _, err := s.store.Put(res.Definition); err != nil {
		writeEngineError(w, err)
		return
	}
	for _, ovRes := range res.Overlays {
		if ovRes.MigratedOverlay == nil {
			continue
		}
		s.overlays[overlayKey(*ovRes.MigratedOverlay)] = *ovRes.MigratedOverlay
	}

	writeJSON(w, http.StatusCreated, MigrationRunResponse{
		Result:       res,
		Applied:      true,
		WrittenFiles: writtenFiles,
	})
}

func (s *Server) handleDecisionEvaluate(w http.ResponseWriter, r *http.Request) {
	s.handleGraphInputEndpoint(w, r, func(resolved engine.ResolvedGraph, input json.RawMessage) (any, error) {
		return decision.Evaluate(resolved, input)
	})
}

func (s *Server) handleTransformExecute(w http.ResponseWriter, r *http.Request) {
	s.handleGraphInputEndpoint(w, r, func(resolved engine.ResolvedGraph, input json.RawMessage) (any, error) {
		return transform.Execute(resolved, input)
	})
}

func (s *Server) handleTemplateRender(w http.ResponseWriter, r *http.Request) {
	s.handleGraphInputEndpoint(w, r, func(resolved engine.ResolvedGraph, input json.RawMessage) (any, error) {
		return template.Render(resolved, input)
	})
}

func (s *Server) handleUIEvaluate(w http.ResponseWriter, r *http.Request) {
	s.handleGraphInputEndpoint(w, r, func(resolved engine.ResolvedGraph, input json.RawMessage) (any, error) {
		return ui.Evaluate(resolved, input)
	})
}

func (s *Server) handleWorkflowRun(w http.ResponseWriter, r *http.Request) {
	var req WorkflowRunRequest
	if err := decodeStrictBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	resolved, err := s.resolveGraphForRequest(req.Root, req.Scope, req.OverlayKeys, req.InlineOverlays)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	res, err := workflow.RunWithOptions(r.Context(), resolved, req.Input, workflow.RunOptions{DryRun: req.DryRun})
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) resolveGraphForRequest(
	rootStr string,
	scope engine.Scope,
	overlayKeys []string,
	inlineOverlays []engine.Overlay,
) (engine.ResolvedGraph, error) {
	root, err := engine.ParseReference(strings.TrimSpace(rootStr))
	if err != nil {
		return engine.ResolvedGraph{}, err
	}
	overlays, err := s.collectOverlays(overlayKeys, inlineOverlays)
	if err != nil {
		return engine.ResolvedGraph{}, err
	}
	return engine.NewResolver(s.registry, s.store).Resolve(root, scope, overlays)
}

func (s *Server) handleGraphInputEndpoint(
	w http.ResponseWriter,
	r *http.Request,
	execFn func(engine.ResolvedGraph, json.RawMessage) (any, error),
) {
	var req struct {
		Root           string           `json:"root"`
		Scope          engine.Scope     `json:"scope"`
		OverlayKeys    []string         `json:"overlayKeys,omitempty"`
		InlineOverlays []engine.Overlay `json:"inlineOverlays,omitempty"`
		Input          json.RawMessage  `json:"input"`
	}
	if err := decodeStrictBody(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	resolved, err := s.resolveGraphForRequest(req.Root, req.Scope, req.OverlayKeys, req.InlineOverlays)
	if err != nil {
		writeEngineError(w, err)
		return
	}

	res, err := execFn(resolved, req.Input)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) validateDefinitionCandidate(def engine.Definition) (engine.Definition, string, error) {
	refStr := def.Ref().String()
	if def.APIVersion != engine.APIVersionV1 {
		return engine.Definition{}, "", &engine.Error{
			Code:     engine.CodeDefInvalid,
			Artifact: refStr,
			Path:     "/apiVersion",
			Message:  fmt.Sprintf("unsupported apiVersion %q; expected %q", def.APIVersion, engine.APIVersionV1),
		}
	}
	for _, check := range []struct {
		val, name, path string
	}{
		{def.Kind, "definition kind", "/kind"},
		{def.Metadata.ID, "definition metadata.id", "/metadata/id"},
		{def.Metadata.Version, "definition metadata.version", "/metadata/version"},
	} {
		if err := validateIDValue(check.val, check.name, engine.CodeDefInvalid, refStr, check.path); err != nil {
			return engine.Definition{}, "", err
		}
	}
	if def.Kind == engine.KindType || def.Kind == engine.OverlayType {
		return engine.Definition{}, "", &engine.Error{
			Code:     engine.CodeDefInvalid,
			Artifact: refStr,
			Path:     "/kind",
			Message:  fmt.Sprintf("%q is a meta-kind, not a definition kind", def.Kind),
		}
	}
	if def.Metadata.Version == "latest" {
		return engine.Definition{}, "", &engine.Error{
			Code:     engine.CodeDefInvalid,
			Artifact: refStr,
			Path:     "/metadata/version",
			Message:  "definition version \"latest\" is not allowed",
		}
	}
	if strings.TrimSpace(def.Metadata.KindVersion) == "" {
		return engine.Definition{}, "", &engine.Error{
			Code:     engine.CodeDefMissingKindVersion,
			Artifact: refStr,
			Path:     "/metadata/kindVersion",
			Message:  "definition metadata.kindVersion is required to pin the exact Kind schema version",
		}
	}
	if err := validateIDValue(def.Metadata.KindVersion, "definition metadata.kindVersion", engine.CodeDefInvalid, refStr, "/metadata/kindVersion"); err != nil {
		return engine.Definition{}, "", err
	}
	if def.Metadata.KindVersion == "latest" {
		return engine.Definition{}, "", &engine.Error{
			Code:     engine.CodeDefInvalid,
			Artifact: refStr,
			Path:     "/metadata/kindVersion",
			Message:  "kindVersion \"latest\" is not allowed",
		}
	}

	if _, err := s.store.Get(def.Ref()); err == nil {
		return engine.Definition{}, "", &engine.Error{
			Code:     engine.CodeDefAlreadyExists,
			Artifact: refStr,
			Message:  fmt.Sprintf("snapshot %s already exists and is immutable", refStr),
		}
	}

	kind, compiled, err := s.registry.Get(def.Kind, def.Metadata.KindVersion)
	if err != nil {
		return engine.Definition{}, "", err
	}
	if err := compiled.Validate(refStr, def.Spec); err != nil {
		return engine.Definition{}, "", err
	}

	specObj, err := engine.DecodeJSONObject(def.Spec)
	if err != nil {
		return engine.Definition{}, "", &engine.Error{
			Code:     engine.CodeDefInvalid,
			Artifact: refStr,
			Path:     "/spec",
			Message:  "definition spec must be a JSON object",
			Cause:    err,
		}
	}
	canonBytes, err := engine.CanonicalMarshal(specObj)
	if err != nil {
		return engine.Definition{}, "", &engine.Error{
			Code:     engine.CodeDefInvalid,
			Artifact: refStr,
			Path:     "/spec",
			Message:  "failed to canonicalize spec JSON",
			Cause:    err,
		}
	}
	canonSpec := json.RawMessage(canonBytes)

	if err := engine.ValidateLocalConstraints(kind, refStr, canonSpec); err != nil {
		return engine.Definition{}, "", err
	}
	if err := s.registry.ValidateSpec(def.Kind, kind.Metadata.Version, refStr, canonSpec); err != nil {
		return engine.Definition{}, "", err
	}

	storedDef := engine.Definition{
		APIVersion: def.APIVersion,
		Kind:       def.Kind,
		Metadata:   def.Metadata,
		Spec:       canonSpec,
	}
	candidateSnap := engine.Snapshot{
		Definition:  storedDef,
		KindVersion: kind.Metadata.Version,
	}

	refs, err := engine.ValidateReferences(s.store, s.registry, candidateSnap)
	if err != nil {
		return engine.Definition{}, "", err
	}
	specsByKey := make(map[string][]byte, len(refs)+1)
	specsByKey[refStr] = canonSpec
	for _, ref := range refs {
		depSnap, err := s.store.Get(ref)
		if err != nil {
			return engine.Definition{}, "", err
		}
		specsByKey[ref.String()] = depSnap.Definition.Spec
	}
	if err := engine.ValidateGraphConstraints(kind, refStr, canonSpec, specsByKey); err != nil {
		return engine.Definition{}, "", err
	}

	hash, err := engine.CanonicalHash(storedDef)
	if err != nil {
		return engine.Definition{}, "", &engine.Error{
			Code:     engine.CodeDefInvalid,
			Artifact: refStr,
			Message:  "failed to compute snapshot hash",
			Cause:    err,
		}
	}

	return storedDef, hash, nil
}

func (s *Server) collectOverlays(keys []string, inline []engine.Overlay) ([]engine.Overlay, error) {
	if len(keys) == 0 {
		return append([]engine.Overlay(nil), inline...), nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.collectOverlaysLocked(keys, inline)
}

func (s *Server) collectOverlaysLocked(keys []string, inline []engine.Overlay) ([]engine.Overlay, error) {
	out := make([]engine.Overlay, 0, len(keys)+len(inline))
	for _, k := range keys {
		ov, ok := s.overlays[k]
		if !ok {
			return nil, &engine.Error{
				Code:     engine.CodeOverlayInvalid,
				Artifact: k,
				Message:  fmt.Sprintf("overlay %q not found in workspace", k),
			}
		}
		out = append(out, ov)
	}
	out = append(out, inline...)
	return out, nil
}

func validateIDValue(val, fieldName, code, artifact, path string) error {
	if strings.TrimSpace(val) == "" {
		return &engine.Error{Code: code, Artifact: artifact, Path: path, Message: fmt.Sprintf("%s is required", fieldName)}
	}
	if strings.ContainsAny(val, " \t\r\n") {
		return &engine.Error{Code: code, Artifact: artifact, Path: path, Message: fmt.Sprintf("%s %q must not contain whitespace", fieldName, val)}
	}
	if strings.ContainsAny(val, "/@") {
		return &engine.Error{Code: code, Artifact: artifact, Path: path, Message: fmt.Sprintf("%s %q must not contain '/' or '@'", fieldName, val)}
	}
	return nil
}

func decodeStrictBody(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	if err := dec.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON content in request body")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

func writeEngineError(w http.ResponseWriter, err error) {
	var engErr *engine.Error
	if errors.As(err, &engErr) {
		writeJSON(w, httpStatusForError(engErr.Code), engErr)
		return
	}
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
}

func httpStatusForError(code string) int {
	switch code {
	case engine.CodeDefNotFound, engine.CodeKindNotFound:
		return http.StatusNotFound
	case engine.CodeDefAlreadyExists, engine.CodeKindAlreadyExists, migrate.CodeMigrationVersionConflict, "OVERLAY_ALREADY_EXISTS":
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}
