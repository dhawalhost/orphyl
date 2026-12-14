package engine

import (
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

type arrayOverlayState struct {
	keyField    string
	parent      map[string]any
	key         string
	origArr     []any
	origByKey   map[string]any
	elemOrigin  map[string]Overlay
	lastOverlay Overlay
	touched     bool
}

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
	if err := validateMetadataMaps(CodeOverlayInvalid, artifact, ov.Metadata); err != nil {
		return err
	}
	if ov.Metadata.Version == "latest" {
		return newError(CodeOverlayInvalid, artifact, "/metadata/version", "overlay version \"latest\" is not allowed")
	}
	if err := ov.Spec.Target.ValidateAny(artifact, "/spec/target"); err != nil {
		return err
	}
	if len(ov.Spec.Scope) == 0 {
		return newError(CodeOverlayInvalid, artifact, "/spec/scope", "overlay scope must specify at least one dimension key/value")
	}
	scopeKeys := make([]string, 0, len(ov.Spec.Scope))
	for k := range ov.Spec.Scope {
		scopeKeys = append(scopeKeys, k)
	}
	sort.Strings(scopeKeys)
	for _, k := range scopeKeys {
		scopePtr := JoinPointer("/spec/scope", k)
		if err := validateIdentifier(k, "overlay scope key", CodeOverlayInvalid, artifact, scopePtr); err != nil {
			return err
		}
		val := ov.Spec.Scope[k]
		if strings.TrimSpace(val) == "" || strings.TrimSpace(val) != val {
			return newError(CodeOverlayInvalid, artifact, scopePtr, fmt.Sprintf("overlay scope value for %q must be non-empty without leading/trailing whitespace", k))
		}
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
	effectiveSpec, pathOrigins, err := ApplyOverlays(kind, compiled, base, scope, []Overlay{ov})
	if err != nil {
		return nil, nil, err
	}
	appliedPaths := make(map[string]bool, len(pathOrigins))
	for p := range pathOrigins {
		appliedPaths[p] = true
	}
	return effectiveSpec, appliedPaths, nil
}

// ApplyOverlays purely and atomically applies an ordered stack of validated Overlays
// (slice order = precedence, later wins) to a base Snapshot.
// It validates each overlay's scope, allowed paths, ops, and bounds per layer, and runs
// full JSON Schema and local constraint validation on the final composed spec.
func ApplyOverlays(kind Kind, compiled *CompiledSchema, base Snapshot, scope Scope, overlays []Overlay) (json.RawMessage, map[string]Overlay, error) {
	if compiled == nil {
		return nil, nil, newError(CodeSchemaInvalid, base.Definition.Ref().String(), "/spec/schema", "compiled schema is required")
	}

	baseRef := base.Definition.Ref()
	if len(overlays) == 0 {
		canon, err := CanonicalizeRaw(base.Definition.Spec)
		if err != nil {
			return nil, nil, wrapError(CodeDefInvalid, baseRef.String(), "/spec", "failed to decode base spec", err)
		}
		return canon, nil, nil
	}

	origTree, err := DecodeJSONObject(base.Definition.Spec)
	if err != nil {
		return nil, nil, wrapError(CodeDefInvalid, baseRef.String(), "/spec", "failed to decode base spec", err)
	}
	curTree, err := DecodeJSONObject(base.Definition.Spec)
	if err != nil {
		return nil, nil, wrapError(CodeDefInvalid, baseRef.String(), "/spec", "failed to decode base spec", err)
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

	seenOverlays := make(map[string]bool, len(overlays))
	pathOrigins := make(map[string]Overlay)
	arrayStates := make(map[string]*arrayOverlayState)

	for _, ov := range overlays {
		if err := ValidateOverlayEnvelope(ov); err != nil {
			return nil, nil, err
		}

		ovArtifact := fmt.Sprintf("Overlay/%s@%s", ov.Metadata.ID, ov.Metadata.Version)
		if seenOverlays[ovArtifact] {
			return nil, nil, newError(
				CodeOverlayDuplicate,
				ovArtifact,
				"/metadata",
				fmt.Sprintf("duplicate overlay %s targeting %s", ovArtifact, baseRef.String()),
			)
		}
		seenOverlays[ovArtifact] = true

		if ov.Spec.Target != baseRef {
			return nil, nil, newError(
				CodeOverlayTargetMismatch,
				ovArtifact,
				"/spec/target",
				fmt.Sprintf("overlay targets %s, cannot apply to %s", ov.Spec.Target.String(), baseRef.String()),
			)
		}

		scopeKeys := make([]string, 0, len(ov.Spec.Scope))
		for k := range ov.Spec.Scope {
			scopeKeys = append(scopeKeys, k)
		}
		sort.Strings(scopeKeys)
		for _, k := range scopeKeys {
			expected := ov.Spec.Scope[k]
			if scope[k] != expected {
				return nil, nil, newError(
					CodeOverlayScopeMismatch,
					ovArtifact,
					JoinPointer("/spec/scope", k),
					fmt.Sprintf("overlay requires scope %s=%q, got %q", k, expected, scope[k]),
				)
			}
		}

		changesTree, err := DecodeJSONObject(ov.Spec.Changes)
		if err != nil {
			return nil, nil, wrapError(CodeOverlayInvalid, ovArtifact, "/spec/changes", "failed to decode overlay changes", err)
		}

		if err := applyChangesNode(ov, ovArtifact, curTree, origTree, changesTree, "", rulesByPath, prefixes, pathOrigins, arrayStates); err != nil {
			return nil, nil, err
		}
	}

	// Finalize keyed-array origins cleanly after all layers have been composed.
	arrPaths := make([]string, 0, len(arrayStates))
	for p := range arrayStates {
		arrPaths = append(arrPaths, p)
	}
	sort.Strings(arrPaths)
	for _, specPath := range arrPaths {
		state := arrayStates[specPath]
		finalArr, _ := state.parent[state.key].([]any)
		if !state.touched || DeepEqualJSON(state.origArr, finalArr) {
			continue
		}
		pathOrigins[specPath] = state.lastOverlay
		for i, elem := range finalArr {
			elemMap, ok := elem.(map[string]any)
			if !ok {
				continue
			}
			normKey := normalizedValueKey(elemMap[state.keyField])
			origOv, modified := state.elemOrigin[normKey]
			if !modified {
				continue
			}
			origElem, existed := state.origByKey[normKey]
			if !existed || !DeepEqualJSON(origElem, elem) {
				pathOrigins[JoinPointer(specPath, strconv.Itoa(i))] = origOv
			}
		}
	}

	effectiveSpec, err := CanonicalMarshal(curTree)
	if err != nil {
		return nil, nil, wrapError(CodeOverlayInvalid, baseRef.String(), "/spec/changes", "failed to marshal effective spec", err)
	}

	if err := compiled.Validate(baseRef.String(), effectiveSpec); err != nil {
		return nil, nil, err
	}
	if err := ValidateLocalConstraints(kind, baseRef.String(), effectiveSpec); err != nil {
		return nil, nil, err
	}

	return json.RawMessage(effectiveSpec), pathOrigins, nil
}

func applyChangesNode(
	ov Overlay,
	ovArtifact string,
	curParent map[string]any,
	origParent map[string]any,
	changesMap map[string]any,
	curPath string,
	rulesByPath map[string]OverrideRule,
	prefixes map[string]bool,
	pathOrigins map[string]Overlay,
	arrayStates map[string]*arrayOverlayState,
) error {
	keys := sortedKeys(changesMap)
	for _, key := range keys {
		val := changesMap[key]
		childPath := JoinPointer(curPath, key)
		specPath := "/spec" + childPath

		if val == nil {
			return newError(CodeOverlayDeletionNotAllowed, ovArtifact, specPath, "raw null deletion is not allowed; use {\"$op\": \"remove\"} when allowRemove is enabled")
		}

		if rule, ok := rulesByPath[childPath]; ok {
			if err := applyRule(ov, ovArtifact, curParent, origParent, key, val, childPath, specPath, rule, pathOrigins, arrayStates); err != nil {
				return err
			}
			continue
		}

		if _, isArr := val.([]any); isArr {
			return newError(CodeOverlayArrayNotAllowed, ovArtifact, specPath, "arrays are not allowed as overlay targets without a keyed-array override rule")
		}

		if prefixes[childPath] {
			subChanges, isMap := val.(map[string]any)
			if !isMap {
				return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, fmt.Sprintf("expected object at prefix path %s", childPath))
			}
			if len(subChanges) == 0 {
				return newError(CodeOverlayEmptyChanges, ovArtifact, specPath, "overlay object change cannot be empty")
			}
			subBaseRaw, exists := curParent[key]
			if !exists {
				return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, fmt.Sprintf("base object missing at prefix path %s", childPath))
			}
			subCur, isBaseMap := subBaseRaw.(map[string]any)
			if !isBaseMap {
				return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("base value at %s is not an object", childPath))
			}
			var subOrig map[string]any
			if origParent != nil {
				subOrig, _ = origParent[key].(map[string]any)
			}
			if err := applyChangesNode(ov, ovArtifact, subCur, subOrig, subChanges, childPath, rulesByPath, prefixes, pathOrigins, arrayStates); err != nil {
				return err
			}
			continue
		}

		return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, fmt.Sprintf("override at path %q is not permitted by Kind policy", childPath))
	}
	return nil
}

func isRemoveDirective(ovArtifact, specPath string, v any) (bool, error) {
	m, isMap := v.(map[string]any)
	if !isMap {
		return false, nil
	}
	opRaw, hasOp := m["$op"]
	if !hasOp {
		return false, nil
	}
	opStr, ok := opRaw.(string)
	if !ok || opStr != OverlayOpRemove {
		return false, newError(CodeOverlayUnsupportedOp, ovArtifact, JoinPointer(specPath, "$op"), fmt.Sprintf("unsupported overlay directive $op %v", opRaw))
	}
	if len(m) != 1 {
		return false, newError(CodeOverlayInvalid, ovArtifact, specPath, "remove directive object must contain only \"$op\": \"remove\"")
	}
	return true, nil
}

func applyRule(
	ov Overlay,
	ovArtifact string,
	curParent map[string]any,
	origParent map[string]any,
	key string,
	val any,
	childPath string,
	specPath string,
	rule OverrideRule,
	pathOrigins map[string]Overlay,
	arrayStates map[string]*arrayOverlayState,
) error {
	switch rule.Operation {
	case OpReplaceScalar:
		if _, isArr := val.([]any); isArr {
			return newError(CodeOverlayArrayNotAllowed, ovArtifact, specPath, "arrays are not allowed as replace-scalar values")
		}
		isRm, err := isRemoveDirective(ovArtifact, specPath, val)
		if err != nil {
			return err
		}
		if isRm {
			if !rule.AllowRemove {
				return newError(CodeOverlayDeletionNotAllowed, ovArtifact, specPath, "field removal is not permitted by override rule (allowRemove is false)")
			}
			curVal, exists := curParent[key]
			if !exists {
				return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, "cannot remove missing field")
			}
			if !isScalar(curVal) {
				return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, "replace-scalar target is not a scalar")
			}
			delete(curParent, key)
			delete(pathOrigins, specPath)
			return nil
		}
		if _, isMap := val.(map[string]any); isMap {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, "replace-scalar requires a scalar value, got object")
		}
		curVal, curExists := curParent[key]
		var origVal any
		var origExists bool
		if origParent != nil {
			origVal, origExists = origParent[key]
		}
		if !curExists && !origExists {
			return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, "replace-scalar cannot add a missing base field")
		}
		if curExists && !isScalar(curVal) {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, "replace-scalar target in base is not a scalar")
		}
		if !curExists && origExists && !isScalar(origVal) {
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
		curParent[key] = val
		if origExists && DeepEqualJSON(origVal, val) {
			delete(pathOrigins, specPath)
		} else {
			pathOrigins[specPath] = ov
		}
		return nil

	case OpReplaceValue:
		isRm, err := isRemoveDirective(ovArtifact, specPath, val)
		if err != nil {
			return err
		}
		if isRm {
			if !rule.AllowRemove {
				return newError(CodeOverlayDeletionNotAllowed, ovArtifact, specPath, "field removal is not permitted by override rule (allowRemove is false)")
			}
			if _, exists := curParent[key]; !exists {
				return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, "cannot remove missing field")
			}
			delete(curParent, key)
			delete(pathOrigins, specPath)
			return nil
		}
		_, curExists := curParent[key]
		var origVal any
		var origExists bool
		if origParent != nil {
			origVal, origExists = origParent[key]
		}
		if !curExists && !origExists {
			return newError(CodeOverlayPathNotAllowed, ovArtifact, specPath, "replace-value cannot add a missing base field")
		}
		clonedVal, err := cloneDecodedValue(val)
		if err != nil {
			return wrapError(CodeOverlayInvalid, ovArtifact, specPath, "failed to clone replace-value payload", err)
		}
		curParent[key] = clonedVal
		if origExists && DeepEqualJSON(origVal, clonedVal) {
			delete(pathOrigins, specPath)
		} else {
			pathOrigins[specPath] = ov
		}
		return nil

	case OpMapEntryAddOrReplace, OpMapEntryReplace:
		if _, isArr := val.([]any); isArr {
			return newError(CodeOverlayArrayNotAllowed, ovArtifact, specPath, fmt.Sprintf("%s requires a JSON object, got array", rule.Operation))
		}
		changesMap, isMap := val.(map[string]any)
		if !isMap {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("%s requires a JSON object", rule.Operation))
		}
		if len(changesMap) == 0 {
			return newError(CodeOverlayEmptyChanges, ovArtifact, specPath, "map overlay changes cannot be empty")
		}
		curRaw, exists := curParent[key]
		if !exists {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("base map missing at %s", childPath))
		}
		curMap, isBaseMap := curRaw.(map[string]any)
		if !isBaseMap {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("base value at %s is not a map object", childPath))
		}
		var origMap map[string]any
		if origParent != nil {
			origMap, _ = origParent[key].(map[string]any)
		}

		entryKeys := sortedKeys(changesMap)
		for _, ek := range entryKeys {
			ev := changesMap[ek]
			entryPtr := JoinPointer(specPath, ek)
			if ev == nil {
				return newError(CodeOverlayDeletionNotAllowed, ovArtifact, entryPtr, "raw null deletion is not allowed; use {\"$op\": \"remove\"} when allowRemove is enabled")
			}
			if _, isArr := ev.([]any); isArr {
				return newError(CodeOverlayArrayNotAllowed, ovArtifact, entryPtr, "arrays are not allowed as map entry overlay values")
			}
			isRm, err := isRemoveDirective(ovArtifact, entryPtr, ev)
			if err != nil {
				return err
			}
			if isRm {
				if !rule.AllowRemove {
					return newError(CodeOverlayDeletionNotAllowed, ovArtifact, entryPtr, "map entry removal is not permitted by override rule (allowRemove is false)")
				}
				if _, entryExists := curMap[ek]; !entryExists {
					return newError(CodeOverlayPathNotAllowed, ovArtifact, entryPtr, fmt.Sprintf("cannot remove missing map entry %q", ek))
				}
				delete(curMap, ek)
				delete(pathOrigins, entryPtr)
				continue
			}
			if _, isObj := ev.(map[string]any); isObj && !rule.AllowObjectValues {
				return newError(CodeOverlayTypeMismatch, ovArtifact, entryPtr, "nested object merge is not allowed inside map entry overrides (enable allowObjectValues to allow whole-object replacement)")
			}

			_, curExists := curMap[ek]
			var origVal any
			var origExists bool
			if origMap != nil {
				origVal, origExists = origMap[ek]
			}
			if !curExists && !origExists && (rule.Operation == OpMapEntryReplace || !rule.AdditionalProperties) {
				return newError(CodeOverlayAddNotAllowed, ovArtifact, entryPtr, fmt.Sprintf("adding new key %q is not permitted by override rule", ek))
			}
			curMap[ek] = ev
			if origExists && DeepEqualJSON(origVal, ev) {
				delete(pathOrigins, entryPtr)
			} else {
				pathOrigins[entryPtr] = ov
			}
		}
		return nil

	case OpArrayEntryUpsert, OpArrayEntryReplace:
		patchArr, isArr := val.([]any)
		if !isArr {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("%s requires a JSON array of keyed entries", rule.Operation))
		}
		if len(patchArr) == 0 {
			return newError(CodeOverlayEmptyChanges, ovArtifact, specPath, "array overlay changes cannot be empty")
		}
		curRaw, exists := curParent[key]
		if !exists {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("base array missing at %s", childPath))
		}
		curArr, isBaseArr := curRaw.([]any)
		if !isBaseArr {
			return newError(CodeOverlayTypeMismatch, ovArtifact, specPath, fmt.Sprintf("base value at %s is not an array", childPath))
		}

		state, initialized := arrayStates[specPath]
		if !initialized {
			var origArr []any
			if origParent != nil {
				origArr, _ = origParent[key].([]any)
			}
			origByKey := make(map[string]any, len(origArr))
			for idx, rawBaseElem := range origArr {
				baseElem, ok := rawBaseElem.(map[string]any)
				if !ok {
					return newError(CodeOverlayTypeMismatch, ovArtifact, JoinPointer(specPath, strconv.Itoa(idx)), "keyed-array base elements must be JSON objects")
				}
				kVal, hasKey := baseElem[rule.KeyField]
				if !hasKey || !isScalar(kVal) {
					return newError(CodeOverlayTypeMismatch, ovArtifact, JoinPointer(specPath, strconv.Itoa(idx), rule.KeyField), fmt.Sprintf("base array element is missing scalar keyField %q", rule.KeyField))
				}
				origByKey[normalizedValueKey(kVal)] = rawBaseElem
			}
			state = &arrayOverlayState{
				keyField:   rule.KeyField,
				parent:     curParent,
				key:        key,
				origArr:    origArr,
				origByKey:  origByKey,
				elemOrigin: make(map[string]Overlay),
			}
			arrayStates[specPath] = state
		}

		seenPatchKeys := make(map[string]bool, len(patchArr))
		for i, rawElem := range patchArr {
			elemPtr := JoinPointer(specPath, strconv.Itoa(i))
			elemMap, isElemMap := rawElem.(map[string]any)
			if !isElemMap {
				return newError(CodeOverlayTypeMismatch, ovArtifact, elemPtr, "array patch entries must be JSON objects")
			}
			kVal, hasKey := elemMap[rule.KeyField]
			if !hasKey || !isScalar(kVal) {
				return newError(CodeOverlayInvalid, ovArtifact, JoinPointer(elemPtr, rule.KeyField), fmt.Sprintf("array patch entry requires scalar keyField %q", rule.KeyField))
			}
			normKey := normalizedValueKey(kVal)
			if seenPatchKeys[normKey] {
				return newError(CodeOverlayInvalid, ovArtifact, elemPtr, fmt.Sprintf("duplicate keyField %q value %v within array overlay patch", rule.KeyField, kVal))
			}
			seenPatchKeys[normKey] = true

			matchIdx := -1
			for idx, existing := range curArr {
				exMap, ok := existing.(map[string]any)
				if !ok {
					continue
				}
				if exKey, has := exMap[rule.KeyField]; has && normalizedValueKey(exKey) == normKey {
					matchIdx = idx
					break
				}
			}

			if opRaw, hasOp := elemMap["$op"]; hasOp {
				opStr, ok := opRaw.(string)
				if !ok || opStr != OverlayOpRemove {
					return newError(CodeOverlayUnsupportedOp, ovArtifact, JoinPointer(elemPtr, "$op"), fmt.Sprintf("unsupported array entry $op %v", opRaw))
				}
				if len(elemMap) != 2 {
					return newError(CodeOverlayInvalid, ovArtifact, elemPtr, fmt.Sprintf("array remove entry must contain only %q and \"$op\"", rule.KeyField))
				}
				if !rule.AllowRemove {
					return newError(CodeOverlayDeletionNotAllowed, ovArtifact, elemPtr, "array entry removal is not permitted by override rule (allowRemove is false)")
				}
				if matchIdx < 0 {
					return newError(CodeOverlayPathNotAllowed, ovArtifact, elemPtr, fmt.Sprintf("cannot remove missing array entry with %s=%v", rule.KeyField, kVal))
				}
				curArr = append(curArr[:matchIdx], curArr[matchIdx+1:]...)
				delete(state.elemOrigin, normKey)
				state.touched = true
				state.lastOverlay = ov
				continue
			}

			if matchIdx >= 0 {
				curArr[matchIdx] = elemMap
			} else {
				_, existedInOrig := state.origByKey[normKey]
				if rule.Operation == OpArrayEntryReplace && !existedInOrig {
					return newError(CodeOverlayAddNotAllowed, ovArtifact, elemPtr, fmt.Sprintf("adding new array entry with %s=%v is not permitted by %s", rule.KeyField, kVal, rule.Operation))
				}
				curArr = append(curArr, elemMap)
			}
			state.elemOrigin[normKey] = ov
			state.touched = true
			state.lastOverlay = ov
		}
		curParent[key] = curArr
		return nil

	default:
		return newError(CodeOverlayUnsupportedOp, ovArtifact, specPath, fmt.Sprintf("unsupported override operation %q", rule.Operation))
	}
}

func cloneDecodedValue(v any) (any, error) {
	b, err := CanonicalMarshal(v)
	if err != nil {
		return nil, err
	}
	return DecodeJSON(b)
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
