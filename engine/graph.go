package engine

import (
	"fmt"
	"sort"
	"strings"
)

// DependencyGraph represents the validated, cycle-free dependency DAG rooted at Root.
type DependencyGraph struct {
	Root         Reference
	Nodes        map[string]Snapshot
	Edges        map[string][]Reference
	Dependencies []Reference
}

func validateRootRef(registry *KindRegistry, root Reference) error {
	if registry != nil && registry.IsUnversionedKind(root.Kind) {
		if root.Version != "" {
			return newError(CodeRefInvalidVersion, root.String(), "", fmt.Sprintf("root kind %q is unversioned; reference must omit version", root.Kind))
		}
		return root.ValidateAny(root.String(), "")
	}
	return root.Validate(root.String(), "")
}

// BuildGraph traverses references starting from root, validates all targets and cycle-freedom,
// and computes a deterministic topological dependency order (dependencies before dependents).
func BuildGraph(store SnapshotReader, registry *KindRegistry, root Reference) (*DependencyGraph, error) {
	if isNilSnapshotReader(store) || registry == nil {
		return nil, newError(CodeDefInvalid, root.String(), "", "graph builder requires non-nil store and registry")
	}
	if err := validateRootRef(registry, root); err != nil {
		return nil, err
	}

	g := &DependencyGraph{
		Root:  root,
		Nodes: make(map[string]Snapshot),
		Edges: make(map[string][]Reference),
	}

	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int)
	var stack []string

	var dfs func(ref Reference) error
	dfs = func(ref Reference) error {
		key := ref.String()
		switch state[key] {
		case visiting:
			cycleStart := 0
			for i, s := range stack {
				if s == key {
					cycleStart = i
					break
				}
			}
			cyclePath := append(append([]string(nil), stack[cycleStart:]...), key)
			return newError(
				CodeGraphCycle,
				key,
				"",
				fmt.Sprintf("cycle detected in definition graph: %s", strings.Join(cyclePath, " -> ")),
			)
		case visited:
			return nil
		}

		snap, err := store.Get(ref)
		if err != nil {
			return err
		}

		state[key] = visiting
		stack = append(stack, key)

		deps, err := ValidateReferences(store, registry, snap)
		if err != nil {
			return err
		}

		g.Nodes[key] = snap
		g.Edges[key] = deps

		for _, dep := range deps {
			if err := dfs(dep); err != nil {
				return err
			}
		}

		stack = stack[:len(stack)-1]
		state[key] = visited
		if key != root.String() {
			g.Dependencies = append(g.Dependencies, ref)
		}
		return nil
	}

	if err := dfs(root); err != nil {
		return nil, err
	}

	nodeKeys := make([]string, 0, len(g.Nodes))
	specsByKey := make(map[string][]byte, len(g.Nodes))
	for k, snap := range g.Nodes {
		nodeKeys = append(nodeKeys, k)
		specsByKey[k] = snap.Definition.Spec
	}
	sort.Strings(nodeKeys)

	for _, key := range nodeKeys {
		snap := g.Nodes[key]
		kind, _, err := registry.Get(snap.Definition.Kind, snap.KindVersion)
		if err != nil {
			return nil, err
		}
		if err := ValidateGraphConstraints(kind, key, snap.Definition.Spec, specsByKey); err != nil {
			return nil, err
		}
	}
	if err := registry.ValidateGraphHooks(root, specsByKey); err != nil {
		return nil, err
	}

	return g, nil
}

// ValidateGraphAll traverses all reachable definitions from root without failing on
// the first error, collecting all missing/invalid references, cycles, and cross-definition
// constraint violations.
func ValidateGraphAll(store SnapshotReader, registry *KindRegistry, root Reference) []*Error {
	if isNilSnapshotReader(store) || registry == nil {
		return []*Error{newError(CodeDefInvalid, root.String(), "", "graph builder requires non-nil store and registry")}
	}
	if err := validateRootRef(registry, root); err != nil {
		return asEngineErrors(err, CodeRefMalformed, root.String(), "")
	}

	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int)
	nodes := make(map[string]Snapshot)
	var stack []string
	var errs []*Error

	var dfs func(ref Reference)
	dfs = func(ref Reference) {
		key := ref.String()
		switch state[key] {
		case visiting:
			cycleStart := 0
			for i, s := range stack {
				if s == key {
					cycleStart = i
					break
				}
			}
			cyclePath := append(append([]string(nil), stack[cycleStart:]...), key)
			errs = append(errs, newError(
				CodeGraphCycle,
				key,
				"",
				fmt.Sprintf("cycle detected in definition graph: %s", strings.Join(cyclePath, " -> ")),
			))
			return
		case visited:
			return
		}

		snap, err := store.Get(ref)
		if err != nil {
			errs = append(errs, asEngineErrors(err, CodeDefNotFound, key, "")...)
			state[key] = visited
			return
		}

		kind, _, err := registry.Get(snap.Definition.Kind, snap.KindVersion)
		if err != nil {
			errs = append(errs, asEngineErrors(err, CodeKindNotFound, key, "/metadata/kindVersion")...)
			state[key] = visited
			return
		}

		state[key] = visiting
		stack = append(stack, key)
		nodes[key] = snap

		deps, refErrs := validateReferencesForSpecAll(store, registry, kind, key, snap.Definition.Spec)
		errs = append(errs, refErrs...)

		for _, dep := range deps {
			dfs(dep)
		}

		stack = stack[:len(stack)-1]
		state[key] = visited
	}

	dfs(root)

	nodeKeys := make([]string, 0, len(nodes))
	specsByKey := make(map[string][]byte, len(nodes))
	for k, snap := range nodes {
		nodeKeys = append(nodeKeys, k)
		specsByKey[k] = snap.Definition.Spec
	}
	sort.Strings(nodeKeys)

	for _, key := range nodeKeys {
		snap := nodes[key]
		kind, _, err := registry.Get(snap.Definition.Kind, snap.KindVersion)
		if err != nil {
			continue
		}
		errs = append(errs, ValidateGraphConstraintsAll(kind, key, snap.Definition.Spec, specsByKey)...)
	}
	errs = append(errs, registry.ValidateGraphHooksAll(root, specsByKey)...)

	return errs
}
