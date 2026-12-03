package migrate

import (
	"encoding/json"
	"fmt"

	"github.com/dhawalhost/orphyl/engine"
)

// MigrationType is the Kind identifier for declarative Migration documents.
const MigrationType = "Migration"

// Supported declarative migration step operations in v0.
const (
	OpRenameField = "rename-field"
	OpSetDefault  = "set-default"
	OpRemoveField = "remove-field"
	OpMapValue    = "map-value"
)

// Stable error codes emitted by the migrate package (via *engine.Error).
const (
	CodeMigrationInvalid         = "MIGRATION_INVALID"
	CodeMigrationUnsupportedOp   = "MIGRATION_UNSUPPORTED_OP"
	CodeMigrationTargetMismatch  = "MIGRATION_TARGET_MISMATCH"
	CodeMigrationStepFailed      = "MIGRATION_STEP_FAILED"
	CodeMigrationVersionConflict = "MIGRATION_VERSION_CONFLICT"
)

// Migration declares a deterministic, reversible-auditable upgrade path from one
// exact Kind schema version to another.
type Migration struct {
	APIVersion string          `json:"apiVersion"`
	Kind       string          `json:"kind"`
	Metadata   engine.Metadata `json:"metadata"`
	Spec       MigrationSpec   `json:"spec"`
}

// Artifact returns the canonical identifier string "Migration/<id>@<version>".
func (m Migration) Artifact() string {
	return fmt.Sprintf("%s/%s@%s", MigrationType, m.Metadata.ID, m.Metadata.Version)
}

// MigrationSpec defines the source/target Kind versions and ordered declarative steps.
type MigrationSpec struct {
	TargetKind      string `json:"targetKind"`
	FromKindVersion string `json:"fromKindVersion"`
	ToKindVersion   string `json:"toKindVersion"`
	Steps           []Step `json:"steps"`
}

// Step declares a single deterministic transformation over a Definition spec
// (and, where applicable, sparse Overlay changes).
type Step struct {
	Op      string                     `json:"op"`
	From    string                     `json:"from,omitempty"`
	To      string                     `json:"to,omitempty"`
	Path    string                     `json:"path,omitempty"`
	Value   json.RawMessage            `json:"value,omitempty"`
	Mapping map[string]json.RawMessage `json:"mapping,omitempty"`
}

// Options configures a single explicit Definition migration execution.
type Options struct {
	Target            engine.Reference
	NewVersion        string
	NewOverlayVersion string
	Overlays          []engine.Overlay
}

// OverlayResult captures whether an explicit Overlay retargeted and validated cleanly
// against the migrated Kind and Definition.
type OverlayResult struct {
	SourceOverlay   string             `json:"sourceOverlay"`
	Compatible      bool               `json:"compatible"`
	MigratedOverlay *engine.Overlay    `json:"migratedOverlay,omitempty"`
	FieldChanges    []engine.FieldDiff `json:"fieldChanges,omitempty"`
	Error           *engine.Error      `json:"error,omitempty"`
}

// DependentImpact identifies an existing Definition snapshot in the store that
// explicitly pins the pre-migration source Definition version.
type DependentImpact struct {
	Definition  engine.Reference `json:"definition"`
	KindVersion string           `json:"kindVersion"`
	Path        string           `json:"path"`
	CurrentRef  engine.Reference `json:"currentRef"`
	NewRef      engine.Reference `json:"newRef"`
}

// Result is the deterministic output of migrating a Definition snapshot and
// checking explicit Overlays and downstream dependents.
type Result struct {
	Migration       string             `json:"migration"`
	TargetKind      string             `json:"targetKind"`
	FromKindVersion string             `json:"fromKindVersion"`
	ToKindVersion   string             `json:"toKindVersion"`
	SourceRef       engine.Reference   `json:"sourceRef"`
	TargetRef       engine.Reference   `json:"targetRef"`
	Compatible      bool               `json:"compatible"`
	ContentHash     string             `json:"contentHash"`
	Definition      engine.Definition  `json:"definition"`
	FieldChanges    []engine.FieldDiff `json:"fieldChanges"`
	Overlays        []OverlayResult    `json:"overlays"`
	Dependents      []DependentImpact  `json:"dependents"`
}

func newError(code, artifact, path, msg string) *engine.Error {
	return &engine.Error{
		Code:     code,
		Artifact: artifact,
		Path:     path,
		Message:  msg,
	}
}

func wrapError(code, artifact, path, msg string, cause error) *engine.Error {
	return &engine.Error{
		Code:     code,
		Artifact: artifact,
		Path:     path,
		Message:  msg,
		Cause:    cause,
	}
}
