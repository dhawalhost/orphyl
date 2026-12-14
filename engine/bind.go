package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// VersionResolver resolves a logical (kind, id) pair to an exact stored snapshot
// version (for example, an active Postgres or Mongo revision) at host boundaries.
type VersionResolver func(kind, id string) (version string, err error)

// PinDefinitionReferences returns a canonicalized copy of def whose unpinned
// references (empty or omitted "version") are bound to exact versions via
// resolveVersion. Already-pinned exact versions are preserved untouched, and
// "latest" is always rejected.
func PinDefinitionReferences(registry *KindRegistry, def Definition, resolveVersion VersionResolver) (Definition, error) {
	artifact := def.Ref().String()
	if registry == nil || resolveVersion == nil {
		return Definition{}, newError(CodeDefInvalid, artifact, "", "PinDefinitionReferences requires non-nil registry and VersionResolver")
	}

	kind, _, err := resolveKindVersion(registry, def)
	if err != nil {
		return Definition{}, err
	}

	specTree, err := DecodeJSONObject(def.Spec)
	if err != nil {
		return Definition{}, wrapError(CodeDefInvalid, artifact, "/spec", "definition spec must be a JSON object", err)
	}

	if len(kind.Spec.References) > 0 {
		rules := append([]ReferenceRule(nil), kind.Spec.References...)
		sort.Slice(rules, func(i, j int) bool {
			if rules[i].Path != rules[j].Path {
				return rules[i].Path < rules[j].Path
			}
			return rules[i].sortKey() < rules[j].sortKey()
		})

		for _, rule := range rules {
			tokens, err := ParsePointer(rule.Path)
			if err != nil {
				return Definition{}, wrapError(CodeKindInvalid, kind.Ref().String(), rule.Path, "invalid reference rule path", err)
			}
			matches, err := collectMatches(artifact, specTree, tokens, "/spec", rule.Required)
			if err != nil {
				return Definition{}, err
			}
			if len(matches) == 0 {
				if rule.Required {
					return Definition{}, newError(CodeRefMalformed, artifact, "/spec"+rule.Path, "required reference is missing")
				}
				continue
			}

			for _, match := range matches {
				refMap, ok := match.val.(map[string]any)
				if !ok {
					return Definition{}, newError(CodeRefMalformed, artifact, match.path, "reference must be a JSON object")
				}

				kindVal, okK := refMap["kind"].(string)
				idVal, okI := refMap["id"].(string)
				if !okK || !okI {
					return Definition{}, newError(CodeRefMalformed, artifact, match.path, "reference object must have string fields kind and id")
				}
				if err := validateIdentifier(kindVal, "kind", CodeRefMalformed, artifact, match.path); err != nil {
					return Definition{}, err
				}
				if err := validateIdentifier(idVal, "id", CodeRefMalformed, artifact, match.path); err != nil {
					return Definition{}, err
				}
				if !rule.AllowsKind(kindVal) {
					return Definition{}, newError(CodeRefWrongKind, artifact, match.path, fmt.Sprintf("expected reference target kind %q, got %q", rule.AllowedKindsSummary(), kindVal))
				}

				if registry.IsUnversionedKind(kindVal) {
					if verRaw, hasVer := refMap["version"]; hasVer && verRaw != nil {
						verStr, isStr := verRaw.(string)
						if !isStr {
							return Definition{}, newError(CodeRefMalformed, artifact, match.path, "reference version must be a string")
						}
						if verStr != "" {
							return Definition{}, newError(CodeRefInvalidVersion, artifact, match.path, fmt.Sprintf("target kind %q is unversioned; reference must omit version", kindVal))
						}
					}
					continue
				}

				if verRaw, hasVer := refMap["version"]; hasVer && verRaw != nil {
					verStr, isStr := verRaw.(string)
					if !isStr {
						return Definition{}, newError(CodeRefMalformed, artifact, match.path, "reference version must be a string")
					}
					if verStr == "latest" {
						return Definition{}, newError(CodeRefInvalidVersion, artifact, match.path, "reference version \"latest\" is not allowed; exact version required")
					}
					if strings.TrimSpace(verStr) != "" {
						continue
					}
				}

				resolvedVer, err := resolveVersion(kindVal, idVal)
				if err != nil {
					var engErr *Error
					if errors.As(err, &engErr) {
						return Definition{}, err
					}
					return Definition{}, wrapError(CodeRefNotFound, artifact, match.path, fmt.Sprintf("failed to resolve version for %s/%s", kindVal, idVal), err)
				}
				if err := validateIdentifier(resolvedVer, "version", CodeRefInvalidVersion, artifact, match.path); err != nil {
					return Definition{}, err
				}
				if resolvedVer == "latest" {
					return Definition{}, newError(CodeRefInvalidVersion, artifact, match.path, "resolved target version \"latest\" is not allowed; exact version required")
				}
				refMap["version"] = resolvedVer
			}
		}
	}

	canonSpec, err := CanonicalMarshal(specTree)
	if err != nil {
		return Definition{}, wrapError(CodeDefInvalid, artifact, "/spec", "failed to canonicalize pinned definition spec", err)
	}
	cp := def
	cp.Spec = json.RawMessage(canonSpec)
	return cp, nil
}

// BindOverlayTarget returns a cloned copy of ov whose Spec.Target.Version is bound
// to exact targetVersion and validates the resulting Overlay envelope.
func BindOverlayTarget(ov Overlay, targetVersion string) (Overlay, error) {
	artifact := fmt.Sprintf("Overlay/%s@%s", ov.Metadata.ID, ov.Metadata.Version)
	if err := validateIdentifier(targetVersion, "target version", CodeRefInvalidVersion, artifact, "/spec/target"); err != nil {
		return Overlay{}, err
	}
	if targetVersion == "latest" {
		return Overlay{}, newError(CodeRefInvalidVersion, artifact, "/spec/target", "target version \"latest\" is not allowed; exact version required")
	}

	cp := cloneOverlay(ov)
	cp.Spec.Target.Version = targetVersion
	if err := ValidateOverlayEnvelope(cp); err != nil {
		return Overlay{}, err
	}
	return cp, nil
}

// BindOverlayTargets binds any overlay in overlays whose Spec.Target.Version is empty
// via resolveVersion, preserving already-pinned exact target versions untouched.
func BindOverlayTargets(overlays []Overlay, resolveVersion VersionResolver) ([]Overlay, error) {
	if len(overlays) == 0 {
		return nil, nil
	}
	out := make([]Overlay, 0, len(overlays))
	for _, ov := range overlays {
		artifact := fmt.Sprintf("Overlay/%s@%s", ov.Metadata.ID, ov.Metadata.Version)
		if ov.Spec.Target.Version == "latest" {
			return nil, newError(CodeRefInvalidVersion, artifact, "/spec/target", "target version \"latest\" is not allowed; exact version required")
		}
		if strings.TrimSpace(ov.Spec.Target.Version) != "" {
			cp := cloneOverlay(ov)
			if err := ValidateOverlayEnvelope(cp); err != nil {
				return nil, err
			}
			out = append(out, cp)
			continue
		}

		if err := validateIdentifier(ov.Spec.Target.Kind, "target kind", CodeRefMalformed, artifact, "/spec/target"); err != nil {
			return nil, err
		}
		if err := validateIdentifier(ov.Spec.Target.ID, "target id", CodeRefMalformed, artifact, "/spec/target"); err != nil {
			return nil, err
		}
		if resolveVersion == nil {
			return nil, newError(CodeOverlayInvalid, artifact, "/spec/target", "BindOverlayTargets requires non-nil VersionResolver for unpinned overlay targets")
		}
		ver, err := resolveVersion(ov.Spec.Target.Kind, ov.Spec.Target.ID)
		if err != nil {
			var engErr *Error
			if errors.As(err, &engErr) {
				return nil, err
			}
			return nil, wrapError(CodeRefNotFound, artifact, "/spec/target", fmt.Sprintf("failed to resolve overlay target version for %s/%s", ov.Spec.Target.Kind, ov.Spec.Target.ID), err)
		}
		bound, err := BindOverlayTarget(ov, ver)
		if err != nil {
			return nil, err
		}
		out = append(out, bound)
	}
	return out, nil
}

func cloneOverlay(ov Overlay) Overlay {
	cp := ov
	cp.Metadata = cloneMetadata(ov.Metadata)
	cp.Spec.Scope = ov.Spec.Scope.Clone()
	cp.Spec.Changes = CloneBytes(ov.Spec.Changes)
	return cp
}
