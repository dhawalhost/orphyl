package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// MaterializeOptions configures how Materialize expands referenced Definitions into a nested JSON tree.
type MaterializeOptions struct {
	// MaxDepth limits reference expansion depth (<= 0 expands the full reachable DAG).
	// Depth 1 expands direct references of Root and leaves deeper references unexpanded.
	MaxDepth int

	// IncludeKinds restricts expansion to referenced target Kind IDs in this slice (empty allows all).
	IncludeKinds []string

	// ExcludeKinds prevents expansion for referenced target Kind IDs in this slice (overrides IncludeKinds).
	ExcludeKinds []string

	// RefAnnotationKey, when non-empty (e.g. "$ref"), records the target Reference.String()
	// on each expanded JSON object when that key does not already exist in the target spec.
	RefAnnotationKey string
}

// MaterializedGraph holds the self-contained nested Spec JSON and remapped RFC 6901 provenance
// produced by Materialize.
type MaterializedGraph struct {
	Root       Reference             `json:"root"`
	Spec       json.RawMessage       `json:"spec"`
	Provenance map[string]Provenance `json:"provenance"`
}

// Materialize recursively expands referenced Definition specs inside resolved along their
// declared ReferenceRule paths into a single nested JSON document with remapped RFC 6901 provenance.
// It is pure, deterministic, and never mutates resolved.
func Materialize(registry *KindRegistry, resolved ResolvedGraph, opts MaterializeOptions) (MaterializedGraph, error) {
	if registry == nil {
		return MaterializedGraph{}, newError(CodeDefInvalid, resolved.Root.String(), "", "Materialize requires a non-nil KindRegistry")
	}
	rootKey := resolved.Root.String()
	if _, ok := resolved.Definitions[rootKey]; !ok {
		return MaterializedGraph{}, newError(CodeDefNotFound, rootKey, "", fmt.Sprintf("resolved graph missing root definition %s", rootKey))
	}

	includeSet := make(map[string]bool, len(opts.IncludeKinds))
	for _, k := range opts.IncludeKinds {
		includeSet[k] = true
	}
	excludeSet := make(map[string]bool, len(opts.ExcludeKinds))
	for _, k := range opts.ExcludeKinds {
		excludeSet[k] = true
	}

	outProv := make(map[string]Provenance)
	visiting := make(map[string]bool)
	var stack []string

	var expandNode func(nodeKey, mountPath string, depth int) (any, error)
	expandNode = func(nodeKey, mountPath string, depth int) (any, error) {
		if visiting[nodeKey] {
			cycleStart := 0
			for i, s := range stack {
				if s == nodeKey {
					cycleStart = i
					break
				}
			}
			cyclePath := append(append([]string(nil), stack[cycleStart:]...), nodeKey)
			return nil, newError(
				CodeGraphCycle,
				nodeKey,
				mountPath,
				fmt.Sprintf("cycle detected while materializing graph: %s", strings.Join(cyclePath, " -> ")),
			)
		}

		rd, ok := resolved.Definitions[nodeKey]
		if !ok {
			return nil, newError(CodeDefNotFound, nodeKey, mountPath, fmt.Sprintf("resolved graph missing referenced definition %s", nodeKey))
		}
		kind, _, err := registry.Get(rd.Definition.Kind, rd.KindVersion)
		if err != nil {
			return nil, err
		}

		doc, err := DecodeJSON(rd.Definition.Spec)
		if err != nil {
			return nil, wrapError(CodeDefInvalid, nodeKey, mountPath, "failed to decode resolved spec for materialization", err)
		}

		visiting[nodeKey] = true
		stack = append(stack, nodeKey)
		defer func() {
			stack = stack[:len(stack)-1]
			visiting[nodeKey] = false
		}()

		extracted, err := ExtractReferences(kind, nodeKey, rd.Definition.Spec)
		if err != nil {
			return nil, err
		}

		expandedPrefixes := make([]string, 0, len(extracted))
		for _, ex := range extracted {
			if opts.MaxDepth > 0 && depth+1 > opts.MaxDepth {
				continue
			}
			targetKind := ex.Reference.Kind
			if excludeSet[targetKind] {
				continue
			}
			if len(includeSet) > 0 && !includeSet[targetKind] {
				continue
			}

			relPtr := strings.TrimPrefix(ex.Path, "/spec")
			childMount := mountPath + relPtr
			targetKey := ex.Reference.String()

			expandedVal, err := expandNode(targetKey, childMount, depth+1)
			if err != nil {
				return nil, err
			}

			if opts.RefAnnotationKey != "" {
				if expandedMap, isMap := expandedVal.(map[string]any); isMap {
					if _, exists := expandedMap[opts.RefAnnotationKey]; !exists {
						expandedMap[opts.RefAnnotationKey] = targetKey
						outProv[JoinPointer(childMount, opts.RefAnnotationKey)] = Provenance{
							Source:     ProvenanceSourceBase,
							Definition: targetKey,
						}
					}
				}
			}

			if err := setAtRelativePointer(doc, relPtr, expandedVal); err != nil {
				return nil, wrapError(CodeDefInvalid, nodeKey, ex.Path, "failed to mount expanded reference", err)
			}
			expandedPrefixes = append(expandedPrefixes, relPtr)
		}

		provKeys := make([]string, 0, len(rd.Provenance))
		for p := range rd.Provenance {
			provKeys = append(provKeys, p)
		}
		sort.Strings(provKeys)

		for _, p := range provKeys {
			relPtr := strings.TrimPrefix(p, "/spec")
			if isUnderAnyPointer(relPtr, expandedPrefixes) {
				continue
			}
			prov := rd.Provenance[p]
			outProv[mountPath+relPtr] = Provenance{
				Source:     prov.Source,
				Definition: prov.Definition,
				Overlay:    prov.Overlay,
				Scope:      prov.Scope.Clone(),
			}
		}

		return doc, nil
	}

	rootDoc, err := expandNode(rootKey, "/spec", 0)
	if err != nil {
		return MaterializedGraph{}, err
	}

	canonSpec, err := CanonicalMarshal(rootDoc)
	if err != nil {
		return MaterializedGraph{}, wrapError(CodeDefInvalid, rootKey, "/spec", "failed to marshal materialized spec", err)
	}

	return MaterializedGraph{
		Root:       resolved.Root,
		Spec:       json.RawMessage(canonSpec),
		Provenance: outProv,
	}, nil
}

func isUnderAnyPointer(relPtr string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if relPtr == prefix || strings.HasPrefix(relPtr, prefix+"/") {
			return true
		}
	}
	return false
}

func setAtRelativePointer(doc any, relPtr string, val any) error {
	tokens, err := ParsePointer(relPtr)
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		return fmt.Errorf("cannot overwrite root spec directly")
	}

	cur := doc
	for i := 0; i < len(tokens)-1; i++ {
		tok := tokens[i]
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[tok]
			if !ok {
				return fmt.Errorf("missing key %q at pointer %q", tok, relPtr)
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(tok)
			if err != nil || idx < 0 || idx >= len(node) {
				return fmt.Errorf("invalid array index %q at pointer %q", tok, relPtr)
			}
			cur = node[idx]
		default:
			return fmt.Errorf("unexpected non-container %T at pointer %q", cur, relPtr)
		}
	}

	last := tokens[len(tokens)-1]
	switch node := cur.(type) {
	case map[string]any:
		node[last] = val
		return nil
	case []any:
		idx, err := strconv.Atoi(last)
		if err != nil || idx < 0 || idx >= len(node) {
			return fmt.Errorf("invalid array index %q at pointer %q", last, relPtr)
		}
		node[idx] = val
		return nil
	default:
		return fmt.Errorf("cannot set %q on %T at pointer %q", last, cur, relPtr)
	}
}
