package engine

import (
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"
)

// ValidateOverlayEnvelope checks structural metadata, target, scope, and changes object of an Overlay.
func ValidateOverlayEnvelope(ov Overlay) error {
	artifact := fmt.Sprintf("Overlay/%s@%s", ov.Metadata.ID, ov.Metadata.Version)
	if ov.APIVersion != APIVersionV1 {
		return newError(CodeOverlayInvalid, artifact, "/apiVersion", fmt.Sprintf("unsupported apiVersion %q; expected %q", ov.APIVersion, APIVersionV1))
	}
	if ov.Kind != OverlayType {
		return newError(CodeOverlayInvalid, artifact, "/kind", fmt.Sprintf("expected kind %q, got %q", OverlayType, ov.Kind))
	}
	if err := validateIdentifier(ov.Metadata.ID, "overlay metadata.id", CodeOverlayInvalid, artifact, "/metadata/id"); err != nil {
		return err
	}
	if err := validateIdentifier(ov.Metadata.Version, "overlay metadata.version", CodeOverlayInvalid, artifact, "/metadata/version"); err != nil {
		return err
	}
	if ov.Metadata.Version == "latest" {
		return newError(CodeOverlayInvalid, artifact, "/metadata/version", "overlay version \"latest\" is not allowed")
	}
	if err := ov.Spec.Target.Validate(artifact, "/spec/target"); err != nil {
		return err
	}
	if ov.Spec.Scope.Tenant != "" && strings.TrimSpace(ov.Spec.Scope.Tenant) != ov.Spec.Scope.Tenant {
		return newError(CodeOverlayInvalid, artifact, "/spec/scope/tenant", "overlay scope tenant must not be whitespace-only or have leading/trailing whitespace")
	}
	if ov.Spec.Scope.Environment != "" && strings.TrimSpace(ov.Spec.Scope.Environment) != ov.Spec.Scope.Environment {
		return newError(CodeOverlayInvalid, artifact, "/spec/scope/environment", "overlay scope environment must not be whitespace-only or have leading/trailing whitespace")
	}
	if strings.TrimSpace(ov.Spec.Scope.Tenant) == "" && strings.TrimSpace(ov.Spec.Scope.Environment) == "" {
		return newError(CodeOverlayInvalid, artifact, "/spec/scope", "overlay scope must specify tenant or environment")
	}
	changesMap, err := DecodeJSONObject(ov.Spec.Changes)
	if err != nil {
		return wrapError(CodeOverlayInvalid, artifact, "/spec/changes", "overlay spec.changes must be a JSON object", err)
	}
	if len(changesMap) == 0 {
		return newError(CodeOverlayEmptyChanges, artifact, "/spec/changes", "overlay spec.changes cannot be empty")
	}
	return nil
}

// ApplyOverlay purely and atomically applies a single validated Overlay to a base Snapshot.
// It never mutates base and validates the final effective spec against compiled.
func ApplyOverlay(kind Kind, compiled *CompiledSchema, base Snapshot, scope Scope, ov Overlay) (json.RawMessage, map[string]bool, error) {
	if compiled == nil {
		return nil, nil, newError(CodeSchemaInvalid, base.Definition.Ref().String(), "/spec/schema", "compiled schema is required")
	}
	if err := ValidateOverlayEnvelope(ov); err != nil {
		return nil, nil, err
	}

	ovArtifact := fmt.Sprintf("Overlay/%s@%s", ov.Metadata.ID, ov.Metadata.Version)
	baseRef := base.Definition.Ref()
	if ov.Spec.Target != baseRef {
		return nil, nil, newError(
			CodeOverlayTargetMismatch,
			ovArtifact,
			"/spec/target",
			fmt.Sprintf("overlay targets %s, cannot apply to %s", ov.Spec.Target.String(), baseRef.String()),
		)
	}

	if ov.Spec.Scope.Tenant != "" && ov.Spec.Scope.Tenant != scope.Tenant {
		return nil, nil, newError(
			CodeOverlayScopeMismatch,
			ovArtifact,
			"/spec/scope/tenant",
			fmt.Sprintf("overlay requires tenant %q, got %q", ov.Spec.Scope.Tenant, scope.Tenant),
		)
	}
	if ov.Spec.Scope.Environment != "" && ov.Spec.Scope.Environment != scope.Environment {
		return nil, nil, newError(
			CodeOverlayScopeMismatch,
			ovArtifact,
			"/spec/scope/environment",
			fmt.Sprintf("overlay requires environment %q, got %q", ov.Spec.Scope.Environment, scope.Environment),
		)
	}

	rulesByPath := make(map[string]OverrideRule, len(kind.Spec.Overrides))
	prefixes := make(map[string]bool)
	for _, rule := range kind.Spec.Overrides {
		rulesByPath[rule.Path] = rule
		tokens, err := ParsePointer(rule.Path)
		if err != nil {
			return nil, nil, wrapError(CodeKindInvalid, kind.Ref().String(), rule.Path, "invalid override rule path", err)
		}
		for i := 1; i < len(tokens); i++ {
			prefixes[FormatPointer(tokens[:i]...)] = true
		}
	}

	baseTree, err := DecodeJSONObject(base.Definition.Spec)
	if err != nil {
		return nil, nil, wrapError(CodeDefInvalid, baseRef.String(), "/spec", "failed to decode base spec", err)
	}
	changesTree, err := DecodeJSONObject(ov.Spec.Changes)
	if err != nil {
		return nil, nil, wrapError(CodeOverlayInvalid, ovArtifact, "/spec/changes", "failed to decode overlay changes", err)
	}

	appliedPaths := make(map[string]bool)
	if err := applyChangesNode(ovArtifact, baseTree, changesTree, "", rulesByPath, prefixes, appliedPaths); err != nil {
		return nil, nil, err
	}

	effectiveSpec, err := CanonicalMarshal(baseTree)
	if err != nil {
		return nil, nil, wrapError(CodeOverlayInvalid, ovArtifact, "/spec/changes", "failed to marshal effective spec", err)
	}

	if err := compiled.Validate(baseRef.String(), effectiveSpec); err != nil {
		return nil, nil, err
	}
	if err := ValidateLocalConstraints(kind, baseRef.String(), effectiveSpec); err != nil {
		return nil, nil, err
	}

	return json.RawMessage(effectiveSpec), appliedPaths, nil
}

func applyChangesNode(
	ovArtifact string,
	baseMap map[string]any,
	changesMap map[string]any,
	curPath string,
	rulesByPath map[string]OverrideRule,
	prefixes map[string]bool,
	appliedPaths map[string]bool,
) error {
	keys := sortedKeys(changesMap)
	for _, key := range keys {
		val := changesMap[key]
		childPath := JoinPointer(curPath, key)
		specPath := "/spec" + childPath

		if val == nil {
			return newError(CodeOverlayDeletionNotAllowed, ovArtifact, specPath, "deletion (null) is not supported in v0 overlays")
		}
		if _, isArr := val.([]any); isArr {
			return newError(CodeOverlayArrayNotAllowed, ovArtifact, specPath, "arrays are not allowed as overlay targets")
		}

		if rule, ok := rulesByPath[childPath]; ok {
			if err := applyRule(ovArtifact, baseMap, key, val, childPath, specPath, rule, appliedPaths); err != nil {
				return err
			}
			continue
		}

		if prefixes[childPath] {
			subChanges, isMap := val.(map[string]any)
			if !isMap {
				return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, fmt.Sprintf("expected object at prefix path %s", childPath))
			}
			if len(subChanges) == 0 {
				return newError(CodeOverlayEmptyChanges, ovArtifact, specPath, "overlay object change cannot be empty")
			}
			subBaseRaw, exists := baseMap[key]
			if !exists {
				return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, fmt.Sprintf("base object missing at prefix path %s", childPath))
			}
			subBase, isBaseMap := subBaseRaw.(map[string]any)
			if !isBaseMap {
				return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("base value at %s is not an object", childPath))
			}
			if err := applyChangesNode(ovArtifact, subBase, subChanges, childPath, rulesByPath, prefixes, appliedPaths); err != nil {
				return err
			}
			continue
		}

		return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, fmt.Sprintf("override at path %q is not permitted by Kind policy", childPath))
	}
	return nil
}

func applyRule(
	ovArtifact string,
	baseParent map[string]any,
	key string,
	val any,
	childPath string,
	specPath string,
	rule OverrideRule,
	appliedPaths map[string]bool,
) error {
	switch rule.Operation {
	case OpReplaceScalar:
		if _, isMap := val.(map[string]any); isMap {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, "replace-scalar requires a scalar value, got object")
		}
		oldVal, exists := baseParent[key]
		if !exists {
			return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, "replace-scalar cannot add a missing base field")
		}
		if !isScalar(oldVal) {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, "replace-scalar target in base is not a scalar")
		}
		if rule.Min != nil || rule.Max != nil {
			num, isNum := val.(json.Number)
			if !isNum {
				return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, "numeric value required for min/max constrained override")
			}
			valRat, ok := new(big.Rat).SetString(string(num))
			if !ok {
				return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("invalid numeric value %q", num))
			}
			if rule.Min != nil {
				minRat := new(big.Rat).SetFloat64(*rule.Min)
				if minRat == nil {
					return newError(CodeKindInvalid, ovArtifact, specPath, "invalid non-finite min bound")
				}
				if valRat.Cmp(minRat) < 0 {
					return newError(CodeOverlayConstraintViolation, ovArtifact, specPath, fmt.Sprintf("value %s is below minimum %v", num, *rule.Min))
				}
			}
			if rule.Max != nil {
				maxRat := new(big.Rat).SetFloat64(*rule.Max)
				if maxRat == nil {
					return newError(CodeKindInvalid, ovArtifact, specPath, "invalid non-finite max bound")
				}
				if valRat.Cmp(maxRat) > 0 {
					return newError(CodeOverlayConstraintViolation, ovArtifact, specPath, fmt.Sprintf("value %s exceeds maximum %v", num, *rule.Max))
				}
			}
		}
		baseParent[key] = val
		if !DeepEqualJSON(oldVal, val) {
			appliedPaths[specPath] = true
		}
		return nil

	case OpMapEntryAddOrReplace, OpMapEntryReplace:
		changesMap, isMap := val.(map[string]any)
		if !isMap {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("%s requires a JSON object", rule.Operation))
		}
		if len(changesMap) == 0 {
			return newError(CodeOverlayEmptyChanges, ovArtifact, specPath, "map overlay changes cannot be empty")
		}
		baseRaw, exists := baseParent[key]
		if !exists {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("base map missing at %s", childPath))
		}
		baseMap, isBaseMap := baseRaw.(map[string]any)
		if !isBaseMap {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("base value at %s is not a map object", childPath))
		}

		entryKeys := sortedKeys(changesMap)
		for _, ek := range entryKeys {
			ev := changesMap[ek]
			entryPtr := JoinPointer(specPath, ek)
			if ev == nil {
				return newError(CodeOverlayDeletionNotAllowed, ovArtifact, entryPtr, "deletion (null) is not supported in v0 overlays")
			}
			if _, isArr := ev.([]any); isArr {
				return newError(CodeOverlayArrayNotAllowed, ovArtifact, entryPtr, "arrays are not allowed as map entry overlay values")
			}
			if _, isObj := ev.(map[string]any); isObj {
				return newError(CodeOverlayTypeMismatch, ovArtifact, entryPtr, "nested object merge is not allowed inside map entry overrides")
			}

			oldVal, entryExists := baseMap[ek]
			if !entryExists {
				if rule.Operation == OpMapEntryReplace || !rule.AdditionalProperties {
					return newError(CodeOverlayAddNotAllowed, ovArtifact, entryPtr, fmt.Sprintf("adding new key %q is not permitted by override rule", ek))
				}
			}
			baseMap[ek] = ev
			if !entryExists || !DeepEqualJSON(oldVal, ev) {
				appliedPaths[entryPtr] = true
			}
		}
		return nil

	default:
		return newError(CodeOverlayUnsupportedOp, ovArtifact, specPath, fmt.Sprintf("unsupported override operation %q", rule.Operation))
	}
}

func isScalar(v any) bool {
	if v == nil {
		return false
	}
	switch v.(type) {
	case map[string]any, []any:
		return false
	default:
		return true
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
