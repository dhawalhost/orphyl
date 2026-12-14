package engine

import (
	"fmt"
	"sort"
)

// ExtractedReference pairs a parsed Reference with its JSON pointer location inside spec.
type ExtractedReference struct {
	Path      string
	Rule      ReferenceRule
	Reference Reference
}

// ExtractReferences extracts typed references from a Definition's spec using its Kind's reference rules
// in deterministic rule/element order.
func ExtractReferences(kind Kind, artifact string, specJSON []byte) ([]ExtractedReference, error) {
	extracted, errs := extractReferencesAll(kind, artifact, specJSON)
	if len(errs) > 0 {
		return nil, errs[0]
	}
	return extracted, nil
}

func extractReferencesAll(kind Kind, artifact string, specJSON []byte) ([]ExtractedReference, []*Error) {
	if len(kind.Spec.References) == 0 {
		return nil, nil
	}

	doc, err := DecodeJSON(specJSON)
	if err != nil {
		return nil, []*Error{wrapError(CodeDefInvalid, artifact, "/spec", "failed to decode definition spec", err)}
	}

	rules := append([]ReferenceRule(nil), kind.Spec.References...)
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].Path != rules[j].Path {
			return rules[i].Path < rules[j].Path
		}
		return rules[i].sortKey() < rules[j].sortKey()
	})

	var extracted []ExtractedReference
	var errs []*Error
	for _, rule := range rules {
		tokens, err := ParsePointer(rule.Path)
		if err != nil {
			errs = append(errs, wrapError(CodeKindInvalid, kind.Ref().String(), rule.Path, "invalid reference rule path", err))
			continue
		}
		matches, err := collectMatches(artifact, doc, tokens, "/spec", rule.Required)
		if err != nil {
			errs = append(errs, asEngineErrors(err, CodeRefMalformed, artifact, "/spec"+rule.Path)...)
			continue
		}
		if len(matches) == 0 {
			if rule.Required {
				errs = append(errs, newError(CodeRefMalformed, artifact, "/spec"+rule.Path, "required reference is missing"))
			}
			continue
		}
		for _, m := range matches {
			ref, err := parseRefObject(artifact, m.path, m.val)
			if err != nil {
				errs = append(errs, asEngineErrors(err, CodeRefMalformed, artifact, m.path)...)
				continue
			}
			if !rule.AllowsKind(ref.Kind) {
				errs = append(errs, newError(
					CodeRefWrongKind,
					artifact,
					m.path,
					fmt.Sprintf("expected reference target kind %q, got %q", rule.AllowedKindsSummary(), ref.Kind),
				))
				continue
			}
			extracted = append(extracted, ExtractedReference{
				Path:      m.path,
				Rule:      rule,
				Reference: ref,
			})
		}
	}

	return extracted, errs
}

type pathValue struct {
	path string
	val  any
}

func collectMatches(artifact string, cur any, tokens []string, curPath string, required bool) ([]pathValue, error) {
	if len(tokens) == 0 {
		return []pathValue{{path: curPath, val: cur}}, nil
	}
	tok := tokens[0]
	rest := tokens[1:]

	if tok == "*" {
		arr, ok := cur.([]any)
		if !ok {
			return nil, nil
		}
		var out []pathValue
		for i, item := range arr {
			childPath := JoinPointer(curPath, fmt.Sprintf("%d", i))
			sub, err := collectMatches(artifact, item, rest, childPath, required)
			if err != nil {
				return nil, err
			}
			if required && len(sub) == 0 {
				return nil, newError(CodeRefMalformed, artifact, JoinPointer(childPath, rest...), "required reference is missing")
			}
			out = append(out, sub...)
		}
		return out, nil
	}

	m, ok := cur.(map[string]any)
	if !ok {
		return nil, nil
	}
	next, exists := m[tok]
	if !exists {
		return nil, nil
	}
	return collectMatches(artifact, next, rest, JoinPointer(curPath, tok), required)
}

func parseRefObject(artifact, path string, val any) (Reference, error) {
	m, ok := val.(map[string]any)
	if !ok {
		return Reference{}, newError(CodeRefMalformed, artifact, path, "reference must be a JSON object")
	}

	kindVal, okK := m["kind"].(string)
	idVal, okI := m["id"].(string)
	if !okK || !okI {
		return Reference{}, newError(CodeRefMalformed, artifact, path, "reference object must have string fields kind and id")
	}

	var verVal string
	if rawVer, hasVer := m["version"]; hasVer && rawVer != nil {
		v, okV := rawVer.(string)
		if !okV {
			return Reference{}, newError(CodeRefMalformed, artifact, path, "reference object field version must be a string")
		}
		verVal = v
	}

	ref := Reference{
		Kind:    kindVal,
		ID:      idVal,
		Version: verVal,
	}
	if err := ref.ValidateAny(artifact, path); err != nil {
		return Reference{}, err
	}
	return ref, nil
}

// ValidateReferences extracts and verifies all typed references from snap against store.
// Returns deduplicated target References in deterministic order.
func ValidateReferences(store SnapshotReader, registry *KindRegistry, snap Snapshot) ([]Reference, error) {
	if isNilSnapshotReader(store) || registry == nil {
		return nil, newError(CodeDefInvalid, snap.Definition.Ref().String(), "", "reference validation requires non-nil store and registry")
	}
	kind, _, err := registry.Get(snap.Definition.Kind, snap.KindVersion)
	if err != nil {
		return nil, err
	}
	return validateReferencesForSpec(store, registry, kind, snap.Definition.Ref().String(), snap.Definition.Spec)
}

func validateReferencesForSpec(store SnapshotReader, registry *KindRegistry, kind Kind, artifact string, spec []byte) ([]Reference, error) {
	refs, errs := validateReferencesForSpecAll(store, registry, kind, artifact, spec)
	if len(errs) > 0 {
		return nil, errs[0]
	}
	return refs, nil
}

func validateReferencesForSpecAll(store SnapshotReader, registry *KindRegistry, kind Kind, artifact string, spec []byte) ([]Reference, []*Error) {
	extracted, errs := extractReferencesAll(kind, artifact, spec)

	seen := make(map[string]bool)
	var refs []Reference
	for _, ex := range extracted {
		target := ex.Reference
		targetUnversioned := registry != nil && registry.IsUnversionedKind(target.Kind)
		if targetUnversioned && target.Version != "" {
			errs = append(errs, newError(
				CodeRefInvalidVersion,
				artifact,
				ex.Path,
				fmt.Sprintf("target kind %q is unversioned; reference must omit version", target.Kind),
			))
			continue
		}
		if !targetUnversioned && target.Version == "" {
			errs = append(errs, newError(
				CodeRefMalformed,
				artifact,
				ex.Path,
				fmt.Sprintf("target kind %q requires an exact version in reference", target.Kind),
			))
			continue
		}
		if _, err := store.Get(target); err != nil {
			if !target.IsUnversioned() && store.HasLogicalID(target.Kind, target.ID) {
				errs = append(errs, newError(
					CodeRefWrongVersion,
					artifact,
					ex.Path,
					fmt.Sprintf("target %s/%s exists, but requested exact version %q was not found", target.Kind, target.ID, target.Version),
				))
				continue
			}
			errs = append(errs, newError(
				CodeRefNotFound,
				artifact,
				ex.Path,
				fmt.Sprintf("referenced target %s does not exist", target.String()),
			))
			continue
		}
		key := target.String()
		if !seen[key] {
			seen[key] = true
			refs = append(refs, target)
		}
	}
	return refs, errs
}
