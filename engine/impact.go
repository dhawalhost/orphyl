package engine

import (
	"sort"
)

// DependentEdge describes a direct outgoing reference from Dependent at Path pointing to Target.
type DependentEdge struct {
	Dependent Reference `json:"dependent"`
	Target    Reference `json:"target"`
	Path      string    `json:"path"`
}

// ImpactReport summarizes direct and transitive dependents of Target across a snapshot catalog.
type ImpactReport struct {
	Target     Reference       `json:"target"`
	Direct     []DependentEdge `json:"direct"`
	Transitive []Reference     `json:"transitive"`
}

// FindDependents computes the deterministic reverse-dependency impact report for target
// across snapshots using Kind reference rules registered in registry.
func FindDependents(snapshots []Snapshot, registry *KindRegistry, target Reference) (ImpactReport, error) {
	if registry == nil {
		return ImpactReport{}, newError(CodeDefInvalid, target.String(), "", "FindDependents requires a non-nil KindRegistry")
	}
	if err := target.ValidateAny(target.String(), ""); err != nil {
		return ImpactReport{}, err
	}

	sortedSnaps := make([]Snapshot, len(snapshots))
	copy(sortedSnaps, snapshots)
	sort.Slice(sortedSnaps, func(i, j int) bool {
		return sortedSnaps[i].Definition.Ref().String() < sortedSnaps[j].Definition.Ref().String()
	})

	reverse := make(map[string][]DependentEdge)
	for _, snap := range sortedSnaps {
		depRef := snap.Definition.Ref()
		depKey := depRef.String()
		kind, _, err := registry.Get(snap.Definition.Kind, snap.KindVersion)
		if err != nil {
			return ImpactReport{}, err
		}
		extracted, _ := extractReferencesAll(kind, depKey, snap.Definition.Spec)
		for _, ex := range extracted {
			tKey := ex.Reference.String()
			reverse[tKey] = append(reverse[tKey], DependentEdge{
				Dependent: depRef,
				Target:    ex.Reference,
				Path:      ex.Path,
			})
		}
	}

	targetKey := target.String()
	rawDirect := reverse[targetKey]
	direct := make([]DependentEdge, 0, len(rawDirect))
	seenDirect := make(map[string]bool, len(rawDirect))
	for _, edge := range rawDirect {
		dedupKey := edge.Dependent.String() + "\x00" + edge.Path
		if seenDirect[dedupKey] {
			continue
		}
		seenDirect[dedupKey] = true
		direct = append(direct, edge)
	}
	sort.Slice(direct, func(i, j int) bool {
		di, dj := direct[i].Dependent.String(), direct[j].Dependent.String()
		if di != dj {
			return di < dj
		}
		return direct[i].Path < direct[j].Path
	})

	visited := map[string]bool{targetKey: true}
	queue := make([]Reference, 0, len(direct))
	for _, edge := range direct {
		dk := edge.Dependent.String()
		if !visited[dk] {
			visited[dk] = true
			queue = append(queue, edge.Dependent)
		}
	}

	var transitive []Reference
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		transitive = append(transitive, cur)

		for _, parentEdge := range reverse[cur.String()] {
			pk := parentEdge.Dependent.String()
			if !visited[pk] {
				visited[pk] = true
				queue = append(queue, parentEdge.Dependent)
			}
		}
	}
	sort.Slice(transitive, func(i, j int) bool {
		return transitive[i].String() < transitive[j].String()
	})

	return ImpactReport{
		Target:     target,
		Direct:     direct,
		Transitive: transitive,
	}, nil
}
