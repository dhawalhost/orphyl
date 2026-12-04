package engine

import (
	"encoding/json"
	"strconv"
	"strings"
)

// BuildProvenance builds an effective-value provenance map keyed by RFC 6901 JSON Pointer
// starting at "/spec". No-op overrides are not in appliedPaths and stay attributed to base.
func BuildProvenance(defRef Reference, effectiveSpec json.RawMessage, ov *Overlay, appliedPaths map[string]bool) (map[string]Provenance, error) {
	var pathOrigins map[string]Overlay
	if ov != nil && len(appliedPaths) > 0 {
		pathOrigins = make(map[string]Overlay, len(appliedPaths))
		for p, applied := range appliedPaths {
			if applied {
				pathOrigins[p] = *ov
			}
		}
	}
	return BuildProvenanceFromOrigins(defRef, effectiveSpec, pathOrigins)
}

// BuildProvenanceFromOrigins builds an effective-value provenance map from per-pointer
// winning Overlays (supporting ordered overlay stacking and keyed-array element attribution).
func BuildProvenanceFromOrigins(defRef Reference, effectiveSpec json.RawMessage, pathOrigins map[string]Overlay) (map[string]Provenance, error) {
	doc, err := DecodeJSON(effectiveSpec)
	if err != nil {
		return nil, wrapError(CodeDefInvalid, defRef.String(), "/spec", "failed to decode effective spec for provenance", err)
	}

	prov := make(map[string]Provenance)
	walkProvenance(doc, "/spec", defRef.String(), pathOrigins, nil, prov)
	return prov, nil
}

func walkProvenance(
	node any,
	prefix string,
	defStr string,
	pathOrigins map[string]Overlay,
	inherited *Overlay,
	out map[string]Provenance,
) {
	effectiveInherited := inherited
	if ov, ok := pathOrigins[prefix]; ok {
		ovCopy := ov
		effectiveInherited = &ovCopy
	}

	if m, isMap := node.(map[string]any); isMap && len(m) > 0 {
		for _, k := range sortedKeys(m) {
			walkProvenance(m[k], JoinPointer(prefix, k), defStr, pathOrigins, effectiveInherited, out)
		}
		return
	}

	if arr, isArr := node.([]any); isArr {
		out[prefix] = provenanceForPath(prefix, defStr, pathOrigins, inherited)
		childPrefix := prefix + "/"
		hasElemOrigins := false
		for p := range pathOrigins {
			if strings.HasPrefix(p, childPrefix) {
				hasElemOrigins = true
				break
			}
		}
		if hasElemOrigins || effectiveInherited != nil {
			for i := range arr {
				elemPtr := JoinPointer(prefix, strconv.Itoa(i))
				out[elemPtr] = provenanceForPath(elemPtr, defStr, pathOrigins, effectiveInherited)
			}
		}
		return
	}

	out[prefix] = provenanceForPath(prefix, defStr, pathOrigins, inherited)
}

func provenanceForPath(path, defStr string, pathOrigins map[string]Overlay, inherited *Overlay) Provenance {
	if ov, ok := pathOrigins[path]; ok {
		return Provenance{
			Source:  ProvenanceSourceOverlay,
			Overlay: ov.Metadata.ID + "@" + ov.Metadata.Version,
			Scope:   ov.Spec.Scope.Clone(),
		}
	}
	if inherited != nil {
		return Provenance{
			Source:  ProvenanceSourceOverlay,
			Overlay: inherited.Metadata.ID + "@" + inherited.Metadata.Version,
			Scope:   inherited.Spec.Scope.Clone(),
		}
	}
	return Provenance{
		Source:     ProvenanceSourceBase,
		Definition: defStr,
	}
}
