package engine

import (
	"sort"
)

// Structural and provenance diff operation values.
const (
	DiffOpAdded    = "added"
	DiffOpRemoved  = "removed"
	DiffOpModified = "modified"
)

// FieldDiff represents a deterministic leaf-level change inside a Definition spec,
// aligned with RFC 6901 JSON Pointer provenance granularity.
type FieldDiff struct {
	Path         string      `json:"path"`
	Op           string      `json:"op"`
	Before       *any        `json:"before,omitempty"`
	After        *any        `json:"after,omitempty"`
	BeforeSource *Provenance `json:"beforeSource,omitempty"`
	AfterSource  *Provenance `json:"afterSource,omitempty"`
}

// NodeDiff represents a node-level change between two ResolvedGraphs.
type NodeDiff struct {
	Key           string      `json:"key"`
	Op            string      `json:"op"`
	BeforeKindVer string      `json:"beforeKindVersion,omitempty"`
	AfterKindVer  string      `json:"afterKindVersion,omitempty"`
	FieldChanges  []FieldDiff `json:"fieldChanges,omitempty"`
}

// GraphDiff is the deterministic structural and provenance comparison between two ResolvedGraphs.
type GraphDiff struct {
	BeforeRoot Reference  `json:"beforeRoot"`
	AfterRoot  Reference  `json:"afterRoot"`
	Changed    bool       `json:"changed"`
	Nodes      []NodeDiff `json:"nodes"`
}

// DiffDefinitions compares two raw Definitions at leaf JSON pointer granularity.
func DiffDefinitions(before, after Definition) ([]FieldDiff, error) {
	return DiffResolvedDefinitions(
		ResolvedDefinition{Definition: before},
		ResolvedDefinition{Definition: after},
	)
}

// DiffResolvedDefinitions compares two ResolvedDefinitions deterministically,
// preserving numeric exactness and attaching Provenance attribution when available.
func DiffResolvedDefinitions(before, after ResolvedDefinition) ([]FieldDiff, error) {
	beforeDoc, err := DecodeJSON(before.Definition.Spec)
	if err != nil {
		return nil, wrapError(CodeDefInvalid, before.Definition.Ref().String(), "/spec", "failed to decode before spec for diff", err)
	}
	afterDoc, err := DecodeJSON(after.Definition.Spec)
	if err != nil {
		return nil, wrapError(CodeDefInvalid, after.Definition.Ref().String(), "/spec", "failed to decode after spec for diff", err)
	}

	changes := make([]FieldDiff, 0)
	diffNodes("/spec", beforeDoc, afterDoc, true, true, before.Provenance, after.Provenance, &changes)
	return changes, nil
}

// DiffGraphs computes a deterministic structural and provenance diff between before and after.
func DiffGraphs(before, after ResolvedGraph) (GraphDiff, error) {
	keySet := make(map[string]bool, len(before.Definitions)+len(after.Definitions))
	for k := range before.Definitions {
		keySet[k] = true
	}
	for k := range after.Definitions {
		keySet[k] = true
	}

	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	nodes := make([]NodeDiff, 0)
	for _, key := range keys {
		bNode, hasB := before.Definitions[key]
		aNode, hasA := after.Definitions[key]

		switch {
		case !hasB && hasA:
			afterDoc, err := DecodeJSON(aNode.Definition.Spec)
			if err != nil {
				return GraphDiff{}, wrapError(CodeDefInvalid, key, "/spec", "failed to decode added node spec for diff", err)
			}
			changes := make([]FieldDiff, 0)
			diffNodes("/spec", nil, afterDoc, false, true, nil, aNode.Provenance, &changes)
			nodes = append(nodes, NodeDiff{
				Key:          key,
				Op:           DiffOpAdded,
				AfterKindVer: aNode.KindVersion,
				FieldChanges: changes,
			})

		case hasB && !hasA:
			beforeDoc, err := DecodeJSON(bNode.Definition.Spec)
			if err != nil {
				return GraphDiff{}, wrapError(CodeDefInvalid, key, "/spec", "failed to decode removed node spec for diff", err)
			}
			changes := make([]FieldDiff, 0)
			diffNodes("/spec", beforeDoc, nil, true, false, bNode.Provenance, nil, &changes)
			nodes = append(nodes, NodeDiff{
				Key:           key,
				Op:            DiffOpRemoved,
				BeforeKindVer: bNode.KindVersion,
				FieldChanges:  changes,
			})

		case hasB && hasA:
			changes, err := DiffResolvedDefinitions(bNode, aNode)
			if err != nil {
				return GraphDiff{}, err
			}
			if len(changes) > 0 || bNode.KindVersion != aNode.KindVersion {
				nodes = append(nodes, NodeDiff{
					Key:           key,
					Op:            DiffOpModified,
					BeforeKindVer: bNode.KindVersion,
					AfterKindVer:  aNode.KindVersion,
					FieldChanges:  changes,
				})
			}
		}
	}

	return GraphDiff{
		BeforeRoot: before.Root,
		AfterRoot:  after.Root,
		Changed:    len(nodes) > 0,
		Nodes:      nodes,
	}, nil
}

func diffNodes(
	prefix string,
	beforeVal any,
	afterVal any,
	hasBefore bool,
	hasAfter bool,
	beforeProv map[string]Provenance,
	afterProv map[string]Provenance,
	out *[]FieldDiff,
) {
	switch {
	case !hasBefore && hasAfter:
		if am, isMap := afterVal.(map[string]any); isMap && len(am) > 0 {
			for _, k := range sortedKeys(am) {
				diffNodes(JoinPointer(prefix, k), nil, am[k], false, true, beforeProv, afterProv, out)
			}
			return
		}
		*out = append(*out, FieldDiff{
			Path:        prefix,
			Op:          DiffOpAdded,
			After:       valPtr(afterVal),
			AfterSource: provPtr(afterProv, prefix),
		})
		return

	case hasBefore && !hasAfter:
		if bm, isMap := beforeVal.(map[string]any); isMap && len(bm) > 0 {
			for _, k := range sortedKeys(bm) {
				diffNodes(JoinPointer(prefix, k), bm[k], nil, true, false, beforeProv, afterProv, out)
			}
			return
		}
		*out = append(*out, FieldDiff{
			Path:         prefix,
			Op:           DiffOpRemoved,
			Before:       valPtr(beforeVal),
			BeforeSource: provPtr(beforeProv, prefix),
		})
		return
	}

	// Both sides present
	bm, bIsMap := beforeVal.(map[string]any)
	am, aIsMap := afterVal.(map[string]any)
	if bIsMap && len(bm) > 0 && aIsMap && len(am) > 0 {
		keySet := make(map[string]bool, len(bm)+len(am))
		for k := range bm {
			keySet[k] = true
		}
		for k := range am {
			keySet[k] = true
		}
		keys := make([]string, 0, len(keySet))
		for k := range keySet {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			bv, okB := bm[k]
			av, okA := am[k]
			diffNodes(JoinPointer(prefix, k), bv, av, okB, okA, beforeProv, afterProv, out)
		}
		return
	}

	if DeepEqualJSON(beforeVal, afterVal) {
		return
	}

	// If one side is a non-empty map and the other is a leaf/empty-map, emit leaf changes
	// for the non-empty map or record modification at prefix.
	// Recording at prefix handles structural scalar<->object transitions cleanly.
	*out = append(*out, FieldDiff{
		Path:         prefix,
		Op:           DiffOpModified,
		Before:       valPtr(beforeVal),
		After:        valPtr(afterVal),
		BeforeSource: provPtr(beforeProv, prefix),
		AfterSource:  provPtr(afterProv, prefix),
	})
}

func valPtr(v any) *any {
	return &v
}

func provPtr(m map[string]Provenance, path string) *Provenance {
	if len(m) == 0 {
		return nil
	}
	p, ok := m[path]
	if !ok {
		return nil
	}
	cp := p
	cp.Scope = p.Scope.Clone()
	return &cp
}
