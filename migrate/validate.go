package migrate

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
)

// ValidateMigration checks the structural validity of a Migration envelope and its steps.
func ValidateMigration(m Migration) error {
	artifact := m.Artifact()
	if m.APIVersion != engine.APIVersionV1 {
		return newError(CodeMigrationInvalid, artifact, "/apiVersion", fmt.Sprintf("unsupported apiVersion %q; expected %q", m.APIVersion, engine.APIVersionV1))
	}
	if m.Kind != MigrationType {
		return newError(CodeMigrationInvalid, artifact, "/kind", fmt.Sprintf("expected kind %q, got %q", MigrationType, m.Kind))
	}
	if err := validateIdentifier(m.Metadata.ID, "migration metadata.id", CodeMigrationInvalid, artifact, "/metadata/id"); err != nil {
		return err
	}
	if err := validateIdentifier(m.Metadata.Version, "migration metadata.version", CodeMigrationInvalid, artifact, "/metadata/version"); err != nil {
		return err
	}
	if m.Metadata.Version == "latest" {
		return newError(CodeMigrationInvalid, artifact, "/metadata/version", "migration version \"latest\" is not allowed")
	}

	if err := validateIdentifier(m.Spec.TargetKind, "migration spec.targetKind", CodeMigrationInvalid, artifact, "/spec/targetKind"); err != nil {
		return err
	}
	if m.Spec.TargetKind == engine.KindType || m.Spec.TargetKind == engine.OverlayType || m.Spec.TargetKind == MigrationType {
		return newError(CodeMigrationInvalid, artifact, "/spec/targetKind", fmt.Sprintf("targetKind cannot be reserved meta-kind %q", m.Spec.TargetKind))
	}
	if err := validateIdentifier(m.Spec.FromKindVersion, "migration spec.fromKindVersion", CodeMigrationInvalid, artifact, "/spec/fromKindVersion"); err != nil {
		return err
	}
	if m.Spec.FromKindVersion == "latest" {
		return newError(CodeMigrationInvalid, artifact, "/spec/fromKindVersion", "fromKindVersion \"latest\" is not allowed")
	}
	if err := validateIdentifier(m.Spec.ToKindVersion, "migration spec.toKindVersion", CodeMigrationInvalid, artifact, "/spec/toKindVersion"); err != nil {
		return err
	}
	if m.Spec.ToKindVersion == "latest" {
		return newError(CodeMigrationInvalid, artifact, "/spec/toKindVersion", "toKindVersion \"latest\" is not allowed")
	}
	if m.Spec.FromKindVersion == m.Spec.ToKindVersion {
		return newError(CodeMigrationInvalid, artifact, "/spec/toKindVersion", fmt.Sprintf("toKindVersion %q must differ from fromKindVersion", m.Spec.ToKindVersion))
	}
	if len(m.Spec.Steps) == 0 {
		return newError(CodeMigrationInvalid, artifact, "/spec/steps", "migration spec.steps cannot be empty")
	}

	for i, step := range m.Spec.Steps {
		pathPrefix := fmt.Sprintf("/spec/steps/%d", i)
		if err := validateStep(artifact, pathPrefix, step); err != nil {
			return err
		}
	}
	return nil
}

func validateStep(artifact, pathPrefix string, step Step) error {
	switch step.Op {
	case OpRenameField:
		if step.Path != "" || len(bytes.TrimSpace(step.Value)) > 0 || len(step.Mapping) > 0 {
			return newError(CodeMigrationInvalid, artifact, pathPrefix, "rename-field only accepts 'from' and 'to'")
		}
		fromTokens, err := validateStepPointer(artifact, pathPrefix+"/from", step.From)
		if err != nil {
			return err
		}
		toTokens, err := validateStepPointer(artifact, pathPrefix+"/to", step.To)
		if err != nil {
			return err
		}
		if step.From == step.To || pathsOverlap(fromTokens, toTokens) {
			return newError(CodeMigrationInvalid, artifact, pathPrefix, fmt.Sprintf("rename-field paths %q and %q must not overlap", step.From, step.To))
		}
		return nil

	case OpSetDefault:
		if step.From != "" || step.To != "" || len(step.Mapping) > 0 {
			return newError(CodeMigrationInvalid, artifact, pathPrefix, "set-default only accepts 'path' and 'value'")
		}
		if _, err := validateStepPointer(artifact, pathPrefix+"/path", step.Path); err != nil {
			return err
		}
		if len(bytes.TrimSpace(step.Value)) == 0 {
			return newError(CodeMigrationInvalid, artifact, pathPrefix+"/value", "set-default requires a JSON value")
		}
		if _, err := engine.DecodeJSON(step.Value); err != nil {
			return wrapError(CodeMigrationInvalid, artifact, pathPrefix+"/value", "set-default value must be valid JSON", err)
		}
		return nil

	case OpRemoveField:
		if step.From != "" || step.To != "" || len(bytes.TrimSpace(step.Value)) > 0 || len(step.Mapping) > 0 {
			return newError(CodeMigrationInvalid, artifact, pathPrefix, "remove-field only accepts 'path'")
		}
		if _, err := validateStepPointer(artifact, pathPrefix+"/path", step.Path); err != nil {
			return err
		}
		return nil

	case OpMapValue:
		if step.From != "" || step.To != "" || len(bytes.TrimSpace(step.Value)) > 0 {
			return newError(CodeMigrationInvalid, artifact, pathPrefix, "map-value only accepts 'path' and 'mapping'")
		}
		if _, err := validateStepPointer(artifact, pathPrefix+"/path", step.Path); err != nil {
			return err
		}
		if len(step.Mapping) == 0 {
			return newError(CodeMigrationInvalid, artifact, pathPrefix+"/mapping", "map-value requires a non-empty mapping object")
		}
		keys := make([]string, 0, len(step.Mapping))
		for k := range step.Mapping {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			raw := step.Mapping[k]
			if len(bytes.TrimSpace(raw)) == 0 {
				return newError(CodeMigrationInvalid, artifact, engine.JoinPointer(pathPrefix+"/mapping", k), fmt.Sprintf("mapping value for key %q cannot be empty", k))
			}
			if _, err := engine.DecodeJSON(raw); err != nil {
				return wrapError(CodeMigrationInvalid, artifact, engine.JoinPointer(pathPrefix+"/mapping", k), fmt.Sprintf("mapping value for key %q must be valid JSON", k), err)
			}
		}
		return nil

	default:
		return newError(CodeMigrationUnsupportedOp, artifact, pathPrefix+"/op", fmt.Sprintf("unsupported migration operation %q", step.Op))
	}
}

func validateStepPointer(artifact, errPath, ptr string) ([]string, error) {
	if strings.TrimSpace(ptr) == "" {
		return nil, newError(CodeMigrationInvalid, artifact, errPath, "JSON pointer cannot be empty")
	}
	tokens, err := engine.ParsePointer(ptr)
	if err != nil {
		return nil, wrapError(CodeMigrationInvalid, artifact, errPath, "invalid RFC 6901 JSON pointer", err)
	}
	if len(tokens) == 0 {
		return nil, newError(CodeMigrationInvalid, artifact, errPath, "migration step pointer must point inside spec (cannot be root)")
	}
	for _, tok := range tokens {
		if tok == "*" {
			return nil, newError(CodeMigrationInvalid, artifact, errPath, "wildcard '*' is not supported in migration step pointers")
		}
	}
	return tokens, nil
}

func validateIdentifier(val, fieldName, code, artifact, path string) error {
	if strings.TrimSpace(val) == "" {
		return newError(code, artifact, path, fmt.Sprintf("%s is required", fieldName))
	}
	if strings.ContainsAny(val, " \t\r\n") {
		return newError(code, artifact, path, fmt.Sprintf("%s %q must not contain whitespace", fieldName, val))
	}
	if strings.ContainsAny(val, "/@") {
		return newError(code, artifact, path, fmt.Sprintf("%s %q must not contain '/' or '@'", fieldName, val))
	}
	return nil
}

func pathsOverlap(a, b []string) bool {
	minLen := len(a)
	if len(b) < minLen {
		minLen = len(b)
	}
	for i := 0; i < minLen; i++ {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
