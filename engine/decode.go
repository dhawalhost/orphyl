package engine

import (
	"encoding/json"
	"fmt"
)

// DecodeSnapshotSpec unmarshals snap.Definition.Spec into T.
func DecodeSnapshotSpec[T any](snap Snapshot) (T, error) {
	var out T
	if err := json.Unmarshal(snap.Definition.Spec, &out); err != nil {
		return out, wrapError(CodeDefInvalid, snap.Definition.Ref().String(), "/spec", "failed to decode snapshot spec", err)
	}
	return out, nil
}

// DecodeSpec looks up ref inside resolved and unmarshals its effective Spec into T.
func DecodeSpec[T any](resolved ResolvedGraph, ref Reference) (T, error) {
	var out T
	key := ref.String()
	rd, ok := resolved.Definitions[key]
	if !ok {
		return out, newError(CodeDefNotFound, key, "", fmt.Sprintf("resolved graph missing definition %s", key))
	}
	if err := json.Unmarshal(rd.Definition.Spec, &out); err != nil {
		return out, wrapError(CodeDefInvalid, key, "/spec", "failed to decode resolved spec", err)
	}
	return out, nil
}

// MaterializeInto runs Materialize(registry, resolved, opts) and unmarshals the expanded
// Spec JSON directly into T, returning both the typed value and the full MaterializedGraph
// (with remapped RFC 6901 provenance).
func MaterializeInto[T any](registry *KindRegistry, resolved ResolvedGraph, opts MaterializeOptions) (T, MaterializedGraph, error) {
	var out T
	mat, err := Materialize(registry, resolved, opts)
	if err != nil {
		return out, MaterializedGraph{}, err
	}
	if err := json.Unmarshal(mat.Spec, &out); err != nil {
		return out, MaterializedGraph{}, wrapError(CodeDefInvalid, resolved.Root.String(), "/spec", "failed to decode materialized spec", err)
	}
	return out, mat, nil
}
