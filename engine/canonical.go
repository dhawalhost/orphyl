package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
)

// DecodeJSON decodes raw JSON using json.Number for exact number preservation
// and rejects trailing non-whitespace tokens.
func DecodeJSON(raw json.RawMessage) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("empty JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing JSON content")
	}
	return v, nil
}

// DecodeJSONObject decodes raw JSON and ensures the root value is a JSON object.
func DecodeJSONObject(raw json.RawMessage) (map[string]any, error) {
	v, err := DecodeJSON(raw)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected JSON object, got %T", v)
	}
	return m, nil
}

// CanonicalMarshal marshals any JSON-compatible value with deterministic sorted keys.
func CanonicalMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

// CanonicalizeRaw decodes and re-encodes raw JSON deterministically.
func CanonicalizeRaw(raw json.RawMessage) (json.RawMessage, error) {
	v, err := DecodeJSON(raw)
	if err != nil {
		return nil, err
	}
	b, err := CanonicalMarshal(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

// CanonicalHash returns the SHA-256 hex digest of the canonical JSON representation.
func CanonicalHash(v any) (string, error) {
	b, err := CanonicalMarshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// CloneBytes returns an independent copy of b (or nil if b == nil).
func CloneBytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp
}

// DeepEqualJSON compares two decoded JSON values (supporting json.Number equality).
func DeepEqualJSON(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	switch av := a.(type) {
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, v := range av {
			bvVal, exists := bv[k]
			if !exists || !DeepEqualJSON(v, bvVal) {
				return false
			}
		}
		return true
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !DeepEqualJSON(av[i], bv[i]) {
				return false
			}
		}
		return true
	case json.Number:
		bv, ok := b.(json.Number)
		if !ok {
			return false
		}
		if av == bv {
			return true
		}
		ar, aok := new(big.Rat).SetString(string(av))
		br, bok := new(big.Rat).SetString(string(bv))
		if aok && bok {
			return ar.Cmp(br) == 0
		}
		return false
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	default:
		return a == b
	}
}
