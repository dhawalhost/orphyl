package engine

import (
	"fmt"
	"sort"
)

// Resolver performs pure, deterministic resolution of a Definition graph with optional explicit Overlay.
type Resolver struct {
	registry *KindRegistry
	store    *DefinitionStore
}

// NewResolver constructs a Resolver over registry and store.
func NewResolver(registry *KindRegistry, store *DefinitionStore) *Resolver {
	return &Resolver{
		registry: registry,
		store:    store,
	}
}

// Resolve resolves root and all transitive dependencies for scope and at most one explicit overlay.
// Resolution is pure, deterministic, side-effect-free, and never mutates store snapshots.
func (r *Resolver) Resolve(root Reference, scope Scope, overlays []Overlay) (ResolvedGraph, error) {
	if r == nil || r.registry == nil || r.store == nil {
		return ResolvedGraph{}, newError(CodeDefInvalid, root.String(), "", "resolver requires non-nil registry and store")
	}
	if len(overlays) > 1 {
		return ResolvedGraph{}, newError(
			CodeOverlayStackingNotSupported,
			root.String(),
			"",
			fmt.Sprintf("overlay stacking is not supported in v0 (got %d overlays, max 1)", len(overlays)),
		)
	}

	graph, err := BuildGraph(r.store, r.registry, root)
	if err != nil {
		return ResolvedGraph{}, err
	}

	var activeOverlay *Overlay
	if len(overlays) == 1 {
		ov := overlays[0]
		if err := ValidateOverlayEnvelope(ov); err != nil {
			return ResolvedGraph{}, err
		}
		targetKey := ov.Spec.Target.String()
		if _, inGraph := graph.Nodes[targetKey]; !inGraph {
			return ResolvedGraph{}, newError(
				CodeOverlayTargetMismatch,
				fmt.Sprintf("Overlay/%s@%s", ov.Metadata.ID, ov.Metadata.Version),
				"/spec/target",
				fmt.Sprintf("overlay target %s is not in resolved graph rooted at %s", targetKey, root.String()),
			)
		}
		activeOverlay = &ov
	}

	nodeKeys := make([]string, 0, len(graph.Nodes))
	for k := range graph.Nodes {
		nodeKeys = append(nodeKeys, k)
	}
	sort.Strings(nodeKeys)

	resolvedDefs := make(map[string]ResolvedDefinition, len(nodeKeys))

	for _, key := range nodeKeys {
		snap := graph.Nodes[key]
		kind, compiled, err := r.registry.Get(snap.Definition.Kind, snap.KindVersion)
		if err != nil {
			return ResolvedGraph{}, err
		}

		effectiveSpec := CloneBytes(snap.Definition.Spec)
		var appliedPaths map[string]bool
		var nodeOverlay *Overlay

		if activeOverlay != nil && activeOverlay.Spec.Target == snap.Definition.Ref() {
			effectiveSpec, appliedPaths, err = ApplyOverlay(kind, compiled, snap, scope, *activeOverlay)
			if err != nil {
				return ResolvedGraph{}, err
			}
			if _, err := validateReferencesForSpec(r.store, kind, snap.Definition.Ref().String(), effectiveSpec); err != nil {
				return ResolvedGraph{}, err
			}
			nodeOverlay = activeOverlay
		}

		prov, err := BuildProvenance(snap.Definition.Ref(), effectiveSpec, nodeOverlay, appliedPaths)
		if err != nil {
			return ResolvedGraph{}, err
		}

		effDef := Definition{
			APIVersion: snap.Definition.APIVersion,
			Kind:       snap.Definition.Kind,
			Metadata:   snap.Definition.Metadata,
			Spec:       effectiveSpec,
		}
		resolvedDefs[key] = ResolvedDefinition{
			Definition:  effDef,
			KindVersion: snap.KindVersion,
			Provenance:  prov,
		}
	}

	effectiveSpecs := make(map[string][]byte, len(nodeKeys))
	for _, key := range nodeKeys {
		effectiveSpecs[key] = resolvedDefs[key].Definition.Spec
	}
	for _, key := range nodeKeys {
		rd := resolvedDefs[key]
		kind, _, err := r.registry.Get(rd.Definition.Kind, rd.KindVersion)
		if err != nil {
			return ResolvedGraph{}, err
		}
		if err := ValidateGraphConstraints(kind, key, rd.Definition.Spec, effectiveSpecs); err != nil {
			return ResolvedGraph{}, err
		}
	}

	deps := make([]Reference, len(graph.Dependencies))
	copy(deps, graph.Dependencies)

	return ResolvedGraph{
		Root:         root,
		Definitions:  resolvedDefs,
		Dependencies: deps,
	}, nil
}
