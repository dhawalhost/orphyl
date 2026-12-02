package engine

import (
	"fmt"
	"strconv"
	"strings"
)

// ParsePointer parses an RFC 6901 JSON Pointer into unescaped reference tokens.
func ParsePointer(ptr string) ([]string, error) {
	if ptr == "" {
		return nil, nil
	}
	if !strings.HasPrefix(ptr, "/") {
		return nil, fmt.Errorf("json pointer %q must be empty or start with '/'", ptr)
	}
	rawTokens := strings.Split(ptr[1:], "/")
	tokens := make([]string, len(rawTokens))
	for i, tok := range rawTokens {
		if err := validateEscapes(tok); err != nil {
			return nil, fmt.Errorf("invalid escape in pointer %q: %w", ptr, err)
		}
		// RFC 6901: replace ~1 with / first, then ~0 with ~
		unescaped := strings.ReplaceAll(tok, "~1", "/")
		unescaped = strings.ReplaceAll(unescaped, "~0", "~")
		tokens[i] = unescaped
	}
	return tokens, nil
}

func validateEscapes(token string) error {
	for i := 0; i < len(token); i++ {
		if token[i] == '~' {
			if i+1 >= len(token) {
				return fmt.Errorf("dangling '~' in token %q", token)
			}
			next := token[i+1]
			if next != '0' && next != '1' {
				return fmt.Errorf("invalid escape '~%c' in token %q", next, token)
			}
			i++
		}
	}
	return nil
}

// ValidatePointer validates RFC 6901 JSON Pointer syntax.
func ValidatePointer(ptr string) error {
	_, err := ParsePointer(ptr)
	return err
}

// FormatPointer formats tokens into an RFC 6901 JSON Pointer.
func FormatPointer(tokens ...string) string {
	if len(tokens) == 0 {
		return ""
	}
	var b strings.Builder
	for _, tok := range tokens {
		b.WriteByte('/')
		b.WriteString(escapeToken(tok))
	}
	return b.String()
}

// JoinPointer appends escaped tokens to an existing RFC 6901 JSON Pointer.
func JoinPointer(base string, tokens ...string) string {
	if len(tokens) == 0 {
		return base
	}
	var b strings.Builder
	b.WriteString(base)
	for _, tok := range tokens {
		b.WriteByte('/')
		b.WriteString(escapeToken(tok))
	}
	return b.String()
}

func escapeToken(tok string) string {
	// RFC 6901: escape ~ as ~0 first, then / as ~1
	escaped := strings.ReplaceAll(tok, "~", "~0")
	return strings.ReplaceAll(escaped, "/", "~1")
}

// GetAtPointer looks up a value inside decoded JSON objects and arrays using an RFC 6901 pointer.
func GetAtPointer(doc any, ptr string) (any, bool, error) {
	tokens, err := ParsePointer(ptr)
	if err != nil {
		return nil, false, err
	}
	cur := doc
	for _, tok := range tokens {
		switch node := cur.(type) {
		case map[string]any:
			next, exists := node[tok]
			if !exists {
				return nil, false, nil
			}
			cur = next
		case []any:
			idx, ok := parseRFC6901ArrayIndex(tok, len(node))
			if !ok {
				return nil, false, nil
			}
			cur = node[idx]
		default:
			return nil, false, nil
		}
	}
	return cur, true, nil
}

func parseRFC6901ArrayIndex(tok string, length int) (int, bool) {
	if tok == "" {
		return 0, false
	}
	if len(tok) > 1 && tok[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return 0, false
		}
	}
	idx, err := strconv.Atoi(tok)
	if err != nil || idx < 0 || idx >= length {
		return 0, false
	}
	return idx, true
}
