package migrate

import (
	"fmt"

	"github.com/dhawalhost/orphyl/engine"
)

func applyStepsToDefinition(artifact string, spec map[string]any, steps []Step) error {
	for _, step := range steps {
		switch step.Op {
		case OpRenameField:
			fromTokens, err := engine.ParsePointer(step.From)
			if err != nil {
				return wrapError(CodeMigrationInvalid, artifact, step.From, "invalid rename-field from pointer", err)
			}
			toTokens, err := engine.ParsePointer(step.To)
			if err != nil {
				return wrapError(CodeMigrationInvalid, artifact, step.To, "invalid rename-field to pointer", err)
			}
			val, exists := getAtTokens(spec, fromTokens)
			if !exists {
				continue
			}
			if _, collision := getAtTokens(spec, toTokens); collision {
				return newError(CodeMigrationStepFailed, artifact, "/spec"+step.To, fmt.Sprintf("rename-field target path %q already exists", step.To))
			}
			if err := setAtTokens(spec, toTokens, deepCloneJSON(val), true); err != nil {
				return newError(CodeMigrationStepFailed, artifact, "/spec"+step.To, err.Error())
			}
			deleteAtTokens(spec, fromTokens, false)

		case OpSetDefault:
			tokens, err := engine.ParsePointer(step.Path)
			if err != nil {
				return wrapError(CodeMigrationInvalid, artifact, step.Path, "invalid set-default path", err)
			}
			if _, exists := getAtTokens(spec, tokens); exists {
				continue
			}
			decoded, err := engine.DecodeJSON(step.Value)
			if err != nil {
				return wrapError(CodeMigrationInvalid, artifact, "/spec"+step.Path, "failed to decode set-default value", err)
			}
			if err := setAtTokens(spec, tokens, deepCloneJSON(decoded), true); err != nil {
				return newError(CodeMigrationStepFailed, artifact, "/spec"+step.Path, err.Error())
			}

		case OpRemoveField:
			tokens, err := engine.ParsePointer(step.Path)
			if err != nil {
				return wrapError(CodeMigrationInvalid, artifact, step.Path, "invalid remove-field path", err)
			}
			deleteAtTokens(spec, tokens, false)

		case OpMapValue:
			tokens, err := engine.ParsePointer(step.Path)
			if err != nil {
				return wrapError(CodeMigrationInvalid, artifact, step.Path, "invalid map-value path", err)
			}
			cur, exists := getAtTokens(spec, tokens)
			if !exists {
				continue
			}
			strVal, ok := cur.(string)
			if !ok {
				return newError(CodeMigrationStepFailed, artifact, "/spec"+step.Path, fmt.Sprintf("map-value requires string value at %s, got %T", step.Path, cur))
			}
			rawReplacement, matched := step.Mapping[strVal]
			if !matched {
				continue
			}
			decoded, err := engine.DecodeJSON(rawReplacement)
			if err != nil {
				return wrapError(CodeMigrationInvalid, artifact, "/spec"+step.Path, "failed to decode map-value replacement", err)
			}
			if err := setAtTokens(spec, tokens, deepCloneJSON(decoded), false); err != nil {
				return newError(CodeMigrationStepFailed, artifact, "/spec"+step.Path, err.Error())
			}

		default:
			return newError(CodeMigrationUnsupportedOp, artifact, "", fmt.Sprintf("unsupported migration operation %q", step.Op))
		}
	}
	return nil
}

func applyStepsToOverlay(ovArtifact string, changes map[string]any, steps []Step) error {
	for _, step := range steps {
		switch step.Op {
		case OpSetDefault:
			// Defaults belong on base Definition snapshots, never sparse tenant/environment overlays.
			continue

		case OpRenameField:
			fromTokens, err := engine.ParsePointer(step.From)
			if err != nil {
				return wrapError(CodeMigrationInvalid, ovArtifact, step.From, "invalid rename-field from pointer", err)
			}
			toTokens, err := engine.ParsePointer(step.To)
			if err != nil {
				return wrapError(CodeMigrationInvalid, ovArtifact, step.To, "invalid rename-field to pointer", err)
			}
			val, exists := getAtTokens(changes, fromTokens)
			if !exists {
				continue
			}
			if _, collision := getAtTokens(changes, toTokens); collision {
				return newError(CodeMigrationStepFailed, ovArtifact, "/spec/changes"+step.To, fmt.Sprintf("rename-field target path %q already exists in overlay", step.To))
			}
			if err := setAtTokens(changes, toTokens, deepCloneJSON(val), true); err != nil {
				return newError(CodeMigrationStepFailed, ovArtifact, "/spec/changes"+step.To, err.Error())
			}
			deleteAtTokens(changes, fromTokens, true)

		case OpRemoveField:
			tokens, err := engine.ParsePointer(step.Path)
			if err != nil {
				return wrapError(CodeMigrationInvalid, ovArtifact, step.Path, "invalid remove-field path", err)
			}
			if _, exists := getAtTokens(changes, tokens); exists {
				return newError(CodeMigrationStepFailed, ovArtifact, "/spec/changes"+step.Path, "overlay overrides field removed by migration")
			}

		case OpMapValue:
			tokens, err := engine.ParsePointer(step.Path)
			if err != nil {
				return wrapError(CodeMigrationInvalid, ovArtifact, step.Path, "invalid map-value path", err)
			}
			cur, exists := getAtTokens(changes, tokens)
			if !exists {
				continue
			}
			strVal, ok := cur.(string)
			if !ok {
				return newError(CodeMigrationStepFailed, ovArtifact, "/spec/changes"+step.Path, fmt.Sprintf("map-value requires string value at %s, got %T", step.Path, cur))
			}
			rawReplacement, matched := step.Mapping[strVal]
			if !matched {
				continue
			}
			decoded, err := engine.DecodeJSON(rawReplacement)
			if err != nil {
				return wrapError(CodeMigrationInvalid, ovArtifact, "/spec/changes"+step.Path, "failed to decode map-value replacement", err)
			}
			if err := setAtTokens(changes, tokens, deepCloneJSON(decoded), false); err != nil {
				return newError(CodeMigrationStepFailed, ovArtifact, "/spec/changes"+step.Path, err.Error())
			}

		default:
			return newError(CodeMigrationUnsupportedOp, ovArtifact, "", fmt.Sprintf("unsupported migration operation %q", step.Op))
		}
	}
	return nil
}

func getAtTokens(root map[string]any, tokens []string) (any, bool) {
	var cur any = root
	for _, tok := range tokens {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := m[tok]
		if !exists {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func setAtTokens(root map[string]any, tokens []string, val any, createMissing bool) error {
	if len(tokens) == 0 {
		return fmt.Errorf("target pointer cannot be root")
	}
	cur := root
	for i := 0; i < len(tokens)-1; i++ {
		tok := tokens[i]
		raw, exists := cur[tok]
		if !exists {
			if !createMissing {
				return fmt.Errorf("intermediate object missing at %s", engine.FormatPointer(tokens[:i+1]...))
			}
			child := make(map[string]any)
			cur[tok] = child
			cur = child
			continue
		}
		child, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("cannot traverse non-object at %s (%T)", engine.FormatPointer(tokens[:i+1]...), raw)
		}
		cur = child
	}
	cur[tokens[len(tokens)-1]] = val
	return nil
}

type mapStep struct {
	parent map[string]any
	key    string
}

func deleteAtTokens(root map[string]any, tokens []string, pruneEmpty bool) (any, bool) {
	if len(tokens) == 0 {
		return nil, false
	}
	stack := make([]mapStep, 0, len(tokens)-1)
	cur := root
	for i := 0; i < len(tokens)-1; i++ {
		tok := tokens[i]
		raw, exists := cur[tok]
		if !exists {
			return nil, false
		}
		child, ok := raw.(map[string]any)
		if !ok {
			return nil, false
		}
		stack = append(stack, mapStep{parent: cur, key: tok})
		cur = child
	}

	leafKey := tokens[len(tokens)-1]
	removed, exists := cur[leafKey]
	if !exists {
		return nil, false
	}
	delete(cur, leafKey)

	if pruneEmpty {
		for i := len(stack) - 1; i >= 0; i-- {
			if len(cur) != 0 {
				break
			}
			delete(stack[i].parent, stack[i].key)
			cur = stack[i].parent
		}
	}
	return removed, true
}

func deepCloneJSON(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		cp := make(map[string]any, len(typed))
		for k, val := range typed {
			cp[k] = deepCloneJSON(val)
		}
		return cp
	case []any:
		cp := make([]any, len(typed))
		for i, val := range typed {
			cp[i] = deepCloneJSON(val)
		}
		return cp
	default:
		return v
	}
}
