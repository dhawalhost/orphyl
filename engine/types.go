package engine

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	APIVersionV1 = "config/v1"
	KindType     = "Kind"
	OverlayType  = "Overlay"
)

// Supported overlay operations.
const (
	OpReplaceScalar        = "replace-scalar"
	OpMapEntryAddOrReplace = "map-entry-add-or-replace"
	OpMapEntryReplace      = "map-entry-replace"
	OpArrayEntryUpsert     = "array-entry-upsert"
	OpArrayEntryReplace    = "array-entry-replace"

	// OverlayOpRemove is the value of "$op" for explicit entry/field deletion in overlays.
	OverlayOpRemove = "remove"
)

// Provenance source values.
const (
	ProvenanceSourceBase    = "base"
	ProvenanceSourceOverlay = "overlay"
)

// Supported declarative semantic constraint types on Kind.Spec.Constraints.
const (
	ConstraintMemberOf    = "member-of"
	ConstraintRefMemberOf = "ref-member-of"
	ConstraintSumEquals   = "sum-equals"
	ConstraintUniqueBy    = "unique-by"
	ConstraintJSONString  = "json-string"
)

// SpecValidator is a pure, deterministic Go validator invoked on a Definition's
// canonicalized spec JSON. Non-*Error errors are wrapped as CodeConstraintViolation at "/spec".
type SpecValidator func(artifact string, specJSON []byte) error

// Metadata identifies an artifact and optionally pins the Kind schema version.
type Metadata struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	KindVersion string `json:"kindVersion,omitempty"`
}

// Kind declares a pack-defined definition type.
type Kind struct {
	APIVersion string   `json:"apiVersion"`
	Kind       string   `json:"kind"`
	Metadata   Metadata `json:"metadata"`
	Spec       KindSpec `json:"spec"`
}

// Ref returns the canonical reference for this Kind.
func (k Kind) Ref() Reference {
	return Reference{Kind: KindType, ID: k.Metadata.ID, Version: k.Metadata.Version}
}

// KindSpec defines schema, typed references, constraints, and permitted overrides for a Kind.
type KindSpec struct {
	Schema      json.RawMessage  `json:"schema"`
	References  []ReferenceRule  `json:"references"`
	Overrides   []OverrideRule   `json:"overrides"`
	Constraints []ConstraintRule `json:"constraints,omitempty"`
}

// ConstraintRule declares a declarative semantic constraint on a Kind's spec
// (or across a referenced definition for cross-definition constraints).
type ConstraintRule struct {
	Type       string      `json:"type"`
	Path       string      `json:"path"`
	RefPath    string      `json:"ref_path,omitempty"`
	TargetPath string      `json:"target_path,omitempty"`
	Target     json.Number `json:"target,omitempty"`
}

// ReferenceRule declares a typed reference field within a Kind's spec.
type ReferenceRule struct {
	Path       string `json:"path"`
	TargetKind string `json:"target_kind"`
	Required   bool   `json:"required,omitempty"`
}

// OverrideRule declares a permitted overlay extension point for a Kind.
type OverrideRule struct {
	Path                 string   `json:"path"`
	Operation            string   `json:"operation"`
	AdditionalProperties bool     `json:"additionalProperties,omitempty"`
	AllowObjectValues    bool     `json:"allowObjectValues,omitempty"`
	AllowRemove          bool     `json:"allowRemove,omitempty"`
	KeyField             string   `json:"keyField,omitempty"`
	Min                  *float64 `json:"min,omitempty"`
	Max                  *float64 `json:"max,omitempty"`
}

// Definition is a versioned instance of a registered Kind.
type Definition struct {
	APIVersion string          `json:"apiVersion"`
	Kind       string          `json:"kind"`
	Metadata   Metadata        `json:"metadata"`
	Spec       json.RawMessage `json:"spec"`
}

// Ref returns the canonical snapshot reference for this Definition.
func (d Definition) Ref() Reference {
	return Reference{Kind: d.Kind, ID: d.Metadata.ID, Version: d.Metadata.Version}
}

// Snapshot is an immutable validated Definition stored with its pinned Kind version and hash.
type Snapshot struct {
	Definition  Definition `json:"definition"`
	KindVersion string     `json:"kindVersion"`
	ContentHash string     `json:"contentHash"`
}

// Reference points to an exact versioned Definition.
type Reference struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Version string `json:"version"`
}

// String returns the canonical string form "<kind>/<id>@<version>".
func (r Reference) String() string {
	return fmt.Sprintf("%s/%s@%s", r.Kind, r.ID, r.Version)
}

// Validate checks that all reference fields are valid identifiers and not "latest".
func (r Reference) Validate(artifact, path string) error {
	if err := validateIdentifier(r.Kind, "kind", CodeRefMalformed, artifact, path); err != nil {
		return err
	}
	if err := validateIdentifier(r.ID, "id", CodeRefMalformed, artifact, path); err != nil {
		return err
	}
	if err := validateIdentifier(r.Version, "version", CodeRefMalformed, artifact, path); err != nil {
		return err
	}
	if r.Version == "latest" {
		return newError(CodeRefInvalidVersion, artifact, path, "reference version \"latest\" is not allowed; exact version required")
	}
	return nil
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

// ParseReference parses a canonical reference string "<kind>/<id>@<version>".
func ParseReference(s string) (Reference, error) {
	slash := strings.IndexByte(s, '/')
	at := strings.LastIndexByte(s, '@')
	if slash <= 0 || at <= slash+1 || at >= len(s)-1 {
		return Reference{}, newError(CodeRefMalformed, s, "", "invalid reference format; expected <kind>/<id>@<version>")
	}
	ref := Reference{
		Kind:    s[:slash],
		ID:      s[slash+1 : at],
		Version: s[at+1:],
	}
	if err := ref.Validate(s, ""); err != nil {
		return Reference{}, err
	}
	return ref, nil
}

// Overlay customizes a single target Definition snapshot at declared extension points.
type Overlay struct {
	APIVersion string      `json:"apiVersion"`
	Kind       string      `json:"kind"`
	Metadata   Metadata    `json:"metadata"`
	Spec       OverlaySpec `json:"spec"`
}

// OverlaySpec specifies target snapshot, scope, and changes.
type OverlaySpec struct {
	Target  Reference       `json:"target"`
	Scope   Scope           `json:"scope"`
	Changes json.RawMessage `json:"changes"`
}

// Scope identifies arbitrary key-value targeting dimensions (for example,
// {"tenant": "acme", "environment": "prod"} or {"region": "eu", "plan": "pro"}).
type Scope map[string]string

// Clone returns an independent copy of s (or nil if s is empty).
func (s Scope) Clone() Scope {
	if len(s) == 0 {
		return nil
	}
	cp := make(Scope, len(s))
	for k, v := range s {
		cp[k] = v
	}
	return cp
}

// Provenance attributes an effective value path to either base or an overlay.
type Provenance struct {
	Source     string `json:"source"`
	Definition string `json:"definition,omitempty"`
	Overlay    string `json:"overlay,omitempty"`
	Scope      Scope  `json:"scope,omitempty"`
}

// ResolvedDefinition holds the effective Definition and its effective-value provenance.
type ResolvedDefinition struct {
	Definition  Definition            `json:"definition"`
	KindVersion string                `json:"kindVersion"`
	Provenance  map[string]Provenance `json:"provenance"`
}

// ResolvedGraph is the deterministic output of resolving a root Definition and its dependencies.
type ResolvedGraph struct {
	Root         Reference                     `json:"root"`
	Definitions  map[string]ResolvedDefinition `json:"definitions"`
	Dependencies []Reference                   `json:"dependencies"`
}
