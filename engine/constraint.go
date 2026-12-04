package engine

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// ValidateLocalConstraints evaluates single-definition declarative constraints
// (sum-equals, unique-by, json-string) against specJSON.
func ValidateLocalConstraints(kind Kind, artifact string, specJSON []byte) error {
	hasLocal := false
	for _, c := range kind.Spec.Constraints {
		if c.Type == ConstraintSumEquals || c.Type == ConstraintUniqueBy || c.Type == ConstraintJSONString {
			hasLocal = true
			break
		}
	}
	if !hasLocal {
		return nil
	}

	doc, err := DecodeJSON(specJSON)
	if err != nil {
		return wrapError(CodeDefInvalid, artifact, "/spec", "failed to decode definition spec for constraint validation", err)
	}

	for _, rule := range kind.Spec.Constraints {
		switch rule.Type {
		case ConstraintSumEquals:
			if err := evalSumEquals(artifact, doc, rule); err != nil {
				return err
			}
		case ConstraintUniqueBy:
			if err := evalUniqueBy(artifact, doc, rule); err != nil {
				return err
			}
		case ConstraintJSONString:
			if err := evalJSONString(artifact, doc, rule); err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidateGraphConstraints evaluates cross-definition declarative constraints
// (ref-member-of) against effectiveSpecs keyed by canonical Reference string.
func ValidateGraphConstraints(kind Kind, artifact string, specJSON []byte, effectiveSpecs map[string][]byte) error {
	hasGraph := false
	for _, c := range kind.Spec.Constraints {
		if c.Type == ConstraintRefMemberOf {
			hasGraph = true
			break
		}
	}
	if !hasGraph {
		return nil
	}

	doc, err := DecodeJSON(specJSON)
	if err != nil {
		return wrapError(CodeDefInvalid, artifact, "/spec", "failed to decode definition spec for graph constraint validation", err)
	}

	for _, rule := range kind.Spec.Constraints {
		if rule.Type != ConstraintRefMemberOf {
			continue
		}
		if err := evalRefMemberOf(kind, artifact, doc, rule, effectiveSpecs); err != nil {
			return err
		}
	}
	return nil
}

func evalSumEquals(artifact string, doc any, rule ConstraintRule) error {
	tokens, err := ParsePointer(rule.Path)
	if err != nil {
		return wrapError(CodeKindInvalid, artifact, "/spec"+rule.Path, "invalid constraint path", err)
	}
	matches := collectConstraintValues(doc, tokens, "/spec")

	sum := new(big.Rat)
	for _, m := range matches {
		num, ok := m.val.(json.Number)
		if !ok {
			return newError(CodeConstraintViolation, artifact, m.path, fmt.Sprintf("sum-equals requires numeric values, got %T", m.val))
		}
		r, ok := new(big.Rat).SetString(string(num))
		if !ok {
			return newError(CodeConstraintViolation, artifact, m.path, fmt.Sprintf("invalid numeric value %q", num))
		}
		sum.Add(sum, r)
	}

	targetRat, ok := new(big.Rat).SetString(string(rule.Target))
	if !ok {
		return newError(CodeKindInvalid, artifact, "/spec"+rule.Path, fmt.Sprintf("invalid sum-equals target %q", rule.Target))
	}
	if sum.Cmp(targetRat) != 0 {
		return newError(
			CodeConstraintViolation,
			artifact,
			"/spec"+rule.Path,
			fmt.Sprintf("sum at %s is %s, expected %s", rule.Path, formatRat(sum), string(rule.Target)),
		)
	}
	return nil
}

func evalUniqueBy(artifact string, doc any, rule ConstraintRule) error {
	tokens, err := ParsePointer(rule.Path)
	if err != nil {
		return wrapError(CodeKindInvalid, artifact, "/spec"+rule.Path, "invalid constraint path", err)
	}
	matches := collectConstraintValues(doc, tokens, "/spec")

	seen := make(map[string]string, len(matches))
	for _, m := range matches {
		key := normalizedValueKey(m.val)
		if firstPath, dup := seen[key]; dup {
			return newError(
				CodeConstraintViolation,
				artifact,
				m.path,
				fmt.Sprintf("duplicate value %v (first seen at %s) violates unique-by constraint on %s", m.val, firstPath, rule.Path),
			)
		}
		seen[key] = m.path
	}
	return nil
}

func evalJSONString(artifact string, doc any, rule ConstraintRule) error {
	tokens, err := ParsePointer(rule.Path)
	if err != nil {
		return wrapError(CodeKindInvalid, artifact, "/spec"+rule.Path, "invalid constraint path", err)
	}
	matches := collectConstraintValues(doc, tokens, "/spec")
	for _, m := range matches {
		s, ok := m.val.(string)
		if !ok {
			return newError(CodeConstraintViolation, artifact, m.path, fmt.Sprintf("json-string requires string value, got %T", m.val))
		}
		if !json.Valid([]byte(s)) {
			return newError(CodeConstraintViolation, artifact, m.path, fmt.Sprintf("value at %s must contain valid JSON", m.path))
		}
	}
	return nil
}

func evalRefMemberOf(kind Kind, artifact string, doc any, rule ConstraintRule, effectiveSpecs map[string][]byte) error {
	refRaw, exists, err := GetAtPointer(doc, rule.RefPath)
	if err != nil {
		return wrapError(CodeKindInvalid, kind.Ref().String(), rule.RefPath, "invalid ref_path in constraint rule", err)
	}
	if !exists {
		return nil
	}

	ref, err := parseRefObject(artifact, "/spec"+rule.RefPath, refRaw)
	if err != nil {
		return err
	}

	targetSpec, ok := effectiveSpecs[ref.String()]
	if !ok {
		return newError(
			CodeRefNotFound,
			artifact,
			"/spec"+rule.RefPath,
			fmt.Sprintf("referenced target %s does not exist in graph", ref.String()),
		)
	}

	targetDoc, err := DecodeJSON(targetSpec)
	if err != nil {
		return wrapError(CodeDefInvalid, ref.String(), "/spec", "failed to decode referenced target spec", err)
	}
	targetTokens, err := ParsePointer(rule.TargetPath)
	if err != nil {
		return wrapError(CodeKindInvalid, kind.Ref().String(), rule.TargetPath, "invalid target_path in constraint rule", err)
	}
	allowedMatches := collectConstraintValues(targetDoc, targetTokens, "/spec")
	allowed := make(map[string]bool, len(allowedMatches))
	for _, am := range allowedMatches {
		allowed[normalizedValueKey(am.val)] = true
	}

	srcTokens, err := ParsePointer(rule.Path)
	if err != nil {
		return wrapError(CodeKindInvalid, kind.Ref().String(), rule.Path, "invalid path in constraint rule", err)
	}
	srcMatches := collectConstraintValues(doc, srcTokens, "/spec")
	for _, m := range srcMatches {
		if !allowed[normalizedValueKey(m.val)] {
			return newError(
				CodeConstraintViolation,
				artifact,
				m.path,
				fmt.Sprintf("value %v is not a member of %s (%s)", m.val, ref.String(), rule.TargetPath),
			)
		}
	}
	return nil
}

func collectConstraintValues(cur any, tokens []string, curPath string) []pathValue {
	if len(tokens) == 0 {
		return []pathValue{{path: curPath, val: cur}}
	}
	tok := tokens[0]
	rest := tokens[1:]

	if tok == "*" {
		switch node := cur.(type) {
		case []any:
			var out []pathValue
			for i, item := range node {
				out = append(out, collectConstraintValues(item, rest, JoinPointer(curPath, strconv.Itoa(i)))...)
			}
			return out
		case map[string]any:
			var out []pathValue
			for _, k := range sortedKeys(node) {
				out = append(out, collectConstraintValues(node[k], rest, JoinPointer(curPath, k))...)
			}
			return out
		default:
			return nil
		}
	}

	switch node := cur.(type) {
	case map[string]any:
		next, exists := node[tok]
		if !exists {
			return nil
		}
		return collectConstraintValues(next, rest, JoinPointer(curPath, tok))
	case []any:
		idx, ok := parseRFC6901ArrayIndex(tok, len(node))
		if !ok {
			return nil
		}
		return collectConstraintValues(node[idx], rest, JoinPointer(curPath, tok))
	default:
		return nil
	}
}

func normalizedValueKey(v any) string {
	var b strings.Builder
	writeCanonicalKey(&b, v)
	return b.String()
}

func writeCanonicalKey(b *strings.Builder, v any) {
	if v == nil {
		b.WriteString("null")
		return
	}
	switch tv := v.(type) {
	case json.Number:
		b.WriteString("num:")
		if r, ok := new(big.Rat).SetString(string(tv)); ok {
			b.WriteString(r.RatString())
		} else {
			b.WriteString(string(tv))
		}
	case string:
		b.WriteString("str:")
		b.WriteString(strconv.Quote(tv))
	case bool:
		if tv {
			b.WriteString("bool:true")
		} else {
			b.WriteString("bool:false")
		}
	case []any:
		b.WriteByte('[')
		for i, item := range tv {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanonicalKey(b, item)
		}
		b.WriteByte(']')
	case map[string]any:
		b.WriteByte('{')
		for i, k := range sortedKeys(tv) {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Quote(k))
			b.WriteByte(':')
			writeCanonicalKey(b, tv[k])
		}
		b.WriteByte('}')
	default:
		b.WriteString(fmt.Sprintf("%T:%v", v, v))
	}
}

func formatRat(r *big.Rat) string {
	if r.IsInt() {
		return r.Num().String()
	}
	s := r.FloatString(10)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}
