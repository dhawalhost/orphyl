package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const (
	APIVersionV1 = "config/v1"
	KindType     = "Kind"
	OverlayType  = "Overlay"
	BundleType   = "Bundle"
)

// Kind versioning modes.
const (
	VersioningStrict      = "strict"
	VersioningUnversioned = "unversioned"
)

// Supported overlay operations.
const (
	OpReplaceScalar        = "replace-scalar"
	OpReplaceValue         = "replace-value"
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

// GraphValidator is a pure, deterministic Go validator invoked across all nodes of a
// validated or resolved graph (effectiveSpecs maps canonical Reference strings to canonicalized spec JSON).
// Non-*Error errors are wrapped as CodeConstraintViolation at "/spec".
type GraphValidator func(root Reference, effectiveSpecs map[string][]byte) error

// Metadata identifies an artifact, optionally pins the Kind schema version,
// and carries optional cataloging labels and descriptive annotations.
type Metadata struct {
	ID          string            `json:"id"`
	Version     string            `json:"version,omitempty"`
	KindVersion string            `json:"kindVersion,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

func cloneStringMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	cp := make(map[string]string, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

func cloneMetadata(m Metadata) Metadata {
	cp := m
	cp.Labels = cloneStringMap(m.Labels)
	cp.Annotations = cloneStringMap(m.Annotations)
	return cp
}

func validateMetadataMaps(code, artifact string, m Metadata) error {
	if len(m.Labels) > 0 {
		keys := make([]string, 0, len(m.Labels))
		for k := range m.Labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ptr := JoinPointer("/metadata/labels", k)
			if err := validateIdentifier(k, "metadata label key", code, artifact, ptr); err != nil {
				return err
			}
			val := m.Labels[k]
			if strings.TrimSpace(val) == "" || strings.TrimSpace(val) != val {
				return newError(code, artifact, ptr, fmt.Sprintf("metadata label value for %q must be non-empty without leading/trailing whitespace", k))
			}
		}
	}
	if len(m.Annotations) > 0 {
		keys := make([]string, 0, len(m.Annotations))
		for k := range m.Annotations {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ptr := JoinPointer("/metadata/annotations", k)
			if strings.TrimSpace(k) == "" || strings.ContainsAny(k, " \t\r\n") {
				return newError(code, artifact, ptr, fmt.Sprintf("metadata annotation key %q must be non-empty without whitespace", k))
			}
		}
	}
	return nil
}

// Kind declares a pack-defined definition type.
type Kind struct {
	APIVersion string   `json:"apiVersion"`
	Kind       string   `json:"kind"`
	Metadata   Metadata `json:"metadata"`
	Spec       KindSpec `json:"spec"`
}

// IsUnversioned reports whether Definitions of this Kind omit instance versioning.
func (k Kind) IsUnversioned() bool {
	return k.Spec.Versioning == VersioningUnversioned
}

// Ref returns the canonical reference for this Kind.
func (k Kind) Ref() Reference {
	return Reference{Kind: KindType, ID: k.Metadata.ID, Version: k.Metadata.Version}
}

// KindSpec defines schema, typed references, constraints, and permitted overrides for a Kind.
type KindSpec struct {
	Versioning  string           `json:"versioning,omitempty"`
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
// Set TargetKind for a single allowed Kind (or "*" for any registered non-meta Kind),
// or TargetKinds for a polymorphic set of allowed Kinds.
type ReferenceRule struct {
	Path        string   `json:"path"`
	TargetKind  string   `json:"target_kind,omitempty"`
	TargetKinds []string `json:"target_kinds,omitempty"`
	Required    bool     `json:"required,omitempty"`
}

// AllowsKind reports whether kind is permitted by r (never allowing empty or meta-kinds).
func (r ReferenceRule) AllowsKind(kind string) bool {
	if kind == "" || kind == KindType || kind == OverlayType || kind == BundleType {
		return false
	}
	if r.TargetKind == "*" || (r.TargetKind != "" && r.TargetKind == kind) {
		return true
	}
	for _, allowed := range r.TargetKinds {
		if allowed == "*" || allowed == kind {
			return true
		}
	}
	return false
}

// AllowedKindsSummary formats the permitted target kinds for error messages.
func (r ReferenceRule) AllowedKindsSummary() string {
	if r.TargetKind == "*" {
		return "*"
	}
	for _, k := range r.TargetKinds {
		if k == "*" {
			return "*"
		}
	}
	if r.TargetKind != "" {
		return r.TargetKind
	}
	return strings.Join(r.TargetKinds, ", ")
}

func (r ReferenceRule) sortKey() string {
	return r.TargetKind + "\x00" + strings.Join(r.TargetKinds, ",")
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

// Reference points to a Definition (strictly versioned or unversioned).
type Reference struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
}

// IsUnversioned reports whether this Reference omits a version.
func (r Reference) IsUnversioned() bool {
	return r.Version == ""
}

// String returns the canonical string form "<kind>/<id>@<version>" (or "<kind>/<id>" when unversioned).
func (r Reference) String() string {
	if r.Version == "" {
		return fmt.Sprintf("%s/%s", r.Kind, r.ID)
	}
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

// ValidateAny validates Kind and ID, and validates Version if present (rejecting "latest").
func (r Reference) ValidateAny(artifact, path string) error {
	if err := validateIdentifier(r.Kind, "kind", CodeRefMalformed, artifact, path); err != nil {
		return err
	}
	if err := validateIdentifier(r.ID, "id", CodeRefMalformed, artifact, path); err != nil {
		return err
	}
	if r.Version != "" {
		if err := validateIdentifier(r.Version, "version", CodeRefMalformed, artifact, path); err != nil {
			return err
		}
		if r.Version == "latest" {
			return newError(CodeRefInvalidVersion, artifact, path, "reference version \"latest\" is not allowed; exact version required")
		}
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

// ParseAnyReference parses either "<kind>/<id>@<version>" (strict) or "<kind>/<id>" (unversioned).
func ParseAnyReference(s string) (Reference, error) {
	if strings.Contains(s, "@") {
		return ParseReference(s)
	}
	slash := strings.IndexByte(s, '/')
	if slash <= 0 || slash >= len(s)-1 {
		return Reference{}, newError(CodeRefMalformed, s, "", "invalid reference format; expected <kind>/<id> or <kind>/<id>@<version>")
	}
	ref := Reference{
		Kind: s[:slash],
		ID:   s[slash+1:],
	}
	if err := ref.ValidateAny(s, ""); err != nil {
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
