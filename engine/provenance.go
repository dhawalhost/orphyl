package engine

import "encoding/json"

// BuildProvenance builds an effective-value provenance map keyed by RFC 6901 JSON Pointer
// starting at "/spec". No-op overrides are not in appliedPaths and stay attributed to base.
func BuildProvenance(defRef Reference, effectiveSpec json.RawMessage, ov *Overlay, appliedPaths map[string]bool) (map[string]Provenance, error) {
	doc, err := DecodeJSON(effectiveSpec)
	if err != nil {
		return nil, wrapError(CodeDefInvalid, defRef.String(), "/spec", "failed to decode effective spec for provenance", err)
	}

	prov := make(map[string]Provenance)
	walkProvenance(doc, "/spec", defRef.String(), ov, appliedPaths, prov)
	return prov, nil
}

func walkProvenance(
	node any,
	prefix string,
	defStr string,
	ov *Overlay,
	appliedPaths map[string]bool,
	out map[string]Provenance,
) {
	if m, isMap := node.(map[string]any); isMap && len(m) > 0 {
		for _, k := range sortedKeys(m) {
			walkProvenance(m[k], JoinPointer(prefix, k), defStr, ov, appliedPaths, out)
		}
		return
	}

	if ov != nil && appliedPaths[prefix] {
		out[prefix] = Provenance{
			Source:      ProvenanceSourceOverlay,
			Overlay:     ov.Metadata.ID + "@" + ov.Metadata.Version,
			Tenant:      ov.Spec.Scope.Tenant,
			Environment: ov.Spec.Scope.Environment,
		}
		return
	}

	out[prefix] = Provenance{
		Source:     ProvenanceSourceBase,
		Definition: defStr,
	}
}
