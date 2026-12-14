package studio

import (
	"encoding/json"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/migrate"
)

// Options configures an Orphyl Studio server instance.
type Options struct {
	// PackDir is an optional pack directory path used for display and (when Writable is true) persistence.
	PackDir string
	// Writable permits persisting newly authored Definitions, Overlays, and Migration results
	// into PackDir using O_CREATE|O_EXCL. Existing immutable snapshots are never overwritten.
	Writable bool
}

// WorkspaceResponse summarizes the loaded Kinds, Definitions, Overlays, and Migrations in Studio.
type WorkspaceResponse struct {
	PackDir     string           `json:"packDir,omitempty"`
	Writable    bool             `json:"writable"`
	Kinds       []engine.Kind    `json:"kinds"`
	Definitions []DefinitionItem `json:"definitions"`
	Overlays    []OverlayItem    `json:"overlays"`
	Migrations  []MigrationItem  `json:"migrations"`
}

// DefinitionItem is a deterministic summary + full snapshot metadata for a stored Definition.
type DefinitionItem struct {
	Ref         string            `json:"ref"`
	Kind        string            `json:"kind"`
	ID          string            `json:"id"`
	Version     string            `json:"version"`
	KindVersion string            `json:"kindVersion"`
	ContentHash string            `json:"contentHash"`
	Definition  engine.Definition `json:"definition"`
}

// OverlayItem summarizes an explicit Overlay registered in the Studio session.
type OverlayItem struct {
	Key     string           `json:"key"`
	Target  engine.Reference `json:"target"`
	Scope   engine.Scope     `json:"scope"`
	Overlay engine.Overlay   `json:"overlay"`
}

// MigrationItem summarizes a declarative Migration loaded in the Studio session.
type MigrationItem struct {
	Artifact        string            `json:"artifact"`
	TargetKind      string            `json:"targetKind"`
	FromKindVersion string            `json:"fromKindVersion"`
	ToKindVersion   string            `json:"toKindVersion"`
	Migration       migrate.Migration `json:"migration"`
}

// GraphResponse represents a cycle-free dependency DAG rooted at Root.
type GraphResponse struct {
	Root         string              `json:"root"`
	Dependencies []string            `json:"dependencies"`
	Edges        map[string][]string `json:"edges"`
	KindVersions map[string]string   `json:"kindVersions"`
}

// ResolveRequest resolves Root under Scope with optional loaded OverlayKeys and/or InlineOverlays.
type ResolveRequest struct {
	Root           string           `json:"root"`
	Scope          engine.Scope     `json:"scope"`
	OverlayKeys    []string         `json:"overlayKeys,omitempty"`
	InlineOverlays []engine.Overlay `json:"inlineOverlays,omitempty"`
}

// ResolveResponse contains the effective ResolvedGraph and its diff against the base graph.
type ResolveResponse struct {
	Resolved engine.ResolvedGraph `json:"resolved"`
	Diff     engine.GraphDiff     `json:"diff"`
}

// DiffRequest compares BeforeRoot (base) against AfterRoot (defaults to BeforeRoot, with Scope + Overlays).
type DiffRequest struct {
	BeforeRoot     string           `json:"beforeRoot"`
	AfterRoot      string           `json:"afterRoot,omitempty"`
	Scope          engine.Scope     `json:"scope"`
	OverlayKeys    []string         `json:"overlayKeys,omitempty"`
	InlineOverlays []engine.Overlay `json:"inlineOverlays,omitempty"`
}

// DefinitionAuthorRequest validates (and optionally stores/writes) a new immutable Definition.
type DefinitionAuthorRequest struct {
	Definition engine.Definition `json:"definition"`
	DryRun     bool              `json:"dryRun"`
}

// DefinitionAuthorResponse reports schema/reference/constraint validation and persistence details.
type DefinitionAuthorResponse struct {
	Valid       bool              `json:"valid"`
	Ref         string            `json:"ref"`
	ContentHash string            `json:"contentHash"`
	Definition  engine.Definition `json:"definition"`
	Persisted   bool              `json:"persisted"`
	WrittenFile string            `json:"writtenFile,omitempty"`
}

// OverlayAuthorRequest dry-runs (and optionally stores/writes) a bounded Overlay.
type OverlayAuthorRequest struct {
	Overlay engine.Overlay `json:"overlay"`
	DryRun  bool           `json:"dryRun"`
}

// OverlayAuthorResponse returns overlay validation status, effective spec, provenance, and field diff.
type OverlayAuthorResponse struct {
	Valid         bool                         `json:"valid"`
	Key           string                       `json:"key"`
	Overlay       engine.Overlay               `json:"overlay"`
	EffectiveSpec json.RawMessage              `json:"effectiveSpec"`
	Provenance    map[string]engine.Provenance `json:"provenance"`
	FieldChanges  []engine.FieldDiff           `json:"fieldChanges"`
	Persisted     bool                         `json:"persisted"`
	WrittenFile   string                       `json:"writtenFile,omitempty"`
}

// MigrationRunRequest dry-runs (or applies) a declarative Kind version migration.
type MigrationRunRequest struct {
	MigrationKey      string             `json:"migrationKey,omitempty"`
	InlineMigration   *migrate.Migration `json:"inlineMigration,omitempty"`
	Target            string             `json:"target"`
	NewVersion        string             `json:"newVersion"`
	NewOverlayVersion string             `json:"newOverlayVersion,omitempty"`
	OverlayKeys       []string           `json:"overlayKeys,omitempty"`
	InlineOverlays    []engine.Overlay   `json:"inlineOverlays,omitempty"`
	Apply             bool               `json:"apply"`
}

// MigrationRunResponse extends migrate.Result with Studio application and written-file metadata.
type MigrationRunResponse struct {
	migrate.Result
	Applied      bool     `json:"applied"`
	WrittenFiles []string `json:"writtenFiles,omitempty"`
}

// DecisionEvaluateRequest evaluates a decision table inside ResolvedGraph against runtime JSON Input.
type DecisionEvaluateRequest struct {
	Root           string           `json:"root"`
	Scope          engine.Scope     `json:"scope"`
	OverlayKeys    []string         `json:"overlayKeys,omitempty"`
	InlineOverlays []engine.Overlay `json:"inlineOverlays,omitempty"`
	Input          json.RawMessage  `json:"input"`
}

// TransformExecuteRequest executes a transform pipeline inside ResolvedGraph against runtime JSON Input.
type TransformExecuteRequest struct {
	Root           string           `json:"root"`
	Scope          engine.Scope     `json:"scope"`
	OverlayKeys    []string         `json:"overlayKeys,omitempty"`
	InlineOverlays []engine.Overlay `json:"inlineOverlays,omitempty"`
	Input          json.RawMessage  `json:"input"`
}

// TemplateRenderRequest renders a template spec inside ResolvedGraph against runtime JSON Input.
type TemplateRenderRequest struct {
	Root           string           `json:"root"`
	Scope          engine.Scope     `json:"scope"`
	OverlayKeys    []string         `json:"overlayKeys,omitempty"`
	InlineOverlays []engine.Overlay `json:"inlineOverlays,omitempty"`
	Input          json.RawMessage  `json:"input"`
}

// WorkflowRunRequest executes a workflow DAG inside ResolvedGraph against runtime JSON Input.
type WorkflowRunRequest struct {
	Root           string           `json:"root"`
	Scope          engine.Scope     `json:"scope"`
	OverlayKeys    []string         `json:"overlayKeys,omitempty"`
	InlineOverlays []engine.Overlay `json:"inlineOverlays,omitempty"`
	Input          json.RawMessage  `json:"input"`
	DryRun         bool             `json:"dryRun,omitempty"`
}

// UIEvaluateRequest evaluates a ui_spec inside ResolvedGraph against runtime JSON Input.
type UIEvaluateRequest struct {
	Root           string           `json:"root"`
	Scope          engine.Scope     `json:"scope"`
	OverlayKeys    []string         `json:"overlayKeys,omitempty"`
	InlineOverlays []engine.Overlay `json:"inlineOverlays,omitempty"`
	Input          json.RawMessage  `json:"input"`
}

// MaterializeRequest expands a resolved graph into a single nested JSON tree with remapped provenance.
type MaterializeRequest struct {
	Root             string           `json:"root"`
	Scope            engine.Scope     `json:"scope"`
	OverlayKeys      []string         `json:"overlayKeys,omitempty"`
	InlineOverlays   []engine.Overlay `json:"inlineOverlays,omitempty"`
	MaxDepth         int              `json:"maxDepth,omitempty"`
	IncludeKinds     []string         `json:"includeKinds,omitempty"`
	ExcludeKinds     []string         `json:"excludeKinds,omitempty"`
	RefAnnotationKey string           `json:"refAnnotationKey,omitempty"`
}

// BundleFreezeRequest freezes the dependency graph rooted at Root into an immutable Bundle.
type BundleFreezeRequest struct {
	Root string `json:"root"`
}
